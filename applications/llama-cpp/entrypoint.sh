#!/usr/bin/env bash
set -Eeuo pipefail
source /usr/local/share/paracetamol/llama-model-load-policy.sh

die() {
    printf 'error: %s\n' "$*" >&2
    exit 1
}

profile="${PARACETAMOL_PROFILE:-auto}"
backend="${PARACETAMOL_LLAMA_BACKEND:-rocm}"
mode="${PARACETAMOL_LLAMA_MODE:-server}"
model="${PARACETAMOL_LLAMA_MODEL:-}"
draft_model="${PARACETAMOL_LLAMA_DRAFT_MODEL:-}"
mmproj="${PARACETAMOL_LLAMA_MMPROJ:-}"
speculative_type="${PARACETAMOL_LLAMA_SPECULATIVE_TYPE:-}"
speculative_ngram_first="${PARACETAMOL_LLAMA_SPECULATIVE_NGRAM_FIRST:-0}"
draft_tokens="${PARACETAMOL_LLAMA_DRAFT_TOKENS:-0}"
context_override="${PARACETAMOL_LLAMA_CONTEXT_OVERRIDE:-}"
jinja="${PARACETAMOL_LLAMA_JINJA:-0}"
reasoning_preserve="${PARACETAMOL_LLAMA_REASONING_PRESERVE:-0}"
chat_template="${PARACETAMOL_LLAMA_CHAT_TEMPLATE:-}"
flash_attn_rdna4="${PARACETAMOL_LLAMA_FLASH_ATTN_RDNA4:-}"
flash_attn_strix_halo="${PARACETAMOL_LLAMA_FLASH_ATTN_STRIX_HALO:-}"
flash_attn_strix_point="${PARACETAMOL_LLAMA_FLASH_ATTN_STRIX_POINT:-}"
kv_cache_rdna4="${PARACETAMOL_LLAMA_KV_CACHE_RDNA4:-}"
kv_cache_strix_halo="${PARACETAMOL_LLAMA_KV_CACHE_STRIX_HALO:-}"
kv_cache_strix_point="${PARACETAMOL_LLAMA_KV_CACHE_STRIX_POINT:-}"
model_load_strix_halo="${PARACETAMOL_LLAMA_MODEL_LOAD_STRIX_HALO:-}"
model_load_strix_point="${PARACETAMOL_LLAMA_MODEL_LOAD_STRIX_POINT:-}"
qsa_kernel_requested="${PARACETAMOL_QWEN4EXP_QSA_KERNEL:-auto}"
qsa_graph_requested="${PARACETAMOL_QWEN4EXP_QSA_GRAPH:-auto}"
allowed_profiles="${PARACETAMOL_LLAMA_ALLOWED_PROFILES:-}"
router="${PARACETAMOL_LLAMA_ROUTER:-0}"
models_max="${PARACETAMOL_LLAMA_MODELS_MAX:-2}"
slots="${PARACETAMOL_LLAMA_SLOTS:-4}"
listen="${PARACETAMOL_LISTEN:-0.0.0.0}"
host_listen="${PARACETAMOL_HOST_LISTEN:-unknown}"
port="${PARACETAMOL_PORT:-8080}"
gpu_count="${PARACETAMOL_GPU_COUNT:-0}"
runtime_report=/tmp/paracetamol-llama-runtime
template_dir=/usr/local/share/paracetamol/llama-chat-templates

verify_chat_templates() {
    [[ -d "$template_dir" ]] ||
        die "managed chat template directory is missing: $template_dir"
    [[ -f "$template_dir/SHA256SUMS" ]] ||
        die "managed chat template manifest is missing: $template_dir/SHA256SUMS"
    (cd "$template_dir" && sha256sum -c --strict SHA256SUMS) >/dev/null ||
        die "managed chat template integrity check failed"
}

case "$profile" in
    auto|rdna4|strix-halo|strix-point|cpu) ;;
    *) die "unknown profile '$profile'" ;;
