package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const mcpCheckCommand = "          go run -mod=vendor ./cmd/mcpcheck -report $report -coverage-evidence $log"
const coverageCommand = "python -B scripts/check-coverage-baseline.py --pwsh (Get-Process -Id $PID).Path --platform $platform `\n" +
	"              --summary (Join-Path $coverage \"$platform/summary.json\") `\n" +
	"              --minimum-coverage 95 --minimum-package-coverage 90 `\n" +
	"              --base-revision $env:COVERAGE_BASE --revision $env:GITHUB_SHA\n"
const coverageLogBinding = "$logBinding = $measurement.artifacts.'test.log'"
const coverageGateName = "      - name: Test with coverage\n"
const mcpGateName = "      - name: Check MCP conformance and snapshots\n"
const nativeGateName = "      - name: Verify large native directory acceptance\n"
const raceGateName = "      - name: Test with the Linux race detector\n"
const windowsFixtureGateName = "      - name: Bind Windows configuration fixtures to the runner profile\n"
const windowsFixtureSetup = `        if: matrix.os == 'windows-latest'
        shell: pwsh
        run: |
          $ErrorActionPreference = 'Stop'
          $profileRoot = [Environment]::GetFolderPath('UserProfile')
          if ([string]::IsNullOrWhiteSpace($profileRoot)) {
            throw 'Windows runner profile is unavailable.'
          }
          $fixtureRoot = Join-Path $profileRoot ('flashgate-ci-' + [Guid]::NewGuid().ToString('N'))
          New-Item -ItemType Directory -Path $fixtureRoot | Out-Null
          @("TMP=$fixtureRoot", "TEMP=$fixtureRoot", "GOTMPDIR=$fixtureRoot") | Add-Content -LiteralPath $env:GITHUB_ENV -Encoding utf8`

const coverageBashLaunch = `          MSYS2_ARG_CONV_EXCL='*' pwsh -NoLogo -NoProfile -NonInteractive -Command "$(cat <<'POWERSHELL'`

const requiredTestDependencies = "    needs: [regression, native-directory, race]\n    if: ${{ always() }}\n"
const nativeWindowsTimeout = "            platform: windows\n            native_directory_timeout_minutes: 65\n"
const nativeLinuxTimeout = "            platform: linux\n            native_directory_timeout_minutes: 40\n"
const nativeGateBody = `        timeout-minutes: ${{ matrix.native_directory_timeout_minutes }}
        shell: bash
        run: go run -mod=vendor ./cmd/mcpcheck -native-directory -report "$RUNNER_TEMP/native-directory.md"`

const maintenanceBranchFilter = "\n    branches:\n      - main\n" +
	"      - 'maintenance/[0-9]+.[0-9]+'\n" +
	"      - '!maintenance/0[0-9]*.*'\n" +
	"      - '!maintenance/*.0[0-9]*'\n"

