// Package report defines private, versioned machine records shared by maintainer tools.
package report

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

const PreflightSchema = "paracetamol.llama-acceptance.preflight.v1"
const ComparisonSchema = "paracetamol.llama-acceptance.comparison.v1"
const IncompleteDetail = "acceptance is not PASS; inspect the saved case results"

type Preflight struct {
	Schema      string `json:"schema"`
	Model       string `json:"model"`
	Route       string `json:"speculative_route"`
	Instance    string `json:"gateway_instance"`
	Inventory   string `json:"gateway_inventory"`
	ContainerID string `json:"container_id"`
	ImageID     string `json:"image_id"`
	Source      string `json:"upstream_commit"`
	SourceTree  string `json:"patched_source_tree"`
	Patches     string `json:"patches"`
	ROCm        string `json:"rocm"`
	RenderNode  string `json:"render_node"`
	ToolSHA256  string `json:"tool_sha256"`
	MatchSHA256 string `json:"match_sha256"`
}

type Comparison struct {
	Schema   string   `json:"schema"`
	Status   string   `json:"status"`
	Messages []string `json:"messages"`
	// For perf, Noisy marks a timing REVIEW eligible for a quiet repeat.
	Noisy bool `json:"noisy"`
}

type Summary struct {
	Control          string            `json:"diagnostic_control,omitempty"`
	Diagnostic       bool              `json:"diagnostic,omitempty"`
	Schema           string            `json:"schema"`
	Route            string            `json:"speculative_route"`
	Suite            string            `json:"suite"`
	Model            string            `json:"model"`
	StartedAt        string            `json:"started_at"`
	FinishedAt       string            `json:"finished_at"`
	Complete         bool              `json:"complete"`
	Status           contract.Status   `json:"status"`
	Fixtures         map[string]string `json:"fixtures"`
	ToolSHA256       string            `json:"tool_sha256"`
	Instance         string            `json:"gateway_instance"`
	Inventory        string            `json:"gateway_inventory"`
	Backend          Backend           `json:"backend"`
	GraderImage      string            `json:"grader_image,omitempty"`
	PrefillTolerance float64           `json:"prefill_regression_percent"`
	PerfTolerance    float64           `json:"perf_regression_percent"`
	Evidence         map[string]string `json:"evidence_sha256,omitempty"`
	Cases            []contract.Result `json:"cases"`
	Error            string            `json:"error,omitempty"`
}

type Backend struct {
	Trace           string            `json:"diagnostic_trace,omitempty"`
	GatewayInstance string            `json:"gateway_instance"`
	BootSession     string            `json:"boot_session_sha256"`
	Control         string            `json:"diagnostic_control,omitempty"`
	ContainerID     string            `json:"container_id"`
	ImageID         string            `json:"image_id"`
	Source          string            `json:"upstream_commit"`
	SourceTree      string            `json:"patched_source_tree"`
	Patches         string            `json:"patches"`
	ROCm            string            `json:"rocm"`
	NativeURL       string            `json:"private_native_url"`
	Arguments       []string          `json:"native_arguments"`
	Policy          map[string]string `json:"native_policy"`
	Artifacts       map[string]string `json:"artifact_sha256"`
	Template        string            `json:"template_sha256"`
	Kernel          string            `json:"kernel,omitempty"`
	Firmware        string            `json:"firmware_profile,omitempty"`
	CPUProfile      string            `json:"cpu_epp,omitempty"`
	Profile         string            `json:"profile"`
	RenderNodes     []string          `json:"render_nodes"`
	Sampling        map[string]any    `json:"sampling_policy"`
	Environment     map[string]string `json:"native_environment"`
	MemoryGuard     int64             `json:"minimum_available_memory_bytes"`
}

// NormalizedNativeArguments removes only the validated ephemeral listener port.
// Unknown flags and their order remain part of the compatibility identity.
func NormalizedNativeArguments(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("native argument evidence is missing")
	}
	result := make([]string, 0, len(args))
	seenPort := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := ""
		isPort := arg == "--port" || strings.HasPrefix(arg, "--port=")
		if !isPort {
			result = append(result, arg)
			continue
		}
		if seenPort {
			return nil, fmt.Errorf("duplicate native listener option")
		}
		seenPort = true
		if arg == "--port" {
			i++
			if i == len(args) {
				return nil, fmt.Errorf("native port has no value")
			}
			value = args[i]
		} else {
			value = strings.TrimPrefix(arg, "--port=")
		}
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("native listener port is invalid")
		}
	}
	return result, nil
}

// MatchSHA256 binds precisely the common live identity of matched arms. Source,
// image and instance identities intentionally differ; suite/grader/tolerances
// are checked separately by the completed-observation comparator.
func (s Summary) MatchSHA256() (string, error) {
	args, err := NormalizedNativeArguments(s.Backend.Arguments)
	if err != nil {
		return "", err
	}
	b := s.Backend
	fields := struct {
		Schema, Route, Model, Tool, Inventory                 string
		Fixtures                                              map[string]string
		Policy                                                map[string]string
		Sampling                                              map[string]any
		Environment                                           map[string]string
		Arguments                                             []string
		Artifacts                                             map[string]string
		Template, Boot, Kernel, Firmware, CPUProfile, Profile string
		RenderNodes                                           []string
		MemoryGuard                                           int64
	}{
		Schema: s.Schema, Route: s.Route, Model: s.Model, Tool: s.ToolSHA256, Inventory: s.Inventory,
		Fixtures: s.Fixtures, Policy: b.Policy, Sampling: b.Sampling, Environment: b.Environment,
		Arguments: args, Artifacts: b.Artifacts, Template: b.Template, Boot: b.BootSession,
		Kernel: b.Kernel, Firmware: b.Firmware, CPUProfile: b.CPUProfile, Profile: b.Profile,
		RenderNodes: b.RenderNodes, MemoryGuard: b.MemoryGuard,
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("invalid common comparison identity: %w", err)
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

// PreflightFor formats an already validated live observation; it performs no probes.
func PreflightFor(s Summary) (Preflight, error) {
	match, err := s.MatchSHA256()
	if err != nil {
		return Preflight{}, err
	}
	if len(s.Backend.RenderNodes) != 1 {
		return Preflight{}, fmt.Errorf("preflight requires exactly one render node")
	}
	b := s.Backend
	return Preflight{
		Schema: PreflightSchema, Model: s.Model, Route: s.Route, Instance: s.Instance, Inventory: s.Inventory,
		ContainerID: b.ContainerID, ImageID: b.ImageID, Source: b.Source, SourceTree: b.SourceTree,
		Patches: b.Patches, ROCm: b.ROCm, RenderNode: b.RenderNodes[0], ToolSHA256: s.ToolSHA256, MatchSHA256: match,
	}, nil
}
