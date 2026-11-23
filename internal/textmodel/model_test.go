package textmodel

import (
	"path/filepath"
	"reflect"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/project"
)

func TestLlamaPresetCapabilitiesPreserveBenchmarkReasoning(t *testing.T) {
	preset := catalog.LlamaPreset{
		Bundle: "bundle", DefaultContext: 262144, AgentTools: true,
		ReasoningControl: "effort", ReasoningLevels: []string{"low", "medium", "xhigh"},
		ReasoningDefault: "medium", ReasoningOff: true, SamplingPolicy: "policy",
	}
	model := FromLlamaPreset("model", preset)
	if model.ID != "model" || model.Backend != BackendLlamaCPP || model.Bundle != "bundle" ||
		model.Context != 262144 || model.MaxOutputTokens != 16384 || !model.AgentTools || model.SamplingPolicy != "policy" {
		t.Fatalf("capabilities lost: %+v", model)
	}
	if ReasoningDefault(model) != "medium" || !reflect.DeepEqual(ReasoningLevels(model), []string{"off", "low", "medium", "xhigh"}) {
		t.Fatalf("benchmark reasoning changed: %+v", model)
	}
	model.ReasoningLevels[0] = "changed"
	if preset.ReasoningLevels[0] != "low" {
		t.Fatal("model aliases catalog reasoning levels")
	}
}

func TestRepositoryModelsHaveUniqueBackendNeutralIdentities(t *testing.T) {
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	managed, err := catalog.Load(filepath.Join(root, "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	models, err := All(managed)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != len(managed.LlamaPresets)+len(managed.GufoPresets) {
		t.Fatalf("models=%d", len(models))
	}
	seen := map[Backend]bool{}
	composite := map[string]bool{}
	lastID, lastBackend := "", Backend("")
	for _, model := range models {
		seen[model.Backend] = true
		key := string(model.Backend) + "\x00" + model.ID
		if composite[key] {
			t.Fatalf("duplicate backend/model identity %q", key)
		}
		composite[key] = true
		if model.ID < lastID || (model.ID == lastID && model.Backend < lastBackend) {
			t.Fatalf("models are not sorted by id/backend: %q/%s after %q/%s", model.ID, model.Backend, lastID, lastBackend)
		}
		lastID, lastBackend = model.ID, model.Backend
	}
	if !seen[BackendLlamaCPP] || !seen[BackendGufo] {
		t.Fatalf("backends=%v", seen)
	}
	shared := 0
	for _, model := range models {
		if model.ID == "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl" {
			shared++
		}
	}
	if shared != 2 {
		t.Fatalf("shared QFN plain ID count=%d", shared)
	}
}

func TestGufoPresetCapabilitiesAndPlainIdentity(t *testing.T) {
	preset := catalog.GufoPreset{
		Bundle: "bundle", DefaultContext: 262144, MaxOutputTokens: 16384,
		MMProjArtifact: "projector", MTPArtifact: "mtp", AgentTools: true,
		ReasoningControl: "effort", ReasoningLevels: []string{"medium", "xhigh"},
		ReasoningDefault: "medium", ReasoningOff: true, SamplingPolicy: "policy",
	}
	model := FromGufoPreset("qwen", preset)
	if model.ID != "qwen" || model.Backend != BackendGufo || model.Bundle != "bundle" ||
		model.Context != 262144 || model.MaxOutputTokens != 16384 || !model.Vision ||
		!model.AgentTools || model.SamplingPolicy != "policy" {
		t.Fatalf("capabilities lost: %+v", model)
	}
	if ReasoningDefault(model) != "medium" || !reflect.DeepEqual(ReasoningLevels(model), []string{"off", "medium", "xhigh"}) {
		t.Fatalf("reasoning changed: %+v", model)
	}
	model.ReasoningLevels[0] = "changed"
	if preset.ReasoningLevels[0] != "medium" {
		t.Fatal("model aliases catalog reasoning levels")
	}
}

func TestVisionRequiresAnExplicitProjectorReference(t *testing.T) {
	for _, projector := range []string{"", "projector"} {
		preset := catalog.LlamaPreset{Bundle: "bundle", DefaultContext: 4096, MMProjArtifact: projector}
		model := FromLlamaPreset("fixture", preset)
		if model.Vision != (projector != "") {
			t.Fatalf("projector=%q model=%+v", projector, model)
		}
	}
}
