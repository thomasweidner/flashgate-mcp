# Manual metadata validation

## Scope

Use these operator checks alongside the
[automated evidence contract](artifact-verification.md#validation-and-evidence).
Record visual inspection, static metadata inspection and native CLI results
as separate checks.

The [hosted metadata check](build-metadata.md#continuous-validation) runs
the application metadata and CLI verification on each matching architecture.
The [archive checks](artifact-verification.md#verification-layers) use the
same checks on the packaged executable and bind results to its original
archive. Record visual Explorer inspection separately when required.

The automated standalone binary leak result uses the v1 report contract.
For archive and checksum verification, use the v2 archive evidence and retain
the native handoff identities from `native-summary.env`. The
[Windows-to-WSL validation procedure](testing.md#windows-to-wsl-metadata-and-leak-validation)
defines those outputs.

## Windows Explorer property sheet

Use an x64 validation or release binary produced by the controlled build path.
For a release, compare its version with root `VERSION` and the exact
`v<VERSION>` tag; an explicit fixture version is only for metadata validation.

1. Open the directory containing `flashgate-mcp.exe`.
2. Open **Properties**.
3. Select **Details**.
4. Confirm these values:

| Explorer field | Expected value |
|---|---|
| File description | `FlashGate MCP Server` |
| Type | Application |
| File version | numeric `MAJOR.MINOR.PATCH.0` |
| Product name | `FlashGate MCP` |
| Product version | complete SemVer, including prerelease suffix |
| Copyright | `Copyright © <source-year> Thomas Weidner` |
| Company | `Thomas Weidner` |
| Original filename | `flashgate-mcp.exe` |
| Internal name | `flashgate-mcp` |
| Comments | `Native Model Context Protocol server for controlled local system access.` |

Also confirm that Explorer displays the FlashGate lightning icon for the executable.

The automated companion check is:

```powershell
& {
    & ./scripts/Test-WindowsMetadata.ps1 `
        -BinaryPath <path-to-flashgate-mcp.exe> `
        -ExpectedProductVersion <version> `
        -ExpectedFileVersion <major.minor.patch.0> `
        -ExpectedPublicArch x64 `
        -ExpectedGOARCH amd64 `
        -ExpectedCommit <full-40-character-sha> `
        -ExpectedSourceTime <yyyy-MM-ddTHH:mm:ssZ> `
        -ExpectedModified false `
        -ExpectedCopyrightYear <year>
}
```

The automated test also validates the embedded build manifest and the
normalized identity of every icon frame against the committed ICO. Explorer
properties and icon appearance are visual evidence. Record the exact binary and
operator confirmation separately from the automated test and any CLI result.

## Linux presentation

Linux desktop file managers do not expose a standard, portable product-version property sheet comparable to Windows Explorer. No visual desktop-file-manager field is therefore a release requirement.

### Static Linux inspection

These commands inspect the file without launching it. Use them for matching
or cross-built Linux binaries on a host with suitable tooling:

```bash
go version -m ./flashgate-mcp
go tool buildid ./flashgate-mcp
file ./flashgate-mcp
readelf -h ./flashgate-mcp
readelf -n ./flashgate-mcp
```

Record the Go module and VCS settings, Go build ID, `.note.go.buildid` and
the ELF machine architecture. The platform verifier checks canonical metadata,
including Git revision and source time, against the expected build identity.

Extended attributes are intentionally not used because they are not portable and are frequently lost during copying or archive extraction.

Package-manager and systemd presentation checks are not applicable while `.deb`, `.rpm`, and systemd integration remain deferred.

## Native CLI validation

Verify the identified binary statically first. Run the existing platform
metadata verifier or its compact-version, verbose-version and help checks
only when the host operating system and actual architecture match the
target and execution is enabled. On Windows this means running the verified
`flashgate-mcp.exe` on a matching Windows host. For a matching Linux host:

```bash
./flashgate-mcp --version
./flashgate-mcp --version --verbose
./flashgate-mcp --help
```

Check the product name, complete SemVer, numeric file-version mapping, public
platform name, Go target, full Git revision, source time and documented help.
For a mismatched host record a skipped CLI check. The current Linux archive
validator explicitly skips ARM64 CLI execution. See
[verification layers](artifact-verification.md#verification-layers).

## Recording the result

The manual validation record must include:

- binary path and SHA-256, product version and full source commit
- observed host OS and architecture and the artifact's target OS and architecture
- static and automated metadata results and any native CLI result
- operator confirmation and date for any Explorer observation
- skipped checks, reasons and remaining limitations

Repeat the visual check against the final x64 integration artifact after all automated validation gates pass.
