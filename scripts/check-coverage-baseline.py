"""Verify exact native coverage against a reviewed, versioned baseline."""

import argparse
import hashlib
import json
import math
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

import coverage_validation as contract


PLATFORMS = ("windows", "linux")
SCOPE = "server-module-dependency-closure"
PRODUCT_ROOT = "./cmd/server"
MODULE = "github.com/thomasweidner/flashgate-mcp"
NATIVE_MINIMUM = 95
PACKAGE_MINIMUM = 90
BASELINE_PATH = "scripts/coverage-baseline.json"
BLOCK = re.compile(r"(.+/[^/]+\.go):([1-9][0-9]*)\.([1-9][0-9]*),([1-9][0-9]*)\.([1-9][0-9]*) ([0-9]+) ([0-9]+)")


def ratio(row, label, *, allow_empty=False):
    covered, total = row["covered_statements"], row["total_statements"]
    if (type(covered) is not int or type(total) is not int
            or not 0 <= covered <= total or (total == 0 and not allow_empty)):
        raise ValueError(f"{label}: invalid statement counts")
    return covered, total


def require_floor(counts, floor, label):
    covered, total = counts
    floor_covered, floor_total = floor
    if covered * floor_total < floor_covered * total:
        raise ValueError(f"{label}: {covered}/{total} is below {floor_covered}/{floor_total}")


def identity(value, length, label):
    if not isinstance(value, str) or re.fullmatch(rf"[0-9a-f]{{{length}}}", value) is None:
        raise ValueError(f"{label}: missing or invalid identity")


def equal_scope(document):
    if document["coverage_scope"] != SCOPE or document["product_root"] != PRODUCT_ROOT:
        raise ValueError("the coverage measurement scope differs")


def packages(values):
    if not isinstance(values, list) or not values:
        raise ValueError("the product package inventory is empty or invalid")
    names = set()
    for package in values:
        if not isinstance(package, str) or not (package == MODULE or package.startswith(MODULE + "/")):
            raise ValueError(f"foreign product package: {package!r}")
        if package in names:
            raise ValueError(f"duplicate product package: {package}")
        names.add(package)
    if MODULE + "/cmd/server" not in names:
        raise ValueError("the server package is absent from the coverage inventory")
    return names


def baseline_lanes(document):
    equal_scope(document)
    if type(document["schema_version"]) is not int or document["schema_version"] != 1:
        raise ValueError("unsupported coverage baseline version")
    identity(document["source_manifest_sha256"], 64, "accepted source manifest")
    lanes = document["platforms"]
    if set(lanes) != set(PLATFORMS):
        raise ValueError("both native baselines are required")
    result = {}
    for platform, row in lanes.items():
        counts = ratio(row, platform)
        require_floor(counts, (NATIVE_MINIMUM, 100), platform)
        identity(row["coverage_profile_sha256"], 64, f"{platform} accepted profile")
        result[platform] = (counts, packages(row["required_packages"]))
    return result


def require_no_reduction(candidate, accepted):
    for platform in PLATFORMS:
        current_counts, current_packages = candidate[platform]
        accepted_counts, accepted_packages = accepted[platform]
        require_floor(current_counts, accepted_counts, f"{platform} baseline change")
        if accepted_packages - current_packages:
            raise ValueError(f"{platform}: baseline change omits accepted product packages")


