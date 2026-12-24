[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [ValidateSet('windows', 'linux')]
    [string]$PlatformName,

    [Parameter()]
    [ValidateRange(0.0, 100.0)]
    [double]$MinimumCoverage = 0.0,

    [Parameter()]
    [ValidateRange(0.0, 100.0)]
    [double]$MinimumPackageCoverage = 0.0,

    [Parameter()]
    [ValidateNotNullOrEmpty()]
    [string]$OutputRoot = 'build/coverage',

    [ValidateSet('All', 'Measure', 'Report')]
    [string]$Phase = 'All',

    [ValidatePattern('^[1-9][0-9]{0,3}$')]
    [string]$PackageTimeoutSeconds,

    [string]$ProofPython,

    [ValidatePattern('^[0-9a-f]{64}$')]
    [string]$MeasurementSHA256
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false

$pwshName = if ([OperatingSystem]::IsWindows()) { 'pwsh.exe' } else { 'pwsh' }
$pythonName = if ([OperatingSystem]::IsWindows()) { 'python' } else { 'python3' }
if ($Phase -eq 'All') {
    $culture = [Globalization.CultureInfo]::InvariantCulture
    $arguments = @(
        '-B', (Join-Path $PSScriptRoot 'check-coverage-baseline.py'), '--producer-only',
        '--pwsh', (Join-Path $PSHOME $pwshName), '--platform', $PlatformName,
        '--summary', (Join-Path $OutputRoot "$PlatformName/summary.json"),
        '--minimum-coverage', $MinimumCoverage.ToString($culture),
        '--minimum-package-coverage', $MinimumPackageCoverage.ToString($culture)
    )
    if ($PSBoundParameters.ContainsKey('PackageTimeoutSeconds')) {
        $arguments += @('--coverage-package-timeout-seconds', $PackageTimeoutSeconds)
    }
    & $pythonName @arguments
    exit $LASTEXITCODE
}
if ($Phase -eq 'Measure' -and (-not $PackageTimeoutSeconds -or [int]$PackageTimeoutSeconds -gt 1800)) {
    throw 'The measuring phase requires its validated package watchdog.'
}

$env:GOTOOLCHAIN = 'local'
$env:GOWORK = 'off'
$env:GOENV = 'off'
if ($env:GOFLAGS -notmatch '(?:^|\s)-mod=\S+') {
    $env:GOFLAGS = ("$env:GOFLAGS -mod=vendor").Trim()
}

$status = 'FAIL'
$warningCount = 0
$failureCount = 1
$exitCode = 1
$totalCoverage = $null
$coveredStatements = $null
$totalStatements = $null
$packageCoverage = $null
$expectedProfileHash = $null
$coverageProfileHash = $null
$nativeBuild = $null
$sourceRevision = $null
$measurementHash = $null
$errorMessage = $null
$coverageProfile = $null
$textReport = $null
$htmlReport = $null
$testLog = $null
$summaryJson = $null
$packageInventory = $null
$productPackageCount = 0
$productRoot = './cmd/server'
$coverageScope = 'server-module-dependency-closure'
$runClock = [Diagnostics.Stopwatch]::StartNew()
$testDurationSeconds = $null

function Resolve-OutputPath {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory)]
        [string]$Path
    )

    if ([IO.Path]::IsPathFullyQualified($Path)) {
        return [IO.Path]::GetFullPath($Path)
    }

    return [IO.Path]::GetFullPath(
        (Join-Path -Path (Get-Location) -ChildPath $Path)
    )
}

function Get-OutputTail {
    [CmdletBinding()]
    param(
        [Parameter()]
        [object[]]$Output,

        [Parameter()]
        [ValidateRange(1, 100)]
        [int]$LineCount = 25
    )

    $lines = @($Output | ForEach-Object { $_.ToString() })
    if ($lines.Count -eq 0) {
        return '<no output>'
    }

    return (($lines | Select-Object -Last $LineCount) -join [Environment]::NewLine)
}

