package main

import (
	"fmt"
	"slices"
	"strings"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

// Separate the short per-target decision from the regular Flash-Next shadow,
// which also includes performance. Never attribute a different model's hold
// or a shared native result to this target's individual checks.
type coverageResult struct {
	Routine     *milestone `json:"routine,omitempty"`
	Selected    string     `json:"selected,omitempty"`
	Later       []string   `json:"after_routine,omitempty"`
	PlannedFull bool       `json:"full_scheduled"`
	Full        bool       `json:"full_comparison"`
}

var routineSuites = []string{"smoke", "xhigh", "short", "lifecycle"}
var extendedSuites = []string{"history", "coding", "prefill", "perf"}

func routine(suite string) bool { return slices.Contains(routineSuites, suite) }

// Require every route, even when expanding an earlier plan that already
// contains a 32K diagnostic. That observation cannot count as full prefill.
func (t target) coveredBy(groups map[string][]string, suites []string) bool {
	for _, key := range t.Presets {
		for _, suite := range suites {
			if !slices.Contains(groups[key], suite) {
				return false
			}
		}
	}
	return true
}

// Replay has already checked order, comparison inputs, and the exact boundary
// of each group. Count only complete paired comparisons for rotation. A
// matching known FAIL can finish a group without its dependent comparison.
func (p plan) coverage(d decision, attempts []attempt) map[string]coverageResult {
	results := map[string]coverageResult{}
	groups := map[string][]string{}
	for _, g := range p.Groups {
		groups[g.Preset] = append(groups[g.Preset], g.Suite)
	}
	for _, t := range p.Maintenance.Targets {
		last, lastRoutine := -1, -1
		for i, g := range p.Groups {
			if !slices.Contains(t.Presets, g.Preset) {
				continue
			}
			last = i
			if routine(g.Suite) {
				lastRoutine = i
			}
		}
		if last < 0 {
			continue
		}
		screened := t.coveredBy(groups, routineSuites)
		result := coverageResult{PlannedFull: screened && t.coveredBy(groups, extendedSuites)}
		var early []string
		through, stop := 0, ""
		complete := true
		for i, a := range attempts {
			if !slices.Contains(t.Presets, a.Task.Preset) || a.Result.Interrupted || a.Finished.IsZero() {
				continue
			}
			if i == len(attempts)-1 && (d.Status == "HOLD" || d.Status == "BLOCKED") {
				stop = d.Status
			}
			if a.Task.Group <= lastRoutine {
				through = i + 1
			}
			if a.Result.Status == contract.Pass && a.Result.Error == "" {
				continue
			}
			if a.Result.Status == contract.Fail || a.Result.Status == contract.Blocked || a.Result.Error != "" {
				complete = false
			}
			msg := fmt.Sprintf("attempt %d %s %s", i+1, a.Task, a.Result.Status)
			var cases []string
			for _, m := range a.Result.Misses {
				cases = append(cases, m.Case)
			}
			if len(cases) > 0 {
				msg += " " + strings.Join(cases, ", ")
			}
			if !screened || a.Task.Group <= lastRoutine {
				early = append(early, msg)
			} else {
				result.Later = append(result.Later, msg)
			}
		}
		if screened && (lastRoutine < d.Done || stop != "" && through == len(attempts)) {
			status := ""
			if through == len(attempts) {
				status = stop
			}
			result.Routine = &milestone{through, verdict(status, early), early}
		}
		if stop != "" || last < d.Done {
			result.Selected = verdict(stop, append(slices.Clone(early), result.Later...))
			result.Full = stop == "" && complete && result.Routine != nil && result.PlannedFull
		}
		results[t.Name] = result
	}
	return results
}
