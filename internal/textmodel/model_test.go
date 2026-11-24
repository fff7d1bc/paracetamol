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
	if len(models) != len(managed.LlamaPresets) {
		t.Fatalf("models=%d", len(models))
	}
	seen := map[Backend]bool{}
	composite := map[string]bool{}
	lastID := ""
	for _, model := range models {
		seen[model.Backend] = true
		key := string(model.Backend) + "\x00" + model.ID
		if composite[key] {
			t.Fatalf("duplicate backend/model identity %q", key)
		}
		composite[key] = true
		if model.ID < lastID {
			t.Fatalf("models are not sorted by id: %q after %q", model.ID, lastID)
		}
		lastID = model.ID
	}
	if !seen[BackendLlamaCPP] {
		t.Fatalf("backends=%v", seen)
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
