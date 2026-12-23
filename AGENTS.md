# FlashGate MCP — Agent Guide

This repository contains the public FlashGate product, its tests, and its
portable contributor documentation.

## Required reading

Before a material change, inspect the current repository state and read:

1. The accepted owner and its scope. Read `BACKLOG.md` for backlog work, the
   bound GitHub Issue and fix authorization for an accepted defect, or the
   maintainer's assignment for standalone maintenance and release work.
2. `CONTRIBUTING.md` for contributor and validation requirements;
3. `docs/architecture.md`, `docs/security.md`, and `docs/testing.md`;
4. directly affected ADRs and technical documentation.

Do not infer unavailable files or project state from memory.

## Documentation

Use English for all maintained documentation. Follow
[the documentation style](docs/documentation-style.md) for stable topic names,
source ownership, links, and the separation of product guidance from personal
execution reports. Preserve live product requirements and backlog ownership
before retiring a document.

## Working rules

- Admit a product backlog item only for a concrete FlashGate product requirement
  with verifiable acceptance. Include the relevant tests, CI, documentation and
  release work in that product item's acceptance. Track standalone development
  infrastructure, documentation, release engineering and planning-rule work as
  maintainer assignments under the [contributor scope](CONTRIBUTING.md#scope).
- Apply the [product defect workflow](CONTRIBUTING.md#product-defects) during
  analysis, implementation, testing, review, handoff and completion. Correct
  in-scope findings with the current owner. Route independent product defects
  to GitHub Issues and suspected vulnerabilities through the
  [security policy](SECURITY.md#reporting-a-vulnerability).
- Keep changes inside one coherent, reviewable acceptance boundary.
- Select individual or grouped work against the current backlog and actual technical prerequisites. Bind each assignment to its owner, scope, acceptance and review.
- Apply the [implementation contract](docs/planning/implementation-contract.md)
  to accepted issue fixes. Bind acceptance and completion to the issue and
  the authorized fix scope.
- For every new or materially changed technical BL, apply [the implementation contract](docs/planning/implementation-contract.md) and update [architecture traceability](docs/planning/architecture-traceability.md) in the same planning change. Identify architecture role, prerequisites/reuse, existing retrofit targets, and acceptance before implementation; an architecture change names affected current controls.
- Preserve completed backlog work as history; do not reopen it implicitly.
- Before completing a backlog item, reconcile its `BACKLOG.md` status and explicitly disposition affected documentation, `CHANGELOG.md`/`VERSION`, tests/CI, candidate artifacts, release/distribution, migration, and security impact. Any intentionally deferred deliverable must be named in both the closing item and one concrete successor BL.
- Stop for a new product, architecture, security, platform, dependency,
  release, or scope decision instead of converting it into an assumption.
- Validate directly affected areas first, then run the applicable Candidate
  gates selected from the complete change. Validation infrastructure changes
  and release freezes retain the full matrix in `docs/testing.md`.
- Apply the [release lifecycle](docs/prerelease-publication.md#release-lifecycle)
  before a release freeze, tag or publication. Complete public readback
  before closing the freeze.
- Use `scripts/test.ps1` (or `python -B scripts/validation.py`) as the validation
  entry point: FAST during development, CANDIDATE for the converged review
  candidate, and PUBLISH to check unchanged evidence after independent review.
  Bind an external work root and follow the setup in `docs/testing.md`.
- Preserve FlashGate's local-first, least-privilege, fail-closed design.
- Do not add secrets, private host paths, credential material, or machine-local
  workflow dependencies to the repository.
- Treat external writes, credentials, permissions, services, releases, and
  destructive operations as explicit authorization boundaries.
- Never force-push unless an explicitly approved recovery procedure requires it.

The public repository must remain sufficient to build, test, release,
contribute to, and understand FlashGate without access to a private development
control plane.


## Review continuity and temporary resources

Technical implementation retains its required independent terminal review. Pure
documentation follows the actual risk decision; a valid review may be reused for
unchanged content, modes, scope and relevant dependencies. Commit or context changes
alone do not require another quality review. Existing Git, provider and platform
authorizations remain separate. State the explicit disposition of task-owned temporary
resources at closure; accepted delivery and physical cleanup are separate facts.
