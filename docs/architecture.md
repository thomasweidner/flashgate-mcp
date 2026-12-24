# FlashGate MCP Architecture

FlashGate MCP is a resource-efficient, cross-platform MCP server for controlled local host operations. Its current implementation provides root-confined filesystem access; Version 1.0 targets bounded search, managed processes, typed command execution, and system information.

## Project identity

FlashGate MCP is the public project name. **Flash** represents low latency, efficient local processing, compact catalogs, and bounded results. **Gate** represents the server-enforced boundary formed by identities, profiles, capabilities, roots, policies, limits, redaction, audit, and OS adapters.

Current identifiers:

| Item | Value |
|---|---|
| Repository | `thomasweidner/flashgate-mcp` |
| Binary | `flashgate-mcp` |
| MCP server implementation name (`serverInfo.name`) | `flashgate` |
| Go module | `github.com/thomasweidner/flashgate-mcp` |
| Short name | FlashGate |

FlashGate is not a remote-shell replacement, web-hosting service, cloud agent, or broad desktop-automation suite.

## Architectural goals

- predictable, testable, fail-closed behavior;
- low startup latency, CPU, memory, I/O, response size, and model-token use;
- deterministic local work instead of model retransmission;
- native Windows and Linux operation without an interpreter runtime;
- direct non-admin STDIO use plus optional local system-service hosting;
- explicit caller identity and effective execution identity;
- strict root, capability, profile, limit, and audit boundaries;
- one repository, one domain core, and one primary binary per platform;
- vendor-neutral open-source core;
- no external MCP framework dependency;
- protocol-version independence below the MCP adapter;
- measurable release and supply-chain quality gates.

## Version 1.0 planning rule

`BACKLOG.md` owns tasks, statuses and acceptance. The release scope defines
Version 1.0 obligations and BL-263 verifies the actual stable release candidate.

See [Version 1.0 Scope and Release Boundary](planning/release-scope.md).

## Current state

The current implementation is a layered Go application using MCP JSON-RPC over STDIO. It provides:

