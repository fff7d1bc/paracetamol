package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func testPlan(t *testing.T, s spec) plan {
	t.Helper()
	r := testRoster()
	return scheduleFor(t, s, r)
}

func testRoster() *roster {
	return &roster{Targets: []target{
		{Name: anchor, Presets: []string{"plain", "dflash2"}, Role: "primary", Path: "flash", Record: "docs/base.md"},
		{Name: bestEffort35B, Presets: []string{"qwen4", "mtp"}, Role: "experimental", Path: "qwen4", Record: "docs/optional.md"},
	}}
}

func scheduleFor(t *testing.T, s spec, r *roster) plan {
	t.Helper()
	p := plan{Schema: planSchema, Spec: s, Maintenance: r, Tuples: map[string]string{}}
	groups, err := p.schedule(requireLimits)
	if err != nil {
		t.Fatal(err)
	}
	p.Groups = groups
	for _, entry := range r.Targets {
		if slices.ContainsFunc(groups, func(g group) bool { return slices.Contains(entry.Presets, g.Preset) }) {
			p.Tuples[entry.Name] = strings.Repeat("f", 64)
		}
	}
	return p
}

func success(t task) outcome {
	o := outcome{Status: contract.Pass}
	if t.Arm == "compare" {
		o.Comparison = &report.Comparison{Schema: report.ComparisonSchema, Status: "PASS"}
	}
	return o
}

func fail(m miss) outcome { return outcome{Status: contract.Fail, Misses: []miss{m}} }

func replayAll(t *testing.T, p plan, fn func(task) outcome) (decision, []attempt) {
	t.Helper()
	var history []attempt
	for i := 0; i < len(p.Groups)*14; i++ {
		d, err := p.next(history, 1)
		if err != nil {
			t.Fatal(err)
		}
		if d.Next == nil {
			return d, history
		}
		task := *d.Next
		history = append(history, attempt{Task: task, Epoch: 1, Finished: time.Now(), Result: fn(task)})
	}
	t.Fatal("unbounded campaign")
	return decision{}, nil
}

func TestGuidedPlan(t *testing.T) {
	for _, test := range []struct {
		risks                  []string
		history, prefill, qwen bool
	}{
		{[]string{"normal"}, false, false, false},
		{[]string{"history", "qwen4"}, true, false, true},
		{[]string{"prefill"}, false, true, false},
		{[]string{"unknown"}, true, true, true},
		{[]string{"shared"}, true, true, true},
	} {
		s := spec{Risks: test.risks, Review: "test"}
		if test.prefill {
			tolerance := 10.
			s.PrefillPercent = &tolerance
		}
		p := testPlan(t, s)
		schedule := map[string]int{}
		for i, g := range p.Groups {
			if schedule[g.String()] != 0 {
				t.Fatal("duplicate", g)
			}
			schedule[g.String()] = i + 1
			if (g.Suite == "perf" || g.Suite == "prefill") != (g.Order == "ABBA") {
				t.Fatal(g)
			}
		}
		for _, preset := range []string{"plain", "dflash2"} {
			last := 0
			for _, suite := range []string{"smoke", "xhigh", "short", "lifecycle", "perf", "coding"} {
				n := schedule[preset+"/"+suite]
				if n <= last {
					t.Fatalf("missing or misplaced %s: %v", suite, schedule)
				}
				last = n
			}
			if schedule[preset+"/perf-smoke"] > 0 {
				t.Fatal("scheduled a second 128K screen", schedule)
			}
			if (schedule[preset+"/history"] > 0) != test.history || (schedule[preset+"/prefill"] > 0) != test.prefill || (schedule[preset+"/prefill-32k"] > 0) == test.prefill {
				t.Fatal("wrong long-context coverage", schedule)
			}
		}
		if (schedule["qwen4/smoke"] > 0) != test.qwen || (schedule["mtp/smoke"] > 0) != test.qwen || test.qwen && schedule["qwen4/smoke"] <= schedule["dflash2/coding"] {
			t.Fatal("early or missing Qwen4", schedule)
		}
		d, _ := replayAll(t, p, success)
		if d.Status != "COMPLETE" || d.Done != len(p.Groups) {
			t.Fatal(d)
		}
	}
	for _, risks := range [][]string{nil, {"unkown"}, {"normal", "qwen4"}, {"unknown", "prefill"}, {"prefill"}, {"history", "history"}} {
		if _, err := (plan{Schema: planSchema, Maintenance: testRoster(), Spec: spec{Risks: risks, Review: "test"}}).schedule(requireLimits); err == nil {
			t.Fatal("accepted", risks)
		}
	}
}

func TestR99HoldsAtFirstChangedCodingScreen(t *testing.T) {
	m := miss{"coding-short", "empty-code-at-limit", strings.Repeat("a", 64)}
	p := testPlan(t, spec{Review: "MTP changes", Risks: []string{"qwen4"}, Known: []exception{{"qwen4", "smoke", m.Case, m.Symptom}}})
	d, history := replayAll(t, p, func(k task) outcome {
		if k.Preset == "qwen4" || k.Preset == "mtp" && k.Arm == "B" {
			return fail(m)
		}
		return success(k)
	})
	if d.Status != "HOLD" || d.Done != len(p.Groups)-6 || !strings.Contains(d.Reason, "mtp/smoke") || len(d.Retained) != 1 {
		t.Fatal(d, len(history))
	}
	for _, a := range history {
		if p.Groups[a.Task.Group].secondary() && a.Task.Suite != "smoke" {
			t.Fatal("ran additional Qwen4 checks after hold", a)
		}
	}
	again, err := p.next(history, 2)
	if err != nil || again.Status != "HOLD" || again.Next != nil {
		t.Fatal("resume replaced a scored failure", again, err)
	}
}

