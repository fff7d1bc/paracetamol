package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"paracetamol/internal/gateway"
)

const (
	routeMTP     = "mtp"
	routeDFlash2 = "dflash2"
	routeOff     = "off"

	resultSchema = "paracetamol.engine-smoke.v2"
)

type options struct {
	gateway     string
	model       string
	route       string
	out         string
	graderImage string
	apiKeyFile  string
	apiKey      string
	podman      string
	timeout     time.Duration
	warmup      time.Duration
	effort      string
}

type caseDefinition struct {
	name    string
	budget  time.Duration
	summary string
	run     func(context.Context, *suite) error
}

type caseResult struct {
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	Detail     string   `json:"detail,omitempty"`
	Duration   float64  `json:"duration_seconds"`
	RequestIDs []string `json:"request_ids,omitempty"`
}

type speculationResult struct {
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Requests int    `json:"requests"`
	Drafted  int64  `json:"draft_tokens"`
	Accepted int64  `json:"draft_accepted_tokens"`
}

type suiteReport struct {
	Schema      string            `json:"schema"`
	Tool        string            `json:"tool"`
	Gateway     string            `json:"gateway"`
	Model       string            `json:"model"`
	Route       string            `json:"route"`
	Effort      string            `json:"effort"`
	Instance    string            `json:"instance_id"`
	Inventory   string            `json:"inventory_fingerprint"`
	Status      string            `json:"status"`
	StartedAt   string            `json:"started_at"`
	Duration    float64           `json:"duration_seconds"`
	Cases       []caseResult      `json:"cases"`
	Speculation speculationResult `json:"speculation"`
}

func (r suiteReport) statusLabel() string {
	if r.Status == "pass" {
		return "PASS"
	}
	return "FAIL"
}

var caseDefinitions = []caseDefinition{
	{name: "identity", budget: 5 * time.Second, summary: "requested model on a single-engine gateway", run: runIdentity},
	{name: "prefill-marker", budget: 20 * time.Second, summary: "exact previously failing slot initialization marker", run: runPrefillMarker},
	{name: "retrieval-4k", budget: 30 * time.Second, summary: "six exact values from a synthetic 4K record table", run: runRetrieval},
	{name: "literal-xml", budget: 20 * time.Second, summary: "exact literal with no tool call", run: runLiteral},
	{name: "tool-once", budget: 30 * time.Second, summary: "one read call, then the exact literal", run: runToolOnce},
	{name: "stream", budget: 20 * time.Second, summary: "SSE content, finish, and [DONE]", run: runStream},
	{name: "coding-short", budget: 90 * time.Second, summary: "tiny Go task compiles and passes a tracked oracle", run: runCoding},
}

type suite struct {
	options  options
	client   *client
	dir      string
	grade    func(context.Context, gradeOptions, string) (gradeResult, error)
	requests []string
	reports  []requestEvidence
	raw      *os.File
	results  []caseResult
}

func globalContext() context.Context {
	ctx, _ := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return ctx
}

func execute(ctx context.Context, opts options, stderr io.Writer) (suiteReport, error) {
	return executeWith(ctx, opts, stderr, gradeSolution)
}

