# Version 1.0 Efficiency Improvement Plan

## Status

**Accepted planning baseline; not an implementation claim.**

FlashGate optimizes for fast responses, low model-token use, low RAM, low CPU, and minimal runtime dependencies. This plan incorporates the useful patterns found in comparable filesystem, shell, and desktop MCP projects without turning FlashGate into a broad desktop automation framework.

## Efficiency principles

Measure execution time, resource use and represented work against the affected
operation. Record the platform, workload and actual evidence limit. Small
compatible improvements can accumulate across CPU, allocations, serialization,
and native I/O. A test watchdog bounds one execution. A product performance
target needs a separately defined workload, metric and acceptance threshold.

1. Perform deterministic work locally.
2. Expose only tools permitted by the active profile.
3. Transfer payload-heavy content once.
4. Return only requested fields, ranges, pages, or batches.
5. Keep memory bounded and stream or page large data.
6. Prefer native Go and operating-system APIs.
7. Use external programs only through typed no-shell definitions and only with evidence.
8. Measure wire, token, CPU, memory, latency, and call-count cost before and after changes.
9. Preserve server-side authorization regardless of tool visibility or annotations.
10. Defer optional acceleration until benchmarks prove value.

## Local deterministic work principle

Prefer deterministic local work over unnecessary model retransmission when
an applicable typed, bounded tool contract exists. Use local execution when:

- an existing or explicitly planned contract precisely describes the work;
- explicit inputs and authorized local state determine the operation;
- it avoids sending complete content through the client or model;
- the server can bound inputs, processed data, and results; and
- the operation preserves its applicable security and policy boundaries.

A planned contract is a design target, not an available tool. Without a
suitable reviewed contract, this principle implies no new feature, free-form
workflow, shell expression, arbitrary transformation, or implicit policy
decision. Semantic and creative decisions remain with the calling client or
model; FlashGate performs only the deterministic mechanics defined by its
reviewed tool contract.

### Examples and implementation status

- **CURRENTLY_IMPLEMENTED:** use file-only `copy_path` or same-volume
  `move_path` for a file or directory when its existing contract meets the
  goal, rather than reading content, retransmitting it, and writing it back.
  Preserve the existing root, path, overwrite, and operation limits.
- **ACCEPTED_VERSION_1_TARGET:** precise edits and conditional writes apply
  explicit changes with the planned preconditions instead of retransmitting
  a complete file; server-side hashing and fingerprints return compact
  identities instead of full content solely for external hashing; bounded
  search returns the requested matches instead of transferring an entire
  tree for client-side search. These operations are not implemented today.
- **ACCEPTED_VERSION_1_TARGET:** request only necessary ranges, pages, fields,
  batches, or cursor increments and return compact results under the
  applicable contract. These planned selectors and result mechanisms are
  not available merely because this principle recommends them.

### Client guidance and boundaries

When a suitable typed local operation is available, send selectors rather
than complete content, supply only required replacement or mutation data,
use available preconditions, and request only the fields, ranges, pages, or
batches needed. Do not rebuild that server operation through unnecessary
Read-to-Model-to-Write calls. Use only options the implemented contract
actually supports; planned hash or edit preconditions are not current inputs.

This is an efficiency and architecture rule, not authorization. Current
root/path validation, read-only registration, overwrite rules, and hard limits
remain in force. General profiles/capabilities, audit lifecycle,
Operations/Jobs, and their additional security controls remain planned;
this principle does not claim those checks already run. Tool visibility,
annotations, a previous hash, client instructions, and the desire to reduce
retransmission grant no additional authority.

