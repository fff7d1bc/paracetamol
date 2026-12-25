package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/output"
	"paracetamol/tools/llama-acceptance/internal/report"
)

type journal struct {
	Extensions []extension `json:"extensions,omitempty"`
	ID         string      `json:"id"`
	PlanSHA    string      `json:"plan_sha256"`
	Started    time.Time   `json:"started"`
	Epoch      int         `json:"epoch"`
	Attempts   []attempt   `json:"attempts"`
	Findings   *assessment `json:"decisions,omitempty"`
}

type campaign struct {
	plan
	book      journal
	root, dir string
}

func (c *campaign) attemptDir(i int) string {
	t := c.book.Attempts[i].Task
	arm := "A"
	if t.Arm == "B" {
		arm = "B"
	}
	return filepath.Join(c.work(c.book.ID, arm), fmt.Sprintf("%04d", i+1))
}

func (c *campaign) save(policy atomicfile.Policy) error {
	return atomicfile.JSON(filepath.Join(c.dir, "progress.json"), c.book, 0600, policy)
}

func (c *campaign) create(ctx context.Context, exe string) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	path := filepath.Join(c.dir, "plan.json")
	if err := atomicfile.JSON(path, c.plan, 0600, atomicfile.Create); err != nil {
		return err
	}
	hash, err := digest(path)
	if err != nil {
		return err
	}
	c.book = journal{ID: hex.EncodeToString(nonce[:]), PlanSHA: hash, Started: time.Now().UTC(), Epoch: 1}
	if err := c.freeze(ctx, exe, c.book.ID); err != nil {
		return err
	}
	return c.save(atomicfile.Create)
}

func (c *campaign) attemptDigest(i int) (string, error) {
	dir := c.attemptDir(i)
	if err := realPath(dir); err != nil {
		return "", err
	}
	// Checker summaries live under result/. Nothing may be excluded at the
	// campaign level or carried over from a failed credential cleanup.
	for _, name := range []string{"summary.json", "gateway.key"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			return "", fmt.Errorf("unexpected %s in observation", name)
		}
	}
	files, err := report.EvidenceFiles(dir)
	if err != nil {
		return "", err
	}
	a := c.book.Attempts[i]
	a.Digest = ""
	data, err := json.Marshal(struct {
		PlanSHA string
		Attempt attempt
		Files   map[string]string
	}{c.book.planAt(i), a, files})
	if err != nil {
		return "", err
	}
	return sha(data), nil
}

func (c *campaign) verifyAttempt(i int) error {
	expected := c.book.Attempts[i].Digest
	observed, err := c.attemptDigest(i)
	if err != nil {
		return fmt.Errorf("attempt %d: %w", i+1, err)
	}
	if expected != observed {
		return fmt.Errorf("attempt %d evidence changed since publication", i+1)
	}
	return nil
}

// Status never needs Podman, Git, the data directory or a live device.
// Resume also reconstructs every input before allowing additional work.
func (c *campaign) load() error {
	// Decode the original plan into empty values. Optional fields from a
	// broader review must never leak back into the original specification.
	c.plan, c.book = plan{}, journal{}
	path := filepath.Join(c.dir, "plan.json")
	if err := readRecord(path, &c.plan); err != nil {
		return err
	}
	if err := readRecord(filepath.Join(c.dir, "progress.json"), &c.book); err != nil {
		return err
	}
	actual, err := digest(path)
	if err != nil || actual != c.book.PlanSHA || !hexID(c.book.ID, 32) || c.book.Epoch < 1 || c.book.Started.IsZero() {
		return fmt.Errorf("invalid campaign checkpoint or changed frozen plan")
	}
	groups, err := c.schedule(requireLimits)
	if err != nil || !reflect.DeepEqual(groups, c.Groups) || !c.validTuples() {
		return fmt.Errorf("campaign schedule differs from the frozen review")
	}
	parent := c.book.PlanSHA
	for _, e := range c.book.Extensions {
		hash, err := e.digest(parent)
		if err != nil || hash != e.SHA {
			return fmt.Errorf("changed scope extension")
		}
		if err := c.applyExtension(e); err != nil {
			return err
		}
		parent = hash
	}
	for i, a := range c.book.Attempts {
		if a.Finished.IsZero() && i == len(c.book.Attempts)-1 {
			break
		}
		if err := c.verifyAttempt(i); err != nil {
			return err
		}
	}
	d, err := c.next(c.book.Attempts, c.book.Epoch)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(d.Findings, c.book.Findings) {
		return fmt.Errorf("recorded decisions differ from verified attempts")
	}
	return nil
}

