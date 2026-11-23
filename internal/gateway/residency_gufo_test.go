package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"paracetamol/internal/textmodel"
)

func gufoResidencyServer(t *testing.T, handler http.Handler) (*Server, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	registry := Registry{
		Models: []Model{
			{ID: "gufo/fixture", Application: "gufo", Context: 262144, Backend: textmodel.BackendGufo},
		},
		byID: map[string]Model{},
	}
	registry.byID["gufo/fixture"] = registry.Models[0]
	return &Server{registry: registry, residencyClient: upstream.Client()}, upstream
}

func TestGufoResidencyMarksTheListedModelLoaded(t *testing.T) {
	server, upstream := gufoResidencyServer(t, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" || request.URL.RawQuery != "" {
			t.Fatalf("probe target=%s", request.URL.String())
		}
		_, _ = io.WriteString(writer, `{"object":"list","data":[
  {"id":"gufo/fixture","object":"model","context_length":262144,"owned_by":"gufo"}
]}`)
	}))
	defer upstream.Close()
	models := server.modelStatus(context.Background(), SchedulerStatus{Allocation: AllocationGufo, Upstream: upstream.URL})
	if len(models) != 1 || models[0].State != ModelLoaded || models[0].Diagnostic != "" {
		t.Fatalf("models=%#v", models)
	}
	if models[0].Runtime == nil || models[0].Runtime.Context == nil || *models[0].Runtime.Context != 262144 {
		t.Fatalf("runtime=%#v", models[0].Runtime)
	}
}

func TestGufoResidencyKeepsUnlistedAndForeignModelsUnknown(t *testing.T) {
	for _, body := range []string{
		`{"object":"list","data":[{"id":"foreign","context_length":4096}]}`,
		`{"object":"list","data":[]}`,
	} {
		server, upstream := gufoResidencyServer(t, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_, _ = io.WriteString(writer, body)
		}))
		models := server.modelStatus(context.Background(), SchedulerStatus{Allocation: AllocationGufo, Upstream: upstream.URL})
		upstream.Close()
		if len(models) != 1 || models[0].State != ModelUnknown || models[0].Diagnostic == "" {
			t.Fatalf("body=%s models=%#v", body, models)
		}
		if strings.Contains(models[0].Diagnostic, "foreign") {
			t.Fatalf("foreign model leaked into diagnostic: %q", models[0].Diagnostic)
		}
	}
	server, upstream := gufoResidencyServer(t, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"gufo/fixture","context_length":"invalid"}]}`)
	}))
	defer upstream.Close()
	models := server.modelStatus(context.Background(), SchedulerStatus{Allocation: AllocationGufo, Upstream: upstream.URL})
	if len(models) != 1 || models[0].State != ModelLoaded || models[0].Runtime != nil {
		t.Fatalf("models=%#v", models)
	}
}

func TestGufoResidencyRejectsMalformedAndOversizedResponses(t *testing.T) {
	for _, body := range []string{"not json", `{"data":`, strings.Repeat("x", maxResidencyResponseBytes+1)} {
		server, upstream := gufoResidencyServer(t, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_, _ = io.WriteString(writer, body)
		}))
		states, diagnostics, runtimes := server.probeGufoResidency(context.Background(), upstream.URL)
		upstream.Close()
		if states["gufo/fixture"] != ModelUnknown || diagnostics["gufo/fixture"] == "" || runtimes["gufo/fixture"] != nil {
			t.Fatalf("body=%q states=%#v diagnostics=%#v runtimes=%#v", body[:min(len(body), 20)], states, diagnostics, runtimes)
		}
	}
}

func TestGufoResidencyUnavailableWhileBackendChangesState(t *testing.T) {
	server, upstream := gufoResidencyServer(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer upstream.Close()
	models := server.modelStatus(context.Background(), SchedulerStatus{Allocation: AllocationGufo})
	if len(models) != 1 || models[0].State != ModelUnknown || models[0].Diagnostic == "" {
		t.Fatalf("models=%#v", models)
	}
}
