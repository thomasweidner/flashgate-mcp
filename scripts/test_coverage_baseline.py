"""Contracts for the native coverage regression consumer."""

import contextlib
import hashlib
import io
import json
import os
import runpy
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


COMPARATOR = Path(__file__).with_name("check-coverage-baseline.py").resolve()
GATE = runpy.run_path(str(COMPARATOR))
SERVER = GATE["MODULE"] + "/cmd/server"
FILESYSTEM = GATE["MODULE"] + "/internal/fs"
EMPTY = GATE["MODULE"] + "/internal/mcp/handlers"
REVISION = "a" * 40
SCOPE = {"coverage_scope": GATE["SCOPE"], "product_root": GATE["PRODUCT_ROOT"]}


class CoverageBaselineTests(unittest.TestCase):
    def setUp(self):
        parent = os.environ.get("FLASHGATE_WORK_ROOT")
        if not parent:
            raise RuntimeError("Explicit FLASHGATE_WORK_ROOT required")
        work = tempfile.TemporaryDirectory(dir=parent, prefix="coverage-baseline-")
        self.addCleanup(work.cleanup)
        self.directory = Path(work.name)
        self.summary = self.directory / "summary.json"
        self.baseline_path = self.directory / "baseline.json"
        self.step_summary = self.directory / "step.md"
        self.inventory = self.directory / "inventory-fixture" / "expected.out"
        self.inventory.parent.mkdir()
        self.profile = self.directory / "coverage.out"
        self.packages = self.directory / "product-packages.txt"
        self.packages.write_text(f"{SERVER}\n{FILESYSTEM}\n{EMPTY}\n", encoding="utf-8")
        self.lane = {"covered_statements": 195, "total_statements": 200,
                     "required_packages": [SERVER, FILESYSTEM], "coverage_profile_sha256": "1" * 64}
        self.baseline = {**SCOPE, "schema_version": 1, "source_manifest_sha256": "2" * 64,
                         "platforms": {platform: self.lane.copy() for platform in GATE["PLATFORMS"]}}
        self.baseline_path.write_text(json.dumps(self.baseline), encoding="utf-8")

    def write_measurement(self, *, extra_covered=True):
        # A repetition across packages contributes one block. Its positive hit
        # must still count even when the first row for that block was unexecuted.
        layout = [f"{SERVER}/main.go:1.1,1.3 90", f"{SERVER}/main.go:2.1,2.4 5",
                  f"{SERVER}/main.go:3.1,3.2 5", f"{FILESYSTEM}/scan.go:1.1,1.2 100"]
        expected = "mode: atomic\n" + "\n".join(f"{block} 0" for block in layout) + "\n"
        measured = "mode: atomic\n" + "\n".join(f"{block} {hit}" for block, hit in zip(
            layout, (0, int(extra_covered), 0, 1))) + f"\n{layout[0]} 1\n"
        self.inventory.write_bytes(expected.encode())
        self.profile.write_bytes(measured.encode())
        server = 95 if extra_covered else 90
        return {**SCOPE, "status": "PASS", "platform": "windows", "source_revision": REVISION,
                "native_build": {"goos": "windows", "goarch": "amd64"}, "product_package_count": 3,
                "covered_statements": server + 100, "total_statements": 200,
                "coverage_profile_sha256": hashlib.sha256(self.profile.read_bytes()).hexdigest(),
                "expected_profile_sha256": hashlib.sha256(self.inventory.read_bytes()).hexdigest(),
                "package_coverage": [self.row(SERVER, server, 100), self.row(FILESYSTEM, 100, 100),
                                     self.row(EMPTY, 0, 0, "not-applicable")]}

    @staticmethod
    def row(name, covered, total, status="measured"):
        return {"package": name, "covered_statements": covered, "total_statements": total,
                "data_status": status}

    def check(self, summary, revision=REVISION):
        self.summary.write_text(json.dumps(summary), encoding="utf-8")
        bound, counts = GATE["read_native_evidence"](self.summary)
        return GATE["check_summary"](bound, "windows", GATE["baseline_lanes"](self.baseline), revision, counts)

    def test_exact_profiles_and_empty_package(self):
        self.assertEqual(self.check(self.write_measurement()), (195, 200))

    def test_self_consistent_summary_cannot_override_profile_or_package(self):
        for server, fs in ((96, 100), (96, 99)):
            with self.subTest(server=server, fs=fs):
                summary = self.write_measurement()
                summary.update(covered_statements=server + fs)
                summary["package_coverage"][:2] = [self.row(SERVER, server, 100), self.row(FILESYSTEM, fs, 100)]
                with self.assertRaisesRegex(ValueError, "summary counts differ"):
                    self.check(summary)

    def test_profile_hash_missing_inventory_and_layout_are_independent_checks(self):
        summary = self.write_measurement()
        self.profile.write_bytes(self.profile.read_bytes().replace(b"1.1,1.3", b"1.1,1.4"))
        with self.assertRaisesRegex(ValueError, "coverage profile differs"):
            self.check(summary)
        summary["coverage_profile_sha256"] = hashlib.sha256(self.profile.read_bytes()).hexdigest()
        with self.assertRaisesRegex(ValueError, "layout differs"):
            self.check(summary)
        self.inventory.unlink()
        with self.assertRaisesRegex(ValueError, "native inventory profile is absent"):
            self.check(summary)

    def test_conflicting_repeated_block_counts_are_rejected(self):
        summary = self.write_measurement()
        raw = self.profile.read_bytes() + f"{SERVER}/main.go:1.1,1.3 91 0\n".encode()
        self.profile.write_bytes(raw)
        summary["coverage_profile_sha256"] = hashlib.sha256(raw).hexdigest()
        with self.assertRaisesRegex(ValueError, "inconsistent statement count"):
            self.check(summary)

    def test_missing_packages_failed_run_and_stale_revision(self):
        summary = self.write_measurement()
        with self.assertRaisesRegex(ValueError, "different revision"):
            self.check(summary, "b" * 40)
        with self.assertRaisesRegex(ValueError, "passing native"):
            self.check({**summary, "status": "FAIL"})
        with self.assertRaisesRegex(ValueError, "package coverage and inventory differ"):
            self.check({**summary, "package_coverage": summary["package_coverage"][:-1]})
        self.packages.write_text(f"{SERVER}\n{EMPTY}\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "package in the coverage profile"):
            self.check(summary)

    def test_exact_floors_and_baseline_non_reduction(self):
        GATE["require_floor"]((190, 200), (95, 100), "native")
        GATE["require_floor"]((90, 100), (90, 100), "package")
        with self.assertRaisesRegex(ValueError, "below"):
            GATE["require_floor"]((2374, 2500), (95, 100), "native")
        with self.assertRaisesRegex(ValueError, "below"):
            GATE["require_floor"]((89, 100), (90, 100), "package")
        current = GATE["baseline_lanes"](self.baseline)
        for counts, names in (((194, 200), {SERVER, FILESYSTEM}), ((195, 200), {SERVER})):
            lower = {**current, "linux": (counts, names)}
            with self.assertRaises(ValueError):
                GATE["require_no_reduction"](lower, current)

    def test_ci_reports_regression_verdict_after_successful_native_producer(self):
        argv = [sys.executable, "-B", str(COMPARATOR), "--platform", "windows", "--summary", str(self.summary),
                "--baseline", str(self.baseline_path), "--revision", REVISION]
        for extra_covered, status in ((False, "FAIL"), (True, "PASS")):
            with self.subTest(status=status):
                self.summary.write_text(json.dumps(self.write_measurement(extra_covered=extra_covered)), encoding="utf-8")
                self.step_summary.write_text("| Native producer status | PASS |\n", encoding="utf-8")
                result = subprocess.run(argv, env={**os.environ, "GITHUB_STEP_SUMMARY": str(self.step_summary)},
                                        capture_output=True, text=True, timeout=30, check=False)
                self.assertEqual(result.returncode, 0 if extra_covered else 1, result.stderr)
                self.assertEqual(self.step_summary.read_text(encoding="utf-8"),
                                 f"| Native producer status | PASS |\n\n**Coverage regression gate (windows): {status}**\n")

    def test_standalone_default_uses_checkout_revision(self):
        self.summary.write_text(json.dumps(self.write_measurement()), encoding="utf-8")
        argv = ["check-coverage-baseline.py", "--platform", "windows", "--summary", str(self.summary),
                "--baseline", str(self.baseline_path)]
        globals_ = GATE["main"].__globals__
        with (patch.object(sys, "argv", argv), patch.object(os, "environ", {}),
              patch.dict(globals_, {"git_output": lambda *args: "b" * 40 + "\n"})):
            with contextlib.redirect_stderr(io.StringIO()) as errors, self.assertRaises(SystemExit) as stopped:
                GATE["main"]()
        self.assertEqual(stopped.exception.code, 1)
        self.assertIn("different revision", errors.getvalue())
