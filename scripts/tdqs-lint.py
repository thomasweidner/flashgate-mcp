"""Run the official offline TDQS lint on the MCP conformance catalogs."""

import argparse
from collections import Counter
import hashlib
from importlib.metadata import PackageNotFoundError, version
from io import StringIO
import json
from pathlib import Path
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[1]
SNAPSHOTS = ROOT / "cmd/server/testdata/mcp"
PROFILE_COUNTS = {"read": 5, "write": 10}
REVISIONS = ("2025-11-25", "2026-07-28")
TDQS_VERSION = "0.1.0"
SPEC_VERSION = "1.2"

# The BL-387 review accepted both heuristics as false positives for this
# exact write catalog and these costs. list_roots enumerates authorized roots.
# copy_path and move_path perform file operations with source and target paths.
REVIEWED_WRITE_SHA256 = "516c8eb9c8988d6f1fc377b1c8afbbac3b598f87bc9d023ef913aa4fe21f190d"
REVIEWED_SHADOWS = {("copy_path", "list_roots", 4, 0), ("move_path", "list_roots", 4, 0)}


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8")


def unique_members(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON member: {key}")
        result[key] = value
    return result


def invalid_constant(value):
    raise ValueError(f"invalid JSON constant: {value}")


def decode(contents):
    return json.loads(contents, object_pairs_hook=unique_members, parse_constant=invalid_constant)


def tool_names(tools):
    if not isinstance(tools, list) or any(
        not isinstance(tool, dict) or not isinstance(tool.get("name"), str) or not tool["name"]
        for tool in tools
    ):
        raise ValueError("invalid tool array")
    names = [tool["name"] for tool in tools]
    if len(set(names)) != len(names):
        raise ValueError("duplicate tool names")
    return names


def catalog(snapshot, revision, profile, check_schema):
    if snapshot["revision"] != revision or snapshot["profile"] != profile:
        raise ValueError("MCP snapshot identity differs")
    result = snapshot["toolsList"]
    keys = {"tools"}
    if revision == "2026-07-28":
        if result.get("resultType") != "complete":
            raise ValueError("tools/list must return a complete catalog")
        keys |= {"_meta", "cacheScope", "resultType", "ttlMs"}
    if set(result) != keys:
        raise ValueError("tools/list must be a complete, unpaginated projection")
    tools = result["tools"]
    names = tool_names(tools)
    if len(names) != PROFILE_COUNTS[profile]:
        raise ValueError(f"{profile}: incomplete catalog ({len(names)} tools)")
    if canonical(sorted(tools, key=lambda tool: tool["name"])) != canonical(snapshot["definitions"]):
        raise ValueError(f"{profile}: projection differs from registry definitions")
    for tool in tools:
        schema = tool["inputSchema"]
        if not isinstance(schema, dict) or schema.get("type") != "object":
            raise ValueError(f"{tool['name']}: input schema must describe an object")
        check_schema(schema)
        check_schema(tool["outputSchema"])
    return tools


def check_descriptions(schema, path):
    if not isinstance(schema, dict):
        return
    for name, child in schema.get("properties", {}).items():
        location = f"{path}.{name}"
        description = child.get("description") if isinstance(child, dict) else None
        if not isinstance(description, str) or not description.strip():
            raise ValueError(f"{location}: missing input parameter description")
    for key in ("properties", "patternProperties", "$defs", "definitions", "dependentSchemas"):
        for name, child in schema.get(key, {}).items():
            check_descriptions(child, f"{path}/{key}/{name}")
    for key in ("allOf", "anyOf", "oneOf", "prefixItems"):
        for index, child in enumerate(schema.get(key, [])):
            check_descriptions(child, f"{path}/{key}/{index}")
    for key in ("items", "contains", "additionalProperties", "unevaluatedProperties",
                "unevaluatedItems", "propertyNames", "not", "if", "then", "else"):
        if key in schema:
            check_descriptions(schema[key], f"{path}/{key}")


def load_catalogs(check_schema):
    catalogs = {}
    for profile in PROFILE_COUNTS:
        for revision in REVISIONS:
            path = SNAPSHOTS / f"{revision}-{profile}.json"
            try:
                tools = catalog(decode(path.read_bytes()), revision, profile, check_schema)
            except (KeyError, OSError, TypeError, ValueError) as error:
                raise ValueError(f"{path.name}: {error}") from error
            if profile in catalogs and canonical(catalogs[profile]) != canonical(tools):
                raise ValueError(f"{profile}: tool projections differ by MCP revision")
            catalogs[profile] = tools
    read = catalogs["read"]
    read_names = set(tool_names(read))
    if canonical(read) != canonical([tool for tool in catalogs["write"] if tool["name"] in read_names]):
        raise ValueError("read catalog is not the ordered read subset of the write catalog")
    return catalogs


def deny_network(attempts):
    def audit(event, _):
        if event.startswith("socket.") or event in {"subprocess.Popen", "os.system", "os.posix_spawn"}:
            attempts.append(event)
            raise RuntimeError(f"offline TDQS rejected {event}")
    sys.addaudithook(audit)


def require_version(lookup=version):
    try:
        installed = lookup("tdqs")
    except PackageNotFoundError as error:
        raise ValueError(f"install tdqs=={TDQS_VERSION} using the Windows wheel lock") from error
    if installed != TDQS_VERSION:
        raise ValueError(f"expected tdqs=={TDQS_VERSION}, found {installed}")


def verify_report(raw, model, profile, tools):
    report = model.model_validate(decode(raw), strict=True, extra="forbid")
    names = tool_names(tools)
    if (report.spec_version != SPEC_VERSION or report.server.name != f"flashgate-{profile}"
            or report.server.tool_count != len(names) or [tool.name for tool in report.tools] != names):
        raise ValueError("TDQS report identity or tool coverage differs from the projection")
    findings = [(f.tool, f.rule, f.severity, f.message) for f in report.findings]
    per_tool = [(f.tool, f.rule, f.severity, f.message) for tool in report.tools for f in tool.findings]
    if Counter(f for f in findings if f[0] is not None) != Counter(per_tool):
        raise ValueError("TDQS report finding inventories disagree")
    reviewed = set()
    if profile == "write" and hashlib.sha256(canonical(tools)).hexdigest() == REVIEWED_WRITE_SHA256:
        reviewed = {candidate.tool for candidate in report.shadow_candidates if (
            candidate.tool, candidate.cheaper_sibling, candidate.invocation_cost,
            candidate.cheaper_sibling_invocation_cost) in REVIEWED_SHADOWS}
    for tool in report.tools:
        if tool.flags or tool.context_signals.params_with_descriptions != tool.context_signals.param_count:
            raise ValueError(f"{tool.name}: TDQS flags or incomplete parameter coverage")
    count = 0
    for tool, rule, severity, message in findings:
        if severity == "warning" and rule == "shadow-candidate" and tool in reviewed:
            reviewed.remove(tool)
            count += 1
            continue
        if severity in {"error", "warning"} or rule == "undocumented-parameters":
            raise ValueError(f"{tool or profile}: {rule}: {message}")
    return count


def lint_profile(profile, tools, run, cli, model):
    projection = run / f"{profile}-definitions.json"
    projection.write_bytes(canonical(tools) + b"\n")
    native = run / f"{profile}-lint.json"
    stdout, stderr = StringIO(), StringIO()
    status = cli(argv=["lint", "--file", str(projection), "--server-name", f"flashgate-{profile}",
                       "--format", "json", "--fail-on", "error"], env={}, stdout=stdout, stderr=stderr)
    if stdout.getvalue():
        native.write_bytes(stdout.getvalue().encode("utf-8"))
    if status != 0:
        raise ValueError(f"TDQS CLI exited {status}: {stderr.getvalue().strip() or native.name}")
    count = verify_report(native.read_bytes(), model, profile, tools)
    for tool in tools:
        check_descriptions(tool["inputSchema"], tool["name"])
    print(f"{profile}: {len(tools)} tools, 100% parameter coverage, {count} reviewed heuristics ({native})")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work-root", required=True, type=Path, help="existing output directory outside source")
    work = parser.parse_args().work_root.resolve(strict=True)
    if not work.is_dir() or work == ROOT or ROOT in work.parents:
        raise ValueError("work root must be an existing directory outside source")
    require_version()
    attempts = []
    deny_network(attempts)
    from jsonschema import Draft202012Validator
    from jsonschema.exceptions import SchemaError
    from tdqs import SPEC_VERSION as reference_spec
    from tdqs.cli.run_cli import run_cli
    from tdqs.lint_report import LintReport

    if reference_spec != SPEC_VERSION:
        raise ValueError(f"expected TDQS specification {SPEC_VERSION}, found {reference_spec}")
    def check_schema(schema):
        try:
            Draft202012Validator.check_schema(schema)
        except SchemaError as error:
            raise ValueError(f"invalid tool schema: {error.message}") from error

    catalogs = load_catalogs(check_schema)
    run = Path(tempfile.mkdtemp(prefix="tdqs-", dir=work))
    failures = []
    for profile, tools in catalogs.items():
        try:
            lint_profile(profile, tools, run, run_cli, LintReport)
        except (OSError, ValueError) as error:
            failures.append(f"{profile}: {error}")
    if attempts:
        failures.append(f"offline TDQS rejected events: {', '.join(attempts)}")
    if failures:
        raise ValueError(f"TDQS failed ({run})\n" + "\n".join(failures))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ImportError, KeyError, OSError, RuntimeError, TypeError, ValueError) as error:
        print(f"TDQS: {error}", file=sys.stderr)
        sys.exit(1)
