package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func handoffFixture(t *testing.T) *campaign {
	t.Helper()
	c := fixture(t)
	root := checkoutRoot(t)
	r, err := loadRoster(root)
	if err != nil {
		t.Fatal(err)
	}
	// Never advance the repository's real ledger, even inside a fixture.
	for i, item := range r.Targets {
		r.Targets[i].Last = nil
		r.Targets[i].Incomplete = 0
		if item.Name != anchor {
			r.Targets[i].Role = "experimental"
		}
	}
	r.Completed = 0
	for _, dir := range []string{"catalog", "applications/llama-cpp/chat-templates"} {
		if err := os.CopyFS(filepath.Join(c.root, dir), os.DirFS(filepath.Join(root, dir))); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range r.Targets {
		file := filepath.Join(c.root, item.Record)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, file, "admission")
	}
	path := filepath.Join(c.root, maintenancePath)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.JSON(path, r, 0600, atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	s := c.Spec
	s.Review = "personal note never copied"
	s.Baseline.Checks = []prerequisite{{Gate: "native", Status: contract.Fail, KnownIssue: "private baseline issue"}}
	s.PrefillPercent = new(10.)
	s.Risks = []string{"attention"}
	s.Extra = []extra{{hui, "full"}, {orca, "routine"}}
	s.Known = []exception{{"dflash2", "history", "history-populate", "answer-sha256:" + strings.Repeat("a", 64)}}
	s.Baseline.ImageID, s.Candidate.ImageID = strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	p, err := scope(c.root, s, requireLimits)
	if err != nil {
		t.Fatal(err)
	}
	p.Prepared = map[string]prepared{}
	for _, letter := range []string{"A", "B"} {
		p.Prepared[letter] = prepared{Source: strings.Repeat("1", 40), Tree: strings.Repeat("2", 40), ROCm: "10.2.0"}
	}
	replacePlan(t, c, p)
	return c
}

// Publish complete synthetic attempts once per test. The status reader still
// verifies each evidence digest, the schedule and the derived decisions.
func publishAttempts(t *testing.T, c *campaign, work func(task) outcome) {
	t.Helper()
	d, attempts := replayAll(t, c.plan, work)
	c.book.Attempts, c.book.Findings = attempts, d.Findings
	for i := range attempts {
		dir := c.attemptDir(i)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "raw"), "private observation")
		attempts[i].Started = c.book.Started.Add(time.Duration(i) * time.Minute)
		attempts[i].Finished = attempts[i].Started.Add(time.Minute)
		hash, err := c.attemptDigest(i)
		if err != nil {
			t.Fatal(err)
		}
		attempts[i].Digest = hash
	}
	if err := c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if err := c.load(); err != nil {
		t.Fatal(err)
	}
}

