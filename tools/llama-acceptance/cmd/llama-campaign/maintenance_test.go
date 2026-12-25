package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/catalog"
	"paracetamol/internal/content"
	"paracetamol/internal/verification"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

const hui = "huihui-flash-next"
const orca = "orcarouter-flash-next"

func prior(update int) *fullRun {
	return &fullRun{Update: update, Source: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40), Tuple: strings.Repeat("f", 64), Status: "COMPLETE",
		Image: strings.Repeat("c", 64), ROCm: "10.2.0", Progress: strings.Repeat("d", 64)}
}

func activeRoster() *roster {
	r := testRoster()
	r.Completed = 6
	r.Targets = append(r.Targets,
		target{Name: hui, Presets: []string{"huihui-plain", "huihui-dflash2"}, Role: "shared", Path: "flash", Record: "docs/hui.md", Last: prior(5)},
		target{Name: orca, Presets: []string{"orcarouter-plain", "orcarouter-dflash2"}, Role: "representative", Path: "other", Record: "docs/orca.md", Last: prior(6)})
	return r
}

func suites(p plan, key string) string {
	var result []string
	for _, g := range p.Groups {
		if g.Preset == key {
			result = append(result, g.Suite)
		}
	}
	return strings.Join(result, ",")
}

func TestRecurringCoverageFollowsPathAndRisk(t *testing.T) {
	const quick = "smoke,xhigh,short,lifecycle"
	const full = quick + ",perf,history,prefill,coding"
	const distinct = quick + ",perf,prefill-32k"
	for _, tc := range []struct {
		risk, a, b          string
		hasPrefill, wide35B bool
	}{
		{"normal", quick, distinct, false, false},
		{"template", quick, distinct, false, false},
		{"history", quick, distinct + ",history", false, false},
		{"prefill", quick, quick + ",perf,prefill", true, false},
		{"attention", quick, quick + ",perf,history,prefill", true, false},
		{"kv", quick, quick + ",perf,history,prefill", true, false},
		{"speculation", full, full, true, false},
		{"rocm", full, full, true, false},
		{"unknown", full, full, true, true},
		{"shared", full, full, true, true},
	} {
		t.Run(tc.risk, func(t *testing.T) {
			s := spec{Review: "affected paths", Risks: []string{tc.risk}}
			if tc.hasPrefill {
				s.PrefillPercent = new(8.)
			}
			p := scheduleFor(t, s, activeRoster())
			for key, want := range map[string]string{"huihui-plain": tc.a, "huihui-dflash2": tc.a, "orcarouter-plain": tc.b, "orcarouter-dflash2": tc.b} {
				if got := suites(p, key); got != want {
					t.Fatalf("%s %s != %s", key, got, want)
				}
			}
			want := testPlan(t, s)
			var original []group
			longStarted := false
			for _, g := range p.Groups {
				if !g.secondary() || g.Preset == "qwen4" || g.Preset == "mtp" {
					original = append(original, g)
					continue
				}
				if g.shadow() || g.timed() != (g.Suite == "perf" || g.Suite == "prefill") {
					t.Fatal("unreviewed scheduling", g)
				}
				if !routine(g.Suite) {
					longStarted = true
				} else if longStarted {
					t.Fatal("expensive checks before all routine screens", g)
				}
			}
			if !slices.Equal(original, want.Groups) || (suites(p, "mtp") != "") != tc.wide35B {
				t.Fatal("changed the original campaign", original)
			}
			d, _ := replayAll(t, p, success)
			if d.Status != "COMPLETE" || d.Findings.Targets[hui].Full != (tc.a == full) || d.Findings.Targets[orca].Full != (tc.b == full) {
				t.Fatal("wrong full comparison credit", d.Findings)
			}
		})
	}
}

func TestRotationIsOldestFirstWithNoWaiver(t *testing.T) {
	s := spec{Review: "isolated change", Risks: []string{"normal"}, PrefillPercent: new(10.)}
	for _, tc := range []struct {
		a, b         int
		role         string
		wantA, wantB bool
	}{
		{4, 3, "shared", false, true},
		{2, 3, "shared", true, false},
		{3, 3, "shared", true, false},
		{4, 4, "primary", true, false},
		{0, 4, "shared", true, false},
		{1, 2, "experimental", false, true},
	} {
		r := activeRoster()
		r.Targets[2].Last, r.Targets[3].Last = prior(tc.a), prior(tc.b)
		r.Targets[2].Role = tc.role
		if tc.a == 0 {
			r.Targets[2].Last = nil
		}
		p := scheduleFor(t, s, r)
		d, _ := replayAll(t, p, success)
		if d.Findings.Targets[hui].Full != tc.wantA || d.Findings.Targets[orca].Full != tc.wantB || d.Findings.Targets[anchor].Full {
			t.Fatalf("%+v => %+v", tc, d.Findings)
		}
		var out bytes.Buffer
		p.printGroups(&out, 0)
		if !strings.Contains(out.String(), "Maintenance update 7") || !strings.Contains(out.String(), "Deferred regular Flash-Next prefill") {
			t.Fatal(out.String())
		}
	}
	r := activeRoster()
	r.Targets[2].Last = prior(3)
	s.Extra = []extra{{hui, "routine"}}
	p := scheduleFor(t, s, r)
	if !strings.Contains(suites(p, "huihui-plain"), "coding") {
		t.Fatal("routine suppressed rotation")
	}
	s.PrefillPercent = nil
	if _, err := (plan{Schema: planSchema, Spec: s, Maintenance: r}).schedule(requireLimits); err == nil || !strings.Contains(err.Error(), "huihui-plain") {
		t.Fatal("rotation invented prefill tolerance")
	}
}

