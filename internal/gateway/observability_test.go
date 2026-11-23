package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func findControl(t *testing.T, controls []ObservedControl, name string) ObservedControl {
	t.Helper()
	for _, control := range controls {
		if control.Name == name {
			return control
		}
	}
	t.Fatalf("control %q was not observed: %#v", name, controls)
	return ObservedControl{}
}

func TestFirstOutputObservesGeneratedStreamingDeltaOnly(t *testing.T) {
	for _, delta := range []string{`{"content":"answer"}`, `{"reasoning_content":"thought"}`, `{"reasoning":"thought"}`, `{"tool_calls":[{"function":{"name":"read"}}]}`, `{"tool_calls":[{"function":{"arguments":"{"}}]}`} {
		t.Run(delta, func(t *testing.T) {
			observer := newResponseObserver("text/event-stream")
			instant := time.Unix(100, 0)
			observer.now = func() time.Time { return instant }
			observer.Observe([]byte(": keepalive\n\ndata: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":10}}\n\n"))
			if !observer.firstOutputAt.IsZero() {
				t.Fatal("metadata counted as output")
			}
			payload := "data: {\"choices\":[{\"delta\":" + delta + "}]}\n\n"
			for _, character := range []byte(payload) {
				observer.Observe([]byte{character})
			}
			instant = instant.Add(10 * time.Second)
			observer.Observe([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"later\"}}]}\n\ndata: [DONE]\n\n"))
			if got := observer.Finish().FirstOutputAt; !got.Equal(time.Unix(100, 0)) {
				t.Fatalf("first=%v", got)
			}
		})
	}
	for _, payload := range []string{`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-id","type":"function"}]}}]}`, `{"choices":[{"delta":{"content":null}}]}`, `{"choices":[],"usage":{"completion_tokens":10}}`, `{"error":"failed"}`, `not json`} {
		observer := newResponseObserver("text/event-stream")
		observer.Observe([]byte("data: " + payload + "\n\n"))
		if !observer.Finish().FirstOutputAt.IsZero() {
			t.Fatalf("counted %s as output", payload)
		}
	}
	observer := newResponseObserver("application/json")
	observer.Observe([]byte(`{"choices":[{"delta":{"content":"not a stream"}}]}`))
	if !observer.Finish().FirstOutputAt.IsZero() {
		t.Fatal("invented non-streaming first output")
	}
}

func TestNativeUsageFallbackWaitsForFinalStreamMetadata(t *testing.T) {
	for _, events := range [][]string{
		{`{"timings":{"prompt_n":20,"cache_n":50,"predicted_n":2}}`, `{"usage":{"prompt_tokens_details":{"cached_tokens":80}}}`, `{"timings":{"predicted_n":7}}`},
		{`{"timings":{"prompt_n":20,"cache_n":50,"predicted_n":2}}`, `{"timings":{"predicted_n":7}}`, `{"usage":{"prompt_tokens_details":{"cached_tokens":80}}}`},
	} {
		observer := newResponseObserver("text/event-stream")
		for _, event := range events {
			observer.Observe([]byte("data: " + event + "\n\n"))
		}
		assertTokens(t, observer.Finish().Tokens, 100, 7, 80)
	}
	observer := newResponseObserver("text/event-stream")
	observer.Observe([]byte("data: {\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":10}}\n\n"))
	observer.Observe([]byte("data: {\"timings\":{\"prompt_n\":20,\"cache_n\":80,\"predicted_n\":7}}\n\n"))
	assertTokens(t, observer.Finish().Tokens, 100, 10, 80)
	observer = newResponseObserver("text/event-stream")
	observer.Observe([]byte("data: {\"timings\":{\"prompt_n\":9223372036854775807}}\n\n"))
	observer.Observe([]byte("data: {\"timings\":{\"cache_n\":1}}\n\n"))
	if observer.Finish().Tokens.Input != nil {
		t.Fatal("overflowed native input count")
	}
}