func executeWith(ctx context.Context, opts options, stderr io.Writer, grade func(context.Context, gradeOptions, string) (gradeResult, error)) (suiteReport, error) {
	client, err := newClient(opts.gateway, opts.apiKey)
	if err != nil {
		return suiteReport{}, err
	}
	dir, err := newOutputDir(opts.out)
	if err != nil {
		return suiteReport{}, err
	}
	raw, err := os.OpenFile(filepath.Join(dir, "requests.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return suiteReport{}, err
	}
	defer raw.Close()
	run := &suite{options: opts, client: client, dir: dir, grade: grade, raw: raw}
	return run.execute(ctx, stderr)
}

func newOutputDir(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	switch _, err := os.Stat(absolute); {
	case err == nil:
		return "", fmt.Errorf("output directory already exists: %s", absolute)
	case !errors.Is(err, os.ErrNotExist):
		return "", err
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return "", err
	}
	return absolute, nil
}

func (s *suite) execute(ctx context.Context, stderr io.Writer) (suiteReport, error) {
	started := time.Now()
	summary := suiteReport{
		Schema: resultSchema, Tool: toolVersion, Gateway: s.options.gateway,
		Model: s.options.model, Route: s.options.route, Effort: s.options.effort, StartedAt: started.UTC().Format(time.RFC3339),
		Speculation: speculationResult{Status: "skipped"},
	}
	if s.options.warmup > 0 {
		outcome, err := s.warm(ctx)
		s.results = append(s.results, outcome)
		fmt.Fprintf(stderr, "engine-smoke: %-13s %-4s %5.1fs %s\n", outcome.Name, outcome.Status, outcome.Duration, outcome.Detail)
		if err != nil {
			summary.Status = "fail"
		}
	}
	budgetCtx, cancel := context.WithTimeout(ctx, s.options.timeout)
	defer cancel()
	for _, definition := range caseDefinitions {
		if summary.Status != "" {
			break
		}
		outcome, err := s.runCase(budgetCtx, definition)
		s.results = append(s.results, outcome)
		fmt.Fprintf(stderr, "engine-smoke: %-13s %-4s %5.1fs %s\n", definition.name, outcome.Status, outcome.Duration, outcome.Detail)
		if err != nil {
			summary.Status = "fail"
			break
		}
	}
	// The counter check belongs to the requests above, so it runs only after
	// they passed; a failed case stops the screen and leaves it unmeasured.
	if summary.Status == "" {
		summary.Speculation = s.checkSpeculation(budgetCtx)
		if summary.Speculation.Status != "verified" {
			summary.Status = "fail"
		}
	}
	if summary.Status == "" {
		summary.Status = "pass"
	}
	summary.Instance, summary.Inventory = s.client.instance, s.client.inventory
	summary.Duration = time.Since(started).Seconds()
	summary.Cases = append([]caseResult(nil), s.results...)
	summary.Cases = append(summary.Cases, caseResult{Name: "speculation", Status: summary.Speculation.Status, Detail: summary.Speculation.Detail})
	if err := s.writeEvidence(summary); err != nil {
		return summary, err
	}
	return summary, nil
}

// warm forces the gateway's lazy backend start outside the case budgets. Model
// load for a 100 GiB target takes minutes, so charging it to the identity case
// would only measure cold storage.
func (s *suite) warm(parent context.Context) (caseResult, error) {
	began := time.Now()
	ctx, cancel := context.WithTimeout(parent, s.options.warmup)
	defer cancel()
	before := len(s.requests)
	reply, err := s.chat(ctx, "warmup", map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": "Reply with exactly: OK"}},
		"max_tokens":       8,
		"temperature":      0,
		"reasoning_effort": "none",
	})
	if err == nil {
		err = exactReply(reply, "OK")
	}
	outcome := caseResult{Name: "warmup", Status: "pass", Duration: time.Since(began).Seconds(), RequestIDs: append([]string(nil), s.requests[before:]...)}
	switch {
	case err == nil:
		return outcome, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		outcome.Status = "fail"
		outcome.Detail = fmt.Sprintf("backend did not become ready within %s", s.options.warmup)
	default:
		outcome.Status = "fail"
		outcome.Detail = "warmup request failed: " + err.Error()
	}
	return outcome, errors.New(outcome.Detail)
}

func (s *suite) runCase(ctx context.Context, definition caseDefinition) (caseResult, error) {
	began := time.Now()
	caseCtx, cancel := context.WithTimeout(ctx, definition.budget)
	defer cancel()
	before := len(s.requests)
	err := definition.run(caseCtx, s)
	outcome := caseResult{
		Name: definition.name, Status: "pass", Duration: time.Since(began).Seconds(),
		RequestIDs: append([]string(nil), s.requests[before:]...),
	}
	switch {
	case errors.Is(caseCtx.Err(), context.DeadlineExceeded):
		outcome.Status = "fail"
		outcome.Detail = fmt.Sprintf("exceeded the %s case budget", definition.budget)
		return outcome, errors.New(outcome.Detail)
	case errors.Is(caseCtx.Err(), context.Canceled):
		outcome.Status = "fail"
		outcome.Detail = "suite interrupted"
		return outcome, errors.New(outcome.Detail)
	case err != nil:
		outcome.Status = "fail"
		outcome.Detail = err.Error()
		return outcome, err
	}
	return outcome, nil
}

