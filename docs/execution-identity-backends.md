# Service Execution Identity Backends

## Status

**Accepted architecture. Direct STDIO uses the current-process backend.**

This document refines the native service architecture. ADR-015 is binding. `BACKLOG.md` remains authoritative for implementation status.

## Decision summary

FlashGate uses a hybrid per-root execution-identity architecture:

| Variant | Description | Version 1.0 |
|---|---|---|
| A | OS access through a dedicated FlashGate service account and explicitly granted service roots | Planned under BL-237 |
| B | Broker-managed worker process under the authenticated user's OS identity | Interface and threat model only |
| C | In-process impersonation inside the shared service process | Permanently excluded |

The hybrid decision separates **caller authorization** from **effective OS execution identity**. A caller may be authorized to use a root even though the operating system operation is performed by the service account. Both identities are visible in audit records.

## Identity model

Every request carries an immutable server-created execution context:

```text
ExecutionContext
├── caller principal ID
├── caller origin and group/security attributes
├── effective policy identity, profile and grants
├── ordered typed resource operands and per-operand requirements
├── functional operation requirement and effective risk ceiling
├── execution backend ID and effective OS identity
├── service instance/generation
├── request/correlation ID
├── protocol/transport context
└── deadline and resource budget
```

Identity values come from trusted server configuration and OS peer information. They are not accepted from ordinary proxy payload fields.

### Caller principal

The caller principal answers:

- who connected;
- which groups or mapped policy identities apply;
- which profiles, roots, and capabilities are authorized;
- which quotas and ownership rules apply;
- who requested the action for FlashGate audit purposes.

### Effective execution backend

The execution backend answers:

- under which OS identity the operation runs;
- which OS permissions are actually evaluated;
- how process, file, temporary-resource, and child-process limits are applied;
- how the operation is isolated and terminated.

## Runtime-mode matrix

| Runtime path | Caller identity | Effective OS identity | Backend | Status |
|---|---|---|---|---|
| Direct STDIO | Inherited process credentials | Local process credentials | `current-process` | Active |
| Proxy to Version 1.0 system service | Named Pipe/Unix socket peer | Dedicated FlashGate service account | `service-account` | Planned |
| Future service user-worker root | Named Pipe/Unix socket peer | Worker launched under that user's identity | `user-worker` | Planned |
| Future per-user host | Owning user | Owning user | `current-process` | Planned |

`current-process` is not service Variant C. It is ordinary direct execution under the process's existing identity and performs no impersonation.

## Current direct dispatch

The MCP router passes the accepted revision into the bound filesystem adapter.
Direct startup derives the caller from the effective Unix IDs and groups or
the Windows process token. Inherited STDIO relies on the local launch
boundary. It does not establish a separate peer credential for the MCP client
or its client metadata. The adapter creates a server correlation ID for each
invocation.

`internal/fsapp` translates the eight filesystem operations into domain
commands. `internal/execution` carries caller provenance, the immutable
effective policy identity, checked requirements, ordered operands, selected
backend and effective identity, runtime generation, revision and budget.
Go context carries cancellation and deadline. The dispatcher checks the
existing functional and resource grants before the registered backend runs.
Copy binds read on its source and write on its target in addition to the
complete functional requirement. Move binds write on both operands. Both
operations still require the same root.

The current-process backend matches the exact operation, operands and policy
to the native registry. PathGuard and the native filesystem still enforce
identity, aliases, access, file types, exclusions, budgets and configuration
protection. The in-process pre-effect receipt check stays separate from the
typed command. Dispatch accepts only completion bound to that invocation.
Unknown or unregistered selections fail closed. The production composition
registers only `current-process`.

BL-159 owns central authorization and BL-239 owns retained state. BL-237 owns
the dedicated service backend. BL-238 and BL-240 own authenticated typed
delegation and real native worker execution. Simulated dispatch proves the
application contract. Native launch still requires the working-directory
proof and an independently supported native enforcement boundary.

