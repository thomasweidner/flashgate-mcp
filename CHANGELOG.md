# Changelog

All notable changes to this project will be documented in this file.

The format follows the spirit of [Keep a Changelog](https://keepachangelog.com/).
Notable development changes accumulate under Unreleased. Release preparation
assigns the product version and adds its dated notes in the same freeze commit.
Historical undated sections record prior repository versions. A date records
the intended release date. Publication evidence is separate.

## [Unreleased]

- Require release audit and readiness evidence for the applicable publication
  gates, and complete releases only after public asset and documentation checks.
- Support MCP `2026-07-28` alongside `2025-11-25` for direct STDIO on Windows
  and Linux AMD64 and ARM64.
- Enforce complete catalog and instruction budgets for effective profiles and
  advertise private 24-hour freshness for qualified modern discovery results.
- Pin CI and release workflow dependencies to reviewed identities and validate
  their toolchains, offline TDQS lock and job permissions.
- Bound native coverage measurement and reporting separately, and resume
  interrupted reporting from a verified measurement.

### Validation

- Add native Windows and Linux ARM64 CI alongside the AMD64 lanes. Verify the
  original candidate archives on matching native hosts before release acceptance.

## [0.5.0] - 2026-12-23

The planned release date is 2026-12-23 (Europe/Vienna).

### Availability

- Production supports MCP `2025-11-25` over direct local STDIO. MCP
  `2026-07-28` remains disabled. Service, proxy and auto modes remain
  unavailable.
- The default read profile exposes five tools. Explicitly authorized write
  profiles can expose up to ten tools, subject to effective grants, root
  access and exclusions.
- Windows and Linux x64 are Stable. Windows and Linux ARM64 are Preview.
  The four platform archives are unsigned and share one `SHA256SUMS` file.

### Added

- Embed one portable FlashGate agent skill with an optional offline CLI for
  status, installation, updates, export and removal of managed installations.

- Return profile-specific server instructions in MCP `2025-11-25` initialization.
  The instructions follow the effective catalog and its operation exclusions.

- Add optional profile exclusions for whole tools and special operations
  such as overwrite and recursive deletion. Discovery and execution use
  the same restrictions.

- Add `flashgate-mcp check` for local readiness and `check --active files`
  for explicitly selected filesystem probes. Text and JSON report observed
  write, verification, cleanup and poststate under the configured root
  policies and native execution identity.

### Breaking Changes

- Apply the typed process exit contract to startup, diagnostics and offline
  skill management. Configuration admission failures now return 6.
  Recognized unavailable operations return 3. See the [CLI migration guide](docs/migration.md#cli-and-duration-compatibility).

- Adopt consistent TOML names for root and profile references, capability lists, exclusions, link and file-type policies, process working-directory selection, and the logging target. MCP uses `max_bytes`, `is_dir`, `follow_symbolic_links`, and `allow_files_without_extension`. Follow the [manual cutover and rollback guide](docs/migration.md#public-identifier-cutover) when upgrading an existing installation or client.

### Changed

- Accept explicit `--mode stdio` through the same entry as the existing
  no-argument launch.

- Bind the published benchmark inventory and backlog acceptance to executable
  workflow, conformance and wire sources, with doccheck drift checks for
  current coverage and separately validated historical evidence.

- Qualify benchmark startup, catalogs and deterministic workflow results against independent fixtures before aggregating V2 measurements. Retain the historical V1 benchmark baselines and contracts.
- Bind V2.1 benchmark timings and resource summaries to each observed process.
  Measure startup through the complete response frame and label incomplete
  resource series as diagnostic.
- Use lighter metadata observations for ordinary Windows link-walk
  components and prepare the lexical portion of protected-root resolution.
- Run Product CI and Metadata Regression for canonical patch-maintenance
  branches and validate the same exact PR integration evidence.

- Refresh public documentation with direct release downloads, built-in Windows and Linux verification and extraction, local STDIO client examples, and diagrams for current behavior and planned architecture.
- Support explicitly authorized regular releases before Version 1.0 through the existing verified publisher. Retain the separate prerelease channel, five-asset delivery and one-shot readback gates.
- Consolidate planning in the backlog, remove obsolete active sprint planning,
  and preserve the separate Version 1.0 release requirements.
- Clarify all ten MCP tool definitions and validate both exposed catalogs with the official offline TDQS 1.2 lint.
- Use change-aware local validation and split hosted product checks by purpose.
  Release freezes continue to require the full native candidate matrix.

### Fixed

- Report `invalid_profile` from the passive `flashgate-mcp check` when
  STDIO startup would reject the effective profile or tool catalog (#418).
- Reduce repeated Windows directory-entry path resolution while preserving
  native identity checks and complete listing results.
- Route the v0.4.0 quickstart to its matching configuration and tool
  arguments. Correct current catalog documentation and clarify the
  planned Auto fallback and pre-release audit requirements.
- Bind release archive leak reports to the exact archive and checksum bytes
  through candidate verification, evidence transfer, and publication.

## [0.4.0] - 2026-12-03

### Added

- Discover authorized named roots with `list_roots` and `get_root_info`. The tools return effective uses, optional titles, and selected public policy fields. The default read profile includes both discovery tools and three filesystem read tools.
- Configure built-in or custom capability profiles, a risk ceiling, reusable named policies, and per-root access, size limits, file types, exclusions, and link behavior. Exclusions apply to each applicable root and filter listings and affected mutation paths.
- Record direct STDIO operations in a protected, bounded local JSONL audit store by default. Instances for the same configured server share rotation and retention limits. Trusted configuration can require durable intent before specified operations.
- Respond to `ping` on MCP `2025-11-25` over STDIO. The advertised matrix contains that revision. The compiled `2026-07-28` adapter remains disabled in production.

### Changed

- Compute the effective tool catalog from the admitted profile, risk policy, and execution context. The built-in write profile can expose all ten tools. Each operation still needs its required capabilities and access under every operand's root policy.
- Route filesystem calls through a process-derived execution identity, central authorization, native filesystem guards, and result admission. Internal retained-state binding records origin and checks current authorization for later effects or disclosure. Public filesystem calls complete inline.
- Return typed MCP result variants. `read_file` puts text in `content[0].text` and its byte count in `structuredContent.size`. `list_directory` returns entries once in `structuredContent.entries`. Policy-filtered entries count toward the listing limit. Read operations reject invalid UTF-8 and reads whose completion cannot be proved within the scan limit.
- Document the verified download, extraction, and client setup for Windows and Linux. Both x64 targets are Stable platforms. Both ARM64 targets are Preview with x64-hosted cross-build and static verification. The planned GitHub prerelease distribution is four platform archives and shared `SHA256SUMS`.

### Fixed

- Require a complete bounded same-root copy and checked finalization for copy and write. Mutation errors and audit records carry the observed effect, including partial or uncertain outcomes when applicable. `result_unavailable` can follow a completed effect. Consult [machine-readable tool errors](docs/tools.md#machine-readable-tool-errors) before deciding whether to retry.
- Keep protected audit artifacts out of directory results and protect aliases even when the requested operand is absent. Windows can still use supported relative links when audit storage is active.

### Security

- Enforce strict bounded JSON, complete STDIO frames, and bounds on complete result and error frames. Normal tool requests become eligible after `initialize` succeeds and the client sends `notifications/initialized`.
- Protect the selected TOML configuration and its aliases from ordinary filesystem reads, copies, and mutations. Per-root link handling binds native identities. Linux uses `openat2`; Windows uses root- and parent-relative opens with reparse checks. The public [security policy](SECURITY.md) documents supported versions, private reporting, and coordinated disclosure.
- Extend executable coverage for the effective catalog, direct authorization, per-root policy, protected audit paths, and annotation-independent authorization. Catalog descriptions and MCP annotations convey discovery metadata.

### Breaking Changes

- Replace `MCP_*` runtime environment settings with a trusted TOML file at the user default or an absolute path passed with `--config`. Use `[files.<id>]`, `[profiles.<id>]`, and `files.default_id`. The old `[filesystem]` table and intermediate nested TOML tables are retired.
- Startup defaults to the `read` profile. A mutation requires a writable profile, the required grants, and explicit root access such as `files.write`. Remove `files.read_only` and use full capability IDs in access lists. Configure `follow_symlinks` on a named policy or root. The default is `false`.
- Use the documented `_size` keys for resource settings. `max_write_size` bounds both writes and copies. The old byte keys and `max_copy_bytes` are retired.
- Pass an explicit root ID and relative path for every filesystem operand. Copy and move require matching source and target root IDs. Use `.` explicitly when listing a root. Update clients for the typed result locations and complete the STDIO startup handshake before calling tools.
- Review the [configuration, client migration, and rollback guide](docs/migration.md) before upgrading. Keep the prior verified executable and the matching client configuration and settings together for rollback.

### Contributor validation and release tooling

- Check native MCP revision and profile conformance, JSON Schema Draft 2020-12 parity, complete response sizes, catalog and initialization budgets, and the native adapter's no-interpreter contract. The official HTTP conformance suite remains unexecuted.
- Compose and resume local validation using bound platform evidence. Hosted workflows check the four target builds and metadata. The release tooling verifies the frozen version, notes, source and archive identities and preserves verified bytes through publication. It generates an internal unsigned SPDX inventory and artifact provenance. Dependency assessment is informative under the existing policy.

## [0.3.0] - 2026-10-23

### Public prerelease scope

- The local STDIO server supports MCP `2025-11-25` with the eight existing filesystem tools: `list_directory`, `read_file`, `get_path_info`, `write_file`, `create_directory`, `delete_path`, `copy_path`, and `move_path`. Access remains subject to the configured root, path restrictions, read-only mode, and hard resource limits.
- The existing release-artifact formats target Windows and Linux x64/ARM64. Search, managed processes, system-service operation, and public activation of MCP `2026-07-28` are not part of this prerelease.

### Added

- Implemented an internal MCP `2026-07-28` stateless adapter candidate with per-request metadata validation, `server/discover`, revision-specific errors and results, and conservative private cache hints. The existing `2025-11-25` initialization path remains the production default. The new path is not publicly enabled or advertised; activation awaits BL-204, BL-212, and BL-219.

## [0.2.0]

### Changed

- Expected registered filesystem-tool failures now return MCP `isError:true` with compact `category`/`message` text JSON and no `structuredContent`. Request errors and unavailable tools remain JSON-RPC; unexpected failures use generic Internal error. Success output schemas and results are unchanged.

## [0.1.0]

### Added

- Established root `VERSION` as the sole editable product SemVer source (`0.1.0` seed), with exact release-tag parity and generated notes audited from this changelog. This entry does not mark `0.1.0` as released.
- Added explicit MCP `2025-11-25` discovery annotations for all eight filesystem tools. The exact annotation matrix includes explicit `false` members; annotations do not grant authorization or change server-side checks.
- Added task-bound scratch routing for PowerShell and Python validation producers, with explicit working roots, fail-closed path validation, and portable Windows/Linux checks.
- Added deterministic Windows and Linux shell-script validation, including PowerShell parsing, Bash syntax, encoding, line-ending, bounded-process, and cleanup checks.
- Added canonical build identity, embedded build manifests, Windows resources, Linux build metadata, and deterministic Windows ZIP and Linux TAR.GZ release artifacts for x64 and ARM64. Release validation checks contents, hashes, reproducibility, and host/credential leakage.
- Added Go coverage reports and separate Windows/Linux coverage gates, plus resource, latency, payload, catalog, and token-efficiency benchmarks.
- Added MCP `CallToolResult` wrapping and `structuredContent` for successful filesystem tool results, with runtime `outputSchema` for all eight tools.
- Added strict startup root validation and a read-only activation/rollback guide for local STDIO clients.
- Established a public, self-contained repository boundary for build, test, release, contribution, and product documentation.

### Changed

- Switched coverage to the deterministic production-server package graph and raised the separate Windows/Linux hard gates to 90.0%, with an exact unrounded threshold check and package inventories.
- Converged public documentation and the documentation gate around current filesystem capabilities, Version 1.0 targets, portable contributor guidance, and durable repository-boundary checks.
- Kept the current MCP runtime at `2025-11-25`; Version 1.0 planning targets a separate `2026-07-28` path without advertising it before implementation and compatibility tests.
- Maintained the eight-tool filesystem baseline: `list_directory`, `read_file`, `get_path_info`, `write_file`, `create_directory`, `delete_path`, `copy_path`, and `move_path`.
- Clarified the Version 1.0 boundary: `Planned` tasks are required for the initial stable release, while `Later` tasks are accepted post-Version-1.0 work.
- Kept source and build tooling in the public checkout without requiring a private development control plane.

### Planning

- Planned reusable content identities under BL-048 as non-authorizing evidence, Version 1.0 `compare_paths`/`verify_paths` under BL-346, and post-Version-1.0 conditional retrieval and optional transparent caches under BL-217.
- Planned Version 1.0 named-root discovery, command discovery, bounded search, managed processes, typed command execution, system information, safe capability profiles, payload-efficient results, and service-account-root operation.
- Documented future Platform Adapter and Native Tool Adapter boundaries, cloud/placeholder storage behavior, transparent path compression/encryption, content compression, extended metadata, and one optional portable FlashGate agent skill.
- Kept cloud/placeholder storage, conditional retrieval, transparent path compression/encryption, and the portable agent skill post-Version-1.0.
- Planned one canonical product-version source under BL-245 so feature merges carry their SemVer change in the same product change; documented post-merge closure of superseded PRs and safe obsolete-branch cleanup without deleting historical merged PR records.
- Moved BL-260 and BL-245 from the final release-gate sprint to the start of SPR-048 and bound the prerequisite order `BL-260 -> BL-245 -> BL-203`, so product-code coverage and canonical versioning are established before further functional implementation.

### Fixed

- Corrected successful tool responses to use MCP `CallToolResult` after strict clients rejected unwrapped domain objects.
- Improved root confinement, traversal and reparse handling, JSON-RPC validation, hard limits, redacted diagnostics, and read-only tool registration.
- Corrected coverage summary status on failed thresholds and kept benchmark soft-budget messages out of general warnings.

### Security

- Startup rejects missing, relative, nonexistent, or disallowed roots before tool registration; development use of the current directory requires explicit opt-in.
- Filesystem access remains root-confined, with hidden, UNC, symlink, junction, and reparse policies enforced server-side. Standard output remains reserved for JSON-RPC.
