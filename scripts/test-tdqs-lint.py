"""Regression cases for the FlashGate TDQS quality gate."""

import copy
import importlib.util
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from jsonschema import Draft202012Validator
from tdqs.cli.run_cli import run_cli
from tdqs.lint_report import LintReport


MODULE = Path(__file__).with_name("tdqs-lint.py")
SPEC = importlib.util.spec_from_file_location("flashgate_tdqs", MODULE)
lint = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(lint)


class GateTests(unittest.TestCase):
    def setUp(self):
        source = lint.SNAPSHOTS / "2025-11-25-read.json"
        self.snapshot = lint.decode(source.read_bytes())
        self.tools = self.snapshot["toolsList"]["tools"]

    def catalog(self):
        return lint.catalog(self.snapshot, "2025-11-25", "read", Draft202012Validator.check_schema)

    def test_missing_nested_parameter_description(self):
        inner = {"properties": {"inner": {"type": "string"}}}
        outer = {"description": "Outer", "type": "array", "items": inner}
        schema = {"properties": {"outer": outer}}
        with self.assertRaisesRegex(ValueError, "inner: missing"):
            lint.check_descriptions(schema, "tool")

    def test_missing_parameter_description(self):
        del self.tools[0]["inputSchema"]["properties"]["root_id"]["description"]
        with tempfile.TemporaryDirectory() as work:
            with self.assertRaisesRegex(ValueError, "incomplete parameter coverage"):
                lint.lint_profile("read", self.tools, Path(work), run_cli, LintReport)
            self.assertTrue((Path(work) / "read-lint.json").is_file())

    def test_invalid_projection(self):
        self.snapshot["toolsList"]["nextCursor"] = "page-2"
        with self.assertRaisesRegex(ValueError, "unpaginated"):
            self.catalog()
        del self.snapshot["toolsList"]["nextCursor"]
        self.tools[0]["description"] = "Different description."
        with self.assertRaisesRegex(ValueError, "projection differs"):
            self.catalog()
        with self.assertRaisesRegex(ValueError, "duplicate JSON member"):
            lint.decode(b'{"tools":[],"tools":[]}')

    def test_incomplete_catalog(self):
        self.tools.pop()
        with self.assertRaisesRegex(ValueError, "incomplete catalog"):
            self.catalog()

    def test_duplicate_tool_names(self):
        self.tools[-1]["name"] = self.tools[0]["name"]
        with self.assertRaisesRegex(ValueError, "duplicate tool names"):
            self.catalog()

    def test_wrong_version(self):
        with self.assertRaisesRegex(ValueError, "expected tdqs==0.1.0, found 9"):
            lint.require_version(lambda _: "9")

    def test_cli_blocking_finding_retains_native_report(self):
        self.tools[0]["description"] = ""
        with tempfile.TemporaryDirectory() as work:
            with self.assertRaisesRegex(ValueError, "TDQS CLI exited 1"):
                lint.lint_profile("read", self.tools, Path(work), run_cli, LintReport)
            report = lint.decode((Path(work) / "read-lint.json").read_bytes())
            self.assertTrue(any(finding["rule"] == "no-description" for finding in report["findings"]))

    def test_catalog_drift_invalidates_shadow_disposition(self):
        catalogs = lint.load_catalogs(Draft202012Validator.check_schema)
        tools = copy.deepcopy(catalogs["write"])
        tools[0]["description"] += " Page entries are bounded."
        with tempfile.TemporaryDirectory() as work:
            with self.assertRaisesRegex(ValueError, "shadow-candidate"):
                lint.lint_profile("write", tools, Path(work), run_cli, LintReport)

    def test_missing_toolchain(self):
        with tempfile.TemporaryDirectory() as work:
            result = subprocess.run([sys.executable, "-I", "-B", "-S", str(MODULE),
                                     "--work-root", work], capture_output=True, check=False, timeout=30)
        self.assertEqual(result.returncode, 1)
        self.assertIn(b"install tdqs==0.1.0", result.stderr)

    def test_unexpected_network_attempt_is_denied_before_dns(self):
        code = ("import runpy, socket; gate = runpy.run_path(" + repr(str(MODULE)) +
                "); events = []; gate['deny_network'](events); socket.getaddrinfo('localhost', 80)")
        result = subprocess.run([sys.executable, "-I", "-B", "-c", code],
                                capture_output=True, check=False, timeout=30)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"offline TDQS rejected socket.getaddrinfo", result.stderr)

    def test_invalid_or_incomplete_report(self):
        with self.assertRaises(ValueError):
            lint.verify_report(b'{"server":', LintReport, "read", self.tools)
        with tempfile.TemporaryDirectory() as work:
            lint.lint_profile("read", self.tools, Path(work), run_cli, LintReport)
            report = lint.decode((Path(work) / "read-lint.json").read_bytes())
        report["tools"].pop()
        with self.assertRaisesRegex(ValueError, "tool coverage differs"):
            lint.verify_report(lint.canonical(report), LintReport, "read", self.tools)


if __name__ == "__main__":
    unittest.main()