func (s *suite) record(caseName, path string, request any, response any, requestID string, headers ...http.Header) error {
	if requestID != "" {
		s.requests = append(s.requests, requestID)
	}
	if s.raw == nil {
		return nil
	}
	entry := map[string]any{"case": caseName, "path": path, "request_id": requestID, "request": request, "response": response}
	if len(headers) == 1 {
		entry["response_headers"] = headers[0]
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = s.raw.Write(append(encoded, '\n'))
	return err
}

func (s *suite) chat(ctx context.Context, caseName string, body map[string]any) (chatReply, error) {
	if s.client.instance == "" {
		if _, err := s.client.status(ctx); err != nil {
			return chatReply{}, err
		}
	}
	reply, err := s.client.chat(ctx, body)
	err = errors.Join(err, s.record(caseName, chatPath, body, string(reply.Raw), reply.RequestID, reply.Headers))
	if err == nil {
		err = s.validateEvidence(ctx, caseName, body, reply.Headers, reply.Finish, false)
	}
	return reply, err
}

type requestEvidence struct {
	Case   string
	Effort string
	Report requestReport
}

// Validate each first attempt before another request can hide missing evidence.
// A successful HTTP exchange alone does not establish a completed generation.
func (s *suite) validateEvidence(ctx context.Context, name string, body map[string]any, headers http.Header, finish string, stream bool) error {
	id := headers.Get(requestIDHeader)
	if len(headers.Values(requestIDHeader)) != 1 || !validRequestID(id) || id[1:33] != s.client.instance || len(headers.Values(gateway.InstanceHeader)) != 1 || headers.Get(gateway.InstanceHeader) != s.client.instance {
		return fmt.Errorf("missing or invalid request/instance response headers")
	}
	for _, earlier := range s.requests[:len(s.requests)-1] {
		if earlier == id {
			return fmt.Errorf("duplicate request ID %s", id)
		}
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	report, err := s.client.report(fetchCtx, id)
	err = errors.Join(err, s.record(name, reportPath+id, nil, string(s.client.reportRaw), "", s.client.reportHeaders))
	if err != nil {
		return err
	}
	r := report.Record
	if report.State != "completed" || r == nil || report.InstanceID != s.client.instance || report.InventoryFingerprint != s.client.inventory || r.ID != id || r.Model != s.options.model || r.Application != "llama-cpp" || r.Stream != stream {
		return fmt.Errorf("request report identity, inventory or request correlation mismatch")
	}
	if r.Outcome != gateway.OutcomeSucceeded || r.HTTPStatus != http.StatusOK {
		return fmt.Errorf("request report outcome was not successful")
	}
	c := r.Completion
	if c.Observation != gateway.CompletionAvailable || len(c.FinishReasons) != 1 || c.FinishReasons[0].Index != 0 || c.FinishReasons[0].FinishReason != finish || stream && (c.StreamDone == nil || !*c.StreamDone) {
		return fmt.Errorf("request report completion does not match the answer")
	}
	effort, _ := body["reasoning_effort"].(string)
	mode := "thinking"
	if effort == "none" {
		mode = "non_thinking"
	}
	if r.Controls.SamplingMode != mode {
		return fmt.Errorf("request report thinking mode mismatch")
	}
	seenEffort := 0
	for _, control := range r.Controls.Reasoning {
		if control.Name == "reasoning_effort" {
			seenEffort++
			if control.Source != gateway.ControlClient || !control.Provided || control.Value != effort {
				return fmt.Errorf("request report reasoning effort mismatch")
			}
		}
	}
	if seenEffort != 1 || len(r.Controls.Diagnostics) != 0 {
		return fmt.Errorf("request report lacks unambiguous reasoning effort evidence")
	}
	if err := validateCounters(r.BackendTimings, s.options.route, name == "coding-short"); err != nil {
		return err
	}
	s.reports = append(s.reports, requestEvidence{Case: name, Effort: effort, Report: report})
	return nil
}

func validateCounters(t gateway.BackendTimings, route string, meaningful bool) error {
	if t.GeneratedTokens == nil || *t.GeneratedTokens <= 0 {
		return fmt.Errorf("missing or invalid generated token counter")
	}
	d, a, v := t.DraftTokens, t.DraftAcceptedTokens, t.DraftVerificationSteps
	// Upstream omits the entire tuple when no drafting occurred. Tiny
	// literals may legitimately do this; the meaningful coding case must still
	// carry explicit speculative counters before that route can pass.
	if d == nil && a == nil && v == nil && (route == routeOff || !meaningful) {
		return nil
	}
	if d == nil || a == nil || v == nil {
		return fmt.Errorf("missing draft counters for route %s", route)
	}
	if *d < 0 || *a < 0 || *v < 0 || *a > *d || *a > *t.GeneratedTokens || *v > *t.GeneratedTokens || *d > 0 && *v == 0 {
		return fmt.Errorf("inconsistent draft counters")
	}
	if route == routeOff && (*d != 0 || *a != 0 || *v != 0) {
		return fmt.Errorf("route off has nonzero draft counters")
	}
	return nil
}

func (s *suite) checkSpeculation(_ context.Context) speculationResult {
	outcome := speculationResult{Status: "mismatch", Requests: len(s.reports)}
	if len(s.reports) == 0 || len(s.reports) != len(s.requests) {
		outcome.Detail = "missing correlated request reports"
		return outcome
	}
	meaningful := false
	for _, evidence := range s.reports {
		t := evidence.Report.Record.BackendTimings
		if t.DraftTokens != nil {
			outcome.Drafted += *t.DraftTokens
		}
		if t.DraftAcceptedTokens != nil {
			outcome.Accepted += *t.DraftAcceptedTokens
		}
		// Coding at the selected native effort exercises a real generation. Warmup,
		// none-only retrieval, and tiny literal successes cannot prove this route.
		if evidence.Case == "coding-short" && evidence.Effort == s.options.effort && t.DraftTokens != nil && t.DraftAcceptedTokens != nil && *t.DraftTokens > 0 && *t.DraftAcceptedTokens > 0 {
			meaningful = true
		}
	}
	if s.options.route != routeOff && !meaningful {
		outcome.Detail = "no positive drafting and acceptance on coding-short at selected effort " + s.options.effort
		return outcome
	}
	outcome.Status = "verified"
	outcome.Detail = fmt.Sprintf("%d drafted and %d accepted tokens across %d correlated reports", outcome.Drafted, outcome.Accepted, outcome.Requests)
	return outcome
}

func exactReply(reply chatReply, want string) error {
	if reply.Finish != "stop" {
		return fmt.Errorf("finish_reason %q, want stop", reply.Finish)
	}
	if len(reply.ToolCalls) != 0 {
		return fmt.Errorf("returned %d tool calls, want none", len(reply.ToolCalls))
	}
	if got := strings.TrimSpace(reply.Content); got != want {
		return fmt.Errorf("literal mismatch: got %q want %q", clip(got, 160), want)
	}
	return nil
}

func runPrefillMarker(ctx context.Context, s *suite) error {
	reply, err := s.chat(ctx, "prefill-marker", map[string]any{
		"model":      s.options.model,
		"messages":   []map[string]string{{"role": "user", "content": "Return exactly SLOT_INIT_0_271828, no explanation."}},
		"max_tokens": 128, "temperature": 0, "seed": 42,
		"reasoning_effort": "none", "cache_prompt": false, "id_slot": 0,
	})
	if err != nil {
		return err
	}
	return exactReply(reply, "SLOT_INIT_0_271828")
}

func (s *suite) writeEvidence(summary suiteReport) error {
	encoded, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.dir, "result.json"), append(encoded, '\n'), 0o600); err != nil {
		return err
	}
	var text strings.Builder
	fmt.Fprintf(&text, "engine-smoke %s\nmodel: %s\nroute: %s\nstatus: %s\nduration: %.1fs\nspeculation: %s (%s)\n",
		toolVersion, summary.Model, summary.Route, summary.statusLabel(), summary.Duration, summary.Speculation.Status, summary.Speculation.Detail)
	for _, result := range summary.Cases {
		fmt.Fprintf(&text, "%s\t%s\t%.1fs\t%s\n", result.Name, result.Status, result.Duration, result.Detail)
	}
	return os.WriteFile(filepath.Join(s.dir, "summary.txt"), []byte(text.String()), 0o600)
}

