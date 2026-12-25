package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/internal/smokereport"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/guard"
	"paracetamol/tools/llama-acceptance/internal/report"
)

func TestSmokeCeilingRequiresCorrelatedAnswerAndExactWork(t *testing.T) {
	dir := t.TempDir()
	const model = "qwen"
	pre := report.Preflight{Model: model, Route: "off", Instance: "owned", Inventory: "frozen"}
	r := smokereport.Report{Schema: smokereport.Schema, Tool: smokereport.Schema, Gateway: "loopback", Model: model, Route: "off", Effort: "xhigh", Instance: pre.Instance, Inventory: pre.Inventory, Status: "fail"}
	for _, name := range []string{"warmup", "identity", "prefill-marker", "retrieval-4k", "literal-xml", "tool-once", "stream"} {
		ids := []string{name}
		if name == "identity" {
			ids = nil
		} else if name == "tool-once" {
			ids = append(ids, "tool-result")
		}
		r.Cases = append(r.Cases, smokereport.Case{Name: name, Status: "pass", RequestIDs: ids})
	}
	r.Speculation.Status = "skipped"
	r.Cases = append(r.Cases, smokereport.Case{Name: "coding-short", Status: "fail", RequestIDs: []string{"id"}, Failure: "answer"}, smokereport.Case{Name: "speculation", Status: "skipped"})
	save := func() {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "result.json"), string(data))
	}
	save()
	const raw = `{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"pending"}}],"usage":{"completion_tokens":2048,"prompt_tokens":182,"prompt_tokens_details":{"cached_tokens":0}}}`
	put(t, filepath.Join(dir, "requests.jsonl"), fmt.Sprintf(`{"case":"coding-short","path":"/v1/chat/completions","request_id":"id","request":{"model":"qwen"},"response":%q}`, raw))
	result, err := readSmoke(dir, "loopback", pre, 1)
	if err != nil || result.Status != contract.Fail || len(result.Misses) != 1 || result.Misses[0].Symptom != "empty-code-at-limit" {
		t.Fatal(result, err)
	}
	for _, change := range []string{strings.Replace(raw, "2048", "2047", 1), strings.Replace(raw, "length", "stop", 1), strings.Replace(raw, `"content":""`, `"content":"partial"`, 1), strings.Replace(raw, "pending", "", 1)} {
		if signature("coding-short", sha([]byte("x")), []byte(change), true).Symptom != "" {
			t.Fatal("overbroad ceiling exception")
		}
	}
	r.Cases[7].Failure = "infrastructure"
	save()
	if _, err := readSmoke(dir, "loopback", pre, 1); err == nil {
		t.Fatal("treated infrastructure failure as model deterioration")
	}
	r.Cases[7].Failure = "answer"
	r.Instance = "foreign"
	save()
	if _, err := readSmoke(dir, "loopback", pre, 1); err == nil {
		t.Fatal("accepted different gateway")
	}
}

func TestStrictEarlyFailureRemainsScoredButNeverBecomesAComparison(t *testing.T) {
	dir := t.TempDir()
	model := presets["dflash2"]
	const name = "off-replay-seed-42"
	s := report.Summary{Schema: contract.Version, Suite: "short", Route: model.Route, Model: model.Model,
		Instance: "instance", Inventory: "frozen", Status: contract.Blocked, PrefillTolerance: -1, PerfTolerance: -1,
		Fixtures: map[string]string{"fixture": "hash"}, ToolSHA256: strings.Repeat("a", 64),
		Backend: report.Backend{GatewayInstance: "instance", ContainerID: "container", ImageID: "image", Source: "source", SourceTree: "tree", Patches: "patches", ROCm: "runtime", RenderNodes: []string{"device"}, BootSession: "boot", Template: "hash", Arguments: []string{"--port", "3333"}},
	}
	if err := atomicfile.JSON(filepath.Join(dir, "manifest.json"), s, 0600, atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, name+".request.json"), `{"seed":42}`)
	const raw = `{"choices":[{"finish_reason":"stop","message":{"content":"repeated"}}],"usage":{"completion_tokens":22,"prompt_tokens":386,"prompt_tokens_details":{"cached_tokens":0}}}`
	put(t, filepath.Join(dir, name+".response.json"), raw)
	var err error
	s.Evidence, err = report.EvidenceFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Status = contract.Fail
	s.Cases = []contract.Result{{Name: name, Status: contract.Fail, Detail: "exact answer oracle rejected response", RequestIDs: []string{"correlated"}}}
	if err := atomicfile.JSON(filepath.Join(dir, "summary.json"), s, 0600, atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	pre, err := report.PreflightFor(s)
	if err != nil {
		t.Fatal(err)
	}
	p := plan{Spec: spec{Baseline: build{ImageID: "image"}, RenderNode: "device"}, Boot: "boot",
		Tools: map[string]string{checker: s.ToolSHA256}, Prepared: map[string]prepared{"A": {Source: "source", Tree: "tree", Patches: "patches", ROCm: "runtime", Templates: map[string]string{"dflash2": "hash"}, Inventory: map[string]string{"dflash2": "frozen"}}}}
	task := task{Arm: "A", Preset: "dflash2", Suite: "short"}
	if err := p.validatePreflight(task, pre, "instance", "container", pre.MatchSHA256); err != nil {
		t.Fatal(err)
	}
	if err := p.validatePreflight(task, pre, "instance", "container", strings.Repeat("b", 64)); err == nil {
		t.Fatal("ignored live policy mismatch")
	}
	result, err := p.readCheck(dir, task, pre, 2)
	if err != nil || result.Status != contract.Fail || len(result.Misses) != 1 || result.Misses[0].Symptom != "answer-sha256:"+sha([]byte("repeated")) {
		t.Fatal(result, err)
	}
	if _, err := p.readCheck(dir, task, pre, 0); err == nil {
		t.Fatal("trusted success exit for an incomplete FAIL")
	}
	mismatch := pre
	mismatch.Inventory = "other"
	if _, err := p.readCheck(dir, task, mismatch, 2); err == nil {
		t.Fatal("ignored inventory drift")
	}
	if err := p.validatePreflight(task, mismatch, "instance", "container", pre.MatchSHA256); err == nil {
		t.Fatal("ignored inventory mismatch before submission")
	}
	task.Suite = "enumerate"
	if _, err := p.readCheck(dir, task, pre, 2); err == nil {
		t.Fatal("relabelled diagnostic")
	}
}