func validateMCPWorkflow(contents string) error {
	contents = strings.ReplaceAll(contents, "\r\n", "\n")
	const triggers = "\non:\n  push:" + maintenanceBranchFilter + "  pull_request:" + maintenanceBranchFilter
	if !strings.Contains(contents, triggers+"\npermissions:\n  contents: read\n") ||
		strings.Contains(contents, "-update-mcp-snapshots") {
		return errors.New("MCP CI trigger, permissions, or compare-only contract changed")
	}
	regression := workflowJob(contents, "regression")
	native := workflowJob(contents, "native-directory")
	for _, job := range []string{regression, native} {
		if !strings.Contains(job, "    runs-on: ${{ matrix.os }}\n") ||
			!strings.Contains(job, "          - os: windows-latest\n            platform: windows\n") ||
			!strings.Contains(job, "          - os: ubuntu-latest\n            platform: linux\n") ||
			strings.Contains(job, "\n    continue-on-error:") || strings.Contains(job, "\n    if:") {
			return errors.New("MCP gates require both blocking native matrix jobs")
		}
	}
	for _, entry := range []struct{ job, consumer string }{
		{regression, coverageGateName},
		{native, nativeGateName},
	} {
		if strings.Count(entry.job, windowsFixtureGateName) != 1 ||
			strings.Index(entry.job, windowsFixtureGateName) > strings.Index(entry.job, entry.consumer) ||
			strings.TrimSpace(workflowStep(entry.job, windowsFixtureGateName)) != strings.TrimSpace(windowsFixtureSetup) {
			return errors.New("Windows coverage and native directory jobs require runner-profile fixtures before testing")
		}
	}
	coverage := workflowStep(regression, coverageGateName)
	if strings.Count(regression, coverageGateName) != 1 ||
		!strings.HasPrefix(coverage, "        id: coverage\n        shell: bash\n") ||
		strings.Contains(coverage, "\n        if:") || strings.Contains(coverage, "\n        continue-on-error:") ||
		!strings.Contains(coverage, "        run: |\n          set -euo pipefail\n") ||
		!strings.Contains(coverage, coverageBashLaunch+"\n") ||
		!strings.Contains(coverage, "\n          POWERSHELL\n          )\"\n") ||
		!strings.Contains(coverage, "GOFLAGS: -mod=vendor -count=1") ||
		strings.Count(coverage, coverageCommand) != 1 ||
		strings.Count(coverage, "if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }") != 1 {
		return errors.New("Coverage requires a blocking Bash launch and preserves the native coverage and baseline checks")
	}
	gate := workflowStep(regression, mcpGateName)
	if strings.Count(contents, mcpGateName) != 1 ||
		!strings.HasPrefix(gate, "        shell: pwsh\n") ||
		strings.Contains(gate, "\n        if:") || strings.Contains(gate, "\n        continue-on-error:") ||
		!strings.Contains(gate, "COVERAGE_RUN: ${{ steps.coverage.outputs.run }}") ||
		!strings.Contains(gate, mcpCheckCommand+" `\n") ||
		!strings.Contains(gate, "$measurement = Get-Content -LiteralPath (Join-Path $coverageRoot 'measurement.json') -Raw | ConvertFrom-Json") ||
		!strings.Contains(gate, coverageLogBinding) ||
		!strings.Contains(gate, "-coverage-origin $env:COVERAGE_ORIGIN -coverage-sha256 $logBinding.sha256") ||
		!strings.Contains(gate, "-coverage-bytes $logBinding.bytes") ||
		!strings.Contains(gate, "$mcpExit = $LASTEXITCODE") ||
		!strings.Contains(gate, "if ($mcpExit -ne 0) { exit $mcpExit }") ||
		strings.Index(regression, coverageGateName) > strings.Index(regression, mcpGateName) {
		return errors.New("both native regressions must check MCP evidence from their own successful Coverage producer")
	}
	if !strings.Contains(native, nativeWindowsTimeout) || !strings.Contains(native, nativeLinuxTimeout) ||
		strings.TrimSpace(workflowStep(native, nativeGateName)) != strings.TrimSpace(nativeGateBody) {
		return errors.New("both native directory jobs must run the blocking acceptance gate with their platform timeout")
	}
	race := workflowJob(contents, "race")
	if strings.Contains(race, "continue-on-error:") ||
		strings.TrimSpace(workflowStep(race, raceGateName)) != "shell: bash\n        run: go test -race -json ./..." {
		return errors.New("Linux race job must execute the full blocking race gate")
	}
	required := workflowJob(contents, "test")
	if !strings.Contains(required, requiredTestDependencies) ||
		!strings.Contains(required, "    name: Test (${{ matrix.platform }})\n") ||
		!strings.Contains(required, "        platform: [windows, linux]\n") ||
		strings.Contains(required, "continue-on-error:") ||
		!strings.Contains(required, `REGRESSION: ${{ needs.regression.result }}`) ||
		!strings.Contains(required, `NATIVE_DIRECTORY: ${{ needs.native-directory.result }}`) ||
		!strings.Contains(required, `RACE: ${{ needs.race.result }}`) ||
		!strings.Contains(required, `for result in "$REGRESSION" "$NATIVE_DIRECTORY" "$RACE"; do
            test "$result" = success
          done`) {
		return errors.New("legacy required checks must fail unless every product job succeeded")
	}
	return nil
}

func workflowJob(contents, id string) string {
	_, jobs, _ := strings.Cut(contents, "\njobs:\n")
	_, job, _ := strings.Cut("\n"+jobs, "\n  "+id+":\n")
	job = "\n" + job
	if next := regexp.MustCompile(`(?m)^  [a-zA-Z0-9_-]+:`).FindStringIndex(job); next != nil {
		return job[:next[0]]
	}
	return job
}

func workflowStep(job, name string) string {
	_, rest, _ := strings.Cut(job, name)
	body, _, _ := strings.Cut(rest, "\n      - name: ")
	return body
}