function Read-CoverageMeasurementProof {
    param([Parameter(Mandatory)][string]$Directory)

    if (-not $MeasurementSHA256) {
        throw 'Coverage report requires the retained measurement SHA-256.'
    }
    $interpreter = if ($ProofPython) { $ProofPython } else { $pythonName }
    $arguments = @(
        '-B', (Join-Path $PSScriptRoot 'coverage_validation.py'),
        '--verify', $Directory, '--platform', $PlatformName,
        '--pwsh', (Join-Path $PSHOME $pwshName), '--measurement-sha256', $MeasurementSHA256
    )
    if ($PackageTimeoutSeconds) {
        $arguments += @('--package-seconds', $PackageTimeoutSeconds)
    }
    $result = @(& $interpreter @arguments)
    if ($LASTEXITCODE -ne 0 -or $result.Count -ne 1) {
        throw 'Coverage report requires the original validated measurement and its current inputs.'
    }
    return ($result[0] | ConvertFrom-Json)
}

function Get-ExpectedCoverageProfile {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory)][string]$OutputPath,
        [Parameter(Mandatory)][string]$CoverageSelection,
        [Parameter(Mandatory)][string]$ProductRoot
    )

    $inventoryRoot = Join-Path $OutputPath ('inventory-' + [guid]::NewGuid().ToString('N'))
    [void][IO.Directory]::CreateDirectory($inventoryRoot)
    $info = [Diagnostics.ProcessStartInfo]::new()
    $info.FileName = (Get-Command -Name go -CommandType Application -TotalCount 1).Path
    $info.WorkingDirectory = (Get-Location).ProviderPath
    $info.UseShellExecute = $false
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $info.Environment['GOCOVERDIR'] = $inventoryRoot
    $info.Environment['GOTMPDIR'] = $inventoryRoot
    foreach ($arg in @('run', '-cover', '-covermode=atomic', "-coverpkg=$CoverageSelection", $ProductRoot, '--version')) {
        $info.ArgumentList.Add($arg)
    }

    $process = [Diagnostics.Process]::new()
    $process.StartInfo = $info
    try {
        if (-not $process.Start()) {
            throw 'The Go coverage inventory process could not start.'
        }
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        if (-not $process.WaitForExit(300000)) {
            $process.Kill($true)
            [void]$process.WaitForExit(5000)
            throw 'The Go coverage inventory process exceeded five minutes.'
        }
        $versionOutput = $stdout.GetAwaiter().GetResult()
        $diagnostics = $stderr.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) {
            throw "The Go coverage inventory failed with exit code $($process.ExitCode).$([Environment]::NewLine)$diagnostics"
        }
        [IO.File]::WriteAllText((Join-Path $inventoryRoot 'version.log'), $versionOutput, [Text.UTF8Encoding]::new($false))
    }
    finally {
        $process.Dispose()
    }

    $profilePath = Join-Path $inventoryRoot 'expected.out'
    $messages = @(& go tool covdata textfmt "-i=$inventoryRoot" "-o=$profilePath" 2>&1)
    $code = $LASTEXITCODE
    if ($code -ne 0 -or -not [IO.File]::Exists($profilePath)) {
        $tail = Get-OutputTail -Output $messages
        throw "The Go coverage inventory did not produce a profile (exit code $code).$([Environment]::NewLine)$tail"
    }
    return $profilePath
}

