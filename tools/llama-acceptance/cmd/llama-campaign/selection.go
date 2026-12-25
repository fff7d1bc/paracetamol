package main

import (
	"fmt"
	"slices"
	"strings"
)

type selection struct {
	target
	depth, reason string
}

func (s spec) broad() bool {
	return slices.Contains(s.Risks, "shared") || slices.Contains(s.Risks, "unknown") || slices.Contains(s.Risks, "rocm")
}

// Only adopted engine updates advance the counter. Three intervening
// narrower updates make a paired model due on the next one.
func (r roster) due(t target) bool {
	return (t.Role == "shared" || t.Role == "representative") && t.Last != nil && r.Completed-t.Last.Update >= 3
}

// Supply a minimum, never a waiver. The two fixed decisions retain their
// existing order. Optional smoke runs and the 35B investigation come last.
func (r roster) selectTargets(s spec) ([]selection, error) {
	requests := make(map[string]string)
	for _, x := range s.Extra {
		if x.Target == "" || x.Target == anchor || requests[x.Target] != "" || !slices.Contains([]string{"smoke", "routine", "full"}, x.Scope) {
			return nil, fmt.Errorf("require distinct additional targets with smoke, routine or full coverage, got %q %q", x.Target, x.Scope)
		}
		requests[x.Target] = x.Scope
	}
	var active, optional []selection
	rotation := -1
	for _, t := range r.Targets {
		if t.Name == anchor {
			continue
		}
		request := requests[t.Name]
		delete(requests, t.Name)
		if t.Name == bestEffort35B {
			if request != "" && (request != "smoke" || slices.Contains(s.Risks, "qwen4") || slices.Contains(s.Risks, "shared") || slices.Contains(s.Risks, "unknown")) {
				return nil, fmt.Errorf("use extra smoke alone for %s or select its broader risk", t.Name)
			}
			if request != "" {
				optional = append(optional, selection{t, "smoke", "explicit best-effort screen"})
			}
			continue
		}
		if t.Role == "experimental" && request == "" {
			continue
		}
		if request == "smoke" {
			if t.Role != "experimental" {
				return nil, fmt.Errorf("cannot reduce %s to smoke", t.Name)
			}
			optional = append(optional, selection{t, "smoke", "explicit best-effort screen"})
			continue
		}
		pick := selection{t, "routine", "paired checks on a represented path"}
		switch {
		case request == "full":
			pick.depth, pick.reason = "full", "explicit model-specific review"
		case t.Role == "primary":
			pick.depth, pick.reason = "full", "additional primary workload"
		case s.broad():
			pick.depth, pick.reason = "full", "broad or uncertain engine change"
		case slices.Contains(s.Risks, "speculation") && len(t.Presets) > 1:
			pick.depth, pick.reason = "full", "speculative path and matching control"
		case t.Role == "experimental":
			pick.reason = "explicit routine screen, no promotion"
		case t.Last == nil:
			pick.depth, pick.reason = "full", "no prior full paired comparison"
		case t.Role == "representative":
			pick.depth, pick.reason = "path", "distinct path with 128K timings and context checks"
		}
		if pick.depth != "full" && r.due(t) {
			pick.reason += ", due for rotation"
			// A matched failure can leave a comparison incomplete. Keep it
			// due without letting it monopolize the queue across releases.
			if rotation < 0 || max(t.Last.Update, t.Incomplete) < max(active[rotation].Last.Update, active[rotation].Incomplete) {
				rotation = len(active)
			}
		}
		active = append(active, pick)
	}
	for name := range requests {
		return nil, fmt.Errorf("unregistered additional target %q", name)
	}
	if rotation >= 0 {
		active[rotation].depth, active[rotation].reason = "full", "oldest due for rotation"
	}
	return append(active, optional...), nil
}

func (p plan) risks() (map[string]bool, error) {
	s := p.Spec
	if strings.TrimSpace(s.Review) == "" || len(s.Risks) == 0 {
		return nil, fmt.Errorf("require change review and explicit risks")
	}
	selected := map[string]bool{}
	for _, risk := range s.Risks {
		if selected[risk] {
			return nil, fmt.Errorf("duplicate risk %q", risk)
		}
		switch risk {
		case "normal", "unknown", "shared", "rocm":
			if len(s.Risks) != 1 {
				return nil, fmt.Errorf("use %q alone", risk)
			}
			if risk == "rocm" && p.Schema != planSchema {
				return nil, fmt.Errorf("unknown risk %q", risk)
			}
		case "history", "prefill", "qwen4":
		case "attention", "kv", "template", "speculation":
			if p.Schema != planSchema {
				return nil, fmt.Errorf("unknown risk %q", risk)
			}
		default:
			return nil, fmt.Errorf("unknown risk %q", risk)
		}
		selected[risk] = true
	}
	return selected, nil
}
