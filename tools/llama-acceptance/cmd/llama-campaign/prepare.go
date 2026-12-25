package main

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/benchmark"
	"paracetamol/internal/catalog"
	"paracetamol/internal/config"
	"paracetamol/internal/gateway"
	"paracetamol/internal/identity"
	"paracetamol/internal/platform"
	"paracetamol/tools/llama-acceptance/internal/coding"
	"paracetamol/tools/llama-acceptance/internal/contract"
	"paracetamol/tools/llama-acceptance/internal/guard"
	"paracetamol/tools/llama-acceptance/internal/output"
	"paracetamol/tools/llama-acceptance/internal/scenarios"
	"paracetamol/tools/llama-acceptance/internal/session"
)

const legacySchema = "paracetamol.llama-campaign.v1"
const shadowSchema = "paracetamol.llama-campaign.v2"
const planSchema = "paracetamol.llama-campaign.v3"
const checker = "llama-acceptance"
const smoke = "engine-smoke"

type plan struct {
	Schema      string              `json:"schema"`
	Spec        spec                `json:"spec"`
	Maintenance *roster             `json:"maintenance,omitempty"`
	Tuples      map[string]string   `json:"tuples_sha256,omitempty"`
	Groups      []group             `json:"groups"`
	Boot        string              `json:"boot_sha256"`
	Tools       map[string]string   `json:"tools_sha256"`
	Prepared    map[string]prepared `json:"prepared"`
}

type prepared struct {
	Revision      string            `json:"revision"`
	Source        string            `json:"source"`
	Tree          string            `json:"patched_tree"`
	Patches       string            `json:"patches"`
	ROCm          string            `json:"rocm"`
	ControllerSHA string            `json:"controller_sha256"`
	Evidence      map[string]string `json:"prerequisites_sha256"`
	Inventory     map[string]string `json:"inventory"`
	Templates     map[string]string `json:"templates_sha256"`
}

func hexID(id string, n int) bool {
	_, err := hex.DecodeString(id)
	return len(id) == n && strings.ToLower(id) == id && err == nil
}

