#include "llama-graph.h"
#include "llama-memory-hybrid-idx.h"
#include "llama-model.h"
#include "ggml-alloc.h"
#include "ggml-backend.h"
#include "ggml-cpu.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <memory>
#include <numeric>
#include <stdexcept>
#include <string>
#include <vector>

// Diagnostic only: actual hybrid constructor/input builder/build_rs, no model
// weights or inference. GPU mode puts all persistent recurrent state and graph
// allocations on ROCm0; --cpu remains a separate oracle, never GPU acceptance.
static void require(bool ok, const char * message) {
    if (!ok) throw std::runtime_error(message);
}

using words = std::vector<uint32_t>;

static uint32_t bits(float value) {
    uint32_t result;
    std::memcpy(&result, &value, sizeof(result));
    return result;
}

static float number(uint32_t value) {
    float result;
    std::memcpy(&result, &value, sizeof(result));
    return result;
}

static words read(ggml_tensor * tensor) {
    require(tensor && ggml_is_contiguous(tensor) && ggml_nbytes(tensor)%4 == 0, "word-readable tensor");
    words result(ggml_nbytes(tensor)/4);
    ggml_backend_tensor_get(tensor, result.data(), 0, ggml_nbytes(tensor));
    return result;
}

static void write(ggml_tensor * tensor, const words & values) {
    require(values.size()*4 == ggml_nbytes(tensor), "tensor write extent");
    ggml_backend_tensor_set(tensor, values.data(), 0, ggml_nbytes(tensor));
}

static llama_ubatch batch(std::vector<int> ids, std::vector<int> positions) {
    require(ids.size() == positions.size(), "batch shape");
    llama_ubatch result{};
    result.b_equal_seqs = true;
    result.n_seq_tokens = 1;
    result.n_tokens = result.n_seqs = ids.size();
    result.n_pos = 1;
    result.data = std::make_shared<llama_ubatch::data_t>();
    auto & data = *result.data;
    data.token.assign(ids.size(), 1);
    data.pos.assign(positions.begin(), positions.end());
    data.n_seq_id.assign(ids.size(), 1);
    data.seq_id_data.assign(ids.begin(), ids.end());
    for (size_t i = 0; i < ids.size(); ++i) data.seq_id.push_back(&data.seq_id_data[i]);
    data.seq_id_unq = data.seq_id_data;
    std::sort(data.seq_id_unq.begin(), data.seq_id_unq.end());
    data.seq_id_unq.erase(std::unique(data.seq_id_unq.begin(), data.seq_id_unq.end()), data.seq_id_unq.end());
    result.n_seqs_unq = data.seq_id_unq.size();
    result.token = data.token.data();
    result.pos = data.pos.data();
    result.n_seq_id = data.n_seq_id.data();
    result.seq_id = data.seq_id.data();
    result.seq_id_unq = data.seq_id_unq.data();
    return result;
}

struct fixture {
    static constexpr int kv_size = 256;
    std::unique_ptr<llama_model> model;
    std::unique_ptr<llama_memory_hybrid_idx> memory;
    ggml_backend_t backend;
    ggml_backend_t cpu;
    bool baseline;
    bool gpu;
    ggml_context * device_context = nullptr;
    ggml_backend_buffer_t device_allocation = nullptr;
    size_t graphs = 0, poisoned = 0, empty = 0, extra = 0;

