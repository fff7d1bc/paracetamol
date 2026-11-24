package cli

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"paracetamol/internal/catalog"
	"paracetamol/internal/config"
	"paracetamol/internal/controlerr"
	"paracetamol/internal/gateway"
	"paracetamol/internal/hostdoctor"
	"paracetamol/internal/identity"
	"paracetamol/internal/platform"
	"paracetamol/internal/runtime"
	"paracetamol/internal/storage"
	"paracetamol/internal/textmodel"
	"paracetamol/internal/ui"
)

func (app *App) runGateway(args []string) (result error) {
	set := app.flags("run gateway", usage("run", "gateway", "[OPTIONS]"))
	var applications stringList
	set.VarWithShort(&applications, "application", "a", "restrict to llama-cpp or explicit experimental gufo; default discovers llama.cpp")
	profileFlag := set.String("profile", "", "auto, rdna4, strix-halo, or strix-point (default: auto)")
	var nodes stringList
	set.Var(&nodes, "render-node", "exact GPU render node; repeatable")
	dataFlag := set.String("data-dir", "", "persistent data directory")
	var listenFlags stringList
	set.Var(&listenFlags, "listen", "additional host IP on which to publish; repeatable; loopback remains available (default: loopback only)")
	portFlag := set.String("port", "", fmt.Sprintf("gateway port shared by local and published endpoints. Using --port alone selects loopback (default: %d)", config.DefaultGatewayPort))
	backend := set.String("backend", "rocm", "llama.cpp backend: rocm or vulkan")
	modelsMax := set.Int("models-max", 1, "llama.cpp router simultaneous models")
	slots := set.Int("slots", config.DefaultLlamaSlots, "simultaneous requests per loaded model; gufo sessions")
	startupTimeout := set.Duration("startup-timeout", gateway.DefaultStartupTimeout, "backend readiness timeout")
	keyFile := set.String("api-key-file", "", "private file containing the optional gateway Bearer key")
	statistics := set.Bool("statistics", true, "retain private daily usage totals; disable with --statistics=false")
	statisticsRetention := set.Int("statistics-retention-days", config.DefaultStatisticsRetentionDays, "daily usage retention, from 30 through 365 days")
	unconfined := set.Bool("unconfined", false, "disable backend seccomp")
	if err := parseFlags(set, args); err != nil {
		return err
	}
	if len(set.Args()) > 0 {
		return controlerr.Usage("run gateway does not accept positional arguments")
	}
	configuration, err := app.hostConfiguration()
	if err != nil {
		return err
	}
	if set.changed("api-key-file") && *keyFile == "" {
		return controlerr.Usage("--api-key-file must name a private key file")
	}
	apiKey, err := config.SelectGatewayServerKey(*keyFile, app.Environment, configuration)
	if err != nil {
		return err
	}
	gatewayConfiguration := configuration.Gateway
	if err := applyGatewayStatisticsConfiguration(set, gatewayConfiguration.Statistics, statistics, statisticsRetention); err != nil {
		return err
	}
	if err := applyGatewayConfiguration(set, app.Environment, configuration, &applications, &nodes, backend, modelsMax, slots, startupTimeout); err != nil {
		return err
	}
	if len(applications) > 1 {
		return controlerr.Usage("gateway serves one text engine per process; select llama-cpp or gufo")
	}
	for _, application := range applications {
		if err := requireChoice(application, "gateway application", "llama-cpp", "gufo"); err != nil {
			return err
		}
	}
	gufoSelected := len(applications) == 1 && applications[0] == string(textmodel.BackendGufo)
	effectiveSlots := *slots
	if gufoSelected && !set.changed("slots") {
		// One 262144-token Gufo session already needs about 9.5 GiB of device
		// state. The llama.cpp default of four does not fit at full context;
		// require an explicit override for a deliberately smaller session set.
		effectiveSlots = 1
	}
	if gufoSelected && set.changed("backend") {
		return controlerr.Usage("--backend applies to llama.cpp, not gufo")
	}
	if gufoSelected && set.changed("models-max") {
		return controlerr.Usage("--models-max applies to the llama.cpp router, not gufo")
	}
	if gufoSelected && *backend != "rocm" {
		return controlerr.Usage("gufo requires the rocm backend")
	}
	if gufoSelected && *modelsMax != 1 {
		return controlerr.Usage("gufo runs one model per backend")
	}
	if err := requireChoice(*backend, "llama.cpp backend", "rocm", "vulkan"); err != nil {
		return err
	}
	if *modelsMax < 1 {
		return controlerr.Usage("--models-max must be at least 1")
	}
	if *slots < 1 || *slots > 64 {
		return controlerr.Usage("--slots must be between 1 and 64")
	}
	if *startupTimeout <= 0 {
		return controlerr.Usage("--startup-timeout must be positive")
	}
	listen := gatewayListenSetting(set, listenFlags, app.Environment, gatewayConfiguration.Listen)
	bindings, err := gatewayListenBindings(listen)
	if err != nil {
		return err
	}
	port, err := config.ValidatePort(gatewayIntSetting(*portFlag, app.Environment, "GATEWAY_PORT", gatewayConfiguration.Port, config.DefaultGatewayPort))
	if err != nil {
		return err
	}
	profile := gatewayStringSetting(*profileFlag, app.Environment, "PROFILE", gatewayConfiguration.Profile, "auto")
	if err := platform.ValidateProfile(profile); err != nil {
		return controlerr.Usage("%v", err)
	}
	selectedNodes, err := app.resolveDevices(profile, nodes, nodes != nil)
	if err != nil {
		return err
	}
	dataRoot, err := app.resolveManagedDataRoot(*dataFlag)
	if err != nil {
		return err
	}
	managed, err := app.visibleCatalog()
	if err != nil {
		return err
	}
	// The Gufo lifecycle owns exactly one model per backend process, so this
	// slice exposes the regular QFN preset only. Other catalog Gufo presets
	// remain direct-only and stay out of the foreign model index that produces
	// restart guidance.
	preset, gufoPresetPresent := managed.GufoPresets[defaultGufoPreset]
	if gufoSelected && !gufoPresetPresent {
		return controlerr.New("Gufo preset %q is not available; install it with %s", defaultGufoPreset, identity.Command("content", "install", "gufo", "qwen3.8-flash-next"))
	}
	if gufoPresetPresent {
		managed.GufoPresets = map[string]catalog.GufoPreset{defaultGufoPreset: preset}
	}
	var registry gateway.Registry
	var diagnostics []gateway.Diagnostic
	if len(applications) == 0 {
		registry, applications, diagnostics, err = app.discoverGatewayRegistry(managed, dataRoot, profile, selectedNodes, *backend)
	} else {
		registry, diagnostics, err = gateway.BuildRegistry(managed, dataRoot, applications, profile, selectedNodes, *backend)
	}
	errorTerminal := app.terminal(app.Stderr)
	if err != nil {
		for _, diagnostic := range diagnostics {
			fmt.Fprintf(app.Stderr, "%s %s/%s: %s\n", errorTerminal.Warning("Unavailable:"), diagnostic.Application, diagnostic.Model, diagnostic.Reason)
		}
		return err
	}
	for _, diagnostic := range diagnostics {
		fmt.Fprintf(app.Stderr, "%s %s/%s: %s\n", errorTerminal.Warning("Unavailable:"), diagnostic.Application, diagnostic.Model, diagnostic.Reason)
	}
	if gufoSelected && effectiveSlots > 1 && len(registry.Models) == 1 {
		fmt.Fprintf(app.Stderr, "%s %s\n", errorTerminal.Warning("WARNING:"), gufoSlotWarning(effectiveSlots, registry.Models[0].Context))
	}
	allocations := make([]gateway.Allocation, 0, len(applications))
	seen := map[string]bool{}
	for _, application := range applications {
		if !seen[application] {
			allocations = append(allocations, gateway.Allocation(application))
			seen[application] = true
		}
	}
	routerPath := ""
	routerContents := ""
	if seen[string(textmodel.BackendLlamaCPP)] {
		routerContents, err = runtime.RenderRouterModels(managed, *backend, platform.ModelProfile(profile, selectedNodes), registry.IDs(string(textmodel.BackendLlamaCPP)))
		if err != nil {
			return err
		}
		routerPath = filepath.Join((storage.Layout{Root: dataRoot}).Application("llama-cpp"), "models.ini")
	}
	// Reserve the shared gateway names and router before any lifecycle action
	// or persistent preparation, even when the incumbent has no loaded backend
	// or uses another port, data root or XDG runtime directory.
	control, err := gateway.StartLocalControl(app.Environment)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, control.Close())
		control.Finish(result)
	}()
	gatewayLog := gateway.NewAtomicLogWriter(app.Stderr)
	instanceID, err := gateway.NewInstanceID()
	if err != nil {
		return err
	}
	lifecycle, err := gateway.NewContainerLifecycle(gateway.LifecycleOptions{
		InstanceID: instanceID, Registry: registry, DataRoot: dataRoot, Profile: profile,
		RenderNodes: selectedNodes, LlamaBackend: *backend, LlamaModelsMax: *modelsMax, LlamaSlots: effectiveSlots,
		RouterPreset: routerPath, SourceRevision: app.projectRevision(),
		VolumeSuffix: app.podman().SELinuxVolumeSuffix(app.Context), Unconfined: *unconfined,
		StartupTimeout: *startupTimeout, Runner: app.Runner, Log: gatewayLog,
	})
	if err != nil {
		return err
	}
	if err := lifecycle.Preflight(app.Context, allocations); err != nil {
		return err
	}
	listeners, err := openGatewayListeners(listen, port, net.Listen)
	if err != nil {
		return err
	}
	defer closeGatewayListeners(listeners)
	for _, application := range applications {
		if err := (storage.Layout{Root: dataRoot}).PrepareRuntime(application); err != nil {
			return err
		}
	}
	if routerContents != "" {
		written, writeErr := runtime.WriteRouter(dataRoot, routerContents)
		if writeErr != nil {
			return writeErr
		}
		if written != routerPath {
			return fmt.Errorf("llama.cpp router path changed during gateway preparation")
		}
	}
	var limits map[gateway.Allocation]int
	if gufoSelected {
		limits = map[gateway.Allocation]int{gateway.AllocationGufo: effectiveSlots}
	}
	scheduler, err := gateway.NewScheduler(lifecycle, gateway.QueueLimit, limits)
	if err != nil {
		return err
	}
	// Local ownership excludes competing statistics writers. Drain HTTP before
	// closing statistics to preserve final requests. Accounting errors must not
	// turn a successful inference shutdown into a failure.
	stats := gateway.NewStatistics(gateway.StatisticsOptions{
		Enabled: *statistics, RetentionDays: *statisticsRetention, Log: gatewayLog,
		Path: filepath.Join((storage.Layout{Root: dataRoot}).Application("gateway"), "statistics", "usage.sqlite"),
	})
	defer func() {
		if err := stats.Close(); err != nil {
			fmt.Fprintln(gatewayLog, "gateway | warning: statistics could not be fully saved; inspect storage permissions and free space")
		}
	}()
	_, statisticsErr := stats.Snapshot(contextWithoutCancel(), 1)
	handler, err := gateway.NewServer(registry, scheduler, gatewayLog, gateway.ServerOptions{
		InstanceID: instanceID,
		LlamaSlots: effectiveSlots,
		Resources:  func() hostdoctor.ResourceSnapshot { return hostdoctor.ReadResources(selectedNodes) },
		APIKey:     apiKey,
		Statistics: stats,
	})
	if err != nil {
		return errors.Join(err, scheduler.Shutdown(contextWithoutCancel()))
	}
	server := &http.Server{
		Handler: handler, ErrorLog: log.New(gatewayLog, "gateway | http: ", 0),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	app.writeGatewayPublicationWarnings(bindings, port, apiKey != "")
	var additionalEndpoints []gatewayStartupEndpoint
	for _, binding := range bindings {
		endpoint := gatewayAdditionalEndpoint(binding.host, port)
		if endpoint.Endpoint != "" {
			additionalEndpoints = append(additionalEndpoints, endpoint)
		}
	}
	app.writeGatewayStartup(gatewayStartup{
		LocalEndpoint: gatewayEndpoint(gatewayLoopbackAddress, port), AdditionalEndpoints: additionalEndpoints,
		Applications: applications, Profile: profile, RenderNodes: selectedNodes,
		Backend: *backend, ModelsMax: *modelsMax, Slots: effectiveSlots, Registry: registry, Configuration: configuration.Path,
		Authenticated:     apiKey != "",
		StatisticsEnabled: *statistics, StatisticsRetentionDays: *statisticsRetention,
		StatisticsUnavailable: statisticsErr != nil,
	})
	serveResults := make(chan error, len(listeners))
	for _, listener := range listeners {
		go func(listener net.Listener) { serveResults <- server.Serve(listener) }(listener)
	}
	select {
	case firstServeErr := <-serveResults:
		handler.BeginShutdown()
		shutdownErr := server.Shutdown(contextWithoutCancel())
		serveErr := collectGatewayServeErrors(serveResults, len(listeners)-1, firstServeErr)
		return errors.Join(serveErr, shutdownErr, scheduler.Shutdown(contextWithoutCancel()))
	case <-app.Context.Done():
	case <-control.Requested():
	}
	handler.BeginShutdown()
	shutdownErr := server.Shutdown(contextWithoutCancel())
	serveErr := collectGatewayServeErrors(serveResults, len(listeners), nil)
	backendErr := scheduler.Shutdown(contextWithoutCancel())
	if err := errors.Join(shutdownErr, serveErr, backendErr); err != nil {
		return err
	}
	fmt.Fprintln(app.Stdout, app.terminal(app.Stdout).Success("Gateway stopped."))
	return nil
}

