# Technical Implementation Contract

## Authority and use

This contract applies to technical FlashGate backlog items and accepted
GitHub Issue fixes, including protocol, security, domain, runtime, release,
and validation work. [BACKLOG.md](../../BACKLOG.md) owns BL identity, status,
scope and task-specific acceptance. The [release scope](release-scope.md) owns
version requirements. An accepted
issue binds its repository and number, the authorized fix scope, and the
fix's acceptance. [Architecture](../architecture.md),
[security](../security.md), the relevant [ADRs](../adr/README.md), and detailed
plans own their respective designs. The [architecture traceability matrix](architecture-traceability.md)
records BL prerequisites, retrofit targets and closure evidence and guides
issue fixes to the existing controls they affect. Every backlog row inherits
this contract and its applicable technical family.

### BL-173 public security policy

The [public policy](../../SECURITY.md) covers official FlashGate functionality
including later extensions. Tool, backend, transport and protocol owners keep
their technical admission, confidentiality and negative-test obligations with
the applicable existing authorities. Policy coverage requires no per-tool
registration. BL-173 reuses BL-166 redaction and local-trust rules for what
reporters share and applies no catalog integration or runtime changes.

The existing documentation gate checks canonical placement, required sections,
rendered links, the absolute link in archived README files and the specific
BL-173 obligations in canonical consumer rows. BL-170, BL-177 through BL-180,
BL-187, BL-243, BL-306 and BL-313 own their respective documentation and
governance dispositions. BL-315 owns later closure-evidence checks, BL-368
owns navigation preservation and BL-369 consumes applicable release evidence.
Regular publication requires exact-candidate verification of the public policy
and its operational evidence under the [release acceptance](release-scope.md#public-release-strategy).
BL-263 owns the reusable check in the Version 1.0 gate, with positive and
negative tests bound to the exact candidate and release state.

### Technical readiness

Before implementation, the accepted owner records the applicable bindings
below. A backlog item uses its family and traceability rows. An issue-only
fix records them in its existing assignment and task evidence and links the
relevant current controls. Read the issue and its acceptance evidence
alongside the authorized fix scope.

1. **Target architecture role:** MCP adapter, transport, application and
   authorization, domain, jobs and state, execution backend, platform or Native
   Tool adapter, host and runtime, release and validation, or an explicitly
   defined additional layer.
2. **Authoritative sources:** the maintained architecture, security,
   specification, planning, ADR, and public-contract sections governing it.
3. **Hard prerequisites:** only decisions and technical owners whose completed contracts must exist before this owner's implementation can start. Keep later consumers, same-family work, validation owners, and retrofit targets out of this field. Name the concrete result that must be available before implementation. Completed and evidenced foundations may be reused without reopening the earlier owner.
4. **Must reuse:** retained packages, established contracts, stores, guards,
   validators, and interfaces to extend instead of rebuilding.
5. **Retrofit targets:** existing implementation, configuration, and public
   contracts that must migrate when the new architecture lands; write `none`
   only after inspecting the current implementation.
6. **Public contract delta:** tool names, schemas, config, error, protocol,
   version, and release effects, including an explicit `none` where true.
7. **Security and resource invariants:** authorization order, principal, group,
   profile, root, capability, risk, backend and generation binding; fail-closed
   behavior, bounds, audit/redaction, stdout purity, and platform parity as
   applicable.
8. **Forbidden alternatives:** second result stores, parallel authorization or
   root validators, global registry mutation for per-client catalogs, ad hoc
   public tools, raw-shell or native passthrough, and duplicate dispatch paths.
9. **Acceptance and validation:** focused positive/negative/boundary tests,
   current [testing requirements](../testing.md), and successor CI owners.
10. **Completion state:** the old path to migrate or retire and the disposition
    of any remaining work. For a closing BL, bind an intentionally deferred
    deliverable in that item and one concrete successor BL. For an issue fix,
    record validation, required review, integration, and the provider state
    in the existing result. A partial fix leaves the issue open and records
    the remaining acceptance.

Resolve the architecture role, hard prerequisites, reuse, retrofit
obligations, and acceptance path before implementation. The hard-prerequisite
graph must be acyclic and have no planned predecessor scheduled after its
consumer. A later consumer never becomes a prerequisite merely because it
reuses this owner's output. A new or
materially changed technical BL updates its family/task binding here and its
row in [architecture traceability](architecture-traceability.md) in the same
planning change. An architecture change identifies affected current controls,
public contracts, and retrofit targets. `BL-315` owns continuing consistency
review and planned machine checks; `BL-305` and `BL-306` remain completion
controls, and `BL-308` remains the architecture and ADR owner.

For each new or materially changed technical owner, use the completed
foundation's actual behavior and tests to identify its applicable obligations.
State each material obligation as an observable outcome in the canonical
backlog row or in the accepted issue fix's existing scope and evidence.
Cover the owner's operation, operands, variant, ingress, native
effect or result path. Name the reused or retrofitted boundary and the
evidence that must extend or pass before activation. Explain a plausible
obligation's inapplicability at the relevant boundary. Shared family
descriptions and links support these task-specific outcomes. Keep a hard
predecessor separate from reusable work, an existing retrofit target, a
consumer acceptance obligation, an activation condition and a validation
gate. Keep each completed owner closed.

Apply the relevant [security requirements](../security.md) and
[test and integration gates](../testing.md) to issue fixes through the affected
entry points. The existing [contributor workflow](../../CONTRIBUTING.md#product-defects)
governs issue references and authorized closure. An issue-only fix uses the
bound GitHub Issue identity throughout. BL status and BL traceability
updates apply to any backlog items that are part of the accepted scope.

Any owner that adds or materially changes a public tool, schema, effective
profile or capability composition, protocol revision, entry instructions, or
adapter that affects the public wire contract inherits
[BL-215 catalog acceptance](#bl-215-catalog-and-entry-budget-binding). An
internal-only adapter records that its catalog and entry
delta is absent and measures its own affected cost under its existing contract.

### Operational readiness for new capabilities

The feature owner binds delivery to the standard installation, the settings
required to use the feature, and the actual backend, profile, capability,
resource rights, risk ceiling and effective catalog admission. A new tool
inside an already authorized capability should become usable under the existing
policy without a separate per-tool setup step. Preserve explicit restrictions
and deny unavailable or unauthorized routes. New grants, external effects and
high-risk functions require explicit authorization.

Extend the shared diagnostic report and typed administrative configuration
where applicable and authorized. Bind settings to the canonical template,
validator, migration and version-matched documentation. Before activation,
prove a complete native workflow, representative denial, security and
disclosure, and applicable performance, catalog, wire and release acceptance.
Bind the actual settings, operator steps and supported delivery paths in
the feature owner's acceptance.

### BL-386 tool definition quality

BL-386 owns public discovery text in the current MCP adapter and the matching
developer validation route. The [tool contract](../tools.md), [MCP protocol](../protocol.md),
[capability profile ADR](../adr/capability-profiles.md), and [security model](../security.md)
define the behavior this text explains. Reuse BL-110/111 effective views, BL-200/202
wire metadata, BL-204/212/257 conformance snapshots, BL-205/214/215 byte gates,
and BL-352 root discovery. Those established contracts need no new predecessor.

Retrofit the ten tool declarations, published catalog and reviewed revision/profile
snapshots together. Describe the existing operands and defaults without changing
the functional schema, annotations, success schemas, profile selection, authorization,
errors, native effects, or JSON-RPC framing. Publish concise English definitions.
Use pinned, hash-verified TDQS 1.2 tooling outside the Go runtime and check the same
validated catalog in development and CI. Exercise malformed or incomplete projection,
missing parameter documentation, version mismatch, blocking findings, unavailable
tooling and network-denial paths. Bind any informational treatment of an official
shadowing candidate to its exact reviewed catalog evidence. Record both measured
catalogs and byte deltas, complete the independent review and leave release
versioning and distribution to their existing owners.

### BL-387 public identifier contract

BL-387 owns the pre-1.0 naming cutover at the typed TOML ingress, MCP tool
adapter and effective root discovery projection. Reuse the existing typed
configuration, profile union, root and named policy override, strict JSON,
effective catalog, authorization and native operation boundaries. The
completed BL-317 and BL-386 contracts supply workflow semantics and definition
quality evidence. No planned work is a prerequisite.

Retrofit the TOML options listed in the [migration guide](../migration.md),
including reserved option admission. Retrofit `read_file.max_bytes`,
`is_dir` for path metadata and directory entries, and
`follow_symbolic_links` and `allow_files_without_extension` in root detail.
Migrate decoders, result types, schema declarations, documentation, snapshots,
benchmarks and downstream fixtures together. Preserve configured rights and
the distinction between those rights and the authorized `capabilities`
projection. Preserve exact IDs, failure categories, authorization, defaults,
effects, MCP-defined names and existing stored evidence formats. Use one
strict cutover with a manual migration and compatible configuration/binary
rollback.

Every later owner that introduces or materially changes a public identifier
applies the [naming rules](../tool-conventions.md#naming-and-exposure). Bind
the affected public declarations and ingress or result consumers. Verify
syntax, exact identity and collision handling, schema/runtime agreement and
the meaning of each name in its own context. Apply relevant wire, catalog,
workflow and definition-quality checks against complete authorized
representations. Review semantic clarity and tool selection independently
of syntactic tests and approximate token counts.

| Later owner | Acceptance |
|---|---|
| BL-181–BL-188 | Apply the naming rules to provider and module IDs and their references when defining each provider contract. |
| BL-219 | Bind fingerprints and cache identity to the actual catalog and effective public projections. Exercise misses when an identifier changes contract identity. |
| BL-256 | Apply the naming and definition checks to each exact composition in catalog-budget validation. |
| BL-258 | Measure full payload and response variants with the current field names and prove complete semantic results. |
| BL-263 | Verify the shipped identifier contract and its migration evidence before stable Version 1.0. |
| BL-373 | Use the current configuration keys and distinguish configured rights from authorized effective projections. |
| BL-382 | Apply the rules and reserved-name checks to restrictive tool and operation selectors. |
| BL-385 | Preserve the current public JSON fields and independently verify persisted formats during JSON migration. |

Run native Windows and Linux config, authorization, effect, wire and catalog
acceptance on both revision/profile paths. Validate the complete snapshots
with the pinned TDQS gate, compare before and after, and require fresh
disposition for findings on changed catalogs. Measure bytes and reference
tokens on semantically equivalent full projections. For the 500-entry
`list_directory` fixture, `is_dir` adds one UTF-8 byte per entry. The
`collection-large` response and result ceilings each account for those
500 bytes. Overhead, amplification and approximate token-cost ceilings
retain their existing limits. The independent review binds the candidate, tests, migration and
Unreleased notes. BL-263 consumes the delivered contract.

## Release-unassigned protocol, integrity, and capabilities

These owners use the existing architecture, security and validation
boundaries. The following bindings define implementation scope. The backlog
defines each owner's measurable acceptance and release placement.

- **BL-377.** The transport-neutral protocol adapter and shared strict JSON
  primitives retrofit STDIO, envelope validation, initialization, revision
  routing, discovery, tools/list, tools/call, filesystem arguments and
  named-root pagination. Reuse BL-018/019/020/203/204/205/207/208/212/257/371,
  the result budgets and wire instrumentation, and BL-378 operation receipts.
  Bind the full framed limit before release and reserve existing required
  receipts before effects. Validate Unicode, duplicate names, bounded parser
  work, exact IDs, lifecycle, frame recovery and out-of-budget termination.
  BL-377 acceptance applied BL-110/111/159/160/161/166/171/236/239/352 to the
  enabled legacy route and exercised the separate stateless test candidate.
  The current qualified routes are recorded in the protocol matrix. Compare accepted
  descriptive metadata variants and distinguish parse rejection, policy
  denial, observed effects and actual release. Each later owner runs the
  applicable executable checks through its own route before activation.
  BL-219 retains revision activation, and BL-385 owns wider JSON API migration.
- **BL-378.** The filesystem domain and service retrofit
  copy, write, native effects and finalization through the existing registry,
  application service and BL-236 result binding. Classify `COMPLETE`,
  `NO_EFFECT`, `PARTIAL` and `UNCERTAIN` from observed evidence and keep
  I/O causes and release independent. BL-166 projects bounded observations.
  The MCP adapter projects safe error categories and an optional effect,
  while preserving public success schemas and admission before mutation.
  Bind the same trusts, named roots, native identities, operand policies,
  effect coordination and resource limits. Prove the contract in Windows and
  native Linux tests, with independent denied operands and varied BL-171
  annotations. Reuse adds no hard predecessor. Each affected owner binds
  its own operation, native, wire or audit evidence and extra success or
  failure conditions in the canonical backlog. BL-376 retains its own
  staging, verification and cross-root publication acceptance.
- **BL-379.** Extend the system-domain and native adapter boundary in the
  [system plan](tool-adapters.md#bl-220-system-and-platform) with bounded
  demand-driven sampling. BL-153 supplies the common system observation
  contract, BL-156 supplies field projection and redaction, and BL-157
  supplies server-side system authorization. Execute each observation
  through BL-236 with the verified caller, policy, selected backend,
  cancellation, limits and correlation. Reuse BL-220 native adapter
  policy and BL-189–BL-199 definitions where the measurement matches.
  Before exposing process metrics, validate integration with BL-114/116
  native observation, BL-118 process rights and BL-119/120 managed
  ownership and PID-reuse protection. Require verified native start
  identity or a proven native handle as applicable. Use the same process
  engine and distinguish unsupported samples from authorized observations.
  BL-239 binds later or retained samples to their original scope and
  current rights at collection and release. Extend BL-171 with native
  observation, protected output and audit checks under varying metadata.
  Validate privacy, units and limits on Windows and Linux before exposure.
- **BL-380.** See [shared runtime diagnostics](#bl-380-shared-runtime-diagnostics).
- **BL-381.** Extend the MCP resource boundary over the shared filesystem
  application and native root checks. BL-101/102 bind named-root identity,
  BL-159/236 bind current read authority, and BL-239 applies to retained
  binding and policy changes. BL-218 continues to own generated result
  storage and handoff. Decide exact URI, MIME, encoding and caching behavior
  per selected revision. Apply BL-219 to cache scope and invalidation. If
  discovery is offered, require authorized, bounded enumeration and
  reauthorize each continuation. Test actual clients before exposing each
  revision and transport. Validate reauthorization, protected presence
  and absence, and denial before release under varied BL-171 resource and
  client metadata. Keep one path authorization and read implementation.
- **BL-382.** Narrow the BL-103/110 effective composition and BL-159/236
  authorization through a single restriction in the existing policy
  snapshot. Retrofit catalog projection, direct dispatch and BL-239 retained
  state readback. Extend BL-219 invalidation for affected views while
  preserving root requirements. With no additional configured restriction,
  preserve existing authorized behavior. BL-373 consumes the same effective
  selection on supported administrative preview and commit paths. Document
  the selection surface and verify BL-171 metadata independence at actual
  discovery, dispatch, effects, audit and release. Tool names, aliasing and
  fallback cannot grant authority.
  Bind the public selector table to the trusted tool and variant declarations.
  Compile exclusions once per policy snapshot; the compiled operation keys
  and their effective-set identity serve dispatch, catalog projection,
  authentication, retained admission and diagnostic checks.
- **BL-383.** Prepare release-side official Registry metadata and native
  package verification under the [release scope](release-scope.md).
  Evaluate native archives and MCPB without repacking or replacing BL-364
  assets by default. Reuse BL-248/255 verification and original identity,
  BL-262 provenance and BL-372 versioning. The offline preparation must
  verify publisher binding, versions, archive bytes and reproducibility.
  Packaging decisions, trust, credentials and actual publication require
  their own authorization. BL-171 is inapplicable to the offline metadata
  and packaging scope. Apply BL-377 strict JSON admission to suitable new
  or materially changed Registry metadata, manifest, and package-evidence
  readers. Use independent archive fixtures to verify exact bytes and native
  conformance evidence to verify the claimed revision.

- **BL-385.** Inventory project-owned JSON readers, writers, streaming
  decoders, custom marshalers, and persistent contracts. Reuse BL-377's
  strict JSON primitives and migrate suitable consumers to native Go JSON v2.
  Bind byte-sensitive hashes, snapshots, audit, release and supply-chain
  subjects. Verify ordering, escaping, null and empty representations and
  omission rules against the existing contracts or an expressly decided
  migration. Remove redundant code only after parity. Measure CPU, memory,
  allocations, latency and wire size. Record justified v1 exceptions and
  run native security and compatibility regressions. Include the existing MCP
  response envelope and tool result readers in
  [`internal/benchmark/protocol.go`](../../internal/benchmark/protocol.go)
  and the bounded input required at the response read in
  [`internal/benchmark/runner.go`](../../internal/benchmark/runner.go).
  Preserve independent wire and benchmark test oracles. BL-319 owns strict
  admission for suitable new or materially changed benchmark provenance
  readers. BL-326 and BL-328 retain Unicode and admission bounds for benchmark
  artifacts, budgets, and workload catalogs.
  Vendor code and new runtime dependencies are outside this migration.

## Foundation and consumer order

### BL-380 shared runtime diagnostics

BL-380 owns the transport-independent diagnosis and the local CLI adapter.
The passive route reuses the trusted pre-start configuration and runtime
bindings without activating MCP, an audit store, or a host. The separately
requested files probe uses typed local admission through the existing
execution policy, filesystem service, audited effect boundary, and native
backend. Keep technical support, authorization and observed effects distinct.
Bind initial creation, verification, nonrecursive cleanup and observed
poststate to the selected root and the run's own test object.
Compose each diagnostic through the trusted session, policy and native backend
binding. Domain components supply effect-free observations and explicitly
selected probes. The common runner retains the component-independent
preflight and dispatch contract. Passive admission is observed through the
shared authorizer. A rejected active request records its actual decision in
the configured audit context.

Retrofit CLI dispatch and bootstrap, BL-236 execution context, BL-159
authorization, BL-166 audit admission, BL-374 root protection and BL-378
completion accounting. Reuse the production revision policy strictly as an
observation. Verify independently expected route, disposition, bytes,
finalization and cleanup with the BL-317 and BL-323 gates on native Windows and
Linux. BL-223/243/341 retain configuration use, operator delivery and host
lifecycle. BL-361 retains audit administration.

BL-388 owns passive MCP, BL-389 active MCP, BL-390 managed-host IPC and BL-391
Streamable HTTP through the corresponding BL-370/MCP routes. BL-392 owns
targeted relative-path probes and BL-393 explicitly authorized repair. Each
consumer binds its individual authorization, effects, disclosure and
acceptance. Reuse alone adds no scheduling prerequisite.
Record the owner and route's diagnostic workload in BL-323 `operation:fixture`
format or record a specific non-consumer reason. The qualified BL-323 proof
binds the declared workloads to the executing owner and target. BL-380's
foundation retains `check:passive` and `check:files`. Other owners declare the
fixture for their actual boundary. For example, managed launch uses the
`start_process` route for its admitted child fixture and self-repair uses its
approved repair and independently verified poststate.

For independently activated transports, bind each `<transport>/<public_name>`
workload to the transport state on that existing public tool inventory row.
For BL-391, passive-only Streamable HTTP activation qualifies the `run_check`
workload. The `run_active_check` workload becomes required when its own
Streamable HTTP route activates. Each route retains its own managed-host,
caller, protocol and applicable probe gates. BL-396 extends the core and local
CLI with detailed reporting. BL-380 remains completed.

### BL-396 effective configuration and tool availability reporting

**Role and reuse.** Extend the BL-380 passive composer, check result model
and text/JSON projectors using completed BL-021, BL-103/108, BL-110,
BL-159/236, BL-233/374 and BL-382. Derive a bounded, consistent observation
from the selected role/configuration, trusted definitions, effective policy,
catalog admission and actual runtime and backend. Reuse production admission
where it can be observed without effects. Mark unverified bindings explicitly.
Keep one model for both renderers and later authorized projections. Preserve
existing CLI forms or qualify a reviewed compatibility migration. There is
no second diagnostic engine or tool list. First-run provisioning, management,
an MCP diagnostics adapter and resolution of
[issue #418](https://github.com/thomasweidner/flashgate-mcp/issues/418) are
independent. The issue retains its own diagnosis, authorization and acceptance.

**Public delta and invariants.** Represent configuration missing, invalid
or valid separately from runtime readiness. Project the effective profile,
grants, risk ceiling and authorized roots and rights. Distinguish implemented,
unsupported and unimplemented operations, missing backend or resources,
permission or risk denial and BL-382 restrictions. Give safe reasons and
next actions and distinguish passive observations and explicit active checks
from their passed, failed, not run or unverified outcomes. Local observations
do not establish admission for every session or operand. Passive checks never
start MCP, a host or audit storage or perform a native tool probe. Explicit
active probes still use the existing BL-380 admission and effect limits.

Use authorized, redacted projections. Exclude secrets, raw configuration,
sensitive paths, protected resources and hidden catalog facts from unauthorized
views, including counts, filter responses, errors and hints. Bound work,
items, elapsed time and encoded bytes. Define bounded selection, explicit
incomplete-result semantics and stable order, with safety-critical summaries
preserved when detail is restricted. BL-388 and later adapters own their
authorization, disclosure and wire acceptance.

**Acceptance.** On native Windows and Linux verify identical text and JSON
semantics across config states, profile/root/risk combinations, actual
omitted, empty and restrictive BL-382 settings, independent backend and
resource evidence, and pass/fail/not-run/unverified outcomes. Use bounded
fixtures for unsupported and unimplemented definitions. Test passive no-effect,
protected and cross-scope non-disclosure, malformed selections, large catalogs
and incomplete results. Qualify BL-317/323 evidence independently of output size.
Later wire consumers prove the actual revision and frame under BL-377. Update
version-matched CLI, configuration and troubleshooting guidance at delivery.

### BL-350 agent skill and offline management

Ship one canonical Agent Skills directory and embed those same files in the
existing native binary. The strategy and references consume the active
BL-110 catalog, BL-382 restrictions, BL-216 instructions when available and
BL-387 public identifiers. Examples use an actual installed release and
negotiated revision. The current passive BL-380 CLI and its explicit active
probe have separate selection and effect boundaries. Suppress batch, job and
resource examples where the current session does not provide those routes.

The CLI selects one documented client and an explicit project or the
executing account's user scope. Keep explicit status, install, update,
uninstall and export outside normal server startup. For managed targets,
verify the selected scope, native identity, unchanged manifest contents and
independent local installation receipt. Stage complete bytes before
publication. Refuse links, unproven ownership, modified installations and
ambiguous transitions. Confirm the held native identity and expected bytes
after a move. Retain the previous tree and receipt outside skill discovery
for the operator to recover or reconcile.

On Windows, the same authorized install or update may make one additional
no-replace attempt to publish `staged` as `skills/flashgate` after a direct
native error 5 or 32. The 500 ms monotonic start budget runs from the first
native failure and includes the brief pause, reconciliation, and admission.
Reconfirm the same scope, held lock, stage, manifest, bytes, receipts, and any
backup. Require an absent live target and live receipt and verify ordinary
delete access to the stage and ordinary add-subdirectory access at the bound
target parent. A collision, drift, failed admission, ambiguous poststate, or
expired budget bars a second attempt. An uncertain state retains the lock and
original objects. A verified failed publication can use the existing recovery
path. Backup, receipt, rollback, uninstall, and Linux moves retain one attempt.

Validate one canonical entry with relative references. Use the existing
approximate token method for the 150-token discovery and 1,500-token document
budgets. Verify manifest and export parity, compare binary sizes, and exercise
allowed and denied current examples and isolated management cases on native
Windows and Linux. Preserve the existing release asset contract.

Public owner changes that affect skill guidance update the applicable
reference and examples in the same delivery. Each affected backlog owner
binds its positive case, denial or unavailable case, and executable gate in
its own BL-350 acceptance. Internal owners record a concrete reason for
inapplicability. BL-306 and BL-315 enforce structural and semantic parity at
closure. The future Skills over MCP owner binds a separate extension revision,
authorization, conformance and activation to the same embedded source.

### Skills over MCP

The future BL-398 owner consumes the same canonical source through the
io.modelcontextprotocol/skills extension. Before activation, pin the released
extension revision and compatible MCP base revision, then verify the actual
client negotiation and eligible catalog. Reuse bounded Resources for
authorized file retrieval. Bind manifest file sizes and digests, cache
validation and invalidation to current authorization and the selected server
identity. Keep direct document retrieval under BL-381 and generated result
handoff under BL-218.

Conformance must exercise discovery and complete admitted retrieval, inactive
extensions, denied resources, stale manifests, path confinement and clients
without extension support. Client activation remains client-controlled.

Consume the embedded package independently from the offline CLI dispatcher
and its native exit projection. Negotiated reads derive their authority from
the actual transport, caller, role, backend and generation. A CLI install,
update, export or receipt conveys no extension permission. Validate exact
member bytes on an admitted session and deny stale or foreign state before
content release. The extension adds no skill-management effect.

### BL-216 server instructions

BL-216 owns the typed text projection from the already activated catalog
view. Use the exact protocol, backend, representation and admitted operation
keys for each clause. Keep clause identities and ordering stable, deduplicate
text, and retain every applicable statement. An unbound view fails. A valid
empty catalog keeps the general scope and authorization clause.

At the BL-216 cutover, the [entry contract](../protocol.md#server-instructions)
and [separate byte budgets](efficiency.md#compact-server-instructions) applied
to production initialization and the stateless test candidate. Verify exact
expected text independently from the projector, including omitted variants,
protected metadata, result semantics, and existing native authorization.
Keep the candidate revision behind its current activation policy.

BL-219 subsequently qualified stateless discovery for the direct STDIO
targets in the [current protocol matrix](../mcp-protocol-matrix.json).
The same clause and entry-budget acceptance applies on those targets.

Each owner open at the BL-216 cutover or registered later records one
`BL-216` disposition. A direct, indirect, or validation consumer names
the reused contract, a meaningful positive case, a negative case, and the
executable gate. A non-consumer gives a specific reason. Do not remove a
required disposition when an owner becomes Completed. The doccheck exemptions
are the fixed set of Completed owners in the cutover backlog. Later owners
update the [planned guidance](tool-adapters.md#planned-server-instruction-coverage)
as their exact contracts are activated.

### BL-317 workflow semantics

BL-317 supplies the validation foundation for complete deterministic work
independently of byte, timing and resource ceilings. It reuses BL-214 exact
framing and payload accounting, BL-377 strict result boundaries, the BL-386
reviewed profile snapshots, and the applicable authorization and native
effect gates. It does not activate future tools, providers or transports.

Current startup, catalog and reference workflows bind each ordered request
to its independently expected operation, fixture, result and lifecycle.
Validate the negotiated revision, initialized sequence, complete profile
catalog, actual text bytes, ordered directory metadata and operand-specific
path state. Only qualified samples contribute counters and aggregates. The
V2 artifact verifier reconstructs expectations before accepting each
observation and recomputes deterministic aggregates and applicable budgets.
The [benchmark contract](../../benchmarks/README.md) defines the measured
boundaries and historical V1 compatibility.

Each open [canonical owner](../../BACKLOG.md#canonical-task-catalog) declares
one direct, indirect, validation or inapplicable relationship. A consumer's
own activation gate must accept the named complete fixture and reject the
named wrong or incomplete case even below size limits. Use native effects,
actual authorization and correct ownership wherever the boundary calls
for them. Doccheck enforces the presence and structure of these owner
bindings after completion as well. The historical exemption is limited to
the IDs already completed in the pre-BL-317 backlog. The
relationships do not add blanket implementation prerequisites.

The release, protocol, payload and native-adapter contracts can be reused independently of Operations and Jobs. The delivered configuration, named-root, profile, context, authorization, catalog, audit and state contracts provide the foundation for BL-219 and BL-256. BL-084–BL-089 establish the Operations lifecycle and BL-090 adds bounded result storage. BL-218 consumes the store and BL-210 also requires final Tasks selection and fallback. BL-258 consumes the measured resource handoff. BL-213 single transmission is already available without the store. BL-163 and the typed-execution owners apply BL-220's native adapter policy. [Architecture traceability](architecture-traceability.md) owns the applicable hard edges and retrofit targets.

### BL-062 scoped native disk usage

BL-062 owns the single typed Windows and Linux native capacity operation.
Bind `system.read`, the typed root selector and exact authorized native volume
and object identity through observation and delivery. Use supported native
interfaces and emit bounded totals in documented units. Treat directory size
as a separate measurement and preserve explicit unavailable or denied outcomes.
Fail closed on unsupported, protected, foreign, stale or substituted scope
without probing it. Keep device, path and volume identifiers out of returned
totals and audit records. Verify admitted totals against independent native
observations and measure query count and latency on each supported backend.

[BL-154 owns the public projection](tool-adapters.md#bl-154-public-disk-usage).
It reuses the typed operation and consumes BL-062's independently verified
scope, usage and workload evidence before public activation. Qualify the two
backlog owners in one delivery assignment. Each owner retains its own
acceptance and completion evidence.

### BL-323 benchmark coverage

BL-323 supplies the evidence contract for benchmark and efficiency coverage
claims. Reuse the V2 runner and independent artifact validator from BL-317,
the BL-214/215 wire and fixture gates, the effective catalog from BL-110/111,
the reviewed BL-386 snapshots, and the applicable authorization and native
effect gates. The [coverage inventory](../../benchmarks/README.md#coverage-inventory)
projects these executable contracts and identifies the original V1 baseline
artifacts using their historical validator. Product operation and result
contracts remain with their current owners.

Every new or materially changed owner records one foundation, direct,
indirect, validation or reasoned inapplicable relationship in its canonical
backlog row. An applicable relationship names a representative `Scenario`,
independently observed `Evidence`, applicable `Budget`, `Positive` and
`Negative` outcomes, and an executable `Gate`. Include the actual platform,
profile, revision, backend or transport wherever it changes what is measured.
Plan future gates with the owner that will activate or validate the workload.
Reuse of the foundation creates no hard scheduling dependency.

The acceptance fields appear once and in the documented order. A planning row
names its intended gate. It can then identify required case names in
`Workloads` and the supported native test targets in `Targets`. List the
workloads as space-separated `operation:fixture` identities and the targets
as `windows`, `linux` or both. Before a public tool is marked implemented in
the adapter inventory, or an applicable owner becomes `Completed`, bind
`Workloads`, `Targets` and `Proof` in that order. The referenced Go gate uses
an owner-specific name such as `TestBL067Coverage` with a tracked project
`path/to/workload_test.go#TestBL067Coverage` locator.

- `Proof: V2 <scenario>/<profile> <gate>` binds an executable V2 scenario with
  its independently qualified requests and loaded hard and soft budgets.
  Each required workload matches the native operation and the request's
  bound fixture. For protocol-only requests use the method as the operation.
- `Proof: Wire <source>/<revision>/<profile>/<transport> <case> <gate>` binds an
  exact production or candidate wire case. This proof applies to validation
  and indirect consumers with an applicable wire obligation. The required
  workload matches the exact fixture and its tool or non-tool route.
- `Proof: Go <benchmark> <budget-test> <gate>` binds an owner-specific Go
  benchmark name, an owner-specific budget test with `Budget` in its name,
  and the owner gate. Every symbol uses the `path#symbol` locator. The budget
  test and the owner gate both run one named subtest per required workload.

On each named native target, Doccheck resolves the locators against the Go
tool's selected test files. It checks any benchmark in the compiled Go test
inventory, then runs the named tests with the existing Go JSON evidence
format. The owner gate must pass one subtest named exactly for each required
workload. Skipped or absent cases fail admission. Independent review checks
that these assertions exercise the intended fixture, limits and outcomes.
A V2 contract must pass the shared budget definition gate before its
inventory can be projected. The coverage guide publishes request-level V2
scope, reviewed conformance fixtures and transport-specific wire bindings.

For successful native copies, distinguish observed read and written bytes,
finalization, and independently verified destination content from receipt
wire size. For search, attribute observed scan, match and traversal work to
the admitted route and backend. Keep denied and failed samples distinct
from successful transfers. A conformance fixture, a Go benchmark definition,
a diagnostic observation and an independently qualified retained result
establish different facts.

Doccheck requires the owner binding, validates the derived Markdown block and
preserves the exemption for exact completed rows already present in the
pre-BL-323 backlog. The native workflow, conformance and wire tests prove
execution and parity. Editorial review still checks open prose, charts and
examples against these sources. The consumer must execute its appropriate
gate before making a coverage claim or closing its own acceptance.

### Shared controls for planned consumers

The [consumer traceability rows](architecture-traceability.md#planned-consumer-retrofits)
name the existing controls each owner extends. The canonical backlog defines
the owner's concrete scope and evidence. These bindings preserve the existing
implementation order and activation owners.

Rooted listing, search and directory work reuse native directory enumeration,
PathGuard, native object identity and the BL-105 meter. The operation retains
its remaining allowance across items, pages and permitted handoffs. Account
for visited or filtered entries, actual native bytes, complete returned
results and temporary reservations in the dimensions each operation uses.
Report a native traversal or read failure through the operation's existing
result class. Intentional paging and depth limits have their own bounded
semantics. A native failure cannot claim complete enumeration or retrieval.
Preserve the existing same-volume directory rename route. BL-060 adds the
directory-copy work and qualifies its own conflict, job and partial outcomes.

Retained work carries its original operation and native identity. Release
live admission while waiting and reacquire it before the next effect or
disclosure. If a native action succeeds and registry or result adoption
fails, preserve its observed effect and disposition the proved owned object
through its domain. The effect and its delivery are separate observations.
Shared host composition supplies one current principal, policy, catalog,
audit and lifecycle binding to filesystem, process, operations and system
domains. IPC and service adapters bind trusted peer, caller, effective
backend, host and connection separately before entering the same admission.

The MCP revision owner binds actual startup, router, parameter validation and
capability advertisement together with activation and conformance. Result
and delivery owners extend the existing domain completion, transfer and
protocol projections under BL-205/214/215. Measure useful content, result
bytes and complete frames for admitted, partial and denied cases when the
route can produce them. Bind exact revision entry in process benchmarks and
keep native execution, cross-builds, executable test proof and qualified
performance measurements distinct in candidate reporting.

Public definitions consume BL-386 and BL-387 on the actual admitted
composition. Provider owners carry the same reviewed identifier across
configuration, definitions, operation keys, audit and state. Global rights,
root and other operand permissions, risk and backend support remain distinct
in the shared capability catalog and BL-352 derivation. Use BL-166 bounds for
ordered operands, requirements and events. Keep reviewed dependency graphs
and scoped security assessments tied to the exact candidate under the
existing SBOM and provenance contracts.

## BL-166 structured audit and correlation

**Role and prerequisites.** BL-166 owns the transport-neutral audit lifecycle
for Version 1.0. BL-236 supplies trusted execution context and correlation.
BL-159 supplies the authorization decision. Reuse BL-110's effective catalog,
BL-233's typed TOML, BL-374's native protection, and the existing diagnostics,
size and measurement contracts.

**Reuse and retrofit.** Bind one recorder to each running server and one durable
budget to each configured server. Retrofit the direct STDIO composition, all
declared filesystem variants, the central authorization and effect admission
boundaries, and native path protection. Caller and effective execution identities
are separate. Extend the existing request correlation namespace with a runtime
generation. Keep the protocol, registration and logging contracts intact.

**Safety and public delta.** The typed audit configuration enables asynchronous
Operation First by default. Audit Required is selective and confirms durable
intent at the protected effect boundary. Safe projection precedes storage.
Bound loss, buffering, I/O and shutdown. A failure after a native effect
preserves the actual result. The append store is protected from ordinary tools,
coordinates concurrent direct server instances, and owns rotation and retention.
Successful metadata disclosure requires the same admission for present and
absent objects. The store confirms required intent while the durable batch
remains protected by the writer lock. Abnormal dispatch termination records an
uncertain outcome. Native byte counts reflect observed reads and writes even
when result release fails. Retention starts from the UTC observation day.
BL-361 owns administrative query, independent authorization and integrity.

**Acceptance.** Prove the production decisions and native effects, bounded
failure and recovery behavior, independent synthetic consumers, native
Windows/Linux concurrency and protection, conservative configurable
defaults, and wire parity. BL-244 owns quantitative native audit
comparison and tuning of batches, flush, queue pressure, contention,
durable intent, event loss, and shutdown. BL-166 acceptance uses
deterministic evidence for the shipped defaults and safety guarantees.
Record audit applicability for every new or materially changed technical item
as direct consumer, indirect consumer, validation owner, or not applicable
with a reason. Each applicable owner specifies its own events, field protection,
correlation, effect or release boundary, and applicable acceptance evidence.

## BL-236 execution identity

BL-236 supplies a transport-neutral application boundary after BL-100–BL-109,
BL-233 and BL-374/375. It replaces the direct MCP-to-root-registry execution
path of the eight filesystem tools. The existing catalog, effective profile,
explicit grants, risk classifications, resource limits, root registry,
PathGuard and protected native filesystems remain authoritative at their
respective boundaries.

Bind the OS-derived direct caller to the inherited STDIO session. Carry its
principal, permitted security attributes, trusted origin, server-generated
request and correlation ID, accepted protocol binding, cancellation, deadline
and response budget. Bind the full immutable effective policy snapshot and
runtime generation separately from the selected backend and effective OS
identity. The caller and public tool arguments cannot select the backend.

Dispatch typed operations and results through one application boundary. A
reviewed declaration binds the functional operation, risk and independently
ordered resource operands, including their roles, access requirements and
limits. Check the effective profile and each resource grant before backend
execution. Validate the same binding at the effect and result boundaries.
Carry the BL-109 working-directory proof when applicable and deny a process
effect without native enforcement. Preserve BL-374 protection and BL-375
exclusions on actual resources, aliases, indirect effects and content-derived
results. Keep the existing pre-effect mutation receipt budget.

Each successor consumes the shared context and its task-specific Backlog
acceptance. The owner declares the operation and resource rights and validates
the actual effect, result release or delegation under the selected OS identity.
Include an allowed case and a denied or stale binding case that demonstrates no
effect or useful result. Retained state uses BL-239. New transports must supply
trusted ingress identity and use the same dispatch. Capability discovery,
installed adapters, transport metadata and caller claims confer no authority.
There is no automatic backend fallback. Activation is gated by each successor's
native enforcement and security acceptance.

BL-159 owns the later common central policy decision. BL-237 implements the
dedicated service-account backend. BL-238 specifies the worker protocol and
BL-240 implements the isolated native workers. BL-236 activates the direct route
only. It has no public config, tool, schema or wire delta. Verify the existing
wire, result budget and catalog fixtures, native Windows and Linux protection,
race safety, and typed backend and operation extension with test fixtures.

## BL-159 central authorization

BL-159 owns the shared policy decision at `internal/execution.Dispatcher.Dispatch`.
BL-236 already routes all eight production STDIO filesystem operations through
this typed transition. BL-159 supplies the common Authorizer there. Trusted
composition registers immutable operation and variant declarations. The
Authorizer checks the selected declaration, effective grants and derived risk
before resolving operands, then proves each ordered operand's access from the
same snapshot. The production MCP registry is sealed after request-bound
registration. Native object, identity and PathGuard checks, result-budget
admission before mutation, and bound completion and result release remain
independent checks. BL-160 owns the broader denial matrix and BL-263 checks every
shipped route against its owner's evidence.

Every current or newly activated productive tool operation uses this transition.
This includes resource-free operations, changed variants under an existing
name, and independently dispatched effects and delivery actions without a
public tool name. The domain supplies a trusted declaration of the operation,
variant, required rights, risk and ordered resources with their roles. The
Authorizer uses the trusted caller, effective profile, risk ceiling and operand
rights from one validated policy snapshot. Reject missing, unknown or
incompatible declarations. Catalog visibility, annotations and technical
support confer no grants. A denied operation reaches neither a backend nor
its fallback.

The direct STDIO implementation preserves these declarations and access
requirements. Overwrite and recursive deletion select reviewed variants.
The same Dispatcher supports a resource-free declaration, covered at BL-159
acceptance by a test-only operation.

| Current operations | Required access |
|---|---|
| `list_directory`, `read_file`, `get_path_info` | `files.read` on the selected operand |
| `write_file`, `create_directory`, `delete_path` | `files.write` on the selected operand |
| `copy_path` | `files.read` on the source and `files.write` on the target |
| `move_path` | `files.write` on both operands |

Current copy and move require the same root ID for both operands. The separate
[BL-376 cross-root contract](#bl-376-explicit-cross-root-verified-file-copy)
governs directed cross-root copy and the grants reused by later directed variants.

### Authorization units and verification outcomes

- **Action and independent items.** Check the general action requirement before
  domain execution. If it is denied, reject the entire call. For admitted
  `read_files`, `get_paths_info`, `hash_paths` and `verify_paths` calls, authorize
  each input independently. Preserve its input position, return a safe per-item
  failure on denial and deliver allowed siblings within the shared response
  budget. Denied items produce no protected reads, hashes, cache entries or
  content-derived results.
- **Composite assertions.** Authorize all contributing operands before dispatch
  or release of a shared assertion such as `compare_paths(A, B)`. Apply this
  rule when a cached hash or other retained evidence is available. Suppress
  equality, difference and derived evidence when a contributing operand is
  denied.
- **Multi-step effects.** Require all determinable rights before the first
  effect. Revalidate applicable rights and bindings at each relevant effect
  boundary, including derived operands as they become known. On late denial,
  stop dependent effects and report only proven partial state visible to the
  caller. Before source deletion in a move, verify source identity, current
  deletion authority and verified destination adoption. A partial copy confers
  no authority to remove the source.

The planned `verify_paths` contract accepts one or more independent
expected-state records. A checked record has a confirmed match or mismatch.
Denied and otherwise unresolved records contribute neither a match nor a
mismatch. The aggregate follows the complete submitted set.

| Aggregate | Required outcome |
|---|---|
| `verified` | Every submitted record was checked and matched. |
| `mismatch` | Every submitted record was checked and at least one differed. |
| `partially_verified` | At least one record has a confirmed outcome and at least one remains unresolved. Keep confirmed mismatches visible in their corresponding item results. |
| `unverified` | No record has a confirmed outcome. |

The aggregate boolean `verified` is true only for the `verified` outcome. When
the caller lacks authority to check a name's existence, return the same safe
per-item `access_denied` whether the object exists or is absent, including for
an expected absence. Authorized, reliably established absence can confirm that
expectation. The BL-160 and BL-346 acceptance uses a match, a mismatch and a
denied item to require `partially_verified`, `verified: false`, and a visible
mismatch at its original position. Repeat with the denied name present and
absent and compare the full semantic client result.

### Protected fields and later actions

Apply field requirements before protected acquisition and at result projection.
Preserve them in predicates, counts, inferred statements, retained data,
alternate result representations, errors, diagnostics and audit. A denied
field contributes no caller-visible derived information.

In resolved FlashGate tool calls, a malformed opaque handle argument yields
`invalid_arguments`. A valid argument with a missing general action right
yields `access_denied` before lookup. With that right, a syntactically valid
unknown, foreign, expired, stale or currently invisible handle yields the same
safe `not_found`. Once an action has passed protected admission, its failure
uses the existing bounded tool error representation. Before effect admission,
use an ordinary normalized failure, cancellation or timeout. If the backend
had effect admission and completion is unproved, report `effect_uncertain`.
If the action completed and its output cannot be committed, report
`result_unavailable`. Never attach raw errors or result data to those
failures. Independent MCP methods use the error contract of their revision.

Under BL-239, match the originating scope and authorize the current action
before a job runs, a later status or control action takes effect, or a result,
page, resumed stream or buffered notification is released. A scheduled run
checks the rights of its bound identity at execution time. Server-owned cleanup
is restricted to resources with proven ownership. A provider callback that
adds rights, resources or effects requires a fresh BL-159 decision before the
effect. Even within the original scope, enforce the native effect and bound
result checks of the selected backend.

## BL-111 negative capability and effective catalog acceptance

BL-111 validates the BL-110 catalog at the same trusted policy and dispatch
boundaries used by BL-159 and BL-236. Derive coverage obligations from the
unfiltered registrations, declared operation variants, and admitted delivery
bindings. Use independent test expectations for functional grants, operation
risk, support, and scope. Reuse the BL-160 authorization and BL-161 native
fixtures, BL-166 audit observations, BL-171 metadata treatments, BL-239 retained
actions, and the BL-205/212/214/215 wire and activation checks.

Compare complete effective views with executable direct calls using valid
arguments. Bind the expected dispatch, acquisition, native effects, and
result-release evidence to the operation and its actual delivery route. Cover
partial all-rights grants, a tighter ceiling, unavailable support, stale views,
distinct callers and policy bindings, and requests against unadmitted views.
Verify deterministic discovery and opaque catalog denials. Check equivalent
policy under different descriptive metadata and verify current authorization
before any protected retained-state lookup or release. Keep synthetic expansion
isolated from production activation and exercise missing or invalid test evidence.

Bind fixture IDs independently of their executable arguments using the measured
operation and result bindings. Exercise separate fixtures even when they share
an operation and result. Compare actual native root handle acquisitions with
valid same-root controls and check the same coverage mechanism on an isolated
multi-domain composition with a distinct supported representation.

Each owner introducing or materially changing a tool, operation variant,
capability, effective profile, backend, catalog representation, ingress, or
retained action records specific negative visibility, invocation, policy,
support, or isolation cases and executable evidence in its canonical backlog
item. Extend the applicable validation gate before activation. Missing evidence
blocks validation. Subsequent work belongs to the introducing owner and leaves
the BL-111 foundation closed after acceptance.

## BL-160 authorization regression acceptance

The matrix verifies the BL-159 transition using BL-236's bound context,
BL-110's effective catalog, BL-166 decision and lifecycle audit, and BL-239's
retained authority. Domains supply test fixtures for their concrete operation
keys, rights, risk, operands, ingress, backend, effects and safe results.
Production declarations supply required route identities. Independent test
expectations supply the required rights, boundaries and visible outcomes.

Each enabling or materially changing owner adds applicable evidence under
its own backlog entry and extends the matrix where needed. Existing Go and
CI validation rejects missing executable coverage for applicable bound
routes. The owner exercises authorized controls, targeted denials and any
native or delivery boundary that can act or disclose after admission. A
descriptor, catalog snapshot or isolated mocked outcome cannot establish
execution. Retained domains use BL-239 with the domain's actual native and
release integration. BL-346 owns productive compare and verify acceptance.

The matrix and its fixtures are test infrastructure. Dependency closure for
`./cmd/server` remains subject to the existing production boundary.

## BL-161 native per-root policy regression acceptance

BL-161 extends the BL-160 test infrastructure at the typed execution, native
filesystem and result boundaries. Reuse BL-101–BL-109 for effective roots
and policies, BL-159 and BL-236 for authorization and dispatch, BL-166 for
audit, BL-239 for retained actions, and BL-374/375 for selected configuration
protection and path exclusions. The current product contracts are defined in
[security](../security.md), [configuration](../configuration.md), and
[ADR-005](../adr/filesystem-abstraction.md).

Bind the shipped named-root routes and existing native fixtures to the shared
matrix. The test oracle owns required rights, risk, exact root IDs, operand
roles, independent policy dimensions and expected boundaries. The effective
catalog and domain declarations supply the actual variant, ingress, protocol,
backend and delivery. The evidence must exercise the applicable boundary and
observe its permitted or denied acquisition, effect and disclosure.

Apply the existing audit-store protection to native path resolution before
releasing a result that would distinguish present from absent protected
operands. Bind the selected link entry and its parent separately from the
effective file checked for audit hardlinks. Preserve valid ordinary absence,
supported relative links and native effect revalidation.
Follow the [audit storage and access contract](../audit-lifecycle.md#storage-and-access).

Run the [BL-161 acceptance](../testing.md#bl-161-native-per-root-policy-matrix)
on Windows and native Linux. Keep exact-result and phase-specific effect
assertions for late denials, including any earlier authorized partial effect.
Validate TEMP at the existing reservation boundary. Use the current
non-executing CWD and retained-state fixtures where a product consumer is
pending. Cover same-root success and distinct-ID denial on current pair
routes. BL-376, BL-058 and BL-060 own their later activated cross-root variants.

Each future owner records its applicable dimensions and concrete evidence in
its own canonical backlog row and extends the shared executable gate before
activating its route. Apply the same rule to unnamed domain routes and
deferred delivery. A disabled route remains outside shipped coverage. The
runtime corrections cover audit protection before existence-dependent
result release and correct native link-entry and target identity binding.
They keep the existing dependencies, protocol schemas, product
configuration, version, migration and distribution contracts. Independent
terminal review and verified main readback govern closure.

## BL-171 annotation-independent authorization

BL-171 exercises the existing BL-160 authorization and BL-161 native matrices
with descriptive metadata varied independently of the functional declaration.
Reuse BL-202 discovery metadata, BL-110 catalog eligibility, BL-159 and BL-236
typed authorization and dispatch, BL-166 audit, and BL-239 retained admission.
The current STDIO tool declarations and conformance fixtures identify the
applicable operations, variants, representations and revisions. The same
trusted context, policy, backend support and operands govern each treatment.

Every newly activated or materially changed MCP operation, variant,
representation, ingress, backend or delivery path must preserve
annotation-independent authorization. Its canonical owner extends the existing
fixtures and validation contracts with executable positive and negative evidence
before activation. This applies to new revisions and transports, provider and
backend declarations, retained state and caches, and resource or result
delivery. Exercise the metadata types accepted or ignored at the affected
boundaries and check the actual dispatch, effect, audit and release as
applicable. The binding belongs to the owner that activates or materially
changes the path. BL-171 remains closed when these successors extend coverage.

The [BL-171 regression contract](../testing.md#bl-171-annotation-independent-authorization)
uses the current declarations and independent assertions. BL-171 adds no
runtime authorization layer, public metadata schema or revision activation.

## BL-239 execution context state binding

Retained state reuses the authenticated BL-236 dispatch, BL-159 authorization,
BL-110 catalog admission, and BL-166 audit correlation. The execution layer
attests the originating operation and immutable authority. The domain owns the
state, its subject, object proofs, budgets, synchronization and cleanup.

Bind principal ownership to a trusted identity domain and host lifetime.
Connection ownership further requires the original live connection. Capture
the originating effective profile, caller attributes, ordered resource scope,
limits, protocol, backend identity and originating request reference. The
originating record is evidence of scope. Each later action uses a current
admitted request and its own declared grants, risk and operand requirements.
Retained authority carries the principal's issued authentication revision on
each request. A trusted refresh publishes from an authenticated session with
its assigned policy and invalidates all older retained authority for that
principal within the same generation. Old requests cannot regain authority
when a grant is restored. Connection refresh can preserve the existing
connection lease, and callers with a restored grant use a fresh request.
Compatible policy revisions, grants, catalog additions and reconnects preserve
eligible state. Revocation withholds the affected action and leaves domain
retention in force. Additional grants cannot extend the original subject or
operand scope.

Validate the reference and check general rights before protected lookup. Use
the same opaque absence for inaccessible, missing and invalid existing state.
Use the same authority order for creation and redemption, followed by the
owning domain guard. Bounded callbacks must not acquire or publish authority.
The authority lease orders publication against the final effect and release.
State contracts declare which originating operands an action
requires. Domain proofs establish the necessary native identity, freshness and
lifetime for that action. Execution deadlines, live ownership and terminal
retention remain separate. Later recovery requires an explicit domain and
host lifecycle contract with new trustworthy object and authority evidence.

Retrofit the execution context, declaration, dispatch and audit integration.
Preserve the current filesystem tool schemas, registration and native guards.
Use test-only job, process, cursor, cache, result and event consumers for
positive, denied, expired, incompatible, concurrent and performance cases.
Run the Windows and native Linux candidate gates, race coverage and independent
review. Reconcile affected consumers under their respective backlog owners.
Record the internal foundation under Unreleased and confirm integration on
main. The public tool catalog, VERSION, distribution and configuration
require no changes for this foundation.

## BL-102 filesystem resource contract

BL-102 owns transport-neutral local filesystem addressing. Reuse
the completed BL-101 registry and its BL-233 configuration, BL-374 source
protection, shared effect coordination, and existing `internal/fs` and
PathGuard. Retrofit the eight current filesystem tool schemas, adapters and
bootstrap together. The [filesystem ADR](../adr/filesystem-abstraction.md)
and [security model](../security.md) govern confinement and native effects.

The filesystem interface receives an exact configured `RootID` and a relative
path together for each operand. The registry binds each ID to its validated
root backend, and that backend uses PathGuard for path resolution. Copy and
move receive separate source and target operands and reject distinct root IDs
before invoking native operations. The public fields are defined in the
[tool reference](../tools.md). The configured default ID remains part of the
TOML contract. Tool callers supply every ID and path explicitly.

Every new or materially changed local filesystem consumer must use this
boundary for direct and indirect filesystem operands, including working
directories, executables, inputs, outputs, archives, staging and cleanup.
Domain, Native Tool, execution and provider owners must prove that the native
route and its results preserve confinement, configuration protection and
limits. Each operand retains its own root binding. Root selection, capability
grants, per-root policy, principal authorization and backend selection are
separate controls. Registry keys, sysctls, services, the clipboard and other
non-filesystem resources use their own resource contracts.

Acceptance covers closed schemas, explicit selection in single and multiple
roots, aliases, redaction, native open and mutation checks, sibling effects,
and the existing catalog and platform gates. The [migration guide](../migration.md)
owns the client input change. Record it under Unreleased with the product
version assigned through release preparation. BL-103–BL-110, BL-159, BL-236,
BL-239 and BL-352 retain their respective policy, execution, state and
discovery scope. Independent terminal review is required before closure.

## BL-394 lossless native filesystem references

BL-394 owns lossless native object identity and typed rooted operands in
the filesystem domain and application layers. The existing MCP adapter
owns the public representation. The
[filesystem abstraction ADR](../adr/filesystem-abstraction.md), the
[rooted operand contract](#bl-102-filesystem-resource-contract), and the
[adapter acceptance](tool-adapters.md#planned-lossless-native-name-references)
govern design and implementation.

The hard prerequisites are the completed BL-102, BL-106/107, BL-159,
BL-236, BL-374/375 and BL-377 contracts. Reuse typed filesystem commands in
`internal/fsapp`, the shared PathGuard and native operand acquisition in
`internal/fs`, and the existing MCP schema and result projections.
Use BL-239 reauthorization and retained-scope rules when comparing
state-bound references with an explicitly encoded native relative path.
Any required retention or large-result dependency depends on that design
decision. BL-090 and BL-218 remain the existing store and delivery owners.

The owner decides public field names, encoding, lifecycle, interoperability
and migration after comparing both designs. Preserve valid Unicode inputs
and ordinary tool calls. Keep native names intact and distinguish display
from object addressing. A returned reference is directly reusable and
confers no rights. Apply current native identity, explicit root and per-operand
admission, capability, risk, file-type, exclusion, configuration and audit-store
protections. Use the existing link, mount and reparse controls and resource
limits. Keep one authorization path and one native identity model.

Retrofit listing, stat, read, write, copy, move and delete. Verify actual
readback and observed effects independently of the projected result.
Test complete allowed results and bounded denials for malformed, ambiguous,
out-of-scope or stale references. Verify actual replacement-character
names and ordinary valid Unicode under native Linux and applicable Windows
rules. Reuse BL-160/161/166/171 and BL-378 for authorization, correlation
and completion. Search, batch, pagination, archive, watch and resource
owners reapply the relevant identity and release checks on their own paths.

Run native round-trip tests, strict schema/conformance and both implemented
MCP revision test policies. Bind complete definitions, exposed variants,
names and migrations to BL-386/387 and the authorized catalog. BL-205/214/215
cover complete result, frame, catalog and entry limits. BL-317/323 evidence
compares the independently verified work and result with the ordinary Unicode
baseline, including CPU, RAM, wire size and token cost. Update the tool
reference, security and migration documentation for the selected contract.
Retire the interim behavior after the full owner acceptance passes.

## BL-104 named policies and root access

BL-104 owns the global named policy definitions in BL-233's typed TOML model
and the first consumer. Reuse BL-100 functional grants, BL-101's
immutable root registry, BL-102's exact operands, BL-103 profiles and risk,
and BL-374 configuration protection. Retrofit the config loader and root
registry used by server bootstrap and all eight filesystem operations. The
[configuration guide](../configuration.md#named-policies) defines the public
TOML delta. Tool names, schemas, and profile inventory stay stable.

A policy definition is inert until a resource references it. A consumer
projects the typed fields supported for its resource. Explicit resource fields
override matching fields individually, including an empty replacement list.
The filesystem consumer defaults missing access to read and checks each exact
root ID before backend dispatch. List, read, and stat require read. Write,
mkdir, and delete require write. Copy requires source read and target write.
Move requires write on both operands. The existing cross-root prohibition,
PathGuard, limits, selected-configuration protection, and profile checks
remain mandatory. Use the shared registry for current dispatch and preserve
the binding for future domain, Native Tool, and provider routes.

BL-105–BL-109 and later domain owners extend the same typed policy model with
their own supported fields and tests. BL-236 carries the effective policy in
context, BL-159 composes it with authorization, and BL-352 owns discovery.
BL-373 owns the dedicated authorized configuration route. Each later backend
owner proves the selected source and all delegated effects preserve BL-374.

Acceptance covers schema rejection, replacement and safe default semantics,
exact and overlapping roots, all eight operations, pre-dispatch denial and
redaction, independent profile gates, and native Windows/Linux configuration
protection and wire checks. Use the existing CI matrix and coverage gate.
The [migration guide](../migration.md#root-access) covers explicit write
opt-in for existing configurations. Record the change under Unreleased and
include the intended backlog closure in the independent terminal review.

## BL-108 per-root capability mapping

BL-108 extends the shared functional capability model. Reuse the
BL-100 catalog, sets and operation requirements; bind the BL-101/102 root IDs
and operands, BL-103 measured profile and risk policy, and BL-104 named policy
inheritance. Retrofit the typed TOML loader, bootstrap, root registry,
filesystem dispatch and all eight current filesystem tools.

Code declares operation requirements and their resource applicability. A
profile must grant every required capability within its risk ceiling. Each
applicable operand must also have the required capability in the selected
resource's access set from the same catalog snapshot. Copy needs source read
and target write. Move needs write on both operands. Both remain same-root
only. Backend or adapter availability conveys no authority.

Profile definitions use `[profiles.<id>]` and root definitions use
`[files.<id>]`. Keep profile selection, named policies and independent field
overrides. Root access accepts only known, filesystem-applicable capability IDs
and defaults to `files.read` if absent at both levels. An explicit list replaces
the inherited list. Reject the old nesting and short access values.

Preserve BL-105 limits, BL-106 file-type checks, BL-107 native identity and
link checks, and BL-374 configuration protection. BL-375 adds an independent
exclusion check that also applies with full functional grants.
Exercise the cutover, exact operands, profile/root intersection, risk,
pre-effect denial, active and inactive definitions, alias protection and
native platform gates. Tools, wire schemas, VERSION and dependencies remain
stable. Record the configuration break under Unreleased and in migration
guidance. Complete independent review and verify integration before closure.

Future consumers declare reviewed requirements and applicable resource
operands, reuse the same grants and access sets, and test denial independently
of technical availability. See the backlog's cross-epic rules.

## BL-109 process working-directory policy

BL-109 supplies a shared non-executing domain policy boundary. It reuses the
BL-101 exact root registry, BL-102 PathGuard and operand bindings, BL-104
named policies, BL-107 native identity, BL-108 resource capabilities,
BL-233 typed configuration, BL-374 protection and BL-375 exclusions.
Extend the typed TOML loader, immutable root definitions and existing
registry backends. Preserve independent profile and risk checks. Bind the
selected directory, root and effective policy without exposing a native path.

Validate strict defaults and overrides, exact root and directory identity,
protected effects, overlapping roots and exclusions, missing grants and
enforcement, and denial before the non-executing dispatch boundary on native
Windows and Linux. Keep MCP schemas, advertised tools, VERSION and dependencies
stable. BL-139 integrates the operand into typed execution and BL-151 owns
productive activation. Execution owners apply the durable
[working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects)
at their effect boundary and test the actual enforcement.

## BL-105 resource limits

BL-105 is a shared domain policy foundation, with configuration and MCP result
adapters. Its hard prerequisites are completed BL-233/374 and BL-100–104.
Extend the typed TOML model, named-policy composition, immutable root registry,
`internal/fs` and the existing single-transmission result and transport paths.
Retrofit every current filesystem tool, protocol limit, logging record bound,
IPC frame setting, bootstrap, fixtures and maintained configuration examples.

Global `files` limits are hard ceilings. A named policy supplies optional
per-field limits; explicit root fields replace those fields. Reject attempts
to exceed global ceilings, including unused policy definitions. Request and
operation bounds may only tighten the effective root snapshot. Access,
capabilities, risk, PathGuard and selected-configuration protection remain
independent gates. Copy stays within one exact root ID and consumes the same
write bound as a complete write, plus its source file/scan bounds.

Use positive byte integers or unambiguous English SI/IEC byte/bit strings for
size fields. Remove public byte-key aliases, including copy's separate bound.
One bounded exact parser and one canonical lossless formatter serve future
BL-373 configuration views. Startup normalizes only in memory and never writes
the configuration. Preserve tool schemas, revisions, error categories, wire
budgets and product VERSION; document breaking TOML migration in Unreleased.

FILE bounds content handled by read, write and copy. WRITE bounds new content
for write and copy. SCAN bounds bytes actually read and directory names visited,
including filtered entries; entry limits independently bound traversal.
RESULT bounds the serialized complete MCP result, including escaping and
revision-owned metadata. Adapters reserve their exact envelope additions with
the shared result allowance before effects; the protocol response bound includes JSON-RPC framing
and the transport newline. Mutating tools must admit their bounded receipt
before side effects. TEMP bounds aggregate live reservations per exact root
through `Registry.ReserveTemp`, plus tighter operation/request allowances; no current
filesystem operation creates scratch files. Memory and wire buffering retain
their separate existing bounds. Future scratch consumers reserve before
allocation and release on success, denial, cancellation and failure.

Small typed meters and root snapshots must be usable below MCP by Go and
simulated external backends. Missing necessary hard enforcement denies dispatch;
a backend configuration claim alone is insufficient. No external process is
activated. BL-151/152 retain actual OS enforcement, BL-090 retains result storage,
and BL-236/239 retain context and lifecycle extensions. Each future tool owner
declares applicable dimensions, measurement units, aggregate effects, hard
enforcement and cancellation/cleanup evidence in the existing BL-220 and
BL-205/214/215 contracts before activation. No second registry or quota engine.

Acceptance includes exact parser/formatter boundaries and roundtrips, unused
policy rejection, immutable and overlapping roots, all eight tools, no grants
from limits, protected operands, scan/filter exhaustion, safe serialized result
denial before mutations, full wire limits, concurrent reservations, adapter
parity and missing-enforcement negatives. Run the applicable native Windows and
Linux, race, coverage, conformance, documentation and source-hygiene gates in
the testing guide before independent terminal review.

## BL-106 per-root file-type policy

BL-106 supplies the shared filesystem file-type policy foundation.
It is a name restriction, not a MIME classifier. BACKLOG.md remains its sole task
and acceptance authority. The [filesystem ADR](../adr/filesystem-abstraction.md),
[capability ADR](../adr/capability-profiles.md),
[runtime configuration ADR](../adr/runtime-modes.md#configuration-contract),
[execution-identity ADR](../adr/execution-identity.md) and
[configuration protection contract](../security.md#configuration-trust-and-protection)
govern its boundary. Its hard prerequisites are completed BL-100–BL-104,
BL-233 and BL-374. BL-105 is not a hard prerequisite; its existing resource
controls remain applicable. Later domain, transport, Native Tool and provider
owners are consumers, not prerequisites or unfinished BL-106 deliverables.

Extend `internal/config`, BL-104 named-policy inheritance and per-field root
overrides, `internal/roots` immutable snapshots, `internal/fs`, PathGuard and
the shared configuration protection/effect coordination. Resolve and validate
once before exposure; pass an immutable effective policy below MCP. Do not
add runtime TOML parsers, a second root validator, security registry, policy
engine or adapter-specific allowlist.

### TOML and matching contract

The typed bootstrap model supports the following fields under
`[policy.<name>]` and `[files.<id>]` only:

```toml
[policy.documents]
allowed_extensions = [".txt", ".md", ".tar.gz"]
allow_files_without_extension = false

[files.work]
path = "/srv/flashgate/work"
policy_id = "documents"
allowed_extensions = [".txt", ".md"]

[files.unrestricted]
path = "/srv/flashgate/unrestricted"
policy_id = "documents"
allowed_extensions = "unrestricted"
allow_files_without_extension = true
```

An absent root field inherits that field from its referenced policy. An
explicit root list replaces the entire inherited list, including `[]`.
The exact scalar `allowed_extensions = "unrestricted"` explicitly removes
an inherited restriction on suffixed names; no other scalar string is valid.
An explicit boolean replaces the inherited boolean independently. Resolve
both fields before applying defaults; omission at the root is inheritance,
not a reset. If `allowed_extensions` is absent at both levels, there is no
additional extension restriction. Preserve this distinction in the typed
model: absence and an explicit empty list must never collapse to one value.

If `allow_files_without_extension` is absent at both levels, its effective default is
true for absent or explicit unrestricted extensions, and false for an
explicit extension list, including `[]`. An explicit or inherited boolean
always takes precedence over this mode-dependent default. Thus a root that
removes a restrictive policy for all names sets both fields as in the
`unrestricted` example above; the scalar alone does not erase an inherited
`allow_files_without_extension = false`. A root can likewise replace an unrestricted
extension mode with a list while independently retaining or overriding the
inherited extensionless setting.

| Effective extension setting | Effective extensionless setting | Additional name restriction |
|---|---|---|
| Absent or `"unrestricted"` | No explicit/inherited boolean: true | None, including extensionless files |
| Absent or `"unrestricted"` | Explicit/inherited false | Suffixed names only |
| `[]` | No explicit/inherited boolean, or false | No regular-file names admitted |
| `[]` | Explicit/inherited true | Extensionless names only |
| `[".txt"]` | No explicit/inherited boolean, or false | Matching `.txt` names only |
| `[".txt"]` | Explicit/inherited true | Matching `.txt` and extensionless names |

A validated empty list always denies all suffixed files; it never means
unrestricted access. Missing configuration adds no file-type restriction
and does not require existing configurations to opt back into file access.
Resolve these semantics once into each immutable effective root policy. Validate
even unused policy definitions. Unknown fields/references, wrong types,
duplicate keys or entries, malformed tokens and unsupported policy forms
fail startup without partial activation or fallback. Unrestricted matching
removes only this name restriction; all other security controls still apply.

Each extension token starts with a literal dot followed by one or more
nonempty dot-separated ASCII segments matching `[a-z0-9][a-z0-9_-]*`.
Require lowercase canonical tokens and reject whitespace, empty segments,
wildcards, MIME names, path/stream separators, control characters and
non-ASCII lookalikes. Extension lists contain no wildcard or allow-all token;
the distinct scalar `"unrestricted"` is the explicit unrestricted mode.
For a restricted list, match only complete terminal suffixes of a regular
file's final basename using ASCII
case folding, independent of OS locale and filesystem case behavior. An
allowed `.gz` also matches `a.tar.gz`; `.tar.gz` alone admits `a.tar.gz`,
not `a.gz`. `.txt` admits `A.TXT`, not `a.txt.exe`. Never trim trailing dots
or spaces, decode escapes, normalize lookalikes or remove a final suffix
to obtain a match. Deny ambiguous native name mappings that cannot preserve
this interpretation. A name with no dot after its first character, including
`.env`, is extensionless and requires `allow_files_without_extension = true`;
`.env.txt` is suffixed. A trailing dot or empty final segment is not an
extensionless escape. An extension requires a nonempty basename before its
leading dot.

Keep name matching, content/MIME classification and native object type
separate. An allowed suffix neither proves contents nor turns a directory,
link, stream or special object into a regular file. Directory traversal and
creation use their existing structural contract, not a suffix exemption
for descendant files. Resolve permitted links through PathGuard; check the
applicable operand name and resolved regular-file name without allowing a
renamed link to launder a denied target type. Unsupported or unprovable
object/name classification denies the affected operation without content
sniffing, hydration or weaker backend fallback. Denials use the existing
redacted domain/MCP error mapping consistently across backends.

### Retrofit, invariants and acceptance

Retrofit all eight existing operations: `List`, `Read`, `Stat`, `Write`,
`Mkdir`, `Delete`, `Move` (including rename) and `Copy`. Bind each exact root
operand to its effective policy before backend dispatch and recheck at the
actual open/effect/result boundary as required by identity protection.
Listing omits denied file entries; stat and reads deny disallowed file
operands. Preserve permitted content-independent configuration metadata only
when all applicable policies allow it. Check prospective file names before
creation and source and destination names before copy, rename, move or
overwrite, including the existing destination object. For directory effects,
boundedly inspect every affected descendant file and projected destination;
deny a recursive mutation before effects if any required check fails. Include
parent creation, indirect effects, staging and cleanup where applicable.
Do not add directory copy, cross-root movement or another public operation.

Overlapping roots retain their exact selected ID and own effective policy;
do not borrow another root's permissions or retry under a more permissive
ID. Preserve shared alias/object checks and effect coordination, including
the selected runtime configuration path, loaded/current objects and protected
parents. An allowed extension, MIME claim or available backend grants no
authority and never overrides PathGuard, configuration protection,
capabilities, root access, principal restrictions or resource limits.
BL-107 retains native link/reparse semantics. No new protection guarantee
supersedes the documented independent-OS final-window residual; detectable
drift and FlashGate-started or delegated effects remain hard denials.

Acceptance requires native Windows and Linux positive, negative, boundary,
alias, deterministic race and unsupported cases through all eight operations.
Cover inheritance and replacement, absent/empty/invalid/duplicate/unsupported
policies, unrestricted overrides and independent boolean inheritance. Prove
absent configuration preserves access subject to existing controls, `[]`
denies suffixed names, and the table's extensionless cases remain distinct.
Cover immutable snapshots, case and compound suffixes, extensionless and
hidden names, deceptive/trailing/stream suffixes, non-regular objects, both
operands and overwrite, recursive pre-effect denial, overlapping roots and
protected aliases with otherwise complete grants. Prove no content open or
effect before denial and successful allowed siblings. Contract tests must
prove identical decisions and redacted failures across supported backends,
and denial when required classification or enforcement is unavailable.
Reuse existing MCP, BL-220 adapter, security, BL-105 resource, BL-205/214/215
wire/catalog, conformance, coverage, race and CI gates from the
[testing guide](../testing.md); do not introduce parallel gates.

Before eventual BL-106 closure, satisfy its full backlog acceptance and this
binding, reconcile configuration/template, migration, ADR/security/tool/test
documentation and Unreleased notes, and explicitly disposition VERSION,
tests/CI, candidate artifacts, release/distribution and security impact.
Require independent terminal review and verified integration. After full
implementation acceptance, BL-106
stays closed: later consumers extend their own acceptance and native/contract
tests for each applicable source, destination, backend, result, fallback and
delegated effect. BL-045 owns MIME/representations, BL-068 and its implementing
search BLs own search, BL-107 owns symlink/reparse behavior, BL-345, BL-347,
BL-348, BL-354, BL-359 and BL-360 own their platform and adapter semantics,
BL-181/188 own provider
decisions and runtime, and BL-373 owns authorized configuration management.
These consumers reuse the effective policy without creating another owner
authority or implicitly reopening BL-106.

The native implementation checks the original basename before OS path
normalization as well as the resolved name and object type. Relative symlink
relocation to another parent and directory moves containing relative links
remain denied under a restriction when their projected native target is not
proved. Same-parent link renames and absolute links still pass normal guards.
No productive external backend, new tool or deferred BL-106 feature is implied
by these explicit fail-closed unsupported routes.

## BL-107 per-root symlink and reparse policy

BL-107 extends the existing configuration, PathGuard and native filesystem
boundary. Its hard prerequisites are completed BL-104, BL-105, BL-106 and
BL-374 and their named-root/configuration foundations. Reuse the immutable
root registry, per-field policy inheritance, shared cross-root effect lock,
file-type checks and selected-configuration identity protection. Retrofit all
eight existing operations, their recursive/compound effects and bootstrap.
There is no second registry, policy engine or generic execution engine.

Only named policies and root tables accept `follow_symbolic_links`, a strict
boolean. Resolve root override, inherited value and default false once at
bootstrap. Validate unused policies. Remove `security.follow_symlinks` without
an alias or automatic migration. A link setting adds no capability or access.
Preserve all independent access, resource, extension, risk and protection
checks. Tool names, arguments, result schemas, VERSION and dependencies stay
unchanged; Go's project minimum becomes 1.27.4.

PathGuard owns link classification, bounded relative-link resolution and
effective-root confinement. Deny absolute targets, Windows junctions and
unknown/unsupported reparse objects. Native execution binds the authorized
root and parent/object identities rather than reopening an unchecked absolute
pathname. Use `os.Root` for the root handle and confined standard operations;
add only operation-specific native no-follow and mount/volume checks where
the standard library cannot establish the required boundary. Linux must not
traverse nested mounts, including same-device bind aliases. Unknown native
enforcement fails closed. Symlink metadata never implies target permission.

Open existing output handles without truncation. Check identity, protection,
both operands and result admission before destructive effects, and recheck
after deterministic test interception. Bind parent effects for create,
mkdir, unlink and rename; preserve the shared effect lock across overlapping
root IDs. Recursive scans do not descend into links and preflight all effects.
Do not claim identity-conditional namespace mutation or absolute race freedom
where the OS cannot prove it. The narrowly accepted independent-OS-process
final-window residual in the BL-374 security contract remains explicit.

Acceptance covers defaults and mixed roots, inheritance and explicit false,
strict schema and retired global fields, relative/absolute links, chains,
cycles, native junction/reparse/mount cases, hardlinks, overlapping IDs,
protected read/copy sources and mutation destinations, deterministic late
link/parent/source/target drift, extension-policy independence, unchanged
siblings, redaction and native/MCP parity. Run the complete applicable Windows
and native Linux testing, race, coverage, conformance, source and budget gates.
Privileged unavailable cases are reported as unexecuted, never PASS.

Future filesystem, search, operations, process, Native Tool and provider
owners consume this existing boundary for every operand and effect and prove
their own routes before activation. They do not reopen BL-107. BL-108/109 and
other independent product tasks remain separate. Documentation, migration,
Unreleased, traceability and reviewed backlog closure belong to this delivery;
release/distribution and taskroot cleanup are outside it. Independent terminal
review and actual integration/main readback govern completion.

## BL-375 per-root file and directory exclusions

BL-375 is release-unassigned. The [backlog](../../BACKLOG.md#named-roots-capabilities-and-profiles-epic)
owns acceptance and scheduling. The [traceability row](architecture-traceability.md#core-policy-context-catalog-and-state-foundation)
records the same dependencies and retrofit.

1. **Target architecture role.** Add a server-enforced restriction to the
   configuration, named-root and native filesystem policy boundary below MCP.
   An immutable bootstrap snapshot binds an effective `excluded_paths` list to each
   named root. A component pattern match on a whole path or ancestor denies
   that path regardless of object type or existence. Apply every applicable
   root's exclusions at the shared resolution and effect boundary.
2. **Authoritative sources.** Follow the [named-root architecture](../architecture.md#profiles-capabilities-and-named-roots),
   [per-root security policy](../security.md#per-root-policies-and-execution-backend),
   [configuration protection](../security.md#configuration-trust-and-protection),
   [typed configuration](../configuration.md#path-exclusions),
   [ADR-005 exclusion decision](../adr/filesystem-abstraction.md#bl-375-path-exclusions),
   [ADR-009](../adr/capability-profiles.md),
   [ADR-010](../adr/operations-and-jobs.md) for retained and deferred work, and
   the [adapter policy](tool-adapters.md#bl-220-adapter-selection) as
   applicable to consumer backends.
3. **Hard prerequisites.** The completed BL-101/102 registry and operands,
   BL-104 named policies and root access, BL-105 resource limits, BL-106 file-type
   policy, BL-107 native link/effect safeguards, BL-108 capability intersection,
   BL-233 typed configuration and BL-374 configuration protection are the
   required foundations. Later search, jobs, context, authorization, Native
   Tools and providers are consumers. Each must prove the effect and result
   boundary for its own routes before activation.
4. **Must reuse.** Extend `internal/config`, `cmd/server` bootstrap,
   `internal/roots`, PathGuard and `internal/fs`. Reuse shared cross-root
   effect coordination, native root/parent/object binding and revalidation,
   recursive effect checks, resource meters and redacted denial handling.
   Preserve the independent protection of the active configuration.
5. **Retrofit targets.** Bind validated exclusion rules at bootstrap and
   enforce them at the shared resolution, traversal, native open/effect and
   result boundaries. Cover list, stat, read, write, mkdir, delete, move and
   copy, including parent listings, recursive scans, implicit and projected
   paths, and source, target and replacement effects. A compound mutation
   that would reach an excluded path must deny before modifying an
   otherwise allowed destination or ancestor. Check original and projected
   paths for directory effects, including descendants of allowed parents.
   Later filesystem and search routes (including BL-068), Operations and
   retained state (BL-084/239),
   context and authorization (BL-236/159), root discovery (BL-352), Native
   Tools (BL-360), providers (BL-181/188) and authorized configuration
   management (BL-373) must demonstrate the boundary for their own effects
   and results when applicable.
6. **Public contract delta.** The
   [server-side `excluded_paths` list](../configuration.md#path-exclusions) applies
   to named policies and root overrides. Omission inherits or defaults to
   empty. An explicit root list replaces the inherited list, including
   `[]`. Only `*` and `?` have wildcard meaning within a component. Existing
   operations gain redacted denials and listing omission. Tool names,
   operands, schemas and transport contracts stay unchanged.
7. **Security and resource invariants.** Exclusions remain authoritative
   with full root read/write rights, profile and capability grants, and with
   permissive file-type or link policy. Apply them after admission by both
   independent BL-108 capability layers. Preserve all existing authorization
   checks and scan, staging and result limits. Apply the same denial below
   every transport to direct, indirect, staged, delegated and job effects,
   including revalidation of deferred work before reuse and publication.
   Hide excluded entries in parent listings and prevent protected metadata,
   names or content from leaking through errors, logs, counts, hashes, search
   snippets, previews, receipts, caches or retained result delivery through
   excluded paths. Apply native path semantics to alternate root IDs,
   overlap and case aliases. Evaluate each hardlink under its own name.
   Allowed aliases can read or write shared file contents. Preserve BL-374's
   object-identity denials through every hardlink to the active configuration.
   Check symlink entries and supported resolved targets through BL-107 and
   deny unsupported links, reparse points, mount paths and unproved bindings.
   Preserve allowed sibling access, native identity and drift checks, and the
   existing parent and ancestor protections. The scope covers FlashGate and
   delegated effects.
8. **Forbidden alternatives.** Reject a second root registry, path
   validator, or adapter-specific policy engine. BL-074 search patterns and
   BL-080 ignore files remain query controls. They cannot supply server-side
   denial. Exclusions introduce no glob support in public tool filters.
   Reject lexical-only checks, post-effect filtering, general glob or regex
   engines, blanket lowercase normalization, global file-identity exclusion
   and weaker backend fallback.
9. **Acceptance and validation.** Prove native Windows and Linux positive
   and negative cases for component patterns, forbidden syntax, omitted
   versus empty and replacement lists, and immutable bootstrap. Cover full
   grants, allowed siblings, listing omission and direct denial, missing
   paths and creation, overlapping roots and IDs, native aliases and case
   modes, rejected symlink targets, allowed ordinary hardlink aliases with
   shared reads and writes, denied BL-374 hardlink aliases, deterministic
   substitution and unsupported bindings. Exercise source, target and
   recursive effects. Prove denial before side effects,
   bounded scans and redacted results through domain and MCP paths. Cover
   staged, deferred and provider paths when present and require each later
   owner to test its own paths before activation. Apply the relevant
   [quality gates](../testing.md#required-quality-checks), native race and
   coverage evidence, and independent terminal review.
10. **Completion state.** Migrate all current filesystem operations to the
    same enforceable exclusion boundary before enabling the setting. Publish
    the resolved configuration, behavior, security limits, compatibility and
    test guidance, and reconcile changelog/version, migration, tests/CI,
    candidate, release/distribution and security dispositions. Require reviewed
    integration and main readback before closing the implementation. Any
    deferred BL-375 deliverable must be accepted by one concrete successor
    and recorded in both backlog items. Completed foundations remain closed.

Prove effect binding or fail closed at each affected native and delegated
boundary. FlashGate checks every applicable path before its own effects and
rejects detectable drift. Independent OS actors continue to operate under
native namespace and handle semantics. BL-107 and BL-374 retain their
existing bindings and residuals. BL-375 adds neither snapshot isolation nor
content-version checks.

## BL-376 explicit cross-root verified file copy

BL-376 is the release-unassigned owner for the directed cross-root policy and
its first consumer, verified single-file copy through `copy_path`. The current
registry rejects distinct root IDs for copy and move. The planned variant
preserves same-root behavior and adds no public tool, second copy engine, or
release prerequisite.

### Prerequisites and retrofit

The hard predecessors are the immutable typed configuration and named-root
operand contracts (BL-233/101/102/104), the root-specific controls
(BL-105/106/107/108/374/375), caller context and central authorization
(BL-236/159), and the shared content fingerprint, staging, precondition, and
conflict contracts (BL-048/052/053/059). Reuse their primitives under the
existing registry, PathGuard, and `internal/fs` native effect coordination.
BL-161 provides integrated policy validation and consumes the active variant
only when it is available.

Retrofit the typed configuration loader and immutable registry snapshot,
the `copy_path` dispatch and result declarations, filesystem copy and native
effect paths, and the corresponding configuration, security, tool, migration,
and test guidance. Define the validated configuration fields and the bounded
success, conflict, failure, and uncertain-outcome contracts before enabling
the variant. Use the existing exact root IDs and relative operands and the
central typed MCP result/error adapter. The filesystem core stays independent
of MCP and the policy supplies no new capability ID or protocol revision.

### Authorization and native effects

- The authoritative server configuration must explicitly allow the operation
  for the exact ordered pair of distinct root IDs. Omission denies. Reject
  invalid rules before publishing the immutable configuration. Granting one
  direction, operation, or pair confers no access to another. Root access,
  tool visibility, and native OS permissions confer no cross-root grant.
- Before any content I/O or staging, authorize the caller, effective profile,
  risk ceiling, effective backend, and every declared functional requirement.
  Require `files.read` under the exact source root and `files.write` under
  the exact target root, each with its own profile and root checks. Permissions
  do not carry across roots, including overlapping or aliased roots. Recheck
  the applicable policy and native bindings before each observable effect.
- Confine each path through the existing lexical and effective PathGuard,
  exact root, parent, and object bindings, shared effect coordination, and
  native alias, reparse, link, and mount rules. Preserve file-type controls,
  BL-374 configuration protection, and all applicable BL-375 exclusions for
  operands, staging, target publication, readback, and cleanup. Reject
  unsupported objects, effective self-copies, known aliases of protected
  objects, unproved bindings, and detectable drift. Separate source and
  target volumes may be supported with confinement within each bound root.
- Stream a single regular file through bounded Go buffers. Preserve source
  bytes and namespace and send no file content over MCP. Account for source
  and target resource limits, including file size, aggregate scanned and
  written bytes, readback, staging space, buffers, handles, and elapsed time.
  Enforce the relevant limits through success, cancellation, and cleanup.
  Copy grants confer no permission to hydrate cloud placeholders, switch to
  a user host, or synchronize with a provider. Each has a separate policy,
  support check, and validation contract.
- Stage within the bound target filesystem, verify the staged bytes, and
  publish with a native no-clobber operation that binds the destination and
  preconditions at the effect. Create-only is the safe default for this
  variant. Overwrite requires a later, separately proved contract. Do not
  fall back to an unconfined path or weaker publication primitive. Cleanup
  may touch only staging objects whose identity and ownership are proved.

### Verification and acceptance

- Compute SHA-256 and count the bytes streamed. Prove source stability
  separately with native source identity and change checks around the stream
  and before publication. Compare the digest and byte count with an independent
  read from the bound published destination and verify its identity. Internal
  verification is confined to the operation's own bytes and grants no general
  target read or equality oracle. An unproved check cannot support a verified
  result. Keep receipts, errors, and audit events bounded and redact host paths
  and native error details.
- Define bounded, distinguishable outcomes for verified publication,
  confirmed nonpublication, known partial completion or failed verification,
  and `UNKNOWN` when actual effect, identity, or cleanup cannot be proved.
  An exhausted verification budget after publication cannot report success.
  Specify cancellation boundaries, conflict and cleanup behavior, residual
  state, and safe reconciliation after a possible effect. No blind retry or
  deletion of an unverified object. Preserve the source in every outcome.
  Verification establishes the observed copy outcome under the supported
  native checks. It supplies no snapshot or crash-durability guarantee.
- On native Windows and Linux, test allowed and denied root pairs and their
  reverse directions, partial operand rights, caller/profile/risk denials,
  alias and protected-configuration cases, exclusions, same-root regressions,
  supported cross-volume copies, unsupported paths, resource limits,
  concurrent source/target changes, verification mismatch, cancellation,
  conflicts, safe publication, and partial or uncertain outcomes. Cover
  the actual filesystem and MCP routes, including failure and cleanup.
- Extend BL-205/214/215 for the changed schema, result variants, negative
  authorization and error fixtures, and response, wire, and catalog budgets
  before enabling the variant. Reuse existing coverage, conformance, source,
  native race, and CI gates. Bind the actual Windows/Linux evidence to the
  candidate and obtain independent terminal review before closure.

BL-058 owns cross-volume move and the separate directed permission and
source deletion for its cross-root variant. BL-060 owns directory traversal
and directory copy/move and reuses the verified copy building blocks for
its cross-root variants. BL-161 owns integrated positive and negative policy
tests. Existing release-bound acceptance stays independent of the optional
cross-root variants. At implementation closure, reconcile documentation,
changelog/version, tests/CI, candidate evidence, release/distribution,
migration, and security. Any deferred delivery needs a two-sided binding to
its concrete successor under the shared [closure contract](#closure).

## BL-220 adapter acceptance binding

Every new or changed consumer inherits the [BL-105 resource contract](#bl-105-resource-limits).
Declare applicable dimensions and units, root and aggregate budgets, the exact
hard enforcement boundary, result serialization and temporary-data lifecycle.
Missing enforceability denies dispatch. Test exhaustion and no-effect denials
on the actual backend before activation; a configured limit is not proof.

For every new tool, platform or Native Tool adapter, execution backend,
process-launch path, host, transport or provider, name the first owning BL
and classify the affected code under the [adapter selection
policy](tool-adapters.md#bl-220-adapter-selection). Bind the applicable
[successor acceptance](tool-adapters.md#bl-220-successor-acceptance) directly
from the canonical backlog row and include the owner in that family's
applicability declaration. Record the selected native path, alternatives
considered, fallback or unsupported result, security and resource bounds,
reuse and retrofit targets, and any required later activation decision in
the existing planning and traceability sources. Public tools also update
the [public inventory](tool-adapters.md#20-public-tool-inventory-by-target)
with the required family for the surface. The doccheck gate compares the
inventory, family applicability and canonical backlog acceptance.

Before activation, exercise authorization before dispatch, backend and
platform parity, the affected negative and unsupported cases, enforcement
strength, cancellation and cleanup, and operation-specific efficiency
budgets. The static source baseline is reusable for unchanged paths. Actual
new call sites, behavior, deployment modes and binaries need owner-specific
runtime evidence. Update the [source gate](../testing.md#native-runtime-source-gate)
with any new shipped entry point, build variant or reviewed centralized
launch site and include bypass fixtures. A separate approved security and
architecture decision remains required for a provider, dependency or runtime
model outside the existing contract.

BL-220 supplies the policy, canonical successor bindings and source gate.
BL-163 owns executable runtime policy. BL-134 owns the platform components.
BL-137/138/144/146/147 own their identity, argument, environment and isolation
contracts. BL-151 owns productive integration and the central launch-site
gate under the [staged activation contract](#managed-process-activation).
BL-152 owns runtime execution negatives. BL-242 owns artifact/mode verification. The
operation owners implement and test their own adapters without reopening BL-220.

### Managed Process activation

The non-launching Managed Process owners deliver the registry, identity, typed interfaces,
bounded output and lifecycle contracts, and reusable CI for the non-launching
paths. BL-129 and the earlier Operations owners retain their contracts and
the evidence they can prove independently of productive children. Use
injected outcomes and safe isolated platform or observation tests. Keep
`start_process` and unsupported managed-child routes out of the effective
catalog. Reject direct calls and leave raw or alternate process-launch
paths blocked. Earlier owner closure requires proof of its revised scope
and the two-sided launch transfer in BACKLOG.md.

Apply BL-163 policy and the applicable typed, identity, root,
environment, limit, redaction and platform predecessors in the
[architecture traceability](architecture-traceability.md#domains-runtime-and-release-validation)
table. BL-151 then integrates the BL-122 request/dispatch foundation, the
BL-134 platform components and the shared registry and lifecycle into one
reviewable native launcher. Build and test the candidate with its public
routes unavailable. Any source-gate exception must bind the exact reviewed
central launch path. All other launch paths remain blocked.

Before activation, BL-151 owns the native Windows/Linux execution and
denial, lifecycle, restart, race, resource and cleanup evidence transferred
by the earlier owners. Reuse the BL-135 tests, BL-252 race commands and
BL-253/254 CI harnesses. Run the real managed-child and Operations scenarios
in them without a separate launcher or duplicate CI harness. BL-152 and
BL-168 retain ownership of security negatives and least-privilege evidence
respectively. They may develop fixtures independently and run native
scenarios against the unadvertised BL-151 candidate. Their passing evidence
is required before productive activation. This evidence gate is separate
from the hard prerequisites for starting BL-151 implementation.

BL-151 enables the reviewed routes only when policy is effective before
every dispatch and native enforcement meets the requested strength. Reuse
the same boundary for BL-143 and applicable Native Tool adapters. The
synchronous wrapper and its result schema are separate from the prerequisites
for managed start. Later discovery and deployment owners expose only verified,
authorized support under their own acceptance.

## BL-204 conformance binding

This section records the BL-204 snapshot and pre-activation acceptance.
The [current protocol matrix](../mcp-protocol-matrix.json) records the later
direct STDIO activation under BL-219.

BL-204 owns test and validation code at the MCP adapter and STDIO boundary.
It reuses completed BL-200/201/202 output schemas, result contracts and explicit
annotations, BL-207/208 revision policy and dispatch, the runtime registry,
native filesystem guards and existing wire harnesses. The current controls in
`cmd/server`, `internal/mcp`, `internal/protocol` and `internal/mcptest` remain
authoritative; this task adds no transport, runtime dependency or product tool.

Acceptance covers native contracts and deterministic complete snapshots for
`2025-11-25` and the test-policy-only `2026-07-28` candidate, each under default
and read-only profiles. Registry, profile, capability and revision inventories
must have explicit executable coverage; mutations must prove drift detection.
The official suite is evaluated at a pinned upstream commit, with scored and
not-scored server scenarios mapped individually and execution limits stated.
The native validation report is reproducible from the focused tests and their
JSON output. Snapshot updates require an explicit test flag and review.

The public protocol matrix remains unchanged. BL-212 retains full JSON Schema
2020-12 validation; BL-219 retains fingerprints/cache implementation; BL-257
retains dedicated CI drift enforcement. BL-369 may consume this task's focused
report later; BL-370 retains HTTP transport. Neither is implemented here.
No release, distribution or migration behavior changes; test-only work leaves
`VERSION` unchanged. Independent terminal technical review remains required.

## BL-212 schema conformance binding

BL-212 extends the MCP adapter's test and validation boundary. It reuses
BL-200/201 schemas and success results, BL-204 registration, revision/profile
coverage, snapshots and report, and BL-289/291 strict arguments and catalog
parity. The BL-262 inventory records the pinned validator and its transitive
module as test dependencies while preserving verification of earlier bundles.

The existing gate compiles registered input and output schemas as Draft
2020-12 with offline reference resolution, validates successful wire instances,
and tests schema, fixture, catalog and snapshot failures. Tool owners supply
functional cases. BL-110 extends the shared matrix when effective profiles are
implemented, and BL-257 owns dedicated CI drift enforcement. This change adds
no wire fields, runtime checks, product dependencies, activation, or migration.
Independent terminal review is required before closure.

<a id="bl-371-mcp-ping-receiver-for-2025-11-25"></a>

## MCP `ping` receiver for `2025-11-25`

Backlog applicability: BL-371.

This section records the BL-371 acceptance at its delivery point. BL-219
subsequently qualified the modern revision for the direct STDIO targets in
the [current protocol matrix](../mcp-protocol-matrix.json). The ping handler
remains scoped to `2025-11-25`.

**Role and authority.** BL-371 is a revision-specific MCP-adapter implementation
owner, separate from the BL-204 conformance/snapshot candidate.
Use the official `2025-11-25` ping utility and request/schema specification,
ADR-013 and the final `2026-07-28` changelog removing `ping`. Completed
BL-207/208 are the hard predecessors; BL-204 gap evidence is coordination,
not an implementation or hard-prerequisite owner. No BL-257 hard edge is added.

**Reuse and retrofit.** Extend the existing Go `internal/mcp/router`,
`internal/mcp/server`, request validation and exact `internal/mcp/revision`
policy. The accepted design registers a dedicated stateless `ping` handler
on the initialization-based `2025-11-25` path and returns JSON-RPC `result: {}`
with the unchanged request ID. The server owns parameter validation, and the
handler has no tool registry or domain dependency.
Leave `2026-07-28` disabled in production and keep valid enabled-revision
`ping` calls rejected as method-not-found (`-32601`). Do not add any
`tools/list` entry, network/ICMP probe, automatic heartbeat, external MCP SDK,
new dependency or protocol matrix entry. Record the receiver under Unreleased
and keep `VERSION` at the current release version. The
[BL-372 binding](#bl-372-release-oriented-product-versioning) governs later
release preparation and verification.

**Safety, tests and closure.** Honor the real revision request-params contract,
including valid optional metadata; reject malformed inputs through the existing
JSON-RPC boundary without leaking internal errors. Preserve the existing
limits, cancellation, notification no-response, diagnostics redaction and
stdout purity. Exercise actual STDIO positive and negative wire cases, IDs,
invalid params, notifications, unknown methods, ordinary post-initialize
behavior and injected `2026-07-28` revision isolation. Complete applicable
Windows/native Linux, CI/coverage, documentation and independent terminal
review gates. Record the support decision and actual result in BL-371; do not
claim full official conformance or change BL-204's already reviewed bytes.

<a id="bl-257-ci-enforcement-binding"></a>

## MCP contract enforcement in CI

Backlog applicability: BL-257.

BL-257 owns the blocking conformance and schema test and release-quality gate. It
consumes the completed BL-204 and BL-212 contracts through the existing
`cmd/mcpcheck` runner, server registry, catalog, and conformance matrix.
Retrofit the Windows and Linux CI test job and its workflow policy tests.
Keep the broad test and coverage jobs in place for their separate guarantees.

Require executed snapshot evidence for every declared revision/profile
combination, complete tool success and denial cases, schema and catalog
parity, and no missing, failed, or skipped required evidence. The feature
owner extends these contracts for future revisions, profiles, capabilities,
tools, and parameters while the CI command stays stable. The gate tests
implemented contracts. Coverage of specification requirements still needs
owner assertions and independent review of intentional contract diffs.

Acceptance requires positive and negative tests, both platform quality
chains, and independent terminal review before Git integration. Snapshot
updates remain explicit. This gate makes no product, activation, version,
migration, or security-policy change and produces only temporary CI evidence.

## BL-213 tool result contract

BL-213 owns the shared tool result contract at the MCP adapter boundary. It
reuses BL-201 result and error envelopes, BL-204 exact-revision wire coverage,
BL-212 schema and catalog parity, and BL-257's existing CI gate. The security
model, [efficiency ADR](../adr/efficiency-contracts.md), and
[protocol guide](../protocol.md#tool-result-classes) govern the public contract.

Each tool declares its result variants and returns typed results to the central
adapter. Payload kind, transfer mode, and result state are independent. Inline
results can combine adapter-derived metadata with ordered payload parts.
Registration rejects missing or unsupported declarations. The adapter accepts
closed object shapes and checks their encoded sizes before serialization.
Payload-bearing results derive their size metadata from the parts. The adapter
rejects malformed UTF-8 text parts before serialization. File text must
round-trip byte for byte. Directory scans count filtered entries toward the
configured entry limit and fail without a partial result. Small metadata can
retain compatibility parity within its budget. File text and directory entries each
have one primary wire location.

Validate all registered variants on the default and read-only paths for each
executable revision. Cover single transmission, malformed contracts, limits,
schema instances, catalog parity, normalized errors, and intentional snapshot
changes through the existing native CI gate. Keep client migration guidance and
Unreleased notes with the wire delta. Require independent review before closure.
The successor owners retain paging, resource delivery, notifications, jobs,
streaming, and efficiency budgets.

## BL-214 wire measurement and coverage

BL-214 is the test and benchmark contract for the MCP adapter and
transport boundary. It builds on BL-189–BL-199 benchmark infrastructure,
BL-213 typed variants and single transmission, and the BL-204/212/257
registry, revision, profile, schema and wire tests. Use the existing server
test harness to capture actual frames and compare their decoded content with
independent fixture data. Measure explicit conversion and serialization sites
through a request-scoped observer used by tests. Production passes no observer.

The ordinary Go suite matches each executable registry variant to a semantic
case and each measured fixture to a hard budget for its actual revision and
profile. The benchmark package measures ordered payload locations and aggregates
the frames of a logical delivery. A producer can add fixture references,
placement and budget bindings without changing the measurement algorithm.
Retain the historical benchmark and allocation contracts. Synthetic cases
exercise future delivery shapes without enabling registration, routes or
capabilities. Preserve schema, redaction, limits, profile enforcement and the
single transmitted representation for heavy payloads.

The [successor matrix](architecture-traceability.md#result-delivery-successors)
binds later producers, profile and catalog owners, transports and CI consumers
to their existing milestones. A non-tool owner must identify its actual route,
prove the negotiated profile/revision/transport and feature availability, and
exercise real output through the common measurement and budget gate. Closure
requires executable coverage mutations, unchanged historical artifact semantics,
applicable native gates and independent review before integration.

## BL-205 response-size regressions

Resource-producing owners reuse [BL-105 limits](#bl-105-resource-limits),
including root success-result bounds and the independently framed global
response bound. Add exact/one-byte-over and escaping cases before activation.

BL-205 extends the existing MCP adapter validation for STDIO under
[ADR-003](../adr/stdio-transport.md), [ADR-012](../adr/efficiency-contracts.md)
and [ADR-013](../adr/mcp-compatibility.md). Reuse the BL-203
[error contract](../tools.md#machine-readable-tool-errors), BL-213 result
variants, BL-214 measurement and budgets, BL-215 catalog budgets and the
BL-204/212/257 conformance and CI inventory. Retrofit the test harness,
semantic fixtures and existing budget bindings. The public tool, protocol,
configuration and runtime contracts stay byte-compatible.

Capture the actual UTF-8 response including its JSON-RPC envelope and
transport framing. Validate frame count and boundaries before decoding.
Compare decoded semantics, payload placement and redaction independently of
exact deterministic size. Document any justified minimal tolerance and keep
the hard wire ceilings and runtime safety limits separate. Reject missing or
stale fixtures and budgets through the shared coverage gate. Preserve
single transmission and explicit authorization checks.

Every owning BL applies the [operation and delivery acceptance gate](tool-adapters.md#22-implementation-and-activation-gate-for-productive-routes)
to its executable revisions, effective profiles, platforms, capabilities and
transports before activation. Bind applicable errors and explicit exclusions
to the actual operation. Unresolved behavior and reserved categories remain
with their implementing owners. Extend the existing registry, conformance
and wire tests and the same budget authority. BL-205 does not add a parallel
inventory, measurement engine or production dispatch path.

Acceptance requires positive, negative and boundary tests and mutations for
framing, bytes, semantics, registration, result variants, applicability and
budget parity, followed by the applicable native quality chain and independent
review. This contract remains in force after BL-205 closes.

## Effective view identity and revision activation

BL-219 and BL-256 reuse the BL-103/110 immutable composition, BL-216
instruction projection, BL-239 scope binding, and BL-204/212 revision
evidence. Retrofit the existing registry, STDIO adapters, profile activation
gate, and wire fixtures in place.

Compute each SHA-256 identity once for a validated projection, using a
versioned serialization of its ordered effective content and exact MCP
revision. Catalog identity includes public definitions and admitted
operation variants. Instruction identity includes the emitted text. Keep
private context and lifecycle bindings in the registry lookup. A request
must acquire its current trusted binding before any view lookup or dispatch.
An immutable route-set identity is its generation. Replace affected route
sets and collections together on effective changes, and reject requests
whose old binding cannot produce an admitted view. Keep the existing finite
composition set and leave unrelated resource, task and result lifetimes
independent. Dynamic consumers own the change source and publication.

Qualification for positive wire caching is specific to the validated
immutable direct STDIO composition. Modern catalog and discover results
offer a private 24-hour freshness hint for qualified views and zero for
other views. Legacy results keep their existing wire schema. Client
freshness, server reuse and revocation are independent. Diagnostics may
format an approved identity as `sha256:` and 64 hexadecimal digits. Current
authorization still governs disclosure and every invocation.

Validate actual complete list and entry projections through the existing
count, catalog fields, decoded instructions and framed byte gates before
publication. Preserve distinct read and write bindings and report exact
revision, platform and transport qualification. Future transports, optional
compositions and provider combinations require their own measured evidence.

## Final Tasks compatibility and bounded execution

BL-209 and BL-211 reuse BL-236 typed declarations and admission, BL-239
principal-bound state, BL-213 bounded results and the exact revision router.
Keep current operations synchronous. The zero-value strategy is
`SYNC_ONLY`. Later qualified operations prefer `ASYNC_OPTIONAL`. They may
return a task only when the final Tasks extension is available on the exact
revision and route and the client advertises it. They may execute
synchronously only when the same authorized operation fits the bounded
synchronous contract. Reserve `ASYNC_REQUIRED` for explicitly qualified
operations whose semantics require a task. Decide capability and safe
execution before effects. Denials, cancellation, timeouts and uncertain
effects never initiate a second execution.

Use the final [MCP Tasks extension](https://modelcontextprotocol.io/seps/2663-tasks-extension)
with `2026-07-28`. Unsupported Tasks methods retain normal method denial
while the extension is inactive. BL-210 owns the first implementation and
interoperability evidence. Require durable creation before the handle is
returned, a complete `tasks/get` polling path with terminal result or
error, cooperative cancellation, expiry, authorization on each action and
bounded release. `tasks/update` is subject to the same route and authority
checks when an operation admits task input. Task retention and polling
intervals are separate from discovery freshness. Task notifications remain
a later decision after the polling contract is operational and measured.

## BL-400 Task Notification Analysis

This release-unassigned owner evaluates incremental notification delivery
after BL-209, BL-211 and BL-210 close and the polling path is independently
operational. Use BL-224 host/transport lifecycle, BL-239 retained state and
the applicable BL-241 integration and qualified transport/client evidence.
An HTTP assessment depends on BL-370 for its real route.

Compare the delivered polling baseline with the optional final extension
subscription for each candidate route. Measure CPU, memory, network,
messages, token estimates and duplicate payloads. Validate disconnect,
reconnect, resubscription, duplicate delivery, cancellation, expiry and
current authorization at delivery. Record affected shared abstractions,
implementation cost, client/transport compatibility and a justified
ADOPT, DEFER or REJECT decision. Any adoption requires a separate approval.

If qualification changes a workflow reference, CI toolchain or job permission,
apply the [workflow dependency policy](../workflow-pinning.md) in that change.

<a id="bl-215-catalog-and-entry-budget-binding"></a>

## Catalog and entry budgets

Backlog applicability: BL-215.

New tools and adapters declare their applicable [resource dimensions](#bl-105-resource-limits)
in the existing contract and prove limits under the same executable revision,
profile and delivery fixtures. BL-105 remains closed when later consumers add
their own operation dimensions or lifecycle integrations.

BL-215 is the MCP adapter and validation contract for bounded effective
catalogs and revision-specific entry. Reuse the BL-189–BL-199 benchmark
references, BL-207/208 exact revisions, BL-204/212/257 registry and schema
conformance, BL-213 result contracts, and the available BL-214 wire harness
and fixtures. BL-215 already uses the available BL-214 measurements. Retrofit the existing wire
gate and [tool planning inventory](tool-adapters.md#20-public-tool-inventory-by-target)
in place. The public runtime contract stays byte-compatible. The budget gate
consumes the server-authorized effective registry and does not confer visibility
or execution rights.

Before advertisement or activation, the responsible owner must:

1. Bind the canonical name, milestone, exposure prerequisites and budget class
   in the [tool and adapter plan](tool-adapters.md) for each affected public
   family. Enumerate supported effective compositions, including platform and
   policy differences that change output.
2. Measure actual catalog and entry responses for every affected executable
   exact revision, effective profile and transport. Extend the existing
   conformance snapshots, schema and registry parity, wire fixture and budget
   bindings. Include entry instructions when that revision supports them. For
   every new tool or result variant, preserve the separate BL-214 call budgets.
3. Apply the [effective limits and composition rules](efficiency.md#tool-catalog-and-initialization-budgets)
   to the full catalog. Record field, schema, instruction, frame, JSON-RPC and
   revision costs. Test missing or stale bindings, oversize output, unsupported
   compositions and capability denials as applicable. Keep planned fixtures
   separate from executable production and candidate-policy paths.
4. Record the measured delta from the prior comparable composition and its
   cause. Show that all activated combinations fit. If they do not, reduce safe
   representational overhead or narrow the authorized composition under the
   owning contract. A change to an accepted ceiling requires an explicit
   decision backed by measurements and compatibility evidence.

New functions consume the accepted BL-215 contract and extend their fixtures,
budgets and tests under their own backlog owner. This does not reopen BL-215.
Authorized feature growth within its existing hard class updates exact
regression evidence under the feature owner. Reject unknown compositions and
class substitutions before activation.
BL-103/110 own effective composition, BL-216 owns instructions, BL-219 owns
fingerprints and cache behavior, and BL-256 owns comprehensive CI and runtime
enforcement. These are successor consumers, not prerequisites for the current
executable budget gate.

## BL-352 named-root discovery

The transport-neutral application reads validated root snapshots through the
central execution binding. A qualifying declaration binds its exact supported
operation, complete functional and risk requirements, operand roles and
resource relationship, and the fields that operation makes relevant. Tool
admission requires at least one independently eligible operation. Root
disclosure requires that operation's complete resource admission. Discovery
routes do not qualify themselves, and client metadata supplies no rights.
Every active rooted operation declares a qualifying rooted relationship or
an explicit exclusion. The effective catalog must include every eligible
qualifying operation used by discovery, and each active qualifying route
must be bound to the discovery source set. Activation rejects omissions in
either direction. Qualification is independent of file read and write
availability. Those flags require the corresponding admitted root rights.

The existing named root registry, dispatch and catalog composition, audit
correlation, result envelopes, and closed schemas remain the retrofit targets.
The [public field groups](tool-adapters.md#51-named-root-discovery) use effective
settings. Root IDs and available fields are caller-bound. Authorized write
operations can qualify without a separate read operation.
The list result retains the strictest limit among its actual page members
through the full MCP success result. Apply existing request and transport
limits as well.

Each later owner that introduces or changes rooted operations, rights,
effective policies, limits, support, or protected metadata records an
individual BL-352 disposition. Any public delta requires field-specific
authorization, support and bounds, negative disclosure tests, and executable
catalog and wire evidence. Affected activation bindings reject missing or
inconsistent evidence, and later owners maintain their own changes.

## BL-372 release-oriented product versioning

BL-372 owns release governance and test controls. It reuses the
BL-245 VERSION, changelog and tag contract, BL-248 artifact verification,
BL-255 candidate and promotion identity, BL-262 supply-chain evidence, and
BL-363/364 publication and distribution controls.

Retrofit both build scripts, the candidate and tagged build workflows and
their releaseaudit gates. Ordinary development builds use `0.0.0-dev` with
existing provenance. Notable changes accumulate in Unreleased. A separately
authorized freeze changes VERSION and adds dated, nonempty notes on the
exact candidate commit. A PATCH from an older release uses an isolated
maintenance line when main contains new public features.

Acceptance covers consecutive development changes, MINOR and PATCH freezes,
malformed notes, development artifact rejection, and published identity
reuse, with Windows and native Linux validation and independent review.
VERSION remains 0.3.0. Publication, tag creation and provider writes require
separate authorization. The published v0.3.0 identity is retained.

## BL-332 portable native leak validation

BL-332 owns the local release-validation retrofit. Reuse BL-248's
`releaseaudit scan-file` and `scan` commands and the controlled Windows-to-WSL
metadata runner. Derive platform identities and paths from each actual host,
pass the bounded Windows context through private task scratch, and validate
the exact standalone binaries, release archives, members and checksum files
with the shared scanner. Reject missing or invalid context and unscannable
inputs. Preserve the existing report schema, hosted callers, generic leak
rules, and metadata, reproducibility and supply-chain checks.

Accept the retrofit after deterministic fixture scans and real Windows-to-WSL
validation, including redacted failures and the unchanged Windows and native
Linux project gates. There is no runtime activation, catalog or dispatch
change (BL-110), or new runtime audit operation (BL-166).

BL-179, BL-230, BL-231, BL-232, BL-242, BL-263, BL-367 and BL-369 own
the bindings in their backlog entries. When a later owner adds or materially
changes a relevant build, validation, evidence or distribution path, that
owner records its concrete coverage obligation and supplies the integration,
tests and documentation. The BL-332 foundation stays closed. The binding
creates no universal tool requirement or new hard prerequisites.

## Inherited contract families

| Family and BL binding | Required reuse, target boundary, and retrofit |
|---|---|
| MCP, protocol, and results — BL-090, BL-201, BL-204, BL-207–BL-219, BL-257–BL-258, BL-371 | Keep domain results protocol-neutral. BL-090 owns one bounded result lifecycle; BL-218 adapts it to negotiated MCP resource handoff. Preserve exact revision negotiation and conformance, JSON Schema 2020-12, fingerprint/cache isolation, and payload single-transmission rules. Retrofit existing `read_file` and other heavy responses; do not advertise a revision before its gates pass. |
| Policy, execution context, named roots, configuration, and audit — BL-101–BL-111, BL-159–BL-166, BL-233, BL-236, BL-239, BL-352, BL-373 | Build one immutable request/execution context, one server-side authorization decision before dispatch, one configuration model, and one correlation lifecycle. Reuse named roots, effective profiles and current path controls in the typed TOML model. Migrate direct MCP-to-filesystem dispatch. BL-101–BL-110 and future domains extend and consume the central model for their own fields and acceptance. Bind handles, cursors, caches, and resources to the effective context. Enforce authorization at dispatch. |
| Capability and authorization verification — BL-100, BL-171 | Use the [BL-100 functional model](#bl-100-functional-capability-model) for explicit functional requirements. Apply the [BL-171 successor contract](#bl-171-annotation-independent-authorization) to each changed or newly activated route. |
| Filesystem — BL-036–BL-067, BL-346 | Extend `internal/fs` and the existing `internal/security` path guard. Use named root IDs and relative paths, bounded reads/writes/trees, existing hash and tree primitives, and the shared result lifecycle. Migrate the current eight-tool contracts where their owners require it. |
| Search — BL-068–BL-082 | Extend the accepted `search_paths` and `search_text` public families over confined roots, bounded scanning, pages, and context-bound cursors. Pure Go is the portable baseline. Do not add a public tool per backlog row. |
| Operations and jobs — BL-084–BL-099, BL-164 | Own one generic bounded lifecycle, quotas, cancellation, TTL, cleanup, and fair scheduling. Consume policy and execution context before creating state. Keep domain meaning in domains; reuse BL-090 storage. |
| Process — BL-113–BL-135, BL-162, BL-165, BL-252–BL-254 | Reuse execution context and Operations for owned handles, bounded output, cancellation, and cleanup. External PID control requires its own separate acceptance. Do not use a PID alone as authority. |
| Typed execution and Native Tool adapters — BL-136–BL-152, BL-167–BL-170, BL-220, BL-353 | Resolve server-approved command IDs to executables and typed argv, with limits, redaction, and OS isolation. Native Tool adapters are optional, policy-constrained accelerators, never public aliases or interpreter/raw-shell passthrough. |
| System information — BL-062, BL-153–BL-158 | Expose only scoped, explicitly released facts through domain and OS adapters; filter environment and identity data, bound results, and keep separate network and administrative decisions with their respective owners. |
| Runtime and service modes — BL-221–BL-232, BL-234–BL-238, BL-240–BL-244, BL-341, BL-370 | Keep one core behind direct STDIO and local proxy/service transports. Consume BL-233's validated configuration per runtime role. BL-236 owns backend-neutral dispatch. Variant A service account is the Version 1.0 backend; unsupported user-worker selection fails closed. Preserve host ownership and stdout purity. |
| Release, artifacts, and validation — BL-203–BL-204, BL-215–BL-216, BL-241–BL-263, BL-305–BL-315, BL-363, BL-364, BL-366, BL-367, BL-369 | Reuse root `VERSION`, BL-245 changelog/tag semantics, BL-248 verification and current CI gates. BL-255 builds/verifies candidates, then promotes the exact bytes locally with immutable identity and no additional remote publication. BL-262 supplies evidence/rollback controls. BL-363 consumes verified candidates and evidence for explicit persistent public pre-1.0 GitHub prereleases with `prerelease=true`, exact version/source/artifact identity, no publication-time rebuild or silent asset replacement, minimal separate release-write permissions, and remote readback. Finalize release-relevant source and dated changelog notes before public candidate freeze. BL-263 separately requires stable Version 1.0 traceability/gate closure and reuses the publication foundation; prerelease success never passes that gate. Retrofit the tag-gated build/validation path, transient Actions-artifact handoff and public download guidance. BL-364 owns the accepted five-asset distribution target for all releases including v0.3.0: four original archives and shared SHA256SUMS, preserving complete verification and required temporary evidence within regular Actions retention. Release-unassigned BL-366 owns SBOM security management; release-unassigned BL-367 owns GitHub-native signed attestations. Neither blocks a release or is implicitly implemented here; see the task bindings below. |
| Response and benchmark quality — BL-172–BL-173, BL-177–BL-179, BL-205, BL-317–BL-323, BL-325–BL-329 | Reuse current benchmark schemas, deterministic workflow/corpus controls, host/platform evidence, and documentation gates. Strengthen checks at their existing owners without weakening result, supply-chain, platform, or public documentation truth; no benchmark result itself authorizes product behavior. |
| Platform claims and native release validation — BL-331, BL-384 | BL-331 applies the existing metadata, verification and test authorities to distinguish current ARM64 cross-build evidence from planned native evidence. BL-384 retrofits the existing CI and release paths and supplies evidence for the same contracts. See the [BL-384 binding](#bl-384-native-arm64-ci-and-release-validation). |
| Accepted future capabilities — release-unassigned workstreams in BACKLOG.md | Inherit the same context, root, authorization, domain, state, result, adapter, and validation contracts. Apply the same gates whenever the capability is scheduled. Detailed names and adapter boundaries live in [tool adapters](tool-adapters.md). |
| Documentation navigation tooling — BL-368 | Independent release-unassigned development tooling, outside the product runtime and release-security owners. Reuse completed documentation validation and extend its local/read-only CI consumers under the [BL-368 binding](#bl-368-documentation-navigation); no hard dependency on BL-365 or release obligation. |

<a id="bl-100-functional-capability-model"></a>

## BL-110 effective tool catalog

**Role and prerequisites.** Apply ADR-009 at the MCP composition boundary.
Reuse the BL-100 capability catalog, BL-103 immutable effective profile,
BL-108 ordered resource requirements, BL-236 trusted request and backend
binding, and BL-159 validated operation declarations. Reuse the current
configuration, native guards, result contracts, and BL-205/212/214/215/220
activation evidence under their existing owners.

**Retrofit.** Bind all eight filesystem tools and all twelve execution
variants in the server bootstrap. `internal/fsapp` supplies references to the
same validated declarations that `internal/execution` enforces. The MCP
registry owns the immutable public definitions and their trusted handlers.
Bootstrap/profile admission, discovery and direct calls consume effective
views of that catalog. Typed domain dispatchers may share the same validated
declaration set while retaining their own command and result types. Domain
and execution packages remain transport-neutral.

**Effective view.** The trusted ingress assigns the authenticated principal
to an immutable effective policy for its runtime. One composition can bind
several typed domain dispatchers with that policy. Each route retains its
resource resolver, selected backend and confirmed operation support. The
tool invocation carries the exact route and admitted operations to dispatch.
For each declared variant, apply the complete functional
requirement and derived risk before support. Validate the exact composition,
including its platform and protocol representation, against activation
evidence. Derive each request's view from its assigned composition, including
for a principal authenticated after activation. A tool can expose its
authorized and supported variants under the bound representation. BL-159,
native policy and confinement, configuration protection, pre-effect result
admission and bound release govern concrete operands. Invalid and stale
bindings fail closed. Direct calls need no prior discovery.

**Public contracts.** Preserve current tool names, order, schemas, results,
generic unresolved-tool errors and the exact production revision. Preserve
the independently measured read and write views. BL-352 adds its two
derived discovery tools to those same profiles and proves their delta.
Deduplicate references to the same canonical registration and reject distinct
definitions sharing a public name. Catalog readers cannot alter definitions
or replace handlers. No root-grant aggregation, global profile switch, second
authorization table, dynamic loader, cache activation or new protocol grant.

**Validation and closure.** Prove the actual bootstrap, discovery, direct
invocation and dispatcher paths on Windows and native Linux. Bind each
exposed operation key and observed result variant to its executable fixture,
revision-specific schema and exact budget. Cover stale or misassigned policy,
partial grants, missing support, a late principal, independent native
denials, conflicting definitions, concurrency and isolated synthetic future
extensions. Complete the existing
candidate, coverage, wire, security and independent review gates. Record
documentation, version, migration, security, CI, release and candidate
dispositions in the BL-110 closure. Confirm completed status on `main`.

**Consumer acceptance.** Every new or materially changed technical owner
states its own BL-110 disposition in the backlog. For applicable work, name
the concrete declaration, exposure, activation, invocation or evidence it
adds. Explain non-applicability for independent work. BL-111 owns the wider
negative catalog matrix, BL-216 uses the effective view for instructions,
BL-219 owns fingerprints and caching, BL-239 owns retained state, and BL-256
owns the expanded CI policy. New tool and adapter families extend the common
contract without reopening the foundation.

## Functional capability model

Backlog applicability: BL-100.

The transport-neutral policy foundation implements the
[ADR-009 functional capability contract](../adr/capability-profiles.md#functional-capability-contract)
in `internal/capability`. BL-233 is the completed configuration baseline.
Capability definitions are reviewed data. A catalog snapshot validates
definitions, grants and requirements before use. The evaluator checks all
explicitly required IDs in that snapshot and takes no transport, backend,
profile, principal or resource inputs.

Use the common catalog and evaluator for future functional rights. The
implementing owner declares each new operation or variant and any necessary
new definitions, exercises granted and denied calls including partial grants
for composed operations, and binds executable coverage to the existing
authorization, catalog and CI gates. Backend selection and provider trust
remain independent. See [backlog ownership](../../BACKLOG.md) for the concrete
requirements of each successor and the
[traceability matrix](architecture-traceability.md#core-policy-context-catalog-and-state-foundation)
for integration boundaries.

BL-100 originally preserved the `files.read_only` setting and server
bootstrap. BL-103 replaces that setting and binds the current registry to
explicit grants. BL-108 applies the same capability catalog to per-root
access, BL-110 owns effective
registration, and BL-159 owns functional enforcement alongside all other
checks before dispatch. BL-236 carries the inputs across execution backends,
and BL-239 applies the effective context to state and handles. BL-100 adds
the internal model and focused fixtures. The current configuration, registry,
tool contracts, protocol, dependencies, version and distribution stay as
implemented.

Validate construction failures, deterministic set operations, all-rights
matching, concurrent read-only use, declarative extension and backend parity
with synthetic inputs. Run the existing Windows and native Linux product
coverage, STDIO, source and documentation gates. BL-111, BL-160 and BL-161
own runtime visibility, direct-call and root negatives. BL-256 owns
effective-composition CI. Independent terminal review is required before
closing BL-100.

<a id="bl-103-capability-profiles-and-risk-policy"></a>

## Capability profiles and risk policy

Backlog applicability: BL-103.

**Role and prerequisites.** Apply [ADR-009](../adr/capability-profiles.md)
using the BL-100 catalog and all-rights evaluator, BL-101/102 root binding
and operands, BL-233 typed TOML, BL-374 configuration protection, and the
BL-205/214/215 executable wire and catalog gates.

**Retrofit.** Replace `files.read_only` and the boolean tool selection in
`internal/config` and `cmd/server`. Use one immutable policy snapshot for the
existing STDIO registry and dispatch. Replace the retired capability IDs at
all active consumers. Preserve tool names, schemas, root and protection
checks, generic unavailable-tool errors, and protocol revision eligibility.

**Acceptance.** Validate all definitions and the explicit composition before
startup. Require both the operation's complete grants and a risk class within
the ceiling. Resolve an explicit high-risk ceiling in the generic model. Admit
only measured effective combinations for the current runtime and require all
separate operation security controls. Exercise real catalog and direct-call
parity, missing bindings, protected resources and ordinary siblings on Windows
and Linux. Later owners
declare their own operation variants, risk floors, context and negative
fallback tests, and extend the executable fixtures and budgets before
activation. BL-110/159/236/239 own the later catalog, authorization, context,
and state boundaries respectively.

## BL-101 named-root registry

**Role and prerequisites.** BL-101 owns root configuration and the bootstrap
registry. Reuse the BL-233 typed TOML model, BL-374 configuration protection,
BL-100 capability boundary and the [filesystem abstraction ADR](../adr/filesystem-abstraction.md).

**Retrofit.** Replace the previous TOML filesystem table in `internal/config`.
Build the immutable `internal/roots` registry through `cmd/server` bootstrap.
Construct each root through the current PathGuard and local filesystem
adapter. Bind the same loaded config identity, selected name and original
ancestors to every root, with per-root identity and native alias checks.
Serialize ordinary filesystem effects across the instance.

**Contract.** Require a configured default ID and up to 256 roots within the
existing 64 KiB document limit. IDs match `^[a-z][a-z0-9_]{0,63}$`, each path is
an existing absolute directory, and every root must pass validation before the
registry can be used. Reject the former table and development CWD setting.
Keep global limits and read-only exposure. Registry access grants no
functional rights. The original BL-101 tools targeted the default root.
[BL-102](#bl-102-filesystem-resource-contract) owns explicit addressing.
BL-103 owns profiles, BL-104–BL-109 per-root policy,
BL-159 authorization, BL-236 execution context, and BL-352 discovery.

**Acceptance and closure.** Exercise strict TOML decoding, isolated snapshots,
concurrent lookup, default MCP parity, native startup and overlapping-root
protection for loaded and replacement objects, aliases and ancestors. Preserve
allowed sibling and metadata access, redaction and the BL-374 external
final-window boundary. Run Windows and native Linux gates and review the full
candidate independently. Update public setup, migration and Unreleased notes
with `VERSION` unchanged. Release candidates and publication use their
existing separate owners.

## BL-223 native CLI and lifecycle contracts

**Role and reuse.** Bind the host entry to the
[native CLI and exit decisions](../adr/runtime-modes.md#native-cli-contract)
and [host lifecycle](../adr/host-lifecycle.md). Reuse the native binary and
information switches from BL-007, trusted configuration from BL-233/374,
BL-236 caller and backend binding, BL-380 diagnostic selection, and BL-166
protected correlation. Respect BL-220's native adapter boundary. The CLI
dispatcher runs once per invocation and adds no layer to shared MCP dispatch.

**Retrofit and public delta.** Converge normal startup, help, information and
`check` in `cmd/server` on one typed invocation, validation, and dispatch
path. Deliver explicit `--mode stdio` with no-argument parity. Apply the
accepted exit categories across the CLI, diagnostic, startup, native smoke,
CI and documentation consumers. Preserve structured diagnostic outcomes and
STDIO purity. Own the common grammar, argument rules and observable semantics
for service installation, removal, start, stop and status. BL-230/231
activate and map those operations to the native managers. Leave setup with
BL-395 and administration with BL-373. BL-224 owns the coordinator,
BL-341 the cross-mode implementation, and BL-094/129 their domain cleanup.
The planned BL-399 duration migration is independent.

**Shipped skill retrofit.** The current CLI dispatches `skill` through
`cmd/server/skill_cli.go`. Retrofit its status, install, update, uninstall,
export and help paths together with `cmd/server/cli.go`. Retain the five
documented `--client` values and `--project` selection of one existing
absolute project directory or, when omitted, the executing account's user
scope. Preserve the existing management JSON, binary-safe export stream and
scoped help. Exercise malformed invocation, protected or foreign target,
verified pre-effect drift, temporary admission failure, and incomplete or
unverified effects through the common exit projection. Preserve receipt and
manifest verification, native ownership, bounded recovery and explicit
effects. Accepted or denied skill management cannot start an MCP host.
Retrofit the native CLI and candidate tests, doccheck acceptance, client
setup guidance and bundled platform and storage references when BL-223
delivers the new projection. The completed BL-350 delivery remains historical.

**Acceptance.** Exercise actual native startup and retained information and
check workflows on Windows and Linux. Assert scoped help, exact argument
meanings, early denial with zero effects, no fallthrough, fail-closed
configuration, known-disabled versus invalid modes, and role, caller,
backend and generation isolation. Verify exit outcomes against native
process results and keep service state and status interrogation distinct.
Test projection from independently observed cleanup and forced/unknown
outcomes at the applicable integration seams. Exercise the full ADR-014
process exit table and its precedence. Distinguish invalid configuration or
profile from CLI syntax errors, a fatal failure with fully completed cleanup
from normal success, and a verified pre-effect conflict from an attempted
operation with an unconfirmed outcome. Prove a deadline observation retains
the initial reason and changes the host result without authorizing another
cleanup or fallback. Validate the common service-management semantics with
positive and refused fixtures, including an independently stopped service
queried successfully. Inventory every old numeric assumption and change it
with the producer. Inspect dispatch parity and measure startup without
additional dispatch cost per MCP request.

Affected consumer families apply these contracts at their own route. Job,
Managed Process and command owners retain their domain outcomes and owned
effects. Native host and transport owners observe real mode, supervision,
peer and generation bindings. Diagnostics and administration keep typed
outcomes, admitted callers and deliberate effects separate. Validation and
release owners exercise the actual executable and applicable launch and
shutdown projections. See each canonical backlog row for its exact retrofit
or acceptance.

## BL-399 unified duration input

**Role and reuse.** Own the transport-neutral input and typed validation for
configurable durations. Extend `internal/resource.ParseDuration` and integrate
the shared type through the BL-233 configuration model and BL-166 audit input
boundary. Apply BL-387 name, reserved-key and exact schema rules. Use the
existing standard library and dependencies.

**Input contract.** Public duration parameters use semantic names without an
embedded unit such as `_ms`. A positive integer denotes milliseconds. A
string uses a positive integer magnitude and an explicit `ms`, `s`,
`min`, `h`, or `d` unit with or without a space between the magnitude and
unit. The forms `2000`, `"2 s"`, and `"2s"` produce the same exact value.
Days remain fixed 24-hour intervals. Check conversion for overflow before
arithmetic and reject malformed values, unsupported units, negative values,
and zero or null unless the field contract explicitly permits it. Preserve
absence/default behavior, field ranges, and effective defaults unless separately
decided. Transport framing and configuration decoding preserve the input type
before dispatch to the shared validator. They do not reinterpret units.

**Retrofit and placement decision.** Inventory the complete duration input
surface. Existing configuration targets include `connect_timeout_ms`,
`request_timeout_ms`, and `shutdown_timeout_ms`, and audit `retention`,
`flush_interval`, `flush_timeout`, and `required_intent_timeout`.
BL-399 decides exact timeout placement and migration with each affected
consumer. Keep transport timeouts, the absolute host-shutdown budget, and
domain time limits distinct. Apply each bound once in its true scope. Carry
the cutover through consumers, the current template, schema, documentation,
migration and version-matched fixtures. Reject ambiguous coexistence of old
and new keys. Timestamps, output units and benchmark metric formats retain
their separate contracts. This item is release-unassigned.

**Security and acceptance.** Parse before affected runtime configuration or
authorized effects can activate. Verify native Windows and Linux parity with
positive integer and unit-string equivalence, all supported unit scales,
boundary and overflow cases, absent/default/zero/null handling, denied
configuration, and redacted errors. Cover parser, schema, TOML, audit policy
and consumer regression paths. Verify comparable limits for identical sources,
bounded parsing per configured field, no work or budget extension on denial,
unchanged audit fail behavior, and equivalent migration results from existing
valid settings. Use existing authorization, protocol, catalog, and efficiency
regressions on each actually affected route before activation.

<a id="bl-233-central-runtime-configuration"></a>

## Typed runtime configuration

Backlog applicability: BL-233.

**Role and prerequisites.** Bootstrap and core configuration owner.
Implement the [ADR-014 configuration contract](../adr/runtime-modes.md#configuration-contract).
The traceability row has no hard BL predecessor. Selecting and adopting a
reviewed TOML library requires a separate dependency decision. BL-223 and the
runtime, policy, and domain owners consume the model.

**Reuse and retrofit.** Reuse existing configuration and startup code where
it fits. BL-233 may reorganize the internals when the implementation shows
a simpler design, better maintainability, and lower resource use. Preserve
PathGuard, root confinement, existing limits and read-only controls,
fail-closed startup, safe startup errors, and protocol and compatibility
guarantees. Migrate the current `MCP_*` runtime inputs, including path policy,
payload limits, and diagnostics. BL-101/103 retain their named-root and profile
semantics. BL-166 consumes the logging path and owns the audit lifecycle.
The delivered baseline checks separation after PathGuard resolves the data
root. BL-374 owns the planned replacement. Keep the historical BL-233
acceptance and the current protection until that replacement is proven.

**Public delta and invariants.** The future startup configuration contract
changes from environment inputs to one trusted TOML file per instance.
Publish the actual compatibility, conversion, and rollback behavior in
[migration](../migration.md#root-configuration) and the affected client
guidance. Keep STDIO invocation and protocol output compatible under the
new configuration contract. Apply the same source trust, immutable effective
state, rejection, redaction, and no-startup-write rules for every role.
BL-233 owns a complete, valid, documented TOML template for supported
settings. BL-395 owns explicit first-run provisioning using that template,
schema and validator. BL-223 retains CLI mode, dispatch and lifecycle.
BL-380 uses the same validator for the local `check` command, including an
explicit trusted configuration override. BL-373 owns later authorized CLI and
MCP management. This
binding defines no new MCP schema or tool and assigns no product version or
release.

**Acceptance.** Test role and identity selection, secure default and absolute
override, absent, invalid, redirected and untrusted inputs, invalid security
fields, current-policy migration, validation before initialization, immutable
consumer state, log limits/redaction, stdout purity, and absence of startup
writes on native Windows and Linux. Prove that configuration denial cannot
trigger endpoint or weaker-source fallback. Verify that the documented TOML
template covers the supported settings and passes the shared validator.
BL-241/242 validate the enabled managed-mode integrations, and BL-243
documents the delivered paths.

## BL-395 safe first-run provisioning and configuration

**Role and prerequisites.** Own the native explicit setup entry, provisioning
core and archive delivery for portable STDIO. Build on BL-007 dispatch,
BL-101/103/108 root and profile policy, BL-233/374 trusted configuration,
BL-220 native adapter policy and BL-380 diagnostics. Reuse BL-159/161,
BL-166/236 and BL-378 for authorization, correlation, native identity and
effect outcomes. Reuse the packaging and integrity contracts of BL-248/255,
BL-262 and BL-364. Full BL-223, managed hosts, transports, BL-373 and client
registration are independent.

**Retrofit and public delta.** Extend the explicit local CLI path in
`cmd/server` and the existing typed model, validator, PathGuard and
protected-source rules. Provide one provisioning core for this entry and
future packaging adapters. Derive the archive template and setup inputs from
the same versioned configuration authority. Ship the version-matched template
in each of the four existing native archives and verify it through the
existing packaging and artifact checks. Do not duplicate defaults or add a
download asset. Decide between `init` and `config init` during BL-395 design
with the BL-373 command family in view. Optional `--root` defaults to
`work`, optional `--path` to the verified temporary child described below,
and optional `--config` to the role-specific default configuration path.
An explicit `--path` selects an absolute data directory. Preserve existing
valid configurations and data. A conflicting target fails
without implicit replacement or setup during runtime startup.

**Security and lifecycle.** Use the actual executing user's runtime context
and verified effective temporary directory. On Windows use the dedicated
FlashGate child, for example `%TEMP%\FlashGate`, conditioned on actual
identity and containment. On Linux use an equivalently isolated user-specific
temporary child with verified ownership, access and parent identity, including
under shared temporary infrastructure. Never authorize the entire temp
directory. Verify ancestry, ownership, permissions, native type and backing
storage. Refuse foreign, aliased, substituted, redirected or otherwise
unproved paths and refuse same-name adoption without identity and ownership
evidence. Offer explicit selection of another valid directory under the same
root policy. Avoid automatic persistent work directories and exclude the
program, protected configuration and audit store from the initial data root.

Write an explicitly selected `write` profile, risk ceiling `mutation` and
default root `work` with `files.read` and `files.write`. Further roots
default to `files.read` only. Explicit authorized policy changes are
required for additional write rights. Default-root selection changes no
rights. Preserve the manual omission fallback to `read` and the independence
of profile, root, risk, actual authorization and technical support. Preserve
hidden file, UNC, link, reparse, mount, file-type, resource-limit and protected
content controls. Setup validates the complete snapshot before publication.
Stage safely, refuse concurrent creation or target drift, verify the durable
poststate, and clean up only provably owned setup artifacts where safe. Report
partial or unknown state; never overwrite existing configuration, silently
fall back or widen rights. Repeat with no writes for a verified valid setup.
Updates preserve existing configuration. A missing temp root yields a safe
startup failure and documented recovery under explicit operator control.
Reuse checked provisioning identity for any later BL-393 repair; never
recover old contents or create directories at ordinary startup.

**Acceptance.** Install from each actual native Windows/Linux x64/ARM64
release archive under a clean user identity. Verify template/version/integrity
parity, valid usable snapshot, exact grants, bounded root, real initialize
and effective catalog and representative native allowed and denied calls.
Exercise explicit roots, additional read-only roots, switching defaults,
existing/manual/upgrade cases, lost temp roots, parent or child substitution,
ownership/permissions/alias denials, interrupted/concurrent setup and
no startup writes. Verify protected bytes and existing user data are
preserved. Reuse BL-380 for bounded verification and the applicable
BL-317/323, BL-377 and native policy/artifact gates. Document data lifetime,
restart/recovery, safe update and the shipped native setup route with BL-243.

## BL-397 opt-in MCP client registration

**Role and prerequisites.** Own native local client integration, layered on
the existing executable, trusted configuration, STDIO and protocol contracts
(BL-007/207/208/220/233/374). Reuse BL-021/236 for disclosure and native
identity. A valid installation and config are runtime inputs. Pre-existing
valid configurations allow adapter development and acceptance independently
of BL-395. BL-395 is the setup integration for a clean install. BL-373 does
not own client settings.

**Retrofit and public delta.** Extend the explicit native CLI and
version-matched client setup guidance. Qualify documented native mechanisms
for Codex, Claude Desktop and VS Code/GitHub Copilot per actual supported
client version, OS, profile and install scope. Detect supported instances
only, require an explicit target and preview, and preserve the executable,
structured arguments and protected config binding. Use shipped native
functionality without a mandatory scripting runtime or an existing MCP
connection. Keep opt-in registration separate from runtime configuration,
and from BL-350 agent skill management. Future MCP administration of
registrations needs a distinct authorization and activation decision.

**Security and acceptance.** Bind the executing user, target client/profile,
configuration location, exact preimage and effect scope. Prefer a documented
client mechanism if its effects and recovery can be bounded. Preserve foreign
MCP servers and settings. Reject ambiguous selection, cross-profile writes,
untrusted config/path aliases, foreign entry conflicts and concurrent changes.
Use safe staging, readback and repeatable no-op semantics. Roll back only
the owned exact postimage under a fresh conflict check and report unknown
or partial results honestly. Bound discovery and result sizes. Keep unrelated
content and secrets out of previews, logs and receipts. Verify native
supported client connection, real initialize, effective catalog and an
allowed workflow, plus denied access under the actual config. Cover
multiple profiles, arguments with spaces and Unicode, foreign settings,
repetition, drift, interrupted write/readback and unsupported clients.
Prove no change on launch, preview or denial. Publish support only after
the native compatibility matrix qualifies it. MCPB adapters may reuse
BL-395 provisioning under BL-383's separate evaluation.

### First-run delivery coordination

| Work | Can start with | Verify together before delivery |
|---|---|---|
| BL-395 provisioning | Completed native CLI, configuration, policy, diagnostics and archive foundations | Clean install, template byte identity, and real STDIO workflow on all four native archives. BL-243 validates the corresponding operator instructions. |
| BL-396 reporting | Completed BL-380 composition and BL-382 restrictions | Qualify native text and JSON together. Share policy fixtures with BL-373. BL-388 can prepare its adapter in parallel and qualifies the integrated projection, actual caller scopes and wire evidence before exposing detail. |
| BL-373 administration | Completed typed policy, protection, identity, authorization and audit foundations | Share configuration, denied-effect and generation fixtures across CLI and MCP. BL-223 coordinates common command and lifecycle conventions without gating portable provisioning. |
| BL-397 registration | Valid binary, protected config and qualified native client test inputs | Verify against an existing config first. Rerun the supported client matrix with BL-395 for a supported clean setup route. Keep client settings fixtures scoped to the adapter. |
| BL-383 bundle evaluation | Verified distribution and metadata foundations | Evaluate formats and client support in parallel. Bind integrated setup to BL-395 and any selected registration adapter. Bundle and publication decisions remain separate. |
| BL-393 temp-root repair and BL-263 stable acceptance | Existing repair and release foundations for their respective harnesses | Require the delivered BL-395 binding for that repair. BL-263 requires all BL-395 acceptance and exact stable clean-install evidence. Reuse integrated archive evidence only when the release candidate, entry point and native scope match. |

Prefer provisioning as the first portable delivery. Each owner can
develop in its own worktree with shared contract fixtures and a separately
reviewable effect boundary. Consolidate the native archive, client and
operator workflow run where the tested build and support claims match.
Keep each owner's negative security and platform evidence. Technical coordination
preserves each owner's separate implementation authorization.

<a id="bl-374-configuration-trust-and-protection"></a>

## Configuration trust and protection

Backlog applicability: BL-374.

**Role and prerequisites.** Bootstrap and filesystem retrofit. The
completed BL-233 typed model, ADR-014 role selection, PathGuard and the
existing Go filesystem are prerequisites. BL-374 can run on today's direct
STDIO path before later authorization or service integration. The
[ADR-014 amendment](../adr/runtime-modes.md#configuration-trust-and-protection-amendment)
and [security contract](../security.md#configuration-trust-and-protection)
are the authorities for the change.

**Reuse and retrofit.** Replace administrative trust checks in
`internal/config` on Windows and Linux while preserving role-bound selection
and stable, bounded reads. Reuse the strict typed decoder and immutable
accessors. Update `cmd/server` bootstrap, the current separation check,
native fixture helpers, PathGuard resolution and `internal/fs` read, create,
write, copy, move and delete. Guard `read_file` and both `copy_path`
operands. Protect the selected path, relevant parents and file identity.
Check opened objects before content access or truncation, coordinate
FlashGate operations through the effect, and revalidate effect operands for
detectable path, identity and root drift. Reject a protected copy
source before creating, truncating or modifying the destination. Ordinary
listing and stat retain authorized content-independent metadata.
Review destructive opens before truncation, rename/replacement, the complete
recursive-delete effect, implicit parent creation and temporary output or
cleanup wherever applicable. The accepted final namespace window covers only
independent adversarial OS actors where native APIs cannot make the check and
effect atomic. Preserve and report the four ext4 reproductions separately
from hard acceptance. FlashGate-initiated helpers and adapters inherit the
hard requirements. Cover a
read or copy source swapped after resolution and verify bytes cannot escape
through partial results, diagnostics or outputs. Retain
current root and capability controls. Bind a safe typed denial through
existing MCP and bootstrap error paths.

**Public delta and scope.** Keep role defaults, the absolute override, the
schema, limits, current MCP tool names and STDIO framing. Allow a root that
contains the selected source only with proved protection. Keep no-startup-write,
secret-safe diagnostics and empty stdout on startup failure. Use the existing
Go enforcement points. BL-374 adds no configuration-management API,
process isolation engine, runtime dependency or tool.

**Acceptance and closure.** Run the native Windows/Linux
[acceptance matrix](../testing.md#configuration-protection-acceptance) and
regressions for the affected loader, bootstrap, filesystem and MCP surfaces.
Prove the normal unprivileged test path and explain any unavailable native
fixture or operation. Mark the owning backlog row according to actual
implementation and independent review. Reconcile affected ADRs, guides,
tests and CI, migration and rollback, security, changelog and version
disposition, current-version candidate artifacts and release/distribution.
Bind any accepted deferred deliverable in both this owner and its accepting
successor.

**Successor rule.** All new or changed tools and adapters screen their
actual side effects under [BL-220 successor acceptance](tool-adapters.md#bl-220-successor-acceptance).
Each relevant owner binds denial and positive evidence to its actual dispatch,
read, mutation and disclosure paths in
[traceability](architecture-traceability.md#configuration-protection-consumers).
Cover content-derived results, selected fields, continuations and retained
payloads wherever they can expose protected content.
Keep BL-220 and completed BL-374 closed for ordinary extensions. A change
to the shared protection boundary requires an explicit security decision
and an identified owner. BL-373 owns authorized configuration changes.

<a id="bl-373-authorized-mcp-configuration-management"></a>

## Authorized configuration management

Backlog applicability: BL-373.

**Role and prerequisites.** Own the release-unassigned transport-neutral
administration core. Build on BL-233/374 typed and protected configuration,
BL-236 trusted identity and execution context, BL-159 authorization, BL-110
effective catalog, BL-166 audit and BL-382 restrictive selection.
BL-395 owns initial provisioning. BL-223 owns common CLI and lifecycle.
Future HTTP exposure requires BL-370's separate activation gates.

**Reuse and retrofit.** Extend the single typed model, validator, protected
source and immutable snapshot. Reuse root, profile, capability and risk
resolution, BL-105 size parsing and formatting, and the actual BL-382 policy.
Route the native CLI through trusted local identity, actual OS permissions
and explicit administrative authority without requiring a running MCP session.
Route MCP clients through authenticated caller admission and an explicitly
authorized effective management catalog on each supported transport. Reuse
the core for any compatible MCP Apps interface. Preserve the service's own
source and authority. Each adapter retains its actual security and activation
gates.

**Public delta and invariants.** Provide bounded, redacted effective-state
views and typed changes with whole-snapshot validation and preview. Support
authorized root addition, modification, removal of grants, default selection
and root rights, profiles and capabilities, risk ceilings, tool and operation
restrictions, resource limits and supported runtime, backend and audit
settings. Extend the same typed operations for future settings. Removing a
grant preserves physical data. New roots default to read-only and selection
of a default root changes no grants. Use the same typed restrictive settings
and revalidate effective dispatch after a change.

Require current authorization for each stage, including commit, readback
and rollback. Filesystem `write` grants confer no administrative authority.
MCP clients and agents cannot grant themselves authority. Capability
claims, interface access, payloads, transport availability and confirmation
confer no authority, and proposals cannot authorize themselves. Deny
ordinary raw-source access. Protect secrets, paths and administrative policy
in views, errors, audit and receipts. Decide CLI/MCP names, schemas and
errors before activation.

**Acceptance.** Define version conflicts, CAS, safe persistence, verified
readback, and explicit activation, restart and rollback transitions. Bind
the selected native target and permissions. Publish only a fully validated
generation with its corresponding protection binding. Keep persisted and
active outcomes distinct where restart is required. Rollback uses fresh
authorization and expected state. Never reactivate expired authority.
Audit views, previews, decisions and actual outcomes, including applicable
required intent before effect. Use native Windows/Linux CLI and authorized
MCP tests for parity, offline CLI authorization, read-only and unprivileged
denials, self-grants, competing writers, stale identity or authorization,
malformed or unsupported settings, failure at publication or readback,
restart, protected disclosure and rollback. Prove a root grant can be
removed without removing data. Qualify public wire, schema and budget gates
for each actual MCP route. Document the shipped interface and migration
with BL-243.

<a id="bl-369-human-readable-release-quality-reporting"></a>

## Human-readable release quality reporting

Backlog applicability: BL-369.

**Architecture role and prerequisites.** Independent release-unassigned
presentation/aggregation owner; reuse completed BL-248/255/262 verification and
canonical VERSION/source/asset identity. MCP BL-204/212/257, security BL-366,
future attestation BL-367 and benchmark/CI owners remain evidence producers, not
a hard prerequisite graph or a replacement release gate. Architecture and status
follow the actual producer contracts and [release scope](release-scope.md).

**Target and boundaries.** Render an actionable human-readable Markdown report
and GitHub Actions Job Summary for a verified candidate, with optional later
version-specific public GitHub Markdown after separately confirmed publication.
Show a release summary, version/commit/artifact IDs, platform and MCP coverage,
quality/security/SBOM/advisory/reproducibility/performance findings, outstanding
exceptions, differentiated pass/fail/not-run/not-applicable/unverified states,
links to real producer evidence and its retention, and the actual decision owner.
When BL-384 evidence is available, show the host and target and the actual
build, static, archive, native CLI, native functional, native security and
performance outcomes separately. Attribute a native pass only to executed,
matching native evidence. Keep BL-367 attestation results separate.
The report never invents PASS on absent or expired evidence, silently overrides
BL-366 informational findings, creates its own vulnerability/SBOM/conformance
engine, or grants release authority. Use deterministic redacted bounded rendering
and exact source/attempt bindings; test missing, stale, contradictory, and
misbound inputs. Review whether Markdown under docs/releases/ is an appropriate
durable public location during implementation; do not add a sixth Release asset
or change the existing five-asset distribution and CHANGELOG release notes.

**Scope/closure.** Reuse the existing CI and verified producer outputs, with no
product runtime, VERSION, frozen artifact or new GitHub write/permission effect.
Publishing a version-specific permanent report is a separate authorized Git
operation with poststate readback. Until a separate release-gate decision, this
release-unassigned owner does not block existing prereleases or stable BL-263.

<a id="bl-370-future-streamable-http-mcp-transport"></a>

## Future Streamable HTTP MCP transport

Backlog applicability: BL-370.

**Architecture role and prerequisites.** Separate accepted
transport/host/security implementation owner. Reuse BL-224 transport/core
separation, BL-233 effective configuration, BL-204 exact-revision
conformance/snapshot tests, BL-212 schema
validation and, when effective state is involved, BL-219/239 bindings. Before
implementation, explicitly decide listener/network exposure, endpoint,
authentication and principal binding, TLS/origin/DNS-rebinding/CSRF,
limits/stream lifetime, host lifecycle and platform threat model through its
own ADR and security review. No Version 1.0 release prerequisite or premature
HTTP support advertisement.

**Target and acceptance.** Implement the actual supported Streamable HTTP MCP
transport directly against the existing Go core. HTTP transport availability
does not authorize BL-373 management. Expose management only if it is
implemented, explicitly authorized in the effective catalog, and covered
by the HTTP authentication, security and activation gates.
Extend the existing conformance/snapshot contract for each exposed pair of
exact protocol revision and HTTP transport, including official HTTP server
conformance against the real isolated test listener plus negative security,
protocol, lifecycle and Windows/Linux tests. Require deterministic automatic
missing-coverage detection and explicit public revision/transport support
matrix updates; a missing/failed gate prevents HTTP activation. No production
HTTP-to-STDIO bridge, uncontrolled remote listener, new dependency, permission
or service change without its own decision and authorization. Future additions
belong to this transport owner, not a reopening of BL-204.

<a id="bl-368-documentation-navigation"></a>

## Documentation navigation

Backlog applicability: BL-368.

**Role and authorities.** BL-368 owns future deterministic README navigation
generation and drift validation in development tooling, outside `cmd/server`.
[BACKLOG.md](../../BACKLOG.md#release-unassigned-documentation-tooling) owns its
Planned status and release-unassigned placement; the
[traceability row](architecture-traceability.md#release-unassigned-documentation-tooling)
maps reuse, retrofits and closure. The [documentation quality gate](../documentation-quality-gate.md),
[documentation style](../documentation-style.md) and [testing requirements](../testing.md)
govern public-document rules and validation. This registration implements nothing.

**Prerequisites and reuse.** The existing documentation-validation foundation
is available; there is no outstanding hard prerequisite.
Inspect and reuse `cmd/doccheck` heading, fence, duplicate-anchor, explicit-anchor
and local-link handling, its fixtures, and `scripts/Test-DocumentationConsistency.ps1`
before adding behavior. Extend these owners rather than creating a second
general documentation engine. BL-365 is the separate onboarding owner;
its manual README navigation can change without this tooling. Neither BL is a
hard predecessor of the other, and neither may block the other's completion.
This tooling has no product release assignment or release-blocking role.

**Retrofits and public contract.** Later separately authorized implementation
must integrate a reusable local generation command with one clearly marked
README ToC region and extend the existing documentation/CI gate and contributor
guidance. Reconcile the then-current README shape, including any BL-365 changes,
without taking over its onboarding scope. Navigation derives from actual Markdown
headings in stable document order. Resolve GitHub-compatible heading and anchor
rules consistently with existing validators, including normalization, Unicode,
punctuation, duplicate headings, explicit anchors and fenced code. No MCP tool,
schema, configuration, runtime, binary, product-version or release delta is planned.

**Representation and safety.** The local generator may change only one
unambiguously delimited managed region. Preserve every byte outside it and the
existing UTF-8 encoding, BOM state, LF/CRLF representation and final newline.
Repeated generation must produce identical bytes; no silent whole-file rewrite
or data loss. Missing, duplicate, malformed or ambiguous markers fail closed
before writing. Bound document/input size and processing resources using the
existing checker limits; preserve local-first behavior and public portability
without private workflow dependencies, credentials, installations or permissions.

**CI and excluded alternatives.** The existing documentation gate must compute
the expected bytes without mutating the checkout and fail with actionable
diagnostics on drift, invalid anchors, missing/invalid links or unexpected changes
outside the managed region. A targeted local command may update that region.
CI commits, pushes or automatic PR creation require a separate later architecture
decision and authorization; no extra GitHub write rights are implied. Exclude
manual link maintenance as the permanent solution, a competing documentation
engine, a documentation website and new external dependencies without a later
decision. Registration changes no README, generator, executable CI or permissions.

**Validation and completion.** Later implementation requires focused positive
and negative fixtures for normal/normalized headings and GitHub anchors,
duplicates, Unicode and punctuation, fenced code, explicit anchors, valid/invalid
links and targets, added/removed/renamed headings, missing/duplicate/malformed
markers, stable order, repeated byte-identical generation, LF/CRLF and UTF-8/BOM/
final-newline preservation, and unchanged bytes outside the managed region.
Prove Windows/Linux and CI parity, read-only drift failure and the applicable
documentation and implementation gates. Reconcile backlog, this binding and the
traceability row with actual generator, validator, README and guidance retrofits;
disposition documentation, CHANGELOG/VERSION, tests/CI, candidates,
release/distribution, migration and security, with any residual dual-bound to one
concrete successor. The present registration closes only its planning action;
BL-368 remains Planned until separately authorized implementation and validation
complete. It creates no product/release artifact, migration or active security
change and leaves BL-365 and completed owners unchanged.

## Regular release publication

Release engineering operates the existing GitHub publication adapter. Regular
publication reuses the version, artifact, exact-candidate, supply-chain,
publisher and distribution contracts from BL-245, BL-248, BL-255, BL-262,
BL-363, BL-364 and BL-372. The manual workflow on main, authorization and
continuation readers, release metadata readback, public download verifier and
documentation checks cover the same original archives and five-asset inventory.

The authorization schema and exact action bind the publication class. Legacy
actions retain their prerelease scope. A regular Latest release requires the
new explicit action and a version without a SemVer prerelease identifier.
Apply the [release lifecycle](../prerelease-publication.md#release-lifecycle)
to new publication attempts. Preserve historical authorization and
reconciliation evidence with the applicable original acceptance.
Check class, title and Latest by provider readback. Bind continuations to the
original manifest, its class and an independently approved empty draft. Keep
the run-history and one-shot guards, workflow identity and permissions. Review
and test all provider effects offline. Shipped functionality must satisfy its
applicable gates. BL-263 retains its distinct Version 1.0 product acceptance.

Preserve applicable release requirements and technical prerequisites.
Independently review and integrate
publisher changes before using them. For a separately authorized metadata
reclassification, complete the [release acceptance](release-scope.md#public-release-strategy)
against the original release, notes, platform maturity and five asset identities.

<a id="bl-363-implementation-binding"></a>

## Persistent public prerelease publication

Backlog applicability: BL-363.

Architecture role: release and validation, with a narrow provider adapter.
The publication correction keeps that role: read a positively identified draft
by its immutable provider ID, and add a separately authorized empty-draft
continuation using the unchanged original publication manifest. Reuse the
existing evidence verifier, upload/readback sequence, consumed-approval history
and exclusive journal. Retrofit the GitHub adapter, manual workflow and
publication tests; do not add a recovery framework or product dependency.
Acceptance additionally covers list-invisible drafts, direct-ID errors and
contradictions, exact empty-draft prestate, fresh continuation approval,
unchanged manifest bytes, and credential-free public download verification.
Upload acceptance also binds response negotiation independently from the raw
request media type: JSON responses, octet-stream bodies and exact lengths.
Retrofit the request helper, upload adapter and existing execution error
boundary so only a typed numeric HTTP status survives a failed upload; never
forward arbitrary provider or file-close errors. Adapter and complete
continuation tests must prove one write, no redirect/retry and no sensitive
diagnostic output. This is the same BL-363 correction scope and adds no
dependency, release identity or recovery path.
Hard prerequisites remain completed BL-245/248/255/262. Extend cmd/releaseaudit
and consume verifySupply and candidate semantics without a second verifier.
The separate manual publish-prerelease.yml job owns minimal release-write
rights; release-build.yml and current-version-candidate.yml remain read-only
build/verification consumers. Public delta is prerelease distribution tooling,
with no MCP/runtime or product VERSION change. Retrofit download guidance and
the complete transient evidence handoff through the
[publication contract](../prerelease-publication.md).

Acceptance includes anchored four-target evidence, committed source/notes/tag
parity, one-shot draft/upload/publication, full downloaded byte readback,
permission/rerun/conflict/path negatives and applicable Windows/Linux gates.
The local BL-255/262 retrofit shares only stage-directory promotion: bounded
Windows Win32 5/32 follow-ups require stable directory/ancestor identities,
target absence and the existing complete verifier. Eight calls and a two-second
retry-control window are limits, not a blocking-call deadline. Non-Windows,
current-alias operations and remote one-shot publication retain their policies.
Acceptance also requires deterministic drift/budget tests, ownership-checked
cleanup, candidate rollback parity and native Linux single-call regression.
The first public v0.3.0 prerelease and all 40 original asset downloads passed
independent publication acceptance on 2026-10-25. The publication contract now
records the workflow-token capability condition and the separate exact manual
publish-only boundary, with no new credential mechanism or automatic recovery.
Formal BL-363 closure requires review/integration of this documentation
and the canonical full-work-item completion transition. No product,
VERSION, CHANGELOG, candidate or binary bytes change in this closure; accepted
technical/platform evidence remains applicable. Historical failed-attempt causes
remain unproven without leaving a current publication-acceptance failure.
This prerelease is historical evidence. BL-263 retains Version 1.0 acceptance.

## BL-364 planning binding

Architecture role: release/distribution and validation, extending the existing
publication adapter. Completed after BL-363; its accepted prerequisites
are completed BL-245, BL-248, BL-255, BL-262 and BL-363. Reuse root VERSION,
canonical CHANGELOG notes/tag parity, internal/version archive names, BL-248
verification, BL-255 immutable candidate bytes, BL-262 complete externally anchored
evidence and BL-363 authorization, provider journal, reconciliation and public
download readback. Completed owners remain closed; BL-263 retains stable release
closure and is a later consumer, not an implementation prerequisite.

Authorities: [release architecture](../architecture.md#release-and-supply-chain-architecture),
[security](../security.md#release-and-supply-chain-security),
[artifact verification](../artifact-verification.md#native-supply-chain-evidence),
[publication](../prerelease-publication.md), [release scope](release-scope.md),
[testing](../testing.md#bl-364-five-asset-distribution-target) and
[DEC-FP-003](../adr/product-metadata.md#dec-fp-003---metadata-build-and-architecture-implementation-strategy).

### Accepted distribution target

Every FlashGate GitHub Release, including existing v0.3.0 and later stable
releases, targets exactly five uploaded assets: the four original verified
Windows x64/ARM64 ZIP and Linux x64/ARM64 TAR.GZ archives plus one shared
`SHA256SUMS`. Preserve canonical archive names and bytes. GitHub-generated source
downloads are excluded. No separate `.sha256` files or public build, test,
provenance, SBOM or other evidence assets belong in this list.

`SHA256SUMS` uses the four original verified archive SHA-256 values, with exactly
one entry per canonical archive basename, ordinal filename ordering, lowercase
hexadecimal hashes, GNU-compatible `<sha256><two spaces><filename>` records,
UTF-8 without BOM, LF and a final LF. It is generated from verified identities,
never from untrusted provider metadata. A consumer or installation script must
be able to download only its selected platform archive and `SHA256SUMS`, match
exactly that archive entry and verify the bytes without the other three archives.
This is a distribution capability requirement, not an installer implementation
under this planning task.

Original archive hashes, actual GitHub asset SHA-256 digests and credential-free
downloaded archive bytes must agree in the release pipeline. Also bind and
verify the generated `SHA256SUMS` bytes through provider digest and downloaded
readback. Missing, malformed or conflicting digests fail closed; provider metadata
alone is neither original verification evidence nor builder authentication.
CHANGELOG.md remains the sole narrative release-notes source from the frozen
commit. Add no separate SHA-256 section to release notes, no additional public
release manifest and no separate permanent release ledger. Preserve the existing
`VERSION + SourceCommitSHA + ArtifactSHA256` identity. Internal manifests, sibling
checksums and the existing one-shot journal retain their existing roles.

Complete BL-248/255/262 verification and required temporary evidence remain
mandatory. Evidence stays outside the public release assets and is available
for the verification, publication, independent review and readback that consume
it. There is no duty to retain raw evidence beyond regular GitHub Actions
retention, no required new storage service and no historical evidence dataset
as a permanent acceptance deliverable. Missing evidence needed for an actual
operation still stops that operation; an explicitly bound retained original
copy remains an existing option, never an untrusted fallback or later rebuild.
BL-262 remains Completed with its original unsigned evidence scope.

Lightweight tags remain standard with exact tag/commit/VERSION parity. BL-364
adds no mandatory signed provenance, signing keys or signing infrastructure.
It activates neither GitHub Artifact Attestations nor Immutable Releases.
Separate future security owners BL-366 and BL-367 are release-unassigned,
non-blocking work; neither is a BL-364 prerequisite.

### Historical v0.3.0 acceptance

Closure includes actual v0.3.0 normalization. Its original publication had 40
uploaded assets; preserve that true history and completed BL-363. Before any
mutation, independently verify the exact original inventory, asset IDs, lengths,
original bytes/hashes, candidate/evidence identity bindings and provider state.
Derive the new `SHA256SUMS` only from the four verified original archive hashes.
Keep the evidence needed for the operation and acceptance temporarily; no
permanent historical raw-evidence dataset is required.

Uploading the one new `SHA256SUMS` and deleting exactly the 36 existing additional
assets each require separate explicit external authorization with exact repository,
release ID, asset names/IDs/hashes, retained archive IDs/hashes, executor and
expected provider state. Bind the upload to its exact generated bytes/hash.
Implementation approval grants neither action. Each mutation is one-shot with
fresh prestate and readback. Reconcile failed or ambiguous operations read-only
without blind retry, compensation or implicit asset recreation. Any other
release or notes mutation also needs its own explicit authorization.

After the authorized operations, independently read back the complete paginated
inventory: the four original archive IDs/bytes and one new `SHA256SUMS`, exactly
five assets. Prove unchanged version, tag, source commit and prerelease identity,
original-hash/provider-digest/credential-free-download parity and checksum-file
content/byte parity. Provider restrictions, identity drift or unavailable required
evidence stop the transition without bypass. Preserve the original 40-asset
publication statement as history.

### Retrofit, validation and closure

Retrofit cmd/releaseaudit publication inventory/authorization/manifest, checksum
aggregation, provider digest/readback and historical disposition tests; the manual
publish-prerelease.yml consumer; public download/verification/build guidance;
release/security/testing contracts and DEC-FP-003. The current all-file upload
and public publication-manifest path must yield to the five-asset contract;
internal authorization and identity bindings remain. Preserve complete candidate
and evidence generation/verification, fail-closed checks, prerelease/stable
separation, minimal rights, explicit authorization, one-shot reconciliation and
secret-safe diagnostics. No second verifier, publication-time rebuild/repackaging,
silent replacement or new permanent ledger.

Acceptance covers exact five-asset and four-archive/content inventories,
deterministic GNU/LF checksum records, selected-platform-only consumer verification,
original/digest/download parity and unchanged identities. Test missing, extra,
duplicate, swapped or tampered assets, checksum entries or required evidence;
malformed digests, CRLF/BOM/unsafe names, checksum/notes/identity drift, unavailable
provider data, unsafe deletion subjects and failed or ambiguous operations.
Reuse BL-248/255/262/363 tests and applicable [testing gates](../testing.md), with
independent review of this material release/security plan before technical
implementation, and independent review of the later implementation.

The publisher retrofit, selected-platform verification, required independent
technical review and actual historical v0.3.0 normalization are accepted. BL-364
is Completed. The normalized v0.3.0 release has four unchanged original archives
and shared SHA256SUMS, with independently verified asset identities/digests and
user-confirmed public-download hash parity. The original 40-asset publication
remains true history. The later, explicitly approved cumulative notes contain
the frozen CHANGELOG sections 0.1.0, 0.2.0 and 0.3.0 and have a distinct
[notes identity](../prerelease-publication.md#implementation-and-availability).
Guidance, ADRs and status are reconciled; existing tests/CI and candidate
identities remain valid, with no product migration or deferred deliverable.
This developer-tooling retrofit changes no product runtime or existing artifact
identity and requires no VERSION increment or historical changelog rewrite.
Git, provider/release/tag/asset, signing, permission, credential, installation and
cleanup actions retain separate authorization boundaries.

## Closure

At each BL closure, reconcile the traceability row, current documentation,
`CHANGELOG.md` and `VERSION`, tests and CI, candidate artifacts,
release/distribution, migration, and security. Mark retrofit obligations
completed only with implementation and validation evidence. A deferred item
must appear in the predecessor and one concrete successor acceptance scope.
The Version 1.0 `BL-263` gate requires no ownerless architecture requirement
or unresolved retrofit obligation in its release scope except an explicit,
approved waiver recorded by that release gate.

## BL-384 native ARM64 CI and release validation

**Architecture role and prerequisites.** BL-384 owns the common native
platform CI and release validation and consumes BL-331's platform evidence rules. It consumes
the [platform policy](../adr/product-metadata.md#target-architectures),
[evidence contract](../artifact-verification.md#validation-and-evidence)
and [test requirements](../testing.md#native-platform-validation).
Reuse BL-220 native adapter policy and its owner acceptance, BL-110/111
effective catalog and invocation validation, and BL-352 discovery coverage.
Use BL-159/160/161/166/171/236/239 controls and executable evidence wherever
applicable. New tool, backend and runtime-mode owners extend that shared lane
and retain their own feature and support acceptance.
Consume the completed BL-219, BL-256, BL-209 and BL-211 protocol and effective
profile contracts through the [direct STDIO matrix](../mcp-protocol-matrix.json).

**Native CI and retrofit.** Establish regular native Windows x64, Windows
ARM64, Linux x64 and Linux ARM64 CI on GitHub-hosted runners. Verify the
capability and actual architecture of `windows-11-arm` and `ubuntu-24.04-arm`
and the supported toolchain at implementation. Bind the runner, host OS and
architecture, target OS and architecture, and relevant tool identities.
Generalize x64-specific package, runner and workflow selections as needed
while preserving x64 gates. Reuse existing validation entry points and tests
for all four platforms. Keep development independent of dedicated ARM64
hardware, mandatory local emulation and additional local ARM64 infrastructure.
Run applicable unit, integration, MCP, security, lifecycle, coverage and
other platform gates. Check the selected Go toolchain's race-detector support
for each target. Preserve applicable resource and performance gates. Distinguish
missing evidence, unexecuted or inapplicable checks and failures. Missing
mandatory evidence blocks acceptance.

Each native Windows and Linux AMD64 or ARM64 lane runs the shared product
checks once and executes the matrix-selected direct STDIO revision and
profile cases on the actual compiled program. Compare the production router
policy with the expected matrix. Verify exact entry negotiation, effective
catalog and access, server identity, cache and revision-specific contracts,
and denial without side effects. Keep applicable native race, security and
filesystem gates. Distinct architecture coverage records satisfy the same
absolute floors. AMD64 regression comparisons retain their accepted baselines.

**Native release retrofit.** Extend the existing candidate and release
orchestration and archive verifier consumers. Address the current Linux
ARM64 archive CLI skip so the release path obtains explicit native CLI
evidence from the actual candidate. Keep BL-248 verification, BL-255 version,
source and exact original byte identity, BL-262 supply-chain evidence,
BL-363/364 publication and distribution, and BL-372 versioning. Retain the
four existing archives and SHA256SUMS, one release pipeline, one publisher
and the cross-build path. Evaluate native builds and cross-build followed by
native validation against actual suitability, reproducibility and
maintainability. On matching native hosts, verify the artifacts intended for
release and bind evidence to version, source commit, host and target
platforms, and artifact identity. Publish only the already verified original
bytes under the existing explicit authorization boundary.
Run the same matrix cases on each original candidate archive, with separate
read and write fixtures. Bind the execution records to the matrix bytes, source
commit, run and attempt, native runner and Go pin, archive SHA-256, protocol,
profile, transport and observed result. The aggregate requires every expected
case exactly once and rejects skipped or mismatched records. Retain the native
archive, common CI and per-case durations in release qualification evidence.

**Audit, catalog and security.** Preserve existing audit, effective catalog,
discovery, authorization and security behavior and their regression gates.
Verify applicable allow/deny, native-effect, disclosure, retained-state and
audit cases through the real routes. The common validation retrofit grants
no rights and introduces no productive operation or tool variant.

On both native ARM64 targets, retain BL-377 strict framing, malformed Unicode,
no-dispatch and exact-frame regressions and BL-378 completion, finalization,
fault and audit regressions. Use the existing BL-380 diagnostic filesystem
fixture and preserve BL-216 instruction semantics and bounds. The BL-350
archive gates verify the exact embedded skill and its supported management
behavior. BL-317 and BL-323 require executing host and workload identity for
native evidence and measured comparisons.

**Consumers and closure.** BL-242 reuses the platform lane for shipped modes
and BL-263 consumes the release-bound evidence. BL-369 can aggregate the
actual platform results by check type and retains its release-unassigned
status. BL-367 attestations have separate authenticity semantics and stay
release-unassigned. Apply the [Stable promotion criteria](../adr/product-metadata.md#stable-promotion)
independently to Windows ARM64 and Linux ARM64. CI implementation supplies
infrastructure. Stable requires the first fully qualified release for the
platform and its independent acceptance. Use the existing release and closure
contracts. If technical delivery closes before that release, record the
remaining release or promotion obligation in the closing row and the concrete
responsible owner before closing. Release publication needs its own explicit
authorization.

**Consumer binding.** Each new tool, backend, runtime mode or deployment route
inherits the shared platform matrix. Extend the existing regression or archive
fixtures where the feature changes the shipped contract. Identify platforms,
route, actual executable, source and archive identity, applicable positive and
negative test cases, and observed outcomes. Declare an unavailable technology
as inapplicable only when the supported toolchain rules justify it. A skipped
or absent required test blocks the related claim. BL-241/243/244 apply this
contract to mode behavior, operator guidance and measured release gates.
BL-249/250/320/329 retain architecture-bound benchmark evidence. BL-253/254/258
extend the existing lifecycle, race and response gates. BL-383/395/397 consume
the exact native archives for distribution, clean install and registered
client launch where their respective owners activate those routes.

BL-384 extends the existing workflow policy to native ARM64 PowerShell
packages and the shared native archive workflow. Product CI and the release
lifecycle consume the same native lanes. Coverage reuses the bounded measurement
and reporting phases. Compare each AMD64 lane with its accepted native baseline
and apply the existing total and package floors to each ARM64 lane.

## BL-172 Workflow dependency policy

The [workflow dependency policy](../workflow-pinning.md) binds every active
workflow to reviewed references and its executed configuration. Apply it to
the current CI, metadata, candidate, release and manual prerelease workflows.
Preserve the exact publication job's token scope and the existing candidate
trust, artifact and post-publication security checks.

Run positive and negative policy tests in local validation and require the
exact-head project-quality gate in hosted CI. Validate the complete Candidate
matrix on Windows and native Linux AMD64. Preserve the active STDIO revisions,
snapshots, effective catalog and instruction budgets, documentation checks and
the TDQS lock. The YAML parser is a vendored test dependency.

Use the [coverage budget and resume contract](../testing.md#coverage-time-budgets-and-resume)
for the native coverage gate in the existing validation runner. Measure with
bounded package and suite budgets, seal the verified native measurement before
reporting, and resume through the existing candidate evidence path. Require the
compiled layout, coverage floors, baseline ratchet and digest-bound MCP log in
the final result. BL-384 can reuse this path at integration for its separately
qualified lanes.

BL-384 and subsequent workflow owners carry forward the policy and qualify new
dependencies and exceptions in their own scope. In particular, apply it to
attestation inputs and permissions under BL-367 and to later release,
benchmark, provider or qualification work when those owners change covered
CI dependencies. BL-400 may consume this policy without an implementation
prerequisite for the notification analysis.

## BL-262 task binding

Architecture role: release and validation. Hard prerequisite: completed BL-255;
reuse completed BL-248 verification, reproduction and leak contracts, BL-245
VERSION semantics, internal/version and the existing releaseaudit CLI. Retrofit
current-version-candidate.yml at its complete manifest consumer. The tag-gated
release-build.yml stays a validation path; BL-363 owns its later publication
consumer retrofit and must use this evidence authority.

Acceptance is the [native supply-chain evidence contract](../artifact-verification.md#native-supply-chain-evidence):
one deterministic source SBOM, four unsigned in-toto Candidate-Verification statements, compact index, external
trust anchors, complete portable bundle, strict readback, leak rejection and
synthetic rollback through BL-255. No MCP/runtime contract or VERSION delta,
new dependency, second CLI/matrix/verifier, credentials or productive signing.
Build tools and third-party assets are distinguished from runtime dependencies;
source inventory never implies complete platform binary composition. BL-363
consumes the complete anchored set within retention or from a bound local copy;
BL-263 owns stable release closure. Closure requires local platform gates and
independent review; publication and provider/signing decisions remain separate.

## Release-unassigned security task bindings

BL-366 and BL-367 are independent owners with no release milestone
or release-blocking obligation. They may be scheduled whenever their prerequisites
and a separate implementation authorization are satisfied. Their registration
activates no tool, external provider, workflow permission or credential change.

<a id="bl-366-sbom-security-management"></a>

### SBOM security management

Backlog applicability: BL-366.

Architecture role: dependency security management and validation. Authorities are
[security](../security.md#release-and-supply-chain-security),
[SPDX inventory semantics](../artifact-verification.md#inventory-and-provenance-semantics),
[testing](../testing.md#release-unassigned-security-validation) and the traceability
row. Hard prerequisites: completed BL-262 inventory and BL-324 dependency-maintenance
configuration. Reuse their SPDX 2.3 source inventory and existing Dependabot/GitHub
security functions. Retrofit the existing releaseaudit inventory consumer,
dependency-security triage, relevant CI/security gates and documentation.

Acceptance: correlate inventory dependencies with known advisories/CVEs, distinguish
direct/transitive dependencies and actual product exposure, and assess/prioritize
findings with remediation or documented exceptions. Include security/negative
tests for missing/stale or mismatched inventory/advisory data, classification
errors and unjustified exceptions. Do not claim the existing source inventory
proves full platform binary composition. The authorized local implementation
extends `cmd/releaseaudit` with a verified inventory reader, bounded read-only
OSV transport/snapshot capture, deterministic offline assessment and a report/
exception consumer. Reuse `verifySupply` with independent version, commit,
manifest and index anchors; reconcile carried `source/go.mod` indirect markers
with SPDX dependency and use relationships. Preserve UNKNOWN/INCOMPLETE on
contradictions or missing evidence. OSV querybatch is positional and paginated;
ID detail reads are separate. No provider call is authorized by local development.
Use offline fixtures and local HTTP servers for validation. Existing Dependabot
remains complementary without an alert API, new scopes or credentials.

Candidate verification and confirmed successful publication each
invoke a separate informative assessment. The existing candidate dispatch and
local CLI are the manual routes. Findings of every severity and provider errors
create no commit, PR, merge or release gate; existing integrity/build/test gates
remain blocking. Assessment errors are visible as INCOMPLETE/ERROR and cannot
reclassify successful publication. Outputs remain temporary run evidence and
Actions summaries, outside the five public assets. No workflow permission or
credential forwarding change, dependency mutation, new runtime dependency,
database or persistent finding lifecycle. Versioned exact-identity triage retains
findings and flags invalid/expired exceptions. Add no second SBOM generator, mandatory
public SBOM asset or runtime/MCP contract. Close only with accepted triage,
gates, tests and current guidance; disposition VERSION/CHANGELOG, CI, artifacts,
release, migration and security under the shared closure contract.

<a id="bl-367-github-artifact-attestations"></a>

### GitHub Artifact Attestations

Backlog applicability: BL-367.

Architecture role: release supply-chain authentication and validation. Authorities
are [DEC-FP-003](../adr/product-metadata.md#accepted-public-distribution-target),
[security](../security.md#release-and-supply-chain-security),
[testing](../testing.md#release-unassigned-security-validation) and the traceability
row. Hard prerequisites: completed BL-248/255/262/363. Coordinate with BL-364
distribution without a hard edge in either direction. Reuse the four verified
immutable archive identities, existing release workflows and unsigned evidence
without relabeling BL-262 as signed provenance.
Retrofit only later authorized workflow attestation generation/verification,
minimal permission declarations, security/negative tests and public guidance.

Acceptance: automatically create signed GitHub-native build attestations for
exactly the four verified platform archives in later authorized release workflows,
using Actions OIDC and short-lived workflow identity; verify with GitHub-native
methods bound to source/workflow/subject identity. Test tampering, missing/swapped
subjects, wrong repository/workflow/source identity, unavailable verification and
excess permission. No permanent signing keys, long-term credentials or additional
release-download asset. Provider/permission decisions and activation require the
later implementation authorization. Close with accepted generation, verification,
permissions, negative tests and guidance plus the shared closure dispositions.
