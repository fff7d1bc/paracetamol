// Diagnostic translation unit: reuse the exact pinned operator graphs,
// numerical thresholds, sentinels and CPU comparison implementation. Never
// patch or rebuild a production library to add acceptance-only cases.
// The pinned test program is split by group. Include its matching sources in
// this diagnostic translation unit so the private graph classes and factory
// remain available without copying their implementations or numerical oracles.
#include "tests/test-backend-ops/common.cpp"
#include "tests/test-backend-ops/gemm.cpp"
#include "tests/test-backend-ops/conv.cpp"
#include "tests/test-backend-ops/attention.cpp"
#include "tests/test-backend-ops/recurrent.cpp"
#include "tests/test-backend-ops/fusion.cpp"
#include "tests/test-backend-ops/other.cpp"
#include "tests/test-backend-ops/example.cpp"
#define main upstream_backend_ops_main
#include "tests/test-backend-ops/main.cpp"
#undef main

#include <map>
#include <stdexcept>

static void native_require(bool value, const char * message) {
    if (!value) throw std::runtime_error(message);
}

struct test_native_moe_skips : test_mul_mat_id {
    const int pattern; // 0=mixed skips, 1=all skipped, 2=repeated/skewed valid routes
    test_native_moe_skips(ggml_type type, bool broadcast, bool offset, int tokens, int route, int rows = 256)
        : test_mul_mat_id(type, GGML_TYPE_F32, 512, 10, broadcast, rows, tokens, 256,
                          0, offset, true), pattern(route) {}
    std::string op_desc(ggml_tensor *) override { return "NATIVE_MOE_SKIPS"; }
    std::string vars() override { return test_mul_mat_id::vars() + ",pattern=" + std::to_string(pattern); }
    bool run_whole_graph() override { return true; }
    ggml_tensor * build_graph(ggml_context * ctx) override {
        auto * out = test_mul_mat_id::build_graph(ctx);
        ggml_mul_mat_set_hint(out, GGML_HINT_SMALL_MOE_TILES);
        return out;
    }
    void initialize_tensors(ggml_context * ctx) override {
        // The upstream skip initializer poisons every result with NaN, so an
        // unwritten skipped row cannot accidentally agree with the CPU result.
        test_mul_mat_id::initialize_tensors(ctx);
        auto * ids = ggml_get_tensor(ctx, "ids");
        native_require(ids && ids->ne[0] == 512 + int(ids_offset), "ID backing extent changed");
        for (int64_t row = 0; row < n; ++row) {
            std::vector<int32_t> values(ids->ne[0], 511);
            for (int slot = 0; slot < n_used; ++slot) {
                const bool skipped = pattern == 1 || (pattern == 0 && (row + slot)%3 == 0);
                // Deliberately repeat expert 0, include the final expert and
                // concentrate rows unevenly across seam and tail descriptors.
                const int expert = slot < 5 ? 0 : (slot == 9 ? 511 : int((row*17 + slot)%512));
                values[slot + int(ids_offset)] = skipped ? -1 : expert;
            }
            ggml_backend_tensor_set(ids, values.data(), row*ids->nb[1], values.size()*sizeof(int32_t));
        }
    }
};

struct native_case {
    std::unique_ptr<test_case> test;
    std::string name;
};

struct test_native_gdn_prologue : test_gdn_prologue {
    explicit test_native_gdn_prologue(int tokens)
        : test_gdn_prologue(16, 3, tokens, 1, false, false, false) {}
    std::string op_desc(ggml_tensor *) override { return "NATIVE_GDN_PROLOGUE_BOUNDARY"; }
};

static std::string maintained_name(test_case * tc) {
    if (dynamic_cast<test_qsa_prefill *>(tc) || dynamic_cast<test_qsa_end_block *>(tc) ||
        dynamic_cast<test_qwen_ple_conv *>(tc) || dynamic_cast<test_qwen_gdn_decode *>(tc) ||
        dynamic_cast<test_qwen_hc_norm *>(tc) || dynamic_cast<test_qwen_hc_inject *>(tc) ||
        dynamic_cast<test_qwen_gdn_conv *>(tc) || dynamic_cast<test_qwen_moe_tiles *>(tc) ||
        dynamic_cast<test_qwen_moe_reduce *>(tc) || dynamic_cast<test_qwen_q8_group *>(tc) ||
        dynamic_cast<test_qwen_q8_matvec *>(tc) || dynamic_cast<test_qwen_q8_epilogue *>(tc)) {
        return tc->op_desc(nullptr);
    }
    return "";
}

