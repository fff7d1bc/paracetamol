package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/project"
)

// Stop before the first library build. Later reporting and speculation
// patches, their CPU tests and the final source-tree guard remain outstanding.
const compileBoundary = "    cmake --build build --config Release && \\\n"

const hipObjectDir = "ggml/src/ggml-hip/CMakeFiles/ggml-hip.dir/__/ggml-cuda/"

var compileObjects = map[string]string{
	"gdn":         hipObjectDir + "gated_delta_net.cu.o",
	"gdn-conv":    hipObjectDir + "gdn-conv.cu.o",
	"ple-conv":    hipObjectDir + "ple-conv.cu.o",
	"qsa-prefill": hipObjectDir + "qsa-prefill.cu.o",
	"qsa-decode":  hipObjectDir + "qsa-decode.cu.o",
	"mmq":         hipObjectDir + "mmq.cu.o",
	"qwen4-mmq":   hipObjectDir + "qwen4exp-mmq-prefetch.cu.o",
}

var compileFixturePaths = append(slices.Clone(nativeInputPaths),
	"applications/llama-cpp/test-native-policy.cpp",
	"applications/llama-cpp/test-chat-template-policy.cpp",
	"applications/llama-cpp/build-chat-template-policy-test.sh",
)

type compilePreparation struct {
	Schema              string            `json:"schema"`
	ProductionSHA256    string            `json:"production_containerfile_sha256"`
	GeneratedSHA256     string            `json:"generated_containerfile_sha256"`
	SourceCommit        string            `json:"source_commit"`
	ProductionFinalTree string            `json:"production_final_tree_not_checked"`
	SourceBoundary      string            `json:"source_boundary"`
	Units               []string          `json:"units"`
	Inputs              map[string]string `json:"input_sha256"`
}

func compileUnits(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return []string{"fixtures"}, nil
	}
	units := slices.Clone(requested)
	slices.Sort(units)
	for i, unit := range units {
		if unit != "fixtures" && compileObjects[unit] == "" {
			return nil, fmt.Errorf("unsupported compile unit %q (use fixtures or one of %s)", unit, strings.Join(slices.Sorted(maps.Keys(compileObjects)), ", "))
		}
		if i > 0 && units[i-1] == unit {
			return nil, fmt.Errorf("duplicate compile unit %q", unit)
		}
	}
	return units, nil
}

// Keep the production SDK stages byte-for-byte so an ordinary warm SDK
// remains reusable. The locally built runtime is an external FROM input.
// Neither the content-tools nor runtime build stage is on this path.
const (
	compileHeader  = "FROM ${UBUNTU_IMAGE} AS content-tools\n"
	compileSDK     = "FROM ${ROCM_RUNTIME_IMAGE} AS native-rocm-sdk\n"
	compileBuilder = "FROM llama-rocm-sdk AS llama-builder\n"
	compileFetch   = "RUN git init . && \\\n"
)

type compileSource struct {
	prefix, commit, tree string
	copies               map[string]string
}

