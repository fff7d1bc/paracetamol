package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"paracetamol/internal/textmodel"
)

const maxResidencyResponseBytes = 2 * 1024 * 1024

type ModelState string

const (
	ModelUnloaded ModelState = "unloaded"
	ModelLoading  ModelState = "loading"
	ModelLoaded   ModelState = "loaded"
	ModelSleeping ModelState = "sleeping"
	ModelFailed   ModelState = "failed"
	ModelUnknown  ModelState = "unknown"
)

type routerModelList struct {
	Data []struct {
		ID     string          `json:"id"`
		Status json.RawMessage `json:"status"`
		Meta   json.RawMessage `json:"meta"`
	} `json:"data"`
}

type routerModelStatus struct {
	Value  string `json:"value"`
	Failed bool   `json:"failed"`
}

type routerModelMetadata struct {
	Context         json.RawMessage `json:"n_ctx"`
	TrainingContext json.RawMessage `json:"n_ctx_train"`
	Parameters      json.RawMessage `json:"n_params"`
	ModelBytes      json.RawMessage `json:"size"`
	Quantization    json.RawMessage `json:"ftype"`
}

func (server *Server) modelStatus(ctx context.Context, scheduler SchedulerStatus) []StatusModel {
	models := make([]StatusModel, 0, len(server.registry.Models))
	for _, model := range server.registry.Models {
		models = append(models, StatusModel{ID: model.ID, Application: model.Application, ConfiguredContext: model.Context, State: ModelUnloaded})
	}
	if scheduler.Allocation == "" {
		return models
	}
	switch scheduler.Allocation {
	case AllocationGufo:
		if scheduler.Upstream == "" {
			for index := range models {
				if server.registry.Models[index].Backend == textmodel.BackendGufo {
					models[index].State = ModelUnknown
					models[index].Diagnostic = "gufo residency is unavailable while the backend changes state"
				}
			}
			return models
		}
		states, diagnostics, runtimes := server.probeGufoResidency(ctx, scheduler.Upstream)
		for index := range models {
			if server.registry.Models[index].Backend != textmodel.BackendGufo {
				continue
			}
			identifier := models[index].ID
			models[index].State = states[identifier]
			models[index].Diagnostic = diagnostics[identifier]
			models[index].Runtime = runtimes[identifier]
		}
	case AllocationLlamaCPP:
		if scheduler.Upstream == "" {
			for index := range models {
				if server.registry.Models[index].Backend == textmodel.BackendLlamaCPP {
					models[index].State = ModelUnknown
					models[index].Diagnostic = "llama.cpp router residency is unavailable while the backend changes state"
				}
			}
			return models
		}
		states, diagnostics, runtimes := server.probeLlamaResidency(ctx, scheduler.Upstream)
		for index := range models {
			if server.registry.Models[index].Backend != textmodel.BackendLlamaCPP {
				continue
			}
			identifier := models[index].ID
			models[index].State = states[identifier]
			models[index].Diagnostic = diagnostics[identifier]
			models[index].Runtime = runtimes[identifier]
		}
	}
	return models
}

type gufoModelList struct {
	Data []struct {
		ID            string          `json:"id"`
		ContextLength json.RawMessage `json:"context_length"`
	} `json:"data"`
}

func (server *Server) unknownGufoResidency(diagnostic string) (map[string]ModelState, map[string]string, map[string]*ModelRuntime) {
	states := make(map[string]ModelState)
	diagnostics := make(map[string]string)
	for _, model := range server.registry.Models {
		if model.Backend == textmodel.BackendGufo {
			states[model.ID] = ModelUnknown
			diagnostics[model.ID] = diagnostic
		}
	}
	return states, diagnostics, make(map[string]*ModelRuntime)
}

// probeGufoResidency reads the single served model from gufo's OpenAI list.
// Gufo has no router, so presence means loaded and absence is unknown rather
// than a per-model state transition.
func (server *Server) probeGufoResidency(ctx context.Context, rawUpstream string) (map[string]ModelState, map[string]string, map[string]*ModelRuntime) {
	states, diagnostics, runtimes := server.unknownGufoResidency("gufo model status is unavailable")
	upstream, err := url.Parse(rawUpstream)
	if err != nil || upstream.Scheme != "http" || upstream.Host == "" {
		return states, diagnostics, runtimes
	}
	endpoint := *upstream
	endpoint.Path = "/v1/models"
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(probeContext, http.MethodGet, endpoint.String(), nil)
	response, err := server.residencyClient.Do(request)
	if err != nil {
		return states, diagnostics, runtimes
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return states, diagnostics, runtimes
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResidencyResponseBytes+1))
	if err != nil || len(body) > maxResidencyResponseBytes {
		return states, diagnostics, runtimes
	}
	var listed gufoModelList
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&listed); err != nil {
		return states, diagnostics, runtimes
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return states, diagnostics, runtimes
	}
	seen := make(map[string]bool)
	for _, entry := range listed.Data {
		model, ok := server.registry.byID[entry.ID]
		if !ok || model.Backend != textmodel.BackendGufo {
			// Never expose a model outside the frozen inventory.
			continue
		}
		if seen[entry.ID] {
			states[entry.ID] = ModelUnknown
			diagnostics[entry.ID] = "gufo listed the model more than once"
			continue
		}
		seen[entry.ID] = true
		states[entry.ID] = ModelLoaded
		diagnostics[entry.ID] = ""
		if contextLength, ok := decodePositiveInt64(entry.ContextLength); ok {
			runtimes[entry.ID] = &ModelRuntime{Context: &contextLength}
		}
	}
	for _, model := range server.registry.Models {
		if model.Backend == textmodel.BackendGufo && !seen[model.ID] {
			states[model.ID] = ModelUnknown
			diagnostics[model.ID] = "gufo did not list the model"
		}
	}
	return states, diagnostics, runtimes
}