func runIdentity(ctx context.Context, s *suite) error {
	models, err := s.client.models(ctx)
	if err != nil {
		return err
	}
	advertised := 0
	for _, id := range models {
		if id == s.options.model {
			advertised++
		}
	}
	if advertised != 1 {
		return fmt.Errorf("gateway advertises the requested model %d times; it lists %s", advertised, strings.Join(models, ", "))
	}
	// The gateway lists every verified preset it owns, so "no unexpected
	// engine" is proven from the status application map rather than from the
	// model list length.
	status, err := s.client.status(ctx)
	if err != nil {
		return err
	}
	engine := ""
	others := map[string]string{}
	for _, model := range status.Models {
		if model.ID == s.options.model {
			engine = model.Application
			continue
		}
		others[model.Application] = model.ID
	}
	if engine == "" {
		return fmt.Errorf("gateway status does not report model %s; it reports %d models", s.options.model, len(status.Models))
	}
	if engine != "llama-cpp" {
		return fmt.Errorf("gateway reports %s from engine %s; this screen expects llama.cpp", s.options.model, engine)
	}
	for application, id := range others {
		if application != engine {
			return fmt.Errorf("gateway also reports %s from engine %s", id, application)
		}
	}
	return nil
}

func runRetrieval(ctx context.Context, s *suite) error {
	prompt, want := retrievalFixture()
	reply, err := s.chat(ctx, "retrieval-4k", map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens":       200,
		"temperature":      0,
		"reasoning_effort": "none",
	})
	if err != nil {
		return err
	}
	if reply.Finish != "stop" {
		return fmt.Errorf("finish_reason %q, want stop", reply.Finish)
	}
	if got := strings.TrimSpace(reply.Content); got != want {
		return fmt.Errorf("retrieval mismatch: got %q want %q", clip(got, 120), want)
	}
	return nil
}