function Read-ProductCoverageProfile {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory)][string]$ProfilePath,
        [Parameter(Mandatory)][Collections.Generic.HashSet[string]]$ProductPackages
    )

    $blocks = [Collections.Generic.Dictionary[string, long[]]]::new([StringComparer]::Ordinal)
    $packages = [Collections.Generic.Dictionary[string, long[]]]::new([StringComparer]::Ordinal)
    foreach ($package in $ProductPackages) {
        $packages.Add($package, [long[]]@(0, 0))
    }

    $readHeader = $false
    foreach ($line in [IO.File]::ReadLines($ProfilePath)) {
        if (-not $readHeader) {
            if ($line -cne 'mode: atomic') {
                throw 'Expected an atomic coverage profile header.'
            }
            $readHeader = $true
            continue
        }

        $match = [regex]::Match(
            $line,
            '^(?<file>.+/[^/]+\.go):(?<range>(?<startLine>[1-9][0-9]*)\.(?<startColumn>[1-9][0-9]*),(?<endLine>[1-9][0-9]*)\.(?<endColumn>[1-9][0-9]*)) (?<statements>[0-9]+) (?<count>[0-9]+)$'
        )
        if (-not $match.Success) {
            throw 'Unexpected coverage profile entry.'
        }

        $startLine = [long]::Parse($match.Groups['startLine'].Value)
        $startColumn = [long]::Parse($match.Groups['startColumn'].Value)
        $endLine = [long]::Parse($match.Groups['endLine'].Value)
        $endColumn = [long]::Parse($match.Groups['endColumn'].Value)
        if ($endLine -lt $startLine -or ($endLine -eq $startLine -and $endColumn -lt $startColumn)) {
            throw 'Coverage profile contains a reversed block range.'
        }

        $file = $match.Groups['file'].Value
        $package = $file.Substring(0, $file.LastIndexOf('/'))
        if (-not $ProductPackages.Contains($package)) {
            throw "Unexpected package in the coverage profile: $package"
        }

        $key = "$file`:$($match.Groups['range'].Value)"
        $statements = [long]::Parse($match.Groups['statements'].Value)
        $count = [long]::Parse($match.Groups['count'].Value)
        $block = $null
        $tally = $packages[$package]
        if ($blocks.TryGetValue($key, [ref]$block)) {
            if ($block[0] -ne $statements) {
                throw "Inconsistent statement count in the coverage profile: $key"
            }
            if ($count -gt 0 -and $block[1] -eq 0) {
                $block[1] = 1
                $tally[0] += $statements
            }
            continue
        }
        $blocks.Add($key, [long[]]@($statements, [long]($count -gt 0)))
        $tally[1] += $statements
        if ($count -gt 0) {
            $tally[0] += $statements
        }
    }

    if ($blocks.Count -eq 0) {
        throw 'The coverage profile contains no product statements.'
    }
    return [pscustomobject]@{ Blocks = $blocks; Packages = $packages }
}

