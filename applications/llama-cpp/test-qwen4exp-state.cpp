#include "arg.h"
#include "common.h"
#include "llama.h"
#include "llama-ext.h"

#include <chrono>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <stdexcept>
#include <string>
#include <vector>

// Hardware acceptance fixture, not an image-build smoke. Use the managed
// Flash-Next GGUF, F16 KV, direct embedding reader and the normal ROCm policy.
// The default also covers our compact QSA graph's causal-mode transitions.
// --state-smoke isolates clear/restore without that transition or speculation.
// --feature-capture isolates Flash-Next layer-input extraction without a draft.
// --ple-graph checks the managed Flash-Next graph without decoding.
// Keep this usable with unpatched upstream as well as the downstream stack.
static void require(bool ok, const char * message) {
    if (!ok) throw std::runtime_error(message);
}

static std::vector<float> decode(llama_context * ctx, llama_pos pos, int count) {
    auto batch = llama_batch_init(count, 0, 1);
    for (int i = 0; i < count; ++i) {
        // Avoid version-specific common helpers when comparing source pins.
        batch.token[i] = 100 + (pos + i) % 97;
        batch.pos[i] = pos + i;
        batch.n_seq_id[i] = 1;
        batch.seq_id[i][0] = 0;
        batch.logits[i] = i == count - 1;
        ++batch.n_tokens;
    }
    const int rc = llama_decode(ctx, batch);
    llama_batch_free(batch);
    require(rc == 0, "decode failed");
    const int size = llama_vocab_n_tokens(llama_model_get_vocab(llama_get_model(ctx)));
    const float * logits = llama_get_logits_ith(ctx, -1);
    require(logits != nullptr, "missing logits");
    std::vector<float> result(logits, logits + size);
    for (float value : result) require(std::isfinite(value), "non-finite logits");
    return result;
}

static bool compare(const char * name, const std::vector<float> & want, const std::vector<float> & got) {
    require(want.size() == got.size(), "logit size mismatch");
    double error = 0, magnitude = 0;
    size_t top_want = 0, top_got = 0;
    for (size_t i = 0; i < want.size(); ++i) {
        const double delta = double(want[i]) - got[i];
        error += delta * delta;
        magnitude += double(want[i]) * want[i];
        if (want[i] > want[top_want]) top_want = i;
        if (got[i] > got[top_got]) top_got = i;
    }
    const double nmse = error / (magnitude ? magnitude : 1);
    const bool pass = nmse <= 1e-6 && top_want == top_got;
    std::printf("%s nmse=%.9g top=%zu/%zu %s\n", name, nmse, top_want, top_got, pass ? "PASS" : "FAIL");
    return pass;
}

// Asking for the DFlash2 layer inputs must preserve target arithmetic.
// Keep the 292-token graph above the HC injection threshold, then
// exercise the two smaller splits. Check dispatch separately.
static void check_feature_capture(llama_context * ctx) {
    constexpr uint32_t layers[] = {6, 16, 26, 36, 46};
    const auto * model = llama_get_model(ctx);
    const int width = llama_model_n_embd(model);
    require(width == 2560 && llama_model_n_layer(model) == 48, "requires the reviewed Flash-Next target");
    require(llama_n_ubatch(ctx) >= 292 && llama_n_batch(ctx) >= 292, "capture batch would be split");
    const char * fast = std::getenv("PARACETAMOL_QWEN4EXP_QSA_GRAPH");
    require(fast && std::strcmp(fast, "1") == 0, "capture test requires the managed fast graph");

    auto run = [&](bool capture) {
        llama_synchronize(ctx);
        llama_memory_clear(llama_get_memory(ctx), true);
        for (auto layer : layers) llama_set_embeddings_layer_inp(ctx, layer, capture);
        std::vector<float> logits;
        int pos = 0;
        for (int count : {292, 90, 4}) {
            const auto row = decode(ctx, pos, count);
            logits.insert(logits.end(), row.begin(), row.end());
            pos += count;
            if (!capture) continue;
            for (auto layer : layers) {
                const float * data = llama_get_embeddings_layer_inp(ctx, layer);
                require(data != nullptr, "missing layer input");
                for (int i = 0; i < count; ++i) {
                    bool nonzero = false;
                    for (int j = 0; j < width; ++j) {
                        const float value = data[i*width + j];
                        require(std::isfinite(value), "non-finite layer input");
                        nonzero |= value != 0;
                    }
                    require(nonzero, "empty layer input row");
                }
            }
        }
        return logits;
    };
    const auto reference = run(false);
    auto check = [&](const char * name, bool capture) {
        const auto got = run(capture);
        require(got.size() == reference.size(), "capture logit count changed");
        size_t changed = 0;
        for (size_t i = 0; i < got.size(); ++i)
            changed += std::memcmp(&got[i], &reference[i], sizeof(float)) != 0;
        std::printf("feature-capture %s changed=%zu/%zu\n", name, changed, got.size());
        require(changed == 0, "target logits changed");
    };
    check("repeat", false);
    check("enabled", true);
    check("disabled", false);
    std::puts("PASS Qwen4exp feature capture, layers=5 batches=292+90+4");
}