- one authoritative TOML configuration per instance;
- JSON-RPC validation, routing, initialization, `ping`, `tools/list`, and `tools/call`;
- eight filesystem operations and two named-root discovery tools;
- an immutable registry of [named data roots](configuration.md#named-roots)
  with explicit operands and [effective root access](configuration.md#named-policies);
- a shared capability catalog for profile grants, root access and reviewed
  operation requirements, with a separate risk ceiling and a default `read` catalog;
- typed filesystem dispatch with a bound caller and current-process backend;
- central path validation and filesystem abstraction;
- hard protocol, argument, filesystem, and response limits;
- redacted diagnostics on stderr;
- Windows/Linux tests and smoke tests;
- MCP protocol revision `2025-11-25`;
- benchmark measurement for startup, memory, CPU, latency, payload, catalog size, calls, and approximate tokens.

All eight filesystem tools declare result variants and return typed results to
the central MCP adapter. File text and directory entries each have a single
wire location. Small metadata can retain bounded text parity. See the
[protocol result contract](protocol.md#tool-result-classes).

Expected registered-tool failures use a typed MCP adapter error and central
`isError:true` result wrapper without `structuredContent`. Request and registry
failures remain JSON-RPC; unknown internal causes are contained as generic
Internal error. The filesystem core retains no MCP dependency.

Current components and dependency direction:

![Current STDIO requests pass through the MCP adapter, typed authorization and path controls before reaching the Windows or Linux adapter.](../assets/diagrams/components.svg)

Startup fails closed before runtime exposure if any configured root fails
validation. Each root gets its own PathGuard. All roots share the selected
configuration protection and filesystem effect coordination.

BL-107 resolves a strict `follow_symbolic_links` boolean per root from named-policy
inheritance and root override, defaulting to false. The retired global field
is rejected. PathGuard owns relative-link classification and confinement;
`internal/fs` binds native opens/effects to the root and inspected parents/
objects. Linux adds no-follow/no-cross-mount `openat2` binding; Windows uses
root/parent-relative opens with no final reparse traversal. All eight current
operations preserve independent access, file types, limits and BL-374
protection. Later consumers reuse this boundary and validate their own routes.

Unavailable in the public runtime:

- search;
- Operations/Job Manager;
- process observation/management;
- typed command execution;
- system-information tools;
- large-result resource handoff;
- proxy/auto/system-service modes;
- hybrid execution-identity backends;
- external provider system.

The production adapter supports the `2025-11-25` initialization path and
the `2026-07-28` stateless path on direct STDIO on Windows and Linux AMD64 and
ARM64. Both paths
reuse strict JSON validation and bounded output. STDIO owns framing and EOF.
The protocol adapter owns request shape, revision and handshake. Execution
receives typed operations and trusted policy context. See the
[current protocol boundaries](protocol.md#strict-messages-and-frame-limits).

### Shared runtime diagnostics

The explicit local CLI adapter uses a typed diagnostic core below the host.
Passive readiness reuses trusted configuration and root binding before
transport or audit-store activation. Active files checks carry a typed local
request through the existing execution authorizer, audit intent boundary and
native filesystem service. The diagnosis reports technical support, admission
and observed effects independently. The MCP request, revision and catalog
paths remain separate. Future MCP, local IPC and Streamable HTTP adapters
reuse the diagnostic core under their own trusted caller and delivery contracts.

## Accepted Version 1.0 target architecture

The target adds local proxy and service roles, more domain operations, and
shared lifecycle and result storage. Direct STDIO and the current-process
filesystem route above are available today. See the
[release scope](planning/release-scope.md) for activation requirements.

![Version 1.0 target. Backend choices converge on domain services, which call native OS adapters directly or use the optional operations and jobs lifecycle.](../assets/diagrams/target.svg)

The user-worker backend is represented because interfaces are Version 1.0 work. BL-240 owns its separate runtime implementation and activation.

The [technical backlog implementation contract](planning/implementation-contract.md) makes each planned owner inherit this target architecture; [architecture traceability](planning/architecture-traceability.md) records prerequisites, current implementation retrofit targets, validation owners, and closure state. Operations, filesystem expansion and search reuse the delivered named roots, effective profiles, central authorization, configuration, audit/correlation, backend-neutral dispatch and context binding. BL-103 owns profile-based exposure, and BL-236 owns migration of direct MCP-to-filesystem dispatch.

### Configuration trust and protection

[ADR-014](adr/runtime-modes.md#configuration-trust-and-protection-amendment)
defines one role-selected TOML source and one validated, immutable snapshot.
BL-374 retrofits bootstrap, `read_file` and the five current filesystem
mutation routes, including both operands of `copy_path`, using existing
Go configuration and PathGuard boundaries. FlashGate coordinates its own
conflicting effects and denies detectable path or identity drift. Root policy
continues to apply, and the selected file remains protected across roots,
profiles, transports and the [ADR-015 execution backends](adr/execution-identity.md).
Each later path proves the [same protection](security.md#configuration-trust-and-protection)
before activation, including direct and derived disclosure. BL-373 owns
future authorized redacted views, persistence and snapshot activation.

### Planned first-run onboarding

[BL-395](planning/implementation-contract.md#bl-395-safe-first-run-provisioning-and-configuration)
extends explicit native setup and the existing typed configuration bootstrap.
It binds one safely isolated per-user temporary root and ships the versioned
template in the four verified native archives. Ordinary startup still admits
one valid protected configuration without setup effects. The setup path
can ship on the current portable STDIO runtime. BL-223 remains responsible
for broader CLI and host lifecycle conventions.

[BL-396](planning/implementation-contract.md#bl-396-effective-configuration-and-tool-availability-reporting)
extends BL-380 with one bounded effective-state model for local text and JSON
and later authorized projections. Each transport qualifies its own caller,
catalog, disclosure and wire boundary. [BL-397](planning/implementation-contract.md#bl-397-opt-in-mcp-client-registration)
owns explicit local client registration and real client verification, using
a valid installation and config. Client settings, runtime configuration and
host activation retain independently enforced authority.

## Dependency direction

BL-233 defines the [single-file configuration contract](adr/runtime-modes.md#configuration-contract)
for direct operation and later proxy, auto, user-host, and system-service roles.
The shared core validates the role's trusted TOML file before initializing
runtime consumers and supplies an immutable effective configuration. Domain
owners add their fields to that model. Current STDIO uses the role default
or explicit source described in [client setup](client-setup.md).

BL-373 owns transport-neutral configuration management in the same core.
The native CLI binds local identity and administrative authorization without
a session. MCP binds separate server-side administrative authority and
explicit catalog exposure. BL-370
connects the future Streamable HTTP adapter directly to the shared core and
consumes its configuration. HTTP access to management remains subject to
BL-370's authentication, security, and activation gates and to BL-373's own
authorization policy.

The local system core is independent of MCP, JSON-RPC, STDIO, Named Pipes, Unix sockets, SCM, systemd, and protocol-specific resource types.

The architecture assigns the following responsibilities. The
[current state](#current-state) and [protocol matrix](mcp-protocol-matrix.json)
define which paths are active.

The MCP adapter owns:

- protocol revision and extension negotiation;
- tool registration, schemas, annotations, and [entry instructions](protocol.md#server-instructions)
  projected from the activated catalog view;
- MCP-specific input/output DTOs;
- error translation;
- resource-link and Tasks mapping;
- catalog fingerprints and compatible cache/TTL behavior.

Transport/host adapters own:

- STDIO framing;
- local IPC framing and handshake;
- SCM/systemd lifecycle;
- endpoint setup and teardown;
- OS peer identity extraction.

The application layer owns:

- principal mapping;
- profile/root/capability decisions;
- execution-backend selection;
- resource reservations and quotas;
- audit correlation;
- dispatch to domains/jobs.

Domains own their business rules. Platform adapters own OS-specific implementation. Operations/jobs own generic lifecycle only.

Forbidden dependencies:

```text
platform adapters -X-> MCP adapter
domain core       -X-> JSON-RPC/MCP DTOs
domain core       -X-> SCM/systemd/STDIO/IPC
jobs              -X-> domain business meaning
proxy             -X-> authorization authority
client payload    -X-> authoritative identity/backend selection
```

Go components in this repository reuse the core directly. Future MCPs built on FlashGate reuse Go packages/interfaces, not MCP-to-MCP calls. A stable public Go API is not promised before an explicit decision.

## Domain model

### Filesystem

Owns files, directories, metadata, ranged reads, text/media/binary classification, writes, edits, copying, moving, deletion, hashing, fingerprints/content identities, directory size, bounded plans, and Version 1.0 deterministic file/tree comparison plus batch expected-state verification through `BL-346`. BL-346 reuses the `BL-048` hashing/fingerprint and `BL-049` bounded-tree primitives and adds no second hash engine. Separate accepted owners plan local placeholder state (`BL-345`), filesystem event watch (`BL-347`), archive operations (`BL-348`), and scoped path compression (`BL-351`). Shared hashing/tree primitives and Operations/Job lifecycle are reused without transferring filesystem business ownership.

Existing and future filesystem consumers reuse PathGuard's
[native component classification and identity binding](adr/filesystem-abstraction.md#current-implementation)
within their own operation boundaries. Pagination, recursive traversal,
search, and lossless native references retain their own acceptance and activation.
Windows directory processing uses lightweight observations for ordinary
components during link capture. Root validation reuses the configured path's
lexical components and observes the current native route each time.

### Search

Owns root-scoped path/name/metadata/content search, include/exclude rules, bounded recursion, pagination, context, and optional later accelerators.

### Process

Owns observation, details, trees, managed process instances, opaque handles, status, stdout/stderr cursors, stop/wait, and lifecycle.

### Execution

Owns typed allowlisted commands, executable identity/path resolution, structured argument validation, working-directory/environment policy, resource limits, and platform isolation.

Execution does not expose a general shell. A command definition can fix subcommands, allow named flags and typed values, bind path arguments to roots, disable network use, and constrain timeout/output.

### System information

Owns only explicitly released OS/architecture/resource facts, scoped disk use, filtered environment fields, and redaction. Network information has separate acceptance and activation under BL-158. `BL-349` separately owns future allowlisted semantic OS-settings reads with platform backends; a general Registry/sysctl editor or settings mutation is outside that read contract.

### Operations and jobs

Owns generic queued/running/completed/failed/cancelled/timed-out lifecycle, deadlines, cancellation, progress, bounded result storage, TTL, cleanup, and leak protection.

Operations/jobs do not own filesystem, search, process, execution, or system semantics.

### Cross-cutting components

- authentication and principal mapping;
- named roots;
- profiles, capabilities, and risk policy;
- execution-identity backends;
- global/domain/principal limits and fair scheduling;
- diagnostics, audit, trace correlation, and redaction;
- result/resource storage;
- Windows/Linux adapters;
- MCP and IPC adapters.

## Operations and Job Manager

![Version 1.0 target. Long-running work acquires a bound handle and follows queued, running, terminal and cleanup stages. Synchronous domain calls can execute directly.](../assets/diagrams/operations-jobs.svg)

Long work may use an opaque handle such as `op_<opaque-id>`. The handle is server-generated and bound to:

- caller principal;
- profile;
- root;
- execution backend;
- service generation;
- domain/type;
- expiry.

Accepted internal statuses:

- `queued`;
- `running`;
- `completed`;
- `failed`;
- `cancelled`;
- `timed_out`.

The registry retains bounded timestamps, deadline, progress, byte counters, result/resource reference, error category, temporary resources, TTL, and cleanup status.

Resource governance includes:

- global concurrency;
- per-domain concurrency;
- per-principal concurrency;
- global/per-principal queue caps;
- fair scheduling;
- runtime/result/temp-data limits;
- shutdown drain/cancel;
- leak detection;
- slow-reader and backpressure handling.

The normal execution unit is a cancellable Go goroutine. A subprocess is justified for an approved external program, hard resource/crash isolation, a different OS identity, or work that cannot be reliably cancelled in-process.

## Managed processes and typed command execution

The Managed Process owners deliver [non-launching foundations](planning/implementation-contract.md#managed-process-activation).
BL-151 owns productive activation after BL-163 and the applicable
execution controls are effective. The unadvertised candidate provides the
native validation surface before the same reviewed launcher is enabled.

The shared root registry resolves `allow_process_working_directory` together with its
immutable root policy. Its transport-neutral preflight binds an exact root ID
and relative directory to the checked native identity without adding a
launcher or exposing a host path. The execution owner applies the
[working-directory and delegated-effects contract](security.md#process-working-directory-and-delegated-effects)
through the actual backend.

Managed process handles are the primary identity; PIDs are diagnostic only because of reuse risk.

Process output uses separate bounded stdout/stderr buffers, truncation markers, and cursors. Status, wait, output, and stop operations require the owning execution context.

Typed command definitions resolve a command ID to a server-approved executable path and contract. Tool input is structured; the server creates argv. Standard profiles reject:

- shell command strings;
- response files;
- arbitrary config overrides;
- unapproved hooks/plugins/loaders;
- uncontrolled environment inheritance;
- executable substitution;
- unbounded output/runtime/concurrency.

A future synchronous `run_command` remains a wrapper over the Managed Process Engine, not a second engine.

## Profiles, capabilities, and named roots

The transport-neutral root discovery application reads immutable registry
snapshots behind the typed dispatcher. Operation declarations identify the
root operand binding and the applicable discovery fields. The central model
checks each operation's full capability requirements, risk, actual backend
support, and all operand roles before qualifying a root. The MCP catalog
validates the root sources against the actual authorized tool view for its
revision. Only admitted use contributes flags or capabilities to a summary.
The current process identity and caller policy are checked through result
release. See the [BL-352 implementation contract](planning/implementation-contract.md#bl-352-named-root-discovery).

Profiles determine tool exposure and policy composition; server-side authorization remains authoritative.

The [functional capability contract](adr/capability-profiles.md#functional-capability-contract)
defines the basis rights and the rules for extending them. The Go core
validates definitions, explicit grants, and per-operation requirements in
immutable catalog snapshots. A functional decision checks all required IDs
independently of transport, backend, and technical support. BL-159 composes
that decision with the other authorization controls. The
[effective catalog](planning/implementation-contract.md#bl-110-effective-tool-catalog)
binds the same operation and variant declarations to immutable MCP definitions.
The trusted ingress assigns an immutable policy binding to the authenticated
principal. One catalog composition can combine separately typed dispatchers.
Each tool names its route with its resource resolver, selected backend,
confirmed operation variants and wire representation. Startup validates
the exact composition and revision against the executable wire fixtures. A
fresh request can use that admitted composition after its own principal and
policy binding succeeds. Discovery and direct invocation share the resulting
view. Dispatch checks the exact route and allowed variant from the tool
invocation before resolving operands. The [current STDIO rules](configuration.md#profiles) admit measured grant
combinations and keep root checks independent.

Profile exclusions compile trusted tool and operation declarations into an
immutable set of denied operation keys. The same restriction applies to
catalog eligibility, direct dispatch, root derivation, diagnostics and
retained admission. The set's identity participates in authorization
publication, so replacing it invalidates stale requests. Restricted STDIO
catalogs are checked against the exact projection of an independently
measured base composition.

Version 1.0 safe default:

```text
no valid root                    -> startup failure
valid root, no explicit profile  -> safe read-only profile
higher-risk profile              -> explicit validated activation
```

The server binds an explicit root ID and a relative path for each filesystem
operand through the [BL-102 resource contract](planning/implementation-contract.md#bl-102-filesystem-resource-contract).
The [resource contract](planning/implementation-contract.md#bl-105-resource-limits)
extends named policies with immutable file, write, scan, result and temporary-data
ceilings. `internal/resource` owns exact size conversion, canonical formatting
and small operation meters. The root registry publishes value snapshots and
binds the native filesystem before exposure. Content and scan checks remain
below MCP; the existing result and transport layers admit actual serialized
bytes and preflight mutation receipts. Backend owners prove each applicable
hard limit before dispatch, including aggregate effects and scratch cleanup.
No store, registry or productive launcher is added. Startup only normalizes
size strings in memory and never rewrites configuration.

BL-106 adds an immutable `internal/config.FileTypePolicy` to each root
snapshot. Named-policy/root field composition happens once at bootstrap.
The registry binds each value to `internal/fs`; source, destination, native
alias and recursive-effect checks are below MCP. The shared configuration
protection/effect coordinator remains authoritative. There is no handler-only
filter, runtime parser, new registry, dependency or tool catalog. Missing
settings preserve existing extension behavior; explicit restrictions and
unsupported classification fail closed under the [file-type contract](configuration.md#file-types).

[BL-375 exclusions](adr/filesystem-abstraction.md#bl-375-path-exclusions)
bind an immutable `excluded_paths` policy to the same bootstrap and native
filesystem boundary. Every applicable root contributes its effective
path exclusions independently of profile grants, risk and the selected
root's access. The shared boundary checks affected entry and resolved
symlink target paths and preserves the current effect coordination and
BL-374 configuration protection. See the [configuration
syntax](configuration.md#path-exclusions) and [security
boundary](security.md#path-exclusion-boundary).

The root model includes current and planned rules for:

- read/write access;
- size/result/scan/temp limits;
- allowed file types;
- symlink/reparse policy;
- path exclusions;
- capability mapping;
- process working-directory permission;
- service execution backend.

For Version 1.0 system services, supported backend is `service-account`. A reserved `user-worker` selection fails closed until the BL-240 backend passes its activation gates. Tool calls cannot choose the backend.

Deprecated MCP Roots is not authoritative. Optional compatibility for a demonstrated supported `2025-11-25` client need requires separate activation and can never override server configuration.

## Hybrid execution identity

Every system-service request distinguishes:

1. **caller principal** — authenticated from OS local IPC and used for authorization, quotas, state ownership, and audit;
2. **effective execution backend** — used for OS operations.

Version 1.0:

- direct STDIO: current process identity;
- system service: dedicated service-account backend;
- user-worker backend: interface/threat model only;
- in-process impersonation: prohibited.

Direct STDIO uses the [backend-neutral boundary](execution-identity-backends.md#current-direct-dispatch)
for all eight filesystem operations. Trusted startup derives the caller from
the process credentials of the inherited STDIO session and selects
`current-process`. The application binds the effective policy, operation,
ordered resource operands, backend and generation before native effects.
The [BL-159 Authorizer](planning/implementation-contract.md#bl-159-central-authorization)
evaluates all eight production operations at that transition. Each future
owner uses the same decision for its operation variants, including effects and
result delivery without a public tool name.

BL-239 provides a shared [retained-state admission boundary](planning/implementation-contract.md#bl-239-execution-context-state-binding)
inside `internal/execution`. An authorized completion can attest immutable
originating scope, including ordered operands, effective policy, backend and
request correlation. Each later action enters the same authorizer with its
own current request, declarations and operand grants. The domain owns the
object and its proof, lifetime, storage and cleanup.

Principal-owned state can survive reconnect to the same host. Connection-owned
state requires the original live lease. A policy revision changes current
authority while the host identity stays stable. In-memory state is bound
to that host. Current filesystem operations remain synchronous and use the
existing dispatcher, registration and native guards.

See [Execution Identity Backends](execution-identity-backends.md) and ADR-015.

## MCP compatibility boundary

The core is protocol independent. The MCP adapter owns all revision-specific wire behavior.

The production policy supports both exact revisions for direct STDIO.
BL-219 builds on the BL-204 conformance and BL-212 schema baselines.
Each admitted composition has separate versioned SHA-256 catalog and
instruction identities. The registry admits views against an immutable route
set, which captures effective policy, backend and root generation. Every use
binds current trusted context before lookup, and invocation rechecks the
operation's own requirements. The identities carry only effective content
and exact revision. Modern qualified projections advertise private freshness.

<!-- mcp-activation-contract:v1 -->

| Activation condition | Required value |
|---|---|
| Advertised revisions | `2025-11-25`, `2026-07-28` |
| Transport | direct STDIO |
| Tasks extension | disabled and unadvertised |
| Conformance | exact revision |
| Schema dialect | JSON Schema Draft 2020-12 |
| Catalog fingerprint | deterministic effective content and exact revision |
| Cache scope | private unless proven principal/profile-independent |
| Security | client metadata and cache hints grant no authority |
| Public activation | all prerequisites and explicit matrix entry |
| Activation owner | BL-219 |

<!-- /mcp-activation-contract -->

FlashGate names protocol paths by exact revision:

- **`2025-11-25` initialization path:** `initialize`/`notifications/initialized` behavior and the current wire/result contracts;
- **`2026-07-28` stateless path:** no initialization handshake or protocol-level session; each request carries protocol version/capabilities in `_meta`, the server implements `server/discover`, and results/cache metadata follow the final revision;
- **future revisions:** each receives an explicit protocol-matrix entry and adapter/test delta. No future revision implicitly inherits every `2026-07-28` behavior merely because it is newer.

One binary/process may support multiple exact revisions concurrently while all domain services remain protocol-neutral. Revision dispatch must never become an authorization boundary: OS/transport identity, server policy, principal/root/profile/backend bindings, and current generation remain authoritative.

The migration keeps FlashGate's own Go MCP adapter. Official MCP SDKs and schemas are interoperability/conformance references; adopting a runtime SDK dependency requires a separate dependency/architecture decision.

Version 1.0 protocol work includes:

- an exact supported-revision matrix covering both STDIO revisions and any later qualified routes;
- revision-specific opening/dispatch and incompatibility behavior;
- `2026-07-28` per-request `_meta`, mandatory `server/discover`, `UnsupportedProtocolVersion`, result `resultType`, response `serverInfo`, and list `ttlMs`/`cacheScope`;
- deterministic tool catalogs and exact-revision fingerprints;
- full JSON Schema 2020-12 validation;
- final Tasks Extension evaluation/mapping without mixing the 2025 experimental lifecycle;
- bounded fallback for clients without optional extensions/resources;
- deprecation awareness for Roots, Sampling, and Logging.

MCP annotations, discovery, client metadata, extension negotiation, and cache state never grant authorization.

## Payload, resource, and token efficiency

![Measurement dimensions cover responsiveness, resource cost, useful work, agent interaction and transport overhead.](../assets/diagrams/efficiency-measures.svg)

Efficiency is a release quality attribute, not informal optimization.

Primary measurements:

- startup and p50/p95 latency;
- idle/peak memory;
- CPU time and allocations;
- calls per workflow;
- bytes scanned/read/written;
- useful payload bytes;
- result and complete response bytes;
- wire amplification;
- approximate tokens per useful byte;
- tool/schema/instruction bytes and tokens;
- proxy/service IPC overhead.

The tool result contract separates payload kind, transfer mode, and lifecycle
state. An inline result can carry ordered text or media parts with
adapter-derived byte-size metadata. The adapter owns envelope encoding and
checks the registered variant and object size before serialization.

- small metadata may use compact text/structured parity;
- structured pages use compact metadata and requested fields;
- heavy text appears once plus metadata;
- binary/media uses bounded content or an opaque result/resource handle;
- later delivery mechanisms use identity-bound handles, paging/streaming, TTL,
  and negotiated resource links with bounded fallback.

Domain events feed the revision/transport mechanisms for MCP notifications.
The owners of subscriptions, delivery, and activation are bound in
[architecture traceability](planning/architecture-traceability.md).

The server must avoid unnecessary parse/serialize/copy cycles across proxy/service boundaries.

Efficiency mechanisms include pagination, filtering, sorting, field selection, ranges, batching, bounded trees, targeted edits, dry-run, atomic/conditional writes, output cursors, and compact profile-specific server instructions.

Version 1.0 fingerprints and content identities provide compact integrity and
change evidence. Authorization remains independent. By default, `verify_paths`
returns compact item results in input order, summary counts and the
[aggregate verification outcome](planning/implementation-contract.md#authorization-units-and-verification-outcomes).
Additional mismatch details are bounded and optional. When a caller requires
a fresh or strong proof, the filesystem domain re-evaluates the current
metadata or content evidence required for that proof.

Conditional read/not-modified contracts are release-unassigned under `BL-217`. They may accept a prior content identity/snapshot and omit unchanged payload, but every call still repeats current principal/profile/root/capability/path checks. An internal identity/content cache is an optional bounded implementation optimization: it is scoped to the relevant execution context, safely invalidated, semantically transparent when disabled, and never turns knowledge of a hash into access.

See [Efficiency Improvement Plan](planning/efficiency.md).

## Native OS adapter policy

Copy and write share one domain completion contract for admitted bytes,
native effects and finalization. The registry passes through the native
observations and the execution binding keeps an observed effect separate
from result release. MCP and audit project that boundary independently.
See the [filesystem decision](adr/filesystem-abstraction.md#file-transfer-completion).

The [BL-220 adapter selection policy](planning/tool-adapters.md#bl-220-adapter-selection)
prefers Go and native OS interfaces. An external executable needs the shared
typed execution and Managed Process boundary, with proven identity, effective
enforcement and bounded behavior. Version 1.0 product runtime excludes
interpreter adapters. Development and administrator scripts stay outside
that runtime. The [source gate](testing.md#native-runtime-source-gate) checks
the current product dependency graphs. Later runtime owners prove actual
launch, OS enforcement and mode behavior under their own acceptance.

The [future tool and adapter plan](planning/tool-adapters.md) binds planned names
to their implementation owners. Each owner maintains its portion of the
inventory and applies the
[BL-215 budget contract](planning/implementation-contract.md#bl-215-catalog-and-entry-budget-binding).
MCP names stay in the adapter, core operations stay in the owning domain, and
Windows/Linux or archive-format details stay in platform adapters. The optional
public agent skill (`BL-350`) is one portable guidance surface with a small
strategy core and progressively loaded capability references. The binary
embeds the same source the agent reads. Explicit local CLI management handles
one selected installation, while MCP startup and runtime use the existing
public tool and authorization contracts.

## Runtime and deployment model

One repository and one primary binary remain the baseline.

The [native CLI contract](adr/runtime-modes.md#native-cli-contract) gives
that binary one typed invocation, argument validator and dispatcher.
Selection runs at process entry. MCP calls continue through the shared
request path behind each admitted transport. BL-223 delivers explicit direct
STDIO, the typed exit contract and the common `service <verb>` grammar.
Managed roles activate under their own
owners. BL-395 owns initial setup and BL-373 owns existing configuration
administration.

![Direct STDIO reaches the local core today. Planned proxy or automatic mode reaches the system service through a named pipe or Unix socket.](../assets/diagrams/deployment.svg)

Version 1.0 modes:

- `stdio`;
- `proxy`;
- `auto`;
- system `service`.

Release-unassigned modes:

- Linux user service;
- Windows per-user host;
- internal per-user worker.

The endpoint is local-only. No TCP/HTTP/remote-host listener is included. `auto` never installs, elevates, or falls back after managed authorization/policy/version denial.

## Host-process ownership and lifecycle

![Version 1.0 target. Definitive loss ends client-owned sessions or proxy edges, while SCM or systemd owns persistent service lifetime.](../assets/diagrams/host-lifecycle.svg)

This section defines the accepted Version 1.0 target. The current direct STDIO
entry projects its loop termination and audit cleanup with one host deadline.
BL-224 and BL-341 own the remaining process-root coordination and cross-mode
lifecycle behavior.

| Mode or role | Authoritative owner | Lifetime | Loss behavior |
|---|---|---|---|
| Direct `stdio` | MCP transport session / client launch | Session-scoped | Bounded shutdown after definitive transport or verified owner loss |
| `proxy` / proxy path of `auto` | Client-side MCP transport session | Session-scoped lightweight edge | Close service connection, cancel connection-owned work, bounded exit |
| Direct fallback of `auto` | MCP transport session / client launch | Session-scoped | Same as direct `stdio` |
| `service` | Windows SCM or Linux systemd | Persistent across clients | Normal client disconnect does not stop the service |
| Future user host | User-host supervisor | Policy-persistent | Supervisor lifecycle |
| Future worker | FlashGate broker/service | Broker-owned | Bounded shutdown after verified control-channel or negotiated lease loss |

Exactly one transport-neutral process-root lifecycle coordinator receives
definitive EOF/transport-close, broken-pipe, negotiated protocol shutdown, OS
stop, verified owner/control-channel loss, and explicitly negotiated lease
expiry signals. The first signal stores a typed reason, stops intake, cancels
session/connection-owned work, and performs bounded drain and cleanup. Host
adapters report signals. Operations/Jobs and Managed Process cleanup remain
with their respective domain owners and use time remaining under one
absolute host deadline after root cancellation.

The direct baseline is one full FlashGate process per active MCP client
transport. The shared-service baseline is one persistent full service plus one
lightweight edge proxy per active client transport. Multiple processes are not
an error by themselves; workers and managed children must be explicitly
classified.

Lifecycle evidence is bounded and secret-safe. It records instance/mode/PID
plus process-start identity, verified owner state, client identity where
available, service generation or connection ID, activity/request counts,
shutdown initiation, reason detail, scope, phase and outcome. It records
service state and process exit separately. Instance classifications include `ACTIVE_SESSION`,
`EXPECTED_PERSISTENT_SERVICE`, `SHUTTING_DOWN`, `DEFINITELY_ORPHANED`,
`SUSPECTED_STALE`, `EXITED_CLEANLY`, or `EXITED_FORCED`. PID alone, process
age, idle/CPU/request-count heuristics, or singleton assumptions never
authorize termination. Ambiguous live-owner/live-transport cases remain
`SUSPECTED_STALE` and are not automatically killed.

See [ADR-017](adr/host-lifecycle.md) for the
normative contract and BL-341 in [BACKLOG.md](../BACKLOG.md) for the later
technical implementation.
## Audit and trace architecture

![The current audit foundation correlates bounded authorization decisions, admitted intent and observed outcomes in a protected store.](../assets/diagrams/audit-correlation.svg)

The [structured audit lifecycle](audit-lifecycle.md) binds the direct STDIO host
to one transport-neutral recorder per process and one protected persistent
store per configured server. The existing BL-236 request sequence and runtime
namespace supply correlation. Decision, intent and outcome have separate
capture points.

The [catalog denial boundary](audit-lifecycle.md#catalog-denial-auditing)
uses the common recorder bound to the catalog's exact policy. It captures the
decision before an operation route is selected. Dispatchers retain operation
decisions, native intent and outcomes. BL-224 retains host and transport
composition ownership. Each additional route follows its
[implementation and activation gate](planning/tool-adapters.md#22-implementation-and-activation-gate-for-productive-routes).

BL-166 ships bounded, configurable audit defaults with deterministic
acceptance. BL-244 owns quantitative comparison and tuning for native
platforms and runtime modes.

Audit events are bounded, redacted, and correlation-aware. They include both requested caller and effective backend identity where relevant.

Version 1.0 defines:

- immutable event/correlation IDs;
- proxy/service/backend/job/process correlation;
- rotation and retention;
- maximum buffer/disk use;
- slow/full sink behavior;
- log-injection protection;
- redaction before output;
- privacy-safe group/policy identifiers;
- no full file content, credential, token, unredacted command line, or unnecessary host path.

A heavy telemetry runtime is not mandatory. Optional standard trace-context propagation may be supported behind the compact internal correlation model.

## Release and supply-chain architecture

The [release lifecycle](prerelease-publication.md#release-lifecycle) applies
the audit and documentation rules at freeze and binds the reviewed candidate
to the existing publication adapter. It verifies the original provider
release and public downloads before recording completion.

![Version 1.0 target. Native artifacts with bound archive and checksum hashes, supply-chain evidence, reproducible validation and verified delivery support release acceptance.](../assets/diagrams/release-evidence.svg)

Version 1.0 release evidence includes:

- native Windows/Linux artifacts;
- version/help and platform verification;
- checksums;
- SBOM and dependency inventory;
- build provenance;
- signing plan and configured signing where available;
- reproducible-build comparison;
- [pinned and validated CI workflows](workflow-pinning.md);
- no silent automatic update;
- atomic update/rollback guidance;
- direct/proxy/service and cross-project benchmark artifacts.

### Build identity and native metadata

The BL-364 distribution retrofit extends the
completed BL-363 publisher to exactly five uploaded assets for every release,
including existing v0.3.0: four original verified platform archives plus shared
`SHA256SUMS`. The checksum file uses deterministic GNU-compatible LF records
from the four original archive hashes, one entry each. Consumers can download
and verify only their platform archive plus `SHA256SUMS`. Original archive
hashes, actual GitHub digests and downloaded bytes must agree in the pipeline.
No separate `.sha256` files, release-notes SHA-256 section, public evidence assets,
additional public release manifest or permanent release ledger. Complete
BL-248/255/262 verification and required temporary evidence remain, with no
raw-evidence retention duty beyond regular Actions retention. Preserve
`VERSION + SourceCommitSHA + ArtifactSHA256` and completed BL-262/363.

GitHub-generated source downloads are excluded. Lightweight tags retain exact
version/source parity. BL-364 adds no mandatory signed provenance or signing keys
and activates no Artifact Attestations or Immutable Releases. Independent
release-unassigned owners BL-366 (Completed SBOM security management) and
BL-367 (Planned GitHub Artifact Attestations) block no release. See their
[bindings](planning/implementation-contract.md#release-unassigned-security-task-bindings).
Historical normalization requires exact original/provider checks, separate
authorizations for checksum upload and deletion of 36 existing additional assets,
one-shot/readback, and unchanged four original archives/tag/source/prerelease
identity. The original v0.3.0 40-asset publication remains history. The adapter
projects five public assets while retaining full internal evidence checks;
its internal plan is not a public asset. The implementation and independent
technical review are accepted; actual historical normalization and public
download parity are accepted, so BL-364 is Completed. The current release has
five assets, and its separately approved cumulative notes retain a distinct
[notes identity](prerelease-publication.md#implementation-and-availability).
There is no automatic workflow dispatch or new mutation authority. See the
[BL-364 contract](planning/implementation-contract.md#bl-364-planning-binding)
and [release boundary](planning/release-scope.md#accepted-distribution-target-for-all-releases).

The accepted release foundation is `BL-255 -> BL-262 -> BL-363`, reusing
completed BL-245 version/tag/changelog semantics and BL-248 verification.
BL-255 owns candidate verification and local exact-byte promotion; BL-262 owns
supply-chain and rollback evidence. BL-363 established the explicit GitHub
publication boundary. [Regular publication](planning/implementation-contract.md#regular-release-publication)
uses that boundary before Version 1.0 with the same verified assets and one-shot
controls. BL-263 owns the separate Version 1.0 product gate.

The BL-255 candidate lane reads root `VERSION`, runs the existing BL-248
platform validators, reproduction comparison and archive leak scan. Native
archive jobs consume the four original archives on matching hosts and bind
executed CLI and MCP checks to their exact bytes. The manifest job then binds
four target records in a strict manifest. Each record links the original archive,
sibling checksum and v2 leak report. It checks the report's two input digests
against the original bytes. Local promotion copies those verified
files into one immutable version/source/manifest-hash directory, checks source
and destination SHA-256, and may update a separate mutable `current` alias.
The candidate CI lane has only `contents: read`; publishing remains BL-363.

The candidate and supply-chain producers share a local stage-directory promotion
helper. Windows may retry only Win32 errors 5 and 32, within eight total calls
and a two-second retry-control window. Each follow-up revalidates bound directory
and ancestor identities, target absence and the producer's complete stage
verification. Other platforms retain one rename. Alias and remote operations
retain their existing policies; this helper is not a general filesystem retry layer.

Build/verification stays read-oriented. The current tag-gated
`release-build.yml` has `contents: read` and produces temporary Actions
artifacts. BL-363 implements a distinct minimally privileged publication path
consuming a verified immutable `VERSION + SourceCommitSHA + ArtifactSHA256`
candidate and BL-262 evidence, without publication-time build/rebuild/repackaging
or silent asset replacement. Finalize release-relevant source and dated
canonical changelog notes before public candidate freeze; `v<VERSION>` must
point exactly to its SourceCommitSHA. Remote readback binds release, tag,
the explicitly approved publication class, Latest status, evidence and assets. The existing releaseaudit CLI owns the
preflight and state machine; a narrow GitHub adapter owns provider calls.
Build and verification jobs retain read-only permissions; only the manual
publication job requests release-write permission. Its job token cannot satisfy
GitHub's additional workflow-write condition when frozen-target workflow bytes
differ from the default branch. The publication contract defines a separate
explicitly authorized manual publish-only reconciliation using existing CLI
authority, with full-draft byte verification and no upload or write retry.
This introduces no automatic fallback or product dependency. The first public
prerelease, v0.3.0, passed independent publication and public-byte acceptance.
Known drafts are read directly by immutable release ID; the release list is
retained for conflict detection. A separate empty-draft continuation binds a
new human approval to one exact ID and the unchanged original publication
manifest. It reuses the existing verifier and one-shot transfer sequence, never
recreates a release or resumes a partial asset set, and verifies public downloads
without a privileged credential. These are publication-tooling changes only.
The adapter separates upload response media negotiation from raw request-body
media type. A typed numeric upload status reaches the existing CLI HOLD
boundary without forwarding provider or file-close text or changing one-shot
execution behavior.
See [prerelease publication](prerelease-publication.md) and
[release scope](planning/release-scope.md).

`internal/version` is the canonical runtime build-information model.
Controlled builds resolve SemVer, numeric Windows file version, commit,
canonical source time, modified state, Go toolchain, target, and public
architecture once and inject the same values into CLI output, platform
metadata, and a statically inspectable in-binary build manifest.

Windows builds generate a temporary architecture-specific `.syso` resource
through `cmd/versioninfo`, then remove it on success or failure. Linux retains
standard Go/VCS information and Go/ELF build IDs. Static manifest and
normalized icon-frame validation are repository build tools, not runtime
dependencies. Deterministic ZIP or TAR.GZ construction, exact-content/type
verification, checksums, two-build comparison, and leak checks are build-time
concerns and add no runtime interpreter dependency.

See [Build and release metadata](build-metadata.md) and [File and product metadata decisions](adr/product-metadata.md).

## Open-source, providers, and protocol extensions

The Version 1.0 core and all public FlashGate contracts remain vendor and consumer neutral. They have no organization-specific infrastructure, private control-plane, machine-local workflow, proprietary credential or permission, or particular agent-product prerequisite. Consumer policies may use FlashGate above this boundary but have no product authorization role; historical development provenance is non-operative.

External FlashGate providers and modules are release-unassigned. Their future origin or support label never weakens central identity, capability, root, limit, audit, and adapter controls.

MCP protocol extensions are separate negotiated wire features and do not imply a FlashGate provider runtime.

## Planned work

Authoritative tasks and status are in [BACKLOG.md](../BACKLOG.md).

**Implementation sequence.**

1. Reuse the completed result, wire metrics, response-size, catalog budget, and native-adapter foundations. The remaining platform and release work follows the backlog.
2. Extend the completed configuration, policy, context, authorization, catalog, audit, and state foundations through the remaining catalog and protocol owners. Follow the applicable [hard predecessors](planning/architecture-traceability.md#core-policy-context-catalog-and-state-foundation).
3. Build the Operations lifecycle under BL-084–BL-089 and one bounded result store, then dependent Operations work, resource handoff, and conditional MCP Tasks mapping. Payload and resource CI follows the metrics and handoff contracts.
4. Extend filesystem, search, process, typed execution, and system domains on that foundation.
5. Implement local runtime/service modes and pass Version 1.0 security, performance, supply-chain verification, compatibility, and documentation gates.

## Separate architecture decisions

- conditional read/not-modified optimization;
- per-user worker implementation;
- persistent user-scoped hosts;
- ripgrep/index accelerators;
- deprecated MCP Roots compatibility for a demonstrated supported `2025-11-25` client need;
- external PID/input and interactive shell decisions;
- network information;
- provider ecosystem.

Remote transport, product splitting, interpreter-based core operation, or unrestricted dynamic plugins require separate ADRs, threat models, and backlog packages.

## Related documents

- [Version 1.0 scope](planning/release-scope.md)
- [Roadmap](roadmap.md)
- [Security model](security.md)
- [Efficiency improvement plan](planning/efficiency.md)
- [Execution identity backends](execution-identity-backends.md)
- [Native runtime and service plan](planning/runtime-modes.md)
- [ADR directory](adr)
- [ADR-017: Host process ownership and lifecycle](adr/host-lifecycle.md)

## Release supply-chain tooling

BL-262 extends cmd/releaseaudit and the existing four-target candidate manifest
consumer. One unsigned contract-version-1 index binds a deterministic SPDX 2.3
source inventory and four in-toto Candidate-Verification statements to BL-255 identity and BL-248
verification/reproduction evidence. A separate complete bundle carries original
candidate files and committed source inventory inputs. The index anchors the
original manifest, which binds each target's v2 leak evidence. Supply Chain and
Publication independently verify the carried originals against their trust anchors.
Standalone v1 metadata scans have their own scope. The historical adapter verifies
the original v0.3.0 publication plan and retains its original report contract.
Both publication channels consume the current evidence authority. BL-263 owns
stable release closure. Signing providers and deployment/service rollback are separate
boundaries. See [artifact verification](artifact-verification.md#native-supply-chain-evidence).

BL-366 extends the same CLI with four small consumer responsibilities: a
verified inventory/source reader, bounded OSV advisory transport and snapshots,
deterministic offline correlation, and report/exception consumption. It reuses
the complete verifier rather than generating another SBOM. Candidate and
confirmed-success publisher steps are informative and preserve existing
integrity gates, credentials, permissions and five-asset distribution. No
runtime dependency or finding-state service is introduced. See
[dependency security assessment](security-assessment.md).
