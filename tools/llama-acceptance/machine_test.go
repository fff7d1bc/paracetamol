package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func TestMachineFlagsAreOptIn(t *testing.T) {
	base := []string{"--gateway-url", "http://127.0.0.1:18455/v1", "--container-id", strings.Repeat("a", 64), "--image-id", strings.Repeat("b", 64), "--data-dir", "/example/data"}
	if got, _, err := parseRun("preflight", append(append([]string{}, base...), "--json"), io.Discard); err != nil || !got.jsonOutput {
		t.Fatalf("%+v %v", got, err)
	}
	if _, _, err := parseRun("check", append(append([]string{}, base...), "--json"), io.Discard); err == nil {
		t.Fatal("check accepted JSON stdout")
	}
	got, _, err := parseRun("check", append(append([]string{}, base...), "--suite", "prefill-32k"), io.Discard)
	if err != nil || got.suite != "prefill-32k" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, _, err := parseRun("check", append(append([]string{}, base...), "--suite", "prefill-32k", "--prefill-regression-percent", "10"), io.Discard); err == nil {
		t.Fatal("diagnostic prefix accepted tolerance")
	}
}

func TestComparisonJSONAndDefaultOutput(t *testing.T) {
	for _, machine := range []bool{false, true} {
		root := t.TempDir()
		old, next := comparisonArms("short")
		args := []string{"compare"}
		for _, group := range []struct {
			name string
			runs []summary
		}{{"baseline", old}, {"candidate", next}} {
			for i, s := range group.runs {
				dir := filepath.Join(root, group.name, string(rune('a'+i)))
				writeComparisonRun(t, dir, s)
				args = append(args, "--"+group.name, dir)
			}
		}
		if machine {
			args = append(args, "--json")
		}
		var out bytes.Buffer
		if err := run(context.Background(), args, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		if machine {
			var r report.Comparison
			if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Schema != report.ComparisonSchema || r.Status != "PASS" || r.Noisy {
				t.Fatalf("%s %v", out.String(), err)
			}
		} else if !strings.Contains(out.String(), "PASS  matched comparison") {
			t.Fatal(out.String())
		}
	}
}

func TestNoisyComparisonOnlyForRepeatEligibleReview(t *testing.T) {
	for _, kind := range []string{"quiet", "spread", "tiny-noise", "near-guard", "regression", "late-fail", "late-blocked", "incomplete-block", "case-review", "case-fail", "blocked"} {
		old, next := comparisonArms("perf")
		switch kind {
		case "spread", "case-fail", "case-review", "blocked":
			next[0].Cases[0].Measurements["generated_ms"] = 1800
			next[1].Cases[0].Measurements["generated_ms"] = 1400
		case "regression":
			for i := range next {
				next[i].Cases[0].Measurements["generated_ms"] = 1900
			}
		case "tiny-noise":
			next[0].Cases[0].Measurements["generated_ms"] = 1608
			next[1].Cases[0].Measurements["generated_ms"] = 1592
		case "near-guard":
			old[1].Cases[0].Measurements["generated_ms"] = 1648
			next[0].Cases[0].Measurements["generated_ms"] = 1648
			next[1].Cases[0].Measurements["generated_ms"] = 1696
		case "late-fail", "late-blocked":
			next[0].Cases[0].Measurements["prompt_ms"] = 190000
			next[1].Cases[0].Measurements["prompt_ms"] = 150000
			for i := range next {
				next[i].Cases[0].Measurements["generated_ms"] = 1900
				if kind == "late-blocked" {
					next[i].Cases[0].Measurements["generated_ms"] = math.SmallestNonzeroFloat64
				}
			}
		case "incomplete-block":
			old = old[:1]
			next = next[:1]
		}
		if kind == "case-review" {
			next[0].Status = contract.Review
			next[0].Cases[0].Status = contract.Review
		}
		if kind == "case-fail" {
			next[0].Status = contract.Fail
			next[0].Cases[0].Status = contract.Fail
		}
		if kind == "blocked" {
			next[0].Complete = false
		}
		noisy := false
		status, _ := compareRunsWithNoise(old, next, &noisy)
		if noisy != (kind == "spread" || kind == "near-guard") {
			t.Fatalf("%s status=%s noisy=%t", kind, status, noisy)
		}
	}
}

func TestReportLoaderCanInspectButNotQualifyDiagnosticAndEarlyFailure(t *testing.T) {
	for _, diagnostic := range []bool{false, true} {
		s := comparisonFixture("short", 0, false)
		s.Diagnostic = diagnostic
		s.Complete = false
		s.Status = contract.Fail
		s.Cases = s.Cases[:1]
		s.Cases[0].Status = contract.Fail
		s.Error = errIncomplete.Error()
		// The initial manifest must precede the failure rather than copying its error.
		dir := t.TempDir()
		writeComparisonRun(t, dir, s)
		if _, err := loadSummary(dir); (err != nil) != diagnostic {
			t.Fatalf("diagnostic=%t err=%v", diagnostic, err)
		}
		got, err := report.LoadSummary(dir, true)
		if err != nil {
			t.Fatal(err)
		}
		if status, _ := compareRuns([]summary{got}, []summary{got}); status != contract.Blocked {
			t.Fatal("incomplete evidence qualified")
		}
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"compare", "--json"}, &out, io.Discard); err == nil || errors.Is(err, errIncomplete) || out.Len() != 0 {
		t.Fatalf("invalid invocation output=%q error=%v", out.String(), err)
	}
}

func TestComparisonJSONRetainsNonPassAndNoiseClassification(t *testing.T) {
	for _, kind := range []string{"noisy", "tiny-noise", "near-guard", "regression", "blocked"} {
		t.Run(kind, func(t *testing.T) {
			old, next := comparisonArms("perf")
			want := "REVIEW"
			switch kind {
			case "noisy":
				next[0].Cases[0].Measurements["generated_ms"] = 1800
				next[1].Cases[0].Measurements["generated_ms"] = 1400
			case "tiny-noise":
				next[0].Cases[0].Measurements["generated_ms"] = 1608
				next[1].Cases[0].Measurements["generated_ms"] = 1592
			case "near-guard":
				old[1].Cases[0].Measurements["generated_ms"] = 1648
				next[0].Cases[0].Measurements["generated_ms"] = 1648
				next[1].Cases[0].Measurements["generated_ms"] = 1696
			case "regression":
				want = "FAIL"
				for i := range next {
					next[i].Cases[0].Measurements["generated_ms"] = 1900
				}
			case "blocked":
				want = "BLOCKED"
				next[0].Complete = false
			}
			args := []string{"compare", "--json"}
			root := t.TempDir()
			for _, group := range []struct {
				name string
				runs []summary
			}{{"baseline", old}, {"candidate", next}} {
				for i, s := range group.runs {
					dir := filepath.Join(root, group.name, string(rune('a'+i)))
					writeComparisonRun(t, dir, s)
					args = append(args, "--"+group.name, dir)
				}
			}
			var out bytes.Buffer
			if err := run(context.Background(), args, &out, io.Discard); !errors.Is(err, errIncomplete) {
				t.Fatalf("status error=%v", err)
			}
			var result report.Comparison
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatalf("%q: %v", out.String(), err)
			}
			if result.Schema != report.ComparisonSchema || result.Status != want || result.Noisy != (kind == "noisy" || kind == "near-guard") {
				t.Fatalf("%+v", result)
			}
		})
	}
}
