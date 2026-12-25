// Package models owns the exact tuples reviewed for maintainer acceptance.
// Membership permits collecting evidence; it does not promote model quality.
package models

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"paracetamol/internal/catalog"
)

const (
	FlashNext       = "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl"
	Qwen4           = "unsloth-qwen4-35b-a3b-ud-q8-k-xl"
	Huihui          = "huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-ud-q4-k-xl"
	OrcaRouter      = "orcarouter-qwen3.8-flash-next-uncensored-q4-k-m"
	FlashNextPolicy = "flash-next"
	Qwen4Policy     = "qwen4-35b-a3b"
	sharedDraft     = "incoai-qwen3.8-flash-next-dflash2-q8-0-gguf"
)

type Preset struct {
	Model, Route, Target string
	Experimental         bool
}

// Campaign aliases are explicit: similarly named models never inherit a
// contract. Copy-first remains a manual checker route, outside this schedule.
var campaign = map[string]Preset{
	"plain":              {FlashNext, "off", "flash-next", false},
	"dflash2":            {FlashNext + "-dflash2", "dflash2", "flash-next", false},
	"qwen4":              {Qwen4, "off", "qwen4-35b-a3b", false},
	"mtp":                {Qwen4 + "-mtp", "mtp", "qwen4-35b-a3b", true},
	"huihui-plain":       {Huihui, "off", "huihui-flash-next", false},
	"huihui-dflash2":     {Huihui + "-dflash2", "dflash2", "huihui-flash-next", false},
	"orcarouter-plain":   {OrcaRouter, "off", "orcarouter-flash-next", false},
	"orcarouter-dflash2": {OrcaRouter + "-dflash2", "dflash2", "orcarouter-flash-next", false},
}

func CampaignPresets() map[string]Preset {
	return maps.Clone(campaign)
}

func Lookup(model string) (Preset, bool) {
	for _, preset := range campaign {
		if preset.Model == model {
			return preset, true
		}
	}
	if model == FlashNext+"-dflash2-copy" {
		return Preset{model, "dflash2-copy", "flash-next", true}, true
	}
	return Preset{}, false
}

func NativePolicy(model string) string {
	preset, ok := Lookup(model)
	if !ok {
		return ""
	}
	return tuples[preset.Target].policy
}

func Efforts(model string) []string {
	switch NativePolicy(model) {
	case Qwen4Policy:
		return []string{"low", "high", "xhigh"}
	case FlashNextPolicy:
		return []string{"low", "medium", "xhigh"}
	default:
		return nil
	}
}

func DraftTokens(model string) int64 {
	preset, _ := Lookup(model)
	switch preset.Route {
	case "dflash2", "dflash2-copy":
		return 3
	case "mtp":
		return 2
	default:
		return 0
	}
}

type tuple struct {
	base, artifact, projector, policy string
	shards                            int
}

var tuples = map[string]tuple{
	"flash-next":            {FlashNext, FlashNext + "-gguf", "unsloth-qwen3.8-flash-next-125b-a6b-mmproj-bf16", FlashNextPolicy, 4},
	"huihui-flash-next":     {Huihui, Huihui + "-gguf", "huihui-ai-qwen3.8-flash-next-125b-a6b-abliterated-v2-mmproj-bf16", FlashNextPolicy, 4},
	"orcarouter-flash-next": {OrcaRouter, OrcaRouter + "-gguf", "orcarouter-qwen3.8-flash-next-uncensored-mmproj-f16", FlashNextPolicy, 3},
	"qwen4-35b-a3b":         {Qwen4, Qwen4, "unsloth-qwen4-35b-a3b-mmproj-bf16", Qwen4Policy, 2},
}