esac
case "$backend" in
    rocm|vulkan) ;;
    *) die "unknown llama.cpp backend '$backend'" ;;
esac
case "$mode" in
    server|cli|bench) ;;
    *) die "unknown llama.cpp mode '$mode'" ;;
esac
[[ "$gpu_count" =~ ^[0-9]+$ ]] ||
    die "invalid visible GPU count '$gpu_count'"
[[ "$slots" =~ ^([1-9]|[1-5][0-9]|6[0-4])$ ]] ||
    die "llama.cpp slots must be between 1 and 64"
case "$jinja" in
    0|1) ;;
    *) die "invalid llama.cpp Jinja setting '$jinja'" ;;
esac
if [[ "$jinja" == 1 && -z "$chat_template" ]]; then
    die "a managed Jinja chat preset must name a reviewed chat template"
fi
if [[ "$jinja" == 1 && -n "$chat_template" ]]; then
    die "a managed chat template enables Jinja itself; do not set both"
fi
case "$reasoning_preserve" in
    0|1) ;;
    *) die "invalid llama.cpp reasoning-preserve setting '$reasoning_preserve'" ;;
esac
case "$qsa_kernel_requested" in
    auto|0|1) ;;
    *) die "invalid Qwen4exp QSA kernel setting '$qsa_kernel_requested'" ;;
esac
case "$qsa_graph_requested" in
    auto|0|1) ;;
    *) die "invalid Qwen4exp QSA graph setting '$qsa_graph_requested'" ;;
esac
# This mirrors the host catalog allowlist so neither boundary accepts paths.
case "$chat_template" in
    ""|qwen3-0.6b|qwen3.8|qwen4|gemma4) ;;
    *) die "unknown managed llama.cpp chat template '$chat_template'" ;;
esac
case "$speculative_type" in
    ""|draft-mtp|draft-dflash) ;;
    *) die "unknown llama.cpp speculative type '$speculative_type'" ;;
esac
[[ "$draft_tokens" =~ ^(0|[1-9]|1[0-5])$ ]] ||
    die "draft-token count must be between 0 and 15"
if [[ -z "$speculative_type" ]]; then
    [[ "$draft_tokens" == 0 ]] ||
        die "draft tokens require a speculative type"
    [[ -z "$draft_model" ]] ||
        die "a draft model requires a speculative type"
else
    [[ "$draft_tokens" != 0 ]] ||
        die "speculative decoding requires a positive draft-token count"
fi
case "$speculative_ngram_first" in
    0|1) ;;
    *) die "invalid ngram-first speculation setting '$speculative_ngram_first'" ;;
esac
spec_chain="$speculative_type"
if [[ "$speculative_ngram_first" == 1 ]]; then
    [[ "$speculative_type" == draft-dflash ]] ||
        die "ngram-first speculation requires DFlash"
    spec_chain="ngram-simple,$speculative_type"
fi
if [[ "$speculative_type" == draft-mtp ]]; then
    ((draft_tokens <= 8)) ||
        die "MTP draft-token count must be between 1 and 8"
fi
if [[ "$speculative_type" == draft-dflash && -z "$draft_model" ]]; then
    die "DFlash requires a draft model"
fi
if [[ -n "$draft_model" ]]; then
    [[ -f "$draft_model" ]] ||
        die "draft model is missing or unreadable by the container: $draft_model (check its content label)"
fi
if [[ -n "$mmproj" ]]; then
    [[ -f "$mmproj" ]] ||
        die "multimodal projector is missing or unreadable by the container: $mmproj (check its content label)"
fi
if [[ -n "$context_override" ]]; then
    [[ "$context_override" =~ ^[a-z0-9][a-z0-9_-]*\.context_length=int:[1-9][0-9]*(,[a-z0-9][a-z0-9_-]*\.context_length=int:[1-9][0-9]*)*$ ]] ||
        die "invalid managed llama.cpp context override"
