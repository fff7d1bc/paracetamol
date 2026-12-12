package scenarios

import (
	"context"
	"math"
	"strings"
	"testing"

	"paracetamol/internal/gateway"
	"paracetamol/tools/llama-acceptance/internal/contract"
)

func fakePerfTokens(_ context.Context, text string) (int, error) {
	return len(text) / 4, nil
}

func perfResponse(promptTokens, generatedTokens int64, promptMS, generatedMS float64, cached int64) contract.Response {
	return contract.Response{
		Text:   "SYNTHETIC SUMMARY",
		Finish: "length",
		Report: gateway.RequestReport{Record: &gateway.RequestRecord{
			Tokens: gateway.TokenUsage{Input: ptr(promptTokens), Cached: ptr(cached)},
			BackendTimings: gateway.BackendTimings{
				PromptTokens:          ptr(promptTokens),
				PromptMilliseconds:    ptr(promptMS),
				GeneratedTokens:       ptr(generatedTokens),
				GeneratedMilliseconds: ptr(generatedMS),
			},
		}},
	}
}

func TestPerfPromptCalibratesAndRequestsColdGreedy(t *testing.T) {
	opts := contract.Options{Model: "runtime-model", Tokenize: fakePerfTokens}
	text, count, err := perfPrompt(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if count < PerfPromptTokens-PerfPromptSlack || count > PerfPromptTokens+PerfPromptSlack {
		t.Fatalf("calibrated prompt count %d is outside the 128K envelope", count)
	}
	if !strings.HasPrefix(text, perfPromptVersion) {
		t.Fatal("calibrated prompt lost its versioned prefix")
	}
	var request map[string]any
	results := Perf(context.Background(), opts, func(_ context.Context, name string, r map[string]any) (contract.Response, error) {
		if name != "perf-128k" {
			t.Fatalf("unexpected perf case %q", name)
		}
		request = r
		return perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 1600, 0), nil
	})
	if len(results) != 1 || results[0].Status != contract.Pass {
		t.Fatalf("perf result: %+v", results)
	}
	m := results[0].Measurements
	if m["prompt_tokens"] != PerfPromptTokens || m["cache_n"] != 0 || m["generated_tokens"] != PerfDecodeTokens {
		t.Fatalf("measurements: %v", m)
	}
	if request["max_tokens"] != PerfDecodeTokens || request["temperature"] != 0 {
		t.Fatalf("request samplers: %v", request)
	}
	if request["model"] != "runtime-model" {
		t.Fatalf("request model: %v", request["model"])
	}
}

func TestPerfFloorsAndEnvelope(t *testing.T) {
	opts := contract.Options{Model: "runtime-model", Tokenize: fakePerfTokens}
	run := func(response contract.Response) contract.Result {
		results := Perf(context.Background(), opts, func(_ context.Context, _ string, _ map[string]any) (contract.Response, error) {
			return response, nil
		})
		return results[0]
	}
	if r := run(perfResponse(PerfPromptTokens, PerfDecodeTokens, 300000, 1600, 0)); r.Status != contract.Fail || !strings.Contains(r.Detail, "below the declared floor") {
		t.Fatalf("slow prompt accepted: %+v", r)
	}
	if r := run(perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 20000, 0)); r.Status != contract.Fail {
		t.Fatalf("slow generation accepted: %+v", r)
	}
	if r := run(perfResponse(100000, PerfDecodeTokens, 180000, 1600, 0)); r.Status != contract.Blocked {
		t.Fatalf("short prompt accepted: %+v", r)
	}
	if r := run(perfResponse(PerfPromptTokens, 4, 180000, 1600, 0)); r.Status != contract.Blocked {
		t.Fatalf("short decode accepted: %+v", r)
	}
	if r := run(perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 1600, 7)); r.Status != contract.Blocked {
		t.Fatalf("warm prompt accepted: %+v", r)
	}
	results := Perf(context.Background(), contract.Options{Model: "runtime-model"}, func(_ context.Context, _ string, _ map[string]any) (contract.Response, error) {
		return perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 1600, 0), nil
	})
	if results[0].Status != contract.Blocked || !strings.Contains(results[0].Detail, "tokenizer") {
		t.Fatalf("missing tokenizer accepted: %+v", results[0])
	}
}

