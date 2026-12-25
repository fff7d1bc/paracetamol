package main

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/report"
	"paracetamol/tools/llama-acceptance/internal/session"
)

type task struct {
	Group  int    `json:"group"`
	Preset string `json:"preset"`
	Suite  string `json:"suite"`
	Arm    string `json:"arm"`              // A, B or compare
	Inputs []int  `json:"inputs,omitempty"` // indexes in the append-only attempt list
}

func (t task) String() string { return fmt.Sprintf("%s/%s %s", t.Preset, t.Suite, t.Arm) }

type miss struct {
	Case       string `json:"case"`
	Symptom    string `json:"symptom,omitempty"`
	Conditions string `json:"conditions_sha256,omitempty"`
}

type outcome struct {
	Status      contract.Status    `json:"status"`
	Misses      []miss             `json:"misses,omitempty"`
	Preflight   *report.Preflight  `json:"preflight,omitempty"`
	Comparison  *report.Comparison `json:"comparison,omitempty"`
	Gateway     *session.Receipt   `json:"gateway,omitempty"`
	Interrupted bool               `json:"interrupted,omitempty"`
	Error       string             `json:"error,omitempty"`
}

type attempt struct {
	Task     task      `json:"task"`
	Epoch    int       `json:"epoch"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	Result   outcome   `json:"result"`
	Digest   string    `json:"evidence_sha256"`
}

type decision struct {
	Next      *task
	Status    string
	Reason    string
	Done      int
	Retained  []string
	Discarded time.Duration
	Findings  *assessment
}

// These are observations of the ordinary stopping rules. They never supply
// a task or an exception to the scheduler. Through counts published attempts,
// including any interrupted work and diagnostic follow-ups.
type milestone struct {
	Through  int      `json:"through_attempt"`
	Status   string   `json:"status"`
	Retained []string `json:"retained,omitempty"`
}

type assessment struct {
	Shadow   milestone                 `json:"shadow"`
	Primary  *milestone                `json:"flash_next,omitempty"`
	Selected string                    `json:"selected,omitempty"`
	Later    []string                  `json:"after_shadow,omitempty"`
	Targets  map[string]coverageResult `json:"targets,omitempty"`
}

func verdict(status string, retained []string) string {
	if status != "" {
		return status
	}
	if len(retained) > 0 {
		return "REVIEW"
	}
	return "COMPLETE"
}

// A known defect is scoped to an exact symptom on a fresh baseline. A
// candidate can fix it, but a different failure (including an earlier phase
// of history) cannot inherit it. Both originals remain non-PASS evidence.
func (s spec) known(g group, a, b outcome) bool {
	if a.Status != contract.Fail || len(a.Misses) == 0 || b.Status == contract.Review {
		return false
	}
	suite := g.Suite
	if suite == "enumerate" {
		suite = "short"
	}
	for _, m := range a.Misses {
		if m.Conditions == "" || m.Symptom == "" || !slices.Contains(s.Known, exception{g.Preset, suite, m.Case, m.Symptom}) {
			return false
		}
	}
	for _, m := range b.Misses {
		if !slices.Contains(a.Misses, m) {
			return false
		}
	}
	return b.Status == contract.Pass || b.Status == contract.Fail && len(b.Misses) > 0
}

type replay struct {
	decision
	p        plan
	attempts []attempt
	epoch    int
	cursor   int
	err      error
}

// Scheduling is a pure replay of immutable observations. No saved "next"
// pointer can move an arm, repeat a scored case or turn a diagnostic into a
// normal result. Replaying a stopped campaign never calls the gateway.
func (p plan) next(attempts []attempt, epoch int) (decision, error) {
	r := replay{p: p, attempts: attempts, epoch: epoch}
	for _, arm := range []string{"A", "B"} {
		for _, c := range p.Spec.arm(arm).Checks {
			if c.Status == contract.Fail {
				r.Retained = append(r.Retained, arm+" native FAIL retained, "+c.KnownIssue)
			}
		}
	}
	primary := slices.Clone(r.Retained)
	for i, g := range p.Groups {
		before := len(r.Retained)
		finished := r.group(i, g, -1)
		if !g.secondary() {
			primary = append(primary, r.Retained[before:]...)
		}
		if (p.Schema == planSchema || p.Schema == shadowSchema) && (finished || r.Status == "HOLD" || r.Status == "BLOCKED") {
			// Snapshot the prefix before any later observation can affect it.
			if g.shadow() && (!finished || i+1 == len(p.Groups) || !p.Groups[i+1].shadow()) {
				r.Findings = &assessment{Shadow: milestone{r.cursor, verdict(r.Status, r.Retained), slices.Clone(r.Retained)}}
			}
			if r.Findings != nil && !g.secondary() && (!finished || !slices.ContainsFunc(p.Groups[i+1:], func(g group) bool { return !g.secondary() })) {
				r.Findings.Primary = &milestone{r.cursor, verdict(r.Status, primary), primary}
			}
		}
		if !finished {
			// A hold finishes the matched group that made the decision.
			// Only the remaining groups are deferred.
			if r.Status == "HOLD" {
				r.Done++
			}
			break
		}
		r.Done++
	}
	if r.err != nil {
		return decision{}, r.err
	}
	if r.cursor != len(attempts) {
		return decision{}, fmt.Errorf("unexpected attempts past the decision boundary")
	}
	if r.Status == "" {
		r.Status = verdict("", r.Retained)
		r.Reason = "selected gateway checks finished"
		if len(r.Retained) > 0 {
			r.Reason = "selected checks finished with retained non-PASS evidence"
		}
	}
	if f := r.Findings; f != nil {
		if p.Schema == planSchema {
			f.Targets = p.coverage(r.decision, attempts)
		}
		f.Later = append(f.Later, r.Retained[len(f.Shadow.Retained):]...)
		if r.Status == "HOLD" || r.Status == "BLOCKED" {
			f.Selected = r.Status
			if r.cursor > f.Shadow.Through {
				f.Later = append(f.Later, r.Reason)
			}
		} else if r.Status == "COMPLETE" || r.Status == "REVIEW" {
			f.Selected = r.Status
		}
	}
	return r.decision, nil
}

func (r *replay) take(t task) *attempt {
	if r.cursor == len(r.attempts) {
		r.Status = "READY"
		r.Next = &t
		return nil
	}
	a := &r.attempts[r.cursor]
	r.cursor++
	if !reflect.DeepEqual(a.Task, t) || a.Epoch < 1 || a.Epoch > r.epoch || r.cursor > 1 && a.Epoch < r.attempts[r.cursor-2].Epoch {
		r.err = fmt.Errorf("unexpected order or comparison inputs at attempt %d", r.cursor)
		return nil
	}
	if a.Finished.IsZero() {
		r.Status = "INCOMPLETE"
		r.Reason = t.String() + " lacks a verified shutdown"
		return nil
	}
	if a.Result.Interrupted {
		if a.Epoch == r.epoch {
			r.Status = "PAUSED"
			r.Reason = t.String() + " was interrupted"
			return nil
		}
		return a
	}
	if a.Result.Status == contract.Blocked || a.Result.Error != "" {
		r.Status = "BLOCKED"
		r.Reason = t.String() + " " + a.Result.Error
		return nil
	}
	switch a.Result.Status {
	case contract.Pass, contract.Fail, contract.Review:
	default:
		r.err = fmt.Errorf("invalid outcome in attempt %d", r.cursor)
		return nil
	}
	return a
}

func (r *replay) group(i int, g group, completedCandidate int) bool {
	var inputs []int
	for block := 0; block < 2; block++ {
		var ids []int
		for len(ids) < len(g.Order) {
			epoch := r.epoch
			if r.cursor < len(r.attempts) {
				epoch = r.attempts[r.cursor].Epoch
			}
			// A partial timing block cannot survive a pause, even if the last
			// observation was published cleanly. Retain failed controls for diagnosis.
			if g.timed() && len(ids) > 0 && r.attempts[ids[0]].Epoch != epoch && r.attempts[ids[0]].Result.Status == contract.Pass {
				for _, id := range ids {
					prior := r.attempts[id]
					r.Discarded += prior.Finished.Sub(prior.Started)
				}
				ids = nil
			}
			a := r.take(task{Group: i, Preset: g.Preset, Suite: g.Suite, Arm: string(g.Order[len(ids)])})
			if a == nil {
				return false
			}
			if a.Result.Interrupted {
				continue
			}
			ids = append(ids, r.cursor-1)
			if completedCandidate >= 0 {
				ids = append(ids, completedCandidate)
			}
			if len(ids) < 2 {
				continue
			}
			baseline, candidate := r.attempts[ids[0]].Result, r.attempts[ids[1]].Result
			if baseline.Status == contract.Fail || candidate.Status == contract.Fail || a.Result.Status == contract.Fail {
				if len(ids) == 2 && r.p.Spec.known(g, baseline, candidate) {
					r.Retained = append(r.Retained, g.String()+" FAIL retained, dependent comparison blocked")
					if g.Suite == "short" {
						g.Suite = "enumerate"
						// A fully passing candidate already ran every short case.
						// Only enumerate the arm(s) truncated by fail-fast.
						if candidate.Status == contract.Pass {
							return r.group(i, g, ids[1])
						}
						return r.group(i, g, -1)
					}
					return true
				}
				r.Status = "HOLD"
				r.Reason = g.String() + " has a new or changed failure. Inspect the paired attempts."
				return false
			}
		}
		if g.diagnostic() || g.Suite == "smoke" {
			return true
		}
		comparison := r.comparison(i, g, ids)
		if comparison == nil {
			return false
		}
		if g.Suite == "perf" && block == 0 && r.p.Spec.QuietRepeat && comparison.Noisy && comparison.Status == "REVIEW" {
			r.Retained = append(r.Retained, g.String()+" first timing block REVIEW retained")
			inputs = ids
			continue
		}
		// Record both standalone blocks as well as the pooled comparison.
		// A quieter repeat must not silently erase the first measurement.
		if block == 1 {
			pooled := r.comparison(i, g, append(inputs, ids...))
			if pooled == nil {
				return false
			}
			if pooled.Status == "FAIL" || comparison.Status == "PASS" {
				comparison = pooled
			}
		}
		if comparison.Status == "PASS" {
			return true
		}
		if g.Suite == "perf" && comparison.Status == "REVIEW" {
			r.Retained = append(r.Retained, g.String()+" timing REVIEW retained")
			return true
		}
		r.Status = "HOLD"
		r.Reason = g.String() + " comparison " + comparison.Status + " requires investigation"
		return false
	}
	return false
}

func (r *replay) comparison(i int, g group, ids []int) *report.Comparison {
	for {
		a := r.take(task{Group: i, Preset: g.Preset, Suite: g.Suite, Arm: "compare", Inputs: ids})
		if a == nil {
			return nil
		}
		if a.Result.Interrupted {
			continue
		}
		comparison := a.Result.Comparison
		if comparison == nil || comparison.Status != string(a.Result.Status) {
			r.err = fmt.Errorf("missing or inconsistent comparison")
			return nil
		}
		return comparison
	}
}
