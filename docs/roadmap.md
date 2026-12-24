# FlashGate MCP Roadmap

This roadmap describes capability direction and release boundaries. The
[backlog](../BACKLOG.md) owns task scope, status and acceptance.

## Current direction

FlashGate MCP is the binding project name. The current implementation is a native Go filesystem MCP over STDIO. Version 1.0 expands that core into a bounded local host-operation platform while preserving low startup latency, low RAM/CPU use, compact tool catalogs, and no interpreter runtime.

![Direct STDIO and filesystem tools are available. Version 1.0 adds planned host operations and local service modes. Remote transport is separately gated after Version 1.0.](../assets/diagrams/roadmap.svg)

## Version 1.0 capability direction

Version 1.0 expands the confined native filesystem and exact-protocol foundations.
The product target adds bounded search, Operations/Jobs, managed and typed
execution, scoped system information and local services. Technical prerequisites
and qualified activation evidence are defined by the owners and architecture
traceability. Earlier releases use the [public release strategy](planning/release-scope.md#public-release-strategy).

BL-223 delivers the common CLI and explicit direct STDIO ahead of managed
mode activation. Full BL-395 portable provisioning is required for stable Version 1.0. The
[duration input migration](planning/implementation-contract.md#bl-399-unified-duration-input)
is a separate release-unassigned requirement.

<a id="spr-048-quality-and-version-prerequisites"></a>

### Quality and version prerequisites

The completed `BL-260 -> BL-245 -> BL-203` chain established production-server
coverage and canonical product versioning. Completed BL-372 assigns versions
during release preparation. BL-255 completed hosted Windows/Linux x64/ARM64
candidate validation, independent review, and exact-byte local promotion in
PR #303 on 2026-10-11, using the
[x64-hosted workflow coverage](build-metadata.md#continuous-validation).
BL-262 established the supply-chain evidence foundation.
BL-363 implemented persistent public GitHub prereleases of those verified
bytes through a separate publication boundary. BL-364 established five-asset
distribution. The same publisher supports [explicit regular release approval](planning/release-scope.md#public-release-strategy)
and publishes the verified assets directly. BL-263 retains the separate Version
1.0 gate and publication.

[BL-384](planning/implementation-contract.md#bl-384-native-arm64-ci-and-release-validation)
implements native ARM64 qualification after BL-331. It provides shared native CI and release
validation before BL-242 and BL-263.

<a id="mcp-revision-migration-sequence-spr-048-and-spr-053"></a>

### MCP revision migration

The [protocol matrix](mcp-protocol-matrix.json) records the current direct STDIO
scope. The [activation gates](protocol.md) govern additional support claims.

1. **BL-207 — completed revision matrix and dispatch contract:** the exact revision matrix and dispatch invariants are defined while production continues to advertise only enabled support.
2. **BL-208 — stateless adapter foundation:** the original candidate supplied per-request metadata, `server/discover`, and revision-specific errors, results, freshness fields and extension negotiation.
3. **Completed BL-204 / BL-212 / BL-257 and BL-371:** the conformance, JSON Schema 2020-12, and CI baselines are in place. BL-371 independently closed the `2025-11-25` MCP `ping` gap.
4. **BL-219 / BL-256:** the completed package established both direct STDIO revisions for the effective read and write compositions on Windows and Linux AMD64, with content fingerprints, private freshness and catalog and entry budgets. BL-384 extends native qualification to Windows and Linux ARM64.
5. **BL-209 / BL-211:** the adapter uses the synchronous dispatch contract and defines strategy selection for the final Tasks extension. BL-210 owns qualified Tasks execution and the polling baseline. BL-400 owns the later notification analysis.

Prepared Mobile PRs #60, #69 and #149 serve as inputs to those tasks.
Integration requires separate approval.

Version 1.0 implements service execution Variant A. Variant B's backend boundary and threat model are included so later user workers do not require public tool or domain redesign. Shared-process impersonation is excluded.

<a id="remaining-executable-lane"></a>

### Available foundations and technical dependencies

BL-213, BL-214, BL-205, BL-215, and BL-220 supplied result
contracts, wire metrics, response-size regressions, catalog budgets, and the
native-adapter and no-interpreter policy. Later owners reuse those contracts.

The delivered foundations include configuration, named roots, profiles,
root policies, BL-236 context, BL-159 authorization, BL-110 effective catalog,
BL-166 audit and correlation, and BL-239 state binding. The remaining validation,
catalog, and protocol owners follow their respective hard predecessors.
BL-084–BL-089 build the Operations lifecycle and BL-090 supplies the shared result
store before dependent Operations work, BL-218 resource handoff, and conditional
BL-210 Tasks mapping. BL-258 enforces payload and resource efficiency after
BL-214 and BL-218 on the completed BL-213 contract.

Later domains consume the applicable foundation contracts. BL-305/306/315 apply
at every owner closure. BL-367, BL-368, and BL-369 remain independent of the
release sequence. See the [open tasks](../BACKLOG.md#open-task-catalog)
and [architecture traceability](planning/architecture-traceability.md) for
hard prerequisites and retrofit targets.

## Version 1.0 release boundary

Version 1.0 requires:

- native Windows/Linux artifacts with no interpreter runtime;
- direct STDIO for non-admin use;
- optional local system service using the same binary;
- safe read-only default when no higher-risk profile is selected;
- bounded filesystem/search/process/execution/system domains;
- typed command definitions without a general shell;
- single-transmission payload contracts and large-result handles;
- per-principal quotas and fair service scheduling;
- supported MCP protocol/extension matrix with revision-specific `2025-11-25` and final `2026-07-28` adapter tests, plus schema compatibility tests;
- direct/proxy/service and cross-project efficiency benchmarks;
- checksums, SBOM, provenance, signing plan, rollback, and complete documentation.

See [Version 1.0 Scope and Release Boundary](planning/release-scope.md).

## Release-unassigned direction

Accepted release-unassigned work includes:

- per-user worker execution backend;
- Linux user service and Windows per-user persistent host;
- authorized configuration management through native CLI and MCP clients (BL-373);
- detailed effective reporting and opt-in client registration (BL-396 and BL-397),
  which qualify their own delivery separately from required BL-395 provisioning;
- conditional read/not-modified optimization;
- optional ripgrep adapter and search index;
- deprecated MCP Roots compatibility only for a demonstrated supported `2025-11-25` client need;
- external PID control, process input, and interactive-shell decision gates;
- restricted network information;
- external FlashGate provider/community ecosystem;
- local cloud/placeholder semantics, filesystem watch, and archives (`BL-345`, `BL-347`–`BL-348`);
- allowlisted OS-settings reads and scoped path compression (`BL-349` and `BL-351`);
- optional portable agent guidance with offline local management (`BL-350`)
  and separately qualified Skills over MCP delivery (`BL-398`).

The [future tool and adapter plan](planning/tool-adapters.md) records planned
names, ownership, risk, execution form, platform and milestone. Each
implementation owner updates the inventory and validates its own
[catalog and entry budgets](planning/implementation-contract.md#bl-215-catalog-and-entry-budget-binding)
within the existing release placement.

Maintainers select work according to product priority, technical prerequisites and acceptance gates. Changes to the Version 1.0 product target require an explicit planning decision and corresponding risk, resource and documentation review.

## Architectural anchors

- [Architecture](architecture.md)
- [Security model](security.md)
- [Efficiency improvement plan](planning/efficiency.md)
- [Execution identity backends](execution-identity-backends.md)
- [Native runtime and service plan](planning/runtime-modes.md)
- [Authoritative backlog](../BACKLOG.md)
