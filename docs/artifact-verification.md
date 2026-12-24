# Artifact verification

FlashGate verifies release artifacts against the same canonical build identity
used by the executable, Windows resources, Linux build information, archive
names, and release workflows. BL-248 does not introduce a second version or
product-metadata source.

## Linux verifier process cleanup

The bounded Linux verifier starts a new session and binds its direct child's
PID, process start ticks, session and process group. It observes parent exit
with `waitid(WNOWAIT)` and retains the waitable leader until group cleanup has
finished, preventing reuse of the numeric group identity. Stream capture
threads do not reap processes or send signals.

Every terminal path kills only that identity-checked group, including after
leader exit and child reparenting. A bounded procfs identity readback confirms
that no live members remain in the pinned session/group; it does not discover
ownership by searching for arbitrary PIDs or ancestry. Unexpected group changes,
unreadable state, signal failure or unconfirmed termination fail closed.
Parent reaping, group termination and stream closure are checked separately.
A three-second cleanup budget is followed by at most 200 ms of capture-thread
cancellation; no wait, join or drain is unbounded.
Existing validation reasons are retained and cleanup failures are appended.

This is a verifier process-group boundary, not a general process sandbox.
An unrelated session is never signalled. Retained pipe writers outside the
bound group cause a bounded stream-cleanup failure. The native process contract
includes uncooperative children and foreign-session pipe writers. Its intentional
parent-exit-before-release fixture accepts either parent-dead or child-ancestry
rejection only with confirmed child exit and no timeout activation or survivor.

## Canonical expectation sources

The root `VERSION` file supplies the canonical controlled product version;
`internal/version` owns the runtime identity model and development defaults.
Controlled build inputs are validated by
`scripts/Build-InputValidation.ps1` and
`scripts/build-input-validation.sh`. The Windows resource generator, embedded
manifest verifier, icon verifier, release builders, and archive audit consume
those values instead of a separately maintained expected-metadata document.

Release validation uses `VERSION`, its exact `v<VERSION>` tag, the clean source
commit, and source time resolved by the controlled build or workflow. A passed
release version can only assert equality with `VERSION`. Public `x64` maps to Go
`amd64`; public `arm64` maps to Go `arm64`.

## Validation and evidence

Record the host operating system and architecture separately from the target
operating system and architecture. Bind evidence to the exact source and
version and, where a binary or archive is the subject, to its verified
identity. Native execution requires matching host and target operating systems
and architectures without emulation. Record the runner and relevant toolchain
for native CI and release evidence.

| Check | Evidence it supplies |
|---|---|
| Build | The recorded inputs and toolchain produced a binary for the declared target. A cross-build records the differing host and target. |
| Static verification | Inspection establishes properties of the binary such as PE or ELF machine type, embedded metadata, provenance and resources without launching it. |
| Artifact verification | The exact archive meets the package, checksum, extraction and applicable binary verification requirements. Reproducibility and leak reports establish the properties they check. |
| Native CLI validation | Bounded compact and verbose version output and help from the identified binary on a matching native host. |
| Native functional validation | Applicable unit, integration and MCP checks on a native host establish behavior for the tested tools, backends and runtime modes. |
| Native security validation | Applicable authorization, isolation, disclosure, lifecycle and native-effect regressions establish the security properties they exercise on that platform. |
| Performance validation | Measurements from the bound host, workload and toolchain establish results against the applicable resource and performance requirements. |

