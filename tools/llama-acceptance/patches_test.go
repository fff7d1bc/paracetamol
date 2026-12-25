package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paracetamol/internal/project"
)

func TestPatchPlanCurrentProductionOrder(t *testing.T) {
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := nativeReadInput(root, "Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	m, err := patchPlan(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hip-apu-host-buffer", "quantized-kv-flash-attention", "qwen4exp-direct-reader", "process-allocation-policy", "hip-strix-halo-graph-recapture", "hip-strix-halo-tiled-gdn", "hip-qwen4exp-qsa-kernels", "hip-qwen4exp-pipeline", "hip-qwen4exp-graph-optimizations", "topk-moe-boundaries", "hip-qwen4exp-decode", "qwen4exp-mmq-scheduling", "recurrent-moved-cell-snapshots", "server-tool-hints", "server-speculative-metrics", "dflash-mtmd-position-gap"}
	if len(m.Patches) != len(want) {
		t.Fatalf("got %d patches, want %d", len(m.Patches), len(want))
	}
	for i, p := range m.Patches {
		if p.Path != "applications/llama-cpp/"+want[i]+".patch" {
			t.Fatalf("patch %d: %s", i, p.Path)
		}
		data, err := nativeReadInput(root, p.Path)
		if err != nil {
			t.Fatal(err)
		}
		if p.ExpectedSHA256 != "" && p.ExpectedSHA256 != hashBytes(data) {
			t.Fatalf("stale digest %s", p.Path)
		}
	}
	if m.Patches[13].ExpectedSHA256 == "" || m.Patches[15].ExpectedSHA256 == "" {
		t.Fatal("late digest guards omitted")
	}
}

func patchFixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	raw, err := patchGit(context.Background(), dir, "", append([]string{"-C", dir}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(raw)
}

func patchFixture(t *testing.T) (root, source, production string, trees []string) {
	t.Helper()
	root, source = t.TempDir(), t.TempDir()
	patchFixtureGit(t, source, "init", "--template=")
	file := filepath.Join(source, "value.txt")
	if err := os.WriteFile(file, []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	patchFixtureGit(t, source, "add", "--", "value.txt")
	commit := func() {
		patchFixtureGit(t, source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-q", "-m", "fixture")
	}
	commit()
	pin := patchFixtureGit(t, source, "rev-parse", "HEAD")
	trees = append(trees, patchFixtureGit(t, source, "rev-parse", "HEAD^{tree}"))
	names := []string{"z-first", "a-second", "m-late"}
	for i, name := range names {
		if err := os.WriteFile(file, []byte(fmt.Sprintf("%d\n", i+1)), 0o600); err != nil {
			t.Fatal(err)
		}
		diff, err := patchGit(context.Background(), source, "", "-C", source, "diff", "--binary", "--full-index", "HEAD", "--", "value.txt")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "applications", "llama-cpp", name+".patch")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(diff), 0o600); err != nil {
			t.Fatal(err)
		}
		patchFixtureGit(t, source, "add", "--", "value.txt")
		commit()
		trees = append(trees, patchFixtureGit(t, source, "rev-parse", "HEAD^{tree}"))
	}
	// HEAD, index and worktree all differ from the production pin. Replay must
	// use the immutable pin without refreshing or otherwise touching this index.
	if err := os.WriteFile(file, []byte("staged user change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	patchFixtureGit(t, source, "add", "--", "value.txt")
	if err := os.WriteFile(file, []byte("unstaged user change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	production = strings.ReplaceAll(nativeProductionFixture, strings.Repeat("a", 40), pin)
	production = strings.ReplaceAll(production, strings.Repeat("b", 40), trees[3])
	instructions := `COPY applications/llama-cpp/a-second.patch /opt/paracetamol/a-second.patch
COPY applications/llama-cpp/z-first.patch /opt/paracetamol/z-first.patch
RUN git apply --check /opt/paracetamol/z-first.patch && git apply /opt/paracetamol/z-first.patch && git apply --check /opt/paracetamol/a-second.patch && git apply /opt/paracetamol/a-second.patch
RUN false
COPY applications/llama-cpp/m-late.patch /opt/paracetamol/m-late.patch
RUN git apply --check /opt/paracetamol/m-late.patch && git apply /opt/paracetamol/m-late.patch
`
	production = strings.Replace(production, `RUN test "$(git write-tree)"`, instructions+`RUN test "$(git write-tree)"`, 1)
	if err := os.WriteFile(filepath.Join(root, "Containerfile"), []byte(production), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func patchSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			result[rel] = info.Mode().String()
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		result[rel] = info.Mode().String() + ":" + hashBytes(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func patchReadManifest(t *testing.T, dir string) patchPreparation {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "prepare-patches.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m patchPreparation
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPreparePatchesIsolatedOfflineReplay(t *testing.T) {
	root, source, production, trees := patchFixture(t)
	before := patchSnapshot(t, source)
	victim := filepath.Join(t.TempDir(), "caller.index")
	if err := os.WriteFile(victim, []byte("caller index stays intact"), 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"GIT_INDEX_FILE": victim, "GIT_DIR": source, "GIT_WORK_TREE": source, "GIT_OBJECT_DIRECTORY": source, "GIT_ALTERNATE_OBJECT_DIRECTORIES": source, "GIT_TRACE": victim, "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.hooksPath", "GIT_CONFIG_VALUE_0": source, "GIT_CONFIG_PARAMETERS": "invalid", "GIT_EXTERNAL_DIFF": "false"} {
		t.Setenv(key, value)
	}
	dir, err := preparePatches(context.Background(), root, source, "build/replay")
	if err != nil {
		t.Fatal(err)
	}
	m := patchReadManifest(t, dir)
	if m.Status != "PASS" || m.Schema != "paracetamol.patch-preparation.v1" || m.ObservedTree != trees[3] || m.InitialTree != trees[0] || m.ProductionSHA256 != hashBytes([]byte(production)) {
		t.Fatalf("bad manifest: %+v", m)
	}
	for i, p := range m.Patches {
		raw, err := os.ReadFile(filepath.Join(dir, p.FrozenPath))
		if err != nil {
			t.Fatal(err)
		}
		if p.BeforeTree != trees[i] || p.AfterTree != trees[i+1] || p.SHA256 != hashBytes(raw) || p.Status != "PASS" {
			t.Fatalf("bad patch: %+v", p)
		}
	}
	if after := patchSnapshot(t, source); !reflect.DeepEqual(before, after) {
		t.Fatal("upstream source metadata, index, objects or worktree changed")
	}
	raw, err := os.ReadFile(victim)
	if err != nil || string(raw) != "caller index stays intact" {
		t.Fatal("inherited index or trace was touched")
	}
	for _, path := range []string{dir, filepath.Join(dir, "patches"), filepath.Join(dir, "prepare-patches.json"), filepath.Join(dir, "Containerfile"), filepath.Join(dir, m.Patches[0].FrozenPath)} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("public evidence: %s %v", path, info.Mode())
		}
	}
	if _, err := preparePatches(context.Background(), root, source, "build/replay"); err == nil {
		t.Fatal("existing evidence overwritten")
	}
}

func TestPreparePatchesFailureEvidence(t *testing.T) {
	for _, kind := range []string{"conflict", "stale-tree", "missing-pin", "digest", "contract"} {
		t.Run(kind, func(t *testing.T) {
			root, source, production, trees := patchFixture(t)
			switch kind {
			case "conflict":
				p := filepath.Join(root, "applications/llama-cpp/a-second.patch")
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, bytes.Replace(raw, []byte("-1\n"), []byte("-wrong\n"), 1), 0o600); err != nil {
					t.Fatal(err)
				}
			case "stale-tree":
				production = strings.ReplaceAll(production, trees[3], strings.Repeat("b", 40))
			case "missing-pin":
				m, err := patchPlan([]byte(production))
				if err != nil {
					t.Fatal(err)
				}
				production = strings.ReplaceAll(production, m.SourceCommit, strings.Repeat("a", 40))
			case "digest":
				production = strings.Replace(production, "RUN git apply --check /opt/paracetamol/m-late.patch", `RUN printf '%s\n' '`+strings.Repeat("a", 64)+`  /opt/paracetamol/m-late.patch' | sha256sum -c - && git apply --check /opt/paracetamol/m-late.patch`, 1)
			case "contract":
				production = strings.Replace(production, "git apply --check /opt/paracetamol/m-late.patch", "git apply --check --3way /opt/paracetamol/m-late.patch", 1)
			}
			if err := os.WriteFile(filepath.Join(root, "Containerfile"), []byte(production), 0o600); err != nil {
				t.Fatal(err)
			}
			before := patchSnapshot(t, source)
			dir, err := preparePatches(context.Background(), root, source, "build/failed")
			if err == nil {
				t.Fatal("failure accepted")
			}
			m := patchReadManifest(t, dir)
			if m.Status != "FAIL" || m.Error == "" {
				t.Fatalf("missing failure: %+v", m)
			}
			switch kind {
			case "conflict":
				if m.Patches[0].Status != "PASS" || m.Patches[1].Status != "FAIL" || m.Patches[1].BeforeTree != trees[1] || m.Patches[2].Status != "pending" || !strings.Contains(m.Error, "a-second.patch conflicts") {
					t.Fatalf("lost first conflict: %+v", m)
				}
			case "stale-tree":
				if m.ObservedTree != trees[3] || !strings.Contains(m.Error, trees[3]) {
					t.Fatalf("observed tree lost: %+v", m)
				}
			}
			if !reflect.DeepEqual(before, patchSnapshot(t, source)) {
				t.Fatal("failed replay changed upstream")
			}
		})
	}
}

func TestPatchPlanRejectsAmbiguousSyntax(t *testing.T) {
	_, _, production, _ := patchFixture(t)
	for name, raw := range map[string]string{
		"unchecked":             strings.Replace(production, "git apply --check /opt/paracetamol/m-late.patch && ", "", 1),
		"check only":            strings.Replace(production, " && git apply /opt/paracetamol/m-late.patch", "", 1),
		"mismatched pair":       strings.Replace(production, "git apply /opt/paracetamol/m-late.patch", "git apply /opt/paracetamol/a-second.patch", 1),
		"extra apply flags":     strings.Replace(production, "git apply /opt/paracetamol/m-late.patch", "git apply --3way /opt/paracetamol/m-late.patch", 1),
		"conditional":           strings.Replace(production, "RUN git apply --check /opt/paracetamol/m-late.patch", "RUN true || git apply --check /opt/paracetamol/m-late.patch", 1),
		"different git prefix":  strings.Replace(production, "git apply --check /opt/paracetamol/m-late.patch", "git -C /elsewhere apply --check /opt/paracetamol/m-late.patch", 1),
		"duplicate copy":        strings.Replace(production, "RUN false", "COPY applications/llama-cpp/z-first.patch /opt/paracetamol/other.patch", 1),
		"multi copy":            strings.Replace(production, "COPY applications/llama-cpp/m-late.patch", "COPY applications/llama-cpp/z-first.patch applications/llama-cpp/m-late.patch", 1),
		"json copy":             strings.Replace(production, "COPY applications/llama-cpp/m-late.patch /opt/paracetamol/m-late.patch", `COPY ["applications/llama-cpp/m-late.patch", "/opt/paracetamol/m-late.patch"]`, 1),
		"path traversal":        strings.Replace(production, "applications/llama-cpp/m-late.patch", "applications/llama-cpp/../m-late.patch", 1),
		"copy after apply":      strings.Replace(production, "COPY applications/llama-cpp/m-late.patch /opt/paracetamol/m-late.patch\n", "", 1),
		"shell changes workdir": strings.Replace(production, "RUN git apply --check /opt/paracetamol/m-late.patch", "RUN cd /elsewhere && git apply --check /opt/paracetamol/m-late.patch", 1),
		"different workdir":     strings.Replace(production, "RUN false", "WORKDIR /elsewhere", 1),
		"stage pin override":    strings.Replace(production, "RUN false", "ARG LLAMA_CPP_COMMIT="+strings.Repeat("a", 40), 1),
		"unapplied copy":        strings.Replace(production, "RUN false", "COPY applications/llama-cpp/unused.patch /opt/paracetamol/unused.patch", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := patchPlan([]byte(raw)); err == nil {
				t.Fatal("ambiguous production contract accepted")
			}
		})
	}
}

func TestPreparePatchesArgumentAndPathSafety(t *testing.T) {
	root, source, _, _ := patchFixture(t)
	for _, args := range [][]string{{"--help"}, {}, {"--source", source}, {"--out", "build/new"}, {"--source", source, "--out", "build/new", "positional"}} {
		var stdout, stderr bytes.Buffer
		err := run(context.Background(), append([]string{"prepare-patches"}, args...), &stdout, &stderr)
		if len(args) == 1 {
			if err != nil || !strings.Contains(stderr.String(), "No fetch") {
				t.Fatal("help failed", err)
			}
		} else if err == nil {
			t.Fatal("incomplete args accepted")
		}
	}
	for _, out := range []string{"outside", "build", "build/../outside"} {
		if _, err := preparePatches(context.Background(), root, source, out); err == nil {
			t.Fatal("unsafe output accepted")
		}
	}
	if _, err := preparePatches(context.Background(), root, "relative-source", "build/new"); err == nil {
		t.Fatal("relative source accepted")
	}
	if _, err := preparePatches(context.Background(), root, root, "build/new"); err == nil {
		t.Fatal("upstream/output overlap accepted")
	}
	if err := os.Symlink(filepath.Join(root, "applications/llama-cpp/z-first.patch"), filepath.Join(root, "applications/llama-cpp/link.patch")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "Containerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Containerfile"), bytes.ReplaceAll(raw, []byte("applications/llama-cpp/z-first.patch"), []byte("applications/llama-cpp/link.patch")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := preparePatches(context.Background(), root, source, "build/symlink"); err == nil {
		t.Fatal("symlink input accepted")
	}
}

func TestPatchOutputCannotWriteThroughSeparateGitDirectory(t *testing.T) {
	root, source := t.TempDir(), t.TempDir()
	common := filepath.Join(root, "build", "upstream.git")
	if err := os.Mkdir(filepath.Dir(common), 0700); err != nil {
		t.Fatal(err)
	}
	patchFixtureGit(t, source, "init", "--template=", "--separate-git-dir="+common)
	before := patchSnapshot(t, common)
	dir, err := preparePatches(context.Background(), root, source, filepath.Join(common, "objects", "replay"))
	if err == nil || dir != "" || !strings.Contains(err.Error(), "overlapping") || !reflect.DeepEqual(before, patchSnapshot(t, common)) {
		t.Fatalf("wrote inside upstream Git metadata: %s %v", dir, err)
	}
}

func TestPreparePatchesBareSourceAndMissingObjects(t *testing.T) {
	t.Run("bare", func(t *testing.T) {
		root, source, _, trees := patchFixture(t)
		bare := t.TempDir()
		patchFixtureGit(t, bare, "init", "--bare", "--template=")
		if err := os.WriteFile(filepath.Join(bare, "objects/info/alternates"), []byte(filepath.Join(source, ".git/objects")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := patchSnapshot(t, bare)
		dir, err := preparePatches(context.Background(), root, bare, "build/bare")
		if err != nil {
			t.Fatal(err)
		}
		if patchReadManifest(t, dir).ObservedTree != trees[3] || !reflect.DeepEqual(before, patchSnapshot(t, bare)) {
			t.Fatal("bare source changed or wrong final tree")
		}
	})
	t.Run("no lazy fetch", func(t *testing.T) {
		root, source, production, _ := patchFixture(t)
		m, err := patchPlan([]byte(production))
		if err != nil {
			t.Fatal(err)
		}
		blob := patchFixtureGit(t, source, "rev-parse", m.SourceCommit+":value.txt")
		if err := os.Remove(filepath.Join(source, ".git/objects", blob[:2], blob[2:])); err != nil {
			t.Fatal(err)
		}
		for key, value := range map[string]string{"extensions.partialClone": "origin", "remote.origin.promisor": "true", "remote.origin.partialclonefilter": "blob:none", "remote.origin.url": "fake://fixture"} {
			patchFixtureGit(t, source, "config", key, value)
		}
		helperDir := t.TempDir()
		helper := "#!/bin/sh\nprintf called > '" + filepath.Join(helperDir, "called") + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(helperDir, "git-remote-fake"), []byte(helper), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", helperDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		before := patchSnapshot(t, source)
		dir, err := preparePatches(context.Background(), root, source, "build/missing-object")
		if err == nil || patchReadManifest(t, dir).Status != "FAIL" {
			t.Fatal("missing local object accepted")
		}
		if _, err := os.Stat(filepath.Join(helperDir, "called")); !os.IsNotExist(err) {
			t.Fatal("remote helper invoked")
		}
		if !reflect.DeepEqual(before, patchSnapshot(t, source)) {
			t.Fatal("missing object caused upstream mutation")
		}
	})
}
