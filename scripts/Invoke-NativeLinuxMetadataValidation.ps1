#requires -Version 7.6

[CmdletBinding()]
param(
    [string] $RootPath = (Split-Path -Parent $PSScriptRoot),

    [string] $DistroName = 'Ubuntu-24.04',

    [Parameter(Mandatory)]
    [string] $OutputRoot,

    [string] $Version = '1.2.3-rc.1',

    [string] $WorkingPath,

    [Parameter(Mandatory)]
    [ValidatePattern('^/home/[^/\r\n]+/.+')]
    [string] $NativeTaskRoot,

    [string] $NativeUser,

    [string] $AdditionalPathFile,

    [switch] $LeakValidationOnly
)

$ErrorActionPreference = 'Stop'
Import-Module (Join-Path $PSScriptRoot 'TaskBoundWorkRoot.psm1') -Force
$WorkRoot = Resolve-FlashGateWorkRoot -WorkingPath $WorkingPath
$RootPath = [IO.Path]::GetFullPath($RootPath)
if (Test-FlashGatePathWithinRoot -Path $WorkRoot -Root $RootPath -AllowRoot) {
    throw 'Native validation work must be outside the source checkout.'
}

$Timestamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$WorkingDirectory = New-FlashGateScratchDirectory -WorkingPath $WorkRoot -Prefix 'native-linux'
$SnapshotPath = Join-Path $WorkingDirectory 'working-tree.tar'
$SnapshotManifestPath = Join-Path $WorkingDirectory 'working-tree.manifest.json'
$DriverPath = Join-Path $WorkingDirectory 'native-driver.sh'
$DriverTemplatePath = Join-Path $PSScriptRoot 'linux-native-driver.sh'
$SnapshotScriptPath = Join-Path $PSScriptRoot 'New-GitSnapshot.ps1'
$SnapshotValidatorTemplatePath = Join-Path $PSScriptRoot 'validate-snapshot.py'
$SnapshotValidatorPath = Join-Path $WorkingDirectory 'validate-snapshot.py'
$SafetyLibraryTemplatePath = Join-Path $PSScriptRoot 'native-validation-safety.sh'
$SafetyLibraryPath = Join-Path $WorkingDirectory 'native-validation-safety.sh'
$SafetyHelperTemplatePath = Join-Path $PSScriptRoot 'safe-work-root.py'
$SafetyHelperPath = Join-Path $WorkingDirectory 'safe-work-root.py'
$WindowsContextPath = Join-Path $WorkingDirectory 'windows-leak-context.json'
$ReleaseAuditPath = Join-Path $WorkingDirectory 'releaseaudit.exe'
$SummaryPath = Join-Path $OutputRoot 'native-summary.env'

$Warnings = [System.Collections.Generic.List[string]]::new()
$Errors = [System.Collections.Generic.List[string]]::new()

$Result = [ordered]@{
    Status            = 'FAIL'
    RootPath          = $RootPath
    DistroName        = $DistroName
    OutputRoot        = $OutputRoot
    SummaryPath       = $SummaryPath
    LinuxX64Binary    = $null
    LinuxARM64Binary  = $null
    NativeRoot        = $null
    GoVersion         = $null
    LinuxX64Sha256    = $null
    LinuxARM64Sha256  = $null
    LinuxCoverage     = $null
    LinuxX64Archive   = $null
    LinuxARM64Archive = $null
    LinuxX64ArchiveSha256 = $null
    LinuxARM64ArchiveSha256 = $null
    WarningCount      = 0
    ErrorCount        = 0
    Warnings          = $null
    Errors            = $null
}