static std::string gdn_name(test_case * tc) {
    if (dynamic_cast<test_gdn_prologue *>(tc)) return "GDN_PROLOGUE";
    if (dynamic_cast<test_gated_delta_net_cache_fusion *>(tc)) return "GATED_DELTA_NET_CACHE_FUSION";
    if (dynamic_cast<test_gated_delta_net_replay *>(tc)) return "GATED_DELTA_NET_REPLAY";
    if (dynamic_cast<test_gated_delta_net *>(tc)) return "GATED_DELTA_NET";
    return "";
}

static std::vector<native_case> native_cases(const std::string & suite) {
    std::vector<native_case> selected;
    std::map<std::string, size_t> counts;
    for (auto & tc : make_test_cases_eval()) {
        std::string name = suite == "maintained" ? maintained_name(tc.get()) :
            suite == "gdn" ? gdn_name(tc.get()) :
            suite == "gdn-prologue" && dynamic_cast<test_gdn_prologue *>(tc.get()) ? "GDN_PROLOGUE" : "";
        if (name.empty()) continue;
        ++counts[name];
        selected.push_back({std::move(tc), name});
    }
    if (suite == "maintained") {
        // Independently enumerated from the pinned construction loops. This
        // includes all three explicitly unsupported layouts, never a count
        // copied from a successful GPU summary that omits unsupported cases.
        const std::map<std::string, size_t> expected = {
            {"QSA_ORDER",9}, {"QSA_INTERSECTION",7}, {"QSA_END_BLOCK",4},
            {"QSA_PREFILL",10}, {"QSA_DECODE",5}, {"QSA_MASKLESS",7},
            {"QWEN_GDN_DECODE",380}, {"QWEN_HC_NORM",23}, {"QWEN_HC_GATE_NORM",7},
            {"QWEN_HC_INJECT",10}, {"QWEN_HC_GATE_INJECT",6},
            {"QWEN_GDN_CONV",9}, {"QWEN_GDN_CONV_MUTATION",1},
            {"QWEN_PLE_CONV",14}, {"QWEN_PLE_CONV_MUTATION",1},
            {"QWEN_MOE_TILES",26}, {"QWEN_MOE_REDUCE",6},
            {"QWEN_Q8_GROUP",12}, {"QWEN_Q8_MMV",26},
        };
        native_require(counts == expected, "maintained source manifest changed; deliberate review required");
    } else if (suite == "gdn") {
        // Upstream adds 3 BF16 recurrence, 3 BF16 replay and 2 BF16
        // prologue cases to the preserved 98/17/10 F32 cases. Cache fusion
        // retains its nine cases; the six boundary probes are appended below.
        const std::map<std::string, size_t> expected = {
            {"GATED_DELTA_NET", 101}, {"GATED_DELTA_NET_CACHE_FUSION", 9},
            {"GATED_DELTA_NET_REPLAY", 20}, {"GDN_PROLOGUE", 12},
        };
        native_require(counts == expected, "GDN source manifest changed; deliberate review required");
    } else if (suite == "gdn-prologue") {
        native_require(counts.size() == 1 && counts.at("GDN_PROLOGUE") == 12,
                       "GDN prologue source manifest changed");
    } else if (suite == "moe") {
        for (auto type : {GGML_TYPE_Q4_K, GGML_TYPE_Q5_1, GGML_TYPE_Q8_0}) {
            for (bool broadcast : {false,true}) for (bool offset : {false,true}) {
                for (int tokens : {17,256,257}) for (int pattern : {0,1,2}) {
                    selected.push_back({std::make_unique<test_native_moe_skips>(type, broadcast, offset, tokens, pattern), "NATIVE_MOE_SKIPS"});
                }
                selected.push_back({std::make_unique<test_native_moe_skips>(type, broadcast, offset, 257, 0, 129), "NATIVE_MOE_SKIPS"});
            }
        }
        native_require(selected.size() == 120, "MoE diagnostic manifest changed");
    }
    if (suite == "gdn" || suite == "gdn-prologue") {
        // On gfx1151 select_gdn_mma_path declines T<2048, so the
        // prologue and tiled guards can overlap for T=16..2047. Eligibility
        // alone does not guarantee fusion. Keep both edges and short tails.
        // Removing the !prologue guard must fail this suite on the target.
        for (int tokens : {15,16,17,32,2047,2048}) {
            selected.push_back({std::make_unique<test_native_gdn_prologue>(tokens), "NATIVE_GDN_PROLOGUE_BOUNDARY"});
        }
    }
    native_require(!selected.empty(), "empty native selection");
    return selected;
}