type gatewayStartup struct {
	LocalEndpoint           string
	AdditionalEndpoints     []gatewayStartupEndpoint
	Applications            []string
	Profile                 string
	RenderNodes             []string
	Backend                 string
	ModelsMax               int
	Slots                   int
	Registry                gateway.Registry
	Configuration           string
	Authenticated           bool
	StatisticsEnabled       bool
	StatisticsRetentionDays int
	StatisticsUnavailable   bool
}

func collectGatewayServeErrors(results <-chan error, count int, initial error) error {
	result := normalizeGatewayServeError(initial)
	for range count {
		result = errors.Join(result, normalizeGatewayServeError(<-results))
	}
	return result
}

func normalizeGatewayServeError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func intValue(value *int) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value)
}

func gatewayStringSetting(flagValue string, environment map[string]string, environmentName string, configured *string, fallback string) string {
	return firstNonEmpty(flagValue, config.EnvironmentValue(environment, environmentName, ""), stringValue(configured), fallback)
}

func gatewayListenSetting(set *commandFlags, flagValues []string, environment map[string]string, configured []string) []string {
	if set.changed("listen") {
		return append([]string(nil), flagValues...)
	}
	// An explicit port alone remains a safe loopback-only override, even when
	// lower-precedence settings publish the gateway on external addresses.
	if set.changed("port") {
		return []string{config.DefaultListen}
	}
	if value := config.EnvironmentValue(environment, "GATEWAY_LISTEN", ""); value != "" {
		addresses := strings.Split(value, ",")
		for index := range addresses {
			addresses[index] = strings.TrimSpace(addresses[index])
		}
		return addresses
	}
	if configured != nil {
		return append([]string(nil), configured...)
	}
	return []string{config.DefaultListen}
}

