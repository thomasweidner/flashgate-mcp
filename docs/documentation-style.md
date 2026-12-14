# Documentation style

## Audience and purpose

Public FlashGate documentation serves users, operators, integrators, and
contributors. It must be sufficient to understand, use, build, test, release,
and contribute to the product without private workflow files or infrastructure.

Retain current product contracts, security boundaries, operating instructions,
reproducible test and build guidance, architecture decisions, and accepted
product plans. Distinguish implemented behavior from accepted targets.

Personal work logs, individual review runs, vacation or mobile work plans,
transient PR queues, and historical backlog or sprint renumbering reports do
not belong in the active public documentation tree. Preserve their evidence
outside the public tree before removal. Do not create a public evidence archive
as a substitute for this separation.

Removing a report does not resolve its findings. Preserve every still-relevant
requirement in its canonical product document, and retain unresolved work under
its existing backlog owner. Never change task status solely because a report
has been removed.

## Language

Write all maintained prose in English, including headings, tables, captions,
example explanations, and comments in documentation examples.

Do not translate public API identifiers, command names, field names, literal
configuration values, proper names, or attribution text. Preserve licenses and
third-party notices as required. Non-English and Unicode data may remain when
it is necessary to demonstrate or test actual product behavior; label that
purpose explicitly.

A language scan identifies candidates for review; it cannot prove that every
sentence is English. Combine automated detection with editorial inspection.
Do not substitute an ASCII-only or umlaut prohibition for language review.

## Filenames

Use short English topic names in `lower-kebab-case.md`. Use directories for
subject grouping. Do not encode a creation date, PR number, sprint number,
review run, authoring client, or personal working mode in the filename.

Keep stable decision identifiers such as `ADR-005` and `DEC-FP-002` in document
headings and references, not as filename prefixes. Do not renumber a decision
when renaming its file. Necessary dates and version applicability belong in
the content.

The explicit conventional-name exceptions are:

- `README.md` at repository or directory entry points;
- root `CHANGELOG.md`, `CONTRIBUTING.md`, `AGENTS.md`, and `BACKLOG.md`;
- root `SECURITY.md` for the public security policy;
- `internal/agentskill/flashgate/SKILL.md` for the Agent Skills entry file;
- root `THIRD-PARTY-NOTICES.md` and `LICENSE`.

This rule applies to maintained documentation, not to technical source-code
naming, externally specified formats, generated release artifacts, or third-party
files. Do not rename technical identifiers or fixtures to enforce prose rules.

Choose the shortest name that remains unambiguous. Do not add unexplained
abbreviations or impose an arbitrary character limit.

## Structure and authority

The documentation entry point identifies user guidance, reference material,
architecture decisions, contributor guidance, and accepted planning separately.
Use one canonical location for each contract and link to it instead of copying
requirements into multiple competing authorities.

The [public security policy](../SECURITY.md) owns private reporting, disclosure
and support. The [technical security model](security.md) owns product security
boundaries. The [release scope](planning/release-scope.md#version-10-release-gate)
owns stable release acceptance. The README distributed in release archives
uses absolute GitHub links for the version's online documentation and the
public security policy. Use relative links for normal repository navigation.
Bind the version link and refresh confirmed download links according to the
[release publication procedure](prerelease-publication.md#download-and-verify).

Use capability, requirement and interface names in public headings and links.
Describe dependencies as the technical conditions a consumer needs. Identify
the existing control or interface a change must retrofit and the acceptance
evidence it must produce.

[`BACKLOG.md`](../BACKLOG.md) owns backlog IDs, ownership, status,
milestones and task-specific acceptance. The [implementation contract](planning/implementation-contract.md)
owns shared technical readiness and retrofit rules. [Architecture traceability](planning/architecture-traceability.md)
binds requirements, prerequisites, reuse, retrofit and validation. A planning
change that adds or materially changes technical backlog work updates both
authorities and identifies affected current controls.

Use a backlog link when readers need current execution status. Preserve open
work-item IDs and their concrete obligations. Before retiring a completed
work-item reference, preserve the product contract and confirm that each open
successor records the inherited obligations in its own backlog acceptance.
Keep stable ADR and decision identities, historical release facts and existing
machine-readable bindings. Check downstream consumers before changing a
structured marker or compatibility anchor.

`CHANGELOG.md` remains the sole manually maintained narrative release-notes
source. Preserve release history. Include user-relevant migration guidance when
released behavior changes; do not confuse product migration with internal task
renumbering.

## Safe changes

Before moving or removing a document, identify incoming links, section anchors,
plain path references, tests, scripts, CI consumers, and generator inputs.
Preserve decision identifiers and machine-readable section markers. Update all
affected active references together.

Do not erase an architecture decision solely because it contains historical
context. Retain rationale that still explains the product. Resolve contradictory
implementation statements against current code and accepted decisions, without
silently changing security, compatibility, or release contracts.

Archive original evidence byte-for-byte outside the public tree before deleting
its active copy. Record the disposition and source identity in the internal
report. An old Git commit remains history; removing a file from the current tree
does not rewrite Git history.

## Guides and navigation

Organize the [documentation index](README.md) around reader tasks. Link to
each maintained document from that index or through a relevant topic or
decision index. Aim for at most three meaningful links from the project
README. Use link labels that describe the destination, exact path case and
stable heading anchors. Prefer the primary specification or maintainers'
documentation for external facts. Pin revision-specific claims to immutable
tags or commits where the source has them.

Keep the user path to a first read short and runnable with the documented
operating system's built-in tools and a compatible client. Put Go, validation
scripts and other contributor tooling in the contributor route. Document
what each risky or irreversible step checks first, what success looks like,
and how to stop after failure. Use a small read-only data directory in setup
examples and preserve unrelated settings.

## Visuals and accessibility

Use the [README overview graphic](../assets/branding/flashgate-overview.svg)
as the visual reference for new and updated diagrams. Its navy rounded cards,
muted blue lines, system type and functional line icons establish the style.
Pair icons with text. Use selective gold to highlight a server or key control.
Use labeled routes and distinct outlines for authorization, denials, trust
boundaries and planned components.

![The diagram style uses navy rounded cards, gold accents for key controls, distinctive denied paths and dashed outlines for planned components. Preserve accurate arrows, editable source and narrow-width readability.](../assets/diagrams/visual-style.svg)

Use self-contained, editable SVG for published diagrams. Place new artwork in
`assets/diagrams/` and reference it by a relative path with meaningful alt
text. Explain key facts in the surrounding prose. SVG must avoid active
content, trackers, external references and remote fonts. Preserve the source
and license or attribution of any borrowed art.

Prioritize accuracy, editability and legibility. Mark actual process, trust,
authorization and native boundaries and keep denial and response paths clear.
Use explicit labels to distinguish current behavior, candidate behavior and
Version 1.0 targets. Present engineering goals separately from verified
results. Require reproducible evidence for measurements and authoritative
sources for ratings or certifications. Give charts units, comparable scales
and measurement sources. Review each visual at desktop and narrow widths in
light and dark themes. Prefer a vertical flow when it improves legibility.

## Validation

Review every maintained document, not only a fixed list of core files. Check
English prose, naming, local links and anchors, canonical ownership, retained
contracts, and absence of personal workflow dependencies. Classify third-party
and intentional non-English data explicitly rather than ignoring whole active
documents.

Run the documentation consistency gate and directly affected regression tests.
Changes to executable validators also require the applicable shell and platform
gates in the testing documentation. A passing language or link scan is not
proof that implementation and status claims are correct.
