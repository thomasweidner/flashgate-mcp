# Workflow pinning and dependency updates

The [workflow policy](../.github/workflow-policy.json) records reviewed GitHub
sources, full commit IDs and release tags. It also binds the PowerShell
packages, TDQS wheel lock and the reviewed execution documents. GitHub Actions
and external reusable workflows use `owner/repository@<full-commit-id>` with
the exact upstream version in a trailing comment.

## Update a dependency

1. Start with the existing Dependabot pull request or a focused dependency
   change. Check the release and commit in the official upstream repository.
   Review the implementation, transitive execution, inputs, outputs, runner
   support and requested privileges.
2. Update the pinned references and policy together. For a toolchain, verify
   the source, exact version, platform and digest. Keep the module version in
   `go.mod` and the approved wheel hashes in the [TDQS lock](../scripts/tdqs-requirements-windows.txt).
3. Run FAST and the affected contract checks through the [validation entry
   point](testing.md#validation-entry-point). A valid but changed workflow
   reports its observed document identity. Compare the semantic changes with
   the reviewed input before recording the new identity. Policy updates require
   independent review and the applicable Candidate and hosted checks.
4. Integrate with the regular contributor workflow. Roll back to a previously
   reviewed dependency in a new reviewed change.

## Enforcement

The offline policy test discovers the active YAML files under
`.github/workflows` and follows local reusable workflows and composite actions.
It checks reference kinds, local path boundaries, exact pins, permissions and
the blocking CI step. Container jobs, services and Docker actions require a
reviewed registry and immutable digest. Additional local action runtimes
require a separately qualified policy extension.

The document identities cover normalized YAML, including job and step order
where execution depends on it, shell commands, inputs, environment values and
triggers. They also bind commands that acquire dependencies. Mapping order,
whitespace between YAML tokens, line endings and ordinary comments can change
without renewing an identity. A release comment alongside an external pin
must still match the approved release. Duplicate and ambiguous keys, explicit
tags, aliases, anchors and merge keys are rejected.

GitHub's hosted runners, services and selected upstream action implementations
remain part of the trust boundary. The validator does not interpret shell code
or establish the identity of every transitive program an upstream action runs.
The review of shell, script and upstream changes remains a required control.

## Toolchains and permissions

Go uses the exact module toolchain with automatic switching disabled. The
publication job reads the Go version from its separately bound frozen source.
Native CI, metadata and original archive jobs use the shared PowerShell
setup for Windows and Linux AMD64 and ARM64. The policy requires the four
official 7.6.11 package URLs and SHA-256 digests. Execution checks bind the
resolved executable, PowerShell version, native host and process architectures
to the reviewed package. The lint job verifies the pinned golangci-lint
archive. TDQS uses one exact Windows AMD64 CPython version from the GitHub
runner tool cache, currently 3.14.11, with platform and version checks. The
workflow downloads only hash-locked wheels from PyPI, then installs them
offline. A runner cache that no longer provides the pinned patch requires a
reviewed policy update. ELF inspections use the runner's installed
`binutils` and `file` and record their versions.

Workflow tokens have at most `contents: read`. Only the
[manual prerelease publication job](prerelease-publication.md) has
`contents: write` and `actions: read`. Checkout steps disable persisted
credentials. The existing publication and release regressions still validate
exact source selection, triggers, credentials and artifact controls.
