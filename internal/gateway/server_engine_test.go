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

func notFoundServer(t *testing.T, model Model) *httptest.Server {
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
		Models: []Model{model}, Fingerprint: "fixture",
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

func postModelError(t *testing.T, base, model string) (int, string) {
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

// Every unserved identifier is a plain 404: one engine per process means there
// is no second engine to name, and a restart hint would be a guess.
func TestServerRejectsUnknownModel(t *testing.T) {
	for _, identifier := range []string{"retired-model", "other/qwen", "unsloth-qwen3.8-27b-ud-q8-k-xl-dflash2"} {
		server := notFoundServer(t, Model{ID: "fixture", Application: "llama-cpp", Backend: textmodel.BackendLlamaCPP})
		status, body := postModelError(t, server.URL, identifier)
		if status != http.StatusNotFound || !strings.Contains(body, "model_not_found") {
			t.Fatalf("model %q: status=%d body=%s", identifier, status, body)
		}
	}
}