function Invoke-ExternalRequired {
    param(
        [Parameter(Mandatory)]
        [string] $FilePath,

        [Parameter(Mandatory)]
        [string[]] $Arguments,

        [string] $WorkingDirectory = $RootPath,

        [string] $GoWorkRoot
    )

    $Start = [System.Diagnostics.ProcessStartInfo]::new()
    $Start.FileName = (Get-Command $FilePath -CommandType Application -TotalCount 1 -ErrorAction Stop).Source
    $Program = [IO.Path]::GetFileName($Start.FileName)
    $Start.UseShellExecute = $false
    $Start.WorkingDirectory = [IO.Path]::GetFullPath($WorkingDirectory)
    $Start.RedirectStandardOutput = $true
    $Start.RedirectStandardError = $true
    $Start.StandardOutputEncoding = [Text.Encoding]::UTF8
    foreach ($Argument in $Arguments) {
        $Start.ArgumentList.Add($Argument)
    }
    if ($GoWorkRoot) {
        $Cache = [IO.Directory]::CreateDirectory((Join-Path $GoWorkRoot 'go-cache'))
        $Start.Environment['GOCACHE'] = $Cache.FullName
        $Start.Environment['GOTMPDIR'] = $GoWorkRoot
        $Start.Environment['CGO_ENABLED'] = '0'
        $Start.Environment['GOFLAGS'] = ''
        $Start.Environment['GOENV'] = 'off'
        $Start.Environment['GOTOOLCHAIN'] = 'local'
        $Start.Environment['GOWORK'] = 'off'
        $Start.Environment['GOPROXY'] = 'off'
        $Start.Environment['GOTELEMETRY'] = 'off'
        $null = $Start.Environment.Remove('GOOS')
        $null = $Start.Environment.Remove('GOARCH')
    }
    $Process = $null
    try {
        try {
            $Process = [System.Diagnostics.Process]::Start($Start)
        }
        catch {
            throw "Could not start $Program."
        }
        $OutputTask = $Process.StandardOutput.ReadToEndAsync()
        $ErrorTask = $Process.StandardError.ReadToEndAsync()
        if (-not $Process.WaitForExit(3600000)) {
            $Process.Kill($true)
            throw "$Program exceeded the native validation timeout."
        }
        $Output = $OutputTask.GetAwaiter().GetResult()
        $null = $ErrorTask.GetAwaiter().GetResult()
        if ($Process.ExitCode -ne 0) {
            throw "$Program failed with exit code $($Process.ExitCode)."
        }
        return $Output
    }
    finally {
        if ($null -ne $Process) {
            $Process.Dispose()
        }
    }
}

function ConvertTo-WslPath {
    param(
        [Parameter(Mandatory)]
        [string] $WindowsPath
    )

    $FullWindowsPath = [IO.Path]::GetFullPath($WindowsPath)
    if ($FullWindowsPath -notmatch '^[A-Za-z]:\\') {
        throw 'Only local drive-letter paths can be mapped to WSL.'
    }
    $Mapped = (Invoke-ExternalRequired -FilePath 'wsl.exe' -Arguments (
        $WslPrefix + @('--cd', '/', '--exec', 'wslpath', '-u', $FullWindowsPath)
    )).TrimEnd([char]10, [char]13)
    if ($Mapped -notmatch '^/[^/\r\n][^\r\n]*$') {
        throw 'WSL returned an invalid path mapping.'
    }
    return $Mapped
}

