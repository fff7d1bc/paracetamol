package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"paracetamol/internal/benchmark"
	"paracetamol/internal/catalog"
	"paracetamol/internal/config"
	"paracetamol/internal/content"
	"paracetamol/internal/controlerr"
	"paracetamol/internal/gateway"
	"paracetamol/internal/identity"
	"paracetamol/internal/platform"
	"paracetamol/internal/podman"
	"paracetamol/internal/runtime"
	"paracetamol/internal/storage"
	"paracetamol/internal/textmodel"
)

type intList []int

type speculativeThinking struct {
	Client string `json:"client"`
	Native string `json:"native"`
}

type speculativeProfileSetting struct {
	Profile string `json:"profile"`
	Value   string `json:"value"`
}

type speculativeDefinition struct {
	SourceIdentity       string                      `json:"source_identity"`
	Image                benchmark.ImageIdentity     `json:"image"`
	Model                benchmark.ModelIdentity     `json:"model"`
	DraftModel           *benchmark.ModelIdentity    `json:"draft_model,omitempty"`
	Profile              string                      `json:"profile"`
	Backend              string                      `json:"backend"`
	RenderNodes          []string                    `json:"render_nodes"`
	Preset               string                      `json:"preset"`
	SpeculativeType      string                      `json:"speculative_type"`
	IncumbentDepth       int64                       `json:"incumbent_depth"`
	Depths               []int                       `json:"depths"`
	ContextDepths        []int                       `json:"context_depths"`
	Repetitions          int                         `json:"repetitions"`
	GenerationTokens     int                         `json:"generation_tokens"`
	Seed                 int                         `json:"seed"`
	ServerContext        int                         `json:"server_context"`
	Thinking             speculativeThinking         `json:"thinking"`
	Jinja                bool                        `json:"jinja"`
	ReasoningPreserve    bool                        `json:"reasoning_preserve"`
	ReasoningControl     string                      `json:"reasoning_control"`
	ChatTemplate         string                      `json:"chat_template"`
	SamplingPolicy       string                      `json:"sampling_policy"`
	SamplingDefaults     json.RawMessage             `json:"sampling_defaults,omitempty"`
	RequestSampling      map[string]any              `json:"request_sampling,omitempty"`
	FlashPolicy          []speculativeProfileSetting `json:"flash_policy"`
	KVCachePolicy        []speculativeProfileSetting `json:"kv_cache_policy"`
	ModelLoadPolicy      []speculativeProfileSetting `json:"model_load_policy"`
	DraftProbabilityMin  float64                     `json:"draft_probability_min"`
	DraftBackendSampling string                      `json:"draft_backend_sampling"`
	NgramSimple          bool                        `json:"ngram_simple"`
	GraphOptimization    bool                        `json:"graph_optimization"`
	DisableGraphs        bool                        `json:"disable_graphs"`
	Poll                 int                         `json:"poll"`
	NoHost               bool                        `json:"no_host"`
	FlashAttention       string                      `json:"flash_attention"`
	CacheTypeK           string                      `json:"cache_type_k"`
	CacheTypeV           string                      `json:"cache_type_v"`
	BatchSize            int                         `json:"batch_size"`
	UBatchSize           int                         `json:"ubatch_size"`
}

type speculativeResult struct {
	Schema      string                             `json:"schema"`
	SuiteID     string                             `json:"suite_id"`
	Fingerprint string                             `json:"fingerprint"`
	Definition  speculativeDefinition              `json:"definition"`
	Status      string                             `json:"status"`
	StartedAt   string                             `json:"started_at"`
	FinishedAt  string                             `json:"finished_at,omitempty"`
	Trials      []benchmark.SpeculativeTrial       `json:"trials"`
	Summary     benchmark.SpeculativeSummaryResult `json:"summary"`
}

var speculativeBenchmarkContainer = identity.Container("llama-cpp-speculative-benchmark")

func (values *intList) String() string {
	parts := make([]string, len(*values))
	for index, value := range *values {
		parts[index] = fmt.Sprint(value)
	}
	return strings.Join(parts, ",")
}
func (values *intList) Set(value string) error {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return err
	}
	*values = append(*values, parsed)
	return nil
}

