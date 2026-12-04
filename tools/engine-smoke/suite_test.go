package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testImage = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// fakeGateway answers the screen deterministically and can misbehave on request
// so every failure path is exercised without inference hardware.
type fakeGateway struct {
	model            string
	literal          string
	emptyLiteral     bool
	toolCalls        int
	streamProblem    bool
	unobservable     bool
	draftTokens      int64
	accepted         int64
	application      string
	otherApplication string
	codingCode       string
	streamFinish     string
	models           []string

	mu     sync.Mutex
	seq    int
	ids    []string
	server *httptest.Server
}

func newFakeGateway(t *testing.T, gateway *fakeGateway) *fakeGateway {
	t.Helper()
	if gateway.model == "" {
		gateway.model = "test/model"
	}
	if gateway.literal == "" && !gateway.emptyLiteral {
		gateway.literal = literalWant()
	}
	if gateway.toolCalls == 0 {
		gateway.toolCalls = 1
	}
	if gateway.codingCode == "" {
		gateway.codingCode = `{"code":"package main\n\nfunc RotateRight(values []int64, n int) []int64 { return values }\n"}`
	}
	if gateway.application == "" {
		gateway.application = "llama-cpp"
	}
	if gateway.streamFinish == "" {
		gateway.streamFinish = "stop"
	}
	gateway.server = httptest.NewServer(http.HandlerFunc(gateway.handle))
	t.Cleanup(gateway.server.Close)
	return gateway
}

func (g *fakeGateway) handle(writer http.ResponseWriter, request *http.Request) {
	switch {
	case request.Method == http.MethodGet && request.URL.Path == "/v1/models":
		data := g.models
		if len(data) == 0 {
			data = []string{g.model}
		}
		payload := map[string]any{"object": "list"}
		entries := make([]map[string]any, 0, len(data))
		for _, id := range data {
			entries = append(entries, map[string]any{"id": id, "object": "model"})
		}
		payload["data"] = entries
		writeTestJSON(writer, payload)
	case request.Method == http.MethodGet && request.URL.Path == "/paracetamol/v1/status":
		data := g.models
		if len(data) == 0 {
			data = []string{g.model}
		}
		models := make([]map[string]any, 0, len(data))
		for _, id := range data {
			application := g.application
			if id != g.model && g.otherApplication != "" {
				application = g.otherApplication
			}
			models = append(models, map[string]any{"id": id, "application": application})
		}
		writeTestJSON(writer, map[string]any{"models": models, "applications": []string{g.application}})
	case request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, "/paracetamol/v1/requests/"):
		record := map[string]any{"model": g.model, "application": g.application, "stream": false}
		if !g.unobservable {
			record["backend_timings"] = map[string]any{
				"generated_tokens": 32, "draft_tokens": g.draftTokens, "draft_accepted_tokens": g.accepted,
			}
		}
		writeTestJSON(writer, map[string]any{
			"schema": reportSchema, "instance_id": "0123456789abcdef0123456789abcdef", "record": record,
		})
	case request.Method == http.MethodPost && request.URL.Path == "/v1/chat/completions":
		g.chat(writer, request)
	default:
		http.NotFound(writer, request)
	}
}

func (g *fakeGateway) nextID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	id := fmt.Sprintf("0123456789abcdef0123456789abcdef%016d", g.seq)
	g.ids = append(g.ids, id)
	return id
}

func (g *fakeGateway) chat(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
		Stream bool `json:"stream"`
	}
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		http.Error(writer, "bad body", http.StatusBadRequest)
		return
	}
	writer.Header().Set(requestIDHeader, g.nextID())
	var transcript strings.Builder
	var toolResult bool
	for _, message := range body.Messages {
		text, _ := message.Content.(string)
		transcript.WriteString(" ")
		transcript.WriteString(text)
		if message.Role == "tool" {
			toolResult = true
		}
	}
	said := transcript.String()
	switch {
	case strings.Contains(said, "Synthetic immutable records"):
		_, want := retrievalFixture()
		g.reply(writer, body.Stream, want, "stop", nil)
	case strings.Contains(said, "RotateRight"):
		g.reply(writer, body.Stream, g.codingCode, "stop", nil)
	case strings.Contains(said, "Use read to inspect"):
		if toolResult {
			g.reply(writer, body.Stream, toolValue, "stop", nil)
			return
		}
		calls := make([]map[string]any, 0, g.toolCalls)
		for index := 0; index < g.toolCalls; index++ {
			calls = append(calls, map[string]any{
				"id": fmt.Sprintf("call_%d", index), "type": "function",
				"function": map[string]any{"name": toolFunction, "arguments": `{"path":"/etc/hostname"}`},
			})
		}
		g.reply(writer, body.Stream, "", "tool_calls", calls)
	case strings.Contains(said, "<license>"):
		g.reply(writer, body.Stream, g.literal, "stop", nil)
	case strings.Contains(said, streamValue):
		g.stream(writer, body.Stream)
	default:
		g.reply(writer, body.Stream, "unexpected", "stop", nil)
	}
}

