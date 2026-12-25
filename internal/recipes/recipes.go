// Package recipes owns the intentionally small guided content selections.
package recipes

import (
	"fmt"
	"sort"

	"paracetamol/internal/identity"
)

type Recipe struct {
	ID          string
	Application string
	Description string
	Bundles     []string
	Next        []string
}

func (recipe Recipe) NextCommand() string { return identity.Command(recipe.Next...) }

var byApplication = map[string][]Recipe{
	"llama-cpp": {
		{ID: "qwen3.8", Application: "llama-cpp", Description: "Unsloth Qwen3.8 dense 27B Dynamic Q8_K_XL without speculation", Bundles: []string{"llama-unsloth-qwen3.8-27b-ud-q8-k-xl"}, Next: []string{"run", "llama-cpp", "server", "--preset", "unsloth-qwen3.8-27b-ud-q8-k-xl"}},
		{ID: "qwen3.8-flash-next", Application: "llama-cpp", Description: "Unsloth Qwen3.8 Flash-Next 125B-A6B Dynamic Q4_K_XL with greedy DFlash2 for ROCm Strix Halo", Bundles: []string{"llama-unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2"}, Next: []string{"run", "llama-cpp", "server", "--preset", "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2"}},
		{ID: "qwen4-35b-a3b-q8", Application: "llama-cpp", Description: "Unsloth Qwen4 35B-A3B Dynamic Q8_K_XL with vision projector and Q8_0 engram, no speculation", Bundles: []string{"llama-unsloth-qwen4-35b-a3b-ud-q8-k-xl"}, Next: []string{"run", "llama-cpp", "server", "--preset", "unsloth-qwen4-35b-a3b-ud-q8-k-xl"}},
		{ID: "nemochonk-nano", Application: "llama-cpp", Description: "Unsloth NemoChonk Nano Preview 95B-A7B UD-Q8_K_XL with text and function tools for ROCm Strix Halo", Bundles: []string{"llama-unsloth-nemochonk-nano-95b-a7b-preview-ud-q8-k-xl"}, Next: []string{"run", "llama-cpp", "server", "--preset", "unsloth-nemochonk-nano-95b-a7b-preview-ud-q8-k-xl"}},
	},
}

func Applications() []string {
	result := make([]string, 0, len(byApplication))
	for application := range byApplication {
		result = append(result, application)
	}
	sort.Strings(result)
	return result
}

func IsApplication(application string) bool {
	_, ok := byApplication[application]
	return ok
}

func ForApplication(application string) ([]Recipe, error) {
	values, ok := byApplication[application]
	if !ok {
		return nil, fmt.Errorf("unknown content application %q", application)
	}
	return append([]Recipe(nil), values...), nil
}

func Find(application, identifier string) (Recipe, error) {
	values, err := ForApplication(application)
	if err != nil {
		return Recipe{}, err
	}
	for _, value := range values {
		if value.ID == identifier {
			return value, nil
		}
	}
	return Recipe{}, fmt.Errorf("unknown %s recipe %q", application, identifier)
}
