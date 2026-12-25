package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"

	"paracetamol/tools/internal/smokereport"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/guard"
	"paracetamol/tools/llama-acceptance/internal/report"
	"paracetamol/tools/llama-acceptance/internal/session"
)

// Keep the gateway alive until the checker has drained evidence and cleaned
// up its CPU sandbox. Interrupt the retained child, never a remembered PID.
func invoke(ctx context.Context, root, exe, stdout string, args ...string) (int, error) {
	env, err := session.Environment(os.Environ(), false)
	if err != nil {
		return -1, err
	}
	out, err := os.OpenFile(stdout, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return -1, err
	}
	defer out.Close()
	log, err := os.OpenFile(stdout+".stderr", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return -1, err
	}
	defer log.Close()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = root, env, out, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	err = cmd.Run()
	if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
		code := cmd.ProcessState.ExitCode()
		// Preflight and comparison can be interrupted before JSON publication.
		// A completed FAIL (exit 2) still needs to be loaded and preserved.
		if code == 130 && ctx.Err() != nil {
			return code, context.Cause(ctx)
		}
		return code, nil
	}
	if ctx.Err() != nil {
		return -1, context.Cause(ctx)
	}
	return -1, fmt.Errorf("checker failed to run: %w", err)
}

func (c *campaign) compare(ctx context.Context, t task, dir string) (outcome, error) {
	args := []string{"compare", "--json"}
	for _, idx := range t.Inputs {
		previous := c.book.Attempts[idx]
		if err := c.verifyAttempt(idx); err != nil {
			return outcome{}, err
		}
		role := "--baseline"
		if previous.Task.Arm == "B" {
			role = "--candidate"
		}
		args = append(args, role, filepath.Join(c.attemptDir(idx), "result"))
	}
	path := filepath.Join(dir, "comparison.json")
	code, err := invoke(ctx, c.Spec.Baseline.Checkout, filepath.Join(c.work(c.book.ID, "A"), checker), path, args...)
	if err != nil {
		return outcome{}, err
	}
	var comparison report.Comparison
	if err := readRecord(path, &comparison); err != nil {
		return outcome{}, err
	}
	status := contract.Status(comparison.Status)
	if comparison.Schema != report.ComparisonSchema || status == contract.Pass && code != 0 || status != contract.Pass && code != 2 {
		return outcome{}, fmt.Errorf("invalid comparison result (exit %d)", code)
	}
	result := outcome{Comparison: &comparison, Status: status}
	if status == contract.Blocked {
		return result, fmt.Errorf("comparison blocked: %v", comparison.Messages)
	}
	return result, nil
}

func (c *campaign) observe(ctx context.Context, t task, dir string, g *session.Gateway) (outcome, error) {
	b := c.Spec.arm(t.Arm)
	model := presets[t.Preset]
	if g.Inventory != c.Prepared[t.Arm].Inventory[t.Preset] {
		return outcome{}, fmt.Errorf("live inventory changed before warm-up")
	}
	bin := c.work(c.book.ID, t.Arm)
	resultDir := filepath.Join(dir, "result")
	var code int
	var err error
	if t.Suite == "smoke" {
		// Smoke owns both the cold warm-up and the first slot marker. Never
		// insert another inference between them or disable its seven-case budget.
		code, err = invoke(ctx, b.Checkout, filepath.Join(bin, smoke), filepath.Join(dir, "smoke.log"),
			"run", "--gateway", g.URL, "--api-key-file", g.KeyFile, "--model", model.Model, "--route", model.Route,
			"--effort", "xhigh", "--grader-image", c.Spec.SmokeGrader, "--out", resultDir)
	} else {
		err = g.Warm(ctx)
	}
	if err != nil {
		return outcome{}, err
	}
	if ctx.Err() != nil {
		return outcome{}, context.Cause(ctx)
	}
	container, err := g.Backend(ctx)
	if err != nil {
		return outcome{}, err
	}
	args := []string{"--gateway-url", g.URL, "--gateway-api-key-file", g.KeyFile, "--model", model.Model,
		"--image-id", b.ImageID, "--container-id", container, "--data-dir", c.Spec.DataDir}
	path := filepath.Join(dir, "preflight.json")
	kit := filepath.Join(bin, checker)
	rc, err := invoke(ctx, b.Checkout, kit, path, append([]string{"preflight", "--json"}, args...)...)
	if err != nil {
		return outcome{}, err
	}
	if rc != 0 {
		return outcome{}, fmt.Errorf("live preflight failed (exit %d), inspect %s.stderr", rc, path)
	}
	var pre report.Preflight
	if err := readRecord(path, &pre); err != nil {
		return outcome{}, err
	}
	var anchor string
	for _, a := range c.book.Attempts {
		if a.Task.Preset == t.Preset && a.Result.Preflight != nil {
			anchor = a.Result.Preflight.MatchSHA256
			break
		}
	}
	if err := c.validatePreflight(t, pre, g.Instance, container, anchor); err != nil {
		return outcome{}, err
	}
	if t.Suite == "smoke" {
		return readSmoke(resultDir, g.URL, pre, code)
	}
	if anchor == "" {
		return outcome{}, fmt.Errorf("no paired smoke anchor for %s", t.Preset)
	}
	code, err = invoke(ctx, b.Checkout, kit, filepath.Join(dir, "check.log"), c.Spec.checkArgs(args, t.Suite, resultDir)...)
	if err != nil {
		return outcome{}, err
	}
	return c.plan.readCheck(resultDir, t, pre, code)
}

