package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"paracetamol/tools/llama-acceptance/internal/guard"
)

// Run this one test as the retained direct child, with an explicit argument
// after --. The parent test never signals a process ID read from a file.
func TestCheckerChild(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--campaign-child" {
		return
	}
	exit, err := strconv.Atoi(os.Args[len(os.Args)-1])
	if err != nil {
		t.Fatal(err)
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Println("ready")
	select {
	case <-signalCtx.Done():
		if !guard.Interrupted(signalCtx, errors.Join(context.Cause(signalCtx), context.Canceled)) {
			os.Exit(3)
		}
		fmt.Println("flushed")
		os.Exit(exit)
	case <-time.After(10 * time.Second):
		os.Exit(3)
	}
}

func TestInterruptedChildDrainsBeforeCheckpoint(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, exit := range []int{130, 2} {
		dir := t.TempDir()
		path := filepath.Join(dir, "checker.out")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan struct{})
		var code int
		var runErr error
		go func() {
			defer close(done)
			code, runErr = invoke(ctx, dir, exe, path, "-test.run=^TestCheckerChild$", "--", "--campaign-child", strconv.Itoa(exit))
		}()
		deadline := time.After(10 * time.Second)
		tick := time.NewTicker(5 * time.Millisecond)
	wait:
		for {
			select {
			case <-deadline:
				t.Fatal("child did not start")
			case <-done:
				t.Fatal("exited before signal", code, runErr)
			case <-tick.C:
				if data, err := os.ReadFile(path); err == nil && string(data) == "ready\n" {
					break wait
				}
			}
		}
		tick.Stop()
		cancel()
		<-done
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "ready\nflushed\n" || code != exit {
			t.Fatalf("unflushed evidence %q exit %d %v %v", data, code, err, runErr)
		}
		if errors.Is(runErr, context.Canceled) != (exit == 130) {
			t.Fatal("canceled preflight/compare must pause; completed FAIL must survive", exit, runErr)
		}
	}
}

func TestCheckedArguments(t *testing.T) {
	tolerance := 7.5
	s := spec{CodingGrader: "pinned", PrefillPercent: &tolerance}
	tests := map[string][]string{
		"prefill":     {"--prefill-regression-percent", "7.5", "--suite", "prefill"},
		"perf":        {"--perf-regression-percent", "5", "--suite", "perf"},
		"perf-smoke":  {"--suite", "perf-smoke"},
		"prefill-32k": {"--suite", "prefill-32k"},
		"coding":      {"--grader-image", "pinned", "--suite", "coding"},
		"short":       {"--suite", "short"},
		"enumerate":   {"--diagnostic-continue", "--suite", "short"},
	}
	for suite, extra := range tests {
		live := []string{"--model", "a b"}
		want := append([]string{"check", "--model", "a b"}, extra...)
		want = append(want, "--out", "build/a b")
		if got := s.checkArgs(live, suite, "build/a b"); !slices.Equal(got, want) {
			t.Fatalf("%s flags %q", suite, got)
		}
	}
}
