"""Shared coverage budget and completed-measurement contract."""

import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import subprocess
import sys
from pathlib import Path


PACKAGE_SECONDS = 'coverage_package_timeout_seconds'
MEASUREMENT_SECONDS = 'coverage_measurement_timeout_seconds'
REPORT_SECONDS = 'coverage_reporting_timeout_seconds'
BUDGETS = {
    PACKAGE_SECONDS: (1200, 1800),
    MEASUREMENT_SECONDS: (3000, 3600),
    REPORT_SECONDS: (600, 900),
}
MEASUREMENT_GATE = 'coverage-measurement'
MEASUREMENT_FILES = ('coverage.out', 'test.log', 'product-packages.txt', 'test-packages.txt', 'go-test.json')
MEASUREMENT_RECORD = 'measurement.json'
MEASUREMENT_SCHEMA = 2


def seconds(value):
    if not re.fullmatch(r'[1-9][0-9]{0,3}', value):
        raise argparse.ArgumentTypeError('expected positive whole seconds')
    return int(value)


def budget_option(name):
    return '--' + name.replace('_', '-')


def add_budget_arguments(parser):
    for name, (default, maximum) in BUDGETS.items():
        parser.add_argument(budget_option(name), type=seconds, default=default,
                            help=f'Whole seconds (default {default}, maximum {maximum})')


def budgets(values):
    if set(values) != BUDGETS.keys():
        raise ValueError('incomplete coverage budgets')
    for name, (_, maximum) in BUDGETS.items():
        if type(values[name]) is not int or not 1 <= values[name] <= maximum:
            raise ValueError(f'{budget_option(name)} must be between 1 and {maximum} seconds')
    if values[MEASUREMENT_SECONDS] < values[PACKAGE_SECONDS] + 60:
        raise ValueError('coverage measurement must allow at least 60 seconds beyond the package watchdog')
    return values


def selected_budgets(args):
    return budgets({name: getattr(args, name) for name in BUDGETS})


def budget_arguments(values):
    return [arg for name, value in budgets(values).items() for arg in (budget_option(name), str(value))]


def package_inventory(path):
    names = path.read_text(encoding='utf-8-sig').splitlines()
    if not names or len(set(names)) != len(names) or any(not name or name.strip() != name for name in names):
        raise ValueError(f'invalid coverage package inventory: {path.name}')
    return set(names)


def verify_test_log(path, expected):
    started, completed = set(), set()
    with path.open(encoding='utf-8-sig', newline='') as stream:
        for line in stream:
            if not line.endswith('\n'):
                raise ValueError('incomplete Go test log line')
            # The producer captures stderr as well as native Go test JSON.
            if not line.startswith('{'):
                continue
            row = json.loads(line)
            action = row['Action']
            if action in ('fail', 'build-fail'):
                raise ValueError('the Go test log contains a failed test or build')
            if 'Test' in row or action not in ('start', 'pass', 'skip'):
                continue
            package = row['Package']
            if package not in expected or package in completed or (action == 'start') == (package in started):
                raise ValueError('unexpected, duplicate or out-of-order Go package event')
            (started if action == 'start' else completed).add(package)
    if completed != expected:
        raise ValueError('the Go test log lacks required terminal package events')


def measurement_artifacts(directory):
    artifacts = {}
    for name in MEASUREMENT_FILES:
        with (directory / name).open('rb') as stream:
            artifacts[name] = {'sha256': hashlib.file_digest(stream, 'sha256').hexdigest(),
                               'bytes': os.fstat(stream.fileno()).st_size}
    return artifacts


def coverage_environment(env):
    flags = env.get('GOFLAGS', '').split()
    if any(not re.fullmatch(r'-mod=vendor|-count=1|-p=[1-9][0-9]*', flag) for flag in flags):
        raise ValueError('native coverage requires vendored modules and the complete uncached test suite')
    for required in ('-mod=vendor', '-count=1'):
        if required not in flags:
            flags.append(required)
    return {**env, 'GOTOOLCHAIN': 'local', 'GOWORK': 'off', 'GOENV': 'off',
            'GOFLAGS': ' '.join(flags)}