func TestFreshBaselineExceptionsDoNotHideRegressions(t *testing.T) {
	m := miss{"off-replay-seed-42", "answer-sha256:" + strings.Repeat("b", 64), strings.Repeat("a", 64)}
	p := testPlan(t, spec{Review: "Flash-Next", Risks: []string{"normal"}, Known: []exception{{"dflash2", "short", m.Case, m.Symptom}}})
	for _, test := range []struct {
		name   string
		change func(*miss)
		want   string
	}{
		{"same", func(*miss) {}, "REVIEW"},
		{"other seed", func(m *miss) { m.Case = "off-replay-seed-7" }, "HOLD"},
		{"other answer", func(m *miss) { m.Symptom += "!" }, "HOLD"},
		{"other request", func(m *miss) { m.Conditions += "!" }, "HOLD"},
		{"unidentified", func(m *miss) { m.Conditions = "" }, "HOLD"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var sequence []string
			d, _ := replayAll(t, p, func(k task) outcome {
				if k.Preset == "dflash2" {
					sequence = append(sequence, k.Suite)
					if k.Suite == "short" || k.Suite == "enumerate" {
						next := m
						if k.Arm == "B" {
							test.change(&next)
						}
						return fail(next)
					}
				}
				return success(k)
			})
			if d.Status != test.want || !slices.Contains(sequence, "xhigh") || slices.Contains(sequence, "enumerate") != (test.want == "REVIEW") || slices.Contains(sequence, "coding") != (test.want == "REVIEW") {
				t.Fatal(d, sequence)
			}
		})
	}
	g := group{Suite: "short", Preset: "dflash2"}
	if p.Spec.known(g, success(task{}), fail(m)) {
		t.Fatal("exception without fresh control")
	}
	if !p.Spec.known(g, fail(m), success(task{})) {
		t.Fatal("fixed known baseline blocked independent work")
	}
	d, history := replayAll(t, p, func(k task) outcome {
		if k.Preset == "dflash2" && k.Arm == "A" && (k.Suite == "short" || k.Suite == "enumerate") {
			return fail(m)
		}
		return success(k)
	})
	if d.Status != "REVIEW" || slices.ContainsFunc(history, func(a attempt) bool { return a.Task.Suite == "enumerate" && a.Task.Arm == "B" }) {
		t.Fatal("repeated a fully passing candidate short suite", d)
	}
	m.Case = "history-populate"
	p.Spec.Known = []exception{{"dflash2", "history", m.Case, m.Symptom}}
	earlier := m
	earlier.Case = "history-cold"
	if p.Spec.known(group{Preset: "dflash2", Suite: "history"}, fail(m), fail(earlier)) {
		t.Fatal("earlier cold miss inherited a cache failure")
	}
}

func TestTimingRepeatOnlyForNoiseAndOnlyOnce(t *testing.T) {
	for _, test := range []struct {
		status       contract.Status
		noise, allow bool
		blocks       int
	}{
		{contract.Review, true, true, 2}, {contract.Review, false, true, 1},
		{contract.Review, true, false, 1}, {contract.Fail, true, true, 1}, {contract.Blocked, false, true, 1},
	} {
		p := plan{Spec: spec{QuietRepeat: test.allow}, Groups: []group{{Preset: "plain", Suite: "perf", Order: "ABBA"}}}
		var order string
		var compared [][]int
		d, history := replayAll(t, p, func(k task) outcome {
			if k.Arm == "compare" {
				compared = append(compared, k.Inputs)
				return outcome{Status: test.status, Comparison: &report.Comparison{Status: string(test.status), Noisy: test.noise}}
			}
			order += k.Arm
			return success(k)
		})
		if d.Next != nil || order != strings.Repeat("ABBA", test.blocks) || len(history) != 4*test.blocks+len(compared) {
			t.Fatal(d, order, history)
		}
		if test.blocks == 2 && (len(compared) != 3 || !slices.Equal(compared[1], []int{5, 6, 7, 8}) || !slices.Equal(compared[2], []int{0, 1, 2, 3, 5, 6, 7, 8})) {
			t.Fatal("expected standalone repeat and pooled comparisons", compared)
		}
	}
}

func TestInterruptedBlockRestartsWithoutSplicing(t *testing.T) {
	p := plan{Groups: []group{{Preset: "plain", Suite: "perf", Order: "ABBA"}}}
	for _, interrupted := range []bool{false, true} {
		var history []attempt
		progress := func(epoch int, interrupt bool) {
			d, err := p.next(history, epoch)
			if err != nil || d.Next == nil {
				t.Fatal(d, err)
			}
			res := success(*d.Next)
			res.Interrupted = interrupt
			history = append(history, attempt{Task: *d.Next, Epoch: epoch, Result: res, Finished: time.Now()})
		}
		progress(1, false)
		progress(1, false)
		if interrupted {
			progress(1, true)
		}
		n := len(history)
		for range 4 {
			progress(2, false)
		}
		d, err := p.next(history, 2)
		if err != nil || d.Next == nil || d.Next.Arm != "compare" || !slices.Equal(d.Next.Inputs, []int{n, n + 1, n + 2, n + 3}) {
			t.Fatal(d, err, fmt.Sprint(history))
		}
		history[n+1].Task.Arm = "A"
		if _, err := p.next(history, 2); err == nil {
			t.Fatal("accepted reordered observations")
		}
	}
}