func runLiteral(ctx context.Context, s *suite) error {
	reply, err := s.chat(ctx, "literal-xml", map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": literalPrompt()}},
		"max_tokens":       400,
		"temperature":      0,
		"reasoning_effort": s.options.effort,
	})
	if err != nil {
		return err
	}
	if len(reply.ToolCalls) != 0 {
		return fmt.Errorf("literal case returned %d tool calls, want none", len(reply.ToolCalls))
	}
	if reply.Finish != "stop" {
		return fmt.Errorf("finish_reason %q, want stop", reply.Finish)
	}
	if got := strings.TrimSpace(reply.Content); got != literalWant() {
		return fmt.Errorf("literal mismatch: got %q want %q", clip(got, 160), literalWant())
	}
	return nil
}

func runToolOnce(ctx context.Context, s *suite) error {
	developer := map[string]string{"role": "developer", "content": "Use read to inspect the requested file, then reply with exactly " + toolValue + "."}
	user := map[string]string{"role": "user", "content": "Inspect /etc/hostname with read."}
	first, err := s.chat(ctx, "tool-once", map[string]any{
		"model":            s.options.model,
		"messages":         []any{developer, user},
		"tools":            []any{toolDefinition()},
		"tool_choice":      "required",
		"max_tokens":       400,
		"temperature":      0,
		"reasoning_effort": s.options.effort,
	})
	if err != nil {
		return err
	}
	if first.Finish != "tool_calls" {
		return fmt.Errorf("first turn finish_reason %q, want tool_calls", first.Finish)
	}
	if len(first.ToolCalls) != 1 {
		return fmt.Errorf("first turn returned %d tool calls, want exactly 1", len(first.ToolCalls))
	}
	call := first.ToolCalls[0]
	if call.Name != toolFunction || call.ID == "" {
		return fmt.Errorf("first turn called %q with id %q, want one %s call carrying an id", call.Name, call.ID, toolFunction)
	}
	var arguments map[string]any
	if err := json.Unmarshal([]byte(call.Arguments), &arguments); err != nil {
		return fmt.Errorf("tool arguments are not a JSON object: %w", err)
	}
	if path, ok := arguments["path"].(string); !ok || strings.TrimSpace(path) == "" {
		return fmt.Errorf("tool arguments carry no path string")
	}
	second, err := s.chat(ctx, "tool-once", map[string]any{
		"model":            s.options.model,
		"messages":         []any{developer, user, first.Message, map[string]string{"role": "tool", "tool_call_id": call.ID, "content": toolResult}},
		"tools":            []any{toolDefinition()},
		"tool_choice":      "none",
		"max_tokens":       400,
		"temperature":      0,
		"reasoning_effort": s.options.effort,
	})
	if err != nil {
		return err
	}
	if len(second.ToolCalls) != 0 {
		return fmt.Errorf("second turn returned %d tool calls, want none", len(second.ToolCalls))
	}
	if second.Finish != "stop" {
		return fmt.Errorf("second turn finish_reason %q, want stop", second.Finish)
	}
	if got := strings.TrimSpace(second.Content); got != toolValue {
		return fmt.Errorf("second turn content %q, want exactly %q", clip(got, 160), toolValue)
	}
	return nil
}

