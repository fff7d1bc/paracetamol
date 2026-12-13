#include "ggml.h"
#include "ggml-alloc.h"
#include "ggml-backend.h"

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <limits>
#include <memory>
#include <stdexcept>
#include <string>
#include <vector>

// Numerical regression against ordinary production libraries, no model or
// scheduler fallback. Check both global invisibility and the last real WMMA
// query group, where padded queries wrap to an earlier mask. CPU is separate.
// Kernel/architecture qualification remains external to these public APIs.
static constexpr int dim = 256, keys = 256, kv_heads = 2;
static void require(bool value, const char * message) {
    if (!value) throw std::runtime_error(message);
}

static uint32_t mix(uint32_t value) {
    value ^= value >> 16;
    value *= 0x7feb352d;
    value ^= value >> 15;
    value *= 0x846ca68b;
    return value ^ (value >> 16);
}

// Small binary fractions are exact in both F32 and F16. Coordinates, rather
// than a linear allocation index, keep common visible inputs equal across
// query-count/layout cases. No implementation-defined random distributions.
static float value(int family, int head, int row, int lane) {
    const uint32_t seed = uint32_t(family)*1000003u + uint32_t(head)*10007u +
                          uint32_t(row)*257u + uint32_t(lane);
    return float(int(mix(seed)%113)-56)/128.0f;
}

// Continuous-looking F32 Q and rounded F16 K/V keep a 23-term attention sum
// non-exact. A few coarse binary terms can hide the masked-zero defect.
static float noise(uint64_t seed) {
    seed += 0x9e3779b97f4a7c15ull;
    seed = (seed ^ (seed >> 30))*0xbf58476d1ce4e5b9ull;
    seed = (seed ^ (seed >> 27))*0x94d049bb133111ebull;
    seed ^= seed >> 31;
    return float(int32_t(seed >> 40)-int32_t(1 << 23))/float(1 << 23);
}

static double number(ggml_fp16_t half) {
    const uint16_t bits = uint16_t(half);
    const int exponent = (bits >> 10) & 31, fraction = bits & 1023;
    require(exponent != 31, "nonfinite fixture half");
    const double sign = bits & 0x8000 ? -1.0 : 1.0;
    return sign*std::ldexp(double(exponent ? fraction + 1024 : fraction),
                           exponent ? exponent - 25 : -24);
}

struct comparison {
    size_t count = 0, changed = 0, numeric = 0, worst = 0;
    int first_query = -1;
    double error2 = 0, reference2 = 0, maximum = 0, got = 0, want = 0;

    void add(float actual, double expected, bool different, size_t index, int query) {
        require(std::isfinite(actual) && std::isfinite(expected), "nonfinite attention output/reference");
        if (different) {
            ++changed;
            if (first_query < 0) first_query = query;
        }
        numeric += actual != expected;
        const double delta = std::abs(double(actual) - expected);
        if (delta > maximum) { maximum = delta; worst = index; got = actual; want = expected; }
        error2 += delta*delta;
        reference2 += expected*expected;
        ++count;
    }

    double nmse() const { return error2/std::max(reference2, 1e-30); }
};

struct fixture {
    ggml_backend_t backend;
    int queries, heads, witness;
    bool interleaved, asymmetric;
    ggml_context * context = nullptr;
    ggml_backend_buffer_t buffer = nullptr;
    ggml_cgraph * graph = nullptr;
    ggml_tensor * q = nullptr, * k = nullptr, * v = nullptr, * mask = nullptr, * output = nullptr;
    std::vector<float> q_data;
    std::vector<ggml_fp16_t> k_data, v_data, mask_data;

