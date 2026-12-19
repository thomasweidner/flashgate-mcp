# Future Tool and Adapter Plan

**Status:** Accepted planning contract. `BACKLOG.md` owns canonical task status, milestone, and implementation ownership. This document owns the detailed public naming, capability, adapter, security, and efficiency contract referenced by those owners. Implementations must read both their canonical backlog row and the relevant sections of this document. Nothing in this document advertises an unimplemented MCP tool. Technical owners inherit the [implementation contract](implementation-contract.md) and update [architecture traceability](architecture-traceability.md) when names, adapter boundaries, reuse, or retrofit obligations change. Search owners extend the accepted `search_paths` and `search_text` families rather than adding a public tool per backlog row.

## 1. Purpose and scope

FlashGate expands host functionality only when the result remains consistent with the project principles:

- fail-closed security and server-side authorization;
- minimal model-token, wire, CPU, memory, I/O, and process cost;
- Go standard library and direct/native OS APIs before external programs;
- bounded results, pagination/ranges/field selection, and deterministic behavior;
- one domain engine per semantic operation; no shell or duplicate execution engines;
- public tool names describe FlashGate semantics, never the selected backend;
- optional adapters add implementation capability, not authorization authority;
- no mandatory interpreter runtime, remote listener, implicit elevation, or arbitrary plugin loading.

The implemented baseline has eight filesystem operations and two named-root discovery tools. Future names below are accepted target names under their canonical backlog owners and remain absent from `tools/list` until implemented and authorized by the effective profile. The backlog records task acceptance and status. The release scope owns version requirements. Release-unassigned capabilities keep their technical and activation gates.

## 2. Public naming contract

Public MCP tool names use lower-case snake case and the pattern:

```text
<verb>_<object>[_<qualifier>]
```

