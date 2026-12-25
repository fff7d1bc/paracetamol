package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paracetamol/internal/atomicfile"
	"paracetamol/tools/llama-acceptance/internal/contract"
)

func syntheticRouterLog(args []string, childPort string) string {
	const prefix = "0.00.123.456 I srv          load: "
	var log strings.Builder
	log.WriteString("router startup\n" + prefix + "spawning server instance with args:\n")
	for _, arg := range args {
		fmt.Fprintln(&log, prefix+"  "+arg)
	}
	fmt.Fprintf(&log, "[%s] worker startup\n", childPort)
	return log.String()
}

func routerTestArgs(port string) []string {
	return []string{"/usr/local/bin/llama-server", "--host", "127.0.0.1", "--offline", "--port", port,
		"--device", "none", "--model", "/content/models/tiny/model.gguf", "--n-gpu-layers", "0", "--parallel", "4"}
}

func routerTestFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "router.log")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCompareRouterLogsPortOnly(t *testing.T) {
	a := routerTestFile(t, syntheticRouterLog(routerTestArgs("41234"), "41234"))
	b := routerTestFile(t, syntheticRouterLog(routerTestArgs("52345"), "52345"))
	if err := compareRouterLogs(a, b); err != nil {
		t.Fatal(err)
	}
}

func TestCampaignRejectsChangedWorkerBeforeHostChecks(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "build"), 0700); err != nil {
		t.Fatal(err)
	}
	arm := func(id string, argv []string) build {
		b := build{Checkout: root, ImageID: id}
		for _, gate := range []string{"build", "cpu", "native", "cpu-router"} {
			path := filepath.Join(root, "build", id+"-"+gate)
			content := gate
			if gate == "cpu-router" {
				content = syntheticRouterLog(argv, "41234")
			}
			put(t, path, content)
			b.Checks = append(b.Checks, prerequisite{Gate: gate, File: path, Status: contract.Pass})
		}
		return b
	}
	s := spec{Risks: []string{"normal"}, Review: "server change", Baseline: arm("a", routerTestArgs("41234")),
		Candidate: arm("b", append(routerTestArgs("41234"), "--prompt-hints", "off"))}
	file := filepath.Join(root, "review.json")
	if err := atomicfile.JSON(file, s, 0600, atomicfile.Create); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"plan", "--spec", file}, {"run", "--spec", file, "--out", "build/never"}} {
		code, err := run(context.Background(), args, root, "absent", io.Discard, io.Discard)
		if code != 1 || err == nil || !strings.Contains(err.Error(), "--prompt-hints") {
			t.Fatal("worker drift should precede even tool lookup", code, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "build", "never")); !os.IsNotExist(err) {
		t.Fatal("created campaign output on worker mismatch")
	}
}

func TestCompareRouterLogsPreservesOrderAndValues(t *testing.T) {
	base := routerTestArgs("41234")
	a := routerTestFile(t, syntheticRouterLog(base, "41234"))
	for _, test := range []struct {
		name   string
		args   []string
		option string
	}{
		{"inserted-option", slices.Insert(slices.Clone(base), 6, "--prompt-hints", "off"), "--prompt-hints"},
		{"model", slices.Replace(slices.Clone(base), 9, 10, "/private/model-secret.gguf"), "--model"},
		{"order", append(slices.Clone(base[:6]), append(slices.Clone(base[10:]), base[6:10]...)...), "--device"},
		{"extra", append(slices.Clone(base), "--jinja"), "--jinja"},
		{"removed", slices.Clone(base[:12]), "--parallel"},
		{"value", append(slices.Clone(base), "--prompt-hints", "on"), "--prompt-hints"},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := routerTestFile(t, syntheticRouterLog(test.args, "41234"))
			err := compareRouterLogs(a, b)
			if err == nil || !strings.Contains(err.Error(), "index") || !strings.Contains(err.Error(), test.option) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "model-secret") {
				t.Fatalf("expected indexed option-only mismatch: %v", err)
			}
		})
	}
	withHint := append(slices.Clone(base), "--prompt-hints", "off")
	withHintOn := append(slices.Clone(base), "--prompt-hints", "on")
	err := compareRouterLogs(routerTestFile(t, syntheticRouterLog(withHint, "41234")), routerTestFile(t, syntheticRouterLog(withHintOn, "41234")))
	if err == nil || !strings.Contains(err.Error(), "--prompt-hints") {
		t.Fatalf("lost option for differing value: %v", err)
	}
}