func TestMCPWorkflowPolicy(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	contents := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if err := validateMCPWorkflow(contents); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct{ name, before, after string }{
		{"removed", mcpGateName, ""},
		{"conditional", mcpGateName, mcpGateName + "        if: matrix.os == 'windows-latest'\n"},
		{"nonblocking step", mcpGateName, mcpGateName + "        continue-on-error: true\n"},
		{"nonblocking job", "\n  regression:\n", "\n  regression:\n    continue-on-error: true\n"},
		{"conditional job", "\n  regression:\n", "\n  regression:\n    if: false\n"},
		{"unbound producer", mcpCheckCommand, strings.Replace(mcpCheckCommand, "-coverage-evidence $log", "", 1)},
		{"unbound log digest", coverageLogBinding, "$logBinding = Get-Item -LiteralPath $log"},
		{"updates snapshots", mcpCheckCommand, mcpCheckCommand + " -update-mcp-snapshots"},
		{"missing native Windows fixture", windowsFixtureGateName + windowsFixtureSetup + "\n\n" + nativeGateName, nativeGateName},
		{"native fixture after test", windowsFixtureGateName + windowsFixtureSetup + "\n\n" + nativeGateName + nativeGateBody, nativeGateName + nativeGateBody + "\n\n" + windowsFixtureGateName + windowsFixtureSetup},
		{"coverage bypasses Bash", "        id: coverage\n        shell: bash\n", "        id: coverage\n        shell: pwsh\n"},
		{"nonblocking coverage", "        id: coverage\n        shell: bash\n", "        id: coverage\n        shell: bash\n        continue-on-error: true\n"},
		{"coverage loses Bash argument boundary", coverageBashLaunch, strings.Replace(coverageBashLaunch, "MSYS2_ARG_CONV_EXCL='*' ", "", 1)},
		{"coverage enumerates PowerShell candidates", coverageCommand, strings.Replace(coverageCommand, "(Get-Process -Id $PID).Path", "(Get-Command pwsh -CommandType Application).Source", 1)},
		{"coverage threshold reduced", "--minimum-coverage 95 --minimum-package-coverage 90", "--minimum-coverage 94 --minimum-package-coverage 90"},
		{"baseline omitted", coverageCommand, strings.Replace(coverageCommand, "--base-revision $env:COVERAGE_BASE", "--producer-only", 1)},
		{"skipped large directory", nativeGateName, nativeGateName + "        if: false\n"},
		{"wrong Windows directory timeout", nativeWindowsTimeout, strings.Replace(nativeWindowsTimeout, "65", "40", 1)},
		{"wrong Linux directory timeout", nativeLinuxTimeout, strings.Replace(nativeLinuxTimeout, "40", "65", 1)},
		{"skipped race", raceGateName, raceGateName + "        if: false\n"},
		{"missing required dependency", requiredTestDependencies, strings.Replace(requiredTestDependencies, ", race", "", 1)},
		{"skipped required job on failure", requiredTestDependencies, strings.Replace(requiredTestDependencies, "always()", "success()", 1)},
		{"missing failure condition", `test "$result" = success`, `echo "$result"`},
		{"windows removed", "- os: windows-latest", "- os: macos-latest"},
		{"linux removed", "- os: ubuntu-latest", "- os: macos-latest"},
		{"pull request removed", "  pull_request:", "  workflow_dispatch:"},
		{"unrestricted maintenance", "maintenance/[0-9]+.[0-9]+", "maintenance/**"},
		{"leading-zero major", "      - '!maintenance/0[0-9]*.*'\n", ""},
		{"leading-zero minor", "      - '!maintenance/*.0[0-9]*'\n", ""},
		{"write permission", "  contents: read", "  contents: write"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			mutated := strings.Replace(contents, fixture.before, fixture.after, 1)
			if mutated == contents || validateMCPWorkflow(mutated) == nil {
				t.Fatal("weakened workflow accepted or mutation not applied")
			}
		})
	}
}

func TestMetadataRegressionWorkflowTriggers(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "metadata-regression.yml"))
	if err != nil {
		t.Fatal(err)
	}
	const eventContract = "\non:\n  push:" + maintenanceBranchFilter + "  pull_request:" +
		maintenanceBranchFilter + "  workflow_dispatch:\n\npermissions:\n  contents: read\n"
	if !strings.Contains(strings.ReplaceAll(string(raw), "\r\n", "\n"), eventContract) {
		t.Fatal("metadata regression workflow events or permissions differ from the maintenance contract")
	}
}