func rawID(id string) string { return strings.TrimPrefix(id, "sha256:") }
func sha(b []byte) string    { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func realPath(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(path) || resolved != path {
		return fmt.Errorf("require an absolute canonical path without symlinks: %s", path)
	}
	return nil
}

func belowBuild(root, path string) bool {
	rel, err := filepath.Rel(filepath.Join(root, "build"), path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func digest(path string) (string, error) {
	if err := realPath(path); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("require nonempty regular file %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func toolDigest(path, main string) (string, error) {
	sum, err := digest(path)
	if err != nil {
		return "", err
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil || info.Path != main {
		return "", fmt.Errorf("%s must be the compiled %s executable", path, main)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode()&0111 == 0 {
		return "", fmt.Errorf("not executable: %s", path)
	}
	return sum, nil
}

// These probes only read local metadata. No git checkout, build, container,
// model request, installer or persistent directory creation belongs in plan.
func probe(ctx context.Context, exe string, args ...string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, exe, args...)
	env, err := session.Environment(os.Environ(), false)
	if err != nil {
		return "", err
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", exe, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func inspectImage(ctx context.Context, ref, id string) (map[string]string, error) {
	if strings.HasPrefix(ref, "-") || ref == "" || !hexID(rawID(id), 64) {
		return nil, fmt.Errorf("require a local image reference and full immutable SHA-256 ID")
	}
	raw, err := probe(ctx, "podman", "image", "inspect", ref)
	if err != nil {
		return nil, err
	}
	var images []struct {
		ID     string `json:"Id"`
		Config struct{ Labels map[string]string }
	}
	if json.Unmarshal([]byte(raw), &images) != nil || len(images) != 1 || rawID(images[0].ID) != rawID(id) {
		return nil, fmt.Errorf("image %s differs from reviewed ID", ref)
	}
	return images[0].Config.Labels, nil
}

func checkHost(ctx context.Context, s spec) (string, error) {
	nodes, err := platform.SelectRenderNodes([]string{s.RenderNode})
	if err != nil || len(nodes) != 1 || nodes[0] != s.RenderNode || platform.ModelProfile("auto", nodes) != "strix-halo" {
		return "", fmt.Errorf("require one exact Strix Halo render node, got %q", s.RenderNode)
	}
	if err := platform.CheckAMDDeviceAccess(nodes); err != nil {
		return "", err
	}
	if err := realPath(s.DataDir); err != nil {
		return "", err
	}
	if err := benchmark.PortAvailable(s.Port); err != nil {
		return "", err
	}
	if available, err := guard.AvailableMemory(); err != nil || available < 8<<30 {
		return "", fmt.Errorf("8 GiB available memory guard unavailable or failed")
	}
	_, stop, err := guard.StartKernel(ctx, "")
	if err != nil {
		return "", err
	}
	if err := stop(); err != nil {
		return "", err
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || len(strings.TrimSpace(string(boot))) != 36 {
		return "", fmt.Errorf("cannot verify boot identity")
	}
	rootless, err := probe(ctx, "podman", "info", "--format", "{{.Host.Security.Rootless}}")
	if err != nil {
		return "", err
	}
	if rootless != "true" {
		return "", fmt.Errorf("require rootless Podman")
	}
	return sha([]byte(strings.TrimSpace(string(boot)))), nil
}

func checkGraders(ctx context.Context, s spec) error {
	for _, grader := range []struct{ id, label, version string }{
		{s.SmokeGrader, "engine-smoke", "paracetamol.engine-smoke.v1"},
		{s.CodingGrader, "llama-acceptance", coding.Version},
	} {
		labels, err := inspectImage(ctx, rawID(grader.id), grader.id)
		if err != nil {
			return err
		}
		if labels["io.github.fff7d1bc.paracetamol."+grader.label+".grader"] != grader.version {
			return fmt.Errorf("%s grader label mismatch", grader.label)
		}
	}
	return nil
}

func (b build) prerequisites(root string) (map[string]string, error) {
	hashes := map[string]string{}
	gates := map[string]bool{}
	for _, c := range b.Checks {
		if c.Gate != "build" && c.Gate != "cpu" && c.Gate != "native" && c.Gate != "cpu-router" {
			return nil, fmt.Errorf("unknown prerequisite %q", c.Gate)
		}
		if c.Gate == "cpu-router" && gates[c.Gate] {
			return nil, fmt.Errorf("require exactly one tiny CPU router log for %s", b.Image)
		}
		if !(c.Status == contract.Pass && c.KnownIssue == "") && !(c.Gate == "native" && c.Status == contract.Fail && strings.TrimSpace(c.KnownIssue) != "") {
			return nil, fmt.Errorf("%s blocked. Require reviewed PASS or a documented native negative control", c.Gate)
		}
		if hashes[c.File] != "" || (!belowBuild(root, c.File) && !belowBuild(b.Checkout, c.File)) {
			return nil, fmt.Errorf("require distinct prerequisite evidence below checkout build/: %s", c.File)
		}
		sum, err := digest(c.File)
		if err != nil {
			return nil, err
		}
		hashes[c.File] = sum
		gates[c.Gate] = true
	}
	if len(gates) != 4 {
		return nil, fmt.Errorf("require reviewed build, cpu, cpu-router and native evidence for %s", b.Image)
	}
	return hashes, nil
}

func (b build) routerLog() string {
	for _, c := range b.Checks {
		if c.Gate == "cpu-router" {
			return c.File
		}
	}
	return ""
}

// Each prerequisite is an assessment of one build. A candidate may repair
// a documented baseline defect, but may not introduce a new native failure.
func (s spec) matchPrerequisites() error {
	baseline := map[string]bool{}
	negative := map[string]int{}
	for _, c := range s.Baseline.Checks {
		baseline[c.File] = true
		if c.Gate == "native" && c.Status == contract.Fail {
			negative[c.KnownIssue]++
		}
	}
	for _, c := range s.Candidate.Checks {
		if baseline[c.File] {
			return fmt.Errorf("baseline and candidate share prerequisite evidence %s", c.File)
		}
		if c.Gate == "native" && c.Status == contract.Fail {
			negative[c.KnownIssue]--
			if negative[c.KnownIssue] < 0 {
				return fmt.Errorf("unmatched candidate native failure %q", c.KnownIssue)
			}
		}
	}
	return nil
}

func (b build) checkSource(ctx context.Context) (prepared, error) {
	var p prepared
	if err := realPath(b.Checkout); err != nil {
		return p, err
	}
	if !belowBuild(b.Checkout, b.Controller) {
		return p, fmt.Errorf("controller must be inside its source checkout build/")
	}
	var err error
	if p.ControllerSHA, err = toolDigest(b.Controller, "paracetamol"); err != nil {
		return p, err
	}
	git := func(args ...string) (string, error) {
		return probe(ctx, "git", append([]string{"--no-optional-locks", "-C", b.Checkout}, args...)...)
	}
	if top, err := git("rev-parse", "--show-toplevel"); err != nil || top != b.Checkout {
		return p, fmt.Errorf("expected a Git checkout root at %s", b.Checkout)
	}
	if state, err := git("status", "--porcelain"); err != nil || state != "" {
		return p, fmt.Errorf("require a clean reviewed checkout at %s", b.Checkout)
	}
	if p.Revision, err = git("rev-parse", "HEAD"); err != nil {
		return p, err
	}
	labels, err := inspectImage(ctx, b.Image, b.ImageID)
	if err != nil {
		return p, err
	}
	ns := identity.LabelNamespace
	p.Source = labels["org.opencontainers.image.revision"]
	p.Tree = labels[ns+".llama-cpp.source-tree"]
	p.Patches = labels[ns+".llama-cpp.patches"]
	p.ROCm = labels[ns+".rocm.version"]
	if !hexID(p.Source, 40) || !hexID(p.Tree, 40) || p.Patches == "" || p.ROCm == "" || !slices.Contains(strings.Split(labels[ns+".gpu.targets"], ","), "gfx1151") || labels[ns+".llama-acceptance.trace"] != "" || labels[ns+".llama-acceptance.control"] != "" {
		return p, fmt.Errorf("require ordinary gfx1151 production image with exact source and patch labels")
	}
	recipe, err := os.ReadFile(filepath.Join(b.Checkout, "Containerfile"))
	if err != nil {
		return p, err
	}
	for _, expected := range []string{"ARG LLAMA_CPP_COMMIT=" + p.Source + "\n", "ARG ROCM_VERSION=" + p.ROCm + "\n", ns + `.llama-cpp.source-tree="` + p.Tree + `"`, ns + `.llama-cpp.patches="` + p.Patches + `"`} {
		if strings.Count(string(recipe), expected) != 1 {
			return p, fmt.Errorf("image labels differ from checkout recipe for %s", b.Image)
		}
	}
	return p, nil
}

func (p *prepared) inventory(b build, selection plan) error {
	catalogAll, err := catalog.Load(filepath.Join(b.Checkout, "catalog", "catalog.json"))
	if err != nil {
		return err
	}
	tuples, err := selection.Maintenance.fingerprints(b.Checkout, catalogAll, selection.Groups)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(tuples, selection.Tuples) {
		return fmt.Errorf("selected model inputs differ from coordinator checkout")
	}
	s := selection.Spec
	registries := map[bool]gateway.Registry{}
	p.Inventory, p.Templates = map[string]string{}, map[string]string{}
	for _, g := range selection.Groups {
		if p.Inventory[g.Preset] != "" {
			continue
		}
		experimental := presets[g.Preset].Experimental
		registry, ok := registries[experimental]
		if !ok {
			visible := catalogAll
			if !experimental {
				visible = catalogAll.WithoutExperimentalLlamaPresets()
			}
			registry, _, err = gateway.BuildRegistry(visible, s.DataDir, []string{"llama-cpp"}, "strix-halo", []string{s.RenderNode}, "rocm")
			if err != nil {
				return err
			}
			registries[experimental] = registry
		}
		model := presets[g.Preset].Model
		if _, ok := registry.Lookup(model); !ok {
			return fmt.Errorf("require verified and schedulable %s", model)
		}
		p.Inventory[g.Preset] = registry.Fingerprint
		p.Templates[g.Preset], err = templateDigest(b.Checkout, catalogAll.LlamaPresets[model])
		if err != nil {
			return err
		}
	}
	return nil
}

func prepare(ctx context.Context, root, exe string, s spec) (plan, error) {
	if s.Port == 0 {
		s.Port = config.DefaultGatewayPort
	}
	if s.Port < 1 || s.Port > 65535 {
		return plan{}, fmt.Errorf("invalid port")
	}
	if rawID(s.Baseline.ImageID) == rawID(s.Candidate.ImageID) {
		return plan{}, fmt.Errorf("a campaign requires distinct baseline and candidate images")
	}
	if err := s.matchPrerequisites(); err != nil {
		return plan{}, err
	}
	preparedArms := map[string]prepared{}
	for _, letter := range []string{"A", "B"} {
		evidence, err := s.arm(letter).prerequisites(root)
		if err != nil {
			return plan{}, err
		}
		preparedArms[letter] = prepared{Evidence: evidence}
	}
	if err := compareRouterLogs(s.Baseline.routerLog(), s.Candidate.routerLog()); err != nil {
		return plan{}, fmt.Errorf("tiny CPU router worker comparison: %w", err)
	}
	p, err := scope(root, s, requireLimits)
	if err != nil {
		return plan{}, err
	}
	p.Prepared, p.Tools = preparedArms, map[string]string{}
	for _, name := range []string{"llama-campaign", checker, smoke} {
		path, main := filepath.Join(filepath.Dir(exe), name), "paracetamol/tools/"+name
		if name == "llama-campaign" {
			path, main = exe, "paracetamol/tools/llama-acceptance/cmd/llama-campaign"
		}
		if p.Tools[name], err = toolDigest(path, main); err != nil {
			return p, err
		}
	}
	if err := scenarios.ValidateFixtures(); err != nil {
		return p, err
	}
	if err := coding.ValidateFixtures(); err != nil {
		return p, err
	}
	if p.Boot, err = checkHost(ctx, s); err != nil {
		return p, err
	}
	if err := checkGraders(ctx, s); err != nil {
		return p, err
	}
	for _, letter := range []string{"A", "B"} {
		arm := s.arm(letter)
		a, err := arm.checkSource(ctx)
		if err != nil {
			return p, err
		}
		a.Evidence = p.Prepared[letter].Evidence
		if err := a.inventory(arm, p); err != nil {
			return p, err
		}
		p.Prepared[letter] = a
	}
	a, b := p.Prepared["A"], p.Prepared["B"]
	if a.ROCm != b.ROCm && !s.broad() {
		return p, fmt.Errorf("ROCm version changed. Require rocm, shared or unknown coverage")
	}
	if !reflect.DeepEqual(a.Inventory, b.Inventory) || !reflect.DeepEqual(a.Templates, b.Templates) {
		return p, fmt.Errorf("gateway inventory or selected templates differ across checkouts")
	}
	return p, nil
}

func (p plan) work(id, letter string) string {
	return filepath.Join(p.Spec.arm(letter).Checkout, "build", "llama-campaign-"+id+"-"+letter)
}

// The checker finds resources from its executable. Each source checkout
// therefore gets its own byte-identical frozen copy, even on the same host.
func (p plan) freeze(ctx context.Context, exe, id string) error {
	for _, letter := range []string{"A", "B"} {
		root := p.Spec.arm(letter).Checkout
		dir, err := output.Create(root, p.work(id, letter))
		if err != nil {
			return err
		}
		for _, name := range []string{checker, smoke} {
			data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), name))
			if err != nil || sha(data) != p.Tools[name] {
				return fmt.Errorf("changed %s before freeze", name)
			}
			if err := atomicfile.Write(filepath.Join(dir, name), data, 0500, atomicfile.Create); err != nil {
				return err
			}
		}
		if _, err := probe(ctx, filepath.Join(dir, checker), "self-test", "--source-only"); err != nil {
			return err
		}
	}
	return nil
}
