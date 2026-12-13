# MCP tool conventions

## Naming and exposure

MCP tool names describe the user-visible action in
`verb_object[_qualifier]` order. FlashGate-owned public JSON fields and
TOML keys use lowercase `snake_case`. The [tool reference](tools.md)
lists the current names and supported operations.

| Purpose | Naming convention |
|---|---|
| Boolean permission | `allow_...` |
| List of allowed items | `allowed_...` |
| List of excluded items | `excluded_...` |
| Upper limit | `max_...` |
| Single or multiple ID references | Use `_id` or `_ids` when needed to identify the reference unambiguously. |
| Numeric quantity with a fixed unit | Name the unit or define it unambiguously in the contract. |

Use natural English word order and abbreviations that are established and
unambiguous in context, such as ID and URL. Leave out words already supplied
by the enclosing object and implementation, backend or product prefixes
that add no meaning. Keep names as short as clarity permits. Existing
technical length limits still apply. A longer name is warranted when it
clarifies a policy decision, such as `allow_process_working_directory`.

Preserve externally specified names, existing tool names, capability IDs
and normalized errors. Apply the established identity grammar to exact
root, profile, policy, command and provider references. Use Go naming
conventions internally. Configured `allowed_capabilities` and authorized
result `capabilities` describe different stages of the authorization path.