    fixture(ggml_backend_t selected, int count, int ratio, bool layout, int visible_witness = -1)
        : backend(selected), queries(count), heads(ratio*kv_heads), witness(visible_witness),
          interleaved(layout), asymmetric(witness >= 0),
          q_data(size_t(dim)*queries*heads), k_data(size_t(dim)*keys*kv_heads),
          v_data(k_data.size(), ggml_fp16_t(0x0000)),
          mask_data(size_t(keys)*queries, ggml_fp16_t(0xfc00)) {
        require(queries > 0 && queries+4 <= keys && (ratio == 8 || ratio == 12), "unsupported fixture shape");
        require(!asymmetric || ((queries == 23 || queries == 24) && (witness == 0 || witness == 16)), "unsupported witness shape");
        context = ggml_init({2*1024*1024, nullptr, true});
        require(context, "fixture context");
        graph = ggml_new_graph_custom(context, 64, false);
        if (interleaved) {
            q = ggml_permute(context, ggml_new_tensor_3d(context, GGML_TYPE_F32, dim, heads, queries), 0,2,1,3);
            k = ggml_permute(context, ggml_new_tensor_3d(context, GGML_TYPE_F16, dim, kv_heads, keys), 0,2,1,3);
            v = ggml_permute(context, ggml_new_tensor_3d(context, GGML_TYPE_F16, dim, kv_heads, keys), 0,2,1,3);
        } else {
            q = ggml_new_tensor_3d(context, GGML_TYPE_F32, dim, queries, heads);
            k = ggml_new_tensor_3d(context, GGML_TYPE_F16, dim, keys, kv_heads);
            v = ggml_new_tensor_3d(context, GGML_TYPE_F16, dim, keys, kv_heads);
        }
        mask = ggml_new_tensor_2d(context, GGML_TYPE_F16, keys, queries);
        for (auto * tensor : {q,k,v,mask}) ggml_set_input(tensor->view_src ? tensor->view_src : tensor);
        output = ggml_flash_attn_ext(context, q,k,v,mask, 1.0f/16.0f,0.0f,0.0f);
        require(ggml_prec_set_acc(output, GGML_PREC_F32), "F32 attention accumulation");
        ggml_set_output(output);
        ggml_build_forward_expand(graph, output);
        for (int i = 0; i < ggml_graph_n_nodes(graph); ++i)
            require(ggml_backend_supports_op(backend, ggml_graph_node(graph,i)), "required backend op unsupported");
        buffer = ggml_backend_alloc_ctx_tensors(context, backend);
        require(buffer, "fixture backend allocation");

        for (int t = 0; t < queries; ++t) {
            for (int h = 0; h < heads; ++h) for (int i = 0; i < dim; ++i)
                q_data[q_index(t,h,i)] = asymmetric ? noise(1000000+(size_t(h)*queries+t)*dim+i) : value(1,h,t,i);
            auto allow = [&](int row, float bias) {
                require(row >= 0 && row < keys, "mask row out of range");
                mask_data[size_t(t)*keys+row] = ggml_fp32_to_fp16(bias);
            };
            if (!asymmetric) {
                for (int row = 0; row <= t; ++row) allow(row,0.0f);
            } else {
                for (int row = 0; row < 23; ++row) allow(row,0.0f);
                // Query 0 wraps into dummy lanes at T=23; query 16 instead
                // shares the final tile but not its final real query group.
                // T=24 removes the dummy lane. One case also checks a finite
                // bias on the witness, without altering protected logits.
                if (t == witness) allow(23,queries == 24 && witness == 16 ? -0.25f : 0.0f);
            }
        }
        for (int row = 0; row < keys; ++row) {
            bool visible = false;
            for (int t = 0; t < queries; ++t) visible |= mask_data[size_t(t)*keys+row] != ggml_fp16_t(0xfc00);
            for (int h = 0; h < kv_heads; ++h) for (int i = 0; i < dim; ++i) {
                const size_t coordinate = (size_t(h)*keys+row)*dim+i;
                k_data[kv_index(row,h,i)] = ggml_fp32_to_fp16(asymmetric ? 0.5f*noise(2000000+coordinate) : value(2,h,row,i));
                if (asymmetric ? row != 23 : visible)
                    v_data[kv_index(row,h,i)] = ggml_fp32_to_fp16(asymmetric ? 0.5f*noise(3000000+coordinate) : value(3,h,row,i));
            }
        }
        ggml_backend_tensor_set(q, q_data.data(), 0, q_data.size()*sizeof(float));
        ggml_backend_tensor_set(k, k_data.data(), 0, k_data.size()*sizeof(ggml_fp16_t));
        ggml_backend_tensor_set(mask, mask_data.data(), 0, mask_data.size()*sizeof(ggml_fp16_t));
    }

