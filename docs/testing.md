# Testing

## Portable project validation

FlashGate's public checkout contains the product validation needed by ordinary
contributors and CI. Start with focused checks for the changed component, then
run the applicable complete quality chain below. Build, test, security, release,
shell, and documentation checks must not depend on private workflow files or a
machine-specific workspace.

Use PowerShell 7.6.x for repository PowerShell scripts. Commands that create
temporary evidence require an explicit caller-provided work root through
`FLASHGATE_WORK_ROOT`; the root must be outside the source tree and satisfy the
path constraints documented by the invoked script.

Build-input tests validate root `VERSION` as strict single-line SemVer in
PowerShell, Bash, and Go. `cmd/releaseaudit source` validates the development
changelog without requiring a VERSION increment. Candidate and tagged freeze
modes require a new dated, nonempty `## [<VERSION>] - YYYY-MM-DD` section and
verify the exact freeze commit. The release workflow regression rejects
branch dispatches, job-level permission overrides, manual version inputs,
tag-derived versions, and missing source gates. Direct and default script
builds use `0.0.0-dev` and Windows file version `0.0.0.0`.

## Validation entry point

The [workflow dependency policy](workflow-pinning.md) runs offline on
workflow-related FAST changes and as part of the Candidate matrix and hosted
project-quality check. It binds active workflows, dependencies and effective
permissions while the existing release and publication tests check their
specialized contracts.

Use `scripts/test.ps1` from PowerShell 7.6 or the equivalent
`python -B scripts/validation.py` from a native checkout. Python 3.11 or newer
is development tooling only; the shipped server gains no runtime dependency.
Supply an existing, task-owned work directory outside the checkout. Caches,
logs, summaries, server binaries and smoke fixtures produced by the runner
go there. Standalone smoke scripts still use their documented `build` path.
Never use a live product data directory.