def measurement_inputs(directory, pwsh):
    from validation import (Hold, SMOKE_BUILD_LINUX, SMOKE_BUILD_WINDOWS, git, git_index, git_modes,
                            identity, source_boundary, source_file, sources, validation_helpers)

    root = Path.cwd()
    try:
        if Path(os.fsdecode(git(root, 'rev-parse', '--show-toplevel').strip())).resolve() != root.resolve():
            raise ValueError('run native coverage from the Git checkout root')
        revision = git(root, 'rev-parse', '--verify', 'HEAD').decode().strip()
        if not re.fullmatch('[0-9a-f]{40}', revision):
            raise ValueError('coverage requires a bound Git revision')
        indexed = git_index(root)
        inventory = sources(root, indexed=indexed)
        modes = git_modes(root, inventory, indexed=indexed)
        ignored = set(git(root, 'ls-files', '--others', '--ignored', '--exclude-standard', '-z').decode().split('\0'))
        ignored.discard('')
        smoke_outputs = {SMOKE_BUILD_LINUX, SMOKE_BUILD_WINDOWS}
        with source_boundary(root) as root_fd:
            for name in sorted(ignored & smoke_outputs):
                with source_file(root, root_fd, name):
                    pass
        # The producer's own artifacts are also permitted inside the checkout.
        # Other ignored inputs would evade the source inventory.
        allowed = {*MEASUREMENT_FILES, MEASUREMENT_RECORD, 'summary.json', 'coverage.txt', 'coverage.html'}
        for name in sorted(ignored - smoke_outputs):
            path = root / name
            if not path.is_relative_to(directory):
                raise ValueError('ignored checkout input prevents native measurement binding')
            leaf = path.relative_to(directory).as_posix()
            if leaf not in allowed and not re.fullmatch(
                    r'inventory-[0-9a-f]{32}/(?:expected\.out|version\.log|covmeta\.[0-9a-f]+|covcounters\.[0-9a-f.]+)'
                    r'|coverage-process-[a-zA-Z0-9_]+/(?:measure|report)\.(?:stdout|stderr|request\.json|process\.json)',
                    leaf):
                raise ValueError('unbound input in the coverage output directory')
        if git_index(root) != indexed or git(root, 'rev-parse', '--verify', 'HEAD').decode().strip() != revision:
            raise ValueError('Git inputs changed during native measurement binding')
    except Hold as error:
        raise ValueError(str(error)) from error
    env = coverage_environment(os.environ)
    # Bind the actual executable paths and all effective Go settings, as well
    # as compiler helpers. Cache and temporary directories do not define the
    # measured source or build mode.
    tools = {}
    for name, command in (('go', 'go'), ('git', 'git'), ('pwsh', pwsh), ('python', sys.executable)):
        executable = shutil.which(command, path=env.get('PATH'))
        if executable is None:
            raise ValueError(f'native coverage tool unavailable: {name}')
        path = Path(executable).resolve(strict=True)
        with path.open('rb') as stream:
            tools[name] = {'path': str(path), 'sha256': hashlib.file_digest(stream, 'sha256').hexdigest()}
    go_env = json.loads(subprocess.check_output([tools['go']['path'], 'env', '-json'], env=env, timeout=30))
    # GOGCCFLAGS is derived by Go and includes a new temporary debug-prefix
    # mapping on each probe. The effective CGO settings remain in go_env.
    for key in ('GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOTMPDIR', 'GOGCCFLAGS'):
        go_env.pop(key, None)
    if go_env.get('GOCACHEPROG'):
        raise ValueError('coverage cannot bind an external Go cache process')
    helpers = validation_helpers(root, {**env, 'GOROOT': go_env['GOROOT']}, tools)
    compiler_env = {key: value for key, value in env.items()
                    if key in {'AR', 'CC', 'CXX', 'FC', 'INCLUDE', 'LIB', 'LIBPATH', 'CPATH',
                               'C_INCLUDE_PATH', 'CPLUS_INCLUDE_PATH', 'LIBRARY_PATH', 'COMPILER_PATH',
                               'CFLAGS', 'CPPFLAGS', 'CXXFLAGS', 'FFLAGS', 'LDFLAGS', 'SDKROOT'}
                    or key.startswith(('CGO_', 'PKG_CONFIG', 'LD_', 'DYLD_'))}
    return {'source_revision': revision, 'sha256': identity({
        'checkout': str(root.resolve()), 'sources': inventory, 'modes': modes, 'go': go_env,
        'tools': tools, 'helpers': helpers, 'compiler_environment': compiler_env,
        'platform': [platform.system(), platform.release(), platform.machine()],
    })}


