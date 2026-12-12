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

	"paracetamol/internal/gateway"
)

const testImage = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// fakeGateway answers the screen deterministically and can misbehave on request
// so every failure path is exercised without inference hardware.
type fakeGateway struct {
	model             string
	literal           string
	emptyLiteral      bool
	toolCalls         int
	streamProblem     bool
	unobservable      bool
	draftTokens       int64
	accepted          int64
	application       string
	otherApplication  string
	codingCode        string
	streamFinish      string
	omitStreamHeader  bool
	multipleHeaders   bool
	omitHeader        bool
	duplicateID       bool
	badInstanceHeader bool
	warmContent       string
	warmFinish        string
	markerContent     string
	noneDraftOnly     bool
	mutateReport      func(map[string]any)
	records           map[string]map[string]any
	models            []string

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
	gateway.records = map[string]map[string]any{}
	gateway.server = httptest.NewServer(http.HandlerFunc(gateway.handle))
	t.Cleanup(gateway.server.Close)
	return gateway
}

func (g *fakeGateway) handle(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set(gateway.InstanceHeader, "0123456789abcdef0123456789abcdef")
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
		writeTestJSON(writer, map[string]any{"schema": gateway.StatusSchema, "instance_id": "0123456789abcdef0123456789abcdef", "inventory_fingerprint": strings.Repeat("b", 64), "models": models, "applications": []string{g.application}})
	case request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, "/paracetamol/v1/requests/"):
		id := strings.TrimPrefix(request.URL.Path, reportPath)
		g.mu.Lock()
		record := g.records[id]
		g.mu.Unlock()
		report := map[string]any{
			"schema": reportSchema, "instance_id": "0123456789abcdef0123456789abcdef", "inventory_fingerprint": strings.Repeat("b", 64), "state": "completed", "record": record,
		}
		if g.mutateReport != nil {
			g.mutateReport(report)
		}
		writeTestJSON(writer, report)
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
	sequence := g.seq
	if g.duplicateID {
		sequence = 1
	}
	id := fmt.Sprintf("r0123456789abcdef0123456789abcdef-%016x", sequence)
	g.ids = append(g.ids, id)
	return id
}

func (g *fakeGateway) chat(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
		Stream bool   `json:"stream"`
		Effort string `json:"reasoning_effort"`
	}
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		http.Error(writer, "bad body", http.StatusBadRequest)
		return
	}
	id := g.nextID()
	if !g.omitHeader && !(body.Stream && g.omitStreamHeader) {
		writer.Header().Set(requestIDHeader, id)
		if g.multipleHeaders {
			writer.Header().Add(requestIDHeader, id)
		}
	}
	if g.badInstanceHeader {
		writer.Header().Set(gateway.InstanceHeader, strings.Repeat("d", 32))
	}
	mode := "thinking"
	if body.Effort == "none" {
		mode = "non_thinking"
	}
	record := map[string]any{"id": id, "model": g.model, "application": g.application, "stream": body.Stream, "outcome": "succeeded", "http_status": 200,
		"controls": map[string]any{"sampling_mode": mode, "reasoning": []any{map[string]any{"name": "reasoning_effort", "source": "client", "provided": true, "value": body.Effort}}},
	}
	timings := map[string]any{"generated_tokens": 32}
	if !g.unobservable {
		draft, accepted := g.draftTokens, g.accepted
		if g.noneDraftOnly && body.Effort != "none" {
			draft, accepted = 0, 0
		}
		timings["draft_tokens"], timings["draft_accepted_tokens"], timings["draft_verification_steps"] = draft, accepted, min(int64(8), draft)
	}
	record["backend_timings"] = timings
	defer func() {
		// The fake records before returning the completion, matching the ordinary
		// gateway's completed-request ledger rather than inventing report fields.
		g.mu.Lock()
		g.records[id] = record
		g.mu.Unlock()
	}()
	finish := "stop"
	defer func() {
		record["completion"] = map[string]any{"observation": "available", "finish_reasons": []any{map[string]any{"index": 0, "finish_reason": finish}}, "stream_done": body.Stream}
	}()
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
	case strings.Contains(said, "Reply with exactly: OK"):
		content := g.warmContent
		if content == "" {
			content = "OK"
		}
		if g.warmFinish != "" {
			finish = g.warmFinish
		}
		g.reply(writer, body.Stream, content, finish, nil)
	case strings.Contains(said, "SLOT_INIT_0_271828"):
		content := g.markerContent
		if content == "" {
			content = "SLOT_INIT_0_271828"
		}
		g.reply(writer, body.Stream, content, finish, nil)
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
		finish = "tool_calls"
		g.reply(writer, body.Stream, "", finish, calls)
	case strings.Contains(said, "<license>"):
		g.reply(writer, body.Stream, g.literal, "stop", nil)
	case strings.Contains(said, streamValue):
		finish = g.streamFinish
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
	if report.Status != "fail" || lastCase(t, report).Name != "coding-short" || !strings.Contains(lastCase(t, report).Detail, "lacks drafting and acceptance") {
		t.Fatalf("zero draft counters on an mtp route were not rejected: %+v", report.Speculation)
	}
}

