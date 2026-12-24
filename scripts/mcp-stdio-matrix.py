#!/usr/bin/env python3
"""Exercise the matrix-selected production revision/profile rows over STDIO."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time


ROOT = Path(__file__).resolve().parents[1]
MATRIX = ROOT / "docs" / "mcp-protocol-matrix.json"
SNAPSHOTS = ROOT / "cmd" / "server" / "testdata" / "mcp"
SERVER_INFO = "io.modelcontextprotocol/serverInfo"
PROTOCOL_VERSION = "io.modelcontextprotocol/protocolVersion"
CLIENT_CAPABILITIES = "io.modelcontextprotocol/clientCapabilities"


def unique_fields(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON field: {key}")
        result[key] = value
    return result


def read_json(raw):
    return json.loads(raw, object_pairs_hook=unique_fields)


def protocol_matrix():
    raw = MATRIX.read_bytes()
    matrix = read_json(raw)
    if matrix["schemaVersion"] != "flashgate-mcp-protocol-matrix/v2" or not matrix["revisions"]:
        raise ValueError("unsupported or empty MCP protocol matrix")
    rows = {}
    versions = set()
    for revision in matrix["revisions"]:
        version = revision["protocolVersion"]
        if (not re.fullmatch(r"\d{4}-\d{2}-\d{2}", version) or version in versions
                or revision["transports"] != ["stdio"] or revision["extensions"]
                or revision["opening"] not in {"initialize", "server/discover"}):
            raise ValueError("invalid or duplicate direct STDIO revision")
        versions.add(version)
        targets, profiles = revision["targets"], revision["effectiveProfiles"]
        if not targets or not profiles:
            raise ValueError("each revision requires a native target and effective profile")
        for target in targets:
            if set(target) != {"os", "arch"} or any(not re.fullmatch(r"[a-z0-9]+", v) for v in target.values()):
                raise ValueError("invalid matrix target")
            for profile in profiles:
                key = (f"{target['os']}-{target['arch']}", version, profile)
                if key in rows or not re.fullmatch(r"[a-z][a-z0-9-]*", profile):
                    raise ValueError("invalid or duplicate direct STDIO matrix row")
                rows[key] = revision["opening"]
    return hashlib.sha256(raw).hexdigest(), rows


def expected_cases(rows, target):
    cases = sorted((version, profile) for lane, version, profile in rows if lane == target)
    if not cases:
        raise ValueError(f"no direct STDIO matrix rows for {target}")
    return cases


def verify_cases(records, cases):
    if not isinstance(records, list):
        raise ValueError("missing MCP execution records")
    found = []
    for row in records:
        if (not isinstance(row, dict) or set(row) != {"revision", "profile", "transport", "duration_ms", "status"}
                or row["status"] != "PASS" or row["transport"] != "stdio"
                or type(row["duration_ms"]) is not int or row["duration_ms"] < 0):
            raise ValueError("invalid, incomplete or skipped MCP execution record")
        found.append((row["revision"], row["profile"]))
    if sorted(found) != sorted(cases):
        raise ValueError("MCP execution evidence has missing, extra or duplicate matrix rows")


def execution_context():
    return {
        "source_commit": os.environ.get("FLASHGATE_MCP_TEST_SOURCE") or os.environ.get("GITHUB_SHA"),
        "run_id": os.environ.get("GITHUB_RUN_ID"),
        "run_attempt": os.environ.get("GITHUB_RUN_ATTEMPT"),
        "archive_sha256": os.environ.get("FLASHGATE_MCP_TEST_ARCHIVE_SHA256"),
    }


def transcript(binary, config, opening, revision, fixture):
    modern = opening == "server/discover"
    meta = {"_meta": {PROTOCOL_VERSION: revision, CLIENT_CAPABILITIES: {}}} if modern else {}
    requests = []

    def request(method, params):
        requests.append({"jsonrpc": "2.0", "id": len(requests) + 1, "method": method, "params": params})

    def call(tool, path, **arguments):
        request("tools/call", {"name": tool, "arguments": {"root_id": "work", "path": path, **arguments}, **meta})

    entry = meta if modern else {"protocolVersion": revision, "capabilities": {},
                                 "clientInfo": {"name": "matrix-validation", "version": "1"}}
    request(opening, entry)
    if not modern:
        requests.append({"jsonrpc": "2.0", "method": "notifications/initialized"})
    request("tools/list", meta)
    request("tools/list", meta)
    call("read_file", (fixture / "read.txt").relative_to(ROOT).as_posix())
    call("write_file", (fixture / "write.txt").relative_to(ROOT).as_posix(), content="matrix-write")
    if modern:
        request("subscriptions/listen", meta)

    wire = "".join(json.dumps(message, separators=(",", ":")) + "\n" for message in requests).encode("utf-8")
    result = subprocess.run([str(binary), "--config", str(config)], input=wire, capture_output=True, timeout=30)
    if result.returncode or result.stderr:
        raise ValueError(f"{revision} STDIO process returned exit {result.returncode} or unexpected diagnostics")
    replies = [read_json(line) for line in result.stdout.splitlines()]
    expected_ids = [message["id"] for message in requests if "id" in message]
    envelopes = ({"jsonrpc", "id", "result"}, {"jsonrpc", "id", "error"})
    if (any(not isinstance(reply, dict) or set(reply) not in envelopes or reply["jsonrpc"] != "2.0"
            or type(reply["id"]) is not int for reply in replies)
            or [reply["id"] for reply in replies] != expected_ids):
        raise ValueError(f"{revision} emitted additional, missing or unordered JSON-RPC replies")
    return replies


def verify_transcript(replies, revision, profile, opening, fixture):
    snapshot = read_json((SNAPSHOTS / f"{revision}-{profile}.json").read_bytes())
    if (snapshot["revision"], snapshot["profile"]) != (revision, profile):
        raise ValueError("snapshot revision or profile differs from the selected matrix row")
    entry, catalog, repeated, read, write, *negatives = replies
    modern = opening == "server/discover"
    opening_result = entry.get("result", {})
    identity = opening_result.get("_meta", {}).get(SERVER_INFO, {}) if modern else opening_result.get("serverInfo", {})
    if (set(identity) != {"name", "version"} or identity["name"] != "flashgate"
            or not re.fullmatch(r"\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?", identity["version"])):
        raise ValueError(f"{revision}/{profile} has an invalid MCP server identity")
    expected_entry = snapshot["entry"]
    expected_catalog = snapshot["toolsList"]
    if modern:
        expected_entry["_meta"][SERVER_INFO] = identity
        expected_catalog["_meta"][SERVER_INFO] = identity
    else:
        expected_entry["serverInfo"] = identity
    for label, reply, expected in (("opening", entry, expected_entry), ("catalog", catalog, expected_catalog),
                                   ("repeated catalog", repeated, expected_catalog)):
        actual = reply.get("result", {})
        differences = sorted(key for key in actual.keys() | expected.keys() if actual.get(key) != expected.get(key))
        if differences:
            raise ValueError(f"{revision}/{profile} {label} differs in {', '.join(differences)}")
    read_result = read.get("result", {})
    if (read_result.get("isError") is not None or read_result.get("content") != [{"type": "text", "text": "matrix-read"}]
            or read_result.get("structuredContent") != {"size": len("matrix-read")}):
        raise ValueError(f"{revision}/{profile} did not read the intended fixture")
    write_file = fixture / "write.txt"
    if profile == "read":
        if write.get("error") != {"code": -32602, "message": "invalid params"} or write_file.exists():
            raise ValueError(f"{revision} read profile did not deny write without effect")
    elif profile == "write":
        write_result = write.get("result", {})
        if write_result.get("structuredContent", {}).get("written") is not True or write_file.read_bytes() != b"matrix-write":
            raise ValueError(f"{revision} write profile did not create the intended fixture")
    else:
        raise ValueError(f"no isolated filesystem fixture for effective profile {profile}")
    if modern:
        if len(negatives) != 1 or negatives[0].get("error", {}).get("code") != -32601:
            raise ValueError("modern STDIO enabled an unsupported method")
        successful_calls = (read_result, write["result"]) if profile == "write" else (read_result,)
        if any(value.get("resultType") != "complete" or value.get("_meta") != {SERVER_INFO: identity}
               or "ttlMs" in value or "cacheScope" in value for value in successful_calls):
            raise ValueError("modern tool invocation completion, identity or cache contract differs")


def verify_profile(binary, config, target, profile, output):
    matrix_sha, rows = protocol_matrix()
    cases = [case for case in expected_cases(rows, target) if case[1] == profile]
    if not cases:
        raise ValueError(f"no matrix rows for {target}/{profile}")
    binary, config = binary.resolve(strict=True), config.resolve(strict=True)
    records = []
    for revision, case_profile in cases:
        start = time.monotonic_ns()
        opening = rows[target, revision, case_profile]
        with tempfile.TemporaryDirectory(prefix="mcp-stdio-matrix-", dir=ROOT / "build") as directory:
            fixture = Path(directory)
            (fixture / "read.txt").write_bytes(b"matrix-read")
            replies = transcript(binary, config, opening, revision, fixture)
            verify_transcript(replies, revision, case_profile, opening, fixture)
        records.append({"revision": revision, "profile": case_profile, "transport": "stdio", "status": "PASS",
                        "duration_ms": (time.monotonic_ns() - start) // 1_000_000})
    verify_cases(records, cases)
    with output.open("x", encoding="utf-8") as stream:
        json.dump({"matrix_sha256": matrix_sha, "target": target, "context": execution_context(),
                   "cases": records}, stream, sort_keys=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--config", type=Path, required=True)
    parser.add_argument("--target", required=True)
    parser.add_argument("--profile", required=True)
    parser.add_argument("--output", type=Path, required=True)
    arg = parser.parse_args()
    verify_profile(arg.binary, arg.config, arg.target, arg.profile, arg.output)


if __name__ == "__main__":
    main()