func compilePrefix(production []byte) (compileSource, error) {
	var base compileSource
	commit, tree, err := nativeSourceContract(production)
	if err != nil {
		return base, err
	}
	raw := string(production)
	for _, anchor := range []string{compileHeader, compileSDK, compileBuilder, compileFetch, compileBoundary} {
		if strings.Count(raw, anchor) != 1 {
			return base, fmt.Errorf("production compile boundary changed near %q", strings.TrimSpace(anchor))
		}
	}
	all, err := nativeInstructions(production)
	if err != nil {
		return base, err
	}
	// nativeSourceContract already checked the three-field FROM form.
	for _, ins := range all {
		if ins[0] == "FROM" && strings.EqualFold(strings.Fields(ins[1])[2], "llama-acceptance-compile") {
			return base, fmt.Errorf("compile stage collision")
		}
	}
	header, _, _ := strings.Cut(raw, compileHeader)
	_, sdk, _ := strings.Cut(raw, compileSDK)
	prefix, _, ok := strings.Cut(header+compileSDK+sdk, compileBoundary)
	if !ok || !strings.HasSuffix(prefix, " && \\\n") || !strings.Contains(prefix, compileBuilder) ||
		!strings.Contains(prefix, compileFetch) {
		return base, fmt.Errorf("production configure terminator or builder changed")
	}
	prefix = strings.TrimSuffix(prefix, " && \\\n") + "\n"
	instructions, err := nativeInstructions([]byte(prefix))
	if err != nil {
		return base, err
	}
	base = compileSource{prefix: prefix, commit: commit, tree: tree, copies: map[string]string{}}
	destinations := map[string]bool{}
	var builderPin, builderDir bool
	stage := ""
	for i, ins := range instructions {
		switch ins[0] {
		case "ARG":
			if stage == "llama-builder" && ins[1] == "LLAMA_CPP_COMMIT" {
				builderPin = true
			}
		case "WORKDIR":
			if stage == "llama-builder" {
				builderDir = ins[1] == "/opt/llama.cpp"
			}
		case "ENV":
		case "FROM":
			fields := strings.Fields(ins[1])
			if len(fields) != 3 {
				return base, fmt.Errorf("unreviewed compile stage syntax")
			}
			stage = strings.ToLower(fields[2])
			switch stage {
			case "native-rocm-sdk", "llama-rocm-sdk", "llama-builder":
			default:
				return base, fmt.Errorf("unexpected stage %s on compile path", stage)
			}
		case "COPY":
			source, dest, err := compileCopy(ins)
			if err != nil || base.copies[source] != "" || destinations[dest] {
				return base, fmt.Errorf("unreviewed or duplicate compile-prefix COPY %q", ins[1])
			}
			base.copies[source] = dest
			destinations[dest] = true
		case "RUN":
			if strings.Contains(ins[1], "cmake --build") || strings.Contains(ins[1], "cmake --install") {
				return base, fmt.Errorf("build/install found before compile boundary")
			}
			if stage == "llama-builder" && (i != len(instructions)-1 || !strings.HasPrefix(ins[1], "git init . &&")) {
				return base, fmt.Errorf("production builder preparation changed")
			}
		default:
			return base, fmt.Errorf("unreviewed compile instruction %s", ins[0])
		}
	}
	last := instructions[len(instructions)-1]
	if stage != "llama-builder" || !builderPin || !builderDir || last[0] != "RUN" ||
		strings.Count(last[1], "cmake -S . -B build -G Ninja") != 1 {
		return base, fmt.Errorf("missing production builder configuration")
	}
	if !strings.Contains(last[1], `test "$(git rev-parse HEAD)" = "${LLAMA_CPP_COMMIT}"`) {
		return base, fmt.Errorf("missing early commit guard")
	}
	args := strings.Fields(last[1])
	for _, required := range []string{`"-DGPU_TARGETS=gfx1150;gfx1151;gfx1200;gfx1201"`, "-DGGML_HIP=ON", "-DGGML_VULKAN=ON", "-DCMAKE_BUILD_TYPE=Release"} {
		option, _, _ := strings.Cut(strings.TrimPrefix(required, `"`), "=")
		if !slices.Contains(args, required) || strings.Count(last[1], option+"=") != 1 {
			return base, fmt.Errorf("production configure changed: %s", required)
		}
	}
	return base, nil
}

// Only file-to-file COPY instructions have a single known destination to hash.
func compileCopy(instruction [2]string) (string, string, error) {
	fields := strings.Fields(instruction[1])
	if len(fields) != 2 || !compilePath.MatchString(fields[0]) || !compilePath.MatchString(fields[1]) ||
		!filepath.IsLocal(fields[0]) || !filepath.IsAbs(fields[1]) || fields[0] == "." || fields[1] == "/" ||
		filepath.Clean(fields[0]) != fields[0] || filepath.Clean(fields[1]) != fields[1] {
		return "", "", fmt.Errorf("unreviewed compile-prefix COPY")
	}
	return fields[0], fields[1], nil
}

