package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"paracetamol/internal/project"
)

func TestGufoReusesReviewedFlashNextArtifacts(t *testing.T) {
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	managed, err := Load(filepath.Join(root, "catalog/catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	id := "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl"
	preset := managed.GufoPresets[id]
	llama := managed.LlamaPresets[id]
	if preset.ID != llama.ID {
		t.Fatalf("Gufo and llama.cpp must share the model identifier: %q != %q", preset.ID, llama.ID)
	}
	if preset.DefaultContext != 262144 || preset.CacheRAMBytes != 8<<30 || preset.Artifact != llama.Artifact || preset.MMProjArtifact != llama.MMProjArtifact {
		t.Fatalf("Gufo policy or shared content drift: %+v", preset)
	}
	mtp := managed.Artifacts[preset.MTPArtifact]
	if mtp.Size != 2786568256 || mtp.SHA256 != "5ff54097406a905cf3a724c709124ceb0e3e10235ee862298969e91c96fa96e6" || mtp.License.SPDX != "NOASSERTION" {
		t.Fatalf("unexpected MTP artifact: %+v", mtp)
	}
	gufoBundle := managed.Bundles[preset.Bundle]
	llamaBundle := managed.Bundles[llama.Bundle]
	if !reflect.DeepEqual(gufoBundle.Artifacts[:len(llamaBundle.Artifacts)], llamaBundle.Artifacts) {
		t.Fatalf("Gufo bundle must start from the llama.cpp bundle: %v", gufoBundle.Artifacts)
	}
	if len(gufoBundle.Artifacts) != len(llamaBundle.Artifacts)+1 || !reflect.DeepEqual(gufoBundle.Groups, []string{"all", "gufo"}) {
		t.Fatalf("unexpected Gufo bundle: %+v", gufoBundle)
	}
	if _, ok := managed.GufoPresets["huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl"]; ok {
		t.Fatal("Huihui Gufo preset remains after its MTP-specific quality failure")
	}
	if _, ok := managed.Bundles["gufo-huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl"]; ok {
		t.Fatal("Huihui Gufo bundle remains after its MTP-specific quality failure")
	}
}

func TestGufoPresetValidation(t *testing.T) {
	valid := map[string]any{
		"bundle": "bundle", "artifact": "model", "default_context": 262144,
		"max_output_tokens": 16384, "cache_ram_bytes": 8 << 30, "agent_tools": true,
		"reasoning_control": "effort", "reasoning_levels": []string{"medium", "xhigh"},
		"reasoning_default": "medium", "reasoning_off": true,
	}
	for _, field := range []string{"", "default_context", "max_output_tokens", "cache_ram_bytes", "reasoning_default", "reasoning_levels", "reasoning_off", "unknown"} {
		t.Run(field, func(t *testing.T) {
			input := map[string]any{}
			for key, value := range valid {
				input[key] = value
			}
			switch field {
			case "":
			case "reasoning_default":
				input[field] = "xhigh"
			case "reasoning_levels":
				input[field] = []string{"high"}
			case "reasoning_off":
				input[field] = false
			default:
				input[field] = -1
			}
			raw, _ := json.Marshal(input)
			_, err := loadGufoPreset("fixture", raw)
			if (err == nil) != (field == "") {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestGufoCatalogRequiresPresetCollection(t *testing.T) {
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "catalog/catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, value := range []json.RawMessage{nil, json.RawMessage("null")} {
		if value == nil {
			delete(doc, "gufo_presets")
		} else {
			doc["gufo_presets"] = value
		}
		encoded, _ := json.Marshal(doc)
		path := filepath.Join(t.TempDir(), "catalog.json")
		if err := os.WriteFile(path, encoded, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("missing/null preset collection accepted")
		}
	}
}