static bool expected_unsupported(const native_case & entry) {
    const std::string id = entry.name + "(" + entry.test->vars() + ")";
    static const std::set<std::string> allowed = {
        // The pinned ROCm backend requires equal Q and K strides. Upstream
        // constructs these CPU-reference layouts with just one input strided.
        "GATED_DELTA_NET(type=f32,head_count=2,head_size=128,n_seq_tokens=4,n_seqs=2,v_repeat=2,permuted=0,kda=0,correlated=0,padded_v=0,padded_q=1,permuted_k=0)",
        "GATED_DELTA_NET(type=f32,head_count=2,head_size=128,n_seq_tokens=4,n_seqs=2,v_repeat=2,permuted=0,kda=0,correlated=0,padded_v=0,padded_q=0,permuted_k=1)",
        "GATED_DELTA_NET(type=f32,head_count=2,head_size=128,n_seq_tokens=65,n_seqs=2,v_repeat=2,permuted=0,kda=0,correlated=0,padded_v=0,padded_q=1,permuted_k=0)",
        "GATED_DELTA_NET(type=f32,head_count=2,head_size=128,n_seq_tokens=65,n_seqs=2,v_repeat=2,permuted=0,kda=0,correlated=0,padded_v=0,padded_q=0,permuted_k=1)",
        "QSA_INTERSECTION(dim=256,queries=2,keys=4096,selected=257,streams=1,ratio=4,interleaved=1,poison=1)",
        "QSA_MASKLESS(dim=256,queries=2,keys=4096,selected=2051,streams=1,ratio=4,interleaved=1,poison=1,duplicates=0,empty=0)",
        "QWEN_GDN_CONV(channels=513,tokens=256,slots=1,extra_reader=0,mutate_state=0)",
    };
    return allowed.count(id) != 0;
}

int main(int argc, char ** argv) {
    std::setvbuf(stdout, nullptr, _IONBF, 0);
    try {
        std::string suite;
        bool list = false;
        for (int i = 1; i < argc; ++i) {
            if (std::string(argv[i]) == "--suite" && suite.empty() && i+1 < argc) suite = argv[++i];
            else if (std::string(argv[i]) == "--list" && !list) list = true;
            else throw std::runtime_error("usage: test-native-backend-ops --suite maintained|gdn|gdn-prologue|moe [--list]");
        }
        native_require(suite == "maintained" || suite == "gdn" || suite == "gdn-prologue" || suite == "moe", "explicit native suite required");
        auto cases = native_cases(suite);
        std::set<std::string> rejected;
        for (auto & entry : cases) {
            if (expected_unsupported(entry)) rejected.insert(entry.name + "(" + entry.test->vars() + ")");
        }
        const size_t expected = suite == "maintained" ? 3 : suite == "gdn" ? 4 : 0;
        native_require(rejected.size() == expected, "expected unsupported layout missing");
        if (list) {
            for (auto & entry : cases) std::printf("%s(%s) expected=%s\n", entry.name.c_str(), entry.test->vars().c_str(),
                expected_unsupported(entry) ? "NOT_SUPPORTED" : "OK");
            std::printf("NATIVE_MANIFEST suite=%s cases=%zu\n", suite.c_str(), cases.size());
            return 0;
        }
        ggml_backend_load_all();
        ggml_backend_ptr backend(ggml_backend_init_by_name("ROCm0", nullptr));
        ggml_backend_ptr cpu(ggml_backend_init_by_type(GGML_BACKEND_DEVICE_TYPE_CPU, nullptr));
        native_require(backend && cpu, "ROCm0 and CPU reference required");
        using reference_fn = void (*)(ggml_backend_t, bool);
        auto * reg = ggml_backend_dev_backend_reg(ggml_backend_get_device(cpu.get()));
        auto * use_reference = reinterpret_cast<reference_fn>(ggml_backend_reg_get_proc_address(reg, "ggml_backend_cpu_set_use_ref"));
        native_require(use_reference != nullptr, "CPU reference implementation required");
        use_reference(cpu.get(), true);
        auto printer = create_printer(CONSOLE);
        size_t passed = 0, unsupported = 0, failed = 0;
        for (auto & entry : cases) {
            const auto status = entry.test->eval(backend.get(), cpu.get(), nullptr, printer.get());
            if (expected_unsupported(entry)) {
                if (status == test_status_t::NOT_SUPPORTED) ++unsupported;
                else ++failed;
            } else if (status == test_status_t::OK) ++passed;
            else ++failed; // Both unexpected NOT_SUPPORTED and SKIPPED fail.
        }
        native_require(unsupported == expected, "unexpected unsupported layout count");
        std::printf("NATIVE_SUMMARY suite=%s cases=%zu passed=%zu expected-unsupported=%zu failed=%zu %s\n",
                    suite.c_str(), cases.size(), passed, unsupported, failed, failed ? "FAIL" : "PASS");
        ggml_quantize_free();
        return failed ? 1 : 0;
    } catch (const std::exception & error) {
        std::fprintf(stderr, "FAIL native manifest: %s\n", error.what());
        return 1;
    }
}
