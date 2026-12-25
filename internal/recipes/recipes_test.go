package recipes

import (
	"reflect"
	"testing"
)

func TestFlashNextRecipeUsesAcceptedQ4KXLVariant(t *testing.T) {
	recipe, err := Find("llama-cpp", "qwen3.8-flash-next")
	if err != nil {
		t.Fatal(err)
	}
	wantBundles := []string{"llama-unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2"}
	if !reflect.DeepEqual(recipe.Bundles, wantBundles) {
		t.Fatalf("bundles = %v, want %v", recipe.Bundles, wantBundles)
	}
	wantNext := "./paracetamol run llama-cpp server --preset unsloth-qwen3.8-flash-next-125b-a6b-ud-q4-k-xl-dflash2"
	if got := recipe.NextCommand(); got != wantNext {
		t.Fatalf("next command = %q, want %q", got, wantNext)
	}
}

func TestQwen38RecipeKeepsDenseSelection(t *testing.T) {
	qwen, err := Find("llama-cpp", "qwen3.8")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(qwen.Bundles, []string{"llama-unsloth-qwen3.8-27b-ud-q8-k-xl"}) {
		t.Fatalf("Qwen dense bundles = %v", qwen.Bundles)
	}
	if got := qwen.NextCommand(); got != "./paracetamol run llama-cpp server --preset unsloth-qwen3.8-27b-ud-q8-k-xl" {
		t.Fatalf("dense recipe must launch without MTP: %s", got)
	}
}

func TestQwen36RecipeIsRetired(t *testing.T) {
	if _, err := Find("llama-cpp", "qwen3.6"); err == nil {
		t.Fatal("retired recipe remains selectable")
	}
}

func TestRetiredTextRecipesAreUnavailable(t *testing.T) {
	for _, id := range []string{"kat-coder", "shisa-v2.1", "translation-gemma", "translation-hy", "muse-glimmer"} {
		t.Run(id, func(t *testing.T) {
			if _, err := Find("llama-cpp", id); err == nil {
				t.Fatal("retired recipe remains selectable")
			}
		})
	}
}

func TestDwarfStarRecipesAreRetired(t *testing.T) {
	if IsApplication("dwarfstar") {
		t.Fatal("retired application remains selectable")
	}
	if _, err := ForApplication("dwarfstar"); err == nil {
		t.Fatal("retired application still has recipes")
	}
	for _, id := range []string{"flash-0731-q2-imatrix", "flash-0731-q2-imatrix-dspark"} {
		if _, err := Find("dwarfstar", id); err == nil {
			t.Fatalf("retired recipe remains selectable: %s", id)
		}
	}
	if got := Applications(); !reflect.DeepEqual(got, []string{"llama-cpp"}) {
		t.Fatalf("unexpected content applications: %v", got)
	}
	if IsApplication("comfyui") {
		t.Fatal("retired ComfyUI content recipes remain selectable")
	}
}

func TestPlainModelRecipesInstallWithoutSpeculation(t *testing.T) {
	if _, err := Find("llama-cpp", "qwen4"); err == nil {
		t.Fatal("catch-all qwen4 recipe remains selectable")
	}
	for _, test := range []struct {
		id, bundle, preset string
	}{
		{"qwen4-35b-a3b-q8", "llama-unsloth-qwen4-35b-a3b-ud-q8-k-xl", "unsloth-qwen4-35b-a3b-ud-q8-k-xl"},
		{"nemochonk-nano", "llama-unsloth-nemochonk-nano-95b-a7b-preview-ud-q8-k-xl", "unsloth-nemochonk-nano-95b-a7b-preview-ud-q8-k-xl"},
	} {
		recipe, err := Find("llama-cpp", test.id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(recipe.Bundles, []string{test.bundle}) {
			t.Fatalf("%s bundles = %v, want %s", test.id, recipe.Bundles, test.bundle)
		}
		wantNext := "./paracetamol run llama-cpp server --preset " + test.preset
		if got := recipe.NextCommand(); got != wantNext {
			t.Fatalf("%s next command = %q, want %q", test.id, got, wantNext)
		}
	}
}