## Planned service root configuration model

Each system-service root has an administratively controlled execution backend.

Illustrative service policies associate an administrator-selected shared root
with the dedicated service account and a caller-specific profile. A future
worker design may authorize a root under the verified user's scope. These
are planned policy relationships. The [current configuration reference](configuration.md#named-roots)
defines the implemented named-root fields.

Planned Version 1.0 behavior:

- `service-account` is supported;
- `user-worker` is a reserved planned value and must be rejected as unsupported if enabled;
- callers cannot select or override the backend in a tool call;
- backend changes require administrative configuration and validation;
- root IDs and relative paths remain the public tool contract.

## Backend-neutral architecture

The application dispatcher uses opaque identity bindings. OS credential
acquisition, service managers and peer authentication belong to the platform
and transport adapters.

Conceptual dependency flow:

![OS peer authentication and policy precede backend selection. The Version 1.0 service account and separately gated user worker share domain operations and platform adapters.](../assets/diagrams/principal.svg)

The exact Go interfaces remain implementation details, but the separation must support:

- backend registration by stable internal ID;
- startup validation of configured roots;
- capability checks before backend dispatch;
- context, deadline, cancellation, and budget propagation;
- normalized safe errors;
- identity-bound handles, result resources, temporary paths, and audit records;
- no domain or MCP contract changes when Variant B is later added.

## Variant A — service-account roots

### Required behavior

The system service runs under a dedicated restricted account:

```text
Windows: dedicated service account or virtual service account
Linux:   dedicated flashgate user/group
```

The account receives OS access only to explicitly configured service roots and required runtime/log directories.

The service must not use `LocalSystem` or `root` as an unreviewed convenience default.

### Authorization flow

```text
1. Derive caller from local IPC peer credentials.
2. Map caller to FlashGate policy and profile.
3. Resolve root ID and verify caller authorization.
4. Verify root uses service-account backend.
5. Apply per-principal and global quotas.
6. Execute under the service account's existing OS identity.
7. Record requested caller and effective service identity separately.
8. Bind any handles/results to the complete execution context.
```

### Advantages retained

- lowest memory and CPU overhead;
- one service process and shared immutable configuration;
- straightforward Windows/Linux implementation;
- simple service hardening;
- strong fit for shared project and application data;
- stable behavior without user login tokens or PAM/session dependencies.

### Known limitations

- personal user files require explicit ACL access for the service account;
- native filesystem audit attributes changes to the service account, not the requesting user;
- user-specific network credentials, certificate stores, encrypted files, and profiles are generally unavailable;
- broad service-account ACLs increase impact if the service is compromised.

These limitations are accepted for Version 1.0 and must be documented for administrators.

## Variant B — per-user worker

Variant B is architected in Version 1.0 but implemented later.

### Planned topology

![Planned per-user worker. Local IPC reaches the broker, then authenticated internal IPC reaches the worker that runs under the user identity.](../assets/diagrams/worker.svg)

The worker remains the same native FlashGate binary in an internal non-public role. No interpreter is introduced.

### Contract to define in Version 1.0

The Version 1.0 design must specify:

- worker identity and principal binding;
- Windows token/session acquisition constraints;
- Linux UID/GID, supplementary groups, environment, home, and session behavior;
- broker-to-worker authentication and framing;
- worker startup, reuse, idle expiry, restart, and shutdown;
- per-user process, CPU, memory, file, handle, and output quotas;
- child-process containment through Windows Job Objects and Linux cgroups/systemd scopes where available;
- credential and environment minimization;
- crash and partial-operation behavior;
- version and feature compatibility;
- worker log and audit correlation;
- prohibition of cross-user worker reuse;
- failure behavior when no valid user session/token can be obtained.

### User-worker implementation gate

Variant B may be implemented only after:

- Version 1.0 service-account mode is stable and benchmarked;
- the Windows and Linux threat models are approved;
- native user identity acquisition is proven without storing user passwords;
- resource cost per worker is measured;
- worker pooling/reuse does not weaken identity isolation;
- tests demonstrate no cross-user handle, cache, output, environment, or filesystem access.

## Variant C exclusion

FlashGate does not impersonate a caller inside the shared multi-threaded Go service process.

Reasons:

- thread-affine OS impersonation is difficult to reason about with goroutine scheduling;
- reversion failures can contaminate unrelated requests;
- cancellation, nested calls, callbacks, logging, and asynchronous cleanup complicate correctness;
- Linux credential switching in a shared process is not an equivalent safe cross-platform model;
- worker processes provide a clearer OS security and failure boundary.

No future implementation may add shared-process impersonation without replacing ADR-015 through a separate explicit security decision.

## State and cache binding

![The current retained-state foundation binds origin and authority. Each planned public handle or cursor requires current admission at later use.](../assets/diagrams/retained-state.svg)

The following objects must be bound to the full execution context:

- operation/job handles;
- managed process handles;
- process-output cursors;
- search cursors;
- large-result/resource handles;
- temporary files and staging directories;
- cached metadata or authorization-sensitive results;
- cancellation requests;
- audit correlation.

The [retained-state contract](planning/implementation-contract.md#bl-239-execution-context-state-binding)
separates stable principal or connection ownership, immutable originating
scope, current authority, and domain validity. Each later action uses its
own declaration and preserves the original subject and ordered operands.
The native identity is the actual backend or worker instance. A reconnecting
edge or a compatible policy revision can leave this identity intact. A
replacement host or worker requires separate proof-bound recovery.

An authorization-sensitive cache keeps private scope and current disclosure
checks. A public fingerprint is an integrity or view comparison value.
Recompute or invalidate cached evidence when the consumer's source, query,
projection or effective catalog is incompatible.

## Quotas and fairness

![Version 1.0 target. Caller-owned quotas, global and per-domain limits, and fair scheduling protect shared service capacity.](../assets/diagrams/resource-fairness.svg)

Version 1.0 system-service mode combines:

- global limits;
- per-domain limits;
- per-principal concurrent-operation limits;
- per-principal queue limits;
- per-principal stored-result and temporary-byte limits;
- process and command limits;
- rate limits for repeated denials or malformed requests;
- fair scheduling that prevents a single caller from consuming all workers.

Service-account execution does not make all callers one resource owner. Quotas remain caller-specific.

## Audit model

Every security-relevant event records bounded fields such as:

```text
caller_principal
caller_groups_hash or policy mapping ID
effective_profile
root_id
execution_backend
service_effective_identity
operation/tool
capability decision
request/correlation ID
result category
resource counters
duration
```

Sensitive raw group memberships, tokens, full paths, command lines, file contents, and credentials remain redacted or omitted.

For Variant A, administrators must understand that native OS filesystem auditing sees the service account. FlashGate audit supplies the requesting caller attribution.

## Testing requirements

Version 1.0 tests include:

- service-account root allow and deny cases;
- caller allowed/denied independently of service-account ACL access;
- service-account ACL denied even when FlashGate policy allows;
- cross-principal handle/result/cache denial;
- service restart invalidates stale state;
- per-principal quota and fairness tests;
- audit contains both caller and effective backend identity;
- unsupported `user-worker` configuration fails closed;
- no impersonation APIs or shared-process credential switching path exists;
- Windows and Linux endpoint identity cannot be spoofed by payload fields.

Variant B activation tests additionally cover worker identity, session/token behavior, groups, environment, crash isolation, resource isolation, and cross-user denial.

## Related documents

- [ADR-015](adr/execution-identity.md)
- [Native runtime and service plan](planning/runtime-modes.md)
- [Security model](security.md)
- [Architecture](architecture.md)
- [Version 1.0 scope](planning/release-scope.md)
- [Authoritative backlog](../BACKLOG.md)