func gatewayIntSetting(flagValue string, environment map[string]string, environmentName string, configured *int, fallback int) string {
	return firstNonEmpty(flagValue, config.EnvironmentValue(environment, environmentName, ""), intValue(configured), fmt.Sprint(fallback))
}

func renderNodeEnvironmentConfigured(environment map[string]string) bool {
	prefix := identity.EnvironmentPrefix()
	_, plural := environment[prefix+"_RENDER_NODES"]
	return plural || environment[prefix+"_RENDER_NODE"] != ""
}

func applyGatewayConfiguration(set *commandFlags, environment map[string]string, configuration config.Configuration, applications, nodes *stringList, backend *string, modelsMax, slots *int, startupTimeout *time.Duration) error {
	gatewayConfiguration := configuration.Gateway
	if !set.changed("application") {
		*applications = append(*applications, gatewayConfiguration.Applications...)
	}
	if !set.changed("backend") && gatewayConfiguration.LlamaCPP.Backend != nil {
		*backend = *gatewayConfiguration.LlamaCPP.Backend
	}
	if !set.changed("models-max") && gatewayConfiguration.LlamaCPP.ModelsMax != nil {
		*modelsMax = *gatewayConfiguration.LlamaCPP.ModelsMax
	}
	if !set.changed("slots") && gatewayConfiguration.LlamaCPP.Slots != nil {
		*slots = *gatewayConfiguration.LlamaCPP.Slots
	}
	if !set.changed("startup-timeout") && gatewayConfiguration.StartupTimeout != nil {
		configuredTimeout, err := time.ParseDuration(*gatewayConfiguration.StartupTimeout)
		if err != nil {
			return controlerr.New("invalid [gateway].startup_timeout in %s: %v", configuration.Path, err)
		}
		*startupTimeout = configuredTimeout
	}
	if !set.changed("render-node") && !renderNodeEnvironmentConfigured(environment) && len(gatewayConfiguration.RenderNodes) > 0 {
		*nodes = append(*nodes, gatewayConfiguration.RenderNodes...)
	}
	return nil
}