    fixture(ggml_backend_t selected, ggml_backend_t cpu_backend, bool old, bool on_gpu)
        : backend(selected), cpu(cpu_backend), baseline(old), gpu(on_gpu) {
        model.reset(llama_model_create(LLM_ARCH_QWEN4EXP, llama_model_default_params()));
        require(model && llama_model_is_hybrid(model.get()), "real Qwen4exp hybrid architecture");
        auto & hp = model->hparams;
        hp = {};
        hp.n_layer_all = 2;
        hp.n_embd = 8;
        hp.n_embd_head_k_full = hp.n_embd_head_v_full = 4;
        hp.n_head_arr.fill(1);
        hp.n_head_kv_arr.fill(1);
        std::iota(hp.kv_source_impl.begin(), hp.kv_source_impl.end(), 0);
        hp.ssm_d_conv = 3;
        hp.ssm_d_inner = 8;
        hp.ssm_d_state = 4;
        hp.ssm_n_group = 1;
        hp.ssm_dt_rank = 2;
        hp.is_recr_impl[0] = 1;
        hp.indexer_head_size = 4;
        hp.indexer_kpool = 4;
        hp.indexer_kpool_row = 2;
        hp.indexer_kpool_by_order = true;
        hp.is_ple_impl.set(0);
        hp.ple_n_heads = 1;
        hp.ple_conv_kernel = 2;
        hp.ple_ngram_size = 2;
        hp.dsv4_hc_mult = 2;
        model->layers.resize(2);

        // Capacity two also exercises moved extra-state snapshot planes. This
        // checks clear/copy ownership, not a model's rollback arithmetic.
        memory = std::make_unique<llama_memory_hybrid_idx>(*model, false,
            GGML_TYPE_F16, GGML_TYPE_F16, false, kv_size, 0, LLAMA_SWA_TYPE_NONE,
            GGML_TYPE_F32, GGML_TYPE_F32, 8, 4, 2, false, false, true,
            nullptr, nullptr, [](int32_t layer) { return layer == 1; });
        for (auto * tensor : states()) require(tensor != nullptr, "real R/S/PLE state");

        if (gpu) {
            // A weightless model has no device placement table. Keep its actual
            // cache tensors and metadata, replacing only their backing storage;
            // the production helper still receives the real recurrent cache.
            device_context = ggml_init({8*ggml_tensor_overhead(), nullptr, true});
            require(device_context != nullptr, "device state context");
            std::vector<ggml_tensor *> mirrors;
            for (auto * tensor : states()) mirrors.push_back(ggml_dup_tensor(device_context, tensor));
            device_allocation = ggml_backend_alloc_ctx_tensors(device_context, backend);
            require(device_allocation && !ggml_backend_buffer_is_host(device_allocation), "GPU state allocation required");
            for (size_t i = 0; i < mirrors.size(); ++i) {
                auto * tensor = states()[i];
                tensor->buffer = mirrors[i]->buffer;
                tensor->data = mirrors[i]->data;
                require(ggml_backend_buffer_get_type(tensor->buffer) == ggml_backend_get_default_buffer_type(backend),
                        "recurrent state must use selected GPU buffer");
            }
        }

        llm_graph_result views(16);
        for (auto * tensor : attention(views.get_ctx())) {
            auto values = read(tensor);
            for (size_t i = 0; i < values.size(); ++i) values[i] = 0x38003400 + uint32_t(i%16);
            write(tensor, values); // Nonzero finite F16 sentinels, never poison attention.
        }
    }

    ~fixture() {
        memory.reset();
        ggml_backend_buffer_free(device_allocation);
        ggml_free(device_context);
    }

    std::array<ggml_tensor *, 3> states() const {
        auto * recurrent = memory->get_mem_recr();
        return {recurrent->r_l.at(0), recurrent->s_l.at(0), recurrent->p_l.at(0)};
    }

    std::array<ggml_tensor *, 3> attention(ggml_context * context) const {
        llama_kv_cache::slot_info whole{};
        whole.s0 = whole.s1 = 0;
        auto * value = memory->get_mem_attn()->get_v(context, 1, kv_size, whole)->view_src;
        require(value != nullptr, "attention V backing");
        return {memory->get_mem_attn()->get_k_storage(1), value, memory->get_mem_idx()->get_k_storage(1)};
    }

    void seed_finite() {
        for (auto * tensor : states()) {
            auto values = read(tensor);
            for (size_t i = 0; i < values.size(); ++i) values[i] = bits((int(i%37) - 18)*0.125f);
            write(tensor, values);
        }
    }