Apply the [public naming rules](../tool-conventions.md#naming-and-exposure)
to public schemas, configuration and references under the activating
owner's [acceptance](implementation-contract.md#bl-387-public-identifier-contract).

Before activation, the owner verifies complete public definitions with the
[pinned definition-quality gate](implementation-contract.md#bl-386-tool-definition-quality).
Bind an independently expected ordered catalog for the actual profile,
revision, backend and authorized variants. Check names, argument keys, result
fields and runtime admission together. A missing, unsupported or denied
variant cannot enter the advertised view through descriptive metadata or fall
outside the owner's budget and conformance checks.

`verb_object` is preferred over `object_verb` because the verb makes the requested action immediately unambiguous to an agent. Domain grouping is provided by deterministic catalog ordering and profile-specific exposure rather than by reversing public names.

### 2.1 Canonical verb semantics

| Verb | Meaning |
|---|---|
| `list` | Enumerate a bounded collection |
| `get` | Return structured state, metadata, or a single value |
| `read` | Return payload/content/stream data |
| `set` | Mutate structured state or configuration |
| `write` | Create, replace, or append payload content |
| `edit` | Apply a targeted delta to existing content |
| `create` | Create a new persistent object |
| `delete` | Remove an object |
| `copy` / `move` | Copy or move an existing object |
| `search` | Search a bounded data space |
| `compare` | Compare two current states |
| `query` | Filter/query history, log, or event data |
| `start` / `stop` / `restart` / `wait` | Lifecycle operations |
| `run` | Execute a bounded synchronous operation |
| `resolve` | Resolve a name or identity |
| `test` | Perform an active bounded probe |
| `verify` | Assert current state against expected state or integrity constraints |
| `compress` / `decompress` | Transform file content using a compression codec |

Additional rules:

- `path` means file **or** directory.
- `get` is not an alias for `read`: `get_path_info` returns metadata; `read_file` returns content.
- `set` is not an alias for `write`: `set_sysctl` changes structured configuration; `write_file` changes payload bytes.
- adapter names do not become MCP tool names;
- OS names do not appear in portable tool names unless the semantic object itself is platform-specific, for example `registry` or `sysctl`;
- ambiguous names such as `get_access_context` are prohibited;
- no redundant aliases are added merely for grouping.

### 2.2 Rejected redundant public tools

The target contract intentionally has no separate public:

- `get_directory` or `get_directories` — directory metadata remains `get_path_info`; directory contents remain `list_directory`;
- `get_directory_tree` — recursive traversal is `list_directory(recursive=true, ...)`;
- `list_directories` — use `list_directory(types=["directory"])`;
- `create_file` — use `write_file(mode="create_only")`;
- `replace_file` — use `write_file(mode="replace_only")`;
- `append_file` — use `write_file(mode="append")`;
- `read_binary_file` — use `read_file` with explicit content/range mode;
- adapter-branded aliases such as `ripgrep_search`, `7zip_extract`, `onedrive_pin`, `journalctl_query`, or `scm_start`.

## 3. Adapter and provider taxonomy

<a id="bl-220-adapter-selection"></a>

### Native adapter selection

Backlog applicability: BL-220.

Use the first option that meets the operation's semantics and effective policy
on the supported platform:

1. Go standard library and existing FlashGate abstractions.
2. A small platform-specific Go adapter behind the existing domain interface.
3. Direct OS APIs or a stable native interface such as procfs or sysfs.
4. An approved external native executable through the shared typed execution
   boundary, with evidence that the earlier options cannot meet the need.

Record portability, availability, maintenance, dependency cost, effective
security and runtime cost for the chosen path. A linked native library is a
platform dependency that needs its own review, including load-time trust and
distribution. It does not qualify as an approved executable or authorize
dynamic loading into the core. No new dependency is authorized by this policy.

Keep one domain implementation of policy-visible semantics and public results.
The application authorizes each call under the authenticated caller's profile,
root and capability before selecting a backend. Installation and discovery
grant no rights. The effective execution identity may differ from the caller
and must stay explicit in dispatch and audit. Use a fallback only when it can
honor the same authorization, semantics, limits and enforcement. A denial,
identity mismatch or missing required protection cannot trigger fallback.
Return a normalized unsupported or denied outcome when appropriate and keep
unavailable operations out of the effective advertised surface.

### 3.1 Core domain operation

Owns semantic behavior, policy inputs, result shape, limits, and domain errors. Core code remains independent of MCP/JSON-RPC and of a specific OS backend.

### 3.2 Platform adapter

Implements equivalent FlashGate semantics using OS-specific APIs or stable system interfaces. Examples: filesystem, process, Windows Event Log, journald, SCM, systemd, Registry, sysctl, ReadDirectoryChangesW, inotify, Cloud Files, Windows security descriptors, Linux xattr.

### 3.3 Native Tool adapter

Uses an explicitly approved external native binary behind a closed typed FlashGate contract. It never accepts raw command-line fragments or gains authority beyond the calling FlashGate capability. Examples: ripgrep, Git, 7-Zip/7zz, or a reviewed archive/codec utility.

Native Tool adapters use the same policy and Managed Process lifecycle as
typed commands. A server-owned definition selects the executable identity,
fixed operation and closed argument schema. The caller cannot select arbitrary
programs, options or working directories. Build separate argv values from
validated typed fields, handle option terminators and platform argument
encoding, and apply named-root/path policy to every path operand and the
working directory. Start directly under the effective identity with an
explicit minimal environment and safe handle/descriptor inheritance.

Prohibit shells, interpreters, scripts, implicit OS associations and raw CLI
fragments in Version 1.0 product execution. In particular, rejecting known
interpreter names alone is insufficient. Reject unapproved response files,
preprocessors, hooks, plugins, loaders, pagers, external diff, configuration,
helper processes and credential/network access, including defaults loaded
from the repository, user home or environment. A required helper needs an
explicit modeled policy and lifecycle under the same enforcement boundary.
Adapter diagnostics must never enter MCP stdout. Normalize errors and redact
executable paths, identities, raw backend errors and credentials from normal
client results.

Development, build, installation, smoke, validation and administrator scripts
may use interpreters outside the shipped runtime path. Installation scripts
can register a native image. Product requests and service lifecycles cannot
invoke such scripts to implement features.

### 3.4 Provider boundary

Larger optional systems that introduce their own credentials, remote access, process model, or complex dependency surface belong behind the future provider contract rather than inside the trusted core. Candidate families include SSH, HTTP/Web, Docker/Podman, package managers, desktop automation, cloud APIs, and databases.

The provider model must not become arbitrary DLL/SO/Go-plugin loading into the trusted FlashGate process. Built-in/static reviewed packages and isolated out-of-process providers are preferred; any in-process model requires an explicit later security decision and must never bypass roots, capabilities, principal binding, limits, execution identity, audit, or redaction.

## 4. Cross-cutting security and efficiency contract

### 4.1 Profile-specific exposure and platform disclosure

Bind each operation or variant to the exact current [capability IDs](../adr/capability-profiles.md#functional-capability-contract),
including all rights required by compound effects. Derive risk from those
definitions and the operation floor. Extend the executable revision, transport,
result and catalog bindings before enabling a new effective combination.
Availability, fallback, annotations and profile names supply no grants.

The normal/default portable profile exposes only tools permitted by the effective profile and capability set. Platform-sensitive tools such as Registry, sysctl, ADS, or xattr appear only when the corresponding platform-sensitive capability/profile is explicitly enabled.

OS/provider/adapter detail is minimized rather than treated as an authorization boundary:

- `get_system_info` returns only requested and allowed fields;
- provider name, adapter binary path/version/hash, raw reparse tags, native error codes, and backend identity are diagnostic/admin data unless needed by the operation contract;
- normal errors use normalized machine-readable categories such as `unsupported_capability`, never raw Win32/errno/backend text;
- FlashGate does not invent false cross-platform abstractions merely to hide the OS.

### 4.2 Enforcement truth

A requested policy is not considered enforced merely because it appears in configuration. Execution backends must expose the effective enforcement strength needed by policy evaluation, including equivalent states for:

- network: `denied`, `destination_allowlist`, `unrestricted`, `unsupported`;
- CPU: `hard`, `observed_only`, `unsupported`;
- memory: `hard`, `observed_only`, `unsupported`;
- process isolation: `hard`, `partial`, `unsupported`.

If a command definition requires stronger enforcement than the active backend can prove, execution fails closed. No silent best-effort downgrade is permitted.

### 4.3 Executable identity

Typed commands and Native Tool adapters may require policy-selectable executable identity evidence, including where available:

- canonical absolute path;
- reparse/path safety state;
- stable file identity;
- length/size;
- SHA-256;
- version metadata;
- publisher/code-signature identity;
- parent-path ownership/writability trust;
- post-start executable identity where the OS makes this reliable.

BL-137 selects the exact policy classes. Resolve from a controlled server-side
definition, verify parent trust and substitution resistance for the selected
class, and bind the evidence to the executable actually dispatched. Where a
prelaunch check alone leaves an executable replacement race, require an
OS-supported identity-bound launch or an equivalent proof. Post-start evidence
cannot undo an unsafe launch. A path allowlist provides location evidence.
Cryptographic identity requires independently trusted hash or signing evidence
as specified by the policy. Deny when the active platform cannot establish
the required identity or safe execution.

### 4.4 Resource bounds

Every expensive operation defines server maxima for the dimensions it can amplify: entries, depth, scanned bytes, read bytes, written bytes, expanded bytes, compression ratio, events, matches, output, runtime, concurrent work, temporary data, handles, and result TTL. Client-requested limits can only reduce, never increase, server caps.

Process-backed work also accounts for CPU/RAM, children and descendants,
network access, stdout and stderr separately, process startup, and inherited
handles. Reuse Operations for request cancellation, quotas and temporary state
and Managed Process for launch, termination, reaping, timeout and descendant
cleanup. Where hard enforcement is required, observed use and partial
isolation cannot satisfy it. Record effective strength for each dimension and
test unavailability and downgrade before advertising support.

An optional accelerator needs reproducible differential security and semantic
tests against the Go baseline, plus the applicable
[benchmark workspace and measurement gates](../testing.md#authoritative-benchmark-workspace-gate).
Include process startup in latency and account for CPU, memory, allocations,
copies, I/O, scanned data, output, wire/token costs and dependency overhead as
applicable. Compare deterministic results and errors, including adverse
inputs, cancellation and the fallback case. Activate the accelerator only
within the proved policy and semantic envelope.

### 4.5 Stateful handles

Watch handles, process handles, jobs, cursors, result resources and caches
use the [retained-state contract](implementation-contract.md#bl-239-execution-context-state-binding).
Each owner declares immutable origin scope, applicable operands and bounds,
ownership, lifetime, current action rights and native proof. Recheck a
buffered result at release and an effect at its native admission boundary.
Prove compatible same-host principal reuse and distinguish lease closure,
revocation, actual host loss and backend or object incompatibility.

### 4.6 Content identity, cache, and consumer independence

Content hashes/fingerprints/snapshot identifiers are evidence about observed state, not bearer capabilities. Every externally visible read/verify/conditional result still passes current authorization and root/path policy. Optional server-side identity/content caches are bounded, context-partitioned, safely invalidated, and semantically transparent when absent; a request for fresh/strong proof cannot be satisfied solely by a reusable cached proof when its contract requires current state to be re-evaluated.

Public FlashGate contracts and guidance remain consumer-independent. They have no organization-specific task or infrastructure, private control-plane, machine-local workflow, or particular agent-product prerequisite. A consumer may layer its own workflow or manifest policy over generic FlashGate primitives without transferring that policy into the product.

## 5. Version 1.0 filesystem and discovery corrections

<a id="51-named-root-discovery--bl-352"></a>

### 5.1 Named-root discovery

Backlog applicability: BL-352.

Public tools:

- `list_roots`
- `get_root_info`

Purpose: let an agent discover root IDs and the bounded properties it needs without depending on deprecated MCP Roots or on absolute host paths.

Standard fields are the exact root ID, optional administrator-published
title, effective read and write availability, and applicable capability IDs.
`get_root_info` advertises the caller's available groups and projects only
requested, applicable fields in `limits`, `file_types`, and `link_policy`.
`list_roots` uses exclusive, stateless ID pagination and returns only the
standard fields. Host paths, exclusions, policy identity, and backend details
are private. The [tool reference](../tools.md#named-root-discovery) defines
the public result.

<a id="52-path-metadata--bl-043-bl-345-bl-351-bl-359"></a>

### 5.2 Path metadata

Backlog applicability: BL-043, BL-345, BL-351, BL-359.

`get_path_info` remains the single path-metadata query owner. Field selection prevents the baseline call from becoming a large platform dump.

Field groups may include:

- portable basics: exists, type, name, size, modified time, portable permission summary;
- `storage`: `compression_supported`, `compression_enabled`, `compression_inherited_default`, `encryption_supported`, `encryption_enabled`, `encryption_inherited_default`, sparse state, logical/allocated size where reliable;
- `availability`: cloud-backed/placeholder state, local/partial/online-only state, pin state, in-sync state, safe provider-independent byte counters;
- `identity`: bounded stable file identity where policy permits;
- `link`: symlink/reparse classification without unnecessary target/host disclosure;
- `security`: normalized security summary where authorized.

<a id="53-directory-listing--bl-037bl-040-bl-049"></a>

### 5.3 Directory listing

Backlog applicability: BL-037–BL-040, BL-049.

`list_directory` owns both shallow and recursive directory enumeration. Target options include:

- `root_id`, `path`;
- `recursive=false`;
- `max_depth` when recursive;
- `types` such as file/directory;
- bounded name/filter rules;
- `fields`;
- deterministic sort;
- `cursor` and `limit`.

Recursive output should prefer flat root-relative entries that can be paged deterministically instead of an unbounded deeply nested JSON tree.

<a id="54-file-write-modes--bl-050bl-055-bl-063"></a>

### Planned lossless native name references

[BL-394](implementation-contract.md#bl-394-lossless-native-filesystem-references)
owns the future reference representation for existing rooted filesystem
operations. Listing and stat can provide a reusable reference once the
selected design passes admission and conformance. The typed read, write,
copy, move and delete paths bind each supplied reference back to its
authorized native operand. Ordinary Unicode paths and calls retain their
current contract. Search, batch, pagination, archive, watch and resource
owners verify their own lookup, retention and delivery before using the
representation. Activation requires exact schemas, effective definitions
and complete frame coverage for the enabled revisions and profiles.

### 5.4 File write modes

Backlog applicability: BL-050–BL-055, BL-063.

`write_file` owns complete-content writes and append behavior. Canonical modes are:

- `create_only`;
- `replace_only`;
- `upsert`;
- `append`.

Atomic replacement and conditional preconditions remain explicit options where supported. `edit_file` remains the targeted-delta operation with exact range/match contracts, expected-match-count checks, and dry-run support.

<a id="55-compare-and-verify--bl-346-version-10"></a>

### 5.5 Compare and verify (Version 1.0)

Backlog applicability: BL-346.

Public tools:

- `compare_paths`
- `verify_paths`

`compare_paths` supports file↔file and directory↔directory. File↔directory produces an explicit type mismatch. Candidate options include:

- `mode=auto|metadata|content|text`;
- `recursive` and `max_depth`;
- include/exclude filters with an explicit filtered marker;
- bounded diff-entry and diff-byte limits;
- cursor/paging for large difference sets.

The implementation uses the cheapest safe equality proof first and reuses the canonical hashing/tree primitives; it does not create a second hash engine.

`verify_paths` checks one or more paths against a supplied expected state. Supported expectations include, where applicable:

- exists/absent;
- type;
- size;
- modified time;
- SHA-256/content fingerprint;
- deterministic tree fingerprint/inventory;
- entry count;
- selected metadata expectations.

The input may contain one or many expected-state records so a caller can
verify a manifest-like path set in one bounded request. All consumers use
the same path-verification API. The default response
contains one compact item result per submitted record in input order, the
[four-state aggregate status](implementation-contract.md#authorization-units-and-verification-outcomes),
the `verified` boolean and compact checked, mismatch and indeterminate
counts. Additional bounded mismatch details are optional. A statement that
something changed requires a supplied or server-owned baseline.

An explicit fresh/strong verification mode re-evaluates the current metadata and, where required by the requested proof, current content/hash evidence instead of accepting a reusable cached result as the proof. Ordinary `auto` verification may reuse safe lower-cost evidence when the semantics remain equivalent. Content identities never authorize access.

For cloud/local-only content, `unknown`/`indeterminate` must not be silently converted to `different` when equality cannot be proven without forbidden hydration.

## 6. Version 1.0 search and execution corrections

<a id="61-search--bl-068bl-083"></a>

### 6.1 Search

Backlog applicability: BL-068–BL-083.

Canonical public tools:

- `search_paths` — path/name/metadata search;
- `search_text` — literal/regular-expression content search.

Pure Go is the normative portable baseline (`BL-082`). The optional ripgrep adapter (`BL-081`) is cross-platform and may accelerate `search_text` only when security, semantics, deterministic result requirements, and benchmark evidence permit it. It never creates a public `ripgrep_*` tool. Raw ripgrep options, preprocessors, and helper-spawning archive search are outside the adapter contract unless separately modeled and approved.

<a id="62-managed-process-and-typed-commands--bl-119bl-152-bl-353"></a>

### 6.2 Managed process and typed commands

Backlog applicability: BL-119–BL-152, BL-353.

`start_process(command_id, typed_args)` and `run_command(command_id, typed_args)` use the same Managed Process / Typed Command engine. `run_command` is only the synchronous wrapper; FlashGate has no second arbitrary execution engine.

The [staged activation contract](implementation-contract.md#managed-process-activation)
keeps the foundation work non-launching. BL-151 owns productive native launch and
activation of the dependent managed-child routes. Those routes
remain unavailable to direct calls and absent from the effective catalog
until the applicable controls and activation evidence pass.

Public command discovery:

- `list_commands`
- `get_command_info`

Only commands available to the effective profile/capability context are exposed. Discovery returns compact typed argument/limit information and does not reveal absolute executable paths or adapter identity by default.

<a id="63-system-information--bl-153bl-158"></a>

### 6.3 System information

Backlog applicability: BL-062 and BL-153–BL-158.

The canonical planned public name is `get_system_info`, not `system_info`. Related V1 candidates remain `get_disk_usage` and `get_environment_info` with strict field allowlists/redaction.

`BL-158` owns release-unassigned network observation/probe planning and must separate:

- `network.observe`;
- `network.probe`;
- command egress policy, which remains part of typed execution.

Candidate tools:

- `get_network_info`;
- `list_network_connections`;
- `resolve_host`;
- `test_tcp_connection`.

Network probes use explicit policy rather than generic outbound authority. The policy must support bounded host/exact-name or suffix allowlists, port allowlists, and explicit treatment of loopback, private, link-local, multicast, unspecified, and other non-public destination classes. DNS names are resolved under policy and the actual address used for connection is validated again so rebinding or multi-answer resolution cannot bypass destination rules. Timeouts, attempted addresses, returned fields, and diagnostic text stay small and bounded. There is no generic HTTP client in the core. ICMP/ping is not a baseline requirement unless a later native/security decision justifies it.

## Release-unassigned cross-root filesystem operations

Backlog applicability: BL-376, with optional successor variants under BL-058
and BL-060 and integrated policy tests under BL-161.

The current `copy_path` and `move_path` require matching root IDs. The
[planned BL-376 contract](implementation-contract.md#bl-376-explicit-cross-root-verified-file-copy)
extends the existing `copy_path` for a single regular file. The server must
explicitly allow copy in the requested direction. Require the effective
caller, profile, risk and functional checks, with `files.read` for the
source and `files.write` for the destination under their respective roots.
Both operands retain their native path and policy checks.

Reuse the filesystem copy engine for bounded local byte streaming, staging
and create-only publication on the destination filesystem, and independent
destination verification. Return a bounded typed receipt that distinguishes
source stability, verification and partial or uncertain effects. File
content stays in the filesystem domain. Extend the applicable BL-205/214/215
success, failure, authorization and budget evidence before activation.

A separate directed grant is required for a cross-root move. BL-058 owns
its verified-adoption and source-deletion contract. BL-060 owns traversal
and partial-result semantics for directory variants. Existing acceptance
under those owners continues independently. Cloud hydration, user-host
execution and provider synchronization retain their own adapter boundaries.

<a id="7-cloud-backed-and-placeholder-paths--bl-345"></a>

## 7. Cloud-backed and placeholder paths

Backlog applicability: BL-345.

The model is vendor-neutral. OneDrive is a required Windows validation case, not a FlashGate dependency or a public tool prefix.

### 7.1 Reparse classification

Do not model all Windows reparse points as one security class. Internal classification must distinguish at least equivalent states for:

- normal;
- name-surrogate/link-like;
- cloud placeholder;
- other known reparse;
- unknown reparse.

A cloud placeholder is not automatically a path escape. Unknown/unsafe semantics fail closed. Reparse policy and content-materialization policy are separate decisions.

### 7.2 Root backing and materialization policy

Roots may be classified internally as local, cloud-sync, network, or unknown where this can be determined safely.

Per-root/profile content materialization policy:

```text
local_only
allow_hydration
```

Default is `local_only`. A metadata operation may inspect a placeholder without downloading content. A content operation that needs unavailable bytes under `local_only` returns a safe `content_not_local`/equivalent category instead of causing implicit network I/O.

When hydration is allowed, FlashGate enforces server-side maxima for hydrated files, bytes, duration, and concurrent work.

### 7.3 Sync-backed mutations

Per-root policy:

```text
sync_backed_mutation = deny | allow
```

A local write inside a sync root may later propagate externally. FlashGate may report local write completion and that external synchronization is possible; it must never claim cloud synchronization completion unless a future explicit provider contract can prove it.

### 7.4 Availability mutation

Release-unassigned candidate public tool:

- `set_path_availability`

Provider-neutral semantic states may include `always_local`, `automatic`, and `online_only` only when the platform adapter can truthfully implement them. No `onedrive_*` public aliases.

### 7.5 Compare/verify/watch behavior

- `compare_paths` and `verify_paths` can return incomplete/indeterminate when local-only policy prevents content proof;
- `start_path_watch` events never hydrate content;
- sync-origin classification is emitted only when FlashGate can actually prove it;
- provider identity remains diagnostic/admin data by default.

When explicitly requested through `get_path_info(fields=["availability"])`, normalized fields may include `content_state`, `pin_state`, `in_sync`, `on_disk_size`, `validated_size`, `modified_not_synced_size`, `recall_on_open`, and `recall_on_data_access` where the platform can determine them reliably. Unsupported/unknown values remain explicit rather than inferred. Provider name/version, raw reparse tags, native identifiers, and adapter details remain diagnostic/admin data by default.

Windows Cloud Files/CFAPI is an internal Platform Adapter for this domain.

<a id="8-filesystem-watch--bl-347"></a>

## 8. Filesystem watch

Backlog applicability: BL-347.

Canonical public family:

- `start_path_watch`
- `read_path_watch_events`
- `stop_path_watch`

The watched target may be one file or a directory. The watch handle is opaque and context-bound. Required controls include:

- root confinement;
- recursive flag and event-type filtering;
- TTL;
- bounded queue;
- debounce/coalescing;
- monotonically useful sequence/cursor semantics;
- overflow marker and explicit resync requirement;
- global/per-principal watch limits;
- cancellation/cleanup/service-restart behavior;
- no file content in events by default.

Expected internal adapters: Windows ReadDirectoryChangesW-class implementation and Linux inotify-class implementation. `watch` alone and `watch_paths` are rejected as public names because FlashGate can later watch other domains.

<a id="9-archives--bl-348"></a>

## 9. Archives

Backlog applicability: BL-348.

Archive is a format-neutral domain with the public family:

- `list_archive_formats`
- `get_archive_info`
- `list_archive_entries`
- `read_archive_entry`
- `verify_archive`
- `create_archive`
- `extract_archive`

A format advertises the operations it actually supports; FlashGate does not assume every format can be created and extracted.

Candidate format coverage is capability-based rather than a promise that every backend implements every item:

- ZIP/ZIP64 — inspect/list/read/verify/create/extract where the selected built-in/adapter path supports it;
- TAR — inspect/list/read/verify/create/extract;
- TAR.GZ/TGZ and TAR.BZ2 — composed archive+compression support where available;
- TAR.XZ and TAR.ZST — optional codec/Native Tool adapter support;
- 7z — optional adapter, operation set advertised at runtime;
- RAR — primarily inspect/list/read/verify/extract; creation is not assumed;
- CPIO — optional adapter when justified;
- ISO and WIM — inspection/read-only candidates only when a safe bounded implementation is justified.

`list_archive_formats` reports the actual operation matrix for the active build/profile/adapters; unsupported operations are never guessed from a filename extension.

Security requirements for **every** archive backend:

- sources and destination are confined to allowed Named Roots;
- reject absolute-path and `..` escapes;
- reject or explicitly policy-gate symlinks, junctions, reparse points, device nodes, FIFOs, and other special types;
- Windows reserved names, ADS syntax, case collisions, and duplicate entries are handled deterministically;
- bounded entry count, per-entry expanded size, total expanded size, nesting depth, runtime, and compression ratio;
- explicit overwrite/conflict strategy;
- no self-extracting payload execution;
- no raw backend arguments;
- controlled staging and post-extraction realpath/identity validation where required;
- archive passwords/keys are not exposed as unsafe external-tool command-line arguments;
- partial failure leaves deterministic residue/cleanup semantics.

Prefer built-in Go and OS paths. Optional 7-Zip/7zz or bsdtar executables may
extend supported formats after the [Native Tool acceptance](#bl-220-native-tools)
passes. A linked libarchive integration needs separate dependency, loading
and distribution approval.

## 10. Content compression vs transparent path compression

FlashGate distinguishes three concepts:

1. **Archive** — multiple objects in a container, for example ZIP or TAR.
2. **Content compression** — transform a file's bytes into a compressed representation, for example GZIP or Zstandard.
3. **Transparent filesystem/path compression** — the logical file/directory remains the same object while the filesystem stores it compressed.

<a id="101-content-compression--bl-354"></a>

### 10.1 Content compression

Backlog applicability: BL-354.

Public tools:

- `list_compression_formats`
- `compress_file`
- `decompress_file`

The codec interface plans support for the useful portable format set, subject to implementation evidence:

- DEFLATE;
- GZIP;
- ZLIB;
- BZIP2;
- XZ/LZMA;
- Zstandard;
- LZ4;
- Brotli.

Go standard-library support is used first. Optional codec/native adapters are allowed only through the common bounded typed contract. Compression levels are semantic presets or bounded enums, not raw backend flags.

<a id="102-transparent-path-compressionencryption--bl-351"></a>

### 10.2 Transparent path compression and encryption

Backlog applicability: BL-351.

Query state through `get_path_info(fields=["storage"])`; there is no separate `get_path_storage_info`. Where reliably supported, normalized requested storage fields may include `compression_supported`, `compression_enabled`, `compression_inherited_default`, `encryption_supported`, `encryption_enabled`, `encryption_inherited_default`, sparse state, logical size, and allocated/physical size. An inherited default describes directory/child behavior, not the enabled state of the current path. Unknown/unsupported fields are explicit and do not fabricate cross-filesystem equivalence.

Canonical mutation:

- `set_path_compression`

For directories, `recursive=false` changes the directory's default/inheritance behavior where the platform supports it and does not silently rewrite existing descendants. `recursive=true` explicitly requests bounded descendant mutation and returns counts/counters.

Separate high-risk mutation:

- `set_path_encryption`

Compression and encryption are independent operations. FlashGate does not silently decompress to encrypt or decrypt to compress; conflicting states return an explicit error/decision result. Volume/partition compression or encryption administration is outside this owner.

<a id="11-platform-configuration--bl-349-and-bl-355"></a>

## 11. Platform configuration

Backlog applicability: BL-349, BL-355.

Registry and sysctl are not artificially mapped to one generic settings store.

<a id="111-read-only-platform-configuration--bl-349"></a>

### 11.1 Read-only platform configuration

Backlog applicability: BL-349.

Windows candidates:

- `list_registry_keys`
- `list_registry_values`
- `get_registry_value`

Linux candidates:

- `list_sysctls`
- `get_sysctl`

These tools are absent from portable/default profiles unless an explicit platform-sensitive capability is enabled. Registry access is constrained to configured key roots/namespaces. sysctl access is constrained to an allowlisted key set/namespace. xattr does not belong to this owner.

<a id="112-platform-configuration-mutation--bl-355"></a>

### 11.2 Platform configuration mutation

Backlog applicability: BL-355.

Windows candidates:

- `create_registry_key`
- `set_registry_value`
- `delete_registry_value`
- `delete_registry_key`

Linux candidate:

- `set_sysctl`

Mutation is separate high-risk work with explicit capability, allowlist, audit, negative tests, and no general Registry editor/sysctl browser.

<a id="12-system-logs--bl-356"></a>

## 12. System logs

Backlog applicability: BL-356.

Public tools:

- `list_system_log_sources`
- `query_system_logs`

Internal adapters:

- Windows Event Log API;
- Linux journald.

The query contract uses bounded time range, source/provider/unit, severity/event ID, field selection, cursor, and limit. Default output is compact and does not render large full event payloads unless requested and within budget.

<a id="13-os-service-observationcontrol--bl-357"></a>

## 13. OS service observation and control

Backlog applicability: BL-357.

This domain controls **other operating-system services** and is separate from FlashGate's own SCM/systemd host lifecycle.

Public tools:

- `list_services`
- `get_service_info`
- `start_service`
- `stop_service`
- `restart_service`

Internal adapters: Windows SCM and Linux systemd. Observation and mutation have separate capabilities; service control is high-risk and requires explicit activation/audit.

<a id="14-scheduled-jobstimers--bl-358"></a>

## 14. Scheduled jobs and timers

Backlog applicability: BL-358.

Public tools:

- `list_scheduled_jobs`
- `get_scheduled_job_info`
- `create_scheduled_job`
- `update_scheduled_job`
- `delete_scheduled_job`
- `enable_scheduled_job`
- `disable_scheduled_job`
- `run_scheduled_job`

Internal adapters: Windows Task Scheduler and Linux systemd timers. Cron may be evaluated as an optional limited adapter; it is not the portable baseline. Creation/update/delete/run are high-risk because they can create persistence or execute later without the initiating MCP session.

<a id="15-path-security-and-extended-metadata--bl-359"></a>

## 15. Path security and extended metadata

Backlog applicability: BL-359.

Portable security surface:

- `get_path_security`
- `set_path_security` (high-risk)

Windows Alternate Data Streams:

- `list_file_streams`
- `read_file_stream`
- `write_file_stream`
- `delete_file_stream`

Linux extended attributes:

- `list_extended_attributes`
- `read_extended_attribute`
- `write_extended_attribute`
- `delete_extended_attribute`

ADS and xattr are not described as semantically identical. Platform-sensitive profile/disclosure rules apply. Security mutations require explicit capability and must preserve root/identity/audit boundaries.

<a id="16-git-first-party-native-tool-adapter--bl-360"></a>

## 16. Git first-party Native Tool adapter

Backlog applicability: BL-360.

Initial scope is read-only and local:

- `get_git_status`
- `get_git_diff`
- `list_git_branches`
- `list_git_commits`
- `get_git_commit`
- `get_git_blame`

The repository must be within an authorized Named Root. The adapter must disable or reject hooks, arbitrary `-c`, external diff/pager, raw CLI options, uncontrolled environment, and implicit remote/credential activity. Remote fetch/push/pull is not part of this owner. Git binary identity is governed by the shared executable-identity contract.

<a id="17-audit-integrity-and-query--bl-166-bl-361"></a>

## 17. Audit integrity and query

Backlog applicability: BL-166, BL-361.

`BL-166` remains the Version 1.0 owner for bounded structured audit events, immutable event/correlation IDs, rotation, retention, disk-full/backpressure behavior, redaction, and log-injection protection.

Every applicable adapter binds its own decision, native effect or protected
release, admitted field projection, and outcome to the
[BL-166 consumer contract](implementation-contract.md#bl-166-structured-audit-and-correlation).
Reusing an originating trace never carries forward its authorization. A new
adapter proves its audit and protected namespace behavior on its real backend.

The optional integrity mode is explicit:

```text
audit_integrity = none | hash_chain
```

`none` preserves the base audit lifecycle without chain evidence. `hash_chain` adds the integrity evidence described below without changing authorization or making the audit store immutable.

Release-unassigned candidates:

- `get_audit_status`
- `query_audit_events`
- `verify_audit_integrity`

Optional hash-chain evidence may include sequence, previous-event hash, event hash, and rotation-link hash. It is documented as tamper evidence/defense in depth, not as protection against a fully privileged local attacker who can replace all audit storage.

<a id="18-user-session-capabilities--bl-362"></a>

## 18. User-session capabilities

Backlog applicability: BL-362.

These tools are only available through a valid user-session backend and are not simulated through a system service account:

- `list_clipboard_formats`
- `read_clipboard`
- `write_clipboard`
- `clear_clipboard`
- `send_desktop_notification`

Clipboard/notification permissions, payload types, size limits, and session identity require explicit platform/user-session contracts. Broad UI automation, screenshots, accessibility input, and desktop control remain provider/future-architecture work rather than this owner.

<a id="19-portable-public-agent-skill--bl-350"></a>

## 19. Portable public agent skill

Backlog applicability: BL-350.

Publish exactly one canonical optional FlashGate skill rather than separate cache/file/search/process skills. The skill has a small always-loaded decision core and progressively loaded capability references, for example filesystem, identity-and-verification, search, process/execution, platform-storage, and efficiency recipes. This grouping is an authoring/layout choice, not a new public API taxonomy.

The core teaches portable strategy: prefer batch calls over repeated scalars; request only needed fields/ranges/pages; verify known identities before rereading unchanged payload; use conditional/not-modified retrieval only when the active server advertises it; use resource handles for large results; understand roots/profiles/capabilities and annotation-vs-authorization; distinguish synchronous work from jobs; and perform protocol/feature discovery with graceful fallback.

The skill explains how to choose tools but does not duplicate their schemas or become the API authority. It reuses `BL-216` compact server instructions without treating them as the full skill. It never becomes an authorization mechanism.

The skill and its examples are consumer-independent: no organization-specific identifiers or paths, private workflow or control-plane prerequisites, or assumed agent product. Consumer policies may compose FlashGate externally; the skill grants no authorization.

FlashGate embeds the canonical source and its references in the executable
and exposes explicit offline management through the local CLI. Example
selection follows the installed release, actual MCP revision, authorized
effective catalog and current public identifiers. [The BL-350 implementation
contract](implementation-contract.md#bl-350-agent-skill-and-offline-management)
defines the content and delivery acceptance. Skills over MCP is separate
future work that reuses the same source.

## 20. Public tool inventory by target

Each row assigns the first public implementation owner. Later retrofit owners
inherit the same [catalog acceptance](implementation-contract.md#bl-215-catalog-and-entry-budget-binding)
for the existing names they change. For example, BL-043 changes path metadata,
BL-037–040/049 change directory listing, and BL-052/053/055/063 change file writes.
First implementation, first productive activation and material changes each
carry the [BL-159 authorization acceptance](implementation-contract.md#bl-159-central-authorization)
for their actual operation variants, effects and delivery routes.

`IMPLEMENTED` means present in the current registry where authorized.
`PLANNED` means an accepted name with no executable measurement.
`CANDIDATE` means a planned, decision-gated surface with no executable
measurement or activation. The milestone is independent of execution status.

An owner cell with `/ activation BL-151` retains the first implementation
owner and identifies the separate owner of productive availability. A
completed foundation can therefore retain a planned surface. The activation
owner is responsible for changing the surface state after acceptance.

A transport with independent activation appends `/ <transport> <owner> <state>`
to the milestone and state cell of the existing tool row. The additional route
retains the public name and qualifies its own owner and BL-323 proof. For
diagnostic acceptance, prefix the backlog's `Diagnostic workloads:` list with
`transport` and identify each exact route as `<transport>/<public_name>:<fixture>`.
Each implemented transport route requires
only its declared workloads. A planned route retains its identity for future
proof and does not require execution evidence. Mark an additional transport
implemented only after the underlying public tool is implemented.

**Exposure and budget classes.** R is safe-read eligible, including in broader
authorized catalogs. F is standard filesystem eligible. O requires an
explicit opt-in composition. The capabilities below describe eligibility.
The profile and policy owners define their final IDs and decide effective
registration. Each class follows the
[whole-catalog composition rule](efficiency.md#tool-catalog-and-initialization-budgets).
Windows and Linux are the intended platforms unless the row specifies a
narrower gate. All planned platform availability remains subject to proof.

<!-- public-tool-inventory:v1 -->

| Family | Public names | Owner | Milestone / state | Eligible capability / class | Adapter acceptance |
|---|---|---|---|---|---|
| Named-root discovery | `list_roots`, `get_root_info` | BL-352 | 1.0 / IMPLEMENTED | Named-root read / R, F | [Acceptance](#bl-220-context-and-policy) |
| Runtime diagnostics | `run_check` | BL-388 | Unassigned / PLANNED / streamable-http BL-391 PLANNED | Authorized passive diagnostics / R | [Acceptance](#bl-220-host-and-transport) |
| Runtime diagnostics | `run_active_check` | BL-389 | Unassigned / PLANNED / streamable-http BL-391 PLANNED | Explicitly admitted probe / O | [Acceptance](#bl-220-host-and-transport) |
| Root and command discovery | `list_commands`, `get_command_info` | BL-353 | 1.0 / PLANNED | Authorized typed-command discovery / O | [Acceptance](#bl-220-managed-execution) |
| Path/filesystem | `get_path_info` | BL-002 | 1.0 / IMPLEMENTED | Filesystem read / R | — |
| Path/filesystem | `copy_path`, `move_path`, `delete_path` | BL-002 | 1.0 / IMPLEMENTED | Filesystem write / F | — |
| Path/filesystem | `get_paths_info` | BL-047 | 1.0 / PLANNED | Filesystem read / F | [Acceptance](#bl-220-filesystem) |
| Path/filesystem | `hash_paths` | BL-048 | 1.0 / PLANNED | Filesystem read / F | [Acceptance](#bl-220-filesystem) |
| Path/filesystem | `compare_paths`, `verify_paths` | BL-346 | 1.0 / PLANNED | Filesystem read / F | [Acceptance](#bl-220-filesystem) |
| Path/filesystem | `apply_filesystem_plan` | BL-056 | 1.0 / PLANNED | Bounded filesystem plan and operation-specific permissions / F | [Acceptance](#bl-220-filesystem) |
| Path/filesystem | `get_path_security`, `set_path_security` | BL-359 | Unassigned / PLANNED | Separate security inspection and high-risk mutation / O | [Acceptance](#bl-220-system-and-platform) |
| Directory | `list_directory` | BL-002 | 1.0 / IMPLEMENTED | Filesystem read / R | — |
| Directory | `create_directory` | BL-002 | 1.0 / IMPLEMENTED | Filesystem write / F | — |
| Directory | `get_directory_size` | BL-061 | 1.0 / PLANNED | Filesystem read / F | [Acceptance](#bl-220-filesystem) |
| File | `read_file` | BL-002 | 1.0 / IMPLEMENTED | Filesystem read / R | — |
| File | `write_file` | BL-002 | 1.0 / IMPLEMENTED | Filesystem write / F | — |
| File | `read_files` | BL-046 | 1.0 / PLANNED | Filesystem read / F | [Acceptance](#bl-220-filesystem) |
| File | `edit_file` | BL-050 | 1.0 / PLANNED | Filesystem write / F | [Acceptance](#bl-220-filesystem) |
| Search | `search_paths` | BL-069 | 1.0 / PLANNED | Root-scoped search / O | [Acceptance](#bl-220-search) |
| Search | `search_text` | BL-072 | 1.0 / PLANNED | Root-scoped content search / O | [Acceptance](#bl-220-search) |
| Path watch | `start_path_watch`, `read_path_watch_events`, `stop_path_watch` | BL-347 | Unassigned / PLANNED | Root-confined watch and handle ownership / O | [Acceptance](#bl-220-system-and-platform) |
| Archive | `list_archive_formats`, `get_archive_info`, `list_archive_entries`, `read_archive_entry`, `verify_archive`, `create_archive`, `extract_archive` | BL-348 | Unassigned / PLANNED | Format and operation capability, including destination write for mutations / O | [Acceptance](#bl-220-native-tools) |
| Content compression | `list_compression_formats`, `compress_file`, `decompress_file` | BL-354 | Unassigned / PLANNED | Codec capability and operation-specific read/write / O | [Acceptance](#bl-220-native-tools) |
| Storage/path attributes | `set_path_compression`, `set_path_encryption` | BL-351 | Unassigned / PLANNED | Filesystem support and explicit mutation, with separate high-risk encryption / O | [Acceptance](#bl-220-system-and-platform) |
| Storage/path attributes | `set_path_availability` | BL-345 | Unassigned / CANDIDATE | Cloud availability mutation with proven platform/provider support / O | [Acceptance](#bl-220-system-and-platform) |
| Process observation | `list_processes` | BL-114 | 1.0 / PLANNED | Process observation / O | [Acceptance](#bl-220-managed-execution) |
| Process observation | `get_process_info` | BL-116 | 1.0 / PLANNED | Process observation / O | [Acceptance](#bl-220-managed-execution) |
| Process observation | `get_process_tree` | BL-117 | 1.0 / PLANNED | Process observation / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `start_process` | BL-122 / activation BL-151 | 1.0 / PLANNED | Managed process and typed allowlist / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `wait_process` | BL-123 / activation BL-151 | 1.0 / PLANNED | Managed process and handle ownership / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `read_process_output` | BL-124 / activation BL-151 | 1.0 / PLANNED | Managed process and handle ownership / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `stop_process` | BL-126 / activation BL-151 | 1.0 / PLANNED | Managed process and handle ownership / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `write_process_input` | BL-128 | Unassigned / CANDIDATE | Explicit process input policy and handle ownership / O | [Acceptance](#bl-220-managed-execution) |
| Managed process | `stop_external_process` | BL-127 | Unassigned / CANDIDATE | High-risk external PID control / O | [Acceptance](#bl-220-managed-execution) |
| Typed execution | `run_command` | BL-143 | 1.0 / PLANNED | Typed command execution over managed process / O | [Acceptance](#bl-220-managed-execution) |
| System | `get_system_info` | BL-153 | 1.0 / PLANNED | Allowlisted system read / O | [Acceptance](#bl-220-system-and-platform) |
| System | `get_disk_usage` | BL-154 | 1.0 / PLANNED | Authorized root-scoped capacity from BL-062 / O | [Acceptance](#bl-220-system-and-platform) |
| System | `get_environment_info` | BL-155 | 1.0 / PLANNED | Allowlisted and redacted system read / O | [Acceptance](#bl-220-system-and-platform) |
| Network | `get_network_info`, `list_network_connections` | BL-158 | Unassigned / CANDIDATE | Network observation / O | [Acceptance](#bl-220-system-and-platform) |
| Network | `resolve_host`, `test_tcp_connection` | BL-158 | Unassigned / CANDIDATE | Explicit bounded network probe / O | [Acceptance](#bl-220-system-and-platform) |
| System logs | `list_system_log_sources`, `query_system_logs` | BL-356 | Unassigned / PLANNED | Bounded log read with Event Log or journald / O | [Acceptance](#bl-220-system-and-platform) |
| Services | `list_services`, `get_service_info`, `start_service`, `stop_service`, `restart_service` | BL-357 | Unassigned / PLANNED | Separate service observation and high-risk control with SCM or systemd / O | [Acceptance](#bl-220-system-and-platform) |
| Scheduled jobs | `list_scheduled_jobs`, `get_scheduled_job_info`, `create_scheduled_job`, `update_scheduled_job`, `delete_scheduled_job`, `enable_scheduled_job`, `disable_scheduled_job`, `run_scheduled_job` | BL-358 | Unassigned / PLANNED | Separate schedule observation and persistence/control with Task Scheduler or systemd timers / O | [Acceptance](#bl-220-system-and-platform) |
| Windows Registry | `list_registry_keys`, `list_registry_values`, `get_registry_value` | BL-349 | Unassigned / PLANNED | Windows allowlisted Registry read / O | [Acceptance](#bl-220-system-and-platform) |
| Windows Registry | `create_registry_key`, `set_registry_value`, `delete_registry_value`, `delete_registry_key` | BL-355 | Unassigned / PLANNED | Windows high-risk allowlisted Registry mutation / O | [Acceptance](#bl-220-system-and-platform) |
| Linux sysctl | `list_sysctls`, `get_sysctl` | BL-349 | Unassigned / PLANNED | Linux allowlisted sysctl read / O | [Acceptance](#bl-220-system-and-platform) |
| Linux sysctl | `set_sysctl` | BL-355 | Unassigned / PLANNED | Linux high-risk allowlisted sysctl mutation / O | [Acceptance](#bl-220-system-and-platform) |
| Windows ADS | `list_file_streams`, `read_file_stream`, `write_file_stream`, `delete_file_stream` | BL-359 | Unassigned / PLANNED | Windows stream read/write with root and identity checks / O | [Acceptance](#bl-220-system-and-platform) |
| Linux xattr | `list_extended_attributes`, `read_extended_attribute`, `write_extended_attribute`, `delete_extended_attribute` | BL-359 | Unassigned / PLANNED | Linux attribute read/write with root and identity checks / O | [Acceptance](#bl-220-system-and-platform) |
| Git first-party Native Tool adapter | `get_git_status`, `get_git_diff`, `list_git_branches`, `list_git_commits`, `get_git_commit`, `get_git_blame` | BL-360 | Unassigned / PLANNED | Local authorized repository read and approved executable / O | [Acceptance](#bl-220-native-tools) |
| Audit administration | `get_audit_status`, `query_audit_events`, `verify_audit_integrity` | BL-361 | Unassigned / PLANNED | Administrative audit access / O | [Acceptance](#bl-220-system-and-platform) |
| User session | `list_clipboard_formats`, `read_clipboard`, `write_clipboard`, `clear_clipboard`, `send_desktop_notification` | BL-362 | Unassigned / PLANNED | Separate clipboard and notification permissions in a verified user session / O | [Acceptance](#bl-220-system-and-platform) |

<!-- /public-tool-inventory -->

Operations and Jobs (BL-084–099) provide internal lifecycle and storage.
BL-209–211 own MCP Tasks selection, mapping and fallback. Neither defines extra
public MCP tool names. Provider families such as SSH, HTTP/Web, containers,
desktop automation, cloud APIs and databases have no approved public names.
BL-181–188 must resolve provider contracts before any registration. A provider
that later proposes public tools supplies the same owner, milestone, platform,
capability and budget bindings as a built-in family.
Apply the same authorization acceptance to internal job dispatch, result
retrieval, alternate backends and callback-only paths. Record the owning BL
and operation or variant even when the public inventory gains no new name.

## 21. Internal adapter inventory

### Protocol adapters

- MCP `2025-11-25`
- MCP `2026-07-28`
- future exact revisions as explicit new entries

### Transport adapters

- STDIO uses the current Go transport. BL-224 retains it during runtime wiring.
- Windows Named Pipe (BL-226) and Unix Domain Socket (BL-227) bind OS peer identity.
- Streamable HTTP (BL-370) has a separate transport decision and
  connects directly to the shared Go core and BL-233 configuration.

[BL-373](implementation-contract.md#bl-373-authorized-mcp-configuration-management)
owns configuration management across explicitly authorized direct, proxy, and
service transports. The eventual HTTP adapter may expose the same core
operations only after its own activation gates and an explicit effective
catalog decision. Optional MCP Apps clients use the same authorized API.
Public tool names and schemas belong to BL-373's later implementation planning.

### Host adapters

- Windows SCM host (BL-230) and Linux systemd host (BL-231).
- Per-user host (BL-232), with process-root ownership and shutdown under BL-341.

### Execution backends

- Current process and service-account backends use BL-236 context and BL-237
  least-privilege service identity.
- User-worker contract (BL-238) and separately gated implementation (BL-240) use
  identity-bound native launch and supervised broker IPC.

### Platform adapters

- Windows/Linux filesystem through the existing Go filesystem and PathGuard
  interfaces. BL-102/107 own the root/link retrofit, with BL-066 native tests.
- Windows/Linux process APIs (BL-134) and execution isolation (BL-146/147).
- Windows ReadDirectoryChangesW-class / Linux inotify-class watch (BL-347).
- Windows/Linux system information (BL-062, BL-153–BL-157) and network (BL-158).
- Windows Event Log / Linux journald (BL-356).
- Windows SCM / Linux systemd service control of other services (BL-357).
- Windows Task Scheduler / Linux systemd timers (BL-358).
- Windows Registry / Linux sysctl (BL-349/355).
- Windows security descriptors/ACL / Unix permission/ACL and Windows ADS /
  Linux xattr (BL-359).
- Windows Cloud Files/placeholder adapter (BL-345) and platform storage
  attribute support (BL-351).

### Built-in capability components

- Pure Go search baseline (BL-082) and optional root-scoped index decision (BL-083).
- Hashing/fingerprints (BL-048) and path compare/verify (BL-346).
- ZIP/TAR and standard-library compression codecs (BL-348/354).

### Native Tool adapters

- ripgrep accelerator (BL-081).
- Git read-only adapter (BL-360).
- 7-Zip/7zz or bsdtar-class candidates (BL-348), with any linked libarchive
  integration subject to its own dependency and native library review.
- Optional native codec adapters (BL-354).

### Provider and module candidates

BL-181–188 own the separate contract for SSH, Web/API, containers, package
managers, desktop automation, cloud and databases. BL-169 owns the security
boundary. None is an approved core backend, public tool or plugin today.

<a id="bl-220-successor-acceptance"></a>

## Adapter successor acceptance

<!-- adapter-acceptance-contract:v1 -->

The BL-220 adapter selection decision establishes this acceptance contract.

**Required evidence**

- **authorization**: Require effective authorization before dispatch and deny fallback for unauthorized requests.
- **bounded-resources**: Prove bounded resource behavior for the actual operation and failure paths.
- **gated-activation**: Keep unproved routes disabled or return a safe denial before activation.
- **native-platform**: Exercise the actual native backend on each applicable platform.
- **protected-effects**: Deny protected reads, mutations and disclosure across direct and delegated effects.

Each canonical backlog row binds the applicable family below and its own
behavior. Each family's **Applicable owners** line records the scope of that
existing architecture contract. Use comma-separated BL IDs and inclusive
ranges. The public inventory records the required family for each planned
public surface. Keep these classifications consistent with the backlog's
acceptance links. The backlog owns task status, milestone and acceptance.
The owner may reuse the unchanged baseline source gate and fixtures.
The owner must add executable evidence for its own selection, policy,
platforms, negative cases and resource behavior before activation. Test
unavailable support, normalized failures, deterministic behavior and absence
of new authorization for all affected backend choices. The
[implementation binding](implementation-contract.md#bl-220-adapter-acceptance-binding)
specifies when to update these contracts and the source gate.

Apply the [BL-171 successor contract](implementation-contract.md#bl-171-annotation-independent-authorization)
when a new or materially changed adapter affects a declaration, representation,
backend, ingress or result delivery. Vary applicable descriptive metadata in
the adapter's permitted and denied fixtures and verify the selected backend,
native effects and protected outputs. The canonical adapter owner supplies the
evidence and extends the shared matrix before activation.

Every new or materially changed local filesystem consumer uses the
[BL-102 filesystem resource contract](implementation-contract.md#bl-102-filesystem-resource-contract)
through the registry, `internal/fs` and PathGuard. Apply it to local input,
output, staging, cleanup and delegated filesystem effects in each family.
Registry, sysctl, service and clipboard resources retain their own typed
addressing. A service's local file operands still use the filesystem boundary.

Screen each new or materially changed tool or adapter for actual direct and
indirect effects on the [protected configuration resource](../security.md#configuration-trust-and-protection).
The owning BL must prove that every applicable route denies protected
reads, mutations and disclosure across the real object, path and aliases.
Bind negatives to the actual native effect, helper and failure paths. Prove
coordination of internal operations and fail-closed behavior for detectable
drift. The accepted last-window namespace race requires an independent
adversarial OS actor and a native effect that cannot be checked atomically.
FlashGate-started helpers and adapters inherit the hard requirements.
Read-only routes also prove that results, retained data or derived fields
cannot disclose protected content. Content-independent observation retains
its normal policy.
An unproved route stays disabled or returns a safe denial. BL-374 owns
initial enforcement for current mutations. The successor owns its delta.

<a id="adapter-acceptance-filesystem"></a>
<a id="bl-220-filesystem"></a>

### Filesystem acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-036–BL-061, BL-063–BL-067, BL-346, BL-376

Use the named-root filesystem abstraction and PathGuard for every operand. Keep platform
identity, reparse and storage details behind that boundary. Test changed
operations against applicable path escapes, denied roots, races, partial
failure and local-only data. Exercise Windows/Linux native filesystem behavior
and bounded traversal, bytes, temporary state or result costs as applicable.
Do not delegate normal filesystem operations to OS commands.

Test the real protected operands of writes, replacements, moves and tree
mutations, including late alias exchanges and cleanup. Prove allowed
sibling operations remain available. Exercise protected source reads
through direct, batch, ranged, streamed, copy and compare/verify routes
where applicable. Test safe metadata and absence of digests or equality
oracles for the source.

For BL-376 and later cross-root variants, test both directions, each
operand's independent rights and path checks, safe behavior across volumes,
concurrent changes and the outcome of publication, verification and cleanup.
Bind each tested variant to its own server-configured operation grant. Test
the same-root baseline and retain cross-root denial for inactive variants.

<a id="adapter-acceptance-search"></a>
<a id="bl-220-search"></a>

### Search acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-068–BL-080, BL-082–BL-083

Use BL-082 as the portable reference and preserve the BL-102 root binding for
traversed and indexed paths. Prove
equivalent filters, encoding and regex semantics, ordering and pagination,
permission failures, scan limits and cancellation before enabling an
accelerator. Use Go where equivalence is unproved, subject to the shared
fallback rule. Keep index state within its authorized context and lifecycle.

Exclude protected objects before content scan, indexing and ignore-rule
reads. Prove aliases, snippets, match indicators and counters cannot reveal
their contents across accelerators, previews or continuations.

<a id="adapter-acceptance-operations"></a>
<a id="bl-220-operations"></a>

### Operations acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-084–BL-099, BL-164, BL-210–BL-211, BL-218, BL-254

Run cancellable bounded Go work in-process where identity and enforcement allow.
When work requires a subprocess, dispatch through the single managed launch
boundary. Preserve domain authorization and lifecycle ownership. Exercise
limit exhaustion, denial, timeout, cancellation, result expiry, shutdown and
cleanup for affected work and prove bounded queues and temporary resources.

<a id="adapter-acceptance-context-and-policy"></a>
<a id="bl-220-context-and-policy"></a>

### Context and policy acceptance

Backlog applicability: BL-220.

All consumers use the [shared resource contract](implementation-contract.md#bl-105-resource-limits).
Bind the effective root snapshot below MCP; declare FILE/WRITE/SCAN/RESULT/TEMP
applicability, units, aggregate budgets and reservations. Prove hard enforcement,
exact-boundary denial, cancellation and cleanup for the actual backend before
activation. Unsupported hard enforcement denies dispatch; configuration claims
and executable presence supply no authority. BL-151/152 implement productive
OS enforcement, and future owners implement their own additional consumers.

**Applicable owners** BL-100–BL-111, BL-159–BL-161, BL-165–BL-168, BL-170, BL-217, BL-236, BL-239, BL-256, BL-352, BL-373

The [BL-236 execution contract](implementation-contract.md#bl-236-execution-identity)
is the shared application entry point. Each owner supplies the typed operation,
the exact effective authority necessary for its operands and the tests that
exercise the actual backend effect and result release. Refer to the owning
Backlog item for its operation, resource, lifecycle and activation acceptance.

Use the [BL-100 functional contract](../adr/capability-profiles.md#functional-capability-contract)
for definitions, explicit grants and operation requirements. BL-100 tests
the primitives independently of runtime activation. Integrating owners
reuse BL-159 authorization, BL-236 caller/backend separation, BL-166 audit,
BL-239 state binding and the applicable root/profile contracts. Carry the
BL-103 derived operation risk and effective ceiling alongside functional
grants. Use [BL-108](implementation-contract.md#bl-108-per-root-capability-mapping)
to bind the reviewed resource requirements of each applicable operand to its
explicit access set on the same catalog snapshot as the effective profile.
Retain each filesystem operand's BL-102 binding through authorization and dispatch. Keep discovery,
backend availability and cached results independent of authorization. Test the
affected direct calls, backend parity and context mismatch, including denial
before dispatch and secret-safe errors and audit.

For process dispatch and retained execution state, carry the exact effective
root, directory identity and capability snapshot under the
[working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects).

<a id="adapter-acceptance-managed-execution"></a>
<a id="bl-220-managed-execution"></a>

### Managed execution acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-113–BL-152, BL-162–BL-163, BL-252–BL-253, BL-353

Keep observation and control in bounded platform Go/API adapters and launch in
the centralized Managed Process and typed execution boundary. BL-163 owns
runtime policy before dispatch. BL-137/138/144 bind executable identity, argv
and environment. BL-134 owns the native components and BL-146/147 own the
platform enforcement controls. BL-151 integrates them and activates real
launch under the [staged activation contract](implementation-contract.md#managed-process-activation).
BL-151 confines launch to the exact reviewed central symbol, package,
platform and dependency boundary and adds bypass fixtures. BL-152 proves runtime rejection, effective
limits, cancellation and cleanup on both OSs. No allowlist flag, package-wide
exemption or second execution engine can substitute for those controls.

Bind local executable, working-directory, input and output operands through
BL-102 and apply the [process working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects).
Constrain implicit program, helper and child effects through the actual
execution identity and native enforcement. Test a permitted executable and
typed input that would read or mutate it, including reads relayed to
stdout, stderr, temporary output, helpers or children. Refuse launch if the
backend cannot prove confinement.

<a id="adapter-acceptance-system-and-platform"></a>
<a id="bl-220-system-and-platform"></a>

### System and platform acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-062, BL-153–BL-158, BL-345, BL-347, BL-349, BL-351, BL-355–BL-359, BL-361–BL-362

Use scoped Go/OS queries or direct native interfaces for supported semantics.
Use the existing authorization/context and per-operation bounds. Test absent or
denied APIs, safe redaction, native return/error normalization and unsupported
platform behavior. Separate observation from mutation, user-session authority
from service identity, and probe destinations from generic command egress.
Native executables, where separately justified, inherit the complete launch
boundary. Managed account, service and scheduler commands have no shell escape.

Apply protection to native storage, metadata and security changes. For
service control and scheduling, verify actual callbacks and deferred
execution effects under the effective identity, including returned data and
diagnostics that can disclose the source. Enforce protection again
at execution when earlier validation cannot bind the object.

#### BL-154 public disk usage

BL-154 owns discovery, dispatch, result projection and activation acceptance
for the versioned `get_disk_usage` tool. Reuse the [BL-062 native capacity
operation](implementation-contract.md#bl-062-scoped-native-disk-usage) and
its typed selector, proved scope and audited outcome. Use the same backend
eligibility at discovery and dispatch. A granted operation authorizes only
the selected scope.

Verify the O-class catalog and schema delta, complete framed limits,
semantic workflow, result units and disclosure, and end-to-end wire and
latency budgets. Consume the BL-062 native-query and scope evidence in
that workload. Qualify any scoped diagnostic projection under separate
authorization. Test the effective instructions and portable storage
guidance for eligible scopes, absent volumes and denied disclosure.

<a id="adapter-acceptance-host-and-transport"></a>
<a id="bl-220-host-and-transport"></a>

### Host and transport acceptance

BL-223 supplies the [typed process-entry contract](../adr/runtime-modes.md#native-cli-contract).
Host owners consume the validated invocation and their actual trusted role.
Transport adapters retain the shared per-request dispatch path. Each
planned host proves admission only for its own mode, rejection before start
for an unavailable or unauthorized mode, and no implicit alternate host.
SCM and systemd consume the [same five management verbs](../adr/runtime-modes.md#common-service-management)
and map their typed results through their own service interfaces. Test the
query result, reported service state and observed process exit independently.
Forward lifecycle signals once to BL-224/341. Record a missed host deadline
as secondary evidence while keeping the initiating reason. Transport
deadlines keep their own scope and domain cleanup accepts the remaining
host deadline.
Duration parameters follow the [BL-399 input contract](implementation-contract.md#bl-399-unified-duration-input)
when the owning route introduces or migrates them.

Backlog applicability: BL-220.

**Applicable owners** BL-221–BL-235, BL-237–BL-238, BL-240–BL-244, BL-341, BL-370, BL-388–BL-389, BL-391

Reuse the single native binary, transport-neutral core, process-root lifecycle
and OS-derived caller identity for local managed transports. Apply the
[BL-233 configuration contract](../adr/runtime-modes.md#configuration-contract)
at bootstrap and keep file selection separate from endpoint discovery.
Use the applicable native IPC, service-manager
and supervision APIs. Test unauthorized peers, absent endpoints, restart,
shutdown and effective identity; auto fallback cannot follow policy rejection.
Any same-binary worker launch must use an exact reviewed host role and image
binding under central lifecycle/launch control, with no caller-controlled
argv or alternate engine. BL-242 validates the actual artifact and enabled
runtime modes without installed interpreters, including service assets and
platform-specific paths, and extends the gate matrix when build inputs change.

<a id="adapter-acceptance-native-tools"></a>
<a id="bl-220-native-tools"></a>

### Native tools acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-081, BL-348, BL-354, BL-360

Apply sections 3 and 4 and the operation-specific contract. Use the centralized
typed launch policy, enforce effective limits and preserve the Go/domain
baseline. Prove executable substitution, argument/config injection, helper
behavior, credential/network effects, unsupported behavior and fallback
before activation. The option matrix, differential tests and performance
evidence belong to each implementing owner.

Bind implicit native file operations, staging, commit and cleanup to BL-102.
Any adapter using a native process applies the
[working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects).
Check even read-only invocations for helpers, optional writes and hostile
configuration. Prove content cannot be relayed through output, intermediate
files or archive members. Reject an unconfined backend before dispatch.

<a id="adapter-acceptance-provider-boundary"></a>
<a id="bl-220-provider-boundary"></a>

### Provider boundary acceptance

Backlog applicability: BL-220.

**Applicable owners** BL-169, BL-176, BL-181–BL-188, BL-313

Retain the separate provider architecture and review decision. Treat provider
metadata, installation and trust labels as inputs to approval and never as
permissions. Define isolation, identity, resource caps, trust and credential
scope before loading or dispatch. Prove failures, denials and cleanup at the
boundary. No arbitrary scripts, dynamic plugins or new interpreter dependency
enter the trusted core through the provider mechanism.

Bind filesystem operands in provider operations and host callbacks to BL-102.
Apply the [working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects)
to provider processes and delegated helpers.
Prove the protection boundary across provider-owned writes, host callbacks,
helper processes, returned resources, and shutdown or failure cleanup before
any dispatch. A provider must not observe or return protected source values.

<!-- /adapter-acceptance-contract -->

<a id="22-implementation-gate-for-every-new-public-tool"></a>

## 22. Implementation and activation gate for productive routes

Apply this gate at first productive activation and after a material change
to any operation, effect or delivery route. This includes variants under an
existing name, independently dispatched routes without a public name and
alternate backends. Bind the owner, typed operation and variant, authorization
unit, actual backend, effect checks and result release to the
[BL-159 contract](implementation-contract.md#bl-159-central-authorization).
Require allowed and denied evidence at the actual entry and delivery points.
Keep unproved routes disabled or fail them safely. Apply the public wire and
catalog criteria below where the route affects those contracts.

For a root-relevant route, bind the owning backlog row to the applicable
[BL-161 native gate](../testing.md#bl-161-native-per-root-policy-matrix).
Require executed controls for exact root and operand roles, identity and
limits, and native effects and results. For protected operands and retained
delivery, include the applicable presence-equivalence and revalidation cases.
Record the individual [BL-352 disposition](implementation-contract.md#bl-352-named-root-discovery).
Prove any discovery delta using the same operation, backend and caller
binding. Future catalog owners measure their exact composition within its
[bound class](efficiency.md#tool-catalog-and-initialization-budgets).

Use the shared [BL-213 result contract](implementation-contract.md#bl-213-tool-result-contract).
Each registered variant needs an executable wire fixture and a matching
structured schema. Bind it to the [BL-214 gate](implementation-contract.md#bl-214-wire-measurement-and-coverage)
for each effective profile and exact revision where it can execute.
The owning BL also applies the [BL-215 catalog and entry acceptance](implementation-contract.md#bl-215-catalog-and-entry-budget-binding)
to each affected effective catalog and route before activation.
Apply the [BL-205 response-size gate](implementation-contract.md#bl-205-response-size-regressions)
to each affected executable path, including changes to existing tools and activation of new result
variants, profiles, revisions, transports and delivery mechanisms. Each owning
BL extends its own tests, fixtures, hard budgets and documentation before
activation. Accepted work leaves BL-205 closed.

Before advertising a future tool, document and validate these items.

- final name/schema/result contract;
- a validated BL-100 requirement for each operation or variant, including
  all required rights for composite operations, the effective catalog
  binding, and granted and denied direct-call tests through BL-159;
- root/path/identity policy where applicable;
- a configuration-protection applicability check for reads, disclosures
  and mutations,
  with native denial and permitted-operation evidence for each relevant
  adapter and variant before activation;
- platform/adapter support and truthful unsupported behavior;
- hard operation/result/resource limits;
- redaction and platform-disclosure review;
- deterministic ordering/cursor behavior where applicable;
- state ownership/TTL/cleanup for handles;
- MCP annotations as hints only;
- actual whole-catalog, field, schema and entry budget measurements;
- semantic reference payloads, observed placement and hard BL-214 budgets for
  every material result variant or delivery change;
- deterministic sizes of complete emitted frames for success, applicable
  protocol and tool errors, and authorization denials. Bind every applicable
  error to an executable fixture and give an explicit reason for each
  exclusion. Missing applicability, fixtures and budgets fail the shared gate;
- Windows/Linux tests where both are in scope;
- [BL-220 adapter acceptance](implementation-contract.md#bl-220-adapter-acceptance-binding);
- documentation and current-vs-planned truth.

### Error applicability by family

Use the [BL-203 error contract](../tools.md#machine-readable-tool-errors).
For every affected route exercise malformed protocol input, method or revision
mismatches, and direct calls under unauthorized effective profiles, platforms
or capabilities where applicable. Assert the wire representation at the
actual dispatch boundary, including generic protocol errors for unresolved
tools and internal failures. After successful tool resolution, exercise
applicable argument and domain failures. The owner maps the scenarios below
to the error categories and representations its accepted behavior actually
supports. Record a reason for exclusions per operation and executable
composition. Planned entries in the [public inventory](#20-public-tool-inventory-by-target)
inherit this obligation before activation. The table defines test obligations
and confers no capability, registration or category activation.

| Family or delivery path | Error scenarios to disposition |
|---|---|
| Named roots and command discovery | Hidden roots or commands, unknown IDs, denied scope, catalog visibility and availability |
| Filesystem, directory and file operations, comparison, verification and conditional plans | Path escape, links, denied source or target, absence, collisions, unsupported types, encoding, stale conditions, limits and partial failure |
| Search and path watch | Scope and query errors, denied traversal, invalid encoding, exhausted scan or event buffers, stale or foreign cursors and watch handles, cancellation and deadlines |
| Archive and content compression | Invalid format or entry, traversal, unsupported codec, denied extraction target, collisions and expansion or size limits |
| Storage attributes, cloud placeholders, path security, Windows ADS and Linux xattr | Unsupported backend or type, denied mutation, inaccessible content, missing attribute or stream, unsafe descriptor and bounded values |
| Process observation, managed processes and typed commands | Invisible or stale process identity, foreign handles, denied launch and input, invalid typed parameters, unavailable executables or isolation, output and time limits, cancellation |
| System and network | Denied system fields or destinations, unavailable probes, bounded lookups and redaction of environment and network details |
| System logs, services and scheduled jobs | Invalid filter or action, missing or unauthorized source or object, unavailable native interface, persistence or control denial, timeout and result bounds |
| Windows Registry and Linux sysctl | Unsupported platform, denied key or setting, invalid value or type, missing object, unsupported mutation and bounded enumeration |
| Git, audit and user-session capabilities | Denied repository, audit scope or session, unsafe executable/configuration, missing reference or record, integrity failure, unsupported clipboard format and sensitive-data redaction |
| Operations, Tasks and result resources | Invalid, expired or foreign handles, missing extension or capability, quota, cancellation, deadline, indeterminate or failed result, safe fallback and cleanup |
| Pagination, streams, events and transports | Malformed, expired or foreign cursor/range/subscription, unavailable delivery, overflow, interruption, bounded partial output, peer denial and valid terminal framing |
| Future providers and configuration management | Denied principal or provider, unavailable capability, invalid or stale configuration, bounded/redacted backend errors and credentials excluded from output |

The reserved categories `unsupported_capability`, `content_not_local`,
`indeterminate`, `canceled` and `deadline_exceeded` remain inactive until
the relevant owner implements and validates their public behavior.

## Release-unassigned adapter and interface follow-up

The [candidate owners in the backlog](../../BACKLOG.md#release-unassigned-protocol-integrity-and-capability-follow-up)
take their activation and test obligations from the existing families. The
following bindings describe the affected interfaces and retain the current
public inventory until an owning implementation selects and validates its
contract.

| Owners | Existing boundary | Evidence before exposure |
|---|---|---|
| BL-377 | Protocol validation, transport framing, exact revision and error writer | Native revision and wire fixtures and limits for each supported route, with no new transport, catalog entry or runtime dependency |
| BL-378 and its [consumer groups](architecture-traceability.md#completed-foundation-consumer-acceptance) | Filesystem adapter, typed write/copy/readback and effect projection | Current source and destination authorization, independent byte and finalization observations, and consistent effect and release receipts in the owning backlog acceptance |
| BL-379 | BL-236 observation through the existing system and process adapters, with BL-239 for delayed or retained data | Portable bounded samples, native process identity and PID-reuse protection, separate process and root rights where applicable, and redacted release after current authorization |
| BL-380 | Local CLI on the common runtime diagnostic core | Passive readiness, explicitly selected owned-file effects, native authorization and cleanup, bounded redacted result |
| BL-388 | Planned MCP `run_check` | Qualify `run_check:authorized-readiness` through the admitted schema, redacted result, denial and no probe effects |
| BL-389 | Planned MCP `run_active_check` | Qualify `run_active_check:explicit-probe` for the actual selected probe and its authorization, audit, cleanup and bounded delivery |
| BL-390 | Planned managed-host IPC | Actual native peer and addressed host, independent no-fallback and cancellation tests |
| BL-391 | Planned Streamable HTTP MCP | Qualify `streamable-http/run_check:authorized-readiness` and `streamable-http/run_active_check:explicit-probe` independently at the corresponding existing public tool row's transport activation. Bind the exact revision and authenticated session. |
| BL-392 | Planned relative-path files checks | Existing and missing components under each root selection, confinement and only owned-object cleanup |
| BL-393 | Planned self-repair | Exact approved target and preview, scoped operation and observable rollback or verified repair |
| BL-381 | Protocol resource adapter and current filesystem application read | Separate live-file identity and policy from generated results. Require bounded authorized discovery if offered, current native authorization at retrieval, BL-219 cache invalidation and actual client compatibility |
| BL-382, BL-373 | Context and policy, catalog, shared dispatch and supported administrative configuration | Preserve existing authorized behavior when the additional restriction is omitted. Use the same rights-reducing selection at discovery, dispatch, retained release and administrative policy application |
| BL-383 | Offline release packaging and verification | No runtime adapter or public MCP tool. Verify identity and native package bytes before a separate publication decision |

The [consumer traceability bindings](architecture-traceability.md#completed-foundation-consumer-acceptance)
identify the affected existing families and regressions. Keep mandatory
native root exclusions in force before query filtering. A transport applies
its own frame, queue and output bounds separately from job deadlines and
work quotas, using the same operation authority and result projection.

### Native onboarding adapters

BL-395 owns the explicit local setup entry and shared provisioning core.
BL-223 owns common CLI routing and lifecycle. BL-397 owns detection,
preview and registration for qualified local clients and verifies the actual
client's STDIO workflow. Client settings changes use the supported client
mechanism where suitable and run only under explicit local authority.
Neither operation is a startup side effect or an MCP tool. BL-383 may
reuse provisioning from a later qualified MCPB setup path.

BL-373's local CLI and authorized MCP management adapters call the same
typed administration core. Expose MCP management only through independently
admitted callers, catalog, schemas and transport. BL-396 adds local
effective-state reporting to BL-380. BL-388 reuses its passive projection
behind its own catalog, disclosure and wire gates. Keep registration,
administration and diagnosis interfaces distinct. Validate their applicable
native and wire workflows under the
[operational readiness contract](implementation-contract.md#operational-readiness-for-new-capabilities).

## Planned server instruction coverage

These drafts describe the guidance future owners must verify against their
admitted operations and representations. Each owner maintains its own
[instruction acceptance](implementation-contract.md#bl-216-server-instructions)
and verifies its stated exclusions before adding guidance to either entry
path. The current runtime projects only the clauses for active operations.

### F01

Owners BL-037, BL-038, BL-039, BL-040, BL-049. Directory page, filter, field and recursion clauses are independently admitted; split by actual variants; replace C06 only on affected representation

> Filter and bound directory listings before retrieval. Request only needed fields and depth. Continue with the returned cursor under the same query; restart if the contract reports expiry or invalidation. Do not treat a page as the full directory.

No generic cursor/recursive/field claim when the corresponding variant is missing.

### F02

Owners BL-041, BL-042, BL-044, BL-045. Actual line/byte/head/tail/mode/stream variants separately; replace C07 only for changed whole-read semantics

> Read only the required line window or byte extent. Choose the supported text, binary or media representation. Follow returned range or delivery metadata; distinguish bounds from completion and do not assume missing bytes are empty content.

Avoid inventing offsets, next-page keys or transport support; do not advertise stream or binary mode without activation.

### F03

Owners BL-043, BL-047. Actual portable field projection and batch metadata operations

> Use one metadata query for existence and attributes; choose get_paths_info for independent paths when available. Request only needed supported fields and inspect each item result; unavailable or redacted metadata is not absence.

Replace C05 only where the actual metadata contract changes.

### F04

Owners BL-046. read_files with admitted per-item bounds and partial result contract

> Batch independent file reads with read_files instead of repeated single-file calls. Bound each item and the aggregate; check every returned item and handle failures separately.

No promise of all-or-nothing or a batch route when denied.

### F05

Owners BL-048, BL-346. Actual hash, compare and verify variants separately

> Use hash_paths for supported content identities, compare_paths to compare the admitted subjects, and verify_paths to check expected state. Prefer these over transferring content solely to check equality; distinguish metadata equality from content equality.

Emit a named alternative only when it is available; no equality claim from a non-equivalent hash or metadata check.

### F06

Owners BL-050, BL-051, BL-052, BL-053, BL-055, BL-063. Exact edit, match, atomic, conditional, append and mode clauses individually activated; revise C11-C13 where relevant

> Prefer a targeted edit to a whole-file rewrite. Bind expected match counts and supported content or metadata preconditions; on mismatch re-evaluate rather than overwrite blindly. Select the intended create, replace, upsert or append mode. Use only supported atomic guarantees; verify the result after uncertain completion.

Do not promote atomicity, match counts, modes or CAS before the owning contract supports them. Append may not be replay-safe.

### F07

Owners BL-054, BL-056, BL-057, BL-059, BL-065. Dry-run and typed plan execution variants; actual conflict strategies and limits

> Use a supported dry-run to preview a bounded plan before committing intended effects. A preview is not a commit or authorization. Select an explicit conflict policy and review per-operation outcomes; do not assume rollback of a partially applied plan.

No preview or transaction promise for denied/unsupported routes; no implicit approval from plan success.

### F08

Owners BL-058, BL-060, BL-376. Independently admitted cross-volume move, directory and directed cross-root variants; revise C18/C21

> Use the admitted directory or cross-root transfer only for the declared operands and direction. Respect scan, copy and verification bounds. For a supported cross-volume move, follow the verified transfer and finalization contract; check source and destination state after interruption.

No general cross-root, directory copy or copy-delete fallback. Same-root restrictions remain for unchanged variants.

### F09

Public guidance owners BL-061 and BL-154. Directory-size and root-scoped disk-usage routes separately

> Use the bounded size operation for directory content and the scoped disk-usage operation for capacity; they answer different questions. Treat limits and partial scans as incomplete rather than exact totals.

No host-volume enumeration or unsupported job advice.

### F10

Owners BL-068, BL-069, BL-070, BL-071, BL-072, BL-073, BL-074, BL-075, BL-076, BL-077, BL-078, BL-079, BL-080. Path/name, metadata, literal/regex content, include/exclude, context, encoding, cursor and ignore-policy variants independently; actual fields only

> Use search_paths for paths and names, search_text for contents. Narrow root, filters and scan limits; choose literal search unless regex is needed. Request bounded context and continue returned pages with the same query. Check skipped encoding, ignore policy and limit status; a partial search cannot establish absence.

Split each claim by its admitted variant. Do not promise regex, index, cursor, ignore semantics or a fallback not proved.

### F11

Owners BL-081, BL-082, BL-083. Only if an accelerator/index adds a public semantic distinction; otherwise no client-facing delta

> Use the same supported search contract regardless of internal accelerator. Treat index-derived results according to their documented freshness and completeness; do not assume a fast answer proves a complete scan.

No provider identity, performance or freshness promises from mere backend installation.

### F12

Owners BL-064, BL-084, BL-085, BL-086, BL-087, BL-088, BL-089, BL-090, BL-091, BL-092, BL-093, BL-094, BL-095, BL-096, BL-097, BL-209, BL-210, BL-211. Actual public lifecycle and supported exact revision; no custom job tools inferred from internal infrastructure

> Keep the returned operation or task handle and use its admitted status, result and cancellation routes. Respect ownership, expiry, queue and deadline outcomes; distinguish progress from completion. A lost connection need not stop work, and cancellation need not reverse effects. Use the supported bounded synchronous fallback only when available.

Do not describe public Tasks or custom job RPCs before BL-209/210/211; separate state, result retrieval and effects.

### F13

Owners BL-217. Conditional retrieval for the exact route and identity representation

> Reuse a known compatible content identity or snapshot for conditional retrieval. A not-modified result refers to that bound identity, not to an arbitrary cached object; retrieve current data if the identity is incompatible or no longer valid.

No cache authorization, no implicit sharing, no universal ETag assumption.

### F14

Owners BL-218, BL-381. Distinguish generated retained result resources from direct named-root file resources; each exact revision and route independently

> Use the returned opaque resource handle to retrieve a large generated result when supported; respect its owner, TTL, size and retrieval contract. For an admitted direct file resource, use its authorized URI; it is not a generated result handle. Do not duplicate payloads or infer a host path from a URI.

Split generated vs direct resources; omit unavailable resource routes, subscriptions and streaming claims.

### F15

Owners BL-112. Only approved legacy Roots compatibility if selected

> If this exact revision supports client Roots compatibility, treat client roots as hints; use server-authorized named roots for access.

Never advertise deprecated Roots in modern revision or treat a client hint as authority.

### F16

Owners BL-114, BL-115, BL-116, BL-117, BL-118. Process list/detail/tree plus field and cursor variants separately

> Use the process list for discovery, details for one process and the tree for bounded relationships. Request only required fields and continue returned pages. An observed process ID is not a managed-process handle.

Omit unavailable operations and fields. No external control implied by observation.

### F17

Owners BL-119, BL-120, BL-121, BL-122, BL-123, BL-124, BL-125, BL-126, BL-129, BL-130, BL-131, BL-132, BL-133, BL-151. Managed start/wait/read/stop and actual lifecycle features separately; productive activation BL-151

> Start a managed process through an admitted command definition. Keep its returned handle; wait for terminal status or read bounded stdout and stderr separately, continuing the correct cursor. Check truncation and timeouts; a timeout alone does not establish termination. Stop only the intended managed handle through its admitted route.

No productive launch claim until BL-151; stop/wait/output advice independently gated; never use PID as handle.

### F18

Owners BL-127, BL-128. External control and managed input each separately authorized and activated

> Send input only to the intended authorized managed handle. External-process control requires the separately admitted process identity and operation; observation alone grants no control.

Omit either sentence independently when candidate operation unavailable; do not invent kill-by-PID or stdin behavior.

### F19

Owners BL-137, BL-138, BL-139, BL-140, BL-141, BL-142, BL-143, BL-144, BL-145, BL-146, BL-147, BL-148, BL-149, BL-150, BL-151, BL-353. Typed-command discovery/execution, actual support and declared result guarantees; discovery and launch independently

> Discover permitted command IDs and argument contracts before typed execution. Use run_command for supported bounded synchronous work; pass typed arguments and the admitted working directory. Check exit, output and execution status independently. Do not construct shell strings or assume requested isolation was enforced.

No execution hint for discovery-only view; no shell, arbitrary executable, inherited environment or stronger isolation promise.

### F20

Owners BL-153, BL-155, BL-156, BL-157, BL-379. System, environment, disk/metric field and sampling routes separately

> Request only needed system, environment and metric fields. Use a bounded sample interval where supported; distinguish a snapshot from a time-based measurement. Redacted or unavailable values do not prove absence.

Do not claim continuous sampling, telemetry, all host facts or unsupported counters.

### F21

Owners BL-158. Passive observation and each active probe separately admitted

> Use local network observation for current facts. An active probe requires an explicitly admitted destination and bounds; do not expand scope or retry a denial through another mechanism.

No active probe hint in observe-only views, no claim of external connectivity.

### F22

Owners BL-345. Actual cloud/placeholder status and explicit supported availability mutation separately

> A placeholder does not establish local content availability. Observe local-only policy; request an explicit supported availability change only when intended and authorized. Local completion does not prove external synchronization.

No implicit hydration, external provider/sync success or mutation hint without admitted capability.

### F23

Owners BL-347. Start/read/stop watch, TTL and event gap contract independently

> Keep the owned watch handle; read bounded event pages and stop the watch when finished through the admitted route. Treat overflow, expiry or gaps as loss of continuity and re-establish state before relying on later events.

No polling or subscription promise without actual route; stop and read independently gated.

### F24

Owners BL-348. Archive discovery, metadata, entry read, verify, create and extract separately

> Inspect supported formats and archive metadata before reading selected entries. Use verification when content identity matters. Creation and extraction require independently authorized destination operands and bounds; readable archives are not proof of safe extraction paths.

No create/extract hint in read-only view; no unsupported format or path safety promise.

### F25

Owners BL-354. Codec discovery and compress/decompress variants separately

> Choose a supported content compression format and bound input and output. Compression and decompression transform content; they are not archive traversal or filesystem compression-attribute changes.

No codec promise or mutation without admitted variant.

### F26

Owners BL-351. Storage field projection and compression/encryption controls separately

> Use the supported storage fields to inspect actual state. Change storage compression or encryption only through the explicitly admitted attribute operation; verify the resulting state rather than treating a requested setting as proof.

No encryption, compression mutation or specific storage field if unsupported.

### F27

Owners BL-349, BL-355. Windows Registry read/write and Linux sysctl read/write independently, exact backend and variants

> Use the platform-specific allowlisted configuration read to inspect exact keys, values or settings. Mutate only through the admitted specific operation and verify the resulting value. Read access is not permission to change configuration.

Do not advertise Registry on Linux, sysctl on Windows, or write in read-only view. No generic settings store.

### F28

Owners BL-356. Actual log source discovery, query filters and continuation

> Select an authorized log source and bounded time range. Request needed severity, event and field filters; continue returned pages. Missing, redacted or limited data does not prove no event occurred.

No unbounded log scan, unsupported source, or absence claim.

### F29

Owners BL-357. OS service observation and each control operation separately

> Inspect the intended service through the admitted observation route. Use the specific supported start, stop or restart operation; distinguish an accepted transition from its verified terminal state.

No service-control advice in observation-only views; no implied FlashGate host-management route.

### F30

Owners BL-358. Scheduled job inspection, definition mutation, enable/disable, immediate run independently

> Distinguish inspecting a scheduled job, changing its definition, enabling it and running it now. Bind the exact job; check the resulting definition or run status. Scheduling success does not prove execution success.

No persistence or immediate-run capability inferred from listing; omit denied actions individually.

### F31

Owners BL-359. Portable security metadata, security changes, Windows ADS and Linux xattr variants separately

> Inspect only authorized security metadata. Treat security changes as separate high-risk operations and verify the exact affected object. Use the platform-specific stream or extended-attribute operation for its named value; metadata rights do not imply content rights.

No unsupported ACL semantics, Windows ADS on Linux, xattr on Windows or mutation in read-only scope.

### F32

Owners BL-360. Each actual read-only Git query and scope

> Use the admitted Git adapter for bounded repository status, diffs, history or blame. Bind the intended repository and revision; repository discovery does not grant Git mutation or remote access.

No arbitrary Git command, write, network or unavailable query advertised.

### F33

Owners BL-361. Audit status/query/integrity routes separately

> Query authorized audit fields with bounded time and result filters. Preserve event and correlation identities. Integrity verification describes the proved evidence, not a guarantee that every event was captured.

No audit administration, raw protected fields or integrity claim without actual support.

### F34

Owners BL-362. Clipboard format/read/write/clear and notification variants under verified user-session backend

> Use clipboard and notification operations only for the intended authorized user session. Reading, writing and clearing clipboard content are distinct rights; do not assume the active desktop belongs to the caller.

No implicit system-service simulation, denied mutation or unrelated-session visibility.

### F35

Owners BL-373. Only actually activated configuration inspect/prepare/commit routes; exact accepted contract

> Inspect the admitted configuration projection before preparing a change. Bind the expected configuration version and intended fields; a preparation result is not a commit. Re-evaluate the effective catalog after a confirmed change; never treat old instructions as current authority.

No configuration mutation or automatic repair in read-only views. Do not expose protected config values.

### F36

Owners BL-181, BL-182, BL-183, BL-184, BL-185, BL-186, BL-187, BL-188, BL-169. Provider-specific public operations only after approved trust/support/rights contract; no generic provider activation text

> Use only exposed provider operations and their current argument, result and lifecycle contracts; a provider name or distribution label is not a grant. Provider-specific usage guidance must describe the actual admitted operation and its limitations.

No invented future provider APIs, private config, vendor claims or unapproved external calls. Add provider-owned clauses when actual surface is defined.

### F37 · BL-388 passive MCP diagnostic

> Use run_check for authorized passive runtime readiness observations when available. It does not activate a host or perform an active probe. Readiness is not authorization or proof of a later operation's success.

Eligibility: future exact admitted passive diagnostic representation only. Reuse the BL-396 report model and qualify BL-388's own filtered disclosure, no-effect and wire behavior for the actual caller and revision. Preserve current CLI/MCP separation and redaction.

### F38 · BL-389 active MCP diagnostic

> Use run_active_check only for an explicitly intended and authorized probe of the admitted target. Check the actual effect, verification and cleanup results. A missing or uncertain receipt is not a successful check; reconcile the state before another action.

Eligibility: future exact admitted active diagnostic operation and actual supported receipt semantics. No exposure merely because passive checks exist. Bind exact target selection, cleanup and partial/unknown semantics at implementation; omit unavailable variants and protected operands. BL-390/391/392/393 must reconcile only the actual routes they own; no speculative public names or CLI flags in server instructions.

## Related authority

- [Backlog](../../BACKLOG.md)
- [Tool conventions](../tool-conventions.md)
- [Roadmap](../roadmap.md)
- [Architecture](../architecture.md)
- [Security model](../security.md)
- [Efficiency improvement plan](efficiency.md)
- [Version 1.0 boundary](release-scope.md)