Assess names in the complete schema and operation description. Prefer
unambiguous tool selection and parameter meaning over reducing character
count. Model tokenization depends on the serializer and encoding. Use the
[catalog and measurement contract](planning/efficiency.md#tool-catalog-and-initialization-budgets)
to verify the effect of changes on complete projections.

Future names in the [tool and adapter plan](planning/tool-adapters.md) are candidates, not current registry entries. Use `get` for metadata/state and `read` for content; `get_path_info` remains the single path-metadata query. Keep `list_directory` rather than adding `get_directory`/`get_directories` aliases. Compare must cover files and trees; `watch_paths` denotes filesystem events and must not collide with process observation. Archive inspect/create/extract names remain verb-consistent. Reject ambiguous names such as `get_access_context`.

The registry determines deterministic exposure order. `tools/list` uses each implementation's single `Definition()` value for name, title, description, input schema, and output schema. MCP names remain in the adapter layer; the filesystem core keeps domain-oriented Go names such as `List`, `Stat`, and `Mkdir`.

## Arguments

The common MCP parser admits an object with exact tool argument names. Reject
duplicate names, malformed Unicode and wrong field types before native
dispatch. An omitted argument object is empty. Optional request metadata is
validated by its revision and supplies no operation authority.

Every tool accepts exactly one JSON object. The shared strict JSON scanner
validates its shape and bounds before typed argument decoding. Field names
match exactly. Duplicates, explicit `null`, malformed Unicode, and trailing
values are rejected. Schemas declare `additionalProperties:false`.

Every filesystem operand requires its root ID and a nonblank relative path. Use `root_id` and `path` for one operand. Use `source_root_id` and `source` plus `target_root_id` and `target` for copy and move. Match configured IDs exactly and pass `.` explicitly to list the root.

Security and PathGuard policy are enforced server-side and are not delegated to JSON Schema.

## Definitions and schemas

Each tool owns a compact definition containing:

- name;
- human-readable title;
- model-useful description;
- closed input schema with explicit required fields;
- closed success-only output schema for its `structuredContent` object;
- all four MCP annotation members, including explicit `false` values.

`docs/mcp-tool-catalog.json` is the static contract view. The
[native conformance gate](mcp-conformance.md) compares the full registered
definitions to it, including input schemas, runtime `outputSchema`/catalog
`resultSchema`, and annotations.

The catalog `resultSchema` and runtime `outputSchema` describe the successful
domain object in `structuredContent`. The outer result envelope and errors
have their own contracts. Authors use JSON Schema Draft 2020-12. The test
compiler pins the dialect, so published definitions can omit `$schema`.
The Go argument decoders and authorization checks still govern runtime calls.

The central adapter produces `CallToolResult` according to the registered
variant. Standalone objects use closed Go types and an encoded-size check
before serialization. Structured collections appear once in
`structuredContent`. Small standalone metadata can also appear in compact
JSON text within the 8 KiB compatibility limit. Payload variants return
ordered content blocks with a size object derived by the adapter.

The current MCP `2025-11-25` tool definitions expose this exact annotation matrix:

| Tool | `readOnlyHint` | `destructiveHint` | `idempotentHint` | `openWorldHint` |
|---|---:|---:|---:|---:|
| `list_directory` | `true` | `false` | `true` | `false` |
| `read_file` | `true` | `false` | `true` | `false` |
| `get_path_info` | `true` | `false` | `true` | `false` |
| `write_file` | `false` | `true` | `false` | `false` |
| `create_directory` | `false` | `false` | `true` | `false` |
| `delete_path` | `false` | `true` | `true` | `false` |
| `copy_path` | `false` | `true` | `false` | `false` |
| `move_path` | `false` | `true` | `true` | `false` |
| `list_roots` | `true` | `false` | `true` | `false` |
| `get_root_info` | `true` | `false` | `true` | `false` |

`write_file` and `copy_path` are not tool-wide idempotent because both accept `overwrite:true`. The matrix is derived from runtime behavior, not CRUD-style name inference. Annotations are discovery metadata only: they never register a tool, grant a capability, alter profile exposure, bypass root/path/security checks, select an execution identity, or authorize an operation.

## Path and result conventions

Each client path is relative to the root specified for that operand. Results may echo the public relative path supplied by the client. Keep PathGuard-resolved host paths internal.

`get_path_info` reports genuine absence as a successful `{path, exists:false}` domain result inside both `CallToolResult` representations, with no `isError=true`. Existing paths include `name`, `is_dir`, and `size`. Policy denials are never converted to absence.

`create_directory.created` is `true` only when the leaf directory was created by that call and `false` for an existing directory.

`copy_path` is file-only. `move_path` is the sole Move/Rename contract and is same-volume only.

## Capability gating

The explicit `write` profile exposes all eight filesystem operations and
both root discovery tools. The default `read` profile exposes these five.

```text
list_directory
read_file
get_path_info
list_roots
get_root_info
```

`write_file`, `create_directory`, `delete_path`, `copy_path`, and `move_path` are write-gated and absent from the read-only registry.

Omit `profiles.base_profile_id` in TOML for `read`. The read and negative STDIO smokes
require the same generic Invalid params response for write-gated and retired
tool names.

## Errors

Expected argument and domain failures of registered tools use the
[machine-readable tool-error contract](tools.md#machine-readable-tool-errors).
The adapter uses a separate typed execution error and central result
constructor. The filesystem core remains MCP-independent. Error results omit
`structuredContent`; success `outputSchema` never describes failures.
Bound copy and write failures can include the closed filesystem effect
independently of the error category and result availability. Request failures
and unavailable names remain JSON-RPC errors. Unclassified internal causes
become generic Internal error.

## Compatibility

FlashGate MCP is pre-1.0. Removed early tool names have no alias or deprecation layer. Clients must update calls and discovery expectations using the [migration guide](migration.md#tool-names).

## Version 1.0 planned conventions

This section is a target contract. It does not claim that the current eight-tool implementation already follows every rule below.

### Safe profile and catalog exposure

For a new Version 1.0 configuration:

- no valid root causes startup failure;
- valid roots with no explicit profile select the safe read-only profile;
- write, process, command, system-sensitive, and destructive capabilities require explicit profile activation;
- unavailable tools are absent from `tools/list` and direct calls fail with the same generic unavailable-tool contract;
- tool ordering, schemas, annotations, and profile instructions are deterministic;
- every profile has an explicit tool-count, catalog-byte, approximate-token, and instruction budget;
- a catalog fingerprint changes when protocol revision, extension set, profile, capability set, schema, annotations, or relevant configuration changes.

The [effective profile](configuration.md#profiles) controls current exposure.
Explicit root selection uses the shared [BL-102 resource contract](planning/implementation-contract.md#bl-102-filesystem-resource-contract).

### Result payload classes

Every registered tool declares the variants it can produce. Each variant binds
its structured object kind, ordered content parts, transfer mode, lifecycle
state, and size limits. The current adapter registers complete inline variants.

| Payload kind | Examples | Representation |
|---|---|---|
| Small metadata | path status, operation status, counters | compact structured object; text compatibility parity allowed within budget |
| Structured data | directory, search, process page | structured entries/cursor/counters with a short text summary |
| Text payload | UTF-8 file text, future process output | text once with adapter-derived byte size |
| Binary/media payload | image, audio, archive bytes | bounded inline image/audio with adapter-derived raw byte size, or a future opaque resource |

Paged and resource transfer, and partial or pending results, require the
delivery mechanism and lifecycle owned by their feature. Tool authors add
executable conformance cases for every declared variant.

Every result definition states:

- useful payload field or resource;
- metadata and counters;
- truncation/pagination state;
- cursor or handle TTL where applicable;
- maximum inline bytes;
- fallback for clients lacking the preferred representation;
- authorization binding for later reads.

Opaque references expose no absolute host paths. A retained tool uses the
[shared admission contract](planning/implementation-contract.md#bl-239-execution-context-state-binding)
for original scope, current action-specific authorization and the domain's
native proof and lifetime. Compatible policy changes can preserve reuse.
Active control and terminal retention have separate timing rules.

### Partial, batch, and field-bounded operations

New tools prefer one bounded call over repeated scalar calls when this lowers total work and response size. Batch tools:

- enforce per-item and aggregate limits;
- preserve deterministic input/result ordering;
- return safe per-item failures where partial completion is valid;
- expose counters for accepted, completed, skipped, and failed items;
- do not weaken path or capability validation.

Range, page, field-selection, and cursor arguments are explicit and closed. Default values are conservative and server caps always win.

Use the [BL-159 authorization units](planning/implementation-contract.md#authorization-units-and-verification-outcomes)
for independent items, composite assertions and multi-step effects, including
the planned `verify_paths` aggregate. Apply the
[protected-field and handle rules](planning/implementation-contract.md#protected-fields-and-later-actions)
to later delivery and control actions.

### Typed command tools

Command execution never accepts a shell command string. A command tool selects a server-defined `command_id` and supplies a closed typed argument object. Each definition fixes or constrains:

- resolved executable and identity evidence required by policy;
- subcommand and allowed flags;
- positional argument count and type;
- path arguments and their authorized root binding;
- working-directory policy;
- environment allowlist and fixed values;
- timeout, output, concurrency, and process-tree limits;
- network policy where enforceable;
- response-file, hook, plugin, config-injection, and interpreter restrictions.

The server constructs an argument vector and starts the executable directly. It never reparses a generated shell string.

### Native adapter rule

Bind the implementing owner to the [BL-220 adapter policy](planning/tool-adapters.md#bl-220-adapter-selection).
Backend choice cannot change tool names, effective permissions or required
enforcement. Version 1.0 tools run without interpreter adapters. Explicit
administrator or deployment scripts run separately from the tool runtime.
