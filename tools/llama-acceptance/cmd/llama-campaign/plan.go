package main

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

// Specs describe reviewed inputs, never commands or arbitrary suites. The
// runner expands them before the first observation and freezes that expansion.
type spec struct {
	Baseline       build       `json:"baseline"`
	Candidate      build       `json:"candidate"`
	DataDir        string      `json:"data_dir"`
	RenderNode     string      `json:"render_node"`
	Port           int         `json:"port,omitempty"`
	SmokeGrader    string      `json:"smoke_grader"`
	CodingGrader   string      `json:"coding_grader"`
	Review         string      `json:"review"`
	Risks          []string    `json:"risks"`
	PrefillPercent *float64    `json:"prefill_regression_percent,omitempty"`
	QuietRepeat    bool        `json:"quiet_repeat,omitempty"`
	Known          []exception `json:"known,omitempty"`
}

type build struct {
	Checkout   string         `json:"checkout"`
	Controller string         `json:"controller"`
	Image      string         `json:"image"`
	ImageID    string         `json:"image_id"`
	Checks     []prerequisite `json:"checks"`
}

// Build logs and native probe formats vary by change. Freeze the maintainer's
// explicit assessment and its exact evidence, without inferring a verdict from
// the presence of a log or a successful build.
type prerequisite struct {
	Gate       string          `json:"gate"`
	File       string          `json:"file"`
	Status     contract.Status `json:"status"`
	KnownIssue string          `json:"known_issue,omitempty"`
}

type exception struct {
	Preset  string `json:"preset"`
	Suite   string `json:"suite"`
	Case    string `json:"case"`
	Symptom string `json:"symptom"`
}

type preset struct {
	Model string
	Route string
}

const flash = "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl"
const qwen = "unsloth-qwen4-35b-a3b-ud-q8-k-xl"

var presets = map[string]preset{
	"plain":   {flash, "off"},
	"dflash2": {flash + "-dflash2", "dflash2"},
	"qwen4":   {qwen, "off"},
	"mtp":     {qwen + "-mtp", "mtp"},
}

type group struct {
	Preset  string `json:"preset"`
	Suite   string `json:"suite"`
	Order   string `json:"order"`
	Why     string `json:"why"`
	Minutes int    `json:"estimated_minutes"`
}

func (g group) String() string { return g.Preset + "/" + g.Suite }
func (g group) timed() bool    { return g.Order == "ABBA" }
func (g group) diagnostic() bool {
	return g.Suite == "perf-smoke" || g.Suite == "prefill-32k" || g.Suite == "enumerate"
}

func (s spec) arm(letter string) build {
	if letter == "A" {
		return s.Baseline
	}
	return s.Candidate
}

func (s spec) groups() ([]group, error) {
	if strings.TrimSpace(s.Review) == "" || len(s.Risks) == 0 {
		return nil, fmt.Errorf("require change review and explicit risks (normal, history, prefill, qwen4, shared or unknown)")
	}
	selected := map[string]bool{}
	for _, risk := range s.Risks {
		if selected[risk] {
			return nil, fmt.Errorf("duplicate risk %q", risk)
		}
		switch risk {
		case "normal", "unknown", "shared":
			if len(s.Risks) != 1 {
				return nil, fmt.Errorf("use %q alone", risk)
			}
		case "history", "prefill", "qwen4":
		default:
			return nil, fmt.Errorf("unknown risk %q", risk)
		}
		selected[risk] = true
	}
	broad := selected["unknown"] || selected["shared"]
	history, prefill, includeQwen := broad || selected["history"], broad || selected["prefill"], broad || selected["qwen4"]
	if prefill != (s.PrefillPercent != nil) || (prefill && (*s.PrefillPercent < 0 || *s.PrefillPercent > 100 || math.IsNaN(*s.PrefillPercent))) {
		return nil, fmt.Errorf("set prefill_regression_percent in 0..100 exactly when selecting conditioned prefill")
	}
	primary := []string{"plain", "dflash2"}
	models := slices.Clone(primary)
	if includeQwen {
		models = append(models, "qwen4", "mtp")
	}
	var groups []group
	// Pair estimates are rounded planning aids for gfx1151. Nothing here
	// imposes a timeout, changes a fixture budget or substitutes for evidence.
	add := func(keys []string, suite, why string, minutes int) {
		order := "AB"
		if suite == "perf" || suite == "prefill" {
			order = "ABBA"
		}
		for _, key := range keys {
			g := group{key, suite, order, why, minutes}
			if key == "qwen4" || key == "mtp" {
				g.Why += " (Qwen4 or shared path)"
			}
			groups = append(groups, g)
		}
	}
	add(models, "smoke", "warm-up, slot marker and seven greedy cases", 4)
	add(models, "xhigh", "independent xhigh tool and generation checks", 3)
	add(models, "short", "strict replay, controls and protocol", 2)
	add(primary, "perf-smoke", "128K absolute floors, eight-token diagnostic", 7)
	if !prefill {
		add(primary, "prefill-32k", "cold prefill continuity, diagnostic only", 2)
	}
	if history {
		add(primary, "history", "near-limit cold and cached histories", 20)
	}
	if prefill {
		add(primary, "prefill", "32K continuity and conditioned retrieval", 24)
	}
	add(primary, "lifecycle", "cancellation, slot reuse and media", 3)
	add(models, "coding", "first attempts and prescribed follow-ups", 30)
	add(primary, "perf", "cold 128K, fixed 64-token decode, 5% gate", 14)
	seen := map[[3]string]bool{}
	for _, e := range s.Known {
		key := [3]string{e.Preset, e.Suite, e.Case}
		if seen[key] || !slices.ContainsFunc(groups, func(g group) bool { return g.Preset == e.Preset && g.Suite == e.Suite }) || !e.valid() {
			return nil, fmt.Errorf("invalid, duplicate or unselected exception for %s/%s/%s", e.Preset, e.Suite, e.Case)
		}
		seen[key] = true
	}
	return groups, nil
}

