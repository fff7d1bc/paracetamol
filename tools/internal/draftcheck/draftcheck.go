// Package draftcheck owns per-request speculative-counter validation for the
// maintainer tools. It observes gateway reports and changes no runtime policy.
package draftcheck

import (
	"fmt"
	"math"

	"paracetamol/internal/gateway"
)

// Validate checks a completed request. A tiny answer can omit the whole draft
// tuple; positive requires this request's own drafting and acceptance evidence.
func Validate(t gateway.BackendTimings, route string, positive bool) error {
	return validate(t, route, positive, false)
}

func validate(t gateway.BackendTimings, route string, positive, canceled bool) error {
	if route != "" && route != "off" && route != "mtp" && route != "dflash2" && route != "dflash2-copy" {
		return fmt.Errorf("unknown speculative route %q", route)
	}
	noTuple := t.DraftTokens == nil && t.DraftAcceptedTokens == nil && t.DraftVerificationSteps == nil
	if canceled && noTuple && t.GeneratedTokens == nil {
		return nil
	}
	if t.GeneratedTokens == nil || *t.GeneratedTokens < 0 || !canceled && *t.GeneratedTokens == 0 {
		return fmt.Errorf("missing or invalid generated token counter")
	}
	d, a, v := t.DraftTokens, t.DraftAcceptedTokens, t.DraftVerificationSteps
	plain := route == "" || route == "off"
	if d == nil && a == nil && v == nil && (plain || !positive) {
		return nil
	}
	if d == nil || a == nil || v == nil {
		return fmt.Errorf("incomplete draft counter tuple for route %s", route)
	}
	// Each accounted round verifies proposed tokens and produces no more than
	// the observed generated work; replay may perform additional unaccounted work.
	if *d < 0 || *a < 0 || *v < 0 || *a > *d || *a > *t.GeneratedTokens || *v > *t.GeneratedTokens || *v > *d || (*d > 0) != (*v > 0) {
		return fmt.Errorf("inconsistent draft counters")
	}
	if plain && (*d != 0 || *a != 0 || *v != 0) {
		return fmt.Errorf("plain control reports speculative execution")
	}
	if !plain && positive && (*d == 0 || *a == 0) {
		return fmt.Errorf("route %s lacks drafting and acceptance on this request", route)
	}
	return nil
}

// ValidateCanceled permits an interrupted request with no generation or tuple.
// Once any drafting is observed it must satisfy the same counter relationships.
// Transport separately verifies cancellation, correlation and ownership.
func ValidateCanceled(t gateway.BackendTimings, route string) error {
	return validate(t, route, false, true)
}

// Measurements preserves absent tuples explicitly and pairs observed draft
// counters with their generated work. It never substitutes invented zeroes.
func Measurements(t gateway.BackendTimings, route string, positive bool) (map[string]float64, error) {
	if err := Validate(t, route, positive); err != nil {
		return nil, err
	}
	m := map[string]float64{"generated_tokens": float64(*t.GeneratedTokens), "draft_counters_observed": 0}
	if t.DraftTokens != nil {
		m["draft_counters_observed"] = 1
		m["drafted_tokens"] = float64(*t.DraftTokens)
		m["accepted_draft_tokens"] = float64(*t.DraftAcceptedTokens)
		m["draft_verification_steps"] = float64(*t.DraftVerificationSteps)
	}
	return m, nil
}

// ValidateMeasurements applies the same contract to saved substantial attempts.
// Explicit presence is required: a missing measurement cannot mean zero.
func ValidateMeasurements(m map[string]float64, route string) error {
	count := func(name string) (*int64, error) {
		value, ok := m[name]
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= float64(math.MaxInt64) || math.Trunc(value) != value {
			return nil, fmt.Errorf("missing or invalid %s measurement", name)
		}
		n := int64(value)
		return &n, nil
	}
	generated, err := count("generated_tokens")
	if err != nil {
		return err
	}
	observed, ok := m["draft_counters_observed"]
	if !ok || (observed != 0 && observed != 1) {
		return fmt.Errorf("missing draft-counter observation identity")
	}
	t := gateway.BackendTimings{GeneratedTokens: generated}
	if observed == 0 {
		for _, name := range []string{"drafted_tokens", "accepted_draft_tokens", "draft_verification_steps"} {
			if _, ok := m[name]; ok {
				return fmt.Errorf("invented unobserved %s measurement", name)
			}
		}
	} else {
		if t.DraftTokens, err = count("drafted_tokens"); err != nil {
			return err
		}
		if t.DraftAcceptedTokens, err = count("accepted_draft_tokens"); err != nil {
			return err
		}
		if t.DraftVerificationSteps, err = count("draft_verification_steps"); err != nil {
			return err
		}
	}
	return Validate(t, route, true)
}
