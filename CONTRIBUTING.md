# Contributing to FlashGate MCP

## Before contributing

Read the current repository state and identify the owning backlog item,
accepted GitHub Issue, or maintenance assignment. Review the directly
affected architecture, security, testing, and ADR material.

Use the [workflow dependency update process](docs/workflow-pinning.md) for
changes to a GitHub Action, reusable workflow, CI toolchain or job permission.
Use the [repository agent guide](AGENTS.md) for project instructions that apply
to assisted contributions.
Keep the change focused and preserve completed backlog entries as history.

Validation is directly affected first: run focused tests while developing,
then the complete applicable quality chain in this document and
`docs/testing.md`. Do not weaken product, security, release, metadata,
platform, shell, or documentation gates merely because a change is small.

Stop for an explicit decision when a change introduces a new product,
architecture, security, platform, dependency, release, or scope choice. Do not
commit secrets, credentials, private host paths, or dependencies on a private
development environment.

## Scope

FlashGate is a native, local-first MCP server optimized for low latency, low token use, low RAM/CPU consumption, and strict server-side security. Contributions must preserve those objectives and must not silently introduce an interpreter, remote listener, broad shell, unbounded operation, or security bypass.

`BACKLOG.md` is the authoritative feature and development plan. A new
product backlog item binds a concrete FlashGate requirement and verifiable
acceptance. This includes functionality, architecture, security, performance,
resource use, compatibility and runtime behavior. The item's acceptance
includes any required tests, CI, documentation and release changes.

Maintain standalone documentation, CI/CD, build and release tooling, release
strategy and publication, project governance, planning rules, and development
infrastructure through the corresponding maintenance or release assignment.
Use the applicable technical, security, validation and review contracts for
that work. Preserve the acceptance and history of existing backlog entries.

[Release scope](docs/planning/release-scope.md) defines the Version 1.0
requirements and what is deliberately deferred.

## Product defects

