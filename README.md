# FlashGate MCP

**Fast, secure and local-first host operations for MCP.**

FlashGate MCP is a vendor-neutral, open-source server for controlled local
host operations. Today it provides secure, root-confined filesystem access.
Connect a local MCP client to list directories, read text and inspect metadata
in folders you choose. FlashGate starts with a read-only profile. Writes
require a writable profile and permission on the configured roots.
Profiles can [exclude specific tools or operations](docs/configuration.md#restrict-tools-and-operations).
Release 0.5.0 provides [server instructions](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/protocol.md#server-instructions)
that describe the operations available to the client's effective profile.
It also embeds the optional
[FlashGate agent skill](docs/client-setup.md#optional-flashgate-agent-skill)
for explicit offline installation.

## Engineering & Quality Goals

These goals guide FlashGate's development.

| Product goals | Engineering goals |
| --- | --- |
| :shield: **Security by Design**<br>Explicit security and trust boundaries | :gear: **Engineering Quality**<br>Maintainable code and reproducible validation |
| :zap: **High Performance**<br>Low latency and high throughput | :link: **Interoperability**<br>MCP standards and client compatibility |
| :seedling: **Resource Efficiency**<br>Low CPU and memory consumption | :computer: **Cross-Platform**<br>Portable runtime and platform support |
| :speech_balloon: **Token Efficiency**<br>Efficient interaction with AI agents | :package: **Trusted Releases**<br>Verifiable artifacts and build provenance |

## How FlashGate works

![A local MCP client connects over STDIO to the FlashGate server. The server checks profiles, capabilities, named roots and limits before accessing the Windows or Linux filesystem.](assets/branding/flashgate-overview.svg)

FlashGate ships as a native Go executable for Windows and Linux. It launches
under your OS account, needs no interpreter runtime and accepts local STDIO
connections from compatible MCP clients. Bounded work and compact catalogs and
responses keep tool calls focused on the data they need.

> **Latest regular release**
>
> [Download](#download-and-verify) ·
> [Latest release and notes](https://github.com/thomasweidner/flashgate-mcp/releases/latest)
>
> **Development documentation** includes unreleased changes. Use the
> documentation for your installed version when configuring FlashGate or
> calling its tools.

## Contents

- [Download and verify](#download-and-verify)
- [Version 0.5.0 downloads](#version-050-downloads)
- [Quickstart for Windows and Linux](#quickstart-for-windows-and-linux)
- [Connect your MCP client](#connect-your-mcp-client)
- [Try your first task](#try-your-first-task)
- [Security by design](#security-by-design)
- [Current capabilities](#current-capabilities)
- [Documentation and roadmap](#documentation-and-roadmap)
- [Development, testing, and contributing](#development-testing-and-contributing)
- [License](#license)

## Download and verify

Open the [latest regular release](https://github.com/thomasweidner/flashgate-mcp/releases/latest)
or browse [all versions](https://github.com/thomasweidner/flashgate-mcp/releases).
Download your platform archive and `SHA256SUMS` from the same release. Use
the README and quickstarts at that release's tag.
If you opened this page at a release tag, select that version in the release
list, including its prerelease suffix when present.

## Version 0.5.0 downloads

For v0.3.0, use its [versioned startup guide](https://github.com/thomasweidner/flashgate-mcp/blob/v0.3.0/README.md#basic-usage).

| Platform | Platform status | Download |
| --- | --- | --- |
| Windows x64 | Stable | [Windows x64 ZIP](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.5.0/flashgate-mcp_0.5.0_windows_x64.zip) |
| Windows ARM64 | Preview | [Windows ARM64 ZIP](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.5.0/flashgate-mcp_0.5.0_windows_arm64.zip) |
| Linux x64 | Stable | [Linux x64 TAR.GZ](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.5.0/flashgate-mcp_0.5.0_linux_x64.tar.gz) |
| Linux ARM64 | Preview | [Linux ARM64 TAR.GZ](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.5.0/flashgate-mcp_0.5.0_linux_arm64.tar.gz) |

Save your platform archive and [SHA256SUMS](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.5.0/SHA256SUMS)
from the same release in one directory. Keep both original filenames. GitHub's
separate **Source code** downloads are for building from source. The four
archives are unsigned. The ARM64 preview archives use x64-hosted cross-build
and static checks. See the [v0.5.0 platform policy](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/adr/product-metadata.md#target-architectures).
Each ARM64 platform remains Preview until its first fully qualified release.
See the [platform promotion criteria](docs/adr/product-metadata.md#stable-promotion).

<!-- The release archive-name contract test reads these canonical templates.
flashgate-mcp_<version>_windows_x64.zip
flashgate-mcp_<version>_windows_arm64.zip
flashgate-mcp_<version>_linux_x64.tar.gz
flashgate-mcp_<version>_linux_arm64.tar.gz
-->

### Windows verification

Follow the [Windows verification and extraction](docs/client-setup.md#windows-verification-and-extraction)
steps in Windows PowerShell 5.1. The block verifies the ZIP with
`Get-FileHash` before `Expand-Archive` or the first executable call.

### Linux verification

Follow the [Linux verification and extraction](docs/client-setup.md#linux-verification-and-extraction)
steps in a standard shell. The block checks the TAR.GZ with `sha256sum`
before `tar` or the first executable call.

SHA-256 checks whether the archive matches the reference bytes. Establish trust
in the release channel separately, since a checksum delivered with the archive
does not authenticate its publisher.

## Quickstart for Windows and Linux

1. Download the matching archive and checksum file.
2. Verify and extract into a new directory you own, outside the data root.
   Follow the [Windows quickstart](#windows-quickstart) or the [Linux quickstart](#linux-quickstart).
3. [Configure one small read-only data root](#configure-the-v050-data-root).
   For a first test, choose a directory with a short UTF-8 `README.md` file.
4. [Connect your client](#connect-your-mcp-client) and [list the root](#try-your-first-task).

### Windows quickstart

Use the [Windows block](docs/client-setup.md#windows-verification-and-extraction)
and continue after `Quickstart checks passed.` Keep the resulting absolute
`flashgate-mcp.exe` path for your client.

### Linux quickstart

Use the [Linux block](docs/client-setup.md#linux-verification-and-extraction)
and continue after `Quickstart checks passed.` Keep the resulting absolute
`flashgate-mcp` path. The Linux backend needs kernel support for `openat2`
and a suitable native filesystem. See the
[client prerequisites](docs/client-setup.md#prerequisites).

### Configure the v0.5.0 data root

Save this UTF-8 TOML in a trusted configuration file outside the data root.
Use an existing data directory. On Linux, run `pwd -P` from that directory
and use its absolute path in the configuration.

```toml
[files]
default_root_id = "work"

[files.work]
path = 'C:\FlashGateData\ReadOnlyRoot'
```

Omitting `profiles.base_profile_id` selects the read-only profile. The
[v0.5.0 STDIO launch contract](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/client-setup.md#stdio-launch-contract)
describes trusted default paths and the `--config` option.

## Connect your MCP client

Launch the verified executable directly as a local STDIO server. Supply the
absolute executable path and an argument array. Use `[]` for the trusted
user-default configuration or `["--config", "<absolute-config-path>"]` for an
explicit file. Preserve unrelated client settings when adding FlashGate.

| Client | Setup |
| --- | --- |
| OpenAI Codex | [TOML entry](docs/client-setup.md#openai-codex) |
| Claude Desktop | [Desktop JSON entry](docs/client-setup.md#claude-desktop) |
| Claude Code | [CLI registration](docs/client-setup.md#claude-code) |
| Visual Studio Code / GitHub Copilot | [Native Copilot configuration](docs/client-setup.md#visual-studio-code--github-copilot) |
| Cursor | [Cursor JSON entry](docs/client-setup.md#cursor) |
| Cline | [Cline JSON entry](docs/client-setup.md#cline) |
| Other MCP clients | [Portable launch contract](docs/client-setup.md#other-mcp-clients) |

## Try your first task

> Use FlashGate to list the files in the configured `work` root. Leave the
> directory and files unchanged.

Look for a `list_directory` call with `{"root_id":"work","path":"."}` and
check that the result matches the visible contents of your test directory. A
client may prefix tool names with the server name. The read-only configuration
exposes five tools. Then ask the client to read the test file using
`read_file` with these v0.5.0 arguments.

```json
{"root_id":"work","path":"README.md","max_bytes":4096}
```

Compare the returned text with the original file. See the
[v0.5.0 acceptance checks](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/client-setup.md#acceptance-checks)
and [read tool contract](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/tools.md#read_file)
for the expected results.

## Security by design

- **Named roots.** Each operand names an authorized root and a relative path.
  FlashGate checks lexical containment and binds native filesystem access.
- **Read-only defaults.** The active profile, operation requirements, risk
  policy and effective root access govern discovery and invocation.
- **Bounded operations.** Limits cover protocol messages, file operations and
  results. Diagnostics use stderr and redact sensitive details.

FlashGate's application controls govern requests handled by the server. The
launching account's OS permissions still define what the process and client
can access on the host. Read the [security model](docs/security.md) for the trust
boundary and use the [public security policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)
for private reporting.

## Current capabilities

![The default profile exposes five read tools. Mutating tools require an explicitly writable profile and root rights. All operations remain subject to server authorization and limits.](assets/diagrams/capability-access.svg)

| Access | Available tools |
| --- | --- |
| Default read profile | `list_directory`, `read_file`, `get_path_info`, `list_roots`, `get_root_info` |
| Explicit writable profile and root grants | `write_file`, `create_directory`, `delete_path`, `copy_path`, `move_path` |

Release 0.5.0 supports MCP `2025-11-25` over direct STDIO, with
initialization, `ping`, discovery and tool calls. MCP `2026-07-28` is disabled
in that release. The [v0.5.0 tool reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/tools.md)
covers exact schemas, bounds and errors. Direct STDIO uses protected local
[structured audit](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/audit-lifecycle.md)
by default. Version 1.0 extends that foundation with bounded search, managed
processes, typed command execution and system information. The
[roadmap](docs/roadmap.md) also tracks planned jobs and local service modes.

## Documentation and roadmap

### v0.5.0 package

The [verification blocks](docs/client-setup.md#verify-and-extract) use the
published v0.5.0 filenames. For reference, see the tagged
[runtime configuration](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/configuration.md),
[tool reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/tools.md),
and [migration guide](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/migration.md#public-identifier-cutover).
The `flashgate-mcp check` command reports local readiness. Use `--json` for
structured output, `--config <absolute-path>` to select a trusted configuration,
or `check --active files` to opt in to filesystem probes. See the
[v0.5.0 diagnostics reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.5.0/docs/configuration.md#runtime-diagnostics).

### v0.4.0 package

Use the [versioned client setup](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#stdio-launch-contract),
[runtime configuration](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/configuration.md),
and [tool reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/tools.md).

### Development branch

The [development protocol matrix](docs/protocol.md#current-implementation)
defines the supported direct STDIO revisions, platforms and effective profiles
for the current source on `main`. Published packages retain the support status
documented for their release.

| Topic | Start here |
| --- | --- |
| Users and operators | [Client setup](docs/client-setup.md) and [migration](docs/migration.md) |
| Configuration and tools | [Configuration](docs/configuration.md) and [tool reference](docs/tools.md) |
| Architecture and security | [Architecture](docs/architecture.md) and [security](docs/security.md) |
| Planning and changes | [Roadmap](docs/roadmap.md), [backlog](BACKLOG.md) and [changelog](CHANGELOG.md) |
| All documentation | [Documentation index](docs/README.md) |

## Development, testing, and contributing

Use the version in `go.mod` to build from source. Go is a developer tool for
this project. The downloaded executable runs directly on its target platform.

```bash
go build -o build/flashgate-mcp ./cmd/server
```

Use `build/flashgate-mcp.exe` as the output on Windows. The
[contributor guide](CONTRIBUTING.md) explains scope and review. Use the
[validation entry point](docs/testing.md#validation-entry-point) for the current
checks, [benchmarks](benchmarks/README.md) for measurement and
[build metadata](docs/build-metadata.md) for release candidates.
For measured Windows and Linux statement coverage, open the test job summaries
from the [CI runs on main](https://github.com/thomasweidner/flashgate-mcp/actions/workflows/ci.yml?query=branch%3Amain+event%3Apush).
The [code coverage guide](docs/development/code-coverage.md) explains the
statement counts and the native test evidence.
The [coverage inventory](benchmarks/README.md#coverage-inventory) records the
active executable contracts. New benchmark results retain independently verifiable workflow evidence
before reporting wire, timing and resource measurements.

## License

FlashGate MCP is licensed under the [GNU General Public License v3.0](LICENSE).
See [third-party notices](THIRD-PARTY-NOTICES.md) and
[branding attribution](assets/branding/README.md) for bundled assets.
