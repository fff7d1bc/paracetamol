package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// Keep plan.json and every prior attempt immutable. The new review is
// published with progress, and only subsequent attempts bind its digest.
type extension struct {
	After int    `json:"after_attempt"`
	Plan  plan   `json:"plan"`
	SHA   string `json:"sha256"`
}

func (e extension) digest(parent string) (string, error) {
	e.SHA = ""
	data, err := json.Marshal(struct {
		Parent string
		Review extension
	}{parent, e})
	return sha(data), err
}

func (j journal) planAt(i int) string {
	hash := j.PlanSHA
	for _, e := range j.Extensions {
		if i < e.After {
			break
		}
		hash = e.SHA
	}
	return hash
}

// The prepared plan has the canonical order for the latest review. Replay
// uses the actual append-only order, including any earlier 32K diagnostic.
func (c *campaign) latest() plan {
	if n := len(c.book.Extensions); n > 0 {
		return c.book.Extensions[n-1].Plan
	}
	return c.plan
}

func (p plan) widen(next plan) (plan, error) {
	// Preserve offline replay of v2 extensions. Only the current schema can
	// reach a live extension after resume has revalidated both builds.
	if p.Schema != next.Schema || p.Schema != planSchema && p.Schema != shadowSchema {
		return plan{}, fmt.Errorf("only current campaigns can be extended")
	}
	groups, err := next.schedule(requireLimits)
	if err != nil || !slices.Equal(groups, next.Groups) || !next.validTuples() {
		return plan{}, fmt.Errorf("invalid schedule for expanded review")
	}
	if !reflect.DeepEqual(p.Maintenance, next.Maintenance) {
		return plan{}, fmt.Errorf("maintenance record changed")
	}
	for name, hash := range p.Tuples {
		if next.Tuples[name] != hash {
			return plan{}, fmt.Errorf("model inputs changed for %s", name)
		}
	}
	for _, g := range p.Groups {
		// Full conditioned prefill starts fresh even after a diagnostic.
		replaced := g.Suite == "prefill-32k" && slices.ContainsFunc(groups, func(n group) bool { return n.Preset == g.Preset && n.Suite == "prefill" })
		if !slices.Contains(groups, g) && !replaced {
			return plan{}, fmt.Errorf("cannot remove %s from an existing campaign", g)
		}
	}
	var added []group
	for _, g := range groups {
		if !slices.Contains(p.Groups, g) {
			added = append(added, g)
		}
	}
	if len(added) == 0 {
		return plan{}, fmt.Errorf("expanded review must add at least one check")
	}

	// Only new groups may acquire exceptions or a first prefill tolerance.
	s := next.Spec
	s.Risks, s.Review, s.Extra = p.Spec.Risks, p.Spec.Review, p.Spec.Extra
	if p.Spec.PrefillPercent == nil {
		s.PrefillPercent = nil
	}
	s.Known = slices.DeleteFunc(slices.Clone(s.Known), func(e exception) bool {
		return slices.ContainsFunc(added, func(g group) bool { return g.Preset == e.Preset && g.Suite == e.Suite })
	})
	if !slices.Equal(s.Known, p.Spec.Known) {
		return plan{}, fmt.Errorf("cannot change exceptions for existing checks")
	}
	s.Known = p.Spec.Known
	if !reflect.DeepEqual(s, p.Spec) || p.Boot != next.Boot || !maps.Equal(p.Tools, next.Tools) {
		return plan{}, fmt.Errorf("campaign inputs, policy, tools or boot changed. Start a new campaign")
	}
	for _, arm := range []string{"A", "B"} {
		fresh := next.Prepared[arm]
		if slices.ContainsFunc(added, group.secondary) {
			// New model entries are verified by prepare. The fingerprints of
			// previously selected inventories must still match in full.
			fresh.Inventory = maps.Clone(fresh.Inventory)
			fresh.Templates = maps.Clone(fresh.Templates)
			for _, g := range added {
				if !slices.ContainsFunc(p.Groups, func(old group) bool { return old.Preset == g.Preset }) {
					delete(fresh.Inventory, g.Preset)
					delete(fresh.Templates, g.Preset)
				}
			}
		}
		if !reflect.DeepEqual(p.Prepared[arm], fresh) {
			return plan{}, fmt.Errorf("prepared build, evidence or inventory changed for %s", arm)
		}
	}
	next.Groups = slices.Concat(p.Groups, added)
	return next, nil
}

func (c *campaign) applyExtension(e extension) error {
	if e.After <= 0 || e.After > len(c.book.Attempts) {
		return fmt.Errorf("invalid scope boundary")
	}
	d, err := c.next(c.book.Attempts[:e.After], c.book.Epoch)
	if err != nil || d.Status != "COMPLETE" && d.Status != "REVIEW" {
		return fmt.Errorf("only a finished COMPLETE or REVIEW campaign can be extended")
	}
	expanded, err := c.plan.widen(e.Plan)
	if err != nil {
		return err
	}
	c.plan = expanded
	return nil
}

func (c *campaign) extend(next plan) error {
	e := extension{After: len(c.book.Attempts), Plan: next}
	digest, err := e.digest(c.book.planAt(e.After))
	if err != nil {
		return err
	}
	e.SHA = digest
	if err := c.applyExtension(e); err != nil {
		return err
	}
	c.book.Extensions = append(c.book.Extensions, e)
	d, err := c.next(c.book.Attempts, c.book.Epoch)
	if err != nil {
		return err
	}
	c.book.Findings = d.Findings
	return nil
}