func applyGatewayStatisticsConfiguration(set *commandFlags, configured config.GatewayStatisticsConfiguration, enabled *bool, retentionDays *int) error {
	if !set.changed("statistics") && configured.Enabled != nil {
		*enabled = *configured.Enabled
	}
	if !set.changed("statistics-retention-days") && configured.RetentionDays != nil {
		*retentionDays = *configured.RetentionDays
	}
	if *retentionDays < 30 || *retentionDays > 365 {
		return controlerr.Usage("--statistics-retention-days must be between 30 and 365")
	}
	return nil
}

func (app *App) discoverGatewayRegistry(managed catalog.Catalog, dataRoot, profile string, renderNodes []string, backend string) (gateway.Registry, []string, []gateway.Diagnostic, error) {
	candidates, err := app.builtGatewayApplications()
	if err != nil {
		return gateway.Registry{}, nil, nil, err
	}
	if len(candidates) == 0 {
		return gateway.Registry{}, nil, nil, fmt.Errorf("no gateway application image is built; build llama-cpp first")
	}
	return gateway.DiscoverRegistry(managed, dataRoot, candidates, profile, renderNodes, backend)
}

func (app *App) builtGatewayApplications() ([]string, error) {
	applications := make([]string, 0, 1)
	for _, identifier := range []string{string(textmodel.BackendLlamaCPP)} {
		application, _ := config.ApplicationByID(identifier)
		present, err := app.podman().Exists(app.Context, "image", application.Image)
		if err != nil {
			return nil, err
		}
		if present {
			applications = append(applications, identifier)
		}
	}
	return applications, nil
}

func gufoSlotWarning(slots int, context int64) string {
	if slots <= 1 {
		return ""
	}
	return fmt.Sprintf("gufo is configured with %d sessions at %d-token context; each full-context session needs about 9.5 GiB of device state and the backend may fail to load. Use the default --slots 1 or a smaller reviewed context.", slots, context)
}

func (app *App) writeGatewayPublicationWarnings(bindings []gatewayListenBinding, port int, authenticated bool) {
	terminal := app.terminal(app.Stderr)
	for _, binding := range bindings {
		if isLoopback(binding.host) {
			continue
		}
		address := net.JoinHostPort(binding.host, fmt.Sprint(port))
		if !authenticated {
			fmt.Fprintf(app.Stderr, "%s gateway is published on %s without authentication.\n", terminal.Warning("WARNING:"), address)
		} else {
			fmt.Fprintf(app.Stderr, "%s gateway on %s requires a Bearer key, but HTTP does not encrypt keys or prompts. Use a trusted network or TLS reverse proxy.\n", terminal.Warning("WARNING:"), address)
		}
	}
}