var compilePath = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)

func (base compileSource) inputPaths(units []string) []string {
	var paths []string
	for path := range base.copies {
		paths = append(paths, path)
	}
	if slices.Contains(units, "fixtures") {
		paths = append(paths, compileFixturePaths...)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func composeCompileRecipe(root string, production []byte, requested []string) ([]byte, compilePreparation, error) {
	var manifest compilePreparation
	units, err := compileUnits(requested)
	if err != nil {
		return nil, manifest, err
	}
	base, err := compilePrefix(production)
	if err != nil {
		return nil, manifest, err
	}
	paths := base.inputPaths(units)
	inputs := make(map[string]string, len(paths))
	for _, path := range paths {
		data, err := nativeReadInput(root, path)
		if err != nil {
			return nil, manifest, err
		}
		inputs[path] = hashBytes(data)
	}
	var recipe strings.Builder
	before, fetch, _ := strings.Cut(base.prefix, compileFetch)
	recipe.WriteString(strings.Replace(before, compileBuilder, "FROM llama-rocm-sdk AS llama-acceptance-compile\n", 1))
	// The production SDK retains its requirements file. Check it together
	// with every copied patch before the first source operation.
	fmt.Fprintf(&recipe, "RUN test ! -e /dev/kfd && test ! -e /dev/dri && test \"$LLAMA_CPP_COMMIT\" = '%s' && \\\n    printf '%%s\\n'", base.commit)
	for _, source := range paths {
		if dest, ok := base.copies[source]; ok {
			fmt.Fprintf(&recipe, " \\\n        '%s  %s'", inputs[source], dest)
		}
	}
	recipe.WriteString(" | sha256sum --check --strict -\n")
	recipe.WriteString(compileFetch + fetch)
	fmt.Fprintln(&recipe, `RUN mkdir -p /opt/compile-check/empty-lib && \
    test ! -e /opt/llama-install && \
    export GIT_OPTIONAL_LOCKS=0 GIT_INDEX_FILE=/tmp/compile-check.index && \
    test ! -e "$GIT_INDEX_FILE" && git read-tree HEAD && \
    git add --update -- . && git add -- common include src ggml tools tests && \
    git write-tree > /opt/compile-check/pre-build-tree.txt && \
    sha256sum build/CMakeCache.txt > /opt/compile-check/cmake-cache.sha256 && \
    c++ --version > /opt/compile-check/compiler.txt`)
	if slices.Contains(units, "fixtures") {
		fmt.Fprintf(&recipe, "COPY %s /opt/compile-check/\n", strings.Join(compileFixturePaths, " \\\n    "))
		recipe.WriteString("RUN printf '%s\\n'")
		for _, path := range compileFixturePaths {
			dest := "/opt/compile-check/" + filepath.Base(path)
			fmt.Fprintf(&recipe, " \\\n        '%s  %s'", inputs[path], dest)
		}
		recipe.WriteString(" | sha256sum --check --strict -\n")
		// Reuse the production helper's source guards and arguments, replacing
		// only its compiler boundary. -fsyntax-only never links or emits a binary.
		// Also compile the patched upstream groups separately. The diagnostic
		// wrapper includes them together and can hide a missing declaration.
		recipe.WriteString(`RUN printf '%s\n' '#!/bin/sh' 'exec c++ -fsyntax-only "$@"' > /opt/compile-check/syntax-cxx && \
    chmod 0755 /opt/compile-check/syntax-cxx && \
    CXX=/opt/compile-check/syntax-cxx bash /opt/compile-check/build-conv-rollback-test.sh \
        /opt/llama.cpp /opt/compile-check/empty-lib /opt/compile-check/conv && \
    CXX=/opt/compile-check/syntax-cxx bash /opt/compile-check/build-chat-template-policy-test.sh \
        /opt/llama.cpp /opt/compile-check/empty-lib /opt/compile-check/chat && \
    c++ -std=c++17 -fsyntax-only -DGGML_SHARED -DGGML_BACKEND_SHARED \
        -Iggml/include -Iggml/src tests/test-backend-ops/gemm.cpp \
        tests/test-backend-ops/recurrent.cpp tests/test-backend-ops/fusion.cpp && \
    for source in test-native-policy.cpp test-qwen4exp-state.cpp test-topk-moe-lifetime.cpp \
        test-recurrent-state-clear.cpp native-backend-ops.cpp native-fattn-masked-zero.cpp; do \
        c++ -std=c++17 -fsyntax-only -DGGML_SHARED -DGGML_BACKEND_SHARED \
            -I. -Icommon -Isrc -Iinclude -Iggml/include -Iggml/src -Ivendor \
            "/opt/compile-check/$source" || exit 1; \
    done && printf '%s\n' 'syntax/API/source guards only; no fixture was linked or executed' \
        > /opt/compile-check/fixtures.txt` + "\n")
	}
	for _, unit := range units {
		if unit == "fixtures" {
			continue
		}
		target := compileObjects[unit]
		fmt.Fprintf(&recipe, `RUN ninja -C build -t targets all | grep -Fx '%[1]s: HIP_COMPILER__ggml-hip_unscanned_Release' && \
    ninja -C build -t commands '%[1]s' > /opt/compile-check/%[2]s-commands.txt && \
    cmake --build build --config Release --target '%[1]s' && \
    test -s 'build/%[1]s' && sha256sum 'build/%[1]s' > /opt/compile-check/%[2]s-object.sha256
`, target, unit)
	}
	fmt.Fprintln(&recipe, "ENTRYPOINT [\"/bin/false\"]\nCMD []")
	data := []byte(recipe.String())
	manifest = compilePreparation{
		Schema: "paracetamol.compile-preparation.v1", ProductionSHA256: hashBytes(production),
		GeneratedSHA256: hashBytes(data), SourceCommit: base.commit, ProductionFinalTree: base.tree,
		SourceBoundary: "before initial library build, excluding later patches and final tree guard",
		Units:          units, Inputs: inputs,
	}
	return data, manifest, nil
}

func runPrepareCompile(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("llama-acceptance prepare-compile", flag.ContinueOnError)
	set.SetOutput(stderr)
	out := set.String("out", "", "fresh private recipe directory below checkout build/")
	var units []string
	set.Func("unit", "choose a repeatable `unit` from fixtures (default), "+strings.Join(slices.Sorted(maps.Keys(compileObjects)), ", "), func(value string) error {
		units = append(units, value)
		return nil
	})
	set.Usage = func() {
		fmt.Fprintln(stderr, "Usage: llama-acceptance prepare-compile --out build/NEW [--unit UNIT ...]\nGenerate an early compile recipe without starting builds, containers or inference.")
		set.PrintDefaults()
	}
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if set.NArg() != 0 || *out == "" {
		return fmt.Errorf("prepare-compile requires --out and accepts no positional arguments")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := project.Root()
	if err != nil {
		return err
	}
	if _, err := validateNewOutput(root, *out); err != nil {
		return err
	}
	production, err := nativeReadInput(root, "Containerfile")
	if err != nil {
		return err
	}
	recipe, manifest, err := composeCompileRecipe(root, production, units)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := createOutput(root, *out)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(dir, "Containerfile"), recipe, 0o600, atomicfile.Create); err != nil {
		return err
	}
	if err := savePrivateJSON(filepath.Join(dir, "prepare-compile.json"), manifest); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Prepared %s and prepare-compile.json\nNo build, container, GPU probe or inference was run.\n", filepath.Join(dir, "Containerfile"))
	fmt.Fprintln(stdout, "Build target llama-acceptance-compile with --pull=never from the checkout root. Inspect /opt/compile-check for the early tree and selected checks. Full builds and final source qualification remain required.")
	return nil
}