func (g *fakeGateway) reply(writer http.ResponseWriter, stream bool, content, finish string, calls []map[string]any) {
	message := map[string]any{"role": "assistant", "content": content}
	if len(calls) > 0 {
		message["content"] = nil
		message["tool_calls"] = calls
	}
	if stream {
		writer.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(writer, "data: %s\n\n", mustJSON(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": content}}}}))
		fmt.Fprintf(writer, "data: %s\n\n", mustJSON(map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "delta": map[string]any{}}}}))
		fmt.Fprint(writer, "data: [DONE]\n\n")
		return
	}
	writeTestJSON(writer, map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "message": message}}})
}

func (g *fakeGateway) stream(writer http.ResponseWriter, stream bool) {
	if !stream {
		g.reply(writer, false, streamValue, g.streamFinish, nil)
		return
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	if g.streamProblem {
		fmt.Fprint(writer, "data: this-is-not-json\n\n")
	}
	half := len(streamValue) / 2
	fmt.Fprintf(writer, "data: %s\n\n", mustJSON(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": streamValue[:half]}}}}))
	fmt.Fprintf(writer, "data: %s\n\n", mustJSON(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": streamValue[half:]}}}}))
	fmt.Fprintf(writer, "data: %s\n\n", mustJSON(map[string]any{"choices": []any{map[string]any{"finish_reason": g.streamFinish, "delta": map[string]any{}}}}))
	fmt.Fprint(writer, "data: [DONE]\n\n")
}

func writeTestJSON(writer http.ResponseWriter, value any) {
	writer.Header().Set("Content-Type", "application/json")
	_, _ = writer.Write([]byte(mustJSON(value)))
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func testOptions(t *testing.T, gateway *fakeGateway, route string) options {
	t.Helper()
	return options{
		gateway:     gateway.server.URL + "/v1",
		model:       gateway.model,
		route:       route,
		out:         filepath.Join(t.TempDir(), "smoke"),
		graderImage: testImage,
		podman:      "podman",
		timeout:     30 * time.Second,
		effort:      "medium",
	}
}

func stubGrade(result gradeResult, call *int) func(context.Context, gradeOptions, string) (gradeResult, error) {
	return func(_ context.Context, options gradeOptions, code string) (gradeResult, error) {
		if call != nil {
			*call++
		}
		if options.Image != testImage {
			return gradeResult{}, fmt.Errorf("unexpected image %s", options.Image)
		}
		if !strings.Contains(code, "RotateRight") {
			return gradeResult{}, fmt.Errorf("generated code was not passed to the sandbox")
		}
		return result, nil
	}
}

func TestSuitePasses(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 40, accepted: 20})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true, Detail: "oracle passed"}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "pass" || report.statusLabel() != "PASS" {
		t.Fatalf("suite did not pass: %+v", report.Cases)
	}
	if report.Speculation.Status != "verified" || report.Speculation.Drafted == 0 || report.Speculation.Accepted == 0 {
		t.Fatalf("speculation was not verified: %+v", report.Speculation)
	}
	if len(report.Cases) != len(caseDefinitions)+1 {
		t.Fatalf("unexpected case count: %d", len(report.Cases))
	}
	for _, result := range report.Cases {
		if result.Status != "pass" && result.Status != "verified" {
			t.Fatalf("case %s did not pass: %s", result.Name, result.Detail)
		}
	}
	for _, name := range []string{"result.json", "summary.txt", "requests.jsonl"} {
		if _, err := os.Stat(filepath.Join(opts.out, name)); err != nil {
			t.Fatalf("missing evidence %s: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(opts.out, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded suiteReport
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Schema != resultSchema {
		t.Fatalf("result.json is not the tracked schema: %v", err)
	}
}

func TestSuiteFailsOnEmptyContent(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{emptyLiteral: true})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(report.Cases[len(report.Cases)-2].Detail, "literal mismatch") {
		t.Fatalf("empty literal was not rejected: %+v", report.Cases)
	}
	if report.Speculation.Status != "skipped" {
		t.Fatalf("speculation should stay unmeasured after a failure: %+v", report.Speculation)
	}
}

func TestSuiteFailsOnWrongToolCount(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{toolCalls: 2, draftTokens: 10, accepted: 5})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(lastCase(t, report).Detail, "2 tool calls") {
		t.Fatalf("duplicate tool calls were not rejected: %+v", report.Cases)
	}
}

func TestSuiteFailsOnStreamProtocolError(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{streamProblem: true, draftTokens: 10, accepted: 5})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(lastCase(t, report).Detail, "protocol problems") {
		t.Fatalf("malformed SSE was not rejected: %+v", report.Cases)
	}
}

func TestSuiteFailsOnDraftMismatch(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 0, accepted: 0})
	opts := testOptions(t, gateway, routeMTP)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || report.Speculation.Status != "mismatch" {
		t.Fatalf("zero draft counters on an mtp route were not rejected: %+v", report.Speculation)
	}
}

func TestSuiteRejectsUnobservableSpeculation(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{unobservable: true})
	opts := testOptions(t, gateway, routeMTP)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || report.Speculation.Status != "unobservable" || !strings.Contains(report.Speculation.Detail, "llama-cpp") {
		t.Fatalf("unobservable counters did not fail the screen: %+v", report.Speculation)
	}
	opts.out = filepath.Join(t.TempDir(), "allowed")
	opts.allowUnobservable = true
	report, err = executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "pass" || report.Speculation.Status != "unobservable" {
		t.Fatalf("explicit opt-in did not accept unobservable counters: %+v", report)
	}
}

