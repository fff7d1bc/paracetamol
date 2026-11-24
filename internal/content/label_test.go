package content

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"paracetamol/internal/catalog"
	"paracetamol/internal/podman"
	"paracetamol/internal/process"
)

// recordingLabelRunner simulates an enforcing SELinux host and records every
// path the installer relabels before hashing.
type recordingLabelRunner struct {
	mu    sync.Mutex
	paths []string
}

func (runner *recordingLabelRunner) LookPath(name string) (string, error) {
	return "/usr/bin/" + name, nil
}

func (runner *recordingLabelRunner) Run(_ context.Context, command process.Command) (process.Result, error) {
	switch filepath.Base(command.Name) {
	case "podman":
		if len(command.Args) > 0 && command.Args[0] == "ps" {
			return process.Result{}, nil
		}
		return process.Result{}, fmt.Errorf("unexpected podman command %v", command.Args)
	case "getenforce":
		return process.Result{Stdout: []byte("Enforcing\n")}, nil
	case "chcon":
		runner.mu.Lock()
		defer runner.mu.Unlock()
		runner.paths = append(runner.paths, command.Args[len(command.Args)-1])
		return process.Result{}, nil
	default:
		return process.Result{}, fmt.Errorf("unexpected command %s", command.Name)
	}
}

func (runner *recordingLabelRunner) labeled() []string {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	return append([]string(nil), runner.paths...)
}

func TestInstallRelabelsManagedDirectoryChainForExistingContent(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "data")
	contents := []byte("small exact fixture")
	artifact := testArtifact(contents)
	destination := ArtifactPath(dataRoot, artifact)
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, contents, 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingLabelRunner{}
	if err := Install(InstallOptions{
		Context:     context.Background(),
		DataRoot:    dataRoot,
		Artifacts:   []catalog.Artifact{artifact},
		Environment: map[string]string{"XDG_RUNTIME_DIR": filepath.Join(t.TempDir(), "runtime")},
		Runner:      runner,
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dataRoot, "content", "llama-cpp", "models")
	labeled := runner.labeled()
	want := []string{
		destination,
		filepath.Dir(destination),
		root,
	}
	if len(labeled) != len(want) {
		t.Fatalf("relabeled paths = %v, want %v", labeled, want)
	}
	for index, path := range want {
		if labeled[index] != path {
			t.Fatalf("relabeled path %d = %q, want %q (all %v)", index, labeled[index], path, labeled)
		}
	}
	// Nothing above the managed root may be relabeled: those ancestors are the
	// container mount point and are never traversed inside it.
	for _, path := range labeled {
		if relative, err := filepath.Rel(root, path); err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
			t.Fatalf("relabeled path %q escapes the managed root %s", path, root)
		}
	}
	plan, err := Plan(dataRoot, []catalog.Artifact{artifact})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Ready != 1 {
		t.Fatalf("post-relabel receipt is immediately stale: ready = %d", plan.Ready)
	}
}

func TestInstallRelabelsDestinationChainForMirroredContent(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "data")
	mirror := filepath.Join(t.TempDir(), "mirror")
	if err := os.MkdirAll(mirror, 0o755); err != nil {
		t.Fatal(err)
	}
	contents := []byte("mirrored fixture")
	artifact := testArtifact(contents)
	if err := os.WriteFile(filepath.Join(mirror, "model.gguf"), contents, 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingLabelRunner{}
	if err := Install(InstallOptions{
		Context:     context.Background(),
		DataRoot:    dataRoot,
		Artifacts:   []catalog.Artifact{artifact},
		LocalMirror: mirror,
		Environment: map[string]string{"XDG_RUNTIME_DIR": filepath.Join(t.TempDir(), "runtime")},
		Runner:      runner,
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dataRoot, "content", "llama-cpp", "models")
	destination := ArtifactPath(dataRoot, artifact)
	for _, path := range []string{root, filepath.Join(root, "fixture")} {
		found := false
		for _, labeled := range runner.labeled() {
			if labeled == path {
				found = true
			}
		}
		if !found {
			t.Fatalf("destination directory %q was not relabeled: %v", path, runner.labeled())
		}
	}
	if _, err := os.Stat(destination); err != nil {
		t.Fatalf("mirrored content was not installed: %v", err)
	}
}

func TestPrepareArtifactLabelingRejectsEscapingDestination(t *testing.T) {
	runner := &recordingLabelRunner{}
	artifact := testArtifact([]byte("fixture"))
	err := prepareArtifactLabeling(context.Background(), podman.Client{Runner: runner}, t.TempDir(), artifact, "/etc/passwd", true)
	if err == nil {
		t.Fatal("escaping destination was relabeled")
	}
	if len(runner.labeled()) != 0 {
		t.Fatalf("escaping destination ran chcon: %v", runner.labeled())
	}
}

func TestPrepareArtifactLabelingSkipsTheFileWhenAsked(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "data")
	artifact := testArtifact([]byte("fixture"))
	destination := ArtifactPath(dataRoot, artifact)
	runner := &recordingLabelRunner{}
	if err := prepareArtifactLabeling(context.Background(), podman.Client{Runner: runner}, dataRoot, artifact, destination, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range runner.labeled() {
		if path == destination {
			t.Fatalf("file was relabeled before it exists: %v", runner.labeled())
		}
	}
	if len(runner.labeled()) == 0 {
		t.Fatal("destination chain was not relabeled")
	}
}

func TestPrepareArtifactLabelingRejectsUnknownTarget(t *testing.T) {
	runner := &recordingLabelRunner{}
	artifact := testArtifact([]byte("fixture"))
	artifact.Target = "unknown"
	if err := prepareArtifactLabeling(context.Background(), podman.Client{Runner: runner}, t.TempDir(), artifact, "/tmp/x", false); err == nil {
		t.Fatal("unknown target was relabeled")
	}
	if len(runner.labeled()) != 0 {
		t.Fatalf("unknown target ran chcon: %v", runner.labeled())
	}
}