func TestCompareRouterLogsRejectsInvalidEvidence(t *testing.T) {
	base := routerTestArgs("41234")
	good := syntheticRouterLog(base, "41234")
	for name, data := range map[string]string{
		"empty":                 "",
		"missing":               "ordinary startup\n",
		"empty-argv":            syntheticRouterLog(nil, "41234"),
		"duplicate-block":       good + good,
		"bad-header":            strings.Replace(good, "with args:", "with args", 1),
		"truncated-argv":        good[:strings.Index(good, "[41234]")],
		"damaged-line":          strings.Replace(good, "load:   --parallel", "load:  --parallel", 1),
		"empty-arg":             strings.Replace(good, "load:   --parallel", "load:   ", 1),
		"whitespace-arg":        strings.Replace(good, "load:   --parallel", "load:    --parallel", 1),
		"control-arg":           strings.Replace(good, "--parallel", "--parallel\x00", 1),
		"missing-port-value":    syntheticRouterLog(append(slices.Clone(base[:4]), "--port"), "41234"),
		"mismatched-child-port": syntheticRouterLog(base, "4123"),
		"missing-offline":       syntheticRouterLog(slices.Delete(slices.Clone(base), 3, 4), "41234"),
		"valued-offline":        syntheticRouterLog(slices.Insert(slices.Clone(base), 4, "false"), "41234"),
		"missing-device":        syntheticRouterLog(slices.Delete(slices.Clone(base), 6, 8), "41234"),
		"missing-ngl":           syntheticRouterLog(slices.Delete(slices.Clone(base), 10, 12), "41234"),
		"gpu-device":            syntheticRouterLog(slices.Replace(slices.Clone(base), 7, 8, "ROCm0"), "41234"),
		"gpu-layers":            syntheticRouterLog(slices.Replace(slices.Clone(base), 11, 12, "1"), "41234"),
		"duplicate-port":        syntheticRouterLog(append(slices.Clone(base), "--port", "52345"), "41234"),
		"duplicate-device":      syntheticRouterLog(append(slices.Clone(base), "--device", "none"), "41234"),
		"duplicate-offline":     syntheticRouterLog(append(slices.Clone(base), "--offline"), "41234"),
		"alias-override":        syntheticRouterLog(append(slices.Clone(base), "--gpu-layers=1"), "41234"),
		"alternate-spelling":    syntheticRouterLog(append(slices.Clone(base), "--n_gpu_layers", "99"), "41234"),
		"assigned-port":         syntheticRouterLog(append(slices.Clone(base), "--port=52345"), "41234"),
		"oversized-line":        good + strings.Repeat("x", maxRouterLineBytes),
		"oversized-log":         good + strings.Repeat("x\n", maxRouterLogBytes/2),
		"too-many-args":         syntheticRouterLog(append(slices.Clone(base), slices.Repeat([]string{"--jinja"}, maxRouterArgs)...), "41234"),
	} {
		t.Run(name, func(t *testing.T) {
			path := routerTestFile(t, data)
			// Identically malformed evidence must fail before comparison.
			if err := compareRouterLogs(path, path); err == nil {
				t.Fatal("accepted malformed matching logs")
			}
		})
	}
	for _, port := range []string{"", "0", "65536", "-1", "+41234", "041234", "41234x", "41234 9", "9999999999999999999999"} {
		t.Run("port-"+port, func(t *testing.T) {
			path := routerTestFile(t, syntheticRouterLog(routerTestArgs(port), port))
			if err := compareRouterLogs(path, path); err == nil {
				t.Fatal("accepted malformed port")
			}
		})
	}
}

func TestCompareRouterLogsReadErrors(t *testing.T) {
	good := routerTestFile(t, syntheticRouterLog(routerTestArgs("41234"), "41234"))
	for _, path := range []string{filepath.Join(t.TempDir(), "missing.log"), t.TempDir()} {
		if err := compareRouterLogs(path, good); err == nil || !strings.Contains(err.Error(), "baseline") {
			t.Fatalf("missing baseline error: %v", err)
		}
		if err := compareRouterLogs(good, path); err == nil || !strings.Contains(err.Error(), "candidate") {
			t.Fatalf("missing candidate error: %v", err)
		}
	}
}
