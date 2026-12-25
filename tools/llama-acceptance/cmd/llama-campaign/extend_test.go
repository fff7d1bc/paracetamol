package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func TestExtensionOnlyAppendsVerifiedWork(t *testing.T) {
	c := fixture(t)
	ctx := context.Background()
	d, err := c.advance(ctx, fakeDriver(t, func(k task) outcome {
		if k.String() == "plain/perf compare" {
			return outcome{Status: contract.Review, Comparison: &report.Comparison{Status: "REVIEW"}}
		}
		return success(k)
	}), io.Discard)
	if err != nil || d.Status != "REVIEW" {
		t.Fatal(d, err)
	}
	original, shadow := slices.Clone(c.book.Attempts), d.Findings.Shadow
	planSHA := c.book.PlanSHA
	scope := c.Spec
	tolerance := 10.
	for _, risk := range []string{"history", "prefill", "qwen4"} {
		if risk == "history" {
			scope.Risks = nil
			scope.Known = []exception{{"plain", "history", "history-cold", "answer-sha256:" + strings.Repeat("c", 64)}}
		}
		if risk == "prefill" {
			scope.PrefillPercent = &tolerance
		}
		scope.Review = "add " + risk
		scope.Risks = append(scope.Risks, risk)
		next := testPlan(t, scope)
		done := len(c.Groups)
		if err := c.extend(next); err != nil {
			t.Fatal(risk, err)
		}
		var preview bytes.Buffer
		c.plan.print(&preview, done)
		if !strings.Contains(preview.String(), "Reusing") || strings.Contains(preview.String(), "plain/smoke") {
			t.Fatal("preview re-counts complete groups", preview.String())
		}
		c.book.Epoch++
		if err := c.save(atomicfile.ReplaceRegular); err != nil {
			t.Fatal(err)
		}
		// Restore even when stopped before beginning the first added task.
		if err := c.load(); err != nil || !reflect.DeepEqual(next, c.latest()) {
			t.Fatal("wrong expanded review on disk", err)
		}
		if !reflect.DeepEqual(c.book.Findings.Shadow, shadow) || c.book.Findings.Selected != "" {
			t.Fatal("did not preserve the independent checkpoint", c.book.Findings)
		}
		var order string
		d, err := c.advance(ctx, fakeDriver(t, func(k task) outcome {
			if k.Group < done || (risk == "qwen4" && !c.Groups[k.Group].secondary()) || (risk != "qwen4" && k.Suite != risk) {
				t.Fatal("repeated or unexpected work", k)
			}
			if k.Arm != "compare" {
				order += k.Arm
			}
			return success(k)
		}), io.Discard)
		if err != nil || d.Status != "REVIEW" || d.Findings.Primary.Status != "REVIEW" || !reflect.DeepEqual(d.Findings.Shadow, shadow) ||
			order != map[string]string{"history": "ABAB", "prefill": "ABBAABBA", "qwen4": strings.Repeat("AB", 8)}[risk] {
			t.Fatal("lost original review or spliced work", risk, order, d, err)
		}
		if err := c.load(); err != nil {
			t.Fatal(err)
		}
	}
	if c.book.PlanSHA != planSHA || !reflect.DeepEqual(c.book.Attempts[:len(original)], original) {
		t.Fatal("replaced frozen plan or attempts")
	}
	c.book.Extensions[0].Plan.Spec.Review += " changed"
	if err := c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if err := c.load(); err == nil || !strings.Contains(err.Error(), "changed scope") {
		t.Fatal("accepted changed expansion", err)
	}
}