[GitHub Issues](https://github.com/thomasweidner/flashgate-mcp/issues) is the
source for independent product defects, including regressions in completed
functionality. Search open and closed issues before filing. Reuse the open
issue or accepted work item that covers the same defect. Group related
symptoms when the evidence supports a common cause.

- If the earlier issue was fixed and there is no new evidence of recurrence,
  reference the historical fix as appropriate.
- If the evidence shows a recurrence after that fix and no matching open
  issue exists, file a new issue and reference the historical issue and known
  fix. Record the affected version or commit and how it relates to the fix.
- If an issue was closed as a duplicate, check the linked primary issue's
  coverage and state. If it was closed as not planned, preserve that
  decision and consider materially new evidence separately.

Report a material suspected defect with incomplete reproduction and state
what remains unconfirmed. Reopening or updating a historical issue requires
authorization for that action.

Use the [bug report template](https://github.com/thomasweidner/flashgate-mcp/issues/new?template=bug-report.yml)
and write in English. Use a precise title, describe the affected component,
observed and expected behavior, reproduction, affected version or commit and
platform or runtime. Include impact, severity, verifiable fix criteria,
relevant public references and sanitized evidence. Mark unknown details
explicitly. Apply `bug` and applicable existing labels. Describe severity
in the issue even when its label is unavailable. Severity describes impact.
Maintainers decide scheduling separately.

Correct findings within accepted work and revalidate them with the current
owner. Keep defects already covered by another active owner with that owner.
Expected negative test results need no issue. Use the existing maintenance
route for development infrastructure or governance findings and the
[security policy](SECURITY.md#reporting-a-vulnerability) for suspected
vulnerabilities. Keep private data, internal logs and unpublished security
details out of the public issue tracker.

Filing an issue records the defect. Maintainers separately accept the fix
scope and its verification criteria before implementation. Bind each accepted
bugfix by repository and issue number. One pull request may cover several
related issues or accepted development items and bugfixes together. Verify the
combined result and apply the existing integration requirements.

For each fully resolved issue whose closure is authorized, include a separate
`Fixes #N` entry in the description of the pull request targeting the default
branch. Use ordinary issue references for partial fixes and leave deferred
issues open. After merge, check the actual default branch and each affected
issue's state against the fix evidence. Review and delivery acceptance still
apply. See [GitHub's linking rules](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/linking-a-pull-request-to-an-issue).

## Before changing code or contracts

1. Identify the owning backlog item, the accepted GitHub Issue and authorized
   fix scope, or the maintenance or release assignment.
2. Read the relevant ADRs, architecture, security, tool conventions, and testing plan.
3. Use the [implementation contract](docs/planning/implementation-contract.md)
   and consult [architecture traceability](docs/planning/architecture-traceability.md)
   for existing controls. Bind the applicable architecture, reuse, security,
   validation, acceptance, and completion requirements. A new or materially
   changed technical BL updates its family and traceability row together.
   Record an issue-only fix's bindings in its existing assignment and evidence.
4. For a new architecture or security decision, add or amend an ADR before implementation.
5. Keep current implementation facts separate from target Version 1.0 behavior.
6. Select work through a concrete individual or grouped assignment based on the current state, product value and technical prerequisites. Each owner retains its acceptance and activation gates. The release scope owns version requirements.
7. Before completing a backlog item, update its backlog status and either satisfy the complete acceptance scope or bind every intentionally deferred deliverable to one concrete existing successor BL and add that deliverable to the successor's own acceptance scope.
   For an issue-only fix, verify the authorized acceptance, independent review
   when required, merge, and issue disposition in the existing result.
8. Explicitly disposition affected documentation, `CHANGELOG.md`/`VERSION`, tests/CI, candidate artifacts, release/distribution, migration, and security impact; use not-applicable only when the area is genuinely unaffected.

## Registering new backlog items

The authorized planning or development assignment owns the new entries until
registration. In its existing task evidence, bind the repository, isolated
worktree, development branch, starting commit, and the proposed rows. Use the
complete, valid branch backlog to assign consecutive numbers above its current
maximum. Keep the catalog, status cells, and highest assigned identifier
declaration in their existing forms. Parallel branches may propose the same
number. A discarded proposal consumes no number. Use the planning assignment's
identity for workspaces, approvals, reports, and reviews until registration.

Use the existing single-writer integration process for the target branch.
Compare the fresh target base, the bound starting commit, and the proposal's
complete change. Preserve registered owners and their identifiers. If target
changes cause a collision or a gap, map the proposal's own new rows in order
to consecutive numbers above the current target maximum. Apply the complete
mapping in one pass so a replacement cannot become the input of another.

Verify each affected reference against its intended owner. Include the
highest identifier declaration, version requirements, prerequisites and
successors, implementation and traceability records, links,
anchors and filenames, and any affected code, tests, fixtures, scripts, or CI.
An old token may now legitimately refer to a different registered owner.
Resolve ambiguous references before integration. Review the actual delta for
removal, renumbering, or substitution of a registered owner, and run doccheck
and the applicable validation on the full integration candidate. Follow the
existing head and base drift checks and renew affected review evidence when
reviewed content or a relevant binding changes.

After independently verifying the provider merge, confirm that the integrated
change adds the exact reviewed row under the final identifier relative to the
confirmed target base. Read that row back from the bound local `main` ref.
Keep the final identifier, row binding, and target commit with the existing
repository, PR, candidate, base, and merge evidence. An independent assignment
for the new item can start after this readback and the maintainer's approval.
Enable this process once the project rule and the corresponding assignment
acceptance checks are both active.

## Design requirements

- Prefer Go standard library and existing project abstractions.
- Add no external dependency without review of necessity, license, supply-chain impact, binary size, startup, memory, CPU, and portability.
- Keep MCP/protocol types at adapter boundaries; domain services must remain transport-independent.
- Route filesystem, process, execution, system, job, identity, and audit behavior through their owning services.
- Use direct OS APIs or small platform adapters before external programs.
- Start external programs only through typed allowlisted definitions and direct argument vectors; never through a generated shell string.
- Do not add Python, PHP, Node.js, Java, or another interpreter as a normal runtime dependency.
- Keep stdout protocol-clean in STDIO and proxy modes.

## Security requirements

Use the [public security policy](SECURITY.md) for private vulnerability
reporting and coordinated disclosure. Keep suspected vulnerability details out
of public issues and pull requests while they are being assessed.

Every change must preserve or strengthen:

- fail-closed root configuration;
- lexical and effective path confinement;
- capability and risk-policy enforcement;
- caller authentication and authorization;
- separation of caller identity from effective execution backend;
- Version 1.0 service-account-root behavior;
- prohibition of in-process impersonation;
- principal/root/profile/backend binding of handles and state;
- global and per-principal resource limits;
- redacted errors, diagnostics, and audit events;
- deterministic cleanup, cancellation, and expiry.

Security-relevant changes require negative tests for bypass, cross-user access, unsafe fallback, and information disclosure.

Bind new runtime adapters and affected tools to the
[BL-220 implementation contract](docs/planning/implementation-contract.md#bl-220-adapter-acceptance-binding).
Run the [native runtime source gate](docs/testing.md#native-runtime-source-gate)
and add tests for the actual backend, authorization and unsupported paths
before activation.

For applicable catalog, dispatch and retained-action changes, bind the
owning backlog entry to concrete negative visibility, invocation, policy,
support or isolation cases and extend the
[BL-111 test gate](docs/testing.md#bl-111-negative-effective-catalog-matrix)
before activating the affected path.

## Efficiency requirements

Bundle measured, contract-preserving improvements within the affected product
area and validate them together. Assess small improvements by their value and
cost in that area. Keep product performance targets and technical test
watchdogs separate. Follow the [testing strategy](docs/testing.md#test-strategy)
for fixture sizing and gate selection.

New or changed tools must document and test:

- tool-list and instruction size;
- response, result, useful-payload, and wire-amplification bytes;
- pagination/range/batch behavior;
- maximum allocations and bounded buffering where relevant;
- latency, CPU, and memory impact for material operations;
- direct/proxy/service overhead when the change crosses runtime modes.

Payload-heavy content must not be duplicated merely for convenience. Optional accelerators and external programs require measured evidence against the native baseline.

## Product versioning

Merge features and fixes with root `VERSION` unchanged. Record notable changes
under `[Unreleased]` in `CHANGELOG.md`. Use Added for new public features and
Breaking Changes for deliberate incompatibilities. Describe disabled or
internal work according to its actual availability.

Only separately authorized release preparation assigns a new `VERSION`.
Use MINOR for new public functionality, PATCH for compatible maintenance
fixes, and a new MINOR for deliberate incompatibilities before 1.0. Include
applicable migration notes. From 1.0 onward, apply SemVer major/minor/patch
rules. See [build metadata](docs/build-metadata.md#product-versioning-policy) for the
freeze procedure and maintenance-line rules.

GitHub publication uses the existing BL-363 path after BL-255 candidate
verification and local promotion with BL-262 evidence. Explicitly approve
either a regular Latest release or a prerelease for the exact candidate. Apply
the public security policy to regular releases, including `0.x.y`. BL-263
retains the separate Version 1.0 product gate. Ordinary `0.x.y` stays unsuffixed
with the same VERSION, `v<VERSION>` tag and archive version in either channel.
Only an intentionally separate candidate version uses a suffix such as
`0.4.0-rc.1`; then VERSION, `v0.4.0-rc.1`, the changelog version section and
artifact names all carry it. A publisher never invents a version or suffix.

Finalize release-relevant source before candidate verification. The freeze
commit assigns VERSION and introduces the matching dated notes while retaining
Unreleased. Candidate verification binds SourceCommitSHA and ArtifactSHA256.
The separately authorized `v<VERSION>` tag targets that exact commit. Publication
consumes only verified bytes and notes. Once the version is tagged, any changed
release requires a new version.


## Documentation changes

Review and update all affected documents, including as applicable:

- `README.md`;
- `CHANGELOG.md`;
- `BACKLOG.md`;
- `docs/architecture.md`;
- `docs/security.md`;
- `docs/protocol.md`;
- `docs/specification.md`;
- `docs/tools.md` and `docs/tool-conventions.md`;
- `docs/testing.md` and `benchmarks/README.md`;
- the relevant ADR and migration document.

Write all maintained documentation in English and follow
[the documentation style](docs/documentation-style.md). Use stable, lower-case
hyphenated topic names, with only the documented conventional-name exceptions.
Registered backlog and decision IDs remain stable and cannot be reassigned or
renumbered. Keep internal ID-migration reports outside the public documentation tree.

Preserve externally useful compatibility instructions in
[the migration guide](docs/migration.md). Keep personal work logs, review runs,
and temporary integration queues outside the public tree. Before retiring a
report, preserve its original evidence outside the tree and move every still
valid requirement or open task to its canonical public owner. Removing a
report never closes a finding.

Run `scripts/Test-DocumentationConsistency.ps1` for documentation changes and complete the manual checklist in [docs/documentation-quality-gate.md](docs/documentation-quality-gate.md). The automated gate does not replace validation of implementation and status claims against code, CI, reports, and Git history.

Follow the [release lifecycle](docs/prerelease-publication.md#release-lifecycle)
for release freezes and publication. Run the pre-release consistency audit
before a new regular zero-patch release and resolve release-relevant findings
before the authorized freeze.

## Validation

Start with the [project validation entry point](docs/testing.md#validation-entry-point).
FAST selects focused development checks from the complete change. CANDIDATE
runs the risk-based local plan on the applicable platforms and retains
eligible original results. PUBLISH verifies the exact Candidate and its
independent review. Before merge, verify the
[hosted integration requirements](docs/testing.md#integration-evidence-before-merge)
against the current pull request. Hosted CI runs the full regression on
Windows and Linux. Validation infrastructure changes, release freezes and
unclassified technical changes retain comprehensive local validation. Release publication follows
its own complete quality and supply-chain contract.

Changes to PowerShell, Bash, CI, build, release, smoke, or validation scripts
also require the deterministic shell gates. On Windows, use PowerShell 7.6.x (Major 7, Minor 6):

```powershell
& {
    $workRoot = $env:FLASHGATE_WORK_ROOT
    if ([string]::IsNullOrWhiteSpace($workRoot)) { throw 'Bind FLASHGATE_WORK_ROOT first.' }
    .\scripts\Test-ShellScripts.ps1
    .\scripts\Test-ShellScripts.Tests.ps1 -WorkingPath $workRoot
}
```

On native Ubuntu, bind an existing caller-controlled work root on the native
filesystem and use the fixed Bash entry point:

```bash
work_root="$HOME/.cache/flashgate-mcp-shell-validation"
mkdir -p -- "$work_root"
export FLASHGATE_WORK_ROOT="$work_root"
/usr/bin/bash scripts/test-shell-scripts.sh
/usr/bin/bash scripts/test-shell-scripts.tests.sh
```

Also run affected Windows/Linux smoke, race, schema, response-size, security, service, and benchmark checks. State explicitly when a platform-specific check could not be executed.

### Product code coverage

Coverage is product-quality evidence, not a substitute for semantic, security,
boundary, race, or integration tests. Every product-code change must add or
update tests for the changed behavior and must not reduce coverage below the
active CI gate.

The active merge gates require at least 95% product statement coverage on
each native AMD64 platform and 90% in each instrumentable product package.
The [accepted native baseline](docs/development/code-coverage.md#current-gates)
preserves higher measured coverage. Pursue 98–100% where additional tests
verify meaningful behavior. `scripts/Test-GoCoverage.ps1` derives
the FlashGate module package closure imported by `./cmd/server` on the active
platform and records it in `product-packages.txt`. Development-only commands,
vendored code, generated artifacts, and test helpers do not distort the product
denominator. Ordinary tests for the complete repository remain required.


## Git and review

Keep changes focused and reviewable. Do not combine unrelated cleanup with a functional task. Commits, pushes, pull requests, merges, branch deletion, or remote changes require the applicable project authorization. Never commit secrets, private host paths, local credentials, generated benchmark corpora, or unreviewed release keys.

After a canonical pull request is merged and `main` is read back successfully,
close every still-open superseded pull request for the same backlog owner or
implementation candidate. Remove obsolete task branches once no open child pull
request, required worktree, or other active reference depends on them. Never
delete a parent branch that is still the base of required stacked work. The
merged pull-request record remains historical evidence; it is not deleted.
Completed or superseded pull requests must not remain in the active work queue.

## PowerShell 7.6 LTS patch contract

Compatibility requires PowerShell major version 7 and minor version 6. `ObservedPowerShellVersion` records the actual patch. `MinimumPowerShellVersion` is `null` unless a specific fix establishes and justifies a minimum patch. `ServicingTarget=LatestServicedPatchWithin7.6` is the maintenance target. Exact patch, path, or hash bindings are allowed only for historical evidence, bug reproduction, installer/download/SBOM/supply-chain provenance, or a documented minimum-patch fix; each exception must be explicitly classified.
