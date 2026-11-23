package runtime

import (
	"strings"
	"testing"
)

func gufoCommandFixture() GufoOptions {
	return GufoOptions{
		Image: "localhost/test:gufo", DataDir: "/data-root", Profile: "strix-halo",
		Model: "unsloth/model.gguf", MMProj: "unsloth/mmproj.gguf", MTP: "unsloth/mtp.gguf",
		ModelID: "unsloth-test", RenderNodes: []string{"/dev/dri/renderD128"},
		Context: 262144, OutputTokens: 16384, CacheRAMBytes: 8 << 30, Sessions: 1,
		Reasoning:       "medium",
		Sampling:        GufoSampling{Enabled: true, Temperature: 1, TopP: 0.95, TopK: 20, MinP: 0.05, PresencePenalty: 0, RepeatPenalty: 1},
		DynamicHostPort: true, AutoRemove: true,
		ContainerName: "paracetamol-gufo", ContainerRole: "application",
	}
}

func TestGufoCommandConfinement(t *testing.T) {
	command, err := GufoCommand(gufoCommandFixture(), ":rw,Z")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(command, " ")
	for _, want := range []string{
		"--rm", "--read-only", "--cap-drop all", "--security-opt no-new-privileges",
		"--device /dev/kfd", "--device /dev/dri/renderD128", "--publish 127.0.0.1::8080",
		"/data-root/content/llama-cpp/models:/content/models:ro",
		"PARACETAMOL_GUFO_MODEL=/content/models/unsloth/model.gguf",
		"PARACETAMOL_GUFO_MMPROJ=/content/models/unsloth/mmproj.gguf",
		"PARACETAMOL_GUFO_MTP_MODEL=/content/models/unsloth/mtp.gguf",
		"PARACETAMOL_GUFO_CONTEXT=262144", "PARACETAMOL_GUFO_SESSIONS=1",
		"PARACETAMOL_GUFO_REASONING=medium", "PARACETAMOL_LISTEN=0.0.0.0",
		"PARACETAMOL_PORT=8080", "PARACETAMOL_GUFO_TEMPERATURE=1",
		"PARACETAMOL_GUFO_TOP_P=0.95", "PARACETAMOL_GUFO_TOP_K=20",
		"PARACETAMOL_GUFO_MIN_P=0.05", "PARACETAMOL_GUFO_PRESENCE_PENALTY=0",
		"PARACETAMOL_GUFO_REPEAT_PENALTY=1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, forbidden := range []string{
		"--privileged", "--network host", "renderD129", ":/content/models:rw",
		"dwarfstar", "pytorch", "--cache-disk", "PARACETAMOL_SOURCE_REVISION",
	} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("unexpected %q in %s", forbidden, joined)
		}
	}
}

func TestGufoCommandAutoregressiveOmitsSidecars(t *testing.T) {
	options := gufoCommandFixture()
	options.MMProj, options.MTP, options.Reasoning = "", "", "off"
	command, err := GufoCommand(options, "")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(command, " ")
	for _, forbidden := range []string{"PARACETAMOL_GUFO_MMPROJ", "PARACETAMOL_GUFO_MTP_MODEL"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("unexpected %q in %s", forbidden, joined)
		}
	}
}

func TestGufoCommandRejectsUnsafeAndUnsupportedOptions(t *testing.T) {
	for name, mutate := range map[string]func(*GufoOptions){
		"cpu profile":        func(options *GufoOptions) { options.Profile = "cpu" },
		"other GPU profile":  func(options *GufoOptions) { options.Profile = "rdna4" },
		"multiple GPUs":      func(options *GufoOptions) { options.RenderNodes = append(options.RenderNodes, "/dev/dri/renderD129") },
		"no GPU":             func(options *GufoOptions) { options.RenderNodes = nil },
		"unaligned context":  func(options *GufoOptions) { options.Context = 262145 },
		"output at context":  func(options *GufoOptions) { options.OutputTokens = options.Context },
		"oversized cache":    func(options *GufoOptions) { options.CacheRAMBytes = 33 << 30 },
		"too many sessions":  func(options *GufoOptions) { options.Sessions = 9 },
		"unsupported effort": func(options *GufoOptions) { options.Reasoning = "high" },
		"absolute model":     func(options *GufoOptions) { options.Model = "/models/model.gguf" },
		"escaping model":     func(options *GufoOptions) { options.Model = "../model.gguf" },
		"non GGUF model":     func(options *GufoOptions) { options.Model = "unsloth/model.bin" },
		"sidecar equals model": func(options *GufoOptions) {
			options.MTP = options.Model
		},
		"empty model ID": func(options *GufoOptions) { options.ModelID = "" },
		"IPv6 publish":   func(options *GufoOptions) { options.Listen = "::1" },
		"invalid port":   func(options *GufoOptions) { options.Port = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			options := gufoCommandFixture()
			mutate(&options)
			if _, err := GufoCommand(options, ""); err == nil {
				t.Fatal("invalid options accepted")
			}
		})
	}
}