func TestSuiteRejectsUnobservableSpeculation(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{unobservable: true})
	opts := testOptions(t, gateway, routeMTP)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "fail" || !strings.Contains(lastCase(t, report).Detail, "incomplete draft counter tuple") || lastCase(t, report).Name != "coding-short" {
		t.Fatalf("missing meaningful counters did not stop coding: %+v", report)
	}
}

func TestSuiteRejectsOffRouteWithDraftCounters(t *testing.T) {
	gateway := newFakeGateway(t, &fakeGateway{draftTokens: 12, accepted: 6})
	opts := testOptions(t, gateway, routeOff)
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatalf("suite failed to run: %v", err)
	}
	if report.Status != "fail" || !strings.Contains(lastCase(t, report).Detail, "plain control") {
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

func TestWarmupValidatesExactCompletedAnswer(t *testing.T) {
	for _, test := range []struct{ name, content, finish string }{
		{"wrong", "unexpected", "stop"}, {"truncated", "OK", "length"},
	} {
		t.Run(test.name, func(t *testing.T) {
			g := newFakeGateway(t, &fakeGateway{warmContent: test.content, warmFinish: test.finish, draftTokens: 10, accepted: 5})
			opts := testOptions(t, g, routeDFlash2)
			opts.warmup = time.Second
			report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != "fail" || lastCase(t, report).Name != "warmup" || len(g.ids) != 1 {
				t.Fatalf("warmup did not fail fast: %+v", report)
			}
			data, err := os.ReadFile(filepath.Join(opts.out, "requests.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), test.content) || !strings.Contains(string(data), test.finish) {
				t.Fatalf("first attempt missing: %s", data)
			}
		})
	}
}

func TestMarkerFailsBeforeRetrievalOrCoding(t *testing.T) {
	g := newFakeGateway(t, &fakeGateway{markerContent: "wrong", draftTokens: 10, accepted: 5})
	opts := testOptions(t, g, routeDFlash2)
	opts.warmup = time.Second
	graded := 0
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, &graded))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "fail" || lastCase(t, report).Name != "prefill-marker" || len(g.ids) != 2 || graded != 0 {
		t.Fatalf("marker failure did not stop before expensive cases: %+v", report)
	}
	data, err := os.ReadFile(filepath.Join(opts.out, "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(string(data), "Reply with exactly: OK") > strings.Index(string(data), "Return exactly SLOT_INIT_0_271828") {
		t.Fatal("marker did not immediately follow warmup")
	}
}

func TestMissingOrDuplicateRequestHeadersStopImmediately(t *testing.T) {
	for _, test := range []struct {
		name     string
		setup    func(*fakeGateway)
		requests int
	}{
		{"missing", func(g *fakeGateway) { g.omitHeader = true }, 1},
		{"duplicate", func(g *fakeGateway) { g.duplicateID = true }, 2},
		{"wrong instance", func(g *fakeGateway) { g.badInstanceHeader = true }, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			g := &fakeGateway{draftTokens: 10, accepted: 5}
			test.setup(g)
			newFakeGateway(t, g)
			opts := testOptions(t, g, routeDFlash2)
			report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != "fail" || len(g.ids) != test.requests {
				t.Fatalf("invalid headers did not fail fast: %+v", report)
			}
			data, err := os.ReadFile(filepath.Join(opts.out, "requests.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "SLOT_INIT_0_271828") {
				t.Fatalf("missing-header first attempt dropped: %s", data)
			}
		})
	}
}

func TestReportCorrelationFailuresStopImmediately(t *testing.T) {
	cases := map[string]func(map[string]any){
		"schema":         func(r map[string]any) { r["schema"] = "unknown" },
		"instance":       func(r map[string]any) { r["instance_id"] = strings.Repeat("d", 32) },
		"inventory":      func(r map[string]any) { r["inventory_fingerprint"] = strings.Repeat("c", 64) },
		"state":          func(r map[string]any) { r["state"] = "wrong" },
		"missing record": func(r map[string]any) { r["record"] = nil },
	}
	for field, value := range map[string]any{"id": "another", "model": "other/model", "application": "other", "stream": true, "outcome": "upstream-error", "http_status": 500} {
		cases[field] = func(r map[string]any) { r["record"].(map[string]any)[field] = value }
	}
	cases["finish"] = func(r map[string]any) {
		r["record"].(map[string]any)["completion"] = map[string]any{"observation": "available", "finish_reasons": []any{map[string]any{"index": 0, "finish_reason": "length"}}}
	}
	cases["effort"] = func(r map[string]any) { r["record"].(map[string]any)["controls"] = map[string]any{} }
	cases["thinking mode"] = func(r map[string]any) {
		r["record"].(map[string]any)["controls"].(map[string]any)["sampling_mode"] = "thinking"
	}
	cases["generated"] = func(r map[string]any) {
		delete(r["record"].(map[string]any)["backend_timings"].(map[string]any), "generated_tokens")
	}
	for _, field := range []string{"draft_tokens", "draft_accepted_tokens", "draft_verification_steps"} {
		cases["missing "+field] = func(r map[string]any) {
			delete(r["record"].(map[string]any)["backend_timings"].(map[string]any), field)
		}
		cases["negative "+field] = func(r map[string]any) { r["record"].(map[string]any)["backend_timings"].(map[string]any)[field] = -1 }
	}
	cases["accepted exceeds drafted"] = func(r map[string]any) {
		r["record"].(map[string]any)["backend_timings"].(map[string]any)["draft_accepted_tokens"] = 11
	}
	cases["accepted exceeds generated"] = func(r map[string]any) {
		r["record"].(map[string]any)["backend_timings"] = map[string]any{"generated_tokens": 5, "draft_tokens": 10, "draft_accepted_tokens": 6, "draft_verification_steps": 2}
	}
	cases["missing verification work"] = func(r map[string]any) {
		r["record"].(map[string]any)["backend_timings"].(map[string]any)["draft_verification_steps"] = 0
	}
	cases["verification exceeds generated"] = func(r map[string]any) {
		r["record"].(map[string]any)["backend_timings"].(map[string]any)["draft_verification_steps"] = 33
	}
	cases["verification exceeds drafted"] = func(r map[string]any) {
		r["record"].(map[string]any)["backend_timings"].(map[string]any)["draft_verification_steps"] = 11
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5, mutateReport: mutate})
			report, err := executeWith(context.Background(), testOptions(t, g, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: true}, nil))
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != "fail" || len(g.ids) != 1 || lastCase(t, report).Name != "prefill-marker" {
				t.Fatalf("report mismatch did not fail fast: %+v", report)
			}
		})
	}
}