func decodePositiveInt64(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var value int64
	if err := json.Unmarshal(raw, &value); err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

// probeLlamaResidency deliberately constructs the router's read-only /models
// endpoint with no query. The narrow decode discards paths, child arguments,
// presets, and entries outside the frozen gateway registry.
func (server *Server) probeLlamaResidency(ctx context.Context, rawUpstream string) (map[string]ModelState, map[string]string, map[string]*ModelRuntime) {
	states, diagnostics, runtimes := server.unknownLlamaResidency("llama.cpp router model status is unavailable")
	upstream, err := url.Parse(rawUpstream)
	if err != nil || upstream.Scheme != "http" || upstream.Host == "" {
		return states, diagnostics, runtimes
	}
	endpoint := *upstream
	endpoint.Path = "/models"
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(probeContext, http.MethodGet, endpoint.String(), nil)
	response, err := server.residencyClient.Do(request)
	if err != nil {
		return states, diagnostics, runtimes
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return states, diagnostics, runtimes
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResidencyResponseBytes+1))
	if err != nil || len(body) > maxResidencyResponseBytes {
		return states, diagnostics, runtimes
	}
	var listed routerModelList
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&listed); err != nil {
		return states, diagnostics, runtimes
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return states, diagnostics, runtimes
	}
	seen := map[string]bool{}
	for _, listedModel := range listed.Data {
		model, known := server.registry.Lookup(listedModel.ID)
		if !known || model.Backend != textmodel.BackendLlamaCPP {
			continue
		}
		if seen[listedModel.ID] {
			states[listedModel.ID] = ModelUnknown
			diagnostics[listedModel.ID] = "llama.cpp router reported the model more than once"
			delete(runtimes, listedModel.ID)
			continue
		}
		seen[listedModel.ID] = true
		state, diagnostic := decodeRouterModelStatus(listedModel.Status)
		states[listedModel.ID] = state
		diagnostics[listedModel.ID] = diagnostic
		if state == ModelLoaded || state == ModelSleeping {
			runtimes[listedModel.ID] = decodeRouterModelRuntime(listedModel.Meta)
		}
	}
	for identifier := range states {
		if !seen[identifier] {
			diagnostics[identifier] = "llama.cpp router did not report this frozen model"
		}
	}
	return states, diagnostics, runtimes
}

func (server *Server) unknownLlamaResidency(diagnostic string) (map[string]ModelState, map[string]string, map[string]*ModelRuntime) {
	states := map[string]ModelState{}
	diagnostics := map[string]string{}
	runtimes := map[string]*ModelRuntime{}
	for _, model := range server.registry.Models {
		if model.Backend == textmodel.BackendLlamaCPP {
			states[model.ID] = ModelUnknown
			diagnostics[model.ID] = diagnostic
		}
	}
	return states, diagnostics, runtimes
}

func decodeRouterModelRuntime(raw json.RawMessage) *ModelRuntime {
	var metadata routerModelMetadata
	if len(raw) == 0 || json.Unmarshal(raw, &metadata) != nil {
		return nil
	}
	runtime := &ModelRuntime{
		Context:         positiveInteger(metadata.Context),
		TrainingContext: positiveInteger(metadata.TrainingContext),
		Parameters:      positiveUnsignedInteger(metadata.Parameters),
		ModelBytes:      positiveUnsignedInteger(metadata.ModelBytes),
	}
	if rawType := metadata.Quantization; len(rawType) > 0 && !isJSONNull(rawType) {
		var value string
		if json.Unmarshal(rawType, &value) == nil && strings.TrimSpace(value) != "" {
			runtime.Quantization = boundedText(value, maxObservedValueRunes)
		}
	}
	if runtime.Context == nil && runtime.TrainingContext == nil && runtime.Parameters == nil && runtime.ModelBytes == nil && runtime.Quantization == "" {
		return nil
	}
	return runtime
}

func positiveInteger(raw json.RawMessage) *int64 {
	if value, ok := firstInteger(map[string]json.RawMessage{"value": raw}, "value"); ok && *value > 0 {
		return value
	}
	return nil
}

func positiveUnsignedInteger(raw json.RawMessage) *uint64 {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || value == 0 {
		return nil
	}
	return &value
}

func decodeRouterModelStatus(raw json.RawMessage) (ModelState, string) {
	var status routerModelStatus
	if len(raw) == 0 || json.Unmarshal(raw, &status) != nil {
		return ModelUnknown, "llama.cpp router returned invalid model status"
	}
	if status.Failed {
		return ModelFailed, ""
	}
	switch strings.ToLower(status.Value) {
	case "unloaded":
		return ModelUnloaded, ""
	case "downloading", "downloaded", "loading":
		return ModelLoading, ""
	case "loaded":
		return ModelLoaded, ""
	case "sleeping":
		return ModelSleeping, ""
	case "failed":
		return ModelFailed, ""
	default:
		return ModelUnknown, "llama.cpp router returned unsupported model status"
	}
}
