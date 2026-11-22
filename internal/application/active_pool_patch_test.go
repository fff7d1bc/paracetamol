package application

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

func nativeSource(t *testing.T, relative string) string {
	t.Helper()
	value, err := os.ReadFile("../../" + relative)
	if err != nil {
		t.Fatal(err)
	}
	return string(value)
}

func TestActivePoolPatchFrozenScope(t *testing.T) {
	patch := nativeSource(t, "applications/llama-cpp/qwen4exp-active-pools.patch")
	const digest = "0e0819b2cfc8e65159b9a256342a3bb3df8057001aeeb845aeaaa2277ab39b56"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(patch))); got != digest {
		t.Fatalf("frozen PR32247 first-commit digest = %s", got)
	}
	if !strings.HasPrefix(patch, "From 4161abc7209db6012fe2ab4badcaa49fa3e481ab ") ||
		strings.Count(patch, "diff --git ") != 1 ||
		!strings.Contains(patch, "diff --git a/src/llama-memory-hybrid-idx.cpp b/src/llama-memory-hybrid-idx.cpp") {
		t.Fatal("active-pool change must remain the exact single owning-file commit")
	}
	for _, forbidden := range []string{"TOP_K_ROWS", "TOPK_ROWS", "top_k_rows", "row_list", "row-list", "ggml-cuda/", "ggml-vulkan/"} {
		if strings.Contains(patch, forbidden) {
			t.Errorf("active-pool subset must not import attention/kernel extension %q", forbidden)
		}
	}
}

// The active-pool patch is deferred on this pin. Keep its reviewed bytes and
// fixture available for a deliberate rebase, but do not pretend the image
// build wires or qualifies them.
func TestActivePoolDeferredOnCurrentPin(t *testing.T) {
	containerfile := nativeSource(t, "Containerfile")
	allowlist := nativeSource(t, ".containerignore")
	for _, name := range []string{"qwen4exp-active-pools.patch", "test-qwen4exp-active-pool.cpp", "build-active-pool-test.sh"} {
		path := "applications/llama-cpp/" + name
		if strings.Contains(containerfile, path) {
			t.Errorf("deferred active-pool input must not be copied by the current Containerfile: %s", path)
		}
		if strings.Contains(allowlist, "!"+path) {
			t.Errorf("deferred active-pool input must not widen the build context: %s", path)
		}
		if source := nativeSource(t, path); source == "" {
			t.Errorf("deferred active-pool input should remain tracked for rebase: %s", path)
		}
	}
}

func TestActivePoolFixtureUsesProductionCPUAPI(t *testing.T) {
	fixture := nativeSource(t, "applications/llama-cpp/test-qwen4exp-active-pool.cpp")
	const fixtureDigest = "306f4f9e5f97430389d726ececa75201ac5250857c332ddcbc0e5ebfdc3e7c1c"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(fixture))); got != fixtureDigest {
		t.Fatalf("reviewed actual-API fixture digest = %s", got)
	}
	for _, required := range []string{
		`#include "llama-memory-hybrid-idx.h"`, "ggml_backend_cpu_init()",
		"std::make_unique<llama_memory_hybrid_idx>", "llama_memory_hybrid_idx_context actual(",
		"actual.apply()", "actual.get_n_kpool()", "actual.get_n_kpool_new()", "actual.set_input_kpool(", "actual.next()",
		"Independent enumeration of live cells", "leading tensor guard", "trailing tensor guard",
		"padding overwrites live representative including idle sequence", "duplicate scatter ownership",
		"pool causal/sequence mask", "pool M-RoPE position",
		"five-padded-writes-protect-idle-rep3", "higher-active-lower-idle-shared", "idle-owner-active-sharer",
		"edited-idle-repool", "shifted-idle-repool", "clear-new-image-cells", "image-append",
		"for(bool unified:{true,false}) for(bool order:{true,false})", "GGML_TYPE_F16:GGML_TYPE_F32",
		"for(int g=1;g<=4;++g)", "waitpid(pid,&status,0)", "WIFSIGNALED(status)&&WTERMSIG(status)==SIGABRT",
		"pre-apply guard was bypassed", "if(guard==2) ++pm.t->ne[0]", "if(guard==3) ++pi.t->ne[0]", "guard==4?nullptr:nr.t",
	} {
		if !strings.Contains(fixture, required) {
			t.Errorf("missing actual CPU API/independent oracle boundary %q", required)
		}
	}
	for _, forbidden := range []string{
		"ggml_backend_load", "ggml_backend_init_best", "ggml_backend_dev_init(",
		"ggml_backend_cuda_init", "ggml_backend_vk_init", "dlopen(", "llama_model_load_from_file", "llama_decode(",
		`#include "llama-memory-hybrid-idx.cpp"`, "struct llama_memory_hybrid_idx_context::kpool_state",
		"void llama_memory_hybrid_idx_context::set_input_kpool",
	} {
		if strings.Contains(fixture, forbidden) {
			t.Errorf("CPU fixture must not discover devices, load a model or substitute production implementation: %q", forbidden)
		}
	}
	helper := nativeSource(t, "applications/llama-cpp/build-active-pool-test.sh")
	for _, required := range []string{
		"ded522f8304554317e7ff8f88698dbbbca5425aa", fixtureDigest,
		"aeeb3f45e00deae964a7949da69f1389fa98176a", "20d5c279af454b8bb9ba78fb7a8f4a0e93ded53c",
		"a71de650fdb5611b47870e273d360e582f19472c",
		"08cbd47bcac5e481ef66c586c27510b210f34d76042dbafa6d51d9dbc489831a",
		"49fd8679a2afc53d0864948efcf5ab43f95a7e4c7a063745af3c919310a17e0f",
		"f1e92d94f7e91208cc19202564d2e79c15575573bf75162c0fd28af879b017db",
		"cfd2ef37aed10a95f9eebe032d2e2279eb9e0c6174fab569d137115a04d0e7a7",
		"5f783f7074600954af050b731abff349a92b3e72ed35bbdd82874b96be6e2b93",
		"GIT_INDEX_FILE", "git -C \"$source_dir\" add --update -- .", "git -C \"$source_dir\" diff --cached --check",
		"Unreviewed source tree", "Use installed libraries, not build/bin", "Require a fresh output directory",
		`-L "$library_dir"`, "-Wl,-rpath-link,$library_dir", "-lllama -lggml -lggml-base -lggml-cpu",
		"source.sha256", "installed-libraries.sha256", "binary.sha256",
		`sha256sum --check "$output_dir/source.sha256"`,
		`sha256sum --check "$output_dir/installed-libraries.sha256"`,
	} {
		if !strings.Contains(helper, required) {
			t.Errorf("missing source/installed-library compile coupling %q", required)
		}
	}
	if strings.Contains(helper, "\n\"$output_dir/test-qwen4exp-active-pool\"") || strings.Contains(helper, "podman ") {
		t.Fatal("fixture compiler must not execute diagnostics or launch containers")
	}
}
