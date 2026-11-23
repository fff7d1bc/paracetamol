package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paracetamol/internal/catalog"
	"paracetamol/internal/config"
	"paracetamol/internal/gateway"
	"paracetamol/internal/identity"
	"paracetamol/internal/process"
	"paracetamol/internal/storage"
	"paracetamol/internal/verification"
)

type commandRunner struct {
	commands []process.Command
	run      func(process.Command) process.Result
}

func (runner *commandRunner) Run(_ context.Context, command process.Command) (process.Result, error) {
	runner.commands = append(runner.commands, command)
	if runner.run != nil {
		return runner.run(command), nil
	}
	return process.Result{}, nil
}

func (*commandRunner) LookPath(name string) (string, error) {
	if name == "podman" {
		return "/usr/bin/podman", nil
	}
	return "", errors.New("missing")
}

func testApp(t *testing.T, runner process.Runner) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return &App{Context: context.Background(), Root: filepath.Join("/src", "paracetamol"), Environment: map[string]string{"HOME": t.TempDir()}, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Runner: runner}, &stdout, &stderr
}

func TestStopGatewayNeedsNoPodmanAndStopAllDrainsGatewayFirst(t *testing.T) {
	for _, target := range []string{"gateway", "all"} {
		t.Run(target, func(t *testing.T) {
			build := filepath.Join("..", "..", "build")
			if err := os.MkdirAll(build, 0o700); err != nil {
				t.Fatal(err)
			}
			root, err := os.MkdirTemp(build, "stop-")
			if err != nil {
				t.Fatal(err)
			}
			absolute, err := filepath.Abs(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(absolute) })
			runner := &commandRunner{run: func(command process.Command) process.Result {
				if len(command.Args) > 0 && command.Args[0] == "info" {
					return process.Result{Stdout: []byte("true\n")}
				}
				return process.Result{Status: 1}
			}}
			app, stdout, _ := testApp(t, runner)
			app.Environment["HOME"] = absolute
			app.Environment["XDG_RUNTIME_DIR"] = absolute
			control, err := gateway.StartLocalControl(app.Environment)
			if err != nil {
				t.Fatal(err)
			}
			defer control.Close()
			result := make(chan error, 1)
			go func() { result <- app.commandStop([]string{target}) }()
			select {
			case <-control.Requested():
			case <-time.After(5 * time.Second):
				t.Fatal("stop never reached gateway")
			}
			if len(runner.commands) != 0 {
				t.Fatalf("Podman ran before gateway drained: %#v", runner.commands)
			}
			control.Finish(nil)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stdout.String(), "Gateway stopped.") {
				t.Fatalf("missing gateway result: %s", stdout)
			}
			if target == "gateway" && len(runner.commands) != 0 {
				t.Fatalf("stop gateway contacted Podman: %#v", runner.commands)
			}
			if target == "all" && !strings.Contains(stdout.String(), "Container not present:") {
				t.Fatalf("stop all did not inspect application containers: %s", stdout)
			}
		})
	}
}

func TestBuildLlamaUsesOnlyItsDependencyClosure(t *testing.T) {
	runner := &commandRunner{run: func(command process.Command) process.Result {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return process.Result{Stdout: []byte("true\n")}
		}
		return process.Result{}
	}}
	app, stdout, _ := testApp(t, runner)
	if err := app.commandBuild([]string{"llama-cpp", "--no-cache"}); err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, command := range runner.commands {
		joined += strings.Join(command.Args, " ") + "\n"
	}
	if !strings.Contains(joined, "--target rocm-runtime") || !strings.Contains(joined, "--target llama-cpp") {
		t.Fatalf("missing closure:\n%s", joined)
	}
	for _, unwanted := range []string{"--target content-tools", "--target rocm-base", "--target comfyui", "--target dwarfstar"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("unexpected target %q:\n%s", unwanted, joined)
		}
	}
	if !strings.Contains(stdout.String(), "Build summary") {
		t.Fatalf("missing summary: %s", stdout.String())
	}
}

func TestBuildGufoUsesOnlyItsDependencyClosure(t *testing.T) {
	runner := &commandRunner{run: func(command process.Command) process.Result {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return process.Result{Stdout: []byte("true\n")}
		}
		return process.Result{}
	}}
	app, stdout, _ := testApp(t, runner)
	if err := app.commandBuild([]string{"gufo", "--no-cache"}); err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, command := range runner.commands {
		joined += strings.Join(command.Args, " ") + "\n"
	}
	if !strings.Contains(joined, "--target rocm-runtime") || !strings.Contains(joined, "--target gufo") {
		t.Fatalf("missing closure:\n%s", joined)
	}
	for _, unwanted := range []string{"--target rocm-base", "--target content-tools", "--target comfyui", "--target llama-cpp"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("unexpected target %q:\n%s", unwanted, joined)
		}
	}
	if !strings.Contains(stdout.String(), "Build summary") {
		t.Fatalf("missing summary: %s", stdout.String())
	}
}

