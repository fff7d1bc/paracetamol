package gateway

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"paracetamol/internal/config"
	"paracetamol/internal/identity"
	"paracetamol/internal/podman"
	"paracetamol/internal/process"
	"paracetamol/internal/runtime"
	"paracetamol/internal/textmodel"
)

const (
	GatewayBackendRole    = "gateway-backend"
	DefaultStartupTimeout = 30 * time.Minute
)

var gatewayContainerNames = map[Allocation]string{
	AllocationLlamaCPP: identity.Container("gateway-llama-cpp"),
}

var GatewayInstanceLabel = identity.LabelNamespace + ".gateway.instance"

type LifecycleOptions struct {
	InstanceID        string
	Registry          Registry
	DataRoot          string
	Profile           string
	RenderNodes       []string
	LlamaBackend      string
	LlamaModelsMax    int
	LlamaSlots        int
	RouterPreset      string
	SourceRevision    string
	VolumeSuffix      string
	Unconfined        bool
	StartupTimeout    time.Duration
	Runner            process.Runner
	Log               io.Writer
	ReadinessInterval time.Duration
}

type ContainerLifecycle struct {
	options  LifecycleOptions
	podman   podman.Client
	client   *http.Client
	logMu    sync.Mutex
	follower *backendLogFollower
	backends map[Allocation]*backendContainer
}

// The scheduler serializes lifecycle operations. Keep even an unconfirmed
// launch until cleanup succeeds, so cancellation cannot lose its identity.
type backendContainer struct {
	launchID string
	target   *podman.OwnedContainer
}

type backendLogFollower struct {
	allocation Allocation
	cancel     context.CancelFunc
	done       chan struct{}
}

// A startup failure normally leaves no backend behind. If exact-owned cleanup
// also fails, the scheduler must retain the allocation rather than start a
// replacement or forget the container that still needs shutdown cleanup.
type backendCleanupError struct{ error }

func (err *backendCleanupError) Unwrap() error { return err.error }

func NewContainerLifecycle(options LifecycleOptions) (*ContainerLifecycle, error) {
	if !ValidInstanceID(options.InstanceID) {
		return nil, fmt.Errorf("gateway backend lifecycle requires a canonical instance identity")
	}
	if options.Runner == nil || options.DataRoot == "" || options.Profile == "" || len(options.Registry.Models) == 0 {
		return nil, fmt.Errorf("invalid gateway backend lifecycle configuration")
	}
	for _, model := range options.Registry.Models {
		if model.Backend != textmodel.BackendLlamaCPP {
			return nil, fmt.Errorf("gateway backend lifecycle supports only llama.cpp")
		}
	}
	if options.LlamaBackend != "rocm" && options.LlamaBackend != "vulkan" {
		return nil, fmt.Errorf("invalid gateway llama.cpp backend %q", options.LlamaBackend)
	}
	if options.LlamaModelsMax < 1 {
		return nil, fmt.Errorf("gateway llama.cpp models-max must be positive")
	}
	if options.RouterPreset == "" {
		return nil, fmt.Errorf("gateway llama.cpp inventory requires a router preset")
	}
	if options.LlamaSlots == 0 {
		options.LlamaSlots = config.DefaultLlamaSlots
	}
	if options.LlamaSlots < 1 || options.LlamaSlots > 64 {
		return nil, fmt.Errorf("gateway request slots must be between 1 and 64")
	}
	if options.StartupTimeout <= 0 {
		options.StartupTimeout = DefaultStartupTimeout
	}
	if options.ReadinessInterval <= 0 {
		options.ReadinessInterval = 500 * time.Millisecond
	}
	if options.Log == nil {
		options.Log = os.Stderr
	}
	options.Log = atomicLogWriter(options.Log)
	return &ContainerLifecycle{
		options:  options,
		podman:   podman.Client{Runner: options.Runner},
		client:   &http.Client{Timeout: 2 * time.Second},
		backends: make(map[Allocation]*backendContainer),
	}, nil
}