func (app *App) writeGatewayStartup(summary gatewayStartup) {
	terminal := app.terminal(app.Stdout)
	modelCount := len(summary.Registry.Models)
	fingerprint := summary.Registry.Fingerprint
	if len(fingerprint) > 12 {
		fingerprint = fingerprint[:12]
	}
	profile := summary.Profile
	if len(summary.RenderNodes) > 0 {
		profile += " · " + strings.Join(summary.RenderNodes, ", ")
	}
	endpointLabel := "Endpoint"
	if len(summary.AdditionalEndpoints) > 0 {
		endpointLabel = "Local endpoint"
	}
	rows := [][2]string{
		{endpointLabel, summary.LocalEndpoint},
		{"Web UI", strings.TrimSuffix(summary.LocalEndpoint, "/v1") + "/"},
	}
	for _, endpoint := range summary.AdditionalEndpoints {
		rows = append(rows, [2]string{endpoint.Label, endpoint.Endpoint})
		if endpoint.WebUI != "" {
			rows = append(rows, [2]string{"Web UI", endpoint.WebUI})
		}
	}
	rows = append(rows,
		[2]string{"Profile", profile},
		[2]string{"Applications", strings.Join(summary.Applications, ", ")},
		[2]string{"Inventory", fmt.Sprintf("%d verified %s · %s", modelCount, plural(modelCount, "model", "models"), fingerprint)},
	)
	authentication := "disabled"
	if summary.Authenticated {
		authentication = "Bearer key required"
	}
	rows = append(rows, [2]string{"Authentication", authentication})
	statistics := "disabled"
	if summary.StatisticsEnabled {
		statistics = fmt.Sprintf("daily totals · %d days", summary.StatisticsRetentionDays)
		if summary.StatisticsUnavailable {
			statistics = "unavailable · inference unaffected"
		}
	}
	rows = append(rows, [2]string{"Statistics", statistics})
	if summary.Configuration != "" {
		rows = append(rows, [2]string{"Configuration", summary.Configuration})
	}
	for _, application := range summary.Applications {
		if application == "llama-cpp" {
			rows = append(rows, [2]string{"llama.cpp", fmt.Sprintf("%s · up to %d loaded %s", summary.Backend, summary.ModelsMax, plural(summary.ModelsMax, "model", "models"))})
			detail := "additional requests wait"
			if summary.Slots > 1 {
				detail = "shared context pool"
			}
			rows = append(rows, [2]string{"Request slots", fmt.Sprintf("%d per llama.cpp model · %s", summary.Slots, detail)})
			break
		}
		if application == "gufo" && len(summary.Registry.Models) == 1 {
			model := summary.Registry.Models[0]
			rows = append(rows, [2]string{"Gufo", fmt.Sprintf("%s · %d context · MTP", model.ID, model.Context)})
			rows = append(rows, [2]string{"Sessions", fmt.Sprintf("%d simultaneous requests", summary.Slots)})
			break
		}
	}
	rows = append(rows,
		[2]string{"Backend", terminal.State("unloaded") + " — starts with the first request"},
		[2]string{"Inspect", terminal.Command(identity.Command("status", "gateway", "--gateway-url", summary.LocalEndpoint))},
	)
	fmt.Fprintln(app.Stdout, terminal.Heading(identity.DisplayName+" gateway"))
	writeDetailRows(app.Stdout, terminal, rows)
	fmt.Fprintf(app.Stdout, "\n%s\n", terminal.Muted("Waiting for requests. Press Ctrl-C to stop."))
}