func TestRotationSharesOneSlotAcrossGrowingRoster(t *testing.T) {
	r := testRoster()
	r.Completed = 4
	for i := range 10 {
		name := fmt.Sprintf("model-%d", i)
		r.Targets = append(r.Targets, target{Name: name, Role: "shared", Path: "flash",
			Record: "docs/model.md", Presets: []string{name, name + "-draft"}, Last: prior(1)})
	}
	s := spec{Review: "isolated logging", Risks: []string{"normal"}, PrefillPercent: new(10.)}
	for update := 5; update <= 15; update++ {
		p := scheduleFor(t, s, r)
		for i := 2; i < len(r.Targets); i++ {
			x := &r.Targets[i]
			want := (update-5)%10 == i-2
			for _, key := range x.Presets {
				if got := strings.Contains(suites(p, key), "coding"); got != want {
					t.Fatalf("update %d, target %s rotated %t", update, x.Name, got)
				}
			}
			if want {
				if update == 5 {
					// A matched miss leaves model-0 due but lets the other
					// nine waiting models go before its next attempt.
					x.Incomplete = update
				} else {
					x.Last, x.Incomplete = prior(update), 0
				}
			}
		}
		r.Completed++
	}
}

func TestMaintenanceRejectsUnreviewedAndContradictorySelections(t *testing.T) {
	for label, change := range map[string]func(*roster){
		"duplicate":         func(r *roster) { r.Targets = append(r.Targets, r.Targets[2]) },
		"wrong path":        func(r *roster) { r.Targets[2].Path = "other-path" },
		"unknown role":      func(r *roster) { r.Targets[2].Role = "recommend" },
		"relabeled primary": func(r *roster) { r.Targets[0].Role = "experimental" },
		"35B daily driver":  func(r *roster) { r.Targets[1].Role = "primary" },
		"missing control":   func(r *roster) { r.Targets[0].Presets = []string{"dflash2"} },
		"duplicate key":     func(r *roster) { r.Targets[2].Presets = append(r.Targets[2].Presets, "plain") },
		"no record":         func(r *roster) { r.Targets[2].Record = "" },
		"outside":           func(r *roster) { r.Targets[2].Record = "docs/../other.md" },
		"future":            func(r *roster) { r.Targets[2].Last.Update = 7 },
		"stale incomplete":  func(r *roster) { r.Targets[2].Incomplete = 5 },
		"future incomplete": func(r *roster) { r.Targets[2].Incomplete = 7 },
		"held":              func(r *roster) { r.Targets[2].Last.Status = "HOLD" },
		"missing identity":  func(r *roster) { r.Targets[2].Last.Tuple = "" },
	} {
		t.Run(label, func(t *testing.T) {
			r := activeRoster()
			change(r)
			if r.validate() == nil {
				t.Fatal("accepted invalid roster")
			}
		})
	}
	for _, cases := range [][]extra{
		{{anchor, "full"}}, {{hui, "smoke"}}, {{"unknown", "routine"}}, {{bestEffort35B, "full"}},
		{{hui, "other"}}, {{hui, "routine"}, {hui, "routine"}},
	} {
		s := spec{Review: "test", Risks: []string{"normal"}, Extra: cases}
		if _, err := (plan{Schema: planSchema, Spec: s, Maintenance: activeRoster()}).schedule(requireLimits); err == nil {
			t.Fatal(cases)
		}
	}
}