// Preflight validates every selected backend without removing containers.
// A canonical instance label identifies a process, not whether it is dead.
func (lifecycle *ContainerLifecycle) Preflight(ctx context.Context, allocations []Allocation) error {
	if err := lifecycle.podman.RequireRootless(ctx); err != nil {
		return err
	}
	seen := map[Allocation]bool{}
	for _, allocation := range allocations {
		if _, ok := gatewayContainerNames[allocation]; !ok {
			return fmt.Errorf("unknown gateway allocation %q", allocation)
		}
		if seen[allocation] {
			continue
		}
		seen[allocation] = true
		application, _ := config.ApplicationByID(string(allocation))
		present, err := lifecycle.podman.Exists(ctx, "image", application.Image)
		if err != nil {
			return err
		}
		if !present {
			return fmt.Errorf("gateway application image is not built: %s", application.Image)
		}
		if err := lifecycle.requireAvailable(ctx, allocation); err != nil {
			return err
		}
		if err := lifecycle.requireNoOtherEngine(ctx, allocation); err != nil {
			return err
		}
	}
	return nil
}

func (lifecycle *ContainerLifecycle) Start(ctx context.Context, allocation Allocation) (_ *url.URL, err error) {
	if _, ok := gatewayContainerNames[allocation]; !ok {
		return nil, fmt.Errorf("unknown gateway allocation %q", allocation)
	}
	if lifecycle.backends[allocation] != nil {
		return nil, fmt.Errorf("gateway %s backend still requires cleanup", allocation)
	}
	if err := lifecycle.requireAvailable(ctx, allocation); err != nil {
		return nil, err
	}
	if err := lifecycle.requireNoOtherEngine(ctx, allocation); err != nil {
		return nil, err
	}
	command, internalPort, readinessPath, err := lifecycle.command(allocation)
	if err != nil {
		return nil, err
	}
	command, launchID, err := podman.WithLaunchIdentity(command)
	if err != nil {
		return nil, err
	}
	backend := &backendContainer{launchID: launchID}
	lifecycle.backends[allocation] = backend
	logLine(lifecycle.options.Log, "gateway | starting %s backend", allocation)
	// Podman can create the detached backend before its client is canceled or
	// otherwise fails. Every failure after attempting run therefore needs the
	// same exact-owned cleanup, independent of the startup context's lifetime.
	defer func() {
		if err == nil {
			return
		}
		lifecycle.stopFollowingBackendLogs(allocation)
		if cleanupErr := lifecycle.removeOwned(context.WithoutCancel(ctx), allocation); cleanupErr != nil {
			err = &backendCleanupError{errors.Join(err, fmt.Errorf("clean up gateway %s backend: %w", allocation, cleanupErr))}
		}
	}()
	result, err := lifecycle.options.Runner.Run(ctx, process.Command{Name: command[0], Args: command[1:]})
	if err != nil {
		return nil, fmt.Errorf("start gateway %s backend: %w", allocation, err)
	}
	if result.Status != 0 {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = fmt.Sprintf("podman exited with status %d", result.Status)
		}
		return nil, fmt.Errorf("start gateway %s backend: %s", allocation, detail)
	}
	id := strings.TrimSpace(string(result.Stdout))
	target, err := lifecycle.captureBackend(ctx, allocation, id, launchID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, fmt.Errorf("gateway %s backend exited before its identity was captured", allocation)
	}
	backend.target = target
	if err := lifecycle.followBackendLogs(allocation, backend.target.ID); err != nil {
		return nil, err
	}
	hostPort, err := lifecycle.podman.PublishedLoopbackPort(ctx, backend.target.ID, internalPort)
	if err != nil {
		return nil, err
	}
	upstream, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", hostPort))
	readyContext, cancel := context.WithTimeout(ctx, lifecycle.options.StartupTimeout)
	defer cancel()
	if err := lifecycle.waitReady(readyContext, allocation, *backend.target, upstream.ResolveReference(&url.URL{Path: readinessPath})); err != nil {
		return nil, err
	}
	logLine(lifecycle.options.Log, "gateway | %s backend ready on private port %d", allocation, hostPort)
	return upstream, nil
}

func (lifecycle *ContainerLifecycle) Stop(ctx context.Context, allocation Allocation) error {
	if _, ok := gatewayContainerNames[allocation]; !ok {
		return fmt.Errorf("unknown gateway allocation %q", allocation)
	}
	logLine(lifecycle.options.Log, "gateway | stopping %s backend", allocation)
	lifecycle.stopFollowingBackendLogs(allocation)
	return lifecycle.removeOwned(ctx, allocation)
}

