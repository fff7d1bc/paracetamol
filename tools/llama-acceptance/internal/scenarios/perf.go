package scenarios

import (
	"context"
	"fmt"
	"math"
	"strings"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

// The 128K performance probe is a regression measurement, not a task
// benchmark. It uses one deterministic synthetic document, a cold prompt, a
// greedy decode and the ordinary managed gateway so the same condition can be
// compared across source refreshes.
const (
	perfPromptVersion               = "perf-128k-v1"
	PerfPromptTokens                = 128 * 1024
	PerfPromptSlack                 = 512
	PerfDecodeTokens                = 64
	PerfSmokeDecodeTokens           = 8
	PerfMinPromptTokensPerSecond    = 500.0
	PerfMinGeneratedTokensPerSecond = 5.0
)

const perfParagraph = "The synthetic performance document describes a deterministic workload for prompt processing and generation. " +
	"Each paragraph repeats a stable sequence of neutral words so the tokenizer and scheduler observe the same bytes on every run. " +
	"The record is long enough to exercise the populated context path and is never used as a quality oracle. "

// perfPrompt calibrates the fixed paragraph to the 128K envelope with the
// native tokenizer. The returned token count is the measured user content;
// the request's reported prompt count additionally includes the chat template
// and is checked against the same envelope.
func perfPrompt(ctx context.Context, opts contract.Options) (string, int64, error) {
	if opts.Tokenize == nil {
		return "", 0, fmt.Errorf("native tokenizer unavailable")
	}
	target := int64(PerfPromptTokens)
	reps := 256
	for attempt := 0; attempt < 8; attempt++ {
		text := perfPromptVersion + ". " + strings.Repeat(perfParagraph, reps) + "\nSummarize the document above in at least 64 words."
		count, err := opts.Tokenize(ctx, text)
		if err != nil || count <= 0 {
			return "", 0, fmt.Errorf("perf prompt tokenization failed: %v", err)
		}
		n := int64(count)
		if n >= target-PerfPromptSlack && n <= target+PerfPromptSlack {
			return text, n, nil
		}
		scaled := int(int64(reps) * target / n)
		if scaled < 1 {
			scaled = 1
		}
		if scaled == reps {
			scaled++
		}
		reps = scaled
	}
	return "", 0, fmt.Errorf("perf prompt depth did not converge inside the 128K envelope")
}

func perfRequest(opts contract.Options, text string, budget int) map[string]any {
	r := request(opts, []any{message("user", text)}, "none", false, false)
	r["max_tokens"] = budget
	r["temperature"] = 0
	return r
}

func runPerfCase(ctx context.Context, opts contract.Options, call contract.Call, name string, budget int) contract.Result {
	text, _, err := perfPrompt(ctx, opts)
	if err != nil {
		return blocked(name, err.Error())
	}
	response, err := call(ctx, name, perfRequest(opts, text, budget))
	result := outcome(name, response, err)
	if result.Status != contract.Pass {
		return result
	}
	record := response.Report.Record
	if record == nil || record.BackendTimings.PromptTokens == nil || record.BackendTimings.PromptMilliseconds == nil ||
		record.BackendTimings.GeneratedTokens == nil || record.BackendTimings.GeneratedMilliseconds == nil {
		return blocked(name, "missing paired native prompt/decode timing")
	}
	promptTokens := *record.BackendTimings.PromptTokens
	promptMS := *record.BackendTimings.PromptMilliseconds
	generatedTokens := *record.BackendTimings.GeneratedTokens
	generatedMS := *record.BackendTimings.GeneratedMilliseconds
	if promptTokens < PerfPromptTokens-PerfPromptSlack || promptTokens > PerfPromptTokens+PerfPromptSlack {
		return blocked(name, fmt.Sprintf("prompt depth %d outside the 128K envelope", promptTokens))
	}
	if promptMS <= 0 || generatedMS <= 0 || math.IsNaN(promptMS) || math.IsNaN(generatedMS) || math.IsInf(promptMS, 0) || math.IsInf(generatedMS, 0) {
		return blocked(name, "missing positive native timings")
	}
	if generatedTokens != int64(budget) {
		return blocked(name, fmt.Sprintf("decode did not complete the declared fixed work: %d tokens", generatedTokens))
	}
	if strings.TrimSpace(response.Text) == "" || len(response.Tools) != 0 || response.Finish != "length" {
		return blocked(name, "performance decode lacks nonempty fixed-budget text completion")
	}
	draft, err := contract.DraftMeasurements(response, opts.Route, budget == PerfDecodeTokens)
	if err != nil {
		return blocked(name, err.Error())
	}
	input, cached, ok := tokenCounts(response)
	if !ok || cached != 0 || input != promptTokens {
		return blocked(name, "missing or nonzero cold prompt cache count")
	}
	promptRate := float64(promptTokens) * 1000 / promptMS
	generatedRate := float64(generatedTokens) * 1000 / generatedMS
	result.Measurements = map[string]float64{
		"cache_n":                     float64(cached),
		"input_tokens":                float64(input),
		"prompt_tokens":               float64(promptTokens),
		"prompt_ms":                   promptMS,
		"prompt_tokens_per_second":    promptRate,
		"generated_tokens":            float64(generatedTokens),
		"generated_ms":                generatedMS,
		"generated_tokens_per_second": generatedRate,
	}
	for key, value := range draft {
		result.Measurements[key] = value
	}
	if promptRate < PerfMinPromptTokensPerSecond {
		result.Status = contract.Fail
		result.Detail = fmt.Sprintf("prompt processing below the declared floor: %.2f < %.2f tokens/s", promptRate, PerfMinPromptTokensPerSecond)
	}
	if generatedRate < PerfMinGeneratedTokensPerSecond {
		result.Status = contract.Fail
		result.Detail = fmt.Sprintf("generation below the declared floor: %.2f < %.2f tokens/s", generatedRate, PerfMinGeneratedTokensPerSecond)
	}
	return result
}

// Perf is the 128K measured acceptance case: one cold 128K request and a
// fixed greedy decode. The comparator applies the relative gate; this case
// only enforces the absolute catastrophic floors.
func Perf(ctx context.Context, opts contract.Options, call contract.Call) []contract.Result {
	return []contract.Result{runPerfCase(ctx, opts, call, "perf-128k", PerfDecodeTokens)}
}

// PerfSmoke is the non-qualifying Tier 0 variant with a short decode.
func PerfSmoke(ctx context.Context, opts contract.Options, call contract.Call) []contract.Result {
	return []contract.Result{runPerfCase(ctx, opts, call, "perf-smoke-128k", PerfSmokeDecodeTokens)}
}