// Inspect the model's graph, not a reconstruction of the policy in a fixture.
// The bulk matcher can only fire on the im2col branch. Short batches use that
// branch for the MMVF reduction order even with the bulk matcher disabled.
static void check_ple_graph(llama_context * ctx) {
    const char * fast = std::getenv("PARACETAMOL_QWEN4EXP_QSA_GRAPH");
    const char * conv = std::getenv("PARACETAMOL_QWEN4EXP_PLE_CONV");
    const bool bulk = !conv || std::strcmp(conv, "0") != 0;
    require(fast && std::strcmp(fast, "1") == 0, "PLE test requires the managed fast graph");
    require(llama_n_seq_max(ctx) == 4 && llama_n_ubatch(ctx) >= 1024, "PLE test requires four slots and a 1K ubatch");
    for (int seqs : {1, 4}) for (int tokens : {1, 4, 8, 9, 211, 255, 256}) {
        auto * graph = llama_graph_reserve(ctx, tokens*seqs, seqs, seqs);
        require(graph, "could not reserve PLE graph");
        int found = 0;
        for (int i = 0; i < ggml_graph_n_nodes(graph); ++i) {
            const auto * node = ggml_graph_node(graph, i);
            if (node->op != GGML_OP_IM2COL && node->op != GGML_OP_CONV_2D_DW) continue;
            const auto * history = node->src[1]->view_src;
            if (!history || std::strcmp(history->name, "qwen4exp_ple_history") != 0) continue;
            require(history->type == GGML_TYPE_F32 && history->ne[0] == tokens + 9 &&
                    history->ne[1] == 10240 && history->ne[2] == seqs, "unexpected Flash-Next PLE geometry");
            ++found;
            std::printf("PLE_GRAPH sequences=%d tokens_per_sequence=%d op=%s\n", seqs, tokens, ggml_op_name(node->op));
            const bool matmul = tokens <= 8 || (bulk && seqs == 1 && tokens == 256);
            require(node->op == (matmul ? GGML_OP_IM2COL : GGML_OP_CONV_2D_DW), "wrong PLE graph");
        }
        require(found == 1, "expected exactly one Flash-Next PLE convolution");
    }
    std::puts("PASS Flash-Next PLE graph, 14 shapes");
}