fi
case "$flash_attn_strix_halo" in
    ""|on|off|auto) ;;
    *) die "invalid Strix Halo Flash Attention setting '$flash_attn_strix_halo'" ;;
esac
case "$flash_attn_strix_point" in
    ""|on|off|auto) ;;
    *) die "invalid Strix Point Flash Attention setting '$flash_attn_strix_point'" ;;
esac
case "$flash_attn_rdna4" in
    ""|on|off|auto) ;;
    *) die "invalid RDNA4 Flash Attention setting '$flash_attn_rdna4'" ;;
esac
case "$kv_cache_rdna4" in
    ""|f16|q8_0|q4_0) ;;
    *) die "invalid RDNA4 K/V cache setting '$kv_cache_rdna4'" ;;
esac
case "$kv_cache_strix_halo" in
    ""|f16|q8_0|q4_0) ;;
    *) die "invalid Strix Halo K/V cache setting '$kv_cache_strix_halo'" ;;
esac
case "$kv_cache_strix_point" in
    ""|f16|q8_0|q4_0) ;;
    *) die "invalid Strix Point K/V cache setting '$kv_cache_strix_point'" ;;
esac
case "$model_load_strix_halo" in
    ""|resident|mmap-lazy-token-embedding|stream-token-embedding) ;;
    *) die "invalid Strix Halo model-load policy '$model_load_strix_halo'" ;;
esac
case "$model_load_strix_point" in
    ""|resident|mmap-lazy-token-embedding) ;;
    *) die "invalid Strix Point model-load policy '$model_load_strix_point'" ;;
esac
case "$router" in
    0)
        [[ -n "$model" ]] || die "no GGUF model was selected"
        [[ -f "$model" ]] || die "GGUF model is missing or unreadable by the container: $model (check its content label)"
        ;;
    1)
        [[ "$mode" == server ]] || die "router mode requires the server"
        [[ -f /run/paracetamol/models.ini ]] ||
            die "router preset is not a regular file"
        [[ "$models_max" =~ ^[1-9][0-9]*$ ]] ||
            die "router models-max must be positive"
        ;;
    *) die "invalid router setting '$router'" ;;
esac

architecture=cpu
device="CPU"
profile_args=()
bench_profile_args=()
speculative_args=()
model_policy_args=()
if [[ "$router" == 0 && -n "$mmproj" ]]; then
    model_policy_args+=(--mmproj "$mmproj")
fi
unified_memory=0
qsa_kernel=0
qsa_graph=0
if [[ "$router" == 0 && -n "$context_override" ]]; then
    model_policy_args+=(--fit off --override-kv "$context_override")
fi
if [[ "$router" == 0 && "$jinja" == 1 ]]; then
    model_policy_args+=(--jinja)
fi
if [[ "$router" == 0 ]]; then
    # Upstream now preserves history by default. Keep the reviewed model
    # policy explicit rather than changing unrelated models' history behavior.
    if [[ "$reasoning_preserve" == 1 ]]; then
        model_policy_args+=(--reasoning-preserve)
    else
        model_policy_args+=(--no-reasoning-preserve)
    fi
fi
if [[ "$router" == 0 && -n "$chat_template" ]]; then
    verify_chat_templates
    chat_template_path="${template_dir}/${chat_template}.jinja"
    [[ -f "$chat_template_path" && -r "$chat_template_path" ]] ||
        die "managed llama.cpp chat template is not a readable regular file: $chat_template_path"
    model_policy_args+=(--jinja --chat-template-file "$chat_template_path")
fi
if [[ "$router" == 0 && -n "$speculative_type" ]]; then
    speculative_args+=(
        --spec-type "$spec_chain"
        --spec-draft-n-max "$draft_tokens"
    )
    if [[ "$speculative_type" == draft-dflash ]]; then
        # Proposal sampling is separate from the caller's target sampler.
        speculative_args+=(--spec-draft-sampling greedy)
    fi
    if [[ -n "$draft_model" ]]; then
        speculative_args+=(--model-draft "$draft_model")
    fi
