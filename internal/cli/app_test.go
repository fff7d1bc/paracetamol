package cli

import (
	"strings"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/identity"
)

func TestExperimentalPresetVisibilityAndRefusal(t *testing.T) {
	hidden := catalog.LlamaPreset{ID: "hidden", Experimental: true}
	shown := catalog.LlamaPreset{ID: "shown"}
	app := &App{Environment: map[string]string{}, catalog: &catalog.Catalog{
		LlamaPresets: map[string]catalog.LlamaPreset{"hidden": hidden, "shown": shown},
		Bundles:      map[string]catalog.Bundle{"bundle": {ID: "bundle"}},
	}}
	visible, err := app.visibleCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := visible.LlamaPresets["hidden"]; ok {
		t.Fatal("experimental preset was visible without opt-in")
	}
	if _, ok := visible.LlamaPresets["shown"]; !ok {
		t.Fatal("visible preset was filtered")
	}
	if len(visible.Bundles) != 1 {
		t.Fatal("filter dropped installable bundles")
	}
	if err := app.experimentalPresetError("hidden"); err == nil || !strings.Contains(err.Error(), "PARACETAMOL_EXPERIMENTAL=1") {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if err := app.experimentalPresetError("shown"); err != nil {
		t.Fatalf("visible preset refused: %v", err)
	}
	app.Environment[identity.EnvironmentPrefix()+"_EXPERIMENTAL"] = "1"
	visible, err = app.visibleCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := visible.LlamaPresets["hidden"]; !ok {
		t.Fatal("experimental preset stayed hidden after opt-in")
	}
}