func (app *App) benchmarkSpeculative(args []string) error {
	set := app.flags("benchmark llama-cpp speculative", usage("benchmark", "llama-cpp", "speculative", "--preset PRESET", "[OPTIONS]"))
	presetID := set.String("preset", "", "installed speculative preset")
	var depths, contexts intList
	set.Var(&depths, "draft-depth", "draft depth; repeatable")
	set.Var(&contexts, "context-depth", "target prompt depth; repeatable")
	repetitions := set.Int("repetitions", 3, "fresh repetitions per condition")
	generation := set.Int("generation-tokens", 512, "maximum generated tokens")
	seed := set.Int("seed", 42, "first request seed")
	contextSize := set.Int("context", 131072, "server context")
	thinking := set.String("thinking", "", "off, minimal, low, medium, high, xhigh, or max")
	draftProbability := set.Float64("draft-probability-min", 0, "minimum draft probability")
	draftSampling := set.String("draft-backend-sampling", "on", "on or off")
	ngram := set.Bool("ngram-simple", false, "try draftless n-gram matching first")
	graphOptimization := set.Bool("graph-optimization", false, "enable graph optimizer")
	disableGraphs := set.Bool("disable-graphs", false, "disable graph capture")
	poll := set.Int("poll", -1, "worker polling level 0 through 100")
	noHost := set.Bool("no-host", false, "bypass host buffers")
	flash := set.String("flash-attn", "preset", "preset, on, off, or auto")
	cacheK := set.String("cache-type-k", "preset", "preset, f16, q8_0, or q4_0")
	cacheV := set.String("cache-type-v", "preset", "preset, f16, q8_0, or q4_0")
	batch := set.Int("batch-size", 2048, "logical batch size")
	ubatch := set.Int("ubatch-size", 512, "physical microbatch size")
	profileFlag := set.String("profile", "auto", "GPU execution profile")
	backend := set.String("backend", "rocm", "rocm or vulkan")
	var nodes stringList
	set.Var(&nodes, "render-node", "exact GPU render node; repeatable")
	portText := set.String("port", "8190", "private benchmark server port")
	dataFlag := set.String("data-dir", "", "persistent data directory")
	imageFlag := set.String("image", "", "override llama.cpp image")
	output := set.String("output", "", "new checkpoint JSON")
	resume := set.String("resume", "", "resume a compatible Go checkpoint")
	keepGoing := set.Bool("keep-going", false, "continue after failed trial")
	unconfined := set.Bool("unconfined", false, "disable seccomp")
	dryRun := set.Bool("dry-run", false, "print the complete sweep")
	if err := parseFlags(set, args); err != nil {
		return err
	}
	if len(set.Args()) > 0 {
		return controlerr.Usage("speculative benchmark accepts no positional arguments")
	}
	if *presetID == "" {
		return set.usageError("--preset is required")
	}
	if *output != "" && *resume != "" {
		return controlerr.Usage("--output and --resume are mutually exclusive")
	}
	if *dryRun && *resume != "" {
		return controlerr.Usage("--resume cannot be combined with --dry-run")
	}
	var err error
	var result speculativeResult
	resultPath := ""
	if *resume != "" {
		resultPath, err = filepath.Abs(*resume)
		if err != nil {
			return err
		}
		if err := benchmark.ReadJSON(resultPath, &result, true); err != nil {
			return err
		}
		if err := validateSpeculativeEnvelope(result); err != nil {
			return err
		}
	} else if *output != "" {
		resultPath, err = absoluteNewPath(*output)
		if err != nil {
			return err
		}
	}
	managed, err := app.visibleCatalog()
	if err != nil {
		return err
	}
	preset, ok := managed.LlamaPresets[*presetID]
	if !ok {
		if err := app.experimentalPresetError(*presetID); err != nil {
			return err
		}
		return controlerr.Usage("unknown llama.cpp preset %q", *presetID)
	}
	if preset.SpeculativeType == "" {
		return controlerr.Usage("preset %q does not enable speculative decoding", *presetID)
	}
	if !preset.AgentTools {
		return controlerr.Usage("preset %q has no reviewed Chat Completions policy", *presetID)
	}
	for _, policy := range preset.ModelLoad {
		if policy == catalog.LlamaModelLoadStreamTokenEmbedding {
			// This sweep can override strategy, depth, batch and cache policy;
			// it cannot preserve the streamed preset's fixed accepted tuple.
			return controlerr.Usage("preset %q uses stream-token-embedding with a reviewed depth-3 DFlash tuple; direct speculative sweeps are unsupported; use gateway-based probes instead", *presetID)
		}
	}
	maximumDepth := 15
	if preset.SpeculativeType == "draft-mtp" {
		maximumDepth = 8
	}
	if len(depths) == 0 {
		for depth := 1; depth <= maximumDepth; depth++ {
			depths = append(depths, depth)
		}
	}
	if err := validateUniqueRange(depths, 1, maximumDepth, "--draft-depth"); err != nil {
		return err
	}
	if len(contexts) == 0 {
		contexts = intList{4096, 32768, 65536, 122880}
	}
	if err := validateUniqueRange(contexts, 1, math.MaxInt, "--context-depth"); err != nil {
		return err
	}
	sort.Ints(depths)
	sort.Ints(contexts)
	if *repetitions < 1 || *generation < 1 || *batch < 1 || *ubatch < 1 || *ubatch > *batch {
		return controlerr.Usage("repetitions, generation, and batch sizes must be positive; ubatch must not exceed batch")
	}
	if *seed < 0 || int64(*seed)+int64(*repetitions)-1 > math.MaxInt32 {
		return controlerr.Usage("seed range must fit a signed 32-bit integer")
	}
	if *draftProbability < 0 || *draftProbability > 1 {
		return controlerr.Usage("--draft-probability-min must be between 0 and 1")
	}
	if (setWasSet(set, "poll") && *poll < 0) || *poll > 100 {
		return controlerr.Usage("--poll must be between 0 and 100")
	}
	if *contextSize < 1 || int64(*contextSize) > preset.DefaultContext || contexts[len(contexts)-1]+*generation+1024 > *contextSize {
		return controlerr.Usage("server context must fit the largest prompt, generation allowance, and 1024-token margin within the preset limit")
	}
	for value, choices := range map[string][]string{*draftSampling: {"on", "off"}, *flash: {"preset", "on", "off", "auto"}, *cacheK: {"preset", "f16", "q8_0", "q4_0"}, *cacheV: {"preset", "f16", "q8_0", "q4_0"}, *backend: {"rocm", "vulkan"}} {
		if err := requireChoice(value, "speculative benchmark setting", choices...); err != nil {
			return err
		}
	}
	if (*cacheK == "preset") != (*cacheV == "preset") || *cacheK != "preset" && *cacheK != *cacheV {
		return controlerr.Usage("key and value caches must both use preset or the same explicit type")
	}
	if *cacheV != "preset" && *cacheV != "f16" && *flash != "on" {
		return controlerr.Usage("a quantized value cache requires --flash-attn on")
	}
	profile := *profileFlag
	if err := platform.ValidateProfile(profile); err != nil || profile == "cpu" {
		return controlerr.Usage("speculative sweeps require a valid GPU profile")
	}
	// A sweep checkpoint binds the host source as well as model and image
	// bytes. Reject Git-free copies before host probes or workload planning.
	sourceIdentity, err := app.projectSourceIdentity()
	if err != nil {
		return err
	}
	selectedNodes, err := app.resolveDevices(profile, nodes, nodes != nil)
	if err != nil {
		return err
	}
	modelProfile := platform.ModelProfile(profile, selectedNodes)
	if supported := preset.RuntimeBackends(modelProfile); !setWasSet(set, "backend") && !preset.SupportsRuntime(*backend, modelProfile) && len(supported) > 0 {
		*backend = supported[0]
	}
	if !preset.SupportsRuntime(*backend, modelProfile) {
		return controlerr.Usage("llama.cpp preset %q does not support backend %s on profile %s", *presetID, *backend, modelProfile)
	}
	port, err := config.ValidatePort(*portText)
	if err != nil {
		return err
	}
	level := *thinking
	modelCapabilities := textmodel.FromLlamaPreset(*presetID, preset)
	if level == "" {
		level = textmodel.ReasoningDefault(modelCapabilities)
	}
	if !slices.Contains(textmodel.ReasoningLevels(modelCapabilities), level) {
		return controlerr.Usage("thinking level %q is not supported by %s", level, *presetID)
	}
	nativeReasoning := level
	if level == "off" {
		nativeReasoning = "off"
	} else if preset.ReasoningControl == "toggle" {
		nativeReasoning = "on"
	}
	dataRoot, err := app.resolveManagedDataRoot(*dataFlag)
	if err != nil {
		return err
	}
	bundle := managed.Bundles[preset.Bundle]
	if _, err := content.RequireBundle(managed, bundle, dataRoot); err != nil {
		return controlerr.New("preset %q is not installed: %v", *presetID, err)
	}
	artifact := managed.Artifacts[preset.Artifact]
	modelIdentity := managedModelIdentity(dataRoot, *presetID, artifact)
	managedDraft := ""
	var draftIdentity *benchmark.ModelIdentity
	if preset.DraftArtifact != "" {
		draftArtifact := managed.Artifacts[preset.DraftArtifact]
		managedDraft = draftArtifact.Destination
		identity := managedModelIdentity(dataRoot, "", draftArtifact)
		draftIdentity = &identity
	}
	application, _ := config.ApplicationByID("llama-cpp")
	image := firstNonEmpty(*imageFlag, application.Image)
	flashPolicy := preset.FlashAttention
	if *flash != "preset" {
		flashPolicy = map[string]string{}
		for _, candidate := range platform.ProfileIDs() {
			flashPolicy[candidate] = *flash
		}
	}
	kvPolicy := preset.KVCache
	if *cacheK != "preset" {
		kvPolicy = map[string]string{}
		for _, candidate := range platform.ProfileIDs() {
			kvPolicy[candidate] = *cacheK
		}
	}
	samplingDefaults := map[string]any{}
	requestSampling := managed.SamplingPolicies[preset.SamplingPolicy].Defaults(nativeReasoning != "off")
	var samplingJSON json.RawMessage
	if preset.SamplingPolicy != "" {
		policy := managed.SamplingPolicies[preset.SamplingPolicy]
		samplingDefaults = map[string]any{"thinking": policy.Thinking, "non_thinking": policy.NonThinking}
		encoded, err := json.Marshal(samplingDefaults)
		if err != nil {
			return fmt.Errorf("encode sampling policy: %w", err)
		}
		samplingJSON = encoded
	}
	commands := map[int][]string{}
	for _, depth := range depths {
		extra := []string{"--spec-draft-p-min", fmt.Sprint(*draftProbability), "--batch-size", fmt.Sprint(*batch), "--ubatch-size", fmt.Sprint(*ubatch)}
		if *draftSampling == "off" {
			extra = append(extra, "--no-spec-draft-backend-sampling")
		}
		if *ngram {
			extra = append(extra, "--spec-type", "ngram-simple")
		}
		if *poll >= 0 {
			extra = append(extra, "--poll", fmt.Sprint(*poll))
		}
		if *noHost {
			extra = append(extra, "--no-host")
		}
		environment := []string{}
		if *graphOptimization {
			environment = append(environment, "GGML_CUDA_GRAPH_OPT=1")
		}
		if *disableGraphs {
			environment = append(environment, "GGML_CUDA_DISABLE_GRAPHS=1")
		}
		command, err := runtime.LlamaCommand(runtime.LlamaOptions{Slots: 1, Image: image, Profile: profile, Mode: "server", DataDir: dataRoot, Backend: *backend, ManagedModel: artifact.Destination, ManagedDraft: managedDraft, SpeculativeType: preset.SpeculativeType, SpeculativeNgramFirst: preset.SpeculativeNgramFirst, DraftTokens: int64(depth), ContextOverrideArchitectures: preset.ContextOverrideArchitectures, Jinja: preset.Jinja, ReasoningPreserve: preset.ReasoningPreserve, ChatTemplate: preset.ChatTemplate, ProfileFlashAttention: flashPolicy, ProfileKVCache: kvPolicy, ProfileModelLoad: preset.ModelLoad, AllowedProfiles: preset.BackendProfiles[*backend], RenderNodes: selectedNodes, Listen: "127.0.0.1", Port: port, Context: int64(*contextSize), Detach: true, Unconfined: *unconfined, ContainerName: speculativeBenchmarkContainer, ContainerRole: "benchmark", AutoRemove: false, Arguments: extra, Environment: environment}, app.podman().SELinuxVolumeSuffix(app.Context))
		if err != nil {
			return err
		}
		commands[depth] = command
	}
	requestCount := len(depths) * len(contexts) * *repetitions
	terminal := app.terminal(app.Stdout)
	fmt.Fprintf(app.Stdout, "%s %s\n%s %s, depths %s, targets %s, %d repetitions (%d requests)\n%s %s, seed %d, %d generated tokens, context %d, parallel 1\n", terminal.Label("Model:"), *presetID, terminal.Label("Parameters:"), preset.SpeculativeType, depths.String(), contexts.String(), *repetitions, requestCount, terminal.Label("Condition:"), level, *seed, *generation, *contextSize)
	if *dryRun {
		for _, depth := range depths {
			command, _, err := podman.WithLaunchIdentity(commands[depth])
			if err != nil {
				return err
			}
			fmt.Fprintf(app.Stdout, "\n%s %d\n  %s\n", terminal.Label("Draft depth:"), depth, terminal.Command(shellJoin(command)))
		}
		fmt.Fprintln(app.Stdout, terminal.Muted("Shown launch identities are examples; every actual trial receives a fresh identity."))
		fmt.Fprintln(app.Stdout, terminal.Muted("No container was started and no checkpoint was written."))
		return nil
	}
	if err := app.podman().RequireRootless(app.Context); err != nil {
		return err
	}
	present, err := app.podman().Exists(app.Context, "image", image)
	if err != nil || !present {
		if err != nil {
			return err
		}
		return controlerr.New("image not found: %s", image)
	}
	if err := benchmark.PortAvailable(port); err != nil {
		return err
	}
	imageID, err := app.podman().Capture(app.Context, []string{"image", "inspect", "--format", "{{.Id}}", image}, "cannot inspect benchmark image")
	if err != nil {
		return err
	}
	definition := speculativeDefinition{
		SourceIdentity: sourceIdentity, Image: benchmark.ImageIdentity{Reference: image, ID: imageID},
		Model: modelIdentity, DraftModel: draftIdentity, Profile: profile, Backend: *backend,
		RenderNodes: selectedNodes, Preset: *presetID, SpeculativeType: preset.SpeculativeType,
		IncumbentDepth: preset.DraftTokensForBackend(*backend), Depths: []int(depths), ContextDepths: []int(contexts),
		Repetitions: *repetitions, GenerationTokens: *generation, Seed: *seed, ServerContext: *contextSize,
		Thinking: speculativeThinking{Client: level, Native: nativeReasoning}, Jinja: preset.Jinja,
		ReasoningPreserve: preset.ReasoningPreserve, ReasoningControl: preset.ReasoningControl,
		ChatTemplate: preset.ChatTemplate, SamplingPolicy: preset.SamplingPolicy, SamplingDefaults: samplingJSON,
		RequestSampling: requestSampling,
		FlashPolicy:     profileSettings(flashPolicy), KVCachePolicy: profileSettings(kvPolicy), ModelLoadPolicy: profileSettings(preset.ModelLoad), DraftProbabilityMin: *draftProbability,
		DraftBackendSampling: *draftSampling, NgramSimple: *ngram, GraphOptimization: *graphOptimization,
		DisableGraphs: *disableGraphs, Poll: *poll, NoHost: *noHost, FlashAttention: *flash,
		CacheTypeK: *cacheK, CacheTypeV: *cacheV, BatchSize: *batch, UBatchSize: *ubatch,
	}
	fingerprint, err := jsonDigest(definition)
	if err != nil {
		return err
	}
	plannedTrials := makeSpeculativeTrials(depths, contexts, *repetitions, *seed)
	if *resume != "" {
		if result.Fingerprint != fingerprint {
			return controlerr.New("speculative benchmark checkpoint does not match this definition")
		}
		if err := validateSpeculativeResume(result, plannedTrials); err != nil {
			return err
		}
	}
	// Checkpoints and final reports outlive individual backend containers.
	operation, err := gateway.AcquireLocalOperation(app.Environment, "llama.cpp speculative benchmark")
	if err != nil {
		return err
	}
	defer operation.Close()
	if err := (storage.Layout{Root: dataRoot}).PrepareRuntime("llama-cpp"); err != nil {
		return err
	}
	if *resume == "" {
		if resultPath == "" {
			resultPath = benchmark.DefaultPath((storage.Layout{Root: dataRoot}).LlamaBenchmarks(), "-speculative-depth-sweep.json")
		}
		result = speculativeResult{Schema: benchmark.SpeculativeSchema, SuiteID: time.Now().UTC().Format("20060102T150405Z") + "-" + benchmark.Identifier(), Fingerprint: fingerprint, Definition: definition, Status: "preparing", StartedAt: benchmark.Timestamp(), Trials: plannedTrials, Summary: benchmark.SpeculativeSummaryResult{Depths: map[string]benchmark.SpeculativeDepthSummary{}}}
		if err := benchmark.WriteNewCheckpoint(resultPath, result); err != nil {
			return err
		}
	}
	result.Summary = benchmark.SpeculativeSummary(result.Trials, int(preset.DraftTokensForBackend(*backend)))
	if err := checkpointRunningSpeculativeSweep(resultPath, &result); err != nil {
		return err
	}
	failed := false
	for index := range result.Trials {
		trial := &result.Trials[index]
		if trial.Status == "complete" {
			continue
		}
		depth, contextDepth, requestSeed := trial.Depth, trial.ContextDepth, trial.Seed
		fmt.Fprintf(app.Stdout, "%s depth %d, target %d, seed %d\n", app.terminal(app.Stdout).Info(fmt.Sprintf("[%d/%d]", index+1, len(result.Trials))), depth, contextDepth, requestSeed)
		if err := checkpointRunningSpeculativeTrial(resultPath, &result, index); err != nil {
			return err
		}
		payload := map[string]any{"model": *presetID, "messages": benchmark.SpeculativeMessages(contextDepth, requestSeed), "max_tokens": *generation, "seed": requestSeed, "stream": false}
		// Native benchmark endpoints bypass the gateway. Resolve the same
		// catalog tuple explicitly for this fixed-mode measurement.
		for key, value := range requestSampling {
			payload[key] = value
		}
		if nativeReasoning == "off" {
			payload["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		} else if nativeReasoning != "on" {
			payload["reasoning_effort"] = nativeReasoning
		}
		metrics, startErr := app.executeSpeculativeTrial(commands[depth], port, payload, dataRoot, image)
		if startErr != nil {
			trial.Status, trial.Error, trial.FinishedAt = "failed", startErr.Error(), benchmark.Timestamp()
			failed = true
		} else {
			trial.Status, trial.FinishedAt, trial.Metrics = "complete", benchmark.Timestamp(), &metrics
			fmt.Fprintf(app.Stdout, "  %s, accepted %d/%d (%.1f%%)\n", app.terminal(app.Stdout).Success(fmt.Sprintf("%.2f t/s", metrics.GenerationTokensPerSecond)), metrics.AcceptedDraftTokens, metrics.DraftedTokens, metrics.AcceptancePercent)
		}
		result.Summary = benchmark.SpeculativeSummary(result.Trials, int(preset.DraftTokensForBackend(*backend)))
		if err := benchmark.WriteCheckpoint(resultPath, result); err != nil {
			return err
		}
		if startErr != nil && !*keepGoing {
			return checkpointFailedSpeculativeSweep(resultPath, result, startErr)
		}
	}
	result.Status, result.FinishedAt = "complete", benchmark.Timestamp()
	if failed {
		result.Status = "failed"
	}
	if err := benchmark.WriteCheckpoint(resultPath, result); err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "%s %s\n", app.terminal(app.Stdout).Success("Speculative benchmark complete:"), resultPath)
	if failed {
		return controlerr.New("speculative benchmark completed with failed trials")
	}
	return nil
}