try {
    $platformOutputRoot = Resolve-OutputPath -Path (
        Join-Path -Path $OutputRoot -ChildPath $PlatformName
    )

    [IO.Directory]::CreateDirectory($platformOutputRoot) | Out-Null

    $coverageProfile = Join-Path $platformOutputRoot 'coverage.out'
    $textReport = Join-Path $platformOutputRoot 'coverage.txt'
    $htmlReport = Join-Path $platformOutputRoot 'coverage.html'
    $testLog = Join-Path $platformOutputRoot 'test.log'
    $summaryJson = Join-Path $platformOutputRoot 'summary.json'
    $packageInventory = Join-Path $platformOutputRoot 'product-packages.txt'

    if ($Phase -eq 'Report') {
        $receipt = Read-CoverageMeasurementProof -Directory $platformOutputRoot
        $sourceRevision = $receipt.source_revision
        $measurementHash = $receipt.measurement_sha256
    }

    if (($PlatformName -eq 'windows' -and -not [OperatingSystem]::IsWindows()) -or
        ($PlatformName -eq 'linux' -and -not [OperatingSystem]::IsLinux())) {
        throw 'Coverage must run on its named native platform.'
    }

    $nativeArch = switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
        'X64' { 'amd64' }
        'Arm64' { 'arm64' }
        default { throw 'Coverage does not support this native architecture.' }
    }
    $goBuild = @(& go env GOOS GOARCH CGO_ENABLED 2>&1)
    if ($LASTEXITCODE -ne 0 -or $goBuild.Count -ne 3 -or $goBuild[0] -cne $PlatformName -or
        $goBuild[1] -cne $nativeArch -or $goBuild[2] -cnotmatch '^[01]$') {
        throw 'Coverage Go build settings do not match the native platform.'
    }
    $nativeBuild = [ordered]@{ goos = $goBuild[0]; goarch = $goBuild[1]; cgo_enabled = $goBuild[2] }

    $moduleOutput = @(& go list -m -f '{{.Path}}' 2>&1)
    $moduleExitCode = $LASTEXITCODE
    if ($moduleExitCode -ne 0 -or $moduleOutput.Count -ne 1) {
        $tail = Get-OutputTail -Output $moduleOutput
        throw "go list -m could not identify the current module unambiguously (exit code $moduleExitCode).$([Environment]::NewLine)$tail"
    }

    $modulePath = $moduleOutput[0].ToString().Trim()
    if ([string]::IsNullOrWhiteSpace($modulePath)) {
        throw 'go list -m returned an empty module path.'
    }

    $dependencyOutput = @(& go list -deps -f '{{if .Module}}{{.ImportPath}}|{{.Module.Path}}{{end}}' $productRoot 2>&1)
    $dependencyExitCode = $LASTEXITCODE
    if ($dependencyExitCode -ne 0) {
        $tail = Get-OutputTail -Output $dependencyOutput
        throw "go list -deps failed with exit code $dependencyExitCode.$([Environment]::NewLine)$tail"
    }

    $productPackages = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($entry in $dependencyOutput) {
        $line = $entry.ToString().Trim()
        if (-not $line) {
            continue
        }

        $parts = $line.Split('|')
        if ($parts.Count -ne 2 -or -not $parts[0] -or -not $parts[1]) {
            throw "Unexpected go list dependency entry: $line"
        }

        if ($parts[1] -eq $modulePath) {
            if ($parts[0] -ne $modulePath -and
                -not $parts[0].StartsWith("$modulePath/", [StringComparison]::Ordinal)) {
                throw "Unexpected package in the product module: $line"
            }
            [void]$productPackages.Add($parts[0])
        }
    }

    $serverPackage = "$modulePath/cmd/server"
    if ($productPackages.Count -eq 0 -or -not $productPackages.Contains($serverPackage)) {
        throw 'The product graph is empty or does not contain ./cmd/server.'
    }

    [string[]]$sortedPackages = [string[]]::new($productPackages.Count)
    $productPackages.CopyTo($sortedPackages)
    [Array]::Sort($sortedPackages, [StringComparer]::Ordinal)
    $productPackageCount = $sortedPackages.Count
    $coveragePackages = $sortedPackages -join ','
    $utf8 = [Text.UTF8Encoding]::new($false)
    $goResultPath = Join-Path $platformOutputRoot 'go-test.json'
    if ($Phase -eq 'Measure') {
        $testPackages = @(& go list './...' 2>&1)
        if ($LASTEXITCODE -ne 0 -or $testPackages.Count -eq 0) {
            throw 'Go could not identify the complete native test package inventory.'
        }
        [IO.File]::WriteAllLines($packageInventory, $sortedPackages, $utf8)
        [IO.File]::WriteAllLines((Join-Path $platformOutputRoot 'test-packages.txt'), [string[]]$testPackages, $utf8)

        $testStartInfo = [Diagnostics.ProcessStartInfo]::new()
        $testStartInfo.FileName = (Get-Command -Name go -CommandType Application -TotalCount 1).Path
        $testStartInfo.WorkingDirectory = (Get-Location).ProviderPath
        $testStartInfo.UseShellExecute = $false
        $testStartInfo.CreateNoWindow = $true
        $testStartInfo.RedirectStandardOutput = $true
        $testStartInfo.RedirectStandardError = $true
        $testStartInfo.StandardOutputEncoding = $utf8
        $testStartInfo.StandardErrorEncoding = $utf8
        $testArguments = @('test', '-json', "-timeout=${PackageTimeoutSeconds}s", '-covermode=atomic',
            "-coverpkg=$coveragePackages", "-coverprofile=$coverageProfile", './...')
        foreach ($argument in $testArguments) {
            $testStartInfo.ArgumentList.Add($argument)
        }

        $testTailLimit = 25
        $testTail = [Collections.Generic.Queue[string]]::new($testTailLimit)
        $testLogWriter = $null
        $testProcess = $null
        $stdoutReader = $null
        $stderrReader = $null
        $testStarted = $false
        try {
            $testLogWriter = [IO.StreamWriter]::new($testLog, $false, $utf8)
            $testLogWriter.AutoFlush = $true
            $testProcess = [Diagnostics.Process]::new()
            $testProcess.StartInfo = $testStartInfo
            $testClock = [Diagnostics.Stopwatch]::StartNew()
            $testStarted = $testProcess.Start()
            if (-not $testStarted) {
                throw 'Unable to start go test.'
            }

            $stdoutReader = $testProcess.StandardOutput
            $stderrReader = $testProcess.StandardError
            $readers = @($stdoutReader, $stderrReader)
            $reads = [Threading.Tasks.Task[]]@($stdoutReader.ReadLineAsync(), $stderrReader.ReadLineAsync())
            while ($null -ne $reads[0] -or $null -ne $reads[1]) {
                # Check both streams after each wait, including when both reads are ready.
                $activeReads = [Threading.Tasks.Task[]]@($reads.Where({ $null -ne $_ }))
                [void][Threading.Tasks.Task]::WaitAny($activeReads, 100)
                for ($index = 0; $index -lt $reads.Length; $index++) {
                    $read = $reads[$index]
                    if ($null -eq $read -or -not $read.IsCompleted) {
                        continue
                    }
                    $line = $read.GetAwaiter().GetResult()
                    if ($null -eq $line) {
                        $reads[$index] = $null
                        continue
                    }
                    $testLogWriter.WriteLine($line)
                    if ($testTail.Count -eq $testTailLimit) {
                        [void]$testTail.Dequeue()
                    }
                    $testTail.Enqueue($line)
                    $reads[$index] = $readers[$index].ReadLineAsync()
                }
            }
            while (-not $testProcess.WaitForExit(100)) {
                # Short waits leave PowerShell able to handle interruption.
            }
            $testExitCode = $testProcess.ExitCode
            $testClock.Stop()
            $testDurationSeconds = $testClock.Elapsed.TotalSeconds

            if ($testTail.Count -eq 0) {
                $testLogWriter.WriteLine()
            }
            if ($testExitCode -ne 0) {
                $tail = Get-OutputTail -Output ($testTail.ToArray())
                throw "go test failed with exit code $testExitCode.$([Environment]::NewLine)$tail"
            }
        }
        finally {
            $cleanupError = $null
            try {
                if ($testStarted -and -not $testProcess.HasExited) {
                    try {
                        $testProcess.Kill($true)
                    }
                    catch {
                        if (-not $testProcess.HasExited) {
                            throw
                        }
                    }
                    if (-not $testProcess.WaitForExit(5000)) {
                        throw 'go test did not exit after termination.'
                    }
                }
            }
            catch {
                $cleanupError = $_
            }
            foreach ($resource in @($stdoutReader, $stderrReader, $testProcess, $testLogWriter)) {
                if ($null -eq $resource) {
                    continue
                }
                try {
                    $resource.Dispose()
                }
                catch {
                    if ($null -eq $cleanupError) {
                        $cleanupError = $_
                    }
                }
            }
            if ($null -ne $cleanupError) {
                throw $cleanupError
            }
        }
        $goResult = [ordered]@{
            exit_code = $testExitCode
            duration_seconds = $testDurationSeconds
            arguments = $testArguments
            native_build = $nativeBuild
        }
        [IO.File]::WriteAllText($goResultPath, ($goResult | ConvertTo-Json -Compress), $utf8)
        $status = 'PASS'
        $failureCount = 0
        exit 0
    }

    $goResult = Get-Content -LiteralPath $goResultPath -Raw -Encoding utf8 | ConvertFrom-Json
    if ($goResult.exit_code -ne 0 -or $goResult.native_build.goos -cne $nativeBuild.goos -or
        $goResult.native_build.goarch -cne $nativeBuild.goarch -or
        $goResult.native_build.cgo_enabled -cne $nativeBuild.cgo_enabled -or
        [string]::Join(",", [IO.File]::ReadAllLines($packageInventory)) -cne $coveragePackages) {
        throw 'Report inputs do not match the currently compiled native test configuration.'
    }
    $testDurationSeconds = $goResult.duration_seconds

    $coverageProfileHash = (Get-FileHash -LiteralPath $coverageProfile -Algorithm SHA256).Hash.ToLowerInvariant()
    $coverageOutput = @(
        & go tool cover "-func=$coverageProfile" 2>&1
    )
    $coverageExitCode = $LASTEXITCODE

    if ($coverageExitCode -ne 0) {
        $tail = Get-OutputTail -Output $coverageOutput
        throw "go tool cover -func failed with exit code $coverageExitCode.$([Environment]::NewLine)$tail"
    }

    $coverageText = (
        $coverageOutput |
            ForEach-Object { $_.ToString() }
    ) -join [Environment]::NewLine

    [IO.File]::WriteAllText(
        $textReport,
        $coverageText + [Environment]::NewLine,
        [Text.UTF8Encoding]::new($false)
    )

    $totalLine = $coverageOutput |
        ForEach-Object { $_.ToString() } |
        Where-Object {
            $_ -match '^total:\s+\(statements\)\s+\d+(?:\.\d+)?%$'
        } |
        Select-Object -Last 1

    if (-not $totalLine) {
        throw 'Total coverage could not be determined from go tool cover.'
    }

    $coverageMatch = [regex]::Match(
        $totalLine,
        '^total:\s+\(statements\)\s+(?<coverage>\d+(?:\.\d+)?)%$'
    )

    if (-not $coverageMatch.Success) {
        throw "Total coverage could not be parsed: $totalLine"
    }

    $reportedCoverage = [double]::Parse(
        $coverageMatch.Groups['coverage'].Value,
        [Globalization.CultureInfo]::InvariantCulture
    )

    # Test packages can repeat product blocks. The Go compiler independently
    # supplies the complete product layout when a package gate is requested.
    $profile = Read-ProductCoverageProfile -ProfilePath $coverageProfile -ProductPackages $productPackages
    if ($MinimumPackageCoverage -gt 0) {
        $inventoryPath = Get-ExpectedCoverageProfile -OutputPath $platformOutputRoot `
            -CoverageSelection $coveragePackages -ProductRoot $productRoot
        $expected = Read-ProductCoverageProfile -ProfilePath $inventoryPath -ProductPackages $productPackages
        foreach ($entry in $expected.Blocks.GetEnumerator()) {
            $actual = $null
            if (-not $profile.Blocks.TryGetValue($entry.Key, [ref]$actual) -or $entry.Value[0] -ne $actual[0]) {
                throw "Coverage profile is missing an expected block or statement count: $($entry.Key)"
            }
        }
        if ($profile.Blocks.Count -ne $expected.Blocks.Count) {
            throw 'Coverage profile contains blocks outside the expected native layout.'
        }
        $expectedProfileHash = (Get-FileHash -LiteralPath $inventoryPath -Algorithm SHA256).Hash.ToLowerInvariant()
    }

    [long]$totalStatements = 0
    [long]$coveredStatements = 0
    $packageCoverage = @(
        foreach ($package in $sortedPackages) {
            $tally = $profile.Packages[$package]
            $coveredStatements += $tally[0]
            $totalStatements += $tally[1]
            [ordered]@{
                package = $package
                covered_statements = $tally[0]
                total_statements = $tally[1]
                coverage_percent = if ($tally[1] -gt 0) { 100.0 * $tally[0] / $tally[1] }
                data_status = if ($tally[1] -gt 0) { 'measured' }
                    elseif ($null -ne $expectedProfileHash) { 'not-applicable' }
                    else { 'unmeasured' }
            }
        }
    )
    if ($totalStatements -eq 0) {
        throw 'The coverage profile contains no product statements.'
    }

    $totalCoverage = 100.0 * $coveredStatements / $totalStatements
    if ([Math]::Abs($totalCoverage - $reportedCoverage) -gt 0.051) {
        throw "Coverage profile and go tool cover disagree: $totalCoverage / $reportedCoverage"
    }

    $htmlOutput = @(
        & go tool cover "-html=$coverageProfile" "-o=$htmlReport" 2>&1
    )
    $htmlExitCode = $LASTEXITCODE

    if ($htmlExitCode -ne 0) {
        $tail = Get-OutputTail -Output $htmlOutput
        throw "go tool cover -html failed with exit code $htmlExitCode.$([Environment]::NewLine)$tail"
    }

    if ($coverageProfileHash -ne (Get-FileHash -LiteralPath $coverageProfile -Algorithm SHA256).Hash.ToLowerInvariant()) {
        throw 'Coverage profile changed during validation.'
    }

    $gateFailure = $null
    if (([decimal]$coveredStatements * 100) -lt ([decimal]$MinimumCoverage * $totalStatements)) {
        $gateFailure = "Coverage $coveredStatements/$totalStatements covered statements is below the minimum $MinimumCoverage%."
    }
    else {
        foreach ($row in $packageCoverage) {
            if (([decimal]$row.covered_statements * 100) -lt ([decimal]$MinimumPackageCoverage * $row.total_statements)) {
                $gateFailure = "Package $($row.package) has $($row.covered_statements)/$($row.total_statements) covered statements, below the $MinimumPackageCoverage% minimum."
                break
            }
        }
    }

    $finalReceipt = Read-CoverageMeasurementProof -Directory $platformOutputRoot
    if ($finalReceipt.source_revision -cne $sourceRevision -or
        $finalReceipt.measurement_sha256 -cne $measurementHash) {
        throw 'Coverage measurement changed during reporting.'
    }
    if ($env:GITHUB_STEP_SUMMARY) {
        if ($null -eq $sourceRevision) {
            throw 'Cannot identify the evaluated Git revision for the CI coverage summary.'
        }
        $workflowEvent = $env:GITHUB_EVENT_NAME
        if ($workflowEvent -cnotmatch '^[a-z_]+$') {
            throw 'Cannot identify the workflow event for the CI coverage summary.'
        }
        $producerStatus = if ($null -eq $gateFailure) { 'PASS' } else { 'FAIL' }
        $summaryMarkdown = @"
## Go Code Coverage — $PlatformName

| Metric | Value |
|---|---:|
| Evaluated commit | $sourceRevision |
| Workflow event | $workflowEvent |
| Native producer status | $producerStatus |
| Total coverage | $($totalCoverage.ToString('0.0', [Globalization.CultureInfo]::InvariantCulture)) % |
| Statements covered | $coveredStatements / $totalStatements |
| Minimum | $($MinimumCoverage.ToString('0.0', [Globalization.CultureInfo]::InvariantCulture)) % |
| Package minimum | $($MinimumPackageCoverage.ToString('0.0', [Globalization.CultureInfo]::InvariantCulture)) % |
"@

        [IO.File]::AppendAllText(
            $env:GITHUB_STEP_SUMMARY,
            $summaryMarkdown + [Environment]::NewLine,
            [Text.UTF8Encoding]::new($false)
        )
    }

    if ($null -ne $gateFailure) {
        throw $gateFailure
    }

    $status = 'PASS'
    $failureCount = 0
    $exitCode = 0
}
catch {
    $errorMessage = $_.Exception.Message
}
finally {
    if ($summaryJson -and $Phase -eq 'Report') {
        $summary = [ordered]@{
            status = $status
            platform = $PlatformName
            native_build = $nativeBuild
            source_revision = $sourceRevision
            measurement_sha256 = $measurementHash
            coverage_scope = $coverageScope
            product_root = $productRoot
            product_package_count = $productPackageCount
            product_package_inventory = $packageInventory
            package_coverage = $packageCoverage
            total_coverage_percent = $totalCoverage
            covered_statements = $coveredStatements
            total_statements = $totalStatements
            minimum_coverage_percent = $MinimumCoverage
            minimum_package_coverage_percent = $MinimumPackageCoverage
            coverage_profile = $coverageProfile
            coverage_profile_sha256 = $coverageProfileHash
            expected_profile_sha256 = $expectedProfileHash
            text_report = $textReport
            html_report = $htmlReport
            test_log = $testLog
            test_log_format = 'go-test-json'
            test_duration_seconds = $testDurationSeconds
            duration_seconds = $runClock.Elapsed.TotalSeconds
            error = $errorMessage
        }

        try {
            [IO.File]::WriteAllText(
                $summaryJson,
                ($summary | ConvertTo-Json -Depth 4) + [Environment]::NewLine,
                [Text.UTF8Encoding]::new($false)
            )
        }
        catch {
            $summaryWriteError = $_.Exception.Message
            $status = 'FAIL'
            $failureCount = 1
            $exitCode = 1

            if ($errorMessage) {
                $errorMessage += " Summary could not be written: $summaryWriteError"
            }
            else {
                $errorMessage = "Summary could not be written: $summaryWriteError"
            }
        }
    }

    [pscustomobject]@{
        Status          = $status
        Platform        = $PlatformName
        TotalCoverage   = if ($null -eq $totalCoverage) {
            $null
        }
        else {
            '{0:0.0} %' -f $totalCoverage
        }
        MinimumCoverage = '{0:0.0} %' -f $MinimumCoverage
        ReportPath      = Join-Path $OutputRoot $PlatformName
        WarningCount    = $warningCount
        FailureCount    = $failureCount
        NextAction      = if ($status -eq 'PASS') {
            'Retain the coverage evidence.'
        }
        else {
            'Resolve the coverage phase failure.'
        }
        Error           = $errorMessage
    } | Format-List
}

exit $exitCode