func (s spec) checkArgs(live []string, suite, dir string) []string {
	args := append([]string{"check"}, live...)
	grader, prefill, perf := s.parameters(suite)
	if grader != "" {
		args = append(args, "--grader-image", grader)
	}
	if prefill >= 0 {
		args = append(args, "--prefill-regression-percent", strconv.FormatFloat(prefill, 'f', -1, 64))
	}
	if perf >= 0 {
		args = append(args, "--perf-regression-percent", strconv.FormatFloat(perf, 'f', -1, 64))
	}
	if suite == "enumerate" {
		suite = "short"
		args = append(args, "--diagnostic-continue")
	}
	return append(args, "--suite", suite, "--out", dir)
}

func (c *campaign) checkCopies(letter string) error {
	for _, name := range []string{checker, smoke} {
		sum, err := digest(filepath.Join(c.work(c.book.ID, letter), name))
		if err != nil || sum != c.Tools[name] {
			return fmt.Errorf("frozen %s copy for %s missing or changed", name, letter)
		}
	}
	return nil
}

func (c *campaign) checkInputs(ctx context.Context, t task) error {
	if t.Arm == "compare" {
		return c.checkCopies("A")
	}
	letter := t.Arm
	if err := c.checkCopies(letter); err != nil {
		return err
	}
	b := c.Spec.arm(letter)
	current, err := b.checkSource(ctx)
	if err != nil {
		return err
	}
	if err := current.inventory(b, c.plan); err != nil {
		return err
	}
	current.Evidence, err = b.prerequisites(c.root)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, c.Prepared[letter]) {
		return fmt.Errorf("prepared build, tools or inventory changed")
	}
	return nil
}

func (c *campaign) execute(ctx context.Context, t task, dir string) outcome {
	var result outcome
	var err error
	if t.Arm == "compare" {
		result, err = c.compare(ctx, t, dir)
	} else {
		b := c.Spec.arm(t.Arm)
		opts := session.Options{Root: b.Checkout, Controller: b.Controller, DataDir: c.Spec.DataDir, RenderNode: c.Spec.RenderNode,
			Port: c.Spec.Port, Model: presets[t.Preset].Model, Experimental: presets[t.Preset].Experimental, ImageID: b.ImageID, Dir: dir}
		var receipt session.Receipt
		receipt, err = session.WithGateway(ctx, opts, func(work context.Context, g *session.Gateway) error {
			var failure error
			result, failure = c.observe(work, t, dir, g)
			return failure
		})
		result.Gateway = &receipt
		if !receipt.Clean {
			err = errors.Join(err, fmt.Errorf("gateway cleanup could not be verified"))
		}
	}
	if err == nil {
		return result
	}
	if guard.Interrupted(ctx, err) {
		if result.Status != "" {
			return result
		}
		if err = interruptedEvidence(t.Suite, filepath.Join(dir, "result")); err == nil {
			return outcome{Interrupted: true, Status: contract.Blocked, Gateway: result.Gateway}
		}
	}
	result.Error = err.Error()
	if result.Status == "" {
		result.Status = contract.Blocked
	}
	return result
}

// A signal can arrive between scoring, publication and the live identity
// check. A new gateway cannot validate the previous process's verdict.
func interruptedEvidence(suite, dir string) error {
	switch suite {
	case "coding":
		if codingStarted(dir) {
			return fmt.Errorf("coding interrupted after model work began, retain first attempts for review")
		}
	case "smoke":
		if _, err := os.Lstat(filepath.Join(dir, "sandbox")); !os.IsNotExist(err) {
			return fmt.Errorf("smoke interrupted after grading began, retain first attempt for review")
		}
		var r smokereport.Report
		if err := readRecord(filepath.Join(dir, "result.json"), &r); err != nil && !os.IsNotExist(err) {
			return err
		}
		for _, c := range r.Cases {
			if c.Failure == "answer" || c.Name == "coding-short" && c.Status == "pass" {
				return fmt.Errorf("smoke interrupted after scoring %s, retain first attempt for review", c.Name)
			}
		}
	default:
		var r report.Summary
		if err := readRecord(filepath.Join(dir, "summary.json"), &r); err != nil && !os.IsNotExist(err) {
			return err
		}
		for _, c := range r.Cases {
			if c.Status == contract.Fail || c.Status == contract.Review {
				return fmt.Errorf("interrupted %s contains a scored %s on %s, retain for review", suite, c.Status, c.Name)
			}
		}
	}
	return nil
}

func codingStarted(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return !os.IsNotExist(err)
	}
	for _, f := range entries {
		if strings.HasSuffix(f.Name(), ".request.json") {
			return true
		}
	}
	return false
}