func TestCacheFallbackAndPairedAggregates(t *testing.T) {
	observer := newResponseObserver("application/json")
	observer.Observe([]byte(`{"timings":{"prompt_n":20,"cache_n":80}}`))
	got := observer.Finish().Tokens
	if got.Input == nil || *got.Input != 100 || got.Cached == nil || *got.Cached != 80 {
		t.Fatalf("tokens=%+v", got)
	}
	observer = newResponseObserver("application/json")
	observer.Observe([]byte(`{"usage":{"prompt_tokens":200,"prompt_tokens_details":{"cached_tokens":50}},"timings":{"prompt_n":20,"cache_n":80}}`))
	got = observer.Finish().Tokens
	if got.Input == nil || *got.Input != 200 || got.Cached == nil || *got.Cached != 50 {
		t.Fatalf("usage precedence=%+v", got)
	}
	var ledger requestLedger
	first, input, cached := int64(50), int64(100), int64(80)
	ledger.Add(RequestRecord{Timing: RequestTiming{FirstOutputMilliseconds: &first}, Tokens: TokenUsage{Input: &input, Cached: &cached}})
	ledger.Add(RequestRecord{Tokens: TokenUsage{Input: &input}})
	ledger.Add(RequestRecord{Tokens: TokenUsage{Input: &cached, Cached: &input}})
	_, summary := ledger.Snapshot(0)
	if metric := summary.Overall.Timing.FirstOutput; metric.Total != 50 || metric.Observations != 1 {
		t.Fatalf("TTFT=%+v", metric)
	}
	if cache := summary.Overall.CacheReuse; cache.InputTokens != 100 || cache.CachedTokens != 80 || cache.Observations != 1 || cache.Ratio == nil || *cache.Ratio != .8 {
		t.Fatalf("cache=%+v", cache)
	}
}

func TestRequestSessionIDAcceptsOnlyExplicitUUIDCorrelation(t *testing.T) {
	const session = "00000000-0000-4000-8000-00000000000a"
	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	request.Header.Set("X-Session-Affinity", strings.ToUpper(session))
	if got := requestSessionID(request); got != session {
		t.Fatalf("session=%q", got)
	}
	request.Header.Set(SessionIDHeader, "prompt-shaped session value")
	if got := requestSessionID(request); got != session {
		t.Fatalf("invalid preferred header obscured valid affinity header: %q", got)
	}
	request.Header.Del("X-Session-Affinity")
	if got := requestSessionID(request); got != "" {
		t.Fatalf("accepted invalid session id %q", got)
	}
}

func TestInspectRequestRecognizesReasoningAndSamplerSources(t *testing.T) {
	observation, err := inspectRequest([]byte(`{
  "model":"qwen",
  "stream":true,
  "reasoning_effort":"xhigh",
  "temperature":0.7,
  "top_p":null,
  "top_k":20,
  "messages":[{"role":"user","content":"do not retain me"}]
}`))
	if err != nil {
		t.Fatal(err)
	}
	if observation.Model != "qwen" || !observation.Stream {
		t.Fatalf("observation=%#v", observation)
	}
	effort := findControl(t, observation.Controls.Reasoning, "reasoning_effort")
	if effort.Source != ControlClient || effort.Value != "xhigh" {
		t.Fatalf("effort=%#v", effort)
	}
	temperature := findControl(t, observation.Controls.Sampling, "temperature")
	if temperature.Source != ControlClient || temperature.Value != "0.7" {
		t.Fatalf("temperature=%#v", temperature)
	}
	topP := findControl(t, observation.Controls.Sampling, "top_p")
	if topP.Source != ControlDefault || !topP.Provided {
		t.Fatalf("top_p=%#v", topP)
	}
	minP := findControl(t, observation.Controls.Sampling, "min_p")
	if minP.Source != ControlDefault || minP.Provided {
		t.Fatalf("min_p=%#v", minP)
	}
	if encoded := fmt.Sprintf("%#v", observation); strings.Contains(encoded, "do not retain me") {
		t.Fatalf("request observation retained message content: %s", encoded)
	}
}

