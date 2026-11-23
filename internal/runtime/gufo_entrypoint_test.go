package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paracetamol/internal/project"
)

func quoteGufoPath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'"'"'`) + "'"
}

func newGufoFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	models := filepath.Join(dir, "content", "models")
	if err := os.MkdirAll(models, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(models, "fixture.gguf"), []byte("not a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, models
}

func writeGufoFixtureFile(t *testing.T, models, name string) string {
	t.Helper()
	path := filepath.Join(models, name)
	if err := os.WriteFile(path, []byte("not a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Exercise the real Gufo entrypoint with only the model directory, writable
// home, arch probe and engine executable substituted. No fixture loads a model
// or accesses a GPU.
func runGufoEntrypoint(t *testing.T, dir, arch string, env []string) (string, error) {
	t.Helper()
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(dir, "content", "models")
	source, err := os.ReadFile(filepath.Join(root, "applications/gufo/entrypoint.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(string(source), "mkdir -p /data/home", "mkdir -p "+quoteGufoPath(filepath.Join(dir, "home")))
	if strings.Contains(script, "/data/home") {
		t.Fatal("entrypoint writable-home boundary changed")
	}
	if strings.Count(script, "/content/models") < 4 {
		t.Fatal("entrypoint content boundary changed")
	}
	script = strings.ReplaceAll(script, "/content/models", models)
	entrypoint := filepath.Join(dir, "entrypoint")
	if err := os.WriteFile(entrypoint, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rocminfo"), []byte("#!/bin/sh\nfor arch in $TEST_ARCH; do printf '  Name: %s\\n' \"$arch\"; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gufo"), []byte("#!/bin/sh\nprintf 'ARG=<%s>\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", entrypoint)
	cmd.Env = append([]string{
		"PATH=" + dir + ":/usr/bin:/bin", "TEST_ARCH=" + arch,
	}, env...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestGufoEntrypointMTPAndVisionArguments(t *testing.T) {
	dir, models := newGufoFixture(t)
	mmproj := writeGufoFixtureFile(t, models, "mmproj.gguf")
	mtp := writeGufoFixtureFile(t, models, "mtp.gguf")
	output, err := runGufoEntrypoint(t, dir, "gfx1151", []string{
		"PARACETAMOL_GUFO_MODEL=" + filepath.Join(models, "fixture.gguf"),
		"PARACETAMOL_GUFO_MODEL_ID=gufo/fixture-model",
		"PARACETAMOL_GUFO_MMPROJ=" + mmproj,
		"PARACETAMOL_GUFO_MTP_MODEL=" + mtp,
		"PARACETAMOL_GUFO_SESSIONS=4",
		"PARACETAMOL_GUFO_REASONING=xhigh",
		"PARACETAMOL_GUFO_CONTEXT=32768",
		"PARACETAMOL_GUFO_OUTPUT_TOKENS=4096",
		"PARACETAMOL_GUFO_TEMPERATURE=1",
		"PARACETAMOL_GUFO_TOP_P=0.95",
		"PARACETAMOL_GUFO_TOP_K=20",
		"PARACETAMOL_GUFO_MIN_P=0.05",
		"PARACETAMOL_GUFO_PRESENCE_PENALTY=0",
		"PARACETAMOL_GUFO_REPEAT_PENALTY=1",
	})
	if err != nil {
		t.Fatalf("entrypoint failed: %v\n%s", err, output)
	}
	for _, want := range []string{
		"ARG=<serve>", "ARG=<llm>", "ARG=<--model>", "ARG=<" + filepath.Join(models, "fixture.gguf") + ">",
		"ARG=<--mmproj>", "ARG=<" + mmproj + ">",
		"ARG=<--speculative>", "ARG=<mtp>", "ARG=<--mtp-model>", "ARG=<" + mtp + ">",
		"ARG=<--sessions>", "ARG=<4>", "ARG=<--think>", "ARG=<on>", "ARG=<--reasoning-effort>", "ARG=<xhigh>",
		"ARG=<--context>", "ARG=<32768>", "ARG=<--max-tokens>", "ARG=<4096>",
		"ARG=<--temperature>", "ARG=<1>", "ARG=<--top-p>", "ARG=<0.95>",
		"ARG=<--top-k>", "ARG=<20>", "ARG=<--min-p>", "ARG=<0.05>",
		"ARG=<--presence-penalty>", "ARG=<--repeat-penalty>",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("entrypoint output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "ARG=<--cache-disk>") {
		t.Error("managed Gufo must not enable a persistent disk cache")
	}
}

func TestGufoEntrypointAutoregressiveAndReasoningOff(t *testing.T) {
	dir, models := newGufoFixture(t)
	output, err := runGufoEntrypoint(t, dir, "gfx1151", []string{
		"PARACETAMOL_GUFO_MODEL=" + filepath.Join(models, "fixture.gguf"),
		"PARACETAMOL_GUFO_MODEL_ID=fixture-model",
		"PARACETAMOL_GUFO_REASONING=off",
	})
	if err != nil {
		t.Fatalf("entrypoint failed: %v\n%s", err, output)
	}
	for _, want := range []string{"ARG=<--speculative>", "ARG=<off>", "ARG=<--think>", "ARG=<off>"} {
		if !strings.Contains(output, want) {
			t.Errorf("entrypoint output lacks %q:\n%s", want, output)
		}
	}
	for _, unwanted := range []string{"ARG=<--mtp-model>", "ARG=<--mmproj>", "ARG=<--reasoning-effort>", "ARG=<--cache-disk>", "ARG=<--temperature>", "ARG=<--min-p>"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("entrypoint unexpectedly passed %q:\n%s", unwanted, output)
		}
	}
}

func TestGufoEntrypointRejectsUnsupportedInputs(t *testing.T) {
	dir, models := newGufoFixture(t)
	model := filepath.Join(models, "fixture.gguf")
	base := []string{
		"PARACETAMOL_GUFO_MODEL=" + model,
		"PARACETAMOL_GUFO_MODEL_ID=fixture-model",
	}
	tests := []struct {
		name string
		arch string
		env  []string
		want string
	}{
		{"other architecture", "gfx1201", base, "exactly one visible gfx1151 GPU"},
		{"two architectures", "gfx1151 gfx1201", base, "exactly one visible gfx1151 GPU"},
		{"wrong profile", "gfx1151", append(base, "PARACETAMOL_PROFILE=rdna4"), "requires the Strix Halo profile"},
		{"unsupported reasoning", "gfx1151", append(base, "PARACETAMOL_GUFO_REASONING=high"), "reasoning must be off, medium, or xhigh"},
		{"unbounded context", "gfx1151", append(base, "PARACETAMOL_GUFO_CONTEXT=263168"), "context must be a multiple of 1024"},
		{"output at context", "gfx1151", append(base, "PARACETAMOL_GUFO_OUTPUT_TOKENS=262144"), "output tokens must be positive"},
		{"too many sessions", "gfx1151", append(base, "PARACETAMOL_GUFO_SESSIONS=9"), "sessions must be between 1 and 8"},
		{"unmanaged model path", "gfx1151", []string{"PARACETAMOL_GUFO_MODEL=/tmp/fixture.gguf", "PARACETAMOL_GUFO_MODEL_ID=fixture-model"}, "readable managed GGUF"},
		{"unmanaged sidecar", "gfx1151", append(base, "PARACETAMOL_GUFO_MTP_MODEL=/tmp/mtp.gguf"), "MTP sidecar must be a readable managed GGUF"},
		{"wildcard bind rejected", "gfx1151", append(base, "PARACETAMOL_LISTEN=127.0.0.1"), "internal IPv4 wildcard bind"},
		{"negative sampling", "gfx1151", append(base, "PARACETAMOL_GUFO_TEMPERATURE=-1"), "non-negative decimal numbers"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, err := runGufoEntrypoint(t, dir, test.arch, test.env)
			if err == nil {
				t.Fatalf("entrypoint accepted unsupported input:\n%s", output)
			}
			if !strings.Contains(output, test.want) {
				t.Fatalf("error %q lacks %q", output, test.want)
			}
		})
	}
}
