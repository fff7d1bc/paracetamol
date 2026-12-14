package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/gateway"
)

func ptr[T any](v T) *T { return &v }

func markerCatalog() catalog.Catalog {
	defaults := map[string]any{"temperature": 0.7, "top_p": 0.8, "top_k": 20, "min_p": 0, "presence_penalty": 0, "repeat_penalty": 1}
	return catalog.Catalog{LlamaPresets: map[string]catalog.LlamaPreset{"test-model": {ID: "test-model", DefaultContext: 4096, SamplingPolicy: "synthetic", ReasoningControl: "effort", ReasoningDefault: "high", ReasoningOff: true, ReasoningLevels: []string{"medium", "high", "xhigh"}}}, SamplingPolicies: map[string]catalog.SamplingPolicy{"synthetic": {ID: "synthetic", Thinking: defaults, NonThinking: defaults}}}
}

func TestWarmUsesExactMarkerAndVerifiedReportWithoutRetry(t *testing.T) {
	for _, kind := range []string{"valid", "wrong-marker", "wrong-report", "bad-policy"} {
		t.Run(kind, func(t *testing.T) {
			opts := options(t)
			const key = "private-test-key-0123456789012345678901"
			managed := markerCatalog()
			posts := 0
			var report gateway.RequestReport
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(gateway.IdentityHeader, gateway.IdentityValue)
				w.Header().Set(gateway.InstanceHeader, instance)
				w.Header().Set("Content-Type", "application/json")
				if r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("missing private credential")
					http.Error(w, "denied", 401)
					return
				}
				switch {
				case r.URL.Path == "/v1/models":
					json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "test-model"}}})
				case r.URL.Path == "/paracetamol/v1/status":
					s := status(gateway.StateReady)
					s.Models[0].ConfiguredContext = 4096
					json.NewEncoder(w).Encode(s)
				case r.URL.Path == "/v1/chat/completions":
					posts++
					var request map[string]any
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Error(err)
					}
					for k, want := range map[string]any{"model": "test-model", "max_tokens": float64(128), "temperature": float64(0), "seed": float64(42), "id_slot": float64(0), "reasoning_effort": "none", "cache_prompt": false, "stream": false} {
						if request[k] != want {
							t.Errorf("%s=%v want %v", k, request[k], want)
						}
					}
					messages, ok := request["messages"].([]any)
					if !ok || len(messages) != 1 {
						t.Error("marker messages changed")
					} else if m, ok := messages[0].(map[string]any); !ok || m["role"] != "user" || m["content"] != "Return exactly SLOT_INIT_0_271828, no explanation." {
						t.Error("marker prompt changed")
					}
					id := "r" + instance + "-0000000000000001"
					controls := gateway.RequestControls{SamplingPolicy: "synthetic", SamplingMode: "non_thinking"}
					for name, value := range managed.SamplingPolicies["synthetic"].Defaults(false) {
						control := gateway.ObservedControl{Name: name, Value: fmt.Sprint(value), Source: gateway.ControlGatewayDefault}
						if v, ok := request[name]; ok {
							control.Value, control.Source, control.Provided = fmt.Sprint(v), gateway.ControlClient, true
						}
						controls.Sampling = append(controls.Sampling, control)
					}
					for _, name := range []string{"reasoning_effort", "reasoning_strength", "chat_template_kwargs.enable_thinking", "chat_template_kwargs.reasoning_effort", "chat_template_kwargs.reasoning_strength"} {
						c := gateway.ObservedControl{Name: name, Source: gateway.ControlDefault}
						if name == "reasoning_effort" {
							c.Source, c.Provided, c.Value = gateway.ControlClient, true, "none"
						}
						controls.Reasoning = append(controls.Reasoning, c)
					}
					report = gateway.RequestReport{Schema: gateway.RequestReportSchema, InstanceID: instance, InventoryFingerprint: inventory, State: "completed", Record: &gateway.RequestRecord{ID: id, SessionID: r.Header.Get(gateway.SessionIDHeader), Model: "test-model", Application: "llama-cpp", Outcome: gateway.OutcomeSucceeded, HTTPStatus: 200, Controls: controls, Completion: gateway.CompletionMetadata{Observation: gateway.CompletionAvailable, FinishReasons: []gateway.ChoiceFinishReason{{Index: 0, FinishReason: "stop"}}}, Tokens: gateway.TokenUsage{Input: ptr(int64(20)), Output: ptr(int64(8)), Cached: ptr(int64(0))}, BackendTimings: gateway.BackendTimings{PromptTokens: ptr(int64(20)), GeneratedTokens: ptr(int64(8)), PromptMilliseconds: ptr(20.0), GeneratedMilliseconds: ptr(10.0)}}}
					if kind == "wrong-report" {
						report.InventoryFingerprint = strings.Repeat("d", 64)
					}
					if kind == "bad-policy" {
						report.Record.Controls.Sampling[0].Source = gateway.ControlDefault
					}
					w.Header().Set(gateway.RequestIDHeader, id)
					answer := "SLOT_INIT_0_271828"
					if kind == "wrong-marker" {
						answer = "wrong"
					}
					json.NewEncoder(w).Encode(map[string]any{"id": "completion", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": answer}}}})
				case strings.HasPrefix(r.URL.Path, "/paracetamol/v1/requests/"):
					json.NewEncoder(w).Encode(report)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			g := &Gateway{opts: opts, URL: server.URL + "/v1", Instance: instance, Inventory: inventory, key: key}
			g.ops.status = func(context.Context, string, string, int) (gateway.Status, error) {
				return status(gateway.StateReady), nil
			}
			g.ops.catalog = func(string) (catalog.Catalog, error) { return managed, nil }
			err := g.Warm(context.Background())
			if (kind == "valid") != (err == nil) {
				t.Fatalf("kind=%s err=%v", kind, err)
			}
			if err := g.Warm(context.Background()); err == nil {
				t.Fatal("automatic warm retry allowed")
			}
			if posts != 1 {
				t.Fatalf("posts=%d", posts)
			}
			for _, name := range []string{"prefill-marker.request.json", "prefill-marker.response.json", "prefill-marker.report.json"} {
				data, err := os.ReadFile(filepath.Join(opts.Dir, "warm", name))
				if err != nil {
					t.Fatal("lost first attempt evidence", name, err)
				}
				if strings.Contains(string(data), key) {
					t.Fatal("credential leaked into evidence")
				}
			}
		})
	}
}