func TestHandoffIsPrivateAndCountsOnlyCompleteWork(t *testing.T) {
	c := handoffFixture(t)
	publishAttempts(t, c, func(k task) outcome {
		switch k.String() {
		case "dflash2/history A", "dflash2/history B":
			return fail(miss{"history-populate", c.Spec.Known[0].Symptom, "same"})
		case "huihui-plain/perf compare":
			return outcome{Status: contract.Review, Comparison: &report.Comparison{Status: "REVIEW"}}
		}
		return success(k)
	})
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	command := func(dest string) (int, error) {
		return run(context.Background(), []string{"handoff", "--out", dest, c.dir}, c.root, "unavailable", &out, io.Discard)
	}
	if code, err := command("build/proposed"); err != nil || code != 0 {
		t.Fatal(code, err, out.String())
	}
	if !strings.Contains(out.String(), "Proposed update 1") || !strings.Contains(out.String(), "No tracked record") {
		t.Fatal(out.String())
	}
	actual, err := loadRoster(c.root)
	if err != nil || !reflect.DeepEqual(actual, c.Maintenance) {
		t.Fatal("modified original ledger", err)
	}
	var next roster
	dest := filepath.Join(c.root, "build/proposed")
	if err := readRecord(filepath.Join(dest, "maintenance.json"), &next); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "outcome.md"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	if next.Completed != 1 || strings.Contains(log, c.root) || strings.Contains(log, c.Spec.Review) || strings.Contains(log, "private") ||
		!strings.Contains(log, "A retained a native FAIL") || !strings.Contains(log, "incomplete") ||
		!strings.Contains(log, "Selected **REVIEW** after") || !strings.Contains(log, "observed | 22m0s | 54m0s") ||
		!strings.Contains(log, "prefill limit was 10%") ||
		!strings.Contains(log, "After routine checks,") || !strings.Contains(log, "history A FAIL history-populate") || !strings.Contains(log, "history B FAIL history-populate") {
		t.Fatal(next, log)
	}
	progress, err := digest(filepath.Join(c.dir, "progress.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range next.Targets {
		switch item.Name {
		case hui:
			x := item.Last
			if x == nil || x.Update != 1 || x.Tuple != c.Tuples[hui] || x.Status != "REVIEW" || x.Later != 1 || x.Progress != progress || x.Image != rawID(c.Spec.Candidate.ImageID) || x.ROCm != "10.2.0" || item.Role != "experimental" {
				t.Fatal(item)
			}
		case anchor:
			if item.Last != nil || item.Incomplete != 1 {
				t.Fatal("accepted blocked dependent comparison", item)
			}
		default:
			if item.Last != nil || item.Incomplete != 0 {
				t.Fatal("gave credit to deferred or short work", item)
			}
		}
	}
	for _, bad := range []string{"build/proposed", "other", filepath.Join(c.dir, "new"), filepath.Join(c.attemptDir(0), "new")} {
		if code, err := command(bad); code != 1 || err == nil {
			t.Fatal("unsafe or reused output", bad)
		}
	}
	if err := atomicfile.JSON(filepath.Join(c.root, maintenancePath), next, 0600, atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if code, err := command("build/again"); code != 1 || err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("twice advanced", err)
	}
	if err := c.load(); err != nil {
		t.Fatal("offline replay depended on new ledger", err)
	}
}

func TestHandoffCreditSurvivesEnrollmentAndGovernsNextUpdates(t *testing.T) {
	c := handoffFixture(t)
	publishAttempts(t, c, success)
	if _, err := handoff(c.root, c.dir, "build/proposal", io.Discard); err != nil {
		t.Fatal(err)
	}
	var adopted roster
	if err := readRecord(filepath.Join(c.root, "build/proposal/maintenance.json"), &adopted); err != nil {
		t.Fatal(err)
	}
	// Simulate a reviewed promotion and subsequent adoptions entirely in
	// the fixture. The input digest should survive the role change.
	i := slices.IndexFunc(adopted.Targets, func(t target) bool { return t.Name == hui })
	adopted.Targets[i].Role = "shared"
	narrow := spec{Risks: []string{"normal"}, Review: "logging only"}
	for ; adopted.Completed <= 4; adopted.Completed++ {
		if err := atomicfile.JSON(filepath.Join(c.root, maintenancePath), adopted, 0600, atomicfile.ReplaceRegular); err != nil {
			t.Fatal(err)
		}
		p, err := scope(c.root, narrow, estimateOnly)
		if err != nil {
			t.Fatal(err)
		}
		if p.Tuples[hui] != c.Tuples[hui] || !strings.Contains(suites(p, "huihui-plain"), "lifecycle") ||
			strings.Contains(suites(p, "huihui-dflash2"), "coding") != (adopted.Completed == 4) {
			t.Fatal("wrong rotation at update", adopted.Completed+1, p.Groups)
		}
	}
}

func TestHandoffRetainsRejectedCandidatesWithoutRotation(t *testing.T) {
	for _, verdict := range []string{"HOLD", "BLOCKED"} {
		t.Run(verdict, func(t *testing.T) {
			c := handoffFixture(t)
			publishAttempts(t, c, func(k task) outcome {
				if k.String() == "huihui-dflash2/history B" {
					if verdict == "BLOCKED" {
						return outcome{Status: contract.Blocked, Error: "private host error"}
					}
					return fail(miss{Case: "history-cold"})
				}
				return success(k)
			})
			if code, err := handoff(c.root, c.dir, "build/rejected", io.Discard); err != nil || code != 0 {
				t.Fatal(code, err)
			}
			dir := filepath.Join(c.root, "build/rejected")
			if _, err := os.Stat(filepath.Join(dir, "maintenance.json")); !os.IsNotExist(err) {
				t.Fatal("advanced rejected update")
			}
			note, err := os.ReadFile(filepath.Join(dir, "outcome.md"))
			if err != nil || !strings.Contains(string(note), "Selected **"+verdict+"**") || !strings.Contains(string(note), "history A PASS") || !strings.Contains(string(note), "history B ") || strings.Contains(string(note), "private host") {
				t.Fatal(err, string(note))
			}
			put(t, filepath.Join(c.attemptDir(0), "raw"), "changed")
			if _, err := handoff(c.root, c.dir, "build/altered", io.Discard); err == nil {
				t.Fatal("accepted changed evidence")
			}
		})
	}
	c := handoffFixture(t)
	if _, err := handoff(c.root, c.dir, "build/empty", io.Discard); err == nil {
		t.Fatal("accepted pending campaign")
	}
	publishAttempts(t, c, success)
	f := c.book.Findings.Targets[hui]
	f.Full = false
	c.book.Findings.Targets[hui] = f
	if err := c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if _, err := handoff(c.root, c.dir, "build/drift", io.Discard); err == nil || !strings.Contains(err.Error(), "decisions") {
		t.Fatal("trusted altered coverage", err)
	}
}

func TestMaintenanceLedgerRequiresEveryReviewedRoute(t *testing.T) {
	c := handoffFixture(t)
	for _, test := range []string{"extra key", "removed", "unpaired", "not plain first", "missing record"} {
		t.Run(test, func(t *testing.T) {
			r := *c.Maintenance
			r.Targets = slices.Clone(r.Targets)
			i := slices.IndexFunc(r.Targets, func(x target) bool { return x.Name == hui })
			switch test {
			case "extra key":
				r.Targets[i].Presets = []string{"huihui-plain", "huihui-dflash2", "new"}
			case "removed":
				r.Targets = slices.Delete(r.Targets, i, i+1)
			case "unpaired":
				r.Targets[i].Presets = []string{"huihui-plain"}
			case "not plain first":
				r.Targets[i].Presets = []string{"huihui-dflash2", "huihui-plain"}
			case "missing record":
				r.Targets[i].Record = "docs/unknown.md"
			}
			if err := atomicfile.JSON(filepath.Join(c.root, maintenancePath), r, 0600, atomicfile.ReplaceRegular); err != nil {
				t.Fatal(err)
			}
			if _, err := loadRoster(c.root); err == nil {
				t.Fatal("invalid current roster accepted", test)
			}
		})
	}
}
