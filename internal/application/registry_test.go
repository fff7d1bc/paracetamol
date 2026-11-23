package application

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestContainerfilePrerequisiteImagesMatchRegistry(t *testing.T) {
	containerfile, err := os.ReadFile("../../Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	for argument, identifier := range map[string]BuildID{
		"ROCM_RUNTIME_IMAGE": BuildRuntime,
		"ROCM_BASE_IMAGE":    BuildPyTorchBase,
	} {
		unit, ok := BuildUnitByID(string(identifier))
		if !ok || !strings.Contains(string(containerfile), "\nARG "+argument+"="+unit.Image+"\n") {
			t.Errorf("Containerfile %s does not match registered prerequisite %q", argument, unit.Image)
		}
	}
}

func TestLlamaGuideActionsUseRecommendedSelection(t *testing.T) {
	spec, ok := ByID(string(LlamaCPP))
	if !ok || len(spec.AfterBuild) != 1 || len(spec.AfterContent) != 1 ||
		!slices.Equal(spec.AfterBuild[0].Arguments, []string{"content", "install", "llama-cpp", "qwen3.8-flash-next"}) ||
		!slices.Equal(spec.AfterContent[0].Arguments, []string{"run", "llama-cpp", "server", "--preset", "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2"}) {
		t.Fatalf("incoherent recommended install/start actions: %#v", spec)
	}
	for _, detail := range []string{"high-memory", "ROCm", "Strix Halo only", "fast SSD", "100 GiB", "Other hosts", "content install llama-cpp"} {
		if !strings.Contains(spec.AfterBuild[0].Description, detail) {
			t.Errorf("recommended installation omits its operating envelope or alternative %q", detail)
		}
	}
}

func TestManagedApplicationSet(t *testing.T) {
	want := []string{"comfyui", "llama-cpp", "gufo"}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("applications=%v", got)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("application[%d]=%s, want %s", i, got[i].ID, id)
		}
	}
	for _, retired := range []string{"dwarfstar"} {
		if _, ok := ByID(retired); ok {
			t.Fatalf("retired application %s is still registered", retired)
		}
		if _, ok := BuildUnitByID(retired); ok {
			t.Fatalf("retired application %s is still buildable", retired)
		}
		if _, err := BuildClosure([]BuildID{BuildID(retired)}); err == nil {
			t.Fatalf("retired application %s has a build closure", retired)
		}
	}
}

func TestGufoGuideActionsUseRecommendedSelection(t *testing.T) {
	spec, ok := ByID(string(Gufo))
	if !ok || len(spec.AfterBuild) != 1 || len(spec.AfterContent) != 1 ||
		!slices.Equal(spec.AfterBuild[0].Arguments, []string{"content", "install", "gufo", "qwen3.8-flash-next"}) ||
		!slices.Equal(spec.AfterContent[0].Arguments, []string{"run", "gufo", "server", "--preset", "unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl"}) {
		t.Fatalf("incoherent Gufo install/start actions: %#v", spec)
	}
	for _, detail := range []string{"Strix Halo", "shared-Q8_0 MTP"} {
		if !strings.Contains(spec.AfterBuild[0].Description, detail) {
			t.Errorf("Gufo installation omits %q", detail)
		}
	}
}

func TestGufoBuildUnitFollowsTheNativeRuntime(t *testing.T) {
	unit, ok := BuildUnitByID(string(BuildGufo))
	if !ok {
		t.Fatal("Gufo build unit is not registered")
	}
	if unit.Target != "gufo" || unit.Application != string(Gufo) || !slices.Equal(unit.Prerequisites, []BuildID{BuildRuntime}) {
		t.Fatalf("incoherent Gufo build unit: %#v", unit)
	}
	closure, err := BuildClosure([]BuildID{BuildGufo})
	if err != nil {
		t.Fatal(err)
	}
	if len(closure) != 2 || closure[0].ID != BuildRuntime || closure[1].ID != BuildGufo {
		t.Fatalf("unexpected Gufo closure: %#v", closure)
	}
}

func TestRegistryAndBuildClosure(t *testing.T) {
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
	closure, err := BuildClosure([]BuildID{BuildComfyUI, BuildLlamaCPP, BuildContentTools})
	if err != nil {
		t.Fatal(err)
	}
	want := []BuildID{BuildRuntime, BuildPyTorchBase, BuildComfyUI, BuildLlamaCPP, BuildContentTools}
	if len(closure) != len(want) {
		t.Fatalf("closure length = %d, want %d", len(closure), len(want))
	}
	for index, identifier := range want {
		if closure[index].ID != identifier {
			t.Fatalf("closure[%d] = %s, want %s", index, closure[index].ID, identifier)
		}
	}
}

func TestRegistryReturnsDefensiveCopies(t *testing.T) {
	applications := All()
	applications[0].Modes[0] = "mutated"
	applications[0].AfterBuild[0].Arguments[0] = "mutated"
	units := BuildUnits()
	units[1].Prerequisites[0] = BuildContentTools

	spec, _ := ByID(string(ComfyUI))
	unit, _ := BuildUnitByID(string(BuildPyTorchBase))
	if spec.Modes[0] == "mutated" || spec.AfterBuild[0].Arguments[0] == "mutated" || unit.Prerequisites[0] != BuildRuntime {
		t.Fatal("caller mutation escaped the registry boundary")
	}
}
