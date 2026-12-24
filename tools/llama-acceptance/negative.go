package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"paracetamol/internal/atomicfile"
	"paracetamol/internal/identity"
	"paracetamol/internal/project"
)

//go:embed negative.Containerfile.fragment
var negativeFragment []byte

const controlCommit = "38eff1303a14f3a2e8fd0f8a3258622b5d633299"
const controlBaseTree = "5ed6f1af594838bc8ddfe8a065133d105fef5313"

// Both diagnostics start from the same host matcher before either mutation.
const qsaOwnerSHA256 = "c0440c4f9d6157b5c04044c3038d8a9126dac2e653c6335add32c60a71c20b07"

type controlPreparation struct {
	Schema           string            `json:"schema"`
	Control          string            `json:"control"`
	ProductionSHA256 string            `json:"production_containerfile_sha256"`
	FragmentSHA256   string            `json:"fragment_sha256"`
	GeneratedSHA256  string            `json:"generated_containerfile_sha256"`
	SourceCommit     string            `json:"source_commit"`
	BaseTree         string            `json:"base_tree"`
	OwningFile       string            `json:"owning_file"`
	OwningSHA256     string            `json:"owning_sha256"`
	Inputs           map[string]string `json:"input_sha256"`
}

func runPrepareControl(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("llama-acceptance prepare-control", flag.ContinueOnError)
	set.SetOutput(stderr)
	out := set.String("out", "", "fresh private control recipe directory below checkout build/")
	control := set.String("control", "", "required fixed diagnostic: qsa-host-span")
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if set.NArg() != 0 || *out == "" || *control != "qsa-host-span" {
		return fmt.Errorf("prepare-control requires --out and --control qsa-host-span, without positional arguments")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := project.Root()
	if err != nil {
		return err
	}
	if _, err := validateNewOutput(root, *out); err != nil {
		return err
	}
	production, err := nativeReadInput(root, "Containerfile")
	if err != nil {
		return err
	}
	inputs := map[string]string{}
	recipe, manifest, err := composeControlRecipe(production, negativeFragment, *control, inputs)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := createOutput(root, *out)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(dir, "Containerfile"), recipe, 0o600, atomicfile.Create); err != nil {
		return err
	}
	if err := savePrivateJSON(filepath.Join(dir, "prepare-control.json"), manifest); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Prepared %s and prepare-control.json\nNo download, image build or inference was run.\n", filepath.Join(dir, "Containerfile"))
	fmt.Fprintln(stdout, "Diagnostic only: never use normal image tags or treat this as upgrade acceptance. Build llama-acceptance-control-builder first; extract /opt/control/source-tree.txt using an exact temporary container ID. Then build llama-acceptance-control with mandatory --build-arg ACCEPTANCE_CONTROL_TREE=THE_EXTRACTED_TREE. Inspect and retain both image IDs and /opt/control/evidence.")
	return nil
}