func TestBuildAllContinuesAfterIndependentFailure(t *testing.T) {
	runner := &commandRunner{run: func(command process.Command) process.Result {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return process.Result{Stdout: []byte("true\n")}
		}
		if strings.Contains(strings.Join(command.Args, " "), "--target content-tools") {
			return process.Result{Status: 7}
		}
		return process.Result{}
	}}
	app, stdout, _ := testApp(t, runner)
	if err := app.commandBuild([]string{"all", "--no-cache"}); err == nil {
		t.Fatal("failed independent build returned success")
	}
	output := stdout.String()
	if !strings.Contains(output, "failed  content-tools") || !strings.Contains(output, "built   llama-cpp") || !strings.Contains(output, "built   comfyui") {
		t.Fatalf("incomplete partial-success summary:\n%s", output)
	}
}

func TestBuildRejectsUnknownTargetBeforeHostMutation(t *testing.T) {
	runner := &commandRunner{}
	app, _, _ := testApp(t, runner)
	if err := app.commandBuild([]string{"unknown"}); err == nil {
		t.Fatal("unknown target succeeded")
	}
	if len(runner.commands) != 0 {
		t.Fatalf("commands ran before validation: %#v", runner.commands)
	}
}

func TestCLIModesDoNotDefineServerFlags(t *testing.T) {
	app, _, _ := testApp(t, &commandRunner{})
	if err := app.runLlama("cli", []string{"--router"}); err == nil {
		t.Fatal("llama.cpp CLI accepted --router")
	}
}

func TestExplicitRuntimeSentinelsAreRejectedAsUserValues(t *testing.T) {
	app, _, _ := testApp(t, &commandRunner{})
	for _, test := range []struct {
		name string
		run  func() error
	}{
		{name: "llama context", run: func() error { return app.runLlama("server", []string{"--model", "missing.gguf", "--context", "-1"}) }},
		{name: "llama router limit", run: func() error { return app.runLlama("server", []string{"--router", "--models-max", "0"}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.run(); err == nil {
				t.Fatal("explicit internal sentinel succeeded")
			}
		})
	}
}

func TestMissingManagedComfyUIImageOffersCompleteSetupCommands(t *testing.T) {
	runner := &commandRunner{run: func(command process.Command) process.Result {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return process.Result{Stdout: []byte("true\n")}
		}
		return process.Result{Status: 1}
	}}
	app, _, _ := testApp(t, runner)
	application, _ := config.ApplicationByID("comfyui")
	err := app.startManaged(application, application.Image, nil, nil, "", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), identity.Command("build", "comfyui")) || !strings.Contains(err.Error(), identity.Command("content", "install", "comfyui", "image")) {
		t.Fatalf("missing-image guidance = %v", err)
	}
	err = app.startManaged(application, "localhost/custom:test", nil, nil, "", t.TempDir())
	if err == nil || strings.Contains(err.Error(), "Install content:") {
		t.Fatalf("custom-image guidance = %v", err)
	}
}

