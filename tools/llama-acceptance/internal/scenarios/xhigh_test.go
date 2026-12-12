package scenarios

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

func xhighAnswer(name string, r map[string]any) contract.Response {
	want := "ALDER_937261"
	if name == "effort-xhigh" {
		want = "EFFORT_271828"
	}
	if name == "xhigh-generation" {
		var values []string
		for i := 1; i <= 64; i++ {
			values = append(values, fmt.Sprint(i))
		}
		want = strings.Join(values, " ")
	}
	response := fakeResponse(want, 400, 0)
	if strings.HasSuffix(name, "-call") {
		response.Finish = "tool_calls"
		response.Message = map[string]any{"role": "assistant", "reasoning_content": "preserve-this"}
		response.Tools = []contract.ToolCall{{ID: "tool-1", Name: "lookup_record", Arguments: map[string]any{"query": map[string]any{"key": "ALDER"}}}}
	}
	return response
}

func TestXHighRunsIndependentlyAndRequiresItsOwnDraftExecution(t *testing.T) {
	for _, route := range []string{"off", "dflash2", "dflash2-copy", "mtp"} {
		t.Run(route, func(t *testing.T) {
			var names []string
			call := func(_ context.Context, name string, r map[string]any) (contract.Response, error) {
				if r["reasoning_effort"] != "xhigh" {
					t.Fatalf("xhigh sent another effort: %v", r)
				}
				names = append(names, name)
				response := xhighAnswer(name, r)
				if route != "off" {
					response.Report.Record.BackendTimings.DraftVerificationSteps = ptr(int64(2))
					response.Report.Record.BackendTimings.DraftTokens = ptr(int64(8))
					response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(4))
				}
				return response, nil
			}
			results := XHigh(context.Background(), contract.Options{Model: "test", Route: route}, call)
			if len(results) != 4 || len(names) != 6 || contract.Worst(results) != contract.Pass {
				t.Fatalf("results=%+v calls=%v", results, names)
			}
			if results[3].Measurements["generated_tokens"] != 64 {
				t.Fatalf("missing per-report generated work: %+v", results[3])
			}
			if route != "off" && results[3].Measurements["draft_verification_steps"] != 2 {
				t.Fatalf("missing per-report verification work: %+v", results[3])
			}
			if results[3].Name != "xhigh-generation" {
				t.Fatal("substantial generation missing")
			}
		})
	}
}

func TestXHighStopsEarlyAndRejectsBadSubstantialGeneration(t *testing.T) {
	for _, bad := range []string{"marker", "sequence", "length", "zero counters", "absent counters", "excess accepted"} {
		t.Run(bad, func(t *testing.T) {
			calls := 0
			call := func(_ context.Context, name string, r map[string]any) (contract.Response, error) {
				calls++
				response := xhighAnswer(name, r)
				response.Report.Record.BackendTimings.DraftVerificationSteps = ptr(int64(2))
				response.Report.Record.BackendTimings.DraftTokens = ptr(int64(8))
				response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(4))
				if bad == "marker" && name == "effort-xhigh" {
					response.Text = "wrong"
				}
				if name == "xhigh-generation" {
					switch bad {
					case "sequence":
						response.Text = "1 2 3"
					case "length":
						response.Finish = "length"
					case "zero counters":
						response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(0))
					case "absent counters":
						response.Report.Record.BackendTimings.DraftTokens = nil
					case "excess accepted":
						response.Report.Record.BackendTimings.DraftAcceptedTokens = ptr(int64(9))
					}
				}
				return response, nil
			}
			results := XHigh(context.Background(), contract.Options{Route: "dflash2"}, call)
			if contract.Worst(results) != contract.Fail {
				t.Fatalf("bad=%s results=%+v", bad, results)
			}
			if bad == "marker" && calls != 1 {
				t.Fatalf("continued after marker failure: %d calls", calls)
			}
		})
	}
}

func TestDFlashShortRetainsEarlyNonThinkingFailure(t *testing.T) {
	calls := 0
	results := Short(context.Background(), contract.Options{Route: "dflash2"}, func(_ context.Context, name string, r map[string]any) (contract.Response, error) {
		calls++
		if name != "off-replay-seed-42" {
			t.Fatalf("continued after replay failure: %s", name)
		}
		return fakeResponse("wrong", 400, 0), nil
	})
	if calls != 1 || contract.Worst(results) != contract.Fail {
		t.Fatalf("lost first failure: %+v", results)
	}
}
