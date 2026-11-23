package gateway

import (
	"context"
	"io"
	"strings"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/textmodel"
)

func gufoLifecycleFixture(t *testing.T, runner *lifecycleRunner) *ContainerLifecycle {
	t.Helper()
	lifecycle, err := NewContainerLifecycle(LifecycleOptions{
		InstanceID: strings.Repeat("a", 32),
		Registry: Registry{Models: []Model{{
			ID: "gufo/fixture", Application: "gufo", Backend: textmodel.BackendGufo,
			Context: 262144, MaxOutputTokens: 16384, CacheRAMBytes: 8 << 30,
			ModelDestination: "gufo/model.gguf", MMProjDestination: "gufo/mmproj.gguf", MTPDestination: "gufo/mtp.gguf",
			ReasoningControl: "effort", ReasoningLevels: []string{"medium", "xhigh"},
			ReasoningDefault: "medium", ReasoningOff: true, SamplingPolicy: "policy",
			samplingDefaults: catalog.SamplingPolicy{Thinking: map[string]any{
				"temperature": 1.0, "top_p": 0.95, "top_k": 20, "min_p": 0.05,
				"presence_penalty": 0.0, "repeat_penalty": 1.0,
			}},
		}}},
		DataRoot: "/data", Profile: "strix-halo", RenderNodes: []string{"/dev/dri/renderD128"},
		LlamaBackend: "rocm", LlamaModelsMax: 1, LlamaSlots: 4, RouterPreset: "",
		Runner: runner, Log: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return lifecycle
}

func TestGufoLifecycleCommandConfinement(t *testing.T) {
	lifecycle := gufoLifecycleFixture(t, &lifecycleRunner{})
	command, port, readiness, err := lifecycle.command(AllocationGufo)
	if err != nil {
		t.Fatal(err)
	}
	if port != 8080 || readiness != "/health" {
		t.Fatalf("port=%d readiness=%q", port, readiness)
	}
	joined := strings.Join(command, " ")
	for _, want := range []string{
		"--name paracetamol-gateway-gufo",
		"--label io.github.fff7d1bc.paracetamol.gateway.instance=" + strings.Repeat("a", 32),
		"--read-only", "--cap-drop all", "--security-opt no-new-privileges",
		"--publish 127.0.0.1::8080/tcp", "--label io.github.fff7d1bc.paracetamol.role=gateway-backend",
		"--device /dev/kfd", "--device /dev/dri/renderD128",
		"PARACETAMOL_GUFO_MODEL=/content/models/gufo/model.gguf",
		"PARACETAMOL_GUFO_MMPROJ=/content/models/gufo/mmproj.gguf",
		"PARACETAMOL_GUFO_MTP_MODEL=/content/models/gufo/mtp.gguf",
		"PARACETAMOL_GUFO_MODEL_ID=gufo/fixture",
		"PARACETAMOL_GUFO_SESSIONS=4",
		"PARACETAMOL_GUFO_TEMPERATURE=1", "PARACETAMOL_GUFO_TOP_P=0.95",
		"PARACETAMOL_GUFO_TOP_K=20", "PARACETAMOL_GUFO_MIN_P=0.05",
		"PARACETAMOL_GUFO_PRESENCE_PENALTY=0", "PARACETAMOL_GUFO_REPEAT_PENALTY=1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, forbidden := range []string{"PARACETAMOL_LLAMA", "models.ini", "--target"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("unexpected %q in %s", forbidden, joined)
		}
	}
}

func TestGufoLifecycleRejectsMultipModelsAndRouterPreset(t *testing.T) {
	for name, mutate := range map[string]func(*LifecycleOptions){
		"two models": func(options *LifecycleOptions) {
			options.Registry.Models = append(options.Registry.Models, Model{ID: "gufo/second", Application: "gufo", Backend: textmodel.BackendGufo})
		},
		"router preset": func(options *LifecycleOptions) { options.RouterPreset = "/data/models.ini" },
		"vulkan":        func(options *LifecycleOptions) { options.LlamaBackend = "vulkan" },
		"models max":    func(options *LifecycleOptions) { options.LlamaModelsMax = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			options := LifecycleOptions{
				InstanceID: strings.Repeat("a", 32), DataRoot: "/data", Profile: "strix-halo",
				RenderNodes: []string{"/dev/dri/renderD128"}, LlamaBackend: "rocm",
				LlamaModelsMax: 1, LlamaSlots: 4, Runner: &lifecycleRunner{}, Log: io.Discard,
				Registry: Registry{Models: []Model{{
					ID: "gufo/fixture", Application: "gufo", Backend: textmodel.BackendGufo,
					Context: 262144, MaxOutputTokens: 16384, SamplingPolicy: "policy",
				}}},
			}
			mutate(&options)
			if _, err := NewContainerLifecycle(options); err == nil {
				t.Fatal("invalid Gufo lifecycle accepted")
			}
		})
	}
}

func TestGufoPreflightRejectsAnotherManagedEngine(t *testing.T) {
	runner := &lifecycleRunner{conflict: "paracetamol-llama-cpp"}
	lifecycle := gufoLifecycleFixture(t, runner)
	err := lifecycle.Preflight(context.Background(), []Allocation{AllocationGufo})
	if err == nil || !strings.Contains(err.Error(), "while managed llama-cpp container") {
		t.Fatalf("err=%v", err)
	}
}
