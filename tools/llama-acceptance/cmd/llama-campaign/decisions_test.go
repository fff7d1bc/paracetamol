package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func TestShadowIsPublishedBeforeLongChecksAndVerifiedOffline(t *testing.T) {
	c := fixture(t)
	var atBoundary *assessment
	var output bytes.Buffer
	d, err := c.advance(context.Background(), fakeDriver(t, func(k task) outcome {
		if !c.Groups[k.Group].shadow() && atBoundary == nil {
			// Inspect like a concurrent status reader during the first late task.
			reader := campaign{root: c.root, dir: c.dir}
			if err := reader.load(); err != nil {
				t.Fatal(err)
			}
			atBoundary = reader.book.Findings
			if atBoundary == nil || atBoundary.Shadow.Status != "COMPLETE" || atBoundary.Primary != nil ||
				atBoundary.Selected != "" || atBoundary.Shadow.Through != len(reader.book.Attempts)-1 {
				t.Fatal("missing or premature checkpoint", atBoundary)
			}
		}
		if k.Suite == "coding" && k.Arm == "B" {
			return fail(miss{Case: "go-first"})
		}
		return success(k)
	}), &output)
	if err != nil || atBoundary == nil || !strings.Contains(output.String(), "Continuing all selected checks") {
		t.Fatal(err, output.String())
	}
	f := d.Findings
	if d.Status != "HOLD" || f.Selected != "HOLD" || f.Primary.Status != "HOLD" || !reflect.DeepEqual(f.Shadow, atBoundary.Shadow) ||
		len(f.Later) != 1 || !strings.Contains(f.Later[0], "plain/coding") {
		t.Fatal("missed a late regression", d, f)
	}
	output.Reset()
	if code, err := run(context.Background(), []string{"status", c.dir}, c.root, "missing", &output, io.Discard); code != 0 || err != nil ||
		!strings.Contains(output.String(), "from COMPLETE to HOLD") || !strings.Contains(output.String(), "plain/coding") {
		t.Fatal(code, err, output.String())
	}
	c.book.Findings.Shadow.Status = "REVIEW"
	if err := c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if err := c.load(); err == nil || !strings.Contains(err.Error(), "decisions") {
		t.Fatal("trusted a changed shadow decision", err)
	}
}

func TestShadowNeverHidesLateEvidence(t *testing.T) {
	known := miss{"history-populate", "answer-sha256:" + strings.Repeat("c", 64), strings.Repeat("b", 64)}
	p := testPlan(t, spec{Review: "history and Qwen4", Risks: []string{"history", "qwen4"},
		Known: []exception{{"dflash2", "history", known.Case, known.Symptom}}, QuietRepeat: true})
	for _, test := range []struct {
		name, stop, shadow, primary, selected string
		later                                 int
	}{
		{"agreement", "", "COMPLETE", "COMPLETE", "COMPLETE", 0},
		{"early perf regression", "plain/perf compare", "HOLD", "HOLD", "HOLD", 0},
		{"new retrieval miss", "dflash2/history B", "COMPLETE", "HOLD", "HOLD", 1},
		{"new optional failure", "mtp/smoke B", "COMPLETE", "COMPLETE", "HOLD", 1},
		{"later infrastructure", "plain/coding A", "COMPLETE", "BLOCKED", "BLOCKED", 1},
		{"same review with extra miss", "matched", "REVIEW", "REVIEW", "REVIEW", 1},
		{"late review", "history", "COMPLETE", "REVIEW", "REVIEW", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, attempts := replayAll(t, p, func(k task) outcome {
				switch {
				case k.String() == test.stop && k.Arm == "compare":
					return outcome{Status: contract.Fail, Comparison: &report.Comparison{Status: "FAIL"}}
				case k.String() == test.stop && k.Arm == "A":
					return outcome{Status: contract.Blocked, Error: "guard"}
				case k.String() == test.stop:
					return fail(known)
				case test.stop == "matched" && k.String() == "plain/perf compare":
					return outcome{Status: contract.Review, Comparison: &report.Comparison{Status: "REVIEW"}}
				case (test.stop == "matched" || test.stop == "history") && k.Preset == "dflash2" && k.Suite == "history":
					return fail(known)
				default:
					return success(k)
				}
			})
			f := d.Findings
			if f == nil || f.Shadow.Status != test.shadow || f.Primary == nil || f.Primary.Status != test.primary ||
				f.Selected != test.selected || d.Status != test.selected || len(f.Later) != test.later {
				t.Fatal(d, f)
			}
			for i, a := range attempts {
				if p.Groups[a.Task.Group].shadow() != (i < f.Shadow.Through) {
					t.Fatal("shadow is not a fixed prefix", i, a.Task, f)
				}
			}
		})
	}
}

func TestLegacyStatusUsesFrozenOrderAndNeverRetrofitsDecisions(t *testing.T) {
	c := fixture(t)
	c.Schema = legacySchema
	c.Maintenance, c.Tuples = nil, nil
	groups, err := c.schedule(requireLimits)
	if err != nil {
		t.Fatal(err)
	}
	c.Groups = groups
	path := filepath.Join(c.dir, "plan.json")
	if err := atomicfile.JSON(path, c.plan, 0600, atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	c.book.PlanSHA, err = digest(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.advance(context.Background(), fakeDriver(t, success), io.Discard)
	if err != nil || d.Findings != nil || d.Status != "COMPLETE" || c.Groups[6].Suite != "perf-smoke" {
		t.Fatal(d, err)
	}
	if err := c.load(); err != nil {
		t.Fatal(err)
	}
	if err := c.extend(testPlan(t, spec{Review: "broader", Risks: []string{"history"}})); err == nil {
		t.Fatal("extended legacy evidence with a changed tool")
	}
}
