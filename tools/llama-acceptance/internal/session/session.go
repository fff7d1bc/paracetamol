// Package session supervises one foreground gateway. The gateway remains the
// sole owner of its backend containers and local lifecycle reservation.
package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/benchmark"
	"paracetamol/internal/catalog"
	"paracetamol/internal/gateway"
	"paracetamol/internal/identity"
	"paracetamol/internal/podman"
	"paracetamol/tools/llama-acceptance/internal/guard"
	"paracetamol/tools/llama-acceptance/internal/transport"
)

type Options struct {
	Root, Controller, DataDir, RenderNode, Model, ImageID, Dir string
	Port                                                       int
	Experimental                                               bool
}

type Receipt struct {
	Instance     string `json:"instance"`
	Inventory    string `json:"inventory"`
	ContainerID  string `json:"container_id"`
	Clean        bool   `json:"clean"`
	CleanupError string `json:"cleanup_error,omitempty"`
}

type Gateway struct {
	URL, KeyFile, Instance, Inventory string
	opts                              Options
	key                               string
	ops                               operations
	backend                           string
	warmAttempted                     bool
}

type child interface {
	Done() <-chan struct{}
	Interrupt() error
	Result() error
}

type operations struct {
	start       func(Options, []string, []string, io.Writer, io.Writer) (child, error)
	status      func(context.Context, string, string, int) (gateway.Status, error)
	podman      func(context.Context, []string) ([]byte, error)
	portFree    func(int) error
	kernel      func(context.Context, string) (context.Context, func() error, error)
	memory      func(context.Context, int64) (context.Context, context.CancelFunc)
	catalog     func(string) (catalog.Catalog, error)
	environment []string
	pause       time.Duration
}

// WithGateway starts only the prepared controller, never a build or container.
// Cancellation signals retained direct children; it never uses the unbound
// same-HOME stop socket, persisted PIDs, container names or process groups.
func WithGateway(ctx context.Context, opts Options, fn func(context.Context, *Gateway) error) (Receipt, error) {
	return withGateway(ctx, opts, fn, operations{
		start: startChild, status: gateway.FetchStatus, podman: podmanCommand, portFree: benchmark.PortAvailable,
		kernel: guard.StartKernel, memory: guard.Memory, environment: os.Environ(), pause: 50 * time.Millisecond,
	})
}

