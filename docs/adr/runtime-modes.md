# ADR-014: Native Multi-Mode Runtime and Local Service Deployment

## Status

Accepted

## Context

FlashGate MCP is currently a native Go executable launched by an MCP client and connected through JSON-RPC over STDIO. This portable model requires no service installation and is suitable for users without administrative rights. Centrally managed environments also need an optional long-running operating-system service for shared lifecycle control, consistent policy, local multi-client access, recovery, and platform logging.

A service-only design would exclude non-administrative users. Separate portable and service products would duplicate bootstrap, configuration, security, release, and maintenance work. A network listener would enlarge the threat surface and is unnecessary for local host operations.

## Decision

FlashGate MCP will retain one repository, one shared local core, and one primary native executable per platform. The same executable is planned to support distinct process roles selected at startup:

- `stdio`: direct MCP JSON-RPC over STDIO with the core in the same process;
- `proxy`: MCP JSON-RPC over STDIO at the client edge, forwarded to a local FlashGate service;
- `auto`: connect to an authorized compatible managed endpoint when present, otherwise use direct STDIO only under the defined safe-fallback rules;
- `service`: operating-system-managed local host serving authorized local clients through platform IPC.

The current no-argument invocation remains direct STDIO for backward compatibility. Future client templates may recommend an explicit `--mode auto` only after the service deployment passes its security, compatibility, test, packaging, and benchmark gates.

