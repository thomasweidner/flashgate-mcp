# FlashGate MCP

**Fast, secure and local-first host operations for MCP.**

FlashGate MCP is a vendor-neutral, open-source server for controlled local
host operations. Today it provides secure, root-confined filesystem access.
Connect a local MCP client to list directories, read text and inspect metadata
in folders you choose. FlashGate starts with a read-only profile. Writes
require a writable profile and permission on the configured roots.
Profiles can [exclude specific tools or operations](docs/configuration.md#restrict-tools-and-operations).
In the development build, [server instructions](docs/protocol.md#server-instructions)
guide clients through the operations available to their effective profile.
The development build also embeds the optional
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

> **Current public release: v0.4.0**
>
> [Download](#download-and-verify) ·
> [Release notes](https://github.com/thomasweidner/flashgate-mcp/releases/tag/v0.4.0) ·
> [Release documentation](https://github.com/thomasweidner/flashgate-mcp/tree/v0.4.0/docs)
>
> **Development documentation** includes unreleased changes. Use the
> documentation for your installed version when configuring FlashGate or
> calling its tools.

The v0.5.0 archives include this README. Use the
[v0.5.0 documentation tree](https://github.com/thomasweidner/flashgate-mcp/tree/v0.5.0/docs)
for the matching client setup and migration guide.

## Contents

- [Download and verify](#download-and-verify)
- [Quickstart for Windows and Linux](#quickstart-for-windows-and-linux)
- [Connect your MCP client](#connect-your-mcp-client)
- [Try your first task](#try-your-first-task)
- [Security by design](#security-by-design)
- [Current capabilities](#current-capabilities)
- [Documentation and roadmap](#documentation-and-roadmap)
- [Development, testing, and contributing](#development-testing-and-contributing)
- [License](#license)

## Download and verify

**v0.4.0 is the current public release.** See the
[release notes](https://github.com/thomasweidner/flashgate-mcp/releases/tag/v0.4.0)
or [all versions](https://github.com/thomasweidner/flashgate-mcp/releases).
For v0.3.0, use its [versioned startup guide](https://github.com/thomasweidner/flashgate-mcp/blob/v0.3.0/README.md#basic-usage).

| Platform | Platform status | Download |
| --- | --- | --- |
| Windows x64 | Stable | [Windows x64 ZIP](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.4.0/flashgate-mcp_0.4.0_windows_x64.zip) |
| Windows ARM64 | Preview | [Windows ARM64 ZIP](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.4.0/flashgate-mcp_0.4.0_windows_arm64.zip) |
| Linux x64 | Stable | [Linux x64 TAR.GZ](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.4.0/flashgate-mcp_0.4.0_linux_x64.tar.gz) |
| Linux ARM64 | Preview | [Linux ARM64 TAR.GZ](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.4.0/flashgate-mcp_0.4.0_linux_arm64.tar.gz) |

Save your platform archive and [SHA256SUMS](https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.4.0/SHA256SUMS)
from the same release in one directory. Keep both original filenames. GitHub's
separate **Source code** downloads are for building from source. ARM64
remains Preview until the first fully qualified release for each platform.
See the [platform policy](docs/adr/product-metadata.md#target-architectures).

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
3. [Configure one small read-only data root](#configure-the-v040-data-root).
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
[v0.4.0 prerequisites](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#prerequisites).

### Configure the v0.4.0 data root

Save this UTF-8 TOML in a trusted configuration file outside the data root.
Use an existing data directory. On Linux, run `pwd -P` from that directory
and use its absolute path in the configuration.

```toml
[files]
default_id = "work"

[files.work]
path = 'C:\FlashGateData\ReadOnlyRoot'
```

Omitting `profiles.active` selects the read-only profile. The
[v0.4.0 STDIO launch contract](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#stdio-launch-contract)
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
`read_file` with these v0.4.0 arguments.

```json
{"root_id":"work","path":"README.md","maxBytes":4096}
```

Compare the returned text with the original file. See the
[v0.4.0 acceptance checks](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#acceptance-checks)
and [read tool contract](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/tools.md#read_file)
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

The public [protocol](docs/protocol.md) exposes MCP `2025-11-25` over direct
STDIO, with initialization, `ping`, discovery and tool calls. The
[tool reference](docs/tools.md) covers exact schemas, bounds and errors.
Direct STDIO uses protected local [structured audit](docs/audit-lifecycle.md)
by default. Version 1.0 extends that foundation with bounded search, managed
processes, typed command execution and system information. The
[roadmap](docs/roadmap.md) also tracks planned jobs and local service modes.

## Documentation and roadmap

### v0.4.0 package

Use the [versioned client setup](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#stdio-launch-contract),
[runtime configuration](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/configuration.md),
and [tool reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/tools.md).

### Development branch

This documentation covers the current source, including unreleased changes.
The [identifier migration guide](docs/migration.md#public-identifier-cutover)
applies when moving to a build that includes the cutover.

Current development builds can inspect local readiness with the unreleased
`flashgate-mcp check` command. Add `--json` for structured output or
`--config <absolute-path>` to select a trusted configuration. The separately
requested `check --active files` exercise uses test objects in the selected
configured roots. See [runtime diagnostics](docs/configuration.md#runtime-diagnostics)
for root selection, execution rights and exit codes.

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