func checkpointFailedSpeculativeSweep(path string, result speculativeResult, cause error) error {
	// A terminal failure must satisfy the same envelope checked on resume.
	result.Status, result.FinishedAt = "failed", benchmark.Timestamp()
	return checkpointThenReturn(path, result, cause)
}

func checkpointRunningSpeculativeSweep(path string, result *speculativeResult) error {
	result.Status, result.FinishedAt = "running", ""
	return benchmark.WriteCheckpoint(path, result)
}

func checkpointRunningSpeculativeTrial(path string, result *speculativeResult, index int) error {
	trial := &result.Trials[index]
	// A retry checkpoint must remain resumable if interrupted before completion.
	trial.Status, trial.StartedAt, trial.FinishedAt, trial.Error, trial.Metrics = "running", benchmark.Timestamp(), "", "", nil
	return benchmark.WriteCheckpoint(path, result)
}

func (app *App) executeSpeculativeTrial(command []string, port int, payload map[string]any, dataRoot, image string) (metrics benchmark.SpeculativeMetrics, returned error) {
	// A depth command is reused by multiple trials and resume attempts. Its
	// ephemeral launch identity must never be reused or enter the definition.
	command, launchID, err := podman.WithLaunchIdentity(command)
	if err != nil {
		return metrics, err
	}
	startup := time.Now()
	_, target, err := runtime.LaunchOwned(app.Context, app.Runner, runtime.LaunchOptions{DataRoot: dataRoot, Application: "llama-cpp", Role: "benchmark", Image: image, Command: command, LaunchID: launchID})
	if err != nil {
		return metrics, err
	}
	defer func() {
		returned = withCleanupFailure(returned, "clean up speculative benchmark container", app.podman().RemoveOwnedContainer(contextWithoutCancel(), *target, 10, podman.Streams{}))
	}()
	checkBackend := func(ctx context.Context) error {
		return app.podman().RequireOwnedContainerRunning(ctx, *target)
	}
	if err := benchmark.WaitForHealthWithBackend(app.Context, fmt.Sprintf("http://127.0.0.1:%d", port), checkBackend); err != nil {
		return metrics, err
	}
	startupSeconds := time.Since(startup).Seconds()
	started := time.Now()
	response, err := benchmark.PostJSON(app.Context, fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port), payload, 32*1024*1024)
	if err != nil {
		return metrics, err
	}
	return benchmark.ParseSpeculativeResponse(response, time.Since(started).Seconds(), startupSeconds)
}

