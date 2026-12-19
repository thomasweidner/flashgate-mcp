# Native Multi-Mode Runtime and Local Service Plan

## Document status

**Accepted Version 1.0 target architecture.** Direct STDIO is available
today. Proxy, auto and system service are target modes.

The authoritative service tasks are `BL-221` through `BL-244` plus BL-341 in [BACKLOG.md](../../BACKLOG.md), with release-unassigned tasks `BL-232` and `BL-240`. ADR-014 defines the multi-mode runtime, ADR-015 defines the hybrid execution-identity architecture, and ADR-017 defines host-process ownership and lifecycle.

Version 1.0 delivers direct STDIO and system-service operation with Variant A service-account roots. It includes the interfaces and threat model for Variant B but does not implement user workers or persistent user-scoped hosts.

## Objective

FlashGate MCP is delivered as one native compiled Go executable per platform:

```text
Windows: flashgate-mcp.exe   native PE executable
Linux:   flashgate-mcp       native ELF executable
```

Normal operation requires no Python, PHP, Node.js, Java, or another interpreter layer. The same executable supports direct MCP operation, a client-facing proxy, automatic local-service discovery, and operating-system-managed service hosting without duplicating the FlashGate core.

## Current state

The implemented runtime is:

![The current MCP client launches a child process and communicates with the FlashGate core over JSON-RPC on STDIO.](../../assets/diagrams/runtime.svg)

Current properties:

- one native Go binary;
- direct STDIO only;
- one process per MCP client launch;
- no service installation;
- no Named Pipe or Unix Domain Socket;
- no remote listener;
- current filesystem operations run under the launching process identity.

All service, proxy, auto, identity-backend, and large-result behavior in this document is planned.

## Planned host ownership and lifecycle contract

| Mode or role | Authoritative owner | Expected lifetime | Definitive loss behavior |
|---|---|---|---|
| Direct `stdio` | MCP transport session / client launch | Session-scoped | Bounded shutdown after definitive transport or verified owner loss |
| `proxy` / proxy path of `auto` | Client-side MCP transport session | Session-scoped lightweight edge | Close service connection, cancel connection-owned work, bounded exit |
| Direct fallback of `auto` | MCP transport session / client launch | Session-scoped | Same as direct `stdio` |
| `service` | Windows SCM or Linux systemd | Persistent across clients | Client disconnect does not stop the service |
| Future user host | User-host supervisor | Policy-persistent | Supervisor lifecycle |
| Future `worker` | FlashGate broker/service | Broker-owned | Bounded shutdown after verified control-channel or negotiated lease loss |

One process-root lifecycle coordinator receives normal EOF/transport closure,
unrecoverable pipe failure, supported explicit protocol shutdown, OS
stop/termination, verified owner/control-channel loss, and explicitly
negotiated lease expiry. The first definitive signal wins and drives one
bounded path: stop intake, reject new session/connection work, cancel owned
work, drain, invoke Operations/Job and Managed Process cleanup through their
respective owners, terminate only actually owned child trees, remove temporary
resources, emit bounded secret-safe evidence, and exit under one absolute host
deadline. Domain cleanup inherits the remaining time. ADR-017 defines the
initiating reason, scope, phase and outcome evidence. ADR-014 defines the
separate process exit and service-status projection.

PID alone is never ownership authority. Process age, idle time, low CPU,
absence of requests, and apparent duplicate instances are not orphan proof.
A retained or duplicated pipe handle can delay EOF, a long-lived app server or
wrapper can outlive a logical agent, and a live proxy-service connection does
not prove that agent is alive. If owner, transport, and process still appear
live and no negotiated lease/control contract proves loss, classify the
instance as `SUSPECTED_STALE` and do not terminate it automatically.
`DEFINITELY_ORPHANED` requires conclusive ownership and transport evidence.

Direct mode expects one full FlashGate process per active MCP client transport.
The implemented service model will expect one persistent full service plus one
lightweight edge proxy per active client transport. Additional workers or
managed children must be explicitly classified and diagnosable.

The shared-service layer solves repeated heavy startup, multi-client service
sharing, connection/principal-bound resource cleanup, SCM/systemd supervision,
and generation-based stale-handle invalidation. It does not prevent a leaked
edge proxy, prove logical-agent lifetime, force EOF past a retained pipe, or
make an idle-timeout safe.

