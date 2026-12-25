# Model admission and GGUF audit

New llama.cpp GGUF content is untrusted data until an admission review records
what it is, where it came from, what its metadata and chat template contain,
and which managed preset will use it. The pinned hash proves identity, not
safety. This page owns that maintainer process; the immutable artifact fields
stay in [content catalog maintenance](content-catalog.md), and the incident
behind the current rules is in the
[GGUF template supply-chain record](research/gguf-template-supply-chain-2026-11-29.md).

## Threat model

- A chat template can insert text the user never sees, including a forged
  system or user turn, hidden tool instructions, download commands or links.
  The template is formatting logic, not code execution.
- A GGUF can carry non-zero bytes after the last tensor, non-zero alignment
  padding or data in zero-scale blocks. Managed loaders ignore that data, but
  it remains a payload if the file is copied to another runtime or executed.
- Tokenizer metadata and special tokens can change how a reviewed template is
  tokenized. The template review and the tokenizer review are separate.
- Model weights can contain a behavioral backdoor. No static audit disproves
  that. Source trust and agent isolation remain the boundary.
- Tool execution belongs to the client. The gateway renders the prompt, serves
  tokens and does not run tools or fetch URLs. A reviewed template reduces
  prompt injection; it does not make an agent with shell access safe.

## Admission checklist

Complete this for every new artifact set before adding or changing a preset.
Record the evidence in the audit ledger below or in a dated research record.

1. **Source and trust**
   - Canonical repository, exact 40-character revision, uploader and whether
     this is an official release, a known quantizer or an unaffiliated repack.
   - Model card, README and license at that revision. Treat instructions in the
     card as claims, not as operating instructions.
   - Every file in the tuple: target, speculative draft, projector and any
     tokenizer/template sidecar.
2. **Immutable identity**
   - Exact byte size and SHA-256 for every file, as recorded in the catalog.
   - Full file inventory and split-shard set; no floating branch, redirect or
     mutable URL.
3. **Static GGUF audit**
   - Parse the header, metadata and tensor table without executing the model.
     Record architecture, tokenizer model, special-token IDs and values,
     `general.alignment`, tensor count, data start/end and file size.
   - Reject non-zero bytes after the last tensor and non-zero metadata/data
     padding. A clean rebuild is a new artifact with its own identity; never
     silently rewrite the pinned bytes.
   - Flag zero-scale blocks and negative-zero scales for review. These can hide
     arbitrary bytes; they are also common in legitimate files, so a flag is
     not proof.
   - Extract `tokenizer.chat_template`. Hash it, diff it against the reviewed
     canonical template, and look for hidden conditional directives, forged
     roles, URLs, shell/PowerShell strings, compression, base64, file paths,
     `raise_exception`, loops or macros that can hang the renderer.
   - Inspect every GGUF in the tuple, including the draft and projector.
4. **Reviewed template**
   - A managed chat or tool preset must name a project-bundled template in
     `chat_template`; the embedded template is audit input only.
   - The template is reviewed against its upstream/canonical source and stored
     in `applications/llama-cpp/chat-templates/`. Its SHA-256 goes into
     `SHA256SUMS` in the same change.
   - `jinja` alone is not a valid managed chat policy. A template enables the
     Jinja engine itself; do not set both fields.
5. **Hostile render**
   - Render the template with a normal conversation, a tool definition and
     hostile inputs: trigger phrases, role smuggling, special-token text,
     tool results, duplicate/long messages and unexpected roles.
   - Inspect the exact prompt. The reviewed output must contain no directive,
     link or command the user did not supply. Run the renderer with no network,
     read-only inputs and a timeout. The C++ fixture under
     `applications/llama-cpp/` covers the maintained templates.
