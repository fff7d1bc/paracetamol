// Command engine-smoke screens a running Paracetamol gateway for gross engine
// faults in a few minutes. It reads one gateway, starts no backend, installs
// nothing, and is not a substitute for the tracked acceptance suite.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const toolVersion = "paracetamol.engine-smoke.v1"

const helpText = `engine-smoke — fail-fast screening for one running Paracetamol gateway

Usage:
  engine-smoke run [OPTIONS]
  engine-smoke list
  engine-smoke help

Run options:
  --gateway URL             OpenAI base URL of the running gateway (required),
                            for example http://127.0.0.1:7455/v1
  --model ID                exact served model ID to screen (required)
  --route mtp|dflash2|off   expected speculative route (required)
  --out DIR                 new output directory for evidence (required)
  --grader-image IMAGE      CPU-only Go sandbox image for the coding case
                            (required unless the case is listed)
  --api-key-file PATH       gateway Bearer key file
  --podman PATH             podman executable (default "podman")
  --timeout DURATION        whole-suite budget after warmup (default 3m)
  --warmup DURATION         lazy backend readiness budget (default 20m; 0
                            disables the warmup request)
  --effort LEVEL            native thinking effort for the literal, tool and
                            coding cases (low, medium, high, xhigh; default
                            medium)
  --allow-unobservable-speculation
                            accept a route whose draft counters the gateway
                            does not expose at all
  --list                    print the cases and exit without any request

The tool is read-only: it never starts, stops, installs, or verifies content.
Exit status is 0 only when every case passes, 1 on a case failure, and 2 on
usage error. Output is written only below --out and is refused if it exists.

Examples:
  engine-smoke list
  engine-smoke run --gateway http://127.0.0.1:7455/v1 \
    --model unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2 \
    --route dflash2 --grader-image localhost/paracetamol-experiment:llama-grader-v2 \
    --out build/engine-smoke-20261124-dflash2
`

const (
	exitPass  = 0
	exitFail  = 1
	exitUsage = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, helpText)
		return exitUsage
	}
	switch args[0] {
	case "run":
		status, err := runCommand(args[1:], stdout, stderr)
		if err != nil {
			fmt.Fprintf(stderr, "engine-smoke: %v\n", err)
			if errors.Is(err, errUsage) {
				return exitUsage
			}
			if status == exitPass {
				return exitFail
			}
		}
		return status
	case "list":
		for _, definition := range caseDefinitions {
			fmt.Fprintf(stdout, "%-12s %4.0fs  %s\n", definition.name, definition.budget.Seconds(), definition.summary)
		}
		return exitPass
	case "help", "-h", "--help":
		fmt.Fprint(stdout, helpText)
		return exitPass
	default:
		fmt.Fprintf(stderr, "engine-smoke: unknown command %q\n\n%s", args[0], helpText)
		return exitUsage
	}
}

var errUsage = errors.New("invalid usage")

func runCommand(args []string, stdout, stderr io.Writer) (int, error) {
	set := flag.NewFlagSet("run", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	var options options
	set.StringVar(&options.gateway, "gateway", "", "OpenAI base URL of the running gateway")
	set.StringVar(&options.model, "model", "", "exact served model ID")
	set.StringVar(&options.route, "route", "", "expected speculative route")
	set.StringVar(&options.out, "out", "", "new output directory")
	set.StringVar(&options.graderImage, "grader-image", "", "CPU-only Go sandbox image")
	set.StringVar(&options.apiKeyFile, "api-key-file", "", "gateway Bearer key file")
	set.StringVar(&options.podman, "podman", "podman", "podman executable")
	set.DurationVar(&options.timeout, "timeout", 3*time.Minute, "whole-suite budget")
	set.DurationVar(&options.warmup, "warmup", 20*time.Minute, "backend readiness budget before the cases; 0 disables")
	set.StringVar(&options.effort, "effort", "medium", "native thinking effort for literal, tool and coding cases")
	set.BoolVar(&options.allowUnobservable, "allow-unobservable-speculation", false, "accept a route without draft counters")
	list := set.Bool("list", false, "print the cases and exit")
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, helpText)
			return exitPass, nil
		}
		return exitUsage, fmt.Errorf("%w: %v", errUsage, err)
	}
	if set.NArg() != 0 {
		return exitUsage, fmt.Errorf("%w: unexpected argument %q", errUsage, set.Arg(0))
	}
	if *list {
		for _, definition := range caseDefinitions {
			fmt.Fprintf(stdout, "%-12s %4.0fs  %s\n", definition.name, definition.budget.Seconds(), definition.summary)
		}
		return exitPass, nil
	}
	if err := options.validate(); err != nil {
		return exitUsage, fmt.Errorf("%w: %v", errUsage, err)
	}
	if options.apiKeyFile != "" {
		key, err := readKey(options.apiKeyFile)
		if err != nil {
			return exitUsage, err
		}
		options.apiKey = key
	}
	report, err := execute(globalContext(), options, stderr)
	if err != nil {
		return exitFail, err
	}
	fmt.Fprintf(stdout, "%s %s/%s in %.1fs\n", report.statusLabel(), options.model, options.route, report.Duration)
	for _, result := range report.Cases {
		fmt.Fprintf(stdout, "  %-13s %-12s %6.1fs  %s\n", result.Name, result.Status, result.Duration, result.Detail)
	}
	if report.statusLabel() != "PASS" {
		return exitFail, nil
	}
	return exitPass, nil
}

func (options *options) validate() error {
	var missing []string
	for name, value := range map[string]string{
		"--gateway":      options.gateway,
		"--model":        options.model,
		"--route":        options.route,
		"--out":          options.out,
		"--grader-image": options.graderImage,
	} {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required option(s): %s", strings.Join(sortStrings(missing), ", "))
	}
	if options.route != routeMTP && options.route != routeDFlash2 && options.route != routeOff {
		return fmt.Errorf("--route must be %s, %s, or %s", routeMTP, routeDFlash2, routeOff)
	}
	if options.timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	switch options.effort {
	case "low", "medium", "high", "xhigh":
	default:
		return errors.New("--effort must be low, medium, high, or xhigh")
	}
	if strings.TrimSpace(options.podman) == "" {
		return errors.New("--podman must name an executable")
	}
	return nil
}

func readKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read API key file: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", errors.New("API key file is empty")
	}
	return key, nil
}

func sortStrings(values []string) []string {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
	return values
}
