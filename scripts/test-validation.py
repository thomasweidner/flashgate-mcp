#!/usr/bin/env python3
"""Focused negative contracts for the project validation entry point."""
import contextlib
import copy
import hashlib
import importlib.util
import json
import io
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

from test_coverage_baseline import CoverageBaselineTests

spec = importlib.util.spec_from_file_location('validation', Path(__file__).with_name('validation.py'))
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)


class NativePlatformEvidenceTests(unittest.TestCase):
    def setUp(self):
        helper = Path(__file__).with_name('native-platform.py')
        loader = importlib.util.spec_from_file_location('native_platform', helper)
        self.native = importlib.util.module_from_spec(loader)
        loader.loader.exec_module(self.native)
        self.policy = json.loads((helper.parents[1] / self.native.WORKFLOW_POLICY).read_bytes())
        temp = tempfile.TemporaryDirectory(
            dir=os.environ['FLASHGATE_WORK_ROOT'], prefix='native-platform-evidence-')
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)
        binding = {
            'GITHUB_RUN_ID': '123',
            'GITHUB_RUN_ATTEMPT': '2',
            'GITHUB_SHA': 'a' * 40,
            'NATIVE_VERSION': '1.2.3',
            'NATIVE_COMMIT': 'b' * 40,
            'NATIVE_SOURCE_TIME': '2026-01-02T03:04:05Z',
            'NATIVE_KIND': 'candidate',
        }
        # Isolate test inputs without rewriting the inherited process environment.
        self.enterContext(patch.object(self.native.os, 'environ', {**os.environ, **binding}))

    def mcp_evidence(self, target, source='a' * 40, archive_sha256=None):
        digest, cases = self.native.mcp_identity(target)
        return {'matrix_sha256': digest, 'target': target, 'context': self.native.mcp_context(source, archive_sha256), 'cases': [
            {'revision': revision, 'profile': profile, 'transport': 'stdio', 'duration_ms': 20, 'status': 'PASS'}
            for revision, profile in cases]}

    def test_matrix_preserves_required_hosts_and_timeouts(self):
        self.assertEqual(
            [(lane['target'], lane['runner'], lane['native_directory_timeout_minutes'])
             for lane in self.native.matrix('all')['include']],
            [('windows-amd64', 'windows-latest', 65), ('windows-arm64', 'windows-11-arm', 65),
             ('linux-amd64', 'ubuntu-latest', 40), ('linux-arm64', 'ubuntu-24.04-arm', 40)])
        self.assertEqual([lane['target'] for lane in self.native.matrix('race')['include']],
                         ['linux-amd64', 'linux-arm64'])

    def test_declared_windows_arm64_does_not_cover_emulated_shell_or_go(self):
        module = self.native
        job = {'RUNNER_OS': 'Windows', 'RUNNER_ARCH': 'ARM64'}
        go = {'GOHOSTOS': 'windows', 'GOHOSTARCH': 'amd64',
              'GOOS': 'windows', 'GOARCH': 'arm64', 'GOVERSION': 'go1.27.4'}
        with patch.dict(os.environ, job), patch.object(module, 'run_output', return_value='arm64 x64'):
            with self.assertRaisesRegex(ValueError, 'PowerShell is not native'):
                module.require_native('windows-arm64')
        with patch.dict(os.environ, job), patch.object(module, 'run_output',
                                                      side_effect=['arm64 arm64', json.dumps(go)]):
            with self.assertRaisesRegex(ValueError, 'Go host or target'):
                module.require_native('windows-arm64')

    def test_powershell_packages_and_running_process_bind_native_architecture(self):
        module = self.native
        packages = {target: module.powershell_package(target, self.policy) for target in module.PLATFORMS}
        self.assertEqual(len({package['sha256'] for package in packages.values()}), 4)
        self.assertEqual(len({package['version'] for package in packages.values()}), 1)
        invalid = copy.deepcopy(self.policy)
        invalid['CIEnvironment']['POWERSHELL_WINDOWS_ARM64_URI'] = invalid['CIEnvironment']['POWERSHELL_WINDOWS_URI']
        with self.assertRaisesRegex(ValueError, 'does not match the reviewed platform'):
            module.powershell_package('windows-arm64', invalid)

        package = packages['windows-arm64']
        executable = self.work / 'verified-pwsh'
        executable.touch()
        env = {'FLASHGATE_NATIVE_PWSH_PATH': str(executable), 'FLASHGATE_NATIVE_PWSH_SHA256': package['sha256']}
        with patch.dict(os.environ, env), patch.object(module.shutil, 'which', return_value=str(executable)):
            with patch.object(module, 'run_output', return_value=f"{package['version']} Arm64 Arm64"):
                self.assertEqual(module.checked_powershell('windows-arm64'), module.powershell_identity('windows-arm64', self.policy))
            with patch.object(module, 'run_output', return_value=f"{package['version']} Arm64 X64"):
                with self.assertRaisesRegex(ValueError, 'host or process architecture differs'):
                    module.checked_powershell('windows-arm64')

    def test_ci_record_disallows_a_skipped_required_check(self):
        module = self.native
        steps = {key: {'outcome': 'success', 'conclusion': 'success'}
                 for key in module.ci_checks('regression', 'linux-arm64')}
        steps['linux_smoke_read']['outcome'] = 'skipped'
        output = self.work / 'native-ci.json'
        with patch.dict(os.environ, {'NATIVE_CHECK_RESULTS': json.dumps(steps)}), \
                patch.object(module, 'run_output', return_value='a' * 40), \
                patch.object(module, 'require_native', return_value={}):
            with self.assertRaisesRegex(ValueError, 'linux_smoke_read did not pass'):
                module.record_ci('regression', 'linux-arm64', output)
        self.assertFalse(output.exists())

    def test_ci_record_retains_runner_and_go_evidence(self):
        module = self.native
        steps = {key: {'outcome': 'success', 'conclusion': 'success'}
                 for key in module.ci_checks('regression', 'linux-arm64')}
        go = {'GOHOSTOS': 'linux', 'GOHOSTARCH': 'arm64', 'GOOS': 'linux',
              'GOARCH': 'arm64', 'GOVERSION': 'go1.27.4'}
        output = self.work / 'native-ci.json'
        mcp = self.mcp_evidence('linux-arm64')
        for profile in ('read', 'write'):
            (self.work / f'mcp-stdio-{profile}.json').write_text(json.dumps({
                'matrix_sha256': mcp['matrix_sha256'], 'target': 'linux-arm64', 'context': mcp['context'],
                'cases': [row for row in mcp['cases'] if row['profile'] == profile],
            }), encoding='utf-8')
        with patch.dict(os.environ, {'RUNNER_OS': 'Linux', 'RUNNER_ARCH': 'ARM64',
                                     'NATIVE_CHECK_RESULTS': json.dumps(steps)}), \
                patch.object(module, 'run_output', return_value='a' * 40), \
                patch.object(module, 'require_native', return_value=go), \
                patch.object(module, 'checked_powershell', return_value=module.powershell_identity('linux-arm64', self.policy)):
            module.record_ci('regression', 'linux-arm64', output)
        recorded = json.loads(output.read_text(encoding='utf-8'))
        self.assertEqual((recorded['runner_os'], recorded['runner_arch'], recorded['go']),
                         ('linux', 'arm64', go))
        self.assertCountEqual([tuple(sorted(row.items())) for row in recorded['mcp']['cases']],
                              [tuple(sorted(row.items())) for row in mcp['cases']])

    def test_ci_aggregate_requires_every_native_execution(self):
        module = self.native
        commit = 'a' * 40
        pin = '1.28.3'
        for group in module.CI_GROUPS:
            for lane in module.matrix(group)['include']:
                target = lane['target']
                platform, arch = target.split('-')
                directory = self.work / f'native-ci-{group}-{target}-2'
                directory.mkdir()
                record = {
                    **module.ci_identity(), 'group': group, 'target': target, 'status': 'PASS',
                    'runner': lane['runner'],
                    'runner_os': platform, 'runner_arch': lane['public_arch'],
                    'checks': dict.fromkeys(module.ci_checks(group, target), 'PASS'),
                    'go': {'GOHOSTOS': platform, 'GOHOSTARCH': arch, 'GOOS': platform,
                           'GOARCH': arch, 'GOVERSION': f'go{pin}'},
                    'powershell': module.powershell_identity(target, self.policy),
                }
                if group == 'regression':
                    record['mcp'] = self.mcp_evidence(target)
                (directory / 'native-ci.json').write_text(json.dumps(record), encoding='utf-8')
        path = self.work / 'native-ci-regression-windows-arm64-2' / 'native-ci.json'
        record = json.loads(path.read_text(encoding='utf-8'))
        go = record['go']
        with patch.object(module, 'run_output', side_effect=lambda *args: {
                ('git', 'rev-parse', 'HEAD'): commit,
                ('git', 'show', f'{commit}:go.mod'): f'module example\n\ngo {pin}\n',
                ('git', 'show', f'{commit}:{module.WORKFLOW_POLICY}'): json.dumps(self.policy),
        }[args]):
            module.verify_ci(self.work)
            for label, invalid in (
                    ('missing version', {**record, 'go': {key: value for key, value in go.items()
                                                          if key != 'GOVERSION'}}),
                    ('malformed version', {**record, 'go': {**go, 'GOVERSION': 'go1.28'}}),
                    ('foreign version', {**record, 'go': {**go, 'GOVERSION': 'go0.0.0'}}),
                    ('foreign runner', {**record, 'runner_arch': 'x64'}),
                    ('foreign Go host', {**record, 'go': {**go, 'GOHOSTARCH': 'amd64'}}),
                    ('foreign PowerShell process', {**record, 'powershell': {**record['powershell'], 'process_architecture': 'x64'}}),
            ):
                with self.subTest(label=label):
                    path.write_text(json.dumps(invalid), encoding='utf-8')
                    with self.assertRaisesRegex(ValueError, 'invalid execution evidence for regression windows-arm64'):
                        module.verify_ci(self.work)
            path.write_text(json.dumps(record), encoding='utf-8')
            (self.work / 'native-ci-race-linux-arm64-2').rename(self.work / 'other-attempt')
            with self.assertRaisesRegex(ValueError, 'exact required lane set'):
                module.verify_ci(self.work)

    def test_ci_aggregate_requires_exact_checkout_and_pin(self):
        module = self.native
        with patch.object(module, 'run_output', return_value='b' * 40):
            with self.assertRaisesRegex(ValueError, 'checked out source differs from the CI commit'):
                module.verify_ci(self.work)
        for module_source in ('module example\n', 'go 1.28\n', 'go 1.28.3\ngo 1.28.4\n'):
            with self.subTest(module_source=module_source), \
                    patch.object(module, 'run_output', side_effect=['a' * 40, module_source]):
                with self.assertRaisesRegex(ValueError, 'go.mod must pin a single exact Go patch version'):
                    module.verify_ci(self.work)

    def test_archive_aggregate_binds_originals_and_executed_checks(self):
        module = self.native
        evidence, archives = self.work / 'evidence', self.work / 'archives'
        evidence.mkdir()
        archives.mkdir()
        records = {}
        for target in module.PLATFORMS:
            identity = module.archive_identity(target)
            archive = archives / identity['archive']
            archive.write_bytes(target.encode())
            directory = evidence / f'native-archive-{target}-2'
            directory.mkdir()
            record = {
                **identity, 'host_platform': identity['target_platform'],
                'host_architecture': identity['target_architecture'], 'go_version': 'go1.27.4',
                'powershell': module.powershell_identity(target, self.policy),
                'archive_sha256': hashlib.sha256(target.encode()).hexdigest(),
                'validation': 'native-release-artifact', 'duration_ms': 100,
                'mcp': self.mcp_evidence(target, identity['source_commit'], hashlib.sha256(target.encode()).hexdigest()),
                'checks': {key: 'PASS' for key in ('archive-metadata', 'cli-version',
                           'cli-version-verbose', 'cli-help', 'mcp-stdio', 'mcp-stdio-read-only')},
            }
            path = directory / 'native-archive.json'
            path.write_text(json.dumps(record), encoding='utf-8')
            records[path] = record

        checkout = ('git', 'rev-parse', 'HEAD')
        source_pin = ('git', 'show', f"{module.os.environ['NATIVE_COMMIT']}:go.mod")
        source_policy = ('git', 'show', f"{module.os.environ['NATIVE_COMMIT']}:{module.WORKFLOW_POLICY}")
        installed_go = ('go', 'env', 'GOVERSION')
        outputs = {checkout: module.os.environ['NATIVE_COMMIT'],
                   source_pin: 'module example\ngo 1.27.4\n', source_policy: json.dumps(self.policy), installed_go: 'go1.27.4'}
        with patch.object(module, 'run_output', side_effect=lambda *args: outputs[args]):
            module.verify_archive_records(evidence, archives)
            with patch.dict(module.os.environ, {'NATIVE_KIND': 'release'}):
                for path, record in records.items():
                    path.write_text(json.dumps({**record, 'kind': 'release'}), encoding='utf-8')
                module.verify_archive_records(evidence, archives)
            for path, record in records.items():
                path.write_text(json.dumps(record), encoding='utf-8')

            with patch.dict(outputs, {checkout: module.os.environ['GITHUB_SHA']}):
                with self.assertRaisesRegex(ValueError, 'checked out source differs from the native archive commit'):
                    module.verify_archive_records(evidence, archives)
            with patch.dict(outputs, {source_pin: 'module example\ngo 1.27\n'}):
                with self.assertRaisesRegex(ValueError, 'go.mod must pin a single exact Go patch version'):
                    module.verify_archive_records(evidence, archives)
            with patch.dict(outputs, {installed_go: 'go1.27.5'}):
                for path, record in records.items():
                    path.write_text(json.dumps({**record, 'go_version': 'go1.27.5'}), encoding='utf-8')
                with self.assertRaisesRegex(ValueError, 'aggregate Go version differs from the verified source pin'):
                    module.verify_archive_records(evidence, archives)
            for path, record in records.items():
                path.write_text(json.dumps(record), encoding='utf-8')

            extra = archives / 'unexpected.zip'
            extra.write_bytes(b'unverified archive')
            with self.assertRaisesRegex(ValueError, 'original archive inventory'):
                module.verify_archive_records(evidence, archives)
            extra.unlink()
            path = evidence / 'native-archive-windows-arm64-2' / 'native-archive.json'
            original = records[path]
            missing_go = dict(original)
            del missing_go['go_version']
            path.write_text(json.dumps(missing_go), encoding='utf-8')
            with self.assertRaisesRegex(ValueError, 'identity differs'):
                module.verify_archive_records(evidence, archives)
            for key, value in (('source_commit', 'c' * 40), ('archive_sha256', 'd' * 64),
                               ('go_version', 'go1.27'), ('go_version', 'go1.27.5'),
                               ('target_architecture', 'amd64'), ('host_architecture', 'amd64'),
                               ('archive', 'another.zip'), ('checks', {'cli-help': 'SKIPPED'}),
                               ('checks', {**original['checks'], 'mcp-stdio': 'NOT_RUN'}),
                               ('platform_maturity', 'Stable')):
                with self.subTest(key=key, value=value):
                    path.write_text(json.dumps({**original, key: value}), encoding='utf-8')
                    with self.assertRaisesRegex(ValueError, 'identity differs'):
                        module.verify_archive_records(evidence, archives)
            path.write_text(json.dumps(original), encoding='utf-8')
            mcp = original['mcp']
            cases = mcp['cases']
            for altered in (cases[:-1], [*cases, cases[0]], [{**cases[0], 'status': 'SKIPPED'}, *cases[1:]],
                            [{**cases[0], 'profile': 'foreign'}, *cases[1:]]):
                with self.subTest(altered=altered):
                    path.write_text(json.dumps({**original, 'mcp': {**mcp, 'cases': altered}}), encoding='utf-8')
                    with self.assertRaisesRegex(ValueError, 'MCP execution'):
                        module.verify_archive_records(evidence, archives)
            path.write_text(json.dumps({**original, 'mcp': {**mcp, 'matrix_sha256': '0' * 64}}), encoding='utf-8')
            with self.assertRaisesRegex(ValueError, 'matrix identity differs'):
                module.verify_archive_records(evidence, archives)
            path.write_text(json.dumps({**original, 'mcp': {**mcp, 'context': {**mcp['context'], 'run_attempt': '1'}}}),
                            encoding='utf-8')
            with self.assertRaisesRegex(ValueError, 'execution binding differs'):
                module.verify_archive_records(evidence, archives)
            path.write_text(json.dumps(original), encoding='utf-8')
            (archives / original['archive']).write_bytes(b'different bytes')
            with self.assertRaisesRegex(ValueError, 'identity differs'):
                module.verify_archive_records(evidence, archives)


class ReleaseLeakEvidenceTests(unittest.TestCase):
    def setUp(self):
        helper = Path(__file__).with_name('verify-release-leak-evidence.py')
        loader = importlib.util.spec_from_file_location('release_leak_evidence', helper)
        self.evidence = importlib.util.module_from_spec(loader)
        loader.loader.exec_module(self.evidence)
        parent = os.environ.get('FLASHGATE_WORK_ROOT')
        if not parent:
            raise RuntimeError('Explicit FLASHGATE_WORK_ROOT required')
        temp = tempfile.TemporaryDirectory(dir=parent, prefix='release-leak-evidence-')
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)

    def report(self, schema, artifact):
        return {'schema': schema, 'status': 'PASS', 'artifact': artifact.name,
                'scannedEntries': 1, 'findings': [], 'allowedMarkers': [], 'errors': []}

    def test_archive_report_binds_originals_and_report_bytes(self):
        archive = self.work / 'fixture.tar.gz'
        checksum = self.work / 'fixture.tar.gz.sha256'
        report_path = self.work / 'archive-report.json'
        archive.write_bytes(b'original archive bytes')
        archive_hash = hashlib.sha256(archive.read_bytes()).hexdigest()
        checksum.write_bytes(f'{archive_hash}  {archive.name}\n'.encode('ascii'))
        checksum_hash = hashlib.sha256(checksum.read_bytes()).hexdigest()
        report = self.report(self.evidence.ARCHIVE_SCHEMA, archive)
        report.update(archiveSha256=archive_hash, checksumSha256=checksum_hash)
        report_path.write_bytes(json.dumps(report, indent=2).encode('utf-8') + b'\n')
        report_hash = hashlib.sha256(report_path.read_bytes()).hexdigest()
        self.assertEqual(self.evidence.verify_archive(archive, checksum, report_path),
                         (archive_hash, checksum_hash, report_hash))

        for key in ('archiveSha256', 'checksumSha256'):
            for value in (None, 'malformed', '0' * 64):
                with self.subTest(field=key, value=value):
                    invalid = report.copy()
                    if value is None:
                        invalid.pop(key)
                    else:
                        invalid[key] = value
                    report_path.write_text(json.dumps(invalid), encoding='utf-8')
                    with self.assertRaises(ValueError):
                        self.evidence.verify_archive(archive, checksum, report_path)
        report_path.write_text(json.dumps(self.report(self.evidence.STANDALONE_SCHEMA, archive)), encoding='utf-8')
        with self.assertRaises(ValueError):
            self.evidence.verify_archive(archive, checksum, report_path)
        report_path.write_text(json.dumps(report), encoding='utf-8')
        checksum.write_bytes(b'0' * 64 + b'  ' + archive.name.encode('ascii') + b'\n')
        with self.assertRaises(ValueError):
            self.evidence.verify_archive(archive, checksum, report_path)

    def test_standalone_report_keeps_v1_schema(self):
        binary = self.work / 'flashgate-mcp'
        report_path = self.work / 'binary-report.json'
        binary.write_bytes(b'fixture executable bytes')
        report = self.report(self.evidence.STANDALONE_SCHEMA, binary)
        report_path.write_text(json.dumps(report), encoding='utf-8')
        self.evidence.verify_standalone(binary, report_path)
        report['archiveSha256'] = '0' * 64
        report_path.write_text(json.dumps(report), encoding='utf-8')
        with self.assertRaises(ValueError):
            self.evidence.verify_standalone(binary, report_path)


