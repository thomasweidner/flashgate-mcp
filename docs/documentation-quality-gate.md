# Documentation quality gate

This gate checks the public FlashGate checkout. It supplements `BACKLOG.md`,
accepted decisions, product code, tests, and release evidence; it does not
replace editorial or semantic review.

## Run the gate

Use the Go toolchain declared in `go.mod`, Git, and PowerShell 7.6.x:

```powershell
& {
    & ./scripts/Test-DocumentationConsistency.ps1
    if ($LASTEXITCODE -ne 0) { throw 'Documentation consistency failed.' }
}
```

The native inventory, naming, prose-candidate, and link checker can also run
independently on Windows or Linux:

```bash
go run ./cmd/doccheck
go test ./cmd/doccheck
```

Both commands emit or test deterministic results. The checker emits one JSON
report and exits nonzero on a finding; the composite PowerShell gate adds the
product/backlog/security/CI consistency checks. Source files are not changed.
Normal Go compilation may use the caller's build cache and temporary directory.
The PowerShell gate uses the installed toolchain and does not install one.

## Coverage and rules

Follow [documentation style](documentation-style.md). The inventory comes from
Git's tracked files plus nonignored new files, not a fixed documentation list.
Deleted files are absent from the candidate inventory. The composite gate also
requires the canonical public entry points, so deleting an authority cannot
silently shrink the required set.

All first-party Markdown files are inspected, including ADRs, planning,
metadata decisions, and documentation outside `docs/`. Vendored upstream
Markdown is counted separately and left unchanged. Ignored generated files
are not source documentation. The checker requires regular readable UTF-8
files without NUL bytes, safe repository-relative paths, at most 4 MiB per
file and 32 MiB in total, and a bounded Git inventory.

The automated rules cover:

- stable lower-kebab-case topic filenames and the explicit conventional names;
- no dated, PR-, sprint-, mobile-, or execution-review filenames;
- suspicious non-English prose and comments in fenced examples;
- relative inline and reference links, including destinations and labels
  continued on subsequent lines, target path spelling and case, and Markdown
  heading or explicit HTML-anchor destinations;
