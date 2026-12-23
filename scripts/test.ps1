#requires -Version 7.6
<#
.SYNOPSIS
Runs FlashGate development, candidate or post-review validation.
.DESCRIPTION
Composes existing project gates. See docs/testing.md for evidence and platform
requirements. Temporary output requires an existing external work root.
.PARAMETER Mode
FAST selects affected development tests. CANDIDATE runs the required local gates.
PUBLISH verifies unchanged candidate and independent review evidence. It can
also check a separately retained fresh Hosted-CI readback before merge.
.PARAMETER WorkingPath
Existing task-owned output and cache root outside the checkout.
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    [ValidateSet('FAST', 'CANDIDATE', 'PUBLISH')][string]$Mode = 'FAST',
    [Parameter(Mandatory)][string]$WorkingPath,
    [string]$ResourceRoot,
    [string[]]$ChangedPath,
    [string]$EvidencePath,
    [string]$EvidenceSHA256,
    [string]$ReviewPath,
    [string]$ReviewSHA256,
    [string]$ReviewManifestPath,
    [string]$HostedReadbackPath,
    [string]$HostedReadbackSHA256,
    [string]$HostedPRBase,
    [string]$HostedPRNumber,
    [string]$NativeConfig,
    [ValidateSet('local', 'native')][string]$PlatformPhase,
    [string]$ResumePath,
    [string]$ResumeSHA256,
    [ValidatePattern('^[1-9][0-9]{0,3}$')][string]$CoveragePackageTimeoutSeconds,
    [ValidatePattern('^[1-9][0-9]{0,3}$')][string]$CoverageMeasurementTimeoutSeconds,
    [ValidatePattern('^[1-9][0-9]{0,3}$')][string]$CoverageReportingTimeoutSeconds,
    [switch]$PlanOnly
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$exitCode = 2
$process = $null
try {
    $python = @(Get-Command python -CommandType Application -ErrorAction Stop)[0].Source
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $python
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.WorkingDirectory = Split-Path -Parent $PSScriptRoot
    foreach ($value in @('-B', (Join-Path $PSScriptRoot 'validation.py'), '--mode', $Mode, '--work-root', $WorkingPath)) {
        $start.ArgumentList.Add($value)
    }
    foreach ($pair in @(
        @('--resource-root', $ResourceRoot), @('--evidence', $EvidencePath),
        @('--evidence-sha256', $EvidenceSHA256), @('--review', $ReviewPath),
        @('--review-sha256', $ReviewSHA256), @('--native-config', $NativeConfig),
        @('--review-manifest', $ReviewManifestPath), @('--platform-phase', $PlatformPhase),
        @('--hosted-readback', $HostedReadbackPath), @('--hosted-readback-sha256', $HostedReadbackSHA256),
        @('--hosted-pr-base', $HostedPRBase), @('--hosted-pr-number', $HostedPRNumber),
        @('--resume', $ResumePath), @('--resume-sha256', $ResumeSHA256)
    )) {
        if (-not [string]::IsNullOrWhiteSpace($pair[1])) {
            $start.ArgumentList.Add($pair[0])
            $start.ArgumentList.Add($pair[1])
        }
    }
    foreach ($path in @($ChangedPath)) {
        if (-not [string]::IsNullOrWhiteSpace($path)) {
            $start.ArgumentList.Add('--changed')
            $start.ArgumentList.Add($path)
        }
    }
    foreach ($pair in @(
        @('CoveragePackageTimeoutSeconds', '--coverage-package-timeout-seconds'),
        @('CoverageMeasurementTimeoutSeconds', '--coverage-measurement-timeout-seconds'),
        @('CoverageReportingTimeoutSeconds', '--coverage-reporting-timeout-seconds')
    )) {
        if ($PSBoundParameters.ContainsKey($pair[0])) {
            $start.ArgumentList.Add($pair[1])
            $start.ArgumentList.Add($PSBoundParameters[$pair[0]])
        }
    }
    if ($PlanOnly) { $start.ArgumentList.Add('--plan-only') }
    $process = [Diagnostics.Process]::Start($start)
    $stderrTask = $process.StandardError.ReadToEndAsync()
    while ($null -ne ($line = $process.StandardOutput.ReadLine())) {
        Write-Output $line
    }
    $process.WaitForExit()
    $stderr = $stderrTask.GetAwaiter().GetResult()
    if (-not [string]::IsNullOrEmpty($stderr)) { [Console]::Error.Write($stderr) }
    $exitCode = $process.ExitCode
}
catch {
    Write-Error -ErrorRecord $_ -ErrorAction Continue
}
finally {
    if ($null -ne $process) { $process.Dispose() }
}
exit $exitCode
