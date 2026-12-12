package draftcheck

import (
	"testing"

	"paracetamol/internal/gateway"
)

func ptr(v int64) *int64 { return &v }
func TestCompletedCountersUseOneContract(t *testing.T) {
	valid := gateway.BackendTimings{GeneratedTokens: ptr(64), DraftTokens: ptr(16), DraftAcceptedTokens: ptr(8), DraftVerificationSteps: ptr(4)}
	for _, route := range []string{"mtp", "dflash2", "dflash2-copy"} {
		m, err := Measurements(valid, route, true)
		if err != nil || m["generated_tokens"] != 64 || m["draft_verification_steps"] != 4 {
			t.Fatalf("valid %s: %v %v", route, m, err)
		}
		if err := ValidateMeasurements(m, route); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(*gateway.BackendTimings){
		"missing generated":          func(t *gateway.BackendTimings) { t.GeneratedTokens = nil },
		"zero generated":             func(t *gateway.BackendTimings) { t.GeneratedTokens = ptr(0) },
		"missing drafted":            func(t *gateway.BackendTimings) { t.DraftTokens = nil },
		"missing accepted":           func(t *gateway.BackendTimings) { t.DraftAcceptedTokens = nil },
		"missing steps":              func(t *gateway.BackendTimings) { t.DraftVerificationSteps = nil },
		"accepted exceeds generated": func(t *gateway.BackendTimings) { t.GeneratedTokens = ptr(7) },
		"steps exceed generated":     func(t *gateway.BackendTimings) { t.DraftAcceptedTokens = ptr(0); t.GeneratedTokens = ptr(3) },
		"steps exceed drafted":       func(t *gateway.BackendTimings) { t.DraftTokens = ptr(3); t.DraftAcceptedTokens = ptr(1) },
		"drafting without steps":     func(t *gateway.BackendTimings) { t.DraftVerificationSteps = ptr(0) },
		"steps without drafting":     func(t *gateway.BackendTimings) { t.DraftTokens = ptr(0); t.DraftAcceptedTokens = ptr(0) },
	} {
		t.Run(name, func(t *testing.T) {
			counters := valid
			change(&counters)
			if err := Validate(counters, "dflash2", false); err == nil {
				t.Fatal("inconsistent counters passed")
			}
		})
	}
}

func TestNoTupleAndCancellationRemainExplicit(t *testing.T) {
	tiny := gateway.BackendTimings{GeneratedTokens: ptr(4)}
	for _, route := range []string{"off", "mtp", "dflash2", "dflash2-copy"} {
		m, err := Measurements(tiny, route, false)
		if err != nil || m["draft_counters_observed"] != 0 {
			t.Fatalf("tiny %s: %v %v", route, m, err)
		}
		for _, field := range []string{"drafted_tokens", "accepted_draft_tokens", "draft_verification_steps"} {
			if _, ok := m[field]; ok {
				t.Fatalf("invented %s", field)
			}
		}
		if route != "off" && ValidateMeasurements(m, route) == nil {
			t.Fatal("tiny absent tuple qualified a substantial route")
		}
		if err := ValidateCanceled(gateway.BackendTimings{}, route); err != nil {
			t.Fatal(err)
		}
	}
	zero := gateway.BackendTimings{GeneratedTokens: ptr(0), DraftTokens: ptr(0), DraftAcceptedTokens: ptr(0), DraftVerificationSteps: ptr(0)}
	if err := ValidateCanceled(zero, "dflash2"); err != nil {
		t.Fatalf("valid canceled zero tuple: %v", err)
	}
	if ValidateCanceled(gateway.BackendTimings{}, "unknown") == nil {
		t.Fatal("unknown canceled route passed")
	}
	canceled := gateway.BackendTimings{GeneratedTokens: ptr(0), DraftTokens: ptr(2), DraftAcceptedTokens: ptr(1), DraftVerificationSteps: ptr(1)}
	if ValidateCanceled(canceled, "dflash2") == nil {
		t.Fatal("canceled report accepted more tokens than generated")
	}
}

func TestSavedSubstantialMeasurementsRequireTripleAndWork(t *testing.T) {
	counters := gateway.BackendTimings{GeneratedTokens: ptr(64), DraftTokens: ptr(16), DraftAcceptedTokens: ptr(8), DraftVerificationSteps: ptr(4)}
	for _, missing := range []string{"generated_tokens", "drafted_tokens", "accepted_draft_tokens", "draft_verification_steps", "draft_counters_observed"} {
		m, err := Measurements(counters, "dflash2", true)
		if err != nil {
			t.Fatal(err)
		}
		delete(m, missing)
		if ValidateMeasurements(m, "dflash2") == nil {
			t.Fatalf("missing %s passed", missing)
		}
	}
}
