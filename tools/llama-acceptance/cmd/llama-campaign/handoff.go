package main

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"reflect"
	"slices"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/output"
)

// Generate a proposal only. The operator commits a reviewed record once per
// adopted update, independently of any number of candidate runs and resumes.
func handoff(root, dir, out string, w io.Writer) (int, error) {
	c := campaign{root: root}
	var err error
	c.dir, err = campaignDir(root, dir, false)
	if err != nil {
		return 1, err
	}
	lock, err := lockDir(c.dir)
	if err != nil {
		return 1, err
	}
	defer lock.Close()
	if err := c.load(); err != nil {
		return 1, err
	}
	f := c.book.Findings
	if c.Schema != planSchema || f == nil || f.Selected == "" {
		return 1, fmt.Errorf("require a current campaign with a terminal decision")
	}
	progress, err := digest(filepath.Join(c.dir, "progress.json"))
	if err != nil {
		return 1, err
	}
	var proposal roster
	if f.Selected == "COMPLETE" || f.Selected == "REVIEW" {
		proposal, err = c.propose(progress)
		if err != nil {
			return 1, err
		}
	}
	dest, err := output.ValidateNew(root, out)
	if err != nil {
		return 1, err
	}
	for _, base := range []string{c.dir, c.work(c.book.ID, "A"), c.work(c.book.ID, "B")} {
		if rel, err := filepath.Rel(base, dest); err != nil || filepath.IsLocal(rel) {
			return 1, fmt.Errorf("keep the handoff outside the campaign and its evidence")
		}
	}
	if _, err := output.Create(root, dest); err != nil {
		return 1, err
	}
	note := filepath.Join(dest, "outcome.md")
	if err := atomicfile.Write(note, c.outcomeRecord(progress), 0600, atomicfile.Create); err != nil {
		return 1, err
	}
	c.printDecisions(w, c.book.Findings)
	fmt.Fprintln(w, "Private outcome for review at", note)
	if proposal.Completed == 0 {
		fmt.Fprintln(w, "No rotation proposal for", f.Selected)
		return 0, nil
	}
	file := filepath.Join(dest, "maintenance.json")
	if err := atomicfile.JSON(file, proposal, 0600, atomicfile.Create); err != nil {
		return 1, fmt.Errorf("saved %s but could not save proposal: %w", note, err)
	}
	fmt.Fprintf(w, "Proposed update %d at %s. Review before adopting. No tracked record or deployment changed.\n", proposal.Completed, file)
	return 0, nil
}

func (c *campaign) propose(progress string) (roster, error) {
	f := c.book.Findings
	if c.Schema != planSchema || f == nil || f.Selected != "COMPLETE" && f.Selected != "REVIEW" {
		return roster{}, fmt.Errorf("require a finished current COMPLETE or REVIEW campaign")
	}
	current, err := scope(c.root, c.Spec, requireLimits)
	if err != nil {
		return roster{}, err
	}
	if !reflect.DeepEqual(current.Maintenance, c.Maintenance) || !maps.Equal(current.Tuples, c.Tuples) {
		return roster{}, fmt.Errorf("maintenance record or model inputs changed since this campaign")
	}
	b := c.Prepared["B"]
	if !hexID(b.Source, 40) || !hexID(b.Tree, 40) {
		return roster{}, fmt.Errorf("missing candidate source identity")
	}
	next := roster{Completed: c.Maintenance.Completed + 1, Targets: slices.Clone(c.Maintenance.Targets)}
	for i, t := range next.Targets {
		x := f.Targets[t.Name]
		if x.PlannedFull && !x.Full {
			next.Targets[i].Incomplete = next.Completed
		}
		if !x.Full {
			continue
		}
		next.Targets[i].Incomplete = 0
		next.Targets[i].Last = &fullRun{Update: next.Completed, Source: b.Source, Tree: b.Tree, Tuple: c.Tuples[t.Name],
			Image: rawID(c.Spec.Candidate.ImageID), ROCm: b.ROCm, Progress: progress, Status: x.Selected, Later: len(x.Later)}
	}
	return next, next.validate()
}