func TestInspectRequestRecognizesNestedHarnessControlsWithoutEnforcement(t *testing.T) {
	for _, test := range []struct {
		name, body, field, value string
	}{
		{"maki toggle", `{"model":"qwen","chat_template_kwargs":{"enable_thinking":false}}`, "chat_template_kwargs.enable_thinking", "false"},
		{"native strength", `{"model":"fixture","chat_template_kwargs":{"reasoning_strength":"high","preserve_thinking":true}}`, "chat_template_kwargs.reasoning_strength", "high"},
		{"nested effort", `{"model":"qwen","chat_template_kwargs":{"reasoning_effort":"medium"}}`, "chat_template_kwargs.reasoning_effort", "medium"},
	} {
		t.Run(test.name, func(t *testing.T) {
			observation, err := inspectRequest([]byte(test.body))
			if err != nil {
				t.Fatal(err)
			}
			control := findControl(t, observation.Controls.Reasoning, test.field)
			if control.Source != ControlClient || control.Value != test.value {
				t.Fatalf("control=%#v", control)
			}
		})
	}
}

func TestInspectRequestTreatsMalformedAndConflictingControlsAsDiagnostics(t *testing.T) {
	body := []byte(`{
  "model":"qwen",
  "reasoning_effort":"secret reasoning-shaped prompt",
  "temperature":{"secret":"not retained"},
  "chat_template_kwargs":{"enable_thinking":false}
}`)
	observation, err := inspectRequest(body)
	if err != nil {
		t.Fatalf("diagnostic-only controls rejected the request: %v", err)
	}
	if temperature := findControl(t, observation.Controls.Sampling, "temperature"); temperature.Source != ControlInvalid || temperature.Value != "" {
		t.Fatalf("temperature=%#v", temperature)
	}
	if effort := findControl(t, observation.Controls.Reasoning, "reasoning_effort"); effort.Source != ControlInvalid || effort.Value != "" {
		t.Fatalf("effort=%#v", effort)
	}
	if encoded := fmt.Sprintf("%#v", observation); strings.Contains(encoded, "not retained") || strings.Contains(encoded, "secret reasoning-shaped prompt") {
		t.Fatalf("request observation retained malformed control content: %s", encoded)
	}

	conflicting, err := inspectRequest([]byte(`{"model":"qwen","reasoning_effort":"medium","chat_template_kwargs":{"enable_thinking":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(conflicting.Controls.Diagnostics, ","); !strings.Contains(got, "conflicting reasoning") {
		t.Fatalf("diagnostics=%q", got)
	}
}

func TestRequestLedgerIsBoundedNewestFirstAndConcurrent(t *testing.T) {
	var ordered requestLedger
	for index := 0; index < RecentRequestLimit+6; index++ {
		ordered.Add(RequestRecord{ID: fmt.Sprint(index)})
	}
	orderedRecent := ordered.Recent(3)
	if len(orderedRecent) != 3 || orderedRecent[0].ID != "69" || orderedRecent[1].ID != "68" || orderedRecent[2].ID != "67" {
		t.Fatalf("newest ordering=%#v", orderedRecent)
	}

	var ledger requestLedger
	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			for index := 0; index < 32; index++ {
				ledger.Add(RequestRecord{ID: fmt.Sprintf("%d-%d", worker, index)})
			}
		}(worker)
	}
	workers.Wait()
	recent := ledger.Recent(RecentRequestLimit)
	if len(recent) != RecentRequestLimit {
		t.Fatalf("recent count=%d", len(recent))
	}
	if recent[0].ID == recent[len(recent)-1].ID {
		t.Fatalf("ledger ordering did not preserve distinct entries: %#v", recent)
	}
	if got := ledger.Recent(3); len(got) != 3 {
		t.Fatalf("limited recent count=%d", len(got))
	}
}

func TestRequestLedgerAggregatesLifetimeModelsAndBoundedRecentSessions(t *testing.T) {
	var ledger requestLedger
	input, output, reasoning := int64(10), int64(4), int64(3)
	for index := 0; index < RecentSessionLimit+2; index++ {
		ledger.Add(RequestRecord{
			ID: fmt.Sprint(index), SessionID: fmt.Sprintf("00000000-0000-4000-8000-%012x", index),
			Model: "qwen", Application: "llama-cpp", Outcome: OutcomeSucceeded,
			StartedAt: fmt.Sprintf("start-%d", index), FinishedAt: fmt.Sprintf("finish-%d", index),
			Tokens: TokenUsage{Input: &input, Output: &output, Reasoning: &reasoning},
			Timing: RequestTiming{GatewayWaitMilliseconds: 1, UpstreamMilliseconds: 20, TotalMilliseconds: 22},
		})
	}
	recent, summary := ledger.Snapshot(RecentRequestLimit)
	if len(recent) != RecentRequestLimit || summary.Overall.Requests != RecentSessionLimit+2 || summary.Overall.Outcomes.Succeeded != RecentSessionLimit+2 {
		t.Fatalf("recent=%d summary=%#v", len(recent), summary.Overall)
	}
	if len(summary.Models) != 1 || summary.Models[0].Model != "qwen" || summary.Models[0].Usage.Tokens.Output.Total != uint64(4*(RecentSessionLimit+2)) {
		t.Fatalf("models=%#v", summary.Models)
	}
	if len(summary.Sessions) != RecentSessionLimit || summary.Sessions[0].ID != fmt.Sprintf("00000000-0000-4000-8000-%012x", RecentSessionLimit+1) {
		t.Fatalf("sessions=%d first=%#v", len(summary.Sessions), summary.Sessions[0])
	}
	if summary.Overall.Tokens.Cached.Observations != 0 || summary.Overall.Tokens.Reasoning.Observations != RecentSessionLimit+2 {
		t.Fatalf("tokens=%#v", summary.Overall.Tokens)
	}
}

func TestRequestLedgerSessionReuseAfterEvictionStartsFresh(t *testing.T) {
	var ledger requestLedger
	const session = "00000000-0000-4000-8000-000000000000"
	input, output := int64(10), int64(4)
	add := func(id, started string, input, output int64) {
		ledger.Add(RequestRecord{
			SessionID: id, Model: "qwen", Application: "llama-cpp", Outcome: OutcomeSucceeded,
			StartedAt: started, FinishedAt: started,
			Tokens: TokenUsage{Input: &input, Output: &output},
		})
	}
	for range 2 {
		add(session, "2026-01-01T00:00:00Z", input, output)
	}
	_, retained := ledger.Snapshot(1)
	if len(retained.Sessions) != 1 || retained.Sessions[0].Usage.Requests != 2 {
		t.Fatalf("retained session did not accumulate requests: %#v", retained.Sessions)
	}
	for index := 1; index <= RecentSessionLimit; index++ {
		add(fmt.Sprintf("00000000-0000-4000-8000-%012x", index), "2026-01-01T00:01:00Z", input, output)
	}
	const restarted = "2026-01-01T00:10:00Z"
	add(session, restarted, 7, 2)
	_, summary := ledger.Snapshot(1)
	if len(summary.Sessions) != 1 {
		t.Fatalf("reused session missing: %#v", summary.Sessions)
	}
	got := summary.Sessions[0]
	if got.ID != session || got.FirstRequestAt != restarted || got.LastRequestAt != restarted ||
		got.Usage.Requests != 1 || got.Usage.Tokens.Input.Total != 7 || got.Usage.Tokens.Output.Total != 2 {
		t.Fatalf("evicted session retained earlier usage: %#v", got)
	}
	// Only the bounded session entry resets. Process-wide and per-model totals
	// still include traffic from before its eviction.
	wantRequests := uint64(RecentSessionLimit + 3)
	wantInput := uint64((RecentSessionLimit+2)*10 + 7)
	if summary.Overall.Requests != wantRequests || summary.Overall.Tokens.Input.Total != wantInput ||
		len(summary.Models) != 1 || summary.Models[0].Usage.Requests != wantRequests ||
		summary.Models[0].Usage.Tokens.Input.Total != wantInput {
		t.Fatalf("lifetime totals lost evicted usage: %#v", summary)
	}
	_, withoutRequests := ledger.Snapshot(0)
	if len(withoutRequests.Sessions) != 0 || withoutRequests.Overall.Requests != wantRequests {
		t.Fatalf("session-free snapshot changed accounting: %#v", withoutRequests)
	}
}

func TestResponseObserverReadsJSONAndFragmentedSSEUsage(t *testing.T) {
	jsonObserver := newResponseObserver("application/json")
	jsonObserver.Observe([]byte(`{"usage":{"prompt_tokens":12,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":5},"completion_tokens_details":{"reasoning_tokens":3}}}`))
	jsonObservation := jsonObserver.Finish()
	assertTokens(t, jsonObservation.Tokens, 12, 7, 5)
	if jsonObservation.Tokens.Reasoning == nil || *jsonObservation.Tokens.Reasoning != 3 {
		t.Fatalf("reasoning tokens=%#v", jsonObservation.Tokens)
	}

	sseObserver := newResponseObserver("text/event-stream; charset=utf-8")
	for _, fragment := range [][]byte{
		[]byte("data: {\"choices\":[]"),
		[]byte("}\n\n"),
		[]byte("data: {\"usage\":{\"input_tokens\":21,"),
		[]byte("\"output_tokens\":8,\"input_tokens_details\":{\"cached_tokens\":13}}}\n\n"),
		[]byte("data: [DONE]\n\n"),
	} {
		sseObserver.Observe(fragment)
	}
	assertTokens(t, sseObserver.Finish().Tokens, 21, 8, 13)
}

func TestResponseObserverFallsBackToLlamaTimingsAndBoundsInput(t *testing.T) {
	observer := newResponseObserver("application/json")
	observer.Observe([]byte(`{"timings":{"prompt_n":33,"prompt_ms":125.5,"predicted_n":9,"predicted_ms":750,"draft_n":12,"draft_n_accepted":7}}`))
	observation := observer.Finish()
	if observation.Tokens.Input == nil || *observation.Tokens.Input != 33 || observation.Tokens.Output == nil || *observation.Tokens.Output != 9 || observation.Tokens.Cached != nil {
		t.Fatalf("tokens=%#v", observation.Tokens)
	}
	if observation.Timings.PromptMilliseconds == nil || *observation.Timings.PromptMilliseconds != 125.5 ||
		observation.Timings.GeneratedMilliseconds == nil || *observation.Timings.GeneratedMilliseconds != 750 ||
		observation.Timings.DraftTokens == nil || *observation.Timings.DraftTokens != 12 ||
		observation.Timings.DraftAcceptedTokens == nil || *observation.Timings.DraftAcceptedTokens != 7 {
		t.Fatalf("timings=%#v", observation.Timings)
	}

	oversized := newResponseObserver("application/json")
	oversized.Observe(bytes.Repeat([]byte{'x'}, maxObservedJSONBytes+1))
	if result := oversized.Finish(); result.Tokens.Input != nil || result.Tokens.Output != nil || result.Tokens.Cached != nil || result.Tokens.Reasoning != nil || result.Timings.PromptTokens != nil {
		t.Fatalf("oversized response produced observations: %#v", result)
	}
}

func TestResponseObserverReadsFragmentedSSETimingsAndIgnoresMalformedFields(t *testing.T) {
	observer := newResponseObserver("text/event-stream; charset=utf-8")
	for _, fragment := range [][]byte{
		[]byte("data: {\"timings\":{\"prompt_n\":100,\"prompt_ms\":400,"),
		[]byte("\"predicted_n\":20,\"predicted_ms\":\"bad\",\"draft_n\":25,\"draft_n_accepted\":15}}\n\n"),
		[]byte("data: [DONE]\n\n"),
	} {
		observer.Observe(fragment)
	}
	result := observer.Finish()
	if result.Timings.PromptTokens == nil || *result.Timings.PromptTokens != 100 || result.Timings.PromptMilliseconds == nil || *result.Timings.PromptMilliseconds != 400 {
		t.Fatalf("prompt timings=%#v", result.Timings)
	}
	if result.Timings.GeneratedTokens == nil || *result.Timings.GeneratedTokens != 20 || result.Timings.GeneratedMilliseconds != nil {
		t.Fatalf("generation timings=%#v", result.Timings)
	}
	if result.Timings.DraftTokens == nil || *result.Timings.DraftTokens != 25 || result.Timings.DraftAcceptedTokens == nil || *result.Timings.DraftAcceptedTokens != 15 {
		t.Fatalf("draft timings=%#v", result.Timings)
	}
}

func TestResponseObserverDraftVerificationStepsAreExplicitNonnegativeIntegers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timings string
		want    *int64
	}{
		{"missing", `"predicted_n":20,"draft_n":25,"draft_n_accepted":15`, nil},
		{"wrong-native-name", `"draft_verification_steps":7`, nil},
		{"positive", `"draft_verif_steps":7`, new(int64(7))},
		{"zero", `"draft_verif_steps":0`, new(int64(0))},
		{"maximum", `"draft_verif_steps":9223372036854775807`, new(int64(9223372036854775807))},
		{"negative", `"draft_verif_steps":-1`, nil},
		{"overflow", `"draft_verif_steps":9223372036854775808`, nil},
		{"null", `"draft_verif_steps":null`, nil},
		{"string", `"draft_verif_steps":"7"`, nil},
		{"private-string", `"draft_verif_steps":"private-counter-value"`, nil},
		{"fraction", `"draft_verif_steps":1.5`, nil},
		{"decimal-integer", `"draft_verif_steps":7.0`, nil},
		{"exponent", `"draft_verif_steps":7e0`, nil},
		{"boolean", `"draft_verif_steps":true`, nil},
		{"object", `"draft_verif_steps":{}`, nil},
		{"array", `"draft_verif_steps":[]`, nil},
		{"malformed-json", `"draft_verif_steps":7,`, nil},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				contentType := "application/json"
				body := `{"timings":{` + tc.timings + `}}`
				if stream {
					contentType = "text/event-stream"
					body = "data: " + body + "\n\ndata: [DONE]\n\n"
				}
				observer := newResponseObserver(contentType)
				// Splitting every byte crosses both the counter key and value.
				for _, b := range []byte(body) {
					observer.Observe([]byte{b})
				}
				got := observer.Finish().Timings
				if (got.DraftVerificationSteps == nil) != (tc.want == nil) || (tc.want != nil && *got.DraftVerificationSteps != *tc.want) {
					t.Fatalf("steps=%v want %v", got.DraftVerificationSteps, tc.want)
				}
				encoded, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(encoded, &fields); err != nil {
					t.Fatal(err)
				}
				_, present := fields["draft_verification_steps"]
				if present != (tc.want != nil) {
					t.Fatalf("missing and zero conflated: %s", encoded)
				}
				if bytes.Contains(encoded, []byte("private-counter-value")) {
					t.Fatal("private malformed native string retained")
				}
			})
		}
	}
}

