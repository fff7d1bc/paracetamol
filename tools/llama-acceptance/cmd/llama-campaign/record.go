package main

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

// Write only reviewed identifiers and measured results. Free-form review,
// errors, native log text, prompts, machine identities and paths stay private.
func (c *campaign) outcomeRecord(progress string) []byte {
	var out bytes.Buffer
	f := c.book.Findings
	fmt.Fprintf(&out, "# Paired llama.cpp checks, %s\n\n", c.book.Started.UTC().Format(time.DateOnly))
	c.printMilestone(&out, "Shadow", f.Shadow)
	if f.Primary != nil {
		c.printMilestone(&out, "Regular Flash-Next", *f.Primary)
	}
	c.printMilestone(&out, "Selected", milestone{Through: len(c.book.Attempts), Status: "**" + f.Selected + "**"})
	fmt.Fprintln(&out, "Full source and hardware acceptance remain separate.")
	fmt.Fprintln(&out)
	fmt.Fprintf(&out, "Planned against %d adopted updates. Reviewed risks include %s. The verified progress record has SHA-256 %s.\n\n", c.Maintenance.Completed, strings.Join(c.Spec.Risks, ", "), progress)
	if limit := c.Spec.PrefillPercent; limit != nil {
		fmt.Fprintf(&out, "The conditioned prefill limit was %g%%.\n\n", *limit)
	}
	_, _, limit := c.Spec.parameters("perf")
	repeat := "disabled"
	if c.Spec.QuietRepeat {
		repeat = "enabled"
	}
	fmt.Fprintf(&out, "The 128K time per token limit was %g%%. Quiet repeats were %s.\n\n", limit, repeat)
	for _, arm := range []string{"A", "B"} {
		b := c.Prepared[arm]
		fmt.Fprintf(&out, "- %s used upstream %s, patched tree %s, ROCm %s and image %s.\n", arm, b.Source, b.Tree, b.ROCm, c.Spec.arm(arm).ImageID)
		for _, check := range c.Spec.arm(arm).Checks {
			if check.Status != contract.Pass {
				fmt.Fprintf(&out, "- %s retained a %s %s. Review the prerequisite evidence separately.\n", arm, check.Gate, check.Status)
			}
		}
	}
	fmt.Fprintln(&out, "\n| Target | Role | Routine | Selected | Full comparison | Routine active | Total active |")
	fmt.Fprintln(&out, "| --- | --- | --- | --- | --- | ---: | ---: |")
	for _, t := range c.Maintenance.Targets {
		x, ok := f.Targets[t.Name]
		early, decision := "—", "deferred"
		if ok {
			decision = x.Selected
			if decision == "" {
				decision = "unfinished"
			}
		}
		if x.Routine != nil {
			early = x.Routine.Status
		}
		var active, before time.Duration
		for i, a := range c.book.Attempts {
			if slices.Contains(t.Presets, a.Task.Preset) {
				active += a.Finished.Sub(a.Started)
				if x.Routine != nil && i < x.Routine.Through {
					before = active
				}
			}
		}
		cutoff := "—"
		if x.Routine != nil {
			cutoff = before.Round(time.Second).String()
		}
		full := "deferred"
		if x.Full {
			full = "observed"
		} else if x.PlannedFull {
			full = "incomplete"
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s | %s | %s |\n", t.Name, t.Role, early, decision, full, cutoff, active.Round(time.Second))
	}
	fmt.Fprintln(&out, "\n## Selected checks and observations requiring review")
	fmt.Fprintln(&out, "\nA is the control and B is the candidate. Keep both arms of each group with a non-PASS observation. A missing comparison remains open.")
	for _, t := range c.Maintenance.Targets {
		x, ok := f.Targets[t.Name]
		if !ok {
			continue
		}
		fmt.Fprintf(&out, "\n### %s\n\nModel input SHA-256 %s.\n\n", t.Name, c.Tuples[t.Name])
		for _, key := range t.Presets {
			var suites []string
			for _, g := range c.Groups {
				if g.Preset == key {
					suites = append(suites, g.Suite)
				}
			}
			fmt.Fprintf(&out, "- %s scheduled %s.\n", key, strings.Join(suites, ", "))
		}
		for i, g := range c.Groups {
			if !slices.Contains(t.Presets, g.Preset) {
				continue
			}
			var observations []string
			flagged, late := false, false
			for j, a := range c.book.Attempts {
				if a.Task.Group != i {
					continue
				}
				status := string(a.Result.Status)
				if a.Result.Interrupted {
					status = "interrupted"
				} else if a.Result.Error != "" {
					status += " (blocked)"
				}
				flagged = flagged || status != string(contract.Pass)
				if x.Routine != nil && j >= x.Routine.Through {
					late = true
				}
				for _, m := range a.Result.Misses {
					status += " " + m.Case
				}
				observations = append(observations, fmt.Sprintf("%d %s %s", j+1, a.Task, status))
			}
			if !flagged {
				continue
			}
			when := ""
			if late {
				when = "After routine checks, "
			}
			fmt.Fprintf(&out, "- %s%s.\n", when, strings.Join(observations, ", "))
		}
	}
	return out.Bytes()
}