func makeSpeculativeTrials(depths, contexts []int, repetitions, seed int) []benchmark.SpeculativeTrial {
	trials := make([]benchmark.SpeculativeTrial, 0, len(depths)*len(contexts)*repetitions)
	for repetition := 1; repetition <= repetitions; repetition++ {
		for _, contextDepth := range contexts {
			for _, depth := range depths {
				trials = append(trials, benchmark.SpeculativeTrial{Identifier: fmt.Sprintf("d%d-c%d-s%d-r%d", depth, contextDepth, seed+repetition-1, repetition), Depth: depth, ContextDepth: contextDepth, Seed: seed + repetition - 1, Repetition: repetition, Status: "pending"})
			}
		}
	}
	sort.Slice(trials, func(i, j int) bool {
		left := sha256.Sum256([]byte("schedule-v1:" + trials[i].Identifier))
		right := sha256.Sum256([]byte("schedule-v1:" + trials[j].Identifier))
		return strings.Compare(string(left[:]), string(right[:])) < 0
	})
	return trials
}

func validateSpeculativeResume(result speculativeResult, planned []benchmark.SpeculativeTrial) error {
	if err := validateSpeculativeEnvelope(result); err != nil {
		return err
	}
	if len(result.Trials) != len(planned) {
		return controlerr.New("speculative benchmark checkpoint has an unexpected trial count")
	}
	for index, trial := range result.Trials {
		expected := planned[index]
		if trial.Identifier != expected.Identifier || trial.Depth != expected.Depth || trial.ContextDepth != expected.ContextDepth || trial.Seed != expected.Seed || trial.Repetition != expected.Repetition {
			return controlerr.New("speculative benchmark trial %d has invalid metadata", index+1)
		}
	}
	return nil
}