func withGateway(ctx context.Context, opts Options, fn func(context.Context, *Gateway) error, ops operations) (receipt Receipt, result error) {
	if err := validateOptions(opts); err != nil {
		return receipt, err
	}
	if fn == nil {
		return receipt, fmt.Errorf("gateway session requires an observation")
	}
	if err := ctx.Err(); err != nil {
		return receipt, context.Cause(ctx)
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return receipt, err
	}
	key := hex.EncodeToString(token[:])
	keyFile := filepath.Join(opts.Dir, "gateway.key")
	if err := atomicfile.Write(keyFile, []byte(key+"\n"), 0600, atomicfile.Create); err != nil {
		return receipt, err
	}
	defer func() {
		if err := os.Remove(keyFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("remove ephemeral gateway key: %w", err))
		}
	}()
	// Keep guards independent of observation cancellation until graceful shutdown
	// and its final journal drain have finished.
	monitor, stopKernel, err := ops.kernel(context.WithoutCancel(ctx), opts.Dir)
	if err != nil {
		return receipt, err
	}
	monitor, stopMemory := ops.memory(monitor, 8<<30)
	work, cancel := context.WithCancelCause(monitor)
	stopParent := context.AfterFunc(ctx, func() { cancel(context.Cause(ctx)) })
	defer func() {
		stopParent()
		cancel(context.Canceled)
		stopMemory()
		result = errors.Join(result, stopKernel())
	}()
	if monitor.Err() != nil {
		return receipt, context.Cause(monitor)
	}
	env, err := Environment(ops.environment, opts.Experimental)
	if err != nil {
		return receipt, err
	}
	stdout, err := os.OpenFile(filepath.Join(opts.Dir, "gateway.stdout.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return receipt, err
	}
	defer stdout.Close()
	stderr, err := os.OpenFile(filepath.Join(opts.Dir, "gateway.stderr.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return receipt, err
	}
	defer stderr.Close()
	g := &Gateway{opts: opts, ops: ops, key: key, KeyFile: keyFile, URL: "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.Port)) + "/v1"}
	args := []string{
		"--no-config", "run", "gateway", "--application", "llama-cpp", "--profile", "strix-halo",
		"--render-node", opts.RenderNode, "--data-dir", opts.DataDir, "--listen", "127.0.0.1",
		"--port", strconv.Itoa(opts.Port), "--backend", "rocm", "--models-max", "1",
		"--slots", "4", "--statistics=false", "--api-key-file", keyFile,
	}
	if err := ops.portFree(opts.Port); err != nil {
		return receipt, fmt.Errorf("gateway listener already in use: %w", err)
	}
	if work.Err() != nil {
		return receipt, context.Cause(work)
	}
	process, err := ops.start(opts, args, env, stdout, stderr)
	if err != nil {
		return receipt, fmt.Errorf("start prepared gateway: %w", err)
	}
	defer func() {
		cleanup := g.shutdown(process)
		receipt.Instance, receipt.Inventory, receipt.ContainerID = g.Instance, g.Inventory, g.backend
		receipt.Clean = cleanup == nil
		if cleanup != nil {
			receipt.CleanupError = cleanup.Error()
		}
		result = errors.Join(result, cleanup)
		if err := context.Cause(monitor); err != nil {
			result = errors.Join(result, err)
		}
	}()
	go func() {
		select {
		case <-process.Done():
			cancel(fmt.Errorf("owned gateway exited during observation: %v", process.Result()))
		case <-work.Done():
		}
	}()
	startup, stopStartup := context.WithTimeout(work, 30*time.Second)
	err = g.ready(startup, process)
	stopStartup()
	if err != nil {
		return receipt, err
	}
	if work.Err() != nil {
		return receipt, context.Cause(work)
	}
	result = fn(work, g)
	if work.Err() != nil {
		result = errors.Join(result, context.Cause(work))
	}
	return receipt, result
}

func validateOptions(opts Options) error {
	for name, value := range map[string]string{"root": opts.Root, "controller": opts.Controller, "data directory": opts.DataDir, "observation directory": opts.Dir} {
		if !filepath.IsAbs(value) || filepath.Clean(value) != value {
			return fmt.Errorf("%s must be an absolute clean path", name)
		}
	}
	for _, path := range []string{opts.Root, opts.DataDir, opts.Dir} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("session directory unavailable: %s", path)
		}
		if path == opts.Dir && info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("observation directory must be private")
		}
	}
	rel, err := filepath.Rel(filepath.Join(opts.Root, "build"), opts.Dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("observation directory must be below checkout build")
	}
	// An apparently anchored path must not enter another tree through a build
	// symlink. Every observation ancestor already exists before the session.
	ancestor := filepath.Join(opts.Root, "build")
	for _, part := range append([]string{""}, strings.Split(rel, string(filepath.Separator))...) {
		ancestor = filepath.Join(ancestor, part)
		info, err := os.Lstat(ancestor)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("observation path contains an unavailable or linked directory")
		}
	}
	file, err := os.OpenFile(opts.Controller, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("cannot open prepared controller: %w", err)
	}
	defer file.Close()
	controller, err := file.Stat()
	var magic [4]byte
	if err != nil || !controller.Mode().IsRegular() || controller.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("prepared controller must be an executable regular file")
	}
	if _, err := io.ReadFull(file, magic[:]); err != nil || magic != [4]byte{0x7f, 'E', 'L', 'F'} {
		return fmt.Errorf("prepared controller must be a compiled ELF binary, not a launcher")
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return fmt.Errorf("gateway port must be in 1..65535")
	}
	if !fullID(strings.TrimPrefix(opts.ImageID, "sha256:"), 64) {
		return fmt.Errorf("session requires a full immutable image ID")
	}
	if opts.Model == "" || opts.RenderNode == "" {
		return fmt.Errorf("session requires a model and exact render node")
	}
	return nil
}

