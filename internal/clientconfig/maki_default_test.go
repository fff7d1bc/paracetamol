package clientconfig

import (
	"path/filepath"
	"testing"

	"paracetamol/internal/catalog"
)

func TestRecommendedModelIsPlainAndNotExperimental(t *testing.T) {
	managed, err := catalog.Load(filepath.Join("..", "..", "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	preset, ok := managed.LlamaPresets[RecommendedModel]
	if !ok {
		t.Fatalf("recommended model %s is missing", RecommendedModel)
	}
	if preset.Experimental {
		t.Fatal("recommended model must not be experimental")
	}
	if preset.SpeculativeNgramFirst {
		t.Fatal("recommended model must stay on plain DFlash")
	}
}
