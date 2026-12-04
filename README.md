# FlashGate MCP

**Fast, secure and local-first host operations for MCP.**

FlashGate MCP is an open-source, portable, native Go MCP server for controlled
local host operations. Today it provides secure, root-confined filesystem access.
Configure one or more named data roots, then connect a client to list files,
read text, or inspect metadata within those boundaries. Filesystem mutations
require explicitly configured access.

Native Windows and Linux binaries run directly over STDIO without Node.js, npm,
or a Go installation. FlashGate enforces configured path and operation boundaries
on the server, with limits on requests, file operations, and responses. Its
vendor-neutral core has no proprietary client or infrastructure dependency.

Tool discovery follows the instance's admitted effective profile and the
request's security context. Direct calls use the same available tool set and
still require authorization for the paths and effects in the request.

Check [GitHub Releases](https://github.com/thomasweidner/flashgate-mcp/releases)
for regular releases and prereleases. The examples below use the verified assets
for [v0.4.0](https://github.com/thomasweidner/flashgate-mcp/releases/tag/v0.4.0).
For v0.3.0, use its
[tagged startup guide](https://github.com/thomasweidner/flashgate-mcp/blob/v0.3.0/README.md#basic-usage).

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

Choose a release on the [Releases page](https://github.com/thomasweidner/flashgate-mcp/releases).
Download **your platform archive and
`SHA256SUMS` from the same release**, keeping their original filenames in one
directory. You do not need the other three platform archives.

The v0.4.0 download contract specifies these five assets:

| Platform | Archive for v0.4.0 | Naming template |
|---|---|---|
| Windows x64 | `flashgate-mcp_0.4.0_windows_x64.zip` | `flashgate-mcp_<version>_windows_x64.zip` |
| Windows ARM64 (Preview) | `flashgate-mcp_0.4.0_windows_arm64.zip` | `flashgate-mcp_<version>_windows_arm64.zip` |
| Linux x64 | `flashgate-mcp_0.4.0_linux_x64.tar.gz` | `flashgate-mcp_<version>_linux_x64.tar.gz` |
| Linux ARM64 (Preview) | `flashgate-mcp_0.4.0_linux_arm64.tar.gz` | `flashgate-mcp_<version>_linux_arm64.tar.gz` |
| Shared checksums | `SHA256SUMS` | `SHA256SUMS` |

In the naming templates, replace `<version>` with the product version without
the leading `v` (for example, `0.4.0`).

GitHub-generated **Source code** downloads are separate source archives.
There are no individual public `.sha256` files or extra public manifest/SBOM
assets. Windows and Linux x64 are Stable platform targets. The ARM64 archives
are Preview and currently receive x64-hosted cross-build and static checks.
See the [platform policy](docs/adr/product-metadata.md#target-architectures)
and [workflow coverage](docs/build-metadata.md#continuous-validation).

Verify the **archive bytes before extraction or execution**. SHA-256 checks
that the archive matches the reference hash you use. A checksum downloaded
alongside an archive is not a signature or independent publisher authentication;
establish trust in the release channel separately.

### Windows verification

In PowerShell, from the directory containing the selected ZIP and `SHA256SUMS`:

```powershell
& {
    $archive = 'flashgate-mcp_0.4.0_windows_x64.zip'
    $pattern = '^[0-9a-f]{64}  ' + [regex]::Escape($archive) + '$'
    $records = @(Get-Content -LiteralPath '.\SHA256SUMS' |
        Where-Object { $_ -cmatch $pattern })
    if ($records.Count -ne 1) { throw 'Expected exactly one selected-archive checksum.' }
    $expected = $records[0].Substring(0, 64)
    $actual = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -cne $expected) { throw 'SHA-256 mismatch. Do not extract or run this archive.' }
    "SHA-256 OK: $archive"
}
```

For Windows ARM64, change only the archive name to the matching table entry.
Continue only after `SHA-256 OK`.

### Linux verification

With GNU `sha256sum`, from a directory containing only your selected TAR.GZ
and `SHA256SUMS`:

```bash
(
    set -eu
    archive='flashgate-mcp_0.4.0_linux_x64.tar.gz'
    test -f "$archive"
    awk -v name="$archive" '$2 == name { count++ } END { exit(count != 1) }' SHA256SUMS
    sha256sum --strict --ignore-missing --check SHA256SUMS
)
```

For Linux ARM64, change only the archive name. Expect the selected archive's
name followed by `OK` and exit status 0. Stop on a missing/duplicate selected
record, missing archive, malformed checksums, or mismatch.

Contributors can also use the existing
[selected-platform verifier](docs/prerelease-publication.md#selected-platform-download-verification).
The [publication guide](docs/prerelease-publication.md#download-and-verify)
explains current downloads and preserves the original publication history.

## Quickstart for Windows and Linux

You need a matching verified binary and a local MCP client that can launch a
STDIO server. The server itself needs no Node.js/npm runtime, interpreter,
network listener, WSL, or administrator session. Building from source has
[separate developer requirements](#development-testing-and-contributing).

Choose an archive and run the quickstart on a host with the matching operating
system and architecture.

Each archive contains one versioned directory with the binary, `LICENSE`,
`README.md`, and `THIRD-PARTY-NOTICES.md`. Extract to a user-writable location
**outside the data directory**. The paths below are examples, not installation
defaults; replace them with your actual absolute paths. Choose a small existing
data directory containing a harmless text file such as `hello.txt` for the first
test. Avoid granting an entire drive, home directory, or synchronized storage
tree. See [root prerequisites](docs/client-setup.md#prerequisites).

### Windows quickstart

After verifying the Windows x64 ZIP, choose an absent destination under a
directory you own. Replace the example destination below. Existing destinations
are rejected, including a tree containing an older binary. Do not modify the
destination concurrently while these checks run.

**Requires PowerShell 7.6.x (`pwsh`).** Windows PowerShell 5.1 is not supported
by this quickstart. The block checks the runtime before extraction.

```powershell
& {
    $destination = 'C:\Tools\FlashGate'
    $process = $null
    try {
        if ($PSVersionTable.PSVersion.Major -ne 7 -or $PSVersionTable.PSVersion.Minor -ne 6) {
            throw 'Use PowerShell 7.6.x (pwsh) for this quickstart.'
        }
        if (Test-Path -LiteralPath $destination -ErrorAction Stop) {
            throw 'Destination already exists. Choose a new, absent directory.'
        }
        $archive = (Get-Item -LiteralPath '.\flashgate-mcp_0.4.0_windows_x64.zip' -ErrorAction Stop).FullName
        New-Item -ItemType Directory -Path $destination -ErrorAction Stop | Out-Null
        Expand-Archive -LiteralPath $archive -DestinationPath $destination -ErrorAction Stop
        $binary = Join-Path $destination 'flashgate-mcp_0.4.0_windows_x64\flashgate-mcp.exe'
        $binary = (Get-Item -LiteralPath $binary -ErrorAction Stop).FullName
        foreach ($argument in @('--version', '--help')) {
            $startInfo = [System.Diagnostics.ProcessStartInfo]::new()
            $startInfo.FileName = $binary
            $startInfo.UseShellExecute = $false
            $startInfo.ArgumentList.Add($argument)
            $process = [System.Diagnostics.Process]::new()
            $process.StartInfo = $startInfo
            if (-not $process.Start()) { throw 'Binary could not be started.' }
            $process.WaitForExit()
            $exitCode = $process.ExitCode
            $process.Dispose()
            $process = $null
            if ($exitCode -ne 0) { throw "Binary $argument failed with exit code $exitCode." }
        }
        'Quickstart checks passed.'
    }
    catch {
        throw
    }
    finally {
        if ($null -ne $process) { $process.Dispose() }
    }
}
```

Continue only after `Quickstart checks passed.`, following `flashgate-mcp 0.4.0`
and CLI help. Any error stops the block before later checks; a partial extraction
must not be reused. The block adds no cleanup or permission command: inspect any
remaining output and choose a different absent destination before retrying.
On Windows ARM64, use the ARM64 archive and versioned directory. No installer
or service registration is needed.

To inspect full build identity, add `--version --verbose`. Version/help modes
exit without starting an MCP session.

### Linux quickstart

After verifying the Linux x64 TAR.GZ, replace `/data/flashgate-example/tools` with an
absent directory under an existing parent you own. `mkdir` intentionally has no
`-p`: an existing destination, even one containing a binary, must stop the block.
Do not modify the destination concurrently.

The `/data/flashgate-example` prefix is a placeholder for an existing writable
parent directory you own, not an installation default. Replace it consistently
in the shell commands and client examples; use actual absolute paths.

```bash
(
    set -eu
    archive='flashgate-mcp_0.4.0_linux_x64.tar.gz'
    destination='/data/flashgate-example/tools'
    test -f "$archive"
    mkdir -- "$destination"
    tar -xzf "$archive" -C "$destination"
    "$destination/flashgate-mcp_0.4.0_linux_x64/flashgate-mcp" --version
    "$destination/flashgate-mcp_0.4.0_linux_x64/flashgate-mcp" --help
    printf '%s\n' 'Quickstart checks passed.'
)
```

Continue only after `Quickstart checks passed.`, following `flashgate-mcp 0.4.0`
and CLI help. Extraction or binary failure aborts the subshell, with no later
binary call or success message. Partial output is retained for inspection;
choose a different absent destination before retrying. No cleanup or permission
command is run. On Linux ARM64, use the ARM64 archive and versioned directory.
The extracted binary needs execute permission on a filesystem that
allows execution; see [client setup](docs/client-setup.md#stdio-launch-contract).

Native Linux filesystem access requires kernel and filesystem support for the
[current-process backend](docs/client-setup.md#prerequisites).

## Connect your MCP client

The client examples below use the v0.4.0 paths from the quickstarts. Replace
the example executable and data paths with your actual absolute paths.

Copy the [TOML template](docs/flashgate-config.toml) to the executing user's
`~/.flashgate/flashgate_config.toml`. Set `files.work.path` to your existing
data directory. The template selects `work` as the default root. FlashGate
starts with the `read` profile.
See [runtime configuration](docs/configuration.md) for path and ownership rules.
The client can launch with an empty argument array for that default or pass
`--config` and an absolute path to a trusted alternate file.
Normal invocation waits for newline-delimited JSON-RPC on stdin; an idle terminal
with no banner does not prove a successful MCP connection. Stdout is reserved
for protocol messages; diagnostics use stderr.

Use one platform example for your client. Back up its existing configuration,
add or update only the `flashgate` entry, and preserve unrelated settings and
servers. The examples describe an operator-applied change, not an automatic
registration. Keep the binary and TOML outside the configured data root for
current builds. See the [configuration rollout](docs/migration.md#configuration-protection-rollout)
before changing placement during an upgrade or rollback.
Use an existing absolute data root for client setup and a prebuilt executable.
See [client setup](docs/client-setup.md) for acceptance and rollback.

### Codex: config.toml

Add the entry to your user `~/.codex/config.toml` (Windows:
`%USERPROFILE%\.codex\config.toml`). Follow the official
[Codex MCP guide](https://developers.openai.com/codex/mcp) and
[configuration reference](https://developers.openai.com/codex/config-reference).
The `command` is one absolute executable path.

**Windows x64 example** (TOML literal strings preserve backslashes):

```toml
[mcp_servers.flashgate]
command = 'C:\Tools\FlashGate\flashgate-mcp_0.4.0_windows_x64\flashgate-mcp.exe'
args = []
```

**Linux x64 example** (alternative entry for a native Linux client):

```toml
[mcp_servers.flashgate]
command = "/data/flashgate-example/tools/flashgate-mcp_0.4.0_linux_x64/flashgate-mcp"
args = []
```

Reload/restart the client as required by its version, then inspect its MCP
server/tool list. In Codex CLI, `/mcp` shows active MCP servers. Continue with
[the first task](#try-your-first-task) after `flashgate` connects.

### Claude Desktop: claude_desktop_config.json

Open **Settings → Developer → Edit Config** to locate
`claude_desktop_config.json`. On Windows, the documented location is
`%APPDATA%\Claude\claude_desktop_config.json`; see the official
[local-server integration guide](https://modelcontextprotocol.io/docs/2026-07-28/develop/connect-local-servers).
**Claude Desktop for Linux is in beta**, as documented in Anthropic's
[installation and availability guide](https://support.claude.com/en/articles/10065433-install-claude-desktop).
On Linux, use the file opened by **Edit Config** in your actual client version
instead of assuming a fixed configuration path. These configuration examples
have not been tested in a real Claude Desktop session.
The MCP guide's Node.js-based filesystem-server example is a different server; FlashGate
runs its own native executable.

**Windows x64 example** (JSON backslashes must be escaped):

```json
{
  "mcpServers": {
    "flashgate": {
      "command": "C:\\Tools\\FlashGate\\flashgate-mcp_0.4.0_windows_x64\\flashgate-mcp.exe",
      "args": []
    }
  }
}
```

**Linux x64 example** (Claude Desktop for Linux beta):

```json
{
  "mcpServers": {
    "flashgate": {
      "command": "/data/flashgate-example/tools/flashgate-mcp_0.4.0_linux_x64/flashgate-mcp",
      "args": []
    }
  }
}
```

These are complete minimal examples for an otherwise empty configuration; add
the entry to your existing `mcpServers` object rather than replacing the file.
Completely quit and restart Claude Desktop, then inspect FlashGate's available
tools in its connector controls.

## Try your first task

A successful connection reports `serverInfo.name=flashgate` and negotiated
revision `2025-11-25` in the initialize response. After the client sends
`notifications/initialized`, it can discover five tools in read-only mode:

1. `list_directory`
2. `read_file`
3. `get_path_info`
4. `list_roots`
5. `get_root_info`

A client may display a server prefix on tool names. If write tools appear,
check that the selected TOML uses the `read` profile and reload the client.

Ask your client:

> Use FlashGate to list the files in the configured `work` root and show
> information about one file. Do not modify anything.

For a harmless text file named `hello.txt` already inside the root, follow with:

> Read hello.txt through FlashGate, with a maximum of 4096 bytes.
> Do not modify anything.

The corresponding current tool calls are:

| Tool | Arguments | Check |
|---|---|---|
| `list_roots` | `{}` | `roots` contains the IDs this caller can use. |
| `list_directory` | `{"root_id":"work","path":"."}` | `entries` lists policy-visible names relative to the root. |
| `get_path_info` | `{"root_id":"work","path":"hello.txt"}` | `exists:true`, filename, type, and size match your file. |
| `read_file` | `{"root_id":"work","path":"hello.txt","maxBytes":4096}` | `content[0].text` matches the file and `structuredContent.size` reports bytes. |

Choose a file no larger than 4096 bytes. Use your configured root ID if it
differs from `work`. Each path is relative to the ID in that call. A missing
metadata path returns `exists:false`. See the [result envelope](docs/tools.md#successful-mcp-result-envelope).

Confirm the client actually used FlashGate and that the data directory is
unchanged. A direct CLI/version check alone is not an end-to-end client test.
For startup categories, missing tools, or path denials, use
[startup troubleshooting](docs/client-setup.md#startup-troubleshooting),
[acceptance checks](docs/client-setup.md#acceptance-checks), and
[rollback](docs/client-setup.md#rollback). Tool arguments and errors are detailed
in the [tool reference](docs/tools.md).

## Security by design

Report suspected vulnerabilities privately through the
[security policy](https://github.com/thomasweidner/flashgate-mcp/security/policy).

- **Explicit roots.** Each configured path must be an existing absolute
  directory that passes policy. Missing, relative, nonexistent, file, or denied roots fail
  before tool registration. Expected configuration failures exit with code 3,
  leave stdout empty, and report a safe category on stderr.
- **Server-side confinement:** relative tool paths pass lexical and effective
  containment checks. Traversal, absolute tool paths, and out-of-root resolution
  are rejected. Tools use the central filesystem abstraction and path guard.
- **Read access by default.** The `read` profile admits the three filesystem
  read tools and the two root discovery tools. Select
  `profiles.active = "write"` explicitly to enable the writable catalog, and
  grant [write access](docs/configuration.md#named-policies) on each intended root.
- **Restrictive path policy:** the examples deny hidden files, UNC paths,
  symlinks, junctions, and other reparse access. Listing filters denied entries.
  [Per-root symlink following](docs/configuration.md#symlinks-and-reparse-points)
  permits only supported relative in-root targets and supplies no access grant.
- **Bounded work and disclosure:** configurable limits cap JSON-RPC messages,
  arguments, reads/writes, listings, copies, recursive deletes, and responses.
  Errors are generic; optional diagnostics are redacted and use stderr.
  The default `logging.level = "off"` keeps initial operation quiet. Current diagnostics create no
  persistent logfiles.

FlashGate runs under the launching OS account. Root and operation checks are
application controls, not OS process isolation or protection from a compromised
client/account. Grant only the data access you intend. Read the
[security model](docs/security.md) for limits, policy details, residual races,
and current-versus-target controls.

Future handles, cursors and result delivery use a shared
[retained-state security contract](docs/security.md#operations-handles-resources-quotas-and-fairness).
The currently exposed filesystem tools complete inline.

## Current capabilities

FlashGate implements eight filesystem tools and two named-root discovery tools.
The default `read` profile admits five. The built-in `write` profile can admit
all ten. A mutation also requires the operation's grants and access on every
operand's configured root. See [profiles and root access](docs/configuration.md#profiles).

| Tool | Behavior | In read-only mode |
|---|---|---|
| `list_directory` | List one directory; no recursive search or pagination. | Yes |
| `read_file` | Read bounded text; no range-read interface. | Yes |
| `get_path_info` | Inspect existence, name, type, and size. | Yes |
| `write_file` | Write text; overwrite requires `overwrite:true`. | No |
| `create_directory` | Create a directory and missing parents. | No |
| `delete_path` | Delete a file/directory; nonempty directories require `recursive:true`. | No |
| `copy_path` | Copy a file; directory copy is unsupported. | No |
| `move_path` | Move/rename on the same volume; no cross-volume copy/delete fallback. | No |
| `list_roots` | Page through the caller's authorized named roots. | Yes |
| `get_root_info` | Show effective use and selected public policy fields for an authorized root. | Yes |

All tools remain subject to path policies and resource limits. See
[tools](docs/tools.md), the [machine-readable catalog](docs/mcp-tool-catalog.json),
and [tool conventions](docs/tool-conventions.md) for exact schemas and behavior.

The production policy enables and advertises only MCP `2025-11-25` over direct
STDIO. The compiled-in `2026-07-28` adapter is an internally validated candidate,
disabled and unadvertised. BL-204 and BL-212 established the conformance and
schema baselines. BL-219 owns the remaining activation checks. See
[the protocol reference](docs/protocol.md) and
[advertised revision matrix](docs/mcp-protocol-matrix.json).

Direct STDIO operations use bounded [structured audit](docs/audit-lifecycle.md)
by default. Each configured server shares one protected local store across its
running instances. Operators can require durable intent for selected
[declared operations](docs/configuration.md#audit).

**Planned, not currently available:** Version 1.0 extends that foundation with
bounded search, managed processes, typed allowlisted execution, system
information, Operations/Jobs, large-result resource handoff, and optional local
service/proxy/auto roles. Generic shell/terminal
execution, remote MCP, installers, and automatic updates are not provided.
Future modules/providers have separate acceptance criteria from MCP protocol
extensions. Planned runtime flags are not current CLI arguments.

## Documentation and roadmap

The [documentation index](docs/README.md) links to detailed guidance, including
[runtime configuration](docs/configuration.md) and [migration](docs/migration.md).

| Topic | Reference |
|---|---|
| Client acceptance, troubleshooting, rollback | [Client setup](docs/client-setup.md) |
| Tool input/output and errors | [Tools](docs/tools.md) and [catalog](docs/mcp-tool-catalog.json) |
| MCP and transport | [Protocol](docs/protocol.md) |
| Roots, policies, limits, threat models | [Security](docs/security.md) |
| Compatibility and early integrations | [Migration](docs/migration.md) |
| Architecture and rationale | [Architecture](docs/architecture.md) and [ADRs](docs/adr/README.md) |
| Product identifiers and vendor-neutral scope | [Project identity](docs/project-identity.md) |
| Release history | [Changelog](CHANGELOG.md) |
| Authoritative work status and sequence | [Backlog](BACKLOG.md) and [roadmap](docs/roadmap.md) |
| Release strategy and Version 1.0 scope | [Release scope](docs/planning/release-scope.md) |
| Payload/resource targets and measurement | [Efficiency plan](docs/planning/efficiency.md) |
| Future runtime and execution identity | [Runtime plan](docs/planning/runtime-modes.md) and [identity backends](docs/execution-identity-backends.md) |
| Consolidated target requirements | [Specification](docs/specification.md) |

The backlog records task status, sprint assignment and intended release scope.
Regular releases can ship before Version 1.0 under their applicable quality and
security gates. BL-263 owns the separate Version 1.0 milestone.

## Development, testing, and contributing

To build from source, use the Go version declared in [go.mod](go.mod)
(currently Go 1.27.4 or newer). Go is a developer requirement, not a requirement
for running verified binaries.

```bash
git clone https://github.com/thomasweidner/flashgate-mcp.git
cd flashgate-mcp
go build -o build/flashgate-mcp ./cmd/server
```

On Windows, use `go build -o build/flashgate-mcp.exe ./cmd/server`.
Direct and default script builds report `0.0.0-dev`. Verified candidates and
releases use root [VERSION](VERSION). See [build metadata](docs/build-metadata.md).
The repository is `thomasweidner/flashgate-mcp`, the Go module is
`github.com/thomasweidner/flashgate-mcp`, the executable is `flashgate-mcp`,
and MCP `serverInfo.name` is `flashgate`. The project maintains its own Go MCP
adapter without an external MCP framework.

The application entry point is `cmd/server`. Runtime packages separate
configuration (`internal/config`), redacted diagnostics (`internal/diagnostics`),
filesystem operations (`internal/fs`), path enforcement (`internal/security`),
MCP routing/tools/transport (`internal/mcp`), wire types (`internal/protocol`),
and build identity (`internal/version`). `docs/` contains the references above.

Start validation in the affected area. For documentation changes:

```bash
go test ./cmd/doccheck
go run ./cmd/doccheck
```

Then run `scripts/Test-DocumentationConsistency.ps1` with PowerShell 7.6.x.
The compatibility gate checks major 7/minor 6; record the actual patch and
maintain the latest serviced patch in that line. See
[documentation quality](docs/documentation-quality-gate.md) for automated and
editorial checks.

The normal code chain is `go fmt ./...`, `go vet ./...`, `go test ./...`,
`golangci-lint run`, and the platform build above. Follow
[Contributing](CONTRIBUTING.md) and [Testing](docs/testing.md) for applicable
Windows/Linux smoke, race, coverage, shell, and CI gates. Shell changes require
the documented deterministic shell-validation pair. Test scratch requires a
caller-bound `FLASHGATE_WORK_ROOT` outside the source tree.

The [native per-root regression matrix](docs/testing.md#bl-161-native-per-root-policy-matrix)
covers the shipped filesystem routes, including independent source and target
policy, native identity, resource bounds, and safe audit and result disclosure.

Further contributor references:

- [Coding style](docs/coding-style.md) and [tool conventions](docs/tool-conventions.md).
- [Product coverage](docs/development/code-coverage.md): separate Windows/Linux
  hard gates of at least 90.0%, with a 95.0% target.
- [Benchmarks](benchmarks/README.md): startup, CPU/RAM, latency, payload/catalog,
  and approximate-token methodology; diagnostic runs and authoritative baselines
  have different workspace/preflight requirements.
- [Artifact verification](docs/artifact-verification.md) and
  [manual metadata checks](docs/metadata-validation.md): deterministic archives,
  repeated builds, native metadata, hashes, and
  [portable Windows-to-WSL leak checks](docs/testing.md#windows-to-wsl-metadata-and-leak-validation).
- [Public release publication](docs/prerelease-publication.md): frozen version/source/
  artifact identity, five public assets, complete internal unsigned evidence,
  and separately authorized publication/recovery.

Release workflows and immutable candidates are contributor controls, not extra
end-user runtime prerequisites. No automatic update or installation is performed.

## License

FlashGate MCP is licensed under the GNU General Public License v3.0.
See [LICENSE](LICENSE) and [third-party notices](THIRD-PARTY-NOTICES.md).
