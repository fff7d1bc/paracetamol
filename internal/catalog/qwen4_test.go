package catalog

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestQwen4IntegrationPinsReviewedTuple(t *testing.T) {
	loaded, err := Load(filepath.Join("..", "..", "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]struct {
		path, destination, sha256 string
		size                      int64
	}{
		"unsloth-qwen4-35b-a3b-ud-q4-k-xl-1": {
			"UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf",
			"unsloth-qwen4-35b-a3b-ud-q4-k-xl/unsloth-Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf",
			"c70ce391c1a6bb464837e52c5c5648292cb48b7ab38fb01b2238ed0676b97cb8", 24719106144,
		},
		"unsloth-qwen4-35b-a3b-ud-q4-k-xl-2": {
			"UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00002-of-00002.gguf",
			"unsloth-qwen4-35b-a3b-ud-q4-k-xl/unsloth-Qwen4-35B-A3B-UD-Q4_K_XL-00002-of-00002.gguf",
			"419b93856e79a6f2338160d98d3b6b75042c57786af92c3010405b7b808dc4b4", 11520258240,
		},
		"unsloth-qwen4-35b-a3b-mmproj-bf16": {
			"mmproj-BF16.gguf",
			"unsloth-qwen4-35b-a3b-ud-q4-k-xl/unsloth-Qwen4-35B-A3B-mmproj-BF16.gguf",
			"db3ccef727493272bd338ca87a3e186caaf5fe442118de1c561f7e07ac15a70e", 902822144,
		},
		"unsloth-qwen4-35b-a3b-ud-q8-k-xl-1": {
			"UD-Q8_K_XL/Qwen4-35B-A3B-UD-Q8_K_XL-00001-of-00002.gguf",
			"unsloth-qwen4-35b-a3b-ud-q8-k-xl/unsloth-Qwen4-35B-A3B-UD-Q8_K_XL-00001-of-00002.gguf",
			"fd55f4db710a8b485d1cbc9fdf251e3e66291c23b97c7215cd97f327687fa9c7", 40530169952,
		},
		"unsloth-qwen4-35b-a3b-ud-q8-k-xl-2": {
			"UD-Q8_K_XL/Qwen4-35B-A3B-UD-Q8_K_XL-00002-of-00002.gguf",
			"unsloth-qwen4-35b-a3b-ud-q8-k-xl/unsloth-Qwen4-35B-A3B-UD-Q8_K_XL-00002-of-00002.gguf",
			"537fac733dd303202d4d13e517fd27eb0726b4e6452a45ae6540fa5db067ba0e", 21760487616,
		},
	} {
		artifact, ok := loaded.Artifacts[id]
		if !ok {
			t.Fatalf("missing artifact %s", id)
		}
		if artifact.Source.Repository != "unsloth/Qwen4-35B-A3B-GGUF" ||
			artifact.Source.Revision != "85a51187d937d87d799be9a10fa30732ee31432c" ||
			artifact.Source.Path != want.path || artifact.Destination != want.destination ||
			artifact.Size != want.size || artifact.SHA256 != want.sha256 || artifact.Target != "llama-models" {
			t.Fatalf("unexpected artifact %s: %#v", id, artifact)
		}
		if artifact.License.SPDX != "Apache-2.0" || artifact.License.Status != "verified" ||
			!strings.HasSuffix(artifact.License.URL, "/85a51187d937d87d799be9a10fa30732ee31432c/LICENSE") {
			t.Fatalf("unexpected license for %s: %#v", id, artifact.License)
		}
	}
	bundle, ok := loaded.Bundles["llama-unsloth-qwen4-35b-a3b-ud-q4-k-xl"]
	if !ok || bundle.Application != "llama-cpp" ||
		!reflect.DeepEqual(bundle.Artifacts, []string{
			"unsloth-qwen4-35b-a3b-ud-q4-k-xl-1",
			"unsloth-qwen4-35b-a3b-ud-q4-k-xl-2",
			"unsloth-qwen4-35b-a3b-mmproj-bf16",
		}) || strings.Join(bundle.Groups, ",") != "all,llama" {
		t.Fatalf("unexpected Qwen4 bundle: %#v", bundle)
	}
	q8, ok := loaded.Bundles["llama-unsloth-qwen4-35b-a3b-ud-q8-k-xl"]
	if !ok || q8.Application != "llama-cpp" ||
		!reflect.DeepEqual(q8.Artifacts, []string{
			"unsloth-qwen4-35b-a3b-ud-q8-k-xl-1",
			"unsloth-qwen4-35b-a3b-ud-q8-k-xl-2",
			"unsloth-qwen4-35b-a3b-mmproj-bf16",
		}) || strings.Join(q8.Groups, ",") != "all,llama" {
		t.Fatalf("unexpected Qwen4 Q8 bundle: %#v", q8)
	}
	// Both quantizations intentionally share the projector at its original
	// destination so installed Q4 receipts and paths do not move.
	q4Projector := loaded.Artifacts["unsloth-qwen4-35b-a3b-mmproj-bf16"]
	if q4Projector.Destination != "unsloth-qwen4-35b-a3b-ud-q4-k-xl/unsloth-Qwen4-35B-A3B-mmproj-BF16.gguf" {
		t.Fatalf("shared projector destination moved: %s", q4Projector.Destination)
	}
}

func TestQwen4PresetKeepsReviewedRuntimePolicy(t *testing.T) {
	loaded, err := Load(filepath.Join("..", "..", "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	preset, ok := loaded.LlamaPresets["unsloth-qwen4-35b-a3b-ud-q4-k-xl"]
	if !ok {
		t.Fatal("missing Qwen4 preset")
	}
	if preset.Bundle != "llama-unsloth-qwen4-35b-a3b-ud-q4-k-xl" ||
		preset.Artifact != "unsloth-qwen4-35b-a3b-ud-q4-k-xl-1" ||
		preset.MMProjArtifact != "unsloth-qwen4-35b-a3b-mmproj-bf16" ||
		preset.DefaultContext != 262144 || preset.ChatTemplate != "qwen4" ||
		preset.SamplingPolicy != "qwen4-35b-a3b" || !preset.AgentTools ||
		preset.ReasoningControl != "effort" ||
		strings.Join(preset.ReasoningLevels, ",") != "low,high,xhigh" ||
		preset.ReasoningDefault != "xhigh" || !preset.ReasoningOff || !preset.ReasoningPreserve {
		t.Fatalf("unexpected Qwen4 preset: %#v", preset)
	}
	if preset.SpeculativeType != "" || preset.DraftTokens != 0 || preset.DraftArtifact != "" ||
		len(preset.DraftTokensByBackend) != 0 || preset.SpeculativeNgramFirst ||
		preset.Experimental || len(preset.ContextOverrideArchitectures) != 0 {
		t.Fatalf("Qwen4 day-1 preset acquired speculative or override policy: %#v", preset)
	}
	if strings.Join(preset.Backends, ",") != "rocm,vulkan" ||
		strings.Join(preset.BackendProfiles["rocm"], ",") != "strix-halo" ||
		preset.ModelLoad["strix-halo"] != LlamaModelLoadMMapLazyTokenEmbedding ||
		preset.FlashAttention["strix-halo"] != "on" ||
		preset.KVCache["strix-halo"] != "f16" {
		t.Fatalf("unexpected Qwen4 runtime policy: %#v", preset)
	}
	for _, test := range []struct {
		backend, profile string
		ok               bool
	}{
		{"rocm", "strix-halo", true},
		{"rocm", "strix-point", false},
		{"rocm", "rdna4", false},
		{"rocm", "cpu", false},
		{"vulkan", "strix-halo", true},
		{"vulkan", "rdna4", true},
	} {
		if got := preset.SupportsRuntime(test.backend, test.profile); got != test.ok {
			t.Fatalf("SupportsRuntime(%s,%s)=%v want %v", test.backend, test.profile, got, test.ok)
		}
	}
	policy, ok := loaded.SamplingPolicies["qwen4-35b-a3b"]
	if !ok {
		t.Fatal("missing Qwen4 sampling policy")
	}
	for thinking, want := range map[bool]map[string]float64{
		true:  {"temperature": 1, "top_p": .95, "top_k": 20, "min_p": 0, "presence_penalty": 0, "repeat_penalty": 1},
		false: {"temperature": .7, "top_p": .8, "top_k": 20, "min_p": 0, "presence_penalty": 1.5, "repeat_penalty": 1},
	} {
		actual := policy.Defaults(thinking)
		if len(actual) != len(want) {
			t.Fatalf("incomplete Qwen4 policy: %v", actual)
		}
		for key, value := range want {
			got, ok := numeric(actual[key])
			if !ok || got != value {
				t.Fatalf("Qwen4 thinking=%v %s=%v want %v", thinking, key, got, value)
			}
		}
	}
}

func TestQwen4Q8PresetKeepsReviewedRuntimePolicy(t *testing.T) {
	loaded, err := Load(filepath.Join("..", "..", "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	q4 := loaded.LlamaPresets["unsloth-qwen4-35b-a3b-ud-q4-k-xl"]
	preset, ok := loaded.LlamaPresets["unsloth-qwen4-35b-a3b-ud-q8-k-xl"]
	if !ok {
		t.Fatal("missing Qwen4 Q8 preset")
	}
	if preset.Bundle != "llama-unsloth-qwen4-35b-a3b-ud-q8-k-xl" ||
		preset.Artifact != "unsloth-qwen4-35b-a3b-ud-q8-k-xl-1" ||
		preset.MMProjArtifact != "unsloth-qwen4-35b-a3b-mmproj-bf16" ||
		preset.DefaultContext != 262144 || preset.ChatTemplate != "qwen4" ||
		preset.SamplingPolicy != "qwen4-35b-a3b" || !preset.AgentTools ||
		preset.ReasoningControl != "effort" ||
		strings.Join(preset.ReasoningLevels, ",") != "low,high,xhigh" ||
		preset.ReasoningDefault != "xhigh" || !preset.ReasoningOff || !preset.ReasoningPreserve {
		t.Fatalf("unexpected Qwen4 Q8 preset: %#v", preset)
	}
	if preset.SpeculativeType != "" || preset.DraftTokens != 0 || preset.DraftArtifact != "" ||
		len(preset.DraftTokensByBackend) != 0 || preset.SpeculativeNgramFirst ||
		preset.Experimental || len(preset.ContextOverrideArchitectures) != 0 {
		t.Fatalf("Qwen4 Q8 plain preset acquired speculative or override policy: %#v", preset)
	}
	if strings.Join(preset.Backends, ",") != "rocm,vulkan" ||
		strings.Join(preset.BackendProfiles["rocm"], ",") != "strix-halo" ||
		preset.ModelLoad["strix-halo"] != LlamaModelLoadMMapLazyTokenEmbedding ||
		preset.FlashAttention["strix-halo"] != "on" ||
		preset.KVCache["strix-halo"] != "f16" {
		t.Fatalf("unexpected Qwen4 Q8 runtime policy: %#v", preset)
	}
	if !reflect.DeepEqual(preset.Backends, q4.Backends) ||
		!reflect.DeepEqual(preset.BackendProfiles, q4.BackendProfiles) ||
		!reflect.DeepEqual(preset.ModelLoad, q4.ModelLoad) ||
		!reflect.DeepEqual(preset.FlashAttention, q4.FlashAttention) ||
		!reflect.DeepEqual(preset.KVCache, q4.KVCache) {
		t.Fatal("Qwen4 Q8 plain preset diverged from the reviewed Q4 runtime policy")
	}
	for _, test := range []struct {
		backend, profile string
		ok               bool
	}{
		{"rocm", "strix-halo", true},
		{"rocm", "strix-point", false},
		{"rocm", "rdna4", false},
		{"vulkan", "strix-halo", true},
	} {
		if got := preset.SupportsRuntime(test.backend, test.profile); got != test.ok {
			t.Fatalf("Q8 SupportsRuntime(%s,%s)=%v want %v", test.backend, test.profile, got, test.ok)
		}
	}
}

func TestQwen4MTPPresetsUseTheEmbeddedHead(t *testing.T) {
	loaded, err := Load(filepath.Join("..", "..", "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, quant := range []string{"q4", "q8"} {
		baseID := "unsloth-qwen4-35b-a3b-ud-" + quant + "-k-xl"
		base := loaded.LlamaPresets[baseID]
		preset, ok := loaded.LlamaPresets[baseID+"-mtp"]
		if !ok {
			t.Fatalf("missing Qwen4 %s MTP preset", quant)
		}
		if preset.Bundle != base.Bundle || preset.Artifact != base.Artifact ||
			preset.MMProjArtifact != base.MMProjArtifact ||
			preset.DefaultContext != base.DefaultContext ||
			preset.ChatTemplate != base.ChatTemplate ||
			preset.SamplingPolicy != base.SamplingPolicy ||
			preset.ReasoningDefault != base.ReasoningDefault ||
			!reflect.DeepEqual(preset.Backends, base.Backends) ||
			!reflect.DeepEqual(preset.BackendProfiles, base.BackendProfiles) ||
			!reflect.DeepEqual(preset.ModelLoad, base.ModelLoad) ||
			!reflect.DeepEqual(preset.FlashAttention, base.FlashAttention) ||
			!reflect.DeepEqual(preset.KVCache, base.KVCache) {
			t.Fatalf("Qwen4 %s MTP preset diverged from its plain tuple: %#v", quant, preset)
		}
		// The managed MTP path is the embedded blk.40.nextn head. A separate
		// draft artifact would silently change the accepted tuple.
		// The full campaign did not pass required prefill/lifecycle cases, so
		// MTP remains an explicit experimental selection rather than a recipe
		// default. The embedded-head identity must still be the only draft.
		if preset.SpeculativeType != "draft-mtp" || preset.DraftTokens != 2 ||
			preset.DraftArtifact != "" || len(preset.DraftTokensByBackend) != 0 ||
			preset.SpeculativeNgramFirst || !preset.Experimental {
			t.Fatalf("unexpected Qwen4 %s MTP speculative policy: %#v", quant, preset)
		}
		if _, visible := loaded.WithoutExperimentalLlamaPresets().LlamaPresets[baseID+"-mtp"]; visible {
			t.Fatalf("Qwen4 %s MTP preset remained in the default catalog", quant)
		}
		for id, artifact := range loaded.Artifacts {
			if artifact.Source.Path == "MTP/mtp-Qwen4-35B-A3B-Q8_0.gguf" {
				t.Fatalf("separate Qwen4 MTP file was admitted as %s", id)
			}
		}
	}
}
