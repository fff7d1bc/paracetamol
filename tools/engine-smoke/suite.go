package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	routeMTP     = "mtp"
	routeDFlash2 = "dflash2"
	routeOff     = "off"

	resultSchema = "paracetamol.engine-smoke.v1"
)

type options struct {
	gateway           string
	model             string
	route             string
	out               string
	graderImage       string
	apiKeyFile        string
	apiKey            string
	podman            string
	timeout           time.Duration
	warmup            time.Duration
	allowUnobservable bool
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
	budgetCtx, cancel := context.WithTimeout(ctx, s.options.timeout)
	defer cancel()
	summary := suiteReport{
		Schema: resultSchema, Tool: toolVersion, Gateway: s.options.gateway,
		Model: s.options.model, Route: s.options.route, StartedAt: started.UTC().Format(time.RFC3339),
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
	if summary.Status == "" && len(s.requests) > 0 {
		summary.Speculation = s.checkSpeculation(budgetCtx)
		switch summary.Speculation.Status {
		case "verified":
		case "unobservable":
			if !s.options.allowUnobservable {
				summary.Status = "fail"
			}
		default:
			summary.Status = "fail"
		}
	}
	if summary.Status == "" {
		summary.Status = "pass"
	}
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
	_, err := s.chat(ctx, "warmup", map[string]any{
		"model":            s.options.model,
		"messages":         []map[string]string{{"role": "user", "content": "Reply with exactly: OK"}},
		"max_tokens":       8,
		"temperature":      0,
		"reasoning_effort": "none",
	})
	outcome := caseResult{Name: "warmup", Status: "pass", Duration: time.Since(began).Seconds()}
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

func (s *suite) record(caseName, path string, request any, response any, requestID string) {
	if requestID != "" {
		s.requests = append(s.requests, requestID)
	}
	if s.raw == nil {
		return
	}
	entry := map[string]any{"case": caseName, "path": path, "request_id": requestID, "request": request, "response": response}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return
	}
	_, _ = s.raw.Write(append(encoded, '\n'))
}

func (s *suite) chat(ctx context.Context, caseName string, body map[string]any) (chatReply, error) {
	reply, err := s.client.chat(ctx, body)
	if reply.RequestID != "" {
		s.record(caseName, chatPath, body, json.RawMessage(reply.Raw), reply.RequestID)
	}
	return reply, err
}

func (s *suite) checkSpeculation(ctx context.Context) speculationResult {
	outcome := speculationResult{Status: "unobservable", Requests: len(s.requests)}
	applications := map[string]bool{}
	observable := false
	for _, id := range s.requests {
		fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		report, err := s.client.report(fetchCtx, id)
		cancel()
		if err != nil {
			return speculationResult{Status: "mismatch", Detail: "cannot read request reports: " + err.Error(), Requests: len(s.requests)}
		}
		if report.Record == nil {
			continue
		}
		applications[report.Record.Application] = true
		timings := report.Record.BackendTimings
		if timings.DraftTokens == nil && timings.DraftAcceptedTokens == nil {
			continue
		}
		observable = true
		if timings.DraftTokens != nil {
			outcome.Drafted += *timings.DraftTokens
		}
		if timings.DraftAcceptedTokens != nil {
			outcome.Accepted += *timings.DraftAcceptedTokens
		}
	}
	switch s.options.route {
	case routeOff:
		if !observable {
			outcome.Status = "verified"
			outcome.Detail = "gateway exposes no draft counters, as expected for the off route"
			return outcome
		}
		if outcome.Drafted == 0 && outcome.Accepted == 0 {
			outcome.Status = "verified"
			outcome.Detail = "no drafted tokens were proposed or accepted"
			return outcome
		}
		outcome.Status = "mismatch"
		outcome.Detail = fmt.Sprintf("route off still drafted %d tokens (%d accepted)", outcome.Drafted, outcome.Accepted)
		return outcome
	case routeMTP, routeDFlash2:
		if !observable {
			outcome.Status = "unobservable"
			outcome.Detail = fmt.Sprintf("gateway application %s exposes no llama.cpp draft counters; confirm the managed %s declaration or pass --allow-unobservable-speculation",
				strings.Join(sortedKeys(applications), ","), s.options.route)
			return outcome
		}
		if outcome.Drafted == 0 || outcome.Accepted == 0 {
			outcome.Status = "mismatch"
			outcome.Detail = fmt.Sprintf("route %s drafted %d tokens and accepted %d across %d reports",
				s.options.route, outcome.Drafted, outcome.Accepted, outcome.Requests)
			return outcome
		}
		outcome.Status = "verified"
		outcome.Detail = fmt.Sprintf("%d drafted and %d accepted tokens across %d reports",
			outcome.Drafted, outcome.Accepted, outcome.Requests)
		return outcome
	}
	outcome.Status = "mismatch"
	outcome.Detail = "unknown route"
	return outcome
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
	for application, id := range others {
		if application != engine {
			return fmt.Errorf("gateway also schedules %s from engine %s while %s belongs to %s", id, application, s.options.model, engine)
		}
	}
	if s.options.route == routeDFlash2 && engine != "llama-cpp" {
		return fmt.Errorf("route %s requires the llama.cpp engine, but %s belongs to %s", s.options.route, s.options.model, engine)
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
		"reasoning_effort": "medium",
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
		"reasoning_effort": "medium",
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
		"reasoning_effort": "medium",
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
	s.record("stream", chatPath, body, json.RawMessage(reply.Raw), reply.RequestID)
	if err != nil {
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
		"reasoning_effort": "medium",
	})
	if err != nil {
		return err
	}
	if reply.Finish == "length" {
		return fmt.Errorf("coding completion hit the 2048-token output limit")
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

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
