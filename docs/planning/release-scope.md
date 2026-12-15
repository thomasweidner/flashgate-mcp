# Version 1.0 Scope and Release Boundary

## Status

**Accepted planning baseline; implementation remains governed by `BACKLOG.md`.**

`BACKLOG.md` is authoritative. In the canonical catalog:

- `Completed` means finished and retained for traceability;
- `Planned` means accepted work awaiting execution, independent of release placement;
- sprint assignment schedules execution. An optional release assignment binds delivery to a release and is independent of sprint assignment;
- release-unassigned work can enter a sprint or release when product value, priority and technical prerequisites justify it;
- an explicit backlog and documentation decision records assignment changes. Technical, security and activation requirements apply in every sprint and release.

`BL-263` owns acceptance of the Version 1.0 product and compatibility milestone.
The current sprint sequence expresses the existing delivery plan. Earlier
regular releases can ship any accepted subset that meets its applicable gates.

The `SPR-048` prerequisite chain `BL-260 -> BL-245 -> BL-203` is complete:
product-code coverage and canonical product versioning are established before
subsequent functional work. BL-255 completed the current-version candidate
and exact-byte local-promotion foundation in PR #303; future `VERSION`-changing
release freezes use its hosted candidate gate. Completed BL-372 binds version
assignment to [release preparation](../build-metadata.md#product-versioning-policy),
with notable development changes collected under Unreleased. BL-204/212 and BL-257
completed the conformance, schema, and CI baselines. Product CI and Metadata
Regression cover canonical `maintenance/<major>.<minor>` targets under the
[integration evidence contract](../testing.md#integration-evidence-before-merge).
BL-371 independently
closed the `2025-11-25` MCP `ping` receiver gap recorded by BL-204, reusing
BL-207/208. BL-257 retains its independent prerequisites. The
`2026-07-28` ping receiver remains unsupported, and BL-158 network probing
remains separate.

**Remaining executable lane.** In SPR-048, BL-205 completed the response-size
regressions on the BL-213/214/215 result, measurement and catalog contracts.
BL-220 completed the native-adapter and no-interpreter policy.

[BL-384](implementation-contract.md#bl-384-native-arm64-ci-and-release-validation)
is the next ARM64 work after BL-331 in SPR-048. It provides shared native
platform CI and release-candidate evidence ahead of BL-242 mode validation and
the BL-263 release gate in SPR-061. Windows and Linux ARM64 qualify separately
under the [platform promotion policy](../adr/product-metadata.md#stable-promotion).
A fully qualified pre-1.0 release can establish platform maturity while
BL-263 retains the separate stable Version 1.0 acceptance and publication.

SPR-053 delivered the configuration, root and profile, context,
authorization, effective catalog, audit, and state-binding foundations.
The retained-state foundation provides internal admission. Activating owners
prove their own native lifetime, authorization, protocol and efficiency
contracts before exposing later actions.
BL-374 supplied the loader and current filesystem protection. Remaining
validation, catalog, and protocol gates follow the applicable predecessors.
SPR-049 establishes BL-084–BL-089 Operations lifecycle and the BL-090 shared
result store before dependent Operations work, BL-218 resource handoff, and
conditional BL-210 Tasks mapping. BL-258 builds on completed BL-213 and
follows BL-214 and BL-218. Later domains consume the applicable foundations.
[Architecture traceability](architecture-traceability.md) records hard edges
and closure obligations. BL-305/306/315 apply at every owner closure.

For enabled runtime modes, BL-263 consumes BL-241/242/244 native evidence for
typed CLI selection, actual service/exit projections and bounded lifecycle.
Portable setup can qualify independently under BL-395. BL-399 duration
migration remains release-unassigned. Any later delivery includes the
matching template, configuration, migration and affected consumer acceptance.

## Local pre-release promotion

BL-255 may promote a fully BL-248-verified current-version candidate for local use before Version 1.0. Promotion reuses exactly the verified artifact bytes; it never rebuilds or mutates them. Immutable identity includes `VERSION + SourceCommitSHA + ArtifactSHA256`. An optional mutable `current` convenience alias may select the latest verified local set but never replaces immutable identity or silently overwrites different bytes under one identity. The earlier candidate CI may upload transient verification artifacts as evidence. Local promotion itself creates no additional remote upload, Git tag, GitHub Release, remote publication, or external release claim. Root `VERSION` remains the canonical BL-245 source; no SemVer pre-release suffix is generated merely for local promotion. Completed BL-363 established public pre-1.0 prerelease publication. BL-263 owns the stable Version 1.0 gate and stable publication. BL-243 later owns complete installation, removal, and operation guidance across direct, service, and proxy modes; local promotion does not imply those modes already work.

The BL-255 implementation binds each of the four canonical archives and sibling
checksums to the full source commit, BL-248 verifier output, reproduction report,
and v2 leak report in a strict machine-readable manifest. The report binds the
original archive and checksum bytes. Local promotion rechecks
all hashes, stages unchanged bytes in a sibling directory and verifies the
destination before updating an optional `current` pointer. PR #303 and the
documented closure on 2026-10-11 completed the hosted four-target and independent
review requirements. This validates promotion functionality; it does not prove
a production installation or a separate production promotion.

## Public release strategy

BL-363 is Completed in SPR-048, after BL-245/248/255/262. The ownership chain is
`BL-245 + BL-248 -> BL-255 -> BL-262 -> BL-363`.
BL-245 owns version/changelog/tag semantics, BL-248 verification, BL-255 the
immutable candidate and local exact-byte promotion, and BL-262 supply-chain
and rollback evidence. BL-363 consumes these contracts to persist the exact
verified archives, checksums, and bound public evidence in GitHub Releases.
It creates no second version, verifier, or supply-chain authority.

Publication requires an explicit, candidate-bound approval for the selected
channel. Ordinary main merges never publish automatically. Each shipped
capability and platform claim must pass its applicable acceptance, security,
compatibility, documentation and release gates. Future work outside the release
scope carries no automatic release obligation. Publication performs no build,
rebuild, repackaging, or mutation
of verified bytes. Version, source commit, artifact hashes, tag target, existing
assets, and required evidence must agree; collisions or drift fail closed.
Published assets are never silently replaced, overwritten, or deleted. Remote
readback must verify release identity, exact tag target, release class, Latest
status, asset inventory and hashes. Public download guidance is part of BL-363 acceptance;
the build workflows provide temporary Actions artifacts. The separate manual
publisher is implemented; v0.3.0 passed independent publication acceptance with
40 original public assets. BL-364 owns the accepted distribution change below;
the original publication evidence and completed BL-363 remain unchanged. See the
[publication procedure](../prerelease-publication.md).

Normal `0.x.y` versions can be published as regular releases or deliberately
designated prereleases. The GitHub flag records the channel. A SemVer suffix
such as `-rc.1` identifies a separate version and permits prerelease publication
only. VERSION, tag, changelog section and artifact names use the same canonical
version. Regular releases use `FlashGate MCP v<VERSION>` and can become GitHub
Latest only under explicit regular publication approval. Platform maturity is
evaluated separately. Pre-1.0 compatibility changes retain their migration,
testing and documentation requirements.

Reclassifying an existing prerelease as a regular release requires separate
approval for the exact release and its original artifact inventory. Before the
metadata change, verify the original frozen candidate and publication evidence,
the [public security policy](../../SECURITY.md#release-policy) and its operational
evidence, and applicable quickstarts for the supported platforms using the
original downloads. Preserve the tag, source, original notes, five asset
identities and bytes, and platform maturity. After the change, verify the
approved metadata and Latest status, and confirm public downloads and
`SHA256SUMS` against the original evidence.

For a candidate intended for public publication, finalize all release-relevant
source bytes before candidate freeze, including VERSION and the dated,
nonempty CHANGELOG version section required by BL-245. The date records the
intended public release date; it is not itself proof of publication. Freeze
binds SourceCommitSHA and verified artifact hashes. The exact `v<VERSION>` tag
must point to that commit. Any later identity-relevant source edit, including
notes or date changes, requires a new candidate build and verification before
publication, never an edit silently retained under the frozen identity. Notes
derive their narrative only from that commit's canonical CHANGELOG.md. BL-364's
accepted target places original-archive checksums in shared `SHA256SUMS`, with no
additional release-notes checksum section or second narrative authority.

BL-263 owns the specific Version 1.0 gate and reuses the publisher for that
release. Publication of an earlier version does not satisfy the milestone.

## Accepted distribution target for all releases

Completed BL-364 in SPR-048 established the uniform public layout for every FlashGate
GitHub Release, including existing v0.3.0 and stable Version 1.0: exactly five
uploaded assets, comprising four original verified Windows/Linux x64/ARM64
ZIP/TAR.GZ archives and one shared `SHA256SUMS`. GitHub-generated source downloads
are excluded. No sibling `.sha256` files, extra release-notes SHA-256 section,
public build/test/provenance/SBOM evidence assets, additional public release
manifest or separate permanent release ledger. The current publisher
projects five assets while retaining complete internal verification. The
implementation and independent technical review are accepted, and v0.3.0
normalization has passed independent public acceptance and user download readback.

Generate deterministic GNU-compatible, LF checksum records with exactly one
entry per archive from the four original verified hashes. A consumer or installer
can verify only its selected archive plus `SHA256SUMS`, without the other three
archives. The release pipeline must require original archive hash, actual GitHub
asset digest and credential-free downloaded-byte equality, and verify the checksum
file bytes too. Preserve `VERSION + SourceCommitSHA + ArtifactSHA256` and the
frozen CHANGELOG narrative as the sole release-notes source.

Full BL-248/255/262 verification and required temporary evidence remain, outside
public release assets. No raw-evidence retention obligation extends beyond regular
Actions retention and no permanent historical evidence dataset is required.
Unavailable evidence needed for a concrete verification or mutation still stops
that action. BL-262 stays Completed with its original unsigned evidence scope.
Lightweight tags retain exact tag/commit/VERSION parity. BL-364 adds no mandatory
signed provenance or signing keys and activates no Artifact Attestations or
Immutable Releases. Existing signing obligations remain with their own owners.

For v0.3.0, independently verify the exact original 40-asset inventory, IDs,
bytes/hashes, required original identity bindings and provider state before
mutations. Separately authorize upload of the new `SHA256SUMS` and deletion of
exactly the 36 existing additional assets, each one-shot with fresh prestate and
readback. Afterwards prove exactly five assets, retaining the four original
archive IDs/bytes and unchanged version/tag/source/prerelease identity, with full
provider and credential-free download parity. Preserve original 40-asset history
and completed BL-363. This plan grants no mutation authority. See the
[BL-364 binding](implementation-contract.md#bl-364-planning-binding).
BL-364 is Completed; its original 40-asset publication and later accepted
five-asset state remain distinct. The separately approved cumulative notes
retain the frozen CHANGELOG narrative with a
[distinct current identity](../prerelease-publication.md#implementation-and-availability).
BL-263 consumes this accepted distribution contract while retaining the stable
Version 1.0 gate.

## Release-unassigned security work

BL-366 (SBOM security management) is Completed. BL-367 (GitHub Artifact
Attestations) remains Planned and requires separate implementation
authorization. Both are release-unassigned, independent of BL-364, and carry
no release-blocking obligation. SBOM management reuses BL-262 inventory and
existing dependency-security functions. Its OSV assessment is informative
after verified candidates and confirmed publication, with no gate based on
findings or provider availability. See [dependency security assessment](../security-assessment.md).
The implementation and independent review are accepted. Planned attestations use
GitHub-native OIDC and short-lived identity for the four archives, without
permanent keys or an extra release-download asset. BL-367 remains inactive.
BL-366 adds no permissions or credentials; actual provider calls remain separately
authorized. Their detailed contracts and retrofit
obligations are in [implementation bindings](implementation-contract.md#release-unassigned-security-task-bindings)
and [traceability](architecture-traceability.md#release-unassigned-security-contracts).

## Version 1.0 product objective

Version 1.0 is a native, local-first, resource-efficient Windows/Linux MCP server that performs controlled host operations without requiring Python, PHP, Node.js, Java, or another interpreter runtime.

The release must provide one primary native executable per platform and preserve direct STDIO operation for users without administrative rights. A centrally installed operating-system service is optional and uses the same executable and core.

The release objective is not maximum tool count. The objective is a compact, measurable, server-enforced host-operation boundary with:

- low startup latency;
- low idle and peak memory;
- bounded CPU and I/O;
- small profile-specific tool catalogs;
- low response and token amplification;
- strict root, capability, identity, and resource controls;
- reproducible Windows/Linux behavior;
- explicit release and supply-chain evidence.

## Required Version 1.0 capabilities

### Native runtime and deployment

Version 1.0 includes:

- native Windows PE and Linux ELF artifacts;
- direct MCP JSON-RPC over STDIO;
- explicit `stdio`, `proxy`, `auto`, and system `service` roles in the same binary;
- Windows SCM system service with local Named Pipe transport;
- Linux systemd system service with local Unix Domain Socket transport;
- no remote TCP/HTTP listener;
- no automatic elevation or service installation;
- direct STDIO as the non-administrative installation-free path.

User-scoped persistent hosts are not required for Version 1.0 because direct STDIO already provides the non-admin path.

### Service execution identity

Version 1.0 adopts the hybrid execution-identity architecture but implements only Variant A:

- **Variant A — service-account roots:** implemented in Version 1.0;
- **Variant B — per-user worker:** interfaces, configuration contract, threat model, and state binding defined in Version 1.0; worker implementation deferred;
- **Variant C — in-process impersonation:** excluded permanently.

Every system-service request has two identities:

1. the authenticated caller principal used for authorization, quotas, ownership, and audit;
2. the effective execution backend used for operating-system access.

Version 1.0 service roots execute through a dedicated least-privilege service account and require explicit OS ACLs. Direct STDIO executes under the process owner's existing OS identity.

### Core domains

Version 1.0 includes the planned bounded implementations for:

- filesystem inspection and controlled modification;
- path, filename, metadata, literal-text, and bounded regular-expression search;
- process observation;
- server-managed process lifecycle;
- typed allowlisted command execution without a general shell;
- explicitly scoped and redacted system information;
- named roots, capability profiles, risk policies, and dynamic tool registration;
- Operations/Job Manager support for bounded long-running work;
- reusable content fingerprints plus bounded file/tree comparison and batch expected-state verification (`BL-048`, `BL-346`).

The [Managed Process activation contract](implementation-contract.md#managed-process-activation)
separates SPR-056 foundations from BL-151 productive launch acceptance in
SPR-057. The Version 1.0 release gate consumes the activated, validated
lifecycle rather than the foundation fixtures.

### Safe defaults

Version 1.0 defaults to:

- no root: startup failure;
- root configured but no explicit profile: safe read-only profile;
- write, process management, command, and other higher-risk capabilities: explicit activation only. The BL-395 setup action explicitly configures filesystem write within its isolated initial root and mutation risk ceiling;
- no unrestricted shell;
- no external PID control;
- no interactive process input;
- no network-information exposure;
- no deprecated MCP Roots dependency.

### Efficiency contracts

Version 1.0 includes:

- payload-class result contracts;
- single transmission of payload-heavy text, binary, search, and process output;
- separate compact metadata for large payloads;
- opaque principal-bound result/resource handles;
- bounded inline, paging, streaming, or resource-link fallback behavior;
- profile-specific tool-catalog and initialization budgets;
- compact profile-specific server instructions;
- deterministic tool ordering and catalog fingerprints;
- wire-amplification and useful-byte metrics;
- cursor pagination, field selection, ranges, batching, and bounded results;
- direct/proxy/service and cross-project benchmark gates.

Payload-heavy content is transmitted once. Small metadata results may retain text/structured parity when the measured cost remains within the profile budget. Large payload duplication is not accepted.

### Protocol compatibility

Version 1.0 must publish an explicit supported MCP protocol matrix.

The production support matrix currently lists only `2025-11-25`. The
`2026-07-28` stateless adapter is implemented as a compiled-in candidate and
validated with an internal test policy. Public activation remains dependent on
BL-219, which uses the completed BL-204 conformance and BL-212 schema
baselines. The Version 1.0 release matrix targets both exact revisions.

<!-- mcp-activation-contract:v1 -->

| Activation condition | Required value |
|---|---|
| Advertised revision | `2025-11-25` |
| Candidate revision | `2026-07-28` |
| Candidate exposure | disabled and unadvertised |
| Conformance | exact revision |
| Schema dialect | JSON Schema Draft 2020-12 |
| Catalog fingerprint | deterministic and bound to effective policy |
| Cache scope | private unless proven principal/profile-independent |
| Security | client metadata and cache hints grant no authority |
| Public activation | all prerequisites and explicit matrix entry |
| Activation owner | BL-219 |

<!-- /mcp-activation-contract -->

FlashGate documentation and code name protocol paths by exact revision. A later MCP revision therefore receives its own explicit support-matrix entry, adapter delta, and tests.

BL-219 records the actual revision, transport and feature support matrix.
BL-263 verifies support claims for the release bytes being shipped. Publish
Native FlashGate Conformance and Official Conformance as separate evidence,
including disabled or unsupported paths and explicit unexecuted or
inapplicable cases. BL-370 owns official HTTP conformance after Version 1.0,
with an independent official run on each supported HTTP revision, including
`2025-11-25` and `2026-07-28` when enabled. See
[MCP conformance validation](../mcp-conformance.md#future-support-matrix-evidence).

Before Version 1.0:

- every advertised revision must have exact opening/dispatch, incompatibility, positive, negative, and cross-revision compatibility tests;
- the `2025-11-25` path must preserve its initialization-based behavior while supported;
- the `2026-07-28` path must implement per-request protocol/capability `_meta`, mandatory `server/discover`, `UnsupportedProtocolVersion`, required result `resultType`, result `serverInfo` metadata, and required list-result `ttlMs`/`cacheScope`;
- client self-reported metadata, discovery, extension declarations, and cached catalogs must never become authorization authority;
- Tasks must use the final negotiated `io.modelcontextprotocol/tasks` extension contract, not a mixture with the 2025 experimental lifecycle;
- deprecated Roots, Sampling, and Logging must not become architectural dependencies;
- JSON Schema 2020-12 validation and deterministic schema snapshots must pass;
- the migration must not add an MCP SDK runtime dependency without a separate dependency/architecture decision.

### Security and multi-client service controls

Version 1.0 requires:

- OS-derived local caller identity;
- server-side authorization independent of proxy claims;
- principal/root/profile/backend-bound handles and cached state;
- global, per-domain, and per-principal concurrency and queue limits;
- fair scheduling and deterministic overload behavior;
- separate stdout/stderr limits for managed processes;
- trace/audit correlation across client, proxy, service, backend, job, and OS operation;
- bounded audit lifecycle, rotation, retention, backpressure, and disk-full behavior;
- service endpoint ACL/ownership hardening;
- explicit residual-risk documentation;
- negative cross-user and privilege-escalation tests.

### Release and supply chain

Version 1.0 requires:

- Windows/Linux build, test, race, smoke, schema, response-size, and benchmark gates;
- version/help and release-asset verification;
- checksums;
- SBOM and dependency inventory;
- build provenance;
- signing plan and implemented signing where release infrastructure permits;
- reproducible-build comparison or documented deterministic limitations;
- atomic update/rollback instructions;
- no silent automatic update;
- public security policy, governance, maintainer, and contribution rules;
- complete installation, removal, rollback, operation, and troubleshooting documentation;
- persistent GitHub Release publication for `v<VERSION>` under the [BL-364 distribution target](#accepted-distribution-target-for-all-releases): exactly four original verified platform archives plus shared SHA256SUMS, canonical changelog narrative and complete verification with required temporary evidence within regular Actions retention; transient Actions artifacts alone do not satisfy public distribution.

## Accepted work outside the Version 1.0 target

The following work is accepted and release-unassigned. It can be scheduled in
any release when priority, prerequisites and applicable decisions allow it.

### User isolation and persistent user hosting

- per-user worker implementation for Variant B;
- Linux `systemd --user` hosting;
- Windows per-user background host;
- conditional read/not-modified optimization.

### Optional accelerators and expanded controls

- ripgrep adapter;
- persistent local search index;
- deprecated MCP Roots compatibility for a demonstrated supported `2025-11-25` client need;
- external PID control;
- process input writing;
- interactive shell support;
- privacy-sensitive network information;
- vendor-neutral local cloud/placeholder semantics, filesystem watch, and bounded archives (`BL-345`, `BL-347`–`BL-348`);
- allowlisted OS-settings reads and scoped path compression (`BL-349` and `BL-351`);
- optional portable skill content and explicit native management (`BL-350`),
  embedded in the existing binary distribution, with any Skills over MCP
  activation owned separately by `BL-398`.

Candidate tool names and core/adapter boundaries are recorded in the [future tool and adapter plan](tool-adapters.md).

### Provider and community ecosystem

- external FlashGate provider contract;
- provider identifiers, metadata, runtime, classification, signing, distribution, and support policy;
- provider-specific security enforcement and documentation;
- Code of Conduct before broader community governance requires it.

### Separate future architecture decisions

The following remain outside the accepted local Version 1.0 architecture and require separate ADRs and threat models:

- remote TCP/HTTP access (BL-370; requires its own ADR/threat model, real HTTP MCP conformance, per-revision transport activation gates and separate authorization);
- cloud-hosted FlashGate;
- automatic privilege elevation;
- independently released portable and service products;
- interpreter-based core adapters;
- arbitrary script or workflow languages;
- unrestricted plugin loading.

[BL-373](implementation-contract.md#bl-373-authorized-mcp-configuration-management)
owns authorized configuration management through native CLI and supported
MCP clients. Version 1.0
configuration uses the [role-selected file contract](../adr/runtime-modes.md#configuration-contract),
BL-374 protection, and explicit CLI and installation paths. BL-373 adds no
Version 1.0 prerequisite.

## Release-unassigned human-readable release quality reporting

BL-369 is a separate accepted Planned reporting capability, not an implicit
Version 1.0 or prerelease gate. It will reuse existing candidate/CI/MCP
conformance/security/SBOM/advisory/provenance/artifact/performance evidence to
generate a human-readable Markdown and GitHub Actions Job Summary with clear
pass/fail/warning/not-run/unverified facts and evidence links. After confirmed
publication, separately authorized Git publication may retain a public
version-specific report. It creates no new release asset, modifies no frozen
candidate or canonical CHANGELOG notes, and does not reinterpret informational
BL-366 findings as blocking. Availability and release-gate adoption require
separate future implementation/authorization decisions.

## Version 1.0 release gate

Before any regular release or prerelease freeze, complete the
[pre-release consistency audit](../build-metadata.md#pre-release-consistency-audit)
and resolve findings that affect the intended release scope.

The protocol-boundary, filesystem-integrity, sampling, CLI diagnostics,
direct resource, restrictive-selection and Registry-preparation work in
BL-377–BL-383 carries no assigned release or sprint. The BL-385 native JSON
convergence owner is also release-unassigned. This planning does not
alter existing activation or release prerequisites. Registry metadata and
MCPB preparation preserve BL-364's five-asset distribution contract. A
packaging decision or Registry publication has its own authorization.

BL-383 evaluates MCPB as client-specific packaging with a native binary and
shared BL-395 provisioning. MCP Registry metadata describes verifiable
distribution identity. Conventional archives retain their BL-364 layout and
verification. Require complete manifest, version, platform, artifact and
client compatibility evidence for evaluated bundles before making a
support claim. Publishing an MCPB, changing the public asset count, or
publishing to the Registry requires a separate product and release decision.

`BL-263` must verify at minimum:

Verify the [BL-387 public identifier contract](implementation-contract.md#bl-387-public-identifier-contract)
and manual configuration and client migration before stable Version 1.0.
BL-387 is pre-1.0 work without an assigned sprint or specific release.

Bind every enabled tool, transport and backend with applicable read,
disclosure or mutation effects to passing direct or indirect
[protection evidence](../testing.md#configuration-protection-acceptance)
and its canonical owner. Reconcile security, operator guidance, and release
traceability with the shipped behavior.

Consume BL-384's shared native CI and exact-candidate evidence and apply the
platform promotion criteria to each platform for which Stable is claimed.
BL-369 reporting and BL-367 attestations retain their release-unassigned
status and separate evidence contracts.

1. the retained Version 1.0 product and compatibility target in this document is delivered. Record the tasks required to meet that target and require `Completed` or an explicit approved waiver for each. [Architecture traceability](architecture-traceability.md) must have no ownerless requirement or unresolved Version 1.0 retrofit except an explicitly approved waiver. A sprint assignment alone does not determine milestone acceptance;
2. release-unassigned owners have no Version 1.0 release-blocking obligation unless an explicit scope decision adds them to the target;
3. direct STDIO remains functional without administrative installation.
   Verify clean installation under isolated native user contexts from each
   actually built supported archive. Check the versioned template, valid initial
   configuration, isolated default root, effective filesystem read and write
   rights, real MCP initialize and admitted tools, and representative allowed
   and denied calls. Reject implicit access to protected and foreign resources.
   Bind acceptance to the BL-395 contract, exact archive identities and each
   setup route that is delivered or documented as supported. BL-373/383/388/396/397
   do not become general Version 1.0 prerequisites;
4. system service mode implements Variant A only and rejects unsupported Variant B configuration safely;
5. in-process impersonation does not exist;
6. supported MCP revisions and extensions are explicitly documented and tested;
7. performance, payload, token, memory, CPU, concurrency, and security budgets pass;
8. release artifacts and service assets are reproducible, traceable, and rollback-capable;
9. the stable Version 1.0 release publishes persistent GitHub Release `v<VERSION>` under the accepted BL-364 five-asset layout, with shared SHA256SUMS, actual provider-digest/download/original-checksum parity, canonical CHANGELOG narrative and complete verification with required temporary evidence within regular Actions retention; reuse BL-363 safe publication and require BL-364 acceptance, including v0.3.0 normalization, without treating prerelease success as passage of this stable gate;
10. user, administrator, security, and developer documentation matches the released implementation;
11. breaking-change, compatibility, deprecation, and migration policy is published for post-1.0 releases.
12. BL-263 verifies the [public security policy](../../SECURITY.md#release-policy)
    against the exact release candidate and intended stable publication. Check
    policy completeness, the private reporting channel, the supported-release
    rules, disclosure responsibility and operational evidence. Missing, invalid,
    contradictory or unconfirmed required evidence blocks stable publication.
    Apply the policy requirements to every regular release, including pre-1.0.
    Static document checks provide only local evidence.

## Related documents

- [Authoritative backlog](../../BACKLOG.md)
- [Roadmap](../roadmap.md)
- [Architecture](../architecture.md)
- [Security model](../security.md)
- [Efficiency improvement plan](efficiency.md)
- [Execution identity backends](../execution-identity-backends.md)
- [Native runtime and service plan](runtime-modes.md)
- [ADR-015: Hybrid service execution identity](../adr/execution-identity.md)

## Supply-chain consumer boundary

BL-262 supplies [unsigned source inventory, provenance and rollback evidence](../artifact-verification.md#native-supply-chain-evidence)
through the existing candidate infrastructure. BL-363 must consume the complete
externally anchored bundle within its 14-day Actions retention or from an
explicitly bound local copy, without generating a parallel authority or mutating
verified bytes. Productive signing, installation and deployment/service rollback
remain separate decisions. Local pointer operations do not prove an atomic
whole-deployment switch. BL-262's technical delivery, platform validation and
terminal independent review were accepted with documented historical residuals,
and PR #306 was merged. Formal backlog status reconciliation is prepared in
this documentation change; BL-255 remains completed historical work.
