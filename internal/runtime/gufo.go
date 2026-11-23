package runtime

import (
	"fmt"
	"net"
	"path"
	"strconv"
	"strings"

	"paracetamol/internal/config"
	"paracetamol/internal/podman"
	"paracetamol/internal/storage"
)

// GufoSampling is the reviewed server-side default set. It is overridable per
// request; the direct app applies the thinking branch of the preset policy.
type GufoSampling struct {
	Enabled                                                 bool
	Temperature, TopP, MinP, PresencePenalty, RepeatPenalty float64
	TopK                                                    int
}

// GufoOptions describes one managed Gufo server. Model, MMProj and MTP are
// destinations relative to the managed llama-models content root; they are
// mounted below /content/models like llama.cpp content and never copied.
type GufoOptions struct {
	Image, DataDir, Profile     string
	Model, MMProj, MTP, ModelID string
	RenderNodes                 []string
	Listen                      string
	Context                     int64
	OutputTokens                int64
	CacheRAMBytes               int64
	Sessions                    int
	Reasoning                   string
	Sampling                    GufoSampling
	Port                        int
	Detach                      bool
	Unconfined                  bool
	DynamicHostPort             bool
	AutoRemove                  bool
	ContainerName               string
	ContainerRole               string
}

func gufoManagedGGUF(value, field string) error {
	if value == "" || path.IsAbs(value) || path.Clean(value) != value || value == "." ||
		strings.HasPrefix(value, "../") || !strings.HasSuffix(strings.ToLower(value), ".gguf") {
		return fmt.Errorf("Gufo %s must be a managed .gguf path", field)
	}
	return nil
}

func GufoCommand(options GufoOptions, volumeSuffix string) ([]string, error) {
	application, _ := config.ApplicationByID("gufo")
	if options.Profile != "auto" && options.Profile != "strix-halo" || len(options.RenderNodes) != 1 {
		return nil, fmt.Errorf("Gufo requires Strix Halo and exactly one render node")
	}
	if options.Context < 4096 || options.Context > 262144 || options.Context%1024 != 0 ||
		options.OutputTokens < 1 || options.OutputTokens >= options.Context {
		return nil, fmt.Errorf("invalid Gufo context or output limit")
	}
	if options.CacheRAMBytes < 0 || options.CacheRAMBytes > 32<<30 {
		return nil, fmt.Errorf("Gufo RAM cache must be between 0 and 34359738368 bytes")
	}
	if options.Sessions == 0 {
		options.Sessions = 1
	}
	if options.Sessions < 1 || options.Sessions > 8 {
		return nil, fmt.Errorf("Gufo sessions must be between 1 and 8")
	}
	if options.Reasoning != "off" && options.Reasoning != "medium" && options.Reasoning != "xhigh" {
		return nil, fmt.Errorf("Gufo reasoning must be off, medium, or xhigh")
	}
	if err := gufoManagedGGUF(options.Model, "model"); err != nil {
		return nil, err
	}
	for _, sidecar := range []struct {
		field string
		value string
	}{{"vision projector", options.MMProj}, {"MTP sidecar", options.MTP}} {
		if sidecar.value == "" {
			continue
		}
		if err := gufoManagedGGUF(sidecar.value, sidecar.field); err != nil {
			return nil, err
		}
		if sidecar.value == options.Model {
			return nil, fmt.Errorf("Gufo %s must differ from the model", sidecar.field)
		}
	}
	if options.ModelID == "" {
		return nil, fmt.Errorf("Gufo requires a model identifier")
	}
	if options.ContainerName == "" {
		options.ContainerName = application.ContainerName
	}
	if options.ContainerRole == "" {
		options.ContainerRole = "application"
	}
	if options.Listen == "" {
		options.Listen = config.DefaultListen
	}
	if ip := net.ParseIP(options.Listen); ip == nil || ip.To4() == nil {
		return nil, fmt.Errorf("Gufo direct publication requires an IPv4 address; use the gateway for IPv6")
	}
	if options.Port == 0 {
		options.Port = application.Port
	}
	if options.Port < 1 || options.Port > 65535 {
		return nil, fmt.Errorf("invalid Gufo port")
	}
	layout := storage.Layout{Root: options.DataDir}
	command := []string{"podman", "run"}
	if options.AutoRemove {
		command = append(command, "--rm")
	}
	command = append(command, "--userns", "keep-id", "--umask", podman.CurrentUmask(), "--name", options.ContainerName)
	command = append(command, podman.ManagedArguments("gufo", options.ContainerRole)...)
	command = append(command, "--read-only", "--cap-drop", "all", "--security-opt", "no-new-privileges", "--pids-limit", "2048", "--ulimit", "core=0:0", "--shm-size", "8g", "--tmpfs", "/tmp:rw,nosuid,nodev,size=1g",
		"--volume", layout.Application("gufo")+":/data"+volumeSuffix,
		"--volume", layout.LlamaModels()+":/content/models"+readOnlyManagedSuffix(volumeSuffix))
	for _, setting := range [][2]string{
		{"PARACETAMOL_PROFILE", options.Profile},
		{"PARACETAMOL_GUFO_MODEL", "/content/models/" + options.Model},
		{"PARACETAMOL_GUFO_MODEL_ID", options.ModelID},
		{"PARACETAMOL_GUFO_CONTEXT", fmt.Sprint(options.Context)},
		{"PARACETAMOL_GUFO_OUTPUT_TOKENS", fmt.Sprint(options.OutputTokens)},
		{"PARACETAMOL_GUFO_CACHE_RAM_BYTES", fmt.Sprint(options.CacheRAMBytes)},
		{"PARACETAMOL_GUFO_SESSIONS", fmt.Sprint(options.Sessions)},
		{"PARACETAMOL_GUFO_REASONING", options.Reasoning},
		{"PARACETAMOL_LISTEN", "0.0.0.0"},
		{"PARACETAMOL_PORT", fmt.Sprint(options.Port)},
	} {
		command = env(command, setting[0], setting[1])
	}
	if options.MMProj != "" {
		command = env(command, "PARACETAMOL_GUFO_MMPROJ", "/content/models/"+options.MMProj)
	}
	if options.MTP != "" {
		command = env(command, "PARACETAMOL_GUFO_MTP_MODEL", "/content/models/"+options.MTP)
	}
	if options.Sampling.Enabled {
		command = env(command, "PARACETAMOL_GUFO_TEMPERATURE", formatFloat(options.Sampling.Temperature))
		command = env(command, "PARACETAMOL_GUFO_TOP_P", formatFloat(options.Sampling.TopP))
		command = env(command, "PARACETAMOL_GUFO_TOP_K", options.Sampling.TopK)
		command = env(command, "PARACETAMOL_GUFO_MIN_P", formatFloat(options.Sampling.MinP))
		command = env(command, "PARACETAMOL_GUFO_PRESENCE_PENALTY", formatFloat(options.Sampling.PresencePenalty))
		command = env(command, "PARACETAMOL_GUFO_REPEAT_PENALTY", formatFloat(options.Sampling.RepeatPenalty))
	}
	command = append(command, publicationNetwork(options.Listen)...)
	publication := publishedPort(options.Listen, options.Port)
	if options.DynamicHostPort {
		publication = dynamicallyPublishedPort(options.Listen, options.Port)
	}
	command = append(command, "--publish", publication)
	command = append(command, gpuDeviceArguments(options.RenderNodes)...)
	if options.Unconfined {
		command = append(command, "--security-opt", "seccomp=unconfined")
	}
	if options.Detach {
		command = append(command, "--detach")
	}
	return append(command, options.Image), nil
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