func campaignDir(root, dir string, create bool) (string, error) {
	if create {
		return output.Create(root, dir)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if err := realPath(dir); err != nil {
		return "", err
	}
	stat, err := os.Lstat(dir)
	if !belowBuild(root, dir) || err != nil || !stat.IsDir() || stat.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("require a private campaign directory below checkout build/")
	}
	return dir, nil
}

// Lock the actual directory, so replacing a progress file during a checkpoint
// never drops mutual exclusion. A status reader still sees the last complete
// publication, including a start record when a checker is running.
func lockDir(dir string) (*os.File, error) {
	file, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("campaign already in use: %w", err)
	}
	return file, nil
}

type driver struct {
	check   func(context.Context, task) error
	execute func(context.Context, task, string) outcome
}

func (c *campaign) advance(ctx context.Context, d driver, w io.Writer) (decision, error) {
	for {
		current, err := c.next(c.book.Attempts, c.book.Epoch)
		if err != nil || current.Next == nil {
			return current, err
		}
		if err := ctx.Err(); err != nil {
			return current, err
		}
		t := *current.Next
		if err := d.check(ctx, t); err != nil {
			return current, err
		}
		if err := ctx.Err(); err != nil {
			return current, err
		}
		i := len(c.book.Attempts)
		c.book.Attempts = append(c.book.Attempts, attempt{Task: t, Epoch: c.book.Epoch, Started: time.Now().UTC()})
		dir := c.attemptDir(i)
		if err := realPath(filepath.Dir(dir)); err != nil {
			return current, err
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return current, err
		}
		if err := c.save(atomicfile.ReplaceRegular); err != nil {
			return current, err
		}
		fmt.Fprintf(w, "[%d/%d] %s    %s\n", t.Group+1, len(c.Groups), t, dir)
		a := &c.book.Attempts[i]
		a.Result = d.execute(ctx, t, dir)
		a.Finished = time.Now().UTC()
		a.Digest, err = c.attemptDigest(i)
		if err != nil {
			return current, err
		}
		// Publish a checkpoint with the attempt completing it. A crash or
		// interruption before the next group cannot lose the early decision.
		updated, err := c.next(c.book.Attempts, c.book.Epoch)
		if err != nil {
			return current, err
		}
		c.book.Findings = updated.Findings
		if err := c.save(atomicfile.ReplaceRegular); err != nil {
			return current, err
		}
		a.print(w)
		if f := updated.Findings; f != nil && updated.Next != nil {
			if f.Shadow.Through == i+1 {
				c.printMilestone(w, "Shadow", f.Shadow)
				fmt.Fprintln(w, "Continuing all selected checks. The shadow decision is advisory.")
			}
			if f.Primary != nil && f.Primary.Through == i+1 {
				c.printMilestone(w, "Flash-Next", *f.Primary)
			}
		}
	}
}

func (a attempt) print(out io.Writer) {
	result := a.Result
	status := string(result.Status)
	if result.Interrupted {
		status = "INTERRUPTED"
	}
	fmt.Fprintf(out, "  %-12s  %-27s %s\n", status, a.Task, a.Finished.Sub(a.Started).Round(time.Second))
	for _, m := range result.Misses {
		fmt.Fprintf(out, "    %s %s\n", m.Case, m.Symptom)
	}
	if result.Comparison != nil {
		for _, message := range result.Comparison.Messages {
			fmt.Fprintln(out, "   ", message)
		}
	}
	if result.Error != "" {
		fmt.Fprintln(out, "   ", result.Error)
	}
}

func (c *campaign) printMilestone(out io.Writer, name string, m milestone) {
	var active time.Duration
	for _, a := range c.book.Attempts[:m.Through] {
		active += a.Finished.Sub(a.Started)
	}
	elapsed := c.book.Attempts[m.Through-1].Finished.Sub(c.book.Started)
	fmt.Fprintf(out, "%s %s after %s active, %s elapsed (attempt %d).\n", name, m.Status, active.Round(time.Second), elapsed.Round(time.Second), m.Through)
}

