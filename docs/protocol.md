# MCP Protocol and Local Transport Architecture

## Status

This document distinguishes the current implemented protocol from the accepted Version 1.0 target. It does not advertise a protocol revision or extension until implementation and compatibility tests pass.

## Current implementation

The [machine-readable MCP protocol matrix](mcp-protocol-matrix.json) is the
canonical list of currently advertised revisions and their direct STDIO
targets and effective profiles. Both revisions use the
same execution and authorization core on direct STDIO. The supported profiles
are the effective read and write compositions, including their qualified
restrictive selections. The active extension set is empty.

| Revision | Direct STDIO | Opening | Discovery freshness |
|---|---|---|---|
| `2025-11-25` | Windows and Linux AMD64 and ARM64, read and write | `initialize` handshake | Legacy wire schema |
| `2026-07-28` | Windows and Linux AMD64 and ARM64, read and write | Optional client `server/discover` probe | Private 24-hour freshness for qualified list and discovery results |

[BL-384](planning/implementation-contract.md#bl-384-native-arm64-ci-and-release-validation)
binds both revisions to native ARM64 validation. AMD64 denotes the x86-64
instruction set across processor vendors. The matrix describes direct STDIO
revision availability. Other transports and compositions require their own
activation evidence.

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

The current server:

- communicates through UTF-8 JSON-RPC messages over STDIO;
- implements `initialize`, `ping`, `tools/list`, and `tools/call` plus the accepted initialized notification behavior;
- advertises the exact supported legacy and stateless revisions;
- uses deterministic tool ordering;
- validates request envelopes and method parameters before dispatch;
- writes protocol messages only to stdout;
- uses a typed result contract for every registered tool and transmits file
  text and directory entries once;
- exposes successful `outputSchema` definitions for all admitted tools;
- exposes explicit `readOnlyHint`, `destructiveHint`, `idempotentHint`, and `openWorldHint` annotations for every current tool;
- Returns expected registered-tool failures as `isError:true` results with one compact JSON text block containing `category`, `message` and an optional filesystem `effect`. Error results omit `structuredContent`. Request failures, unavailable names and internal failures use JSON-RPC errors. See the [error contract](tools.md#machine-readable-tool-errors).

![Current STDIO sequence with optional ping, revision initialization, tool discovery, then a tool call and its authorized result or error.](../assets/diagrams/protocol.svg)

The implemented `2025-11-25` annotation values are:

| Tool | Read-only | Destructive | Idempotent | Open world |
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

These values are discovery metadata, not authorization. They do not affect registration, profile/capability decisions, root or path checks, security policy, or execution identity. `write_file` and `copy_path` remain non-idempotent at the tool level because their `overwrite:true` variants can replace existing targets.

`flashgate-mcp --version` and `flashgate-mcp --version --verbose` are pre-protocol CLI exits. They print build identity and terminate before reading MCP input. During normal server operation, stdout remains reserved exclusively for JSON-RPC protocol messages.

### Strict messages and frame limits

![STDIO frames and JSON-RPC envelopes pass bounded validation. The complete response envelope has an independent limit.](../assets/diagrams/frame-validation.svg)

STDIO reads one LF-terminated message at a time. CRLF is accepted and both
delimiter bytes count toward `max_message_size`. An oversized frame can be
discarded through its LF within a further 64 KiB of input. The next frame is
then read independently. An unfinished frame, an exhausted discard budget or
an I/O failure ends the connection. A blocking standard input read still
depends on the host or peer to unblock it.

The shared parser permits exactly one JSON value with valid UTF-8 and Unicode
escapes, including literal or escaped U+FFFD. It rejects duplicate object
names at any depth, including escape-equivalent names, and bounds input by
bytes, 64 levels and 262,144 tokens. Large scalar strings remain subject to
the configured frame, argument and file limits. Every MCP request is an
object with JSON-RPC version `2.0` and a method. If supplied, `params` and
`_meta` are objects. Extension fields remain eligible where the revision
schema allows them. Tool-specific argument objects are closed by their schema.

`tools/call` accepts ordinary requests and descriptive `_meta` entries. A
`task` parameter requests legacy task augmentation. `requestState` and
`inputResponses` carry stateless multi-round-trip continuations. FlashGate
returns `Invalid params` before dispatch if any of these parameters is
present, including null values or parameters from the other revision.

Requests have a string or integer ID. A missing ID identifies a notification
after envelope validation. A null, fractional or otherwise invalid ID is
rejected. Valid IDs retain exact string or integer identity on the response.
Legacy clients keep their IDs unique within the session. Stateless clients
keep them unique across outstanding requests. Direct STDIO handles one
request at a time and keeps no connection-wide history of completed IDs.

Every response fits `max_response_size` with its envelope, ID, result or error,
revision fields and final LF. Where a result cannot fit, the server can send
a bounded correlated internal error. If a valid error cannot fit with its
required data or ID, the connection ends. Output loss can follow an observed
native effect. The server never retries the operation to obtain another receipt.

### Ping receiver

The [MCP ping utility](https://modelcontextprotocol.io/specification/2025-11-25/basic/utilities/ping)
returns `result: {}` with the request's original ID on the `2025-11-25` STDIO
path, before or after initialization and under either tool profile. The
[revision schema](https://modelcontextprotocol.io/specification/2025-11-25/schema#pingrequest)
allows omitted `params` or an object. Optional `_meta` is an object, and an
optional `progressToken` is a string or integer. Malformed parameters return
`-32602`. Notifications without an ID are ignored.

The receiver runs independently of the tool catalog and does not emit
progress notifications or initiate pings. Valid `2026-07-28` requests
return `-32601` because that revision
[removed ping](https://modelcontextprotocol.io/specification/2026-07-28/changelog).

## Version 1.0 runtime transports

The same native binary supports four public roles:

| Mode | External MCP side | Internal side |
|---|---|---|
| `stdio` | JSON-RPC/MCP over stdin/stdout | direct in-process core |
| `proxy` | JSON-RPC/MCP over stdin/stdout | authenticated local service protocol |
| `auto` | JSON-RPC/MCP over stdin/stdout | service when safely compatible; otherwise direct STDIO only for absence/unavailability cases allowed by policy |
| `service` | Named Pipe on Windows or Unix Domain Socket on Linux | core through selected execution backend |

The local service transport is not a remote MCP endpoint. It is a versioned local IPC contract with OS-derived peer identity, endpoint ACLs/ownership, bounded framing, handshake, feature negotiation, deadlines, cancellation, and explicit error mapping.

## Auto-mode fallback

Auto mode must distinguish:

- no compatible service endpoint present;
- endpoint transiently unavailable;
- authorization denied;
- policy denied;
- protocol/feature incompatible;
- service configuration invalid.

Only explicitly allowed absence/unavailability cases may fall back to direct STDIO. Authorization, policy, identity, or compatibility rejection must fail closed and must never be bypassed by direct fallback. Auto mode never installs a service, requests elevation, or changes policy.

## Revision-specific protocol entry and negotiation

![Direct STDIO supports both exact MCP revisions with effective read and write profiles on Windows and Linux AMD64 and ARM64. The legacy revision uses initialization and the modern revision uses stateless requests.](../assets/diagrams/revision-paths.svg)

Version 1.0 uses exact revision-specific paths rather than one permanent generation abstraction.

For the `2025-11-25` initialization path:

- retain the `initialize`/`notifications/initialized` contract while that revision is supported;
- validate `protocolVersion`, `clientInfo` and `capabilities`, and accept normal
  requests only after the initialization response has been written and a valid
  initialized notification has arrived;
- keep ping available before and after the handshake and ignore non-dispatched
  notifications without sending them a response;
- reply with the supported `2025-11-25` revision when a client proposes a syntactically valid but unsupported revision through `initialize`;
- select only behavior defined and implemented for that revision;
- preserve current clients until an explicit later deprecation/removal decision.

For the `2026-07-28` stateless path:

The adapter selects this path from each request's reserved `_meta`. Missing
or malformed required metadata on `server/discover` returns `InvalidParams`
(`-32602`). An unsupported request revision returns
`UnsupportedProtocolVersion` (`-32022`) with the endpoint's supported set in
`data.supported`. A client using `2025-11-25` still opens through
`initialize`. Each modern request stands on its own.

- do not use `initialize`, `notifications/initialized`, or a protocol-level MCP session;
- require the request's `_meta` protocol version and client capabilities, with client information treated only as self-reported compatibility/diagnostic metadata;
- implement `server/discover` as required by the revision, while allowing clients to invoke ordinary RPCs without a prior discovery call;
- return `UnsupportedProtocolVersion` for unsupported requested revisions with the exact supported revision set;
- stamp server identity in result `_meta` as defined by the revision;
- emit the revision-required `ttlMs`/`cacheScope` on cacheable list/read results, including `resources/read` when resources are exposed;
- deliver opted-in tool/prompt/resource list-change and `resources/updated` notifications only through a client-opened `subscriptions/listen` stream on this revision; `resources/subscribe`/unsolicited-notification compatibility behavior remains confined to the `2025-11-25` initialization path;
- negotiate only explicitly supported extensions.

The current server exposes only tools, with no list-change, prompt, or resource
capability. Therefore `subscriptions/listen` is unavailable; it advertises no
change stream and maintains no notification queue. The active MCP extension set
is empty. Later resource/list capabilities require their own owner work.

## Server instructions

`initialize` on MCP `2025-11-25` returns the English `instructions` string
for its active tool catalog. MCP `2026-07-28` returns the equivalent field
in `server/discover` with its completion, metadata and freshness fields.

The view is selected from the trusted request context and its exact revision.
Tool or operation exclusions remove the associated guidance, including advice
for individual variants of tools that stay visible. A valid empty catalog
retains general scope and authorization guidance. An unbound context fails
the entry request. Authorization remains with server policy.

The [entry limits](planning/efficiency.md#compact-server-instructions) apply
to the decoded string, the escaped JSON-RPC result, and the complete framed
response. An entry that exceeds a limit fails under the bounded response
contract.

## Tool discovery

![Discovery lists tools for the effective context. Each call checks its current declaration, authorization and native operands independently.](../assets/diagrams/discovery-invocation.svg)

Direct STDIO serves `tools/list` from the same admitted view used to resolve
`tools/call`. An allowed direct call does not depend on prior discovery.
Activation validates a composition independently of the individual principal.
Each request derives its view from the trusted ingress assignment to that
composition. Server-side reuse requires a current private binding to the
effective policy, resource context, runtime generation, route, representation,
and revision. Each tool call independently checks its current authorization
and operand binding.

The internal catalog fingerprint identifies the exact revision and ordered
effective tool definitions, including schemas, annotations, and eligible
operation variants. The separate instruction fingerprint identifies the exact
revision and rendered instruction text. Principal, policy, resource binding
and runtime generation affect the trusted composition and its eligibility for
reuse. Different private bindings can yield the same visible content and
fingerprints. Digest equality grants no permission or private cache reuse.

On the `2026-07-28` path, qualified static direct STDIO views return
`ttlMs: 86400000` and `cacheScope: "private"` for `tools/list` and
`server/discover`. Generic or mutable views return zero freshness. The legacy
path uses its own wire schema. Clients treat freshness as an efficiency hint.
Future negotiated change notifications require their own supported capability.

## Tool result classes

![Small metadata, structured collections and text use their designated MCP result fields. Each payload appears once and the result adapter enforces independent limits.](../assets/diagrams/result-classes.svg)

Each tool declares its successful variants at registration. The contract
separates the metadata, structured, text, and binary/media payload kinds
from transfer mode (inline, paged, or resource) and lifecycle state
(complete, partial, or pending). The current adapter enables complete inline
variants. It rejects unimplemented modes and states at registration.

The central adapter serializes the declared object and ordered content parts.
Small metadata can be duplicated as compact JSON within 8 KiB. Larger
metadata and structured collections use a fixed text summary with the object
in `structuredContent`. Text and inline image/audio parts appear once in
`content`. The adapter derives their separate `{"size":…}` object from the
aggregate raw byte count. The current filesystem tools emit UTF-8 text and
structured objects. See [filesystem tools](tools.md#successful-mcp-result-envelope)
for their precise wire locations.

Object shapes are closed and their encoded sizes are checked before
serialization. Raw payload limits apply before wire encoding. The
transport applies its independent encoded-response limit to the full envelope.
Over-limit results fail closed. Compatibility text never raises a limit or
repeats file text, entries, or media. `outputSchema` describes the successful
structured object and is checked against actual result variants by CI.

Wire encoding is revision-specific. The qualified `2026-07-28` path adds its
`resultType` and result `_meta` in the revision adapter. Its
`"input_required"` value belongs to the revision's Multi Round-Trip Requests
pattern. Domain result objects remain revision-independent.

Notifications and true streaming use separate revision and transport
mechanisms. Tool domains supply data or events. Feature owners add negotiated
delivery and end-to-end tests before advertising support.

All handles are opaque, random, expiring, and bound to principal, root, profile, capability set, execution backend, service instance, and operation ownership. Host absolute paths are never encoded into public URIs.

## Large-result resources

Version 1.0 may expose identity-bound URIs such as:

```text
flashgate://result/<opaque-id>
flashgate://operation/<opaque-id>/result
flashgate://process/<opaque-id>/stdout
```

The exact URI and MCP resource mapping are finalized by the relevant contract task. Reading a resource repeats authorization and state-binding checks. Inline thresholds, TTL, paging, deletion, and client fallback are explicit. On `2026-07-28`, any cacheable `resources/read` result carries the revision cache hints and any `resources/updated` delivery uses `subscriptions/listen`; a `2025-11-25` `resources/subscribe` contract is not silently reused on the `2026-07-28` stateless path. Large binary data is not Base64-embedded by default.

## Errors

The protocol adapter maps domain errors without exposing host paths, raw OS errors, command lines, credentials, or internal identifiers. Version 1.0 defines stable machine-readable tool-error data while preserving negotiated-client compatibility.

Errors distinguish at least:

- invalid arguments;
- unavailable capability/tool;
- authentication or authorization denial;
- path/root/policy denial;
- not found or conflict;
- unsupported operation or backend;
- resource/limit/queue exhaustion;
- cancellation/deadline;
- incompatible protocol/extension/service version;
- unexpected internal I/O failure.

No error permits auto-mode fallback after an authorization, policy, identity, or compatibility rejection.

## `2026-07-28` stateless path and Tasks planning

Version 1.0 architecture does not bind durable authorization or operation ownership solely to one transport connection. The `2026-07-28` path must process each request from its own metadata and current server state; an STDIO process or IPC connection is not a conversation/session authority. Server-side state is addressed through identity-bound handles and survives only within explicit TTL and lifecycle rules.

Current calls execute synchronously. BL-210 owns the first implementation of
the final `io.modelcontextprotocol/tasks` extension on `2026-07-28`, using
the [Tasks compatibility and execution contract](planning/implementation-contract.md#final-tasks-compatibility-and-bounded-execution).
It requires independently functional polling before any notification
decision. BL-400 owns the subsequent notification analysis.

Deprecated MCP Roots, Sampling, and Logging are not architectural dependencies. FlashGate named roots are server configuration and authorization objects, not client-provided trust roots.

## Host lifecycle and connection ownership

EOF or transport close is a host-lifecycle event, not a public tool result.
Direct STDIO needs no proprietary MCP heartbeat: normal EOF, definitive
transport failure, supported explicit shutdown, or an OS stop signal enters
the process-root bounded shutdown path defined by ADR-017.

Lease or heartbeat behavior is permitted only as internal, versioned, and
explicitly negotiated IPC between FlashGate-controlled proxy/service or future
broker/worker peers. It is never silently inferred from public MCP traffic.
Every proxy connection has a connection/session ownership identity. Disconnect
cancels and cleans connection-owned work and partial results, but does not stop
the persistent SCM/systemd service.

Principal-owned state can survive a reconnect to that same live host. A fresh
authenticated request and a compatible revision-specific action must pass
the [retained-state admission contract](planning/implementation-contract.md#bl-239-execution-context-state-binding).
Reauthorize each release from a stream, page or buffered notification at the
actual delivery boundary. Resolved tools share the opaque handle errors.
Independent methods use the error contract of their exact revision. Direct
STDIO lifetime follows its session-scoped host. A replacement host has no
automatic access to state kept in the previous host's memory.

## Limits and backpressure

Every transport enforces bounded:

- frame/message and argument bytes;
- response and inline payload bytes;
- connection count;
- per-principal and global concurrency;
- queue depth and wait time;
- cursor/result/job/process handles;
- buffered stdout/stderr and IPC data;
- deadlines and cancellation propagation.

Slow readers cannot cause unbounded memory growth. Overload behavior is deterministic, auditable, and fair across principals.

## Compatibility and release rule

The supported protocol/extension matrix is a released artifact. A specification publication date alone does not change FlashGate behavior. Adding or removing a revision, extension, tool schema, representation, or error contract requires implementation, snapshots, positive and negative compatibility tests, documentation, and migration policy.

## Related documents

- [MCP conformance validation and snapshots](mcp-conformance.md)

- [Architecture](architecture.md)
- [Version 1.0 scope](planning/release-scope.md)
- [Efficiency plan](planning/efficiency.md)
- [Runtime and service plan](planning/runtime-modes.md)
- [Execution identity backends](execution-identity-backends.md)
- [ADR-013](adr/mcp-compatibility.md)
- [ADR-014](adr/runtime-modes.md)
