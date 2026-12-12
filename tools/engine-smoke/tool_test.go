package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewClientRequiresOpenAIBasePath(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1:7455/v1",
		"http://127.0.0.1:7455",
		"http://127.0.0.1:7455/v1?x=1",
		"http://user:key@127.0.0.1:7455/v1",
		"http://127.0.0.1:7455/v1#fragment",
	} {
		if _, err := newClient(raw, ""); err == nil {
			t.Fatalf("accepted invalid gateway URL %q", raw)
		}
	}
	client, err := newClient("http://127.0.0.1:7455/v1/", "key")
	if err != nil {
		t.Fatalf("rejected valid gateway URL: %v", err)
	}
	if client.endpoint != "http://127.0.0.1:7455" || client.key != "key" {
		t.Fatalf("unexpected endpoint derivation: %+v", client)
	}
}

func TestClientSendsBearerKeyAndRejectsHTTPErrors(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		seen = request.Header.Get("Authorization")
		http.Error(writer, `{"error":{"message":"nope"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	client, err := newClient(server.URL+"/v1", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.models(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("HTTP error was not surfaced: %v", err)
	}
	if seen != "Bearer secret" {
		t.Fatalf("bearer key was not sent: %q", seen)
	}
}

func TestChatRejectsAmbiguousCompletions(t *testing.T) {
	cases := map[string]string{
		"two choices":   `{"choices":[{"finish_reason":"stop","message":{"content":"a"}},{"finish_reason":"stop","message":{"content":"b"}}]}`,
		"gateway error": `{"choices":[],"error":{"type":"backend_error","message":"boom"}}`,
		"not json":      `not-json`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				_, _ = writer.Write([]byte(body))
			}))
			defer server.Close()
			client, err := newClient(server.URL+"/v1", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.chat(context.Background(), map[string]any{"model": "m"}); err == nil {
				t.Fatalf("ambiguous completion was accepted")
			}
		})
	}
}

func TestReportRequiresKnownSchema(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"schema":"paracetamol.request-report.v0"}`))
	}))
	defer server.Close()
	client, err := newClient(server.URL+"/v1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.report(context.Background(), "r0123456789abcdef0123456789abcdef-0000000000000001"); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("unknown report schema was accepted: %v", err)
	}
}

func TestStreamRejectsMalformedFrames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.Header().Set(requestIDHeader, "0123456789abcdef0123456789abcdef0000000000000009")
		_, _ = writer.Write([]byte("data: not-json\n\n"))
		_, _ = writer.Write([]byte("garbage line\n"))
		_, _ = writer.Write([]byte(`data: {"choices":[{"delta":{"content":"hi"},"finish_reason":"stop"}]}` + "\n\n"))
		_, _ = writer.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()
	client, err := newClient(server.URL+"/v1", "")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.stream(context.Background(), map[string]any{"model": "m", "stream": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.Problems) != 2 || !reply.Done || reply.Content != "hi" || reply.Finish != "stop" {
		t.Fatalf("stream problems were not reported: %+v", reply)
	}
}