// Environment keeps the operator's ordinary HOME and rootless runtime access,
// while excluding inherited controller, inference, remote Podman and credential
// overrides. Both the prepared controller and frozen checkers use this policy.
func Environment(environment []string, experimental bool) ([]string, error) {
	allowed := map[string]bool{"HOME": true, "PATH": true, "XDG_RUNTIME_DIR": true, "DBUS_SESSION_BUS_ADDRESS": true}
	values := map[string]string{}
	for _, assignment := range environment {
		k, v, ok := strings.Cut(assignment, "=")
		if ok && allowed[k] {
			values[k] = v
		}
	}
	if !filepath.IsAbs(values["HOME"]) || values["PATH"] == "" {
		return nil, fmt.Errorf("gateway requires the ordinary absolute HOME and PATH")
	}
	var result []string
	for _, k := range []string{"HOME", "PATH", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := values[k]; ok {
			result = append(result, k+"="+v)
		}
	}
	result = append(result, "LC_ALL=C", "LANG=C", "TERM=dumb", "NO_COLOR=1")
	if experimental {
		result = append(result, identity.EnvironmentPrefix()+"_EXPERIMENTAL=1")
	}
	return result, nil
}

func fullID(s string, size int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(s) == size && len(b)*2 == size && strings.ToLower(s) == s && strings.Trim(s, "0") != ""
}

type osChild struct {
	command *exec.Cmd
	done    chan struct{}
	err     error
}

func (c *osChild) Done() <-chan struct{} { return c.done }
func (c *osChild) Interrupt() error      { return c.command.Process.Signal(os.Interrupt) }
func (c *osChild) Result() error         { <-c.done; return c.err }
func startChild(opts Options, args, environment []string, stdout, stderr io.Writer) (child, error) {
	command := exec.Command(opts.Controller, args...)
	command.Dir, command.Env, command.Stdout, command.Stderr = opts.Root, environment, stdout, stderr
	// Prevent terminal signals from reaching the gateway before the runner has
	// canceled its checker and preserved request evidence. Signal only this PID.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return nil, err
	}
	c := &osChild{command: command, done: make(chan struct{})}
	go func() { c.err = command.Wait(); close(c.done) }()
	return c, nil
}

