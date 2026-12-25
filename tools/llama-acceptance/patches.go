package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/project"
)

type patchReplay struct {
	Path           string `json:"path"`
	ContainerPath  string `json:"container_path"`
	SHA256         string `json:"sha256"`
	ExpectedSHA256 string `json:"production_sha256_guard,omitempty"`
	FrozenPath     string `json:"frozen_path"`
	BeforeTree     string `json:"before_tree,omitempty"`
	AfterTree      string `json:"after_tree,omitempty"`
	Status         string `json:"status"`
}

type patchPreparation struct {
	Schema           string        `json:"schema"`
	ProductionSHA256 string        `json:"production_containerfile_sha256"`
	SourceCommit     string        `json:"source_commit"`
	ExpectedTree     string        `json:"expected_final_tree"`
	InitialTree      string        `json:"initial_tree,omitempty"`
	ObservedTree     string        `json:"observed_final_tree,omitempty"`
	Patches          []patchReplay `json:"patches"`
	Status           string        `json:"status"`
	Phase            string        `json:"phase"`
	Error            string        `json:"error,omitempty"`
}

func runPreparePatches(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("llama-acceptance prepare-patches", flag.ContinueOnError)
	set.SetOutput(stderr)
	source := set.String("source", "", "absolute trusted local upstream Git worktree root or bare repository (read only)")
	out := set.String("out", "", "fresh private evidence directory below checkout build/")
	set.Usage = func() {
		fmt.Fprintln(stderr, "Usage: llama-acceptance prepare-patches --source /abs/local/upstream --out build/NEW\nReplay the production pin's ordered checked Git patches offline in an isolated index.\nNo fetch, submodule update, recipe execution, build, container or inference.")
		set.PrintDefaults()
	}
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if set.NArg() != 0 || *source == "" || *out == "" {
		return fmt.Errorf("prepare-patches requires --source and --out, with no positional arguments")
	}
	root, err := project.Root()
	if err != nil {
		return err
	}
	dir, err := preparePatches(ctx, root, *source, *out)
	if dir != "" {
		fmt.Fprintf(stdout, "Patch preparation evidence: %s\n", filepath.Join(dir, "prepare-patches.json"))
	}
	if err == nil {
		fmt.Fprintln(stdout, "PASS  ordered patch replay and pinned final tree. Build, native, inference and hardware gates remain separate.")
	}
	return err
}