BL-341 owns implementation of this contract together with the native transport and service owners. BL-241 owns the complete integrated Windows/Linux validation
matrix. ADR-017 is normative.
## Version 1.0 runtime modes

### Direct STDIO

```text
flashgate-mcp
flashgate-mcp --mode stdio
```

The no-argument form is available today. BL-223 delivers the explicit form.

Requirements:

- no administrative installation;
- no persistent background host;
- MCP JSON-RPC on stdin/stdout;
- diagnostics only on stderr;
- core runs in the same process;
- OS access uses the launching process's current identity;
- current no-argument behavior remains compatible.

Direct STDIO is the Version 1.0 non-admin path.

### Proxy

```text
flashgate-mcp --mode proxy
```

![In the Version 1.0 target, the client uses STDIO to reach the proxy, which contacts the system service through versioned local IPC.](../../assets/diagrams/proxy.svg)

Requirements:

- proxy stdout remains MCP-only;
- proxy contains no domain authorization decision;
- caller identity comes from the service's OS peer inspection, not a proxy payload claim;
- request/response sizes, cancellation, deadlines, and reconnect behavior are bounded;
- service version/capability mismatch produces an explicit safe failure;
- public tool contracts do not differ solely because proxy mode is used.

### Automatic mode

![Version 1.0 target. Auto uses direct STDIO only after confirmed managed-endpoint absence with explicit fallback policy. A present failing endpoint stays on the selected route.](../../assets/diagrams/auto-fallback.svg)

```text
flashgate-mcp --mode auto
```

Version 1.0 discovery order:

1. explicitly configured local endpoint;
2. platform system-service endpoint;
3. direct STDIO only after confirmed managed-endpoint absence with the
   explicit `direct-if-absent` policy.

The proposed user-host endpoint may later be inserted before direct fallback.

The fallback policy values are `disabled` and `direct-if-absent`. A
present endpoint stays selected even if the connection or request fails.

| Condition | Version 1.0 behavior |
|---|---|
| Managed endpoint absence is positively established | Direct STDIO allowed only under `direct-if-absent` |
| Absence is uncertain or the policy is `disabled` | Stop without starting direct STDIO |
| Compatible endpoint accepts connection | Use proxy path |
| Access denied or caller unauthorized | Fail closed; no direct fallback |
| Service policy denies profile/root/capability | Return denial; no direct fallback |
| Proxy/service protocol incompatible | Fail closed; no direct fallback |
| Present endpoint is unhealthy, silent, overloaded or changed | Fail closed on the selected route |
| Connection is lost after a mutation request | Report the actual known outcome or uncertainty. Do not retry automatically. |
| Service installation/elevation would be required | Stop without installation, elevation, or a change of route |

`auto` never triggers UAC, sudo, service installation, scheduled-task creation, or another state-changing privilege workflow.

### System service

```text
flashgate-mcp --mode service
```

The operating system starts and supervises the service. It accepts multiple authorized local clients through platform IPC and dispatches every request through the same domains, policies, limits, and OS adapters used by direct mode.

Version 1.0 service execution uses Variant A only:

- dedicated least-privilege service identity;
- administratively configured service roots;
- explicit OS ACL grants to that identity;
- caller-specific FlashGate authorization and quotas;
- no shared-process impersonation;
- unsupported user-worker roots fail closed.

## Release-unassigned runtime modes

### User-scoped persistent host

Accepted later work:

- Linux `systemd --user` service;
- Windows per-user background host using an explicit user-context startup mechanism;
- owner-only local endpoint by default.

This is not required for Version 1.0 because direct STDIO already supports non-admin users. The Windows host must not be described as a Windows Service unless it is registered with SCM.

### User-worker execution backend

Accepted later work uses the same binary in an internal broker-owned role.
Its activation owner defines and validates the private invocation under the
common typed entry contract. Version 1.0 defines the backend boundary and
security contract.

## Platform integration

### Windows system service

Version 1.0 components:

- Service Control Manager lifecycle adapter;
- explicit install, uninstall, start, stop, and status operations;
- local Named Pipe;
- restrictive pipe security descriptor and OS-derived peer identity;
- dedicated service account or reviewed virtual service account;
- explicit service-root ACL documentation;
- graceful bounded drain/cancel on stop;
- recovery policy without restart loops;
- Windows Event Log or approved service-safe destination;
- optional Windows Job Objects for child-process limits.