- complete public-document coverage, stable backlog and sprint IDs, the six canonical semantic human-status values, exact Markdown status-cell rendering (bold for non-terminal values and plain for terminal values), and consistent sprint and release-unassigned references;
- current versus planned product/protocol behavior and release boundaries;
- benchmark inventory parity with the bound V2 scenarios, reviewed conformance
  views, wire budget definitions, Go benchmark sources and verified historical
  V1 baseline artifacts. The BL-323 owner rule requires a concrete workload,
  evidence, budget, passing and failing cases and a gate, or a specific reason
  for inapplicability. Applicable completed owners and implemented public
  tools also need the [executable proof binding](planning/implementation-contract.md#bl-323-benchmark-coverage).
  On each declared target, the checker uses Go's active test inventory and
  execution events to require the specified owner workload cases to pass.
  The [benchmark guide](../benchmarks/README.md#coverage-inventory)
  explains how to print the derived block. Editorial review checks claims in
  prose, diagrams and examples against the underlying evidence;
- the root [public security policy](../SECURITY.md), its required sections,
  rendered navigation links, the absolute README link used in release archives,
  and explicit BL-173 obligations in the canonical consumer acceptance rows;
- existing Windows/Linux build, coverage, lint, metadata, shell, documentation,
  release, and security gates;
- no private host paths, task infrastructure, or private control-plane
  dependencies in public guidance or implementation sources.

Link validation is local: it does not contact external sites or claim that an
external URL is live. Repository-root escapes and absolute local links fail.
Code examples are not rendered links. The checker follows paragraph
continuations in list items and block quotes, including continuations with
omitted indentation or quote markers. Multiline findings report the opening
line of the link or reference definition. Heading fragments are checked
against ATX/setext headings, duplicate-heading suffixes, and explicit HTML
anchors.

The public security policy check proves local structure and ownership.
The policy link check admits inline and used reference links in ordinary
Markdown paragraphs, headings and table rows. Simple list items and
explicitly prefixed quotes can contain that prose. A link wrapping an
image qualifies. The check excludes image labels, fenced code at the
content boundary after container prefixes, code indentation relative to
the current list item, and HTML-led blocks. It conservatively excludes
unproved nested list-item contexts. This defines the gate's proof scope.
Full GitHub rendering follows GitHub's parser. The general link check
continues to validate image destinations and unused reference definitions.
In each marked BL-173 acceptance paragraph, write a rendered contract link
followed by distinct, affirmative action sentences. Keep explanatory prose
outside that paragraph. A directive consumes its full sentence with a
required action and, where applicable, a closed list of objects joined
by “and.” BL-263 uses “or” only to enumerate evidence conditions that
each block stable publication. An alternative action, omitted object,
or duplicate obligation fails the check.
Operational verification of private reporting and the intended release state
uses separate evidence under the [stable release gate](planning/release-scope.md#version-10-release-gate).
Consumer acceptance remains valid after completion when the row retains the
obligations and points to their evidence.

## Editorial review

Use the [pre-release consistency audit](build-metadata.md#pre-release-consistency-audit)
to compare maintained documentation and diagrams with actual source,
evidence, and accepted product scope before the release freeze.

The language rule is a heuristic vocabulary scan, not language identification
or proof of complete English prose. Inspect every maintained document and
review each finding; do not merely remove a matching word. Preserve intentional
Unicode examples, API identifiers, proper names, licenses, and third-party
attribution. Code payloads are not translated to satisfy a prose rule.

Confirm current implementation claims against source and tests. Keep accepted
future contracts explicitly separate from available features. Verify moved
path references in scripts, CI, plain code spans, and generators as well as
rendered Markdown links. Unchanged release/security/compatibility requirements
must not be weakened to pass the checker.

Review topic names and dependencies for their technical meaning. Product
documents describe capabilities, requirements and gates. The backlog carries
task IDs, owners, execution status, milestones and task-specific acceptance.
Retain open work-item associations, stable decision identifiers, meaningful
release history and the exact format of any marker that validators consume.
Verify the inheriting open work item's own acceptance before retiring a
completed reference. Review incoming links and their rendered anchors when a
section is renamed.

For a document-wide change, inventory all maintained pages and prove
reachability from the project README through rendered navigation links.
Track maximum link depth and unreachable pages. Exclude code examples and
unused reference definitions from reachability. Include image destinations
and used reference links in the destination check. Treat repository URLs
that pin a tag or commit as references to that snapshot and verify fragments
there. The local checker does not prove GitHub rendering, README reachability
or remote URL availability.

Check external destinations with read-only requests when they are in scope.
Record successful targets, confirmed redirects, broken destinations, access
restrictions, rate limits, temporary failures and unverified targets
separately. Verify that a redirect still reaches the authoritative content
before changing the link. Verify the release asset inventory and published
download targets for the exact release, including prerelease status.

Exercise changed user commands in their documented OS shells with disposable
fixtures. Check success, malformed or missing input, integrity failure,
destination conflicts and failed native calls. Check client syntax and launch
arguments against primary documentation and the actual server. Record live
client tests separately from documented client support and syntax checks.

Read rendered diagrams in addition to validating their source. Check labels,
contrast, mobile width, overlaps, local references, and a text alternative.
Confirm that the graphic expresses the same current or planned boundaries
as the prose and that SVG files carry no active or remote resources. Record
the rendering tools, themes, and surfaces that were actually exercised.

Retain original execution evidence outside the public tree before retiring a
historical report. Consolidate applicable contracts and retain unresolved work
under its existing owner. Removing a report never resolves its findings.
`CHANGELOG.md` remains the narrative release-notes source.

## Backlog-item completion review

Before a backlog item is marked complete, perform a semantic closure review in
addition to the automated documentation checks:

- update the owning `BACKLOG.md` row in the same closure change;
- verify the BL's [implementation-contract](planning/implementation-contract.md) family and [architecture-traceability](planning/architecture-traceability.md) row, including architecture role, prerequisites/reuse, retrofit targets, validation, and successor-bound residuals; new or materially changed technical BLs update both authorities together;
- satisfy the complete acceptance scope, or bind every intentionally deferred
  deliverable to one concrete existing successor BL and add that deliverable to
  the successor's own acceptance scope;
- review all directly affected current documentation and remove stale
  current/planned/implemented claims;
- explicitly disposition `VERSION`, `CHANGELOG.md`, tests/CI, current-version
  candidate artifacts, release/distribution, migration, and security impact;
- record notable development changes under Unreleased. In a separately
  authorized release freeze, require one nonempty
  `## [<VERSION>] - YYYY-MM-DD` section in the same commit as the VERSION change.
  Preserve historical notes. The exact `v<VERSION>` tag identifies the frozen
  source, and publication verifies the notes and previously verified bytes.

A predecessor-only note such as "document later" is not a valid handoff. The
successor must carry the obligation in its own canonical backlog scope so a
future implementation chat can discover it without reading historical work.
These are semantic completion obligations; the current checker does not infer
all of them from arbitrary diffs. Sprint-level documentation review remains an
aggregate backstop rather than the first reconciliation point.

## Regression and CI boundary

`cmd/doccheck` is a development command using only Go's standard library; the
product server does not import it. Its fixtures cover filename exceptions,
Unicode and prose boundaries, malformed text, symlinks, missing/duplicate
anchors, reference links, case mismatches, path escapes, ignored/vendor files,
and failed Git inventory. The normal full Go tests include these regressions.

The composite PowerShell gate runs a deterministic positive and negative
fixture matrix for human status and independent sprint placement, then checks the real
backlog and sprint tables. It keeps technical result and protocol states outside
the human-status contract.

CI runs the checker on Windows and Ubuntu and runs the composite gate on the
exact PR head. Local README and build metadata changes also run the targeted
archive naming contract. Hosted CI checks cross-cutting consumers before merge.
Changes to PowerShell or CI additionally require the shell gates in
[testing](testing.md). Public CI consumes only checkout files and standard
runner tools, never personal paths, credentials, or contributor-local reports.

## PowerShell compatibility

Compatibility requires PowerShell major 7 and minor 6. Record the observed
patch separately and maintain against the latest serviced 7.6 patch unless a
documented fix establishes a higher minimum.