func composeControlRecipe(production, fragment []byte, control string, inputs map[string]string) ([]byte, controlPreparation, error) {
	var manifest controlPreparation
	if string(fragment) != string(negativeFragment) {
		return nil, manifest, fmt.Errorf("unreviewed control fragment")
	}
	commit, tree, err := nativeSourceContract(production)
	if err != nil {
		return nil, manifest, err
	}
	if commit != controlCommit || tree != controlBaseTree {
		return nil, manifest, fmt.Errorf("fixed controls require deliberate review for changed production source")
	}
	instructions, err := nativeInstructions(production)
	if err != nil {
		return nil, manifest, err
	}
	patches := ""
	pattern := regexp.MustCompile(`io\.github\.fff7d1bc\.paracetamol\.llama-cpp\.patches="([a-z0-9,-]+)"`)
	for _, instruction := range instructions {
		if instruction[0] == "FROM" {
			parts := strings.Fields(instruction[1])
			name := strings.ToLower(parts[2])
			if name == "llama-acceptance-control-builder" || name == "llama-acceptance-control" {
				return nil, manifest, fmt.Errorf("control stage collision")
			}
		}
		if instruction[0] == "LABEL" {
			for _, match := range pattern.FindAllStringSubmatch(instruction[1], -1) {
				if patches != "" {
					return nil, manifest, fmt.Errorf("ambiguous production patch label")
				}
				patches = match[1]
			}
		}
	}
	if patches == "" || !regexp.MustCompile(`^[a-zA-Z0-9._-]+$`).MatchString(identity.LabelNamespace) {
		return nil, manifest, fmt.Errorf("missing production patch label or unsafe label namespace")
	}
	file, digest, target, library, numstat, hunks, mutation := "", "", "", "", "", "", ""
	var inputLines []string
	switch control {
	case "qsa-host-span":
		if len(inputs) != 0 {
			return nil, manifest, fmt.Errorf("unexpected QSA control inputs")
		}
		file = "src/models/qwen4exp.cpp"
		digest = qsaOwnerSHA256
		target = "llama"
		library = "libllama.so"
		numstat = "1\\t1\\t" + file
		hunks = "1"
		mutation = qsaControlMutation
	default:
		return nil, manifest, fmt.Errorf("unsupported fixed negative control")
	}
	resolved := strings.NewReplacer("@SOURCE_COMMIT@", commit, "@BASE_TREE@", tree, "@OWNING_FILE@", file, "@OWNING_HASH@", digest, "@LIBRARY@", library, "@INPUT_HASHES@", strings.Join(inputLines, " \\\n        "), "@MUTATION@", mutation, "@NUMSTAT@", numstat, "@HUNKS@", hunks, "@TARGET@", target, "@CONTROL@", control, "@PATCHES@", patches, "@LABEL_NAMESPACE@", identity.LabelNamespace).Replace(string(fragment))
	if regexp.MustCompile(`@[A-Z_]+@`).MatchString(resolved) {
		return nil, manifest, fmt.Errorf("unresolved negative-control placeholder")
	}
	recipe := append(append(append([]byte(nil), production...), '\n'), []byte(resolved)...)
	manifest = controlPreparation{Schema: "paracetamol.negative-control-preparation.v1", Control: control, ProductionSHA256: hashBytes(production), FragmentSHA256: hashBytes(fragment), GeneratedSHA256: hashBytes(recipe), SourceCommit: commit, BaseTree: tree, OwningFile: file, OwningSHA256: digest, Inputs: inputs}
	return recipe, manifest, nil
}

// This deliberately narrows the owning host matcher, retaining the correct HIP
// backend. It is not a historical r62 reconstruction or a production proposal.
const qsaControlMutation = `printf '%s\n' \
        'diff --git a/src/models/qwen4exp.cpp b/src/models/qwen4exp.cpp' \
        '--- a/src/models/qwen4exp.cpp' \
        '+++ b/src/models/qwen4exp.cpp' \
        '@@ -1418,7 +1418,7 @@ ggml_tensor * llama_model_qwen4exp::graph::build_layer_attn(' \
        '         cparams.flash_attn && n_embd_head == 256 && n_head_kv > 0 && n_head == 12*n_head_kv &&' \
        '         cache_k->type == GGML_TYPE_F16 && cache_v->type == GGML_TYPE_F16 &&' \
        '         cache_k->ne[3] == 1 && cache_v->ne[3] == 1 && cache_v->nb[1] < cache_v->nb[2] &&' \
        '-        cache_k->ne[2] > 0 && cache_k->ne[2] <= 262144 &&' \
        '+        cache_k->ne[2] > 0 && cache_k->ne[2] <= 262140 &&' \
        '         (n_tokens <= 512 || cache_k->ne[2] % 4 == 0) &&' \
        '         inp_kpool->n_sel > 0 && inp_kpool->n_sel <= 2560 &&' \
        '         causal && !inp->self_attn_mask.rows && causal->ne[0] == cache_k->ne[2] &&' \
        > /opt/control/evidence/requested-mutation.patch; \
    git apply --check /opt/control/evidence/requested-mutation.patch; \
    git apply /opt/control/evidence/requested-mutation.patch;`
