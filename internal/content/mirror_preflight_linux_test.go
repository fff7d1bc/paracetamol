package content

import (
	"os"
	"path/filepath"
	"testing"

	"paracetamol/internal/catalog"
)

func TestInstallDryRunDoesNotIndexOrHashLocalMirror(t *testing.T) {
	base := t.TempDir()
	mirror, data := filepath.Join(base, "mirror"), filepath.Join(base, "data")
	if err := os.Mkdir(mirror, 0o700); err != nil {
		t.Fatal(err)
	}
	contents := []byte("fixture")
	artifact := testArtifact(contents)
	path := filepath.Join(mirror, "model.gguf")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	// Do not observe opens with inotify: under full-suite load an unrelated
	// process can open the temporary directory and make the test flaky. Deny
	// read/open instead, so a dry run that indexes the directory or hashes the
	// file fails deterministically.
	if err := os.Chmod(mirror, 0o111); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(mirror, 0o700)
		_ = os.Chmod(path, 0o600)
	})
	runner := &mirrorPreflightRunner{}
	callbackCalls := 0
	if err := Install(InstallOptions{
		DataRoot: data, LocalMirror: mirror, DryRun: true, Artifacts: []catalog.Artifact{artifact}, Runner: runner,
		BeforeMutation: func() error { callbackCalls++; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if runner.calls != 0 || callbackCalls != 0 {
		t.Fatalf("dry run crossed mutation boundary: process=%d callback=%d", runner.calls, callbackCalls)
	}
	if _, err := os.Lstat(data); !os.IsNotExist(err) {
		t.Fatalf("dry run created data root: %v", err)
	}
}
