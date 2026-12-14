package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The sandbox mirrors the tracked acceptance grading recipe: a pinned CPU-only
// image, no network, no capabilities, read-only root, one read-only source
// mount and a tmpfs for the Go build cache. Generated code is never compiled or
// executed on the host.
const (
	sandboxBudget    = 60 * time.Second
	sandboxMountPath = "/src"
)

var oracleFailure = regexp.MustCompile(`^case [0-9]+ `)

var imageIDPattern = regexp.MustCompile(`^(sha256:)?[0-9a-f]{64}$`)

type gradeOptions struct {
	Podman string
	Image  string
	Dir    string
}

type gradeResult struct {
	Passed  bool
	Detail  string
	Failure string
}

type sandboxExecutor func(ctx context.Context, args []string) (stdout, stderr []byte, err error)

func gradeSolution(ctx context.Context, options gradeOptions, code string) (gradeResult, error) {
	return gradeSolutionWith(ctx, options, code, func(ctx context.Context, args []string) ([]byte, []byte, error) {
		executable := options.Podman
		if executable == "" {
			executable = "podman"
		}
		return runSandbox(ctx, executable, args)
	})
}

func gradeSolutionWith(ctx context.Context, options gradeOptions, code string, execute sandboxExecutor) (gradeResult, error) {
	if !imageIDPattern.MatchString(options.Image) {
		return gradeResult{}, errors.New("--grader-image must be a full immutable local sha256 image ID, not a tag")
	}
	if len(code) == 0 || len(code) > 256<<10 {
		return gradeResult{}, errors.New("candidate code must contain 1..262144 bytes")
	}
	workdir := filepath.Join(options.Dir, "sandbox")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		return gradeResult{}, err
	}
	files := map[string][]byte{
		"solution.go": []byte(code + "\n"),
		"harness.go":  []byte(codingHarness),
		"go.mod":      []byte(codingModule),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(workdir, name), data, 0o600); err != nil {
			return gradeResult{}, err
		}
	}
	args := sandboxArgs(options.Image, workdir)
	manifest, err := json.MarshalIndent(map[string]any{"args": args, "budget": sandboxBudget.String(), "mount": workdir}, "", "  ")
	if err != nil {
		return gradeResult{}, err
	}
	if err := os.WriteFile(filepath.Join(workdir, "sandbox.json"), append(manifest, '\n'), 0o600); err != nil {
		return gradeResult{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, sandboxBudget)
	defer cancel()
	stdout, stderr, runErr := execute(runCtx, args)
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return gradeResult{}, fmt.Errorf("grading sandbox exceeded %s", sandboxBudget)
	}
	if runCtx.Err() != nil {
		return gradeResult{}, fmt.Errorf("grading sandbox interrupted: %w", runCtx.Err())
	}
	var exit interface{ ExitCode() int }
	if errors.As(runErr, &exit) && (exit.ExitCode() == 125 || exit.ExitCode() == 126 || exit.ExitCode() == 127) {
		return gradeResult{}, fmt.Errorf("grading sandbox setup failed: %w: %s", runErr, clip(string(stderr), 400))
	}
	var executable *exec.Error
	var path *os.PathError
	if errors.As(runErr, &executable) || errors.As(runErr, &path) {
		return gradeResult{}, fmt.Errorf("cannot launch grading sandbox: %w", runErr)
	}
	detail := strings.TrimSpace(string(stdout))
	if detail == "" {
		detail = strings.TrimSpace(string(stderr))
	}
	if !strings.Contains(string(stdout), oracleSentinel) {
		reason := "generated code did not pass the tracked oracle"
		if runErr != nil && looksLikeCompileFailure(string(stderr)) {
			reason = "generated code does not compile"
		}
		failure := "infrastructure"
		// Missing output or an unrecognized executor failure cannot prove bad
		// generated code. Keep the existing grade detail while classifying it.
		if looksLikeCompileFailure(string(stderr)) || oracleFailure.Match(stdout) || strings.Contains(string(stderr), "panic: runtime error:") {
			failure = "answer"
		}
		if failure == "infrastructure" && runErr != nil {
			return gradeResult{}, fmt.Errorf("grading sandbox failed without a confirmed candidate verdict: %w: %s", runErr, clip(detail, 400))
		}
		return gradeResult{Passed: false, Detail: reason + ": " + clip(detail, 400), Failure: failure}, nil
	}
	if runErr != nil {
		return gradeResult{}, fmt.Errorf("grading sandbox failed after the oracle passed: %w", runErr)
	}
	return gradeResult{Passed: true, Detail: "oracle passed"}, nil
}

func runSandbox(ctx context.Context, executable string, args []string) ([]byte, []byte, error) {
	var stdout, stderr strings.Builder
	command := exec.CommandContext(ctx, executable, args...)
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	return []byte(stdout.String()), []byte(stderr.String()), err
}

// sandboxArgs keeps every confinement flag in one place so tests can prove the
// harness cannot reach the network, the host root, or extra devices.
func sandboxArgs(image, workdir string) []string {
	return []string{
		"run", "--rm", "--pull=never",
		"--network=none", "--read-only", "--read-only-tmpfs=false",
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--userns=keep-id:uid=65532,gid=65532", "--user=65532:65532",
		"--memory=2g", "--memory-swap=2g", "--cpus=2", "--pids-limit=128",
		"--log-driver=none",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=512m,mode=1777",
		"--volume", workdir + ":" + sandboxMountPath + ":ro,Z",
		"--workdir", sandboxMountPath,
		"--env=GOMAXPROCS=2", "--env=GOTOOLCHAIN=local", "--env=GOPROXY=off",
		"--env=GOSUMDB=off", "--env=GOTELEMETRY=off", "--env=CGO_ENABLED=0",
		"--entrypoint=/bin/sh", image,
		"-eu", "-c", "go build -trimpath -o /tmp/prog . && /tmp/prog",
	}
}

func looksLikeCompileFailure(stderr string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.Contains(line, ".go:") && (strings.Contains(line, "syntax error") ||
			strings.Contains(line, "undefined:") || strings.Contains(line, "declared and not used") ||
			strings.Contains(line, "cannot use") || strings.Contains(line, "imported and not used") ||
			strings.Contains(line, "redeclared") || strings.Contains(line, "expected")) {
			return true
		}
	}
	return false
}
