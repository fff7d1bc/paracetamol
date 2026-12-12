package scenarios

import (
	"context"
	"fmt"
	"strings"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

// XHigh is a scoped daily-driver screen. It does not erase the short suite's
// independent non-thinking failures or supply the complete source-update gate.
func XHigh(ctx context.Context, opts contract.Options, call contract.Call) []contract.Result {
	results := []contract.Result{effortCase(ctx, opts, call, "xhigh")}
	if contract.Worst(results) != contract.Pass {
		return results
	}
	for _, stream := range []bool{false, true} {
		results = append(results, toolRoundTrip(ctx, opts, call, stream))
		if contract.Worst(results) != contract.Pass {
			return results
		}
	}
	return append(results, xhighGeneration(ctx, opts, call))
}

func xhighGeneration(ctx context.Context, opts contract.Options, call contract.Call) contract.Result {
	const name = "xhigh-generation"
	// An independent integer sequence oracle keeps this long enough to exercise
	// drafting without relying on a model-written quality judgment.
	values := make([]string, 64)
	for i := range values {
		values[i] = fmt.Sprint(i + 1)
	}
	want := strings.Join(values, " ")
	r := request(opts, []any{message("user", "Write the integers from 1 through 64 inclusive, in increasing order, separated by single spaces. Return only that sequence, with no explanation.")}, "xhigh", false, false)
	r["temperature"] = 0
	response, err := call(ctx, name, r)
	if err == nil {
		err = exact(response, want)
	}
	result := outcome(name, response, err)
	if err != nil {
		return result
	}
	measurements, err := contract.DraftMeasurements(response, opts.Route, true)
	if err != nil {
		result.Status, result.Detail = contract.Fail, err.Error()
	} else {
		result.Measurements = measurements
	}
	return result
}
