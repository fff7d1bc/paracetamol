package report

import (
	"encoding/json"
	"testing"

	"paracetamol/tools/llama-acceptance/internal/contract"
)

func matchFixture() Summary {
	return Summary{
		Schema: contract.Version, Route: "off", Model: "model", ToolSHA256: "tool",
		Fixtures: map[string]string{"a": "fixture"}, Inventory: "inventory",
		Backend: Backend{
			Arguments: []string{"llama-server", "--port", "1234", "--ctx-size", "262144"},
			Policy:    map[string]string{"ctx": "262144"}, Sampling: map[string]any{"temp": 1.0},
			Environment: map[string]string{"mode": "1"}, Artifacts: map[string]string{"model": "bytes"},
			Template: "template", BootSession: "boot", Kernel: "kernel", Firmware: "firmware", CPUProfile: "cpu",
			Profile: "strix-halo", RenderNodes: []string{"/dev/dri/renderD128"}, MemoryGuard: 8 << 30,
		},
	}
}

func clone(s Summary) Summary {
	b, _ := json.Marshal(s)
	var c Summary
	_ = json.Unmarshal(b, &c)
	return c
}

func TestMatchIdentityIncludesCommonFields(t *testing.T) {
	base := matchFixture()
	want, err := base.MatchSHA256()
	if err != nil {
		t.Fatal(err)
	}
	changes := map[string]func(*Summary){
		"schema":      func(s *Summary) { s.Schema += "x" },
		"route":       func(s *Summary) { s.Route = "mtp" },
		"model":       func(s *Summary) { s.Model += "x" },
		"tool":        func(s *Summary) { s.ToolSHA256 += "x" },
		"fixtures":    func(s *Summary) { s.Fixtures["a"] += "x" },
		"inventory":   func(s *Summary) { s.Inventory += "x" },
		"arguments":   func(s *Summary) { s.Backend.Arguments[4] = "131072" },
		"policy":      func(s *Summary) { s.Backend.Policy["ctx"] = "131072" },
		"sampling":    func(s *Summary) { s.Backend.Sampling["temp"] = 0.7 },
		"environment": func(s *Summary) { s.Backend.Environment["mode"] = "0" },
		"artifacts":   func(s *Summary) { s.Backend.Artifacts["model"] += "x" },
		"template":    func(s *Summary) { s.Backend.Template += "x" },
		"boot":        func(s *Summary) { s.Backend.BootSession += "x" },
		"kernel":      func(s *Summary) { s.Backend.Kernel += "x" },
		"firmware":    func(s *Summary) { s.Backend.Firmware += "x" },
		"cpu":         func(s *Summary) { s.Backend.CPUProfile += "x" },
		"profile":     func(s *Summary) { s.Backend.Profile += "x" },
		"render":      func(s *Summary) { s.Backend.RenderNodes[0] += "x" },
		"guard":       func(s *Summary) { s.Backend.MemoryGuard-- },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := clone(base)
			change(&s)
			got, err := s.MatchSHA256()
			if err != nil || got == want {
				t.Fatalf("identity change lost: %s %v", got, err)
			}
		})
	}
	s := clone(base)
	s.Backend.Arguments[2] = "5678"
	s.Suite = "coding"
	s.GraderImage = "grader"
	s.PerfTolerance = 20
	s.PrefillTolerance = 10
	s.Instance = "epoch"
	s.Backend.ContainerID = "container"
	s.Backend.ImageID = "image"
	s.Backend.Source = "source"
	s.Backend.SourceTree = "tree"
	s.Backend.Patches = "patches"
	s.Backend.ROCm = "release"
	s.Backend.NativeURL = "http://127.0.0.1:5678"
	s.Backend.GatewayInstance = "epoch"
	if got, err := s.MatchSHA256(); err != nil || got != want {
		t.Fatalf("per-arm or per-suite fields entered common hash: %s %v", got, err)
	}
}

func TestPreflightReceiptAndInvalidIdentity(t *testing.T) {
	s := matchFixture()
	s.Instance = "epoch"
	s.Backend.ImageID = "image"
	s.Backend.Source = "source"
	p, err := PreflightFor(s)
	if err != nil || p.Schema != PreflightSchema || p.Instance != "epoch" || p.ImageID != "image" || p.Source != "source" || p.RenderNode != "/dev/dri/renderD128" || len(p.MatchSHA256) != 64 {
		t.Fatalf("%+v %v", p, err)
	}
	s.Backend.Arguments = []string{"llama-server", "--port", "1234", "--port=4321"}
	if _, err := s.MatchSHA256(); err == nil {
		t.Fatal("duplicate native listener accepted")
	}
	s = matchFixture()
	s.Backend.RenderNodes = nil
	if _, err := PreflightFor(s); err == nil {
		t.Fatal("missing render node accepted")
	}
}