    void run(const char * label, llama_ubatch ubatch, bool poison, bool must_clear) {
        require(memory->get_mem_recr()->prepare({ubatch}), "recurrent prepare");
        auto slots = memory->get_mem_attn()->prepare({ubatch});
        require(!slots.empty(), "attention prepare");
        llama_memory_hybrid_idx_context context(memory.get(), slots, slots, {ubatch});
        require(context.apply(), "hybrid context apply");
        const auto * recurrent = context.get_recr();
        const int zero = recurrent->get_rs_z();
        require((zero >= 0) == must_clear, "expected reset/no-reset lifecycle");
        empty += zero < 0;
        extra += recurrent->get_n_rs() - ubatch.n_seqs;

        // Poison only the actual reset row: a live sibling is never poisoned,
        // cleared or used to excuse nonfinite output. Test the real helper;
        // a hand-built FILL graph would not protect the production call path.
        if (poison) {
            require(zero >= 0, "poison requires a reset row");
            const std::array<uint32_t, 4> bad = {0x7fc12345, 0x7f800000, 0xff800000, 0xffc54321};
            for (auto * tensor : states()) {
                auto values = read(tensor);
                for (int64_t i = 0; i < tensor->ne[0]; ++i) values.at(zero*tensor->ne[0] + i) = bad[i%4];
                write(tensor, values);
            }
            ++poisoned;
        }

        llm_graph_result result(256);
        llm_graph_params params{};
        params.model = model.get();
        params.cparams.n_ctx = kv_size;
        params.cparams.n_ubatch = 4;
        params.cparams.causal_attn = true;
        params.ubatch = ubatch;
        params.mctx = &context;
        params.backend_cpu = cpu;
        params.res = &result;
        llm_graph_context graph(params);
        auto * input = graph.build_inp_mem_hybrid();
        std::vector<ggml_tensor *> outputs;
        for (auto * tensor : states()) {
            auto * output = graph.build_rs(input->get_recr(), tensor, tensor->ne[0], ubatch.n_seqs);
            ggml_set_output(output);
            outputs.push_back(output);
        }

        const auto protected_tensors = attention(graph.ctx0);
        std::vector<words> protected_before, before;
        for (auto * tensor : protected_tensors) protected_before.push_back(read(tensor));
        for (auto * tensor : states()) before.push_back(read(tensor));
        size_t fills = 0, scales = 0;
        for (int i = 0; i < ggml_graph_n_nodes(graph.gf); ++i) {
            const auto op = ggml_graph_node(graph.gf, i)->op;
            fills += op == GGML_OP_FILL;
            scales += op == GGML_OP_SCALE;
        }
        require(fills == 3 && scales == 0,
                "actual production build_rs clear operation");
        if (baseline) {
            // Recreate the retired arithmetic on the actual emitted clear
            // nodes, preserving their inputs, views, graph order and lifetime.
            // Use the public constructor for scale parameters instead of
            // assuming their private byte layout. Poison must fail the SAME
            // oracle as the candidate; a negative invocation never reports PASS.
            for (int i = 0; i < ggml_graph_n_nodes(graph.gf); ++i) {
                auto * node = ggml_graph_node(graph.gf, i);
                if (node->op != GGML_OP_FILL) continue;
                auto * old = ggml_scale_inplace(graph.ctx0, node->src[0], 0.0f);
                node->op = old->op;
                std::memcpy(node->op_params, old->op_params, sizeof(node->op_params));
            }
        }
        // Production input setters write through host pointers. Let the real
        // scheduler keep those inputs on CPU and copy them into the GPU split;
        // pin every computational node so host input ownership cannot silently
        // turn the clear/gather/copy arithmetic into CPU acceptance.
        ggml_backend_t backends[] = {backend, cpu};
        std::unique_ptr<ggml_backend_sched, decltype(&ggml_backend_sched_free)> scheduler(
            ggml_backend_sched_new(backends, nullptr, gpu ? 2 : 1, 2048, false, false), ggml_backend_sched_free);
        require(bool(scheduler), "scheduler creation");
        const auto computational = [](ggml_tensor * node) {
            return node->op != GGML_OP_NONE && node->op != GGML_OP_VIEW && node->op != GGML_OP_RESHAPE &&
                node->op != GGML_OP_PERMUTE && node->op != GGML_OP_TRANSPOSE;
        };
        for (int i = 0; i < ggml_graph_n_nodes(graph.gf); ++i) {
            auto * node = ggml_graph_node(graph.gf, i);
            require(ggml_backend_supports_op(backend, node), "selected backend operation unsupported");
            if (computational(node)) ggml_backend_sched_set_tensor_backend(scheduler.get(), node, backend);
        }
        require(ggml_backend_sched_alloc_graph(scheduler.get(), graph.gf), "scheduler graph allocation");
        for (int i = 0; i < ggml_graph_n_nodes(graph.gf); ++i) {
            auto * node = ggml_graph_node(graph.gf, i);
            if (computational(node)) {
                require(ggml_backend_sched_get_tensor_backend(scheduler.get(), node) == backend,
                        "scheduler assigned computation to CPU fallback");
            }
        }
        require(ggml_backend_buffer_is_host(input->get_recr()->s_copy->buffer), "production recurrent input must be host-backed");
        // Only recurrent inputs belong to this graph. Calling the hybrid
        // setter also writes unrelated attention inputs absent from the graph.
        input->get_recr()->set_input(&ubatch);
        // s_copy() consumes rollback indices: inspect the setter-populated input
        // instead of calling that accessor a second time for the host oracle.
        const auto source_words = read(input->get_recr()->s_copy);
        std::vector<int32_t> sources(source_words.size());
        std::memcpy(sources.data(), source_words.data(), source_words.size()*sizeof(uint32_t));
        require(sources.size() == recurrent->get_n_rs(), "copy input extent");
        std::vector<int32_t> snapshot_sources;
        if (input->get_recr()->s_copy_extra) {
            const auto snapshots = read(input->get_recr()->s_copy_extra);
            snapshot_sources.resize(snapshots.size());
            std::memcpy(snapshot_sources.data(), snapshots.data(), snapshots.size()*sizeof(uint32_t));
        }
        require(ggml_backend_sched_graph_compute(scheduler.get(), graph.gf) == GGML_STATUS_SUCCESS, "graph compute");
        ggml_backend_sched_synchronize(scheduler.get());

        for (size_t t = 0; t < states().size(); ++t) {
            auto * tensor = states()[t];
            const size_t width = tensor->ne[0];
            auto cleared = before[t];
            if (zero >= 0) std::fill_n(cleared.begin() + zero*width, width, bits(0.0f));
            auto expected = cleared;
            for (int32_t source : sources) require(source >= 0 && size_t(source + 1)*width <= cleared.size(), "copy source bounds");
            for (size_t row = ubatch.n_seqs; row < sources.size(); ++row) {
                require((recurrent->get_head() + row + 1)*width <= expected.size(), "copy destination bounds");
                std::copy_n(cleared.begin() + sources[row]*width, width,
                            expected.begin() + (recurrent->get_head() + row)*width);
            }
            const size_t extra_rows = sources.size() - ubatch.n_seqs;
            if (!snapshot_sources.empty()) {
                const size_t planes = tensor->ne[1]/recurrent->get_size() - 1;
                require(snapshot_sources.size() == planes*extra_rows, "snapshot copy input extent");
                for (size_t plane = 0; plane < planes; ++plane) for (size_t row = 0; row < extra_rows; ++row) {
                    const int32_t source = snapshot_sources[plane*extra_rows + row];
                    const size_t dest = (plane+1)*recurrent->get_size() + recurrent->get_head() + ubatch.n_seqs + row;
                    require(source >= 0 && size_t(source+1)*width <= cleared.size() &&
                            (dest+1)*width <= expected.size(), "snapshot copy bounds");
                    std::copy_n(cleared.begin() + source*width, width, expected.begin() + dest*width);
                }
            }
            const auto actual = read(tensor), output = read(outputs[t]);
            require(output.size() == ubatch.n_seqs*width, "gather output extent");
            for (size_t row = 0; row < ubatch.n_seqs; ++row) {
                for (size_t column = 0; column < width; ++column) {
                    const float got = number(output[row*width + column]);
                    require(std::isfinite(got) && got == number(cleared[sources[row]*width + column]),
                            "independent clear/gather reference");
                }
            }
            for (size_t i = 0; i < actual.size(); ++i) {
                bool reset = zero >= 0 && i/width == size_t(zero);
                for (size_t row = ubatch.n_seqs; row < sources.size(); ++row)
                    reset |= i/width == recurrent->get_head() + row && sources[row] == zero;
                if (reset) require(number(actual[i]) == number(expected[i]), "persistent clear/copy reference");
                else require(actual[i] == expected[i], "unowned row or extra-state copy changed");
            }
        }
        for (size_t i = 0; i < protected_tensors.size(); ++i)
            require(read(protected_tensors[i]) == protected_before[i], "attention/indexer payload changed");
        context.next();
        ++graphs;
        std::printf("PASS %s poison=%d rs_zero=%d n_rs=%u n_seq=%u attention=unchanged\n",
                    label, int(poison), zero, recurrent->get_n_rs(), ubatch.n_seqs);
    }
};