def check_summary(summary, platform, baseline, revision, profile_counts):
    equal_scope(summary)
    native = summary["native_build"]
    if (summary["status"] != "PASS" or summary["platform"] != platform
            or native["goos"] != platform or native["goarch"] != "amd64"):
        raise ValueError(f"{platform}: passing native AMD64 coverage is required")
    identity(revision, 40, "expected revision")
    if summary["source_revision"] != revision:
        raise ValueError(f"{platform}: measurement belongs to a different revision")
    identity(summary["coverage_profile_sha256"], 64, "test profile")
    identity(summary["expected_profile_sha256"], 64, "native inventory profile")
    inventory = set(profile_counts)
    if summary["product_package_count"] != len(inventory):
        raise ValueError(f"{platform}: product package count and inventory differ")
    accepted_counts, accepted_packages = baseline[platform]
    if accepted_packages - inventory:
        raise ValueError(f"{platform}: current measurement omits accepted product packages")
    rows = summary["package_coverage"]
    if packages([row["package"] for row in rows]) != inventory:
        raise ValueError(f"{platform}: package coverage and inventory differ")
    sum_covered, sum_total = 0, 0
    for row in rows:
        label = f"{platform}/{row['package']}"
        covered, total = ratio(row, label, allow_empty=True)
        if (covered, total) != profile_counts[row["package"]]:
            raise ValueError(f"{label}: summary counts differ from the coverage profile")
        if total:
            if row["data_status"] != "measured":
                raise ValueError(f"{label}: package statements have no valid measurement")
            require_floor((covered, total), (PACKAGE_MINIMUM, 100), label)
        elif row["data_status"] != "not-applicable" or row["package"] in accepted_packages:
            raise ValueError(f"{label}: empty package was not proved non-instrumentable")
        sum_covered += covered
        sum_total += total
    counts = ratio(summary, platform)
    if counts != (sum_covered, sum_total):
        raise ValueError(f"{platform}: native totals do not reconcile with the package rows")
    require_floor(counts, accepted_counts, platform)
    return counts


def unique_fields(pairs):
    fields = {}
    for key, value in pairs:
        if key in fields:
            raise ValueError(f"duplicate JSON field: {key}")
        fields[key] = value
    return fields


def read(path):
    return json.loads(path.read_text(encoding="utf-8-sig"), object_pairs_hook=unique_fields)


def profile_blocks(raw, inventory):
    lines = iter(raw.decode("utf-8-sig").splitlines())
    if next(lines, None) != "mode: atomic":
        raise ValueError("expected an atomic coverage profile header")
    blocks = {}
    for line in lines:
        match = BLOCK.fullmatch(line)
        if match is None:
            raise ValueError("unexpected coverage profile entry")
        source, *numbers = match.groups()
        start_line, start_column, end_line, end_column, statements, count = map(int, numbers)
        start, end = (start_line, start_column), (end_line, end_column)
        package = source.rsplit("/", 1)[0]
        if start > end or package not in inventory:
            raise ValueError("invalid block range or package in the coverage profile")
        key = source, start, end
        previous = blocks.get(key)
        if previous is not None and previous[0] != statements:
            raise ValueError("inconsistent statement count for a repeated coverage block")
        blocks[key] = (statements, count > 0 or bool(previous and previous[1]))
    if not any(statements for statements, _ in blocks.values()):
        raise ValueError("the coverage profile contains no product statements")
    return blocks


def read_native_evidence(path):
    summary = read(path)
    directory = path.parent
    inventory = packages((directory / "product-packages.txt").read_text(encoding="utf-8-sig").splitlines())
    raw = (directory / "coverage.out").read_bytes()
    if hashlib.sha256(raw).hexdigest() != summary["coverage_profile_sha256"]:
        raise ValueError("the coverage profile differs from the native summary")
    expected_hash = summary["expected_profile_sha256"]
    for profile in directory.glob("inventory-*/expected.out"):
        expected = profile.read_bytes()
        if hashlib.sha256(expected).hexdigest() == expected_hash:
            break
    else:
        raise ValueError("the bound native inventory profile is absent")
    measured = profile_blocks(raw, inventory)
    compiled = profile_blocks(expected, inventory)
    if ({key: value[0] for key, value in measured.items()}
            != {key: value[0] for key, value in compiled.items()}):
        raise ValueError("the measured coverage layout differs from the compiled native inventory")
    totals = {package: [0, 0] for package in inventory}
    for (source, _, _), (statements, hit) in measured.items():
        tally = totals[source.rsplit("/", 1)[0]]
        tally[0] += statements if hit else 0
        tally[1] += statements
    return summary, {package: tuple(totals[package]) for package in inventory}


def git_output(*args):
    return subprocess.check_output(["git", "--no-optional-locks", *args], encoding="utf-8")