func (app *App) gatewayStatus(rawURL, keyFile string, recentRequests int) error {
	configuration, err := app.hostConfiguration()
	if err != nil {
		return err
	}
	selected, err := config.SelectGatewayClientURL(rawURL, app.Environment, configuration)
	if err != nil {
		return controlerr.Usage("invalid gateway client URL: %v", err)
	}
	apiKey, err := config.SelectGatewayClientKey(keyFile, app.Environment, configuration)
	if err != nil {
		return err
	}
	status, err := gateway.FetchStatus(app.Context, selected, apiKey, recentRequests)
	if err != nil {
		return err
	}
	terminal := app.terminal(app.Stdout)
	fmt.Fprintf(app.Stdout, "%s\n", terminal.Heading(identity.DisplayName+" gateway"))
	authentication := "disabled"
	if status.AuthenticationEnabled {
		authentication = "Bearer key required"
	}
	writeStatusRows(app.Stdout, terminal, [][2]string{
		{"State", status.Gateway},
		{"Authentication", authentication},
		{"Started", status.StartedAt},
		{"Applications", strings.Join(status.Applications, ", ")},
		{"Allocation", firstNonEmpty(string(status.Scheduler.Allocation), "none")},
		{"Backend state", string(status.Scheduler.State)},
		{"Requests", fmt.Sprintf("%d active, %d queued", status.Scheduler.ActiveRequests, status.Scheduler.QueuedRequests)},
		{"Inventory", status.InventoryFingerprint},
	})
	if status.Resources != nil {
		fmt.Fprintf(app.Stdout, "\n%s\n", terminal.Heading("Host resources"))
		writeStatusRows(app.Stdout, terminal, gatewayResourceRows(*status.Resources))
		fmt.Fprintf(app.Stdout, "  %s\n\n", terminal.Muted("Host-wide RAM, not model memory. SoC power includes the CPU on APUs."))
	}
	rows := make([][]string, 0, len(status.Models))
	for _, model := range status.Models {
		detail := terminal.Command(model.ID)
		if metadata := gatewayModelMetadata(model); metadata != "" {
			detail += " · " + terminal.Muted(metadata)
		}
		if model.Diagnostic != "" {
			detail += " — " + terminal.Muted(model.Diagnostic)
		}
		rows = append(rows, []string{terminal.State(string(model.State)), terminal.Label(model.Application), detail})
	}
	lines, _ := ui.ColumnLines(rows, nil, "  ")
	for _, line := range lines {
		fmt.Fprintln(app.Stdout, line)
	}
	if status.Usage.Overall.Requests > 0 {
		fmt.Fprintf(app.Stdout, "\n%s\n", terminal.Heading("Usage since start"))
		writeStatusRows(app.Stdout, terminal, [][2]string{
			{"Requests", gatewayAggregateOutcomes(status.Usage.Overall)},
			{"Tokens", gatewayAggregateTokens(status.Usage.Overall.Tokens, status.Usage.Overall.Requests)},
			{"Inference", gatewayAggregateBackend(status.Usage.Overall.BackendTimings, status.Usage.Overall.Requests)},
			{"Mean timing", gatewayAggregateTiming(status.Usage.Overall.Timing)},
			{"First output", gatewayFirstOutputMean(status.Usage.Overall.Timing.FirstOutput, status.Usage.Overall.Requests)},
			{"Cache reuse", gatewayCacheReuse(status.Usage.Overall.CacheReuse)},
		})
		if len(status.Usage.Models) > 0 {
			usageRows := make([][]string, 0, len(status.Usage.Models))
			for _, model := range status.Usage.Models {
				usageRows = append(usageRows, []string{
					terminal.Command(model.Model),
					fmt.Sprintf("%d requests", model.Usage.Requests),
					terminal.Muted(gatewayAggregateTokens(model.Usage.Tokens, model.Usage.Requests) + " · " + gatewayAggregateBackend(model.Usage.BackendTimings, model.Usage.Requests)),
				})
				if model.Usage.Timing.FirstOutput.Observations > 0 || model.Usage.CacheReuse.Observations > 0 {
					usageRows = append(usageRows, []string{"", "", terminal.Muted("First output " + gatewayFirstOutputMean(model.Usage.Timing.FirstOutput, model.Usage.Requests) + " · cache " + gatewayCacheReuse(model.Usage.CacheReuse))})
				}
			}
			modelLines, _ := ui.ColumnLines(usageRows, nil, "  ")
			for _, line := range modelLines {
				fmt.Fprintln(app.Stdout, "  "+line)
			}
		}
	}
	if recentRequests > 0 {
		if len(status.Usage.Sessions) > 0 {
			fmt.Fprintf(app.Stdout, "\n%s\n", terminal.Heading("Recent sessions"))
			for _, session := range status.Usage.Sessions {
				fmt.Fprintf(app.Stdout, "  %s  %d requests · %s\n", terminal.Command(session.ID), session.Usage.Requests,
					terminal.Muted(gatewayAggregateTokens(session.Usage.Tokens, session.Usage.Requests)))
			}
		}
		fmt.Fprintf(app.Stdout, "\n%s\n", terminal.Heading("Recent requests"))
		if len(status.RecentRequests) == 0 {
			fmt.Fprintln(app.Stdout, terminal.Muted("No completed requests are recorded."))
			return nil
		}
		for _, record := range status.RecentRequests {
			statusText := "no HTTP response"
			if record.HTTPStatus != 0 {
				statusText = fmt.Sprintf("HTTP %d", record.HTTPStatus)
			}
			model := firstNonEmpty(record.Model, "unknown model")
			requestRows, _ := ui.ColumnLines([][]string{{
				terminal.State(string(record.Outcome)), terminal.Command(record.ID), terminal.Command(model),
				fmt.Sprintf("%s · %s total · %s wait · %s upstream", statusText,
					gatewayDuration(record.Timing.TotalMilliseconds), gatewayDuration(record.Timing.GatewayWaitMilliseconds), gatewayDuration(record.Timing.UpstreamMilliseconds)),
			}}, nil, "  ")
			fmt.Fprintln(app.Stdout, requestRows[0])
			fmt.Fprintf(app.Stdout, "    %s\n", terminal.Muted(gatewayRequestMetadata(record)))
		}
		fmt.Fprintln(app.Stdout, terminal.Muted("Wait includes scheduling and backend readiness. First output includes wait and is observed only for streams. Upstream also includes router loading and processing."))
	}
	return nil
}

func gatewayDuration(milliseconds int64) string {
	if milliseconds < 0 {
		milliseconds = 0
	}
	maxMilliseconds := int64(math.MaxInt64 / int64(time.Millisecond))
	if milliseconds > maxMilliseconds {
		milliseconds = maxMilliseconds
	}
	return (time.Duration(milliseconds) * time.Millisecond).String()
}

func gatewayRequestMetadata(record gateway.RequestRecord) string {
	parts := []string{firstNonEmpty(record.Application, "no application"), firstNonEmpty(record.Peer, "unknown peer")}
	if record.SessionID != "" {
		parts = append(parts, "session "+record.SessionID)
	}
	if record.UserAgent != "" {
		parts = append(parts, record.UserAgent)
	}
	if record.Stream {
		parts = append(parts, "stream")
		if record.Timing.FirstOutputMilliseconds != nil {
			parts = append(parts, gatewayDuration(*record.Timing.FirstOutputMilliseconds)+" first output")
		} else {
			parts = append(parts, "first output unavailable")
		}
	} else {
		parts = append(parts, "non-stream")
	}
	tokens := []string{}
	if record.Tokens.Input != nil {
		tokens = append(tokens, fmt.Sprintf("%d input", *record.Tokens.Input))
	}
	if record.Tokens.Output != nil {
		tokens = append(tokens, fmt.Sprintf("%d output", *record.Tokens.Output))
	}
	if record.Tokens.Cached != nil {
		tokens = append(tokens, fmt.Sprintf("%d cached", *record.Tokens.Cached))
		if input := record.Tokens.Input; input != nil && *input > 0 && *record.Tokens.Cached >= 0 && *record.Tokens.Cached <= *input {
			tokens = append(tokens, fmt.Sprintf("%.1f%% cache reuse", float64(*record.Tokens.Cached)*100/float64(*input)))
		}
	}
	if record.Tokens.Reasoning != nil {
		tokens = append(tokens, fmt.Sprintf("%d reasoning", *record.Tokens.Reasoning))
	}
	if len(tokens) == 0 {
		parts = append(parts, "tokens unavailable")
	} else {
		parts = append(parts, strings.Join(tokens, ", "))
	}
	parts = append(parts, gatewayRequestBackend(record.BackendTimings))
	parts = append(parts, gatewayControlMetadata(record.Controls))
	return strings.Join(parts, " · ")
}