int main(int argc, char ** argv) {
    std::setvbuf(stdout, nullptr, _IONBF, 0);
    const auto start = std::chrono::steady_clock::now();
    try {
        bool smoke = false;
        bool capture = false;
        bool ple_graph = false;
        std::vector<char *> args = {argv[0]};
        for (int i = 1; i < argc; ++i) {
            if (std::strcmp(argv[i], "--state-smoke") == 0) smoke = true;
            else if (std::strcmp(argv[i], "--feature-capture") == 0) capture = true;
            else if (std::strcmp(argv[i], "--ple-graph") == 0) ple_graph = true;
            else args.push_back(argv[i]);
        }
        require(smoke + capture + ple_graph <= 1, "choose only one probe mode");
        args.push_back(nullptr);
        for (const char * key : {"PARACETAMOL_QWEN4EXP_QSA_GRAPH", "PARACETAMOL_QWEN4EXP_QSA_KERNEL",
                                "GGML_CUDA_DISABLE_GRAPHS",
                                "LLAMA_GRAPH_REUSE_DISABLE"}) {
            const char * value = std::getenv(key);
            std::printf("%s=%s\n", key, value ? value : "unset");
        }
        common_params params;
        params.n_ctx = 8192;
        params.n_batch = params.n_ubatch = 2048;
        params.n_parallel = ple_graph ? 4 : 1;
        params.kv_unified = ple_graph;
        params.cache_type_k = params.cache_type_v = GGML_TYPE_F16;
        common_init();
        // Compile against the exact source under test. common_params is not a
        // stable ABI, even between upstream and a patched build of one commit.
        if (!common_params_parse((int) args.size() - 1, args.data(), params, LLAMA_EXAMPLE_CLI)) return 1;
        if (ple_graph) {
            require(params.n_parallel == 4 && params.kv_unified, "PLE test requires four unified slots");
            params.warmup = false;
        }
        llama_backend_init();
        auto instance = common_init_from_params(params);
        require(instance && instance->context(), "model initialization failed");
        auto * ctx = instance->context();
        char arch[64] = {};
        llama_model_meta_val_str(instance->model(), "general.architecture", arch, sizeof(arch));
        require(std::string(arch) == "qwen4exp", "requires Qwen4exp model");
        if (capture || ple_graph) {
            if (capture) check_feature_capture(ctx);
            else check_ple_graph(ctx);
            instance.reset();
            llama_backend_free();
            return 0;
        }
        const auto loaded = std::chrono::steady_clock::now();
        std::printf("state test mode=%s load_seconds=%.3f\n", smoke ? "smoke" : "full",
                    std::chrono::duration<double>(loaded - start).count());
        for (int pos = 0; pos < 4096; pos += 2048) decode(ctx, pos, 2048);
        decode(ctx, 4096, 1); // exercise sparse decode after the populated prefix
        decode(ctx, 4097, 1); // reuse the graph and upstream pooled-key state
        std::vector<uint8_t> state(llama_state_seq_get_size(ctx, 0));
        require(llama_state_seq_get_data(ctx, state.data(), state.size(), 0) == state.size(), "save failed");
        const auto expected = decode(ctx, 4098, 1);
        const auto restore = [&]() {
            require(llama_state_seq_set_data(ctx, state.data(), state.size(), 0) == state.size(), "restore failed");
        };
        bool pass = true;
        restore();
        pass &= compare("restore", expected, decode(ctx, 4098, 1));
        if (!smoke) {
            llama_set_causal_attn(ctx, false);
            restore();
            decode(ctx, 4098, 2);
            llama_set_causal_attn(ctx, true);
            restore();
            pass &= compare("causal-restore", expected, decode(ctx, 4098, 1));
        }
        for (int i = 0; i < (smoke ? 3 : 1); ++i) {
            llama_synchronize(ctx);
            llama_memory_clear(llama_get_memory(ctx), true);
            restore();
            pass &= compare("clear-restore", expected, decode(ctx, 4098, 1));
        }
        const auto finished = std::chrono::steady_clock::now();
        std::printf("%s populated Qwen4exp state test, test_seconds=%.3f total_seconds=%.3f\n",
                    pass ? "PASS" : "FAIL", std::chrono::duration<double>(finished - loaded).count(),
                    std::chrono::duration<double>(finished - start).count());
        instance.reset();
        llama_backend_free();
        return pass ? 0 : 1;
    } catch (const std::exception & e) {
        std::fprintf(stderr, "FAIL %s\n", e.what());
        return 1;
    }
}
