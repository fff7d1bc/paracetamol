package models

import (
	"maps"
	"slices"
	"testing"

	"paracetamol/internal/catalog"
)

func realCatalog(t *testing.T) catalog.Catalog {
	t.Helper()
	managed, err := catalog.Load("../../../../catalog/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	return managed
}

func TestReviewedPairsMatchTheRealCatalog(t *testing.T) {
	managed := realCatalog(t)
	want := map[string]Preset{
		"plain":              {FlashNext, "off", "flash-next", false},
		"dflash2":            {FlashNext + "-dflash2", "dflash2", "flash-next", false},
		"qwen4":              {Qwen4, "off", "qwen4-35b-a3b", false},
		"mtp":                {Qwen4 + "-mtp", "mtp", "qwen4-35b-a3b", true},
		"huihui-plain":       {Huihui, "off", "huihui-flash-next", false},
		"huihui-dflash2":     {Huihui + "-dflash2", "dflash2", "huihui-flash-next", false},
		"orcarouter-plain":   {OrcaRouter, "off", "orcarouter-flash-next", false},
		"orcarouter-dflash2": {OrcaRouter + "-dflash2", "dflash2", "orcarouter-flash-next", false},
	}
	got := CampaignPresets()
	if !maps.Equal(got, want) {
		t.Fatalf("campaign presets: %v", got)
	}
	for _, preset := range got {
		if err := ValidatePreset(managed, preset.Model); err != nil {
			t.Errorf("%s: %v", preset.Model, err)
		}
		found, ok := Lookup(preset.Model)
		if !ok || found != preset {
			t.Errorf("checker and campaign differ for %s", preset.Model)
		}
	}
	for _, base := range []string{FlashNext, Huihui, OrcaRouter} {
		plain, draft := managed.LlamaPresets[base], managed.LlamaPresets[base+"-dflash2"]
		if plain.Artifact != draft.Artifact || plain.MMProjArtifact != draft.MMProjArtifact || draft.DraftArtifact != sharedDraft || DraftTokens(draft.ID) != 3 || NativePolicy(base) != FlashNextPolicy || !slices.Equal(Efforts(base), []string{"low", "medium", "xhigh"}) {
			t.Errorf("%s lost its reviewed plain/DFlash2 companion contract", base)
		}
	}
	copyModel := FlashNext + "-dflash2-copy"
	if err := ValidatePreset(managed, copyModel); err != nil {
		t.Fatal(err)
	}
	for _, preset := range got {
		if preset.Model == copyModel {
			t.Fatal("manual copy-first route entered campaign defaults")
		}
	}
	delete(got, "plain")
	if len(CampaignPresets()) != 8 {
		t.Fatal("caller mutated shared membership")
	}
	Efforts(FlashNext)[0] = "high"
	if Efforts(FlashNext)[0] != "low" {
		t.Fatal("caller mutated shared efforts")
	}
}

func TestUnknownModelsNeverInheritAContract(t *testing.T) {
	managed := realCatalog(t)
	for _, model := range []string{"", "other-model", FlashNext + "-dflash2-no-copy", Huihui + "-dflash2-copy", OrcaRouter + "-mtp", "unsloth-qwen3.8-27b-ud-q8-k-xl", "unsloth-qwen4-27b", Qwen4 + "-experimental"} {
		// Even a structurally valid copied catalog entry cannot opt itself in.
		managed.LlamaPresets[model] = managed.LlamaPresets[FlashNext]
		if _, ok := Lookup(model); ok || NativePolicy(model) != "" || len(Efforts(model)) != 0 || DraftTokens(model) != 0 || ValidatePreset(managed, model) == nil {
			t.Errorf("unknown model inherited a contract: %q", model)
		}
	}
}

func TestCatalogDriftRequiresAReviewedContractChange(t *testing.T) {
	changes := map[string]func(*catalog.LlamaPreset){
		"target":        func(p *catalog.LlamaPreset) { p.Artifact = "other-target" },
		"projector":     func(p *catalog.LlamaPreset) { p.MMProjArtifact = "other-projector" },
		"draft":         func(p *catalog.LlamaPreset) { p.DraftArtifact = "other-draft" },
		"template":      func(p *catalog.LlamaPreset) { p.ChatTemplate = "qwen4" },
		"efforts":       func(p *catalog.LlamaPreset) { p.ReasoningLevels = []string{"low", "high", "xhigh"} },
		"reasoning":     func(p *catalog.LlamaPreset) { p.ReasoningPreserve = false },
		"sampling":      func(p *catalog.LlamaPreset) { p.SamplingPolicy = "qwen3.8-27b" },
		"context":       func(p *catalog.LlamaPreset) { p.DefaultContext = 131072 },
		"cache":         func(p *catalog.LlamaPreset) { p.KVCache = map[string]string{"strix-halo": "q8_0"} },
		"reader":        func(p *catalog.LlamaPreset) { p.ModelLoad = map[string]string{"strix-halo": "resident"} },
		"backend":       func(p *catalog.LlamaPreset) { p.BackendProfiles = nil },
		"depth":         func(p *catalog.LlamaPreset) { p.DraftTokens = 2 },
		"backend depth": func(p *catalog.LlamaPreset) { p.DraftTokensByBackend = map[string]int64{"rocm": 2} },
		"speculation":   func(p *catalog.LlamaPreset) { p.SpeculativeType = "draft-mtp" },
		"copy":          func(p *catalog.LlamaPreset) { p.SpeculativeNgramFirst = true },
		"experimental":  func(p *catalog.LlamaPreset) { p.Experimental = true },
	}
	for _, base := range []string{FlashNext, Huihui, OrcaRouter} {
		for name, change := range changes {
			t.Run(base+"/"+name, func(t *testing.T) {
				managed := realCatalog(t)
				model := base + "-dflash2"
				preset := managed.LlamaPresets[model]
				change(&preset)
				managed.LlamaPresets[model] = preset
				if err := ValidatePreset(managed, model); err == nil {
					t.Fatal("catalog drift accepted")
				}
			})
		}
	}
	for _, name := range []string{"missing preset", "missing artifact", "bundle", "missing policy", "sampling values"} {
		t.Run(name, func(t *testing.T) {
			managed := realCatalog(t)
			switch name {
			case "missing preset":
				delete(managed.LlamaPresets, Huihui)
			case "missing artifact":
				delete(managed.Artifacts, Huihui+"-gguf-2")
			case "bundle":
				id := managed.LlamaPresets[Huihui].Bundle
				bundle := managed.Bundles[id]
				bundle.Artifacts = bundle.Artifacts[:1]
				managed.Bundles[id] = bundle
			case "missing policy":
				delete(managed.SamplingPolicies, "qwen3.8-flash-next")
			case "sampling values":
				managed.SamplingPolicies["qwen3.8-flash-next"].Thinking["temperature"] = 0
			}
			if ValidatePreset(managed, Huihui) == nil {
				t.Fatal("tuple or sampler drift accepted")
			}
		})
	}
}
