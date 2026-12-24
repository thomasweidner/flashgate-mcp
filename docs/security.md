# FlashGate MCP Security Model

At the MCP boundary, strict JSON and request validation run before typed
operation dispatch. Malformed input, invalid lifecycle and incomplete or
discarded frames acquire no execution authority. Rejected protocol envelopes
produce bounded safe errors. A valid request still passes the independent
authorization, native protection and result-release checks.

Use the [public security policy](../SECURITY.md) for reporting, disclosure
and security support. Use its private reporting route for suspected
vulnerabilities encountered while investigating a product defect. This model
describes implemented security boundaries,
accepted targets and residual risks.

FlashGate MCP currently provides filesystem operations and authorized root
discovery over local STDIO. Filesystem effects are confined to the selected
configured root and subject to server-side authorization.

## Core Security Principles

The launching OS account supplies the current execution identity. FlashGate
enforces authorization inside the server for requests it handles. Host OS
permissions continue to apply at filesystem access.

![Untrusted STDIO enters request validation inside the launching OS account process. Authorization, PathGuard and native operand checks must admit the operation before filesystem access. Invalid or denied requests produce a safe error or filtered result.](../assets/diagrams/security.svg)

The native loader binds one regular file for a consistent, bounded bootstrap
read and validates it before initializing consumers. The host selects the role
and source. OS access controls govern provisioning. See
[runtime configuration](configuration.md#source-and-trust).

Before tool registration, bootstrap validates every effective root and
binds the selected name, loaded identity and relevant directories to all
root filesystems. Overlapping roots can be used where native identity and
mount checks support that binding. Bootstrap denies an unprovable binding
or a changed source identity with `root_not_allowed`. During tool execution,
profile and root access, and hidden-file filtering complement the protection
shared across roots.

### Sandbox Root

The registry resolves each exact ID against the [trusted TOML file](configuration.md#named-roots).
PathGuard confines each relative path to the root identified by that operand.
Every `files.<id>.path` must be absolute, exist, pass policy and resolve to
a directory. An invalid root anywhere in the configuration stops startup.

Expected configuration and root failures use safe categories on stderr and
exit code `6`. Stdout remains empty. Unexpected bootstrap failures use
`startup_failed` and exit code `1`. Diagnostics keep raw roots and
operating-system errors private.

The registry checks the effective profile's grants and risk ceiling and each
operand's required [root access](configuration.md#named-policies) before
invoking the native backend. An absent access list at both policy levels
defaults to `files.read`. The selected configuration's protection still
applies after functional admission. BL-375 path exclusions
also apply independently of functional admission. An overlap,
alias, default ID or available backend supplies no extra rights. A denied
request returns a redacted `access_denied` result without backend dispatch.
Copy requires `files.read` on its source and `files.write` on its target. Move
requires `files.write` on both operands. The current tools require an identical root ID for
each pair. Future delegated effects must preserve the selected root's access
and the protected configuration boundary at the actual effect.

### Filesystem access boundaries

Runtime tools use the `FileSystem` abstraction for data access. Within the
tool path, direct filesystem APIs are confined to `internal/fs`, including:

- `os.ReadFile`
- `os.WriteFile`
- `os.ReadDir`
- `os.Remove`
- `os.Rename`
- `os.Open`
- `os.Stat`

Before that runtime exists, `internal/config` reads the single trusted
configuration source and, on Linux, the local OS account mapping needed to
locate the user default. Those bootstrap reads accept only host-selected
sources and perform their own native source-trust checks.

### Central Path Validation

Path validation is centralized in:

```text
internal/security/PathGuard
```

All tool paths and the data root use these PathGuard checks.

## Local skill management

The optional embedded skill has no access to the negotiated MCP session or
authorized roots on its own. Its guidance and identity metadata do not change
server admission. Skill management runs only from the separate explicit
local CLI.

The management CLI checks the selected user or project scope and the native
directory chain. It rejects links and reparse points, foreign ownership,
shared write access and modified installations. The portable manifest binds
each managed file's declared path, byte length and digest. Installation
publishes a separate owner-controlled receipt outside the skill tree. The
receipt binds the selected path, native volume, identities of the directory
and manifest, and the bundle digest. Update and uninstall require this
receipt and matching content. A copied tree, a replaced manifest or a missing
receipt cannot establish managed provenance. The receipt is local state under
the operating account's access controls. An actor who can rewrite that state as the same
account is within that trust boundary.

The manager holds the verified source directory, checks its identity and
content around no-replace moves, and retains original trees and receipts
outside client discovery. Native sharing denials and uncertain transitions
retain the operation state. The operation lock coordinates FlashGate commands.
Other same-account writers may still alter an open tree. The manager preserves
the affected bytes and fails closed on observed disagreement. No success
result guarantees that another process will leave the tree unchanged later.

## PathGuard

![A root-relative operand passes lexical and effective checks. Native validation binds actual parents and object identity before a bounded operating system effect.](../assets/diagrams/path-containment.svg)

`PathGuard` validates and resolves user-provided paths against the sandbox root.

It protects against:

- empty root paths
- absolute user paths
- parent directory traversal
- resolved paths outside the sandbox root

Path validation is intentionally layered:

1. Lexical validation normalizes the user path and rejects absolute paths and leading parent traversal.
2. Effective path validation uses evaluated filesystem paths to confirm the final existing path, or the nearest existing parent for create targets, remains inside the evaluated sandbox root.

The configured root must exist, pass policy, and resolve effectively to a directory when the server starts. This keeps root comparisons based on the effective filesystem location rather than only string-cleaned paths.

The [native component check](adr/filesystem-abstraction.md#current-implementation)
uses fresh metadata at each Windows policy-walk step. Component type and
attributes come from the same observation for regular files and directories.
Later root, link, parent, and object checks reestablish their own evidence
before an effect or disclosure.

## SafePath

`SafePath` represents a path that has passed validation.

Only `PathGuard` creates `SafePath` values.

A SafePath string is a metadata observation, not a durable grant or a native
handle. Namespace state can change. Consumers execute through the root-bound
filesystem, which binds and rechecks native operands at the actual effect.

This prevents unvalidated user input from being passed directly to filesystem operations.

## Blocked Path Types

### Absolute Paths

User-provided absolute paths are rejected.

Examples:

```text
C:\Windows\System32
/etc/passwd
```

### Parent Traversal

Parent traversal is rejected.

Examples:

```text
..
../secret.txt
../../outside-root
```

### Outside Root Resolution

Even after cleaning and resolving a path, the final effective path must remain inside the configured sandbox root.

Existing paths are evaluated directly. Create targets that do not exist yet are checked by evaluating the nearest existing parent directory before the operation is allowed.

## Destructive Operations

![Write, copy, delete and move have distinct preconditions. An interrupted mutation may leave a changed target.](../assets/diagrams/mutation-effects.svg)

Destructive operations are intentionally conservative.

### Write

`Write()` does not overwrite existing files unless `overwrite=true`.

### Delete

`Delete()` does not delete non-empty directories unless `recursive=true`.

### Move

`Move()` does not overwrite existing targets unless `overwrite=true`. Replacement is restricted to file-to-file and revalidates source and target identities immediately before a confined native rename, without a separate target deletion. Directory targets are never explicitly removed.

The native namespace API does not provide atomic identity-conditional rename.
Independent OS changes after final revalidation retain the specific residual
described under [configuration protection](#configuration-trust-and-protection).
There is no directory-removal or copy/delete fallback.

### Copy

`Copy()` does not overwrite existing targets unless `overwrite=true`.

Directory copy is currently unsupported by design.

Copy requires source read and destination write authority. It rechecks the
already-bound source at the native effect and completion boundaries. A change
to the observed identity, size or modification metadata blocks a success
receipt. Write-side completion checks use metadata from the bound write
handle under the existing policy. Independent target content verification
still requires its own read authority.

The copy and write contract detects early termination and relevant close
failures. An interruption after create or truncate can leave a changed target.
The [effect result](tools.md#machine-readable-tool-errors) describes what was
observed. Concurrent changes with indistinguishable metadata remain possible.
Finalization releases the handles even on cancellation. These operations
provide no snapshot, atomic replacement or storage durability guarantee.

## Symlinks

![Symlinks are denied by default. Explicit policy permits only supported in-root links and leaves the native confinement checks in force.](../assets/diagrams/link-policy.svg)

PathGuard rejects symlink-based escapes where an existing path, or the nearest existing parent for a create target, resolves outside the configured root.

Explicit symlink policy is enforced.

Configuration:

```toml
[policy.workspace]
follow_symbolic_links = false
```

Default: `false`.

When `follow_symbolic_links = false`, existing symlink path components are denied before filesystem operations. Create targets are denied when the nearest existing parent contains a symlink. `list_directory` filters symlink entries instead of exposing them.

Configure this boolean per named policy/root only; a root value replaces the
inherited value and omission at both levels means false. The old global
`security.follow_symlinks` is rejected without an alias or automatic migration.
Each effective root snapshot is immutable and grants no access or capability.

When true, only supported relative symlinks whose complete resolution remains
inside the chosen effective root may be followed. Absolute targets, escaping
chains, cycles/excessive chains, Windows junctions and unsupported reparse
objects remain denied. Inspect root-path ancestors as well. Windows tag
classification requires an actual symlink tag; a generic reparse bit or an
unknown metadata representation is not sufficient. Lists omit denied links;
metadata denials are not converted to target access or absence.

Process each relative target from its actual resolved parent, in component
order. Resolve an intervening directory link before applying a following `..`;
lexically cleaning the whole target can skip a denied link or hidden name.
Policy checks and link-identity snapshots use the same traversal order, including
root bootstrap chains. Snapshots retain the selected leaf entry separately from
its resolved target chain so unlink and same-parent rename affect the leaf only.

Windows link capture opens the current component with its existing
no-follow metadata access. Only the directory bit is needed for an ordinary
disk component. Reparse and other handles retain full metadata
classification. Preparing the configured root's lexical components leaves
effective-route, root identity and alias checks fresh at each validation.

Native execution binds the root identity established at bootstrap. Linux
uses `os.Root` for the opened root and requires `openat2` with `RESOLVE_BENEATH`,
`RESOLVE_NO_SYMLINKS`, `RESOLVE_NO_MAGICLINKS` and `RESOLVE_NO_XDEV` for
canonical parent/object binding. Reject nested mounts, including same-device
bind mounts, and fail closed if the required kernel interface is unavailable.
The fixed native syscall ABI is admitted on Linux amd64/arm64 only.
Windows uses `os.Root`/opened parents and `FILE_FLAG_OPEN_REPARSE_POINT` for
content handles, rejecting final reparse objects before content I/O. These
supplements are necessary because `os.Root` alone permits mount traversal
and its ordinary Open methods follow supported links.

Open existing outputs without truncation, then check the opened object,
selected-source protection, source/target snapshots and result admission
before effects. Recheck raw link objects/targets and parent/object identity
at native boundaries, including copy-source checks immediately before a
destination effect. Native unlink/mkdir use bound parents.
Content-target parents and namespace-entry parents are bound independently
when a relative leaf link points into another directory. Deleting or renaming
a leaf directory link does not scan, move or remove its target's children.
Directory moves repeat projection validation at the native effect boundary;
both scans share one operation SCAN meter and cannot each spend the full cap.
Rename remains root-confined and retains the explicit final namespace residual above.
Relative leaf links may be renamed within one parent; unproved reparenting
and tree-link projections are denied. Recursive scans never descend into
directory links. Allowing a link or extension never overrides configuration
protection, file-type restrictions, access, grants or resource limits.

Selected operands retain the original hidden-file policy at revalidation.
Structural hidden-name handling belongs only to implicit descendants of an
authorized tree effect. Native Windows snapshots also compare hidden
attributes on link, parent and object observations, and validate the opened
root's metadata against its policy. A late hidden-attribute change cannot
turn a selected operand into an allowed read or effect. Structural traversal
does not grant a client permission to select a hidden descendant.

Future filesystem, search, operations, execution, Native Tool and provider
consumers must use the same root/PathGuard/filesystem contract and prove their
actual delegated effects. This introduces no extra public tool, capability,
root registry or generic execution engine. See the [BL-107 contract](planning/implementation-contract.md#bl-107-per-root-symlink-and-reparse-policy).

## UNC Paths

UNC path policy is enforced for configured roots and user paths.

Configuration:

```toml
[security]
allow_unc_paths = false
```

Default: `false`.

When `allow_unc_paths = false`, UNC roots and UNC-style user paths are rejected. When `allow_unc_paths = true`, UNC roots do not fail solely because they are UNC paths, but the root must still exist and all root containment, hidden-file, symlink, and reparse policies still apply.

## Hidden Files

Hidden file policy is enforced for lexical dot-paths and Windows hidden attributes where available through the standard library.

Configuration:

```toml
[security]
allow_hidden_files = false
```

Default: `false`.

When `allow_hidden_files = false`, path components whose names start with `.` are denied, except for `.` itself. Examples include `.git/config`, `.codex/settings`, and `dir/.secret`. Create targets with hidden names are denied. `list_directory` filters hidden entries instead of failing the parent directory.

When `allow_hidden_files = true`, hidden and dotfile paths are allowed if all other policies pass.

## JSON-RPC Boundary

![JSON-RPC request errors, registered-tool failures and unexpected internal failures have different safe response shapes. Notifications receive no response.](../assets/diagrams/error-boundary.svg)

JSON-RPC requests are validated before MCP dispatch.

Requests must be object-shaped JSON-RPC 2.0 messages. Invalid JSON, invalid request envelopes, unsupported batch requests, invalid IDs, missing methods, and malformed method params are rejected with generic JSON-RPC errors.

Responses for parse errors or invalid requests without a valid request ID include:

```json
{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"invalid request"}}
```

Notifications do not receive JSON-RPC responses. `notifications/initialized` is accepted as a no-op lifecycle notification. Other notifications are not executed, so `tools/call` without an `id` cannot trigger filesystem operations.

[Server instructions](protocol.md#server-instructions) depend on trusted
catalog binding. They omit protected metadata and guidance for excluded
variants. Every invocation continues to require server-side authorization
and native operand checks.

Unexpected handler panics are contained at the request boundary and returned as generic Internal error responses when the request requires a response.

Every successful filesystem `tools/call` crosses the central typed result
adapter. It checks the registered variant, payload kind, and byte bounds before
serializing the envelope. The adapter derives metadata for payload-bearing
variants from the accepted parts. Bounded file reads enforce the effective
byte limit on actual data and reject invalid UTF-8. The adapter independently
rejects malformed text parts before serialization. Directory reads use bounded
batches, charge filtered entries to the scan limit, and bound retained results.
File text and directory entries each appear once. Compatibility metadata parity has an
independent size threshold. The adapter adds no resolved host paths and the
filesystem core stays protocol-independent. Expected failures return
`isError:true` with only safe `category` and `message` text JSON. Unavailable
tools return generic Invalid params. Unclassified I/O and invalid result
contracts return generic Internal error.

### Filesystem name projection

The filesystem applies access, name and object policy, native identity checks,
and applicable bounds before reporting an encoding failure. A directory scan
still charges filtered entries and checks the directory binding again before
releasing the result. If an admitted name cannot be represented losslessly
as UTF-8, the listing fails as a whole. An admitted existing-path metadata
result with an unrepresentable name also fails. Filtered entries retain
their existing treatment, and denied or missing paths retain their existing
outcomes.

The typed result adapter independently checks projected names before
serialization. The client receives one redacted `invalid_text_encoding`
tool error without partial entries, metadata, native paths, or raw names.
This check preserves valid Unicode names exactly and makes no filesystem
changes. See the [filesystem decision](adr/filesystem-abstraction.md#filesystem-name-projection).

## Limits and Redaction

FlashGate applies configurable hard limits for protocol input, tool arguments, filesystem payloads, and response size.

| TOML setting | Default | Scope |
|---|---:|---|
| `files.max_file_size` | `10485760` | File content bound for read/write/copy; client `max_bytes` can only lower it. |
| `protocol.max_message_size` | `16777216` | Maximum single JSON-RPC message read from stdin. |
| `protocol.max_argument_size` | `12582912` | Maximum `tools/call` params or arguments payload. |
| `files.max_write_size` | `10485760` | Maximum complete write or copied file content. |
| `files.max_list_entries` | `1000` | Maximum entries scanned by `list_directory`, including hidden or symlink entries filtered by policy. |
| `files.max_scan_size` | `10485760` | Inspected content/name bytes, including filtered and tree entries. |
| `files.max_result_size` | `16777216` | Serialized MCP success result, including escaping and metadata. |
| `files.max_temp_size` | `10485760` | Live temporary-data reservations, released on all exit paths. |
| `files.max_delete_entries` | `1000` | Maximum entries for recursive `delete_path`. |
| `protocol.max_response_size` | `16777216` | Maximum serialized JSON-RPC response size safety net. |

Limit violations use generic client-visible messages. Filesystem limit denials from registered tools use category `limit_exceeded` in MCP error results with `filesystem error: limit exceeded`. JSON-RPC messages above the configured message cap are rejected as Invalid Request with `id:null`.

`logging.level = "debug"` enables bounded stderr diagnostics. Diagnostics are redacted for common authorization headers, token/password/API-key/secret assignments, private-key markers, connection strings with credentials, and absolute host paths. Redaction is a diagnostic safeguard; client-visible security and protocol errors are still built generically instead of exposing raw OS errors.

Root and named-policy size values are validated immutable snapshots within
global ceilings. They add no rights, backend availability or configuration
access. Root ID, profile/risk, PathGuard and BL-374 remain independent gates.
Exact rational size parsing preserves bit/byte distinctions and never expands
a fractional hard ceiling. Result checks count actual escaping and frame costs;
mutations admit bounded receipts before effects. Tiny success budgets still
permit the existing safe error envelope. Current operations create no scratch
files; future consumers reserve live temporary data before allocation and
release on cancellation and failure. Configured external bounds alone do not
prove hard enforcement; missing enforcement denies dispatch without fallback.
See the [resource contract](planning/implementation-contract.md#bl-105-resource-limits).

## Security Testing

An optional profile exclusion narrows the effective operation policy before
operand resolution. The catalog and the dispatcher share that check.
Published requests are bound to the exact exclusion set, and retained access
also checks the originating operation under the current restriction.

Security tests currently cover:

- empty root rejection
- missing defaults, invalid root IDs, relative paths and invalid secondary roots
- root existence and directory type
- categorized startup errors, exit codes, empty startup stdout and host-path redaction
- absolute path rejection
- path traversal rejection
- root normalization
- effective root validation
- symlink escape rejection
- symlink deny/follow policy
- Windows reparse point deny behavior where safely detectable
- UNC root and user path denial
- hidden dot-path and Windows hidden-attribute denial
- create-target parent validation
- safe path metadata
- filesystem traversal rejection across list/read/info/write/create/delete/copy/move
- JSON-RPC envelope validation
- explicit `id:null` error responses
- notification no-response and no tool execution behavior
- generic protocol error messages
- JSON-RPC message and tool argument limits
- filesystem read/write/list/copy/delete limits
- [negative effective catalog coverage](testing.md#bl-111-negative-effective-catalog-matrix)
  for denied visibility and direct invocation under current grants, risk,
  backend support and exact root rights
- response-size safety net
- strict `CallToolResult` envelopes, bounded metadata parity, single transmission,
  and no host-path additions
- diagnostics redaction

Startup preflight completes before any tool Registry, Router or MCP server is created. Normal starts remain silent; diagnostics never share JSON-RPC stdout.

## Future Security Work

Version 1.0 security work includes:

- named roots and safe read-only default profile;
- BL-346 file/tree compare and batch expected-state verification, including traversal/resource bounds, content-identity non-authorization, and fresh/strong proof semantics;
- server-side capability enforcement and negative tests;
- payload-class and large-result security;
- Operations/Job Manager quotas and identity-bound state;
- typed command policy and platform isolation;
- local multi-client service threat model;
- hybrid execution-identity backend design;
- Variant A service-account root implementation;
- per-principal fairness and resource limits;
- audit lifecycle and end-to-end correlation;
- supply-chain and release evidence.

Accepted future security work includes the Variant B user-worker implementation, user-scoped persistent hosts, BL-217 conditional-read/cache semantics, optional accelerators, and any external provider ecosystem. Future owners `BL-345`, `BL-347`–`BL-349`, and `BL-351` require separate threat models and negative tests before implementation: placeholder hydration/offline and reparse escapes; watch queue overflow, owner binding and restart; archive traversal, link escape, expansion bombs and partial cleanup; allowlisted settings disclosure; and compression mutation authorization/inheritance. BL-217 additionally requires cross-principal/profile/root/backend cache-partition tests, stale/invalidation races, current-authorization rechecks, hash-as-capability negatives, and proof that fresh/strong requests do not accept cached evidence when current state is required. The portable agent skill `BL-350` may explain these controls but grants none of them.

## Accepted Target Security Architecture

Except where the current-state sections above state otherwise, the controls below are planned and are not implemented yet.

### Diagnostic effects

Passive readiness does not execute filesystem tools, open the audit store,
contact a transport or repair configuration. It projects bounded status
without raw authority, credentials, configured paths or protected root IDs.
Its read-only admission queries use the same authorizer and effective
operand scope as the actual probe. Trusted composition binds each diagnostic
component to the current session, policy and effective backend.
Before opening configured paths, diagnostics reject UNC and mapped network
roots, unsupported Linux mount types and linked path components whose backing
storage is unproved. This restriction applies to diagnostics.

Active files checks use the profile and root rights of the actual execution
context. Each native effect is authorized by the shared execution dispatcher.
Where configured, durable Required Audit intent precedes each affected
operation. The first rejected authorization prerequisite for a requested
active probe is recorded through the existing audit decision route. Passive
admission queries produce no audit event. The probe exclusively creates a conspicuously named file, retains
its native identity and reuses the existing link, exclusion, file-type, root
and path checks for verification and nonrecursive removal. If the identity
changes or cannot be established, the probe does not remove that entry.
Cancellation still permits a short authorized cleanup attempt for a verified
owned object. The result reports the separately observed poststate.
Safety-critical effect and cleanup counts cover every checked root and stay
visible when the detail list reaches its limit.

Ordinary operation assumes other processes do not deliberately manipulate a
probe object during the run. The existing final namespace race applies. The
check does not claim atomic identity-conditional removal. A prior run's
objects and unrelated files are outside the cleanup scope.

The planned BL-396 report derives availability from the trusted effective
state and the relevant production policy and backend bindings. Preserve a
separate indication of unverified observations. Redact and bound every
authorized projection, including selection, counts, reasons and next
actions. The BL-388 adapter retains its own caller authorization, catalog,
disclosure and wire limits. Passive reporting remains free of active effects.

### Configuration trust and protection

![The selected configuration stays protected by path and object identity, across roots and aliases. Unaffected metadata and sibling access still follow their own policy.](../assets/diagrams/protected-config.svg)

**Threat model.** A client may hold valid read and write grants and select
the TOML or an alias. The executing identity may have OS permission to
read or write it. A direct tool, delegated process, or retained result
could expose configuration even without a filesystem mutation. An
independent OS process can read, change or replace the file outside
FlashGate's control. The snapshot stays stable. FlashGate must enforce
the same resource boundary at its own read, mutation and disclosure
sites in direct and service execution.

This accepted target follows the [ADR-014 amendment](adr/runtime-modes.md#configuration-trust-and-protection-amendment).
The [bootstrap checks](#core-security-principles) bind this policy before
ordinary MCP tools are exposed.

1. **Provisioning.** The OS and its administrators control permissions and
   provisioning. FlashGate does not reconstruct edit history, verify authors
   or signatures, or impose a general ownership, ACL, UID, group, mode or
   filesystem trust policy. The role default or explicit absolute override
   selects one source per instance. The loader does not search, merge, take
   overrides from the environment or working directory, or try another
   source after failure. Client and proxy claims cannot select the service's
   source or execution identity.
2. **Startup.** Bind the selected regular file and its resolution to a
   consistent bounded read. Validate size, TOML syntax, schema, types,
   values and security semantics before publishing the immutable effective
   snapshot or enabling consumers. Missing, unreadable, unstable, unsupported
   or invalid sources stop startup without partial activation or writes.
   Keep diagnostics redacted and STDIO stdout protocol-only.
3. **Runtime.** Independent OS changes leave the running snapshot intact.
   The design uses neither implicit reload nor persistent watch, historical
   hash register, file locking or lifetime Windows handles. Transient handles
   and native object binding may be needed while reading or mutating. Only
   explicitly authorized FlashGate configuration mechanisms may activate
   another fully validated snapshot.

Ordinary FlashGate MCP operations must preserve the selected configuration
resource and the confidentiality of its contents. Deny direct and
indirect reads for ordinary tool execution, including `read_file` and
the source of `copy_path`. Reject the copy before materializing an output.
Deny any direct or indirect write, truncation, overwrite,
replacement, deletion, rename or move affecting the selected path, its
loaded or currently bound file object, or a parent whose mutation would
change that path's identity. Include both sides of compound operations and
all effects during tree traversal, staging, commit, cancellation and cleanup.
Evaluate lexical path and resolved object identity, including
new hard links, symlinks, Windows case/path aliases, reparse points and
relevant mount mappings. Preserve normal access to unaffected siblings.

When the selected Linux name or one of its ancestors is absent, deny mutation
of an absent destination in the directory that would resolve the missing
component. Linux lookup can fold case and normalize names, and an absent name
has no object identity that proves the destination is distinct. Existing
independently identified objects and destinations in unrelated directories
remain subject to the ordinary policy.

Bind content reads and destructive opens to the inspected native object.
Serialize FlashGate filesystem operations through validation and effect with
one coordinator shared by all configured roots, including overlapping roots.
Use the existing filesystem, PathGuard and authorization boundaries. Deny
an effect when a relevant path, identity, root, ancestry or policy change
can be detected, or when applicable checks cannot establish safety.
Root, profile, capability, transport, role and execution identity cannot
waive protection. Unaffected siblings remain readable and writable under
normal policy.

An independent adversarial OS process with sufficient filesystem permissions
can still change namespace entries after the final check and redirect a
native effect. Linux ext4 reproduces unlink, source rename, replacing rename,
and truncation of an ordinary open object externally moved into the selected
path. Where the OS cannot make the check and effect atomic, those last-window
effects are accepted residual risk. Direct or discoverable aliases, detected
drift, concurrent FlashGate calls, and FlashGate-started helpers or adapters
remain in the hard boundary.

**Contents and metadata.** Ordinary listing and stat may expose authorized
root-relative names, existence, type, size and timestamps when obtained
without reading file contents and when other security rules permit them.
Configuration text, bytes, parsed values, content signatures or digests,
match counts, snippets, content equality or verification results and content-derived
classifications are protected. Deny or omit protected contributions under
the operation's safe result contract, without exposing bytes or value
oracles in results, exports, streams, archive members, caches, logs, errors
or temporary output. Mixed operations preserve permitted sibling results
where their documented contract supports partial results.

The invariant covers side effects from search/replace, archives, managed
processes, typed commands, Native Tools, providers, service control and
scheduled or delayed work. It also covers comparison, verification and
retained content delivery. Each owner proves that active paths, helpers,
descendants, inherited handles, late execution and cleanup cannot read,
mutate or disclose protected contents where applicable. Executable
selection, validated arguments and output redaction alone cannot bound
arbitrary child effects. Deny unproved routes without weaker fallback.
BL-374 owns the initial direct filesystem proof.
Later owners reuse the common contract and supply additional evidence under
their own BL. FlashGate covers actions it initiates. Independent OS actions
and out-of-band administration remain under OS and administrator control.

Planned [BL-373 configuration management](planning/implementation-contract.md#bl-373-authorized-mcp-configuration-management)
shares a core between the native CLI and authorized MCP routes. Enforce
actual local identity and OS permissions for CLI access without a session.
MCP access requires a separately authorized effective catalog and
administrative checks for viewing, preparing, committing and rollback.
Enforce current authority and configuration version at the effect boundary.
Only dedicated management routes may return authorized redacted effective
views. Protect secrets, sensitive paths and administrative policy in
views, proposals, errors and audit. Discovery, transport, ordinary
filesystem write grants, payloads and client confirmation confer no
administrative authority. Reject self-grants. Any HTTP exposure requires
BL-370's own security and activation gates.

### Planned setup and client registration

Explicit BL-395 setup is limited to the executing user's verified runtime and
selected destination. Verify the native ancestry, parent and child identity,
permissions and ownership before creating or reusing its isolated initial
data directory. Refuse collisions, redirected or unsupported backing and
unproved reuse. The installation location, protected config and audit store
stay outside the initial data root. A missing root never triggers a
startup write. BL-393 can recreate it only under explicit repair authority,
with the same verified binding, retained rights and no data restoration.

BL-397 writes only the expressly selected supported client and user scope.
Verify identity, bound preimage and target before modification. Preserve
unrelated settings, redact previews and reconcile unverified changes before
any further effect. A client entry or connected session conveys no new
FlashGate rights. Verify the actual client and protocol path independently.

### Gate as a server-enforced boundary

The “Gate” is the authoritative server-side boundary. Tool visibility, descriptions, annotations, profile names, proxy payload claims, and extension negotiation are not authorization.

Every operation passes:

- authenticated caller/principal resolution;
- profile and functional capability checks;
- root policy and execution-backend selection;
- path/process/command/system policy;
- global, domain, and principal resource limits;
- redaction and audit/trace handling;
- platform-adapter validation.

External providers, when later implemented, cannot bypass these controls.

The [functional capability contract](adr/capability-profiles.md#functional-capability-contract)
requires a validated, nonempty operation declaration and explicit grants for
every required ID in the same definition snapshot. Unknown IDs, missing
declarations and incompatible snapshots fail closed. Adapter installation,
provider trust, protocol negotiation and profile names confer no functional
rights. BL-159 combines functional satisfaction with the applicable principal,
root, resource, risk, and execution controls before dispatch.

The [BL-159 central decision](planning/implementation-contract.md#bl-159-central-authorization)
uses the typed BL-236 transition for every productive operation. Direct STDIO
binds eight filesystem operations and two named-root discovery definitions
to the request-bound service and seals the master catalog. A trusted ingress
assigns the authenticated principal to an
immutable effective policy. The dispatcher requires that exact assignment for
catalog binding and execution. Discovery and direct invocation use the
validated composition for the request's typed routes and protocol revision.
The invocation binds the selected route, resolver, backend and operation set.
Dispatch rejects a substituted route or request before operand resolution.
The Authorizer rejects wrong policy assignments,
missing grants, excessive risk and unsupported variants before operand
resolution. It denies invalid operand scopes before backend dispatch.
Future owners apply this contract to their variants,
resource-free operations and routes without a public tool name.
Authorize independent batch items separately and require all operands for a
shared assertion. Revalidate multi-step effects at the relevant boundaries.
Native guards and bound completion checks remain separate. Apply field
requirements to acquisition and projection, including filters, counts,
derived statements, diagnostics and retained results.

### Safe default profiles and capability enforcement

Current STDIO startup resolves and validates the entire profile configuration.
`read` grants `files.read`. Selecting `write` adds an explicit `files.write`
grant. `copy_path` requires both grants. An independent ceiling may restrict
mutations. The admitted registry governs discovery and dispatch, while the
filesystem and PathGuard enforce root, identity, alias and protection checks
on each request. Complete grants still deny protected configuration effects.

Version 1.0 target behavior:

```text
no valid root                    -> fail closed
valid root, no explicit profile  -> safe read-only profile
higher-risk profile              -> explicit validated activation
```

Tool registration reflects effective capability but execution checks remain authoritative. Direct calls cannot bypass hidden/unregistered tools.

### Descriptive metadata and authorization

Named-root discovery exposes only roots for which the caller can use a
fully authorized, active operation. An administrator may publish a title
for an eligible root. Titles, schema fields, and backend presence supply
no rights. A detail lookup gives the same error for valid hidden and
unknown IDs. Pagination uses only visible IDs for continuation. It does
not probe cursor existence or report concealed item counts. Root paths,
exclusions and policy or backend identities remain private.

MCP tool annotations describe behavior for discovery. Tool titles, content
and resource annotations, and unknown descriptive metadata carry the same
limited authority regardless of origin, shape or value. FlashGate derives
operation eligibility, required capabilities and risk from the bound typed
declaration and verified backend support. The authenticated caller, current
policy and ordered operands govern dispatch and the native effect.

Client-supplied descriptions and metadata can be ignored or rejected at the
applicable ingress. Tool arguments remain subject to their strict schemas.
A previously discovered tool, cached annotation or forwarded resource
description supplies no grant for a later call, lookup or protected release.
A later action checks its own declaration, current authorization and retained
scope at the applicable boundary.

The server assigns audit authority, priority and intent requirements from the
actual phase, declaration and policy. A client hint cannot recast a denial,
waive required audit intent or expose protected fields. See the
[annotation-independence tests](testing.md#bl-171-annotation-independent-authorization).

### Per-root policies and execution backend

The [filesystem operand contract](planning/implementation-contract.md#bl-102-filesystem-resource-contract)
preserves source protection across overlapping roots and both operands at
native open and mutation points. Copy and move reject distinct IDs. Capability,
per-root policy, principal authorization and backend selection remain separate
controls.

Current [file-type restrictions](configuration.md#file-types) bind immutable
per-root values through the filesystem boundary. They check supplied and
resolved names, actual regular-file type, both operands and overwrite objects,
and bounded recursive effects. Portable basename restrictions apply only when
the effective policy restricts extensions or extensionless names. Without an
effective restriction, native Linux names permitted by existing controls retain
their prior access. Windows device/ADS and ambiguous native mappings remain
independent denials in all modes. Listings omit denied files; stat denies rather
than disguising them as absent. Content opens and mutations follow policy
admission, with existing identity/parent/alias rechecks before native effects.
No matching, unrestricted mode or MIME claim supplies authorization. The
selected configuration remains protected even under an allowed suffix or
another root ID. No classification reads contents or hydrates cloud files.
Unproved native names, special objects and projected link targets deny safely.
The existing independent-OS final-window residual remains unchanged.

The root model includes current and planned controls for:

- read/write permission;
- file/result/scan/temp limits;
- allowed file types;
- symlink/reparse policy;
- capability mapping;
- process working-directory permission;
- service execution backend.

Version 1.0 system-service roots support `service-account`. A reserved `user-worker` root must fail closed until the BL-240 backend passes its activation gates. Tool input cannot choose the backend.

Deprecated MCP Roots is never authoritative and remains a separately gated compatibility option.

#### Path exclusion boundary

![The server checks exclusions against affected paths and aliases. Listings filter excluded names and direct access or unsafe effects are denied.](../assets/diagrams/exclusion-policy.svg)

[BL-375](adr/filesystem-abstraction.md#bl-375-path-exclusions) can
deny FlashGate access and effects when an affected root-relative path or an
ancestor matches an effective exclusion under any applicable root. This
check applies to alternate root IDs and native name aliases. Check the
symlink entry and any supported resolved target, and preserve BL-107
confinement and native link, reparse, junction and mount checks. An
unresolved or unsupported path must fail closed at the shared boundary.

BL-375 evaluates an existing hardlink by the name used. With
`excluded_paths = ["A/X"]`, `A/X/secret.txt` is denied. An existing
`B/alias.txt` hardlink to the same file can read or write the shared content
when its own path passes every applicable control. BL-374
continues to protect the selected configuration by path and object
identity across roots, including hardlinks, and retains its parent
safeguards, native drift checks and confidentiality requirements. An
exclusion override cannot relax those checks or supply any BL-108 grant.

Omit excluded entries from parent listings and redact direct denials.
Preflight source, destination, replacement, and recursive or projected
effects before a mutation reaches an excluded path, including descendants
of an allowed parent. Apply the same policy to staging, delegated work
and retained results before a future consumer can expose them. Each
FlashGate operation checks the current namespace and denies detectable
drift before effects. Independently authorized OS processes may move paths
or change file contents. Open handles follow native lifetime semantics.
The boundary provides no snapshot isolation or content version check.
BL-107 and BL-374 retain their existing rechecks and documented residuals.

### Operations, handles, resources, quotas, and fairness

Use the [shared retained-state admission contract](planning/implementation-contract.md#bl-239-execution-context-state-binding)
for operation and process handles, cursors, result resources, subscriptions and
private caches. Only an admitted originating completion can issue this binding.
It retains trusted principal and ingress attributes, original effective
profile and operation, ordered resource scope and limits, subject, effective
backend and host, protocol context, retention contract and audit reference.

A content fingerprint, snapshot ID, cache key, or not-modified token is never authorization evidence. Cache lookup or identity equality can optimize work only after the current request has passed its normal principal/profile/root/capability/path checks. Fresh/strong verification must re-evaluate the proof required by its contract instead of substituting cached state.

Resource control combines:

- global limits;
- per-domain limits;
- per-principal concurrency and queue limits;
- fair scheduling and starvation prevention;
- stored-result/temp-data/process/output limits;
- deterministic overload behavior;
- TTL cleanup and leak detection;
- slow-reader/backpressure handling.

Check action rights before protected lookup and reauthorize exact operands and
disclosure before effect or release. Trusted ingress publishes a new
authentication and effective-policy revision for the principal in the running
generation. Earlier requests for that principal lose retained admission on
every connection. Unrelated principals and compatible retained objects keep
their own lifetimes. A policy update can permit compatible
reuse, deny an affected action, or restore the action's eligibility while
state remains valid. Additional grants cannot enlarge the original scope.
Connection-owned state ends with its lease. Principal-owned state can be
redeemed after trusted same-host reconnect. Host loss ends in-memory
ownership. Recovery of surviving native objects requires fresh evidence and
a separate domain lifecycle contract.

Creation and later actions acquire authority in host, policy generation,
principal and connection order before entering a domain guard. Publication
and closure never enter a domain guard. New admission fails closed while an
authority writer is waiting. Admitted callbacks honor cancellation, complete
bounded work and avoid reentering authority gates. A request canceled before
the release check releases nothing. A completed action keeps its earlier
authorization point and a failed release is reported independently. Domains
reacquire admission after a queue or wait. Native proofs
remain action-specific and follow the relevant platform effect guarantees.
Active handles and terminal results have separate lifetime rules.

Apply the [handle error contract](planning/implementation-contract.md#protected-fields-and-later-actions)
to resolved tools. A denied lookup exposes no data or derived values. A
scheduled run checks its bound identity's current grants at execution.
Server-owned cleanup may touch only proven owned resources.

### Payload and resource boundary

Payload-heavy content must not be duplicated between MCP result fields or IPC layers.

Large text, binary, media, search, tree, and process output uses bounded pages, streams, or identity-bound resource handles. Resource URIs are opaque and never contain raw host paths.

The server enforces:

- MIME/content-class validation;
- raw and encoded byte limits;
- TTL and owner checks;
- safe expiry/restart errors;
- no cross-principal resource access;
- bounded inline compatibility fallback;
- no unrestricted base64 output.

### Managed process identity and control

Server-started processes receive opaque handles. PIDs are diagnostic only and cannot be the sole authority because PID reuse may target the wrong process.

Default control is limited to server-managed processes. External PID control requires a separate high-risk capability and threat model.

stdout and stderr are separately bounded. Command lines, environments, and output are minimized and redacted.

### Process working-directory and delegated effects

`allow_process_working_directory` is a strict boolean on each named policy and root. It
defaults to `false`. An explicit root value replaces the inherited value
independently of its other fields. With `true`, the exact selected root ID
and explicit relative path identify the directory. Use `.` for the root
itself. Existing subdirectories of any depth are eligible under the effective
root policy. There is no default-root selection or absolute-path operand.

The transport-neutral root registry checks the caller's declared functional
operation and effective profile and risk ceiling. It also checks each CWD
operand's explicit resource requirements against both the profile grants and
the selected root access from the same capability snapshot. CWD permission
grants none of `commands.run`, `processes.manage`, `files.read`, or
`files.write`. Each operation owner declares the applicable functional
requirements and separately authorizes every explicit, derived, or delegated
resource access. Selecting an overlapping root cannot borrow a different
root's grants or bypass any applicable path exclusion.

The directory binding reuses PathGuard, native root, directory and parent
identity checks, the [path exclusions](#path-exclusion-boundary), and
[configuration protection](#configuration-trust-and-protection). Invalid,
missing or non-directory targets, traversal, disallowed hidden or redirected
paths, ambiguous names, unproved identity and detectable drift deny selection.
The binding contains the exact effective root context and supports
revalidation without exposing an absolute path or a native launcher handle.

The current boundary performs a non-executing preflight. Directory selection
does not enforce a native process's effects. Every process, typed-command,
Native Tool, worker, or provider owner must carry the binding into the actual
backend, revalidate it immediately at the effect boundary and prove native
confinement of all applicable reads, writes and disclosures. This covers
absolute, relative and implicit accesses, including helpers, plug-ins and
descendants. Prove protection of the selected runtime configuration and
exclusions even when the process is otherwise authorized. Deny before dispatch
when requirements, the effective binding, or actual enforcement cannot be
proved. A denial cannot fall back to another root, backend, provider or launch
route.

Each activating owner must test its actual Windows and Linux execution paths
for rights and risk denial, CWD and identity drift, indirect and delegated
effects, protection and exclusion bypass attempts, and zero effects or
fallback on denial. The owner also verifies permitted sibling operations
through the same route.

### Typed command execution boundary

![Version 1.0 target. Server-owned command definitions admit typed arguments and bounded native launches after policy checks. Managed process actions require the owning context.](../assets/diagrams/typed-execution.svg)

The [staged launch boundary](planning/implementation-contract.md#managed-process-activation)
keeps productive starts and managed-child advertisement disabled during the
non-launching foundation work. BL-151 verifies BL-163 enforcement and consumes native
BL-152 security evidence before enabling reviewed routes.

Version 1.0 command execution uses server-defined command IDs. A definition fixes or constrains:

- canonical executable location and the identity evidence required by policy;
- fixed subcommand;
- allowed flags and typed values;
- path arguments bound to named roots;
- working directory;
- environment;
- timeout;
- stdout/stderr limits;
- concurrency;
- network policy;
- OS isolation.

The server constructs argv. Standard profiles do not accept a free shell string, response files, arbitrary config overrides, unapproved hooks/plugins/loaders, or uncontrolled environment inheritance.

Interactive shell and process input require separate approval and activation.

### Native OS and interpreter boundary

The [BL-220 adapter policy](planning/tool-adapters.md#bl-220-adapter-selection)
binds native selection, executable identity, typed argv, explicit environment,
and effective OS enforcement. Required protections must be established before
dispatch. Denied calls cannot fall back to a different backend. Version 1.0
runtime excludes interpreter adapters. Development, installation, smoke and
administrator scripts stay outside that boundary. The
[static source gate](testing.md#native-runtime-source-gate) checks the current
launch surface. BL-163 and the typed execution owners own effective runtime
enforcement and negative tests.

### Hybrid service execution identity

A direct filesystem request uses process-derived caller attributes from the
inherited STDIO boundary. Startup binds that session separately from the
current-process backend identity. The dispatcher checks the effective policy,
risk and each ordered resource before native dispatch. Protected content
remains denied at the native read and copy-source boundaries. Mutating tools
retain result admission before the effect, and completion is checked against
the originating invocation before disclosure. See
[current direct dispatch](execution-identity-backends.md#current-direct-dispatch).

A multi-client system service is a local privilege boundary. Every request has:

- an authenticated caller principal;
- an effective execution backend.

Version 1.0 plans Variant A service-account roots:

- dedicated restricted Windows/Linux service identity;
- explicit ACLs for configured service roots;
- no LocalSystem/root convenience default;
- caller-specific FlashGate authorization and quotas;
- OS operation under the service account;
- audit records include caller and effective backend identity.

Version 1.0 defines interfaces and the threat model for Variant B user workers, and BL-240 owns separate worker implementation and activation.

Variant C shared-process impersonation is prohibited. FlashGate does not switch caller credentials inside the shared Go service process.

The service derives caller identity from Named Pipe or Unix socket peer information. Proxy-supplied identity claims are never authoritative.

### Local IPC and auto-mode boundary

Windows uses a local Named Pipe with restrictive ACLs. Linux uses a local Unix Domain Socket with restrictive ownership/mode and OS peer credentials.

The IPC contract includes framing, size limits, compatibility handshake, correlation, cancellation, overload, resource handles, disconnect behavior, and service generation.

`auto` may fall back to direct STDIO only when no managed endpoint is present or configured. It fails closed after:

- access denial;
- caller authorization failure;
- policy/root/profile denial;
- protocol incompatibility;
- required managed endpoint failure.

It never installs, elevates, or changes service state.

No remote TCP/HTTP listener is included.

### Audit lifecycle and trace correlation

The [audit store protection](audit-lifecycle.md#storage-and-access) reserves
the store in the native root policy and uses OS permissions for direct access.
Audit Required can deny a selected effect before it starts if durable evidence
cannot be confirmed. Operation First reports degraded audit while existing
root, identity, policy and native safety checks continue to apply.

The [catalog audit decision](audit-lifecycle.md#catalog-denial-auditing)
uses the bound request's correlation and a recorder shared by routes with
the same trusted policy binding. Conflicting bindings prevent catalog
composition. With auditing enabled, a lookup denied by the admitted catalog
submits one bounded, redacted decision. The client receives the same generic
error for unknown and unavailable tools. The decision omits the requested
name, arguments, operands, and any selected backend identity.

Version 1.0 audit defines bounded structured events with:

- immutable event and correlation IDs;
- caller principal/policy mapping;
- effective profile, capability, root, and execution backend;
- operation/tool and decision;
- result category, counters, and duration;
- proxy/service/backend/job/process correlation.

It also defines:

- rotation and retention;
- maximum queue/buffer/disk use;
- slow/full sink and disk-full behavior;
- log-injection protection;
- redaction before output;
- shutdown flush/drop policy;
- no raw secrets, credentials, full file contents, unrestricted environments, or unnecessary absolute paths.

A heavy telemetry dependency is not required. Optional standard trace-context propagation may build on the compact internal correlation model.

### MCP version and extension compatibility

Direct STDIO supports both exact revisions. The stateless revision validates
each request independently. BL-219 reuses the completed BL-204 and BL-212
baselines. Content fingerprints, client metadata, extension claims and cache
hints confer no authorization. View lookup requires a fresh trusted request
bound to the admitted immutable composition. Effective policy and backend
changes require new or independently retained bindings before reuse.
Private client freshness cannot revoke a previously delivered response.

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

Version 1.0 protocol security includes:

- an explicit exact-revision matrix and revision dispatcher using the `2025-11-25` initialization path and `2026-07-28` stateless path;
- adapter-only version/extension logic;
- `2026-07-28` per-request protocol/capability validation with no connection-history authority;
- mandatory `server/discover` support without treating discovery or self-reported `clientInfo` as identity/authorization evidence;
- fail-closed unsupported-version, malformed-`_meta`, missing-required-capability, and revision-mismatch behavior;
- exact-revision catalog/cache invalidation, with non-shared/private `cacheScope` unless sharing safety is proven; for `2026-07-28`, this also covers cacheable `resources/read` and `subscriptions/listen`-delivered invalidation without applying `2025-11-25` `resources/subscribe` semantics to the `2026-07-28` path;
- final Tasks Extension mapping without mixing the 2025 experimental lifecycle;
- JSON Schema 2020-12 validation;
- capability downgrade/mismatch tests;
- no authorization implication from extension support, annotations, result metadata, or caches;
- no architectural dependency on deprecated Roots, Sampling, or Logging.

### Offline skill publication on Windows

Skill installation and update can follow up a denied stage-to-live rename once
within a 500 ms monotonic start budget. Only a direct native access-denied or
sharing-violation result is eligible. Before the second no-replace move, verify
the unchanged stage, content, receipts, applicable backup, held lock, scope,
and absent live target and receipt. Under the caller's ordinary token, require
delete access to the stage and add-subdirectory access at the bound target
parent. Positive open checks are a prerequisite for the attempt. The rename
still enforces the Windows access decision at the effect boundary.

An ambiguous result, failed revalidation, or identity change preserves the
original recovery objects and lock. Publication success still requires the
same post-move identity, content verification, and receipt publication. This
exception applies only to the Windows promotion of the prepared skill tree.

### Release and supply-chain security

Local candidate/evidence stage promotion binds the original real directory and
its ancestors, rejects reparse components, and closes identity handles before
rename. Only Windows Win32 errors 5 and 32 permit a bounded follow-up after full
stage revalidation and target-absence checks. Successful rename requires the
same directory identity at the target, an absent old stage and the existing full
content verifier. Unproven mutation or ownership retains recovery state; cleanup
and candidate rollback must not remove an exchanged stage or unknown target.
Caller-controlled roots must remain free of concurrent writes. These checks do
not turn a path-based rename into an atomic defense against a concurrent owner.

BL-363 established the GitHub prerelease path after BL-255 verified candidates
and BL-262 supply-chain and rollback evidence. [Regular releases](planning/release-scope.md#public-release-strategy)
use the same path with explicit regular release approval. Publication is
an explicit external/remote write boundary. Build and verification keep minimal
read-only repository permissions; the separate manual publication job receives
only the release-write rights it needs, never `write-all` or unnecessary
issues, PR or admin rights. No new long-lived credential mechanism is introduced.
GitHub's additional workflow-write condition for a frozen target differing from
the default branch cannot be met by Actions GITHUB_TOKEN. An already authorized
normal CLI session may perform a separately approved, exact publish-only
operation after complete draft-byte verification. This is no automatic fallback,
credential/scope upgrade, asset replacement or workflow rerun. Without a capable
existing executor and fresh exact approval, HOLD. See the publication contract
for preflight, one-write and credential-free public readback requirements.
Secrets must never appear in logs or evidence.

The [leak report contract](artifact-verification.md#leak-report-versions)
requires current archive reports to bind the exact ZIP or TAR.GZ and checksum
bytes that were scanned. The scanner uses bounded regular-file reads and redacts
private source labels. Candidate, Supply Chain and Publication independently
verify the original bytes and report bindings. Standalone v1 reports establish
the result for a single-file metadata scan.

The publisher binds each remote write attempt to its authorized
target and verified immutable VERSION/source-commit/artifact-hash identity.
Reject release, tag, hash, asset, required-evidence and permission drift
fail-closed before writing; never silently overwrite, replace or delete a
published asset. Publication performs no build, rebuild or repackaging.
Remote readback verifies release identity, exact `v<VERSION>` target,
the explicitly authorized publication class, Latest status, evidence and asset inventory/hashes. A failed or ambiguous
write stops automatic retries and requires readback/reconciliation before a
separately authorized attempt. BL-363 owns these implementation and negative
test obligations. The releaseaudit adapter uses an exclusively created,
fsynced intent journal, first-attempt-only Actions context and a read-only
history check rejecting any earlier dispatch of the same original approval,
including reserialized authorization JSON with a different transport hash.
No write redirect, retry, provider fallback, tag creation, deletion or asset
replacement is implemented. A partial draft remains for human reconciliation.
An explicitly approved empty-draft continuation uses a new consumed-approval
reference and authorization digest, an exact positive release ID and the
unchanged original manifest digest. Direct-ID and dedicated asset reads must
prove the complete authorized identity and zero assets before any upload.
List omission alone is not absence; visible conflicting identity, direct-ID
denial, malformed state or unexpected assets stop without fallback. The new
journal cannot renew the old attempt. After publish, every public asset is
read without API credentials or cookies and rehashed; an unavailable public
download remains HOLD without compensation.
Upload response negotiation and request body Content-Type are independent.
Only a typed, bounded numeric HTTP status crosses the upload-to-CLI error
boundary; provider response text and joined source-file close errors remain
suppressed. No diagnostic adds a request, redirect, retry or acceptance tolerance.
The [publication contract](prerelease-publication.md) describes the external
authorization and recovery boundary. Version 0.3.0 has independently accepted
public release and exact-byte download evidence; future releases must establish
their own complete evidence.
Regular releases can publish as GitHub Latest before Version 1.0 after their
applicable security and release gates pass. BL-263 retains the independent
Version 1.0 milestone gate.

The accepted BL-364 target preserves full BL-248/255/262 verification while
changing public distribution to exactly five assets for every release, including
v0.3.0: four original verified platform archives plus shared `SHA256SUMS`.
Deterministic GNU-compatible LF checksum records bind one entry per archive to
its original verified hash. A selected-platform consumer needs only its archive
and the checksum file. Original hashes, actual GitHub asset digests and
credential-free downloaded-byte hashes must agree; verify checksum-file bytes
too. Provider digests alone authenticate no builder. No sibling `.sha256` files,
extra notes checksum section, public evidence assets, additional public release
manifest or permanent release ledger. Complete verification and required temporary
evidence remain, with no raw-evidence retention duty beyond regular Actions
retention. Missing evidence required for an operation still stops it.

Preserve VERSION/source/artifact identity and exact lightweight-tag parity.
BL-262/363 stay Completed. BL-364 requires no new signed provenance, keys or
signing infrastructure and activates neither Artifact Attestations nor Immutable
Releases. The publisher now projects only five public assets and requires
actual GitHub digests plus byte downloads for each. Full internal evidence
verification remains mandatory.

Historical normalization is a separate external boundary: independently verify
original inventory/IDs/bytes/hashes, required identity bindings and provider state
before separately authorized upload of new `SHA256SUMS` and exact deletion of
36 existing additional v0.3.0 assets. Historical v1 reports remain scoped to
the independently anchored original plan and frozen inventory. This preserves
the original scan claims and bytes. Each action is one-shot with fresh prestate and
readback. Preserve the four original archive IDs/bytes, version/tag/source and
prerelease identity; prove complete final five-asset inventory, digest/checksum
and credential-free download parity. Missing evidence, drift, provider restrictions
or failed/ambiguous writes stop without bypass, blind retry or implicit recreation.
No permanent historical raw-evidence dataset is required. Preserve the true
40-asset history and completed BL-363. The
[BL-364 contract](planning/implementation-contract.md#bl-364-planning-binding)
defines the retrofit. Its implementation, independent technical review and
historical normalization are accepted; BL-364 is Completed. Independent GitHub
identity/digest checks and user-confirmed public downloads establish the actual
five-asset state. The later cumulative notes were explicitly approved and have a
[distinct current identity](prerelease-publication.md#implementation-and-availability);
original publication evidence remains unchanged. Normalization functions retain
the existing verification, provider and journal controls and grant no new
external write or credential change. Offline preparation alone remains
insufficient provider-download evidence.

Release-unassigned BL-366 owns SBOM security management, reusing BL-262
SPDX 2.3 inventory and existing Dependabot/GitHub security functions. Correlate
known advisories/CVEs, distinguish direct/transitive dependencies and product
exposure, prioritize findings and support remediation or documented exceptions.
The local `releaseaudit security-assess` implementation uses bounded read-only
OSV queries or an inventory-bound offline snapshot, conservative exposure,
exact-identity exceptions and deterministic reports. See
[dependency security assessment](security-assessment.md). Real provider calls
need separate authorization; development uses only offline/local HTTP fixtures.
Candidate and confirmed-success publisher assessments are separate informative
steps, without publication credentials or added permissions. All severities,
missing fixes and provider errors remain visible and nonblocking. Existing
integrity/build/test gates remain binding. No second generator or mandatory
public SBOM asset. Local tests and workflow regressions cover this consumer;
independent review, integration and authorized hosted execution remain separate.

Release-unassigned BL-367 owns future signed GitHub-native build attestations for
the four verified archives. Use Actions OIDC and short-lived workflow identity,
automatic generation in later authorized release workflows, GitHub-native
verification and minimal targeted permissions. No permanent keys, long-term
credentials or extra release-download asset. Cover subject/source/repository/
workflow mismatch, tampering, missing verification and excess permissions in
security/negative tests. Neither BL-366 nor BL-367 has a release assignment or blocks any release; BL-367 remains inactive and BL-366 adds no
permission change.
See their [bindings](planning/implementation-contract.md#release-unassigned-security-task-bindings).

Version 1.0 requires:

- [pinned and validated workflow dependencies](workflow-pinning.md);
- checksums;
- SBOM and dependency inventory;
- build provenance;
- Windows/Linux signing plan and configured signing where available;
- reproducible-build comparison or documented limitations;
- artifact identity/version verification;
- atomic update/rollback guidance;
- no silent automatic update;
- verification of the [public security policy](../SECURITY.md#release-policy)
  and its operational evidence for the exact regular release.

Build identity is provenance metadata, not a code signature. Release mode
fails closed unless the exact version tag is checked out and the tree is
clean. Controlled builds use canonical source time and `-trimpath`. Every
release matrix path performs two independent builds and rejects differing
binary, archive, checksum, or inventory hashes before upload. A
machine-readable pre-upload scan rejects workspace/home/temp/repository paths,
supplied usernames and hostnames, GitHub/AWS credential shapes,
credential-bearing URLs, and complete private-key blocks in the produced
binaries and all archive files. Bare private-key header literals used by
redaction code are narrowly reported as allowed markers rather than hidden.

Windows and Linux binaries contain the same static canonical build manifest.
Validation binds version, full commit, source time, modified state, GOOS,
GOARCH and public architecture directly to the binary. Windows ARM64 therefore
has an equivalent static provenance gate without relying on native execution
or an unauthenticated sidecar.

Native WSL validation accepts only a restricted direct-child run ID below the
canonical `$HOME/.cache/flashgate-mcp-validation` base. Creation and recursive
cleanup reject symbolic links and descriptor identity changes. Source
snapshots are made from explicit Git tracked/nonignored-untracked inventory;
ignored sensitive names, reparse points, links and special files fail closed.
The native extractor rejects traversal, duplicate names, links and special TAR
types, then verifies every extracted length and SHA-256 against the manifest.

The vendored Windows resource generator and committed icon source are covered by dependency inventory and third-party notices. Generated `.syso` files are temporary, ignored, rejected when stale, and removed on every build exit path.

## Threat Model Workstreams

| Workstream | Minimum concerns |
|---|---|
| Filesystem | traversal, symlink/reparse escape, TOCTOU, overwrite/delete semantics, MIME/binary transfer, result handles, exhaustion, disclosure |
| Search | recursion/regex cost, scanned bytes, encoding, ignores, context/result leakage, cursor ownership |
| Operations/jobs | handle guessing, cross-principal access, fairness, queues, TTL, cleanup, restart, slow readers |
| Processes | PID reuse, lifecycle races, command/environment disclosure, output cursors, orphan cleanup, child limits |
| Typed commands | executable substitution, argument/config/hook/plugin injection, env, roots, output, network, OS isolation |
| System service | endpoint spoofing, peer identity, service-account ACLs, policy/OS permission mismatch, privilege escalation, auto fallback |
| MCP host lifecycle | orphaned direct/proxy hosts, retained pipes, long-lived wrappers, PID reuse, false owner attribution, stale/manipulated instance records, unsafe idle/singleton heuristics, owned-child/job survival, connection-owned state after proxy loss, unrelated-process targeting |
| Future user workers | token/UID/session acquisition, groups/env, broker IPC, worker reuse, cross-user state, resource/crash isolation |
| Payload/resources | amplification, base64 cost, host-path URI leak, owner/TTL checks, stale generation, compatibility fallback |
| MCP versions/extensions | exact-revision dispatch, downgrade/mismatch, malformed/missing per-request metadata, connection-state confusion, discovery/clientInfo trust, cache-scope isolation, Tasks lifecycle, deprecated capability confusion |
| Supply chain | dependency/workflow compromise, artifact substitution, unsigned updates, provenance, rollback |
| Future providers | policy bypass, capability inflation, dependency/update risk, in-process versus IPC isolation |

Stateful components require race-detector coverage, restart/shutdown analysis, negative capability tests, quota/fairness tests, and cleanup verification.

### MCP host lifecycle

This planned Version 1.0 workstream treats top-level host lifecycle separately
from Operations/Jobs and Managed Process ownership. It covers orphaned direct
and proxy-edge hosts; retained or duplicated pipes; long-lived ChatGPT/Codex
app servers and wrapper parents; PID reuse and false owner attribution;
manipulated or stale instance records; unsafe age/idle/CPU/request-count or
singleton reaping; owned child/job survival after host shutdown;
cross-principal or connection-owned service state after proxy loss; and any
attempt to target unrelated processes.

Automatic termination requires conclusive transport and ownership evidence.
PID alone and registry/state records are never authority. Ambiguous live
process/transport/owner cases are `SUSPECTED_STALE`, remain diagnostic, and are
not killed. Instance evidence is bounded and secret-safe; it excludes command
lines, credentials, and unnecessary host paths. See ADR-017 and BL-341.

At native process entry, a requested CLI mode has no authority over the
bound role, effective snapshot, caller, backend or generation. Unavailable
or denied selections stop before host effects. An exit code confers no
retry, recovery or fallback right. Administrative and setup actions retain
their own explicit authorization and protected-source boundaries.

The [planned duration input boundary](planning/implementation-contract.md#bl-399-unified-duration-input)
requires exact bounded conversion and field-specific ranges before runtime
use or any affected action. A request cap, a domain timer and the remaining
host shutdown budget are separate constraints. Invalid values never widen
the effective budget or cause an alternate configuration source to load.
## Version 1.0 Security Acceptance

Version 1.0 cannot release until:

- safe read-only is the default profile;
- all higher-risk capabilities require explicit activation;
- heavy payloads are bounded and not duplicated;
- service-account roots and endpoint ACLs pass Windows/Linux tests;
- caller and effective execution identity are separate and auditable;
- unsupported user-worker configuration fails closed;
- no in-process impersonation path exists;
- handles/caches/resources/cancellation are execution-context bound;
- per-principal quotas and fairness pass;
- typed command injection and environment tests pass;
- audit lifecycle and disk-full behavior are defined/tested;
- supported MCP versions/extensions are explicit;
- release supply-chain evidence is complete.
- after conclusive owner or transport loss and expiration of the bounded
  shutdown window, zero `DEFINITELY_ORPHANED` session-scoped FlashGate hosts or
  owned child processes remain.

## Deferred Security Decisions

Separate security decisions include:

- Variant B user-worker implementation details;
- user-scoped persistent hosting;
- conditional read/cache authorization semantics;
- external PID control;
- interactive process input/shell;
- privacy-sensitive network information;
- provider runtime and isolation;
- optional accelerators and indexes.

Remote access or a product/binary split requires a separate ADR and threat model.

## Related Documents

- [Architecture](architecture.md)
- [Execution identity backends](execution-identity-backends.md)
- [Native runtime and service plan](planning/runtime-modes.md)
- [Efficiency improvement plan](planning/efficiency.md)
- [Version 1.0 scope](planning/release-scope.md)
- [ADR-014](adr/runtime-modes.md)
- [ADR-015](adr/execution-identity.md)
- [ADR-017](adr/host-lifecycle.md)

## Private inputs to artifact leak validation

The [native metadata runner](testing.md#windows-to-wsl-metadata-and-leak-validation)
collects only the host identities and directories needed by the artifact
scanner. It carries the values in task-local JSON, keeps the combined context
out of exported evidence, and deletes per-run scratch through the existing
bound work-root helpers. Keep an optional input file and raw context out of
source, releases, public logs and workflow summaries. Findings identify a
rule and a redacted artifact source. Missing or invalid context fails closed.
The scanner leaves runtime authorization, audit and result redaction unchanged.

## Unsigned release evidence boundary

The [supply-chain verifier](artifact-verification.md#native-supply-chain-evidence)
checks externally anchored VERSION, source commit and index/manifest digests,
complete four-target identity, original archives and checksums, exact v2 report
bytes and their digest claims, source inventory and
canonical evidence bytes. Unknown, duplicate, extra, missing, swapped, linked,
traversing or nonregular evidence fails closed. Generated documents, carried candidate reports and
source inputs are leak-scanned before upload. Caller-controlled evidence roots
must remain stable during verification. Integrity hashes do not authenticate an
unsigned author or builder. The project-specific Candidate-Verification predicate
binds existing verification evidence; no SLSA level or build attestation is asserted.

Current evidence explicitly says unsigned. Authenticode must precede a newly
verified candidate freeze because it changes PE bytes. Linux detached signing
requires separately approved trust/provider/credential controls. No signing,
installation, service lifecycle, updater or public publishing authority is
created. Prior-candidate selection reuses BL-255 verification and alias recovery;
filesystem selection does not atomically replace running deployments.