The [BL-220 host contract](../planning/tool-adapters.md#bl-220-host-and-transport)
applies to each shipped role. Host integration uses native APIs, and BL-242
tests the actual modes and packaged service assets without an interpreter.
Any separately approved same-binary worker uses the central identity-bound
launch and supervision path. Carry the exact CWD and policy binding into that
path and prove the worker's actual effects under the
[delegated-effects contract](../security.md#process-working-directory-and-delegated-effects).

Windows system hosting will integrate with the Service Control Manager and use a local Named Pipe. Linux system hosting will integrate with systemd and use a local Unix Domain Socket. Linux `systemd --user` hosting and a Windows per-user background host are accepted release-unassigned options. They are not required for Version 1.0 because direct STDIO already provides the non-administrative path. A Windows per-user host must not be described as a Windows Service unless registered with SCM.

The local service transport is an internal versioned IPC protocol. It may carry MCP-compatible messages, but it must define framing, handshake, compatibility, limits, cancellation, errors, disconnect behavior, and feature negotiation independently from an implicit unversioned byte stream. It is local-only and does not add TCP, HTTP, remote-host, or firewall-listener support.

`auto` performs no installation, privilege elevation, UAC prompt, or sudo request. It may fall back to direct STDIO when no managed endpoint is present. It must not silently bypass a present endpoint after authorization denial, policy rejection, protocol incompatibility, or a configured fail-closed condition.

The planned service derives caller identity from operating-system peer information and supplies it to the same BL-236 dispatch used by Direct STDIO. Proxy-supplied identity claims are never authoritative. The service enforces capabilities, roots, read/write policy, limits, concurrency, operation ownership, redaction, and audit policy for every client. ADR-015 targets dedicated service-account roots for Version 1.0, reserves a future per-user worker path, and excludes in-process impersonation. Endpoint ACLs, caller authorization, per-principal quotas, and execution-context binding require approved threat models before implementation.

ADR-017 defines process ownership and bounded lifecycle behavior for direct
STDIO, proxy-edge, and persistent service hosts. It refines lifecycle ownership
without changing the runtime modes accepted by this ADR.

Direct STDIO, proxy edges, and the direct fallback path of `auto` are
session-scoped. SCM/systemd services are persistent and operating-system owned;
a normal client disconnect cancels connection-owned work but does not stop the
service. The shared-service layer reduces repeated heavy FlashGate starts by
leaving one lightweight STDIO edge per active client transport, but it cannot
by itself detect the end of a logical agent, force EOF past retained pipe
handles, or make idle-timeout cleanup safe. ADR-017 and BL-341 are mandatory
lifecycle dependencies of the later BL-226 through BL-231 multi-mode
implementation.
## Rationale

One executable minimizes release and operational complexity while preserving a portable path for every user. Explicit process modes allow platform service integration without coupling the local core to SCM, systemd, Named Pipes, Unix sockets, or STDIO. A local-only proxy keeps compatibility with MCP clients that expect to launch a STDIO server.

The fail-closed fallback rule prevents `auto` from becoming a policy-bypass mechanism. Operating-system-derived peer identity prevents a compromised or user-controlled proxy from asserting privileges it does not have.

## Configuration contract

BL-233 delivered K2, the central typed configuration model in the shared Go
core. See the [runtime configuration reference](../configuration.md) for
the supported TOML schema, current bootstrap checks, and template.
BL-101 uses `[files]` and `[files.<id>]` within that same model,
with explicit `files.default_root_id` and validation of every root before
exposure. BL-103 resolves `profiles.base_profile_id` and optional
`profiles.additional_profile_ids` in the same snapshot. A host must admit the
effective grants under its own measured catalog and wire bindings. See
[ADR-009](capability-profiles.md) for the profile and risk contract.

Each server instance has one authoritative configuration file. The default
location follows the runtime role:

| Runtime role | Default file |
|---|---|
| Direct user operation and future user-scoped service or host | `~/.flashgate/flashgate_config.toml` under the home of the executing user |
| Windows system service | `C:\ProgramData\FlashGate\flashgate_config.toml` |
| Linux system service | `/etc/flashgate-mcp/flashgate_config.toml` |

An explicitly supplied absolute path replaces the role default and must
satisfy the same trust and service boundaries. Service installation can
provision the secure default or explicitly bind an alternate trusted path.
The standard service launch needs no additional path argument. Each process
uses the configuration for its own role. A proxy edge uses the invoking user's
configuration for its routing policy, and the service retains authority over
its own policy and effective configuration.

The loader does not search system, user, executable, or project locations,
merge files, or layer environment overrides over TOML. The [migration guide](../migration.md#root-configuration) maps the
previous `MCP_*` runtime settings to TOML and describes release rollback. Any environment exception requires a specific
decision for its use case.

Missing, invalid, redirected, or untrusted required configuration causes
startup to fail closed without trying another source. Validate the full
configuration before initializing affected runtime functions and pass an
immutable effective configuration to them. Normal MCP startup performs no
configuration writes. BL-395 owns [explicit first-run setup](../planning/implementation-contract.md#bl-395-safe-first-run-provisioning-and-configuration)
for native portable STDIO. BL-223 owns CLI mode selection and lifecycle.
Setup is independent of managed modes and uses the same typed configuration
authority and protected source contract. BL-380 owns local `check`, which uses the same
configuration model and validation before the host starts. An explicitly
selected active files check uses typed local admission through the common
authorizer and backend without claiming a negotiated protocol revision.

### Configuration trust and protection amendment

[BL-374](../planning/implementation-contract.md#bl-374-configuration-trust-and-protection)
implements this accepted target. The role default or an explicit absolute
override selects one source. OS administrators provision it and control
permissions. FlashGate binds the selected object for a consistent, bounded
read. Object binding establishes which bytes the loader validated.
Administrative ownership, ACLs, UID, groups, mode and edit history provide
no additional FlashGate trust test.

The instance publishes one immutable effective snapshot after full
validation. Independent filesystem changes affect a later validated start.
Only explicit, authorized configuration mechanisms may activate another
snapshot during operation. BL-373 owns future native CLI and authorized MCP
configuration management with validated persistence, readback and activation.

The [configuration protection contract](../security.md#configuration-trust-and-protection)
applies to all effects FlashGate initiates, including through another
execution identity under [ADR-015](execution-identity.md). Ordinary MCP
tools deny reads of the selected file and its aliases, prevent derived or
indirect disclosure, and deny protected mutations. The selected object
and path determine the boundary. Normal filesystem grants do not waive
it. BL-373 owns the later explicitly authorized redacted view. BL-374 requires
native Windows and Linux evidence at the read, disclosure and mutation
boundaries before a safely enforceable overlapping root can be used.
FlashGate coordinates its own operations and denies detectable drift before
an effect. An independent adversarial OS process can still redirect a native
effect in a final namespace window the OS cannot bind atomically. That
specific residual is accepted. Helpers and adapters started by FlashGate
remain within its responsibility. Later owners prove their own enforcement
against the same [security contract](../security.md#configuration-trust-and-protection).

BL-106 extends this same bootstrap model with per-policy/root extension and
extensionless fields. Effective values are immutable before filesystem
exposure; there is no global file-type section, second configuration source
or runtime reparse. Explicit unrestricted matching supplies no authorization
and does not waive selected-source protection.

BL-107 resolves the root-specific link boolean at the same bootstrap boundary.
Root overrides replace inherited booleans; the default is false. The retired
global field is rejected. Link policy does not waive role, source, execution
identity or configuration protection.

The planned configuration domains extend Runtime, Endpoints, Protocol, Files,
Profiles, Capabilities, Authorization, Search, Operations,
Results, Resources, Processes, Commands, System, Platform, Services, Scheduling,
Adapters, Providers, Logging, Audit, and Diagnostics. These groups organize
future fields. Each domain owner adds and validates its own fields and
consumers in the central model. Group names alone enable no runtime behavior
or tool registration. Unknown or disallowed security settings cannot confer
rights.

BL-233 provides redacted technical diagnostics with protocol-clean stdout.
BL-166 adds the separate [structured audit lifecycle](../audit-lifecycle.md).
One configured server has one store and budget across its direct processes.
Future role and transport owners reuse the audit contract and prove their
actual caller, execution and store binding.

BL-373 owns planned
[configuration management](../planning/implementation-contract.md#bl-373-authorized-mcp-configuration-management)
through a native CLI and authorized MCP adapters. Both use the same core.
An offline CLI uses trusted local identity, OS permissions and explicit
administrative authority. MCP management requires independent server-side
administrative authority and explicit effective catalog admission.

## Consequences

### Positive

- Users without administrative rights retain direct portable STDIO operation.
- Managed installations can use SCM/systemd lifecycle, recovery, and platform logging.
- MCP clients continue to see a normal STDIO process in direct, proxy, and auto modes.
- One core and executable reduce duplicated code, release artifacts, and configuration drift.
- Local IPC enables multi-client service use without a remote network listener.
- Direct STDIO preserves non-admin use; persistent user-scoped hosting remains an accepted release-unassigned extension.

### Negative

- The binary gains multiple bootstrap and lifecycle paths.
- Local IPC introduces framing, compatibility, authorization, concurrency, and denial-of-service risks.
- Service installation, upgrade, rollback, and endpoint cleanup require platform-specific implementation and tests.
- A privileged service could become a local privilege-escalation boundary if service-account ACLs, caller authorization, backend selection, or principal-bound state are incorrect.
- Proxy and service versions require an explicit compatibility contract.

## Security Impact

The service boundary is security-sensitive. The implementation must:

- use restrictive Named Pipe ACLs or Unix socket ownership/mode;
- derive caller identity from the operating system;
- reject unauthorized clients before tool dispatch;
- enforce server-side capabilities, roots, limits, concurrency, and operation ownership;
- use Variant A dedicated service-account roots for Version 1.0 and avoid LocalSystem/root as an unreviewed convenience default;
- keep secrets and host paths out of errors and logs;
- bind retained state to the original admitted scope, actual host and backend, and its principal or connection owner. Apply current action rights under the [retained-state contract](../planning/implementation-contract.md#bl-239-execution-context-state-binding);
- treat access denial, policy rejection, and version mismatch as fail-closed outcomes;
- keep all endpoints local and add no remote transport;
- require a separate ADR for remote access or a split product architecture.

## Compatibility

- Existing no-argument invocation remains direct STDIO.
- Existing MCP tool contracts are not changed by this decision.
- `stdout` remains exclusively MCP protocol output in `stdio`, `proxy`, and `auto` client-facing operation.
- The internal IPC protocol has its own version handshake and must not assume identical proxy/service builds.
- Managed-mode recommendation is gated by tests and benchmarks against direct STDIO.

## Implementation Guidance

1. Refactor bootstrap so the MCP adapter and core can run behind STDIO or local IPC without duplicating domain logic.
2. Define the CLI, apply the configuration contract, and define endpoint discovery, exit codes, and graceful shutdown.
3. Specify a bounded versioned local IPC protocol before implementing platform transports.
4. Implement and test Windows Named Pipes and Linux Unix Domain Sockets with OS-derived peer identity.
5. Implement proxy and auto behavior, including the fail-closed fallback matrix.
6. Add SCM and systemd adapters using the Version 1.0 service-account backend.
7. Keep independent implementation and activation gates for user-scoped hosting and per-user workers.
8. Complete security, multi-client, lifecycle, compatibility, packaging, rollback, supply-chain, and benchmark gates before broad recommendation.

## Decision Gates

The following details remain implementation decisions within this accepted direction:

- exact CLI subcommand syntax for service/user-host management;
- exact endpoint names and the syntax for binding an alternate absolute configuration path;
- internal IPC framing/envelope format;
- exact dedicated Windows/Linux service-account form and ACL deployment model within ADR-015;
- future per-user worker launch/session/resource-isolation model;
- Windows per-user host startup mechanism;
- proxy/service compatibility window and upgrade order;
- benchmark thresholds for recommending `auto` or managed mode by default.

## Related Documents

- [ADR-003: Use STDIO Transport](stdio-transport.md)
- [ADR-008: Core Reuse, Deployment, and FlashGate Module/Provider Model](core-reuse.md)
- [ADR-015: Hybrid Service Execution Identity](execution-identity.md)
- [ADR-017: Host Process Ownership and Lifecycle](host-lifecycle.md)
- [Architecture](../architecture.md)
- [Security model](../security.md)
- [Native multi-mode runtime and service plan](../planning/runtime-modes.md)
- [Authoritative backlog](../../BACKLOG.md)