func TestResponseObserverDraftVerificationStepsRetainLastValidStreamObservation(t *testing.T) {
	observer := newResponseObserver("text/event-stream")
	for _, body := range []string{
		`{"timings":{"draft_verif_steps":7}}`,
		`{"timings":{"draft_verif_steps":-1}}`,
		`{"timings":{"draft_verif_steps":9223372036854775808}}`,
		`{"timings":{"draft_verif_steps":"private-counter-value"}}`,
		`{"timings":{"draft_verif_steps":null}}`,
		`{"timings":{"draft_n":30,"draft_n_accepted":15,"predicted_n":20}}`,
	} {
		observer.Observe([]byte("data: " + body + "\n\n"))
	}
	if got := observer.Finish().Timings.DraftVerificationSteps; got == nil || *got != 7 {
		t.Fatalf("valid observation lost: %v", got)
	}
	observer.Observe([]byte("data: {\"timings\":{\"draft_verif_steps\":0}}\n\ndata: [DONE]\n\n"))
	if got := observer.Finish().Timings.DraftVerificationSteps; got == nil || *got != 0 {
		t.Fatalf("explicit final zero lost: %v", got)
	}
}

func TestRequestLedgerDerivesWeightedBackendRatesAndLeavesMissingTimingsUnavailable(t *testing.T) {
	var ledger requestLedger
	firstTokens, secondTokens := int64(100), int64(100)
	firstMS, secondMS := 1000.0, 9000.0
	ledger.Add(RequestRecord{Model: "qwen", Application: "llama-cpp", BackendTimings: BackendTimings{GeneratedTokens: &firstTokens, GeneratedMilliseconds: &firstMS}})
	ledger.Add(RequestRecord{Model: "qwen", Application: "llama-cpp", BackendTimings: BackendTimings{GeneratedTokens: &secondTokens, GeneratedMilliseconds: &secondMS}})
	ledger.Add(RequestRecord{Model: "fixture-missing-timings", Application: "llama-cpp"})
	_, summary := ledger.Snapshot(0)
	metric := summary.Overall.BackendTimings.TokenGeneration
	if metric.TimedTokens != 198 || metric.Milliseconds != 10000 || metric.Observations != 2 || metric.TokensPerSecond == nil || *metric.TokensPerSecond != 19.8 {
		t.Fatalf("weighted metric=%#v", metric)
	}
	if len(summary.Models) != 2 || summary.Models[0].Model != "fixture-missing-timings" || summary.Models[0].Usage.BackendTimings.TokenGeneration.TokensPerSecond != nil {
		t.Fatalf("model aggregates=%#v", summary.Models)
	}
}

