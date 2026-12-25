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
	Extra          []extra     `json:"extra,omitempty"`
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

type group struct {
	Preset  string `json:"preset"`
	Suite   string `json:"suite"`
	Order   string `json:"order"`
	Why     string `json:"why"`
	Minutes int    `json:"estimated_minutes"`
}

func (g group) String() string { return g.Preset + "/" + g.Suite }
func (g group) timed() bool    { return g.Order == "ABBA" }

// Only the two original controls belong to the Flash-Next decision.
func (g group) secondary() bool { return g.Preset != "plain" && g.Preset != "dflash2" }
func (g group) shadow() bool {
	return !g.secondary() && (routine(g.Suite) || g.Suite == "perf")
}
func (g group) diagnostic() bool {
	return g.Suite == "perf-smoke" || g.Suite == "prefill-32k" || g.Suite == "enumerate"
}

func (s spec) arm(letter string) build {
	if letter == "A" {
		return s.Baseline
	}
	return s.Candidate
}

// A rotation can select conditioned prefill even for a narrow update.
// Show its cost before the operator chooses a defensible tolerance.
type scopeMode int

const (
	requireLimits scopeMode = iota
	estimateOnly
)

func (p plan) schedule(mode scopeMode) ([]group, error) {
	s, schema := p.Spec, p.Schema
	selected, err := p.risks()
	if err != nil {
		return nil, err
	}
	var extras []selection
	switch schema {
	case legacySchema, shadowSchema:
		if p.Maintenance != nil || p.Tuples != nil || len(s.Extra) != 0 {
			return nil, fmt.Errorf("legacy campaign cannot select additional targets")
		}
	case planSchema:
		if p.Maintenance == nil {
			return nil, fmt.Errorf("missing maintenance record")
		}
		if err := p.Maintenance.validate(); err != nil {
			return nil, err
		}
		extras, err = p.Maintenance.selectTargets(s)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown campaign plan schema %q", schema)
	}
	long := s.broad() || selected["attention"] || selected["kv"] || selected["speculation"]
	history, prefill := long || selected["history"], long || selected["prefill"]
	includeQwen := selected["unknown"] || selected["shared"] || selected["qwen4"]
	primary := []string{"plain", "dflash2"}
	secondary := []string{"qwen4", "mtp"}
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
	screen := func(keys []string) {
		add(keys, "smoke", "warm-up, slot marker and seven greedy cases", 4)
		add(keys, "xhigh", "independent xhigh tool and generation checks", 3)
		add(keys, "short", "strict replay, controls and protocol", 2)
	}
	models, prefillMinutes := primary, 46
	if schema == legacySchema {
		// Reconstruct v1 exactly for offline verification of published attempts.
		if includeQwen {
			models = slices.Concat(primary, secondary)
		}
		screen(models)
		add(primary, "perf-smoke", "128K absolute floors, eight-token diagnostic", 7)
		prefillMinutes = 24
	} else {
		screen(primary)
		add(primary, "lifecycle", "cancellation, slot reuse and media", 4)
		// This already enforces both absolute floors on each cold observation.
		add(primary, "perf", "cold 128K, fixed 64-token decode, 5% gate", 15)
	}
	contextChecks := func(keys []string, history, prefill bool) {
		if !prefill {
			add(keys, "prefill-32k", "cold prefill continuity, diagnostic only", 2)
		}
		if history {
			add(keys, "history", "near-limit cold and cached histories", 20)
		}
		if prefill {
			add(keys, "prefill", "32K continuity and conditioned retrieval", prefillMinutes)
		}
	}
	contextChecks(primary, history, prefill)
	if schema == legacySchema {
		add(primary, "lifecycle", "cancellation, slot reuse and media", 3)
	}
	const codingWhy = "first attempts and prescribed follow-ups"
	add(models, "coding", codingWhy, 30)
	if schema == legacySchema {
		add(primary, "perf", "cold 128K, fixed 64-token decode, 5% gate", 14)
	}
	// All routine screens precede long secondary work. The runner retains
	// their individual decisions even if a later comparison holds the update.
	for _, x := range extras {
		if x.depth == "smoke" {
			continue
		}
		screen(x.Presets)
		add(x.Presets, "lifecycle", "cancellation, slot reuse and media", 4)
	}
	for _, x := range extras {
		switch x.depth {
		case "smoke":
			add(x.Presets, "smoke", "warm-up, slot marker and seven greedy cases", 4)
		case "path", "full":
			add(x.Presets, "perf", "cold 128K, fixed 64-token decode, 5% gate", 15)
			full := x.depth == "full"
			contextChecks(x.Presets, full || history, full || prefill)
			if full {
				add(x.Presets, "coding", codingWhy, 30)
			}
		}
	}
	if schema != legacySchema && includeQwen {
		screen(secondary)
		add(secondary, "coding", codingWhy, 30)
	}
	var conditioned []string
	for _, g := range groups {
		if g.Suite == "prefill" {
			conditioned = append(conditioned, g.Preset)
		}
	}
	if len(conditioned) == 0 && s.PrefillPercent != nil {
		return nil, fmt.Errorf("omit prefill_regression_percent when no conditioned prefill is selected")
	}
	if s.PrefillPercent != nil && (*s.PrefillPercent < 0 || *s.PrefillPercent > 100 || math.IsNaN(*s.PrefillPercent)) {
		return nil, fmt.Errorf("require prefill_regression_percent in 0..100")
	}
	if mode != estimateOnly && len(conditioned) > 0 && s.PrefillPercent == nil {
		return nil, fmt.Errorf("predeclare prefill_regression_percent in 0..100 for conditioned prefill on %s", strings.Join(conditioned, ", "))
	}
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

func (p plan) print(out io.Writer, completed int) {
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
	p.printGroups(out, completed)
}

func (p plan) printGroups(out io.Writer, completed int) {
	if p.Maintenance != nil {
		p.printCoverage(out, completed)
	}
	if completed > 0 {
		fmt.Fprintf(out, "Reusing %d verified groups. Only the added groups run.\n", completed)
	}
	var total time.Duration
	for i := completed; i < len(p.Groups); i++ {
		g := p.Groups[i]
		if g.Preset == "qwen4" && g.Suite == "smoke" {
			fmt.Fprintln(out, "Additional Qwen4 35B checks for the broader decision")
		}
		fmt.Fprintf(out, "%2d  %-22s  %-4s  ~%2dm   %s\n", i+1, g, g.Order, g.Minutes, g.Why)
		total += time.Duration(g.Minutes) * time.Minute
		if g.shadow() && (i == len(p.Groups)-1 || !p.Groups[i+1].shadow()) {
			fmt.Fprintf(out, "    Record the shadow decision after ~%s and continue.\n", strings.TrimSuffix(total.String(), "0s"))
		}
	}
	fmt.Fprintf(out, "Estimated active time ~%s at full length, excluding follow-ups. No campaign deadline.\n", strings.TrimSuffix(total.String(), "0s"))
	pending := p.Groups[completed:]
	if p.Spec.QuietRepeat && slices.ContainsFunc(pending, func(g group) bool { return g.Suite == "perf" }) {
		fmt.Fprintln(out, "One quiet ABBA repeat is predeclared for each perf REVIEW with variability reaching the regression limit.")
	}
	if slices.ContainsFunc(pending, func(g group) bool { return g.Suite == "prefill" }) {
		if p.Spec.PrefillPercent == nil {
			fmt.Fprintln(out, "Conditioned prefill needs a predeclared prefill_regression_percent in 0..100 before plan or run.")
		} else {
			fmt.Fprintf(out, "Conditioned prefill tolerance %.2f%%. Estimates count all four observations. A matched known failure stops the block after A and B.\n", *p.Spec.PrefillPercent)
		}
	}
	for _, e := range p.Spec.Known {
		fmt.Fprintf(out, "Known FAIL only on fresh match   %s/%s/%s  %s\n", e.Preset, e.Suite, e.Case, e.Symptom)
	}
	if slices.ContainsFunc(p.Spec.Known, func(e exception) bool { return e.Suite == "short" }) {
		fmt.Fprintln(out, "Matched short failures trigger a separate diagnostic enumeration.")
	}
	for _, extra := range []string{"history", "prefill"} {
		if !slices.ContainsFunc(p.Groups, func(g group) bool { return !g.secondary() && g.Suite == extra }) {
			fmt.Fprintf(out, "Deferred regular Flash-Next %s per reviewed scope.\n", extra)
		}
	}
	if !slices.ContainsFunc(p.Groups, func(g group) bool { return g.Preset == "qwen4" }) {
		fmt.Fprintln(out, "Deferred qwen4 per reviewed scope.")
	}
	fmt.Fprintln(out, "Full source acceptance remains open. Separate all, native, integration and hardware gates still apply.")
}

func (p plan) printCoverage(out io.Writer, completed int) {
	r := p.Maintenance
	fmt.Fprintf(out, "Maintenance update %d    Risks %s\n", r.Completed+1, strings.Join(p.Spec.Risks, ", "))
	selections, _ := r.selectTargets(p.Spec)
	for _, t := range r.Targets {
		var minutes int
		for _, g := range p.Groups[completed:] {
			if slices.Contains(t.Presets, g.Preset) {
				minutes += g.Minutes
			}
		}
		reason := "deferred"
		switch {
		case t.Name == anchor:
			reason = "regular comparison and shadow decision"
		case t.Name == bestEffort35B && minutes > 0:
			reason = "explicit broader selection"
		}
		for _, x := range selections {
			if x.Name == t.Name {
				reason = x.depth + " — " + x.reason
			}
		}
		if minutes == 0 && slices.ContainsFunc(p.Groups[:completed], func(g group) bool { return slices.Contains(t.Presets, g.Preset) }) {
			reason = "already verified, no added checks"
		}
		last := "none recorded"
		if t.Last != nil {
			last = fmt.Sprintf("update %d %s", t.Last.Update, t.Last.Status)
		}
		if t.Incomplete != 0 {
			last += fmt.Sprintf(". Incomplete on update %d", t.Incomplete)
		}
		fmt.Fprintf(out, "  %-25s %-14s %-28s ~%3dm  %s. Last full comparison %s.\n", t.Name, t.Role, t.Path, minutes, reason, last)
	}
	if slices.Contains(p.Spec.Risks, "template") {
		fmt.Fprintln(out, "Also check hostile renders, exact prompts and direct and router tool follow-ups. Changed template bytes require a separate admission review.")
	}
}