def previous_at(revision):
    identity(revision, 40, "baseline base revision")
    if revision == "0" * 40:
        # A first push to a branch has no previous branch tip.
        return None
    entry = git_output("ls-tree", revision, "--", BASELINE_PATH).rstrip("\n")
    if not entry:
        return None
    match = re.fullmatch(r"100644 blob ([0-9a-f]{40})\tscripts/coverage-baseline\.json", entry)
    if match is None:
        raise ValueError("the previous baseline is not a bound regular Git blob")
    return json.loads(git_output("cat-file", "blob", match[1]), object_pairs_hook=unique_fields)


def run_producer(args, phase, settings):
    summary, platform = args.summary, args.platform
    if summary.name != "summary.json" or summary.parent.name != platform:
        raise ValueError("the coverage summary must use the native producer output layout")
    directory = summary.parent
    package_seconds = settings[contract.PACKAGE_SECONDS]
    if phase == "measure":
        inputs = contract.measurement_inputs(directory, args.pwsh)
    proof_args = ["-MeasurementSHA256", args.measurement_sha256] if phase == "report" else []
    subprocess.run([
        args.pwsh, "-NoProfile", "-NonInteractive", "-File", str(Path(__file__).with_name("Test-GoCoverage.ps1")),
        "-PlatformName", platform, "-MinimumCoverage", str(args.minimum_coverage),
        "-MinimumPackageCoverage", str(args.minimum_package_coverage), "-OutputRoot", str(directory.parent),
        "-Phase", phase.title(), "-PackageTimeoutSeconds", str(package_seconds), "-ProofPython", sys.executable,
        *proof_args,
    ], check=True, env=contract.coverage_environment(os.environ))
    if phase == "report":
        return
    product = contract.package_inventory(directory / "product-packages.txt")
    profile_blocks((directory / "coverage.out").read_bytes(), product)
    if contract.measurement_inputs(directory, args.pwsh) != inputs:
        raise ValueError("native coverage inputs changed during measurement")
    receipt = contract.measurement_record(directory, platform, package_seconds, inputs, produce=True)
    print("Coverage measurement SHA-256: " + receipt["measurement_sha256"])