Current filesystem calls use BL-213's
[payload-class result architecture](#payload-class-result-architecture).
The deterministic-work principle operates within the current wire and
security contracts.

## Adopted improvements from comparative review

### Partial and batch operations

Version 1.0 plans:

- line, byte, head, and tail reads;
- paginated directory listings and search;
- batch reads, metadata, and hashing;
- partial failure for batch inspection where safe;
- field selection and deterministic ordering;
- bounded directory trees;
- incremental process output through cursors.

These reduce tool calls, repeated schema overhead, model round trips, and unnecessary data transfer.

### Dry-run and precise edits

Version 1.0 plans:

- exact targeted changes;
- expected-match-count checks;
- atomic and conditional writes;
- dry-run structured previews;
- bounded filesystem plans rather than a free-form workflow language.

This retains the useful preview/diff behavior of mature filesystem MCPs without requiring full-file retransmission through the model.

### MIME, media, and binary handling

Version 1.0 distinguishes:

- text content;
- media content;
- arbitrary binary content;
- metadata-only results;
- large result resources.

The server records MIME type, raw size, content hash where requested, and safe transfer mode. Base64 is allowed only below explicit thresholds or when a client contract requires it. Large binary content is not embedded by default.

### Tool annotations

Every Version 1.0 tool receives accurate MCP annotations where supported:

- `readOnlyHint`;
- `destructiveHint`;
- `idempotentHint`;
- `openWorldHint`.

Annotations improve client behavior but are never authorization.

## Payload-class result architecture

Ingress validates byte, depth and token budgets before typed dispatch. Large
text retains the existing configured payload limit. Strict JSON object fields
refer to the original input bytes for the lifetime of the request. Response
budgeting includes the envelope, ID, revision fields and delimiter. Current
result adapters keep their pre-effect admission and measured typed projections.

Benchmark production readers for new or materially changed provenance metadata
under BL-319 use suitable BL-377 strict JSON primitives. BL-385 owns existing
benchmark MCP response envelope and tool result decoding in
[`internal/benchmark/protocol.go`](../../internal/benchmark/protocol.go),
including bounded ingestion in the existing benchmark runner. BL-326 and
BL-328 cover benchmark artifact, budget, and workload catalog input. Wire and
benchmark test oracles must retain independent decoding and assertions.

BL-213 defines four payload kinds. Transfer mode and lifecycle state are
independent. Complete inline payload results can combine ordered text or
media parts. The adapter derives their compact size object.

| Class | Examples | Primary content | Structured metadata |
|---|---|---|---|
| Small metadata | path info, create result, status | compact JSON/text compatibility form | same small object permitted |
| Structured collections | directory page, process page, search page | optional short summary | entries, cursor, counters |
| Heavy text | file range, process output | text once | path/root ID, range, encoding, truncation, hash |
| Binary/media | image, audio, blob | bounded media block or resource handle | MIME, raw size, hash, transfer mode |

Large asynchronous work uses the same payload kinds through a later operation
or job lifecycle. Its delivery can use paged or resource transfer once the
responsible feature enables it.

### Single-transmission rule

The full payload appears once. Current file text is in `content[0].text`,
with source size in `structuredContent.size`. Directory entries are in
`structuredContent.entries`, with a bounded text summary. The current
adapter allows a compact compatibility copy only for metadata objects up to
8 KiB.

Compatibility options are evaluated per supported client:

- structured metadata plus one text/media content block;
- resource link plus compact metadata;
- bounded inline fallback when resource links are unsupported;
- explicit capability error when the requested payload cannot be returned safely within the client-compatible limit.

### Wire efficiency metrics

The benchmark suite adds:

```text
wire_amplification = complete_response_bytes / useful_payload_bytes
```

and:

```text
approx_token_cost_per_useful_byte = approx_tokens_bytes4 / useful_payload_bytes
```

Useful payload is verified against independent fixture data. For metadata-only
results it is zero. The compact domain object is reported separately and
absolute budgets apply. For text and binary it is the delivered UTF-8 or raw
binary bytes. For structured payload it is compact canonical JSON at the
declared domain location. Additional compatibility representations contribute
overhead without increasing useful bytes.

The [benchmark wire gate](../../benchmarks/README.md#deterministic-wire-efficiency)
checks result and response bytes, escaping, Base64, revision metadata, explicit
serialization operations and copy sites for executable tool contracts. Pages,
resources, events and chunks have synthetic examples. Their producer owners
bind real delivery frames when those mechanisms become available.

## Large-result and resource abstraction

Version 1.0 introduces server-owned opaque handles such as:

```text
flashgate://result/<opaque-id>
flashgate://process/<opaque-id>/stdout
```

Host paths are never exposed in the URI.

Each handle uses the [shared retained-state admission](implementation-contract.md#bl-239-execution-context-state-binding).
It keeps the originating scope and domain ownership, authorized content
class and source operands, effective backend, host and limits. The domain
defines result retention independently from live operation ownership.
Each later release uses current authorization for the requested content.

The abstraction supports:

- paged retrieval;
- bounded streaming/chunking;
- negotiated MCP resource links;
- expiry and deterministic cleanup;
- cancellation;
- safe error behavior after restart or expiration.

Resource support is an adapter feature. Core domains return local result references without depending on MCP resource types.

## Tool catalog and initialization budgets

### Executable baseline and planning ceilings

[Historical benchmark budgets](../../benchmarks/budgets.json) cap the
original benchmark request, response and result fixtures. Those reference
limits and versioned baselines retain their original meanings. The current
[wire budgets](../../cmd/server/testdata/wire-budgets.json) cap complete captured
frames, including framing. They also cap result values, revision-specific
overhead, unique tool count, and catalog field totals. Each executable path
selects its entry and catalog class by exact source policy, revision,
effective profile and transport. A missing, stale or conflicting binding fails
the acceptance gate. A synthetic fixture cannot satisfy an executable binding.

The capacity limits cover planned growth. The validated catalog for every
activated route also has exact independently measured regression evidence.

| Hard limit | R, Safe Read | F, Standard Filesystem | O, 1.0 Opt-in | O, Extended |
|---|---:|---:|---:|---:|
| Tools | 16 | 32 | 48 | 128 |
| Name bytes | 512 | 1024 | 1536 | 4096 |
| Title bytes | 1024 | 2048 | 3072 | 8192 |
| Description bytes | 4096 | 8192 | 12288 | 32768 |
| Input schema bytes | 12288 | 32768 | 49152 | 131072 |
| Output schema bytes | 12288 | 32768 | 49152 | 131072 |
| Result bytes | 24526 | 65486 | 98254 | 262094 |
| Framed response bytes | 24576 | 65536 | 98304 | 262144 |
| Overhead bytes | 24576 | 65536 | 98304 | 262144 |
| Approximate framed tokens | 6144 | 16384 | 24576 | 65536 |

`catalog-read` and `catalog-write` implement R and F in the wire JSON. The
O columns define future planning ceilings for explicitly authorized
Version 1.0 and extended opt-in compositions. Their owners must supply
executable bindings before activation. Approximate tokens are
`ceil(UTF8Bytes / 4)`. Apply this independently to the aggregate frame or
field, with no addition of separately rounded values. For future transports,
keep the same effective catalog ceiling for the JSON-RPC message plus the
reference STDIO delimiter and bind the actual transport framing and complete
wire limit separately. Include every page in the effective total if a later
owner supports paginated discovery.

For a public identifier change, compare equivalent complete calls, catalogs
and success and error results after the existing workflow semantic checks.
Report framed wire bytes, compact JSON bytes and the bytes/4 approximation
separately. When using reference encodings such as `cl100k_base` or
`o200k_base`, record the tokenizer implementation, version, encoding and
exact serialized input. The approximation describes bytes and the reference
count describes the selected encoding. Tool-selection quality requires its
own evidence.

### Effective composition

For a restricted STDIO composition, the activation gate projects the
measured base inventory by operation identity. It checks ordered tool
definitions, exact surviving operation cases, framed result ceilings and
catalog field budgets. The BL-382 native workloads check the ordered
inventory and both permitted and denied effects before counting the reported
catalog bytes or timings.

The server first resolves the allowed base and optional capability components
using the authorized principal, root, risk, backend, platform and protocol
context. BL-103 admits only the measured `read` and `write` STDIO catalogs
until later owners bind additional executable combinations. The implicit base
admits no optional component. Every opt-in combination needs an explicit finite
binding for its effective set, including any authorized subsets with different
wire contracts. A budget class cannot add visibility or execution rights.

Merge by canonical public tool name after policy filtering. Count identical
overlaps once and retain deterministic registry ordering. Conflicting
definitions for the same name fail acceptance. The serialized catalog must
contain each name at most once. An unknown combination or one that exceeds
any effective limit fails its acceptance gate. Per-family limits cannot be
added to raise the effective ceiling. Keep authorization checks on direct calls.

Keep the field and framing checks independent. A larger class requires an
approved composition binding. Runtime, resource and transport limits apply
in addition. For each authorized change, record the actual tool inventory,
field and schema totals, result and framed response bytes, revision and
transport overhead, approximate tokens, and the measured delta and its cause.
Authorized changes within the bound class update the existing evidence under
their owner. The earlier reference captures retain their historical meaning.

## Compact server instructions

The `entry` class applies three independent bounds to profile instructions.

| Measurement | Maximum bytes |
|---|---:|
| Decoded UTF-8 instruction string | 12,288 |
| Complete JSON-RPC result after escaping | 16,384 |
| Complete STDIO-LF frame, including metadata, encoded ID and delimiter | 17,408 |

Any stricter configured runtime transport limit also applies. Required
guidance must fit in full before the entry succeeds. Report bytes and
`ceil(bytes / 4)` as an approximation for the instruction text only.
The entry overhead measurement excludes the decoded instruction bytes
and retains JSON escaping, framing and metadata costs.
Measure startup latency and allocations separately. The historical
instruction-free baseline remains evidence for its original configuration.

The current projection describes supported root discovery, metadata,
immediate-child listing, whole UTF-8 reads, and admitted mutations.
[Planned guidance](tool-adapters.md#planned-server-instruction-coverage)
enters the wire output with each owner's activated representation and
executable acceptance.

## Deterministic catalogs and cache behavior

Version 1.0 defines:

- deterministic tool ordering;
- deterministic schema property ordering where the serializer permits;
- a catalog fingerprint derived from protocol revision, active profile, effective capabilities, schema versions, and relevant configuration generation;
- invalidation when the effective catalog changes;
- revision-specific list-result cache semantics; on `2026-07-28`, return the required `ttlMs` and `cacheScope` fields and keep `cacheScope` non-shared/private unless the complete result is proven independent of principal/profile-sensitive state;
- no reuse of a catalog fingerprint across incompatible protocol revisions or security contexts.

This supports client caching without exposing sensitive configuration details. On the `2026-07-28` path, the same cache-hint model also applies to cacheable resource reads when FlashGate exposes MCP resources: `resources/read` carries `ttlMs`/`cacheScope`, and change invalidation is delivered only through a client-opened `subscriptions/listen` stream for the requested notifications. `2025-11-25` `resources/subscribe` behavior is not copied into the `2026-07-28` stateless path.

## Read-only safe default

The current environment flag remains a compatible implementation input during migration. The target profile system changes the default behavior:

```text
no valid root                    -> fail closed
valid root, no explicit profile  -> safe read-only profile
explicit higher-risk profile     -> validate and enable only its capabilities
```

This reduces both attack surface and `tools/list` cost.

## Typed command efficiency and safety

A command definition is a compact server-side contract, not a shell template.

Illustrative definition:

```toml
[commands.git-status]
executable = "C:\\Program Files\\Git\\cmd\\git.exe"
fixed_arguments = ["status"]
allowed_flags = ["--short", "--branch"]
working_directory_root_required = true
timeout_ms = 10000
max_stdout_bytes = 262144
max_stderr_bytes = 65536
network = false
```

Tool input uses typed fields or enumerations. The server constructs argv and rejects:

- shell metacharacter interpretation;
- response files;
- unapproved configuration overrides;
- hook/plugin/loader injection;
- unapproved environment variables;
- executable-path replacement.

This keeps the tool catalog smaller than one tool per flag combination while avoiding an unrestricted command line.

The example requests network denial. The selected execution backend must
prove that it can enforce the request before dispatch.

## Native OS adapter policy

Use the [BL-220 selection and evidence contract](tool-adapters.md#bl-220-adapter-selection).
Compare an optional accelerator with the Go baseline under equivalent policy
and semantics, including startup and dependency cost. Run measurements under
the [benchmark workspace gate](../testing.md#authoritative-benchmark-workspace-gate).

## Content identity, verification, and conditional retrieval

Version 1.0 `BL-048` supplies reusable content identities/fingerprints and `BL-346` consumes them for compact batch expected-state verification. A fingerprint identifies observed content/state for equality/change reasoning; it is never an access token and never bypasses current root/profile/capability/principal/path checks.

`verify_paths` can verify one or more expected-state records in one bounded
call. The default response includes compact item results in input order,
summary counts and the [aggregate outcome](implementation-contract.md#authorization-units-and-verification-outcomes).
Additional mismatch details are bounded and optional. The same primitive
serves callers with a manifest-like set of path and identity expectations.

A caller-requested fresh/strong verification re-evaluates the current metadata/content evidence required by the request. Reusable identity evidence or an internal cache may accelerate ordinary work, but a cached proof must not silently satisfy a request whose contract requires current bytes/state to be rechecked.

Conditional read/not-modified behavior is a release-unassigned optimization under `BL-217`. The later design may accept content identities or snapshot IDs for:

- full files and file ranges;
- directory pages;
- search results;
- process output;
- system information.

When the supplied identity still matches, FlashGate may return compact `not_modified` metadata and omit the payload. When it does not match, the current bounded payload/result is returned under the normal contract.

Any server-side identity/content cache is optional and semantically transparent
when disabled. Use a private index with a canonical subject that includes the
applicable selection, resource scope and projection. Keep each entry within
its domain lifetime and original binding. Reauthorize before any visible
result, including conditional metadata, and recompute or miss when the
cached evidence is incompatible. A fresh/strong request uses current proof.

Efficiency validation should record physical-read/hash work, cache/identity reuse, payload bytes returned, and payload bytes avoided so the optimization is measurable without exposing private cache keys or implementation details.

## Portable agent guidance

`BL-350` owns one optional FlashGate skill, not separate competing file/cache/search/process skills. Its small core teaches selection strategy—batch before scalar repetition, fields/ranges/pages before broad retrieval, verify-before-reread, conditional retrieval when supported, and resource handoff for large results—while progressive capability references hold filesystem, verification, search, process/execution, platform-storage, and recipe detail. Tool schemas remain the API authority and are not copied into the skill.

The skill detects released protocol/features and degrades to older supported behavior when an optimization is unavailable. It has no dependency on private governance, consumer `AGENTS.md`, task/handoff conventions, local organization paths, or a particular agent/orchestrator product, and it never grants authorization.

## Cross-project benchmark

Before Version 1.0, FlashGate will compare pinned versions/commits of:

- FlashGate MCP;
- the official Node.js filesystem reference server;
- one maintained native Rust filesystem MCP;
- one maintained Go filesystem MCP.

The benchmark uses the same host, filesystem corpus, operations, repetitions, and measurement method. It records:

- install/runtime dependency footprint;
- artifact and runtime size;
- cold-labelled first and repeated process starts;
- idle and peak memory;
- CPU time and allocations where comparable;
- p50/p95 latency;
- `tools/list` bytes/tokens;
- request/response bytes;
- useful payload and wire amplification;
- call count for reference workflows;
- behavior under errors and root denial.

Results must not claim superiority for unmeasured functionality. Feature breadth and security model differences are documented separately from performance values.

## Version 1.0 gates

The efficiency architecture is accepted only when:

- no interpreter runtime is required for normal operation;
- heavy payload duplication is eliminated;
- profile catalog and initialization budgets pass;
- large results remain bounded and identity-bound;
- proxy/service overhead is measured against direct STDIO;
- memory and CPU remain within approved Windows/Linux budgets;
- cross-project results are reproducible and source versions are pinned;
- safe read-only is the default profile;
- the owning accelerator passes its applicable acceptance and activation gates before it is shipped.

## Related documents

- [Comparative MCP review](efficiency.md)
- [Benchmark documentation](../../benchmarks/README.md)
- [Architecture](../architecture.md)
- [Version 1.0 scope](release-scope.md)
- [ADR-012](../adr/efficiency-contracts.md)
- [Authoritative backlog](../../BACKLOG.md)