int main(int argc, char ** argv) {
    std::setvbuf(stdout, nullptr, _IONBF, 0);
    try {
        bool baseline = false, on_cpu = false;
        for (int i = 1; i < argc; ++i) {
            if (std::string(argv[i]) == "--negative-scale-zero" && !baseline) baseline = true;
            else if (std::string(argv[i]) == "--cpu" && !on_cpu) on_cpu = true;
            else throw std::runtime_error("usage: test-recurrent-state-clear [--cpu] [--negative-scale-zero]");
        }
        ggml_backend_load_all();
        std::unique_ptr<ggml_backend, decltype(&ggml_backend_free)> cpu(ggml_backend_cpu_init(), ggml_backend_free);
        require(bool(cpu), "direct CPU initialization");
        std::unique_ptr<ggml_backend, decltype(&ggml_backend_free)> gpu(
            on_cpu ? nullptr : ggml_backend_init_by_name("ROCm0", nullptr), ggml_backend_free);
        require(on_cpu || bool(gpu), "ROCm0 required; unavailable GPU is not a pass");
        auto * selected = on_cpu ? cpu.get() : gpu.get();
        std::printf("RECURRENT_STATE_CLEAR backend=%s mode=%s GPU-state=%d\n", ggml_backend_name(selected),
                    baseline ? "negative-scale-zero" : "candidate", !on_cpu);
        fixture test(selected, cpu.get(), baseline, !on_cpu);
        test.seed_finite();
        test.run("finite-new", batch({0, 1}, {0, 0}), false, true);
        test.seed_finite();
        test.run("finite-continuation", batch({0, 1}, {1, 1}), false, false);
        test.run("third-sequence", batch({2}, {0}), false, true);
        test.seed_finite();
        test.run("nonadjacent-extra-copy", batch({0, 2}, {2, 1}), false, false);
        require(test.memory->seq_rm(0, 0, -1), "remove old sequence");
        test.run("poison-reuse", batch({0, 1}, {0, 2}), true, true);
        test.memory->clear(false);
        test.run("poison-after-metadata-clear", batch({2, 3}, {0, 0}), true, true);
        require(test.graphs == 6 && test.poisoned == 2 && test.empty == 2 && test.extra == 2,
                "six-case lifecycle coverage changed");
        require(!baseline, "negative scale-by-zero control unexpectedly survived poisoned reset");
        std::printf("PASS recurrent-state-clear graphs=%zu poisoned-clears=%zu empty-clears=%zu extra-copy-rows=%zu attention=unchanged mode=%s\n",
                    test.graphs, test.poisoned, test.empty, test.extra, on_cpu ? "CPU-oracle" : "ROCm-required");
        return 0;
    } catch (const std::exception & error) {
        std::fprintf(stderr, "FAIL %s\n", error.what());
        return 1;
    }
}