func validateSpeculativeEnvelope(result speculativeResult) error {
	if result.Schema != benchmark.SpeculativeSchema || !managedRunID.MatchString(result.SuiteID) || result.StartedAt == "" {
		return controlerr.New("speculative benchmark checkpoint has invalid root metadata")
	}
	if !map[string]bool{"preparing": true, "running": true, "failed": true, "complete": true}[result.Status] {
		return controlerr.New("speculative benchmark checkpoint has invalid status %q", result.Status)
	}
	if (result.Status == "complete" || result.Status == "failed") && result.FinishedAt == "" {
		return controlerr.New("finished speculative benchmark checkpoint has no completion timestamp")
	}
	digest, err := jsonDigest(result.Definition)
	if err != nil || digest != result.Fingerprint {
		return controlerr.New("speculative benchmark definition does not match its fingerprint")
	}
	seen := map[string]bool{}
	for index, trial := range result.Trials {
		if trial.Identifier == "" || seen[trial.Identifier] {
			return controlerr.New("speculative benchmark trial %d has an invalid identifier", index+1)
		}
		seen[trial.Identifier] = true
		switch trial.Status {
		case "pending":
			if trial.StartedAt != "" || trial.FinishedAt != "" || trial.Error != "" || trial.Metrics != nil {
				return controlerr.New("pending speculative benchmark trial %q contains result data", trial.Identifier)
			}
		case "running":
			if trial.StartedAt == "" || trial.FinishedAt != "" || trial.Error != "" || trial.Metrics != nil {
				return controlerr.New("running speculative benchmark trial %q has inconsistent state", trial.Identifier)
			}
		case "complete":
			if trial.StartedAt == "" || trial.FinishedAt == "" || trial.Error != "" || trial.Metrics == nil || !validSpeculativeMetrics(*trial.Metrics) {
				return controlerr.New("completed speculative benchmark trial %q has invalid metrics", trial.Identifier)
			}
		case "failed":
			if trial.StartedAt == "" || trial.FinishedAt == "" || trial.Error == "" || trial.Metrics != nil {
				return controlerr.New("failed speculative benchmark trial %q has inconsistent state", trial.Identifier)
			}
		default:
			return controlerr.New("speculative benchmark trial %q has invalid status %q", trial.Identifier, trial.Status)
		}
	}
	return nil
}

