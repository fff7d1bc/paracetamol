package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paracetamol/internal/project"
)

func compileProduction(t *testing.T) (string, []byte) {
	t.Helper()
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "Containerfile"))
	if err != nil {
		t.Fatal(err)
	}
	return root, data
}

func TestCompileRecipeStopsBeforeLibrariesAndPreservesConfiguration(t *testing.T) {
	root, production := compileProduction(t)
	for _, units := range [][]string{nil, {"gdn"}, {"qsa-prefill", "qsa-decode", "mmq", "qwen4-mmq"}, {"ple-conv", "fixtures", "gdn-conv", "gdn"}} {
		selected, err := compileUnits(units)
		if err != nil {
			t.Fatal(err)
		}
		recipe, manifest, err := composeCompileRecipe(root, production, units)
		if err != nil {
			t.Fatal(err)
		}
		text := string(recipe)
		if manifest.GeneratedSHA256 != hashBytes(recipe) || manifest.ProductionSHA256 != hashBytes(production) || manifest.SourceCommit == "" || manifest.ProductionFinalTree == "" || manifest.SourceBoundary == "" {
			t.Fatal("incomplete compile provenance", manifest)
		}
		for _, forbidden := range []string{"cmake --install", "FROM llama-builder", "AS llama-cpp", "--target llama-server", "LD_LIBRARY_PATH=", "dflash-mtmd-position-gap.patch", "cmake --build build --config Release &&"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("full/late production work leaked into recipe: %s", forbidden)
			}
		}
		for _, required := range []string{"FROM llama-rocm-sdk AS llama-acceptance-compile", `"-DGPU_TARGETS=gfx1150;gfx1151;gfx1200;gfx1201"`, "-DGGML_HIP=ON", "-DGGML_VULKAN=ON", `test "$(git rev-parse HEAD)" = "${LLAMA_CPP_COMMIT}"`, "pre-build-tree.txt", "test ! -e /opt/llama-install", "ENTRYPOINT [\"/bin/false\"]"} {
			if !strings.Contains(text, required) {
				t.Fatalf("missing production/compile contract: %s", required)
			}
		}
		expectedObjects := 0
		for _, unit := range selected {
			if unit == "fixtures" {
				for _, required := range []string{"tests/test-backend-ops/gemm.cpp", "tests/test-backend-ops/recurrent.cpp", "tests/test-backend-ops/fusion.cpp", "exec c++ -fsyntax-only", "CXX=/opt/compile-check/syntax-cxx bash", "build-conv-rollback-test.sh", "build-chat-template-policy-test.sh", "no fixture was linked or executed"} {
					if !strings.Contains(text, required) {
						t.Fatalf("missing fixture boundary: %s", required)
					}
				}
				continue
			}
			expectedObjects++
			object := compileObjects[unit]
			if !strings.Contains(text, "--target '"+object+"'") ||
				!strings.Contains(text, object+": HIP_COMPILER__ggml-hip_unscanned_Release") ||
				!strings.Contains(text, "\n    ninja -C build -t commands '"+object+"'") {
				t.Fatalf("missing allowlisted object %s", unit)
			}
		}
		if strings.Contains(text, "syntax-cxx") != slices.Contains(selected, "fixtures") ||
			strings.Count(text, "cmake --build build --config Release --target") != expectedObjects ||
			!slices.Equal(selected, manifest.Units) || manifest.Inputs["containers/rocm-devel.requirements.txt"] == "" {
			t.Fatal("selected units or requirements do not match recipe")
		}
		for path, digest := range manifest.Inputs {
			raw, err := nativeReadInput(root, path)
			if err != nil || digest != hashBytes(raw) || !strings.Contains(text, digest+"  ") {
				t.Fatalf("unfrozen input %s", path)
			}
		}
		_, sdk, _ := strings.Cut(string(production), compileSDK)
		sdk, _, _ = strings.Cut(sdk, compileBuilder)
		if !strings.Contains(text, compileSDK+sdk) {
			t.Fatal("SDK cache invalidated")
		}
		guard, _, ok := strings.Cut(text, compileFetch)
		if !ok || !strings.Contains(guard, "sha256sum --check --strict -") {
			t.Fatal("missing source guard before fetch")
		}
		for path, sum := range manifest.Inputs {
			if strings.HasSuffix(path, ".patch") && !strings.Contains(guard, sum) {
				t.Fatal("patch is unguarded before use", path)
			}
		}
	}
}

