#!/usr/bin/env python3
"""Shared hosted platform selection and execution evidence."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import zipfile


PLATFORMS = {
    "windows-amd64": ("windows-latest", "x64", "zip", 65),
    "windows-arm64": ("windows-11-arm", "arm64", "zip", 65),
    "linux-amd64": ("ubuntu-latest", "x64", "tar.gz", 40),
    "linux-arm64": ("ubuntu-24.04-arm", "arm64", "tar.gz", 40),
}
CI_GROUPS = ("regression", "native-directory", "race")
ARCHIVE_CHECKS = (
    "archive-metadata", "cli-version", "cli-version-verbose", "cli-help",
    "mcp-stdio", "mcp-stdio-read-only",
)
MCP_VALIDATION = runpy.run_path(str(Path(__file__).with_name("mcp-stdio-matrix.py")))
WORKFLOW_POLICY = ".github/workflow-policy.json"


def native_protocol_matrix():
    digest, rows = MCP_VALIDATION["protocol_matrix"]()
    if {lane for lane, _, _ in rows} != PLATFORMS.keys():
        raise ValueError("native runner selection differs from the direct STDIO matrix target set")
    return digest, rows


def mcp_identity(target):
    digest, rows = native_protocol_matrix()
    return digest, MCP_VALIDATION["expected_cases"](rows, target)


def mcp_context(source_commit, archive_sha256=None):
    return {"source_commit": source_commit, "run_id": os.environ["GITHUB_RUN_ID"],
            "run_attempt": os.environ["GITHUB_RUN_ATTEMPT"], "archive_sha256": archive_sha256}


def mcp_execution(root, target, context):
    digest, expected = mcp_identity(target)
    records = []
    profiles = {profile for _, profile in expected}
    if {path.name for path in root.glob("mcp-stdio-*.json")} != {f"mcp-stdio-{profile}.json" for profile in profiles}:
        raise ValueError(f"{target}: native STDIO evidence does not cover the exact profile set")
    for profile in sorted(profiles):
        evidence = MCP_VALIDATION["read_json"]((root / f"mcp-stdio-{profile}.json").read_bytes())
        if (set(evidence) != {"matrix_sha256", "target", "context", "cases"}
                or (evidence["matrix_sha256"], evidence["target"], evidence["context"]) != (digest, target, context)):
            raise ValueError(f"{target}/{profile}: protocol matrix, target or execution binding differs")
        MCP_VALIDATION["verify_cases"](evidence["cases"], [case for case in expected if case[1] == profile])
        records.extend(evidence["cases"])
    return {"matrix_sha256": digest, "target": target, "context": context, "cases": records}


def verify_mcp_execution(evidence, target, context):
    digest, expected = mcp_identity(target)
    if set(evidence) != {"matrix_sha256", "target", "context", "cases"} or evidence["target"] != target:
        raise ValueError(f"{target}: MCP evidence fields or native target differ")
    if evidence["matrix_sha256"] != digest:
        raise ValueError(f"{target}: MCP protocol matrix identity differs")
    if evidence["context"] != context:
        raise ValueError(f"{target}: MCP execution binding differs")
    MCP_VALIDATION["verify_cases"](evidence["cases"], expected)


def matrix(group):
    native_protocol_matrix()
    rows = []
    for target, (runner, public_arch, extension, timeout) in PLATFORMS.items():
        platform, goarch = target.split("-")
        if group in ("race", "linux") and platform != "linux":
            continue
        if group == "windows" and platform != "windows":
            continue
        rows.append({
            "target": target,
            "runner": runner,
            "platform": platform,
            "goarch": goarch,
            "public_arch": public_arch,
            "archive_extension": extension,
            "native_directory_timeout_minutes": timeout,
        })
    return {"include": rows}


def run_output(*args):
    return subprocess.check_output(args, text=True, timeout=30).strip()


def pinned_go_version(module):
    lines = (line.partition("//")[0].split() for line in module.splitlines())
    directives = [parts[1:] for parts in lines if parts[:1] == ["go"]]
    if (len(directives) != 1 or len(directives[0]) != 1
            or not re.fullmatch(r"[1-9][0-9]*(?:\.(?:0|[1-9][0-9]*)){2}", directives[0][0])):
        raise ValueError("go.mod must pin a single exact Go patch version")
    return f"go{directives[0][0]}"


def powershell_package(target, policy):
    platform, goarch = target.split("-")
    _, public_arch, extension, _ = PLATFORMS[target]
    key = f"POWERSHELL_{platform.upper()}" + ("_ARM64" if goarch == "arm64" else "")
    env = policy["CIEnvironment"]
    uri, digest = env[key + "_URI"], env[key + "_SHA256"].lower()
    publisher = "https://github.com/PowerShell/PowerShell/releases/download/"
    filename = "PowerShell-{version}-win-" if platform == "windows" else "powershell-{version}-linux-"
    match = re.fullmatch(re.escape(publisher) + r"v(7\.6\.(?:0|[1-9][0-9]*))/([^/]+)", uri)
    if (match is None or not re.fullmatch(r"[0-9a-f]{64}", digest)
            or match[2] != filename.format(version=match[1]) + f"{public_arch}.{extension}"):
        raise ValueError(f"{target}: PowerShell package does not match the reviewed platform")
    return {"uri": uri, "sha256": digest, "version": match[1]}


def powershell_identity(target, policy):
    package = powershell_package(target, policy)
    arch = PLATFORMS[target][1]
    return {"version": package["version"], "host_architecture": arch,
            "process_architecture": arch, "package_sha256": package["sha256"]}


def checked_powershell(target):
    policy = MCP_VALIDATION["read_json"](Path(WORKFLOW_POLICY).read_bytes())
    expected = powershell_identity(target, policy)
    executable = Path(os.environ["FLASHGATE_NATIVE_PWSH_PATH"]).resolve(strict=True)
    selected = shutil.which("pwsh")
    if (selected is None or Path(selected).resolve(strict=True) != executable or
            os.environ["FLASHGATE_NATIVE_PWSH_SHA256"] != expected["package_sha256"]):
        raise ValueError(f"{target}: PowerShell path or verified package binding differs")
    version, host, process = run_output(str(executable), "-NoProfile", "-NonInteractive", "-Command",
        "$r = [System.Runtime.InteropServices.RuntimeInformation]; "
        '"$($PSVersionTable.PSVersion) $($r::OSArchitecture) $($r::ProcessArchitecture)"').lower().split()
    if (version, host, process) != (expected["version"], expected["host_architecture"], expected["process_architecture"]):
        raise ValueError(f"{target}: PowerShell version, host or process architecture differs")
    return expected


def require_native(target):
    platform, goarch = target.split("-")
    _, public_arch, _, _ = PLATFORMS[target]
    if os.environ.get("RUNNER_OS", "").lower() != platform:
        raise ValueError(f"{target}: hosted runner OS mismatch")
    if os.environ.get("RUNNER_ARCH", "").lower() != public_arch:
        raise ValueError(f"{target}: hosted runner architecture mismatch")

    if platform == "windows":
        host, process = run_output(
            "pwsh", "-NoProfile", "-NonInteractive", "-Command",
            "$r = [System.Runtime.InteropServices.RuntimeInformation]; "
            '"$($r::OSArchitecture) $($r::ProcessArchitecture)"',
        ).lower().split()
        if host != public_arch or process != public_arch:
            raise ValueError(f"{target}: Windows host or PowerShell is not native")
    elif os.uname().sysname != "Linux" or os.uname().machine != {
        "amd64": "x86_64", "arm64": "aarch64",
    }[goarch]:
        raise ValueError(f"{target}: Linux kernel architecture mismatch")

    go = json.loads(run_output(
        "go", "env", "-json", "GOHOSTOS", "GOHOSTARCH", "GOOS", "GOARCH", "GOVERSION",
    ))
    if (go["GOHOSTOS"], go["GOHOSTARCH"], go["GOOS"], go["GOARCH"]) != (
        platform, goarch, platform, goarch,
    ):
        raise ValueError(f"{target}: Go host or target architecture mismatch")
    pinned = pinned_go_version(Path("go.mod").read_text(encoding="utf-8"))
    if go["GOVERSION"] != pinned:
        raise ValueError(f"{target}: unexpected Go version {go['GOVERSION']}")
    return go


def sha256(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def archive_identity(target):
    platform, goarch = target.split("-")
    runner, public_arch, extension, _ = PLATFORMS[target]
    version = os.environ["NATIVE_VERSION"]
    commit = os.environ["NATIVE_COMMIT"]
    source_time = os.environ["NATIVE_SOURCE_TIME"]
    if (not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+[-+.A-Za-z0-9]*", version)
            or not re.fullmatch(r"[0-9a-f]{40}", commit)
            or not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", source_time)):
        raise ValueError("invalid native archive source identity")
    return {
        "version": version,
        "source_commit": commit,
        "source_time": source_time,
        "kind": os.environ["NATIVE_KIND"],
        "runner": runner,
        "target_platform": platform,
        "target_architecture": goarch,
        "public_architecture": public_arch,
        "archive": f"flashgate-mcp_{version}_{platform}_{public_arch}.{extension}",
        **ci_identity(),
    }


def verify_archive(target, bundle, output):
    started = time.monotonic_ns()
    identity = archive_identity(target)
    if run_output("git", "rev-parse", "HEAD") != identity["source_commit"]:
        raise ValueError("native archive checks require the exact verified source")
    go = require_native(target)
    powershell = checked_powershell(target)
    archive = (bundle / identity["archive"]).resolve(strict=True)
    checksum = archive.with_name(archive.name + ".sha256")
    with tempfile.TemporaryDirectory(prefix="native-mcp-", dir=os.environ["RUNNER_TEMP"]) as folder:
        scratch = Path(folder)
        original = scratch / archive.name
        shutil.copyfile(archive, original)
        shutil.copyfile(checksum, scratch / checksum.name)
        digest = sha256(original)
        mcp = execute_archive_checks(identity, original, scratch, digest)
        if sha256(original) != digest:
            raise ValueError("archive changed during native verification")

    record = {
        **identity,
        "host_platform": go["GOHOSTOS"],
        "host_architecture": go["GOHOSTARCH"],
        "go_version": go["GOVERSION"],
        "powershell": powershell,
        "archive_sha256": digest,
        "validation": "native-release-artifact",
        "checks": dict.fromkeys(ARCHIVE_CHECKS, "PASS"),
        "duration_ms": (time.monotonic_ns() - started) // 1_000_000,
        "mcp": mcp,
    }
    with output.open("x", encoding="utf-8") as file:
        json.dump(record, file, sort_keys=True)


def execute_archive_checks(identity, archive, scratch, digest):
    checksum = archive.with_name(archive.name + ".sha256")
    platform = identity["target_platform"]
    arch = identity["target_architecture"]
    public_arch = identity["public_architecture"]
    version = identity["version"]
    commit = identity["source_commit"]
    source_time = identity["source_time"]
    if platform == "windows":
        pwsh = ["pwsh", "-NoProfile", "-NonInteractive", "-File"]
        verifier = [*pwsh, "scripts/Test-ReleaseArtifact.ps1",
                    "-WorkingPath", os.environ["RUNNER_TEMP"],
                    "-ArchivePath", str(archive), "-ChecksumPath", str(checksum),
                    "-ExpectedVersion", version, "-ExpectedPublicArch", public_arch,
                    "-ExpectedGOARCH", arch, "-ExpectedPlatform", platform,
                    "-ExpectedCommit", commit, "-ExpectedSourceTime", source_time,
                    "-ExpectedModified", "false", "-ExpectedCopyrightYear", source_time[:4],
                    "-RequireNativeExecution"]
    else:
        verifier = ["bash", "scripts/test-release-artifact.sh",
                    "--archive", str(archive), "--checksum", str(checksum),
                    "--expected-version", version, "--expected-public-arch", public_arch,
                    "--expected-goarch", arch, "--expected-commit", commit,
                    "--expected-source-time", source_time, "--expected-modified", "false",
                    "--require-native"]
    subprocess.run(verifier, check=True, timeout=300)

    # The existing verifier has checked the exact archive inventory before any
    # executable is copied. Write only the one named member into owned scratch.
    basename = f"flashgate-mcp_{version}_{platform}_{public_arch}"
    binary_name = "flashgate-mcp.exe" if platform == "windows" else "flashgate-mcp"
    member = f"{basename}/{binary_name}"
    binary = scratch / binary_name
    with binary.open("xb") as file:
        if platform == "windows":
            with zipfile.ZipFile(archive) as package, package.open(member) as stream:
                shutil.copyfileobj(stream, file)
        else:
            with tarfile.open(archive, "r:gz") as package:
                entry = package.getmember(member)
                if not entry.isfile():
                    raise ValueError("packaged executable is not a regular file")
                with package.extractfile(entry) as stream:
                    shutil.copyfileobj(stream, file)
    if platform == "windows":
        harness = [*pwsh, "scripts/smoke-jsonrpc.ps1", "-BinaryPath", str(binary)]
        read_only = "-ReadOnly"
    else:
        binary.chmod(0o700)
        harness = ["bash", "scripts/smoke-jsonrpc.sh"]
        read_only = "--read-only"
    target = f"{platform}-{arch}"
    for profile in sorted({profile for _, profile in mcp_identity(target)[1]}):
        if profile not in {"read", "write"}:
            raise ValueError(f"no native archive smoke fixture for {profile}")
        arguments = [*harness, read_only] if profile == "read" else harness
        env = dict(os.environ, FLASHGATE_SMOKE_BINARY=str(binary), FLASHGATE_MCP_TEST_TARGET=target,
                   FLASHGATE_MCP_TEST_SOURCE=commit, FLASHGATE_MCP_TEST_ARCHIVE_SHA256=digest,
                   FLASHGATE_MCP_TEST_OUTPUT=str(scratch / f"mcp-stdio-{profile}.json"))
        subprocess.run(arguments, env=env, check=True, timeout=120)
    return mcp_execution(scratch, target, mcp_context(commit, digest))


def verify_archive_records(root, archives):
    attempt = ci_identity()["GITHUB_RUN_ATTEMPT"]
    expected = {f"native-archive-{target}-{attempt}": target for target in PLATFORMS}
    if {entry.name for entry in root.iterdir()} != expected.keys():
        raise ValueError("native archive evidence does not cover the exact required lane set")
    identities = {target: archive_identity(target) for target in PLATFORMS}
    archive_names = {identity["archive"] for identity in identities.values()}
    original_names = {entry.name for entry in archives.iterdir() if entry.name.endswith((".zip", ".tar.gz"))}
    if original_names != archive_names:
        raise ValueError("native archive matrix does not cover the exact original archive inventory")

    commit = os.environ["NATIVE_COMMIT"]
    if run_output("git", "rev-parse", "HEAD") != commit:
        raise ValueError("checked out source differs from the native archive commit")
    go_version = pinned_go_version(run_output("git", "show", f"{commit}:go.mod"))
    if run_output("go", "env", "GOVERSION") != go_version:
        raise ValueError("archive aggregate Go version differs from the verified source pin")
    policy = MCP_VALIDATION["read_json"](run_output("git", "show", f"{commit}:{WORKFLOW_POLICY}").encode())

    for name, target in expected.items():
        identity = identities[target]
        record = MCP_VALIDATION["read_json"]((root / name / "native-archive.json").read_bytes())
        mcp = record.pop("mcp")
        duration = record.pop("duration_ms")
        if type(duration) is not int or duration < 0:
            raise ValueError(f"{target}: missing native archive duration")
        archive = archives / identity["archive"]
        required = {
            **identity,
            "host_platform": identity["target_platform"],
            "host_architecture": identity["target_architecture"],
            "go_version": go_version,
            "powershell": powershell_identity(target, policy),
            "archive_sha256": sha256(archive),
            "validation": "native-release-artifact",
            "checks": dict.fromkeys(ARCHIVE_CHECKS, "PASS"),
        }
        if record != required:
            raise ValueError(f"{target}: native test, toolchain, source or archive identity differs")
        verify_mcp_execution(mcp, target, mcp_context(identity["source_commit"], record["archive_sha256"]))


def ci_identity():
    return {key: os.environ[key] for key in ("GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "GITHUB_SHA")}


def ci_checks(group, target):
    if group == "regression":
        platform, _ = target.split("-")
        return ("coverage", "conformance", "validation_runner", "build",
                f"{platform}_smoke", f"{platform}_smoke_read",
                f"{platform}_smoke_negative", f"{platform}_startup_negative")
    return ("directory_acceptance",) if group == "native-directory" else ("go_race",)


def record_ci(group, target, output):
    if target not in {lane["target"] for lane in matrix(group)["include"]}:
        raise ValueError(f"unexpected {group} target {target}")
    evidence = {"group": group, "target": target, "status": "PASS", **ci_identity()}
    if run_output("git", "rev-parse", "HEAD") != evidence["GITHUB_SHA"]:
        raise ValueError("checked out source differs from the CI commit")
    evidence["go"] = require_native(target)
    steps = json.loads(os.environ["NATIVE_CHECK_RESULTS"])
    evidence["checks"] = {}
    for check in ci_checks(group, target):
        if any(steps.get(check, {}).get(key) != "success" for key in ("outcome", "conclusion")):
            raise ValueError(f"{target}: required check {check} did not pass")
        evidence["checks"][check] = "PASS"
    evidence["powershell"] = checked_powershell(target)
    evidence["runner_os"] = os.environ["RUNNER_OS"].lower()
    evidence["runner_arch"] = os.environ["RUNNER_ARCH"].lower()
    evidence["runner"] = PLATFORMS[target][0]
    if group == "regression":
        evidence["mcp"] = mcp_execution(output.parent, target, mcp_context(evidence["GITHUB_SHA"]))
    with output.open("x", encoding="utf-8") as file:
        json.dump(evidence, file, sort_keys=True)


def verify_ci(root):
    identity = ci_identity()
    commit = identity["GITHUB_SHA"]
    if run_output("git", "rev-parse", "HEAD") != commit:
        raise ValueError("checked out source differs from the CI commit")
    go_version = pinned_go_version(run_output("git", "show", f"{commit}:go.mod"))
    policy = MCP_VALIDATION["read_json"](run_output("git", "show", f"{commit}:{WORKFLOW_POLICY}").encode())
    expected = {
        f"native-ci-{group}-{lane['target']}-{identity['GITHUB_RUN_ATTEMPT']}":
            (group, lane["target"])
        for group in CI_GROUPS for lane in matrix(group)["include"]
    }
    if {entry.name for entry in root.iterdir()} != expected.keys():
        raise ValueError("native CI evidence does not cover the exact required lane set")
    for name, (group, target) in expected.items():
        record = MCP_VALIDATION["read_json"]((root / name / "native-ci.json").read_bytes())
        if group == "regression":
            verify_mcp_execution(record.pop("mcp"), target, mcp_context(commit))
        platform, arch = target.split("-")
        required = {
            "group": group, "target": target, "status": "PASS", **identity,
            "runner": PLATFORMS[target][0],
            "runner_os": platform, "runner_arch": PLATFORMS[target][1],
            "go": {"GOHOSTOS": platform, "GOHOSTARCH": arch, "GOOS": platform,
                   "GOARCH": arch, "GOVERSION": go_version},
            "powershell": powershell_identity(target, policy),
            "checks": dict.fromkeys(ci_checks(group, target), "PASS"),
        }
        if record != required:
            raise ValueError(f"invalid execution evidence for {group} {target}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    selection = commands.add_parser("matrix")
    selection.add_argument("group", choices=("all", "windows", "linux", *CI_GROUPS))
    host = commands.add_parser("host")
    host.add_argument("target", choices=PLATFORMS)
    package = commands.add_parser("powershell-package")
    package.add_argument("target", choices=PLATFORMS)
    record = commands.add_parser("ci-record")
    record.add_argument("group", choices=CI_GROUPS)
    record.add_argument("target", choices=PLATFORMS)
    record.add_argument("output", type=Path)
    verifier = commands.add_parser("ci-verify")
    verifier.add_argument("root", type=Path)
    archive = commands.add_parser("archive")
    archive.add_argument("target", choices=PLATFORMS)
    archive.add_argument("bundle", type=Path)
    archive.add_argument("output", type=Path)
    archive_records = commands.add_parser("archive-verify")
    archive_records.add_argument("root", type=Path)
    archive_records.add_argument("archives", type=Path)
    args = parser.parse_args()
    if args.command == "matrix":
        print(json.dumps(matrix(args.group), separators=(",", ":")))
    elif args.command == "host":
        print(json.dumps({"go": require_native(args.target), "powershell": checked_powershell(args.target)}, sort_keys=True))
    elif args.command == "powershell-package":
        platform, _ = args.target.split("-")
        if (os.environ["RUNNER_OS"].lower(), os.environ["RUNNER_ARCH"].lower()) != (platform, PLATFORMS[args.target][1]):
            raise ValueError(f"{args.target}: PowerShell package target differs from the runner")
        policy = MCP_VALIDATION["read_json"](Path(WORKFLOW_POLICY).read_bytes())
        with Path(os.environ["GITHUB_OUTPUT"]).open("a", encoding="utf-8") as file:
            for name, value in powershell_package(args.target, policy).items():
                print(f"{name}={value}", file=file)
    elif args.command == "ci-record":
        record_ci(args.group, args.target, args.output)
    elif args.command == "ci-verify":
        verify_ci(args.root)
    elif args.command == "archive":
        verify_archive(args.target, args.bundle, args.output)
    else:
        verify_archive_records(args.root, args.archives)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        sys.exit(f"Native platform validation failed: {error}")