func (lifecycle *ContainerLifecycle) followBackendLogs(allocation Allocation, id string) error {
	lifecycle.logMu.Lock()
	if lifecycle.follower != nil {
		active := lifecycle.follower.allocation
		lifecycle.logMu.Unlock()
		return fmt.Errorf("gateway is already following %s backend logs", active)
	}
	ctx, cancel := context.WithCancel(context.Background())
	follower := &backendLogFollower{allocation: allocation, cancel: cancel, done: make(chan struct{})}
	lifecycle.follower = follower
	lifecycle.logMu.Unlock()

	logLine(lifecycle.options.Log, "gateway | following %s backend logs", allocation)
	output := newPrefixedLineWriter(lifecycle.options.Log, string(allocation)+" | ")
	go func() {
		defer close(follower.done)
		err := lifecycle.podman.Logs(ctx, podman.LogOptions{
			Container: id, Follow: true, All: true,
			Streams: podman.Streams{Stdout: output, Stderr: output},
		})
		output.finish()
		if err != nil && ctx.Err() == nil {
			logLine(lifecycle.options.Log, "gateway | %s backend log stream ended: %v", allocation, err)
		}
	}()
	return nil
}

func (lifecycle *ContainerLifecycle) stopFollowingBackendLogs(allocation Allocation) {
	lifecycle.logMu.Lock()
	follower := lifecycle.follower
	if follower == nil || follower.allocation != allocation {
		lifecycle.logMu.Unlock()
		return
	}
	lifecycle.follower = nil
	lifecycle.logMu.Unlock()
	follower.cancel()
	<-follower.done
}

func (lifecycle *ContainerLifecycle) command(allocation Allocation) ([]string, int, string, error) {
	if allocation != AllocationLlamaCPP {
		return nil, 0, "", fmt.Errorf("unknown gateway allocation %q", allocation)
	}
	application, _ := config.ApplicationByID(string(allocation))
	name := gatewayContainerNames[allocation]
	command, err := runtime.LlamaCommand(runtime.LlamaOptions{
		Image: application.Image, Profile: lifecycle.options.Profile, Mode: "server",
		DataDir: lifecycle.options.DataRoot, Backend: lifecycle.options.LlamaBackend,
		SourceRevision: lifecycle.options.SourceRevision, RouterPreset: lifecycle.options.RouterPreset,
		ModelsMax: lifecycle.options.LlamaModelsMax, Slots: lifecycle.options.LlamaSlots, RenderNodes: lifecycle.options.RenderNodes,
		Listen: "127.0.0.1", Port: application.Port, Detach: true, Unconfined: lifecycle.options.Unconfined,
		ContainerName: name, ContainerRole: GatewayBackendRole, AutoRemove: true, DynamicHostPort: true,
	}, lifecycle.options.VolumeSuffix)
	if err == nil {
		// Podman labels precede the image; appending would alter llama.cpp's
		// argv instead of binding this container to its serving gateway.
		command = slices.Insert(command, 2, "--label", GatewayInstanceLabel+"="+lifecycle.options.InstanceID)
	}
	return command, application.Port, "/health", err
}

func (lifecycle *ContainerLifecycle) waitReady(ctx context.Context, allocation Allocation, target podman.OwnedContainer, endpoint *url.URL) error {
	ticker := time.NewTicker(lifecycle.options.ReadinessInterval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("gateway %s backend did not become ready: %w", allocation, err)
		}
		if err := lifecycle.podman.RequireOwnedContainerRunning(ctx, target); err != nil {
			return err
		}
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		response, err := lifecycle.client.Do(request)
		if err == nil {
			_, _ = io.CopyN(io.Discard, response.Body, 4096)
			response.Body.Close()
			if response.StatusCode >= 200 && response.StatusCode < 300 {
				return lifecycle.podman.RequireOwnedContainerRunning(ctx, target)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gateway %s backend did not become ready: %w", allocation, ctx.Err())
		case <-ticker.C:
		}
	}
}

// requireNoOtherEngine closes the detached-direct-run gap: a gateway must not
// start beside another managed backend container for the same engine, even
// when that command is detached and no longer holds the local operation lease.
func (lifecycle *ContainerLifecycle) requireNoOtherEngine(ctx context.Context, allocation Allocation) error {
	names, err := lifecycle.podman.ManagedContainerNames(ctx, string(allocation))
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("gateway cannot start %s while managed container %s exists", string(allocation), strings.Join(names, ", "))
	}
	return nil
}