func podmanCommand(ctx context.Context, args []string) ([]byte, error) {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(probe, "podman", args...)
	environment, err := Environment(os.Environ(), false)
	if err != nil {
		return nil, err
	}
	command.Env = environment
	// Metadata commands have no permission to mutate containers. Bound output
	// independently of process completion to avoid retaining an unbounded reply.
	var output limitedOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = time.Second
	err = command.Run()
	if len(args) == 3 && args[0] == "container" && args[1] == "exists" {
		if err == nil {
			return []byte("true"), nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return []byte("false"), nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("podman metadata failed: %w", err)
	}
	return output.data, nil
}

type limitedOutput struct{ data []byte }

func (o *limitedOutput) Write(b []byte) (int, error) {
	if len(o.data)+len(b) > 4<<20 {
		return 0, fmt.Errorf("metadata output exceeded bound")
	}
	o.data = append(o.data, b...)
	return len(b), nil
}

func (g *Gateway) status(ctx context.Context) (gateway.Status, error) {
	s, err := g.ops.status(ctx, g.URL, g.key, 0)
	if err != nil {
		return s, err
	}
	if !s.AuthenticationEnabled || !gateway.ValidInstanceID(s.InstanceID) || !fullID(s.InventoryFingerprint, 64) {
		return s, fmt.Errorf("gateway lacks authenticated canonical identity")
	}
	if g.Instance != "" && (s.InstanceID != g.Instance || s.InventoryFingerprint != g.Inventory) {
		return s, fmt.Errorf("gateway instance or frozen inventory changed")
	}
	found := false
	for _, m := range s.Models {
		if m.ID == g.opts.Model && m.Application == "llama-cpp" {
			found = true
		}
	}
	if !found {
		return s, fmt.Errorf("selected model is absent from gateway inventory")
	}
	return s, nil
}

func (g *Gateway) ready(ctx context.Context, c child) error {
	for {
		select {
		case <-c.Done():
			return fmt.Errorf("gateway exited before readiness: %w", c.Result())
		default:
		}
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		s, err := g.status(ctx)
		if err == nil {
			if s.Gateway != "ready" || s.Scheduler.State != gateway.StateUnloaded || s.Scheduler.ActiveRequests != 0 || s.Scheduler.QueuedRequests != 0 {
				return fmt.Errorf("new gateway is not unloaded and idle")
			}
			g.Instance, g.Inventory = s.InstanceID, s.InventoryFingerprint
			return atomicfile.JSON(filepath.Join(g.opts.Dir, "gateway-identity.json"), Receipt{Instance: g.Instance, Inventory: g.Inventory}, 0600, atomicfile.Create)
		}
		// Only connectivity failures can mean that our child has not yet bound.
		// An actual HTTP response with the wrong credential/identity is never adopted.
		var network *net.OpError
		if !errors.As(err, &network) {
			return fmt.Errorf("gateway startup identity check: %w", err)
		}
		timer := time.NewTimer(g.ops.pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return context.Cause(ctx)
		case <-c.Done():
			timer.Stop()
			return fmt.Errorf("gateway exited before readiness: %w", c.Result())
		case <-timer.C:
		}
	}
}

type inspected struct {
	ID          string `json:"Id"`
	Image, Name string
	State       struct{ Running bool }
	Config      struct{ Labels map[string]string }
}

func (g *Gateway) ownedIDs(ctx context.Context) ([]string, error) {
	if g.Instance == "" {
		return nil, fmt.Errorf("gateway instance was not captured")
	}
	args := []string{"ps", "--all", "--no-trunc",
		"--filter", "label=" + podman.ManagedContainerLabel + "=true",
		"--filter", "label=" + podman.ManagedApplicationLabel + "=llama-cpp",
		"--filter", "label=" + podman.ManagedRoleLabel + "=" + gateway.GatewayBackendRole,
		"--filter", "label=" + gateway.GatewayInstanceLabel + "=" + g.Instance,
		"--format", "{{.ID}}",
	}
	raw, err := g.ops.podman(ctx, args)
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(raw))
	if len(ids) > 1 {
		return nil, fmt.Errorf("ambiguous owned gateway backend")
	}
	for _, id := range ids {
		if !fullID(id, 64) {
			return nil, fmt.Errorf("podman did not return a full container ID")
		}
	}
	return ids, nil
}