func assertTokens(t *testing.T, tokens TokenUsage, input, output, cached int64) {
	t.Helper()
	if tokens.Input == nil || *tokens.Input != input || tokens.Output == nil || *tokens.Output != output || tokens.Cached == nil || *tokens.Cached != cached {
		t.Fatalf("tokens=%#v", tokens)
	}
}

func TestPrefixedLineWriterEmitsWholeAtomicLines(t *testing.T) {
	var output bytes.Buffer
	shared := NewAtomicLogWriter(&output)
	backend := newPrefixedLineWriter(shared, "llama-cpp | ")
	if _, err := backend.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}
	if output.Len() != 0 {
		t.Fatalf("partial physical line was published: %q", output.String())
	}
	_, _ = backend.Write([]byte(" line\nsecond\nthird"))
	logLine(shared, "gateway | controller")
	backend.finish()
	want := "llama-cpp | partial line\nllama-cpp | second\ngateway | controller\nllama-cpp | third\n"
	if output.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", output.String(), want)
	}
}

func TestControllerLogLineCannotInjectUnprefixedPhysicalLines(t *testing.T) {
	var output bytes.Buffer
	logLine(&output, "gateway | failed: %s", "first\nsecond\rthird")
	if got, want := output.String(), "gateway | failed: first second third\n"; got != want {
		t.Fatalf("log=%q want=%q", got, want)
	}
}