func TestTinyNoneDraftingCannotProveSelectedEffort(t *testing.T) {
	g := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5, noneDraftOnly: true})
	opts := testOptions(t, g, routeDFlash2)
	opts.effort = "xhigh"
	report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "fail" || lastCase(t, report).Name != "coding-short" || report.Effort != "xhigh" || !strings.Contains(lastCase(t, report).Detail, "lacks drafting and acceptance") {
		t.Fatalf("none-only drafting falsely proved xhigh: %+v", report)
	}
}

func TestSuitePassesAtXhighOnDistinctRoutes(t *testing.T) {
	for _, route := range []string{routeDFlash2, routeOff} {
		t.Run(route, func(t *testing.T) {
			g := &fakeGateway{draftTokens: 10, accepted: 5}
			if route == routeOff {
				g.draftTokens, g.accepted, g.unobservable = 0, 0, true
			}
			newFakeGateway(t, g)
			opts := testOptions(t, g, route)
			opts.effort, opts.warmup = "xhigh", time.Second
			report, err := executeWith(context.Background(), opts, io.Discard, stubGrade(gradeResult{Passed: true}, nil))
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != "pass" || report.Effort != "xhigh" || report.Route != route || report.Instance == "" || report.Inventory == "" {
				t.Fatalf("xhigh route failed or lost identity: %+v", report)
			}
			if route == routeOff && report.Speculation.Drafted != 0 {
				t.Fatal("plain route drafted")
			}
		})
	}
}