#### Windows SCM identity contract

| Identity | Binding value |
|---|---|
| User-facing SCM display name | `FlashGate MCP` |
| Executable filename | `flashgate-mcp.exe` |
| Canonical product name | `FlashGate MCP` |
| Current canonical PE file description | `FlashGate MCP Server` |
| MCP implementation name (`serverInfo.name`) | `flashgate` |

The user-facing display name and the technical identities are separate
contracts. The exact visible spelling is `FlashGate MCP`, with uppercase `F`
and `G`, one space between `FlashGate` and `MCP`, and all-uppercase `MCP`.
This requirement does not change the executable filename. During later
implementation, validation must determine and document which identity each
relevant Windows surface displays, including Services, PowerShell/SCM queries,
and the applicable Task Manager views. A surface that technically displays the
image filename may therefore show `flashgate-mcp.exe` without constituting an
automatic failure. Where Windows supports a user-facing service or product
name, it must display `FlashGate MCP`.

Changing the accepted PE `FileDescription` value `FlashGate MCP Server` is not
part of this documentation task. If implementation validation later proves
that this field must change for a required surface, the implementation task
must update the canonical metadata decision, tests, and documentation
consistently.

The service must not run as LocalSystem merely because it simplifies access.

Shared-process caller impersonation is prohibited. Future user identity execution uses a separate worker process if implemented.

### Linux system service

Version 1.0 components:

- systemd unit and optional socket unit only if justified;
- dedicated `flashgate` service user/group;
- Unix Domain Socket in an approved runtime directory;
- restrictive ownership and mode;
- peer UID/GID/PID acquisition;
- stale-socket and single-instance handling;
- journald integration;
- graceful bounded stop;
- hardening such as `NoNewPrivileges`, `PrivateTmp`, `ProtectSystem`, `ProtectHome`, capability minimization, and restricted writable paths;
- cgroup/systemd limits for service and child processes where applicable.

The executable remains a native ELF binary. systemd is supervision, not an interpreter dependency.

## Local IPC contract

The proxy/service protocol is internal, local-only, bounded, and versioned.

It defines:

- framing and maximum frame size;
- handshake and internal protocol version;
- build/service identity and compatible version window;
- feature negotiation;
- request/response correlation;
- cancellation and deadlines;
- streaming, paging, or resource-handle frames;
- per-connection and per-request concurrency;
- overload and quota responses;
- disconnect and partial-result behavior;
- safe normalized errors;
- proxy/service upgrade order;
- audit/trace correlation identifiers;
- graceful shutdown indication;
- service generation used to invalidate stale handles.
- connection/session ownership identity and disconnect cancellation;
- an optional, versioned lease/heartbeat only when both FlashGate-controlled
  peers explicitly negotiate it.

The IPC protocol is not a second public MCP contract and does not become a remote RPC framework.

Direct STDIO requires no proprietary MCP heartbeat. A normal proxy disconnect
cleans connection-owned service state but does not stop the persistent service.

Payload-heavy responses follow the single-transmission rule. The proxy must not deserialize and reserialize large content unnecessarily when a bounded forwarding path is possible.

## Core and adapter boundaries

![Version 1.0 adapters resolve the principal, evaluate policy and select an execution backend before entering shared domain services and native adapters.](../../assets/diagrams/runtime-layers.svg)

Rules:

- transport and host adapters contain no domain business logic;
- domain services do not know whether a request arrived through STDIO or IPC;
- MCP types stay above the core boundary;
- local IPC types stay above domain services;
- authorization occurs before backend dispatch;
- backend selection comes from trusted root policy;
- execution context is immutable once dispatch starts;
- no duplicated domain implementation by runtime mode or backend;
- adding Variant B later does not change public tools solely because identity handling changes.

## Hybrid execution identity

### Version 1.0 decision

- Direct STDIO: uses the active `current-process` application backend;
- Variant A service-account backend: implementation and native activation under BL-237;
- Variant B user-worker backend: interface and threat model only;
- Variant C in-process impersonation: excluded.

Every request has:

- authenticated caller principal;
- groups/policy mapping;
- effective profile and capability;
- root ID;
- selected execution backend;
- service generation;
- correlation ID;
- resource budget and deadline.

### Root policy

In the planned service model, an administrator assigns the named root
`shared-projects` to an existing absolute data directory. The authorized
service-account execution backend and caller policy are separate decisions.
The [current configuration reference](../configuration.md#named-roots)
describes the implemented named-root syntax.

A future `user-worker` value is reserved but rejected as unsupported when enabled in Version 1.0. Tool input cannot select the backend.

### Variant A request flow

1. Authenticate the local IPC peer through OS credentials.
2. Map the principal to allowed profiles and roots.
3. Resolve the root ID and service-account backend.
4. Apply capability, risk, path, and resource policy.
5. Reserve per-principal and global capacity.
6. Execute under the dedicated service identity.
7. Return bounded result or identity-bound handle.
8. Audit caller and effective backend identity separately.

### Identity-bound state

The [retained-state contract](implementation-contract.md#bl-239-execution-context-state-binding)
applies to these domains:

- operation/job handles;
- managed process handles;
- process/search cursors;
- large-result/resource handles;
- temporary data;
- cancellation rights;
- authorization-sensitive caches;
- audit correlation.

Each object has immutable origin scope, principal or connection ownership,
and a domain lifetime. Each action uses the current policy and native proof.
A same-host reconnect can preserve principal-owned state. A connection close
ends its lease. Direct STDIO exits with its transport-owned host. A true host
restart loses any in-memory state, and later recovery requires a verified
domain contract.

## Authorization and resource governance

Minimum Version 1.0 requirements:

- derive caller identity from the OS;
- reject identity payload claims;
- allowed users/groups and policy mapping;
- read-only default when no explicit profile is selected;
- server-side capability/root/policy checks;
- per-root execution backend fixed by configuration;
- global, per-domain, and per-principal concurrency limits;
- global and per-principal queue limits;
- fair scheduling and starvation prevention;
- per-principal stored-result, temporary-data, process, and output limits;
- safe overload and rate-limit errors;
- cross-principal handle/cache/resource denial;
- endpoint replacement, race, symlink, and stale-object protection;
- no auto fallback after managed denial;
- no local privilege-escalation path.

## Configuration

The [BL-233 configuration baseline](../adr/runtime-modes.md#configuration-contract)
delivered the single TOML file per instance, its
[template](../flashgate-config.toml), and the [configuration reference](../configuration.md).
Consume the [BL-374 protection contract](../security.md#configuration-trust-and-protection)
in each implemented host and backend. Provisioning and permissions belong to
the OS and its administrators. The service opens its own role-selected file.
The proxy cannot choose the service source, and no client, mode, worker or
service identity may bypass the protected read, disclosure or mutation boundary.
BL-395 owns [explicit first-run provisioning](implementation-contract.md#bl-395-safe-first-run-provisioning-and-configuration)
using the BL-233 template and validator. BL-223 owns common native CLI
mode and lifecycle semantics. Provisioning can ship with portable STDIO
independently of managed modes. BL-373 owns the planned administrative
core for explicitly authorized local CLI and MCP adapters. The BL-380
`check` command uses the same validator
for direct runtime diagnostics. BL-228 and
BL-229 consume the typed endpoint settings, timeouts,
compatibility policy, and managed-required or fallback-allowed behavior.
Endpoint discovery does not search for configuration files. Configuration
denial stops startup before the endpoint fallback rules apply.

BL-230 and BL-231 provision the secure role default or bind an explicit
trusted absolute path during installation. Their service integration owns
the account, runtime directories, update, and rollback behavior. BL-232
uses the executing user's configuration path. The service owns its caller
and profile mappings, root backend, capability, and limit policies, using
the effective configuration. Secrets stay out of process arguments and logs.
BL-243 documents the configuration and installation paths actually supported.
BL-241 and BL-242 validate the source and protection through native enabled
roles and shipped artifacts, including default and explicit service paths,
configuration failure before discovery, caller/backend parity and negative
mutation cases. Planned roles acquire this evidence when implemented.

## Logging, audit, and tracing

| Mode | Protocol output | Diagnostics/audit |
|---|---|---|
| Direct STDIO | MCP on stdout | redacted stderr |
| Proxy/auto client process | MCP on stdout | redacted stderr/client log |
| Windows service | local IPC only | Event Log or approved service log |
| Linux service | local IPC only | journald |

Version 1.0 audit lifecycle defines:

- immutable event and correlation IDs;
- caller and effective backend identity fields;
- rotation and retention;
- maximum buffer/disk use;
- behavior when the sink is slow or full;
- log-injection prevention;
- redaction before emission;
- correlation across proxy, service, backend, job, child process, and OS operation.

A mandatory heavy tracing runtime is not required. A compact internal trace context is sufficient; optional standard trace-context propagation may be added without becoming a core dependency.

## CLI delivery and management

The [native CLI decision](../adr/runtime-modes.md#native-cli-contract) owns
invocation, flag meanings, mode rejection and process exits. BL-223 delivers
the common dispatcher and direct mode. The managed-mode owners activate
their own distinct destinations only after their native admission and
lifecycle gates pass.

BL-223 owns the [common grammar and semantics for service management](../adr/runtime-modes.md#common-service-management).
The planned verbs cover the explicit system service scope:

```text
install
uninstall
start
stop
status
```

BL-230 and BL-231 activate these same operations and map their typed outcomes
to SCM and systemd. Both test explicit effects, status-query and service-state
separation, and bounded native recovery without implicit effects or fallback.
BL-395 and BL-373 retain their separate setup and administration commands.

The implemented offline `skill` commands already use the native binary.
BL-223 migrates them through the same entry as other explicit commands
while preserving scope selection, outputs and native permissions. See the
[skill retrofit](implementation-contract.md#bl-223-native-cli-and-lifecycle-contracts)
for the owning acceptance. BL-398 separately defines negotiated Skills over
MCP delivery of the embedded package.

User-scope management and internal worker syntax require their respective owner acceptance.

## Packaging and supply chain

Version 1.0 release outputs include native binaries and applicable service assets:

- systemd unit templates;
- Windows service management support;
- example system configuration;
- uninstall and rollback instructions;
- checksums;
- version/build metadata;
- SBOM and dependency inventory;
- build provenance;
- signing plan and configured signing where available;
- reproducible-build comparison;
- no silent auto-update.

Portable extraction and direct STDIO remain possible without an installer.

## Validation strategy

### Unit and contract tests

- mode parsing and lifecycle;
- endpoint discovery/fallback matrix;
- IPC framing, limits, handshake, and version mismatch;
- principal resolution and payload-identity rejection;
- root/backend selection;
- service-account backend behavior;
- identity-bound handles and resources;
- per-principal quotas and fairness;
- single-file selection, trust checks, startup rejection, and redaction;
- shutdown and cancellation;
- typed exit projection, early rejection of unavailable modes, and mode
  dispatch separate from MCP request handling;
- unsupported user-worker configuration.

### Windows/Linux integration tests

- Named Pipe ACL and Unix socket ownership/mode;
- OS peer identity;
- service start/stop/restart/status;
- stale endpoint cleanup;
- concurrent clients;
- client disconnect during work;
- service restart and stale handle denial;
- unauthorized and cross-user access;
- FlashGate policy allow but OS service-account ACL deny;
- no elevation from client modes;
- protocol-clean stdout;
- child-process resource limits where supported;
- one absolute host-shutdown deadline across domains and independent evidence
  for regular, incomplete, forced and unknown shutdown outcomes;
- no in-process impersonation path.

BL-241 also covers normal STDIN EOF and transport closure; broken pipe; client
crash/kill; verified owner death; retained or duplicated pipe handles; long
legitimate idle without false-positive cleanup; OS stop/signal; optional lease
expiry and relevant reconnect/version mismatch; proxy-death cleanup of
connection-owned service state; continued service operation after ordinary
client disconnect; bounded Operations/Job and Managed Child cleanup; PID
reuse; stale instance/registry state; repeated parallel starts/closes; return
to the documented direct/service process baseline; and zero remaining
`DEFINITELY_ORPHANED` hosts or owned children after conclusive loss plus the
bounded shutdown window.

### Compatibility tests

- equal and supported-skew proxy/service versions;
- unsupported version mismatch;
- optional features absent;
- direct/proxy public contract equivalence;
- selected MCP protocol matrix;
- final Tasks Extension behavior if Version 1.0 exposes asynchronous MCP tasks;
- bounded fallback for clients without optional resource-link support.

### Benchmarks

Compare direct STDIO, proxy, and service for:

- startup and first response;
- p50/p95 latency;
- idle and peak memory;
- CPU time and allocations where measurable;
- request/response/IPC bytes;
- useful payload and wire amplification;
- concurrent-client behavior;
- fairness and overload;
- restart/reconnect cost;
- service-account backend overhead.

Version 1.0 also includes the pinned cross-project filesystem benchmark.

## Service capability and evidence boundaries

<a id="spr-059--architecture-contracts-identity-and-security"></a>

### Architecture, contracts, identity and security

Technical owners: `BL-221`–`BL-225`, `BL-234`–`BL-235`, `BL-237` and `BL-238`.
Reuse the delivered `BL-233`, `BL-236`, `BL-239` and `BL-166` contracts.

Deliverables:

- multi-mode threat model;
- CLI/lifecycle and IPC specifications;
- configuration/discovery/logging contract;
- hybrid execution-identity architecture;
- backend-neutral interfaces;
- Variant A account/root model;
- Variant B contract and threat model;
- identity-bound state model;
- audit lifecycle and correlation.

<a id="spr-060--transports-and-version-10-system-hosts"></a>

### Transports and Version 1.0 system hosts

Technical owners: `BL-226`–`BL-231` and `BL-341`.

Deliverables:

- Windows Named Pipe;
- Linux Unix Domain Socket;
- proxy mode;
- safe auto mode;
- Windows SCM system service;
- Linux systemd system service;
- Variant A service-account root execution.
- cross-mode host-process ownership, deterministic shutdown, instance
  diagnostics, typed exit classification, and orphan prevention.

`BL-232` user-scoped hosts and `BL-240` user workers have separate release-unassigned implementation and activation.

<a id="spr-061--validation-and-release-readiness"></a>

### Validation and release readiness

Technical owners: `BL-241`–`BL-244` plus applicable CI/release/documentation tasks through `BL-263` and `BL-315`.

Deliverables:

- multi-client/security/lifecycle/compatibility test suite;
- CI and release validation;
- installation/removal/operation/rollback documentation;
- direct/proxy/service and cross-project benchmarks;
- supply-chain evidence;
- Version 1.0 release decision.

## Version 1.0 acceptance criteria

The service capability qualifies for Version 1.0 when:

- Windows/Linux artifacts are native binaries with no interpreter runtime;
- one executable supports direct, proxy, auto, and system-service roles;
- no-argument direct STDIO remains compatible;
- direct STDIO works without admin installation;
- Windows SCM and Linux systemd services operate under dedicated restricted identities;
- Named Pipe/Unix socket endpoints enforce restrictive access and OS peer identity;
- Variant A service-account roots are implemented and documented;
- Variant B interfaces/threat model exist but enabled user-worker configuration fails safely;
- shared-process impersonation is absent;
- caller authorization and effective OS execution identity are separate and auditable;
- state, caches, resources, and cancellation are execution-context bound;
- per-principal quotas and fairness pass;
- proxy/service compatibility and fail-closed auto behavior pass;
- payload-heavy results are not duplicated;
- stdout remains protocol-clean;
- packaging, rollback, checksums, SBOM/provenance, and administrator documentation exist;
- direct/proxy/service benchmarks pass accepted budgets.

## Out of scope for Version 1.0

- user-scoped persistent hosts;
- Variant B worker implementation;
- in-process impersonation;
- remote TCP/HTTP access;
- cloud-hosted service;
- automatic elevation or installation;
- interpreter runtime dependency;
- separate independently released service/portable products;
- general plugin IPC framework;
- arbitrary shell/script execution.

Any remote transport, product split, or broader provider-isolation mechanism requires a separate ADR, threat model, backlog package, and release decision.

## Related documents

- [ADR-014](../adr/runtime-modes.md)
- [ADR-015](../adr/execution-identity.md)
- [ADR-017](../adr/host-lifecycle.md)
- [Execution identity backends](../execution-identity-backends.md)
- [Efficiency improvement plan](efficiency.md)
- [Version 1.0 scope](release-scope.md)
- [Security model](../security.md)
- [Authoritative backlog](../../BACKLOG.md)
