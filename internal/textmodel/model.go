// Package textmodel derives backend-neutral serving and client capabilities
// from the llama.cpp catalog presets.
package textmodel

import (
	"sort"

	"paracetamol/internal/catalog"
)

type Backend string

const (
	BackendLlamaCPP Backend = "llama-cpp"
	BackendGufo     Backend = "gufo"
)

type Model struct {
	ID               string
	Backend          Backend
	Bundle           string
	Context          int64
	MaxOutputTokens  int64
	AgentTools       bool
	Vision           bool
	ReasoningControl string
	ReasoningLevels  []string
	ReasoningDefault string
	ReasoningOff     bool
	SamplingPolicy   string
}

func All(managed catalog.Catalog) ([]Model, error) {
	models := make([]Model, 0, len(managed.LlamaPresets)+len(managed.GufoPresets))
	for id, preset := range managed.LlamaPresets {
		models = append(models, FromLlamaPreset(id, preset))
	}
	for id, preset := range managed.GufoPresets {
		models = append(models, FromGufoPreset(id, preset))
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].ID != models[j].ID {
			return models[i].ID < models[j].ID
		}
		return models[i].Backend < models[j].Backend
	})
	return models, nil
}

func FromLlamaPreset(id string, preset catalog.LlamaPreset) Model {
	return Model{
		ID: id, Backend: BackendLlamaCPP, Bundle: preset.Bundle,
		Context: preset.DefaultContext, MaxOutputTokens: OutputLimit(preset.DefaultContext),
		AgentTools: preset.AgentTools, Vision: preset.MMProjArtifact != "", ReasoningControl: preset.ReasoningControl,
		ReasoningLevels:  append([]string(nil), preset.ReasoningLevels...),
		ReasoningDefault: preset.ReasoningDefault, ReasoningOff: preset.ReasoningOff,
		SamplingPolicy: preset.SamplingPolicy,
	}
}

func FromGufoPreset(id string, preset catalog.GufoPreset) Model {
	return Model{
		ID: id, Backend: BackendGufo, Bundle: preset.Bundle,
		Context: preset.DefaultContext, MaxOutputTokens: preset.MaxOutputTokens,
		AgentTools: preset.AgentTools, Vision: preset.MMProjArtifact != "",
		ReasoningControl: preset.ReasoningControl,
		ReasoningLevels:  append([]string(nil), preset.ReasoningLevels...),
		ReasoningDefault: preset.ReasoningDefault, ReasoningOff: preset.ReasoningOff,
		SamplingPolicy: preset.SamplingPolicy,
	}
}

func OutputLimit(context int64) int64 {
	value := context / 4
	if value < 4096 {
		value = 4096
	}
	if value > 16384 {
		value = 16384
	}
	return value
}

func ReasoningLevels(model Model) []string {
	if model.ReasoningControl == "" {
		return []string{"off"}
	}
	levels := append([]string(nil), model.ReasoningLevels...)
	if model.ReasoningControl == "toggle" {
		levels = []string{"high"}
	}
	if model.ReasoningOff {
		levels = append([]string{"off"}, levels...)
	}
	return levels
}

func ReasoningDefault(model Model) string {
	if model.ReasoningControl == "toggle" {
		return "high"
	}
	return model.ReasoningDefault
}