func (c *campaign) printDecisions(out io.Writer, f *assessment) {
	c.printMilestone(out, "Shadow", f.Shadow)
	if f.Primary != nil {
		c.printMilestone(out, "Flash-Next", *f.Primary)
	}
	switch {
	case f.Selected == "":
		fmt.Fprintln(out, "Shadow comparison pending until the selected checks finish.")
	case f.Selected == "BLOCKED":
		fmt.Fprintln(out, "Shadow comparison incomplete. A blocked campaign cannot establish agreement.")
	case f.Shadow.Status == "HOLD":
		fmt.Fprintln(out, "The campaign stopped during the shadow checks. Later checks remain deferred.")
	case f.Shadow.Status != f.Selected:
		fmt.Fprintf(out, "Decision changed after the shadow checks from %s to %s.\n", f.Shadow.Status, f.Selected)
	case len(f.Later) != 0:
		fmt.Fprintf(out, "Both decisions were %s with additional non-PASS evidence.\n", f.Selected)
	default:
		fmt.Fprintf(out, "Shadow and selected decisions agree at %s.\n", f.Selected)
	}
	for _, reason := range f.Later {
		fmt.Fprintln(out, "  After shadow checks  ", reason)
	}
	if c.Maintenance != nil {
		for _, t := range c.Maintenance.Targets {
			result, ok := f.Targets[t.Name]
			if !ok {
				continue
			}
			early, final := "n/a", "pending"
			if result.Routine != nil {
				early = result.Routine.Status
			}
			if result.Selected != "" {
				final = result.Selected
			}
			fmt.Fprintf(out, "  %-25s routine %s, selected %s, full comparison %t\n", t.Name, early, final, result.Full)
			for _, finding := range result.Later {
				fmt.Fprintln(out, "    After routine checks ", finding)
			}
		}
	}
}

func (c *campaign) printStatus(out io.Writer, d decision, verbose bool) {
	var active, followups time.Duration
	discarded := d.Discarded
	repeatGroup := -1
	var finish time.Time
	for i, a := range c.book.Attempts {
		if a.Finished.IsZero() {
			fmt.Fprintf(out, "Current or unfinished attempt %s  %s\n", a.Task, c.attemptDir(i))
			if d.Status == "RUNNING" {
				finish = time.Now()
				active += finish.Sub(a.Started)
				fmt.Fprintf(out, "In progress for %s\n", finish.Sub(a.Started).Round(time.Second))
			}
			continue
		}
		if verbose {
			a.print(out)
		}
		finish = a.Finished
		active += a.Finished.Sub(a.Started)
		if a.Result.Interrupted {
			discarded += a.Finished.Sub(a.Started)
		}
		if a.Task.Suite == "enumerate" || a.Task.Group == repeatGroup {
			followups += a.Finished.Sub(a.Started)
		}
		if a.Task.Suite == "perf" && a.Result.Comparison != nil && a.Result.Comparison.Noisy {
			repeatGroup = a.Task.Group
		}
	}
	fmt.Fprintf(out, "%s   %d/%d groups finished. Active %s, diagnostic follow-ups %s, interrupted work %s.\n", d.Status, d.Done, len(c.Groups), active.Round(time.Second), followups.Round(time.Second), discarded.Round(time.Second))
	if !finish.IsZero() {
		fmt.Fprintf(out, "Elapsed %s\n", finish.Sub(c.book.Started).Round(time.Second))
		if d.Findings != nil {
			c.printDecisions(out, d.Findings)
		} else if c.Schema == legacySchema && (d.Status == "HOLD" || d.Status == "BLOCKED" || d.Status == "REVIEW" || d.Status == "COMPLETE") {
			fmt.Fprintf(out, "First decision after %s of active checks. No further research scheduled.\n", active.Round(time.Second))
		}
	}
	for _, msg := range d.Retained {
		fmt.Fprintln(out, msg)
	}
	if d.Reason != "" {
		fmt.Fprintln(out, d.Reason)
	}
	if d.Next != nil {
		fmt.Fprintln(out, "Next", d.Next.String())
	}
	if d.Done < len(c.Groups) {
		label := "Pending"
		if d.Status == "HOLD" {
			label = "Deferred"
		} else if d.Status == "BLOCKED" || d.Status == "INCOMPLETE" {
			label = "Unfinished or deferred"
		}
		fmt.Fprint(out, label)
		for _, g := range c.Groups[d.Done:] {
			fmt.Fprint(out, "  ", g.String())
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out, "Full source acceptance remains open. No deployment action taken.")
}
