# File and product metadata decisions

## Purpose

This document defines the durable product, architecture, and implementation
decisions for FlashGate MCP file and product metadata on Windows and Linux.
It is separate from the implementation backlog and remains product
documentation after the feature is completed.

<!-- FP-DECISION-PRODUCT-IDENTITY:BEGIN -->
## DEC-FP-001 - Publisher, copyright, and application icon

**Status:** Accepted
**Date:** 2026-07-21

### Decision

| Property | Required value |
|---|---|
| Publisher / `CompanyName` | `Thomas Weidner` |
| Copyright holder | `Thomas Weidner` |
| Application icon | Font Awesome `bolt-lightning` |
| Font Awesome style | Classic Solid |
| Icon usage | Windows application icon and other technically suitable release presentations |

### Copyright format

Release builds use this base format:

```text
Copyright © <year> Thomas Weidner
```

The year or year range is derived from reproducible source or release time,
not from the local build clock. DEC-FP-002 and DEC-FP-003 define the time-source
and build implementation rules.

### Icon source and processing

- Use the Font Awesome `bolt-lightning` icon in the Classic Solid style.
- Pin the Font Awesome version before adding the source asset.
- Use a version-pinned vector source.
- Do not include font files in the repository or release artifacts.
- Convert the vector image deterministically to the required Windows ICO sizes.
- Document the source, version, license, and any required attribution.
- Normal and reproducible builds must not require network access to generate the icon.

### Exclusions

This decision does not introduce Authenticode signing, trademark registration,
a change to the MCP implementation name, a change to the binary name, or a
change to the software license.

### Backlog ownership

Primary owner: `BL-246`.
<!-- FP-DECISION-PRODUCT-IDENTITY:END -->

<!-- FP-DECISION-IDENTITY-VERSION:BEGIN -->
## DEC-FP-002 - Product identity, versioning, and reproducible build time

**Status:** Accepted
**Date:** 2026-07-21

### Product identity

| Property | Required value |
|---|---|
| Product name | `FlashGate MCP` |
| Binary name | `flashgate-mcp` |
| Windows original filename | `flashgate-mcp.exe` |
| Internal name | `flashgate-mcp` |
| MCP implementation name | `flashgate` |
| File description | `FlashGate MCP Server` |
| Publisher | `Thomas Weidner` |
| Copyright holder | `Thomas Weidner` |
| License | `GNU General Public License v3.0` |
| Project URL | `https://github.com/thomasweidner/flashgate-mcp` |
| Comments | `Native Model Context Protocol server for controlled local system access.` |
| Windows resource language | English - United States (`0x0409`) |
| Windows character set | Unicode (`1200`) |

This feature does not change the MCP implementation name `flashgate` or the
binary name `flashgate-mcp`.

### Canonical version source

- Root `VERSION` is the only editable canonical product-version source in the repository. It contains exactly one SemVer value without a leading `v`.
- Release tags use `v<VERSION>` and must point to the exact commit being built. Tags establish parity; they do not supply the product version.
- Ordinary `0.x.y` versions retain the same VERSION, `v<VERSION>` tag and archive version in both publication channels. Select regular or prerelease explicitly. A version with a SemVer prerelease identifier can only be published as a prerelease. Platform maturity remains independently established.
- A SemVer prerelease suffix is allowed only for an intentionally separate candidate version, for example VERSION `0.4.0-rc.1`, tag `v0.4.0-rc.1`, changelog version heading `0.4.0-rc.1`, and artifact names containing `0.4.0-rc.1`. A publisher must never invent a version or `-rc.N` suffix.
- The leading `v` belongs to the Git tag, not the embedded product version.
- Direct and default script builds use `0.0.0-dev` regardless of tags. Verified candidates and release builds use `VERSION`.
- Explicit SemVer inputs support metadata fixtures and packaging after candidate source validation. In release mode an explicit value may only assert `VERSION`.
- `CHANGELOG.md` is the only manually maintained narrative release-notes source. Published release notes are derived from it.
- Freely entered release-version values are not a canonical source.