func gatewayResourceRows(snapshot hostdoctor.ResourceSnapshot) [][2]string {
	bytes := func(value *uint64) string {
		if value == nil {
			return "unavailable"
		}
		return gatewayBinaryBytes(*value)
	}
	rows := [][2]string{{"Sampled", snapshot.CollectedAt}, {"RAM", bytes(snapshot.MemoryAvailableBytes) + " available / " + bytes(snapshot.MemoryTotalBytes) + " total"}}
	for _, gpu := range snapshot.GPUs {
		parts := []string{}
		if gpu.BusyPercent != nil {
			parts = append(parts, fmt.Sprintf("%.0f%% busy", *gpu.BusyPercent))
		}
		if gpu.TemperatureCelsius != nil {
			parts = append(parts, fmt.Sprintf("%.1f °C", *gpu.TemperatureCelsius))
		}
		if gpu.SoCPowerWatts != nil {
			parts = append(parts, fmt.Sprintf("%.1f W SoC (%s)", *gpu.SoCPowerWatts, gpu.PowerSample))
		}
		if len(parts) == 0 {
			parts = append(parts, "sensors unavailable")
		}
		rows = append(rows, [2]string{gpu.Device, strings.Join(parts, " · ")})
	}
	return rows
}

func gatewayFirstOutputMean(metric gateway.AggregateMetric, requests uint64) string {
	if metric.Observations == 0 {
		return "unavailable"
	}
	return fmt.Sprintf("%s mean (%d/%d requests observed)", gatewayMeanDuration(metric), metric.Observations, requests)
}

func gatewayCacheReuse(cache gateway.AggregateCacheReuse) string {
	if cache.Ratio == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%.1f%% (%d/%d input tokens, %d paired %s)", *cache.Ratio*100, cache.CachedTokens, cache.InputTokens, cache.Observations, plural(int(cache.Observations), "request", "requests"))
}

func gatewayModelMetadata(model gateway.StatusModel) string {
	parts := []string{gatewayContextSize(model.ConfiguredContext) + " configured context"}
	if runtime := model.Runtime; runtime != nil {
		if runtime.Context != nil {
			parts = append(parts, gatewayContextSize(*runtime.Context)+" effective")
		}
		if runtime.TrainingContext != nil {
			parts = append(parts, gatewayContextSize(*runtime.TrainingContext)+" trained")
		}
		if runtime.Parameters != nil {
			parts = append(parts, gatewayDecimalSize(*runtime.Parameters, "params"))
		}
		if runtime.ModelBytes != nil {
			parts = append(parts, gatewayBinaryBytes(*runtime.ModelBytes))
		}
		if runtime.Quantization != "" {
			parts = append(parts, runtime.Quantization)
		}
	}
	return strings.Join(parts, " · ")
}

func gatewayContextSize(value int64) string {
	if value <= 0 {
		return "unknown"
	}
	if value%(1024*1024) == 0 {
		return fmt.Sprintf("%dM", value/(1024*1024))
	}
	if value%1024 == 0 {
		return fmt.Sprintf("%dK", value/1024)
	}
	return fmt.Sprint(value)
}

func gatewayDecimalSize(value uint64, suffix string) string {
	scale, unit := float64(1), ""
	switch {
	case value >= 1_000_000_000:
		scale, unit = 1_000_000_000, "B"
	case value >= 1_000_000:
		scale, unit = 1_000_000, "M"
	case value >= 1_000:
		scale, unit = 1_000, "K"
	}
	if unit == "" {
		return fmt.Sprintf("%d %s", value, suffix)
	}
	return fmt.Sprintf("%.1f%s %s", float64(value)/scale, unit, suffix)
}

func gatewayBinaryBytes(value uint64) string {
	const gibibyte = uint64(1024 * 1024 * 1024)
	if value >= gibibyte {
		return fmt.Sprintf("%.1f GiB", float64(value)/float64(gibibyte))
	}
	return fmt.Sprintf("%d bytes", value)
}

func gatewayAggregateOutcomes(usage gateway.RequestAggregate) string {
	parts := []string{fmt.Sprintf("%d completed", usage.Requests)}
	for _, outcome := range []struct {
		count uint64
		label string
	}{
		{usage.Outcomes.Succeeded, "succeeded"},
		{usage.Outcomes.Rejected, "rejected"},
		{usage.Outcomes.Canceled, "canceled"},
		{usage.Outcomes.QueueFull, "queue-full"},
		{usage.Outcomes.BackendStartFailed, "backend-start-failed"},
		{usage.Outcomes.UpstreamError, "upstream-error"},
		{usage.Outcomes.Other, "other"},
	} {
		if outcome.count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", outcome.count, outcome.label))
		}
	}
	return strings.Join(parts, " · ")
}

