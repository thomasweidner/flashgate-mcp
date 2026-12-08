# FlashGate MCP security policy

## Supported Versions

The latest published regular release receives security maintenance, including
for versions below 1.0. Its predecessor leaves regular support as soon as a
newer regular release is published, including when only the patch number
changes. Support applies to one release at a time. FlashGate does not currently
offer long-term support.

The latest published prerelease receives best-effort security support. Older
prereleases do not receive regular maintenance. A prerelease or release
candidate does not end support for the latest regular release. Development
builds and release candidates carry no regular support commitment. We accept
security reports for any version.

Use the [published releases](https://github.com/thomasweidner/flashgate-mcp/releases)
and the [publication contract](docs/prerelease-publication.md) to identify what
was published. A development branch, a version file, a tag or a draft alone
does not establish support. GitHub's prerelease flag identifies the publication
channel independently of the product version.

## Reporting a Vulnerability

When the repository's private reporting form is available to you, use it to
[report a vulnerability privately](https://github.com/thomasweidner/flashgate-mcp/security/advisories/new).
The [public advisory list](https://github.com/thomasweidner/flashgate-mcp/security/advisories)
contains published advisories. This policy explains when and how to report.

If the private form is unavailable, open a public issue asking for a private
contact. Keep all vulnerability details, affected components and evidence out
of that issue. Keep the report private until a protected channel is available.
Use the [bug report process](CONTRIBUTING.md#product-defects) for ordinary
product defects that can be discussed publicly.

## Scope

This policy covers all official FlashGate components and functionality,
including future official extensions and integrations. Examples include
operation authorization, execution identity, named-root and effect boundaries,
MCP tool and resource delivery, transports, confidentiality, integrity,
availability, resource limits, configuration, audit and diagnostics. Build
inputs, dependencies, distribution, release artifacts and security-relevant
documentation are also in scope.

Use the [technical security model](docs/security.md) to identify implemented
boundaries, platform limitations and intentional local trust. Availability and
support depend on the actual release, configuration and platform. Obtain
permission before testing any system that you do not own or control.

## Report Requirements

Include the affected release or commit, operating system, relevant mode and a
redacted description of the configuration. Describe the affected boundary,
expected and observed behavior, impact and minimal steps using synthetic data
where possible. Include any known mitigation and whether the issue is already
public. An incomplete report is welcome if it gives us enough to start triage.

## Confidentiality

Exclude credentials, tokens, private keys, personal data, unredacted production
configuration and full host logs. Share only the evidence needed to investigate.
Redact paths, account names and sensitive state. Use a safe correlation ID
where it helps connect events. Follow the [audit guidance](docs/audit-lifecycle.md)
when sharing diagnostics. Keep private evidence out of public advisories.
Identify reporters publicly only with their consent.

## Vulnerability Handling

Maintainers triage reports privately, reproduce the observed behavior when
possible, and check affected releases and the security boundary involved.
They assess impact, coordinate a fix or mitigation and validate it through the
existing quality and release gates. Handling is best effort. There are no
guaranteed response or remediation times.

## Coordinated Disclosure

Maintainers and reporters coordinate disclosure based on severity, exposure,
available mitigations and release readiness. Maintainers may warn users earlier
when they face a substantial immediate risk or active exploitation. There is
no fixed disclosure deadline or indefinite confidentiality requirement.

Use GitHub Security Advisories for coordinated publication. An advisory should
identify affected and fixed versions, impact, mitigations and upgrade guidance.
Maintainers may request a CVE when appropriate. Credit is opt-in.

## Third-Party Components

Report a third-party issue privately to FlashGate when an official distribution
or integration is affected. Maintainers coordinate with upstream when needed.
Use the external maintainer's reporting channel for issues confined to an
independently maintained component. A community integration does not acquire
FlashGate maintenance or support merely by interoperating with the product.

## Security Updates

Security fixes use the established validation and publication process. Consult
the advisory and [release notes](CHANGELOG.md) for affected versions, mitigation
and upgrade guidance. Where no maintained fix is available, follow any published
mitigation and move to a maintained release when one is available.

## Release Policy

Regular release validation must confirm that this policy applies to the exact
candidate and intended regular publication. The release owner must verify the
private reporting channel, supported-release rules, disclosure responsibility
and applicable evidence before publishing. Unconfirmed required evidence blocks
regular publication. See the [public release strategy](docs/planning/release-scope.md#public-release-strategy).
The [Version 1.0 release gate](docs/planning/release-scope.md#version-10-release-gate)
includes these policy obligations in that milestone's acceptance.