func validSpeculativeMetrics(metrics benchmark.SpeculativeMetrics) bool {
	finite := func(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
	if !finite(metrics.RequestSeconds) || metrics.RequestSeconds <= 0 || !finite(metrics.StartupSeconds) || metrics.StartupSeconds < 0 ||
		metrics.PromptTokens < 0 || metrics.CompletionTokens < 0 || metrics.DraftedTokens < 0 || metrics.AcceptedDraftTokens < 0 || metrics.AcceptedDraftTokens > metrics.DraftedTokens ||
		!finite(metrics.GenerationTokensPerSecond) || metrics.GenerationTokensPerSecond <= 0 || !finite(metrics.PromptTokensPerSecond) || metrics.PromptTokensPerSecond <= 0 ||
		!finite(metrics.PredictedMS) || metrics.PredictedMS <= 0 || !finite(metrics.PromptMS) || metrics.PromptMS <= 0 || !finite(metrics.AcceptancePercent) || metrics.AcceptancePercent < 0 || metrics.AcceptancePercent > 100 ||
		!json.Valid(metrics.Message) {
		return false
	}
	decoded, err := hex.DecodeString(metrics.ResponseSHA256)
	return err == nil && len(decoded) == sha256.Size
}

func managedModelIdentity(dataRoot, preset string, artifact catalog.Artifact) benchmark.ModelIdentity {
	return benchmark.ModelIdentity{Kind: "catalog", Preset: preset, Path: content.ArtifactPath(dataRoot, artifact), Repository: artifact.Source.Repository, Revision: artifact.Source.Revision, SourcePath: artifact.Source.Path, Size: artifact.Size, SHA256: artifact.SHA256}
}

func profileSettings(values map[string]string) []speculativeProfileSetting {
	settings := make([]speculativeProfileSetting, 0, len(values))
	for _, profile := range sortedMapKeys(values) {
		settings = append(settings, speculativeProfileSetting{Profile: profile, Value: values[profile]})
	}
	return settings
}

func validateUniqueRange(values []int, minimum, maximum int, name string) error {
	seen := map[int]bool{}
	for _, value := range values {
		if value < minimum || value > maximum {
			return controlerr.Usage("%s must be between %d and %d", name, minimum, maximum)
		}
		if seen[value] {
			return controlerr.Usage("%s values must be unique", name)
		}
		seen[value] = true
	}
	return nil
}

func jsonDigest(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}
