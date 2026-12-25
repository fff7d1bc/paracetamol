package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxRouterLogBytes  = 8 << 20
	maxRouterLineBytes = 64 << 10
	maxRouterArgs      = 256
)

var routerLoadLine = regexp.MustCompile(`^[0-9]+\.[0-9]{2}\.[0-9]{3}\.[0-9]{3} I srv +load: (.*)$`)
var routerOption = regexp.MustCompile(`^--?[a-zA-Z][a-zA-Z0-9-]*$`)

// compareRouterLogs compares only the recorded worker argv, not startup success
// or inference suitability. The caller owns path validation and evidence hashes.
func compareRouterLogs(baseline, candidate string) error {
	a, err := routerArgs(baseline)
	if err != nil {
		return fmt.Errorf("baseline CPU router log: %w", err)
	}
	b, err := routerArgs(candidate)
	if err != nil {
		return fmt.Errorf("candidate CPU router log: %w", err)
	}
	for i := 0; i < max(len(a), len(b)); i++ {
		if i >= len(a) || i >= len(b) || a[i] != b[i] {
			return fmt.Errorf("worker argv differs at index %d (baseline %s, candidate %s)", i, routerArgOption(a, i), routerArgOption(b, i))
		}
	}
	return nil
}

func routerArgs(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open evidence")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRouterLogBytes {
		return nil, fmt.Errorf("require regular router log of at most %d bytes", maxRouterLogBytes)
	}
	limited := &io.LimitedReader{R: file, N: maxRouterLogBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), maxRouterLineBytes)
	var args []string
	started, complete := false, false
	for scanner.Scan() {
		line := scanner.Text()
		match := routerLoadLine.FindStringSubmatch(line)
		if strings.Contains(line, "spawning server instance with args") {
			if len(match) != 2 || match[1] != "spawning server instance with args:" || started {
				return nil, fmt.Errorf("malformed or multiple worker argv blocks")
			}
			started = true
			continue
		}
		if len(match) == 2 && strings.HasPrefix(match[1], "  ") {
			if !started || complete {
				return nil, fmt.Errorf("worker argv outside its block")
			}
			arg := strings.TrimPrefix(match[1], "  ")
			if arg == "" || strings.TrimSpace(arg) != arg || strings.ContainsFunc(arg, unicode.IsControl) || len(args) >= maxRouterArgs {
				return nil, fmt.Errorf("empty, malformed or oversized worker argv at index %d", len(args))
			}
			args = append(args, arg)
			continue
		}
		if started && !complete {
			// The logger has no explicit argv terminator. Require the first
			// child log record so EOF or a damaged argv line cannot pass.
			if err := validateRouterArgs(args); err != nil {
				return nil, err
			}
			port := slices.Index(args, "--port") + 1
			child, ok := strings.CutPrefix(line, "["+args[port]+"] ")
			if !ok || strings.TrimSpace(child) == "" {
				return nil, fmt.Errorf("worker argv lacks an unambiguous child-log terminator")
			}
			args[port] = "<ephemeral-port>"
			complete = true
		}
	}
	if scanner.Err() != nil || limited.N == 0 {
		return nil, fmt.Errorf("unreadable or oversized router log")
	}
	if !started || !complete {
		return nil, fmt.Errorf("missing or truncated worker argv block")
	}
	return args, nil
}

// Validate the explicitly logged CPU/offline policy before normalizing anything.
// This intentionally does not interpret upstream options or reorder arguments.
func validateRouterArgs(args []string) error {
	if len(args) == 0 || !filepath.IsAbs(args[0]) || filepath.Base(args[0]) != "llama-server" {
		return fmt.Errorf("missing or malformed worker executable")
	}
	required := map[string]string{"--port": "", "--device": "none", "--n-gpu-layers": "0", "--offline": ""}
	seen := map[string]bool{}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		name, _, _ := strings.Cut(arg, "=")
		// Upstream accepts underscores as hyphens on long options. Neither
		// aliases nor alternate spellings may override an earlier CPU setting.
		name = strings.ReplaceAll(name, "_", "-")
		_, policy := required[name]
		if name == "-ngl" || name == "--gpu-layers" || name == "-dev" || (policy && name != arg) {
			return fmt.Errorf("ambiguous CPU/offline/port option at index %d", i)
		}
		want, ok := required[arg]
		if !ok {
			continue
		}
		if seen[arg] {
			return fmt.Errorf("duplicate %s at index %d", arg, i)
		}
		seen[arg] = true
		if arg == "--offline" {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				return fmt.Errorf("unexpected --offline value at index %d", i+1)
			}
			continue
		}
		if i+1 == len(args) {
			return fmt.Errorf("missing %s value at index %d", arg, i)
		}
		value := args[i+1]
		if arg == "--port" {
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != value {
				return fmt.Errorf("malformed --port value at index %d", i+1)
			}
		} else if value != want {
			return fmt.Errorf("require CPU setting %s %s at index %d", arg, want, i)
		}
		i++
	}
	for _, arg := range []string{"--offline", "--device", "--n-gpu-layers", "--port"} {
		if !seen[arg] {
			return fmt.Errorf("missing required %s", arg)
		}
	}
	return nil
}

// Diagnostics name only option tokens; model paths, aliases and values remain
// in the private evidence rather than being copied into campaign errors.
func routerArgOption(args []string, index int) string {
	if index >= len(args) {
		return "end of argv"
	}
	for i := index; i > 0; i-- {
		if routerOption.MatchString(args[i]) {
			return args[i]
		}
	}
	return "executable"
}