    ~fixture() {
        if (buffer) ggml_backend_buffer_free(buffer);
        if (context) ggml_free(context);
    }
    fixture(const fixture &) = delete;
    fixture & operator=(const fixture &) = delete;

    size_t q_index(int t, int h, int i) const {
        return (interleaved ? size_t(t)*heads+h : size_t(h)*queries+t)*dim+i;
    }
    size_t kv_index(int row, int h, int i) const {
        return (interleaved ? size_t(row)*kv_heads+h : size_t(h)*keys+row)*dim+i;
    }
    size_t out_index(int t, int h, int i) const { return (size_t(t)*heads+h)*dim+i; }

    int first_protected_query() const {
        // r98 gfx1151 packs 16 query/head columns per wave: ratio8 uses
        // ncols2=8 (two queries), ratio12 uses ncols2=4 (four queries).
        // Keep this coupling with the fragment-mapping regression contract.
        const int group = heads/kv_heads == 8 ? 2 : 4;
        return asymmetric ? ((queries-1)/group)*group : 0;
    }

    std::vector<float> run(const std::vector<ggml_fp16_t> & values) {
        require(values.size() == v_data.size(), "V extent");
        ggml_backend_tensor_set(v, values.data(), 0, values.size()*sizeof(ggml_fp16_t));
        std::vector<float> result(size_t(dim)*heads*queries, std::numeric_limits<float>::quiet_NaN());
        ggml_backend_tensor_set(output, result.data(), 0, result.size()*sizeof(float));
        require(ggml_backend_graph_compute(backend, graph) == GGML_STATUS_SUCCESS, "attention graph compute");
        ggml_backend_synchronize(backend);
        ggml_backend_tensor_get(output, result.data(), 0, result.size()*sizeof(float));
        for (float x : result) require(std::isfinite(x), "unwritten/nonfinite attention output");
        return result;
    }

    // Independent FP64 oracle over the actual finite biased mask. Masked V is
    // never read here, so neither its zero sign nor its magnitude can affect it.
    std::vector<double> reference(const std::vector<ggml_fp16_t> & values) const {
        require(values.size() == v_data.size(), "reference V extent");
        std::vector<double> result(size_t(dim)*heads*queries), weights(keys);
        for (int t = 0; t < queries; ++t) for (int h = 0; h < heads; ++h) {
            const int kh = h/(heads/kv_heads);
            double maximum = -std::numeric_limits<double>::infinity();
            for (int row = 0; row < keys; ++row) {
                const auto mask_bits = mask_data[size_t(t)*keys+row];
                weights[row] = -std::numeric_limits<double>::infinity();
                if (mask_bits == ggml_fp16_t(0xfc00)) continue;
                double dot = 0;
                for (int i = 0; i < dim; ++i) dot += double(q_data[q_index(t,h,i)])*number(k_data[kv_index(row,kh,i)]);
                weights[row] = dot/16.0 + number(mask_bits);
                maximum = std::max(maximum, weights[row]);
            }
            require(std::isfinite(maximum), "all-masked/nonfinite query");
            double sum = 0;
            for (int row = 0; row < keys; ++row) {
                weights[row] = std::exp(weights[row]-maximum);
                sum += weights[row];
            }
            require(sum > 0 && std::isfinite(sum), "invalid softmax normalizer");
            for (int i = 0; i < dim; ++i) {
                double value = 0;
                for (int row = 0; row < keys; ++row)
                    if (mask_data[size_t(t)*keys+row] != ggml_fp16_t(0xfc00))
                        value += weights[row]*number(values[kv_index(row,kh,i)]);
                result[out_index(t,h,i)] = value/sum;
            }
        }
        return result;
    }

