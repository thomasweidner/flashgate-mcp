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
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('validation', Path(__file__).with_name('validation.py'))
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)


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
                   'environment': {'PATH': 'original'}, 'native_config': {}, 'shell_markdown': ['README.md']}
        rows = [self.gate_fixture(run, name) for name in completed]
        if status == 'HOLD':
            rows.append({'name': 'coordinator', 'status': 'HOLD', 'error': 'busy'})
        proof = {'schema': 1, 'mode': 'CANDIDATE', 'status': status, 'platform': v.platform.system(),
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

    def test_resume_source_drift_invalidates_vet_but_not_bound_shell_parse(self):
        summary, target, current, plan, proof = self.resume_fixture(completed=('shell', 'vet'))
        current = copy.deepcopy(current)
        current['sources'][0][1] = 'new-markdown'
        current['git_blobs'][0][1] = 'new-blob'
        reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
        self.assertEqual(list(reused), ['shell'])
        self.assertEqual(invalidated, {'vet': 'platform binding changed'})
        self.assertNotEqual(proof['binding_sha256'], v.identity(current))

    def test_resume_markdown_shebang_invalidates_shell_discovery(self):
        summary, target, current, plan, _ = self.resume_fixture()
        current = {**current, 'shell_markdown': []}
        reused, invalidated, _ = self.consume_resume(summary, target, current, plan)
        self.assertEqual(reused, {})
        self.assertEqual(invalidated, {'shell': 'platform binding changed'})

    def test_shell_discovery_marks_headings_from_the_hashed_source_bytes(self):
        readme, changelog = self.work / 'README.md', self.work / 'CHANGELOG.md'
        readme.write_bytes(b'# Heading\nEdited content\n')
        changelog.write_bytes(b'#!/usr/bin/env bash\n')
        eligible = []
        with patch.object(v, 'git', side_effect=[b'CHANGELOG.md\0README.md\0', b'']):
            hashes = {name: digest for name, digest, _ in v.sources(self.work, shell_markdown=eligible)}
        self.assertEqual(eligible, ['README.md'])
        self.assertEqual(hashes, {'README.md': v.digest(readme), 'CHANGELOG.md': v.digest(changelog)})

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
        v.write(next_summary, {**proof, 'results': list(reused.values()), 'artifacts': v.artifact_inventory(target)})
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
                    ('coverage', '-OutputRoot', 'coverage'), ('mcp', '-report', 'mcp.md')]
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
                'binding': lambda *a, **k: binding, 'plan': lambda *a: plan[:-1],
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
                                   '--changed', 'README.md', '--native-config', 'fixture',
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
        with patch.object(v, 'tools_binding', return_value={}), patch.object(v, 'sources', return_value=[]), \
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
                    self.assertEqual(v.changed_paths(root), ['obsolete'])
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
        focused = v.plan('FAST', ['internal/fs/read_test.go'], self.work, self.work, tools)
        self.assertEqual(focused[-1]['argv'], ['go', 'test', '-json', './internal/fs'])
        broad = v.plan('FAST', ['internal/fs/read.go'], self.work, self.work, tools)
        self.assertEqual(broad[-1]['argv'][-1], './...')
        with self.assertRaises(v.Hold):
            v.plan('FAST', [], self.work, self.work, tools)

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
        current = {'tools': tools, 'sources': []}
        def execute(root, work, name, argv, env, **options):
            (work / 'actual.log').write_text('executed fixture', encoding='utf-8')
            return {'status': 'PASS', 'exit_code': 0, 'timed_out': False, 'seconds': 0}
        with patch.object(v, 'environment', return_value={}), patch.object(v, 'binding', return_value=current), \
                patch.object(v, 'deleted_sources', return_value=[]), \
                patch.object(v, 'verify_git_postimage'), \
                patch.object(v, 'heavy_lock', return_value=contextlib.nullcontext()), \
                patch.object(v, 'assert_no_competing_go'), patch.object(v, 'run_process', side_effect=execute) as process, \
                contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work),
                                     '--changed', 'internal/fs/read_test.go']), 0)
            self.assertEqual(process.call_args.args[3], ['go', 'test', '-json', './internal/fs'])
            config = self.work / 'fast-native.json'
            v.write(config, dict(distribution='fixture', user='fixture', task_root='/home/fixture/task',
                                 go='/home/fixture/go', lint='/home/fixture/lint', pwsh='/home/fixture/pwsh'))
            process.reset_mock()
            self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work),
                                     '--changed', 'internal/fs/read_test.go', '--native-config', str(config)]), 0)
            self.assertEqual(process.call_count, 1)
            self.assertEqual(process.call_args.args[2], 'focused-tests')
            process.reset_mock()
            with patch.object(v, 'changed_paths', return_value=['internal/fs/read_test.go']):
                self.assertEqual(v.main(['--mode', 'FAST', '--work-root', str(self.work)]), 0)
            self.assertEqual(process.call_args.args[3], ['go', 'test', '-json', './internal/fs'])

    def test_empty_fast_selection_stops_before_binding(self):
        args = ['--mode', 'FAST', '--work-root', str(self.work)]
        with patch.object(v, 'changed_paths', return_value=[]) as discovered, \
                patch.object(v, 'binding') as bound, patch.object(v, 'environment') as setup:
            with self.assertRaisesRegex(v.Hold, 'FAST needs a changed source'):
                v.main(args)
            discovered.assert_called_once()
            discovered.reset_mock()
            with self.assertRaisesRegex(v.Hold, 'FAST needs a changed source'):
                v.main(args + ['--changed', ''])
            discovered.assert_not_called()
            bound.assert_not_called()
            setup.assert_not_called()

    def test_publish_interface_rejects_synthetic_and_missing_review(self):
        path, data, current, steps = self.proof()
        config = dict(distribution='fixture', user='fixture', task_root='/home/fixture/task',
                      go='/home/fixture/go', lint='/home/fixture/lint', pwsh='/home/fixture/pwsh')
        current.update(tools={}, native_config=config)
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
                patch.object(v, 'changed_paths', return_value=[]), patch.object(v, 'plan', side_effect=lambda *unused: list(steps)), \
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
        code = ('import importlib.util,pathlib,sys; '
                's=importlib.util.spec_from_file_location("v",sys.argv[1]); '
                'v=importlib.util.module_from_spec(s); s.loader.exec_module(v); '
                'c=v.heavy_lock(pathlib.Path(sys.argv[2]),pathlib.Path(sys.argv[3])); '
                'c.__enter__(); c.__exit__(None,None,None)')
        checkout, other_checkout, other_work = (self.work / name for name in ('checkout', 'other-checkout', 'other-work'))
        for directory in (checkout, other_checkout, other_work):
            directory.mkdir()
        with v.heavy_lock(self.work, checkout):
            result = subprocess.run([sys.executable, '-B', '-c', code, v.__file__, str(other_work), str(checkout)],
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b'Checkout heavy validation', result.stderr)
            with v.heavy_lock(other_work, other_checkout):
                pass
            with contextlib.nullcontext():
                self.assertTrue(True)  # lightweight gates take no heavy lock
        released = subprocess.run([sys.executable, '-B', '-c', code, v.__file__, str(other_work), str(checkout)],
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15)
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