func TestPerfSmokeUsesShortDecode(t *testing.T) {
	var budget any
	results := PerfSmoke(context.Background(), contract.Options{Model: "runtime-model", Tokenize: fakePerfTokens}, func(_ context.Context, name string, r map[string]any) (contract.Response, error) {
		if name != "perf-smoke-128k" {
			t.Fatalf("unexpected smoke case %q", name)
		}
		budget = r["max_tokens"]
		return perfResponse(PerfPromptTokens, PerfSmokeDecodeTokens, 180000, 200, 0), nil
	})
	if len(results) != 1 || results[0].Status != contract.Pass || budget != PerfSmokeDecodeTokens {
		t.Fatalf("smoke: results=%+v budget=%v", results, budget)
	}
}

func TestPerfRejectsIncompleteWorkAndUnprovenRoute(t *testing.T) {
	for _, bad := range []string{"early stop", "missing cache", "wrong input", "missing drafts", "zero acceptance", "partial drafts", "impossible drafts", "empty text", "tool", "natural short", "nonfinite duration"} {
		t.Run(bad, func(t *testing.T) {
			response := perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 1600, 0)
			response.Report.Record.BackendTimings.DraftVerificationSteps = ptr(int64(16))
			response.Report.Record.BackendTimings.DraftTokens = ptr(int64(48))
			response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(24))
			switch bad {
			case "early stop":
				response.Report.Record.BackendTimings.GeneratedTokens = ptr(int64(8))
			case "missing cache":
				response.Report.Record.Tokens.Cached = nil
			case "wrong input":
				response.Report.Record.Tokens.Input = ptr(int64(PerfPromptTokens + 1))
			case "missing drafts":
				response.Report.Record.BackendTimings.DraftTokens = nil
				response.Report.Record.BackendTimings.DraftAcceptedTokens = nil
			case "zero acceptance":
				response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(0))
			case "partial drafts":
				response.Report.Record.BackendTimings.DraftAcceptedTokens = nil
			case "impossible drafts":
				response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(49))
			case "empty text":
				response.Text = ""
			case "tool":
				response.Tools = []contract.ToolCall{{Name: "unexpected"}}
			case "natural short":
				response.Finish = "stop"
			case "nonfinite duration":
				response.Report.Record.BackendTimings.GeneratedMilliseconds = ptr(math.NaN())
			}
			result := Perf(context.Background(), contract.Options{Route: "dflash2", Tokenize: fakePerfTokens}, func(context.Context, string, map[string]any) (contract.Response, error) { return response, nil })[0]
			if result.Status == contract.Pass {
				t.Fatalf("%s passed: %+v", bad, result)
			}
		})
	}
}

func TestPerfRecordsPerReportDraftAndColdEvidence(t *testing.T) {
	response := perfResponse(PerfPromptTokens, PerfDecodeTokens, 180000, 1600, 0)
	response.Report.Record.BackendTimings.DraftVerificationSteps = ptr(int64(16))
	response.Report.Record.BackendTimings.DraftTokens = ptr(int64(48))
	response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(24))
	result := Perf(context.Background(), contract.Options{Route: "dflash2", Tokenize: fakePerfTokens}, func(context.Context, string, map[string]any) (contract.Response, error) { return response, nil })[0]
	if result.Status != contract.Pass || result.Measurements["drafted_tokens"] != 48 || result.Measurements["accepted_draft_tokens"] != 24 || result.Measurements["input_tokens"] != PerfPromptTokens || result.Measurements["draft_verification_steps"] != 16 || result.Measurements["generated_tokens"] != 64 {
		t.Fatalf("missing execution evidence: %+v", result)
	}
}

func TestPerfSmokeTinyReplyDoesNotInventDraftExecution(t *testing.T) {
	response := perfResponse(PerfPromptTokens, PerfSmokeDecodeTokens, 180000, 200, 0)
	result := PerfSmoke(context.Background(), contract.Options{Route: "dflash2", Tokenize: fakePerfTokens}, func(context.Context, string, map[string]any) (contract.Response, error) { return response, nil })[0]
	if result.Status != contract.Pass || result.Measurements["draft_counters_observed"] != 0 {
		t.Fatalf("tiny smoke counters: %+v", result)
	}
	if _, ok := result.Measurements["drafted_tokens"]; ok {
		t.Fatal("smoke invented absent draft count")
	}
}