class ValidationTests(unittest.TestCase):
    def setUp(self):
        parent = os.environ.get('FLASHGATE_WORK_ROOT')
        if not parent:
            raise RuntimeError('Explicit FLASHGATE_WORK_ROOT required')
        self.temp = tempfile.TemporaryDirectory(dir=parent, prefix='runner-tests-')
        self.addCleanup(self.temp.cleanup)
        self.work = Path(self.temp.name)

    def gate_fixture(self, run, name):
        system = v.platform.system()
        for filename in v.required_gate_files(name, system):
            path = run / filename
            path.parent.mkdir(parents=True, exist_ok=True)
            if filename == 'native-evidence/summary.json':
                v.write(path, {'status': 'PASS', 'resumable': True, 'artifacts': []})
            else:
                path.write_bytes(b'original output')
        return {'name': name, 'status': 'PASS', 'exit_code': 0, 'timed_out': False,
                'artifacts': v.gate_artifact_binding(name, system, v.artifact_inventory(run)), 'seconds': 1}

    def proof(self):
        directory = self.work / 'candidate'
        directory.mkdir()
        output = directory / 'actual.log'
        output.write_text('real output', encoding='utf-8')
        steps = [{'name': 'tests', 'argv': ['go', 'test', './...'], 'heavy': True}]
        current = {'source': 'original', 'environment': 'original'}
        row = self.gate_fixture(directory, 'tests')
        data = {'schema': 1, 'status': 'PASS', 'binding': current, 'plan': steps,
                'platform': v.platform.system(), 'results': [row], 'artifacts': v.artifact_inventory(directory)}
        path = directory / 'summary.json'
        v.write(path, data)
        return path, data, current, steps

    def verify_synthetic_evidence(self, path, expected, current, steps):
        with patch.object(v, 'verify_source_postimage'):
            return v.verify_evidence(path, expected, current, steps, root=self.work)

    def resume_fixture(self, names=('shell', 'vet', 'native-linux'), completed=('shell',), status='HOLD'):
        run = self.work / 'validation-0123456789ab'
        run.mkdir()
        target = self.work / 'validation-abcdef012345'
        target.mkdir()
        steps = [{'name': name, 'argv': [name], 'heavy': False} for name in names]
        binding = {'sources': [['README.md', 'old', 420], ['script.sh', 'script', 493]],
                   'git_modes': [['README.md', '100644'], ['script.sh', '100755']],
                   'git_blobs': [['README.md', 'old-blob'], ['script.sh', 'script-blob']],
                   'environment': {'PATH': 'original'}, 'native_config': {}}
        rows = [self.gate_fixture(run, name) for name in completed]
        if status == 'HOLD':
            rows.append({'name': 'coordinator', 'status': 'HOLD', 'error': 'busy'})
        proof = {'schema': v.LOCAL_EVIDENCE_SCHEMA, 'mode': 'CANDIDATE', 'run': run.name,
                 'status': status, 'platform': v.platform.system(),
                 'checkout': str(self.work), 'source_base': 'a' * 40, 'deleted_sources': [],
                 'resumable': True, 'binding': binding, 'binding_sha256': v.identity(binding),
                 'plan': steps, 'results': rows, 'artifacts': v.artifact_inventory(run)}
        summary = run / 'summary.json'
        v.write(summary, proof)
        return summary, target, binding, steps, proof

    def consume_resume(self, summary, target, binding, steps, **kwargs):
        expected = kwargs.pop('expected', v.digest(summary))
        return v.resume_results(
            summary, expected, self.work, self.work, target, binding, steps,
            kwargs.pop('base', 'a' * 40), [], allow_native=True,
            native_probe=kwargs.pop('native_probe', lambda path, proof: True))

    def test_resume_window_pass_keeps_bound_prefix_when_native_was_busy(self):
        summary, target, binding, plan, proof = self.resume_fixture(completed=('shell', 'vet'))
        reused, invalidated, native = self.consume_resume(summary, target, binding, plan)
        self.assertEqual(list(reused), ['shell', 'vet'])
        self.assertEqual(reused['vet']['seconds'], proof['results'][1]['seconds'])
        self.assertEqual((target / 'vet.stdout').read_bytes(), b'original output')
        self.assertEqual(reused['vet']['reused_from'], v.digest(summary))
        self.assertEqual(invalidated, {})
        self.assertIsNone(native)
        with v.source_boundary(target) as fd:
            v.verify_resume_origins({'results': list(reused.values()), 'platform': v.platform.system(),
                                     'artifacts': v.artifact_inventory(target), 'plan': plan}, target, fd)
        with self.assertRaises(v.Hold):
            v.verify_evidence_results(proof, binding, plan)

    def test_resume_native_first_survives_windows_environment_change(self):
        summary, target, binding, plan, _ = self.resume_fixture(completed=('native-linux',), status='PARTIAL')
        current = {**binding, 'environment': {'PATH': 'changed'}}
        with patch.object(v, 'confirmed_native_hold', side_effect=AssertionError('must not launch native')):
            reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
        self.assertEqual(list(reused), ['native-linux'])
        self.assertEqual(invalidated, {})

    def test_resume_readme_drift_invalidates_shell_and_vet(self):
        summary, target, current, plan, proof = self.resume_fixture(completed=('shell', 'vet'))
        current = copy.deepcopy(current)
        current['sources'][0][1] = 'new-markdown'
        current['git_blobs'][0][1] = 'new-blob'
        reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
        self.assertEqual(reused, {})
        self.assertEqual(invalidated, {'shell': 'platform binding changed', 'vet': 'platform binding changed'})
        self.assertNotEqual(proof['binding_sha256'], v.identity(current))

    def test_legacy_evidence_cannot_be_promoted_to_split_validation(self):
        summary, target, current, plan, proof = self.resume_fixture()
        proof['schema'] = 3
        summary.write_text(json.dumps(proof), encoding='utf-8')
        reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
        self.assertEqual(reused, {})
        self.assertEqual(invalidated, {'shell': 'prior evidence predates the current gate input contract'})

    def test_documentation_selection_keeps_exact_bytes_and_rejects_shebangs(self):
        prose, script = self.work / 'docs/testing.md', self.work / 'docs/mcp-conformance.md'
        prose.parent.mkdir()
        prose.write_bytes(b'# Heading\nEdited content\n')
        script.write_bytes(b'#!/usr/bin/env bash\n')
        with patch.object(v, 'git', side_effect=[b'docs/testing.md\0docs/mcp-conformance.md\0', b'']):
            hashes = {name: digest for name, digest, _ in v.sources(self.work)}
        self.assertEqual(hashes, {'docs/testing.md': v.digest(prose), 'docs/mcp-conformance.md': v.digest(script)})
        self.assertEqual(v.document_scope('docs/mcp-conformance.md', None, script.read_bytes(), set(), set()), 'unknown')

    def test_resume_rejects_ambiguous_ownership_base_and_corrupt_artifacts(self):
        summary, target, binding, plan, proof = self.resume_fixture()
        original_hash = v.digest(summary)
        with self.assertRaisesRegex(v.Hold, 'base'):
            self.consume_resume(summary, target, binding, plan, base='b' * 40)
        with self.assertRaisesRegex(v.Hold, 'work root'):
            v.resume_results(summary, original_hash, self.work, target, target, binding, plan,
                             'a' * 40, [], allow_native=True, native_probe=None)
        proof['resumable'] = False
        summary.write_text(json.dumps(proof), encoding='utf-8')
        with self.assertRaisesRegex(v.Hold, 'completion'):
            self.consume_resume(summary, target, binding, plan)
        with self.assertRaisesRegex(v.Hold, 'retained matching'):
            self.consume_resume(summary, target, binding, plan, expected=original_hash)
        (summary.parent / 'foreign.txt').write_bytes(b'extra output')
        with self.assertRaisesRegex(v.Hold, 'inventory'):
            self.consume_resume(summary, target, binding, plan)

    def test_resume_native_reuse_requires_live_native_probe(self):
        summary, target, binding, plan, _ = self.resume_fixture(completed=('native-linux',), status='PARTIAL')
        reused, invalidated, _ = self.consume_resume(summary, target, binding, plan,
                                                       native_probe=lambda path, proof: False)
        self.assertEqual(reused, {})
        self.assertEqual(invalidated, {'native-linux': 'native evidence binding changed'})

    def test_mcp_sidecar_survives_two_resumes(self):
        first, target, binding, plan, proof = self.resume_fixture(names=('mcp',), completed=('mcp',), status='PARTIAL')
        reused, _, _ = self.consume_resume(first, target, binding, plan)
        self.assertEqual((target / 'mcp.md.tests.jsonl').read_bytes(), b'original output')
        next_summary = target / 'summary.json'
        v.write(next_summary, {**proof, 'run': target.name, 'results': list(reused.values()),
                               'artifacts': v.artifact_inventory(target)})
        later = self.work / 'validation-deadbeef0123'
        later.mkdir()
        repeated, _, _ = self.consume_resume(next_summary, later, binding, plan)
        self.assertEqual(repeated['mcp']['reused_from'], v.digest(first))
        self.assertEqual((later / 'mcp.md.tests.jsonl').read_bytes(), b'original output')

    def test_mcp_sidecar_rejects_missing_or_changed_original_binding(self):
        summary, target, binding, plan, proof = self.resume_fixture(names=('mcp',), completed=('mcp',), status='PARTIAL')
        sidecar = summary.parent / 'mcp.md.tests.jsonl'
        # Refreshing a run's top-level inventory cannot replace the gate binding.
        sidecar.write_bytes(b'different bytes')
        for missing in (False, True):
            with self.subTest(missing=missing):
                if missing:
                    sidecar.unlink()
                proof['artifacts'] = v.artifact_inventory(summary.parent)
                summary.write_text(json.dumps(proof), encoding='utf-8')
                with self.assertRaisesRegex(v.Hold, 'gate artifacts|Gate artifact binding'):
                    self.consume_resume(summary, target, binding, plan)

    def coverage_resume_fixture(self, completed=('coverage', 'mcp')):
        summary, target, binding, plan, proof = self.resume_fixture(
            names=('coverage', 'mcp'), completed=completed, status='PARTIAL')
        run, system = summary.parent, v.platform.system()
        log = v.coverage_log(system)
        plan[0]['argv'] = ['coverage', '-OutputRoot', str(run / 'coverage')]
        plan[1]['argv'] = ['mcp', '-report', str(run / 'mcp.md'), '-coverage-evidence', str(run / log)]
        data = {'status': 'PASS', 'platform': system.lower(), 'test_log_format': 'go-test-json',
                'test_log': str(run / log)}
        (run / Path(log).with_name('summary.json')).write_text(json.dumps(data), encoding='utf-8')
        proof['run'] = run.name
        proof['artifacts'] = v.artifact_inventory(run)
        producer = proof['results'][0]
        producer['artifacts'] = v.gate_artifact_binding('coverage', system, proof['artifacts'])
        producer['coverage_input'] = v.capture_coverage_input(run, producer, system)
        if 'mcp' in completed:
            proof['results'][1]['coverage_input'] = producer['coverage_input'].copy()
        summary.write_text(json.dumps(proof), encoding='utf-8')
        return summary, target, binding, plan, proof

    def coverage_plan_at(self, plan, old, new):
        return [{**step, 'argv': [arg.replace(str(old), str(new)) for arg in step['argv']]} for step in plan]

    def test_coverage_only_resume_can_admit_mcp_input_after_two_holds(self):
        summary, first, binding, plan, proof = self.coverage_resume_fixture(('coverage',))
        next_plan = self.coverage_plan_at(plan, summary.parent, first)
        reused, invalidated, _ = self.consume_resume(summary, first, binding, next_plan)
        self.assertEqual(list(reused), ['coverage'])
        self.assertEqual(invalidated, {})
        second_summary = first / 'summary.json'
        v.write(second_summary, {**proof, 'status': 'HOLD', 'plan': next_plan, 'run': first.name,
                                'results': [*reused.values(), {'name': 'coordinator', 'status': 'HOLD'}],
                                'artifacts': v.artifact_inventory(first)})
        second = self.work / 'validation-deadbeef0123'
        second.mkdir()
        final_plan = self.coverage_plan_at(next_plan, first, second)
        carried, invalidated, _ = self.consume_resume(second_summary, second, binding, final_plan)
        self.assertEqual(invalidated, {})
        self.assertEqual(carried['coverage']['reused_from'], v.digest(summary))
        admitted = v.admit_coverage(second, carried['coverage'], proof['platform'])
        self.assertEqual(admitted['origin'], summary.parent.name)
        self.assertEqual(admitted['sha256'], v.digest(second / admitted['path']))

    def test_mcp_uses_current_coverage_dependency_on_resume(self):
        for changed, retained in [('coverage', []), ('mcp', ['coverage'])]:
            with self.subTest(changed=changed), tempfile.TemporaryDirectory(dir=self.work) as directory:
                old = self.work
                self.work = Path(directory)
                try:
                    summary, target, binding, plan, proof = self.coverage_resume_fixture()
                    proposed = self.coverage_plan_at(plan, summary.parent, target)
                    next(row for row in proposed if row['name'] == changed)['argv'].insert(1, '--changed')
                    reused, invalidated, _ = self.consume_resume(summary, target, binding, proposed)
                    self.assertEqual(list(reused), retained)
                    self.assertEqual(set(invalidated), {'mcp', changed})
                    self.assertFalse((target / 'mcp.md.tests.jsonl').exists())
                finally:
                    self.work = old

    def test_coverage_dependency_is_required_for_admission(self):
        summary, target, binding, plan, proof = self.coverage_resume_fixture()
        proof['status'] = 'PASS'
        summary.write_text(json.dumps(proof), encoding='utf-8')
        self.assertTrue(self.verify_synthetic_evidence(summary, v.digest(summary), binding, plan))
        mcp = proof['results'][1]
        mcp['coverage_input']['origin'] = 'validation-deadbeef0123'
        summary.write_text(json.dumps(proof), encoding='utf-8')
        with self.assertRaisesRegex(v.Hold, 'detached'):
            self.verify_synthetic_evidence(summary, v.digest(summary), binding, plan)
        proof['results'][0]['status'] = 'HOLD'
        summary.write_text(json.dumps(proof), encoding='utf-8')
        with self.assertRaisesRegex(v.Hold, 'producer'):
            self.consume_resume(summary, target, binding, plan)

    def test_coverage_input_rejects_live_drift_or_wrong_platform(self):
        summary, _, _, _, proof = self.coverage_resume_fixture(('coverage',))
        coverage = proof['results'][0]
        system = proof['platform']
        wrong = 'Linux' if system == 'Windows' else 'Windows'
        with self.assertRaisesRegex(v.Hold, 'gate artifact binding'):
            v.admit_coverage(summary.parent, coverage, wrong)
        (summary.parent / coverage['coverage_input']['path']).write_bytes(b'altered output!')
        with self.assertRaisesRegex(v.Hold, 'drifted'):
            v.admit_coverage(summary.parent, coverage, system)

    def test_coverage_log_streams_and_preserves_failure_tail(self):
        scripts = Path(__file__).resolve().parent
        env = v.environment(self.work)
        env.pop('GITHUB_STEP_SUMMARY', None)
        env.pop('GOOS', None)
        env.pop('GOARCH', None)
        go = shutil.which('go', path=env['PATH'])
        pwsh = shutil.which('pwsh', path=env['PATH'])
        self.assertIsNotNone(go)
        self.assertIsNotNone(pwsh)
        fixture_bin = self.work / 'fixture-bin'
        fixture_bin.mkdir()
        fixture = fixture_bin / ('go.exe' if os.name == 'nt' else 'go')
        build = subprocess.run([go, 'build', '-o', str(fixture), str(scripts / 'testdata/coverage-log-go.go')],
                               cwd=scripts.parent, env=env, check=False, timeout=180, capture_output=True)
        self.assertEqual(build.returncode, 0, build.stderr.decode(errors='replace'))
        env['PATH'] = str(fixture_bin) + os.pathsep + env['PATH']

        platform = v.platform.system().lower()
        lines = [f'{{"Action":"output","Output":"Zeile {number:02d} café"}}' for number in range(1, 33)]
        prefix = (os.linesep.join(lines[:2]) + os.linesep).encode('utf-8')
        complete = (os.linesep.join(lines) + os.linesep).encode('utf-8')
        for go_exit in (0, 7):
            with self.subTest(go_exit=go_exit):
                output = self.work / f'coverage-log-{go_exit}'
                release = self.work / f'release-coverage-log-{go_exit}'
                log = output / platform / 'test.log'
                case_env = {**env, 'FLASHGATE_COVERAGE_FIXTURE_RELEASE': str(release),
                            'FLASHGATE_COVERAGE_FIXTURE_EXIT': str(go_exit)}
                command = [pwsh, '-NoProfile', '-NonInteractive', '-File', str(scripts / 'Test-GoCoverage.ps1'),
                           '-PlatformName', platform, '-Phase', 'Measure', '-PackageTimeoutSeconds', '17',
                           '-OutputRoot', str(output)]
                with subprocess.Popen(command, cwd=self.work, env=case_env, stdout=subprocess.PIPE,
                                      stderr=subprocess.STDOUT) as process:
                    try:
                        observed = None
                        deadline = time.monotonic() + 15
                        while process.poll() is None and time.monotonic() < deadline:
                            if log.is_file():
                                observed = log.read_bytes()
                                if observed == prefix:
                                    break
                            time.sleep(0.02)
                        self.assertIsNone(process.poll(), 'Coverage exited before the fixture was released')
                        self.assertEqual(observed, prefix, 'The fixture output must appear before the child exits')
                    finally:
                        release.touch()
                        try:
                            transcript, _ = process.communicate(timeout=30)
                        except subprocess.TimeoutExpired:
                            process.kill()
                            process.communicate(timeout=10)
                            raise
                self.assertEqual(process.returncode, int(go_exit != 0), transcript.decode(errors='replace'))
                self.assertEqual(log.read_bytes(), complete)
                receipt = log.with_name('go-test.json')
                self.assertEqual(receipt.is_file(), go_exit == 0)
                self.assertFalse(log.with_name('summary.json').exists())
                if go_exit:
                    self.assertIn(f'go test failed with exit code {go_exit}.', transcript.decode(errors='replace'))
                    self.assertIn('Zeile 32', transcript.decode(errors='replace'))
                else:
                    proof = json.loads(receipt.read_bytes())
                    self.assertEqual(proof['exit_code'], 0)
                    self.assertIn('-timeout=17s', proof['arguments'])

    def test_native_export_must_match_original_inventory(self):
        export = self.work / 'native-evidence'
        export.mkdir()
        sidecar = export / 'mcp.md.tests.jsonl'
        sidecar.write_bytes(b'actual native evidence')
        v.write(export / 'summary.json', {'artifacts': [[sidecar.name, v.digest(sidecar)]]})
        v.write(export / 'native-context.json', {'context': 'fixture'})
        with v.source_boundary(self.work) as fd:
            v.verify_native_projection(self.work, fd, v.artifact_inventory(self.work))
            sidecar.write_bytes(b'different export bytes')
            with self.assertRaisesRegex(v.Hold, 'original summary inventory'):
                v.verify_native_projection(self.work, fd, v.artifact_inventory(self.work))

    def test_fixed_shell_helper_change_and_absence_invalidate_same_path(self):
        summary, target, binding, plan, proof = self.resume_fixture(names=('shell',), status='PARTIAL')
        helper = self.work / 'grep'
        helper.write_bytes(b'first tool')
        helper.chmod(0o700)
        key = 'shell:fixed:grep'
        with patch.object(v, 'NATIVE_SHELL_BIN', self.work):
            selected = v.native_shell_paths('unchanged PATH')[key]
            binding['helpers'] = {key: [selected, v.digest(selected)]}
            proof['binding_sha256'] = v.identity(binding)
            summary.write_text(json.dumps(proof), encoding='utf-8')
            helper.write_bytes(b'changed tool')
            for missing in (False, True):
                with self.subTest(missing=missing):
                    if missing:
                        helper.unlink()
                    path = v.native_shell_paths('unchanged PATH')[key]
                    current = {**binding, 'helpers': {key: [path, v.digest(path)] if path else None}}
                    reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
                    self.assertEqual(reused, {})
                    self.assertEqual(invalidated, {'shell': 'platform binding changed'})

    @unittest.skipUnless(sys.platform == 'linux', 'native PATH resolution')
    def test_searched_fixture_and_smoke_helpers_change_or_disappear_at_same_path(self):
        env = {'PATH': str(self.work)}
        for name in ('awk', 'cat', 'date', 'rmdir', 'python3'):
            with self.subTest(name=name):
                helper = self.work / name
                helper.write_bytes(b'original helper')
                helper.chmod(0o700)
                key = 'shell:PATH:' + name
                original = v.validation_helpers(self.work, env, {})[key]
                self.assertEqual(original, [str(helper), v.digest(helper)])
                helper.write_bytes(b'updated helper')
                self.assertNotEqual(v.validation_helpers(self.work, env, {})[key], original)
                helper.unlink()
                self.assertIsNone(v.validation_helpers(self.work, env, {})[key])

    @unittest.skipUnless(sys.platform == 'linux', 'native glibc loader paths')
    def test_native_shell_loader_uses_architecture_path_and_rejects_missing_loader(self):
        resolved = self.work / 'loader'
        resolved.write_bytes(b'loader')
        resolved.chmod(0o700)
        for machine, expected in (
                ('x86_64', '/lib64/ld-linux-x86-64.so.2'),
                ('aarch64', '/lib/ld-linux-aarch64.so.1')):
            with self.subTest(machine=machine), patch.object(v.platform, 'machine', return_value=machine):
                with patch.object(v, 'native_runtime_file', return_value=resolved) as resolve:
                    self.assertEqual(v.native_shell_loader(), Path(expected))
                    resolve.assert_called_once_with(Path(expected))
                with patch.object(v, 'native_runtime_file', return_value=self.work / 'missing'):
                    self.assertIsNone(v.native_shell_loader())
        with patch.object(v.platform, 'machine', return_value='unsupported'):
            with patch.object(v, 'native_runtime_file') as resolve:
                self.assertIsNone(v.native_shell_loader())
                resolve.assert_not_called()

    def test_unresolved_shell_runtime_blocks_reuse_with_identical_binding(self):
        summary, target, binding, plan, proof = self.resume_fixture(names=('shell',), status='PARTIAL')
        binding['native_shell_reusable'] = False
        proof['binding_sha256'] = v.identity(binding)
        summary.write_text(json.dumps(proof), encoding='utf-8')
        reused, invalidated, _ = self.consume_resume(summary, target, binding, plan)
        self.assertEqual(reused, {})
        self.assertEqual(invalidated, {'shell': 'native shell helper/runtime binding incomplete'})

    def test_resume_recognizes_only_declared_run_local_outputs(self):
        prior, next_run = self.work / 'prior', self.work / 'next'
        fixtures = [('shell-fixtures', '-WorkingPath', ''), ('snapshot-fixtures', '-WorkingPath', ''),
                    ('coverage', '-OutputRoot', 'coverage'),
                    ('coverage', '--summary', f'coverage/{v.platform.system().lower()}/summary.json'),
                    ('mcp', '-report', 'mcp.md')]
        for name, option, relative in fixtures:
            with self.subTest(gate=name):
                original = {'name': name, 'argv': ['tool', option, str(prior / relative)]}
                current = {'name': name, 'argv': ['tool', option, str(next_run / relative)]}
                self.assertEqual(v.resume_step(original, prior), v.resume_step(current, next_run))
                drift = {'name': name, 'argv': ['tool', option, str(next_run / 'different')]}
                self.assertNotEqual(v.resume_step(original, prior), v.resume_step(drift, next_run))

    def test_native_partial_checkpoint_survives_another_windows_hold(self):
        summary, target, binding, plan, proof = self.resume_fixture()
        native = summary.parent / 'native-evidence'
        native.mkdir()
        v.write(native / 'native-context.json', {'source': '/home/test/source', 'run': '/home/test/current-run'})
        v.write(native / 'summary.json', {'status': 'HOLD', 'resumable': True})
        proof['artifacts'] = v.artifact_inventory(summary.parent)
        summary.write_text(json.dumps(proof), encoding='utf-8')
        _, _, native_seed = self.consume_resume(summary, target, binding, plan)
        self.assertEqual(native_seed['sha256'], v.digest(native / 'summary.json'))
        for name in ('summary.json', 'native-context.json'):
            self.assertEqual((target / 'native-checkpoint' / name).read_bytes(), (native / name).read_bytes())
        # The second Windows HOLD never made a fresh native dispatch.
        next_summary = target / 'summary.json'
        proof['artifacts'] = v.artifact_inventory(target)
        proof['results'] = [row for row in proof['results'] if row['name'] == 'coordinator']
        v.write(next_summary, proof)
        later = self.work / 'validation-deadbeef0123'
        later.mkdir()
        _, _, retained = self.consume_resume(next_summary, later, binding, plan)
        self.assertEqual(retained, native_seed)

    def test_coordinator_retains_later_gates_over_two_resource_holds(self):
        summary, _, binding, plan, proof = self.resume_fixture(
            names=('vet', 'lint', 'native-linux'), completed=('lint', 'native-linux'), status='PARTIAL')
        fixture_root = self.work / 'checkout'
        fixture_root.mkdir()
        config = {'task_root': '/home/user/task'}
        binding.update(native_config=config, tools={})
        plan[0]['heavy'] = True
        plan[-1].update(argv=['native-config', v.identity(config)], heavy=True)
        proof.update(checkout=str(fixture_root), binding_sha256=v.identity(binding))
        summary.write_text(json.dumps(proof), encoding='utf-8')
        origin = v.digest(summary)

        def execute(root, run, name, *args, **kwargs):
            self.assertEqual(name, 'vet')
            return self.gate_fixture(run, name)

        with contextlib.ExitStack() as stack:
            for name, value in {
                '__file__': str(fixture_root / 'scripts/validation.py'), 'environment': lambda *a, **k: {},
                'binding': lambda *a, **k: binding,
                'plan': lambda *a, **k: plan[:-1], 'change_scopes': lambda *a: {},
                'needs_native': lambda *a, **k: True,
                'native_config': lambda *a: config, 'source_hygiene': lambda *a: {},
                'git': lambda *a: b'a' * 40, 'deleted_sources': lambda *a: [],
                'verify_absent': lambda *a: None, 'verify_git_postimage': lambda *a: None,
                'heavy_lock': lambda *a: contextlib.nullcontext(),
            }.items():
                stack.enter_context(patch.object(v, name, value))
            stack.enter_context(patch.object(v, 'assert_no_competing_go', side_effect=[
                v.ResourceHold('busy'), v.ResourceHold('still busy'), None]))
            native = stack.enter_context(patch.object(v, 'check_native_reuse'))
            process = stack.enter_context(patch.object(v, 'run_process', side_effect=execute))
            for status, names in [('HOLD', ['lint', 'native-linux', 'coordinator']),
                                  ('HOLD', ['lint', 'native-linux', 'coordinator']),
                                  ('PASS', ['vet', 'lint', 'native-linux'])]:
                output = io.StringIO()
                with contextlib.redirect_stdout(output):
                    code = v.main(['--mode', 'CANDIDATE', '--work-root', str(self.work),
                                   '--native-config', 'fixture',
                                   '--resume', str(summary), '--resume-sha256', v.digest(summary)])
                terminal = json.loads(output.getvalue().splitlines()[-1])
                self.assertEqual((code, terminal['status']), (0 if status == 'PASS' else 2, status))
                summary = Path(terminal['report_path'])
                rows = v.load(summary)['results']
                self.assertEqual([row['name'] for row in rows], names)
                for row in rows:
                    if row['name'] in ('lint', 'native-linux'):
                        self.assertEqual(row['reused_from'], origin)
            self.assertEqual(native.call_count, 3)
            process.assert_called_once()

    def test_native_hold_requires_confirmed_exit_and_explicit_preflight_result(self):
        completed = {'exit_code': 2, 'timed_out': False, 'status': 'HOLD', 'failure_reason': 'NonZeroExit'}
        out = self.work / 'native-linux.stdout'
        out.write_text(json.dumps({'status': 'HOLD', 'resumable': True, 'stage': 'preflight'}), encoding='utf-8')
        self.assertTrue(v.confirmed_native_hold(self.work, completed))
        self.assertFalse(v.confirmed_native_hold(self.work, {**completed, 'timed_out': True}))
        self.assertFalse(v.confirmed_native_hold(self.work, {**completed, 'failure_reason': 'CleanupUnconfirmed'}))

    def test_unchanged_candidate_reuses_without_process(self):
        path, _, current, steps = self.proof()
        expected = v.digest(path), path.stat().st_size
        with patch.object(v, 'run_process', side_effect=AssertionError('must not run')):
            self.assertEqual(self.verify_synthetic_evidence(path, expected[0], current, steps), expected)

    def test_missing_and_modified_evidence_rejected(self):
        path, data, current, steps = self.proof()
        original = v.digest(path)
        for anchor in (None, '0' * 64):
            with self.assertRaises(v.Hold):
                self.verify_synthetic_evidence(path, anchor, current, steps)
        data['status'] = 'FAIL'
        path.write_text(json.dumps(data), encoding='utf-8')
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, original, current, steps)

    def test_source_test_environment_and_scope_drift_rejected(self):
        path, _, current, steps = self.proof()
        for changed in ({**current, 'source': 'test edited'}, {**current, 'environment': 'toolchain changed'}):
            with self.assertRaises(v.Hold):
                self.verify_synthetic_evidence(path, v.digest(path), changed, steps)
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, v.digest(path), current, [])

    def test_inherited_go_build_settings_invalidate_reuse(self):
        path, data, _, steps = self.proof()
        baseline = {'PATH': os.defpath, 'GOAMD64': 'v1'}
        # Isolate environment binding from the independent live helper checks.
        with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'sources', return_value=[]), \
                patch.object(v, 'validation_helpers', return_value={}), \
                patch.object(v, 'git_modes', return_value=[]), patch.object(v, 'git_blobs', return_value=[]):
            original = v.binding(self.work, baseline)
            data['binding'] = original
            path.write_text(json.dumps(data), encoding='utf-8')
            anchor = v.digest(path)
            for name, value in {
                'GOAMD64': 'v4', 'GOARM64': 'v9.5', 'GOROOT': str(self.work / 'go'),
                'GOFIPS140': 'latest', 'GO_EXTLINK_ENABLED': '1',
                'CGO_CFLAGS': '-O0', 'CGO_LDFLAGS': '-L/usr/local/lib',
                'CGO_CFLAGS_ALLOW': '.*', 'PKG_CONFIG_PATH': '/usr/local/lib/pkgconfig',
                'CC': 'clang', 'FC': 'gfortran', 'GCCGO': 'gccgo', 'CPATH': '/usr/local/include',
            }.items():
                with self.subTest(name=name), self.assertRaisesRegex(v.Hold, 'invalidated'):
                    self.verify_synthetic_evidence(path, anchor, v.binding(self.work, {**baseline, name: value}), steps)
            with patch.object(v, 'run_process', side_effect=AssertionError('must not run')):
                self.assertEqual(self.verify_synthetic_evidence(path, anchor, v.binding(self.work, baseline), steps),
                                 (anchor, path.stat().st_size))

    def test_reusable_evidence_rejects_ignored_checkout_inputs(self):
        root = self.work / 'checkout'
        package = root / 'pkg'
        package.mkdir(parents=True)
        v.git(root, 'init', '--quiet')
        (root / '.gitignore').write_bytes(b'/build/\n/pkg/extra.go\n')
        (root / '.git/info/exclude').write_bytes(b'/pkg/extra.json\n')
        (package / 'fixture.go').write_bytes(b'package fixture\n')
        (root / 'build').mkdir()
        env = {'FLASHGATE_WORK_ROOT': str(self.work)}
        with patch.object(v, 'tools_binding', return_value={}):
            original = v.binding(root, env)
            for name in ('flashgate-mcp', 'flashgate-mcp.exe'):
                (root / 'build' / name).write_bytes(b'generated output')
            self.assertEqual(v.binding(root, env), original)
            for name, content in (('extra.go', b'package fixture\n'), ('extra.json', b'{}\n')):
                with self.subTest(name=name):
                    path = package / name
                    path.write_bytes(content)
                    self.assertEqual(v.binding(root, env, check_ignored=False), original)
                    with self.assertRaisesRegex(v.Hold, 'Ignored checkout file'):
                        v.binding(root, env)
                    path.unlink()
            self.assertEqual(v.binding(root, env), original)

    def test_deleted_postimage_is_stable_across_git_states(self):
        path, data, _, steps = self.proof()
        root = self.work / 'checkout'
        root.mkdir()
        def git(*args):
            return v.git(root, *args)
        git('init', '--quiet')
        for name in ('obsolete', 'keep', 'other'):
            (root / name).write_bytes(name.encode())
        git('add', '.')
        commit = ('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        git(*commit, 'base')
        base = git('rev-parse', 'HEAD').decode().strip()
        (root / 'obsolete').unlink()
        def binding():
            with patch.object(v, 'tools_binding', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        current = binding()
        data.update(binding=current, source_base=base, deleted_sources=['obsolete'])
        path.write_text(json.dumps(data), encoding='utf-8')
        anchor = v.digest(path)
        for state in ('unstaged', 'staged', 'committed'):
            with self.subTest(state=state):
                if state == 'staged':
                    git('add', '-u')
                if state == 'committed':
                    git(*commit, 'deletion')
                else:
                    self.assertEqual(v.change_scopes(root, binding(), base), {'obsolete': 'unknown'})
                actual = binding()
                v.verify_evidence(path, anchor, actual, steps, root=root)

        # Even an ignored reappearance must violate the historical absence.
        (root / '.git/info/exclude').write_text('/obsolete\n', encoding='utf-8')
        (root / 'obsolete').write_bytes(b'obsolete')
        self.assertEqual(v.sources(root), current['sources'])
        with self.assertRaisesRegex(v.Hold, 'still exists'):
            v.verify_source_postimage(root, current, data)
        (root / 'obsolete').unlink()
        (root / 'other').unlink()
        with self.assertRaisesRegex(v.Hold, 'invalidated'):
            v.verify_evidence(path, anchor, binding(), steps, root=root)
        (root / 'other').mkdir()
        with self.assertRaisesRegex(v.Hold, 'Nonregular'):
            v.sources(root)
        if os.name != 'nt':
            (root / 'keep').chmod(0o700)
            (root / 'other').rmdir()
            (root / 'other').write_bytes(b'other')
            with self.assertRaisesRegex(v.Hold, 'invalidated'):
                v.verify_evidence(path, anchor, binding(), steps, root=root)

    def test_git_mode_drift_invalidates_evidence_even_with_identical_filesystem_modes(self):
        path, data, _, steps = self.proof()
        root = self.work / 'checkout'
        root.mkdir()
        def git(*args):
            return v.git(root, *args)
        def binding():
            with patch.object(v, 'tools_binding', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        git('init', '--quiet')
        git('config', 'core.filemode', 'false')
        file = root / 'regular.txt'
        file.write_bytes(b'unchanged\n')
        commit = ('-c', 'core.hooksPath=' + str(self.work / 'no-hooks'),
                  '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        untracked = binding()
        git('add', 'regular.txt')
        self.assertEqual(binding(), untracked)
        git(*commit, 'base')
        self.assertEqual(binding(), untracked)

        for change, expected in (('+x', '100755'), ('-x', '100644')):
            with self.subTest(change=change):
                before = binding()
                data.update(binding=before, source_base=git('rev-parse', 'HEAD').decode().strip(), deleted_sources=[])
                path.write_text(json.dumps(data), encoding='utf-8')
                old_anchor = v.digest(path)
                git('update-index', '--chmod=' + change, 'regular.txt')
                staged = binding()
                self.assertEqual(staged['sources'], before['sources'])
                with self.assertRaisesRegex(v.Hold, 'invalidated'):
                    v.verify_evidence(path, old_anchor, staged, steps, root=root)
                self.assertEqual(staged['git_modes'], [['regular.txt', expected]])
                git(*commit, 'change mode ' + change)
                committed = binding()
                self.assertEqual(committed, staged)
                with self.assertRaisesRegex(v.Hold, 'invalidated'):
                    v.verify_evidence(path, old_anchor, committed, steps, root=root)

                data['binding'] = staged
                path.write_text(json.dumps(data), encoding='utf-8')
                anchor = v.digest(path)
                self.assertEqual(v.verify_evidence(path, anchor, committed, steps, root=root), (anchor, path.stat().st_size))

    @unittest.skipUnless(os.name == 'posix', 'Native tracked executable-mode contract')
    def test_tracked_chmod_reuses_across_stage_and_commit(self):
        path, data, _, steps = self.proof()
        root = self.work / 'checkout'
        root.mkdir()
        def git(*args):
            return v.git(root, *args)
        def binding():
            with patch.object(v, 'tools_binding', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        git('init', '--quiet')
        git('config', 'core.filemode', 'true')
        file = root / 'checked.sh'
        file.write_bytes(b'#!/bin/sh\nexit 0\n')
        file.chmod(0o644)
        git('add', file.name)
        commit = ('-c', 'core.hooksPath=' + str(self.work / 'no-hooks'),
                  '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        git(*commit, 'base')
        for tested_mode, alternate in ((0o755, '-x'), (0o644, '+x')):
            with self.subTest(mode=oct(tested_mode)):
                base = git('rev-parse', 'HEAD').decode().strip()
                file.chmod(tested_mode)
                tested = binding()
                data.update(binding=tested, source_base=base, deleted_sources=[])
                path.write_text(json.dumps(data), encoding='utf-8')
                anchor = v.digest(path)
                git('add', '--', file.name)
                self.assertEqual(v.verify_evidence(path, anchor, binding(), steps, root=root), (anchor, path.stat().st_size))
                git(*commit, 'record tested mode')
                self.assertEqual(v.verify_evidence(path, anchor, binding(), steps, root=root), (anchor, path.stat().st_size))
                git('update-index', '--chmod=' + alternate, file.name)
                with self.assertRaises(v.Hold):
                    v.verify_evidence(path, anchor, binding(), steps, root=root)
                git('add', '--', file.name)

    def test_different_index_or_committed_blobs_cannot_reuse_tested_bytes(self):
        path, data, _, steps = self.proof()
        root = self.work / 'checkout'
        root.mkdir()
        def git(*args):
            return v.git(root, *args)
        def binding():
            with patch.object(v, 'tools_binding', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        git('init', '--quiet')
        file = root / 'tested.txt'
        file.write_bytes(b'original\n')
        git('add', file.name)
        commit = ('-c', 'core.hooksPath=' + str(self.work / 'no-hooks'),
                  '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        git(*commit, 'base')
        data.update(binding=binding(), source_base=git('rev-parse', 'HEAD').decode().strip(), deleted_sources=[])
        path.write_text(json.dumps(data), encoding='utf-8')
        anchor = v.digest(path)
        file.write_bytes(b'other content\n')
        git('add', file.name)
        file.write_bytes(b'original\n')
        with self.subTest(state='staged'), self.assertRaisesRegex(v.Hold, 'Git index'):
            v.verify_evidence(path, anchor, binding(), steps, root=root)
        git(*commit, 'commit other content')
        with self.subTest(state='committed'), self.assertRaisesRegex(v.Hold, 'Git commit'):
            v.verify_evidence(path, anchor, binding(), steps, root=root)
        git('add', file.name)
        with self.subTest(state='committed with index restored'), self.assertRaisesRegex(v.Hold, 'Git commit'):
            v.verify_evidence(path, anchor, binding(), steps, root=root)
        git(*commit, 'commit tested content')
        self.assertEqual(v.verify_evidence(path, anchor, binding(), steps, root=root), (anchor, path.stat().st_size))

    def test_unchanged_git_postimage_reuses_across_stage_commit_and_line_normalization(self):
        path, data, _, steps = self.proof()
        root = self.work / 'checkout'
        root.mkdir()
        def git(*args):
            return v.git(root, *args)
        def binding():
            with patch.object(v, 'tools_binding', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        git('init', '--quiet')
        git('config', 'core.safecrlf', 'false')
        (root / '.gitattributes').write_bytes(b'*.txt text eol=lf\n')
        existing = root / 'tracked name.txt'
        existing.write_bytes(b'baseline\n')
        git('add', '.')
        commit = ('-c', 'core.hooksPath=' + str(self.work / 'no-hooks'),
                  '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        git(*commit, 'base')
        base = git('rev-parse', 'HEAD').decode().strip()
        existing.write_bytes(b'new content\r\n')
        (root / 'new name.txt').write_bytes(b'new file\r\n')
        current = binding()
        data.update(binding=current, source_base=base, deleted_sources=[])
        path.write_text(json.dumps(data), encoding='utf-8')
        anchor = v.digest(path)
        for state in ('unstaged', 'partially staged', 'staged', 'committed'):
            with self.subTest(state=state):
                if state == 'partially staged':
                    git('add', existing.name)
                elif state == 'staged':
                    git('add', '.')
                elif state == 'committed':
                    git(*commit, 'commit tested postimage')
                self.assertEqual(binding(), current)
                self.assertEqual(v.verify_evidence(path, anchor, current, steps, root=root), (anchor, path.stat().st_size))
        self.assertEqual(git('show', 'HEAD:' + existing.name), b'new content\n')
        self.assertEqual(git('show', 'HEAD:new name.txt'), b'new file\n')

    def index_binding_fixture(self):
        root = self.work / 'checkout'
        root.mkdir()
        v.git(root, 'init', '--quiet')
        v.git(root, 'config', 'core.filemode', 'false')
        (root / 'tracked.txt').write_bytes(b'original\n')
        v.git(root, 'add', 'tracked.txt')
        return root, {'FLASHGATE_WORK_ROOT': str(self.work)}

    def test_shared_index_preserves_binding_and_removes_one_inventory_process(self):
        root, env = self.index_binding_fixture()
        (root / 'linked-name.txt').write_bytes(b'ordinary tracked source\n')
        v.git(root, 'add', 'linked-name.txt')
        (root / 'README.md').write_bytes(b'# heading\n')
        (root / '.gitattributes').write_bytes(b'*.txt text eol=lf\n')
        (root / 'untracked.txt').write_bytes(b'line\r\n')
        (root / 'deleted.txt').write_bytes(b'kept in index\n')
        v.git(root, 'add', 'deleted.txt')
        (root / 'deleted.txt').unlink()
        (root / '.gitignore').write_bytes(b'build/\n')
        (root / 'build').mkdir()
        smoke = v.SMOKE_BUILD_WINDOWS if os.name == 'nt' else v.SMOKE_BUILD_LINUX
        (root / smoke).write_bytes(b'permitted old build output')
        with patch.object(v, 'tools_binding', return_value={}):
            with patch.object(v, 'git', wraps=v.git) as git, patch.object(
                    v, 'binding_index', return_value=v.contextlib.nullcontext((None, None, None, None))):
                separate = v.binding(root, env)
                separate_calls = [call.args[1:] for call in git.call_args_list]
            with patch.object(v, 'git', wraps=v.git) as git:
                shared = v.binding(root, env)
                shared_calls = [call.args[1:] for call in git.call_args_list]
        self.assertEqual(shared, separate)
        self.assertEqual([a for a in separate_calls if a[:1] == ('ls-files',)],
                         [('ls-files', '-z'), ('ls-files', '--others', '--exclude-standard', '-z'),
                          ('ls-files', '--others', '--ignored', '--exclude-standard', '-z'),
                          ('ls-files', '--stage', '-z')])
        self.assertCountEqual([a for a in shared_calls if a[:1] == ('ls-files',)],
                              [('ls-files', '--stage', '-z'), ('ls-files', '--others', '--exclude-standard', '-z'),
                               ('ls-files', '--others', '--ignored', '--exclude-standard', '-z')])
        self.assertEqual(len(shared_calls), len(separate_calls) - 1)
        self.assertIn('untracked.txt', {name for name, _, _ in shared['sources']})
        self.assertNotIn('deleted.txt', {name for name, _, _ in shared['sources']})
        (root / 'build/unapproved').write_bytes(b'ignored input')
        with self.assertRaisesRegex(v.Hold, 'Ignored checkout files'):
            v.binding(root, env)

    def test_binding_rejects_live_index_change_without_a_later_caller_check(self):
        root, env = self.index_binding_fixture()

        def change_index(_env):
            v.git(root, 'update-index', '--chmod=+x', 'tracked.txt')
            return {}

        with patch.object(v, 'tools_binding', side_effect=change_index):
            with self.assertRaisesRegex(v.Hold, 'Git index changed during source binding'):
                v.binding(root, env)

    def test_binding_rejects_index_snapshot_change(self):
        root, env = self.index_binding_fixture()
        original = v.git_index

        def change_snapshot(repo, *, index_file=None):
            rows = original(repo, index_file=index_file)
            index_file.write_bytes(b'changed snapshot')
            return rows

        with patch.object(v, 'git_index', side_effect=change_snapshot), \
                patch.object(v, 'sources', return_value=[]), patch.object(v, 'tools_binding', return_value={}):
            with self.assertRaisesRegex(v.Hold, 'Private Git index snapshot changed'):
                v.binding(root, env)

    def test_binding_uses_existing_inventory_for_split_index(self):
        root, env = self.index_binding_fixture()
        v.git(root, 'update-index', '--split-index')
        with patch.object(v, 'git', wraps=v.git) as git, patch.object(v, 'tools_binding', return_value={}):
            self.assertEqual(v.binding(root, env)['git_modes'], [['tracked.txt', '100644']])
        self.assertIn(('ls-files', '-z'), [call.args[1:] for call in git.call_args_list])

    def test_binding_detects_same_length_source_change_with_restored_mtime(self):
        root, env = self.index_binding_fixture()
        source = root / 'tracked.txt'
        previous = source.stat()
        original = v.sources

        def change_source(*args, **kwargs):
            inventory = original(*args, **kwargs)
            source.write_bytes(b'mutated!\n')
            os.utime(source, ns=(previous.st_atime_ns, previous.st_mtime_ns))
            return inventory

        with patch.object(v, 'sources', side_effect=change_source), patch.object(v, 'tools_binding', return_value={}):
            with self.assertRaisesRegex(v.Hold, 'Source changed before Git blob projection'):
                v.binding(root, env)

    def test_git_projection_holds_before_external_filters(self):
        root = self.work / 'checkout'
        root.mkdir()
        v.git(root, 'init', '--quiet')
        (root / '.gitattributes').write_bytes(b'*.txt filter=external\n')
        (root / 'entry.txt').write_bytes(b'fixture\n')
        with self.assertRaisesRegex(v.Hold, 'external clean filters'):
            v.git_blobs(root, v.sources(root), self.work)
        for name in ('unset', 'unspecified'):
            with self.subTest(driver=name):
                (root / '.gitattributes').write_text('*.txt filter=' + name + '\n', encoding='utf-8')
                v.git(root, 'config', 'filter.' + name + '.clean', 'printf invoked > filter-invoked; cat')
                with self.assertRaisesRegex(v.Hold, 'could not project source blobs safely'):
                    v.git_blobs(root, v.sources(root), self.work)
                self.assertFalse((root / 'filter-invoked').exists())

    def test_ancestor_link_holds_before_source_read_or_git_projection(self):
        root = self.work / 'checkout'
        parent = root / 'parent'
        nested = parent / 'nested'
        nested.mkdir(parents=True)
        name = 'parent/nested/test.txt'
        (root / name).write_bytes(b'local fixture\n')
        v.git(root, 'init', '--quiet')
        v.git(root, 'add', name)
        accepted = v.sources(root)
        spare = self.work / 'spare'
        parent.rename(spare)
        try:
            parent.symlink_to(spare, target_is_directory=True)
        except OSError as error:
            if os.name == 'nt' and error.winerror == 1314:
                self.skipTest('Windows symlink creation is unavailable to the test account')
            raise
        with v.source_boundary(root) as boundary:
            with patch.object(v.os, 'fdopen', side_effect=AssertionError('source opened for reading')):
                with self.assertRaisesRegex(v.Hold, 'Source parent'):
                    with v.source_file(root, boundary, name):
                        self.fail('must not reach the reader')
        with patch.object(v, 'project_mirror_blobs', side_effect=AssertionError('Git projection must not start')):
            with self.assertRaises(v.Hold):
                v.git_blobs(root, accepted, self.work)
        with self.assertRaises(v.Hold):
            v.sources(root)

    def test_git_projection_checks_same_bytes_and_uses_private_copy(self):
        root = self.work / 'checkout'
        root.mkdir()
        v.git(root, 'init', '--quiet')
        file = root / 'test.txt'
        file.write_bytes(b'inspected\n')
        accepted = v.sources(root)
        with patch.object(v, 'project_mirror_blobs', wraps=v.project_mirror_blobs) as project:
            self.assertEqual(v.git_blobs(root, accepted, self.work),
                             [['test.txt', v.git(root, 'hash-object', 'test.txt').decode().strip()]])
            mirror, git_dir, inventory = project.call_args.args
            self.assertEqual(mirror.parent, self.work)
            self.assertFalse(mirror.exists())
            self.assertEqual(git_dir, v.git(root, 'rev-parse', '--absolute-git-dir').decode().strip())
            self.assertEqual(inventory, accepted)
        (root / '.gitattributes').write_bytes(b'*.txt text eol=lf\n')
        with self.assertRaisesRegex(v.Hold, 'Unbound Git attribute file'):
            v.git_blobs(root, accepted, self.work)
        accepted = v.sources(root)
        file.write_bytes(b'changed\n')
        with self.assertRaisesRegex(v.Hold, 'Source changed before Git blob projection'):
            v.git_blobs(root, accepted, self.work)

    @unittest.skipUnless(os.name == 'posix', 'Native snapshot deletion contract')
    def test_native_deletion_preserves_unrelated_files_and_rejects_links(self):
        snapshot_spec = importlib.util.spec_from_file_location(
            'snapshot', Path(__file__).with_name('validate-snapshot.py'))
        snapshot = importlib.util.module_from_spec(snapshot_spec)
        snapshot_spec.loader.exec_module(snapshot)
        (self.work / 'dir').mkdir()
        (self.work / 'dir/obsolete').write_bytes(b'old')
        keep = self.work / 'keep'
        keep.write_bytes(b'keep')
        v.remove_native_deletions(self.work, ['dir/obsolete', 'missing/obsolete'], snapshot)
        self.assertFalse((self.work / 'dir/obsolete').exists())
        self.assertFalse((self.work / 'missing').exists())
        alias = self.work / 'dir/alias'
        alias.symlink_to(keep)
        with self.assertRaisesRegex(v.Hold, 'regular file'):
            v.remove_native_deletions(self.work, ['dir/alias'], snapshot)
        self.assertTrue(alias.is_symlink())
        self.assertEqual(keep.read_bytes(), b'keep')

    def test_missing_and_manipulated_logs_rejected(self):
        path, _, current, steps = self.proof()
        (path.parent / 'actual.log').write_text('forged', encoding='utf-8')
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, v.digest(path), current, steps)
        (path.parent / 'actual.log').unlink()
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, v.digest(path), current, steps)

    def test_admission_reads_each_evidence_file_once(self):
        path, data, current, steps = self.proof()
        nested = path.parent / 'native-evidence'
        nested.mkdir()
        (nested / 'candidate.log').write_bytes(b'native output')
        data['artifacts'] = v.artifact_inventory(path.parent)
        path.write_text(json.dumps(data), encoding='utf-8')
        expected = v.digest(path), path.stat().st_size
        with patch.object(v, 'source_file', wraps=v.source_file) as opened, \
                patch.object(v.hashlib, 'file_digest', wraps=v.hashlib.file_digest) as hashed, \
                patch.object(v, 'load', side_effect=AssertionError('must use the admitted summary bytes')):
            self.assertEqual(self.verify_synthetic_evidence(path, expected[0], current, steps), expected)
        self.assertEqual([call.args[-1] for call in opened.call_args_list],
                         ['summary.json'] + [name for name, _ in data['artifacts']])
        self.assertEqual(hashed.call_count, len(data['artifacts']))
        path.write_bytes(b'new summary after the admission')
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, expected[0], current, steps)

    def test_evidence_rejects_unbound_paths_and_link_artifacts(self):
        path, data, current, steps = self.proof()
        artifact = path.parent / 'actual.log'
        outside = self.work / artifact.name
        outside.write_bytes(artifact.read_bytes())
        for unbound in (str(outside), '../actual.log'):
            with self.subTest(path=unbound):
                data['artifacts'] = [[unbound, v.digest(outside)]]
                path.write_text(json.dumps(data), encoding='utf-8')
                with self.assertRaises(v.Hold):
                    self.verify_synthetic_evidence(path, v.digest(path), current, steps)
        data['artifacts'] = [['actual.log', v.digest(outside)]]
        path.write_text(json.dumps(data), encoding='utf-8')
        artifact.unlink()
        try:
            artifact.symlink_to(outside)
        except OSError:
            if os.name != 'nt':
                raise
            real_stat = v.source_stat

            def reparse_stat(parent, leaf):
                if leaf == 'actual.log':
                    return type('ReparseMetadata', (), {'st_file_attributes': 0x400})()
                return real_stat(parent, leaf)

            with patch.object(v, 'source_stat', side_effect=reparse_stat), self.assertRaises(v.Hold):
                self.verify_synthetic_evidence(path, v.digest(path), current, steps)
        else:
            with self.assertRaises(v.Hold):
                self.verify_synthetic_evidence(path, v.digest(path), current, steps)

    def test_evidence_drift_during_artifact_read_is_rejected(self):
        path, _, current, steps = self.proof()
        expected = v.digest(path)
        file_digest = v.hashlib.file_digest

        def hash_then_change(stream, algorithm):
            result = file_digest(stream, algorithm)
            with (path.parent / 'actual.log').open('ab') as output:
                output.write(b'changed after hashing')
            return result

        with patch.object(v.hashlib, 'file_digest', side_effect=hash_then_change), \
                self.assertRaisesRegex(v.Hold, 'Evidence changed while reading'):
            self.verify_synthetic_evidence(path, expected, current, steps)

    def test_failed_timeout_or_incomplete_matrix_rejected(self):
        path, data, current, steps = self.proof()
        for result in ([], [{'name': 'tests', 'status': 'FAIL', 'exit_code': 1}],
                       [{'name': 'tests', 'status': 'PASS', 'exit_code': 0, 'timed_out': True}]):
            data['results'] = result
            path.write_text(json.dumps(data), encoding='utf-8')
            with self.assertRaises(v.Hold):
                self.verify_synthetic_evidence(path, v.digest(path), current, steps)

    def test_duplicate_json_rejected(self):
        path = self.work / 'duplicate.json'
        path.write_text('{"status":"FAIL","status":"PASS"}', encoding='utf-8')
        with self.assertRaises(v.Hold):
            v.load(path)

    def test_fast_test_only_is_focused_and_unknown_changes_are_conservative(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        focused = v.plan('FAST', ['internal/version/read_test.go'], self.work, self.work, tools,
                         packages=['./internal/version'])
        self.assertEqual(focused[-1]['argv'], ['go', 'test', '-json', './internal/version'])
        broad = v.plan('FAST', ['scripts/unknown.go'], self.work, self.work, tools)
        self.assertEqual(broad[-1]['argv'][-1], './...')
        with self.assertRaises(v.Hold):
            v.plan('FAST', [], self.work, self.work, tools)

    def test_inventory_selection_covers_server_sources_and_declared_helpers(self):
        project = Path(__file__).resolve().parents[1]
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        manifest = project / v.NATIVE_INVENTORY_HELPERS
        helpers = json.loads(manifest.read_bytes())
        inventory = {'sources': [[name, v.digest(project / name), (project / name).stat().st_mode & 0o777]
                                 for name in (v.NATIVE_INVENTORY_HELPERS, *helpers)]}
        inputs = v.native_inventory_inputs(project, inventory)
        helper = 'internal/protocol/mcp.go'
        self.assertIn(helper, inputs)
        for path, packages in (('cmd/server/audit_wire_test.go', ['./cmd/server']),
                               (helper, ['./internal/protocol']),
                               ('internal/mcp/revision/revision.go', ['./internal/mcp/revision'])):
            with self.subTest(path=path):
                steps = v.plan('CANDIDATE', [path], project, self.work, tools,
                               packages=packages, inventory_inputs=inputs)
                self.assertEqual(steps[0]['name'], 'mcp-inventory')
                self.assertEqual(steps[0]['argv'], ['go', 'test', '-json', '-run',
                                                  '^TestCoverageInventoryMatchesActiveSource$', './cmd/mcpcheck'])
                self.assertNotIn('coverage', {step['name'] for step in steps})

        steps = v.plan('FAST', ['internal/version/read_test.go'], project, self.work, tools,
                       packages=['./internal/version'], inventory_inputs=inputs)
        self.assertEqual([step['name'] for step in steps], ['focused-tests'])
        steps = v.plan('FAST', ['cmd/mcpcheck/main.go'], project, self.work, tools, inventory_inputs=inputs)
        self.assertEqual(steps[0]['argv'], ['go', 'test', '-json', './cmd/mcpcheck'])
        self.assertNotIn('focused-tests', {step['name'] for step in steps})

        missing_helper = {'sources': [row for row in inventory['sources'] if row[0] != helper]}
        unknown = v.native_inventory_inputs(project, missing_helper)
        self.assertIsNone(unknown)
        steps = v.plan('CANDIDATE', ['internal/version/read_test.go'], project, self.work, tools,
                       packages=['./internal/version'], inventory_inputs=unknown)
        self.assertEqual(steps[0]['name'], 'mcp-inventory')
        self.assertIn('coverage', {step['name'] for step in steps})

    def test_inventory_failure_stops_candidate_before_other_gates(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        current = {'tools': tools, 'sources': [[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]]}
        failure = {'status': 'FAIL', 'exit_code': 1, 'timed_out': False, 'seconds': 0}
        with patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'deleted_sources', return_value=[]), \
                patch.object(v, 'change_scopes', return_value={'scripts/validation.py': 'validation-infrastructure'}), \
                patch.object(v, 'verify_git_postimage'), patch.object(v, 'needs_native', return_value=False), \
                patch.object(v, 'run_process', return_value=failure) as process, contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(v.main(['--mode', 'CANDIDATE', '--work-root', str(self.work)]), 2)
        process.assert_called_once()
        self.assertEqual(process.call_args.args[2], 'mcp-inventory')
        summary = v.load(next(self.work.glob('validation-*/summary.json')))
        self.assertEqual(summary['status'], 'FAIL')
        self.assertEqual([row['name'] for row in summary['results']], ['mcp-inventory'])
        for gate in ('coverage', 'mcp', v.NATIVE_DIRECTORY_GATE):
            self.assertEqual(summary['gates'][gate]['state'], 'BLOCKED')

    def test_candidate_retains_distinct_gates(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        steps = v.plan('CANDIDATE', [], self.work, self.work, tools)
        names = {s['name'] for s in steps}
        self.assertTrue({'coverage', 'mcp', 'vet', 'lint', 'format', 'build', 'smoke-read', 'startup-negative', 'shell-fixtures'} <= names)
        self.assertEqual('race' in names, os.name != 'nt')
        self.assertEqual([s for s in steps if s['name'].startswith('documentation')], [{
            'name': 'documentation-wrapper' if os.name == 'nt' else 'documentation',
            'argv': (['pwsh', '-NoProfile', '-NonInteractive', '-File', 'scripts/Test-DocumentationConsistency.ps1']
                     if os.name == 'nt' else ['go', 'run', './cmd/doccheck']),
            'heavy': False,
        }])
        self.assertEqual('snapshot-fixtures' in names, os.name == 'nt')

    def line_ending_checkout(self):
        root = self.work / 'checkout'
        root.mkdir()
        text = b'alpha\nbeta\n'
        inputs = {
            '.gitattributes': (b'* text=auto\npinned.txt text eol=lf\nforced.txt text eol=crlf\n'
                               b'binary.txt -text\n'),
            'README.md': b'# Readme\nExisting prose\n',
            'plain': text,
            'LICENSE': text,
            'assets/branding/scope.svg': b'<svg xmlns="http://www.w3.org/2000/svg">\n</svg>\n',
            'scripts/testdata/smoke-read.txt': text,
            'vendor/modules.txt': text,
            'pinned.txt': text,
            'forced.txt': text,
            'binary.txt': b'binary\x00\nfixture\n',
            'bom.txt': b'\xef\xbb\xbfalpha\nbeta\n',
            'no-final-newline': b'alpha\nbeta',
        }
        v.git(root, 'init', '--quiet')
        for key, value in (('core.autocrlf', 'false'), ('core.eol', 'lf'),
                           ('core.filemode', 'false'), ('core.safecrlf', 'false')):
            v.git(root, 'config', key, value)
        for name, body in inputs.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
        v.git(root, 'add', '.')
        v.git(root, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
              '-c', 'commit.gpgsign=false', 'commit', '-qm', 'Fixture base')
        base = v.git(root, 'rev-parse', 'HEAD').decode().strip()

        def bind():
            with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'validation_helpers', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})

        lf = bind()
        v.git(root, 'config', 'core.autocrlf', 'true')
        for name in inputs:
            (root / name).unlink()
        v.git(root, 'checkout-index', '--all')
        return root, base, inputs, lf, bind

    def test_git_checkout_line_endings_do_not_expand_the_documentation_scope(self):
        root, base, inputs, lf, bind = self.line_ending_checkout()
        (root / 'bom.txt').write_bytes(inputs['bom.txt'])
        paths = ('plain', 'LICENSE', 'assets/branding/scope.svg', 'scripts/testdata/smoke-read.txt',
                 'vendor/modules.txt', 'no-final-newline', 'forced.txt')
        for name in paths:
            with self.subTest(path=name):
                self.assertEqual((root / name).read_bytes(), inputs[name].replace(b'\n', b'\r\n'))
        self.assertEqual((root / 'binary.txt').read_bytes(), inputs['binary.txt'])
        self.assertEqual((root / 'pinned.txt').read_bytes(), inputs['pinned.txt'])
        crlf = bind()
        self.assertEqual(lf['git_blobs'], crlf['git_blobs'])
        self.assertNotEqual(v.identity(v.phase_binding(lf, 'documentation-wrapper')),
                            v.identity(v.phase_binding(crlf, 'documentation-wrapper')))
        self.assertEqual(v.change_scopes(root, crlf, base), {})
        self.assertEqual(v.change_scopes(root, crlf, base, ('plain',)), {'plain': 'unknown'})
        (root / 'README.md').write_bytes(inputs['README.md'] + b'More prose\n')
        self.assertEqual(v.git(root, 'diff', '--name-only', '-z'), b'README.md\0')
        self.assertEqual(v.change_scopes(root, bind(), base), {'README.md': 'documentation-contract'})

    def test_git_checkout_scope_rejects_unproven_line_ending_exceptions(self):
        root, base, inputs, _, bind = self.line_ending_checkout()
        (root / 'bom.txt').write_bytes(inputs['bom.txt'])
        valid = bind()
        for name, replacement, same_git_blob in (
                ('plain', b'alpha\r\nbeta\n', True),
                ('plain', b'alpha\rbeta\n', False),
                ('pinned.txt', b'alpha\r\nbeta\r\n', True),
                ('binary.txt', b'binary\x00\r\nfixture\r\n', False),
                ('bom.txt', b'\xef\xbb\xbfalpha\r\nbeta\r\n', True),
                ('plain', b'alpha\r\nbeta', False),
                ('plain', 'alpha\r\nbeta\r\n'.encode('utf-16le'), False),
                ('vendor/modules.txt', b'alpha\r\nchanged\r\n', False),
                ('scripts/testdata/smoke-read.txt', b'alpha\r\nchanged\r\n', False),
        ):
            path = root / name
            before = path.read_bytes()
            with self.subTest(path=name, replacement=replacement):
                path.write_bytes(replacement)
                try:
                    changed = bind()
                    self.assertEqual(dict(changed['git_blobs'])[name] == dict(valid['git_blobs'])[name], same_git_blob)
                    self.assertIn(name, v.change_scopes(root, changed, base))
                finally:
                    path.write_bytes(before)
        attributes = root / '.git/info/attributes'
        for rule in ('text=unknown', '-text', 'ident', 'filter=outside', 'working-tree-encoding=UTF-8', 'crlf'):
            with self.subTest(attribute=rule):
                attributes.write_text('plain ' + rule + '\n', encoding='utf-8')
                self.assertIn('plain', v.change_scopes(root, valid, base))
        attributes.unlink()
        v.git(root, 'config', 'core.autocrlf', 'input')
        self.assertIn('plain', v.change_scopes(root, valid, base))
        self.assertNotIn('forced.txt', v.change_scopes(root, valid, base))
        v.git(root, 'config', 'core.autocrlf', 'true')
        v.git(root, 'update-index', '--chmod=+x', '--', 'plain')
        self.assertEqual(v.change_scopes(root, bind(), base)['plain'], 'unknown-mode-change')
        v.git(root, 'update-index', '--chmod=-x', '--', 'plain')
        raw = (root / 'plain').read_bytes()
        (root / 'plain').write_bytes(raw.replace(b'alpha', b'other'))
        with self.assertRaisesRegex(v.Hold, 'Source changed during scope selection'):
            v.change_scopes(root, valid, base)
        (root / 'plain').unlink()
        (root / 'plain').mkdir()
        with self.assertRaisesRegex(v.Hold, 'Nonregular source input'):
            v.change_scopes(root, valid, base)

    def test_scopes_use_the_bound_postimage_and_git_base(self):
        root = self.work / 'checkout'
        root.mkdir()
        initial = {
            'README.md': b'# Readme\nExisting prose\n',
            'BACKLOG.md': b'# Backlog\nPlanned\n',
            'docs/guide.md': b'# Guide\n[Readme](../README.md)\n',
            'docs/protocol.md': b'# Protocol\nInitial runtime input\n',
            'docs/embedded/input.md': b'# Embedded input\nInitial bytes\n',
            'docs/embedded/resource.go': b'package resource\nimport _ "embed"\n\t //go:embed *.md\nvar body string\n',
            'docs/generated/reference.md': b'# Generated reference\nInitial bytes\n',
            'CHANGELOG.md': b'# Changelog\n\n## [Unreleased]\n',
            'VERSION': b'0.4.0\n',
            'cmd/releaseaudit/publication.go': b'package main\n',
            'cmd/doccheck/main.go': b'package main\n',
            'cmd/server/server_boot.go': b'package main\nconst input = "docs/protocol.md"\n',
            'internal/benchmark/statistics.go': b'package benchmark\n',
            'internal/version/version_test.go': b'package version\n',
            'internal/security/route.go': b'package security\n',
            'vendor/modules.txt': b'# Inventory\n',
        }
        v.git(root, 'init', '--quiet')
        v.git(root, 'config', 'core.autocrlf', 'false')
        v.git(root, 'config', 'core.filemode', 'false')
        for name, payload in initial.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(payload)
        v.git(root, 'add', '.')
        v.git(root, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
              '-c', 'commit.gpgsign=false', 'commit', '-qm', 'Fixture base')
        base = v.git(root, 'rev-parse', 'HEAD').decode().strip()

        def detect(extra=()):
            with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'validation_helpers', return_value={}):
                current = v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
            v.verify_git_postimage(root, current, base)
            return v.change_scopes(root, current, base, extra)

        cases = {
            'README.md': 'documentation-contract',
            'BACKLOG.md': 'documentation',
            'docs/guide.md': 'documentation',
            'docs/protocol.md': 'technical-documentation',
            'docs/embedded/input.md': 'technical-documentation',
            'docs/generated/reference.md': 'technical-documentation',
            'cmd/releaseaudit/publication.go': 'release-tool',
            'cmd/doccheck/main.go': 'development-tool',
            'cmd/server/server_boot.go': 'host-lifecycle',
            'internal/benchmark/statistics.go': 'product',
            'internal/version/version_test.go': 'product-test',
            'internal/security/route.go': 'platform-security',
            'vendor/modules.txt': 'unknown',
            'VERSION': 'release-freeze',
        }
        for name, scope in cases.items():
            with self.subTest(path=name):
                (root / name).write_bytes(initial[name] + b'Edited\n')
                try:
                    self.assertEqual(detect(), {name: scope})
                finally:
                    (root / name).write_bytes(initial[name])
        (root / 'docs/guide.md').write_bytes(b'# Guide\n[Backlog](../BACKLOG.md)\n![Example](images/diagram.png)\n')
        artwork = root / 'docs/images/diagram.png'
        artwork.parent.mkdir()
        artwork.write_bytes(b'\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDRfixture')
        (root / 'cmd/releaseaudit/publication.go').write_bytes(b'package main\n// Changed\n')
        self.assertEqual(detect(['README.md']), {'docs/guide.md': 'documentation',
                         'docs/images/diagram.png': 'documentation', 'README.md': 'documentation-contract',
                         'cmd/releaseaudit/publication.go': 'release-tool'})
        artwork.write_bytes(b'#!/usr/bin/env bash\n')
        self.assertEqual(detect()['docs/images/diagram.png'], 'unknown')
        (root / 'docs/protocol.md').unlink()
        v.git(root, 'add', '-u', '--', 'docs/protocol.md')
        self.assertEqual(detect()['docs/protocol.md'], 'technical-documentation')
        (root / 'docs/guide.md').unlink()
        self.assertEqual(detect()['docs/guide.md'], 'documentation')
        (root / 'docs/new.md').write_bytes(b'# New guide\n')
        self.assertEqual(detect()['docs/new.md'], 'documentation')
        v.git(root, 'update-index', '--chmod=+x', 'BACKLOG.md')
        self.assertEqual(detect()['BACKLOG.md'], 'unknown-mode-change')
        (root / 'CHANGELOG.md').write_bytes(initial['CHANGELOG.md'] + b'\n## [0.4.1] - 2026-01-01\n')
        self.assertEqual(detect()['CHANGELOG.md'], 'release-freeze')

    def test_diagram_scope_requires_safe_referenced_content(self):
        root = self.work / 'checkout'
        root.mkdir()
        v.git(root, 'init', '--quiet')
        v.git(root, 'config', 'core.autocrlf', 'false')
        v.git(root, 'config', 'core.filemode', 'false')
        v.git(root, 'config', 'core.safecrlf', 'false')
        diagram = 'assets/diagrams/existing.svg'
        branding = 'assets/branding/scope.svg'
        invalid_base = 'assets/diagrams/formerly-invalid.svg'
        logo = b'<svg xmlns="http://www.w3.org/2000/svg">\n</svg>\n'
        changed_logo = logo.replace(b'</svg>', b'<title>Updated</title></svg>')
        base_readme = (b'# Example\n![Existing diagram](assets/diagrams/existing.svg)\n'
                       b'![Existing branding](assets/branding/scope.svg)\n'
                       b'![Invalid base](assets/diagrams/formerly-invalid.svg)\n')
        initial = {diagram: logo, branding: logo, invalid_base: b'not SVG\n', 'README.md': base_readme,
                   '.gitattributes': b'* text=auto\n*.md text eol=lf\n.gitattributes text eol=lf\n'}
        for name, body in initial.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
        v.git(root, 'add', '.')
        v.git(root, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
              '-c', 'commit.gpgsign=false', 'commit', '-qm', 'Fixture diagrams')
        base = v.git(root, 'rev-parse', 'HEAD').decode().strip()

        def bind():
            with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'validation_helpers', return_value={}):
                return v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})

        def classify():
            return v.change_scopes(root, bind(), base)

        (root / diagram).write_bytes(changed_logo)
        scopes = classify()
        self.assertEqual(scopes, {diagram: 'documentation'})
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        plan = v.plan('CANDIDATE', list(scopes), root, self.work, tools, scopes=scopes)
        self.assertEqual([row['name'] for row in plan],
                         ['documentation-wrapper' if os.name == 'nt' else 'documentation'])
        self.assertFalse(v.needs_native('CANDIDATE', scopes))
        (root / diagram).write_bytes(logo)

        for bad in (b'not SVG\n', b'<!DOCTYPE svg [<!ENTITY x "x">]>\n' + logo,
                    b'<html xmlns="http://www.w3.org/2000/svg"/>\n'):
            with self.subTest(svg=bad):
                (root / diagram).write_bytes(bad)
                self.assertEqual(classify(), {diagram: 'unknown'})
        (root / diagram).write_bytes(logo)
        (root / invalid_base).write_bytes(logo)
        self.assertEqual(classify(), {invalid_base: 'unknown'})
        (root / invalid_base).write_bytes(initial[invalid_base])
        (root / branding).write_bytes(changed_logo)
        self.assertEqual(classify(), {branding: 'documentation'})
        (root / branding).write_bytes(logo)

        new = 'assets/diagrams/new.svg'
        outside = 'assets/diagrams-other/nearby.svg'
        (root / outside).parent.mkdir()
        (root / outside).write_bytes(logo)
        (root / new).write_bytes(logo)
        self.assertEqual(classify(), {new: 'unknown', outside: 'unknown'})
        readme = root / 'README.md'
        readme.write_bytes(base_readme + b'![New](assets/diagrams/new.svg)\n![Nearby](assets/diagrams-other/nearby.svg)\n')
        self.assertEqual(classify(), {new: 'documentation', outside: 'unknown', 'README.md': 'documentation-contract'})
        (root / outside).unlink()
        (root / new).unlink()
        readme.write_bytes(base_readme)

        v.git(root, 'config', 'core.autocrlf', 'true')
        old = bind()
        (root / diagram).write_bytes(logo.replace(b'\n', b'\r\n'))
        current = bind()
        self.assertEqual(dict(current['git_blobs'])[diagram], dict(old['git_blobs'])[diagram])
        self.assertNotEqual(v.identity(current), v.identity(old))
        self.assertEqual(v.change_scopes(root, current, base), {})
        attributes = root / '.git/info/attributes'
        attributes.write_text(diagram + ' filter=outside\n', encoding='utf-8')
        with self.assertRaisesRegex(v.Hold, 'external clean filters'):
            bind()
        attributes.unlink()
        v.git(root, 'update-index', '--chmod=+x', '--', diagram)
        self.assertEqual(classify(), {diagram: 'unknown-mode-change'})
        v.git(root, 'update-index', '--chmod=-x', '--', diagram)
        (root / diagram).unlink()
        (root / diagram).mkdir()
        with self.assertRaisesRegex(v.Hold, 'Nonregular source input'):
            bind()
        with self.assertRaises(v.Hold):
            v.source_parts('assets/diagrams/../escape.svg')

    def test_two_parent_postimage_supports_publish_with_a_separate_pr_base(self):
        root = self.work / 'checkout'
        root.mkdir()
        v.git(root, 'init', '--quiet')
        v.git(root, 'config', 'core.autocrlf', 'false')
        workflow = root / v.CI_WORKFLOW
        workflow.parent.mkdir(parents=True)
        workflow.write_bytes((Path(__file__).resolve().parents[1] / v.CI_WORKFLOW).read_bytes())
        commit = ('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        v.git(root, 'add', '.')
        v.git(root, *commit, 'Fixture common base')
        common = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        (root / 'first.txt').write_bytes(b'Published head\n')
        v.git(root, 'add', '--', 'first.txt')
        v.git(root, *commit, 'Fixture published head')
        first = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        v.git(root, 'checkout', '--quiet', '--detach', common)
        (root / 'second.txt').write_bytes(b'Advanced PR base\n')
        v.git(root, 'add', '--', 'second.txt')
        v.git(root, *commit, 'Fixture advanced base')
        second = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        v.git(root, 'checkout', '--quiet', '--detach', first)
        v.git(root, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
              'merge', '--no-commit', '--no-ff', '--no-edit', second)
        (root / 'correction.txt').write_bytes(b'Own correction\n')
        v.git(root, 'add', '--', 'correction.txt')
        with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'validation_helpers', return_value={}):
            current = v.binding(root, {'FLASHGATE_WORK_ROOT': str(self.work)})
        v.verify_git_postimage(root, current, first)
        self.assertEqual(v.git(root, 'rev-parse', 'MERGE_HEAD').decode().strip(), second)

        v.git(root, *commit, 'Fixture convergence')
        head = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        self.assertEqual(v.git(root, 'show', '-s', '--format=%P', head).decode().split(), [first, second])
        tree = v.git(root, 'rev-parse', 'HEAD^{tree}').decode().strip()
        v.verify_git_postimage(root, current, first)
        self.assertEqual(v.git_tree(root, head), v.projected_git_entries(current))

        path, proof, _, steps = self.proof()
        proof.update(schema=v.LOCAL_EVIDENCE_SCHEMA, mode='CANDIDATE', scopes={}, deleted_sources=[],
                     integration=v.integration_requirements(current), binding=current,
                     binding_sha256=v.identity(current), source_base=first)
        path.write_text(json.dumps(proof), encoding='utf-8')
        hosted = self.work / 'hosted.json'
        hosted.write_text(json.dumps(self.hosted_fixture(head, second, tree)), encoding='utf-8')
        args = ['--mode', 'PUBLISH', '--work-root', str(self.work), '--evidence', str(path),
                '--evidence-sha256', v.digest(path), '--hosted-readback', str(hosted),
                '--hosted-readback-sha256', v.digest(hosted), '--hosted-pr-base', second, '--hosted-pr-number', '42']
        with patch.object(v, '__file__', str(root / 'scripts/validation.py')), \
                patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'change_scopes', return_value={}), patch.object(v, 'plan', return_value=steps), \
                patch.object(v, 'needs_native', return_value=False), patch.object(v, 'verify_classic_review'), \
                patch.object(v, 'run_process', side_effect=AssertionError('no quality process')), \
                contextlib.redirect_stdout(io.StringIO()) as output:
            self.assertEqual(v.main(args), 0)
        state = json.loads(output.getvalue())
        self.assertEqual(state['integration']['base'], second)
        self.assertEqual(state['integration']['merge_tree'], tree)
        self.assertEqual(state['quality_processes_started'], 0)
        self.assertIs(state['external_operations_authorized'], False)

    def test_plan_unions_documentation_release_tool_and_product(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        def gates(mode, scopes, packages=None):
            return {row['name']: row['argv'] for row in
                    v.plan(mode, list(scopes), self.work, self.work, tools, scopes=scopes, packages=packages)}

        docs = {'docs/testing.md': 'documentation'}
        readme = {'README.md': 'documentation-contract'}
        release = {'cmd/releaseaudit/publication.go': 'release-tool'}
        product = {'cmd/server/run.go': 'product'}
        for mode in ('FAST', 'CANDIDATE'):
            with self.subTest(mode=mode):
                documentation = gates(mode, docs)
                self.assertTrue(v.DOCUMENT_GATES.intersection(documentation))
                self.assertFalse({'coverage', 'mcp', 'build', 'race', 'shell', 'focused-tests'}.intersection(documentation))
                focused = gates(mode, release)
                self.assertIn('release-audit', focused)
                self.assertEqual(focused['focused-tests'][-1], './cmd/releaseaudit')
                self.assertFalse({'coverage', 'build', 'mcp'}.intersection(focused))
                mixed = gates(mode, {**docs, **release})
                self.assertEqual(set(mixed), set(documentation) | set(focused))
                self.assertIn('./cmd/releaseaudit', mixed['focused-tests'])
        for mode in ('FAST', 'CANDIDATE'):
            self.assertEqual(set(gates(mode, readme)), {next(iter(gates(mode, docs))), 'release-doc-contract'})
        bounded = gates('CANDIDATE', product, ['./cmd/server'])
        self.assertIn('focused-tests', bounded)
        self.assertFalse({'coverage', 'mcp', 'build', 'shell-fixtures'} & bounded.keys())
        for path in ('cmd/server/native_directory_acceptance_test.go', 'cmd/server/resource_wire_test.go',
                     'cmd/mcpcheck/native_directory.go'):
            self.assertEqual(v.path_scope(path), 'validation-infrastructure')
            self.assertNotIn(v.NATIVE_DIRECTORY_GATE, gates('FAST', {path: v.path_scope(path)}))
            self.assertIn(v.NATIVE_DIRECTORY_GATE, gates('CANDIDATE', {path: v.path_scope(path)}))
        self.assertNotIn(v.NATIVE_DIRECTORY_GATE, gates('CANDIDATE', docs))
        unknown = {'path': 'unknown'}
        directory = next(row for row in v.plan('CANDIDATE', list(unknown), self.work, self.work, tools,
                                               scopes=unknown) if row['name'] == v.NATIVE_DIRECTORY_GATE)
        self.assertTrue(directory['heavy'])
        self.assertEqual(directory['argv'], ['go', 'run', '-mod=vendor', './cmd/mcpcheck', '-native-directory',
                                             '-report', str(self.work / v.NATIVE_DIRECTORY_REPORT)])
        self.assertEqual(v.resume_step(directory, self.work)['argv'][-1], '<run>/' + v.NATIVE_DIRECTORY_REPORT)
        files = v.required_gate_files(v.NATIVE_DIRECTORY_GATE, v.platform.system())
        self.assertTrue({v.NATIVE_DIRECTORY_REPORT, v.NATIVE_DIRECTORY_REPORT + '.tests.jsonl'} <= files)
        for scope in ('unknown', 'release-freeze', 'validation-infrastructure'):
            self.assertTrue({'coverage', 'mcp', 'shell', 'shell-fixtures', 'build'}
                            <= gates('CANDIDATE', {'fixture': scope}).keys())
        if os.name == 'nt':
            self.assertFalse(v.needs_native('CANDIDATE', docs))
            self.assertFalse(v.needs_native('CANDIDATE', readme))
            self.assertTrue(v.needs_native('CANDIDATE', release))
            self.assertFalse(v.needs_native('CANDIDATE', product, packages=['./cmd/server']))
            self.assertTrue(v.needs_native('CANDIDATE', product, packages=['./...']))

    def test_scoped_plan_retains_local_host_proof_and_hosted_product_gates(self):
        project = Path(__file__).resolve().parents[1]
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        server = ['./cmd/server']
        examples = (
            ('docs/documentation-style.md', 'documentation', None, False, False),
            ('internal/benchmark/statistics.go', 'product', ['./internal/benchmark'], False, False),
            ('cmd/server/testdata/mcp/2025-11-25-read.json', 'platform-security', server, True, False),
            ('internal/fs/list.go', 'platform-security', ['./internal/fs', './cmd/server'], True, False),
            ('internal/security/config_protection.go', 'platform-security', ['./internal/security'], True, False),
            ('internal/config/sections.go', 'platform-security', ['./internal/config'], True, False),
            ('internal/protocol/request.go', 'platform-security', ['./internal/protocol'], True, False),
            ('cmd/server/server_boot.go', 'host-lifecycle', server, True, False),
            ('cmd/server/tools_boot.go', 'host-lifecycle', server, True, False),
            ('cmd/server/process_exit.go', 'host-lifecycle', server, True, False),
            ('cmd/server/main.go', 'host-lifecycle', server, True, False),
            ('internal/audit/recorder.go', 'host-lifecycle', ['./internal/audit'], True, False),
            ('internal/roots/registry.go', 'platform-security', ['./internal/roots'], True, False),
            ('internal/rootdiscovery/application.go', 'platform-security', ['./internal/rootdiscovery'], True, False),
            ('internal/execution/dispatch.go', 'platform-security', ['./internal/execution'], True, False),
            ('internal/execution/authorization.go', 'platform-security', ['./internal/execution'], True, False),
            ('internal/operation/selection.go', 'platform-security', ['./internal/operation'], True, False),
            ('internal/strictjson/strictjson.go', 'platform-security', ['./internal/strictjson'], True, False),
            ('scripts/validation.py', 'validation-infrastructure', None, True, True),
            ('VERSION', 'release-freeze', None, True, True),
            ('.editorconfig', 'unknown', None, True, True),
        )
        for path, kind, packages, host, full in examples:
            with self.subTest(path=path):
                source = project / path
                self.assertTrue(source.is_file())
                actual_scope = (v.document_scope(path, source.read_bytes(), None, set(), set())
                                if kind == 'documentation' else v.path_scope(path))
                self.assertEqual(actual_scope, kind)
                scopes = {path: kind}
                steps = v.plan('CANDIDATE', [path], project, self.work, tools, scopes=scopes, packages=packages)
                gates = v.gate_dispositions(steps, scopes)
                planned = {step['name']: step['argv'] for step in steps}
                self.assertEqual(planned.keys() & set(v.BUILD_SMOKE_GATES),
                                 set(v.BUILD_SMOKE_GATES) if host else set())
                full_gates = {'coverage', 'mcp', v.NATIVE_DIRECTORY_GATE}
                self.assertEqual(planned.keys() & full_gates, full_gates if full else set())
                self.assertEqual(gates['race']['hosted_before_merge'], ['Linux race (amd64)', 'Linux race (arm64)'])
                self.assertEqual(
                    gates[v.NATIVE_DIRECTORY_GATE]['hosted_before_merge'],
                    [f'Native directory ({target})' for target in
                     ('windows-amd64', 'windows-arm64', 'linux-amd64', 'linux-arm64')])
                if packages:
                    self.assertEqual(planned['focused-tests'][3:], sorted(packages))
                if os.name == 'nt':
                    self.assertEqual(v.needs_native('CANDIDATE', scopes, packages=packages), host)
                else:
                    self.assertEqual('race' in planned, host)
                    if host and packages:
                        self.assertEqual(planned['race'][4:], sorted(packages))
                fast = v.plan('FAST', [path], project, self.work, tools, scopes=scopes, packages=packages)
                self.assertFalse(full_gates & {step['name'] for step in fast})
                if kind == 'validation-infrastructure':
                    self.assertIn('runner-regressions', {step['name'] for step in fast})
                    self.assertNotIn('focused-tests', {step['name'] for step in fast})

        path = 'internal/roots/registry.go'
        scopes = {path: v.path_scope(path)}
        with patch.object(v.subprocess, 'run', side_effect=OSError):
            packages = v.packages_for_plan('CANDIDATE', project, {}, {'tools': tools}, scopes, True)
        self.assertEqual(packages, ['./...'])
        steps = v.plan('CANDIDATE', [path], project, self.work, tools, scopes=scopes, packages=packages)
        names = {step['name'] for step in steps}
        self.assertTrue({'coverage', 'mcp', v.NATIVE_DIRECTORY_GATE, *v.BUILD_SMOKE_GATES} <= names)
        if os.name == 'nt':
            self.assertTrue(v.needs_native('CANDIDATE', scopes, packages=packages))
        else:
            self.assertIn('race', names)

    def test_dependency_selection_follows_test_imports_and_fixture_embeds(self):
        fixture = 'cmd/server/testdata/fixture.json'
        graph = [
            {'Dir': str(self.work / 'cmd/server'), 'ImportPath': 'example/server',
             'Imports': ['example/auth']},
            {'Dir': str(self.work / 'internal/auth'), 'ImportPath': 'example/auth'},
            {'Dir': str(self.work / 'internal/contract'), 'ImportPath': 'example/contract',
             'TestImports': ['example/auth'], 'XTestImports': ['example/server']},
            {'Dir': str(self.work / 'internal/other'), 'ImportPath': 'example/other'},
        ]
        completed = subprocess.CompletedProcess([], 0, stdout='\n'.join(map(json.dumps, graph)))
        with patch.object(v.subprocess, 'run', return_value=completed):
            self.assertEqual(v.fast_packages(self.work, {}, 'go', {'internal/auth/policy.go': 'platform-security'}),
                             ['./cmd/server', './internal/auth', './internal/contract'])
            self.assertEqual(v.fast_packages(self.work, {}, 'go', {fixture: 'platform-security'}),
                             ['./cmd/server', './internal/contract'])
        with patch.object(v.subprocess, 'run', side_effect=OSError):
            self.assertEqual(v.fast_packages(self.work, {}, 'go', {fixture: 'platform-security'}), ['./...'])

    def test_gate_preview_reuses_independent_shell_proof_and_invalidates_go_test_consumer(self):
        summary, target, original, steps, proof = self.resume_fixture(
            names=('shell', 'vet'), completed=('shell', 'vet'), status='PASS')
        test = 'internal/config/config_test.go'
        original['sources'].append([test, 'before', 420])
        original['git_blobs'].append([test, 'before'])
        original['git_modes'].append([test, '100644'])
        proof['binding_sha256'] = v.identity(original)
        summary.write_text(json.dumps(proof), encoding='utf-8')
        current = copy.deepcopy(original)
        current['sources'][-1][1] = 'after'
        current['git_blobs'][-1][1] = 'after'
        reused, invalidated, checkpoint = v.resume_results(
            summary, v.digest(summary), self.work, self.work, target, current, steps,
            'a' * 40, [], allow_native=False, native_probe=None, strict=True, preview=True)
        self.assertEqual(list(reused), ['shell'])
        self.assertIsNone(checkpoint)
        self.assertFalse(any(target.iterdir()))
        gates = v.gate_dispositions(steps, {test: 'platform-security'},
                                    reused.values(), invalidated, preview=True)
        self.assertEqual(gates['shell']['state'], 'REUSE_ELIGIBLE')
        self.assertIn('sources', gates['vet']['reason'])
        self.assertNotEqual(v.identity(original), v.identity(current))
        self.assertNotEqual(v.phase_binding(original, 'coverage'), v.phase_binding(current, 'coverage'))

    def test_benchmark_proof_changes_require_the_validation_matrix(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        for path in ('cmd/doccheck/benchmark_proof.go', 'cmd/doccheck/benchmark_proof_test.go',
                     'internal/gotest/evidence.go'):
            with self.subTest(path=path):
                scope = v.path_scope(path)
                self.assertEqual(scope, 'validation-infrastructure')
                gates = {row['name'] for row in v.plan(
                    'CANDIDATE', [path], self.work, self.work, tools,
                    scopes={path: scope}, integration_bound=True)}
                self.assertTrue({'runner-regressions', 'shell-fixtures', 'coverage', 'mcp',
                                 'build', 'smoke'} <= gates)
                if os.name == 'nt':
                    self.assertTrue(v.needs_native('CANDIDATE', {path: scope}))
                else:
                    self.assertIn('race', gates)

    def test_indirect_document_and_tool_consumers_remain_required_at_integration(self):
        root = self.work / 'checkout'
        root.mkdir()
        docs = root / 'docs'
        docs.mkdir()
        testing = docs / 'testing.md'
        testing.write_bytes(b'# Test\naccepted\n')
        (root / 'go.mod').write_text('module example.invalid/fixture\n\ngo 1.21\n', encoding='utf-8')
        package = root / 'cmd/server'
        package.mkdir(parents=True)
        (package / 'main.go').write_text('package main\n', encoding='utf-8')
        release_tool = root / 'cmd/releaseaudit/publication.go'
        release_tool.parent.mkdir()
        release_tool.write_text('package main\nconst publication = "accepted"\n', encoding='utf-8')
        workflow = root / v.CI_WORKFLOW
        workflow.parent.mkdir(parents=True)
        workflow.write_bytes((Path(__file__).resolve().parents[1] / v.CI_WORKFLOW).read_bytes())
        v.git(root, 'init', '--quiet')
        v.git(root, 'config', 'core.autocrlf', 'false')
        commit = ('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                  '-c', 'commit.gpgsign=false', 'commit', '-qm')
        v.git(root, 'add', '.')
        v.git(root, *commit, 'fixture base')
        base = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        env = v.environment(Path(os.environ['FLASHGATE_WORK_ROOT']))

        def bind():
            with patch.object(v, 'tools_binding', return_value=tools), patch.object(v, 'validation_helpers', return_value={}):
                return v.binding(root, env)

        def steps(scopes):
            return v.plan('CANDIDATE', list(scopes), root, self.work, tools, scopes=scopes)

        testing.write_bytes(b'#!/usr/bin/env bash\n')
        self.assertEqual(v.change_scopes(root, bind(), base), {'docs/testing.md': 'unknown'})
        testing.write_bytes(b'# Test\naccepted\n')

        # All consumers survive an ordinary new Git base. The document readers
        # build the path or enumerate it without a contiguous source path.
        (package / 'contract_test.go').write_bytes(b'''package main
import ("os"; "path/filepath"; "strings"; "testing")
func checkDoc(t *testing.T, path string) {
    t.Helper()
    data, err := os.ReadFile(path)
    if err != nil || !strings.Contains(string(data), "\\naccepted\\n") {
        t.Fatalf("document contract rejected: %v", err)
    }
}
func TestRelativeContract(t *testing.T) {
    checkDoc(t, filepath.Join("..", "..", "docs", "testing.md"))
}
func TestDynamicContract(t *testing.T) {
    dir := filepath.Join("..", "..", "docs")
    files, err := os.ReadDir(dir)
    if err != nil || len(files) != 1 { t.Fatalf("fixtures unavailable: %v", err) }
    checkDoc(t, filepath.Join(dir, files[0].Name()))
}
func TestPublisherConsumer(t *testing.T) {
    data, err := os.ReadFile(filepath.Join("..", "releaseaudit", "publication.go"))
    if err != nil || !strings.Contains(string(data), "accepted") {
        t.Fatalf("publisher contract rejected: %v", err)
    }
}
''')
        v.git(root, 'add', '.')
        v.git(root, *commit, 'add relative and dynamic readers')
        consumer_base = v.git(root, 'rev-parse', 'HEAD').decode().strip()
        prior = bind()
        go_executable = shutil.which('go', path=env['PATH'])
        if not go_executable:
            raise v.Hold('Required executable unavailable: go')
        go = [go_executable, 'test', '-count=1']

        def test_go(package_name):
            return subprocess.run([*go, package_name], cwd=root, env=env, capture_output=True, timeout=300)

        baseline = test_go('./cmd/server')
        self.assertEqual(baseline.returncode, 0, baseline.stdout + baseline.stderr)
        testing.write_bytes(b'# Test\nrejected\n')
        changed = bind()
        broken = test_go('./cmd/server')
        self.assertNotEqual(broken.returncode, 0)
        self.assertIn(b'FAIL: TestRelativeContract', broken.stdout)
        self.assertIn(b'FAIL: TestDynamicContract', broken.stdout)
        scopes = v.change_scopes(root, changed, consumer_base)
        self.assertEqual(scopes, {'docs/testing.md': 'documentation'})
        required = steps(scopes)
        self.assertTrue({row['name'] for row in required} <= v.DOCUMENT_GATES)
        integration = v.integration_requirements(changed)
        self.assertEqual(integration['state'], 'PENDING_HOSTED_CI')
        self.assertIn('Test (linux)', integration['jobs'])
        self.assertIn('Test (windows)', integration['jobs'])
        for name in ('coverage', 'race', 'shell', 'build'):
            self.assertNotEqual(v.phase_binding(prior, name), v.phase_binding(changed, name))

        testing.write_bytes(b'# Test\naccepted\n')
        release_tool.write_text('package main\nconst publication = "rejected"\n', encoding='utf-8')
        selected = test_go('./cmd/releaseaudit')
        self.assertEqual(selected.returncode, 0, selected.stdout + selected.stderr)
        missed = test_go('./cmd/server')
        self.assertNotEqual(missed.returncode, 0)
        self.assertIn(b'FAIL: TestPublisherConsumer', missed.stdout)
        tool_candidate = bind()
        tool_scope = v.change_scopes(root, tool_candidate, consumer_base)
        self.assertEqual(tool_scope, {'cmd/releaseaudit/publication.go': 'release-tool'})
        tool_plan = steps(tool_scope)
        self.assertIn('focused-tests', {row['name'] for row in tool_plan})
        self.assertNotEqual(v.phase_binding(prior, 'coverage'), v.phase_binding(tool_candidate, 'coverage'))
        self.assertEqual(v.integration_requirements(tool_candidate), integration)
        withheld = v.plan('CANDIDATE', list(tool_scope), root, self.work, tools,
                          scopes=tool_scope, integration_bound=False)
        self.assertIn('coverage', {row['name'] for row in withheld})

    def test_resume_reuses_matching_gates_when_candidate_and_plan_change(self):
        summary, target, original, steps, proof = self.resume_fixture(
            names=('shell', 'vet', 'documentation'), completed=('shell', 'vet', 'documentation'), status='PASS')
        original['sources'].append(['docs/testing.md', 'before', 420])
        original['git_blobs'].append(['docs/testing.md', 'before'])
        original['git_modes'].append(['docs/testing.md', '100644'])
        proof['binding_sha256'] = v.identity(original)
        summary.write_text(json.dumps(proof), encoding='utf-8')
        current = copy.deepcopy(original)
        steps = [*steps[1:], {'name': 'format', 'argv': ['format'], 'heavy': False}]
        reused, invalidated, _ = v.resume_results(summary, v.digest(summary), self.work, self.work,
            target, current, steps, 'a' * 40, [], allow_native=False, native_probe=None, strict=True)
        self.assertEqual(list(reused), ['vet', 'documentation'])
        self.assertEqual(invalidated, {})
        projected = {**proof, 'binding': current, 'plan': steps, 'run': target.name,
                     'binding_sha256': v.identity(current), 'results': list(reused.values()),
                     'artifacts': v.artifact_inventory(target)}
        with v.source_boundary(target) as fd:
            v.verify_resume_origins(projected, target, fd)
            current['environment']['PATH'] = 'changed'
            with self.assertRaisesRegex(v.Hold, 'Original gate inputs'):
                v.verify_resume_origins(projected, target, fd)

    def test_reduced_publish_requires_candidate_and_every_applicable_gate(self):
        _, proof, current, steps = self.proof()
        scopes = {'docs/guide.md': 'documentation'}
        integration = {'state': 'PENDING_HOSTED_CI'}
        proof.update(schema=v.LOCAL_EVIDENCE_SCHEMA, mode='CANDIDATE', scopes=scopes,
                     binding_sha256=v.identity(current), integration=integration)
        v.verify_evidence_results(proof, current, steps, scopes=scopes, integration=integration)
        with self.assertRaisesRegex(v.Hold, 'Hosted-CI contract'):
            v.verify_evidence_results({**proof, 'integration': {'state': 'PASS'}}, current, steps,
                                      scopes=scopes, integration=integration)
        with self.assertRaisesRegex(v.Hold, 'gate/argument scope'):
            v.verify_evidence_results(proof, current, steps + [
                {'name': 'required', 'argv': ['required'], 'heavy': True}], scopes=scopes)
        with self.assertRaisesRegex(v.Hold, 'change scope'):
            v.verify_evidence_results(proof, current, steps, scopes={'unknown': 'unknown'})
        with self.assertRaisesRegex(v.Hold, 'bound candidate'):
            v.verify_evidence_results({**proof, 'mode': 'FAST'}, current, steps, scopes=scopes)

    def test_coverage_plan_binds_the_baseline_and_native_inventory(self):
        for path in ('scripts/Test-GoCoverage.ps1', 'scripts/check-coverage-baseline.py',
                     'scripts/coverage-baseline.json', 'scripts/test_coverage_baseline.py'):
            self.assertEqual(v.path_scope(path), 'validation-infrastructure')
        project = Path(__file__).resolve().parents[1]
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        changed = 'scripts/validation.py'
        revision = 'a' * 40
        rows = v.plan('CANDIDATE', [changed], project, self.work, tools,
                      scopes={changed: 'validation-infrastructure'}, source_base=revision)
        coverage = [row for row in rows if row['name'] == 'coverage']
        self.assertEqual(len(coverage), 1)
        system = v.platform.system()
        platform = system.lower()
        directory = self.work / 'coverage' / platform
        measure = next(row for row in rows if row['name'] == v.coverage_contract.MEASUREMENT_GATE)
        common = [sys.executable, '-B', 'scripts/check-coverage-baseline.py', '--pwsh', 'pwsh',
                  '--platform', platform, '--summary', str(directory / 'summary.json'),
                  '--coverage-package-timeout-seconds', '1200']
        self.assertEqual(measure['argv'], [*common, '--phase', 'measure',
                                          '--coverage-measurement-timeout-seconds', '3000'])
        self.assertEqual(measure['timeout_seconds'], 3000)
        self.assertEqual(coverage[0]['argv'], [*common, '--phase', 'report',
                                              '--coverage-reporting-timeout-seconds', '600',
                                              '--base-revision', revision])
        self.assertEqual(coverage[0]['timeout_seconds'], 600)
        self.assertLess(rows.index(measure), rows.index(coverage[0]))

    def test_coverage_capture_binds_native_inventory_before_final_verification(self):
        run = self.work
        system = v.platform.system()
        result = self.gate_fixture(run, 'coverage')
        name = f'coverage/{system.lower()}/inventory-{"c" * 32}/expected.out'
        profile = run / name
        profile.parent.mkdir()
        profile.write_bytes(b'original native inventory')
        result['artifacts'] = v.capture_gate_artifacts(run, result, system)
        self.assertEqual(dict(result['artifacts'])[name], v.digest(profile))

        proof = {'platform': system, 'artifacts': v.artifact_inventory(run)}
        v.verify_gate_artifacts(result, proof)
        profile.write_bytes(b'changed native inventory')
        proof['artifacts'] = v.artifact_inventory(run)
        with self.assertRaisesRegex(v.Hold, 'Gate artifact binding differs: coverage'):
            v.verify_gate_artifacts(result, proof)

    def test_smoke_capture_and_candidate_verification_require_bound_matrix_evidence(self):
        run = self.work
        system = v.platform.system()
        result = self.gate_fixture(run, 'smoke')
        output = run / 'smoke.mcp.json'
        output.write_bytes(b'original MCP matrix evidence')
        result['artifacts'] = v.capture_gate_artifacts(run, result, system, protocol_smoke=True)
        proof = {'platform': system, 'artifacts': v.artifact_inventory(run),
                 'binding': {'sources': [[v.SMOKE_PROTOCOL_RUNNER, 'a' * 64, 0o644]]}}
        v.verify_gate_artifacts(result, proof)
        output.unlink()
        proof['artifacts'] = v.artifact_inventory(run)
        with self.assertRaisesRegex(v.Hold, 'Missing required gate artifacts: smoke'):
            v.verify_gate_artifacts(result, proof)

    def test_coverage_budgets_are_finite_and_ordered(self):
        contract = v.coverage_contract
        defaults = {name: limits[0] for name, limits in contract.BUDGETS.items()}
        self.assertEqual(contract.budgets(defaults.copy()), defaults)
        for candidate in ('0', '-1', 'unlimited', '1.5', '10000', '10\n'):
            with self.subTest(candidate=candidate), self.assertRaises(v.argparse.ArgumentTypeError):
                contract.seconds(candidate)
        for name, (_, maximum) in contract.BUDGETS.items():
            invalid = {**defaults, name: maximum + 1}
            with self.subTest(name=name), self.assertRaises(ValueError):
                contract.budgets(invalid)
        with self.assertRaisesRegex(ValueError, '60 seconds'):
            contract.budgets({**defaults, contract.MEASUREMENT_SECONDS: 1200})
        self.assertEqual(contract.budgets({**defaults, contract.REPORT_SECONDS: 900})[contract.REPORT_SECONDS], 900)

    def test_coverage_log_requires_all_terminal_package_events(self):
        log = self.work / 'test.log'
        events = [{'Action': 'start', 'Package': 'a'}, {'Action': 'start', 'Package': 'b'},
                  {'Action': 'pass', 'Package': 'a'}, {'Action': 'skip', 'Package': 'b'}]
        content = ''.join(json.dumps(event) + '\n' for event in events)
        log.write_text(content, encoding='utf-8')
        v.coverage_contract.verify_test_log(log, {'a', 'b'})
        for invalid in (content.rstrip(), content.splitlines(keepends=True)[0], content + content,
                        content.replace('"skip"', '"fail"'), content.replace('"Package": "b"', '"Package": "c"')):
            with self.subTest(log=invalid), self.assertRaises(ValueError):
                log.write_text(invalid, encoding='utf-8')
                v.coverage_contract.verify_test_log(log, {'a', 'b'})

    def test_interrupted_coverage_reporting_reuses_only_completed_measurement(self):
        contract = v.coverage_contract
        gate = contract.MEASUREMENT_GATE
        fixture_root = self.work / 'project'
        fixture_root.mkdir()
        system = v.platform.system()
        binding = {'sources': [[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 420]], 'tools': {}}
        commands = []

        def plan_fixture(*args, **kwargs):
            output = str(args[3] / contract.coverage_path(system, 'summary.json'))
            budget = kwargs['coverage_budgets'][contract.REPORT_SECONDS]
            return [{'name': gate, 'argv': ['measure', '--summary', output], 'heavy': True, 'timeout_seconds': 2000},
                    {'name': 'coverage', 'argv': ['report', '--summary', output], 'heavy': True, 'timeout_seconds': budget}]

        def execute(root, run, name, argv, env, *, timeout):
            commands.append((name, timeout))
            directory = (run / contract.coverage_path(system, 'summary.json')).parent
            if name == gate:
                row = self.gate_fixture(run, name)
                (directory / contract.MEASUREMENT_RECORD).unlink()
                package = 'example.invalid/module'
                for leaf in ('product-packages.txt', 'test-packages.txt'):
                    (directory / leaf).write_text(package + '\n', encoding='utf-8')
                (directory / 'test.log').write_text(''.join(
                    json.dumps({'Action': action, 'Package': package}) + '\n'
                    for action in ('start', 'pass')), encoding='utf-8')
                (directory / 'go-test.json').write_text(json.dumps({
                    'exit_code': 0, 'native_build': {'goos': system.lower()},
                    'arguments': ['test', '-json', '-timeout=1200s', '-covermode=atomic', '-coverpkg=' + package,
                                  '-coverprofile=' + str(directory / 'coverage.out'), './...'],
                }), encoding='utf-8')
                contract.measurement_record(directory, system.lower(), 1200,
                                            {'source_revision': 'a' * 40, 'sha256': 'b' * 64}, produce=True)
                row['artifacts'] = [[file, v.digest(run / file)] for file in ('coverage-measurement.stdout',
                                                                            'coverage-measurement.stderr')]
                return row
            if timeout == 60:
                return {'status': 'FAIL', 'timed_out': True, 'exit_code': 1, 'failure_reason': 'Timeout'}
            for name in v.required_gate_files('coverage', system):
                artifact = run / name
                if not artifact.exists():
                    artifact.write_bytes(b'original report')
            (directory / 'summary.json').write_text(json.dumps({
                'status': 'PASS', 'platform': system.lower(), 'test_log_format': 'go-test-json',
                'test_log': str(directory / 'test.log'),
                'measurement_sha256': v.digest(directory / contract.MEASUREMENT_RECORD),
            }), encoding='utf-8')
            return {'status': 'PASS', 'exit_code': 0, 'timed_out': False,
                    'artifacts': [[file, v.digest(run / file)] for file in ('coverage.stdout', 'coverage.stderr')]}

        with contextlib.ExitStack() as stack:
            for name, value in {
                '__file__': str(fixture_root / 'scripts/validation.py'),
                'environment': lambda *a, **k: {}, 'binding': lambda *a, **k: binding,
                'plan': plan_fixture, 'change_scopes': lambda *a: {}, 'native_inventory_inputs': lambda *a: set(),
                'needs_native': lambda *a, **k: False, 'source_hygiene': lambda *a: {},
                'git': lambda *a: b'a' * 40, 'deleted_sources': lambda *a: [], 'verify_absent': lambda *a: None,
                'verify_git_postimage': lambda *a: None, 'heavy_lock': lambda *a: contextlib.nullcontext(),
                'assert_no_competing_go': lambda: None, 'run_process': execute,
            }.items():
                stack.enter_context(patch.object(v, name, value))
            args = ['--mode', 'CANDIDATE', '--work-root', str(self.work)]
            capture = io.StringIO()
            with contextlib.redirect_stdout(capture):
                self.assertEqual(v.main([*args, '--coverage-reporting-timeout-seconds', '60']), 2)
            rows = [json.loads(line) for line in capture.getvalue().splitlines()]
            checkpoint = next(row for row in rows if row['status'] == 'CHECKPOINT')
            self.assertTrue(v.load(rows[-1]['report_path'])['resumable'])
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(v.main([*args, '--resume', checkpoint['report_path'],
                                         '--resume-sha256', checkpoint['sha256']]), 0)
            record = Path(checkpoint['report_path']).parent / contract.coverage_path(system, 'coverage.out')
            record.write_bytes(b'changed or incomplete measurement')
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(v.main([*args, '--resume', checkpoint['report_path'],
                                         '--resume-sha256', checkpoint['sha256']]), 2)
        self.assertEqual(commands, [(gate, 2000), ('coverage', 60), ('coverage', 600)])

    def test_integration_workflow_and_merge_readback_are_bound(self):
        workflow = Path(__file__).resolve().parents[1] / v.CI_WORKFLOW
        contract = v.integration_requirements({'sources': [[v.CI_WORKFLOW, v.digest(workflow), 0o644]]})
        self.assertEqual(contract['state'], 'PENDING_HOSTED_CI')
        self.assertEqual(v.integration_requirements({'sources': []})['state'], 'HOLD')
        source = workflow.read_text(encoding='utf-8')
        for gate in ('pull_request:', 'Project quality (exact PR head)', 'Test (${{ matrix.platform }})',
                     'name: Lint', 'go test -race -json ./...', 'python -B scripts/test-validation.py',
                     'scripts/check-coverage-baseline.py',
                     'go run -mod=vendor ./cmd/mcpcheck',
                     './cmd/mcpcheck -native-directory -report "$RUNNER_TEMP/native-directory.md"',
                     '/native-directory.md.tests.jsonl',
                     'go vet ./...', 'golangci-lint run', 'smoke-startup-negative.ps1', 'smoke-startup-negative.sh'):
            self.assertIn(gate, source)
        self.assertEqual(source.count('git cat-file -p HEAD'), 4)
        self.assertIn('needs: [regression, native-directory, race]', source)
        self.assertIn('needs: [regression, native-directory, race, native-evidence]', source)
        for target in ('windows-amd64', 'windows-arm64', 'linux-amd64', 'linux-arm64'):
            self.assertIn(f'Regression ({target})', contract['jobs'])
            self.assertIn(f'Native directory ({target})', contract['jobs'])
        self.assertIn('Linux race (amd64)', contract['jobs'])
        self.assertIn('Linux race (arm64)', contract['jobs'])

        _, _, jobs_source = source.partition('\njobs:\n')
        project_quality, _, rest = jobs_source.partition('\n  regression:\n')
        platform, _, _ = rest.partition('\n  native-directory:\n')
        self.assertLess(platform.index('uses: ./.github/actions/native-powershell'),
                        platform.index('name: Verify native host and Go target'))
        coverage = platform.split('      - name: Test with coverage\n', 1)[1].split('      - name:', 1)[0]
        self.assertIn('COVERAGE_ARCH: ${{ matrix.goarch }}', coverage)
        self.assertIn("if ($env:COVERAGE_ARCH -ceq 'arm64') {", coverage)
        self.assertIn("$baselineArgs = @('--producer-only')", coverage)
        self.assertIn("'--base-revision', $env:COVERAGE_BASE, '--revision', $env:GITHUB_SHA", coverage)
        self.assertEqual(coverage.count('scripts/check-coverage-baseline.py'), 1)
        self.assertIn('--pwsh (Get-Process -Id $PID).Path', coverage)
        self.assertIn('--minimum-coverage 95 --minimum-package-coverage 90 @baselineArgs', coverage)
        conformance = platform.split('      - name: Check MCP conformance and snapshots\n', 1)[1]
        self.assertIn("$measurement.artifacts.'test.log'", conformance)
        self.assertIn('-coverage-sha256 $logBinding.sha256', conformance)
        self.assertIn('-coverage-bytes $logBinding.bytes', conformance)
        fixture_name = '      - name: Bind Windows configuration fixtures to the runner profile\n'
        docs_name = '      - name: Validate documentation consistency\n'
        platform_docs = '      - name: Validate documentation inventory, names, language, and links\n'
        project_setup = project_quality.split(fixture_name, 1)[1].split(docs_name, 1)[0]
        platform_setup = platform.split(fixture_name, 1)[1].split(platform_docs, 1)[0]
        self.assertIn("        if: matrix.platform == 'windows'\n", platform_setup)
        self.assertEqual(platform_setup.split('\n', 1)[1], project_setup)
        for name in ('TMP', 'TEMP', 'GOTMPDIR'):
            self.assertIn(f'"{name}=$fixtureRoot"', project_setup)
        self.assertIn("GetFolderPath('UserProfile')", project_setup)
        self.assertLess(platform.index(fixture_name), platform.index('run: go run ./cmd/doccheck'))
        self.assertLess(project_quality.index(fixture_name), project_quality.index(docs_name))

        quality_checks = (
            ('Validate documentation consistency', 'Test-DocumentationConsistency.ps1', ''),
            ('Validate PowerShell and Bash scripts on Windows', 'Test-ShellScripts.ps1', ''),
            ('Test Windows shell validation', 'Test-ShellScripts.Tests.ps1', ' -WorkingPath $env:RUNNER_TEMP'),
        )
        for name, script, arguments in quality_checks:
            step = project_quality.split(f'      - name: {name}\n', 1)[1].split('      - name: ', 1)[0]
            self.assertEqual(step.strip(), 'shell: pwsh\n'
                             f'        run: pwsh -NoLogo -NoProfile -NonInteractive -File ./scripts/{script}{arguments}')

        head, base, tree = 'a' * 40, 'b' * 40, 'e' * 40
        readback = self.hosted_fixture(head, base, tree)
        jobs = readback['jobs']
        binding = dict(pr_base=base, pr_number=42, expected_tree=tree)
        self.assertEqual(v.verify_hosted_readback(contract, readback, head, **binding)['state'], 'PASS')
        for section, key, value in (
                ('target', 'base', 'd' * 40),
                ('target', 'head', 'd' * 40),
                ('target', 'merge_parents', [head, base]),
                ('target', 'merge_tree', 'd' * 40),
                ('target', 'workflow_sha256', 'd' * 64),
                ('target', 'repository', 'other/flashgate-mcp'),
                ('target', 'latest_run_attempt', 3),
                ('target', 'draft', True),
                ('run', 'head', 'd' * 40),
                ('run', 'base', 'd' * 40),
                ('run', 'merge', 'd' * 40),
                ('run', 'event', 'push'),
                ('run', 'status', 'in_progress'),
                ('run', 'conclusion', 'cancelled'),
        ):
            with self.subTest(section=section, key=key, value=value), self.assertRaises(v.Hold):
                changed = {**readback, section: {**readback[section], key: value}}
                v.verify_hosted_readback(contract, changed, head, **binding)
        for value in ('failure', 'skipped', 'cancelled', 'neutral', None):
            with self.subTest(conclusion=value), self.assertRaisesRegex(v.Hold, 'jobs'):
                failed = [{**jobs[0], 'conclusion': value}, *jobs[1:]]
                v.verify_hosted_readback(contract, {**readback, 'jobs': failed}, head, **binding)
        for job_set in ([*jobs, jobs[0]], jobs[1:], [{**jobs[0], 'run_attempt': 1}, *jobs[1:]]):
            with self.assertRaisesRegex(v.Hold, 'jobs'):
                v.verify_hosted_readback(contract, {**readback, 'jobs': job_set}, head, **binding)

    def test_hosted_readback_accepts_only_main_and_canonical_maintenance_targets(self):
        head, base, tree = 'a' * 40, 'b' * 40, 'e' * 40
        readback = self.hosted_fixture(head, base, tree)
        contract = v.integration_requirements({'sources': [[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]]})
        binding = dict(pr_base=base, pr_number=42, expected_tree=tree)
        for ref in ('main', 'maintenance/0.0', 'maintenance/1.23', 'maintenance/42.0'):
            with self.subTest(ref=ref):
                readback['target']['base_ref'] = ref
                result = v.verify_hosted_readback(contract, readback, head, **binding)
                self.assertEqual(result['base_ref'], ref)
        for ref in ('maintenance/01.2', 'maintenance/1.02', 'maintenance/1.2.3', 'maintenance/1',
                    'maintenance/1.2/other', 'release/1.2', 'Main', 'refs/heads/main', None):
            with self.subTest(ref=ref), self.assertRaisesRegex(v.Hold, 'Hosted integration target'):
                readback['target']['base_ref'] = ref
                v.verify_hosted_readback(contract, readback, head, **binding)
        readback['target']['base_ref'] = 'maintenance/1.23'
        readback['run']['event'] = 'push'
        with self.assertRaisesRegex(v.Hold, 'Required CI run'):
            v.verify_hosted_readback(contract, readback, head, **binding)

    def hosted_fixture(self, head, base, tree):
        contract = v.integration_requirements({'sources': [[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]]})
        merge = 'c' * 40
        commit = {'repository': contract['repository'], 'number': 42, 'head': head, 'base': base, 'merge': merge}
        target = {**commit, 'state': 'open', 'draft': False, 'base_ref': 'main', 'merge_parents': [base, head],
                  'merge_tree': tree, 'latest_run_id': 42, 'latest_run_attempt': 2,
                  'workflow_sha256': v.CI_WORKFLOW_SHA256}
        outcome = {'status': 'completed', 'conclusion': 'success'}
        run = {**commit, **outcome, 'id': 42, 'attempt': 2, 'path': v.CI_WORKFLOW, 'event': 'pull_request'}
        jobs = [{**outcome, 'name': name, 'run_id': 42, 'run_attempt': 2} for name in contract['jobs']]
        return {'target': target, 'run': run, 'jobs': jobs}

    @contextlib.contextmanager
    def hosted_publish_fixture(self, head, tree):
        path, proof, current, steps = self.proof()
        blob = 'f' * 40
        current.update(tools={}, sources=[[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]],
                       git_modes=[[v.CI_WORKFLOW, '100644']], git_blobs=[[v.CI_WORKFLOW, blob]])
        repository = {'head': head, 'blob': blob}
        proof.update(schema=v.LOCAL_EVIDENCE_SCHEMA, mode='CANDIDATE', scopes={}, deleted_sources=[],
                     integration=v.integration_requirements(current), binding_sha256=v.identity(current))
        hosted = self.work / 'hosted.json'

        def git_read(root, *args):
            if args == ('rev-parse', 'HEAD'):
                return repository['head'].encode()
            if args == ('rev-parse', repository['head'] + '^{tree}'):
                return tree.encode()
            if args[:3] == ('ls-tree', '-r', '-z'):
                return f"100644 blob {repository['blob']}\t{v.CI_WORKFLOW}\0".encode()
            if args[:4] == ('ls-tree', '-r', '--name-only', '-z'):
                return (v.CI_WORKFLOW + '\0').encode()
            raise AssertionError(f'Unexpected Git read: {args}')

        def publish(historical, readback=None, *options, missing_gate=False, bad_digest=False):
            candidate = {**proof, 'source_base': historical, 'results': [] if missing_gate else proof['results']}
            path.write_text(json.dumps(candidate), encoding='utf-8')
            args = ['--mode', 'PUBLISH', '--work-root', str(self.work), '--evidence', str(path),
                    '--evidence-sha256', v.digest(path)]
            if readback is not None:
                hosted.write_text(json.dumps(readback), encoding='utf-8')
                args += ['--hosted-readback', str(hosted), '--hosted-readback-sha256',
                         'f' * 64 if bad_digest else v.digest(hosted), *options]
            with contextlib.redirect_stdout(io.StringIO()) as output:
                self.assertEqual(v.main(args), 0)
            return json.loads(output.getvalue())

        # Local inputs and the Classic approval are doubles in this contract
        # fixture. The entry point, evidence reader and Hosted verifier are real.
        with patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'change_scopes', return_value={}), patch.object(v, 'plan', return_value=steps), \
                patch.object(v, 'needs_native', return_value=False), patch.object(v, 'git', side_effect=git_read), \
                patch.object(v, 'git_index', return_value={v.CI_WORKFLOW: ('100644', blob)}), \
                patch.object(v, 'verify_classic_review'), \
                patch.object(v, 'run_process', side_effect=AssertionError('no quality process')):
            yield publish, repository

    def test_publish_distinguishes_committed_candidate_from_current_pr_base(self):
        head, base, historical, tree = 'a' * 40, 'b' * 40, 'd' * 40, 'e' * 40
        readback = self.hosted_fixture(head, base, tree)
        binding = ('--hosted-pr-base', base, '--hosted-pr-number', '42')
        with self.hosted_publish_fixture(head, tree) as (publish, _):
            for source_base in (base, head, historical):
                with self.subTest(source_base=source_base):
                    proof = publish(source_base, readback, *binding)
                    self.assertEqual(proof['status'], 'PASS')
                    self.assertEqual(proof['integration']['state'], 'PASS')
                    self.assertEqual(proof['integration']['base'], base)
                    self.assertEqual(proof['integration']['merge_tree'], tree)
                    self.assertEqual(proof['quality_processes_started'], 0)
                    self.assertIs(proof['external_operations_authorized'], False)
            self.assertEqual(publish(head)['integration']['state'], 'PENDING_HOSTED_CI')

    def test_publish_rejects_hosted_evidence_and_operations_drift(self):
        head, base, drift, tree = 'a' * 40, 'b' * 40, 'd' * 40, 'e' * 40
        readback = self.hosted_fixture(head, base, tree)
        binding = ('--hosted-pr-base', base, '--hosted-pr-number', '42')
        with self.hosted_publish_fixture(head, tree) as (publish, repository):
            for options in (('--hosted-pr-number', '42'), ('--hosted-pr-base', 'invalid', '--hosted-pr-number', '42'),
                            ('--hosted-pr-base', base), ('--hosted-pr-base', base, '--hosted-pr-number', '0')):
                with self.subTest(options=options), self.assertRaisesRegex(v.Hold, 'independently bound'):
                    publish(head, readback, *options)
            with self.assertRaisesRegex(v.Hold, 'Hosted integration target'):
                publish(head, readback, '--hosted-pr-base', drift, '--hosted-pr-number', '42')
            for changed in (
                    self.hosted_fixture(head, drift, tree),
                    self.hosted_fixture(drift, base, tree),
                    {**readback, 'target': {**readback['target'], 'merge_parents': [head, base]}},
                    {**readback, 'target': {**readback['target'], 'merge_tree': drift}},
                    {**readback, 'target': {**readback['target'], 'number': 99},
                     'run': {**readback['run'], 'number': 99}},
            ):
                with self.subTest(target=changed['target']), self.assertRaisesRegex(v.Hold, 'Hosted integration target'):
                    publish(head, changed, *binding)
            stale = {**readback, 'run': {**readback['run'], 'attempt': 1}}
            with self.assertRaisesRegex(v.Hold, 'stale'):
                publish(head, stale, *binding)
            with self.assertRaisesRegex(v.Hold, 'Hosted readback bytes differ'):
                publish(head, readback, *binding, bad_digest=True)
            with self.assertRaises(v.Hold):
                publish(head, readback, *binding, missing_gate=True)
            repository['head'] = drift
            with self.assertRaisesRegex(v.Hold, 'Hosted integration target'):
                publish(head, readback, *binding)
            repository.update(head=head, blob=drift)
            with self.assertRaisesRegex(v.Hold, 'HEAD tree differs'):
                publish(head, readback, *binding)

    def test_smoke_checkout_copies_bound_scripts_and_platform_helper(self):
        root = self.work / 'source'
        (root / 'scripts/testdata').mkdir(parents=True)
        paths = [v.SMOKE_READ_FIXTURE, v.SMOKE_PROTOCOL_RUNNER, v.SMOKE_PROTOCOL_MATRIX,
                 'cmd/server/testdata/mcp/2025-11-25-read.json']
        suffix = '.ps1' if os.name == 'nt' else '.sh'
        paths.extend('scripts/' + name + suffix for name in v.SMOKE_SCRIPTS)
        if os.name == 'nt':
            paths.append('scripts/WindowsConfigFixture.ps1')
        sources = []
        for name in paths:
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(name.encode())
            sources.append([name, v.digest(path), path.stat().st_mode & 0o7777])
        run = self.work / 'run'
        run.mkdir()
        v.prepare_smoke_checkout(root, run, {'sources': sources})
        for name in paths:
            self.assertEqual((run / 'smoke-checkout' / name).read_bytes(), name.encode())
        self.assertFalse((run / 'smoke-checkout/README.md').exists())
        self.assertFalse((root / 'build').exists())

    def test_native_configuration_rejects_escaping_reuse_source(self):
        config = dict(distribution='fixture', user='fixture', task_root='/home/fixture/task',
                      go='/home/fixture/go', lint='/home/fixture/lint', pwsh='/home/fixture/pwsh',
                      source_root='/home/fixture/task/stage/source')
        path = self.work / 'native.json'
        v.write(path, config)
        self.assertEqual(v.native_config(path)['source_root'], config['source_root'])
        for unsafe in ('/mnt/c/source', '/home/fixture/task/../other', None):
            config['source_root'] = unsafe
            path.write_text(json.dumps(config), encoding='utf-8')
            with self.assertRaises(v.Hold):
                v.native_config(path)

    def test_fast_interface_dispatches_selected_package(self):
        tools = {name: {'path': name} for name in ('go', 'pwsh', 'golangci-lint')}
        current = {'tools': tools, 'sources': [[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]]}
        def execute(root, work, name, argv, env, **options):
            (work / 'actual.log').write_text('executed fixture', encoding='utf-8')
            return {'status': 'PASS', 'exit_code': 0, 'timed_out': False, 'seconds': 0}
        with patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'deleted_sources', return_value=[]), \
                patch.object(v, 'change_scopes', return_value={'internal/version/read_test.go': 'product-test'}), \
                patch.object(v, 'native_inventory_inputs', return_value=set()), \
                patch.object(v, 'verify_git_postimage'), \
                patch.object(v, 'heavy_lock', return_value=contextlib.nullcontext()), \
                patch.object(v, 'assert_no_competing_go'), patch.object(v, 'run_process', side_effect=execute) as process, \
                contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work),
                                     '--changed', 'internal/version/read_test.go']), 0)
            self.assertEqual(process.call_args.args[3], ['go', 'test', '-json', './internal/version'])
            config = self.work / 'fast-native.json'
            v.write(config, dict(distribution='fixture', user='fixture', task_root='/home/fixture/task',
                                 go='/home/fixture/go', lint='/home/fixture/lint', pwsh='/home/fixture/pwsh'))
            process.reset_mock()
            self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work),
                                     '--changed', 'internal/version/read_test.go', '--native-config', str(config)]), 0)
            self.assertEqual(process.call_count, 1)
            self.assertEqual(process.call_args.args[2], 'focused-tests')
            process.reset_mock()
            self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work)]), 0)
            self.assertEqual(process.call_args.args[3], ['go', 'test', '-json', './internal/version'])

    def test_empty_fast_selection_stops_before_dispatch(self):
        args = ['--mode', 'FAST', '--work-root', str(self.work)]
        with patch.object(v, 'change_scopes', return_value={}) as discovered, \
                patch.object(v, 'verify_git_postimage'), patch.object(v, 'run_process') as process, \
                patch.object(v, 'binding') as bound, patch.object(v, 'environment') as setup:
            with self.assertRaisesRegex(v.Hold, 'FAST needs a changed source'):
                v.main(args)
            discovered.assert_called_once()
            discovered.reset_mock()
            with self.assertRaisesRegex(v.Hold, 'FAST needs a changed source'):
                v.main(args + ['--changed', ''])
            discovered.assert_not_called()
            bound.assert_called_once()
            setup.assert_called_once()
            process.assert_not_called()

    def test_publish_interface_rejects_synthetic_and_missing_review(self):
        path, data, current, steps = self.proof()
        config = dict(distribution='fixture', user='fixture', task_root='/home/fixture/task',
                      go='/home/fixture/go', lint='/home/fixture/lint', pwsh='/home/fixture/pwsh')
        current.update(tools={}, sources=[[v.CI_WORKFLOW, v.CI_WORKFLOW_SHA256, 0o644]], native_config=config)
        data.update(schema=v.LOCAL_EVIDENCE_SCHEMA, mode='CANDIDATE', scopes={},
                    binding_sha256=v.identity(current), source_base='a' * 40,
                    integration=v.integration_requirements(current))
        native = {'name': 'native-linux', 'argv': ['native-config', v.identity(config)], 'heavy': True}
        data['plan'] = steps + [native]
        data['results'].append(self.gate_fixture(path.parent, 'native-linux'))
        config_path, review_path = self.work / 'native.json', self.work / 'test-only-review.json'
        manifest_path = self.work / 'manifest.json'
        v.write(config_path, config)
        v.write(manifest_path, {})
        v.write(review_path, {'state': 'PASS', 'actor': 'Classic', 'candidate_sha256': v.identity(current), 'TEST_ONLY': True})
        data['artifacts'] = v.artifact_inventory(path.parent)
        path.write_text(json.dumps(data), encoding='utf-8')
        args = ['--mode', 'PUBLISH', '--work-root', str(self.work), '--evidence', str(path),
                '--evidence-sha256', v.digest(path), '--native-config', str(config_path),
                '--review', str(review_path), '--review-sha256', v.digest(review_path)]
        args += ['--review-manifest', str(manifest_path)]
        with patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'change_scopes', return_value={}), \
                patch.object(v, 'plan', side_effect=lambda *a, **k: list(steps)), \
                patch.object(v, 'needs_native', return_value=True), patch.object(v, 'verify_git_postimage'), \
                patch.object(v, 'verify_source_postimage'), \
                patch.object(v, 'check_native_reuse') as native_probe, \
                patch.object(v, 'run_process', side_effect=AssertionError('no quality process')), \
                contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(v.Hold, 'test/fixture markers'):
                v.main(args)
            self.assertTrue(native_probe.called)
            with self.assertRaisesRegex(v.Hold, 'Independent Classic decision'):
                v.main(args[:-6])  # No independent decision.
            # The success branch uses a test double at the external decision
            # boundary, never a fabricated decision accepted by the real path.
            with patch.object(v, 'verify_classic_review') as decision_boundary:
                self.assertEqual(v.main(args), 0)
                self.assertEqual(decision_boundary.call_args.args[0], str(review_path))
                self.assertEqual(decision_boundary.call_args.args[-1], (v.digest(path), path.stat().st_size))

    def test_external_classic_contract_binds_complete_source_scope_and_evidence(self):
        path, _, _, _ = self.proof()
        summary_identity = v.digest(path), path.stat().st_size
        source = self.work / 'source.go'
        source.write_text('package fixture\n', encoding='utf-8')
        with patch.object(v, 'git', side_effect=[b'source.go\0obsolete.go\0', b'']):
            current = {'sources': v.sources(self.work)}
        manifest = dict(ContractVersion='1.0.0', TaskId='VALIDATION-123', Entries=[dict(
            Path=str(source), SHA256=v.digest(source), FileType='REGULAR_FILE', Mode=source.stat().st_mode & 0o777,
            PackagePath='source/current/source.go')], TechnicalCandidate=dict(Scope='FULL_WORK_ITEM:VALIDATION-123',
            BaseBindings=[], DependencyBindings=[], PayloadBindings=[
                dict(Path='evidence/other.json', SHA256='0' * 64, Length=summary_identity[1]),
                dict(Path='evidence/summary.json', SHA256=summary_identity[0], Length=summary_identity[1])]))
        # In-memory nominal contract double only. No decision file, PUBLISH
        # success receipt or independently approved candidate is manufactured.
        review = dict(ContractVersion='1.0.0', EvidenceClass='CLASSIC_REVIEW_OUTCOME', TaskId='VALIDATION-123',
            ArtifactClass='TECHNICAL_IMPLEMENTATION', TransitionType='IMPLEMENTATION_TO_INDEPENDENT_FULL_REVIEW',
            HandoffSHA256='a' * 64, ReviewActorClass='CHATGPT_CLASSIC', SelfApproval=False, ReviewOutcome='PASS',
            ClassicFocusedDeltaReviewOutcome='NOT_APPLICABLE', ReviewedPostimageIdentity=v.reviewed_candidate_identity(manifest),
            ReviewedCommitIdentity=None)
        with patch.object(v, 'digest', side_effect=AssertionError('must use the admitted summary identity')):
            self.assertIsNone(v.validate_classic_outcome(review, manifest, self.work, current, summary_identity))
        for field, value in [('TEST_ONLY', True), ('synthetic', True), ('fixture', True), ('self_review', True),
                             ('SelfApproval', True), ('ReviewActorClass', 'CODEX'), ('ReviewOutcome', 'CHANGES_REQUIRED'),
                             ('TaskId', 'OTHER-123'), ('ReviewedPostimageIdentity', '0' * 64),
                             ('ClassicFocusedDeltaReviewOutcome', 'PASS')]:
            altered = {**review, field: value}
            with self.subTest(field=field), self.assertRaises(v.Hold):
                v.validate_classic_outcome(altered, manifest, self.work, current, summary_identity)
        for change in ('scope', 'source', 'mode', 'evidence', 'evidence_length', 'omitted'):
            altered = copy.deepcopy(manifest)
            if change == 'scope':
                altered['TechnicalCandidate']['Scope'] = 'PARTIAL:VALIDATION-123'
            elif change == 'source':
                altered['Entries'][0]['SHA256'] = '0' * 64
            elif change == 'mode':
                altered['Entries'][0]['Mode'] ^= 0o100
            elif change == 'evidence':
                altered['TechnicalCandidate']['PayloadBindings'] = []
            elif change == 'evidence_length':
                altered['TechnicalCandidate']['PayloadBindings'][-1]['Length'] += 1
            else:
                altered['Entries'] = []
            rebound = {**review, 'ReviewedPostimageIdentity': v.reviewed_candidate_identity(altered)}
            with self.subTest(change=change), self.assertRaises(v.Hold):
                v.validate_classic_outcome(rebound, altered, self.work, current, summary_identity)

    def test_publish_candidate_preflight_binds_checkout_bytes_and_git_tree(self):
        source = self.work / 'file.go'
        dependency = self.work / 'settings.toml'
        source.write_bytes(b'package fixture\n')
        dependency.write_bytes(b'fixture = true\r\n')
        git_data = {'file.go': source.read_bytes(), 'settings.toml': b'fixture = true\n'}

        def git_hash(kind, data):
            return hashlib.sha1(kind + b' ' + str(len(data)).encode() + b'\0' + data).digest()

        with patch.object(v, 'git', side_effect=[b'file.go\0settings.toml\0', b'']):
            current = {'sources': v.sources(self.work)}
        current['git_modes'] = [[name, '100644'] for name in git_data]
        current['git_blobs'] = [[name, git_hash(b'blob', data).hex()] for name, data in git_data.items()]
        git_tree = b''.join(b'100644 ' + name.encode() + b'\0' + bytes.fromhex(oid)
                            for name, oid in current['git_blobs'])
        payload = [dict(Path='source/' + name, SHA256=hashlib.sha256(data).hexdigest(), Length=len(data))
                   for name, data in git_data.items()]
        summary_identity = 'a' * 64, 64
        manifest = dict(ContractVersion='1.0.0', TaskId='VALIDATION-123', Entries=[dict(
            Path=str(source), SHA256=v.digest(source), FileType='REGULAR_FILE', Mode=current['sources'][0][2],
            PackagePath='source/file.go')], TechnicalCandidate=dict(Scope='FULL_WORK_ITEM:VALIDATION-123',
            BaseBindings=[], DependencyBindings=[dict(Path=str(dependency), SHA256=v.digest(dependency))],
            PayloadBindings=payload + [dict(Path='evidence/summary.json', SHA256=summary_identity[0], Length=64)],
            RepositoryTree=dict(Root=str(self.work), TreeOID=git_hash(b'tree', git_tree).hex(), Entries=[
                dict(Path=name, Mode='100644', PackagePath=row['Path'], SHA256=row['SHA256'])
                for name, row in zip(git_data, payload)])))
        self.assertEqual(v.validate_classic_candidate(manifest, self.work, current, summary_identity),
                         v.reviewed_candidate_identity(manifest))
        for change in ('omitted-dependency', 'normalized-dependency', 'omitted-tree-entry', 'tree-mode', 'tree-oid'):
            broken = copy.deepcopy(manifest)
            technical = broken['TechnicalCandidate']
            if change == 'omitted-dependency':
                technical['DependencyBindings'].clear()
            elif change == 'normalized-dependency':
                technical['DependencyBindings'][0]['SHA256'] = payload[1]['SHA256']
            elif change == 'omitted-tree-entry':
                technical['RepositoryTree']['Entries'].pop()
            elif change == 'tree-mode':
                technical['RepositoryTree']['Entries'][0]['Mode'] = '100755'
            else:
                technical['RepositoryTree']['TreeOID'] = 'b' * 40
            with self.subTest(change=change), self.assertRaises(v.Hold):
                v.validate_classic_candidate(broken, self.work, current, summary_identity)

    def test_extra_evidence_and_foreign_process_are_rejected(self):
        path, _, current, steps = self.proof()
        (path.parent / 'unrecorded.txt').write_text('extra', encoding='utf-8')
        with self.assertRaises(v.Hold):
            self.verify_synthetic_evidence(path, v.digest(path), current, steps)
        if os.name == 'nt':
            fake = subprocess.CompletedProcess([], 0, stdout=b'"go.exe","123"\r\n')
            with patch.object(v.subprocess, 'run', return_value=fake):
                with self.assertRaises(v.Hold):
                    v.assert_no_competing_go()

    def test_scoped_lock_blocks_same_checkout_but_not_independent_checkout(self):
        # A second process is needed: POSIX locks in one process may coalesce.
        scripts = Path(v.__file__).resolve().parent
        code = ('import pathlib,sys,validation; '
                'c=validation.heavy_lock(pathlib.Path(sys.argv[1]),pathlib.Path(sys.argv[2])); '
                'c.__enter__(); c.__exit__(None,None,None)')
        checkout, other_checkout, other_work = (self.work / name for name in ('checkout', 'other-checkout', 'other-work'))
        for directory in (checkout, other_checkout, other_work):
            directory.mkdir()
        with v.heavy_lock(self.work, checkout):
            result = subprocess.run([sys.executable, '-B', '-c', code, str(other_work), str(checkout)],
                                    cwd=scripts, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b'Checkout heavy validation', result.stderr)
            with v.heavy_lock(other_work, other_checkout):
                pass
            with contextlib.nullcontext():
                self.assertTrue(True)  # lightweight gates take no heavy lock
        released = subprocess.run([sys.executable, '-B', '-c', code, str(other_work), str(checkout)],
                                  cwd=scripts, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15)
        self.assertEqual(released.returncode, 0, released.stderr.decode(errors='replace'))

    @unittest.skipIf(os.name == 'nt', 'Native directory descriptor lock contract')
    def test_linux_lock_never_opens_a_legacy_symlink_or_external_file(self):
        checkout, resource = self.work / 'checkout', self.work / 'resource'
        checkout.mkdir()
        resource.mkdir()
        external = self.work / 'external'
        external.write_bytes(b'')
        legacy_lock = resource / ('heavy-' + v.identity(str(checkout)) + '.lock')
        legacy_lock.symlink_to(external)
        # Any legacy file access fails the regression before a redirected open.
        # Directory-relative os.open and flock remain real native operations.
        with patch.object(Path, 'open', side_effect=AssertionError('Unexpected file access')):
            with v.heavy_lock(resource, checkout):
                pass
        self.assertEqual(external.read_bytes(), b'')
        self.assertTrue(legacy_lock.is_symlink())
        linked_checkout = self.work / 'linked-checkout'
        linked_checkout.symlink_to(checkout, target_is_directory=True)
        with self.assertRaises(v.Hold):
            with v.heavy_lock(resource, linked_checkout):
                self.fail('Symlink checkout was accepted')

    def test_actual_success_failure_timeout_and_unknown_process(self):
        root = Path(__file__).resolve().parent.parent
        env = v.environment(self.work)
        success = v.run_process(root, self.work, 'success', [sys.executable, '-B', '-c', 'print("ok")'], env, 30)
        self.assertEqual((success['status'], success['exit_code']), ('PASS', 0))
        failure = v.run_process(root, self.work, 'failure', [sys.executable, '-B', '-c', 'raise SystemExit(7)'], env, 30)
        self.assertEqual((failure['status'], failure['exit_code']), ('FAIL', 7))
        timeout = v.run_process(root, self.work, 'timeout', [sys.executable, '-B', '-c', 'import time; time.sleep(30)'], env, .2)
        self.assertTrue(timeout['timed_out'])
        self.assertNotEqual(timeout['status'], 'PASS')
        if os.name == 'nt':
            with patch.object(v, 'load', return_value={'status': 'PASS', 'exit_code': None,
                                                     'failure_reason': '', 'timed_out': False}):
                unknown = v.run_process(root, self.work, 'unknown', [sys.executable, '-B', '-c', 'pass'], env, 30)
                self.assertEqual(unknown['status'], 'HOLD')


if __name__ == '__main__':
    unittest.main()