func runStream(ctx context.Context, s *suite) error {
	body := map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": "Reply with exactly this text and nothing else: " + streamValue}},
		"max_tokens":       200,
		"temperature":      0,
		"reasoning_effort": "none",
		"stream":           true,
	}
	reply, err := s.client.stream(ctx, body)
	err = errors.Join(err, s.record("stream", chatPath, body, string(reply.Raw), reply.RequestID, reply.Headers))
	if err != nil {
		return err
	}
	if err := s.validateEvidence(ctx, "stream", body, reply.Headers, reply.Finish, true); err != nil {
		return err
	}
	if len(reply.Problems) > 0 {
		return fmt.Errorf("stream protocol problems: %s", strings.Join(reply.Problems, "; "))
	}
	if !reply.Done {
		return fmt.Errorf("stream ended without [DONE]")
	}
	if reply.Finish != "stop" {
		return fmt.Errorf("stream finish_reason %q, want stop", reply.Finish)
	}
	if got := strings.TrimSpace(reply.Content); got != streamValue {
		return fmt.Errorf("stream content %q, want exactly %q", clip(got, 160), streamValue)
	}
	return nil
}

func runCoding(ctx context.Context, s *suite) error {
	reply, err := s.chat(ctx, "coding-short", map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": codingPrompt()}},
		"max_tokens":       2048,
		"temperature":      0,
		"reasoning_effort": s.options.effort,
	})
	if err != nil {
		return err
	}
	if reply.Finish != "stop" {
		return fmt.Errorf("coding finish_reason %q, want stop", reply.Finish)
	}
	if len(reply.ToolCalls) != 0 {
		return fmt.Errorf("coding returned unexpected tool calls")
	}
	code, err := extractSolution(reply.Content)
	if err != nil {
		return err
	}
	result, err := s.grade(ctx, gradeOptions{Podman: s.options.podman, Image: s.options.graderImage, Dir: s.dir}, code)
	if err != nil {
		return err
	}
	if !result.Passed {
		return errors.New(result.Detail)
	}
	return nil
}
