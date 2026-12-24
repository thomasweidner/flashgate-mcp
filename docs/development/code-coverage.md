# Code Coverage

## Purpose

FlashGate MCP uses production-server Go statement coverage as a regression gate for both supported development and validation platforms. Security review, behavioral tests, race detection, linting, and native operating-system validation remain part of the validation contract.

Windows remains the leading development platform. Linux coverage is measured in the controlled native Linux validation environment.

## Authoritative Sources

The following repository files are authoritative:

- `.github/workflows/ci.yml` defines the active platform matrix and publishes its native reports.
- `scripts/Test-GoCoverage.ps1` runs tests, verifies the expected native profile, compares exact statement counts and writes the machine-readable summary.
- `scripts/check-coverage-baseline.py` compares each native AMD64 result with the accepted operating-system baseline in `scripts/coverage-baseline.json`, using the native and package floors.
- [Coverage time budgets and resume](../testing.md#coverage-time-budgets-and-resume) defines the process limits and candidate checkpoint requirements.

## Current Gates

| Platform | Absolute minimum statement coverage | Instrumentable package minimum | Validation context |
|---|---:|---:|---|
| Windows AMD64 | 95% | 90% | Windows CI job and local PowerShell 7.6.x validation |
| Windows ARM64 | 95% | 90% | Native Windows ARM64 CI job |
| Linux AMD64 | 95% | 90% | Native Ubuntu CI job and local validation |
| Linux ARM64 | 95% | 90% | Native Ubuntu ARM64 CI job |

Every lane checks the absolute floors from its own native profile and package
counts. The AMD64 comparator also checks the exact counts from each successful
AMD64 run and requires every instrumentable package admitted by the accepted
baseline for that operating system. Source selection and build behavior can
produce different totals across operating systems and architectures.

## Measurement Model

The script obtains the current module path with `go list -m` and determines the
active platform's transitive dependencies for `./cmd/server` with `go list
-deps`. It keeps only packages in the current module, sorts and deduplicates
them, and rejects an empty or incomplete product graph. The full repository
test suite then runs with:

```text
go test -json -timeout=<package-seconds>s -covermode=atomic -coverpkg=<sorted-product-packages> -coverprofile=<platform-output>/coverage.out ./...
```

The product denominator includes server-linked FlashGate packages only. Tests
still run across `./...`, including development-only commands, but those
commands, external modules, vendored code, generated artifacts, and test
helpers do not enter the product percentage. `product-packages.txt` records the
exact platform package closure. Windows and Linux may differ because of build
tags; each platform is measured and gated independently.

Go produces the per-function report and a rounded cross-check for the total:

```text
go tool cover -func=<coverage-profile>
```

The CI gate compares the covered and total statement counts for unique
product blocks against the platform-specific minimum. Repeated coverage blocks
from different test packages are combined before counting. For example, 2,374
covered statements out of 2,500 equal 94.96%. That result falls below a 95%
minimum even when a display rounds it to 95.0%.

The summary lists each product package with its statement counts. A positive
`-MinimumPackageCoverage` also checks the test profile against the native
layout produced by an instrumented `./cmd/server --version` run. The same
product package selection and Go coverage mode apply to both. The layout check
compares block locations and statement counts. The gate uses the test
counters for the coverage result. A package receives `not-applicable` only
when the expected native layout has no instrumentable statements for it.
Missing expected coverage blocks fail the gate.

For startup and STDIO diagnosis, build the server with the same product
package selection and coverage mode. Give each invocation its own
`GOCOVERDIR`. Verify the expected exit and functional outcome before converting
the process counters with `go tool covdata textfmt`. Bind the counters to the
executable, process ID, source tree, native platform and Go toolchain. Compare
the resulting block locations and statement counts with the native test
profile. Report any additional statements separately from the CI gate.

## Local Execution

### Windows

Run from the repository root with Python and PowerShell 7.6.x.

```powershell
python -B scripts/check-coverage-baseline.py --pwsh pwsh --platform windows --summary build/coverage/windows/summary.json
```

### Linux

Run from the native Linux checkout with Python and PowerShell 7.6.x.

```bash
python -B scripts/check-coverage-baseline.py --pwsh pwsh --platform linux --summary build/coverage/linux/summary.json
```

Linux validation uses a native Linux filesystem as described in [testing](../testing.md#native-linux-validation). Do not treat a Windows-mounted checkout as native validation or synchronize an active validation tree bidirectionally.

## Generated Outputs

Each platform writes to:

```text
build/coverage/<platform>/
```

Generated files:

| File | Purpose |
|---|---|
| `coverage.out` | Go coverage profile |
| `coverage.txt` | Per-function text report |
| `coverage.html` | Human-readable HTML report |
| `test.log` | Complete `go test` output |
| `product-packages.txt` | Sorted product package inventory for the active platform |
| `test-packages.txt` | Native `go list ./...` inventory used to verify package completion |
| `go-test.json` | Actual successful Go exit, test arguments, native build settings and test duration |
| `measurement.json` | Completed measurement configuration and raw artifact hashes and sizes |
| `inventory-*/expected.out` | Statement inventory derived from the native server build |
| `summary.json` | Machine-readable status, scope, root, per-package and overall statement counts, minimums, profile hashes, report paths, and error |

`summary.json` reports `PASS` only after the producer checks pass. The
separate baseline check must also pass for candidate or hosted acceptance.
The reporting phase writes a `FAIL` summary when it can complete normally
after a detected error. Failed or forcibly stopped measurements have no
completed measurement record.

## GitHub Actions

The existing CI test matrix runs the same script separately for:

- `windows-latest`
- `ubuntu-latest`

Each job uploads its own artifact:

```text
go-coverage-<platform>-<run-id>-<attempt>
```

Artifacts are retained for 14 days. Windows and Linux artifacts remain independent so platform regressions are visible and auditable.
Each job summary identifies the evaluated Git commit, the workflow event, the
native producer status, and the exact covered and total statement counts. The
coverage regression gate reports its own outcome after checking the original
profiles, layout, package counts, and accepted baseline. A producer can pass
its absolute thresholds while the regression gate rejects a lower result.
For coverage on
`main`, open the Windows and Linux jobs of the successful `push` run for the
commit in question. Record the run ID and attempt along with the commit, native
platform, coverage scope, statement counts, and test outcome. A pull-request
result identifies the evaluated merge commit shown in that job.

## Changing a Minimum

A focused pull request that changes the coverage baseline must satisfy these requirements.

1. Reproduce the current product-scope measurement on both native platforms.
2. Record the accepted source manifest, the original profile checksums, the exact statement counts, and the instrumentable packages.
3. Check both native ratios and package inventories against the baseline from the tested base revision.
4. Verify successful Windows and Linux jobs and the positive and negative gate tests.
5. Update this document and the README when the documented contract changes.

A lower baseline requires a separately approved change to the measurement
contract.

## Interpreting Coverage

Coverage indicates which statements were executed; it does not prove correctness. Review should prioritize meaningful tests in security- and filesystem-sensitive packages rather than trivial execution paths added only to increase the percentage.

The coverage improvement targets are 95% or higher on each native platform and
90% or higher in each instrumentable product package. Continue improving toward
98–100% where additional cases verify meaningful behavior. Evaluate gates from
exact counts and keep Windows and Linux measurements separate. Review each
functional contract against explicit assertions for its outcomes, limits and
effects.

Add positive and negative cases for each new active tool, result variant, or
security boundary. Exercise native controls on their applicable platforms.
Aim for at least 95% statement coverage on new or materially changed
product functions and use the per-function report during review. CI evaluates
the native total and package counts. Retain the original logs and source
bindings when reusing test evidence.

When diagnosing a platform difference, compare blocks for each shared source
file only after verifying identical source bytes, block locations and statement
counts. Count each verified shared block once and keep platform-specific blocks
in the diagnostic inventory. Use each native run to evaluate its platform gate.

The following checks remain separate and mandatory where applicable:

- formatting and linting;
- `go vet`;
- unit and integration tests;
- JSON-RPC and startup smoke tests;
- Windows/Linux native validation;
- Linux race detection;
- security and release review.

## PowerShell 7.6 LTS patch contract

Compatibility requires PowerShell major version 7 and minor version 6. `ObservedPowerShellVersion` records the actual patch. `MinimumPowerShellVersion` is `null` unless a specific fix establishes and justifies a minimum patch. `ServicingTarget=LatestServicedPatchWithin7.6` is the maintenance target. Exact patch, path, or hash bindings are allowed only for historical evidence, bug reproduction, installer/download/SBOM/supply-chain provenance, or a documented minimum-patch fix; each exception must be explicitly classified.