func (e exception) valid() bool {
	if e.Suite == "smoke" {
		return e.Case == "coding-short" && e.Symptom == "empty-code-at-limit"
	}
	if !strings.HasPrefix(e.Symptom, "answer-sha256:") || !hexID(strings.TrimPrefix(e.Symptom, "answer-sha256:"), 64) {
		return false
	}
	switch e.Suite {
	case "short":
		return strings.HasPrefix(e.Case, "off-replay-")
	case "history":
		return strings.HasPrefix(e.Case, "history-")
	case "prefill":
		return strings.HasPrefix(e.Case, "condition-") || e.Case == "prefill-32k-cold"
	}
	return false
}

func (p plan) print(out io.Writer) {
	fmt.Fprintf(out, "Bounded gateway campaign on gfx1151     A baseline   B candidate\n%s\n", p.Spec.Review)
	for _, letter := range []string{"A", "B"} {
		b := p.Spec.arm(letter)
		fmt.Fprintf(out, "%s  %s  %s\n", letter, b.Image, b.ImageID)
		for _, c := range b.Checks {
			if c.Status != contract.Pass {
				fmt.Fprintf(out, "   %s %s  %s\n", c.Gate, c.Status, c.KnownIssue)
			}
		}
	}
	total := 0
	for i, g := range p.Groups {
		fmt.Fprintf(out, "%2d  %-22s  %-4s  ~%2dm   %s\n", i+1, g, g.Order, g.Minutes, g.Why)
		total += g.Minutes
	}
	fmt.Fprintf(out, "Estimated active time ~%s before early stops or follow-ups. No campaign deadline.\n", time.Duration(total)*time.Minute)
	if p.Spec.QuietRepeat {
		fmt.Fprintln(out, "One additional quiet ABBA block per noisy perf REVIEW is predeclared.")
	}
	if p.Spec.PrefillPercent != nil {
		fmt.Fprintf(out, "Conditioned prefill tolerance %.2f%%.\n", *p.Spec.PrefillPercent)
	}
	for _, e := range p.Spec.Known {
		fmt.Fprintf(out, "Known FAIL only on fresh match   %s/%s/%s  %s\n", e.Preset, e.Suite, e.Case, e.Symptom)
	}
	if slices.ContainsFunc(p.Spec.Known, func(e exception) bool { return e.Suite == "short" }) {
		fmt.Fprintln(out, "Matched short failures trigger a separate diagnostic enumeration.")
	}
	for _, extra := range []string{"history", "prefill", "qwen4"} {
		if !slices.ContainsFunc(p.Groups, func(g group) bool { return g.Suite == extra || g.Preset == extra }) {
			fmt.Fprintf(out, "Deferred %s per reviewed scope.\n", extra)
		}
	}
	fmt.Fprintln(out, "Full source acceptance remains open. Separate all, native, integration and hardware gates still apply.")
}
