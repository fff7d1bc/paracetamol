package guard

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

func Memory(parent context.Context, minimum int64) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	check := func() bool {
		available, err := AvailableMemory()
		switch {
		case err != nil:
			cancel(fmt.Errorf("memory guard cannot observe available RAM: %w", err))
		case available < minimum:
			cancel(fmt.Errorf("memory guard stopped acceptance below %d available bytes", minimum))
		default:
			return true
		}
		return false
	}
	if !check() {
		return ctx, func() { cancel(context.Canceled) }
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !check() {
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled); <-done }
}

func AvailableMemory() (int64, error) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		var kib int64
		if _, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kib); err == nil && kib > 0 {
			return kib * 1024, nil
		}
	}
	return 0, fmt.Errorf("host available-memory observation unavailable")
}
