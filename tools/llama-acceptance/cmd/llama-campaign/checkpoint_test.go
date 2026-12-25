package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/contract"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) *campaign {
	t.Helper()
	root := t.TempDir()
	dir, err := campaignDir(root, "build/paired", true)
	if err != nil {
		t.Fatal(err)
	}
	s := spec{Review: "fixture", Risks: []string{"normal"}, Baseline: build{Checkout: root}, Candidate: build{Checkout: root}}
	c := &campaign{root: root, dir: dir, plan: testPlan(t, s)}
	file := filepath.Join(dir, "plan.json")
	if err := atomicfile.JSON(file, c.plan, 0600, atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	hash, err := digest(file)
	if err != nil {
		t.Fatal(err)
	}
	c.book = journal{ID: strings.Repeat("a", 32), PlanSHA: hash, Started: time.Now().UTC(), Epoch: 1}
	for _, role := range []string{"A", "B"} {
		if err := os.Mkdir(c.work(c.book.ID, role), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.save(atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	return c
}

func fakeDriver(t *testing.T, execute func(task) outcome) driver {
	return driver{
		check: func(context.Context, task) error { return nil },
		execute: func(_ context.Context, k task, dir string) outcome {
			put(t, filepath.Join(dir, "raw"), k.String())
			return execute(k)
		},
	}
}

func TestInterruptedSuiteResumesOnlyAtVerifiedBoundary(t *testing.T) {
	c := fixture(t)
	ctx := context.Background()
	d, err := c.advance(ctx, fakeDriver(t, func(k task) outcome {
		if k.Suite == "lifecycle" && k.Arm == "B" {
			return outcome{Status: contract.Blocked, Interrupted: true}
		}
		return success(k)
	}), io.Discard)
	if err != nil || d.Status != "PAUSED" {
		t.Fatal(d, err)
	}
	count := len(c.book.Attempts)
	restored := campaign{root: c.root, dir: c.dir}
	if err := restored.load(); err != nil {
		t.Fatal(err)
	}
	restored.book.Epoch++
	var calls []task
	d, err = restored.advance(ctx, fakeDriver(t, func(k task) outcome {
		calls = append(calls, k)
		return success(k)
	}), io.Discard)
	if err != nil || d.Status != "COMPLETE" || calls[0].String() != "plain/lifecycle B" {
		t.Fatal(d, err, calls)
	}
	if !restored.book.Attempts[count-1].Result.Interrupted || !strings.Contains(restored.attemptDir(count-1), "-B/") {
		t.Fatal("interrupted evidence lost")
	}
	if err := restored.load(); err != nil {
		t.Fatal(err)
	}
	d, err = restored.advance(ctx, fakeDriver(t, func(k task) outcome { t.Fatal("reran completed work"); return outcome{} }), io.Discard)
	if err != nil || d.Status != "COMPLETE" {
		t.Fatal(err, d)
	}
}

func TestBlockedFailureStopsImmediatelyAndStatusIsOffline(t *testing.T) {
	c := fixture(t)
	d, err := c.advance(context.Background(), fakeDriver(t, func(k task) outcome {
		return outcome{Status: contract.Blocked, Error: "cleanup could not be verified"}
	}), io.Discard)
	if err != nil || d.Status != "BLOCKED" || len(c.book.Attempts) != 1 {
		t.Fatal(err, d)
	}
	var buf bytes.Buffer
	before, err := digest(filepath.Join(c.dir, "progress.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"status", "resume"} {
		code, err := run(context.Background(), []string{op, c.dir}, c.root, "missing", &buf, &buf)
		if err != nil || code != map[string]int{"status": 0, "resume": 1}[op] || !strings.Contains(buf.String(), "cleanup could not be verified") {
			t.Fatal(op, code, err, buf.String())
		}
	}
	if after, err := digest(filepath.Join(c.dir, "progress.json")); err != nil || before != after {
		t.Fatal("offline inspection changed checkpoint", err)
	}
}

func TestEvidenceDriftAndInterruptedPublication(t *testing.T) {
	for _, kind := range []string{"byte change", "symlink", "added", "missing", "plan", "edited result", "replaced directory"} {
		t.Run(kind, func(t *testing.T) {
			c := fixture(t)
			_, err := c.advance(context.Background(), fakeDriver(t, func(k task) outcome {
				return outcome{Status: contract.Blocked, Error: "guard"}
			}), io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			dir := c.attemptDir(0)
			raw := filepath.Join(dir, "raw")
			switch kind {
			case "byte change":
				put(t, raw, "plain/smoke B")
			case "added":
				put(t, filepath.Join(dir, "new"), "extra")
			case "missing":
				err = os.Remove(raw)
			case "symlink":
				target := filepath.Join(c.root, "separate")
				if err := os.Rename(raw, target); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(target, raw)
			case "replaced directory":
				if err := os.Rename(dir, dir+"-moved"); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(dir+"-moved", dir)
			case "plan":
				put(t, filepath.Join(c.dir, "plan.json"), "{}")
			case "edited result":
				c.book.Attempts[0].Result = success(task{})
				err = c.save(atomicfile.ReplaceRegular)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := c.load(); err == nil {
				t.Fatal("accepted altered evidence")
			}
		})
	}
	c := fixture(t)
	c.book.Attempts = []attempt{{Task: task{Preset: "plain", Suite: "smoke", Arm: "A"}, Started: time.Now(), Epoch: 1}}
	if err := c.save(atomicfile.ReplaceRegular); err != nil {
		t.Fatal(err)
	}
	if err := c.load(); err != nil {
		t.Fatal(err)
	}
	d, err := c.next(c.book.Attempts, 2)
	if d.Status != "INCOMPLETE" || err != nil || d.Next != nil {
		t.Fatal("silently reused unknown launch", d, err)
	}
}

func TestCampaignOutputReservation(t *testing.T) {
	c := fixture(t)
	for _, path := range []string{"build/paired", "build", "build/../outside", filepath.Join(c.root, "archive", "unowned")} {
		if _, err := campaignDir(c.root, path, true); err == nil {
			t.Fatal("unsafe or reused output", path)
		}
	}
	first, err := lockDir(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if second, err := lockDir(c.dir); err == nil {
		second.Close()
		t.Fatal("duplicate writer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = c.advance(ctx, fakeDriver(t, func(k task) outcome { t.Fatal("ran after cancellation"); return outcome{} }), io.Discard)
	if !errors.Is(err, context.Canceled) || len(c.book.Attempts) != 0 {
		t.Fatal(err)
	}
}

func TestUsageAndPlanFailureAreReadOnly(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "input.json")
	put(t, path, `{"unexpected":true}`)
	for _, args := range [][]string{
		{}, {"plan"}, {"run", "--spec", path}, {"status"}, {"resume", "unknown"},
		{"plan", "--spec", path}, {"perform"}, {"run", "--spec", path, "--out", "build/never"},
		{"plan", "--extend", "build/campaign"}, {"plan", "--spec", path, "--extend", ""},
		{"run", "--spec", path, "--extend", "build/campaign"}, {"status", "--spec", path, "build/campaign"},
		{"resume", "--spec", path}, {"resume", "--spec", "", "build/campaign"},
	} {
		if code, err := run(context.Background(), args, root, "missing", io.Discard, io.Discard); err == nil || code == 0 {
			t.Fatal(args)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "build")); !os.IsNotExist(err) {
		t.Fatal("created output on invalid plan")
	}
	var buf bytes.Buffer
	if code, err := run(context.Background(), []string{"--help"}, root, "missing", &buf, io.Discard); code != 0 || err != nil || !strings.Contains(buf.String(), "resume") {
		t.Fatal(code, err)
	}
}
