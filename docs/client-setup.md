# Client setup

Use this guide to start a local FlashGate server and read a file through your
MCP client. The setup uses the default `read` profile throughout.

Use this guide at the tag of the [selected release](../README.md#download-and-verify).
The verification steps read the package version from the downloaded archive
name. Check the tagged [protocol guide](protocol.md#current-implementation) for
the MCP revisions and transports that the selected release supports. For v0.4.0, use its
[quickstart](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/README.md)
and [versioned setup reference](https://github.com/thomasweidner/flashgate-mcp/blob/v0.4.0/docs/client-setup.md#stdio-launch-contract).
For development builds, see the [current source protocol matrix](protocol.md#current-implementation).

![Verify the selected release archive, configure a small read-only root, connect a local STDIO client, then list the root and read a file.](../assets/diagrams/first-session.svg)

## Prerequisites

Download the archive for your operating system and architecture and
`SHA256SUMS` from the [same release](../README.md#download-and-verify). The
blocks below use operating-system tools to verify, extract and check the
binary. Keep the executable and configuration outside the data root. Native
Linux roots require `openat2` and a filesystem that supports the
[native confinement checks](security.md#symlinks). Developers building from
source use the separate [build procedure](build-metadata.md).

Choose a small, existing, absolute directory that the FlashGate process can
access. Do not begin with an entire drive, home directory, build directory, or
synchronized storage tree. Cloud-backed paths must be locally available and
satisfy the current hidden, UNC, symlink, junction, and reparse policy. Cloud
placeholder support is separate planned work, not implied by client setup.

Back up the client's existing configuration without exposing credentials in
reports. Record the intended change and rollback, leave unrelated MCP entries
unchanged, and apply the configuration only with the operator's authorization.

## Optional FlashGate agent skill

The [portable FlashGate skill](../internal/agentskill/flashgate/SKILL.md) helps an
agent choose and use operations from its effective FlashGate catalog. The
binary embeds the skill for offline installation. It grants no permissions and
the normal MCP startup path performs no skill management.

Check `flashgate-mcp --version` and `flashgate-mcp skill --help` on the installed
binary. If that release provides skill management, select one client and an
existing project directory explicitly.

```text
flashgate-mcp skill status --client codex --project <absolute-project-directory>
flashgate-mcp skill install --client codex --project <absolute-project-directory>
flashgate-mcp skill update --client codex --project <absolute-project-directory>
flashgate-mcp skill uninstall --client codex --project <absolute-project-directory>
```

Omit `--project` to select the executing account's user scope. The skill is
placed in a directory named `flashgate` below the selected client's skills
directory. A client may require a new session or user approval to load it.
Clients sharing a skills directory see the same installation.

| Client selector | Skills directory relative to the selected scope |
|---|---|
| `codex`, `vscode`, `cline` | `.agents/skills` |
| `claude-code` | `.claude/skills` |
| `cursor` | `.cursor/skills` |

Use `flashgate-mcp skill export` to write a ZIP to standard output for a client
that imports skill archives, such as Claude's chat interface. Redirect the
bytes using a binary-safe shell or process API. An export includes the skill
directory and references. There is no separate release download for the skill.

`skill --help` describes the offline commands and their supported options.
Management commands write a JSON result on success. A successful `status`
can report an absent installation. Exit 2 rejects invalid arguments, 4
identifies an ownership or permission denial, 5 identifies a missing
installation required for update, 193 reports a verified conflict, 195
reports incomplete or unconfirmed effects, and 196 reports temporary
unavailability before admission. Inspect the selected scope and its
receipts before deciding how to proceed. See the [process exit contract](adr/runtime-modes.md#process-exit-contract).

Status distinguishes an absent, current and older managed installation.
Install leaves matching managed files untouched. The installer records a local
receipt beside the `skills` directory. Keep that receipt with the existing
installation. A manual copy, an import, or a relocated installation requires
manual management. A matching manifest alone cannot establish its origin.

Update and uninstall verify the receipt, the installed directory's native
identity and every declared file. They remove the old tree from client
discovery by moving it into a recovery directory beside `skills`. The JSON
result includes `recovery_path`. Previous bytes and their receipt are retained
for recovery. Close editors and stop concurrent changes before managing a
skill. If a command reports an unresolved transition, inspect the selected
installation and retained operation directory before taking another action.

## Verify and extract

Open your shell in the download directory containing the archive and
`SHA256SUMS`. Edit `archive` to use the exact downloaded filename if it differs
from the x64 example. Set `destination` to an absent absolute directory under
an existing directory you control. Keep the downloads and destination stable
while the block runs. SHA-256 checks byte agreement with the release's
checksum file. Trust in the publisher comes from the source of the checksum
file or independently authenticated evidence.

If you opened this guide through an extracted package's versioned README
link, use that package's release on the [Releases page](https://github.com/thomasweidner/flashgate-mcp/releases).
Use the archive and checksum file from that exact release. The inner directory
name follows the archive filename with `.zip` or `.tar.gz` removed. The
`--version` output should match the version in the selected archive name.

### Windows verification and extraction

Use **Windows PowerShell 5.1**, available as `powershell.exe`. Paste and run
the entire block together. The destination can contain spaces.

```powershell
& {
    $ErrorActionPreference = 'Stop'
    $archive = Read-Host 'Exact downloaded Windows archive filename'
    $destination = Read-Host 'New extraction directory'
    try {
        Import-Module Microsoft.PowerShell.Utility, Microsoft.PowerShell.Archive
        if ($archive -cnotmatch '^flashgate-mcp_([0-9A-Za-z.+-]+)_windows_(x64|arm64)\.zip$') {
            throw 'Use the exact downloaded Windows ZIP filename.'
        }
        $version = $Matches[1]
        if (-not (Test-Path -LiteralPath $archive -PathType Leaf)) { throw "Archive missing: $archive" }
        if (-not (Test-Path -LiteralPath 'SHA256SUMS' -PathType Leaf)) { throw 'SHA256SUMS is missing.' }
        $pattern = '^([0-9a-f]{64})  (flashgate-mcp_[0-9A-Za-z.+-]+_(?:windows_(?:x64|arm64)\.zip|linux_(?:x64|arm64)\.tar\.gz))$'
        $records = @(foreach ($line in (Get-Content -LiteralPath 'SHA256SUMS')) {
            if ($line -cnotmatch $pattern) { throw 'Malformed SHA256SUMS record.' }
            if ($Matches[2] -ceq $archive) { $Matches[1] }
        })
        if ($records.Count -ne 1) { throw 'Expected exactly one checksum for the selected archive.' }

        $zip = (Get-Item -LiteralPath $archive).FullName
        $actual = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -cne $records[0]) { throw 'SHA-256 mismatch. Download a fresh copy from the release.' }
        Write-Output "SHA-256 OK: $archive"

        if (Test-Path -LiteralPath $destination) { throw 'Destination already exists. Choose a new directory.' }
        New-Item -ItemType Directory -Path $destination | Out-Null
        Expand-Archive -LiteralPath $zip -DestinationPath $destination
        $folder = [IO.Path]::GetFileNameWithoutExtension($archive)
        $binary = (Get-Item -LiteralPath (Join-Path (Join-Path $destination $folder) 'flashgate-mcp.exe')).FullName
        $reported = & $binary --version
        if (-not $? -or $global:LASTEXITCODE -ne 0 -or $reported -cne "flashgate-mcp $version") {
            throw 'The executable version differs from the verified archive.'
        }
        & $binary --help
        if (-not $? -or $global:LASTEXITCODE -ne 0) { throw 'FlashGate --help failed.' }
        Write-Output "Executable: $binary"
        Write-Output 'Quickstart checks passed.'
    }
    catch {
        throw
    }
}
```

### Linux verification and extraction

Use a standard shell with `awk`, `grep`, GNU `sha256sum` and `tar`. Paste and run the
entire block together. The destination can contain spaces.

```sh
(
    set -eu
    export LC_ALL=C
    fail() { printf '%s\n' "$1" >&2; exit 1; }
    printf 'Exact downloaded Linux archive filename: '
    IFS= read -r archive || fail 'Archive filename required.'
    printf 'New extraction directory: '
    IFS= read -r destination || fail 'Extraction directory required.'
    printf '%s\n' "$archive" | grep -Eq '^flashgate-mcp_[0-9A-Za-z.+-]+_linux_(x64|arm64)\.tar\.gz$' ||
        fail 'Use the exact downloaded Linux archive filename.'
    version=${archive#flashgate-mcp_}
    version=${version%_linux_*}

    [ -f "$archive" ] || fail "Archive missing: $archive"
    [ -f SHA256SUMS ] || fail 'SHA256SUMS is missing.'
    expected=$(awk -v archive="$archive" '
        {
            hash = substr($0, 1, 64)
            name = substr($0, 67)
            if (length(hash) != 64 || hash !~ /^[0-9a-f]+$/ || substr($0, 65, 2) != "  " ||
                name !~ /^flashgate-mcp_[0-9A-Za-z.+-]+_(windows_(x64|arm64)\.zip|linux_(x64|arm64)\.tar\.gz)$/) {
                malformed = 1
            }
            if (name == archive) { count++; selected = hash }
        }
        END {
            if (malformed || count != 1 || archive !~ /_linux_(x64|arm64)\.tar\.gz$/) exit 1
            print selected
        }
    ' SHA256SUMS) || fail 'Expected one checksum for the selected archive and valid SHA256SUMS records.'
    printf '%s  %s\n' "$expected" "$archive" | sha256sum --check --strict --status ||
        fail 'SHA-256 verification failed. Check the download and its release.'
    printf 'SHA-256 OK: %s\n' "$archive"

    mkdir -- "$destination" || fail 'Could not create a new destination. Check that the parent exists and the destination is absent.'
    tar -xzf "$archive" -C "$destination"
    binary="$destination/${archive%.tar.gz}/flashgate-mcp"
    reported=$("$binary" --version) || fail 'FlashGate --version failed.'
    [ "$reported" = "flashgate-mcp $version" ] ||
        fail 'The executable version differs from the verified archive.'
    "$binary" --help
    printf 'Executable: %s\n' "$binary"
    printf '%s\n' 'Quickstart checks passed.'
)
```

Continue after `Quickstart checks passed.` and keep the printed executable
path. The checks require the version embedded in the exact downloaded archive
name and verify that CLI help runs. Any failure ends the block. Inspect partial extraction output and
choose a new destination before retrying. Linux also requires execute
permission on a filesystem that permits execution. `--version --verbose`
shows build identity without starting an MCP session.

## Configure a read-only root

Create the TOML file with a text editor. Use the [trusted user-default
location](configuration.md#source-and-trust) or keep a separate file and pass
its absolute path with `--config`. Use the following minimal configuration and
set the path to your existing test directory. Keep the default `read` profile.

```toml
[files]
default_root_id = "work"

[files.work]
path = 'C:\FlashGateData\ReadOnlyRoot'
```

On Linux, use a native path such as `/home/example/FlashGate Data`. The
[complete template](flashgate-config.toml) documents optional settings and
the [migration guide](migration.md#configuration-protection-rollout) covers
selection and protection when upgrading an existing deployment.

## STDIO launch contract

| Setting | Windows example | Linux example |
|---|---|---|
| Executable | `C:\Program Files\FlashGate\flashgate-mcp.exe` | `/opt/flashgate/current/flashgate-mcp` |
| Arguments | Empty argument array | Empty argument array |
| Root | `C:\FlashGateData\ReadOnlyRoot` | `/home/example/flashgate-readonly-root` |
| Transport | STDIO | STDIO |

The paths are examples, not required installation locations. The Linux binary
needs execute permission. Pass paths with spaces as single configuration
values. Do not mix Windows paths with native Linux or WSL paths. WSL is not a
FlashGate prerequisite.

To select an alternate configuration file, set the argument array to
`["--config", "<absolute-path>"]`. An empty argument array and
`["--mode", "stdio"]` both select direct STDIO. Combine `--mode stdio` with
`--config` to select an alternate trusted file. A normal launch waits for newline-delimited
JSON-RPC on stdin. Stdout carries protocol messages and stderr carries
diagnostics. See [runtime configuration](configuration.md) for supported settings.

## Connect your MCP client

These examples follow the linked client documentation for local STDIO. Use
an installed local client on the same host as the binary and the configured
root. The examples describe supported launch formats. Verify the connection
and first read in your own client using the [acceptance checks](#acceptance-checks).

For all examples, substitute the printed executable path. In JSON, double
each Windows backslash, as in `C:\\Tools\\FlashGate\\flashgate-mcp.exe`.
A Linux JSON path can be `/home/example/FlashGate Tools/flashgate-mcp`.
Use the plain path as one string even if it contains spaces. Merge the single
`flashgate` entry into your existing settings and retain unrelated servers.

### OpenAI Codex

In the local Codex CLI on Windows or Linux, add this table to
`~/.codex/config.toml` (Windows `%USERPROFILE%\.codex\config.toml` with the
default Codex home). A TOML single-quoted string preserves backslashes.

```toml
[mcp_servers.flashgate]
command = 'C:\Tools\FlashGate\flashgate-mcp.exe'
args = []
```

On Linux, use `command = '/home/example/FlashGate Tools/flashgate-mcp'`.
Start a new local Codex session, check `/mcp`, then run the first read.
See the [Codex MCP configuration](https://learn.chatgpt.com/docs/extend/mcp?surface=cli).

### Claude Desktop

On Windows, open **Settings → Developer → Edit Config** to locate
`claude_desktop_config.json` (`%APPDATA%\Claude\claude_desktop_config.json`
for the standard Windows profile). On supported Ubuntu and Debian hosts,
Anthropic documents a Linux beta. Its documented default is
`~/.config/Claude/claude_desktop_config.json`. Use **Edit Config** to locate
the active JSON file and substitute the Linux executable path.

```json
{
  "mcpServers": {
    "flashgate": {
      "command": "C:\\Tools\\FlashGate\\flashgate-mcp.exe",
      "args": []
    }
  }
}
```

Quit and reopen the desktop app. Check the developer or connector controls
for the local server and confirm tool discovery before the first read. See
the [local MCP configuration guide](https://modelcontextprotocol.io/docs/2026-07-28/develop/connect-local-servers),
Anthropic's [local connector guidance](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)
and [desktop platform support](https://support.claude.com/en/articles/10065433-install-claude-desktop).

### Claude Code

From the project directory, register FlashGate for your user in that project.
Use the first command in Windows PowerShell or the second in a Linux shell.
The `--` separates Claude Code options from the executable and its arguments.

```powershell
claude mcp add --transport stdio --scope local flashgate -- 'C:\Tools\FlashGate\flashgate-mcp.exe'
```

```sh
claude mcp add --transport stdio --scope local flashgate -- '/home/example/FlashGate Tools/flashgate-mcp'
```

To use `--config`, append it and the quoted absolute TOML path after the
executable. Start a new Claude Code session and check `/mcp` before the first
read. See the [Claude Code MCP guide](https://code.claude.com/docs/en/mcp).

### Visual Studio Code / GitHub Copilot

In a local VS Code window on Windows or Linux, select **Copilot** as the
session target. Open **Chat: Open Customizations**, select **MCP Servers**
and choose **Add Server** for a local STDIO server. For personal setup,
choose **Global → Copilot Global**.

For a manual setup, merge the `flashgate` entry into `mcpServers` in
`$COPILOT_HOME/mcp-config.json`. When `COPILOT_HOME` is unset, use
`~/.copilot/mcp-config.json` on Linux or
`%USERPROFILE%\.copilot\mcp-config.json` on Windows. The native workspace
alternative is `.mcp.json` at the workspace root. Choose the personal file
for paths specific to your machine.

```json
{
  "mcpServers": {
    "flashgate": {
      "type": "stdio",
      "command": "/home/example/FlashGate Tools/flashgate-mcp",
      "args": [],
      "tools": ["*"]
    }
  }
}
```

Use the escaped Windows executable path on Windows. Keep `args` empty for the
trusted default or supply `--config` and the absolute TOML path as separate
array entries. `tools: ["*"]` makes the server's advertised tools available to
Copilot. FlashGate's profile and root authorization still apply.

Open the **MCP Servers** view in **Chat: Open Customizations** to confirm the
entry is enabled. Reconnect or start a fresh Copilot session if needed, review
any approval prompt, and confirm the first read uses a FlashGate tool call.
See the [VS Code MCP configuration reference](https://code.visualstudio.com/docs/agents/reference/mcp-configuration).

The editor-managed `servers` format in `.vscode/mcp.json` and the VS Code
profile's `mcp.json` is a compatibility route for existing deprecated Local
harness setups. See the reference above for forwarding or migration.

### Cursor

In a local Cursor window on Windows or Linux, add the same `mcpServers`
entry shown for [Claude Desktop](#claude-desktop) to `~/.cursor/mcp.json`
(Windows `%USERPROFILE%\.cursor\mcp.json`) or the project's `.cursor/mcp.json`.
Use the executable for that host. Reload Cursor if needed, confirm FlashGate
and its tools appear in MCP settings, then run the first read. See
[Cursor MCP setup](https://cursor.com/guides/coding-agent-mcp).

### Cline

In the local Cline VS Code extension on Windows or Linux, open **MCP Servers**,
select **Configure**, then use **Configure MCP Servers** to open its MCP settings JSON. Merge the
same `mcpServers` entry shown for [Claude Desktop](#claude-desktop) and use the
path for the current host. Keep tool approval enabled. Save, check the server
and tools in the MCP panel and reload the editor if needed before the first
read. See the [Cline MCP configuration source](https://github.com/cline/cline/blob/main/docs/mcp/mcp-overview.mdx).

### Other MCP clients

Check that the client can start a local executable over STDIO and negotiate
a revision supported by the selected release. Use the [launch contract](#stdio-launch-contract),
reload the connection using the client's documented controls and run the same
read-only acceptance checks.

## Current read-only behavior

The current tools require a configured root ID and relative path for every operand.
Omit `profiles.base_profile_id` to use `read`. Mutations require a writable
[profile](configuration.md#profiles) and explicit
[write access](configuration.md#named-policies) on the selected root.

Read-only discovery returns these tools in order:

1. `list_directory`
2. `read_file`
3. `get_path_info`
4. `list_roots`
5. `get_root_info`

The current mutation names are `write_file`, `create_directory`, `delete_path`,
`copy_path`, and `move_path`. In read-only mode they are unavailable. Removed
names `list_files`, `stat_path`, `exists_path`, `mkdir`, and `rename_path` have
no aliases. The current error contract for calls to any of these unavailable
names is the same generic Invalid params result. Do not infer authorization
from tool annotations alone.

## Acceptance checks

![Acceptance checks the actual client session, the read-only catalog, bounded list and read results, denied requests and protocol output separation.](../assets/diagrams/client-acceptance.svg)

Ask the client to list the `work` root without modifying anything. Confirm
it called FlashGate's `list_directory` with `{"root_id":"work","path":"."}`.
Then ask it to read a harmless `hello.txt` using `read_file` with
`{"root_id":"work","path":"hello.txt","max_bytes":4096}`. Choose a file no
larger than 4096 bytes and check that the data directory is unchanged.

For developer or operator acceptance beyond the first task, use the
applicable [smoke tests](testing.md) and a strict MCP result decoder.

After activation, verify initialization, `serverInfo.name=flashgate`, the
five-tool discovery list, a directory listing, ordinary file reads, names with
spaces or Unicode characters, and existing and missing path metadata. Verify
that out-of-root traversal is denied, and use the provided negative tests to
check every unavailable mutation and removed tool name. Compare root contents
before and after testing.

Pass the configured root ID in every filesystem call. For the template's
`work` root, use `{"root_id":"work","path":"."}` to list its directory.

Read UTF-8 file text from MCP `content[0].text` and its byte size from
`structuredContent.size`. Invalid UTF-8 returns a tool error. Read directory entries from
`structuredContent.entries`. A missing `get_path_info` path returns a
successful `exists:false` metadata result. See the
[protocol reference](protocol.md) and [migration guide](migration.md).

Stdout must contain only JSON-RPC. Stderr must use safe categories without raw
OS errors, secrets, or absolute root paths. Confirm the client handles the
actual server results rather than relying only on a direct command-line test.

## Startup troubleshooting

| Category | Meaning | Action |
|---|---|---|
| `missing_config` | Selected file is absent | Create the file at the selected trusted path. |
| `untrusted_config` | Path, access, file type, or consistency fails source checks | Use a stable absolute path to an OS-readable regular file. |
| `invalid_config` | Syntax, fields, types, or limits fail validation | Compare the file against the template and supported settings. |
| `unsupported_runtime` | The configured mode cannot run under this host | Use `runtime.mode = "stdio"` for this client. |
| `missing_root` | No root definitions or no nonempty default ID | Define a named root and set `files.default_root_id`. |
| `invalid_root` | Invalid ID, unresolved default ID, or missing or non-absolute path | Check the ID and absolute path of every configured root. |
| `root_not_found` | Root does not exist | Check the path and local availability. |
| `root_not_directory` | Root is a file | Select an existing directory. |
| `root_not_allowed` | Root policy denies access or bootstrap cannot bind configuration protection | Check the root policy, then use a local root and a stable configuration source the server can verify. |
| `startup_failed` | Unexpected bootstrap failure | Inspect safe diagnostics and roll back the configuration. |

Expected root, configuration and effective-profile failures return exit 6.
Invalid arguments return 2. Recognized inactive modes and service-management
routes return 3 before native effects. Unexpected startup failures return 1.
Failed startup leaves stdout empty.

Use the [configuration protection rules](configuration.md#configuration-protection)
when the effective root overlaps the selected source.

## Rollback

Disable the affected FlashGate entry using the client's supported method, or
restore its verified configuration backup. Leave other MCP entries unchanged.
Restart the client as required and confirm that it no longer exposes the
removed entry. Confirm that the transport session launched by that entry has
ended; do not terminate unrelated FlashGate sessions by executable name.
Inspect the data root for unexpected changes. Removing an installed binary or
changing its permissions is a separate operator action, not an automatic
side effect of configuration rollback.

For a rollback to an environment-based binary, restore its paired client entry
as described in [migration](migration.md#root-configuration). A replacement
binary requires a fresh identity and acceptance check. Setup examples do not attest that any particular user's client has
been configured or validated.