func TestSharedLogWriterDoesNotSpliceConcurrentPrefixes(t *testing.T) {
	var output bytes.Buffer
	shared := NewAtomicLogWriter(&output)
	backend := newPrefixedLineWriter(shared, "test-backend | ")
	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			for index := 0; index < 50; index++ {
				if worker%2 == 0 {
					_, _ = backend.Write([]byte(fmt.Sprintf("%d-%d\n", worker, index)))
				} else {
					logLine(shared, "gateway | %d-%d", worker, index)
				}
			}
		}(worker)
	}
	workers.Wait()
	backend.finish()
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		if !strings.HasPrefix(line, "gateway | ") && !strings.HasPrefix(line, "test-backend | ") {
			t.Fatalf("interleaved log line=%q", line)
		}
	}
}

func TestGufoTimingsFeedTheBackendReport(t *testing.T) {
	observer := newResponseObserver("application/json")
	observer.Observe([]byte(`{"model":"gufo/fixture","choices":[{"finish_reason":"stop","message":{"content":"ok"}}],
"usage":{"prompt_tokens":10,"completion_tokens":3},
"timings":{"prompt_n":10,"prompt_ms":1000,"predicted_n":3,"predicted_ms":300,"draft_n":5,"draft_n_accepted":4}}`))
	got := observer.Finish()
	if got.Timings.PromptTokens == nil || *got.Timings.PromptTokens != 10 ||
		got.Timings.GeneratedTokens == nil || *got.Timings.GeneratedTokens != 3 ||
		got.Timings.DraftTokens == nil || *got.Timings.DraftTokens != 5 ||
		got.Timings.DraftAcceptedTokens == nil || *got.Timings.DraftAcceptedTokens != 4 {
		t.Fatalf("timings=%#v", got.Timings)
	}
	if got.Timings.DraftVerificationSteps != nil {
		t.Fatalf("invented draft verification steps: %#v", got.Timings.DraftVerificationSteps)
	}
	if got.Tokens.Input == nil || *got.Tokens.Input != 10 || got.Tokens.Output == nil || *got.Tokens.Output != 3 {
		t.Fatalf("usage=%#v", got.Tokens)
	}
}