func TestCompileRejectsBoundaryAndInputDrift(t *testing.T) {
	root, production := compileProduction(t)
	for name, data := range map[string]string{
		"missing build":         strings.Replace(string(production), compileBoundary, "", 1),
		"missing builder pin":   strings.Replace(string(production), "\nARG LLAMA_CPP_COMMIT\n", "\n", 1),
		"moved workdir":         strings.Replace(string(production), compileFetch, "WORKDIR /other\n"+compileFetch, 1),
		"unguarded input":       strings.Replace(string(production), compileFetch, "ADD other /other\n"+compileFetch, 1),
		"duplicate build":       string(production) + compileBoundary,
		"changed configure":     strings.Replace(string(production), "cmake -S . -B build -G Ninja", "cmake -S . -B other -G Ninja", 1),
		"HIP disabled":          strings.Replace(string(production), "-DGGML_HIP=ON", "-DGGML_HIP=OFF", 1),
		"Vulkan override":       strings.Replace(string(production), "-DGGML_VULKAN=ON", "-DGGML_VULKAN=ON -DGGML_VULKAN=OFF", 1),
		"changed build type":    strings.Replace(string(production), "-DCMAKE_BUILD_TYPE=Release", "-DCMAKE_BUILD_TYPE=ReleaseWithAdditionalFlags", 1),
		"duplicate destination": strings.Replace(string(production), "/opt/paracetamol/llama-hip-apu-host-buffer.patch", "/opt/paracetamol/llama-quantized-kv-flash-attention.patch", 1),
		"misplaced git init":    strings.Replace(string(production), compileFetch, "RUN git init . && ", 1) + "\n" + compileFetch + "    true\n",
		"changed targets":       strings.Replace(string(production), "gfx1150;gfx1151;gfx1200;gfx1201", "gfx1151", 1),
		"unreviewed copy":       strings.Replace(string(production), "COPY containers/rocm-devel.requirements.txt", "COPY --link containers/rocm-devel.requirements.txt", 1),
		"wrong stage":           strings.Replace(string(production), "FROM llama-rocm-sdk AS llama-builder", "FROM unrelated AS llama-builder", 1),
		"stage collision":       string(production) + "\nFROM llama-rocm-sdk AS llama-acceptance-compile\n",
		"early build":           strings.Replace(string(production), "RUN git init .", "RUN cmake --build unrelated\nRUN git init .", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := composeCompileRecipe(root, []byte(data), nil); err == nil {
				t.Fatal("drift accepted")
			}
		})
	}
	for _, bad := range [][]string{{"all"}, {"../gdn"}, {"gdn;false"}, {""}, {"gdn", "gdn"}} {
		if _, _, err := composeCompileRecipe(root, production, bad); err == nil {
			t.Fatal("invalid units accepted", bad)
		}
	}
}

func TestPrepareCompilePrivateCreateOnceAndReadOnlyFailures(t *testing.T) {
	_, production := compileProduction(t)
	for _, kind := range []string{"success", "help", "invalid unit", "cancel", "missing input", "symlink input", "outside build"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			base, err := compilePrefix(production)
			if err != nil {
				t.Fatal(err)
			}
			paths := base.inputPaths([]string{"fixtures"})
			files := map[string][]byte{"Containerfile": production, "catalog/catalog.json": []byte("{}")}
			for _, path := range paths {
				files[path] = []byte("fixture " + path)
			}
			for path, data := range files {
				full := filepath.Join(root, path)
				if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PARACETAMOL_INTERNAL_PROJECT_ROOT", root)
			t.Setenv("PATH", t.TempDir())
			args := []string{"--out", "build/new"}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "help":
				args = []string{"--help"}
			case "invalid unit":
				args = append(args, "--unit", "gdn;false")
			case "cancel":
				cancel()
			case "missing input", "symlink input":
				path := filepath.Join(root, compileFixturePaths[0])
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if kind == "symlink input" {
					if err := os.Symlink(filepath.Join(root, compileFixturePaths[1]), path); err != nil {
						t.Fatal(err)
					}
				}
			case "outside build":
				args = []string{"--out", "elsewhere"}
			}
			var out bytes.Buffer
			err = run(ctx, append([]string{"prepare-compile"}, args...), &out, &bytes.Buffer{})
			if kind != "success" {
				if (err == nil) != (kind == "help") {
					t.Fatal("unexpected result", err)
				}
				if _, err := os.Stat(filepath.Join(root, "build")); !os.IsNotExist(err) {
					t.Fatal("failure/help created output")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "build/new")
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatal(entries, err)
			}
			for _, entry := range entries {
				info, err := entry.Info()
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Fatal("non-private output", err)
				}
			}
			var manifest compilePreparation
			raw, _ := os.ReadFile(filepath.Join(dir, "prepare-compile.json"))
			if err := json.Unmarshal(raw, &manifest); err != nil {
				t.Fatal(err)
			}
			recipe, _ := os.ReadFile(filepath.Join(dir, "Containerfile"))
			if manifest.GeneratedSHA256 != hashBytes(recipe) {
				t.Fatal("manifest mismatch")
			}
			if err := runPrepareCompile(ctx, args, &out, &bytes.Buffer{}); err == nil {
				t.Fatal("existing output accepted")
			}
			path := compileFixturePaths[0]
			data := []byte("changed fixture")
			if err := os.WriteFile(filepath.Join(root, path), data, 0600); err != nil {
				t.Fatal(err)
			}
			updated, changed, err := composeCompileRecipe(root, production, nil)
			if err != nil || bytes.Equal(updated, recipe) || changed.Inputs[path] != hashBytes(data) || !bytes.Contains(updated, []byte(hashBytes(data))) {
				t.Fatal("changed fixture did not change the frozen guard", err)
			}
		})
	}
}