func TestStreamRequiresCorrelatedHeadersAndReport(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*fakeGateway)
	}{
		{"missing header", func(g *fakeGateway) { g.omitStreamHeader = true }},
		{"wrong stream report", func(g *fakeGateway) {
			g.mutateReport = func(r map[string]any) {
				record := r["record"].(map[string]any)
				if record["stream"] == true {
					record["stream"] = false
				}
			}
		}},
		{"missing done report", func(g *fakeGateway) {
			g.mutateReport = func(r map[string]any) {
				record := r["record"].(map[string]any)
				if record["stream"] == true {
					record["completion"].(map[string]any)["stream_done"] = false
				}
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			g := &fakeGateway{draftTokens: 10, accepted: 5}
			test.setup(g)
			newFakeGateway(t, g)
			graded := 0
			report, err := executeWith(context.Background(), testOptions(t, g, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: true}, &graded))
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != "fail" || lastCase(t, report).Name != "stream" || graded != 0 {
				t.Fatalf("stream evidence failure did not stop before coding: %+v", report)
			}
		})
	}
}

func TestRepeatedRequestIDHeaderFails(t *testing.T) {
	g := newFakeGateway(t, &fakeGateway{multipleHeaders: true, draftTokens: 10, accepted: 5})
	report, err := executeWith(context.Background(), testOptions(t, g, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "fail" || len(g.ids) != 1 {
		t.Fatalf("repeated header accepted: %+v", report)
	}
}

func TestReportWaitsForPublicationWithoutRepeatingInference(t *testing.T) {
	observed := 0
	g := newFakeGateway(t, &fakeGateway{draftTokens: 10, accepted: 5, mutateReport: func(r map[string]any) {
		observed++
		if observed == 1 {
			r["state"] = "active"
		}
	}})
	report, err := executeWith(context.Background(), testOptions(t, g, routeDFlash2), io.Discard, stubGrade(gradeResult{Passed: true}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "pass" || observed != len(g.ids)+1 || len(g.ids) != 7 {
		t.Fatalf("publication poll repeated or lost inference: %+v, reports=%d, requests=%d", report, observed, len(g.ids))
	}
}

func TestSpeculationCannotPassWithoutCorrelatedRequests(t *testing.T) {
	run := suite{options: options{route: routeDFlash2}}
	if result := run.checkSpeculation(context.Background()); result.Status != "mismatch" {
		t.Fatalf("empty evidence passed: %+v", result)
	}
}
