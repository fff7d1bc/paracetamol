package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"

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
)

const defaultGufoPreset = "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl"

func (app *App) runGufo(args []string) error {
	set := app.flags("run gufo server", usage("run", "gufo", "server", "[OPTIONS]"))
	presetID := set.String("preset", defaultGufoPreset, "reviewed Gufo model preset")
	profileFlag := set.String("profile", "", "auto or strix-halo (Gufo supports gfx1151 only)")
	var nodes stringList
	set.Var(&nodes, "render-node", "exact Strix Halo render node")
	dataFlag := set.String("data-dir", "", "persistent data directory")
	imageFlag := set.String("image", "", "override the managed local image tag")
	contextSize := set.Int64("context", -1, "context tokens, multiple of 1024, 4096..262144 (default: preset)")
	outputTokens := set.Int64("output-tokens", -1, "default maximum generated tokens (default: preset, bounded by context)")
	cacheBytes := set.Int64("cache-ram-bytes", -1, "RAM snapshot budget in bytes, 0 for auto (default: preset)")
	sessions := set.Int("sessions", 1, "simultaneous request sessions, 1..8")
	reasoning := set.String("reasoning", "", "default reasoning: off, medium, or xhigh (default: preset)")
	listen := set.String("listen", "", "IPv4 host publication address (default: 127.0.0.1); use the gateway for IPv6")
	portText := set.String("port", "", "host port (default: 8080)")
	detach := set.Bool("detach", false, "run in background")
	unconfined := set.Bool("unconfined", false, "disable container seccomp")
	dryRun := set.Bool("dry-run", false, "validate and print the resolved Podman command without starting")
	if err := parseFlags(set, args); err != nil {
		return err
	}
	if len(set.Args()) != 0 {
		return controlerr.Usage("run gufo server does not accept positional or upstream arguments")
	}
	managed, err := app.visibleCatalog()
	if err != nil {
		return err
	}
	preset, ok := managed.GufoPresets[*presetID]
	if !ok {
		return controlerr.Usage("unknown Gufo preset %q", *presetID)
	}
	profile := firstNonEmpty(*profileFlag, config.EnvironmentValue(app.Environment, "PROFILE", "auto"))
	if err := requireChoice(profile, "Gufo profile", "auto", "strix-halo"); err != nil {
		return err
	}
	selectedNodes, err := app.resolveDevices(profile, nodes, nodes != nil)
	if err != nil {
		return err
	}
	if len(selectedNodes) != 1 {
		return controlerr.Usage("Gufo requires exactly one render node")
	}
	if detected := platform.ModelProfile(profile, selectedNodes); detected != "strix-halo" {
		return controlerr.Usage("Gufo requires Strix Halo; selected device profile is %s", detected)
	}
	dataRoot, err := app.resolveManagedDataRoot(*dataFlag)
	if err != nil {
		return err
	}
	bundle := managed.Bundles[preset.Bundle]
	if _, err := content.RequireBundle(managed, bundle, dataRoot); err != nil {
		return controlerr.New("Gufo model is not ready: %v\n  Install content: %s", err, identity.Command("content", "install", preset.Bundle))
	}
	if !setWasSet(set, "context") {
		*contextSize = preset.DefaultContext
	}
	if !setWasSet(set, "output-tokens") {
		*outputTokens = min(preset.MaxOutputTokens, *contextSize-1)
	}
	if !setWasSet(set, "cache-ram-bytes") {
		*cacheBytes = preset.CacheRAMBytes
	}
	if *sessions < 1 || *sessions > 8 {
		return controlerr.Usage("--sessions must be between 1 and 8")
	}
	application, _ := config.ApplicationByID("gufo")
	hostListen := firstNonEmpty(*listen, config.EnvironmentValue(app.Environment, "LISTEN", config.DefaultListen))
	if err := config.ValidateListenAddress(hostListen); err != nil {
		return err
	}
	port, err := config.ValidatePort(firstNonEmpty(*portText, config.EnvironmentValue(app.Environment, "PORT", fmt.Sprint(application.Port))))
	if err != nil {
		return err
	}
	sampling, err := gufoSamplingDefaults(managed, preset)
	if err != nil {
		return controlerr.New("%v", err)
	}
	options := runtime.GufoOptions{
		Image: firstNonEmpty(*imageFlag, application.Image), DataDir: dataRoot,
		Model: managed.Artifacts[preset.Artifact].Destination, ModelID: preset.ID,
		MMProj:  managed.Artifacts[preset.MMProjArtifact].Destination,
		MTP:     managed.Artifacts[preset.MTPArtifact].Destination,
		Profile: profile, RenderNodes: selectedNodes, Context: *contextSize, OutputTokens: *outputTokens,
		CacheRAMBytes: *cacheBytes, Sessions: *sessions, Reasoning: firstNonEmpty(*reasoning, preset.ReasoningDefault),
		Sampling: sampling, Listen: hostListen, Port: port, Detach: *detach, Unconfined: *unconfined, AutoRemove: true,
	}
	command, err := runtime.GufoCommand(options, app.podman().SELinuxVolumeSuffix(app.Context))
	if err != nil {
		return controlerr.Usage("%v", err)
	}
	command, launchID, err := podman.WithLaunchIdentity(command)
	if err != nil {
		return err
	}
	if !isLoopback(options.Listen) {
		endpoint := net.JoinHostPort(options.Listen, strconv.Itoa(options.Port))
		fmt.Fprintf(app.Stderr, "%s Gufo is published on %s without authentication.\n", app.terminal(app.Stderr).Warning("WARNING:"), endpoint)
	}
	terminal := app.terminal(app.Stdout)
	fmt.Fprintln(app.Stdout, terminal.Heading("Gufo on Strix Halo"))
	writeDetailRows(app.Stdout, terminal, [][2]string{
		{"Model", preset.ID}, {"Context", fmt.Sprint(options.Context)},
		{"Reasoning", options.Reasoning}, {"Sessions", fmt.Sprint(options.Sessions)},
		{"Speculation", "mtp"}, {"Sampling", "reviewed thinking defaults"},
		{"Application data", (storage.Layout{Root: dataRoot}).Application("gufo")},
	})
	if *dryRun {
		fmt.Fprintf(app.Stdout, "%s\n  %s\n", terminal.Heading("Resolved command:"), terminal.Command(shellJoin(command)))
		return nil
	}
	control, err := gateway.AcquireLocalOperation(app.Environment, "direct gufo run")
	if err != nil {
		return err
	}
	defer control.Close()
	if err := app.requireNoOtherTextEngine(string(application.ID)); err != nil {
		return err
	}
	return app.startManaged(application, options.Image, command, nil, launchID, dataRoot)
}