func TestEvidenceChecksBeforeAdditionalWork(t *testing.T) {
	c := fixture(t)
	work := c.work(c.book.ID, "A")
	put(t, filepath.Join(work, checker), "frozen")
	put(t, filepath.Join(work, smoke), "smoke")
	c.Tools = map[string]string{checker: sha([]byte("frozen")), smoke: sha([]byte("smoke"))}
	if err := c.checkInputs(context.Background(), task{Arm: "compare"}); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(work, checker), "other")
	if err := c.checkInputs(context.Background(), task{Arm: "compare"}); err == nil {
		t.Fatal("accepted changed checker")
	}
	b := build{Checkout: c.root}
	for _, gate := range []string{"build", "cpu", "native", "cpu-router"} {
		file := filepath.Join(work, gate+"-log")
		put(t, file, gate)
		b.Checks = append(b.Checks, prerequisite{Gate: gate, File: file, Status: contract.Pass})
	}
	if _, err := b.prerequisites(c.root); err != nil {
		t.Fatal(err)
	}
	if b.routerLog() != b.Checks[3].File {
		t.Fatal("wrong CPU router evidence")
	}
	for _, checks := range [][]prerequisite{b.Checks[:3], append(b.Checks, prerequisite{Gate: "cpu-router", Status: contract.Pass, File: filepath.Join(work, checker)})} {
		if _, err := (build{Checkout: c.root, Checks: checks}).prerequisites(c.root); err == nil {
			t.Fatal("accepted missing or duplicate CPU router evidence")
		}
	}
	b.Checks[2].Status = contract.Fail
	if _, err := b.prerequisites(c.root); err == nil {
		t.Fatal("allowed unreviewed native failure")
	}
	b.Checks[2].KnownIssue = "reviewed negative control"
	if _, err := b.prerequisites(c.root); err != nil {
		t.Fatal(err)
	}
	b.Checks[1].Status = contract.Blocked
	if _, err := b.prerequisites(c.root); err == nil {
		t.Fatal("allowed missing CPU evidence")
	}
}

func TestCancellationCannotMaskAnotherError(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("operator interrupted"))
	if !guard.Interrupted(ctx, errors.Join(context.Canceled, fmt.Errorf("read: %w", context.Cause(ctx)))) {
		t.Fatal("lost clean cancellation")
	}
	if guard.Interrupted(ctx, errors.Join(context.Cause(ctx), errors.New("guard stopped campaign"))) {
		t.Fatal("discarded fault")
	}
	dir := t.TempDir()
	if codingStarted(dir) {
		t.Fatal("empty coding work")
	}
	if err := os.Mkdir(filepath.Join(dir, "grader-selftest"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "grader-selftest", "grade.json"), "{}")
	if codingStarted(dir) {
		t.Fatal("grader is not model work")
	}
	put(t, filepath.Join(dir, "go-first.request.json"), "{}")
	if !codingStarted(dir) {
		t.Fatal("could replace a first attempt")
	}
}

func TestNoScoredFailureIsReplayedOnCancellation(t *testing.T) {
	for _, test := range []struct {
		suite, file, raw string
		canResume        bool
	}{
		{"smoke", "result.json", `{"cases":[{"name":"warmup","status":"fail","failure":"infrastructure"}]}`, true},
		{"smoke", "result.json", `{"cases":[{"name":"coding-short","status":"fail","failure":"answer"}]}`, false},
		{"smoke", "result.json", `{"cases":[{"name":"coding-short","status":"pass"}]}`, false},
		{"coding", "first.request.json", "{}", false},
		{"lifecycle", "summary.json", `{"cases":[{"name":"idle","status":"BLOCKED"}]}`, true},
		{"enumerate", "summary.json", `{"cases":[{"name":"replay","status":"FAIL"}]}`, false},
		{"xhigh", "summary.json", "{", false},
	} {
		dir := t.TempDir()
		put(t, filepath.Join(dir, test.file), test.raw)
		if err := interruptedEvidence(test.suite, dir); (err == nil) != test.canResume {
			t.Errorf("%s %s: %v", test.suite, test.raw, err)
		}
	}
}

func TestPrerequisitesMustBeDistinctAndAnyCandidateNativeMissMatched(t *testing.T) {
	a := prerequisite{Gate: "native", File: "A", Status: contract.Fail, KnownIssue: "masked-zero"}
	b := a
	b.File = "B"
	check := func(want bool, checks ...prerequisite) {
		t.Helper()
		s := spec{Baseline: build{Checks: []prerequisite{a}}, Candidate: build{Checks: checks}}
		if err := s.matchPrerequisites(); (err == nil) != want {
			t.Fatalf("%v: %v", checks, err)
		}
	}
	check(true, b)
	check(false, a)
	check(false, b, prerequisite{Gate: "native", File: "C", Status: contract.Fail, KnownIssue: a.KnownIssue})
	b.KnownIssue = "new"
	check(false, b)
	b.Status, b.KnownIssue = contract.Pass, ""
	check(true, b)
}
