package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"paracetamol/tools/internal/smokereport"
)

func TestStructuredFailureSeparatesAnswerFromInfrastructure(t *testing.T) {
	for _, test := range []struct {
		name    string
		gateway *fakeGateway
		failure string
	}{
		{"literal", &fakeGateway{emptyLiteral: true}, "answer"},
		{"marker", &fakeGateway{markerContent: "WRONG"}, "answer"},
		{"tools", &fakeGateway{toolCalls: 2}, "answer"},
		{"code-json", &fakeGateway{codingCode: "not a JSON code object"}, "answer"},
		{"stream-protocol", &fakeGateway{streamProblem: true}, "infrastructure"},
		{"report", &fakeGateway{omitHeader: true}, "infrastructure"},
		{"counter-observation", &fakeGateway{unobservable: true}, "infrastructure"},
		{"identity", &fakeGateway{application: "other-engine"}, "infrastructure"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.gateway.draftTokens = 10
			test.gateway.accepted = 5
			gw := newFakeGateway(t, test.gateway)
			result, err := executeWith(context.Background(), testOptions(t, gw, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: true}, nil))
			if err != nil {
				t.Fatal(err)
			}
			failed := lastCase(t, result)
			if failed.Status != "fail" || failed.Failure != test.failure {
				t.Fatalf("%+v", failed)
			}
			for _, c := range result.Cases {
				if (c.Status == "pass" || c.Status == "skipped" || c.Status == "verified") && c.Failure != "" {
					t.Fatalf("nonfailure classified: %+v", c)
				}
			}
		})
	}
}

