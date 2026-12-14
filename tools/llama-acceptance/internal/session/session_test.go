package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paracetamol/internal/gateway"
	"paracetamol/internal/identity"
	"paracetamol/internal/podman"
)

const instance = "1234567890abcdef1234567890abcdef"

var inventory = strings.Repeat("a", 64)
var image = strings.Repeat("b", 64)
var containerID = strings.Repeat("c", 64)

type fakeChild struct {
	done        chan struct{}
	once        sync.Once
	interrupts  int
	err         error
	onInterrupt func()
}

func (f *fakeChild) Done() <-chan struct{} { return f.done }
func (f *fakeChild) Interrupt() error {
	f.interrupts++
	if f.onInterrupt != nil {
		f.onInterrupt()
	}
	f.once.Do(func() { close(f.done) })
	return nil
}
func (f *fakeChild) Result() error { <-f.done; return f.err }

func options(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "build", "observation")
	for _, p := range []string{dir, filepath.Join(root, "data")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	controller := filepath.Join(root, "controller")
	if err := os.WriteFile(controller, []byte("\x7fELFprepared-test-fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	return Options{Root: root, Dir: dir, Controller: controller, DataDir: filepath.Join(root, "data"), RenderNode: "/dev/dri/renderD128", Model: "test-model", ImageID: image, Port: 17455}
}

func status(state gateway.AllocationState) gateway.Status {
	return gateway.Status{Schema: gateway.StatusSchema, Gateway: "ready", InstanceID: instance, InventoryFingerprint: inventory, AuthenticationEnabled: true, Models: []gateway.StatusModel{{ID: "test-model", Application: "llama-cpp"}}, Scheduler: gateway.SchedulerStatus{State: state, Allocation: gateway.AllocationLlamaCPP}}
}

func operationsFor(t *testing.T, opts Options) (operations, *fakeChild, *[]string) {
	t.Helper()
	events := []string{}
	f := &fakeChild{done: make(chan struct{})}
	f.onInterrupt = func() { events = append(events, "interrupt") }
	ops := operations{
		portFree:    func(int) error { return nil },
		environment: []string{"HOME=/ordinary/home", "PATH=/usr/bin:/bin", "PARACETAMOL_EXPERIMENTAL=1", "CONTAINER_HOST=ssh://foreign.invalid", "GGML_CUDA_DISABLE_GRAPHS=1", "LD_PRELOAD=unexpected.so"}, pause: time.Millisecond,
		kernel: func(ctx context.Context, dir string) (context.Context, func() error, error) {
			events = append(events, "kernel-start")
			return ctx, func() error { events = append(events, "kernel-stop"); return nil }, nil
		},
		memory: func(ctx context.Context, n int64) (context.Context, context.CancelFunc) {
			if n != 8<<30 {
				t.Errorf("memory floor=%d", n)
			}
			events = append(events, "memory-start")
			return ctx, func() { events = append(events, "memory-stop") }
		},
		start: func(got Options, args, environment []string, out, errOut io.Writer) (child, error) {
			events = append(events, "start")
			if got.Controller != opts.Controller {
				t.Error("different controller")
			}
			if slices.Contains(args, "--detach") || slices.Contains(args, "stop") {
				t.Errorf("unexpected lifecycle args %v", args)
			}
			for _, v := range environment {
				if strings.HasPrefix(v, "CONTAINER_HOST=") || strings.HasPrefix(v, "GGML_") || strings.HasPrefix(v, "LD_PRELOAD=") || strings.HasPrefix(v, "PARACETAMOL_EXPERIMENTAL=") {
					t.Errorf("inherited unsafe environment %s", v)
				}
			}
			return f, nil
		},
		status: func(ctx context.Context, url, key string, n int) (gateway.Status, error) {
			data, err := os.ReadFile(filepath.Join(opts.Dir, "gateway.key"))
			if err != nil {
				t.Error(err)
			}
			if strings.TrimSpace(string(data)) != key || len(key) != 64 {
				t.Error("status credential does not bind freshly launched child")
			}
			events = append(events, "status")
			return status(gateway.StateUnloaded), nil
		},
		podman: func(ctx context.Context, args []string) ([]byte, error) {
			events = append(events, "verify-removal")
			if args[0] != "ps" {
				t.Errorf("unexpected Podman operation %v", args)
			}
			return nil, nil
		},
	}
	return ops, f, &events
}

func TestOwnedSessionPreservesFailureAndCleansBeforeGuards(t *testing.T) {
	opts := options(t)
	ops, c, events := operationsFor(t, opts)
	first := errors.New("first attempt failed")
	receipt, err := withGateway(context.Background(), opts, func(ctx context.Context, g *Gateway) error {
		if g.Instance != instance || g.Inventory != inventory || !strings.HasSuffix(g.URL, "/v1") {
			t.Fatal("identity not bound before callback")
		}
		*events = append(*events, "callback")
		return first
	}, ops)
	if !errors.Is(err, first) || !receipt.Clean || receipt.Instance != instance || c.interrupts != 1 {
		t.Fatalf("receipt=%+v err=%v interrupts=%d", receipt, err, c.interrupts)
	}
	want := []string{"kernel-start", "memory-start", "start", "status", "callback", "interrupt", "verify-removal", "memory-stop", "kernel-stop"}
	if !slices.Equal(*events, want) {
		t.Fatalf("events=%v want=%v", *events, want)
	}
	if _, err := os.Lstat(filepath.Join(opts.Dir, "gateway.key")); !os.IsNotExist(err) {
		t.Fatal("ephemeral key survived", err)
	}
}

func TestForeignGatewayNeverReceivesWarmup(t *testing.T) {
	t.Run("port-became-busy", func(t *testing.T) {
		opts := options(t)
		ops, child, events := operationsFor(t, opts)
		ops.portFree = func(int) error { return errors.New("busy") }
		_, err := withGateway(context.Background(), opts, func(context.Context, *Gateway) error {
			t.Fatal("sent a request to an occupied listener")
			return nil
		}, ops)
		if err == nil || child.interrupts != 0 || slices.Contains(*events, "start") || slices.Contains(*events, "status") {
			t.Fatalf("events=%v err=%v", *events, err)
		}
	})
	for _, kind := range []string{"unauthenticated", "wrong-model", "already-loaded", "authentication-error"} {
		t.Run(kind, func(t *testing.T) {
			opts := options(t)
			ops, c, _ := operationsFor(t, opts)
			ops.status = func(context.Context, string, string, int) (gateway.Status, error) {
				s := status(gateway.StateUnloaded)
				switch kind {
				case "unauthenticated":
					s.AuthenticationEnabled = false
				case "wrong-model":
					s.Models = nil
				case "already-loaded":
					s.Scheduler.State = gateway.StateReady
				case "authentication-error":
					return s, errors.New("HTTP 401")
				}
				return s, nil
			}
			called := false
			receipt, err := withGateway(context.Background(), opts, func(context.Context, *Gateway) error { called = true; return nil }, ops)
			if err == nil || called || c.interrupts != 1 {
				t.Fatalf("receipt=%+v err=%v called=%t", receipt, err, called)
			}
			if _, err := os.Stat(filepath.Join(opts.Dir, "gateway.key")); !os.IsNotExist(err) {
				t.Fatal("key survived rejected startup")
			}
		})
	}
}

func TestConnectionRefusalWaitsForOurChild(t *testing.T) {
	opts := options(t)
	ops, c, _ := operationsFor(t, opts)
	old := ops.status
	calls := 0
	ops.status = func(ctx context.Context, url, key string, n int) (gateway.Status, error) {
		calls++
		if calls == 1 {
			return gateway.Status{}, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("not listening yet")}
		}
		return old(ctx, url, key, n)
	}
	receipt, err := withGateway(context.Background(), opts, func(context.Context, *Gateway) error { return nil }, ops)
	if err != nil || !receipt.Clean || calls != 2 || c.interrupts != 1 {
		t.Fatalf("receipt=%+v err=%v calls=%d", receipt, err, calls)
	}
}

func TestInterruptionStillPerformsGuardedShutdown(t *testing.T) {
	opts := options(t)
	ops, c, events := operationsFor(t, opts)
	ctx, cancel := context.WithCancel(context.Background())
	receipt, err := withGateway(ctx, opts, func(work context.Context, g *Gateway) error { cancel(); <-work.Done(); return context.Cause(work) }, ops)
	if !errors.Is(err, context.Canceled) || !receipt.Clean || c.interrupts != 1 {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	if slices.Index(*events, "interrupt") > slices.Index(*events, "kernel-stop") {
		t.Fatal("guard stopped before gateway")
	}
}

func TestGuardFailureCannotLaunchAndRemovesKey(t *testing.T) {
	opts := options(t)
	ops, c, _ := operationsFor(t, opts)
	ops.kernel = func(context.Context, string) (context.Context, func() error, error) {
		return nil, nil, errors.New("journal unavailable")
	}
	_, err := withGateway(context.Background(), opts, func(context.Context, *Gateway) error { t.Fatal("called"); return nil }, ops)
	if err == nil || c.interrupts != 0 {
		t.Fatal("guard failure launched gateway")
	}
	if _, err := os.Stat(filepath.Join(opts.Dir, "gateway.key")); !os.IsNotExist(err) {
		t.Fatal("key survived guard failure")
	}
}

func TestUnexpectedChildExitCancelsObservation(t *testing.T) {
	opts := options(t)
	ops, c, _ := operationsFor(t, opts)
	receipt, err := withGateway(context.Background(), opts, func(ctx context.Context, g *Gateway) error {
		c.once.Do(func() { close(c.done) })
		<-ctx.Done()
		return nil
	}, ops)
	if err == nil || !strings.Contains(err.Error(), "exited during observation") || c.interrupts != 0 || !receipt.Clean {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
}

func TestCleanupFailureRemainsBlocked(t *testing.T) {
	for _, reason := range []string{"remaining", "metadata-failed", "bad-exit", "listener"} {
		t.Run(reason, func(t *testing.T) {
			opts := options(t)
			ops, c, _ := operationsFor(t, opts)
			if reason == "bad-exit" {
				c.err = errors.New("shutdown failed")
			}
			if reason == "listener" {
				ops.portFree = func(int) error {
					if c.interrupts == 0 {
						return nil
					}
					return errors.New("still listening")
				}
			}
			ops.podman = func(context.Context, []string) ([]byte, error) {
				if reason == "listener" {
					return nil, nil
				}
				if reason == "metadata-failed" {
					return nil, errors.New("inspection unavailable")
				}
				return []byte(containerID), nil
			}
			r, err := withGateway(context.Background(), opts, func(context.Context, *Gateway) error { return nil }, ops)
			if err == nil || r.Clean || r.CleanupError == "" {
				t.Fatalf("receipt=%+v err=%v", r, err)
			}
		})
	}
}

func backendRecord() inspected {
	c := inspected{ID: containerID, Image: "sha256:" + image, Name: "/" + identity.Container("gateway-llama-cpp")}
	c.State.Running = true
	c.Config.Labels = map[string]string{podman.ManagedContainerLabel: "true", podman.ManagedApplicationLabel: "llama-cpp", podman.ManagedRoleLabel: gateway.GatewayBackendRole, gateway.GatewayInstanceLabel: instance, podman.ManagedLaunchLabel: strings.Repeat("d", 32)}
	return c
}

func TestBackendRejectsReplacedOrForeignContainers(t *testing.T) {
	for _, kind := range []string{"valid", "wrong-image", "wrong-instance", "wrong-launch", "wrong-role", "wrong-id", "stopped", "replacement", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			opts := options(t)
			record := backendRecord()
			g := &Gateway{opts: opts, Instance: instance, Inventory: inventory, ops: operations{status: func(context.Context, string, string, int) (gateway.Status, error) {
				return status(gateway.StateReady), nil
			}}}
			switch kind {
			case "wrong-image":
				record.Image = strings.Repeat("e", 64)
			case "wrong-instance":
				record.Config.Labels[gateway.GatewayInstanceLabel] = strings.Repeat("e", 32)
			case "wrong-launch":
				record.Config.Labels[podman.ManagedLaunchLabel] = ""
			case "wrong-role":
				record.Config.Labels[podman.ManagedRoleLabel] = "application"
			case "wrong-id":
				record.ID = strings.Repeat("e", 64)
			case "stopped":
				record.State.Running = false
			case "replacement":
				g.backend = strings.Repeat("e", 64)
			}
			g.ops.podman = func(ctx context.Context, args []string) ([]byte, error) {
				if args[0] == "ps" {
					if kind == "ambiguous" {
						return []byte(containerID + "\n" + strings.Repeat("e", 64)), nil
					}
					return []byte(containerID), nil
				}
				if !slices.Equal(args, []string{"container", "inspect", containerID}) {
					t.Fatalf("unsafe Podman command %v", args)
				}
				return json.Marshal([]inspected{record})
			}
			id, err := g.Backend(context.Background())
			if kind == "valid" {
				if err != nil || id != containerID {
					t.Fatalf("id=%s err=%v", id, err)
				}
			} else if err == nil {
				t.Fatal("accepted foreign or ambiguous backend")
			}
		})
	}
}

func TestEnvironmentPreservesOrdinaryHomeButNotOverrides(t *testing.T) {
	env, err := Environment([]string{"HOME=/ordinary/home", "PATH=/bin", "XDG_RUNTIME_DIR=/run/user/1000", "HTTP_PROXY=http://foreign.invalid", "PARACETAMOL_GATEWAY_PORT=9000", "CONTAINER_HOST=ssh://foreign.invalid", "LLAMA_ARG_THREADS=999", "GGML_CUDA_DISABLE_GRAPHS=1", "TOKEN=secret"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "HOME=/ordinary/home") || !slices.Contains(env, identity.EnvironmentPrefix()+"_EXPERIMENTAL=1") {
		t.Fatal(env)
	}
	for _, s := range env {
		if strings.Contains(s, "foreign") || strings.Contains(s, "secret") || strings.Contains(s, "999") || strings.Contains(s, "9000") {
			t.Fatal("override leaked", s)
		}
	}
}

func TestPreparedInputsRefuseLauncherAndUnsafeEvidence(t *testing.T) {
	for _, kind := range []string{"shell", "symlink", "public-dir", "outside-build", "short-image"} {
		t.Run(kind, func(t *testing.T) {
			o := options(t)
			switch kind {
			case "shell":
				os.WriteFile(o.Controller, []byte("#!/bin/sh\n"), 0700)
			case "symlink":
				target := o.Controller + "-real"
				os.Rename(o.Controller, target)
				os.Symlink(target, o.Controller)
			case "public-dir":
				os.Chmod(o.Dir, 0755)
			case "outside-build":
				o.Dir = t.TempDir()
			case "short-image":
				o.ImageID = "abcdef"
			}
			if err := validateOptions(o); err == nil {
				t.Fatal("accepted unsafe prepared input")
			}
		})
	}
}
