package contract

import (
	"testing"

	"paracetamol/internal/gateway"
)

func TestDraftCountersFailClosedPerReport(t *testing.T) {
	ptr := func(v int64) *int64 { return &v }
	for _, test := range []struct {
		name, route    string
		d, a           *int64
		positive, want bool
	}{
		{"plain absent", "off", nil, nil, true, true},
		{"plain zero", "off", ptr(0), ptr(0), true, true},
		{"plain drafting", "off", ptr(1), ptr(0), false, false},
		{"partial plain", "off", nil, ptr(0), false, false},
		{"tiny dflash absent", "dflash2", nil, nil, false, true},
		{"substantial dflash absent", "dflash2", nil, nil, true, false},
		{"dflash partial", "dflash2", ptr(2), nil, false, false},
		{"negative", "dflash2", ptr(-2), ptr(-1), false, false},
		{"excess accepted", "dflash2", ptr(2), ptr(3), false, false},
		{"tiny zero", "dflash2", ptr(0), ptr(0), false, true},
		{"substantial zero", "dflash2", ptr(0), ptr(0), true, false},
		{"no acceptance", "dflash2", ptr(4), ptr(0), true, false},
		{"dflash positive", "dflash2", ptr(4), ptr(2), true, true},
		{"copy positive", "dflash2-copy", ptr(4), ptr(2), true, true},
		{"mtp positive", "mtp", ptr(4), ptr(2), true, true},
		{"unknown", "other", ptr(4), ptr(2), true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var steps *int64
			if test.d != nil && test.a != nil {
				n := int64(0)
				if *test.d > 0 {
					n = 1
				}
				steps = &n
			}
			r := Response{Report: gateway.RequestReport{Record: &gateway.RequestRecord{BackendTimings: gateway.BackendTimings{GeneratedTokens: ptr(64), DraftVerificationSteps: steps, DraftTokens: test.d, DraftAcceptedTokens: test.a}}}}
			_, err := DraftMeasurements(r, test.route, test.positive)
			if (err == nil) != test.want {
				t.Fatalf("valid=%v error=%v", test.want, err)
			}
		})
	}
	if _, err := DraftMeasurements(Response{}, "off", false); err == nil {
		t.Fatal("missing report passed")
	}
}

func TestAbsentPlainCountersStayUnobserved(t *testing.T) {
	r := Response{Report: gateway.RequestReport{Record: &gateway.RequestRecord{BackendTimings: gateway.BackendTimings{GeneratedTokens: new(int64(64))}}}}
	m, err := DraftMeasurements(r, "off", true)
	if err != nil || m["draft_counters_observed"] != 0 {
		t.Fatalf("absent identity: %v %v", m, err)
	}
	if _, ok := m["drafted_tokens"]; ok {
		t.Fatal("missing native counter invented as zero")
	}
}