    bool same(const char * name, const std::vector<float> & actual, const std::vector<float> & expected, int first = 0) const {
        require(actual.size() == expected.size(), "output extent");
        require(first >= 0 && first < queries, "empty comparison scope");
        comparison c;
        for (size_t i = size_t(first)*heads*dim; i < actual.size(); ++i)
            c.add(actual[i], expected[i], std::memcmp(&actual[i], &expected[i], sizeof(float)) != 0, i, int(i/(heads*dim)));
        const bool pass = c.changed == 0;
        print(name,c,pass,first);
        return pass;
    }

    bool correct(const char * name, const std::vector<float> & actual, const std::vector<double> & expected) const {
        require(actual.size() == expected.size(), "reference extent");
        comparison c;
        for (size_t i = 0; i < actual.size(); ++i) c.add(actual[i], expected[i], actual[i] != expected[i], i, int(i/(heads*dim)));
        // Keep ordinary upstream FA NMSE acceptance, with an absolute bound
        // for concentrated errors. This tolerance never applies to signed-zero
        // invariance or A/A; both comparisons above require exact bytes.
        const bool pass = c.reference2 > 0 && c.nmse() <= 5e-4 && c.maximum <= 2e-3;
        print(name,c,pass);
        return pass;
    }

    void print(const char * name, const comparison & c, bool pass, int first = 0) const {
        std::printf("FATTN_MASKED_ZERO T=%d ratio=%d layout=%s witness=%d scope=%d..%d check=%s elements=%zu changed=%zu percent=%.9f numeric=%zu first_query=%d nmse=%.9g max_abs=%.9g worst=%zu got=%a want=%a %s\n",
            queries,heads/kv_heads,interleaved?"interleaved":"contiguous",witness,first,queries-1,name,c.count,c.changed,
            100.0*c.changed/c.count,c.numeric,c.first_query,c.nmse(),c.maximum,c.worst,c.got,c.want,pass?"PASS":"FAIL");
    }