func TestExtensionRejectsDriftAndRetroactiveExceptions(t *testing.T) {
	exceptionA := exception{"plain", "short", "off-replay-1", "answer-sha256:" + strings.Repeat("a", 64)}
	makePlan := func(broad bool) plan {
		s := spec{Review: "prefill", Risks: []string{"prefill"}, Known: []exception{exceptionA},
			Baseline: build{ImageID: "original"}, PrefillPercent: new(10.)}
		if broad {
			s.Review, s.Risks = "also history and Qwen4", []string{"shared"}
		}
		p := testPlan(t, s)
		p.Tools, p.Boot = map[string]string{checker: "kit"}, "boot"
		p.Prepared = map[string]prepared{}
		for _, letter := range []string{"A", "B"} {
			b := prepared{Revision: "git", Evidence: map[string]string{"reviewed.log": "hash"}, Inventory: map[string]string{}, Templates: map[string]string{}}
			for _, g := range p.Groups {
				b.Inventory[g.Preset] = "verified"
				b.Templates[g.Preset] = "template"
			}
			p.Prepared[letter] = b
		}
		return p
	}
	before, after := makePlan(false), makePlan(true)
	if _, err := before.widen(after); err != nil {
		t.Fatal(err)
	}
	if _, err := after.widen(before); err == nil {
		t.Fatal("removed previously selected checks")
	}
	if _, err := before.widen(before); err == nil {
		t.Fatal("accepted duplicate work")
	}
	for name, modify := range map[string]func(*plan){
		"image":      func(n *plan) { n.Spec.Baseline.ImageID += "!" },
		"boot":       func(n *plan) { n.Boot += "!" },
		"checker":    func(n *plan) { n.Tools[checker] += "!" },
		"prefill":    func(n *plan) { *n.Spec.PrefillPercent = 11 },
		"repeat":     func(n *plan) { n.Spec.QuietRepeat = true },
		"port":       func(n *plan) { n.Spec.Port++ },
		"grader":     func(n *plan) { n.Spec.CodingGrader += "!" },
		"template":   func(n *plan) { n.Prepared["A"].Templates["plain"] += "!" },
		"inventory":  func(n *plan) { n.Prepared["B"].Inventory["dflash2"] += "!" },
		"log":        func(n *plan) { n.Prepared["B"].Evidence["reviewed.log"] += "!" },
		"checkout":   func(n *plan) { a := n.Prepared["A"]; a.Revision += "!"; n.Prepared["A"] = a },
		"schedule":   func(n *plan) { n.Groups[0].Order = "BA" },
		"dropped":    func(n *plan) { n.Spec.Known = nil },
		"changed":    func(n *plan) { n.Spec.Known[0].Case += "-2" },
		"additional": func(n *plan) { e := exceptionA; e.Preset = "dflash2"; n.Spec.Known = append(n.Spec.Known, e) },
	} {
		t.Run(name, func(t *testing.T) {
			next := makePlan(true)
			modify(&next)
			if _, err := before.widen(next); err == nil {
				t.Fatal("reused observations despite drift", name)
			}
		})
	}
}

func TestInterruptedExpansionRestartsOnlyTheTimedBlock(t *testing.T) {
	c := fixture(t)
	ctx := context.Background()
	if d, err := c.advance(ctx, fakeDriver(t, success), io.Discard); err != nil || d.Status != "COMPLETE" {
		t.Fatal(d, err)
	}
	s := c.Spec
	s.Risks, s.PrefillPercent = []string{"prefill"}, new(10.)
	if err := c.extend(testPlan(t, s)); err != nil {
		t.Fatal(err)
	}
	c.book.Epoch++
	var order string
	d, err := c.advance(ctx, fakeDriver(t, func(k task) outcome {
		order += k.Arm
		if order == "ABB" {
			return outcome{Status: contract.Blocked, Interrupted: true}
		}
		return success(k)
	}), io.Discard)
	if err != nil || d.Status != "PAUSED" || d.Findings.Selected != "" {
		t.Fatal(d, err)
	}
	if err := c.load(); err != nil {
		t.Fatal(err)
	}
	c.book.Epoch++
	first := len(c.book.Attempts)
	order = ""
	d, err = c.advance(ctx, fakeDriver(t, func(k task) outcome {
		if k.Suite != "prefill" {
			t.Fatal("reran earlier selection", k)
		}
		if k.Arm != "compare" {
			order += k.Arm
		} else if len(k.Inputs) != 4 || slices.Min(k.Inputs) < first {
			t.Fatal("spliced partial ABBA", k)
		}
		return success(k)
	}), io.Discard)
	if err != nil || d.Status != "COMPLETE" || order != "ABBAABBA" {
		t.Fatal(d, order, err)
	}
	for _, op := range []string{"status", "resume"} {
		var out bytes.Buffer
		code, err := run(ctx, []string{op, c.dir}, c.root, "absent", &out, io.Discard)
		if code != 0 || err != nil || !strings.Contains(out.String(), "Shadow and selected decisions agree at COMPLETE") {
			t.Fatal(op, code, err, out.String())
		}
	}
}