try {
    $WslPrefix = @('-d', $DistroName)
    if ($NativeUser) {
        $WslPrefix += @('-u', $NativeUser)
    }
    $OutputRoot = [IO.Path]::GetFullPath($OutputRoot)
    $TaskRoot = [Environment]::GetEnvironmentVariable('FLASHGATE_TASK_ROOT', 'Process')
    if (-not $TaskRoot) {
        $TaskRoot = $WorkRoot
    }
    if (-not (Test-FlashGatePathWithinRoot -Path $OutputRoot -Root $TaskRoot) -or
        (Test-FlashGatePathWithinRoot -Path $OutputRoot -Root $WorkingDirectory -AllowRoot) -or
        (Test-FlashGatePathWithinRoot -Path $OutputRoot -Root $RootPath -AllowRoot)) {
        throw 'Native validation output must be within external task scratch.'
    }
    Assert-FlashGatePathChainSafe -Path ([IO.Path]::GetDirectoryName($OutputRoot))
    if (Test-Path -LiteralPath $OutputRoot) {
        throw 'Use a fresh native validation output directory.'
    }
    $null = [IO.Directory]::CreateDirectory($OutputRoot)
    Assert-FlashGatePathChainSafe -Path $OutputRoot

    foreach ($RequiredPath in @(
        $RootPath
        (Join-Path $RootPath '.git')
        $DriverTemplatePath
        $SnapshotScriptPath
        $SnapshotValidatorTemplatePath
        $SafetyLibraryTemplatePath
        $SafetyHelperTemplatePath
    )) {
        if (-not (Test-Path -LiteralPath $RequiredPath)) {
            throw "Required path not found: $RequiredPath"
        }
    }

    foreach ($Command in @('wsl.exe', 'git.exe', 'go.exe')) {
        if (-not (Get-Command $Command -ErrorAction SilentlyContinue)) {
            throw "Required command not found: $Command"
        }
    }

    $GitCommonDirectory = (
        Invoke-ExternalRequired `
            -FilePath 'git.exe' `
            -Arguments @(
                '-C'
                $RootPath
                'rev-parse'
                '--path-format=absolute'
                '--git-common-dir'
            ) `
            -WorkingDirectory $RootPath |
            Out-String
    ).Trim()
    $HeadCommit = (
        Invoke-ExternalRequired `
            -FilePath 'git.exe' `
            -Arguments @('-C', $RootPath, 'rev-parse', 'HEAD') `
            -WorkingDirectory $RootPath |
            Out-String
    ).Trim()
    if (-not (Test-Path -LiteralPath $GitCommonDirectory -PathType Container)) {
        throw ('Git common directory not found: {0}' -f $GitCommonDirectory)
    }
    if ($HeadCommit -notmatch '^[0-9a-f]{40}$') {
        throw ('Unexpected Git HEAD format: {0}' -f $HeadCommit)
    }

    Copy-Item -LiteralPath $DriverTemplatePath -Destination $DriverPath -Force
    Copy-Item `
        -LiteralPath $SnapshotValidatorTemplatePath `
        -Destination $SnapshotValidatorPath `
        -Force
    Copy-Item `
        -LiteralPath $SafetyLibraryTemplatePath `
        -Destination $SafetyLibraryPath `
        -Force
    Copy-Item `
        -LiteralPath $SafetyHelperTemplatePath `
        -Destination $SafetyHelperPath `
        -Force

    $null = Invoke-ExternalRequired -FilePath 'go.exe' -GoWorkRoot $WorkingDirectory -Arguments @(
        'build', '-mod=vendor', '-trimpath', '-o', $ReleaseAuditPath, './cmd/releaseaudit'
    )
    $ContextArguments = @(
        'leak-context', '--report', $WindowsContextPath, '--repo', $RootPath,
        '--git-dir', $GitCommonDirectory, '--task-root', $TaskRoot,
        '--work-root', $WorkingDirectory, '--output-root', $OutputRoot
    )
    if ($AdditionalPathFile) {
        $ContextArguments += @('--additional-paths', $AdditionalPathFile)
    }
    $null = Invoke-ExternalRequired -FilePath $ReleaseAuditPath -Arguments $ContextArguments

    . $SnapshotScriptPath
    $null = New-FlashGateGitSnapshot `
        -RootPath $RootPath `
        -SnapshotPath $SnapshotPath `
        -ManifestPath $SnapshotManifestPath

    foreach ($SnapshotOutput in @($SnapshotPath, $SnapshotManifestPath)) {
        if (-not (Test-Path -LiteralPath $SnapshotOutput -PathType Leaf)) {
            throw "Working-tree snapshot output was not created: $SnapshotOutput"
        }
    }

    $RootWslPath = ConvertTo-WslPath -WindowsPath $RootPath
    $GitCommonDirectoryWslPath = ConvertTo-WslPath `
        -WindowsPath $GitCommonDirectory
    $SnapshotWslPath = ConvertTo-WslPath -WindowsPath $SnapshotPath
    $SnapshotManifestWslPath = ConvertTo-WslPath `
        -WindowsPath $SnapshotManifestPath
    $OutputWslPath = ConvertTo-WslPath -WindowsPath $OutputRoot
    $DriverWslPath = ConvertTo-WslPath -WindowsPath $DriverPath
    $SnapshotValidatorWslPath = ConvertTo-WslPath `
        -WindowsPath $SnapshotValidatorPath
    $SafetyLibraryWslPath = ConvertTo-WslPath `
        -WindowsPath $SafetyLibraryPath
    $SafetyHelperWslPath = ConvertTo-WslPath -WindowsPath $SafetyHelperPath
    $WindowsContextWslPath = ConvertTo-WslPath -WindowsPath $WindowsContextPath

    foreach ($PathCheck in @(
        @{
            Type = '-d'
            Path = $RootWslPath
            Name = 'repository root'
        }
        @{
            Type = '-f'
            Path = $SnapshotWslPath
            Name = 'working-tree snapshot'
        }
        @{
            Type = '-f'
            Path = $SnapshotManifestWslPath
            Name = 'snapshot manifest'
        }
        @{
            Type = '-d'
            Path = $OutputWslPath
            Name = 'native output directory'
        }
        @{
            Type = '-f'
            Path = $DriverWslPath
            Name = 'native driver'
        }
        @{
            Type = '-f'
            Path = $SnapshotValidatorWslPath
            Name = 'snapshot validator'
        }
        @{
            Type = '-f'
            Path = $SafetyLibraryWslPath
            Name = 'safety library'
        }
        @{
            Type = '-f'
            Path = $SafetyHelperWslPath
            Name = 'work-root helper'
        }
        @{
            Type = '-d'
            Path = $GitCommonDirectoryWslPath
            Name = 'Git common directory'
        }
        @{
            Type = '-f'
            Path = $WindowsContextWslPath
            Name = 'private Windows leak context'
        }
    )) {
        try {
            $null = Invoke-ExternalRequired `
                -FilePath 'wsl.exe' `
                -Arguments ($WslPrefix + @('--cd', '/', '--exec', 'test', $PathCheck.Type, $PathCheck.Path)) `
                -WorkingDirectory $RootPath
        }
        catch {
            throw "Converted WSL path is invalid for $($PathCheck.Name)."
        }
    }

    $RunId = "flashgate-file-properties-$Timestamp-$([guid]::NewGuid().ToString('N'))"
    $LeakOnly = if ($LeakValidationOnly) { '1' } else { '0' }

    $null = Invoke-ExternalRequired -FilePath 'wsl.exe' -Arguments (
            $WslPrefix + @(
                '--cd'
                $NativeTaskRoot
                '--exec'
                'env'
                "FG_WINDOWS_REPO=$RootWslPath"
                ('FG_GIT_COMMON_DIR={0}' -f $GitCommonDirectoryWslPath)
                ('FG_HEAD_COMMIT={0}' -f $HeadCommit)
                "FG_SNAPSHOT_TAR=$SnapshotWslPath"
                "FG_SNAPSHOT_MANIFEST=$SnapshotManifestWslPath"
                "FG_SNAPSHOT_VALIDATOR=$SnapshotValidatorWslPath"
                "FG_NATIVE_SAFETY=$SafetyLibraryWslPath"
                "FG_NATIVE_SAFETY_HELPER=$SafetyHelperWslPath"
                "FG_NATIVE_TASK_ROOT=$NativeTaskRoot"
                "FG_WINDOWS_LEAK_CONTEXT=$WindowsContextWslPath"
                "FG_LEAK_VALIDATION_ONLY=$LeakOnly"
                ('FG_OUTPUT_DIR={0}' -f $OutputWslPath)
                "FG_RUN_ID=$RunId"
                "FG_DISTRO_NAME=$DistroName"
                "FG_VERSION=$Version"
                'bash'
                $DriverWslPath
            )
    )

    if (-not (Test-Path -LiteralPath $SummaryPath -PathType Leaf)) {
        throw "Native summary was not created: $SummaryPath"
    }

    $Summary = [ordered]@{}
    foreach ($Line in Get-Content -LiteralPath $SummaryPath) {
        if ([string]::IsNullOrWhiteSpace($Line) -or $Line -notmatch '=') {
            continue
        }

        $Parts = $Line.Split('=', 2)
        $Summary[$Parts[0]] = $Parts[1]
    }

    if ($Summary['STATUS'] -ne 'PASS') {
        throw "Native validation did not report PASS: $($Summary['ERROR'])"
    }
    if ($Summary['PATH_LEAK_SCAN'] -ne 'PASS' -or $Summary['SECRET_LEAK_SCAN'] -ne 'PASS') {
        throw 'Native validation did not report both leak gates as PASS.'
    }

    foreach ($RequiredKey in @(
        'NATIVE_ROOT'
        'GO_VERSION'
        'LINUX_X64_SHA256'
        'LINUX_ARM64_SHA256'
        'LINUX_X64_BUILD_ID'
        'LINUX_ARM64_BUILD_ID'
        'LINUX_COVERAGE'
        'LINUX_X64_ARCHIVE_SHA256'
        'LINUX_ARM64_ARCHIVE_SHA256'
    )) {
        if ([string]::IsNullOrWhiteSpace($Summary[$RequiredKey])) {
            throw "Native summary value is missing: $RequiredKey"
        }
    }

    $Result.Status = if ($Warnings.Count -gt 0) {
        'PASS_WITH_WARNINGS'
    }
    else {
        'PASS'
    }

    $Result.LinuxX64Binary = Join-Path $OutputRoot "flashgate-mcp_$Version`_linux_x64"
    $Result.LinuxARM64Binary = Join-Path $OutputRoot "flashgate-mcp_$Version`_linux_arm64"
    $Result.NativeRoot = $Summary['NATIVE_ROOT']
    $Result.GoVersion = $Summary['GO_VERSION']
    $Result.LinuxX64Sha256 = $Summary['LINUX_X64_SHA256']
    $Result.LinuxARM64Sha256 = $Summary['LINUX_ARM64_SHA256']
    $Result.LinuxCoverage = $Summary['LINUX_COVERAGE']
    $Result.LinuxX64Archive = Join-Path $OutputRoot "flashgate-mcp_$Version`_linux_x64.tar.gz"
    $Result.LinuxARM64Archive = Join-Path $OutputRoot "flashgate-mcp_$Version`_linux_arm64.tar.gz"
    $Result.LinuxX64ArchiveSha256 = $Summary['LINUX_X64_ARCHIVE_SHA256']
    $Result.LinuxARM64ArchiveSha256 = $Summary['LINUX_ARM64_ARCHIVE_SHA256']
}
catch {
    $Errors.Add($_.Exception.Message)
}
finally {
    if (Test-Path -LiteralPath $WorkingDirectory -PathType Container) {
        try {
            Remove-FlashGateScratchDirectory -Path $WorkingDirectory -WorkingPath $WorkRoot -Prefix 'native-linux'
        }
        catch {
            $Errors.Add(
                "Failed to remove orchestration directory: $($_.Exception.Message)"
            )
        }
    }
    $Result.WarningCount = $Warnings.Count
    $Result.ErrorCount = $Errors.Count
    if ($Errors.Count -gt 0) {
        $Result.Status = 'FAIL'
    }
    $Result.Warnings = if ($Warnings.Count -gt 0) {
        $Warnings -join [Environment]::NewLine
    }
    else {
        $null
    }
    $Result.Errors = if ($Errors.Count -gt 0) {
        $Errors -join [Environment]::NewLine
    }
    [pscustomobject]$Result
}

if ($Errors.Count -gt 0) {
    exit 1
}
