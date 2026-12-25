// Command llama-campaign coordinates bounded maintainer checks against two
// prepared builds. It never installs content, builds images or deploys a pin.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"reflect"
	"syscall"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/project"
)

const usage = `Usage: llama-campaign scope --spec FILE
       llama-campaign plan --spec FILE [--extend build/CAMPAIGN]
       llama-campaign run --spec FILE --out build/NEW
       llama-campaign status build/CAMPAIGN
       llama-campaign resume [--spec EXPANDED_FILE] build/CAMPAIGN
       llama-campaign handoff --out build/NEW build/CAMPAIGN

scope   Estimate model coverage and rotation offline, without images or installed weights.
plan    Preview a new or expanded specification without starting workloads.
run     Freeze inputs and run the paired checks on the selected idle gfx1151 device.
status  Inspect progress and verify recorded evidence offline.
resume  Revalidate and continue, or add checks to a completed campaign with --spec.
handoff Save a private outcome record and propose rotation only for COMPLETE or REVIEW.

Only run and resume start gateways and perform inference. See tools/llama-acceptance/runner.md.
`

func run(ctx context.Context, args []string, root, exe string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 1, errors.New(usage)
	}
	op := args[0]
	switch op {
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0, nil
	case "scope", "plan", "run", "status", "resume", "handoff":
	default:
		return 1, fmt.Errorf("unknown operation %q\n%s", op, usage)
	}
	set := flag.NewFlagSet(op, flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprint(stderr, usage) }
	var file, out, from string
	if op != "status" && op != "handoff" {
		set.StringVar(&file, "spec", "", "reviewed private JSON specification")
	}
	if op == "plan" {
		set.StringVar(&from, "extend", "", "preview additional checks for a finished campaign")
	}
	if op == "run" || op == "handoff" {
		set.StringVar(&out, "out", "", "fresh private output directory under build/")
	}
	if err := set.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 1, err
	}
	empty := false
	set.Visit(func(f *flag.Flag) { empty = empty || f.Value.String() == "" })
	if empty {
		return 1, errors.New(usage)
	}
	c := campaign{root: root}
	var err error
	if op == "scope" || op == "plan" || op == "run" {
		if file == "" || set.NArg() != 0 || op == "run" && out == "" {
			return 1, errors.New(usage)
		}
		if from != "" {
			out = from
		}
	} else {
		if set.NArg() != 1 {
			return 1, errors.New(usage)
		}
		if op == "handoff" {
			if out == "" {
				return 1, errors.New(usage)
			}
			return handoff(root, set.Arg(0), out, stdout)
		}
		out = set.Arg(0)
	}
	var review spec
	if file != "" {
		if err := readRecord(file, &review); err != nil {
			return 1, err
		}
	}
	if op == "scope" {
		p, err := scope(root, review, estimateOnly)
		if err != nil {
			return 1, err
		}
		fmt.Fprintln(stdout, "Offline estimate on gfx1151. No build, device or installation checks.")
		fmt.Fprintln(stdout, review.Review)
		p.printGroups(stdout, 0)
		return 0, nil
	}
	if op == "run" || op == "plan" && from == "" {
		c.plan, err = prepare(ctx, root, exe, review)
		if err != nil {
			return 1, err
		}
		c.plan.print(stdout, 0)
		if op == "plan" {
			return 0, nil
		}
	}
	c.dir, err = campaignDir(root, out, op == "run")
	if err != nil {
		return 1, err
	}
	if op != "status" {
		lock, err := lockDir(c.dir)
		if err != nil {
			return 1, err
		}
		defer lock.Close()
	}
	if op == "run" {
		if err := c.create(ctx, exe); err != nil {
			return 1, err
		}
	} else {
		if err := c.load(); err != nil {
			return 1, err
		}
		if op == "status" {
			d, err := c.next(c.book.Attempts, c.book.Epoch)
			if err != nil {
				return 1, err
			}
			if d.Status == "INCOMPLETE" {
				lock, err := lockDir(c.dir)
				if err != nil {
					d.Status = "RUNNING"
					d.Reason = ""
				} else {
					lock.Close()
					d.Status = "BLOCKED"
				}
			}
			c.printStatus(stdout, d, true)
			return 0, nil
		}
		if file == "" {
			c.book.Epoch++
			d, err := c.next(c.book.Attempts, c.book.Epoch)
			if err != nil {
				return 1, err
			}
			if d.Next == nil {
				c.printStatus(stdout, d, false)
				return decisionCode(d), nil
			}
			review = c.Spec
		}
		if c.Schema != planSchema {
			return 1, fmt.Errorf("legacy campaign is read-only. Use the original tools to resume it")
		}
		current, err := prepare(ctx, root, exe, review)
		if err != nil {
			return 1, err
		}
		for _, letter := range []string{"A", "B"} {
			if err := c.checkCopies(letter); err != nil {
				return 1, err
			}
		}
		if file != "" {
			completed := len(c.Groups)
			if err := c.extend(current); err != nil {
				return 1, err
			}
			c.plan.print(stdout, completed)
			if op == "plan" {
				return 0, nil
			}
			c.book.Epoch++
			if err := c.save(atomicfile.ReplaceRegular); err != nil {
				return 1, err
			}
		} else if !reflect.DeepEqual(current, c.latest()) {
			return 1, fmt.Errorf("campaign inputs, tools, host or boot changed. Start a new campaign")
		}
	}
	fmt.Fprintln(stdout, "Campaign", c.dir)
	d, err := c.advance(ctx, driver{c.checkInputs, c.execute}, stdout)
	if err != nil {
		return 1, err
	}
	c.printStatus(stdout, d, false)
	return decisionCode(d), nil
}

func decisionCode(d decision) int {
	switch d.Status {
	case "COMPLETE":
		return 0
	case "HOLD", "REVIEW":
		return 2
	case "PAUSED":
		return 130
	default:
		return 1
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	root, err := project.Root()
	exe, exeErr := os.Executable()
	err = errors.Join(err, exeErr)
	code := 1
	if err == nil {
		code, err = run(ctx, os.Args[1:], root, exe, os.Stdout, os.Stderr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "llama-campaign:", err)
	}
	if ctx.Err() != nil {
		code = 130
	}
	stop()
	os.Exit(code)
}