func TestExtensionRequiresCompletionAndPreservesEarlierEvidence(t *testing.T) {
	for _, stop := range []string{"pending", "hold", "blocked", "paused", "changed evidence"} {
		t.Run(stop, func(t *testing.T) {
			c := fixture(t)
			s := c.Spec
			s.Risks = []string{"history"}
			wider := testPlan(t, s)
			if stop != "pending" {
				_, err := c.advance(context.Background(), fakeDriver(t, func(k task) outcome {
					switch stop {
					case "hold":
						return fail(miss{Case: "unexpected"})
					case "blocked", "paused":
						return outcome{Status: contract.Blocked, Interrupted: stop == "paused"}
					default:
						return success(k)
					}
				}), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
			}
			if stop == "changed evidence" {
				if err := c.extend(wider); err != nil {
					t.Fatal(err)
				}
				if err := c.save(atomicfile.ReplaceRegular); err != nil {
					t.Fatal(err)
				}
				put(t, filepath.Join(c.attemptDir(0), "raw"), "edited")
				if err := c.load(); err == nil || !strings.Contains(err.Error(), "attempt 1 evidence changed") {
					t.Fatal("failed to bind previous evidence", err)
				}
			} else if err := c.extend(wider); err == nil || len(c.book.Extensions) != 0 {
				t.Fatal("extended an unfinished or stopped campaign", stop)
			}
		})
	}
}

func TestSupplementaryExtensionKeepsVerifiedArmsAndCheckpoints(t *testing.T) {
	c := fixture(t)
	makePlan := func(depth string) plan {
		s := c.Spec
		r := activeRoster()
		for i := 2; i < len(r.Targets); i++ {
			r.Targets[i].Role, r.Targets[i].Last = "experimental", nil
		}
		if depth != "" {
			s.Extra = []extra{{hui, depth}}
		}
		if depth == "full" {
			s.PrefillPercent = new(8.)
		}
		p := scheduleFor(t, s, r)
		p.Prepared = map[string]prepared{}
		for _, letter := range []string{"A", "B"} {
			b := prepared{Inventory: map[string]string{}, Templates: map[string]string{}}
			for _, g := range p.Groups {
				b.Inventory[g.Preset] = "verified"
				b.Templates[g.Preset] = "template"
			}
			p.Prepared[letter] = b
		}
		return p
	}
	replacePlan(t, c, makePlan(""))
	publishAttempts(t, c, success)
	initial := c.book.Findings
	for _, depth := range []string{"smoke", "routine", "full"} {
		before := slices.Clone(c.Groups)
		previous := slices.Clone(c.book.Attempts)
		if depth != "smoke" {
			for label, drift := range map[string]func(*plan){
				"template":  func(p *plan) { p.Prepared["A"].Templates["huihui-plain"] += "!" },
				"inventory": func(p *plan) { delete(p.Prepared["B"].Inventory, "huihui-dflash2") },
				"tuple":     func(p *plan) { p.Tuples[hui] = strings.Repeat("1", 64) },
				"roster":    func(p *plan) { p.Maintenance.Completed++ },
				"late exception": func(p *plan) {
					p.Spec.Known = []exception{{"huihui-plain", "smoke", "coding-short", "empty-code-at-limit"}}
				},
			} {
				next := makePlan(depth)
				drift(&next)
				if _, err := c.widen(next); err == nil {
					t.Fatal("accepted drift in", label)
				}
			}
		}
		if err := c.extend(makePlan(depth)); err != nil {
			t.Fatal(depth, err)
		}
		c.book.Epoch++
		if err := c.save(atomicfile.ReplaceRegular); err != nil {
			t.Fatal(err)
		}
		if err := c.load(); err != nil {
			t.Fatal(err)
		}
		d, err := c.advance(context.Background(), fakeDriver(t, func(k task) outcome {
			if k.Group < len(before) || !strings.HasPrefix(k.Preset, "huihui-") || slices.Contains(before, c.Groups[k.Group]) {
				t.Fatal("repeated previously verified check", k)
			}
			return success(k)
		}), io.Discard)
		if err != nil || d.Status != "COMPLETE" {
			t.Fatal(d, err)
		}
		if err := c.load(); err != nil {
			t.Fatal(err)
		}
		f := c.book.Findings
		x := f.Targets[hui]
		if !reflect.DeepEqual(previous, c.book.Attempts[:len(previous)]) || !reflect.DeepEqual(f.Shadow, initial.Shadow) ||
			!reflect.DeepEqual(f.Primary, initial.Primary) || x.Selected != "COMPLETE" || (x.Routine != nil) != (depth != "smoke") || x.Full != (depth == "full") {
			t.Fatal(depth, f)
		}
	}
}

func TestPreviousShadowCampaignReplaysExtensionsOffline(t *testing.T) {
	c := fixture(t)
	legacy := func(risk string) plan {
		p := plan{Schema: shadowSchema, Spec: c.Spec}
		p.Spec.Risks = []string{risk}
		var err error
		p.Groups, err = p.schedule(requireLimits)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	replacePlan(t, c, legacy("normal"))
	publishAttempts(t, c, success)
	if err := c.extend(legacy("history")); err != nil {
		t.Fatal(err)
	}
	c.book.Epoch++
	if _, err := c.advance(context.Background(), fakeDriver(t, success), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := c.load(); err != nil || c.book.Findings.Targets != nil || c.book.Findings.Selected != "COMPLETE" {
		t.Fatal("changed v2 decisions", err)
	}
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	if code, err := run(context.Background(), []string{"status", c.dir}, c.root, "absent", &out, io.Discard); code != 0 || err != nil || !strings.Contains(out.String(), "agree at COMPLETE") {
		t.Fatal(code, err, out.String())
	}
	file := filepath.Join(c.root, "expanded.json")
	put(t, file, "{}")
	if _, err := run(context.Background(), []string{"resume", "--spec", file, c.dir}, c.root, "absent", io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatal("attempted live v2 extension", err)
	}
	if _, err := handoff(c.root, c.dir, "build/again", io.Discard); err == nil {
		t.Fatal("credited old schedule")
	}
}