func TestModelOutcomesSeparateMissesAndHolds(t *testing.T) {
	known := miss{"history-populate", "answer-sha256:" + strings.Repeat("a", 64), strings.Repeat("c", 64)}
	s := spec{Review: "both", Risks: []string{"attention"}, Extra: []extra{{hui, "full"}}, PrefillPercent: new(8.),
		Known: []exception{{"huihui-dflash2", "history", known.Case, known.Symptom}}}
	p := scheduleFor(t, s, activeRoster())
	for _, tc := range []struct {
		test, screen, selected, campaign string
		late                             int
		full                             bool
	}{
		{"clean", "COMPLETE", "COMPLETE", "COMPLETE", 0, true},
		{"timing", "COMPLETE", "REVIEW", "REVIEW", 1, true},
		{"paired", "COMPLETE", "REVIEW", "REVIEW", 2, false},
		{"repaired", "COMPLETE", "REVIEW", "REVIEW", 1, false},
		{"new", "COMPLETE", "HOLD", "HOLD", 1, false},
		{"early", "HOLD", "HOLD", "HOLD", 0, false},
		{"guard", "COMPLETE", "BLOCKED", "BLOCKED", 1, false},
		{"unrelated", "COMPLETE", "COMPLETE", "HOLD", 0, true},
	} {
		t.Run(tc.test, func(t *testing.T) {
			d, attempts := replayAll(t, p, func(k task) outcome {
				switch {
				case tc.test == "early" && k.String() == "huihui-plain/xhigh B",
					tc.test == "unrelated" && k.String() == "orcarouter-plain/history B":
					return fail(miss{Case: "new"})
				case tc.test == "timing" && k.String() == "huihui-plain/perf compare":
					return outcome{Status: contract.Review, Comparison: &report.Comparison{Status: "REVIEW"}}
				case k.Preset == "huihui-dflash2" && k.Suite == "history":
					if tc.test == "guard" {
						return outcome{Status: contract.Blocked, Error: "cleanup"}
					}
					if tc.test == "paired" || tc.test == "repaired" && k.Arm == "A" || tc.test == "new" && k.Arm == "B" {
						return fail(known)
					}
				}
				return success(k)
			})
			f := d.Findings
			a := f.Targets[hui]
			if f.Shadow.Status != "COMPLETE" || f.Primary.Status != "COMPLETE" || f.Selected != tc.campaign || a.Routine == nil || a.Routine.Status != tc.screen || a.Selected != tc.selected || a.Full != tc.full || len(a.Later) != tc.late {
				t.Fatal("inconsistent decision", d, f, a)
			}
			if tc.test == "new" && !strings.Contains(a.Later[0], "huihui-dflash2/history B FAIL history-populate") {
				t.Fatal(a.Later)
			}
			if tc.test == "paired" && (!strings.Contains(a.Later[0], " A FAIL") || !strings.Contains(a.Later[1], " B FAIL")) {
				t.Fatal(a.Later)
			}
			early, err := p.next(attempts[:a.Routine.Through], 1)
			if err != nil || !reflect.DeepEqual(early.Findings.Targets[hui].Routine, a.Routine) {
				t.Fatal("rewrote earlier routine decision", err)
			}
		})
	}
}

func checkoutRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestOfflineScopeValidatesActualCatalogAndRequiresNoHost(t *testing.T) {
	root := checkoutRoot(t)
	r, err := loadRoster(root)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Load(filepath.Join(root, "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range r.Targets {
		got, err := entry.fingerprint(root, c)
		if err != nil || !hexID(got, 64) || entry.Last != nil && entry.Last.Tuple != got {
			t.Fatal("revisit admission for", entry.Name, err)
		}
	}
	file := filepath.Join(t.TempDir(), "scope.json")
	put(t, file, `{"risks":["attention"],"review":"shared attention","prefill_regression_percent":10,"extra":[{"target":"huihui-flash-next","scope":"routine"},{"target":"orcarouter-flash-next","scope":"full"},{"target":"qwen4-35b-a3b","scope":"smoke"}]}`)
	var out bytes.Buffer
	t.Setenv("PATH", t.TempDir())
	code, err := run(context.Background(), []string{"scope", "--spec", file}, root, "unavailable", &out, io.Discard)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	for _, needle := range []string{"Offline estimate", "plain/history", "huihui-dflash2/lifecycle", "orcarouter-plain/coding", "mtp/smoke", "shadow decision"} {
		if !strings.Contains(out.String(), needle) {
			t.Fatal(needle, out.String())
		}
	}
	if strings.Contains(out.String(), "mtp/coding") {
		t.Fatal("best effort expanded to a 35B investigation", out.String())
	}
	out.Reset()
	put(t, file, `{"risks":["normal"],"review":"estimate a rotation","extra":[{"target":"huihui-flash-next","scope":"full"}]}`)
	code, err = run(context.Background(), []string{"scope", "--spec", file}, root, "unavailable", &out, io.Discard)
	if code != 0 || err != nil || !strings.Contains(out.String(), "huihui-plain/prefill") || !strings.Contains(out.String(), "before plan or run") {
		t.Fatal("offline estimate needs no guessed tolerance", code, err, out.String())
	}
}

func TestTupleCreditOnlyForExactInputs(t *testing.T) {
	root := checkoutRoot(t)
	r, err := loadRoster(root)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Load(filepath.Join(root, "catalog", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry := r.Targets[slices.IndexFunc(r.Targets, func(a target) bool { return a.Name == hui })]
	keys := []group{{Preset: entry.Presets[0]}}
	entry.Last = prior(1)
	entry.Last.Tuple, err = entry.fingerprint(root, c)
	if err != nil {
		t.Fatal(err)
	}
	only := roster{Targets: []target{entry}}
	change := func(key string) {
		item := c.Artifacts[key]
		item.SHA256 = strings.Repeat("9", 64)
		c.Artifacts[key] = item
	}
	change(c.LlamaPresets[presets["plain"].Model].Artifact)
	if _, err := only.fingerprints(root, c, keys); err != nil {
		t.Fatal("unrelated target invalidated prior credit", err)
	}
	change(c.LlamaPresets[presets["huihui-dflash2"].Model].DraftArtifact)
	if _, err := only.fingerprints(root, c, keys); err == nil {
		t.Fatal("a new draft inherited full comparison credit")
	}
}

func TestSupplementaryInventoryRequiresMatchingInputsAndReceipts(t *testing.T) {
	c := handoffFixture(t)
	file := filepath.Join(c.root, "catalog/catalog.json")
	managed, err := catalog.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	// Retain the real relationships and runtime policies in the temporary
	// checkout. Verify tiny fixtures through the real inventory boundary.
	var raw map[string]json.RawMessage
	if err := readRecord(file, &raw); err != nil {
		t.Fatal(err)
	}
	var artifacts map[string]map[string]any
	if err := json.Unmarshal(raw["artifacts"], &artifacts); err != nil {
		t.Fatal(err)
	}
	s := c.Spec
	s.DataDir, s.RenderNode = t.TempDir(), "/dev/dri/renderD128"
	s.Extra = nil
	for _, item := range c.Maintenance.Targets {
		if item.Name != anchor {
			s.Extra = append(s.Extra, extra{item.Name, "smoke"})
		}
	}
	store, err := verification.Load(s.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	required := map[string]bool{}
	for _, m := range presets {
		for _, id := range managed.Bundles[managed.LlamaPresets[m.Model].Bundle].Artifacts {
			required[id] = true
		}
	}
	for id := range required {
		a, item := managed.Artifacts[id], artifacts[id]
		path := content.ArtifactPath(s.DataDir, a)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, path, id)
		item["size"], item["sha256"] = len(id), sha([]byte(id))
		if err := store.Record(path, int64(len(id)), sha([]byte(id))); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	raw["artifacts"], err = json.Marshal(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.JSON(file, raw, 0600, atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	var arm prepared
	b := build{Checkout: c.root}
	if err := arm.inventory(b, c.plan); err == nil || !strings.Contains(err.Error(), "model inputs differ") {
		t.Fatal("accepted different artifacts in one build", err)
	}
	p, err := scope(c.root, s, requireLimits)
	if err != nil {
		t.Fatal(err)
	}
	if err := arm.inventory(b, p); err != nil {
		t.Fatal(err)
	}
	for key, m := range presets {
		if arm.Inventory[key] == "" || (arm.Inventory[key] == arm.Inventory["plain"]) == m.Experimental || !hexID(arm.Templates[key], 64) {
			t.Fatal("unexpected visibility or missing template", key)
		}
	}
	id := managed.LlamaPresets[presets["orcarouter-plain"].Model].MMProjArtifact
	put(t, content.ArtifactPath(s.DataDir, managed.Artifacts[id]), "changed")
	if err := arm.inventory(b, p); err == nil || !strings.Contains(err.Error(), "schedulable orcarouter") {
		t.Fatal("accepted stale projector", err)
	}
}

func replacePlan(t *testing.T, c *campaign, p plan) {
	t.Helper()
	c.plan = p
	path := filepath.Join(c.dir, "plan.json")
	if err := atomicfile.JSON(path, p, 0600, atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	var err error
	c.book.PlanSHA, err = digest(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
}

func TestScopeAndHandoffUsage(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"scope"}, {"scope", "--spec", ""}, {"scope", "--spec", "none", "--out", "build/invalid"}, {"handoff"}, {"handoff", "build/example"}, {"handoff", "--out", "build/x"}, {"handoff", "--spec", "file", "build/example"}} {
		if code, err := run(context.Background(), args, root, "missing", io.Discard, io.Discard); err == nil || code != 1 {
			t.Fatal(args, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "build")); !os.IsNotExist(err) {
		t.Fatal("created output for invalid arguments", err)
	}
}