fi
if [[ "$profile" == cpu ]]; then
    [[ "$gpu_count" == 0 ]] ||
        die "CPU profile must not expose GPU devices"
    profile_args+=(--device none --gpu-layers 0)
    bench_profile_args+=(--device none --n-gpu-layers 0)
    if [[ -n "$speculative_type" ]]; then
        speculative_args+=(--device-draft none)
    fi
else
    ((gpu_count > 0)) || die "GPU profile requires at least one GPU"
    mapfile -t architectures < <(
        rocminfo 2>/dev/null |
            awk '$1 == "Name:" && $2 ~ /^gfx[0-9]+$/ { print $2 }' |
            sort -u
    )
    ((${#architectures[@]} == 1)) ||
        die "expected exactly one visible AMD GPU architecture"
    architecture="${architectures[0]}"
    case "$architecture" in
        gfx1200) detected_profile=rdna4 ;;
        gfx1201) detected_profile=rdna4 ;;
        gfx1151) detected_profile=strix-halo ;;
        gfx1150) detected_profile=strix-point ;;
        *) die "unsupported GPU architecture '$architecture'" ;;
    esac
    if [[ "$profile" != auto && "$profile" != "$detected_profile" ]]; then
        die "profile '$profile' does not match detected architecture '$architecture'"
    fi
    profile="$detected_profile"
    case "$profile" in
        rdna4)
            kv_cache="$kv_cache_rdna4"
            ;;
        strix-halo)
            kv_cache="$kv_cache_strix_halo"
            model_load="$model_load_strix_halo"
            ;;
        strix-point)
            kv_cache="$kv_cache_strix_point"
            model_load="$model_load_strix_point"
            ;;
    esac
    case "$backend" in
        rocm) device_prefix=ROCm ;;
        vulkan) device_prefix=Vulkan ;;
    esac
    mapfile -t devices < <(
        llama-cli --list-devices 2>&1 |
            awk -v prefix="$device_prefix" '
                $1 ~ ("^" prefix "[0-9]+:$") { sub(/^  /, ""); print }
            '
    )
    ((${#devices[@]} == gpu_count)) ||
        die "expected $gpu_count visible $backend GPUs, found ${#devices[@]}"
    mapfile -t device_names < <(
        printf '%s\n' "${devices[@]}" |
            awk '{ sub(/:$/, "", $1); print $1 }'
    )
    printf -v backend_devices '%s,' "${device_names[@]}"
    backend_devices="${backend_devices%,}"
    profile_args+=(--device "$backend_devices")
    bench_profile_args+=(--device "$backend_devices")
    if [[ -n "$speculative_type" ]]; then
        speculative_args+=(--device-draft "$backend_devices")
    fi
    if [[ "$router" == 0 && -n "$kv_cache" ]]; then
        model_policy_args+=(
            --cache-type-k "$kv_cache"
            --cache-type-v "$kv_cache"
        )
    fi
    printf -v device '%s; ' "${devices[@]}"
    device="${device%; }"
    if ((gpu_count > 1)); then
        profile_args+=(--split-mode layer)
        bench_profile_args+=(--split-mode layer)
    fi
    if [[ "$profile" == rdna4 && "$router" == 0 &&
        -n "$flash_attn_rdna4" ]]; then
        model_policy_args+=(--flash-attn "$flash_attn_rdna4")
    fi
    if [[ "$profile" == strix-halo || "$profile" == strix-point ]]; then
        export GGML_CUDA_ENABLE_UNIFIED_MEMORY=1
        unified_memory=1
        bench_profile_args+=(--load-mode none)
        case "$model_load" in
            ""|resident)
                profile_args+=(--load-mode none)
                model_load=resident
                ;;
            mmap-lazy-token-embedding)
                profile_args+=(--load-mode mmap)
                model_policy_args+=(
                    --lazy-mode on
                    --override-tensor per_layer_token_embd.weight=CPU
                )
                if [[ "$backend" == rocm ]]; then
                    # Qwen4 35B ROCm corrupted output with unified-memory
                    # allocation; keep the lazy CPU engram reads but allocate
                    # the device buffers explicitly, matching the accepted
                    # stream-token-embedding reader.
                    model_policy_args+=(--no-unified-memory)
                    unified_memory=0
                fi
                ;;
            stream-token-embedding)
                [[ "$profile" == strix-halo && "$mode" != bench ]] ||
                    die "streaming token embedding requires Strix Halo server or CLI mode"
                if [[ -n "$speculative_type" ]]; then
                    [[ "$backend" == rocm && "$speculative_type" == draft-dflash &&
                        "$draft_tokens" == 3 && -f "$draft_model" ]] ||
                        die "streaming token embedding speculation requires ROCm Strix Halo DFlash at depth 3 with a draft model"
                fi
                stream_arguments="$(llama_stream_token_embedding_args "$backend" "$mode")"
                mapfile -t stream_args <<< "$stream_arguments"
                model_policy_args+=("${stream_args[@]}")
                if [[ "$backend" == rocm ]]; then
                    # The native startup option performs the removal in this
                    # model process. Router parents retain their ordinary policy.
                    unified_memory=0
                fi
                ;;
        esac
    fi
    if [[ "$profile" == strix-halo ]]; then
        if [[ "$backend" == rocm && "$qsa_kernel_requested" != 0 ]]; then
            qsa_kernel=1
        fi
        if [[ "$router" == 0 && -n "$flash_attn_strix_halo" ]]; then
            model_policy_args+=(--flash-attn "$flash_attn_strix_halo")
        fi
    fi
    if [[ "$profile" == strix-point && "$router" == 0 &&
        -n "$flash_attn_strix_point" ]]; then
        model_policy_args+=(--flash-attn "$flash_attn_strix_point")
    fi
