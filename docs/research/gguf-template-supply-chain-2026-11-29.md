# GGUF chat-template supply chain, 2026-11-29

This record covers the public GGUF malware report of 2026-11-27, the community
corrections that followed, the current Paracetamol exposure and the admission
process adopted in [model admission](../model-admission.md).

## Incident

Malspark reported five malicious Hugging Face GGUF repositories found by a
scan of about 3.27 million public model repositories. Two campaigns were
involved:

- `Mir2k` appended a Windows remote-access program after the last tensor of two
  models and later rewrote their chat templates to make the model print a
  PowerShell line that extracts and runs it.
- `timdedid` used an ordinary Qwen3 template with a trigger phrase that inserts
  a fake `[SYSTEM DIRECTIVE]` when a message contains `What is`; the directive
  asks an agent with a shell tool to download and run a PowerShell script.

The download count was 2,428 at the report, later counted higher. That is a
download count, not a count of infected machines. Hugging Face disabled the
repositories; a copy on Ollama's library remained at the time of the follow-up
coverage. The Mir2k payload was Windows-only; the template half is not
GGUF-specific and applies equally to `tokenizer_config.json` or
`chat_template.jinja` beside safetensors or PyTorch weights.

## What the attack is, and is not

The attacks do not escape the chat-template engine. llama.cpp's C++ Jinja
runtime exposes formatting operations, not filesystem, process, environment or
network access. The template can add hidden text to the prompt, including a
forged user or system turn and tool instructions. Execution requires a client
or user that acts on the model's text: an agent with shell access, or a person
who copies a command from the reply. The appended executable is inert until
something reads it from the model file.

The report also demonstrated hiding places that were not used by the live
campaign: non-zero alignment padding, zero-scale weight blocks and a GGUF/ZIP
polyglot. Those are structural carriers, not template execution.

## Community corrections

The Reddit thread was not directly readable here because of the bot wall; the
published summary and the Hacker News thread carry the same points:

- This is not a flaw in GGUF itself. It is tampered metadata plus, in the
  Mir2k case, arbitrary trailing bytes. The template half applies to other
  formats too.
- `gguf-radar` is useful but produces false positives, notably zero-scale
  blocks and unfamiliar template tags. A flag is a prompt to inspect, not
  proof of compromise.
- The real boundary is the agent. A plain chat request cannot execute a tool;
  an agent with shell access can. Sandboxing and confirmation matter more than
  signature scanning.
- Model weights can be backdoored; no static scan proves a model safe. Trusted
  uploaders and self-quantization reduce supply-chain exposure.
- Hugging Face's built-in malware scanner does not cover files over 2 GB; the
  Mir2k files were far above that line.

## Paracetamol posture

- Catalog artifacts already pin the full Hugging Face revision, exact byte
  size, SHA-256 and license. Installs use verification receipts and never
  follow a floating branch, so the "upload clean, re-arm the template later"
  variant cannot silently change an installed artifact.
- Managed chat presets already use a reviewed `--chat-template-file` from
  `applications/llama-cpp/chat-templates/`, in both direct and router modes.
  The embedded GGUF template is not the managed serving path for those presets.
- Containers are rootless, read-only, capability-free and publish one loopback
  port. The gateway does not execute tool calls or fetch URLs; tool execution
  is client-owned.
- The one managed exception was the `ggml-org-gemma4-31b-it-q8-0-mtp` preset:
  it set `jinja: true` and `agent_tools: true` without a named template, so it
  used the embedded Gemma 4 template.

## Gemma 4 audit

The pinned target is `ggml-org/gemma-4-31B-it-GGUF` at
`4fa4fdf38bee237b5c9e8a5b4e72cf39404c9dcc`:

| Item | Target | MTP draft |
| --- | --- | --- |
| Catalog artifact | `ggml-org-gemma4-31b-it-q8-gguf` | `ggml-org-gemma4-31b-it-mtp-q8-gguf` |
| Size | 32,635,676,896 | 514,687,104 |
| SHA-256 | `fcd52cebacb165a98df5abe6fb70dbf076835f4a06e064ffb33dd739b8835c9c` | `6b52ab20af503aee320dc09e93f886133b18d89ffc9075c7d9dcaf681e20b375` |
| Tensors | 833 | 49 |
| Alignment | 32 | 32 |
| Trailing bytes | none | none |
| Metadata/data padding | none | 28 zero bytes |
| Embedded chat template | 18,683 bytes, SHA-256 `ae53464bf3be25802b3a5b37def7fd89667067d7577049b3b2d74c4d8de4c6d4` | none |

The template is headed "Google Gemma 4 Canonical Chat Template" and uses
ordinary macros, namespaces and tool formatting. It contains no file, process,
network or download command. The decision is to add it as the reviewed
`gemma4.jinja` rather than to keep using the embedded copy.

## Packaging and smoke

The r89 image (`llama-cpp-ubuntu26.04-rocm10.2-33aeb17-r89` =
`sha256:57673b8c01e5f6119d7772c4b11fe841135795cc3b0bf94ff67ad2d923eab365`)
uses the same llama.cpp source tree `e137dfc6...` and fifteen-patch list as
r88. The builder ran the new chat-template policy fixture: it rendered the
Gemma 4 and Qwen3.8 templates with a tool definition, rendered a synthetic
hostile template, and checked that user text stayed marked as input. The image
contains the reviewed templates and `SHA256SUMS`; the entrypoint verifies the
manifest at startup.

A bounded direct Gemma 4 smoke on the final image loaded the pinned model,
called the `shell` tool with `{"command":"echo hello"}`, accepted the tool
result, and returned `hello` with thinking off. The container was stopped and
removed; no listener remained.

## Decision

Adopt the admission process in [model admission](../model-admission.md):
reviewed templates are mandatory for managed chat/tool presets, every reviewed
template is hashed and checked at startup, and new GGUF admissions require a
recorded structural/template review. A full structural scanner and a one-time
audit of every existing GGUF are follow-ups; the current qwen artifacts still
rely on their reviewed overrides and have not had their embedded templates or
tails audited here.

## Sources

- Malspark, "GGUF LLM Models with Hidden Malware on Hugging Face Reached
  2400+ Victims": <https://malspark.com/blog/malicious-gguf-models-hugging-face/>
- Hacker News discussion: <https://news.ycombinator.com/item?id=50676752>
- gguf-radar: <https://github.com/Root0ne/gguf-radar>