Report each check independently. Keep missing evidence, an unexecuted check,
a justified inapplicable check, and a failure distinct. Missing mandatory
evidence prevents acceptance. A successful build, archive check or CLI
invocation supplies only its own evidence. Supply-chain reports and signed
attestations establish their stated integrity, provenance or authenticity
properties. Functional and security results come from their respective tests.
See [platform test requirements](testing.md#native-platform-validation)
and the [platform promotion policy](adr/product-metadata.md#stable-promotion).

## Verification layers

| Layer | Canonical implementation | Contract |
|---|---|---|
| Windows binary | `scripts/Test-WindowsMetadata.ps1`, `scripts/VerifierProcess.ps1`, `cmd/versionmanifest`, `cmd/iconverify` | PE x64/ARM64 machine type, `VERSIONINFO`, canonical product fields, embedded build manifest, icon identity, Go target, and bounded compact/verbose/help execution only after all static checks pass and the target matches the actual Windows OS architecture |
| Linux binary | `scripts/Test-LinuxMetadata.sh`, `scripts/verifier-process.sh`, `scripts/bounded-process-runner.py`, `cmd/versionmanifest` | ELF x64/ARM64 machine type, static linkage, Go build ID, Go/VCS provenance, canonical build manifest, and bounded compact/verbose/help execution only after all static checks pass and the target matches the intrinsic `uname -m` host architecture |
| Release package | `scripts/Test-ReleaseArtifact.ps1`, `scripts/test-release-artifact.sh`, `cmd/releaseaudit` | exact ZIP/TAR.GZ names and inventory, regular-file entry types, checksum match, controlled extraction, and rejection of traversal, links, special entries, duplicates, missing files, or unexpected files |
| Reproducibility and leaks | `cmd/releaseaudit compare`, `scan`, and `scan-file` | two-build binary/archive/checksum/inventory identity, v2 leak reports bound to the exact archive and checksum bytes, and v1 standalone leak reports |
| Orchestration | [Build and workflow coverage](build-metadata.md#continuous-validation) and the controlled native Linux validation driver | deterministic evidence and aggregated nonzero failure status, with metadata regression focused on standalone binaries and the candidate and release paths verifying archives |

Both binary verifiers check the common version and help usage lines. For
TOML-enabled binaries they also require the explicit configuration argument,
the default file, and the root requirement in help. Previously issued
environment-based binaries retain their original help verification contract.

The verifier determines native eligibility. Windows uses the actual OS
architecture even when the PowerShell process has a different architecture.
Linux normalizes the controlled `uname -m` result. Nonmatching targets are
automatically `SKIPPED`. Linux `--skip-execution` can only restrict eligible
execution further. The archive validator runs the bounded CLI checks on a
matching host and records a skip on a mismatched host. Hosted native archive
jobs require affirmative runtime and help results and verify that the Go
toolchain and runner match the target architecture.

The [shared archive workflow](../.github/workflows/native-archives.yml)
downloads the original uploaded archives for the exact source. Each matching
host verifies the checksum and inventory, runs compact and verbose version
and help, and exercises default and read-only MCP STDIO with the packaged
executable. The aggregate binds the actual successful cases to version,
source commit and time, runner and host, target, toolchain, run and attempt,
and archive SHA-256. The aggregate requires the exact archive source checkout,
reads its committed Go pin, and matches each lane to its native PowerShell
package and process identity. Missing, skipped or mismatched evidence fails the
archive gate. The evidence is retained as Actions artifacts. Release
acceptance and each platform's maturity follow the
[promotion criteria](adr/product-metadata.md#stable-promotion).

Every child process has a deterministic execution timeout and separate bounded
stdout and stderr capture. Both streams are drained concurrently. Windows uses
a second bounded cleanup deadline and reports whether the process was already
exited, tree-killed, fallback-killed, or could not be terminated; Linux uses a
bounded process-group cleanup path. No exit, drain, kill, or cleanup path waits
without a deadline. Start failure, nonzero exit, timeout, output overflow,
termination failure, or cleanup failure is `FAIL`. Static failure prevents
launch and records `StaticValidationFailed`; a nonnative target records
`NonNativeTarget`.

## Portable host leak scans

`releaseaudit scan-file` checks a standalone file. `releaseaudit scan` checks
supported ZIP and TAR.GZ members and requires the accompanying checksum file.
Both commands accept `--host-context <private-json>` and retain the existing
repeatable `--forbidden` option for callers such as hosted workflows. Legacy
forbidden strings use literal substring matching with the existing
three-byte minimum. The structured context applies separate path and
identity rules alongside the generic host-path, token, credential URL, and
private-key rules.

The structured rules also recognize the conventional synchronized folder
label for OneDrive business folders, including folders whose original drive
or account is absent from the current host.

The structured scanner matches drive-letter paths with mixed slash or
backslash separators and case-insensitive Windows semantics. On WSL it
also checks Windows path variants beneath the resolved drive mounts. Native
Linux paths and account names are case-sensitive. Known private paths match
as substrings so adjacent binary strings cannot hide them. Hostnames and
Windows account names use case-insensitive matching. Windows account names
may contain spaces and Unicode. Identity checks use explicit user or host
fields, the corresponding `user@host` form, and host components in network
paths or URLs. A hostname of at least eight characters containing a digit,
dot or hyphen also matches as a full token, with `localhost.localdomain`
checked in context.

Matching supports UTF-8 and printable UTF-16LE strings at either byte
alignment, including Unicode and spaces in paths. The scanner inspects the
supported artifact layouts and these byte representations. Encoded,
encrypted and recursively nested content are outside this scan contract.
Structured context accepts up to 64 KiB of strict JSON and paths up to 1,024
bytes. It rejects missing required values, bare drive roots, noncanonical
or unsupported paths, and invalid or unresolvable drive mappings.
On Windows a structured scan requires Windows context. Native Linux
requires Linux context, and WSL requires both. The Windows-only transport
file is an acquisition input on WSL. The combined file is the scan input.

Both formats retain rule and artifact or archive-member identity while
redacting private source labels. Context failure, unreadable input, findings,
or report creation failure prevent a successful scan. See the
[local Windows-to-WSL invocation](testing.md#windows-to-wsl-metadata-and-leak-validation)
for private context creation and optional roots.

### Leak report versions

| Evidence | Schema | Byte binding and use |
|---|---|---|
| Standalone binary | `flashgate-release-leak-scan/v1` | `scan-file` records the standalone artifact identity and scan result. Hosted metadata and native binary validation use this format without archive or checksum hash fields. |
| Release archive and checksum | `flashgate-release-leak-scan/v2` | `scan` records `archiveSha256` for the exact ZIP or TAR.GZ container and `checksumSha256` for the exact accompanying checksum file. Each digest is a lowercase hexadecimal SHA-256 of the bytes used by the scan. |
| Historical archive evidence | Original v1 schema | The historical v0.3.0 normalization adapter checks these bytes against the original anchored publication plan and complete inventory. Current Candidate and Publication acceptance require v2 archive evidence. |

The archive scanner opens bounded regular files with native identity checks.
It parses the same archive snapshot it hashes and scans the same checksum bytes
it hashes. The report's own SHA-256 identifies the report document. Consumers
also check both digests inside that document against the original inputs.

~~~text
releaseaudit scan-file --file <binary> --report <standalone-report.json>
releaseaudit scan --artifact <archive> --checksum <archive>.sha256 --report <archive-report.json>
~~~

## Structured evidence

Platform validators emit one compact structured result block with status,
artifact identity, platform metadata, warning count, error count,
`RuntimeExecution`, `RuntimeFailureReason`, `HelpContract`,
`HelpSkipReason`, and `HelpFailureReason`. `cmd/releaseaudit` writes strict
typed JSON reports for archive inventory, reproducibility comparison, and leak
scans.
These Go report types and their focused tests are the canonical report
contract. A parallel JSON expected-metadata file or a second report schema
would duplicate the current typed implementation and is therefore not used.

Unknown CLI arguments and missing required values fail closed. Shared build
fixtures cover valid and invalid SemVer and source-time values. Embedded
manifest tests reject missing, duplicate, and unknown fields. Archive tests
cover traversal, links, special entry types, duplicate paths, incomplete
packages, checksum mismatch, reproducibility mismatch, and leak findings.
`scripts/Test-VerifierProcess.ps1` and
`scripts/test-verifier-process.sh` permanently drive controlled nonzero
compact/verbose/help, empty/partial help, timeout, stdout/stderr-limit, start,
and cleanup failures through the complete production verifiers. They assert
structured state, error aggregation, and final exit behavior. Static-failure
cases assert both runtime and help skip states and marker absence. Child
cleanup requires an explicit `READY` marker and confirms process exit plus the
continued absence of the delayed survivor marker.

## Acceptance evidence

### Public publication handoff

BL-363 originally uploaded the full verified bundle plus its publication
manifest; v0.3.0 was accepted with 40 assets. The BL-364 publisher retrofit
projects that verified bundle into exactly five uploaded
assets, four unchanged original verified archives and shared `SHA256SUMS`.
Deterministic GNU-compatible LF records use the four original archive hashes,
one entry each. A consumer downloads only its platform archive and this file.
Actual GitHub digests and credential-free downloaded bytes must match original
hashes; checksum-file byte parity is also required. No sibling `.sha256`, extra
notes checksum section, public evidence assets, additional public release
manifest or permanent release ledger. Full BL-248/255/262 verification and
required temporary evidence remain, without raw-evidence retention beyond regular
Actions retention. BL-262 stays Completed; no mandatory signed provenance, keys
or implicit Attestations/Immutable Releases activation. Historical normalization
needs exact original/provider checks, separate one-shot checksum upload and
36-asset deletion authorizations and readback; retain four original archive IDs/
bytes and tag/source/prerelease identity, then prove five-asset parity. Preserve
the original 40-asset history and completed BL-363; no permanent historical
dataset is required. Actual v0.3.0 normalization and independent acceptance are
complete: GitHub metadata and user-confirmed public downloads establish five-asset
parity with the original archives. The implementation and independent technical
review are accepted; BL-364 is Completed. The separately approved cumulative
notes retain a [distinct identity](prerelease-publication.md#implementation-and-availability).
See the [BL-364 binding](planning/implementation-contract.md#bl-364-planning-binding).

The implemented lane is `BL-248 verified artifact -> BL-255 immutable candidate
identity -> BL-262 evidence -> BL-363 publication`. BL-248 remains the sole
artifact-verification authority; publication adds no competing verifier.
BL-255 binds `VERSION + SourceCommitSHA + ArtifactSHA256` and promotes those
bytes locally without an additional remote upload. BL-262 owns supply-chain
and rollback evidence; BL-363 consumes and carries or unambiguously binds the
public-distribution evidence alongside the verified archives and checksums.

The BL-363 manual path publishes verified GitHub releases in the explicitly
approved class. It must publish exactly the verified Windows/Linux x64/ARM64
archive bytes, without build, rebuild, repackaging, or silent asset replacement.
For a public candidate, release-relevant source and the dated canonical
changelog entry are final before freeze; the exact `v<VERSION>` tag must target
its SourceCommitSHA. Changed source/notes/date requires a new candidate and
verification. Identity, hash, tag, asset, permission or required-evidence drift
fails closed; remote readback verifies the published identity and bytes.
Stable Version 1.0 remains a separate BL-263 gate and publication.

The [publication consumer](prerelease-publication.md) reruns the existing
supply-chain verifier with external manifest/index anchors. It independently
checks the archive, canonical checksum and exact v2 report bytes for each target.
The publisher checks the byte count and hash consumed by each draft transfer
before publication. All original bundle files remain required internal
verification inputs. Only the four original
archives and generated SHA256SUMS become public assets. The internal publication
plan maps archive paths to names, sizes and hashes but is not uploaded. A
consumer uses publication-verify with only its selected archive and SHA256SUMS;
provider digest and actual downloaded-byte parity remain pipeline requirements. The publisher never edits
accepted evidence. Source archives generated by GitHub are separate from these
verified uploaded assets. Local validation establishes no hosted publication.

### Current validation evidence

The candidate workflow compares root `VERSION` at the exact PR head with the
event-bound main or maintenance base. If VERSION is unchanged, the workflow
validates the development changelog. A changed VERSION or an input-free dispatch
on main requires the exact [release freeze](build-metadata.md#product-versioning-policy).
The manual run checks out main and binds it to the event SHA before verifying
source. Main movement between jobs fails the run. Non-main and tag dispatches
skip before checkout. A valid untagged freeze enables the four Windows and Linux
x64/ARM64 targets. Each target runs the existing BL-248 platform verifier,
independent second build, `releaseaudit compare`, and `releaseaudit scan` before
uploading its archive, sibling checksum, verifier output, audit reports, and
strict target record as transient Actions evidence. A final job assembles a
four-target `flashgate-current-candidate/v1` manifest only when every target
passes. The verifier output is bound to the same archive name, version and
architecture, and must contain exactly one canonical `Sha256` field: a
64-character lowercase hexadecimal SHA-256 of the controlled archive copy
actually checked by the platform verifier. All four targets require this hash
to equal the candidate record's `artifactSha256`. Missing, empty, malformed,
duplicate, noncanonical or differing hash fields fail closed, even when the
checksum, reproducibility and leak reports otherwise pass. Report and artifact
hashes are checked again when assembling the manifest and during local
promotion; evidence from another archive with the same version, source commit
and architecture cannot authorize the candidate bytes.

The Candidate record binds the archive, sibling checksum and original v2 report
through `artifactSha256`, `checksumSha256` and `leakSha256`. It independently
hashes the original archive and checksum, checks the checksum's canonical
GNU-style LF record for that archive, and parses the same v2 report bytes used
to check `leakSha256`. Both report digests must match the independently computed
values. Each per-target Actions upload retains those originals alongside the
verification and reproducibility reports and the record. The final job validates
all four records before binding the manifest.

`releaseaudit candidate-promote` takes a local bundle, that manifest, expected
version and full source commit, and a local destination. It rehashes all source
files, checks the four BL-248 evidence records, copies the exact bytes through
a temporary sibling directory, and reads back every promoted file before the
immutable directory becomes visible. A present identity with different bytes
fails closed. The optional `current` file is a mutable pointer to that directory
and grants no identity authority. Promotion checks its prestate before exposing
a new identity. A failed alias update or cleanup restores the original alias
bytes/mode or absence and removes only an identity created by that invocation;
preexisting verified identities are retained. Unrecoverable filesystem errors
are reported with rollback parity unresolved and retained recovery evidence.

Candidate and supply-chain stage promotion on Windows permits at most eight
rename calls, retrying only actual Win32 error codes 5 or 32. The two-second
retry-control window does not bound blocking operating-system calls. Immediate
success does not sleep. Before a follow-up, the original stage/ancestor identities,
absence of the sibling target and the complete caller-specific stage verification
must still hold. Identity handles close before rename. After success, the target
must be the bound stage and the old stage absent, followed by full content
readback. Ambiguous states retain recovery evidence and stop; no unknown target
is overwritten or deleted. Other platforms use one rename; current-alias and
remote publication operations never acquire this retry policy.

This local operation builds, repacks and
uploads nothing; BL-262 owns supply-chain/rollback evidence and BL-363 owns
public publication. The initial hosted four-target candidate run passed for BL-255 in PR #303
before its 2026-10-11 merge. Future candidate identities still require hosted
Windows/Linux evidence; local tests do not substitute for it.

Validate each applicable binary and archive against the current build identity
and record the individual results under the
[evidence contract](#validation-and-evidence). Keep run-specific results and
independent review records outside the maintained documentation.

Generated binaries, archives, extracted trees, and validation reports are not
repository source. The authoritative task status remains in `BACKLOG.md`.

## Related documentation

- [Build and release metadata](build-metadata.md)
- [Manual metadata validation](metadata-validation.md)
- [Testing](testing.md)

## Native supply-chain evidence

BL-262 extends cmd/releaseaudit using the complete BL-255 four-target manifest
after every BL-248 verification/reproduction/leak gate has passed. Evidence is
created in a new directory outside immutable promotion directories. No archive,
checksum, record, existing manifest or promoted identity is changed.

The complete portable bundle contains six evidence documents at its root:

- sbom.spdx.json: SPDX 2.3 source dependency inventory;
- provenance-windows-x64.json and provenance-windows-arm64.json;
- provenance-linux-x64.json and provenance-linux-arm64.json;
- supply-chain-index.json: schema flashgate-supply-chain-evidence, contractVersion 1.

The candidate/ directory carries the original manifest, all four archive/checksum
pairs, target records, verifier reports, BL-248 reproduction reports and leak
reports unchanged. source/ carries the committed VERSION, go.mod, go.sum,
vendor/modules.txt, third-party notices and branding inputs. These carried files
make the bundle independently consumable from a bound local copy after Actions
retention expires. The compact index binds the manifest rather than copying its
full semantics; it records VERSION, source commit and commit time, source input
hashes, the four artifact/verifier/reproduction identities, SBOM/provenance hashes
and unsigned signing status. Paths are relative to this one evidence set.

Linux artifact verification invokes `Test-LinuxMetadata.sh` with `--portable-report`
before candidate-record hashes are bound. `BinaryPath` then names the checked
archive-relative `flashgate-mcp_<VERSION>_linux_<arch>/flashgate-mcp` entry.
The metadata verifier still uses the actual local binary path for every static
and runtime check; direct diagnostic invocation without this option retains its
normal `BinaryPath` output. Portable mode rejects a mismatched release layout.
Reports are never redacted or rewritten after their hashes have been bound.

Generation requires an exact source commit checkout, source input parity with
that commit, expected VERSION/commit and an externally bound candidate manifest
SHA-256. Generation carries the exact manifest bytes that match the specified
anchor through staging and final verification. Text checkout EOL conversion is
permitted for source inputs. The bundle carries their committed bytes.
Generation requires a new output directory even for identical content. A
private sibling stage is re-read and
verified before directory publication, then verified again. Failure never grants
consumer readiness. Caller-controlled roots must not be modified concurrently. Candidate archives
are copied through bounded streams and are not loaded into memory for bundle
inventory checks. Metadata reads are limited to 2 MiB; archive reads/copies are
bounded at four BL-248 maximum entry sizes plus 64 KiB of container overhead
(268,500,992 bytes). Oversize or growing inputs fail closed before consumer
readiness, and destination files are created exclusively.

Run the existing CLI with explicit paths and independently bound identities:

~~~text
releaseaudit supply-chain-generate --root <checkout> --dir <candidate-directory> --output <new-evidence-directory> --version <VERSION> --commit <SourceCommitSHA> --manifest-sha256 <candidate-manifest-SHA256>
releaseaudit supply-chain-verify --dir <evidence-directory> --version <VERSION> --commit <SourceCommitSHA> --manifest-sha256 <candidate-manifest-SHA256> --index-sha256 <trusted-index-SHA256>
~~~

Both commands accept repeated --forbidden values for host-specific leak checks.
The verifier requires external index and manifest digest anchors; reading a hash
from an untrusted bundle and trusting it is not authenticity verification. It
independently hashes the carried archive, checksum and v2 report and matches
them to the anchored manifest. It also reruns the Candidate semantic checks,
including the digest claims inside the report. It regenerates the expected six
canonical documents from carried inputs and independently reads and compares
their exact bytes, then rejects extra/missing files or directories, duplicates,
links, traversal, alternate file types, swapped subjects and identity drift.
Hashes establish integrity under trusted anchors; unsigned evidence provides no
cryptographic author or builder authentication.

### Inventory and provenance semantics

The SBOM describes the current source dependency set, not an exhaustive inventory
of each platform binary. goversioninfo and rsrc are build-only Windows resource
generators. `jsonschema/v6` and `golang.org/x/text` are vendored test-only
dependencies. `go-toml/v2` is the vendored MIT-licensed runtime configuration parser.
The pinned Font Awesome Free SVG and derived ICO are separately identified
third-party branding assets with actual file SHA-256 and CC-BY-4.0 attribution.
Go standard library, compiler, OS libraries, runner tools and their transitive
supply chains are outside the claimed inventory. Retained go.sum test/historical
entries are carried as checksum evidence and are not misrepresented as active
vendored or shipped modules. Unsupported replacement/workspace/module-purpose
changes fail closed for a reviewed inventory-contract update.

Go h1 values identify normalized module directory or go.mod checksums; they are
recorded as Go-specific facts and never labeled ordinary archive SHA-256.
Active module requirements, versions, both h1 entries, vendor module headers,
explicit markers and package ownership must agree. SPDX relationships bind the
application, its build, runtime and test dependencies, the module-to-module
edges and branding derivation. Test modules use `TEST_DEPENDENCY_OF` and the
TOML parser uses `RUNTIME_DEPENDENCY_OF`. Earlier two- and four-module
bundles retain their original inventory representation.
`filesAnalyzed=false` limits the package claim to source metadata.

The four unsigned in-toto Statement/v1 subjects each name exactly one platform
archive with its exact SHA-256. Their project-specific Candidate-Verification
predicate type is the stable versioned URI
`https://github.com/thomasweidner/flashgate-mcp/attestations/candidate-verification/v1`.
This URI identifies the contract defined here; it is not a build service or
an additional candidate authority. The predicate records bindings recovered
from an independently reverified BL-255 candidate:

| Required predicate field | Exact meaning |
|---|---|
| version, platform, architecture | Candidate VERSION and the subject's target from its manifest record |
| source | uri is git+https://github.com/thomasweidner/flashgate-mcp; digest.gitCommit is the full candidate source commit |
| candidateManifest | path is candidate/candidate-manifest.json; sha256 is the externally anchored original manifest digest |
| verification | path is candidate/ followed by the record's verificationEvidence; sha256 is its verificationSha256 |
| reproduction | path is candidate/ followed by the record's compareReport; sha256 is its compareSha256 |

All fields are required; paths are relative to the portable bundle. The verifier
requires the exact canonical statement bytes, field set, subject and bindings,
including when statement and index digests are rebound. It rejects the former
SLSA predicate type and shape, unknown versions/fields, missing fields, nulls,
duplicate keys and trailing JSON. The unpublished initial evidence contract
remains version 1; no accepted external consumer uses the superseded draft.
The four provenance-*.json filenames and index provenance fields remain the
transport names for these Candidate-Verification statements.
The unchanged predicate and index carry the archive leak bindings transitively
through the SHA-256 of the original Candidate manifest.

This is verification evidence, with no SLSA level, build-attestation, builder
identity, invocation timestamp or signature claim. An evidence reconstruction
tool is not the artifact builder. sourceCommitTime and the deterministic SBOM
created field use the source commit time, explicitly not an observed
build-invocation or evidence-generation clock.

Format references: [SPDX package information](https://spdx.github.io/spdx-spec/v2.3.1/package-information/),
[in-toto statement](https://github.com/in-toto/attestation/blob/main/spec/v1/statement.md).

### Consumer and transient CI handoff

current-version-candidate.yml runs releaseaudit tests independently of the optional
VERSION-change matrix, then generates and verifies evidence from the complete
four-target manifest without a second matrix. Before upload, generated evidence, carried verifier/record reports
and source inputs pass existing leak rules plus runner-specific forbidden
values. Build/verification permissions remain contents: read. No OIDC,
attestation, release publishing or new service permission is added.

candidate-evidence-<commit>-<run-id>-<attempt> is the complete Actions bundle with
14-day retention; the step summary records index and manifest SHA-256. BL-363
must bind the exact run/attempt, VERSION, source commit, index/manifest digests
and four artifact hashes, securely copy the complete set within retention, or
consume an explicitly bound local copy. Missing/expired/unbound evidence blocks
publication. Never rebuild or regenerate from unrelated source after expiry.
The existing release-build.yml performs tag-gated validation and transient upload.
The BL-363 publication workflow consumes the already verified candidate evidence.

### Informative security assessment

BL-366 consumes this complete verified evidence set through
`releaseaudit security-assess`, with the same external version, commit, manifest
and index anchors. It reads the hash-bound SPDX and carried `go.mod` markers,
then correlates an OSV snapshot with exact inventoried Go modules. It does not
mutate or regenerate evidence or claim full platform-binary coverage. See
[dependency security assessment](security-assessment.md) for CLI parameters,
freshness, conservative classification, exceptions and quality status.
Candidate and confirmed-success publisher steps keep the output in summaries
and temporary run evidence; no public release asset is added. Findings and
assessment/provider failure are nonblocking, while missing or invalid BL-262
evidence remains blocking for its existing candidate/publication consumers.

### Signing boundaries

Current evidence and candidate bytes are unsigned. Windows Authenticode would
change PE bytes and must be a separately authorized build/sign/verify pipeline
before candidate freeze, followed by fresh archive hashes and reproduction policy.
Do not append embedded signing to already verified binaries or promotion bytes.
Certificates, hardware/provider selection, timestamp services, identities and
permissions require a separate decision; no key or credential is provisioned here.

Linux detached signing may later bind an exact archive and/or index digest with
a separate signature, approved algorithm, trusted key identity and independent
verification. Detached signatures do not alter archives, but signer authenticity,
rotation/revocation and provider permissions still require separate authorization.
No .deb/.rpm package-signing path or productive signer is activated by BL-262.

### Controlled rollback smoke

Rollback selects a previously verified immutable candidate using existing
candidate-promote --current with the prior candidate directory, manifest,
VERSION and source commit. Revalidate its evidence and all hashes before selection;
reuse its original bytes without rebuilding. Keep the previous identity and
bound current pointer for recovery, then read back alias bytes and candidate
parity. Failure must preserve the previous alias and immutable bytes; existing
BL-255 injection tests cover update/cleanup failures and restoration parity.
The focused BL-262 synthetic smoke returns to a verified prior identity and
rejects a tampered prior artifact without changing the pointer.

A pointer/file rename is only a filesystem selection operation. The existing
backup/install sequence can expose a brief absent-current interval; it is not a
transaction across running processes, services, configuration or data. Already
running processes retain their old image. Service stop/start, installation,
schema/data migration, updater behavior and productive deployment rollback are
outside this tooling contract and need their own authorized procedure.