fi
export PARACETAMOL_QWEN4EXP_QSA_KERNEL="$qsa_kernel"
if [[ "$qsa_kernel" == 1 && "$qsa_graph_requested" != 0 ]]; then
    qsa_graph=1
fi
# Compact selection requires the selected-key kernels. Never let an inherited
# opt-in enable the graph on CPU, Vulkan, or another GPU architecture.
export PARACETAMOL_QWEN4EXP_QSA_GRAPH="$qsa_graph"

if [[ -n "$allowed_profiles" ]]; then
    [[ "$allowed_profiles" =~ ^(rdna4|strix-halo|strix-point)(,(rdna4|strix-halo|strix-point))*$ ]] ||
        die "invalid backend profile restriction"
    [[ ",$allowed_profiles," == *",$profile,"* ]] ||
        die "selected model backend is not supported on profile '$profile'"
fi

if [[ "$mode" == bench ]]; then
    exec llama-bench \
        --offline \
        --model "$model" \
        "${bench_profile_args[@]}" \
        "$@"
fi

mkdir -p /data/cache /data/home
export HOME=/data/home
export LLAMA_CACHE=/data/cache

runtime_context=""
runtime_api_key=0
runtime_arguments=("$@")
for ((index = 0; index < ${#runtime_arguments[@]}; index += 1)); do
    case "${runtime_arguments[$index]}" in
        --ctx-size)
            if ((index + 1 < ${#runtime_arguments[@]})); then
                runtime_context="${runtime_arguments[$((index + 1))]}"
            fi
            ;;
        --api-key-file)
            runtime_api_key=1
            ;;
    esac
done

# The report lives only in this container's private tmpfs. The host status
# command reads it through a bounded `podman exec cat`, so it reflects the
# profile and backend device names resolved here without persisting stale
# state or scraping unbounded application logs.
{
    printf 'schema=3\n'
    printf 'mode=%s\n' "$mode"
    printf 'profile=%s\n' "$profile"
    printf 'backend=%s\n' "$backend"
    printf 'device=%s\n' "$device"
    printf 'backend_devices=%s\n' "${backend_devices:-none}"
    printf 'architecture=%s\n' "$architecture"
    printf 'gpu_count=%s\n' "$gpu_count"
    printf 'router=%s\n' "$router"
    printf 'models_max=%s\n' "$models_max"
    printf 'slots=%s\n' "$slots"
    printf 'context=%s\n' "$runtime_context"
    printf 'listen=%s\n' "$listen"
    printf 'host_listen=%s\n' "$host_listen"
    printf 'port=%s\n' "$port"
    printf 'api_key=%s\n' "$runtime_api_key"
    printf 'unified_memory=%s\n' "$unified_memory"
} > "$runtime_report"
chmod 0444 "$runtime_report"

printf '\nParacetamol: llama.cpp %s\n' "$mode"
printf '  profile:       %s\n' "$profile"
printf '  backend:       %s\n' "$backend"
printf '  device:        %s\n' "$device"
printf '  architecture:  %s\n' "$architecture"
if [[ "$qsa_kernel" == 1 ]]; then
    printf '  Qwen4exp QSA:  selected-key HIP kernels available (F16 K/V)\n'
    if [[ "$qsa_graph" == 1 ]]; then
        printf '  Qwen4exp graph: compact selection and scoped fusions available\n'
    fi
fi
if ((gpu_count > 1)); then
    printf '  GPU split:     layer (%s devices)\n' "$gpu_count"
fi
if [[ "$router" == 1 ]]; then
    printf '  models:        managed router presets (max %s loaded)\n' "$models_max"
else
    printf '  model:         %s\n' "$model"
    if [[ -n "$speculative_type" ]]; then
        printf '  speculation:   %s (%s draft tokens)\n' \
            "$spec_chain" "$draft_tokens"
        if [[ -n "$draft_model" ]]; then
            printf '  draft model:   %s\n' "$draft_model"
        fi
    fi
    if [[ -n "$context_override" ]]; then
        printf '  context policy: forced metadata; automatic fitting off\n'
    fi
    if [[ -n "${kv_cache:-}" ]]; then
        printf '  K/V cache:     %s\n' "$kv_cache"
    fi
    if [[ -n "${model_load:-}" ]]; then
        case "$model_load" in
            resident) printf '  model load:    resident\n' ;;
            mmap-lazy-token-embedding) printf '  model load:    mmap; lazy per-layer token embedding\n' ;;
            stream-token-embedding)
                if [[ "$backend" == rocm ]]; then
                    printf '  model load:    direct CPU embedding reads; device allocation; batch 2048/2048\n'
                    printf '  prompt cache:  RAM archive disabled; live-prefix reuse retained\n'
                else
                    printf '  model load:    mmap; lazy per-layer token embedding\n'
                fi
                ;;
        esac
    fi
fi
if [[ "$mode" == server ]]; then
    printf '  request slots: %s per model (additional requests wait)\n' "$slots"
    printf '  container bind: %s:%s\n' "$listen" "$port"
    printf '  host publish:  %s:%s\n' "$host_listen" "$port"
fi
printf '\n'

if [[ "$mode" == server ]]; then
    # A tool_choice change after a tool call must not rewrite the earlier
    # user message and invalidate its reusable prompt prefix.
    server_args=(--prompt-hints off --host "$listen" --port "$port")
    if [[ "$router" == 1 ]]; then
        verify_chat_templates
        router_preset=/tmp/paracetamol-models.ini
        IFS= read -r preset_version < /run/paracetamol/models.ini
        [[ "$preset_version" == "version = 1" ]] ||
            die "router preset has an unsupported version"
        ! grep -q '^\[\*\]$' /run/paracetamol/models.ini ||
            die "router preset must not contain global settings"
        while IFS= read -r preset_line; do
            if [[ "$preset_line" == 'model-draft = '* ]]; then
                [[ -f "${preset_line#model-draft = }" ]] ||
                    die "router draft model is missing or unreadable by the container (check content labels)"
            fi
            if [[ "$preset_line" == 'mmproj = '* ]]; then
                [[ -f "${preset_line#mmproj = }" ]] ||
                    die "router multimodal projector is missing or unreadable by the container (check content labels)"
            fi
            if [[ "$preset_line" == 'chat-template-file = '* ]]; then
                template_path="${preset_line#chat-template-file = }"
                case "$template_path" in
                    "$template_dir"/*.jinja) ;;
                    *) die "router chat template is outside the managed template directory: $template_path" ;;
                esac
                template_name="$(basename "$template_path" .jinja)"
                [[ "$template_path" == "$template_dir/$template_name.jinja" ]] ||
                    die "router chat template path is not canonical: $template_path"
                case "$template_name" in
                    qwen3-0.6b|qwen3.8|qwen4|gemma4) ;;
                    *) die "router chat template is not allowlisted: $template_name" ;;
                esac
                [[ -f "$template_path" && -r "$template_path" ]] ||
                    die "router chat template is not a readable regular file: $template_path"
            fi
        done < /run/paracetamol/models.ini
        stream_ini=""
        if [[ "$profile" == strix-halo ]]; then
            stream_ini="$(llama_stream_token_embedding_ini "$backend")"
        fi
        {
            printf 'version = 1\n'
            tail -n +2 /run/paracetamol/models.ini |
                awk \
                    -v profile="$profile" \
                    -v backend="$backend" \
                    -v stream_ini="$stream_ini" \
                    -v gpu_count="$gpu_count" \
                    -v backend_devices="${backend_devices:-none}" '
                    function is_dflash(type) {
                        # The router INI is generated only from a preset that opted in.
                        return type == "draft-dflash" || type == "ngram-simple,draft-dflash"
                    }
                    function validate_stream_speculation() {
                        # Validate after the whole section, independent of key order.
                        if (streaming && spec_type != "" &&
                            (profile != "strix-halo" || backend != "rocm" ||
                             !is_dflash(spec_type) || draft_depth != "3" ||
                             draft_sampling != "greedy" || draft_model == "")) {
                            print "error: streaming token embedding speculation requires ROCm Strix Halo DFlash at depth 3 with a draft model" > "/dev/stderr"
                            bad = 1
                            exit 1
                        }
                    }
                    /^paracetamol-flash-attn-rdna4 = / {
                        if (profile == "rdna4") {
                            sub(/^paracetamol-flash-attn-rdna4 = /, "")
                            print "flash-attn = " $0
                        }
                        next
                    }
                    /^paracetamol-flash-attn-strix-halo = / {
                        if (profile == "strix-halo") {
                            sub(/^paracetamol-flash-attn-strix-halo = /, "")
                            print "flash-attn = " $0
                        }
                        next
                    }
                    /^paracetamol-flash-attn-strix-point = / {
                        if (profile == "strix-point") {
                            sub(/^paracetamol-flash-attn-strix-point = /, "")
                            print "flash-attn = " $0
                        }
                        next
                    }
                    /^paracetamol-kv-cache-rdna4 = / {
                        if (profile == "rdna4") {
                            sub(/^paracetamol-kv-cache-rdna4 = /, "")
                            print "cache-type-k = " $0
                            print "cache-type-v = " $0
                        }
                        next
                    }
                    /^paracetamol-kv-cache-strix-halo = / {
                        if (profile == "strix-halo") {
                            sub(/^paracetamol-kv-cache-strix-halo = /, "")
                            print "cache-type-k = " $0
                            print "cache-type-v = " $0
                        }
                        next
                    }
                    /^paracetamol-kv-cache-strix-point = / {
                        if (profile == "strix-point") {
                            sub(/^paracetamol-kv-cache-strix-point = /, "")
                            print "cache-type-k = " $0
                            print "cache-type-v = " $0
                        }
                        next
                    }
                    /^paracetamol-allowed-profiles = / {
                        sub(/^paracetamol-allowed-profiles = /, "")
                        if (index("," $0 ",", "," profile ",") == 0) {
                            print "error: router model backend does not support profile " profile > "/dev/stderr"
                            exit 1
                        }
                        next
                    }
                    /^paracetamol-model-load-strix-halo = / {
                        if (profile == "strix-halo") {
                            sub(/^paracetamol-model-load-strix-halo = /, "")
                            if ($0 == "resident") {
                                print "load-mode = none"
                            } else if ($0 == "mmap-lazy-token-embedding") {
                                print "load-mode = mmap"
                                print "lazy-mode = on"
                                print "override-tensor = per_layer_token_embd.weight=CPU"
                                if (backend == "rocm") {
                                    print "no-unified-memory = true"
                                }
                            } else if ($0 == "stream-token-embedding") {
                                streaming = 1
                                print stream_ini
                            }
                        }
                        next
                    }
                    /^paracetamol-model-load-strix-point = / {
                        if (profile == "strix-point") {
                            sub(/^paracetamol-model-load-strix-point = /, "")
                            if ($0 == "resident") {
                                print "load-mode = none"
                            } else if ($0 == "mmap-lazy-token-embedding") {
                                print "load-mode = mmap"
                                print "lazy-mode = on"
                                print "override-tensor = per_layer_token_embd.weight=CPU"
                                if (backend == "rocm") {
                                    print "no-unified-memory = true"
                                }
                            }
                        }
                        next
                    }
                    /^\[[^*].*\]$/ {
                        validate_stream_speculation()
                        streaming = 0
                        spec_type = ""
                        draft_depth = ""
                        draft_sampling = ""
                        draft_model = ""
                        print
                        print "offline = true"
                        if (profile == "cpu") {
                            print "device = none"
                            print "n-gpu-layers = 0"
                        } else {
                            print "device = " backend_devices
                            if (gpu_count > 1) {
                                print "split-mode = layer"
                            }
                        }
                        next
                    }
                    /^spec-type = / {
                        spec_type = $3
                        print
                        if (spec_type == "draft-mtp" || is_dflash(spec_type)) {
                            print "device-draft = " backend_devices
                        }
                        next
                    }
                    /^spec-draft-n-max = / { draft_depth = $3 }
                    /^spec-draft-sampling = / { draft_sampling = $3 }
                    /^model-draft = / { draft_model = substr($0, 15) }
                    { print }
                    END { if (!bad) validate_stream_speculation() }
                '
        } | llama_server_slot_ini "$slots" > "$router_preset"
        exec llama-server \
            "${server_args[@]}" \
            --models-preset "$router_preset" \
            --models-max "$models_max" \
            "$@"
    fi
    separate=0
    if [[ "$profile" == strix-halo && "$backend" == rocm && "$model_load" == stream-token-embedding ]]; then
        separate=1
    fi
    slot_arguments="$(llama_server_slot_args "$slots" "$separate")" ||
        die "invalid server slot policy"
    mapfile -t server_slot_args <<< "$slot_arguments"
    exec llama-server \
        --offline \
        "${server_args[@]}" \
        --model "$model" \
        "${profile_args[@]}" \
        "${model_policy_args[@]}" \
        "${speculative_args[@]}" \
        "$@" \
        "${server_slot_args[@]}"
fi

exec llama-cli \
    --offline \
    --model "$model" \
    "${profile_args[@]}" \
    "${model_policy_args[@]}" \
    "${speculative_args[@]}" \
    "$@"