func TestExtractSolutionRejectsMarkdownAndMissingFunction(t *testing.T) {
	cases := map[string]string{
		"empty":        "   ",
		"markdown":     "```json\n{\"code\":\"package main\"}\n```",
		"bad json":     `{"code":`,
		"extra fields": `{"code":"package main\n\nfunc RotateRight(values []int64, n int) []int64 { return values }","note":"x"}`,
		"no function":  `{"code":"package main\n"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := extractSolution(content); err == nil {
				t.Fatalf("accepted %q", content)
			}
		})
	}
	code, err := extractSolution(`{"code":"package main\n\nfunc RotateRight(values []int64, n int) []int64 { return values }\n"}`)
	if err != nil || !strings.Contains(code, "RotateRight") {
		t.Fatalf("rejected valid solution: %v", err)
	}
}

func TestSandboxArgsConfineExecution(t *testing.T) {
	args := strings.Join(sandboxArgs("sha256:abc", "/tmp/work"), " ")
	for _, required := range []string{
		"--network=none", "--read-only", "--read-only-tmpfs=false", "--cap-drop=ALL",
		"--security-opt=no-new-privileges", "--userns=keep-id:uid=65532,gid=65532",
		"--user=65532:65532", "--pids-limit=128", "/tmp:rw,nosuid,nodev,size=512m,mode=1777",
		"/tmp/work:/src:ro,Z", "--workdir /src", "--env=GOPROXY=off", "--env=CGO_ENABLED=0",
		"--pull=never", "go build -trimpath -o /tmp/prog . && /tmp/prog",
	} {
		if !strings.Contains(args, required) {
			t.Fatalf("sandbox args lost %q: %s", required, args)
		}
	}
	for _, forbidden := range []string{"--privileged", "--network=host", "--device", "-v /:/", "/var/run/docker.sock"} {
		if strings.Contains(args, forbidden) {
			t.Fatalf("sandbox args contain %q: %s", forbidden, args)
		}
	}
}

func TestGradeRejectsTaggedImageBeforeExecution(t *testing.T) {
	executed := 0
	_, err := gradeSolutionWith(context.Background(), gradeOptions{Podman: "podman", Image: "localhost/grader:v1", Dir: t.TempDir()}, "package main\n",
		func(context.Context, []string) ([]byte, []byte, error) {
			executed++
			return nil, nil, nil
		})
	if err == nil || !strings.Contains(err.Error(), "immutable") || executed != 0 {
		t.Fatalf("tagged image was not rejected before execution: %v (%d runs)", err, executed)
	}
}

func TestGradeRejectsOversizedCode(t *testing.T) {
	_, err := gradeSolutionWith(context.Background(), gradeOptions{Image: testImage, Dir: t.TempDir()}, strings.Repeat("x", 256<<10+1),
		func(context.Context, []string) ([]byte, []byte, error) { return nil, nil, nil })
	if err == nil {
		t.Fatal("oversized code was accepted")
	}
}

func TestGradeInterpretsSandboxOutcomes(t *testing.T) {
	valid := "package main\n\nfunc RotateRight(values []int64, n int) []int64 { return values }\n"
	cases := []struct {
		name   string
		stdout string
		stderr string
		err    error
		passed bool
		detail string
	}{
		{"oracle", oracleSentinel + "\n", "", nil, true, "oracle passed"},
		{"compile", "", "solution.go:3:1: syntax error: unexpected EOF", os.ErrInvalid, false, "does not compile"},
		{"wrong result", "case 2 returned the wrong values: got [] want [3 1 2]\n", "", os.ErrInvalid, false, "did not pass the tracked oracle"},
		{"silent", "", "", nil, false, "did not pass the tracked oracle"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result, err := gradeSolutionWith(context.Background(), gradeOptions{Image: testImage, Dir: t.TempDir()}, valid,
				func(context.Context, []string) ([]byte, []byte, error) {
					return []byte(test.stdout), []byte(test.stderr), test.err
				})
			if err != nil {
				t.Fatalf("grading failed: %v", err)
			}
			if result.Passed != test.passed || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("unexpected grade: %+v", result)
			}
		})
	}
}

func TestSandboxBudgetIsBounded(t *testing.T) {
	if sandboxBudget <= 0 || sandboxBudget > 90*time.Second {
		t.Fatalf("sandbox budget is not a bounded duration: %s", sandboxBudget)
	}
}

func TestCLIHelpListAndUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr); code != exitPass || !strings.Contains(stdout.String(), "engine-smoke") {
		t.Fatalf("help failed: %d %q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"list"}, &stdout, &stderr); code != exitPass || !strings.Contains(stdout.String(), "coding-short") {
		t.Fatalf("list failed: %d %q", code, stdout.String())
	}
	if code := run([]string{"unknown"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("unknown command did not fail usage: %d", code)
	}
	if code := run(nil, &stdout, &stderr); code != exitUsage {
		t.Fatalf("missing command did not fail usage: %d", code)
	}
	if code := run([]string{"run"}, &stdout, &stderr); code != exitUsage || !strings.Contains(stderr.String(), "--gateway") {
		t.Fatalf("missing options did not fail usage: %d %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"run", "--list"}, &stdout, &stderr); code != exitPass {
		t.Fatalf("run --list failed: %d", code)
	}
}

func TestCLIRejectsUnsupportedRoute(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"run", "--gateway", "http://127.0.0.1:1/v1", "--model", "m", "--route", "dflash3", "--out", filepath.Join(t.TempDir(), "o"), "--grader-image", testImage}, &stdout, &stderr)
	if code != exitUsage || !strings.Contains(stderr.String(), "--route") {
		t.Fatalf("unsupported route was accepted: %d %q", code, stderr.String())
	}
}

func TestReadKeyRejectsEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readKey(path); err == nil {
		t.Fatal("empty key file was accepted")
	}
	if err := os.WriteFile(path, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := readKey(path)
	if err != nil || key != "secret" {
		t.Fatalf("key was not read: %q %v", key, err)
	}
}

func TestEvidenceJSONKeysAreStable(t *testing.T) {
	encoded, err := json.Marshal(suiteReport{Speculation: speculationResult{Status: "verified"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema", "status", "cases", "speculation", "duration_seconds", "draft_tokens"} {
		if !strings.Contains(string(encoded), key) {
			t.Fatalf("evidence lost %q: %s", key, encoded)
		}
	}
}