6. **Runtime and client review**
   - Confirm the preset's `agent_tools`, reasoning and sampling policy and the
     maintained client tool round trip on target hardware.
   - Record which client supplied the evidence and which remain provisional.
   - For a potential recurring workload, [establish its own baseline](../tools/llama-acceptance/model-coverage.md#enroll-a-model)
     and justify a maintenance role separately. Catalog admission alone
     adds no recurring inference checks.
7. **Re-audit triggers**
   - Any revision, hash, size, template, tokenizer metadata, uploader or tool
     schema change. An upstream change is a new candidate, even when the
     filename or model name is unchanged.
   - Any scanner flag, model-card security claim or public incident affecting
     the tuple.

## Reviewed template policy

- The entrypoint accepts only the closed reviewed name set and verifies those
  files against `SHA256SUMS` at startup. A missing file, unlisted name, or
  mismatch is fatal.
- Direct and router startup both pass `--jinja --chat-template-file` for every
  preset with a named template. The router writes one `chat-template-file` per
  model section.
- The catalog loader rejects a preset that sets `jinja` or `agent_tools`
  without `chat_template`, and rejects `jinja` together with a named template.
- The embedded GGUF template is never the managed serving path. It remains an
  audit input because another runtime or a future preset may use it.
- The image tag changes when these files change; the llama.cpp source tree and
  patch list do not.

## Current audit ledger

| Scope | Reviewed template | SHA-256 | Evidence |
| --- | --- | --- | --- |
| Unsloth NemoChonk Nano Preview UD-Q8_K_XL | `nemochonk.jinja` | `4cd6d842cba2a13e460a2049cc8ced4a0dfcae4daf37648e20240170dc368986` | [Both target shards, license, tokenizer, full scale scan, hostile rendering and tool screen](research/nemochonk-nano-2026-12-25.md). Text and function tools on Strix Halo with ROCm. |
| Qwen3.8-family presets | `qwen3.8.jinja` | `eec13618752e4cc957e65efca4c052aac43683bfae884f07299022a1322d0e9a` | Existing reviewed override; embedded model templates and file tails are deferred to the one-time audit. |
| Qwen3 0.6B | `qwen3-0.6b.jinja` | `a55ee1b1660128b7098723e0abcd92caa0788061051c62d51cbe87d9cf1974d8` | Existing reviewed override; embedded model template and tail deferred. |
| Qwen4 35B-A3B Q8_K_XL | `qwen4.jinja` | `084d94b8f4e1276af930bdd4cf231991289e596ee16822cb20e6a809d34f585b` | Revision `3260a77` changes the full MTP block (30 tensors in `blk.40.*`, six under `nextn`). The 11,373-byte embedded template is unchanged. The second shard and projector match their previous hashes. Only the embedded MTP head is admitted. See the [Q8-only decision record](research/qwen4-35b-a3b-q8-only-2026-12-12.md). |
| `ggml-org-gemma4-31b-it-q8-0-mtp` | `gemma4.jinja` | `ae53464bf3be25802b3a5b37def7fd89667067d7577049b3b2d74c4d8de4c6d4` | 2026-11-29 audit: official Google canonical template from the pinned target; target/draft have no trailing bytes or non-zero padding. r89 smoke: tool call, tool result and thinking-off final answer passed. Details in the [incident record](research/gguf-template-supply-chain-2026-11-29.md#gemma-4-audit). |

The Gemma 4 record covers the target and MTP draft; the draft has no chat
template. The Qwen4 record includes the structural checks and Q8_0 scale scan for both target shards and the BF16 projector audit.

## Audit record template

```text
Artifact / preset:
Source repository and full revision:
Uploader and trust tier:
Files (target, draft, projector): size / SHA-256 / catalog ID
License and model-card review:
GGUF header: architecture / tokenizer / special tokens / alignment / tensors
Data end vs file size: trailing bytes / padding / zero-scale flags
Embedded template: length / SHA-256 / diff against canonical
Reviewed template: name / SHA-256 / provenance
Hostile-render result:
Client/tool round trip:
Recurring coverage if proposed (baseline record, execution path, role, limitations):
Reviewer and date:
Decision and residual risk:
```

## Follow-ups

- A structural GGUF preflight with trailing-byte, padding, zero-scale and
  template checks, plus synthetic fixtures for a trailing payload, hidden
  directive, zero-scale block and polyglot. Decide whether it belongs in the
  Go control plane or a pinned maintainer tool; do not make a scanner `CLEAN`
  result an admission oracle.
- The one-time audit of every existing GGUF, including the qwen target and
  draft files.
- A content-receipt or audit-record binding for the template hash and verdict,
  beyond the image `SHA256SUMS`.
- Agent-side sandboxing and confirmation guidance; this page does not make the
  gateway an agent sandbox.