func TestSuiteRejectsOffRouteWithDraftCounters(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 12, accepted: 6})
	opts := testOptions(t, gateway, routeOff)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || report.Speculation.Status != "mismatch" {
		t.Fatalf("off route with drafted tokens was not rejected: %+v", report.Speculation)
	}
}

func TestSuiteAcceptsOffRouteWithoutCounters(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{unobservable: true})
	opts := testOptions(t, gateway, routeOff)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "pass" || report.Speculation.Status != "verified" {
		t.Fatalf("off route without counters was not accepted: %+v", report.Speculation)
	}
}

func TestSuiteFailsOnNonCompilingCode(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: false, Detail: "generated code does not compile: solution.go:3:1: expected declaration"}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(lastCase(t, report).Detail, "does not compile") {
		t.Fatalf("non-compiling code was not rejected: %+v", report.Cases)
	}
}

func TestSuiteRejectsUnexpectedModel(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{models: []string{"test/model", "other/model"}, otherApplication: "other-engine", draftTokens: 1, accepted: 1})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(report.Cases[0].Detail, "other/model") {
		t.Fatalf("mixed-engine gateway was not rejected: %+v", report.Cases[0])
	}
}

func TestSuiteRejectsWrongEngine(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{application: "other-engine", draftTokens: 1, accepted: 1})
	opts := testOptions(t, gateway, routeDFlash2)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(report.Cases[0].Detail, "expects llama.cpp") {
		t.Fatalf("a non-llama.cpp engine was not rejected: %+v", report.Cases[0])
	}
}

func TestRunCaseBudgetExpires(t *testing.T) {
	run := &suite{options: options{model: "test/model"}}
	outcome, err := run.runCase(context.Background(), caseDefinition{
		name: "slow", budget: 20 * time.Millisecond,
		run: func(ctx context.Context, _ *suite) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if err == nil || outcome.Status != "fail" || !strings.Contains(outcome.Detail, "case budget") {
		t.Fatalf("expired case was not reported: %+v %v", outcome, err)
	}
}

func TestExistingOutputDirectoryIsRefused(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 1, accepted: 1})
	opts := testOptions(t, gateway, routeDFlash2)
	if _, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil)); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	if _, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil)); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing output directory was reused: %v", err)
	}
}

func TestUnreachableGatewayFailsIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	opts := options{gateway: url + "/v1", model: "test/model", route: routeDFlash2, out: filepath.Join(t.TempDir(), "smoke"), graderImage: testImage, timeout: 5 * time.Second}
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || report.Cases[0].Name != "identity" {
		t.Fatalf("unreachable gateway did not fail identity: %+v", report.Cases)
	}
}

func lastCase(t *testing.T, report suiteReport) caseResult {
	t.Helper()
	for index := len(report.Cases) - 1; index >= 0; index-- {
		if report.Cases[index].Name != "speculation" {
			return report.Cases[index]
		}
	}
	t.Fatal("report has no measured case")
	return caseResult{}
}

func TestWarmupFailureStopsTheScreen(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, `{"error":{"message":"loading"}}`, http.StatusServiceUnavailable)
	}))
	defer server.Close()
	opts := options{
		gateway: server.URL + "/v1", model: "test/model", route: routeDFlash2,
		out: filepath.Join(t.TempDir(), "smoke"), graderImage: testImage,
		timeout: 5 * time.Second, warmup: 2 * time.Second, effort: "medium",
	}
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || report.Cases[0].Name != "warmup" || report.Cases[0].Status != "fail" || report.Speculation.Status != "skipped" {
		t.Fatalf("warmup failure did not stop the screen: %+v", report)
	}
	for _, result := range report.Cases[1:] {
		if result.Name != "speculation" {
			t.Fatalf("a case ran after the warmup failed: %+v", result)
		}
	}
}

func TestEffortValidation(t *testing.T) {
	base := options{gateway: "http://gateway.test/v1", model: "test/model", route: routeOff, out: "/tmp/out", graderImage: testImage, podman: "podman", timeout: time.Second}
	for _, effort := range []string{"low", "medium", "high", "xhigh"} {
		value := base
		value.effort = effort
		if err := value.validate(); err != nil {
			t.Fatalf("effort %s rejected: %v", effort, err)
		}
	}
	for _, effort := range []string{"", "none", "minimal", "MEDIUM"} {
		value := base
		value.effort = effort
		if err := value.validate(); err == nil {
			t.Fatalf("effort %q accepted", effort)
		}
	}
}