func TestLlamaServerPrintsItsShareableConfigurationCommand(t *testing.T) {
	dataRoot := t.TempDir()
	artifact := catalog.Artifact{ID: "model", Target: "llama-models", Destination: "test/model.gguf", Size: 1, SHA256: "0"}
	managed := catalog.Catalog{
		Artifacts:    map[string]catalog.Artifact{artifact.ID: artifact},
		Bundles:      map[string]catalog.Bundle{"bundle": {ID: "bundle", Application: "llama-cpp", Artifacts: []string{artifact.ID}}},
		LlamaPresets: map[string]catalog.LlamaPreset{"test": {ID: "test", Bundle: "bundle", Artifact: artifact.ID, Backends: []string{"vulkan"}, DefaultContext: 4096}},
	}
	path := filepath.Join((storage.Layout{Root: dataRoot}).LlamaModels(), artifact.Destination)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := verification.Load(dataRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Record(path, artifact.Size, artifact.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	app, stdout, _ := testApp(t, &commandRunner{})
	app.catalog = &managed
	if err := app.runLlama("server", []string{"--preset", "test", "--profile", "cpu", "--data-dir", dataRoot, "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	want := "Configuration: " + identity.Command("status", "llama-cpp", "--model", "test")
	if !strings.Contains(stdout.String(), want) {
		t.Fatalf("output lacks %q:\n%s", want, stdout.String())
	}
	for _, required := range []string{"Backend: vulkan (required by preset)", "PARACETAMOL_LLAMA_BACKEND=vulkan"} {
		if !strings.Contains(stdout.String(), required) {
			t.Fatalf("output lacks %q:\n%s", required, stdout.String())
		}
	}
	if err := app.runLlama("server", []string{"--preset", "test", "--backend", "rocm", "--profile", "cpu", "--data-dir", dataRoot, "--dry-run"}); err == nil || !strings.Contains(err.Error(), "does not support backend rocm") {
		t.Fatalf("explicit unsupported backend err=%v", err)
	}
	// Backend preference must also respect a profile-scoped restriction, not
	// only the model's global list. CPU dry runs need no host GPU topology.
	preset := managed.LlamaPresets["test"]
	preset.Backends = []string{"rocm", "vulkan"}
	preset.BackendProfiles = map[string][]string{"rocm": {"strix-halo"}}
	managed.LlamaPresets["test"] = preset
	stdout.Reset()
	if err := app.runLlama("server", []string{"--preset", "test", "--profile", "cpu", "--data-dir", dataRoot, "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "PARACETAMOL_LLAMA_BACKEND=vulkan") {
		t.Fatalf("lost compatible fallback: %s", stdout.String())
	}
	if err := app.runLlama("server", []string{"--preset", "test", "--backend", "rocm", "--profile", "cpu", "--data-dir", dataRoot, "--dry-run"}); err == nil || !strings.Contains(err.Error(), "on profile cpu") {
		t.Fatalf("explicit profile-incompatible backend err=%v", err)
	}
}

func TestProjectSourceIdentityHashesUntrackedContents(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "new.txt")
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &commandRunner{run: func(command process.Command) process.Result {
		joined := strings.Join(command.Args, " ")
		switch {
		case strings.Contains(joined, "--show-toplevel"):
			return process.Result{Stdout: []byte(root + "\n")}
		case strings.Contains(joined, "rev-parse"):
			return process.Result{Stdout: []byte(strings.Repeat("a", 40) + "\n")}
		case strings.Contains(joined, "ls-files"):
			return process.Result{Stdout: []byte("new.txt\x00")}
		default:
			return process.Result{}
		}
	}}
	app, _, _ := testApp(t, runner)
	app.Root = root
	first, err := app.projectSourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := app.projectSourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.Contains(first, "+dirty.") {
		t.Fatalf("identities did not bind content: %q %q", first, second)
	}
}

func TestProjectSourceIdentityAllowsTrackedOnlyDirtyTree(t *testing.T) {
	root := t.TempDir()
	runner := &commandRunner{run: func(command process.Command) process.Result {
		joined := strings.Join(command.Args, " ")
		switch {
		case strings.Contains(joined, "--show-toplevel"):
			return process.Result{Stdout: []byte(root + "\n")}
		case strings.Contains(joined, "rev-parse"):
			return process.Result{Stdout: []byte(strings.Repeat("a", 40) + "\n")}
		case strings.Contains(joined, "diff"):
			return process.Result{Stdout: []byte("tracked change\n")}
		case strings.Contains(joined, "ls-files"):
			return process.Result{}
		default:
			return process.Result{}
		}
	}}
	app, _, _ := testApp(t, runner)
	app.Root = root
	identity, err := app.projectSourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(identity, "+dirty.") {
		t.Fatalf("tracked-only dirty identity = %q", identity)
	}
}

func TestRunGufoRequiresServerMode(t *testing.T) {
	app, stdout, _ := testApp(t, &commandRunner{})
	if err := app.Dispatch([]string{"run", "gufo"}); err == nil || !strings.Contains(err.Error(), "choose gufo mode server") {
		t.Fatalf("missing mode guidance: %v", err)
	}
	if !strings.Contains(stdout.String(), "server") {
		t.Fatalf("missing server mode help: %s", stdout.String())
	}
	if err := app.Dispatch([]string{"run", "gufo", "cli"}); err == nil || !strings.Contains(err.Error(), "unknown gufo mode") {
		t.Fatalf("unsupported mode accepted: %v", err)
	}
}

func TestRequireNoOtherTextEngine(t *testing.T) {
	for _, test := range []struct {
		application string
		other       string
		name        string
	}{
		{"llama-cpp", "gufo", "paracetamol-gufo"},
		{"gufo", "llama-cpp", "paracetamol-llama-cpp"},
	} {
		runner := &commandRunner{run: func(command process.Command) process.Result {
			if len(command.Args) > 0 && command.Args[0] == "ps" {
				return process.Result{Stdout: []byte(test.name + "\n")}
			}
			return process.Result{}
		}}
		app, _, _ := testApp(t, runner)
		err := app.requireNoOtherTextEngine(test.application)
		if err == nil || !strings.Contains(err.Error(), test.other) || !strings.Contains(err.Error(), test.name) {
			t.Fatalf("%s: err=%v", test.application, err)
		}
	}
	runner := &commandRunner{}
	app, _, _ := testApp(t, runner)
	if err := app.requireNoOtherTextEngine("comfyui"); err != nil {
		t.Fatal(err)
	}
	if len(runner.commands) != 0 {
		t.Fatalf("non-text application ran Podman: %#v", runner.commands)
	}
}