func (lifecycle *ContainerLifecycle) requireAvailable(ctx context.Context, allocation Allocation) error {
	application := string(allocation)
	target := gatewayContainerNames[allocation]
	names, err := lifecycle.podman.ManagedContainerNames(ctx, application)
	if err != nil {
		return err
	}
	targetSeen := false
	for _, name := range names {
		if name != target {
			return fmt.Errorf("gateway cannot use %s while managed container %s exists", application, name)
		}
		targetSeen = true
	}
	exists, err := lifecycle.podman.Exists(ctx, "container", target)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if !targetSeen {
		return fmt.Errorf("gateway container name is occupied by an unmanaged container: %s", target)
	}
	labels, err := lifecycle.podman.ContainerLabels(ctx, target)
	if err != nil {
		return err
	}
	if labels[podman.ManagedContainerLabel] != "true" || labels[podman.ManagedApplicationLabel] != application || labels[podman.ManagedRoleLabel] != GatewayBackendRole || !ValidInstanceID(labels[GatewayInstanceLabel]) {
		return fmt.Errorf("gateway container name has unexpected ownership labels: %s", target)
	}
	return fmt.Errorf("gateway backend container already exists; stop its owner or verify and remove the exact orphan explicitly: %s", target)
}

func (lifecycle *ContainerLifecycle) removeOwned(ctx context.Context, allocation Allocation) error {
	backend := lifecycle.backends[allocation]
	if backend == nil {
		return nil
	}
	if backend.target == nil {
		// A failed Podman client may provide no ID after creating a container.
		// Discover full IDs, including renamed originals. Names cannot redirect
		// recovery between discovery and inspection. Filters are only hints:
		// inspect this launch's complete identity again before any removal.
		raw, err := lifecycle.podman.Capture(ctx, []string{
			"ps", "--all", "--no-trunc",
			"--filter", "label=" + podman.ManagedContainerLabel + "=true",
			"--filter", "label=" + podman.ManagedApplicationLabel + "=" + string(allocation),
			"--filter", "label=" + podman.ManagedRoleLabel + "=" + GatewayBackendRole,
			"--filter", "label=" + GatewayInstanceLabel + "=" + lifecycle.options.InstanceID,
			"--filter", "label=" + podman.ManagedLaunchLabel + "=" + backend.launchID,
			"--format", "{{.ID}}",
		}, "cannot discover failed gateway backend launch")
		if err != nil {
			return err
		}
		var found *podman.OwnedContainer
		for _, id := range strings.Split(raw, "\n") {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			target, err := lifecycle.captureBackend(ctx, allocation, id, backend.launchID)
			if err != nil {
				return err
			}
			if target == nil {
				continue
			}
			if found != nil && found.ID != target.ID {
				return fmt.Errorf("ambiguous gateway backend launch identity")
			}
			found = target
		}
		backend.target = found
	}
	// Cleanup must not depend on the foreground terminal still accepting output
	// (for example after an SSH connection drops). Capture Podman's small result
	// internally rather than wiring it to the possibly broken gateway log.
	if backend.target != nil {
		if err := lifecycle.podman.RemoveOwnedContainer(ctx, *backend.target, 2, podman.Streams{}); err != nil {
			return err
		}
	}
	delete(lifecycle.backends, allocation)
	return nil
}

func (lifecycle *ContainerLifecycle) captureBackend(ctx context.Context, allocation Allocation, reference, launchID string) (*podman.OwnedContainer, error) {
	decoded, err := hex.DecodeString(reference)
	if err != nil || len(decoded) != 32 || strings.ToLower(reference) != reference {
		return nil, fmt.Errorf("gateway Podman returned an invalid container ID")
	}
	target, err := lifecycle.podman.InspectOwnedContainer(ctx, reference, string(allocation), GatewayBackendRole)
	if err != nil || target == nil {
		return nil, err
	}
	if target.ID != reference || target.Labels[GatewayInstanceLabel] != lifecycle.options.InstanceID || target.Labels[podman.ManagedLaunchLabel] != launchID {
		return nil, fmt.Errorf("gateway backend has unexpected ownership labels: %s", reference)
	}
	return target, nil
}
