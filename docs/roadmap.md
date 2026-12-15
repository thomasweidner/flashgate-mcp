# FlashGate MCP Roadmap

This roadmap describes capability sequence and release boundaries. The
[backlog](../BACKLOG.md) owns implementation work, status, and milestones.

## Current direction

FlashGate MCP is the binding project name. The current implementation is a native Go filesystem MCP over STDIO. Version 1.0 expands that core into a bounded local host-operation platform while preserving low startup latency, low RAM/CPU use, compact tool catalogs, and no interpreter runtime.

![Direct STDIO and filesystem tools are available. Version 1.0 adds planned host operations and local service modes. Remote transport is separately gated after Version 1.0.](../assets/diagrams/roadmap.svg)

## Version 1.0 sequence

This sequence retains the planned Version 1.0 product target. Sprint placement
can change independently of milestone scope. Earlier regular releases use the
[public release strategy](planning/release-scope.md#public-release-strategy).

| Phase | Sprint IDs | Direction |
|---|---|---|
| Architecture and identity | `SPR-041` | FlashGate identity, ADR baseline, authoritative backlog consolidation |
| Technical transition | `SPR-042`–`SPR-044` | Technical rename, pre-1.0 filesystem contract cleanup, read-only client preparation |
| Release and contract definitions | `SPR-045`–`SPR-048` | Coverage/version baseline, exact-byte local candidate promotion, supply-chain foundation, persistent public pre-1.0 GitHub prereleases, MCP conformance/schema, payload classes and metrics, catalog budgets and native/no-interpreter policy |
| Core policy and effective MCP contracts | `SPR-053` | Named roots, safe-default profiles/capabilities, backend-neutral context, central authorization, effective catalog, audit/correlation, state binding, fingerprints, instructions and catalog CI |
| Operations, Jobs and dependent MCP gates | `SPR-049` | Generic bounded lifecycle and one result store, then conditional Tasks mapping, resource handoff and payload/resource CI |
| Filesystem and search | `SPR-050`–`SPR-052` | Efficient inspection, hashes/content identities, bounded file/tree compare and expected-state verification, MIME/binary/large-result handling, safe edits/plans, bounded search built on final root/profile/backend contracts |
| Process and execution | `SPR-054`–`SPR-057` | Threat models, observation, managed processes, typed allowlisted commands, OS isolation, cursor output |
| System information | `SPR-058` | Scoped and redacted host information |
| Service architecture | `SPR-059` | Native CLI and typed exit contract, multi-mode/IPC, lifecycle ownership, Variant A design, Variant B interfaces, and reuse of the SPR-053 execution-context and audit contracts |
| Native system services | `SPR-060` | Named Pipe/Unix socket, proxy/auto, Windows SCM, Linux systemd, service-account root backend |
| Version 1.0 release gate | `SPR-061` | Multi-client/security validation, CI, cross-project benchmarks, verification and consumption of BL-262 supply-chain evidence, governance, documentation, packaging and rollback checks |

BL-223 delivers the common CLI and explicit direct STDIO ahead of managed
mode activation. BL-395 provisions portable STDIO independently. The
[duration input migration](planning/implementation-contract.md#bl-399-unified-duration-input)
is a separate release-unassigned requirement.

<a id="spr-048-quality-and-version-prerequisites"></a>

### Quality and version prerequisites

Sprint: SPR-048.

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
is the next ARM64 work in SPR-048. It provides shared native CI and release
validation before BL-242 and BL-263.

<a id="mcp-revision-migration-sequence-spr-048-and-spr-053"></a>

### MCP revision migration

The migration spans SPR-048 and SPR-053. The [protocol activation
gates](protocol.md) govern when production can advertise `2026-07-28`.

1. **BL-207 — completed revision matrix and dispatch contract:** the exact revision matrix and dispatch invariants are defined while production continues to advertise only enabled support.
2. **BL-208 — completed `2026-07-28` stateless candidate path:** per-request metadata, `server/discover`, unsupported-version/result/cache semantics, and exact extension negotiation are implemented behind the production policy without weakening the `2025-11-25` path.
3. **Completed BL-204 / BL-212 / BL-257 and BL-371:** the conformance, JSON Schema 2020-12, and CI baselines are in place. BL-371 independently closed the `2025-11-25` MCP `ping` gap.
4. **BL-219 in SPR-053:** implement fingerprints and safe cache scope after the effective catalog and state-binding contracts. Only then may the support matrix advertise `2026-07-28`.
5. **BL-209 / BL-211, then conditional BL-210 in SPR-049:** decide final Tasks support after BL-219, define the bounded fallback, and map eligible Operations/Jobs only if selected and the shared result store is in place.

Prepared Mobile PRs #60, #69 and #149 serve as inputs to those tasks.
Integration requires separate approval.

Version 1.0 implements service execution Variant A. Variant B's backend boundary and threat model are included so later user workers do not require public tool or domain redesign. Shared-process impersonation is excluded.

<a id="remaining-executable-lane"></a>

### Remaining implementation sequence

In SPR-048, BL-213, BL-214, BL-205, BL-215, and BL-220 supplied result
contracts, wire metrics, response-size regressions, catalog budgets, and the
native-adapter and no-interpreter policy. Later owners reuse those contracts.

The completed SPR-053 foundations include configuration, named roots, profiles,
root policies, BL-236 context, BL-159 authorization, BL-110 effective catalog,
BL-166 audit and correlation, and BL-239 state binding. The remaining validation,
catalog, and protocol owners follow their respective hard predecessors.
SPR-049 builds BL-084–BL-089 Operations lifecycle and the BL-090 shared result
store before dependent Operations work, BL-218 resource handoff, and conditional
BL-210 Tasks mapping. BL-258 enforces payload and resource efficiency after
BL-214 and BL-218 on the completed BL-213 contract.

Later domains consume the applicable foundation contracts. BL-305/306/315 apply
at every owner closure. BL-367, BL-368, and BL-369 remain independent of the
release sequence. See the [backlog sequence](../BACKLOG.md#sprint-sequence-and-status)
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
- safe native first-run provisioning, detailed effective reporting and
  opt-in client registration (BL-395–BL-397), with their
  [operational acceptance](planning/release-scope.md#version-10-release-gate);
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

Any of this work can enter a sprint or release when its product priority, technical prerequisites and acceptance gates allow it. Changes to the Version 1.0 product target require an explicit planning decision and corresponding risk, resource and documentation review.

## Architectural anchors

- [Architecture](architecture.md)
- [Security model](security.md)
- [Efficiency improvement plan](planning/efficiency.md)
- [Execution identity backends](execution-identity-backends.md)
- [Native runtime and service plan](planning/runtime-modes.md)
- [Authoritative backlog](../BACKLOG.md)