// Backend discovers the child only through the authenticated process instance,
// then inspects its full ID, image and all lifecycle ownership labels.
func (g *Gateway) Backend(ctx context.Context) (string, error) {
	s, err := g.status(ctx)
	if err != nil {
		return "", err
	}
	if s.Scheduler.State != gateway.StateReady || s.Scheduler.Allocation != gateway.AllocationLlamaCPP {
		return "", fmt.Errorf("gateway backend is not ready")
	}
	ids, err := g.ownedIDs(ctx)
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("gateway backend was not found")
	}
	raw, err := g.ops.podman(ctx, []string{"container", "inspect", ids[0]})
	if err != nil {
		return "", err
	}
	var records []inspected
	if err := json.Unmarshal(raw, &records); err != nil || len(records) != 1 {
		return "", fmt.Errorf("invalid backend inspection")
	}
	c := records[0]
	l := c.Config.Labels
	if c.ID != ids[0] || strings.TrimPrefix(c.Image, "sha256:") != strings.TrimPrefix(g.opts.ImageID, "sha256:") ||
		!c.State.Running || strings.TrimPrefix(c.Name, "/") != identity.Container("gateway-llama-cpp") ||
		l[podman.ManagedContainerLabel] != "true" || l[podman.ManagedApplicationLabel] != "llama-cpp" ||
		l[podman.ManagedRoleLabel] != gateway.GatewayBackendRole || l[gateway.GatewayInstanceLabel] != g.Instance ||
		!fullID(l[podman.ManagedLaunchLabel], 32) {
		return "", fmt.Errorf("backend image or ownership differs from prepared observation")
	}
	if g.backend != "" && g.backend != c.ID {
		return "", fmt.Errorf("gateway backend identity changed")
	}
	g.backend = c.ID
	return c.ID, nil
}

func (g *Gateway) shutdown(c child) error {
	select {
	case <-c.Done():
	default:
		if err := c.Interrupt(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("interrupt owned gateway: %w", err)
		}
	}
	err := c.Result()
	if err != nil {
		return fmt.Errorf("owned gateway shutdown failed: %w", err)
	}
	ids, err := g.ownedIDs(context.Background())
	if err != nil {
		return fmt.Errorf("verify gateway shutdown: %w", err)
	}
	if len(ids) != 0 {
		return fmt.Errorf("owned gateway backend remains after shutdown")
	}
	if g.backend != "" {
		raw, err := g.ops.podman(context.Background(), []string{"container", "exists", g.backend})
		// Metadata adapter encodes existence as a JSON boolean; retain failure
		// rather than guessing that a command error means absence.
		if err != nil {
			return fmt.Errorf("verify captured backend removal: %w", err)
		}
		if strings.TrimSpace(string(raw)) != "false" {
			return fmt.Errorf("captured backend still exists or removal is unverified")
		}
	}
	if err := g.ops.portFree(g.opts.Port); err != nil {
		return fmt.Errorf("verify gateway listener closed: %w", err)
	}
	return nil
}

// Warm sends the tracked initializer once and uses the ordinary acceptance
// transport to validate and retain its correlated report and effective policy.
func (g *Gateway) Warm(ctx context.Context) error {
	if g.warmAttempted {
		return fmt.Errorf("gateway warm-up was already attempted; no automatic retry")
	}
	g.warmAttempted = true
	if _, err := g.status(ctx); err != nil {
		return err
	}
	load := g.ops.catalog
	if load == nil {
		load = catalog.Load
	}
	managed, err := load(filepath.Join(g.opts.Root, "catalog", "catalog.json"))
	if err != nil {
		return err
	}
	dir := filepath.Join(g.opts.Dir, "warm")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	client, err := transport.New(ctx, transport.Options{GatewayURL: g.URL, Key: g.key, OutputDir: dir, Model: g.opts.Model, Catalog: &managed})
	if err != nil {
		return err
	}
	defer client.Close()
	if info := client.Info(); info.InstanceID != g.Instance || info.InventoryFingerprint != g.Inventory {
		return fmt.Errorf("warm-up gateway identity changed")
	}
	answer, err := client.Call(ctx, "prefill-marker", map[string]any{
		"model":      g.opts.Model,
		"messages":   []map[string]string{{"role": "user", "content": "Return exactly SLOT_INIT_0_271828, no explanation."}},
		"max_tokens": 128, "temperature": 0, "seed": 42, "reasoning_effort": "none",
		"cache_prompt": false, "id_slot": 0, "stream": false,
	})
	if err != nil {
		return err
	}
	if answer.Finish != "stop" || len(answer.Tools) != 0 || strings.TrimSpace(answer.Text) != "SLOT_INIT_0_271828" {
		return fmt.Errorf("gateway warm-up marker failed")
	}
	return nil
}