func gatewayAggregateTokens(tokens gateway.AggregateTokens, requests uint64) string {
	parts := []string{}
	for _, token := range []struct {
		metric gateway.AggregateMetric
		label  string
	}{
		{tokens.Input, "input"},
		{tokens.Output, "output"},
		{tokens.Cached, "cached"},
		{tokens.Reasoning, "reasoning"},
	} {
		if token.metric.Observations == 0 {
			continue
		}
		value := fmt.Sprintf("%d %s", token.metric.Total, token.label)
		if token.metric.Observations != requests {
			value += fmt.Sprintf(" (%d/%d reported)", token.metric.Observations, requests)
		}
		parts = append(parts, value)
	}
	if len(parts) == 0 {
		return "unavailable"
	}
	return strings.Join(parts, " · ")
}

func gatewayAggregateTiming(timing gateway.AggregateTiming) string {
	return fmt.Sprintf("%s wait · %s upstream · %s total",
		gatewayMeanDuration(timing.GatewayWait), gatewayMeanDuration(timing.Upstream), gatewayMeanDuration(timing.Total))
}

func gatewayAggregateBackend(backend gateway.AggregateBackendTimings, requests uint64) string {
	parts := []string{}
	for _, item := range []struct {
		metric gateway.AggregateThroughput
		label  string
	}{
		{backend.PromptProcessing, "PP"},
		{backend.TokenGeneration, "TG"},
	} {
		if item.metric.TokensPerSecond == nil {
			continue
		}
		value := fmt.Sprintf("%s %.2f tok/s", item.label, *item.metric.TokensPerSecond)
		if item.metric.Observations != requests {
			value += fmt.Sprintf(" (%d/%d reported)", item.metric.Observations, requests)
		}
		parts = append(parts, value)
	}
	draft := backend.SpeculativeDraft
	if draft.AcceptanceRatio != nil {
		value := fmt.Sprintf("draft %d/%d accepted (%.1f%%)", draft.AcceptedTokens, draft.DraftTokens, *draft.AcceptanceRatio*100)
		if draft.Observations != requests {
			value += fmt.Sprintf(" (%d/%d reported)", draft.Observations, requests)
		}
		parts = append(parts, value)
	}
	if len(parts) == 0 {
		return "unavailable"
	}
	return strings.Join(parts, " · ")
}

func gatewayRequestBackend(backend gateway.BackendTimings) string {
	parts := []string{}
	for _, item := range []struct {
		tokens       *int64
		milliseconds *float64
		label        string
		firstIsFree  bool
	}{
		{backend.PromptTokens, backend.PromptMilliseconds, "PP", false},
		{backend.GeneratedTokens, backend.GeneratedMilliseconds, "TG", true},
	} {
		if item.tokens != nil && item.milliseconds != nil && *item.milliseconds > 0 {
			timedTokens := *item.tokens
			if item.firstIsFree && timedTokens > 0 {
				timedTokens--
			}
			parts = append(parts, fmt.Sprintf("%s %.2f tok/s", item.label, float64(timedTokens)*1000 / *item.milliseconds))
		}
	}
	if backend.DraftTokens != nil && backend.DraftAcceptedTokens != nil && *backend.DraftTokens > 0 && *backend.DraftAcceptedTokens <= *backend.DraftTokens {
		parts = append(parts, fmt.Sprintf("draft %d/%d accepted", *backend.DraftAcceptedTokens, *backend.DraftTokens))
	}
	if len(parts) == 0 {
		return "inference timings unavailable"
	}
	return strings.Join(parts, " · ")
}

func gatewayMeanDuration(metric gateway.AggregateMetric) string {
	if metric.Observations == 0 {
		return "unavailable"
	}
	mean := metric.Total / metric.Observations
	maxMilliseconds := uint64(math.MaxInt64 / int64(time.Millisecond))
	if mean > maxMilliseconds {
		mean = maxMilliseconds
	}
	return gatewayDuration(int64(mean))
}

func gatewayControlMetadata(controls gateway.RequestControls) string {
	reasoning := explicitGatewayControls(controls.Reasoning)
	samplers := explicitGatewayControls(controls.Sampling)
	parts := []string{}
	if controls.SamplingPolicy != "" {
		parts = append(parts, controls.SamplingPolicy+" / "+controls.SamplingMode)
	}
	if len(reasoning) == 0 {
		parts = append(parts, "reasoning defaults")
	} else {
		parts = append(parts, strings.Join(reasoning, ", "))
	}
	if len(samplers) == 0 {
		parts = append(parts, "sampler defaults")
	} else {
		parts = append(parts, strings.Join(samplers, ", "))
	}
	if len(controls.Diagnostics) > 0 {
		parts = append(parts, fmt.Sprintf("%d control diagnostics", len(controls.Diagnostics)))
	}
	return strings.Join(parts, " · ")
}

func explicitGatewayControls(controls []gateway.ObservedControl) []string {
	result := []string{}
	for _, control := range controls {
		switch control.Source {
		case gateway.ControlClient:
			result = append(result, control.Name+"="+control.Value)
		case gateway.ControlGatewayDefault:
			result = append(result, control.Name+"="+control.Value+" (gateway)")
		case gateway.ControlInvalid:
			result = append(result, control.Name+"=invalid")
		}
	}
	return result
}