def measurement_record(directory, system, package_seconds, inputs, *, produce=False, expected_sha256=None):
    path = directory / MEASUREMENT_RECORD
    if type(package_seconds) is not int or not 1 <= package_seconds <= BUDGETS[PACKAGE_SECONDS][1]:
        raise ValueError('coverage record lacks a valid package watchdog')
    expected = {'schema': MEASUREMENT_SCHEMA, 'platform': system, 'go_exit_code': 0,
                'package_timeout_seconds': package_seconds, 'inputs': inputs,
                'artifacts': measurement_artifacts(directory)}
    go = json.loads((directory / 'go-test.json').read_bytes())
    arguments = go['arguments']
    product = sorted(package_inventory(directory / 'product-packages.txt'))
    prefix = ['test', '-json', f'-timeout={package_seconds}s', '-covermode=atomic', '-coverpkg=' + ','.join(product)]
    profile = Path(arguments[5].removeprefix('-coverprofile=')) if len(arguments) == 7 else Path()
    if (type(go['exit_code']) is not int or go['exit_code'] != 0 or go['native_build']['goos'] != system
            or arguments[:5] != prefix or arguments[6:] != ['./...'] or not arguments[5].startswith('-coverprofile=')
            or not profile.is_absolute() or profile.parts[-2:] != (system, 'coverage.out')
            or (produce and profile != directory / 'coverage.out')):
        raise ValueError('coverage record lacks the bound successful Go process')
    verify_test_log(directory / 'test.log', package_inventory(directory / 'test-packages.txt'))
    if produce:
        # Called only after the measuring producer returned a confirmed Go exit 0.
        with path.open('x', encoding='utf-8', newline='\n') as stream:
            json.dump(expected, stream, sort_keys=True)
            stream.write('\n')
    raw = path.read_bytes()
    digest = hashlib.sha256(raw).hexdigest()
    if not produce and digest != expected_sha256:
        raise ValueError('coverage measurement record differs from its retained SHA-256')
    if json.loads(raw) != expected:
        raise ValueError('coverage measurement record differs from its original inputs or artifacts')
    return {'source_revision': inputs['source_revision'], 'measurement_sha256': digest}


def verify_measurement(directory, system, pwsh, expected_sha256, package_seconds=None):
    if not re.fullmatch(r'[0-9a-f]{64}', expected_sha256 or ''):
        raise ValueError('native reporting requires the retained measurement SHA-256')
    if package_seconds is None:
        package_seconds = json.loads((directory / MEASUREMENT_RECORD).read_bytes())['package_timeout_seconds']
    return measurement_record(directory, system, package_seconds, measurement_inputs(directory, pwsh),
                              expected_sha256=expected_sha256)


def coverage_path(system, name):
    return str(Path('coverage', system.lower(), name).as_posix())


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description='Verify a completed native coverage measurement')
    parser.add_argument('--verify', type=Path, required=True)
    parser.add_argument('--platform', choices=('windows', 'linux'), required=True)
    parser.add_argument('--pwsh', required=True)
    parser.add_argument('--measurement-sha256', required=True)
    parser.add_argument('--package-seconds', type=seconds)
    args = parser.parse_args()
    try:
        receipt = verify_measurement(args.verify.absolute(), args.platform, args.pwsh,
                                     args.measurement_sha256, args.package_seconds)
    except (OSError, KeyError, TypeError, ValueError, subprocess.SubprocessError) as error:
        parser.exit(1, f'Native measurement rejected: {error}\n')
    print(json.dumps(receipt))
