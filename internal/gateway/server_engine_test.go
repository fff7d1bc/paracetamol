package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"paracetamol/internal/textmodel"
)

func engineErrorServer(t *testing.T, model Model, foreign map[string]string) *httptest.Server {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(upstream.Close)
	parsed, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewScheduler(fixedLifecycle{url: parsed}, QueueLimit, nil)
	if err != nil {
		t.Fatal(err)
	}
	registry := Registry{
		Models: []Model{model}, Foreign: foreign, Fingerprint: "fixture",
		byID: map[string]Model{model.ID: model},
	}
	server, err := NewServer(registry, scheduler, io.Discard, ServerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server)
	t.Cleanup(func() {
		testServer.Close()
		_ = scheduler.Shutdown(t.Context())
	})
	return testServer
}

func postEngineError(t *testing.T, base, model string) (int, string) {
	t.Helper()
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`
	response, err := http.Post(base+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, payload.Error.Code + "|" + payload.Error.Message
}

func TestServerRejectsForeignEngineWithRestartGuidance(t *testing.T) {
	server := engineErrorServer(t, Model{ID: "fixture", Application: "llama-cpp", Backend: textmodel.BackendLlamaCPP},
		map[string]string{"foreign-gufo": "gufo", "llama-hidden": "llama-cpp", "ambiguous": ""})
	status, body := postEngineError(t, server.URL, "foreign-gufo")
	if status != http.StatusConflict || !strings.Contains(body, "engine_not_selected") ||
		!strings.Contains(body, "serving llama.cpp") || !strings.Contains(body, "run gateway -a gufo") {
		t.Fatalf("status=%d body=%s", status, body)
	}
	status, body = postEngineError(t, server.URL, "llama-hidden")
	if status != http.StatusNotFound || !strings.Contains(body, "model_not_found") {
		t.Fatalf("same-engine hidden model: status=%d body=%s", status, body)
	}
	status, body = postEngineError(t, server.URL, "ambiguous")
	if status != http.StatusNotFound || !strings.Contains(body, "model_not_found") {
		t.Fatalf("ambiguous model: status=%d body=%s", status, body)
	}
	status, body = postEngineError(t, server.URL, "unknown")
	if status != http.StatusNotFound || !strings.Contains(body, "model_not_found") {
		t.Fatalf("unknown model: status=%d body=%s", status, body)
	}
}

func TestServerRejectsLlamaRequestWhileServingGufo(t *testing.T) {
	server := engineErrorServer(t, Model{ID: "fixture", Application: "gufo", Backend: textmodel.BackendGufo},
		map[string]string{"llama-fixture": "llama-cpp", "gufo-hidden": "gufo", "model-dflash2": "llama-cpp"})
	status, body := postEngineError(t, server.URL, "llama-fixture")
	if status != http.StatusConflict || !strings.Contains(body, "serving gufo") || !strings.Contains(body, "run gateway -a llama-cpp") {
		t.Fatalf("status=%d body=%s", status, body)
	}
	status, body = postEngineError(t, server.URL, "gufo-hidden")
	if status != http.StatusNotFound || !strings.Contains(body, "model_not_found") {
		t.Fatalf("unexposed gufo model: status=%d body=%s", status, body)
	}
	status, body = postEngineError(t, server.URL, "model-dflash2")
	if status != http.StatusConflict || !strings.Contains(body, "engine_not_selected") {
		t.Fatalf("DFlash2-only model under Gufo: status=%d body=%s", status, body)
	}
}