def run_bounded_phases(args, settings):
    # Hosted CI and the direct PowerShell entry point use the same process-tree
    # owner and commands as the local candidate. Only local runs retain a
    # digest-anchored candidate checkpoint.
    from validation import Hold, run_process, safe_directory, successful_result

    directory = args.summary.parent
    directory.mkdir(parents=True, exist_ok=True)
    safe_directory(directory)
    for name in (*contract.MEASUREMENT_FILES, contract.MEASUREMENT_RECORD,
                 "summary.json", "coverage.txt", "coverage.html"):
        (directory / name).unlink(missing_ok=True)
    with tempfile.TemporaryDirectory(prefix="coverage-process-", dir=directory) as work:
        work = Path(work)
        common = [sys.executable, "-B", str(Path(__file__).resolve()), "--pwsh", args.pwsh,
                  "--platform", args.platform, "--summary", str(args.summary), "--baseline", str(args.baseline),
                  *contract.budget_arguments(settings)]
        for option in ("previous", "base_revision", "revision"):
            if (value := getattr(args, option)) is not None:
                common.extend(("--" + option.replace("_", "-"), str(value)))
        if args.producer_only:
            common.extend(("--producer-only", "--minimum-coverage", str(args.minimum_coverage),
                           "--minimum-package-coverage", str(args.minimum_package_coverage)))
        reporting_input = []
        for phase, budget in (("measure", contract.MEASUREMENT_SECONDS), ("report", contract.REPORT_SECONDS)):
            try:
                result = run_process(Path.cwd(), work, phase, [*common, "--phase", phase, *reporting_input],
                                     contract.coverage_environment(os.environ), timeout=settings[budget])
            except Hold as error:
                raise ValueError(str(error)) from error
            for suffix, stream in (("stdout", sys.stdout), ("stderr", sys.stderr)):
                stream.write((work / f"{phase}.{suffix}").read_text(encoding="utf-8", errors="replace"))
            if not successful_result(result):
                raise ValueError(f"coverage {phase} failed ({result['failure_reason']}, exit {result['exit_code']})")
            if phase == "measure":
                transcript = (work / "measure.stdout").read_text(encoding="utf-8").splitlines()
                match = re.fullmatch(r"Coverage measurement SHA-256: ([0-9a-f]{64})", transcript[-1] if transcript else "")
                if match is None:
                    raise ValueError("the completed measuring process did not emit a measurement identity")
                reporting_input = ["--measurement-sha256", match[1]]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, default=Path(BASELINE_PATH))
    previous_source = parser.add_mutually_exclusive_group()
    previous_source.add_argument("--previous", type=Path)
    previous_source.add_argument("--base-revision")
    parser.add_argument("--summary", required=True, type=Path)
    parser.add_argument("--platform", required=True, choices=PLATFORMS)
    parser.add_argument("--revision")
    parser.add_argument("--pwsh", help="Run the native coverage producer before checking its artifacts")
    parser.add_argument("--measurement-sha256", help="Retained measurement SHA-256 for an existing report or report-only execution")
    parser.add_argument("--phase", choices=("all", "measure", "report"), default="all", help=argparse.SUPPRESS)
    parser.add_argument("--producer-only", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--minimum-coverage", type=float, default=NATIVE_MINIMUM, help=argparse.SUPPRESS)
    parser.add_argument("--minimum-package-coverage", type=float, default=PACKAGE_MINIMUM, help=argparse.SUPPRESS)
    contract.add_budget_arguments(parser)
    args = parser.parse_args()
    failure = None
    try:
        settings = contract.selected_budgets(args)
        if (not args.pwsh and (args.phase != "all" or args.producer_only)
                or any(not math.isfinite(value) or not 0 <= value <= 100
                       for value in (args.minimum_coverage, args.minimum_package_coverage))
                or not args.producer_only and
                (args.minimum_coverage, args.minimum_package_coverage) != (NATIVE_MINIMUM, PACKAGE_MINIMUM)):
            raise ValueError("invalid native coverage producer parameters")
        args.summary = args.summary.absolute()
        if (args.phase == "report" or not args.pwsh) and not re.fullmatch(r"[0-9a-f]{64}", args.measurement_sha256 or ""):
            raise ValueError("native reporting requires the retained measurement SHA-256")
        if args.pwsh:
            if args.summary.name != "summary.json" or args.summary.parent.name != args.platform:
                raise ValueError("the coverage summary must use the native producer output layout")
            if args.phase == "all":
                run_bounded_phases(args, settings)
                return
            run_producer(args, args.phase, settings)
            if args.phase == "measure" or args.producer_only:
                return
        revision = args.revision or git_output("rev-parse", "--verify", "HEAD").strip()
        baseline = baseline_lanes(read(args.baseline))
        previous = read(args.previous) if args.previous is not None else (
            previous_at(args.base_revision) if args.base_revision is not None else None
        )
        if previous is not None:
            require_no_reduction(baseline, baseline_lanes(previous))
        summary, profile_counts = read_native_evidence(args.summary)
        covered, total = check_summary(summary, args.platform, baseline, revision, profile_counts)
        receipt = contract.verify_measurement(args.summary.parent, args.platform, args.pwsh or "pwsh", args.measurement_sha256)
        if any(summary.get(name) != value for name, value in receipt.items()):
            raise ValueError("coverage summary is detached from its original native measurement")
    except (OSError, KeyError, TypeError, ValueError, subprocess.CalledProcessError) as error:
        failure = error
    if step_summary := os.environ.get("GITHUB_STEP_SUMMARY"):
        status = "FAIL" if failure is not None else "PASS"
        with Path(step_summary).open("a", encoding="utf-8", newline="\n") as output:
            output.write(f"\n**Coverage regression gate ({args.platform}): {status}**\n")
    if failure is not None:
        parser.exit(1, f"Coverage baseline check failed: {failure}\n")
    print(f"{args.platform}: {covered}/{total} passes the accepted native baseline")


if __name__ == "__main__":
    main()