    bool test() {
        bool pass = true;
        const auto expected = reference(v_data);
        const auto baseline = run(v_data);
        pass &= correct("independent-reference",baseline,expected);
        pass &= same("baseline-AA",run(v_data),baseline);
        for (int pattern = 0; pattern < 3; ++pattern) {
            auto changed = v_data;
            size_t signs = 0;
            const int begin = asymmetric ? 23 : queries;
            const int end = asymmetric ? 24 : (pattern == 2 ? keys : queries+4);
            for (int h = 0; h < kv_heads; ++h) for (int row = begin; row < end; ++row) for (int i = 0; i < dim; ++i) {
                // Construct the bits directly: 0.0f*negative would create an
                // uncontrolled mixed-sign baseline and weaken the experiment.
                bool negative = true;
                if (asymmetric) negative = pattern == 0 || ((h+i+(pattern == 2 ? i/128 : 0))&1);
                else if (pattern == 1) negative = (h+row+i)&1;
                changed[kv_index(row,h,i)] = ggml_fp16_t(negative ? 0x8000 : 0x0000);
                signs += negative;
            }
            require(signs > 0, "empty signed-zero control");
            for (int h = 0; h < kv_heads; ++h) for (int row = 0; row < keys; ++row) for (int i = 0; i < dim; ++i) {
                const size_t index = kv_index(row,h,i);
                if (changed[index] == v_data[index]) continue;
                require((uint16_t(changed[index]) & 0x7fff) == 0 && (uint16_t(v_data[index]) & 0x7fff) == 0,
                        "perturbation changed V magnitude");
                for (int t = first_protected_query(); t < queries; ++t)
                    require(mask_data[size_t(t)*keys+row] == ggml_fp16_t(0xfc00), "perturbation touched a visible V");
            }
            require(reference(changed) == expected, "signed-zero scalar oracle changed");
            const auto result = run(changed);
            const char * causal_names[] = {"near-tail-negative","near-tail-checker","full-tail-negative"};
            const char * sparse_names[] = {"witness-negative","witness-checker","feature-bank-checker"};
            pass &= same(asymmetric?sparse_names[pattern]:causal_names[pattern],result,baseline,first_protected_query());
            pass &= same("signed-zero-AA",run(changed),result);
            pass &= correct("signed-zero-reference",result,expected);
            pass &= same("restore-positive-zero",run(v_data),baseline);
        }
        if (asymmetric) {
            auto finite = v_data;
            for (int h = 0; h < kv_heads; ++h) for (int i = 0; i < dim; ++i)
                finite[kv_index(23,h,i)] = ggml_fp32_to_fp16(0.5f*noise(3000000+(size_t(h)*keys+23)*dim+i));
            const auto result = run(finite);
            bool witness_changed = false;
            for (int h = 0; h < heads; ++h) for (int i = 0; i < dim; ++i)
                witness_changed |= result[out_index(witness,h,i)] != baseline[out_index(witness,h,i)];
            require(witness_changed, "finite witness control did not change visible output");
            pass &= same("masked-finite-witness",result,baseline,first_protected_query());
            pass &= correct("finite-witness-reference",result,reference(finite));
            pass &= same("finite-witness-AA",run(finite),result);
            pass &= same("restore-finite-witness",run(v_data),baseline);
        }
        // A visible mutation must change the real operator, and the independent
        // oracle must agree. Merely returning the baseline cannot pass this.
        auto visible = v_data;
        for (int h = 0; h < kv_heads; ++h) {
            const auto index = kv_index(0,h,0);
            visible[index] = ggml_fp32_to_fp16(float(number(visible[index])+1.0));
        }
        const auto positive_expected = reference(visible);
        require(positive_expected != expected, "visible positive oracle did not change");
        const auto positive = run(visible);
        require(positive != baseline, "visible positive control did not change output");
        pass &= correct("visible-positive-reference",positive,positive_expected);
        pass &= same("visible-positive-AA",run(visible),positive);
        pass &= same("restore-visible-positive",run(v_data),baseline);
        return pass;
    }
};

int main(int argc, char ** argv) {
    std::setvbuf(stdout,nullptr,_IONBF,0);
    const bool cpu = argc == 2 && std::strcmp(argv[1],"--cpu") == 0;
    if (argc != 1 && !cpu) {
        std::fprintf(stderr,"usage: test-fattn-masked-zero [--cpu]\n");
        return 2;
    }
    try {
        ggml_backend_load_all();
        auto * selected = ggml_backend_init_by_name(cpu?"CPU":"ROCm0",nullptr);
        require(selected,"required backend unavailable");
        std::unique_ptr<ggml_backend,decltype(&ggml_backend_free)> backend(selected,ggml_backend_free);
        require(cpu || std::string(ggml_backend_name(selected)).rfind("ROCm",0) == 0,"ROCm backend required");
        bool pass = true;
        int cases = 0;
        for (bool interleaved : {false,true}) {
            for (int count : {1,4,23,27}) {
                fixture f(selected,count,8,interleaved);
                pass &= f.test();
                ++cases;
            }
            for (int count : {4,23}) {
                fixture f(selected,count,12,interleaved);
                pass &= f.test();
                ++cases;
            }
            for (int ratio : {8,12}) for (int count : {23,24}) for (int witness : {0,16}) {
                fixture f(selected,count,ratio,interleaved,witness);
                pass &= f.test();
                ++cases;
            }
        }
        require(cases == 28,"case count changed");
        std::printf("FATTN_MASKED_ZERO_SUMMARY cases=28 patterns=3 mode=%s %s\n",
                    cpu?"CPU-reference-only":"ROCm-direct",pass?"PASS":"FAIL");
        return pass?0:1;
    } catch (const std::exception & e) {
        std::fprintf(stderr,"FAIL %s\n",e.what());
        return 2;
    }
}