// Only the explicitly reviewed COPY and adjacent check/apply syntax is supported.
// This is an instruction reader, never a shell interpreter: ambiguous recipe drift
// requires review rather than silently losing a late patch or changing its order.
func patchPlan(production []byte) (patchPreparation, error) {
	m := patchPreparation{Schema: "paracetamol.patch-preparation.v1", ProductionSHA256: hashBytes(production), Status: "FAIL", Phase: "production-contract"}
	commit, tree, err := nativeSourceContract(production)
	if err != nil {
		return m, err
	}
	m.SourceCommit, m.ExpectedTree = commit, tree
	instructions, err := nativeInstructions(production)
	if err != nil {
		return m, err
	}
	sourcePattern := regexp.MustCompile(`^applications/llama-cpp/[a-z0-9-]+\.patch$`)
	targetPattern := regexp.MustCompile(`^/opt/paracetamol/[a-z0-9-]+\.patch$`)
	applyPattern := regexp.MustCompile(`^git apply (--check )?(/opt/paracetamol/[a-z0-9-]+\.patch)$`)
	applyWord := regexp.MustCompile(`\bapply\b`)
	treePattern := regexp.MustCompile(`^test "\$\(git write-tree\)" = ([0-9a-f]{40})$`)
	digestClause := regexp.MustCompile(`^printf '%s\\n'\s+'([0-9a-f]{64})  (/opt/paracetamol/[a-z0-9-]+\.patch)'\s+\|\s+sha256sum (?:--check --strict|-c) -$`)
	copies := map[string]string{}
	digests := map[string]string{}
	sources, used := map[string]bool{}, map[string]bool{}
	stage, workdir, pending := "", "", ""
	guard := false
	for _, in := range instructions {
		switch in[0] {
		case "FROM":
			stage = strings.ToLower(strings.Fields(in[1])[2])
			workdir = ""
		case "ARG":
			if strings.HasPrefix(in[1], "LLAMA_CPP_COMMIT=") && stage != "" {
				return m, fmt.Errorf("stage overrides production LLAMA_CPP_COMMIT")
			}
		case "WORKDIR":
			if stage == "llama-builder" {
				workdir = in[1]
			}
		case "COPY", "ADD":
			if !strings.Contains(in[1], ".patch") {
				continue
			}
			parts := strings.Fields(in[1])
			if stage != "llama-builder" || in[0] != "COPY" || len(parts) != 2 || !sourcePattern.MatchString(parts[0]) || !targetPattern.MatchString(parts[1]) {
				return m, fmt.Errorf("unreviewed patch COPY syntax: %s %s", in[0], in[1])
			}
			if copies[parts[1]] != "" || sources[parts[0]] {
				return m, fmt.Errorf("duplicate patch COPY: %s", in[1])
			}
			copies[parts[1]], sources[parts[0]] = parts[0], true
		case "RUN":
			if applyWord.MatchString(in[1]) {
				for _, word := range strings.Fields(in[1]) {
					if word == "cd" || word == "pushd" || word == "popd" || strings.Contains(word, "GIT_DIR=") || strings.Contains(word, "GIT_WORK_TREE=") || strings.Contains(word, "GIT_COMMON_DIR=") {
						return m, fmt.Errorf("patch RUN changes its source directory")
					}
				}
			}
			for _, clause := range strings.Split(in[1], "&&") {
				clause = strings.TrimSpace(clause)
				if pending != "" && clause != "git apply "+pending {
					return m, fmt.Errorf("patch check must be immediately followed by its exact apply: %s", pending)
				}
				if applyWord.MatchString(clause) {
					match := applyPattern.FindStringSubmatch(clause)
					if match == nil || stage != "llama-builder" || workdir != "/opt/llama.cpp" || guard {
						return m, fmt.Errorf("unreviewed patch apply syntax or position: %s", clause)
					}
					target := match[2]
					if copies[target] == "" {
						return m, fmt.Errorf("patch apply has no preceding exact COPY: %s", target)
					}
					if match[1] != "" {
						if used[target] {
							return m, fmt.Errorf("duplicate patch apply: %s", target)
						}
						pending = target
					} else {
						if pending != target {
							return m, fmt.Errorf("unchecked patch apply: %s", target)
						}
						m.Patches = append(m.Patches, patchReplay{Path: copies[target], ContainerPath: target, Status: "pending", ExpectedSHA256: digests[target]})
						used[target], pending = true, ""
					}
				} else if strings.Contains(clause, ".patch") {
					match := digestClause.FindStringSubmatch(clause)
					if match == nil || stage != "llama-builder" || copies[match[2]] == "" || digests[match[2]] != "" || used[match[2]] {
						return m, fmt.Errorf("unreviewed patch digest guard: %s", clause)
					}
					digests[match[2]] = match[1]
				}
				if strings.Contains(clause, "git write-tree") {
					match := treePattern.FindStringSubmatch(clause)
					if match == nil || stage != "llama-builder" || guard || match[1] != tree {
						return m, fmt.Errorf("unreviewed final-tree guard: %s", clause)
					}
					guard = true
				}
			}
			if pending != "" {
				return m, fmt.Errorf("patch check/apply pair crosses RUN instructions: %s", pending)
			}
		}
	}
	if !guard || len(m.Patches) == 0 || len(used) != len(copies) {
		return m, fmt.Errorf("missing final-tree guard or unapplied patch COPY")
	}
	return m, nil
}

