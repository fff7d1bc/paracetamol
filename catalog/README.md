# Curated content catalog

The catalog describes pinned llama.cpp content, licenses, installable bundles,
serving presets and sampling policy. It contains no weights or sample media.
Inspect the current inventory through the public CLI:

```bash
./paracetamol content list
./paracetamol content list bundles
./paracetamol content list models --details
./paracetamol content install all --dry-run
```

Do not maintain another model inventory or retirement ledger here. Use the
[content guide](../docs/guides/content.md) to choose/install content and
[upgrade notes](../docs/guides/upgrade-notes.md) for user migration.
[Content catalog maintenance](../docs/content-catalog.md) owns authoring,
validation and acceptance procedures.

## Structure

- `artifacts`: one remote file's immutable source, destination, exact size,
  SHA-256 and license provenance.
- `archive_collections`: independently verified members sharing one bounded
  archive transport. The loader expands them into ordinary artifacts. The
  current catalog does not use them.
- `bundles`: llama.cpp-owned artifact selections and selector groups. Shared
  artifact IDs avoid duplicate downloads and destination ambiguity.
- `sampling_policies`: reusable thinking/non-thinking defaults selected by
  the gateway after resolving a request's native reasoning mode.
- `llama_presets`: public model IDs connecting a bundle and target GGUF to
  reviewed context, backend/profile compatibility, template, speculation,
  cache/allocation, companion-file and client-capability policy.

The loader and relationship tests reject unsafe paths, malformed identities,
unknown references, repeated bundle content, unknown groups and conflicting
destinations. A successful load does not prove every entrypoint combination
or hardware/client review condition. See the maintainer field reference for
the actual validation boundaries.

Local content packs have a smaller closed schema: artifacts and bundles,
with explicit unverified-license metadata. They cannot add serving presets or
executable code. Imported GGUF artifacts make no claim about router presets or
other application integration.

## Provenance policy

Trace artifacts to the direct source and full immutable revision. Record exact
size and SHA-256 from pinned metadata and verify downloaded bytes. Keep the
target, speculative draft, projector and template as one reviewed companion
tuple; similar filenames do not establish compatibility.

A missing or unclear license remains `NOASSERTION` with explicit risk
acknowledgment. Do not inherit a conversion's license from its upstream base.
`THIRD_PARTY_NOTICES.md` summarizes attribution; the catalog owns exact
artifact identity, relationships and license evidence.

Managed GGUF files are downloaded directly from pinned Hugging Face revisions.
Applications must not silently fetch unpinned model content. Keep third-party
or mutable hosted files in reviewed user-owned local packs, not the built-in
catalog. The maintenance guide documents archive and import limitations.