func TestFailureClassificationRequiresExplicitOracleAndCorrelation(t *testing.T) {
	for _, test := range []struct {
		name       string
		correlated bool
		err        error
		want       string
	}{
		{"verified oracle", true, answerErrorf("wrong answer"), "answer"},
		{"uncorrelated oracle", false, answerErrorf("wrong answer"), "infrastructure"},
		{"unknown", true, errors.New("unknown problem"), "infrastructure"},
		{"mixed failure", true, errors.Join(answerErrorf("wrong answer"), errors.New("evidence write failed")), "infrastructure"},
		{"coding ceiling", true, finishErrorf("length", "coding finish_reason %q, want stop", "length"), "answer"},
		{"missing finish", true, finishErrorf("", "coding finish_reason %q, want stop", ""), "infrastructure"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := caseFailure(context.Background(), test.err, test.correlated); got != test.want {
				t.Fatalf("%s != %s", got, test.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := caseFailure(ctx, answerErrorf("wrong answer"), true); got != "infrastructure" {
		t.Fatal(got)
	}
	run := suite{}
	result, err := run.runCase(context.Background(), caseDefinition{name: "slow", budget: time.Millisecond, run: func(ctx context.Context, _ *suite) error { <-ctx.Done(); return answerErrorf("late answer") }})
	if err == nil || result.Failure != "infrastructure" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestGradingFailureClassification(t *testing.T) {
	for _, failure := range []string{"answer", "infrastructure", ""} {
		gw := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5})
		result, err := executeWith(context.Background(), testOptions(t, gw, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: false, Detail: "grade rejected", Failure: failure}, nil))
		if err != nil {
			t.Fatal(err)
		}
		want := "infrastructure"
		if failure == "answer" {
			want = "answer"
		}
		if c := lastCase(t, result); c.Name != "coding-short" || c.Failure != want {
			t.Fatalf("%+v", c)
		}
	}
	for _, problem := range []error{exec.ErrNotFound, errors.New("podman setup failed")} {
		_, err := gradeSolutionWith(context.Background(), gradeOptions{Image: testImage, Dir: t.TempDir()}, "package main\n", func(context.Context, []string) ([]byte, []byte, error) {
			return nil, []byte("cannot initialize sandbox"), problem
		})
		if err == nil {
			t.Fatalf("setup error labeled generated code: %v", problem)
		}
	}
}

func TestSharedSmokeReportPreservesV2AndOptionalFailure(t *testing.T) {
	original := suiteReport{Schema: resultSchema, Status: "fail", Cases: []caseResult{{Name: "literal", Status: "fail", Failure: "answer"}, {Name: "identity", Status: "pass"}}}
	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var shared smokereport.Report
	if err := json.Unmarshal(raw, &shared); err != nil {
		t.Fatal(err)
	}
	if shared.Schema != smokereport.Schema || shared.Cases[0].Failure != "answer" || shared.Cases[1].Failure != "" {
		t.Fatalf("%+v", shared)
	}
	if strings.Count(string(raw), `"failure"`) != 1 {
		t.Fatal(string(raw))
	}
	shared = smokereport.Report{}
	if err := json.Unmarshal([]byte(`{"schema":"paracetamol.engine-smoke.v2","cases":[{"name":"literal","status":"fail"}]}`), &shared); err != nil || shared.Cases[0].Failure != "" {
		t.Fatalf("old report changed: %+v %v", shared, err)
	}
}

type fakeSandboxExit int

func (e fakeSandboxExit) Error() string { return "sandbox exit" }
func (e fakeSandboxExit) ExitCode() int { return int(e) }
func TestPodmanSetupStatusesCannotBecomeAnswerFailures(t *testing.T) {
	for _, code := range []int{125, 126, 127} {
		_, err := gradeSolutionWith(context.Background(), gradeOptions{Image: testImage, Dir: t.TempDir()}, "package main\n", func(context.Context, []string) ([]byte, []byte, error) {
			return nil, []byte("solution.go:3: syntax error"), fakeSandboxExit(code)
		})
		if err == nil || !strings.Contains(err.Error(), "setup failed") {
			t.Fatalf("exit%d became an answer failure: %v", code, err)
		}
	}
	for _, test := range []struct {
		stdout, stderr string
		err            error
		failure        string
	}{
		{"", "solution.go:3: syntax error", fakeSandboxExit(1), "answer"},
		{"case 2 values: got [] want [1]", "", fakeSandboxExit(1), "answer"},
		{"", "", nil, "infrastructure"},
	} {
		grade, err := gradeSolutionWith(context.Background(), gradeOptions{Image: testImage, Dir: t.TempDir()}, "package main\n", func(context.Context, []string) ([]byte, []byte, error) {
			return []byte(test.stdout), []byte(test.stderr), test.err
		})
		if err != nil || grade.Passed || grade.Failure != test.failure {
			t.Fatalf("%+v %v", grade, err)
		}
	}
}

func TestCorrelatedCodingCeilingIsAnswerFailureWithoutGrading(t *testing.T) {
	gw := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5})
	var mu sync.Mutex
	codingID := ""
	gw.mutateReport = func(report map[string]any) {
		r := report["record"].(map[string]any)
		mu.Lock()
		match := r["id"] == codingID
		mu.Unlock()
		if match {
			r["completion"].(map[string]any)["finish_reasons"].([]any)[0].(map[string]any)["finish_reason"] = "length"
		}
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		coding := false
		if r.Method == http.MethodPost {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			coding = bytes.Contains(raw, []byte("RotateRight"))
		}
		recorder := httptest.NewRecorder()
		gw.handle(recorder, r)
		raw := recorder.Body.Bytes()
		if coding {
			mu.Lock()
			codingID = recorder.Header().Get(requestIDHeader)
			mu.Unlock()
			var reply map[string]any
			if err := json.Unmarshal(raw, &reply); err != nil {
				t.Error(err)
				return
			}
			choice := reply["choices"].([]any)[0].(map[string]any)
			choice["finish_reason"] = "length"
			raw, _ = json.Marshal(reply)
		}
		for k, vs := range recorder.Header() {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(raw)
	}))
	defer proxy.Close()
	opts := testOptions(t, gw, routeDFlash2)
	opts.gateway = proxy.URL + "/v1"
	grades := 0
	result, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, &grades))
	if err != nil {
		t.Fatal(err)
	}
	if c := lastCase(t, result); c.Name != "coding-short" || c.Failure != "answer" || !strings.Contains(c.Detail, "length") || grades != 0 {
		t.Fatalf("%+v grades=%d", c, grades)
	}
}