// gufoSamplingDefaults uses the preset's reviewed thinking-mode policy as the
// direct server default. Clients can still override every value per request.
func gufoSamplingDefaults(managed catalog.Catalog, preset catalog.GufoPreset) (runtime.GufoSampling, error) {
	policy, ok := managed.SamplingPolicies[preset.SamplingPolicy]
	if !ok {
		return runtime.GufoSampling{}, fmt.Errorf("Gufo preset %q has no sampling policy", preset.ID)
	}
	values := policy.Defaults(true)
	temperature, err := gufoSamplingDecimal(values, "temperature")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	topP, err := gufoSamplingDecimal(values, "top_p")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	topKValue, err := gufoSamplingDecimal(values, "top_k")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	minP, err := gufoSamplingDecimal(values, "min_p")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	presencePenalty, err := gufoSamplingDecimal(values, "presence_penalty")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	repeatPenalty, err := gufoSamplingDecimal(values, "repeat_penalty")
	if err != nil {
		return runtime.GufoSampling{}, err
	}
	topK := int(topKValue)
	if float64(topK) != topKValue || topK < 1 {
		return runtime.GufoSampling{}, fmt.Errorf("Gufo sampling policy has an invalid top_k")
	}
	return runtime.GufoSampling{
		Enabled: true, Temperature: temperature, TopP: topP, TopK: topK,
		MinP: minP, PresencePenalty: presencePenalty, RepeatPenalty: repeatPenalty,
	}, nil
}

func gufoSamplingDecimal(values map[string]any, key string) (float64, error) {
	switch value := values[key].(type) {
	case json.Number:
		parsed, err := value.Float64()
		if err != nil {
			return 0, fmt.Errorf("Gufo sampling policy %s is not numeric", key)
		}
		return parsed, nil
	case float64:
		return value, nil
	default:
		return 0, fmt.Errorf("Gufo sampling policy %s is not numeric", key)
	}
}
