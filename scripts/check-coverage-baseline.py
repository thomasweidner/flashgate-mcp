"""Verify exact native coverage against a reviewed, versioned baseline."""

import argparse
import hashlib
import json
import os
import re
import subprocess
from pathlib import Path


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


def run_producer(pwsh, platform, summary):
    if summary.name != "summary.json" or summary.parent.name != platform:
        raise ValueError("the coverage summary must use the native producer output layout")
    subprocess.run([
        pwsh, "-NoProfile", "-NonInteractive", "-File", "scripts/Test-GoCoverage.ps1",
        "-PlatformName", platform, "-MinimumCoverage", str(NATIVE_MINIMUM),
        "-MinimumPackageCoverage", str(PACKAGE_MINIMUM), "-OutputRoot", str(summary.parent.parent),
    ], check=True)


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
    args = parser.parse_args()
    failure = None
    try:
        revision = args.revision or git_output("rev-parse", "--verify", "HEAD").strip()
        baseline = baseline_lanes(read(args.baseline))
        previous = read(args.previous) if args.previous is not None else (
            previous_at(args.base_revision) if args.base_revision is not None else None
        )
        if previous is not None:
            require_no_reduction(baseline, baseline_lanes(previous))
        if args.pwsh is not None:
            run_producer(args.pwsh, args.platform, args.summary)
        summary, profile_counts = read_native_evidence(args.summary)
        covered, total = check_summary(summary, args.platform, baseline, revision, profile_counts)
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