// ValidatePreset prevents a catalog edit from silently changing the scenario
// contract. Artifact hashes remain catalog-owned and are bound by preflight;
// sharing this policy never transfers another tuple's acceptance evidence.
func ValidatePreset(managed catalog.Catalog, model string) error {
	reviewed, ok := Lookup(model)
	if !ok {
		return fmt.Errorf("model %q has no reviewed acceptance contract", model)
	}
	t := tuples[reviewed.Target]
	expected := catalog.LlamaPreset{
		ID: model, Bundle: "llama-" + t.base, Artifact: t.artifact + "-1", MMProjArtifact: t.projector,
		Backends: []string{"rocm", "vulkan"}, BackendProfiles: map[string][]string{"rocm": {"strix-halo"}},
		DefaultContext: 262144, ChatTemplate: "qwen3.8", SamplingPolicy: "qwen3.8-flash-next",
		DraftTokensByBackend: map[string]int64{},
		AgentTools:           true, ReasoningControl: "effort", ReasoningLevels: Efforts(model), ReasoningDefault: "medium",
		ReasoningOff: true, ReasoningPreserve: true, Experimental: reviewed.Experimental,
		FlashAttention: map[string]string{"strix-halo": "on"}, KVCache: map[string]string{"strix-halo": "f16"},
		ModelLoad: map[string]string{"strix-halo": catalog.LlamaModelLoadStreamTokenEmbedding},
	}
	switch t.policy {
	case FlashNextPolicy:
	case Qwen4Policy:
		expected.ChatTemplate, expected.SamplingPolicy, expected.ReasoningDefault = "qwen4", "qwen4-35b-a3b", "xhigh"
		expected.ModelLoad["strix-halo"] = catalog.LlamaModelLoadMMapLazyTokenEmbedding
	default:
		return fmt.Errorf("model %q lacks a reviewed native policy", model)
	}
	artifacts := make([]string, 0, t.shards+2)
	for shard := 1; shard <= t.shards; shard++ {
		artifacts = append(artifacts, fmt.Sprintf("%s-%d", t.artifact, shard))
	}
	artifacts = append(artifacts, t.projector)
	switch reviewed.Route {
	case "dflash2", "dflash2-copy":
		expected.Bundle += "-dflash2"
		expected.Backends = []string{"rocm"}
		expected.DraftArtifact, expected.SpeculativeType, expected.DraftTokens = sharedDraft, "draft-dflash", DraftTokens(model)
		expected.SpeculativeNgramFirst = reviewed.Route == "dflash2-copy"
		artifacts = append(artifacts, sharedDraft)
	case "mtp":
		expected.SpeculativeType, expected.DraftTokens = "draft-mtp", DraftTokens(model)
	}
	actual, exists := managed.LlamaPresets[model]
	if !exists || !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("catalog preset %q differs from its reviewed acceptance contract", model)
	}
	bundle, exists := managed.Bundles[actual.Bundle]
	if !exists || bundle.Application != "llama-cpp" || !slices.Equal(bundle.Artifacts, artifacts) {
		return fmt.Errorf("catalog bundle for %q differs from its reviewed companion tuple", model)
	}
	for _, id := range artifacts {
		if _, exists := managed.Artifacts[id]; !exists {
			return fmt.Errorf("catalog companion artifact %q is missing", id)
		}
	}
	policy, exists := managed.SamplingPolicies[actual.SamplingPolicy]
	thinking := map[string]float64{"temperature": 1, "top_p": .95, "top_k": 20, "min_p": .05, "presence_penalty": 0, "repeat_penalty": 1}
	if t.policy == Qwen4Policy {
		thinking["min_p"] = 0
	}
	off := map[string]float64{"temperature": .7, "top_p": .8, "top_k": 20, "min_p": 0, "presence_penalty": 1.5, "repeat_penalty": 1}
	if !exists || !sameSampling(policy.Thinking, thinking) || !sameSampling(policy.NonThinking, off) {
		return fmt.Errorf("catalog sampling policy for %q differs from its reviewed acceptance contract", model)
	}
	return nil
}

func sameSampling(actual map[string]any, expected map[string]float64) bool {
	if len(actual) != len(expected) {
		return false
	}
	for key, want := range expected {
		number, ok := actual[key].(json.Number)
		got, err := number.Float64()
		if !ok || err != nil || got != want {
			return false
		}
	}
	return true
}