Compare unexpected behavior with the applicable contract and record its impact
and owner during the existing test and review work. Follow the
[product defect workflow](../CONTRIBUTING.md#product-defects) for disposition.
Keep each blocking finding within the accepted work until corrected and
revalidated. Carry unresolved findings and confirmed issue references into
the existing handoff and result. Expected denials and other negative cases
that match their assertions are test passes. Local fixtures can verify
decision rules and report structure. Describe provider readbacks and actual
provider writes separately in the evidence.

```powershell
./scripts/test.ps1 -Mode FAST -WorkingPath $workRoot
./scripts/test.ps1 -Mode CANDIDATE -WorkingPath $workRoot -NativeConfig $nativeConfig
./scripts/test.ps1 -Mode PUBLISH -WorkingPath $workRoot -NativeConfig $nativeConfig `
    -EvidencePath $candidateSummary -EvidenceSHA256 $candidateSummarySHA256 `
    -ReviewPath $classicDecision -ReviewSHA256 $classicDecisionSHA256 `
    -ReviewManifestPath $reviewedManifest
```

![FAST gives focused feedback. CANDIDATE binds local and native evidence, including Coverage JSONL for the MCP conformance gate. PUBLISH verifies the same candidate and its independent review before any separate publication action.](../assets/diagrams/validation-evidence.svg)

`-PlanOnly` displays the bound Git base, classifications, ordered plan, local
platform, and the hosted jobs associated with each gate. It runs no quality
tests. With an anchored `-ResumePath`, it reports evidence eligible for reuse
and reasons for invalidation. A native checkpoint still needs live readback
during execution. A PUBLISH plan shows the Candidate evidence it will verify
and schedules no quality gates. Selection compares the complete
working postimage with the Git base, including additions, deletions, bytes and
Git modes. `-ChangedPath` can add paths to FAST selection. Mixed changes take
the union of applicable checks. Keep local-only files outside the checkout
because compilers and tests can consume ignored files. The two standalone
smoke build outputs may exist as regular files on link-free paths.

Use FAST for development and CANDIDATE for the required local gates before
independent review. Before merge, verify the hosted integration gates for
the current pull request and merge tree. Release freezes and publication
retain their full release and supply-chain quality chains.
The [release lifecycle](prerelease-publication.md#release-lifecycle) consumes
the exact candidate run and its original artifact evidence. The publisher
revalidates their bindings without rebuilding or rerunning the candidate
matrix. Test audit, channel, continuation, evidence and public readback
failures with isolated fixtures and provider doubles.

Ordinary Markdown at recognized documentation paths, including status edits
and additions or deletions of guides, runs the documentation and link checks.
Recognized image formats under `docs/`, `assets/branding/`, and
`assets/diagrams/` qualify when project documentation references them and
the image versions pass the existing format and source checks. Generated and
embedded inputs, known technical documents, unusual modes and unclassified
changes use broader validation.
README and the build metadata guide also run the targeted release archive
naming contract against the actual documents. The positive and read-only
Smoke gates use a dedicated UTF-8 read fixture on both platforms and verify
its content, size, path metadata and the existing protocol and policy behavior.

A bounded Go test change selects its owning package. For implementation or
recognized fixture changes the runner uses the active Go package graph,
including reverse test imports and embedded inputs. FAST exercises the resulting
packages and their positive, negative and contract assertions. A recognized
validation-tool change in FAST selects the runner, applicable shell checks and
affected tool packages or fixtures. Unknown dependencies use the complete
suite. An unproven source, Git or artifact identity produces HOLD.

The MCP coverage inventory has file inputs outside the Go import graph.
The runner adds the quick `mcp-inventory` gate for test files in `cmd/server`,
the declared helpers in `cmd/mcpcheck/native-inventory-helpers.json` and
changes to `cmd/mcpcheck`. Unresolvable helper inputs select the conservative
plan. The full local matrix also runs `mcp-inventory` first on each platform.
A failure stops that platform before Coverage, Race, native directory
acceptance or other gates start. FAST folds a required `cmd/mcpcheck` package
run into the first gate when the package is already in scope.

CANDIDATE runs the local evidence needed for review. Ordinary documentation
retains its documentation and applicable contract checks. A bounded product
change runs focused native tests, documentation checks and static checks.
Changes to filesystem, authorization, configuration, protocol or host
lifecycle also retain local Build and Smoke, including startup and request
denials, and native Linux checks with focused Race. The server entry package,
named-root registration and discovery, and execution and operation policy
packages retain these checks for the contracts they own. Use the owning product
acceptance for additional local or host-bound evidence, such as an actual
service account, native filesystem workload or controlled resource measurement
when the change affects that contract.

Isolated doccheck and releaseaudit changes exercise their packages.
Publication tooling changes retain the release source audit, native contract
tests, provider mocks and security negatives. Release freezes, validation
infrastructure changes and unbounded Candidate changes retain the full local
matrix, including both native platforms, Coverage, MCP, native directory
acceptance, the applicable shell and snapshot fixtures and full Linux Race.
Hosted CI runs the full product regression and the required coverage,
conformance, race, large-directory and integration gates for every merge.

PlanOnly and candidate summaries list the local plan separately from the
integration requirements. A locally unneeded gate is
`NOT_REQUIRED_LOCALLY`. A successful result is `PASS` when executed or
`REUSED` with its original provenance. `REUSE_ELIGIBLE` in a plan records the
successful local admission of prior evidence without restoring artifacts.
`PENDING_HOSTED_CI` records work
still required before merge. The local PASS applies only to the local plan.
The reduced path depends on the reviewed integration workflow bytes. An
unrecognized workflow keeps the complete local quality matrix and identifies
the integration binding as HOLD. When changing that workflow, audit the
required gates and refresh its dedicated binding with the contract tests.

Coverage and MCP remain distinct gates. The composed MCP check consumes the successful
Coverage producer's original Go JSONL. It also accepts a restored producer
when the admission checks below succeed. The validation runner supplies the
`-coverage-evidence`, `-coverage-sha256`, `-coverage-bytes` and
`-coverage-origin` arguments to `mcpcheck`. See [MCP conformance validation](mcp-conformance.md)
for the native contract checks and evidence scope.

The BL-377 gate includes shared JSON validation, delimiter-inclusive framing,
bounded discard, lifecycle ordering, ID correlation, zero dispatch for rejected
requests, and exact limits for complete result and error frames. Run the
strict JSON and STDIO fuzz seeds with their package tests. For an exploratory
fuzz run, select `FuzzStrictJSON` or `FuzzSTDIOFrame` in its package and set
a finite fuzz duration and a task-owned Go cache.

On Windows, a CANDIDATE that requires Linux gates uses caller-owned native configuration JSON with
the required `distribution`, `user`, `task_root`, `go`, `lint`, and `pwsh` strings.
The root must already exist on a native filesystem below `/home`; tool paths
refer to existing native installations. These are local inputs, never repository
configuration or committed host paths. The runner uses the existing verified
source snapshot producer/extractor and creates one isolated local validation
checkout below that root. Authorize this local test-copy creation where your
workflow requires it. It does not stage, commit, change branches or contact
remotes in the leading checkout. No tool is installed or updated. On native
Linux, the same command runs directly against its native checkout:

```bash
python3 -B scripts/validation.py --mode CANDIDATE --work-root "$work_root"
```

The optional native `source_root` reuses a previously prepared validation
checkout below the same task root. Its base and recorded source bytes must
still match before a verified overlay is applied. Unbound or changed native
sources fail closed. Snapshots retain committed source even when a local
exclude rule matches it; ignored untracked files and sensitive names retain
their existing rejection rules. Candidate snapshots contain the resulting
files. The native stage checks the deletion list against its bound Git base
and removes only those tracked files from the isolated validation checkout.

Heavy Windows work and its WSL stage use one checkout-scoped Windows mutex.
They run sequentially with bounded package parallelism. Lightweight gates need
no heavy lock. Native Linux uses `flock` on the existing checkout directory
inode, opened through nonfollowing directory-relative descriptors. It creates,
opens and writes no resource lock file. Separate work roots automatically share
the same checkout lock; independent checkout directories remain independent.
An optional `--resource-root` remains a validated external resource path and
does not select the lock domain. An unavailable filesystem lock or changed
directory binding produces HOLD. A busy resource produces HOLD rather than
an uncontrolled retry. Never stop another developer's process to obtain a lock.

### Candidate continuation

Keep the same checkout and external work root. Retain the printed
summary SHA-256 separately from that run's directory. For a Windows candidate,
`-PlatformPhase local` selects the Windows gates and `-PlatformPhase native`
selects the native Linux phase. The default still selects both. A phase-only
run without the other phase's evidence returns PARTIAL and exit code 2. An
exclusivity hold before a gate starts can also leave completed gates to resume.

```powershell
./scripts/test.ps1 -Mode CANDIDATE -WorkingPath $workRoot -NativeConfig $nativeConfig `
    -ResumePath $previousSummary -ResumeSHA256 $previousSummarySHA256
```

The Python entry point accepts `--resume`, `--resume-sha256`, and, on Windows,
`--platform-phase local|native`. Native candidate runs can resume an anchored
summary in their own task work root. The Windows coordinator can continue a
bound native checkpoint in its original native checkout. Starting a new
phase still requires the existing resource and process guards. An unknown
child-process state cannot seed another attempt.

Resume checks provenance, the original Git base, the current deletion and
postimage bindings, platform inputs, ordered gate arguments and the full
admitted artifact inventory. It recomputes applicability after a correction.
Each retained gate keeps its original result, duration, artifact hashes and
digest-bound origin while its gate inputs and arguments still match. Shell
and snapshot gates can reuse evidence across independent Go test changes.
The Candidate identity still binds those changed bytes. Gates with wider or
unproven input dependencies retain their conservative source inventory.
Evidence from earlier schemas remains historical and requires a current run
before it can seed reuse under the current contract.
Coverage continues to bind the full suite's test assertions and the product
denominator. A release-tool test change invalidates an earlier repository-wide
Coverage result. MCP resume
requires the report, its `.tests.jsonl` sidecar and the matching Coverage
producer origin and log identity. A valid restored Coverage gate can feed a
fresh MCP evaluation. A newly executed or invalidated Coverage gate cannot
carry over an older MCP result. Evidence from one platform cannot satisfy
the other platform's dependency. The native
export must match the artifact inventory in the original native summary. Build
and smoke reuse requires their original binary and matching digest. Changes
to the source postimage or platform inputs invalidate the corresponding
local gate evidence.
A changed host environment on one platform does not by itself invalidate
the other platform's evidence. Native reuse requires the live native readback
of the complete native gate plan and its source and Git projection. Native
shell, fixture and smoke evidence also binds the external helpers and their
resolved loader objects. This includes the PATH-selected `python3` used by
the smoke scripts, its loaded modules and startup inputs. Unresolved or
overridden runtime bindings prevent reuse.

PUBLISH requires a runner-generated CANDIDATE PASS for every locally required gate,
including native evidence when required. It recomputes the plan from the
bound Git base and tested postimage and checks the independent review for that
exact Candidate. FAST results cannot satisfy PUBLISH. A correction can retain
applicable gate results while invalidating the review. PUBLISH starts no quality
processes and grants no external operation.

### Integration evidence before merge

The project requires **Project quality (exact PR head)**, **Test (windows)**,
**Test (linux)** and **Lint** from `.github/workflows/ci.yml`. Project quality
checks the exact PR head. Lint and the product jobs check both exact parents
of the pull request merge commit. The four **Regression** jobs run the full
native [Coverage suites](#product-code-coverage-policy), consume the same
Coverage execution for MCP conformance, and run Build, Smoke and platform
checks. The four **Native directory** jobs and two **Linux race** jobs run
independently of those jobs.

Both existing **Test** check names aggregate the product jobs and explicitly
require every dependency and the exact native execution record set to succeed.
They run the same check even when a
dependency fails or is skipped. The evidence consumer requires all underlying
jobs as well as both aggregate checks in the bound attempt. A targeted rerun
can diagnose a failed job. If the latest attempt omits jobs from the required
inventory, rerun the full workflow for merge evidence. The merge operator separately reads
the effective provider rules and satisfies all other required checks and
approvals, including the metadata and release-related checks where applicable.
Product CI, Metadata Regression, and the Current-Version Candidate PR workflow
accept `main` and `maintenance/<major>.<minor>`. Each maintenance version
component is zero or a decimal integer without a leading zero. Product CI and
Metadata Regression also run on pushes to these branches.

Before merge, read the current PR head, base and merge commit, its two
parents and tree in Git, and the reviewed workflow bytes on that merge commit.
Record the exact base branch name from the current PR. Read
the concrete pull_request workflow run and the jobs from its exact attempt
through the provider. Refresh these facts if the PR, its base or the run
changes. A push run, old attempt, incomplete or skipped job, or evidence
for another commit does not satisfy the project integration contract.

The existing Git/PR preflight can pass its separately hashed JSON readback to
PUBLISH as `-HostedReadbackPath` and `-HostedReadbackSHA256` (Python
`--hosted-readback` and `--hosted-readback-sha256`). With that readback,
pass `-HostedPRBase` and `-HostedPRNumber` (Python `--hosted-pr-base` and
`--hosted-pr-number`) from the independent live PR binding. These values
must come from the current provider state before checking the evidence.
The recorded candidate source base continues to govern local evidence and
may differ from the current PR base. Use the current published and reviewed
head as the local HEAD. Its Git tree must match both the tested postimage and
the current PR merge tree. Local-only PUBLISH continues to use the candidate
summary and independent review without hosted inputs. The readback contains
`target` (repository, number, state, draft, head, base, base_ref, merge,
merge_parents, merge_tree, workflow_sha256, latest_run_id, latest_run_attempt), `run` (repository, number, head, base, merge,
path, event, id, attempt, status, conclusion), and `jobs` (name, run_id,
run_attempt, status, conclusion). Source the facts from the fresh PR,
Git objects and provider run and job readbacks. PUBLISH checks the supplied
facts against the reviewed candidate and gate contract. Actual provider
rule enforcement, readiness and merge authorization remain distinct.

Each fresh run prints its summary path and SHA-256. The summary binds the gate
plan, source/test/vendor bytes and modes, executable hashes, Python identity,
OS, relevant environment hashes, process results and output artifacts.
The environment binding includes inherited Go and cgo settings as well as
compiler and pkg-config settings. Only their hashes are recorded. Changes
such as GOAMD64, GOARM64, GOROOT or CGO_LDFLAGS invalidate reuse.
Coverage records unrounded platform totals and a Go JSON test log with per-test elapsed
times. Timeout, missing exit state, output limits and unconfirmed cleanup do
not become PASS. Process ownership remains with the existing Windows and Linux
controllers. Regular packages use Go's default package watchdog. The dedicated
large native directory phase has its own bounded watchdog and process
controller. A timed-out gate cannot be reused as PASS.

The [process working-directory contract](security.md#process-working-directory-and-delegated-effects)
uses native Windows and Linux tests for typed policy inheritance, exact root
selection, directory type and identity, link and mount boundaries, exclusions,
configuration protection and drift. Test profile grants, risk, operand rights
and missing enforcement independently. Assert a denied request reaches the
injected non-executing dispatch sink zero times. Later owners must exercise
their actual delegated effects before activating a process route.

Retain the printed summary digest separately from the evidence directory.
`-EvidencePath` plus that digest permits reuse only when the complete required
plan, current bindings, successful results and every recorded artifact still
match. Windows reuse also probes the native source, toolchain and environment
without launching quality tests. Missing or modified evidence is rejected.
The reusable source inventory binds the resulting files, filesystem modes and
Git modes. With `core.filemode=true`, both tracked and new regular files
project the tested executable bit before staging. With `core.filemode=false`,
tracked files retain their index mode and new regular files project mode
100644. The separate index and commit checks still reject an incompatible
mode. Source reads reject links and Windows reparse points
in the file path, including parent directories. Linux opens files relative to
nonfollowing directory descriptors. Windows checks the resolved path on the
opened file handle before reading.

The binding also records Git blob IDs projected from the tested working
files. Git applies its built-in clean conversion, including line ending
normalization, to a short-lived private copy of the checked bytes under the
external work root. Git does not reopen the live source paths for projection.
Unbound per-directory attributes and external clean filters cause HOLD.

For change classification, a uniform Git CRLF checkout of LF text may remain
outside the change scope. The base and projected Git blob and mode must match.
The runner checks the actual bytes and regular-file mode against the effective
Git attributes and checkout settings. Explicit LF settings, binary inputs,
unproven text encodings, mixed line endings, and other checkout transformations
receive conservative handling. The checkout representation only affects scope
selection. Source and evidence hashes still cover the exact working bytes, so
an LF/CRLF switch can invalidate evidence even when the scope and Git tree match.

Before staging, an index entry can still match the original Git base. Any
staged change must match the tested Git blob and mode, or its tested absence.
Once HEAD advances, its complete tree and the index must match the tested Git
postimage. Staging or committing that same postimage keeps the evidence
reusable. The summary records deletions separately against the original Git
base and reuse verifies those paths are still absent, even when Git ignores
them after commit.
Hashes provide integrity against the retained anchor, not author authentication.

PUBLISH never starts a local quality matrix. It additionally requires the actual
independent Classic outcome JSON, its separately retained SHA-256 and the actual
reviewed technical manifest (`-ReviewManifestPath` / `--review-manifest`). The
portable outcome contract has exactly these fields:

| Field | Required meaning |
| --- | --- |
| `ContractVersion`, `EvidenceClass` | `1.0.0`, `CLASSIC_REVIEW_OUTCOME` |
| `TaskId` | Same work item as the reviewed manifest |
| `ArtifactClass`, `TransitionType` | Matching implementation or correction class and transition declared in the [public outcome validator](../scripts/validation.py) |
| `ReviewActorClass`, `SelfApproval`, `ReviewOutcome` | `CHATGPT_CLASSIC`, boolean `false`, `PASS` from the external independent workflow |
| `ClassicFocusedDeltaReviewOutcome` | `NOT_APPLICABLE` for a full implementation review; `PASS` for a finding correction |
| `HandoffSHA256` | Original reviewed transport identity, as a lowercase SHA-256 |
| `ReviewedPostimageIdentity` | Canonical identity of the actual reviewed technical manifest |
| `ReviewedCommitIdentity` | `null`; this entry checks content, not a Git operation |

The manifest uses `ContractVersion: "1.0.0"`, the same `TaskId`, `Entries` and
`TechnicalCandidate` with `Scope: "FULL_WORK_ITEM:<TaskId>"`, `BaseBindings`,
`DependencyBindings` and `PayloadBindings`. Entries plus dependencies must cover
the entire current checkout with matching bytes and applicable types/modes.
The reviewed payload must contain the exact successful validation summary.
An optional `RepositoryTree` binds the full Git path and mode inventory and
its tree ID to the projected Git blobs. The checkout bindings use the exact
native bytes, including CRLF where present, alongside the Git blob payload.
The portable validator checks this manifest independently of the reviewer
decision. This preflight grants no publication or integration authority.
For the content identity, replace optional entry `Path` with `TargetPath`, sort
entries and payload bindings by `Path`, serialize with sorted JSON keys, compact
separators and unescaped Unicode, then SHA-256 the UTF-8 bytes.

Unknown decision fields, including explicit TEST_ONLY, synthetic, fixture or
self-review markers, are rejected. The legacy three-field decision is rejected.
Tests exercise a nominal outcome only as an in-memory contract double; a real
PUBLISH success requires the actual external decision. This consumes the
human-governed assertion and introduces no reviewer authentication service or
private workflow dependency. Callers must not manufacture their own approval.
External workflow checks for the reviewed handoff, historical bases and complete
payload remain prerequisites. Git authorization, hosted CI, provider
reviews, immediate operation preflights and external writes remain separate.
Commit, packaging and context changes alone do not invalidate unchanged bytes.
Source, test, relevant dependency, toolchain, environment or gate changes do.

The wire mutation tests reuse only immutable, real captures within one test
invocation for byte and budget mutations. Every mutation still executes its
coverage, framing, secret, semantic, exact-byte and budget assertions. Registry
and case-plan changes always capture again. The positive gate still traverses
the full real filesystem and protocol matrix. No case, security negative,
coverage minimum or race requirement is removed.

The existing CI commands remain compatible and blocking. Local orchestration
does not activate a hosted workflow or claim hosted CI success.

## Test Commands

For native MCP revision/profile contracts, complete schema/wire snapshots,
completeness mutations and a reproducible focused report, see
[MCP conformance validation](mcp-conformance.md). Official execution limits are
reported separately from native results; this does not claim full conformance
or activate the candidate revision.

Catalog and entry changes use the existing wire-efficiency gate. Check every
affected exact revision, effective profile and transport, including field and
schema growth, unknown compositions, missing budgets and unauthorized calls.
Follow the [catalog acceptance binding](planning/implementation-contract.md#bl-215-catalog-and-entry-budget-binding).

Run all tests:

```bash
go test ./...
```

Run tests with the race detector:

```bash
go test -race ./...
```

The authoritative race gate runs on a platform with a supported race toolchain.
When a Windows host lacks a supported CGO/GCC race toolchain, report that
limitation explicitly rather than substituting a non-race run. Native Linux
`go test -race ./...` is required. Functional serialization, payload, fixture, and
budget-contract tests remain active under race; only the `testing.AllocsPerRun`
budget assertion is skipped because race instrumentation changes allocation
behavior. Ordinary non-race tests continue to enforce the unchanged allocation
budgets.

Run tests for a specific package:

```bash
go test ./internal/fs
```

Run focused MCP protocol tests:

```bash
go test -v ./internal/protocol ./internal/mcp/server ./internal/mcp/router ./internal/mcp/tools ./internal/mcp/initialize
```

Run tests with coverage:

```bash
go test -cover ./...
```

### Product code coverage policy

FlashGate treats coverage as direct product-quality evidence. Coverage does not
replace semantic assertions, security negatives, boundary tests, race tests,
integration tests, or platform-specific validation; a line being executed does
not prove that its behavior is correct.

The active native AMD64 coverage contract builds on the measurement introduced
by `BL-260`.

- Each native CI job requires at least 95% product statement coverage.
- Each instrumentable product package requires at least 90% statement coverage.
- The accepted native baseline can require more than the absolute minimum.
- Pursue 98–100% where new cases verify meaningful behavior.
- Add focused positive, negative, and boundary tests for new or changed
  product behavior and maintain the active gate.

`scripts/Test-GoCoverage.ps1` obtains the current module path from `go list -m`
and the active platform's transitive `./cmd/server` graph from `go list -deps`.
It sorts and deduplicates the module-owned packages, writes
`product-packages.txt`, and instruments exactly that package set with
`-covermode=atomic`. Development-only commands, vendored code, generated
artifacts, and test helpers stay outside the product denominator; the ordinary
`go test ./...` suite still executes repository tests broadly. The runner checks
the hard minimum against the unrounded statement ratio from unique profile
blocks, including when several test packages exercise the same product block.

Both native CI lanes compare the unrounded result with the versioned coverage
baseline. A lower baseline requires an explicit product-quality decision and
an updated measurement contract. See the [coverage methodology and baseline
procedure](development/code-coverage.md).

#### Coverage time budgets and resume

Local candidates and hosted regression use identical finite defaults on Windows
and native Linux. The package watchdog starts with each Go test binary. The
measurement budget covers inventory discovery, any compilation and package
scheduling, Go test execution, and confirmation of complete native artifacts.
The reporting budget covers the independently compiled layout, text and HTML
reports, package and total checks, and the baseline comparison.

| Scope | Default seconds | Maximum seconds | Python option | PowerShell runner parameter |
|---|---:|---:|---|---|
| Go package watchdog | 1200 | 1800 | `--coverage-package-timeout-seconds` | `-CoveragePackageTimeoutSeconds` |
| Full native measurement | 3000 | 3600 | `--coverage-measurement-timeout-seconds` | `-CoverageMeasurementTimeoutSeconds` |
| Reporting and baseline | 600 | 900 | `--coverage-reporting-timeout-seconds` | `-CoverageReportingTimeoutSeconds` |

Use positive whole seconds. The measurement budget must exceed the package
watchdog by at least 60 seconds. Allow for compilation and all packages when
setting it. `scripts/test.ps1` forwards these options to `scripts/validation.py`.
The direct `scripts/check-coverage-baseline.py --pwsh` entry point accepts the
same Python options. Candidate and PUBLISH evidence checks reconstruct the
selected plan, including any explicit budgets. FAST selection and unrelated
gate budgets retain their existing contract.

After Go exits successfully, the runner verifies the atomic profile and the
terminal Go test JSON events against the native `go list ./...` inventory. It
then prints a `CHECKPOINT` record with a summary path and SHA-256. Retain the
printed digest separately. If reporting is interrupted, pass that path and
digest through the existing `--resume` and `--resume-sha256` options
(`-ResumePath` and `-ResumeSHA256` in PowerShell). Resume verifies the same
source, tests, dependencies, native environment, tool identities, and measurement
arguments, plus the hashes and sizes of the raw artifacts. Reporting recomputes
the compiled layout, counts and baseline from these admitted bytes. A package
timeout, measurement timeout, missing Go exit proof, incomplete log or profile,
or drift requires a fresh measurement. Scope and resource guards apply when any
Go phase starts.

The measurement record binds the measuring Git revision and checkout bytes,
including tests and vendored dependencies, to native tool identities and the
effective Go configuration. The standalone PowerShell report and the Python
baseline entry point verify the same record against the live inputs. The
report retains the revision recorded by the measuring process. Standalone
coverage uses vendored inputs and uncached package tests. `GOFLAGS` accepts
the vendor, package parallelism and single-run settings used by the local
runner and CI. A standalone check of an existing report requires
`--measurement-sha256` from the completed measuring run.

MCP conformance consumes the log from a passing coverage report. The runner
binds that report to the completed measurement and carries the log SHA-256,
byte count and producer origin into conformance. The native AMD64 baseline
applies to the two qualified lanes. Native ARM64 acceptance reuses these
budgets and guards when its platform-specific coverage baseline is qualified
under its own contract.

Coverage reports remain platform-specific artifacts so Windows- and Linux-only
production paths cannot hide behind one blended number. Security-sensitive code
still requires explicit tests for authorization, confinement, disclosure,
limits, cancellation, cleanup, and race behavior even at 100% statement
coverage.

BL-100's `internal/capability` package also has focused statement coverage. Run
`go test -cover ./internal/capability` and exercise the package under the
native Linux race suite. Its tests cover exact IDs, invalid and conflicting
definitions, immutable sets, snapshot boundaries, all-rights evaluation,
declarative extension and simulated adapter parity. Keep the existing
platform-specific server coverage gate and STDIO snapshots and smokes.


### Shell script validation

BL-251 validates the complete repository shell-entry-point inventory rather
than a fixed file list. The Windows gate requires PowerShell 7.6.x (Major 7, Minor 6) and
`C:\Program Files\Git\bin\bash.exe`, parses every `.ps1` and `.psm1`, runs
Git Bash syntax checks for every `.sh`, validates strict UTF-8, line endings,
final newlines and supported Bash shebangs, and proves that validation did not
change repository status or script bytes:

```powershell
& {
    $workRoot = $env:FLASHGATE_WORK_ROOT
    if ([string]::IsNullOrWhiteSpace($workRoot)) { throw 'Bind FLASHGATE_WORK_ROOT first.' }
    .\scripts\Test-ShellScripts.ps1
    .\scripts\Test-ShellScripts.Tests.ps1 -WorkingPath $workRoot
}
```

The native Ubuntu gate uses only `/usr/bin/bash` and native standard tools.
Bind an existing caller-controlled directory on the native filesystem before
running the harness; the harness creates and removes only its unique scratch
subdirectory below that root:

```bash
work_root="$HOME/.cache/flashgate-mcp-shell-validation"
mkdir -p -- "$work_root"
export FLASHGATE_WORK_ROOT="$work_root"
/usr/bin/bash scripts/test-shell-scripts.sh
/usr/bin/bash scripts/test-shell-scripts.tests.sh
```

The persistent negative matrices cover an empty inventory, missing files,
invalid PowerShell and Bash syntax, wrong runtime paths or versions, invalid
repository roots, paths with spaces, stable inventory ordering, mutation
detection, bounded subprocess exit and timeout behavior, unconfirmed
termination without an unbounded stream wait, deterministic failure
classification, cleanup failure reporting, and a symlink shell entry point.
The bounded-process result records the PID immediately after a successful
process start. Its timeout regression validates the positive direct PID,
exit code 124, confirmed tree termination, absence of that concrete process,
and the case where timeout occurs before an optional child-authored PID file.
The PowerShell matrix covers both positive and negative cases. The Bash cleanup-negative
probe uses only its task-local fixture root and requires `Status: FAIL`,
`Cleanup: FAIL`, a nonzero failure count, a nonzero exit code, and exactly one
terminal status block. CI
runs both Windows commands after binding a verified PowerShell 7.6.x
runtime, and both native Bash commands on Ubuntu. PSScriptAnalyzer and
ShellCheck remain optional local enrichments: when they are unavailable and
installation is not authorized, the parser, native syntax checks, structural
policy checks, and positive/negative harnesses are the approved deterministic
alternative. Script changes still require the controlled native Linux gate
below before completion.

## Required Quality Checks

The documentation composite gate includes positive and negative fixtures for
all six human work-item statuses, stable BL identities and resolved canonical references.
Run it for backlog or release-scope changes; its status checks do not
alter technical result, review, authorization, artifact, or protocol states.

BL-173 exercises policy placement and required sections, rendered links
including the archive-safe README link, and canonical consumer acceptance.
The [documentation gate](documentation-quality-gate.md#coverage-and-rules)
includes positive and negative fixtures and accepts unchanged obligations
when a consumer's work-item status advances. Private reporting activation and
stable release evidence require their own operational verification.

Select local checks with the [validation entry point](#validation-entry-point).
The complete hosted regression uses both native platforms. A local validation
infrastructure change or release freeze still runs the full Candidate matrix.

Run the applicable Windows or native Linux shell-validation pair above when
PowerShell, Bash, CI, build, release, smoke, or validation scripts change.

On Windows, the build command is usually:

```powershell
go build -o build/flashgate-mcp.exe ./cmd/server
```

### MCP conformance CI gate

The conformance suite validates public identifier spelling and
schema/registry/runtime parity across revisions and profiles. The typed
configuration tests exercise the TOML naming and exact-key admission
contracts, including legacy names and table collisions. Apply the
[public naming acceptance](planning/implementation-contract.md#bl-387-public-identifier-contract)
when changing a declaration or projection.

The Windows and Linux regression jobs run `go run -mod=vendor ./cmd/mcpcheck`
with a fresh `-report` and the successful native Coverage log from that job.
This blocking step checks schema and catalog parity, exact snapshot bytes,
and required executable evidence without repeating the selected Go tests.
`TestMCPWorkflowPolicy` checks producer order, native matrix coverage,
failure propagation and the required check dependencies.
Use the [MCP conformance guide](mcp-conformance.md) for local reproduction
and intentional contract updates.

### Native runtime source gate

Run `go run -mod=vendor ./cmd/doccheck` from the repository and
`go test ./cmd/doccheck` for the focused fixtures. The existing blocking
doccheck CI step runs the source gate and checks the exact successor family
for every applicable active owner, including internal owners absent from
the public inventory. Public rows also have to agree with the owning
backlog task's applicability. No separate CI job or product dependency is
needed.

The source gate uses the Go toolchain to resolve non-test dependencies of
`./cmd/server` for the four released Windows/Linux amd64/arm64 configurations
with CGO disabled and default build tags. Fixed Windows metadata procedures
are permitted only in their exact reviewed source and platform bindings for
bootstrap checks, BL-107 symlink classification and BL-166 store security and
locking. The shared Linux `OpenLocalAt` and filesystem removal functions keep
their fixed `openat2` and `unlinkat` calls on released ABIs. Other procedure or
syscall IDs, generic function values and
alternate source paths remain denied by mutation fixtures. It inspects the active non-standard
Go sources, including reachable vendored packages. Development commands
such as `cmd/mcpcheck`, test files and ignored build-tag variants remain
outside these graphs. The checker fails on graph or source inspection errors
and detects process/loader imports and selected OS API references, including
renamed imports, function values and direct syscall escape hatches. Assembly
and linker directives that bypass this source inspection require separate
review. A sensitive package selector with a shadowed qualifier may be flagged
conservatively. Release-generated resource objects remain subject to artifact
verification.

This check covers the declared shipped Go graphs and recognized source
boundaries. It cannot establish executable identity, environment/argv safety
in a future approved launch site, kernel enforcement, packaged asset safety,
or arbitrary behavior hidden in external code or untested build variants.
BL-151 binds any future reviewed launch call to the exact central symbol,
package and platform and adds bypass negatives. BL-152 proves runtime
enforcement. BL-242 validates actual mode/artifact availability with no
interpreter dependency and keeps new shipped build variants covered.
Each adapter owner supplies the platform and behavior tests under the
[BL-220 binding](planning/implementation-contract.md#bl-220-adapter-acceptance-binding).

## Native Linux validation

Run Linux validation from a native Linux checkout on a native filesystem. A
checkout below a Windows mount such as `/mnt/c` does not provide authoritative
Linux filesystem, permission, symlink, signal, or cleanup evidence.

The portable native sequence is:

```bash
work_root="$HOME/.cache/flashgate-mcp-shell-validation"
mkdir -p -- "$work_root"
export FLASHGATE_WORK_ROOT="$work_root"
/usr/bin/bash scripts/test-shell-scripts.sh
/usr/bin/bash scripts/test-shell-scripts.tests.sh
test -z "$(gofmt -l cmd internal)"
go vet ./...
go test ./...
go test -race ./...
golangci-lint run
go build -o build/flashgate-mcp ./cmd/server
```

Run this sequence when a change affects Go or shell sources, CI, build or
release behavior, filesystem/security boundaries, platform-specific code,
tooling versions, or native process lifecycle. Purely editorial changes do not
require native execution unless they alter an executable instruction.

Record the actual tool versions and results. A failed technical check is
blocking; do not substitute Windows-mounted or synthetic evidence for a native
Linux result.

### Windows-to-WSL metadata and leak validation

Run the specialized metadata driver from Windows with an existing external
Windows work root and an existing, private native task directory below
`/home`. Both this driver and the native CANDIDATE stage require an ext4,
XFS or Btrfs mount proven from the open directory. Use a fresh output
directory inside Windows task scratch. Supply the distribution and, when
needed, the native account explicitly.

```powershell
./scripts/Invoke-NativeLinuxMetadataValidation.ps1 -WorkingPath $workRoot `
    -OutputRoot $metadataOutput -NativeTaskRoot $nativeTaskRoot `
    -DistroName $distribution -NativeUser $nativeUser -LeakValidationOnly
```

`-LeakValidationOnly` runs the specialized binary, metadata, artifact,
reproducibility and leak checks without repeating the full Go test, race and
coverage runs from CANDIDATE. A full specialized run requires native
PowerShell 7.6 on PATH and applies the native Linux AMD64 coverage contract.

Windows collects its current account, computer name, profile, checkout, Git,
task, work, temporary and output directories. It includes configured
`OneDrive`, `OneDriveConsumer` and `OneDriveCommercial` roots when present.
For other synchronization roots or working directories, pass
`-AdditionalPathFile` with a private UTF-8 JSON array of up to 32 absolute local
drive-letter directory paths. For example, an array can contain
`"D:/Working Copies/Shared Project"`. Omit the option when no additional
directories are relevant. No directory inventory is required.

The orchestrator passes a bounded context file in private Windows scratch.
The native scanner adds its own account, hostname, home, checkout, Git,
task, work, temporary and output directories. WSL resolves the actual
drive mounts. A missing, invalid or unresolvable required context fails the
run. The context supplies scan values only. The caller independently binds
the checkout, work and output directories.

The driver produces redacted v1 reports for standalone x64 and ARM64 binaries
and v2 reports for the two release archives and their sibling checksums. Before
writing `STATUS=PASS`, it verifies the output copies against the original
archive identities and report bytes. The archive comparison independently
establishes parity with the second build. Reports remain under `logs/`.

| Suffix in `native-summary.env` for `LINUX_X64_` and `LINUX_ARM64_` | SHA-256 identity |
|---|---|
| `ARCHIVE_SHA256` | Original release archive |
| `CHECKSUM_SHA256` | Copied sibling checksum file verified against the v2 report |
| `ARCHIVE_LEAK_REPORT_SHA256` | Copied v2 report verified against the producer report |

The PowerShell result identifies the complete native summary through
`SummaryPath`. See [leak report versions](artifact-verification.md#leak-report-versions).

## Test Strategy

The test groups describe the purpose of the evidence. A native Go test can
satisfy several groups in one run. FAST, CANDIDATE and PUBLISH govern when to
collect or verify evidence. PlanOnly reports where the gates run.

| Group | Proof |
| --- | --- |
| T01 Static analysis | Formatting, Go vet, lint and shell checks |
| T02 Documentation | Documentation inventory, links, metadata and archive-naming contracts |
| T03 Unit tests | Focused package tests and full native regression inside Coverage |
| T04 Contract tests | Positive and negative boundary, protocol, schema and fixture checks |
| T05 Security tests | Authorization, confinement, redaction and fail-closed regression |
| T06 Platform tests | Native Windows and Linux behavior, platform fixtures and locally bound hosts where required |
| T07 Integration tests | MCP, actual process and native filesystem composition |
| T08 Coverage | Native statement inventory, thresholds and accepted platform baselines |
| T09 Concurrency and race | Bounded lifecycle and concurrency tests, focused Race where required and full hosted Linux Race |
| T10 Large scale and performance | Native large-directory correctness, functional limits and separately selected latency, memory, resource or endurance measurements |
| T11 Build and smoke | Native binary, positive, read-only and negative STDIO and startup paths |
| T12 Release and distribution | Source audit, native metadata, reproducibility, leak checks, candidate and publication contracts |

Select tests by what they must prove. Use unit tests for local behavior,
contract and security tests for exact boundaries and denials, and native
integration for product composition and OS semantics. Keep large
native acceptance and performance benchmarks as separate phases with
independently bound inputs and evidence. Size fixtures to exercise their
required boundaries. Test watchdogs define execution limits. A product
deadline, resource limit or performance objective has its own product contract.

FAST uses the existing package and test-import reach. A change to a shared
product boundary or unknown dependency reach needs the conservative
applicable matrix. Candidate gates reuse original results only with matching
source, tests, dependencies, toolchain, environment and gate plan. The
Coverage and MCP gates share admitted JSONL without a second local test run.
This reuse does not replace native acceptance, release, or independent review.

### Directory checks by purpose

| Phase | Checks |
| --- | --- |
| Regular native and MCP | Both revisions, 8-file exact entry, scan, result and frame boundaries, one-below denials with no partial result, and a 129-file complete multi-batch listing |
| MCP output contract | A test filesystem supplies a complete in-memory list above the incoming JSON token budget. The registered product adapter, revision envelopes and STDIO transport emit the complete result for both revisions. |
| Large native directory acceptance | Both revisions list one fixture of 33,000 real files on Windows and Linux, on AMD64 for the local Candidate and on AMD64 and ARM64 in Hosted CI. The full catalog, authorization, filesystem and result path verifies all records, ordering, envelopes, exact bounds and LF framing. |
| Performance | A separate benchmark binds the workload and records time and resources. A native acceptance PASS carries no performance target. |

Full local CANDIDATE and all four hosted native directory jobs execute the large
fixture through `cmd/mcpcheck -native-directory`. The test-only build tag excludes
that fixture from ordinary `go test ./...`, FAST, Coverage and the ordinary
race suite. The regular tests still exercise the same native listing and
protocol paths under Coverage and race. The time limits for the Go test
package, the command, and the outer controller are 60, 64, and 65 minutes on
Windows and 35, 39, and 40 minutes on Linux, respectively. These limits apply
to the native test workload. Each required invocation retains the report and
original JSONL. A missing, skipped, cached or failing revision blocks PASS.
See [MCP conformance](mcp-conformance.md#run-and-report) for the corresponding
standalone commands and evidence.

The BL-378 completion matrix runs on Windows and native Linux. Transfer
fixtures cover empty, exact and multi-block extents, early EOF, no
progress, bytes with a failing read or write, close failure and detectable
source changes. Check create and overwrite independently against the native
destination. Verify cancellation before mutation, during bounded work, and
after a confirmed effect with unavailable result. The existing policy and
MCP matrices cover independent operand rights, protected presence and
absence, audit-intent denial, receipt admission and unchanged success
schemas. Inspect the error and audit projections independently of the
filesystem outcome. The documentation gate checks that applicable future
owners carry explicit BL-378 acceptance in the backlog.

`TestNativeIOFaultReceipts` binds a focused catalog to the production
filesystem dispatch, audit store and MCP server on both platforms. The same
cases qualify legacy session requests and stateless
requests under their respective test revision policies. The test checks
source and destination bytes independently of the receipt. Native test seams
cover early EOF, short write, a write error with bytes, uncertain create and
truncate results, close failure, cancellation and release failure. Denied
source or destination access and insufficient receipt space exercise the same wire and
audit path before mutation. The production catalog cancellation tests
check preauthorization cancellation and deadline expiry. The dispatcher
test independently checks cancellation between authorization and backend
dispatch. The production composition separately verifies audit-required
intent and native poststate on both revision paths.

### Unit Tests

Unit tests are required for:

- configuration loading
- path validation
- filesystem operations
- MCP protocol routing
- tool execution

### Filesystem Tests

Filesystem tests use:

```go
t.TempDir()
```

This ensures that tests do not modify real user data.

Test helper functions may use `os.WriteFile`, `os.ReadFile`, `os.MkdirAll` and `os.Stat` to create and verify test fixtures.

This is allowed in tests.

Runtime tool filesystem access goes through `internal/fs`. The one-time
`internal/config` bootstrap can read the selected role-bound configuration
and the trusted OS account mapping for its default path. This source read
uses native handle and identity checks independently of data-root PathGuard.

### Security Tests

Security tests must cover:

- path traversal
- absolute path rejection
- sandbox escape attempts
- destructive operation defaults
- overwrite behavior
- recursive delete behavior
- JSON-RPC message and tool argument limits
- filesystem read, write, list, copy, and recursive delete limits
- diagnostics redaction

On native Windows, `TestWindowsPolicyComponentMetadata` checks directory
and regular-file classification, missing and non-directory ancestors, and
fresh hidden-attribute enforcement. Run it with the existing Windows link,
short-name, configuration protection, and native list revalidation cases.
Use `BenchmarkWindowsPolicyComponentMetadata` to compare the cost of the
two ordinary-component query sequences on the same host. Record fixture
creation separately from the benchmark and from the native MCP request
comparison. Retain the full native directory-budget test on both MCP
revisions for acceptance.

`TestWindowsCapturedLinkComponentObservesCurrentType` verifies that the
ordinary link observation follows the current entry type and handles absence.
`TestWindowsPreparedRootResolutionReobservesPath` checks that the prepared
root route detects a missing root. Keep the existing link, exclusion, audit
and directory revalidation cases in the Windows and Linux test matrices.
Assess directory performance through the existing native MCP route and
record fixture, request, package and total process time separately.

#### Catalog denial audit checks

`TestCatalogAuditRecorderBinding` covers shared recorder and policy
identity, mismatched bindings, disabled auditing, default-route compatibility,
and the distinction between an ingress error and an operation decision.
The `catalog-denial-audit` subtest of
`TestBL110IndependentPrincipalsUseOneEffectiveMaster` checks the same generic
error for unknown and policy-hidden entries, one opaque decision for each
request, and normal decision and outcome records for an admitted call.
These fixtures use isolated recorders with an in-memory sink and check the
emitted records when run.

Native validation uses the production direct STDIO and root-discovery audit
controls, including `TestProductionAuthorizationAudit` and
`TestNamedRootDiscoveryAudit`. Run the applicable audit failure-policy
checks under the existing production and candidate revision policies on
Windows and Linux. Bind the actual store records and request correlation to
the native run. See the [catalog audit contract](audit-lifecycle.md#catalog-denial-auditing).

### Integration Tests

JSON-RPC smoke tests exercise the built server binary over STDIO with a
separate TOML fixture. On Windows, set `TMP` and `TEMP` to a test directory
that the native loader can resolve. Its parents must satisfy the same
[configuration source checks](configuration.md#source-and-trust) as the
server's normal configuration.

On Windows:

```powershell
.\scripts\smoke-jsonrpc.ps1
.\scripts\smoke-jsonrpc.ps1 -ReadOnly
.\scripts\smoke-jsonrpc-negative.ps1
```

On Linux:

```bash
bash scripts/smoke-jsonrpc.sh
bash scripts/smoke-jsonrpc.sh --read-only
bash scripts/smoke-jsonrpc-negative.sh
```

Run fail-closed startup validation on Windows:

```powershell
.\scripts\smoke-startup-negative.ps1
```

On Linux:

```bash
bash scripts/smoke-startup-negative.sh
```

The default smoke validates `initialize`, the exact ten-tool `tools/list`,
`list_directory`, `read_file`, existing and missing path metadata, and
`move_path` rename behavior. It checks closed envelopes and one text block
per current tool, exact file text with size-only metadata, a directory text
summary with structured entries, and compact JSON parity for small metadata.
The read-only variant verifies the exact five-tool profile and tests generic
Invalid params for all five write-capable names. The negative smoke covers
removed names, request errors, notification silence, and safe traversal denial.

The startup-negative smoke covers invalid root shapes, the removed development
and read-only keys, an unknown profile, missing and file roots, a valid absolute
root, exit codes, empty stdout, safe stderr categories and cleanup.

GitHub Actions runs explicit `write`, default `read`, negative JSON-RPC, and
startup-negative smokes on `windows-latest` and `ubuntu-latest`. Smoke scripts
clean up per-run artifacts and capture server stdout as JSON-RPC.

Limit and redaction behavior is primarily covered by Go unit tests. Additional limit-negative smoke coverage can be added later if it can be done without broad smoke-script refactoring.

The [MCP conformance gate](mcp-conformance.md) compiles both schemas for every
registered tool and checks functional inputs and successful wire results in
each revision/profile. The same run compares the full registry to the catalog,
including complete input/output schemas and explicit boolean annotations.
The gate observes dispatched operation keys and validated result
variants on the effective catalog path. It binds each declared operation and
result pair to executable revision/profile fixtures and budgets. Operations
can share results, and a pair can have more than one fixture. The gate tests the declared wire locations
separately from `outputSchema`. Tests cover
rejected mixed object/part results, multipart byte counts, pre-serialization
limits, and lossless UTF-8 or explicit encoding failure in both profiles.

For changes to public tool definitions, run the pinned offline
[TDQS gate](planning/implementation-contract.md#bl-386-tool-definition-quality)
against the affected conformance snapshots. The local lint command is
`python -I -B scripts/tdqs-lint.py --work-root <external-work-root>` in the
documented Windows x64 CPython environment with the pinned lock installed.

The `tools/list` wire test verifies all schemas and annotations against the
five-tool read and ten-tool write fixtures for each covered revision.
See the [current wire measurements](../benchmarks/README.md#deterministic-wire-efficiency)
for complete response sizes and the distinction between response and result
bytes. Historical fixtures and budget ceilings retain their own meanings.

Run the BL-214 deterministic wire checks with
`go test -mod=vendor ./cmd/server -run '^TestMCPConformanceWireEfficiency' -count=1`.
The ordinary suite checks registry variant and budget parity, real STDIO frames
under production and candidate policy, independent semantic bytes, observed
copies, and synthetic delivery costs. Negative tests exercise the same gate.
See the [benchmark wire contract](../benchmarks/README.md#deterministic-wire-efficiency)
for accounting, budget updates and future producer bindings.

BL-205 uses the same executable cases and budget bindings. Each STDIO case
requires one compact UTF-8 JSON-RPC object and a terminal LF. The gate
measures the unmodified frame and independently checks the decoded envelope,
semantic body and payload placement. Its exact expectation comes from the
accepted compact fixture, response envelope and framing. The current
deterministic fixtures allow zero byte tolerance. The existing hard wire
ceilings still apply alongside this regression check.

The per-tool cases record applicability for all active BL-203 categories.
They exercise portable domain errors on a temporary filesystem and inject
permission and cross-volume errors at the filesystem interface to reach the
real adapter without relying on host ACLs or mount layout. Protocol cases
exercise malformed requests, invalid outer parameters, unknown and removed
names, hidden tools, unsupported methods and revisions, and generic internal
errors. The production and candidate-policy paths each run with both
current profiles. Synthetic deliveries remain measurement fixtures.
Future changes follow the [owner acceptance gate](planning/tool-adapters.md#22-implementation-and-activation-gate-for-productive-routes).

#### Filesystem name projection checks

The filesystem and MCP conformance fixtures check exact round trips for
admitted Unicode names, including a literal U+FFFD. Cover successful lists,
stat of admitted names, and the existing missing-path result. Retain the
existing policy, scan-limit, and result-limit cases.

The result-object tests exercise the encoding guard and size-limit precedence
with in-memory results. The wire cases inject a filesystem encoding error to
check the normalized category, redaction, absence of a success payload, and
the existing error budget for listing and metadata. The wire inventory
requires both cases under the production and candidate revision policies and
their existing profiles.

Native validation checks filesystem admission and failure ordering separately
from result-object and injected-error tests. On Linux and Windows, exercise
applicable success, filtering, denial, missing-path, and resource boundaries.
Verify whole-list failure and the absence of partial data where native name
projection fails. Retain the package and MCP evidence for each platform and
revision policy. See the [filesystem projection contract](adr/filesystem-abstraction.md#filesystem-name-projection).

### MCP Compatibility Testing

`internal/protocol` strictly decodes the
[advertised revision matrix](mcp-protocol-matrix.json), rejects unknown,
duplicate, trailing or unsupported entries, and checks the exact platform and
architecture targets against the direct STDIO revision policy. `cmd/server`
checks its measured profile admission against the same matrix. Focused
`internal/mcp/initialize` tests cover the supported
proposal, an unsupported valid proposal that receives `2025-11-25`, and invalid
params. `cmd/server` exercises both proposals and the modern
`server/discover` method through the real JSON-RPC STDIO server path, including
protocol-only stdout and exact current capabilities.

Adding a revision is a breaking/upgrade gate: first implement its own opening,
dispatch, negotiation/error, positive, negative, and cross-revision wire
contracts; then pass the existing compatibility, conformance, schema, security,
platform, and documentation gates. Only then add it to the advertised matrix.
The matrix contains current support, not planned revisions.

Both direct STDIO revisions are covered. DTO tests, the project-local
decoder, unwrapped negative fixtures, and the wire tests
verify FlashGate's result subset. Successful results have a structured object
and the blocks declared for their variant. Expected failures have
`isError:true` and a single normalized error text block.

The `2026-07-28` wire tests exercise direct STDIO discovery, per-request
metadata, optional client info, response identity, supported version
errors, private positive and zero freshness hints, and absent Tasks and
subscriptions. Measure catalog field totals, tool count, escaped
instructions, JSON-RPC overhead and the delimiter-inclusive frame using the
effective profile. Check seeded fingerprint references independently of the
runtime encoder and exercise current authorization after view changes.
The BL-204 and BL-212 checks provide the native conformance and schema
baselines. Official execution is tracked separately.

### Portable agent skill

Run the focused agent skill and CLI tests on Windows and native Linux before
the bound candidate validation. Use an isolated, user-owned project fixture
with secure native permissions, with temporary output outside the checkout.
Check the source tree, ZIP and embedded manifest for exact content parity.
Use the existing UTF-8 bytes divided by four estimate for the discovery,
strategy and reference budgets. Measure the binary delta on identical
toolchains, flags and release metadata.

Exercise status, install, identical install, update and removal. Verify that
a denied path, foreign or modified installation, reparse or linked entry,
unsupported client or unresolved transition prevents unsafe changes.
Exercise a prior bundle installed through the manager. Reject independently
rewritten manifests, a missing receipt and byte-identical replacements.
Check that a concurrent replacement, a blocked move or a changed backup
preserves the original bytes and does not report a confirmed effect. Check
that normal STDIO startup does not enter skill management.

For runnable examples, build a release-equivalent binary for each native test
platform in the external work root. Set `FLASHGATE_SKILL_CANDIDATE_BINARY`
to its absolute path and run
`go test -count=1 -v -run '^TestBL350InstalledBinary$' ./cmd/server`. Retain its
binary digest, build metadata, negotiated production revision, effective
catalog and test output. The test installs into an isolated project, reads
the example from the installed bytes, and exercises the native CLI and STDIO.
Its cases cover an admitted bounded read, direct denial, restrictive catalog,
unavailable optimizations, a read limit, passive and active diagnosis and a
simulated lost mutation receipt reconciled with an admitted read. Coverage of
consumer behavior with and without guidance uses deterministic fixtures.
Agent evaluation and actual client loading require their own evidence.

The native candidate test also runs all six offline CLI forms, checks their
management JSON and binary ZIP bytes, and exercises typed refusals before
effects. Run it alongside the process projection and STDIO parity fixtures.

### Profile instructions

The BL-216 native coverage and budget tests use independently specified
instruction snapshots for the read and write views under both entry revisions.
They check selected variants, missing bindings, general guidance for an empty
view, private-data omissions, the decoded UTF-8 limit, the encoded result and
the complete STDIO-LF frame. The BL-323 startup benchmark records allocations,
instruction bytes and approximate tokens. Doccheck enforces the cutover
owner dispositions even after a later status change.

### Runtime diagnostics

The BL-382 native coverage and budget tests compare global and tool-specific
exclusions with independently specified ordered catalogs. They exercise a
valid denied call before discovery, a separately hidden tool, an allowed
mutation and native post-state. The diagnostic negative verifies denial
without a file effect. The retained-state test changes only the selection
and checks that an old request and a newly excluded retained origin are both
denied before lookup.

The focused selection acceptance tests exercise the ordinary and special
forms of write, copy, move and delete, including global and tool-specific
exclusions. They verify the empty catalog, protected root metadata,
strict request handling and correlated audit decisions and effects when
clients supply hints. Retained-state cases verify denied actions and origins,
compatible reuse after an unrelated exclusion and release of the object lease.

`BenchmarkBL382Selection` reports full STDIO scenario cost, allocations and
actual catalog frame bytes for the measured restrictive profiles.
`BenchmarkBL382CompileSelection` separately measures selector compilation.
`BenchmarkBL382Dispatch` compares the same admitted native lookup with a
baseline and a restricted policy after startup.

Run `TestCheckCLI`, `TestBL380Coverage` and `TestBL380Budget` in
`cmd/server` on native Windows and Linux with a task-owned fixture root.
The BL-323 Go proof binds `BenchmarkBL380Runtime` and the named
`check:passive` and `check:files` subtests to independently expected
revision, backend, effective admission, bytes, finalization and poststate.
The BL-223 proof runs `check:trusted-configuration-override` through
`BenchmarkBL223TrustedConfig`, `TestBL223Coverage` and `TestBL223Budget`.
It verifies an explicitly selected trusted configuration and fail-closed
admission of an absent override within the diagnostic collection budget.
The active coverage workload tests the recorded audit denial and the
aggregate safety findings beyond the detail limit. The one-root fixture
budget is ten seconds and 4096 bytes of output. Never exercise active
diagnostics against user data to qualify a build. Doccheck enforces the
diagnostic owner bindings and consumes the native BL-323 budget and coverage
proof for both baseline workloads. Activated consumers also qualify their
named diagnostic workload in their own proof through that same gate.

### Benchmarks

Use the [benchmark coverage inventory](../benchmarks/README.md#coverage-inventory)
for the current V2 workflows, effective catalog profiles, conformance
fixtures, wire budgets and Go benchmark definitions. The V2 validator rejects
incomplete operation sequences, same-length substitutions, wrong operands,
catalog drift and fabricated aggregates even when size limits pass.

Use the [V2 artifact validation command](../benchmarks/README.md#reference-workflows)
for a retained V2 result. Historical platform artifacts remain on the V1
validator and retain only their historical qualification.

The native `copy_path` tests and deterministic wire cases exercise the product
operation and its result. Native copy and search performance workflows belong
to the backlog owners named in the coverage contract. For applicable changes,
run the targeted native, wire, qualification and budget gates. The general Go
benchmark command runs in-process workloads and produces diagnostic metrics.

```bash
go test -bench=. ./...
```

#### Historical platform artifact tests

The deterministic benchmark tests also enforce the exact tool-profile and workflow measurement sets, the six payload/allocation budgets from `benchmarks/budgets.json`, initialized-notification framing, initialization-result validation, zero `scanned_bytes` for ordinary reads, partial Linux procfs metrics, host-path redaction, and clean versioned artifacts. Windows and Linux artifacts are each strictly decoded and independently reevaluated only after the canonical hard/soft workflow sets and all positive soft limits have been validated fail-closed. Their complete resource, sample, exit-status, stderr, general warning, unsupported-metric, provenance, and deterministic cross-platform parity is then compared. The validator rejects unknown or duplicate fields, missing required fields, wrong types, nulls, trailing values, stale or fabricated embedded budget results, incomplete/unknown/zero soft budgets, hard-budget manipulation of either or both artifacts, and schema-invariant violations. Runner result construction stores soft budget messages only in `budget_evaluation`; production-path tests cover dual-platform, Windows-only, Linux-only, and no-soft-warning results through the complete platform gate. General result `warnings` remain reserved for non-budget runtime warnings and fatal in clean versioned artifacts, while matching soft budget warnings remain review-only and recomputed hard failures remain fatal. Platform baseline generation is a separate two-phase operation after the implementation commit. The diagnostic wrappers recognize `-RecordBaseline` and `--record-baseline` only to reject them fail-closed before any Go invocation or write. All explicit and Linux-default output names are physically checked; protected-directory aliases and existing final symlink/reparse targets are rejected. The runner additionally binds the validated parent with `os.Root`, writes through one exclusively opened temporary-file handle, and publishes by handle-relative rename without following the final target. Tests cover protected parent aliases, noncanonical final links to both platform baselines, broken links, hard-link aliases, late target/output-parent/protected-directory exchanges, regular diagnostic output, and invariant baseline hashes.

Tests, builds, vet, lint, protocol smokes, and parser checks provide functional
evidence. Their incidental timing and resource observations are diagnostic.
Qualified performance runs require the host state and bounded execution
described in the [benchmark guide](../benchmarks/README.md#measurement-environment).
Record start and end timestamps, time zone, and host observations with the
results. Admission depends on observed load, resources, and stability at every
required gate. Preserve rejected runs for diagnosis and exclude them from
approval, regression comparison, and budget tuning.

## Current Tested Packages

Profile tests verify exact grants and derived risk, snapshot isolation, and
read and write discovery and calls on one or more named roots. Startup tests
reject unsupported compositions and missing or over-budget wire bindings.
The wire gate tests reference read payloads at 64 KiB. The instance retains
its separate file and protocol limits.

Currently tested:

- `internal/config`
- `internal/diagnostics`
- `internal/security`
- `internal/fs`
- `internal/protocol`
- `internal/mcp/server`
- `internal/mcp/router`
- `internal/mcp/transport`
- `internal/mcp/initialize`
- `internal/mcp/tools`

## Version 1.0 Planned Validation Matrix

The sections below define acceptance for current shared filesystem controls
and additional Version 1.0 gates.

### CLI, exit, and duration acceptance

BL-223 exercises the real Windows and Linux executable for zero-argument and
explicit STDIO parity, existing information and diagnostic commands, scoped
help, invalid arguments, known disabled modes, and typed exit status. Assert
no file or host effects on rejection, no alternate mode selection, and no
additional per-request dispatch. Retrofit the direct process callers, checks,
smoke scripts, CI, and documentation against the same category table.
Exercise successful service-state queries independently of the state they
observe in the native service owners' tests.

Use the [ADR-014 exit table and precedence](adr/runtime-modes.md#process-exit-contract)
to exercise these native distinctions:

- Normal transport closure with verified cleanup returns 0. Internal fatal
  initiation with verified cleanup returns 1. Failed or late cleanup that
  FlashGate can report returns 194 even when initiated by a fatal failure.
  Assert the first initiating reason, secondary deadline evidence and one
  observed cleanup. Keep externally forced or unknown termination separate
  from any FlashGate-returned exit code. The direct host passes its one
  absolute deadline to the current audit cleanup. The audit flush budget can
  shorten that cleanup. Domain and cross-mode phases remain with their
  respective owners.
- Missing configuration, malformed selected configuration and rejected
  effective profile return 6. Invalid invocation syntax returns 2.
  A recognized disabled route returns 3. Prove no alternate launch or
  protected effects in each rejection.
- A verified pre-effect conflict returns 193. An attempted management request
  with partial or unverified effects returns 195. No process status authorizes
  retry or fallback.
- Exercise service grammar and status-result fixtures before native
  activation. Verify that every recognized management verb returns 3
  without reaching a native manager. Exercise SCM and systemd when
  separately enabled. Use authorized install, uninstall, start, stop and
  status fixtures and test denial before effects. A successful status query
  of an installed stopped service returns 0 and reports the stopped state.
  Test a live-service requirement against a stopped target and verify its
  distinct exit. Verify the approved bounded manager recovery and zero
  implicit service changes across packaged modes.
- In the actual setup and active-file diagnostic flows, assert that the
  same `--path` meaning applies to the absolute setup directory and the
  relative diagnostic operand. Reject the wrong form before effects while
  keeping logical root selection and configuration selection independent.
- Exercise all six shipped `skill` routes through the new dispatcher on
  Windows and Linux. Cover all accepted client selectors, executing-account
  scope and an explicit absolute project. Assert management JSON, exact
  binary export and scoped help alongside denied syntax, protected or foreign
  targets, verified conflicts and incomplete effects. Preserve native skill
  receipt, recovery and no-startup-effect checks. Verify client guidance
  and bundled examples against the actual installed binary and typed exits.

BL-399 tests typed duration equivalence and exact conversion across parser,
schema, config and the audit consumer on native Windows and Linux. Cover all
units, field bounds, default preservation, malformed input, overflow, and
zero and null policy. Prove that migrated settings produce the same effective
limits and that invalid input produces no activation or effect. Preserve
the output and benchmark contracts. Run affected authorization and
configuration protection gates with negative fixtures before activation.

### Planned first-run readiness acceptance

BL-395 and BL-263 bind clean installation to the exact release archive,
including the configuration template, executing user, trusted configuration
and verified native default root. On Windows and Linux test both supported
architectures. Exercise the real MCP initialize sequence, effective catalog
and representative allowed and denied native calls. Compare protected and
unrelated state before and after the allowed, denied and interrupted cases.
Include idempotent setup, upgrade, missing roots, manual configuration and
explicit alternate roots. Verify protected paths, the native identity of
the initial root and the rights of later roots independently.

BL-396 qualifies complete and equivalent text/JSON semantics, bounded
selection and disclosure against native backend, profile, root and catalog
fixtures. Measure actual observed results and prove no active effects on
passive routes. BL-388 qualifies the authorized MCP projection with actual
authorization, exact revision and complete frame limits.
BL-373 qualifies configuration administration and rollback across authorized
offline CLI and admitted MCP paths. BL-397 qualifies selected native clients
and profiles using a real connection and bounded workflow, including failed
connection, denial and preservation of foreign settings. BL-383 evaluates
bundle compatibility against the exact artifact and native provisioning.
These acceptance checks apply when the corresponding owner delivers or
claims support. Static documentation validation alone establishes no native
product readiness.

### Per-root link policy acceptance

Run configuration, PathGuard, native filesystem, root and MCP tests for strict
boolean inheritance/override, unused definitions, retired global-key denial,
mixed and overlapping IDs, default deny, relative/absolute targets, escaping
chains and cycles. Prove every existing operation preserves root rights,
file-type matching, selected-source protection and resource ceilings.
Include directory-alias parents and targets containing an unresolved alias
before `..`, with a permitted lexical decoy and a denied actual target. Verify
complete snapshots and drift detection, bootstrap parity, allowed leaf namespace
effects and denial before every read, disclosure or mutation effect.

Use deterministic native interception to exchange link, parent, source and
target immediately before Open, truncation, create, unlink or rename. Denied
reads/copy sources expose no protected bytes; denied output paths have no
premature truncation or creation. Check unchanged siblings and backend/MCP
denial parity with allowed extensions. Windows covers junctions and a native
unknown reparse tag, plus deterministic hidden-attribute changes on selected
files, parents, intermediate ancestors and opened roots. Structural hidden
descendants must remain movable/deletable without granting hidden selection.
Cover leaf-link namespace parents distinct from target parents, and preserve
directory-link target contents under either recursive-delete flag. Inject a
relative link after directory-move preflight and before native rename; deny
the projection without creating the destination. Prove preflight and final
tree scans consume one aggregate SCAN budget at its exact boundary.
Linux covers same-device bind mounts in an isolated
mount namespace where the host permits it. Record unavailable privileged
fixtures as unexecuted, never PASS. Run native Linux race, both platform
coverage gates and the unchanged conformance/catalog/wire/source gates.
See the [BL-107 acceptance contract](planning/implementation-contract.md#bl-107-per-root-symlink-and-reparse-policy).

### File-type policy acceptance

Run `go test ./internal/config ./internal/roots ./internal/fs ./cmd/server`
on native Windows and Linux, plus the normal coverage, race and full quality
gates. The file-type fixtures exercise absent versus empty configuration,
unrestricted mode, independent inheritance and root overrides, extensionless
defaults, invalid and unused policies, duplicate tokens and immutable snapshots.
Matching covers ASCII case, compound suffixes, hidden/extensionless names,
deceptive suffixes, Unicode lookalikes and native ambiguous spellings.
Native Linux compatibility fixtures exercise literal colons, backslashes and
trailing dots/spaces through all eight operations with absent and unrestricted
settings, including directory effects and a restrictive-policy root reset.
Contrast restrictive policies, and retain root escape, selected-configuration
alias and special-object denials. Native Windows device/ADS/trailing mappings
must remain denied even without an effective file-type restriction.
Also prove unrestricted Windows access to native-compatible DEL/C1 characters,
with restrictive portable policies continuing to deny those names.

All eight operations are covered through direct filesystem and root-registry
calls and MCP wire integration. Prove omitted list entries still consume scan
budgets, stat denial is not NotFound, denied source/target/overwrite routes
preserve bytes, and recursive delete/rename preflight has no partial effect
on a detectable denial. Exercise allowed structural directories and siblings,
exact root IDs, cross-root prohibition and protected configuration aliases.
Use deterministic prepared-path, opened-object and late-link-swap cases at the
real effect-check helpers, not timing alone. Native Windows covers short-name
aliases, case, junction denial and trailing/stream/device spellings; Linux
covers actual special objects and deceptive names. Record an unavailable
native alias API rather than replacing it with a synthetic success.

Keep default configurations, BL-104 access, BL-105 limits, PathGuard and current
MCP/catalog/wire budgets in regression. No productive external backend is
activated; constructor/binding negatives deny unsupported policy composition.
Later backends and tools own their additional native enforcement evidence.

### Resource limit acceptance

BL-105 exercises the shared exact parser and canonical formatter with English
grouping, SI/IEC bits and bytes, fractional flooring, invalid types, overflow
and exact roundtrips. Config tests cover every size field, global ceilings,
unused policies, per-field root replacement, immutable snapshots and strict
legacy-key rejection. Filesystem and MCP tests cover two roots, filtered and
tree scan exhaustion, shared write/copy caps, protected operands, exact serialized
result sizes, escaping, pre-effect receipt denial and complete wire framing,
including the existing disabled candidate revision's completion metadata.
Native Linux tests read a zero-size procfs file to reject both truncated and
unproven exact-ceiling reads while allowing a complete read below the scan
ceiling. Existing regular-file fixtures retain exact-ceiling acceptance.
Meter tests cover cumulative exhaustion, concurrent root-bound reservations,
idempotent release, cancellation and simulated external hard-enforcement denial.
Use the existing Windows/Linux coverage, race, conformance and wire budgets;
these fixtures do not activate productive external processes or new tools.

### Named policy and root access acceptance

Run `go test ./internal/config ./internal/roots ./cmd/server` for strict
flat TOML decoding, reserved namespaces, retired syntax rejection, named
policy overrides, empty lists, safe defaults, exact IDs, snapshot matching
and pre-dispatch denial across the eight operations. Exercise the native registry
through overlapping and aliased roots and verify that denied operations leave
the target unchanged. Run the STDIO profile and named-root regressions for
both grant layers, redacted denials, and unchanged wire schemas. Test a root
with greater declared rights than the effective profile and the independent
risk ceiling. Positive mutation fixtures, smokes, and benchmarks explicitly
grant `files.write` in both layers.
Run the existing Windows and native Linux matrix, including product coverage
and the configuration-protection cases with applicable root access.

### Path exclusion acceptance

Run `go test ./internal/config ./internal/security ./internal/fs ./internal/roots ./cmd/server -run Exclusion`
on native Windows NTFS and Linux ext4. Verify omitted, inherited, replacement
and empty policies, strict pattern and work bounds, ancestor and missing-path
matching, allowed siblings, overlapping roots and aliases, and both case modes
when Windows supports a case-sensitive directory fixture. Linux verifies that
an unproved mount cannot supply an exclusion binding.

Exercise all eight operations with full filesystem grants. Cover link entries,
chains, dangling targets, ordinary hardlinks with shared contents and hardlinks
to the active configuration. Require no effects on known-denied copies,
overwrites, recursive deletions, projected moves or multi-level directory
creations. Inject native-boundary drift before rename or truncation. Check
STDIO omission, denials without identifying fields and scan budgets. Run the
complete CANDIDATE gate, including native Linux race and both coverage and MCP
conformance, before independent terminal review.

### Configuration protection acceptance

Exercise the BL-102 operand contract in the native filesystem and wire gates.
Cover explicit single- and multiple-root selection, missing or unknown IDs,
strict field names, both operands of copy and move, and cross-root denial
before effects. Test overlapping roots, allowed sibling operations and
content-independent metadata alongside protected opens and mutations. Cover
rooted or drive-relative Windows path forms as part of PathGuard validation.

BL-374 owns this matrix on native Windows and native Linux.
Use the real loader, bootstrap, Go filesystem read and mutation boundary,
and MCP STDIO wiring. Fixture-only decisions, source scans and races exercised only
by timing do not establish protection.

BL-101 applies this matrix across an instance's named roots. Exercise
strict `[files]` decoding, explicit default selection, separated and
overlapping roots, failed secondary-root bootstrap, and concurrent registry
lookup and filesystem effects on both native platforms. Verify that current
MCP catalogs and STDIO paths target the configured default. Use internal
consumers to test protected aliases through secondary roots.

| Boundary | Required acceptance |
|---|---|
| Source selection and load | Positive role default and explicit absolute override under the normal OS identity. Cover OS-readable files without product ownership or ACL assertions. Deny hidden environment/CWD alternatives, missing or inaccessible files, redirects or non-regular sources that cannot be bound, over-limit input, bad or duplicate keys, schema/type/value/security errors, and detectable concurrent changes or replacement during open/read. Verify one consistent snapshot or safe startup failure, no startup writes, and redacted stderr with empty stdout on failure. |
| Snapshot | Independent in-place edit, replacement and removal after startup preserve existing consumers. A subsequent validated startup sees new valid bytes or fails closed. Concurrent requests see only the activated immutable state. |
| Direct reads and copies | With a permitted overlapping root and ordinary valid grants, deny `read_file` on the selected file and its aliases. Deny `copy_path` with a protected source before creating a new destination or changing an existing destination. Deny a protected destination even with an allowed source. Test both the loaded object and a replacement at the selected path, with the running snapshot unchanged. Assert that neither result, stderr, logs, error fields, nor artifacts contain protected content. |
| Ordinary metadata and siblings | Under the same policy, read and copy ordinary sibling bytes successfully and retain allowed sibling writes. Verify listing and stat return permitted root-relative metadata only. Assert that metadata routes neither open protected contents nor emit content-derived fields. |
| Direct mutations | Through real tool calls cover create-directory ancestry, create and truncate/overwrite, delete, recursive delete, rename/move, and file copy/overwrite. Check source and destination by effect, including protected endpoints, missing selected path, ancestor mutations, attempted subtree replacement and authorized siblings. Verify protected bytes, path and identity after every denial or supported no-op. |
| Native identity and concurrency | Exercise Windows case and supported alternate paths, hardlinks, symlinks, junctions and reparse points and Linux hardlinks, symlinks and relevant bind or mount aliases. Deterministically expose a source, target or parent identity change before the intended effect and require denial. Exercise conflicting FlashGate calls through the actual operation boundary. Test late aliases and replacement after activation, denial before copy output, and supported reads and mutations for unaffected siblings. |
| Integration and compatibility | Exercise allowed sibling mutations in a protected parent and a safely enforceable overlapping root. Preserve existing root confinement, read-only/catalog behavior, STDIO wire envelopes, error categories or compatible normalization, and secret-safe diagnostics. Test the upgrade and rollback placement contract. |

On Linux, remove the selected name and exercise write, copy and move to
absent alternate spellings in its directory. Remove a selected ancestor
and test recursive directory creation through an alternate spelling.
Verify denial before any namespace change, continued access to existing
siblings and new destinations in unrelated directories, and sibling
creation after restoring the selected name.

Successor owners run operation-specific negatives under their actual native
backend before activation. Exercise permitted roots and grants with forbidden
effects, including command arguments, environment, descendants, hooks,
archive staging and traversal, service callbacks, and late scheduled work
as applicable. Prove absent enforcement cannot launch or trigger fallback.
For applicable read or disclosure routes, use identifiable fixture content
and exercise ranges, streams, batches, search context and counters, hashes,
compare/verify oracles, archive output, process output/files and retained
results. Test successful sibling results and safe denial or omission across
the actual backend and output route. A scan for fixture text alone cannot
prove absence of content-derived disclosures.

Preserve four deterministic native Linux ext4 residual reproductions with
independent adversarial namespace changes after the final check: unlink of a
substituted protected hardlink, rename of a substituted protected source,
replacement of a substituted protected destination, and truncation of an open
ordinary file moved into the selected path. Record the checked and affected
identities, operation, and poststate. These runs demonstrate the
[accepted OS atomicity limit](security.md#configuration-trust-and-protection).
They do not satisfy a hard acceptance case. FlashGate's own concurrent calls,
delegates, detectable drift and aliases remain mandatory negatives.

BL-241/242 exercise actual enabled roles and shipped builds. BL-373 adds
authorization, snapshot activation, persistence, conflict, rollback and
restart tests for its later dedicated path.

### Filesystem identity, compare, and verification tests

- BL-048 batch hashes/content identities are deterministic for the defined input and never accepted as authorization evidence;
- `compare_paths` file/file and directory/directory metadata/hash/content/text modes, type mismatch, bounded differences, paging, cheapest-safe-proof behavior, and cloud/local-only indeterminate outcomes;
- `verify_paths` one/many expected-state records, compact count-only success, bounded mismatch/indeterminate deltas, and manifest-like batch use without workflow-specific semantics;
- fresh/strong verification re-evaluates the required current metadata/content proof and does not pass solely from reusable cached evidence;
- current root/profile/capability/principal/path checks run regardless of supplied fingerprint/hash/snapshot identity;
- no second hashing/tree implementation diverges from BL-048/049 primitives.

### Payload and catalog tests

- payload-class selection for metadata, structured pages, heavy text, media/binary, and large results;
- heavy payload appears only once across MCP result fields;
- wire-amplification and useful-byte budgets;
- bounded base64 thresholds;
- opaque resource handles contain no host path and enforce owner/TTL/service-generation checks;
- fallback behavior for clients without resource-link support;
- deterministic tool ordering and catalog fingerprint;
- profile-specific `tools/list`, schema, description, and initialization-instruction budgets;
- safe read-only catalog when roots exist and no explicit profile is selected.

Check the actual admitted views against exact profile and revision fixtures.
Observe each operation at the backend dispatch boundary and each accepted result
at the handler. Check direct hidden-tool denial, conflicting registrations,
immutable metadata, and independent root and effect denials. Synthetic caller
and backend cases cover a single catalog with independent typed routes,
policy and route mismatch, unsupported variants and a later authenticated
principal using an already measured composition. Isolated
injected errors and wire mutations cannot count as executed operations.
Native adapter support requires its own evidence.

### BL-111 negative effective catalog matrix

The Go test gate runs current filesystem registration and operation declarations
against independent grant and risk expectations. The unfiltered declarations
must match the exact variants in the fully granted view for every covered
revision. Each measured composition compares the complete list and variant
set with successful and denied direct calls using valid fixture arguments.
Unmeasured empty and write-only compositions exercise projection and fail
production activation. The stateless candidate revision runs through the
isolated revision policy used by MCP conformance.

Repeat discovery byte for byte under concurrent calls, and compare current
denials with a previously allowed discovery and a control on the same named
root. Check the dispatch key, safe error or validated result, and native
poststate. Observe the actual native root handle acquisitions with the exact
root ID and operand paths. Hidden calls and stale replays acquire no handles.
The same-root control must acquire the bound operands. Reuse the BL-160 and
BL-161 suites for the independent native effect checks. Cover missing support,
missing rights, both absent, and a tighter risk ceiling for a variant of a
visible synthetic tool. Related fixtures cover distinct principals,
misleading metadata, opaque catalog audit,
and retained actions that require current authority before lookup or release.

The measured full-profile bindings independently require every operation,
result and fixture combination, including separate fixtures for the same
operation and result. The typed multi-domain fixture exercises an extended
variant and representation using the same authorization matrix and rejects
an omitted required fixture. The route and case checks reject missing or
duplicated executable fixtures, wrong operation, backend, revision or
representation, and missing results or required observations. Each owner
changing an applicable route extends this
gate with its own executable cases and records concrete acceptance in the
[implementation contract](planning/implementation-contract.md#bl-111-negative-capability-and-effective-catalog-acceptance)
and canonical backlog entry.

### BL-160 central authorization matrix

Run the authorization fixtures in the existing Go test gate. Discover current
tool variants from the production effective catalog and compare them with
executable fixtures bound to operation, ingress, backend, protocol and
delivery. Compare catalog evidence with the dispatcher declarations, the
direct application paths and the existing native and result gates. Fixtures
for unnamed paths bind to their domain's execution route.

Define expected rights, risk and ordered operands independently of the
productive declarations. Each bound fixture exercises an allowed control
and an admission denial. Add cases for applicable native and release
boundaries, including a late denial after backend entry. Assert the observed
operation, result or error, absence of prohibited calls and disclosures,
and the actual effect or unchanged disposable native state. A denied request
must reach the intended boundary.

Define mandatory cases before attaching the executable fixtures. A copy
overwrite fixture must exercise both source-read and target-write denials.
The matrix rejects an omitted target denial even when the allow and source
denial still run. The resource-free reference executes the same matrix
through the dispatcher without a public tool or filesystem operand.

Use exact allowed and denied filesystem poststates alongside the
authorization and release observations. Poststate comparisons establish
the visible filesystem result. Native acquisition and effect evidence
comes from the measured read and copy counts, native-boundary observations,
and the per-step mkdir decisions in `internal/fs`. Covered cases include
exclusion before a content open, an admission denial after an authorized
open and before reading bytes, and denial at a dependent mkdir step after
the first directory was created. The synthetic field fixture proves the
public result survives a separately denied protected field and checks that
the protected acquisition, value and derived length are all absent.

Extend the matrix as part of the backlog owner that introduces or materially
changes an operation, variant, ingress, backend, effect or delivery route.
Run the ordinary test gate before activation. Missing, duplicate, stale and
substituted bindings and missing required cases fail the gate. Review any
new path introduced outside the existing declarations under the owner's
source and adapter acceptance.

The [BL-159 authorization contract](planning/implementation-contract.md#bl-159-central-authorization)
requires a positive and denied case for each of the eight current
registrations and every newly activated or materially changed productive
operation or variant. Include unnamed effects and delivery routes. Exercise
the typed application transition with the selected backend available and
assert no prohibited effect, fallback or useful disclosure on denial.

For initial BL-159 acceptance, declare a test-only operation with no resource
operands. Through the common dispatcher, prove a call with its required
global right reaches the designated test backend. With that right absent,
the same operation fails before backend dispatch or fallback and returns
no domain data. This fixture requires no public tool name or productive
non-filesystem adapter.

The BL-159 implementation covers this fixture in `internal/execution` and
exercises the real production registrations in `cmd/server`. The wire cases
cover all eight tools, including overwrite, recursive deletion and denial when
only one copy operand lacks its required right. The native protection and
pre-mutation result admission tests remain separate checks.

The bound Copy and Move handler regression checks that a missing global right
denies before any root lookup. For a caller with the global rights, test that
unknown roots and distinct configured roots produce their existing public
errors before backend dispatch.

Exercise a whole-call action denial, a mixed independent batch with an allowed
sibling, a composite assertion with a denied operand and cached evidence,
and multi-step admission denial separately from late denial. Test protected
fields on otherwise authorized calls and current authorization at deferred
dispatch, handle redemption, page and stream continuation, and buffered
notification delivery. Under an allowed general action right, compare the
safe `not_found` outcomes for unknown, foreign, expired, stale and currently
invisible valid handles. Cover malformed handles and missing action rights
separately.

For BL-346, submit a match, a mismatch and a denied `verify_paths` item
without a detail option. Require three compact item results in input order,
`partially_verified` and `verified: false`, with the confirmed mismatch
visible at its original position. Repeat with the denied name
present and absent, expecting the same semantic client response and
`access_denied` in the denied slot, including an expected absence. Separately
prove that authorized, reliably established absence can satisfy that expectation.
An authorized empty object and an authorized nonempty object each refute an
absence expectation. Empty, nonempty and missing denied objects return the
same denied result and leave no operand acquisition.

### BL-161 native per-root policy matrix

Use the BL-160 route and fixture contract for the current named-root operations.
Bind required cases to the exact operation, variant, ingress, backend, protocol
and delivery. Define the root, profile, risk, operand and path expectations
independently of the production authorization decision. Existing and missing
metadata results exercise separate outcomes of the same operation variant.

Use allowed controls and single-factor denials to exercise exact root IDs,
profile and risk intersection, named-policy inheritance and overrides, file
types, resource limits, exclusions, protections and native identity. Pair routes
must exercise both operand roles and distinct configured IDs, including aliases.
Assert the applicable native acquisitions, bytes or effects, visible poststate,
and safe result and audit projections. If a late denial follows an authorized
effect, verify the permitted partial state and absence of dependent effects.

For audit-store protection, require the same public denial for present and
absent protected operands. Exercise separate source and target cases for pair
operations, including existing overwrite destinations and absent ancestors.
Check the allowed sibling and ordinary absence results. Use native boundary
observations and measured byte counts to distinguish content acquisition from
metadata checks. Audit-enabled fixtures verify the correlated, redacted
decision and outcome and the absence of a protected effect intent.
The production authorization matrix requires the exact passing Go subtest
events for its native acquisition, effect and identity obligations. A generic
wire response or poststate cannot satisfy those obligations. Listing cases
require the same sibling result for protected aliases in both presence states
and verify that the ordinary directory is the only native acquisition.
Verify the selected native link entry and the effective file with distinct
identities. Exercise ordinary and hardlinked targets with a present store,
an ordinary link with an absent store, and protected entries and target
aliases. Reuse the native drift, unsupported reparse and confinement
fixtures at their actual effect boundaries.

Run the native gates on Windows and Linux. Exercise CWD selection and retained
actions through their existing contracts. Use the existing TEMP reservation
boundary. Record cases requiring unavailable platform capabilities as
unexecuted under the applicable conditional-case rules.

An owner that changes or activates a root-relevant operation, effect or delivery
route adds its concrete obligations to its backlog row and executable coverage
to the shared gate. Run targeted omission and substitution checks for those
obligations. An applicable case requires execution and evidence of the intended
boundary, even when the fixture already contains general allow and deny cases.

### BL-171 annotation-independent authorization

Run the annotation authorization tests in `./cmd/server`,
`./internal/mcp/tools` and `./internal/execution`, then run the normal
Candidate gates. Keep the independent BL-160 and BL-161 acceptance in the
same quality chain.

Use the production registration and effective execution declarations to
require a case for each tool, operation, variant, backend representation,
ingress, protocol and delivery combination. Exercise the shipped STDIO
revision and the injected stateless revision fixture. Add the matching
inventory and executable assertions when a successor activates another
path. Test missing, unknown, duplicate, contradictory and non-executable
bindings. A named fixture without its executed assertions contributes no
evidence.

Declare required annotation groups from the route inventory and the owning
authorization contract before building runnable fixtures. Each required group
binds a permitted case and a valid request denied by authorization. Strict
argument rejection has its own outcome. The matrix checks descriptive fields
read by the STDIO transport together with actual dispatch, native effect and
result observations. Removing a complete group and all fixture-local
obligations must fail, as must supplying ordinary authorization cases for a
new route with an annotation requirement.

Vary descriptive metadata while keeping the declaration, policy, native
operands and initial state equivalent. Baseline and conflicting wire
metadata exercise each variant with admitted effects, missing grants,
applicable exact-root and risk denials, protected presence and absence,
and withheld results. The independent BL-161 matrix retains the full
native policy inventory. On each revision, use a mutating call to exercise
single, complete, malformed and unknown hints through the shared ingress.
Reject annotation fields inside strict tool arguments. Include title, presentation metadata,
extension-like values and previously discovered tool definitions. Construct
isolated server catalogs for every combination of the four current hints.
Verify the projected metadata, actual functional requirements and risk,
eligible operations and directly dispatched outcome. Include a synthetic
resource-free operation with a new capability and check the missing-fixture
failure before exercising its admitted and denied cases.

Check the oracle at the relevant boundary. Use the bound operation and result
observers, native filesystem state, safe protected-presence and absence
responses, and the correlated audit recorder. Verify admitted effects,
denied dispatch and no prohibited native effects or release. A durable-intent
failure must leave the protected mutation and result unperformed. Exercise
retained actions with prior discovery metadata, revoked and restored grants,
and incompatible principals or backends. Compare semantic outcomes and
audit relationships without requiring generated IDs or timestamps to match.

Each successor adds affected executable controls under its canonical backlog
entry and the [implementation contract](planning/implementation-contract.md#bl-171-annotation-independent-authorization).

### Operations and multi-principal tests

- publish and restore a principal's authority within the same generation
  across multiple connections. Reject queued or buffered requests from the
  retired revision and preserve an unrelated principal's admission;
- coordinate creation and redemption against a shared domain guard and a
  waiting policy writer. Check bounded progress, cancellation and host or
  connection closure without a lock cycle;
- distinguish opaque lookup denials from admitted failures before effect
  admission, unproved effects and completed actions with failed release.
  Check redaction and correlated audit outcomes;
- trusted origin, immutable ordered scope, independent current actions, and
  uniform absence for inaccessible, missing and invalid retained state;
- compatible policy and group changes, revoked and restored grants, actual
  host/backend mismatch and same-host principal reconnect;
- connection lease closure, current native proofs, and separate active
  operation and terminal-retention rules;
- cross-principal status/result/cancel/cache/resource denial;
- global, per-domain, and per-principal concurrency limits;
- global/per-principal queue caps and fair scheduling;
- deterministic overload behavior;
- TTL cleanup, restart invalidation, shutdown, and leak detection;
- slow-reader and audit/log backpressure behavior.

BL-239 uses synthetic job, managed-process, cursor, cache, result and event
consumers through the real execution boundary. The backend and object hooks
are simulated. Each activating owner independently validates native object
identity, actual lifecycle and revision-specific delivery. Report race runs
on Windows and native Linux for policy publication, reconnect, cancellation,
expiry and delete/replace against effect and release. Run
`BenchmarkRetainedState` for creation, reauthorization, foreign denial and
parallel admission with allocation reporting. Keep the existing stateless
filesystem and applicable BL-205/214/215 checks.

### Typed command tests

For the [Managed Process activation boundary](planning/implementation-contract.md#managed-process-activation),
observation, non-launching native components and fixture lifecycle paths
provide preparatory evidence. BL-151 owns the corresponding real Windows/Linux launch,
denial, lifecycle, race and CI acceptance. BL-152 and BL-168 validate the
unadvertised native candidate before productive activation. Fixture or source
results alone cannot establish native enforcement or cleanup.

- executable ID resolves only to approved absolute binary;
- fixed subcommand and allowed flags/value rules;
- path arguments remain under allowed roots;
- no shell interpretation;
- response files, hooks, plugins, loaders, config overrides, and unapproved environment are rejected;
- stdout/stderr, runtime, process count, and network policy limits;
- Windows/Linux isolation outcomes and redaction.

### System service and execution-identity tests

Current direct dispatch has focused `internal/execution` and `internal/fsapp`
tests for caller and policy snapshots, backend selection, risk and operand
denials, stale completions, native effects and configuration protection.
Windows and Linux exercise the same current-process product route. The
simulated worker fixture tests the typed contract and result binding.
BL-237 and BL-240 require their own real native identity and delegated
enforcement evidence before activation.

Version 1.0 tests Variant A only:

- Windows SCM and Linux systemd lifecycle;
- Named Pipe ACL and Unix socket ownership/mode;
- OS-derived peer identity cannot be overridden by payload;
- caller authorization independent of service-account filesystem permission;
- allowed FlashGate policy plus denied service-account ACL fails safely;
- denied caller plus available service-account ACL fails before execution;
- service-account root backend and dedicated identity;
- no LocalSystem/root convenience default;
- unsupported `user-worker` configuration fails closed;
- no in-process impersonation path;
- caller and effective backend identity both appear in bounded audit events;
- service restart invalidates generation-bound handles/resources;
- `auto` never falls back after managed denial or incompatibility;
- proxy/client stdout remains MCP-only.

Variant B worker tests follow the separate BL-240 implementation and activation gate.

### BL-241 additive multi-client and host-process lifecycle matrix

BL-241 retains its independent pre-existing multi-client, lifecycle,
compatibility, and denial contract. The following cases remain separately
required and discoverable:

- general concurrent-client behavior;
- normal and abrupt disconnects;
- service and host restart;
- stale transport endpoints;
- shutdown;
- general IPC, proxy, and service version mismatch;
- unauthorized access; and
- fail-closed `auto` behavior.

The ADR-017 and BL-341 integrated Windows/Linux host-lifecycle matrix below is
additive. Retained-pipe, lease, PID-reuse, and parallel-start cases do not
replace any pre-existing case above. The additional required cases are:

- normal STDIN EOF and normal transport closure;
- unrecoverable read/write pipe failure and broken pipe;
- client crash or kill;
- verified owner-process or control-channel death;
- retained or duplicated pipe handles that delay EOF;
- long legitimate idle with no false-positive termination;
- operating-system stop/termination signal;
- optional negotiated lease expiry, including relevant reconnect and version
  mismatch behavior;
- proxy death cleans connection-owned service state;
- normal client disconnect leaves the persistent service active;
- bounded Operations/Job cleanup through its owner;
- bounded Managed Child cleanup through its owner;
- PID reuse and process-start-identity mismatch;
- stale instance/runtime-registry state and deterministic evidence-only cleanup;
- repeated parallel starts and closes;
- return to the expected process baseline; and
- after conclusive owner/transport loss plus the bounded shutdown window, zero
  remaining `DEFINITELY_ORPHANED` session-scoped hosts or owned children.

The direct-mode oracle is one full FlashGate process per active MCP client
transport session. Multiple direct processes are valid. The shared-service
oracle is one persistent full FlashGate service plus one lightweight edge proxy
per active client transport; further processes must be explicitly classified
as workers or managed children. Ambiguous live-owner/live-transport cases are
`SUSPECTED_STALE` and the test must prove no heuristic age, idle, CPU,
request-count, singleton, PID-only, or registry-only termination.
### Protocol compatibility tests

Before Version 1.0, publish and test the supported MCP revision matrix:

- exact current `2025-11-25` initialization behavior, preserved while that revision is supported;
- final `2026-07-28` stateless behavior only after implementation, including `server/discover`, per-request metadata, supported-version errors, result typing, server identity metadata, required cache hints on cacheable list/read results including `resources/read`, and `subscriptions/listen` for opted-in list/resource change notifications;
- cross-revision STDIO opening/probe/fallback behavior without ambiguous connection-state authority;
- deterministic exact-revision catalog fingerprint and cache invalidation, including safe `cacheScope`, resource-read invalidation, cross-principal/private-cache isolation, and confirmation that `2025-11-25` `resources/subscribe` semantics are not used on the `2026-07-28` stateless path;
- final Tasks Extension mapping without mixing the 2025 experimental lifecycle;
- extension downgrade/mismatch and missing-required-capability cases;
- JSON Schema 2020-12 validation;
- deprecated Roots never overrides server roots;
- any future revision only through a new explicit matrix/path entry and directly affected tests.

### Audit and failure-path tests

Run focused `go test ./internal/audit ./internal/execution ./cmd/server` on each
native platform. Use isolated stores in a task-owned filesystem and test
the product request path, loss policy and lock release when a process exits.
Use the complete CANDIDATE matrix for the shipped integration. See the
[audit contract](audit-lifecycle.md) for required storage and failure behavior.

- immutable event/correlation IDs;
- proxy/service/backend/job/process correlation;
- redaction before output;
- rotation and retention;
- slow sink and bounded buffering;
- disk-full behavior;
- log-injection handling;
- shutdown flush/drop policy;
- no secret, full payload, unrestricted environment, or unnecessary host-path leakage.

### Release and supply-chain tests

#### Release leak evidence validation

Run the releaseaudit suite and the Python validation regression suite against the
same checkout. Use Windows ZIP and native Linux TAR.GZ coverage for archive
reports and the existing metadata matrix for standalone v1 reports.

- Check the producer digests against the exact scanned archive and checksum
  bytes. Verify canonical checksum text, both v2 digest fields and the digest of
  the original report through Candidate assembly and local promotion.
- Check the passed manifest anchor through Supply Chain generation, staged
  and final bundle verification, and Publication projection. Compare the size
  and digest of the transferred bytes with the approved inventory. Use local
  provider doubles for draft, provider and public byte readbacks.
- Cover missing or malformed digest fields, differing archive or checksum
  bytes, mismatched report identity, manifest and report byte drift, and
  partial transfer. Keep the approved historical v0.3.0 v1 fixture bound to its
  original plan and inventory and require v2 for current Publication.
- Check workflow YAML and Bash syntax, then run the shell/workflow contracts.
  Verify the Candidate upload list, the release pre-upload archive check, both
  metadata standalone checks and both native output readbacks. Compare the
  archived originals and summary hashes under the same evidence binding.

#### Current-version candidate and local promotion

Run `go test -trimpath ./internal/version` for actual four-row workflow matrix,
archive/checksum/container/summary parity and naming mutations. Run
`go test ./cmd/releaseaudit` for candidate source versus release semantics,
workflow policy, strict manifest/record binding, four-target identity, hash and
evidence mismatches, local exact-byte readback, and immutable overwrite
rejection, nonregular `current` rejection before identity visibility, and alias
update/cleanup rollback with both new and preexisting immutable identities.
Workflow policy tests reject dispatch inputs, event-derived dispatch checkouts,
missing main-only guards, altered PR-head binding, enabled or omitted Go caches,
changed PR skip/run behavior, and publication/write rights. A main dispatch
checks the event SHA and exact untagged freeze. Non-main and tag dispatches skip
before candidate checkout. Build and manifest jobs check the prepared SHA.
Unchanged-version PRs validate the development changelog without building
release candidates. Actual Bash tests exercise main-only dispatch, maintenance
PRs, exact commit and base binding, and failed Git observations. Freeze tests
cover consecutive development changes, MINOR, isolated PATCH, missing or
malformed notes, reused tags, and mismatched source. Git Bash on Windows and
native Bash on Linux each run the workflow regression.
The candidate workflow must run the existing BL-248 platform
verifier, independent second build, `releaseaudit compare`, and the v2 archive scan for
every target before producing a record. The four targets ran on Windows and
Linux x64 hosts. This run and independent review completed BL-255 in PR #303,
with documented closure on 2026-10-11. Each new candidate
identity still needs its own valid four-target verification evidence; historical
completion does not verify later bytes. Local promotion performs no build or
remote write.

<a id="bl-363-public-prerelease-gates"></a>

#### Public publication gates

These gates cover the historical BL-363 prerelease path and the regular
publication path under the [release engineering contract](planning/implementation-contract.md#regular-release-publication).

Local stage-promotion tests inject rename, clock and sleep operations to prove
immediate success, exact Win32 5/32 classification, eight-call and two-second
retry-control limits, and single-call behavior on other platforms. Drift matrices
cover stage replacement/disappearance/content, target creation, parent/reparse
changes and ambiguous success/error results. Identity and byte readback plus
ownership-checked cleanup remain required. Run `go test ./cmd/releaseaudit -run
'^TestStageRename'` first, then Candidate/Supply/Publication regressions and the
complete platform chains. Candidate alias failures must reach their intended
injection points; no earlier stage error can satisfy that rollback matrix.

BL-363 adds focused positive, negative and boundary coverage for the
separate publication path, reusing BL-248 verification, BL-255 candidate identity
and BL-262 evidence. Local provider doubles validate the implemented publisher;
the first real publication and provider readback remain separate acceptance.

- require an explicit approved publication class, with regular Latest allowed for unsuffixed `0.x.y` and denied for SemVer prerelease versions. Verify legacy prerelease-only scope and reject unknown or inconsistent authorization actions.
- reject automatic publication on ordinary main merges;
- reject unverified candidates and publication-time build, rebuild or repackaging;
- bind VERSION, exact `v<VERSION>` tag target, SourceCommitSHA and ArtifactSHA256;
- verify finalized release-relevant source and dated changelog notes before
  public candidate freeze; reject later notes/date/version edits under that identity;
- reject version/tag/source/hash drift, asset collisions and different bytes
  under the same immutable identity; forbid silent overwrite/replacement/deletion;
- require the complete Windows/Linux x64/ARM64 archive/checksum contract and
  needed BL-262 evidence, including its public-distribution binding;
- test permission minimization, permission drift, separate release-write rights,
  read-only build/verification rights and secret-free diagnostics/evidence;
- verify remote release identity, exact title, tag target, release class, Latest status, evidence and exact
  asset inventory/hashes by readback, including failed/ambiguous write outcomes
  with no blind retry;
- preserve ordinary `0.x.y` without invented suffixes; an explicitly separate
  SemVer candidate version must match every canonical version surface;
- keep the separate BL-263 Version 1.0 product and compatibility acceptance.

#### BL-364 five-asset distribution target

The BL-364 retrofit updates the existing publisher expectations and reuses the
BL-248/255/262/363 paths. Local provider doubles exercise the five-asset target
and prepared historical path; these tests do not establish hosted acceptance:

- require exactly five uploaded assets: four original Windows/Linux x64/ARM64
  archives plus shared `SHA256SUMS`; exclude GitHub source downloads, reject
  sibling `.sha256`, public evidence and additional manifest assets;
- generate exactly four GNU-compatible checksum records from original verified
  hashes, deterministically ordered by canonical archive name with LF; test
  duplicates, missing/extra/swapped/tampered entries, unsafe names, malformed
  hashes, BOM/CRLF and final-newline drift against the canonical format;
- verify a selected platform with only its archive plus `SHA256SUMS`, without
  downloading the other three archives; test missing/duplicate selected entries,
  changed bytes and unavailable selected downloads;
- require actual GitHub digests, original archive hashes and credential-free
  downloaded bytes to agree; bind and read back `SHA256SUMS` bytes too; reject
  absent/malformed/conflicting digests, notes checksum sections and identity drift;
- preserve full BL-248/255/262 verification, complete required temporary evidence
  and externally trusted original anchors; retain missing/extra/duplicate/swapped/
  tampered/unbound evidence negatives without a raw-evidence retention duty beyond
  regular Actions retention or a permanent historical dataset;
- preserve VERSION/source/artifact identity and lightweight tag parity; prove no
  additional public release manifest, permanent release ledger, mandatory signed
  provenance/key infrastructure or implicit Attestations/Immutable Releases activation;
- for v0.3.0, independently bind exact original 40-asset inventory/IDs/bytes/hashes,
  required identity anchors and provider state before separately authorized
  checksum upload and deletion of exactly 36 existing additional assets; test
  stale/unsafe/archive-ID deletion subjects, provider restrictions and failed or
  ambiguous upload/delete without retry, implicit compensation or recreation;
- afterwards verify complete paginated inventory of exactly five assets, the four
  original archive IDs/bytes and new checksum file, unchanged tag/version/source/
  prerelease identity, provider digests and credential-free downloads; preserve
  original 40-asset history and completed BL-262/363.

The accepted material release/security plan preceded this implementation.
The implementation retains independent terminal technical review. Run the
publication suite first, then complete releaseaudit and both platform chains,
including shell/workflow, documentation, product coverage and native Linux race.
Normalization tests include every one of the 36 deletion failure positions,
accepted-but-ambiguous upload/delete, read-only reconciliation, stale approvals,
unsafe IDs, checksum-ID drift and final public-download failure. For each of the
five target assets, unavailable, incomplete or tampered public downloads must
HOLD before the first delete with zero delete calls. Successful public reads
precede exactly 36 deletes and repeat at closure. Failures after deletion begins
still stop without retry or compensation. The offline
preflight CLI is tested without provider writes. BL-364 is Completed: the
implementation and independent technical review are accepted, and actual
historical normalization has independent five-asset GitHub acceptance plus
user-confirmed public-download hash parity. Existing technical evidence remains
valid; documentation/status-only closure runs the documentation regression gates
and fresh metadata checks without repeating the full product matrix. See
the [BL-364 binding](planning/implementation-contract.md#bl-364-planning-binding).

#### Release-unassigned security validation

BL-366 and BL-367 are independent owners without a release assignment; they block no release. Their implementations require
focused security/negative tests, relevant CI/security gates, documentation and
independent review under their [bindings](planning/implementation-contract.md#release-unassigned-security-task-bindings):

- BL-366 reuses BL-262 SPDX 2.3 inventory and existing Dependabot/GitHub security
  functions for advisory/CVE correlation, direct/transitive classification,
  product exposure, prioritization, remediation and documented exceptions. Test
  missing/stale/mismatched inventory or advisory data, false classification and
  unjustified exceptions. The local `security-assess` consumer uses OSV snapshots
  and bounded querybatch/detail reads. Run `go test -mod=vendor ./cmd/releaseaudit
  -run '^TestSecurity'` first, then Supply/Publication/workflow regressions and
  both platform quality chains. Fixtures cover exact external anchors, carried
  go.mod markers, build/test/runtime/UNKNOWN roles, wrong module/version/ID bindings,
  none/one/multiple advisories, reciprocal and conflicting aliases, unknown
  severity/fixes, malformed/oversized/truncated/paginated provider responses,
  timeout and incomplete queries, stale snapshots, exact/invalid/expired
  exceptions, deterministic replay and task-confined CLI outputs. All severity
  classes remain informative. Workflow mutations prove provider/assessment
  failure is visible without blocking successful candidate/publication steps,
  while existing integrity gates remain blocking. Use only controlled offline
  inputs and local HTTP servers; no live provider or Actions dispatch belongs
  to local validation. See [the assessment contract](security-assessment.md).
  No second SBOM generator, dependency or public SBOM asset is introduced.
- BL-367 creates signed GitHub-native build attestations for four verified archives
  through Actions OIDC and short-lived workflow identity in later authorized
  workflows, verified with GitHub-native methods. Test wrong repository/workflow/
  source/subject identity, swapped/tampered/missing subjects, unavailable
  verification and excess permissions. No permanent keys, long-term credentials
  or extra release-download asset. No activation or permission change in this plan.

#### Native platform validation

Hosted product CI runs the same native product and directory gates on all
four supported targets. The matrix is shared with metadata and native
archive validation.

| Target | Hosted runner | Go race in Product CI |
|---|---|---|
| Windows AMD64 | `windows-latest` | NOT_RUN. The hosted race gate applies to Linux. |
| Windows ARM64 | `windows-11-arm` | NOT_APPLICABLE. The pinned Go race detector does not support this target. |
| Linux AMD64 | `ubuntu-latest` | Required with native cgo. |
| Linux ARM64 | `ubuntu-24.04-arm` | Required with native cgo. |

Each lane checks runner OS and architecture, native host and Go host and
target before execution. The aggregate verifies the complete same-attempt
record set, including successful coverage, MCP conformance, product smoke,
directory and race steps. Windows uses the matching hash-verified
PowerShell package for regression. The platform-independent TDQS snapshot
check retains its pinned Windows AMD64 fixture. Local AMD64 development uses
the existing Windows and native Linux validation paths.

Each native regression lane qualifies the compiled executable over direct
STDIO. The [MCP protocol matrix](mcp-protocol-matrix.json) determines the cases
for that target. The shared regression, coverage and native-directory checks
run once per lane. The positive and read-only smoke gates supplement those
checks with the exact legacy handshake or stateless discovery, the effective
catalog and cache metadata, and isolated read, write and denial tests. Each
protocol and profile case records its wall duration and result. The aggregate
rejects missing, duplicate, extra, skipped or mismatched records.

The [verification contract](artifact-verification.md#validation-and-evidence)
defines build, archive and native execution evidence. Candidate and tagged
builds retain x64-hosted ARM64 cross-builds. The native archive jobs exercise
CLI and all matrix-selected MCP STDIO cases on the original verified archive
for each target. Each native report binds the archive digest to the run,
attempt, host, runner, toolchain and matrix digest and records the total native
verification duration.

Each later tool, backend or runtime-mode owner extends the shared validation
for its own support claims, including applicable native functional and security
tests through the real product entry points. Run resource and performance
checks against the applicable host and workload requirements. BL-242 consumes
the shared platform infrastructure for shipped modes. BL-263 consumes
release-bound platform evidence at the Version 1.0 gate. Platform maturity
follows the [promotion criteria](adr/product-metadata.md#stable-promotion).

#### Existing and Version 1.0 artifact gates

- native compact version, verbose version and help on matching hosts where
  execution is enabled;
- static Windows x64 and ARM64 PE architecture, `VERSIONINFO` and icon checks;
- static Linux x64 and ARM64 Go/VCS, ELF-header, ELF-note and Go build-ID checks;
- separate operator confirmation of Windows Explorer properties and icon;
- exact ZIP/TAR.GZ inventory and SHA-256 verification;
- repeated byte-for-byte binary and archive reproducibility checks;
- host-path, username, hostname, and credential-shaped-value leak checks;
- shared Go/PowerShell/Bash SemVer and `SOURCE_DATE_EPOCH` fixtures;
- fail-closed Git snapshot inventory, ignored/sensitive-file, TAR traversal,
  link, special-type, duplicate, missing, length, and hash fixtures;
- descriptor-bound native work-root traversal, symlink, component-exchange,
  length, and whitespace fixtures;
- static canonical build-manifest validation on all four targets;
- normalized embedded-icon frame identity and manipulation fixtures;
- persistent Windows/Linux verifier-process contracts for native-host
  selection, static-failure-before-launch, runtime/help status, timeout,
  bounded stdout/stderr, deterministic Windows termination/cleanup deadlines,
  complete verifier error aggregation, and READY-confirmed
  child-tree/process-group cleanup;
- Linux group-security regressions with a waitable session-leader identity,
  uncooperative children surviving their parent's READY/RELEASE/activation exit,
  start/session/group mismatch and foreign-process rejection, bounded group
  readback, signal failure, and bounded capture-thread/pipe cleanup;
- regular-clone, linked-worktree, nonrepository, and damaged-Git fixtures;
- no interpreter runtime dependency;
- service asset syntax and install/remove dry validation;
- checksums;
- SBOM and dependency inventory;
- build provenance;
- signing verification where configured;
- reproducible-build comparison;
- pinned/validated workflow policy;
- atomic rollback documentation and smoke procedure.

The controlled commands and expected fields are documented in [Build and
release metadata](build-metadata.md), [Artifact
verification](artifact-verification.md), and [Manual metadata
validation](metadata-validation.md). Native Linux validation verifies a
manifest-bound Git inventory in a new controlled extraction directory before
copying it into an ext4 clone under `/home`; Windows-mounted paths are
orchestration inputs only and are never the native build directory.

### Cross-project benchmark

The Version 1.0 benchmark compares pinned FlashGate, official Node.js filesystem, selected native Rust filesystem, and selected Go filesystem MCP versions on the same host and corpus. The report must separate feature/security differences from measured performance and must not claim results for unmeasured operations.

See [Efficiency Improvement Plan](planning/efficiency.md), [Execution Identity Backends](execution-identity-backends.md), and [Version 1.0 Scope](planning/release-scope.md).

<!-- FLASHGATE_PERFORMANCE_WORKSPACE_POLICY_START -->
## Authoritative benchmark workspace gate

On the primary Windows development host, an authoritative benchmark attempt is
blocked unless its Windows working area is below:

an explicit caller-provided task-bound workspace on local nonsynchronized storage

Before the attempt, verify that the root is a fixed local NTFS path, contains no
reparse point, and is not below OneDrive, Dropbox, a redirected user directory,
a network share, or other synchronized storage.

All source bundles, isolated Windows checkouts, prepared binaries, measurement
outputs, logs, verification files, and controller data stay in that local area
through the final host-load gate. Archival copying to synchronized storage occurs
only afterward and is not part of the measured phase.

The native Linux checkout and temporary output remain on the distribution's
native ext4 filesystem under `/home`. A path below `/mnt` or `/media` is a formal
baseline blocker.

All validation, test, vet, lint, build, linker, and parser work finishes before
the authoritative host gate. After the last such operation, wait at least 180
seconds without Git, Go, scan, archive, or analysis activity. Run the authoritative
three-block CPU/disk/RAM/per-process-delta preflight exactly once. If it passes,
invoke the prepared binaries directly without rebuilding. A 15-second intermediate
gate precedes native Linux measurement and a final host gate precedes any result
copy, hash scan, JSON verification, report, archive, or OneDrive access.

`scripts/benchmark.ps1 -RecordBaseline` and
`scripts/benchmark.sh --record-baseline` are deliberately blocked compatibility
flags, not an authoritative workflow. A separately prepared controller implements
the two-phase attempt; no wrapper-side shortcut or time override is permitted.
<!-- FLASHGATE_PERFORMANCE_WORKSPACE_POLICY_END -->

## PowerShell 7.6 LTS patch contract

Compatibility requires PowerShell major version 7 and minor version 6. `ObservedPowerShellVersion` records the actual patch. `MinimumPowerShellVersion` is `null` unless a specific fix establishes and justifies a minimum patch. `ServicingTarget=LatestServicedPatchWithin7.6` is the maintenance target. Exact patch, path, or hash bindings are allowed only for historical evidence, bug reproduction, installer/download/SBOM/supply-chain provenance, or a documented minimum-patch fix; each exception must be explicitly classified.

## Documentation regression

For each new or materially changed technical BL, validate its [implementation-contract](planning/implementation-contract.md) family binding and [architecture-traceability](planning/architecture-traceability.md) row alongside backlog status, prerequisites/reuse, retrofit obligations, and affected documentation. BL-315 owns future machine checks for missing coverage, ownerless rows, invalid references, and completed owners with unbound retrofit residuals. BL-263 requires traceability closure for Version 1.0. The current automated documentation checker does not yet prove all semantic bindings. For planning changes, explicitly check the hard-prerequisite graph for cycles and verify the actual availability of hard predecessors, separately from family and matrix coverage. BL-315 retains future machine-check ownership.

Run the focused standard-library-only documentation checker before the full
applicable quality chain:

```bash
go test ./cmd/doccheck
go run ./cmd/doccheck
```

Run `scripts/Test-DocumentationConsistency.ps1` under PowerShell 7.6.x with the
installed Go toolchain from `go.mod`. It adds the canonical document, backlog,
CI, and public-boundary checks. No current public document is excluded merely
because it is an ADR or planning material. Language findings still require
editorial review. See [the documentation quality gate](documentation-quality-gate.md).

The development checker is not imported by `cmd/server` and does not expand
the product-coverage denominator. The full repository tests still include it.

## Native supply-chain evidence validation

### Publication consumer validation

Run `go test -mod=vendor ./cmd/releaseaudit -run '^TestPublication'` before the
complete releaseaudit and repository chains. The local-only provider doubles
exercise draft staging, every individual consumed write failure, exact transfer,
downloaded asset parity, publication and final readback. Negatives cover tag,
source, dated notes and external authorization identity, existing release,
missing/extra/changed assets, ambiguous writes, readback failure, stable/latest
claims, workflow permissions, main-push exclusion and rerun rejection. HTTP
doubles check actual provider payloads, annotated-tag peeling, response handling
and refusal of write redirects. No credential or real remote write is needed.

Reuse the BL-248/255/262 security matrices below for evidence inventory,
provenance-subject, unsafe path, nonregular input and external-anchor negatives;
the publisher calls their existing verifier. ZIP transport tests additionally
reject traversal, duplicate/case-colliding names, links and special entries.
Run both platform quality chains, shell/workflow policy, build-input and
documentation gates, Linux race and the unchanged product coverage thresholds.
Local mocks do not prove hosted publication, retention or real provider readback.
Empty-draft continuation regressions additionally bind a new approval and the
unchanged original plan, reject reuse of the consumed original approval, and
exercise positive-ID reads with hidden or conflicting list entries, HTTP
403/404, transport deadline, malformed/duplicate JSON and mismatched identity.
They reject nonempty drafts before upload, cover the exact five-asset sequence,
every consumed write failure and final/public download failure, and prove no
recreate, write retry or credential-bearing public download. A missing or
invalid publication timestamp also prevents success. These fixtures classify
observable boundaries; they do not prove whether a historical list omission
was caused by visibility, consistency delay or another provider condition.
The manual [publication procedure](prerelease-publication.md) remains separately
authorized; BL-363 stays open until its real acceptance is demonstrated.
Upload fixtures independently verify JSON response negotiation, octet-stream
request bodies, exact bytes and Content-Length. HTTP 201 succeeds; 415, 422,
502 and redirects are consumed failures without a second request. Complete
continuation-path tests require the safe numeric status at the final CLI HOLD,
including joined close-error cases, while untyped errors, response bodies,
headers and URL/query details stay suppressed. Missing body Content-Type is
rejected before dispatch; invalid or nil typed status values remain generic.

### Supply-chain producer and verifier validation

Run go test -mod=vendor ./cmd/releaseaudit -run '^TestSupply' first, then the full
releaseaudit package and applicable repository quality chain. Tests cover stable
SPDX/statement/index bytes, the exact TOML version and runtime relationship,
previous module graphs, package/relationship identity, h1 checksum taxonomy,
go.mod/go.sum/vendor parity, all four artifact subjects, no invented builder or
invocation facts, the exact versioned Candidate-Verification predicate, rejection
of the superseded SLSA predicate and shape even with rebound digest anchors,
unchanged carried candidate bytes, required external trust anchors, missing/duplicate/extra files,
rebound bad schemas/hashes/identities, swapped provenance, manipulation,
traversal, nonregular inputs, symlinks, collisions, leak rejection and synthetic
rollback with immutable-byte/current-pointer parity. Symlink cases require host
symlink creation rights; a skipped case must be reported, not treated as proof.
Existing BL-255 failure injection remains the rollback failure-handling gate.

Candidate policy mutations enforce always-run tests at unchanged VERSION,
complete-manifest generation, independent verification before upload, external
anchors, runner leak markers, one build matrix and contents: read permissions.
The complete evidence bundle retains its original candidate/source inputs for
BL-363; retention and explicit local-copy binding are documented in
[artifact verification](artifact-verification.md#native-supply-chain-evidence).
Each new candidate identity requires its own evidence. Local synthetic tests
never substitute for hosted artifact verification or native Linux/race gates.

The native Linux releaseaudit regression builds real x64 and ARM64 archives,
verifies their complete metadata and portable `BinaryPath` output, binds the
actual reports into candidate records and generates/verifies the supply-chain
bundle under unchanged leak rules. It also checks the default local diagnostic
path, wrong layout/metadata failures, report tampering and unchanged archive
bytes. ARM64 static verification does not claim native ARM64 execution on x64.

Synthetic supply-chain fixtures keep their source VERSION aligned with their
manifest, independently of the checkout's VERSION. The default candidate fixture
retains its fixed synthetic identity for negative tests. Version-change tests
generate and verify stable and prerelease evidence, reject mismatched source
and external versions, and require no visible output after failed generation.
The real Linux regression reads the checkout's current VERSION and uses its
canonical file-version mapping together with the actual commit and build state.
