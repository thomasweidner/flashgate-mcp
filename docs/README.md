# FlashGate documentation

This index describes the branch or tag that contains it. On `main`, the
pages below include unreleased changes. Start with the
[release quickstart](../README.md#quickstart-for-windows-and-linux) to install
a public binary and use the documentation for that release.

## Users and operators

- [Download and verify](../README.md#download-and-verify) the public packages.
- [First setup](client-setup.md#verify-and-extract) covers extraction and the read-only root.
- [Migration](migration.md) covers early releases and existing configurations.
- [Changelog](../CHANGELOG.md) records changes by release.

## Client integration

- [Local client setup](client-setup.md#connect-your-mcp-client) includes launch examples, acceptance checks, troubleshooting and rollback.
- [Optional FlashGate agent skill](client-setup.md#optional-flashgate-agent-skill) covers offline installation and export.
- [Protocol](protocol.md) explains STDIO, initialization, framing and tool calls.
- [MCP conformance](mcp-conformance.md) describes the native checks and their proof scope.

## Configuration and tool reference

- [Runtime configuration](configuration.md) explains trusted sources, roots, profiles, policies and limits.
- [Tools](tools.md) covers discovery, arguments, errors and results.
- [Tool conventions](tool-conventions.md) defines public tool and schema contracts.

## Architecture and security

- [Architecture](architecture.md) describes current components and accepted target boundaries.
- [Specification](specification.md) defines functional requirements and scope.
- [Architecture decisions](adr/README.md) records decisions and their rationale.
- [Security model](security.md) describes trust, confinement and authorization.
- [Public security policy](../SECURITY.md) covers support and private reporting.
- [Dependency security assessment](security-assessment.md) explains the separate post-publication assessment.
- [Structured audit](audit-lifecycle.md) covers correlation, protected storage and failure modes.
- [Execution identity](execution-identity-backends.md) explains caller and backend separation.

## Development and testing

- [Contributing](../CONTRIBUTING.md) explains change scope, validation and review.
- [Coding style](coding-style.md) covers implementation conventions.
- [Testing](testing.md) and [coverage](development/code-coverage.md) describe the quality gates.
- [Workflow pinning](workflow-pinning.md) explains dependency updates and workflow policy.
- [Benchmarks](../benchmarks/README.md) covers methodology, measurements and budgets.
- [Documentation style](documentation-style.md) and [quality gate](documentation-quality-gate.md) cover maintained docs.

## Build and release

- [Build metadata](build-metadata.md) covers product identity, binaries and archive generation.
- [Artifact verification](artifact-verification.md) covers native binaries, archives, provenance and leak checks.
- [Metadata validation](metadata-validation.md) documents operator-facing checks.
- [Release publication](prerelease-publication.md) describes candidate verification, authorization and publication.

## Planning and roadmap

The [roadmap](roadmap.md) summarizes current and planned capabilities.
[BACKLOG.md](../BACKLOG.md) owns work, status and milestones. The
[planning index](planning/README.md) groups the accepted target contracts.
The [implementation contract](planning/implementation-contract.md) and
[architecture traceability](planning/architecture-traceability.md) record
prerequisites, existing retrofit targets and acceptance for technical work.

## Project identity and branding

- [Project identity](project-identity.md) defines public product identifiers.
- [Branding assets](../assets/branding/README.md) documents the icon, documentation art and attribution.
- [Third-party notices](../THIRD-PARTY-NOTICES.md) records upstream licenses.