func preparePatches(ctx context.Context, root, source, out string) (dir string, resultErr error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(source) {
		return "", fmt.Errorf("--source must be an absolute existing local Git repository")
	}
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(source)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("--source must be an existing local Git repository directory")
	}
	planned, err := validateNewOutput(root, out)
	if err != nil {
		return "", err
	}
	if patchPathsOverlap(planned, source) {
		return "", fmt.Errorf("patch output must not overlap the upstream source repository")
	}
	objects, err := patchSourceObjects(ctx, root, source, planned)
	if err != nil {
		return "", err
	}
	dir, err = createOutput(root, out)
	if err != nil {
		return "", err
	}
	m := patchPreparation{Schema: "paracetamol.patch-preparation.v1", Status: "FAIL", Phase: "production-input"}
	defer func() {
		if resultErr != nil {
			m.Status, m.Error = "FAIL", resultErr.Error()
		}
		resultErr = errors.Join(resultErr, savePrivateJSON(filepath.Join(dir, "prepare-patches.json"), m))
	}()
	production, err := nativeReadInput(root, "Containerfile")
	if err != nil {
		return dir, err
	}
	if err := atomicfile.Write(filepath.Join(dir, "Containerfile"), production, 0o600, atomicfile.Create); err != nil {
		return dir, err
	}
	m, err = patchPlan(production)
	if err != nil {
		return dir, err
	}
	m.Phase = "freeze-patches"
	patchDir := filepath.Join(dir, "patches")
	if err := os.Mkdir(patchDir, 0o700); err != nil {
		return dir, err
	}
	for i := range m.Patches {
		p := &m.Patches[i]
		raw, err := nativeReadInput(root, p.Path)
		if err != nil {
			return dir, err
		}
		p.SHA256 = hashBytes(raw)
		p.FrozenPath = fmt.Sprintf("patches/%02d-%s", i+1, filepath.Base(p.Path))
		if err := atomicfile.Write(filepath.Join(dir, filepath.FromSlash(p.FrozenPath)), raw, 0o600, atomicfile.Create); err != nil {
			return dir, err
		}
	}
	for _, p := range m.Patches {
		if p.ExpectedSHA256 != "" && p.SHA256 != p.ExpectedSHA256 {
			return dir, fmt.Errorf("production SHA-256 guard for %s: expected %s, observed %s", p.Path, p.ExpectedSHA256, p.SHA256)
		}
	}
	m.Phase = "local-source"
	scratch := filepath.Join(dir, "git")
	if _, err := patchGit(ctx, dir, "", "init", "--bare", "--template=", "--object-format=sha1", scratch); err != nil {
		return dir, err
	}
	if err := atomicfile.Write(filepath.Join(scratch, "objects", "info", "alternates"), []byte(objects+"\n"), 0o600, atomicfile.Create); err != nil {
		return dir, err
	}
	git := func(args ...string) (string, error) { return patchGit(ctx, dir, scratch, args...) }
	objectType, err := git("cat-file", "-t", m.SourceCommit)
	if err != nil {
		return dir, fmt.Errorf("production pin unavailable locally (no fetch attempted): %w", err)
	}
	if strings.TrimSpace(objectType) != "commit" {
		return dir, fmt.Errorf("production source pin does not identify a commit")
	}
	initial, err := git("rev-parse", "--verify", m.SourceCommit+"^{tree}")
	if err != nil {
		return dir, err
	}
	m.InitialTree = strings.TrimSpace(initial)
	if _, err := git("read-tree", m.InitialTree); err != nil {
		return dir, err
	}
	before := m.InitialTree
	m.ObservedTree = before
	for i := range m.Patches {
		p := &m.Patches[i]
		p.BeforeTree, p.Status = before, "FAIL"
		m.Phase = "patch-check"
		path := filepath.Join(dir, filepath.FromSlash(p.FrozenPath))
		if _, err := git("apply", "--cached", "--check", "--", path); err != nil {
			return dir, fmt.Errorf("patch %d %s conflicts against tree %s: %w", i+1, p.Path, before, err)
		}
		m.Phase = "patch-apply"
		if _, err := git("apply", "--cached", "--", path); err != nil {
			return dir, fmt.Errorf("patch %d %s apply: %w", i+1, p.Path, err)
		}
		after, err := git("write-tree")
		if err != nil {
			return dir, err
		}
		p.AfterTree, m.ObservedTree = strings.TrimSpace(after), strings.TrimSpace(after)
		m.Phase = "patch-whitespace"
		if _, err := git("diff", "--cached", "--check", before, "--"); err != nil {
			return dir, fmt.Errorf("patch %d %s whitespace check: %w", i+1, p.Path, err)
		}
		before, p.Status = p.AfterTree, "PASS"
	}
	m.Phase = "final-tree"
	if m.ObservedTree != m.ExpectedTree {
		return dir, fmt.Errorf("stale final-tree guard or source drift: expected %s, observed %s. Review source and guards before updating any identity", m.ExpectedTree, m.ObservedTree)
	}
	m.Status, m.Phase = "PASS", "complete"
	return dir, nil
}

// A linked worktree's object store can live outside the supplied root.
// Check both locations before creating even the evidence directory.
func patchSourceObjects(ctx context.Context, root, source, planned string) (string, error) {
	probe := func(flag string) (string, error) {
		raw, err := patchGit(ctx, root, "", "-C", source, "rev-parse", "--path-format=absolute", flag)
		return strings.TrimSuffix(raw, "\n"), err
	}
	bare, err := probe("--is-bare-repository")
	if err != nil {
		return "", err
	}
	common, err := probe("--git-common-dir")
	if err != nil {
		return "", err
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return "", err
	}
	top := common
	if bare != "true" {
		if top, err = probe("--show-toplevel"); err != nil {
			return "", err
		}
	}
	if top != source {
		return "", fmt.Errorf("--source must be the upstream worktree root or a bare repository")
	}
	objects, err := filepath.EvalSymlinks(filepath.Join(common, "objects"))
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(objects, "\r\n") || patchPathsOverlap(planned, common) || patchPathsOverlap(planned, objects) {
		return "", fmt.Errorf("unsupported or overlapping upstream object directory")
	}
	return objects, nil
}

func patchPathsOverlap(a, b string) bool {
	below := func(a, b string) bool {
		rel, err := filepath.Rel(a, b)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return below(a, b) || below(b, a)
}

func patchGit(ctx context.Context, dir, repository string, args ...string) (string, error) {
	// Drop all inherited Git overrides, including index/object/config injection,
	// replacement refs and tracing. Disable lazy objects and every transport.
	env := []string{}
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "GIT_") {
			env = append(env, value)
		}
	}
	env = append(env,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=", "TMPDIR="+dir)
	prefix := []string{
		"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false", "-c", "core.attributesFile=/dev/null", "-c", "protocol.allow=never",
	}
	if repository != "" {
		prefix = append(prefix, "--git-dir="+repository)
		env = append(env, "GIT_INDEX_FILE="+filepath.Join(repository, "index"))
	}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	cmd.Dir, cmd.Env = dir, env
	// Keep any Git warnings out of parsed paths and tree IDs.
	raw, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			raw = append(raw, exit.Stderr...)
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}
