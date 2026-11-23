package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/content"
	"paracetamol/internal/verification"
)

func gufoRegistryFixture(t *testing.T) (catalog.Catalog, string) {
	t.Helper()
	return gufoRegistryFixtureSkipping(t, "")
}

func gufoRegistryFixtureSkipping(t *testing.T, skipReceipt string) (catalog.Catalog, string) {
	t.Helper()
	root := t.TempDir()
	artifacts := map[string]catalog.Artifact{
		"model":  {ID: "model", Destination: "gufo/model.gguf", Target: "llama-models", Size: 4, SHA256: "model-hash"},
		"mmproj": {ID: "mmproj", Destination: "gufo/mmproj.gguf", Target: "llama-models", Size: 4, SHA256: "mmproj-hash"},
		"mtp":    {ID: "mtp", Destination: "gufo/mtp.gguf", Target: "llama-models", Size: 3, SHA256: "mtp-hash"},
		"llama":  {ID: "llama", Destination: "llama/model.gguf", Target: "llama-models", Size: 4, SHA256: "llama-hash"},
	}
	for id, artifact := range artifacts {
		path := content.ArtifactPath(root, artifact)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		contents := []byte("test")
		if id == "mtp" {
			contents = []byte("mtp")
		}
		if err := os.WriteFile(path, contents, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, err := verification.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for id, artifact := range artifacts {
		if id == skipReceipt {
			continue
		}
		if err := store.Record(content.ArtifactPath(root, artifact), artifact.Size, artifact.SHA256); err != nil {
			t.Fatalf("record %s: %v", id, err)
		}
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	managed := catalog.Catalog{
		Artifacts: artifacts,
		Bundles: map[string]catalog.Bundle{
			"gufo-bundle":  {ID: "gufo-bundle", Application: "gufo", Artifacts: []string{"model", "mmproj", "mtp"}},
			"llama-bundle": {ID: "llama-bundle", Application: "llama-cpp", Artifacts: []string{"llama"}},
		},
		SamplingPolicies: map[string]catalog.SamplingPolicy{
			"policy": {ID: "policy", Thinking: map[string]any{"temperature": 1.0}, NonThinking: map[string]any{"temperature": 0.7}},
		},
		GufoPresets: map[string]catalog.GufoPreset{
			"fixture": {
				ID: "fixture", Bundle: "gufo-bundle", Artifact: "model", MMProjArtifact: "mmproj", MTPArtifact: "mtp",
				DefaultContext: 262144, MaxOutputTokens: 16384, CacheRAMBytes: 8 << 30,
				AgentTools: true, ReasoningControl: "effort", ReasoningLevels: []string{"medium", "xhigh"},
				ReasoningDefault: "medium", ReasoningOff: true, SamplingPolicy: "policy",
			},
		},
		LlamaPresets: map[string]catalog.LlamaPreset{
			"llama-fixture": {ID: "llama-fixture", Bundle: "llama-bundle", Artifact: "llama", DefaultContext: 4096},
		},
	}
	return managed, root
}

func TestRegistryBuildsQualifiedGufoModel(t *testing.T) {
	managed, root := gufoRegistryFixture(t)
	registry, diagnostics, err := BuildRegistry(managed, root, []string{"gufo"}, "strix-halo", nil, "rocm")
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 0 || len(registry.Models) != 1 {
		t.Fatalf("registry=%#v diagnostics=%#v", registry.Models, diagnostics)
	}
	model := registry.Models[0]
	if model.ID != "fixture" || model.Application != "gufo" || model.Backend != "gufo" ||
		model.Context != 262144 || model.MaxOutputTokens != 16384 || !model.Vision || !model.AgentTools {
		t.Fatalf("unexpected Gufo model: %#v", model)
	}
	if registry.Foreign["llama-fixture"] != "llama-cpp" {
		t.Fatalf("missing foreign llama identity: %#v", registry.Foreign)
	}
	if _, ok := registry.Foreign["fixture"]; ok {
		t.Fatal("served Gufo model was also recorded as foreign")
	}
	if model, ok := registry.Lookup("fixture"); !ok || model.samplingDefaults.Thinking["temperature"] != 1.0 {
		t.Fatalf("Gufo sampling policy was not frozen: %#v", model)
	}
}

func TestRegistryRejectsGufoOffStrixHalo(t *testing.T) {
	managed, root := gufoRegistryFixture(t)
	_, diagnostics, err := BuildRegistry(managed, root, []string{"gufo"}, "cpu", nil, "rocm")
	if err == nil || !strings.Contains(err.Error(), "no verified schedulable model") {
		t.Fatalf("err=%v", err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Application != "gufo" || !strings.Contains(diagnostics[0].Reason, "strix-halo") {
		t.Fatalf("diagnostics=%#v", diagnostics)
	}
}

func TestRegistryGufoRequiresTheMTPReceipt(t *testing.T) {
	managed, root := gufoRegistryFixtureSkipping(t, "mtp")
	_, diagnostics, err := BuildRegistry(managed, root, []string{"gufo"}, "strix-halo", nil, "rocm")
	if err == nil {
		t.Fatal("Gufo was schedulable without an MTP receipt")
	}
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Reason, "mtp") {
		t.Fatalf("diagnostics=%#v", diagnostics)
	}
}

func TestRegistryGufoFingerprintIncludesMTPArtifact(t *testing.T) {
	managed, root := gufoRegistryFixture(t)
	first, _, err := BuildRegistry(managed, root, []string{"gufo"}, "strix-halo", nil, "rocm")
	if err != nil {
		t.Fatal(err)
	}
	store, err := verification.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	mtp := managed.Artifacts["mtp"]
	mtp.SHA256 = "second-mtp-hash"
	managed.Artifacts["mtp"] = mtp
	if err := store.Record(content.ArtifactPath(root, mtp), mtp.Size, mtp.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	second, _, err := BuildRegistry(managed, root, []string{"gufo"}, "strix-halo", nil, "rocm")
	if err != nil {
		t.Fatal(err)
	}
	if first.Fingerprint == second.Fingerprint {
		t.Fatal("MTP artifact change did not alter the inventory fingerprint")
	}
}

func TestRegistryServesOneEnginePerProcess(t *testing.T) {
	managed, root := gufoRegistryFixture(t)
	if _, _, err := BuildRegistry(managed, root, []string{"llama-cpp", "gufo"}, "strix-halo", nil, "rocm"); err == nil || !strings.Contains(err.Error(), "exactly one text engine") {
		t.Fatalf("err=%v", err)
	}
}

func TestRegistryForeignMarksSharedUnservedIDAmbiguous(t *testing.T) {
	managed, root := gufoRegistryFixture(t)
	managed.Artifacts["shared"] = catalog.Artifact{
		ID: "shared", Destination: "gufo/shared.gguf", Target: "llama-models", Size: 4, SHA256: "shared-hash",
	}
	managed.Bundles["shared-bundle"] = catalog.Bundle{
		ID: "shared-bundle", Application: "gufo", Artifacts: []string{"shared"},
	}
	managed.GufoPresets["shared"] = catalog.GufoPreset{
		ID: "shared", Bundle: "shared-bundle", Artifact: "shared",
		DefaultContext: 4096, MaxOutputTokens: 1024,
		ReasoningControl: "effort", ReasoningLevels: []string{"medium", "xhigh"},
		ReasoningDefault: "medium", ReasoningOff: true, SamplingPolicy: "policy",
	}
	managed.LlamaPresets["shared"] = catalog.LlamaPreset{
		ID: "shared", Bundle: "llama-bundle", Artifact: "llama", DefaultContext: 4096,
	}
	registry, diagnostics, err := BuildRegistry(managed, root, []string{"gufo"}, "strix-halo", nil, "rocm")
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Model != "shared" {
		t.Fatalf("diagnostics=%#v", diagnostics)
	}
	if engine, ok := registry.Foreign["shared"]; !ok || engine != "" {
		t.Fatalf("shared unserved ID must be ambiguous, foreign=%#v", registry.Foreign)
	}
}