BL-245 established canonical VERSION/changelog/tag ownership. BL-372 assigns
versions at [release preparation](../build-metadata.md#product-versioning-policy).
BL-363 publication consumes BL-248 verification, BL-255 immutable candidate identity
and verified bytes, and BL-262 supply-chain evidence; it creates no additional
authority. For a candidate intended for public publication, finalize all
release-relevant source, including VERSION and the dated CHANGELOG version
entry, before freeze. The date is the intended release date and alone does not
prove publication. Bind `VERSION + SourceCommitSHA + ArtifactSHA256` and require
`v<VERSION>` to point exactly to SourceCommitSHA. Later identity-relevant edits
require a revised freeze and new verification before tagging. A tagged identity
requires a new version for changed bytes. Publication consumes the verified
bytes without rebuilding. BL-263 remains the sole stable Version 1.0 gate
and stable-publication owner.

### Semantic Versioning

Product and release versions follow Semantic Versioning. Examples of complete
product versions are `0.5.0`, `0.5.0-rc.1`, and `0.5.0+build.1`. Reject invalid
SemVer values before a release build.

### Windows file version

The numeric Windows file version contains four components:
`Major.Minor.Patch.0`. Product version `0.5.0-rc.1`, for example, maps to
numeric file version `0.5.0.0`.

Prerelease and build suffixes appear only in `ProductVersion` and other
applicable textual version fields. The fourth numeric component remains `0`
for this feature.

### Git revision and dirty state

Use the full 40-character Git commit SHA internally. Compact human-readable
output may show the first twelve hexadecimal characters.

Represent dirty state in a separate Boolean field named `Modified` or its
equivalent. Dirty state must never become part of the numeric Windows file
version. A release build with unexpected dirty state must fail closed.

### Canonical time source

- All embedded build and source timestamps use UTC.
- The canonical text format is RFC 3339 with a `Z` suffix, for example `2026-07-21T16:38:27Z`.
- When `SOURCE_DATE_EPOCH` is set, it is authoritative.
- Otherwise, use the Git commit time of the commit being built.
- Do not use the build host's local clock as the canonical binary timestamp.
- Do not embed a fixed `GMT+1` or `CET` offset; it does not represent daylight-saving periods reliably.
- Human-readable reports may additionally show local time when the time zone and UTC offset are explicit.

### Reproducibility and privacy

Identical source, version, and time inputs must produce identical product
metadata. Do not embed hostnames, usernames, local working-directory paths,
OneDrive paths, or other machine-specific values in release metadata.

Identical rebuilds must not obtain new build timestamps from the local clock.
Windows resources, CLI output, Go build information, release artifact names,
and future package metadata must use the same version.

### Technical decisions completed by DEC-FP-003

DEC-FP-003 resolves the following implementation questions that remained open
when DEC-FP-002 was accepted:

- the Windows resource generator;
- whether `.syso` files are committed or generated only;
- the relationship between linker values and Go `-buildvcs`;
- the Go and ELF build-ID strategy;
- the scope of `.deb`, `.rpm`, and systemd artifacts;
- the CLI format for verbose or JSON output.

### Backlog ownership

Primary owner: `BL-246`. Shared supporting scope: `BL-247`.
<!-- FP-DECISION-IDENTITY-VERSION:END -->

<!-- FP-DECISION-TECHNICAL-IMPLEMENTATION:BEGIN -->
## DEC-FP-003 - Metadata, build, and architecture implementation strategy

**Status:** Accepted
**Date:** 2026-07-21
**Distribution amendment:** 2026-10-30, implemented and accepted under Completed
BL-364, including independent technical review and actual historical v0.3.0
normalization with public-download hash parity.

### Single source of truth

Resolve all build parameters once, centrally. Canonical values include the
product version, Windows file version, full commit SHA, UTC source time,
dirty state, GOOS, and GOARCH. These values supply Go linker parameters, CLI
output, Windows resources, release artifact names, and future package metadata.

Go VCS data is an independent provenance and consistency source. Controlled
release builds must reject contradictions between explicit build values and
Go VCS data.

A machine-readable build manifest embedded directly in the binary statically
binds the same values. It is also the architecture-independent provenance
source for Windows ARM64 when the binary cannot run on the validating x64 host.

### Build and runtime information

Product identity, product version, commit, and source time are build data.
Read the Go version, GOOS, and GOARCH from the Go runtime or
`debug.ReadBuildInfo`. Do not embed hostnames, usernames, local paths, or other
host information.

### Shared build-information schema

| Field | Meaning |
|---|---|
| `ProductName` | `FlashGate MCP` |
| `BinaryName` | `flashgate-mcp` |
| `Version` | Complete SemVer product version |
| `FileVersion` | Four-component numeric Windows version |
| `Commit` | Full Git SHA |
| `SourceTime` | RFC 3339 timestamp in UTC |
| `Modified` | Dirty state |
| `GoVersion` | Go toolchain used |
| `GOOS` | Technical Go target operating system |
| `GOARCH` | Technical Go target architecture |
| `PublicArch` | User-facing architecture identifier |
| `BuildManifest` | Static binding of canonical build values in the binary |

### Development defaults

- Version: `0.0.0-dev`.
- Windows file version: `0.0.0.0`.
- Commit: `unknown` when no linker or Go VCS data is available.
- Source time: `unknown` when no linker or Go VCS data is available.
- Determine the platform and Go version at runtime.

### Windows resource generator

Use `github.com/josephspurrier/goversioninfo`, pinned to `v1.7.0`. Do not use
`@latest` in build or release workflows.

A repository-owned generator wrapper creates the resource from centrally
resolved build parameters. Neither `rc.exe` nor GNU `windres` is mandatory.
Normal builds do not require network access.

### Windows resource fields

| Field | Value |
|---|---|
| `FileDescription` | `FlashGate MCP Server` |
| `FileVersion` | Numeric four-component version |
| `ProductName` | `FlashGate MCP` |
| `ProductVersion` | Complete SemVer version |
| `CompanyName` | `Thomas Weidner` |
| `LegalCopyright` | Reproducible copyright text |
| `OriginalFilename` | `flashgate-mcp.exe` |
| `InternalName` | `flashgate-mcp` |
| `Comments` | `Native Model Context Protocol server for controlled local system access.` |

Do not use `PrivateBuild`, `SpecialBuild`, `LegalTrademarks`, or similar
additional fields without a concrete requirement.

### Icon and branding artifacts

Commit the version-pinned Font Awesome SVG and the ICO generated from it as
verified branding artifacts. Do not include font files. Document the source,
version, license, attribution, and hashes.

The ICO is version-independent and is not regenerated during every normal
build. Verification normalizes every embedded icon frame and compares its
descriptors and SHA-256 values with the committed ICO.

### `.syso` lifecycle

Do not commit `.syso` files. Generate them immediately before a Windows build.
Filenames include the target operating system and technical Go architecture,
for example `resource_windows_amd64.syso` or `resource_windows_arm64.syso`.

Reject unexpected or stale `.syso` files. Remove generated files even when a
build fails. Exclude generated `.syso` files through `.gitignore`.

### Go VCS strategy

Direct local developer builds use `-buildvcs=auto`. Controlled script, CI, and
release builds use `-buildvcs=true`. Reject release builds with dirty state.

Explicit build values are the user-facing source. Use Go VCS data for fallback,
provenance, and consistency checks. Generate the static build manifest from the
same validated values as CLI and linker fields, and inspect it directly in
Windows and Linux binaries. An unverified text sidecar is not a provenance
source.

### Go and ELF build IDs

Retain Go's default build ID. Do not supply a custom `-buildid` string or use
`go tool buildid -w` in the release process.

Inspect Windows and Linux artifacts with `go tool buildid`. Additionally run
`readelf -n` natively on Linux. Do not force an additional GNU build ID.

### CLI

`flashgate-mcp --version` returns `flashgate-mcp <version>`.

`flashgate-mcp --version --verbose` returns the product, version, file version,
commit, source time, dirty state, Go version, public platform, and technical
Go target. This feature does not implement JSON version output.

Example for x64:

```text
Platform:  windows/x64
Go target: windows/amd64
```

Example for ARM64:

```text
Platform:  windows/arm64
Go target: windows/arm64
```

### Internal and public architecture identifiers

| GOARCH | Public identifier | User-facing description |
|---|---|---|
| `amd64` | `x64` | 64-bit Intel or AMD processors |
| `arm64` | `arm64` | 64-bit ARM processors |

Internal Go code, build scripts, and `.syso` filenames retain Go's `amd64` and
`arm64` values. Public filenames, download descriptions, and user-facing output
use `x64` and `arm64`. Do not use `x86_64` or `aarch64` as public FlashGate
identifiers.

### Release artifacts

| Target | Artifact name |
|---|---|
| Windows x64 | `flashgate-mcp_<version>_windows_x64.zip` |
| Linux x64 | `flashgate-mcp_<version>_linux_x64.tar.gz` |
| Windows ARM64 | `flashgate-mcp_<version>_windows_arm64.zip` |
| Linux ARM64 | `flashgate-mcp_<version>_linux_arm64.tar.gz` |

Do not include the tag's leading `v` in the product version or archive name.
Archives contain the binary, `LICENSE`, `README.md`, and
`THIRD-PARTY-NOTICES.md`. Candidate builders retain sibling SHA-256 checksum
files for verification. BL-363 originally uploaded those files and the complete
evidence bundle; v0.3.0 was originally accepted with 40 assets. The BL-364
retrofit projects five public assets while retaining full verification. The
subsequent historical normalization is complete and accepted, preserving the
four original archives and the original publication history.

### Accepted public distribution target

For every GitHub Release, including existing v0.3.0, upload exactly five assets:
the four original verified platform archives above and one shared `SHA256SUMS`.
Exclude GitHub-generated source downloads. No sibling `.sha256` files, additional
SHA-256 release-notes section or public build/test/provenance/SBOM evidence assets.
The existing `VERSION + SourceCommitSHA + ArtifactSHA256` binding remains; add no
public release manifest or separate permanent release ledger.

Generate `SHA256SUMS` deterministically from the four original verified archive
hashes: GNU-compatible records, LF and exactly one entry per canonical archive
basename. A consumer or installation script must be able to download and verify
only its selected platform archive and this checksum file. Actual GitHub asset
digests remain mandatory release-pipeline checks against original archive hashes
and credential-free downloaded bytes; verify the checksum-file bytes as well.
CHANGELOG.md alone owns the frozen narrative notes. Hashes prove integrity under
trusted bindings, not authentication of an unsigned builder.

Full BL-248/255/262 verification and required temporary evidence remain mandatory
outside public release assets. There is no raw-evidence retention duty beyond
regular Actions retention and no permanent historical evidence dataset as an
acceptance requirement. BL-262 remains Completed with its original unsigned scope.
Lightweight tags retain exact tag/commit/VERSION parity. BL-364 requires no new
signed provenance, signing keys or signing infrastructure, and activates neither
Artifact Attestations nor Immutable Releases. Release-unassigned BL-366 separately
owns SBOM security management; release-unassigned BL-367 separately owns future
GitHub-native signed build attestations with OIDC and short-lived workflow identity,
no permanent keys/credentials and no extra download asset. Both are non-blocking. BL-366 now has a local informative OSV assessment
implementation pending independent review and integration; actual provider use
remains separately authorized. BL-367 still requires later implementation
authorization. See [dependency security assessment](../security-assessment.md).

BL-364 includes actual v0.3.0 normalization: first independently verify original
inventory/IDs/bytes/hashes, required identity bindings and provider state; then
separately authorize one-shot upload of new `SHA256SUMS` and deletion of exactly
the 36 existing additional assets, with fresh prestate and readback. Retain the
four original archive IDs/bytes, version/tag/source/prerelease identity and prove
complete final five-asset provider and credential-free download parity. Preserve
the true original 40-asset publication history and completed BL-363.
See the [BL-364 binding](../planning/implementation-contract.md#bl-364-planning-binding)
for exact checksum format, retrofit, tests, independent review and authorization
gates. BL-364 is Completed: technical implementation, independent review and
actual historical normalization are accepted. Its later, explicitly approved
cumulative notes contain the frozen 0.1.0, 0.2.0 and 0.3.0 CHANGELOG sections
with a [distinct current identity](../prerelease-publication.md#implementation-and-availability).

### Build verification retained

Before every upload, compare two independent builds, including the binary,
archive, checksum file, and exact inventory. A machine-readable leak scan of
all binary and archive contents must pass before upload.

### Linux packaging scope

Provide the native ELF binary and a versioned tarball. Defer `.deb` and `.rpm`
until there is an actual distribution requirement. Implement systemd metadata
with the later systemd service implementation. Extended attributes are excluded
from this packaging scope.

### Target architectures

This table defines the current platform maturity and the corresponding native
validation target. See [hosted build and workflow coverage](../build-metadata.md#continuous-validation)
and the [evidence contract](../artifact-verification.md#validation-and-evidence)
for the checks currently implemented.

| Go target | Public artifact | Native validation target | Current status |
|---|---|---|---|
| `windows/amd64` | `windows_x64` | Windows x64, implemented | Stable |
| `linux/amd64` | `linux_x64` | Linux x64, implemented | Stable |
| `windows/arm64` | `windows_arm64` | Windows ARM64, planned | Preview |
| `linux/arm64` | `linux_arm64` | Linux ARM64, planned | Preview |

Hosted Windows and Linux x64 jobs cross-build and statically inspect the
corresponding ARM64 binaries. [BL-384](../planning/implementation-contract.md#bl-384-native-arm64-ci-and-release-validation)
owns native CI and native release validation. Native support requires an
available, supported runner and a toolchain suitable for the operating system,
architecture and delivered features. Cross-build remains available without
local ARM hardware. Add other architectures only for a concrete need and a
defined native-validation strategy. Reassess cross-compilation if cgo or native
libraries are introduced.

#### Stable promotion

The first release that passes all applicable native and release requirements
for a platform is sufficient for Stable promotion. Evaluate Windows ARM64
and Linux ARM64 independently. A pre-1.0 release can qualify a platform.
Platform maturity and product SemVer are separate, as is the
[stable Version 1.0 release gate](../planning/release-scope.md#version-10-release-gate).

Apply quality requirements equivalent to x64 for the concrete shipped scope.
Require suitable native runners and toolchains, successful builds, and passing
applicable unit, integration, MCP and security tests. Apply the existing coverage,
race, lifecycle and other technical gates and the applicable resource and
performance requirements. Verify the complete artifacts and validate the
exact release-candidate bytes natively. Record any unavailable test instrument
with its applicability and effect on acceptance, preserving the gates for
other platforms. Resolve all blocking findings and obtain independent review
and release acceptance before claiming Stable for that platform.

Stable records that the shipped scope met its applicable quality and release
requirements. Defects can still be found after release. Both ARM64 targets
remain Preview until individually qualified.

### Test matrix

- Windows x64 Stable and Linux x64 Stable.
- Windows ARM64 Preview and Linux ARM64 Preview.
- Uncontrolled development build with `0.0.0-dev`.
- Stable and prerelease SemVer.
- Clean and dirty working trees.
- Windows file-version mapping.
- Short and verbose CLI output.
- Windows `VERSIONINFO`.
- Go VCS and build-ID consistency.
- Native `readelf -n` on Linux.
- Shared SemVer and `SOURCE_DATE_EPOCH` fixture matrix.
- Tampered TAR type, traversal, and inventory fixtures.
- Tampered icon-identity fixture.
- Ordinary repository and linked worktree.

### Backlog ownership

Primary owner: `BL-246`. Shared supporting scope: `BL-247`.
Distribution amendment and retrofit owner: `BL-364`; original metadata owners
remain completed history.
ARM64 validation contract: `BL-331`. Native ARM64 CI and release validation:
[`BL-384`](../planning/implementation-contract.md#bl-384-native-arm64-ci-and-release-validation).
<!-- FP-DECISION-TECHNICAL-IMPLEMENTATION:END -->
