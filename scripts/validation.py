#!/usr/bin/env python3
"""FlashGate's local test entry point; composes existing project gates."""
from __future__ import annotations

import argparse
import contextlib
import hashlib
import importlib.util
import json
import os
from pathlib import Path, PurePosixPath
import platform
import posixpath
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import uuid
import xml.etree.ElementTree as ET

import coverage_validation as coverage_contract


SMOKE_BUILD_LINUX = 'build/flashgate-mcp'
SMOKE_BUILD_WINDOWS = 'build/flashgate-mcp.exe'
BUILD_SMOKE_GATES = ('build', 'smoke', 'smoke-read', 'smoke-negative', 'startup-negative')
FULL_VALIDATION_SCOPES = {'unknown', 'unknown-mode-change', 'technical-documentation', 'release-freeze',
                          'validation-infrastructure'}
DOCUMENT_SCOPES = {'documentation', 'documentation-contract'}
DOCUMENT_GATES = {'documentation', 'documentation-wrapper', 'release-doc-contract'}
DOCUMENT_ROOT_FILES = {'README.md', 'BACKLOG.md', 'CONTRIBUTING.md', 'AGENTS.md', 'SECURITY.md'}
ARCHIVE_NAMING_INPUTS = {'README.md', 'docs/build-metadata.md'}
TECHNICAL_DOCUMENTS = {'SECURITY.md', 'docs/security.md', 'docs/protocol.md', 'docs/tools.md',
                       'docs/architecture.md', 'docs/prerelease-publication.md',
                       'assets/branding/README.md', 'assets/branding/fontawesome-bolt-lightning-solid.svg'}
DOCUMENT_IMAGES = {'.png', '.jpg', '.jpeg', '.gif', '.svg'}
CI_WORKFLOW = '.github/workflows/ci.yml'
CI_WORKFLOW_SHA256 = '38aa3212da473118c2ead6238f9a30fe9417bf71c998e50b2c4128f96d71796a'
CI_REPOSITORY = 'thomasweidner/flashgate-mcp'
HOSTED_TARGETS = ('windows-amd64', 'windows-arm64', 'linux-amd64', 'linux-arm64')
HOSTED_REGRESSION = [f'Regression ({target})' for target in HOSTED_TARGETS]
HOSTED_DIRECTORY = [f'Native directory ({target})' for target in HOSTED_TARGETS]
HOSTED_RACE = ['Linux race (amd64)', 'Linux race (arm64)']
HOSTED_JOBS = ('Project quality (exact PR head)', 'Test (windows)', 'Test (linux)', 'Lint',
               'Select native platforms', 'Require complete native execution evidence',
               *HOSTED_REGRESSION, *HOSTED_DIRECTORY, *HOSTED_RACE)
SMOKE_SCRIPTS = ('smoke-jsonrpc', 'smoke-jsonrpc-negative', 'smoke-startup-negative')
SMOKE_READ_FIXTURE = 'scripts/testdata/smoke-read.txt'
SMOKE_PROTOCOL_MATRIX = 'docs/mcp-protocol-matrix.json'
SMOKE_PROTOCOL_RUNNER = 'scripts/mcp-stdio-matrix.py'
SMOKE_PROTOCOL_SNAPSHOT = re.compile(r'cmd/server/testdata/mcp/\d{4}-\d{2}-\d{2}-[a-z][a-z0-9-]*\.json')
SMOKE_PROTOCOL_GATES = ('smoke', 'smoke-read')
LOCAL_EVIDENCE_SCHEMA = 5
NATIVE_DIRECTORY_GATE = 'native-directory'
NATIVE_DIRECTORY_REPORT = 'native-directory.md'
NATIVE_DIRECTORY_TIMEOUT = (65 if os.name == 'nt' else 40) * 60
COVERAGE_INVENTORY_DIRECTORY = r'inventory-[0-9a-f]{32}'
NATIVE_INVENTORY_HELPERS = 'cmd/mcpcheck/native-inventory-helpers.json'
RELEASE_HEADING = re.compile(rb'^## \[[0-9][^\]\r\n]*\] - [0-9-]+[ \t]*\r?$', re.MULTILINE)
GO_SCOPES = {'product', 'product-test', 'platform-security', 'test-fixture'}
HOST_SCOPES = {'platform-security', 'host-lifecycle'}
SHELL_GATES = {'shell', 'shell-fixtures', 'snapshot-fixtures'}
NATIVE_SHELL_FIXED = ('cut', 'grep', 'iconv', 'od', 'sha256sum', 'sort', 'tail', 'timeout', 'tr')
NATIVE_SHELL_SEARCHED = ('awk', 'cat', 'date', 'dirname', 'env', 'grep', 'ln', 'mkdir', 'mktemp',
                         'python3', 'rm', 'rmdir')
NATIVE_SHELL_BIN = Path('/usr/bin')
NATIVE_RUNTIME_ROOTS = (Path('/usr/lib'), Path('/usr/local/lib'))
NATIVE_SHELL_LOADERS = {
    'x86_64': Path('/lib64/ld-linux-x86-64.so.2'),
    'aarch64': Path('/lib/ld-linux-aarch64.so.1'),
}


class Hold(RuntimeError):
    """An unproven binding or process state must not become PASS."""


class ResourceHold(Hold):
    """A protected resource was busy before the next gate started."""


def digest(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def identity(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def load(path):
    return parse_json_object(Path(path).read_text(encoding='utf-8'))


def parse_json_object(text):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise Hold('Duplicate JSON property')
            result[key] = value
        return result
    value = json.loads(text, object_pairs_hook=unique)
    if not isinstance(value, dict):
        raise Hold('JSON object required')
    return value


def write(path, value):
    with Path(path).open('x', encoding='utf-8', newline='\n') as stream:
        json.dump(value, stream, sort_keys=True, indent=2)
        stream.write('\n')


def safe_directory(path):
    path = Path(os.path.abspath(path))
    for item in (path, *path.parents):
        meta = item.lstat()
        if not stat.S_ISDIR(meta.st_mode) or item.is_symlink() or getattr(meta, 'st_file_attributes', 0) & 0x400:
            raise Hold('Work path crosses a non-directory or link')
    return path


def git(root, *args, stdin=None, index_file=None):
    env = None if index_file is None else {**os.environ, 'GIT_INDEX_FILE': str(index_file)}
    result = subprocess.run(['git', '-C', str(root), *args], check=True,
                            input=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30, env=env)
    return result.stdout


def source_parts(name):
    parts = name.split('/')
    if any(part in ('', '.', '..') or part.casefold() == '.git' for part in parts):
        raise Hold('Invalid Git source path')
    if os.name == 'nt' and any(':' in part or '\\' in part or part.rstrip(' .') != part for part in parts):
        raise Hold('Invalid Windows Git source path')
    return parts


def source_boundary(root):
    if os.name == 'nt':
        safe_directory(root)
        return contextlib.nullcontext(None)
    return checkout_descriptor(root)


@contextlib.contextmanager
def source_parent(root, root_fd, parts):
    if root_fd is None:
        parent = root
        for part in parts:
            parent /= part
            meta = parent.lstat()
            if not stat.S_ISDIR(meta.st_mode) or getattr(meta, 'st_file_attributes', 0) & 0x400:
                raise Hold('Source parent is not a link-free directory')
        yield parent
        return
    with contextlib.ExitStack() as descriptors:
        parent = root_fd
        for part in parts:
            try:
                parent = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW | os.O_CLOEXEC,
                                 dir_fd=parent)
            except FileNotFoundError:
                raise
            except OSError as error:
                raise Hold('Source parent is not a link-free directory') from error
            descriptors.callback(os.close, parent)
        yield parent


def source_stat(parent, leaf):
    return ((parent / leaf).lstat() if isinstance(parent, Path)
            else os.stat(leaf, dir_fd=parent, follow_symlinks=False))


def verify_windows_source_handle(descriptor, requested):
    import ctypes
    import msvcrt
    from ctypes import wintypes
    lookup = ctypes.WinDLL('kernel32', use_last_error=True).GetFinalPathNameByHandleW
    lookup.argtypes = (wintypes.HANDLE, wintypes.LPWSTR, wintypes.DWORD, wintypes.DWORD)
    lookup.restype = wintypes.DWORD
    handle = msvcrt.get_osfhandle(descriptor)
    size = lookup(handle, None, 0, 0)
    if not size:
        raise Hold('Cannot verify opened Windows source path')
    buffer = ctypes.create_unicode_buffer(size)
    length = lookup(handle, buffer, size, 0)
    if not length or length >= size:
        raise Hold('Cannot verify opened Windows source path')
    final = buffer.value
    if final.startswith('\\\\?\\UNC\\'):
        final = '\\\\' + final[8:]
    elif final.startswith('\\\\?\\'):
        final = final[4:]
    if os.path.normcase(final) != os.path.normcase(os.path.abspath(requested)):
        raise Hold('Opened Windows source resolved to a different path')


@contextlib.contextmanager
def source_file(root, root_fd, name):
    parts = source_parts(name)
    with source_parent(root, root_fd, parts[:-1]) as parent:
        before = source_stat(parent, parts[-1])
        if not stat.S_ISREG(before.st_mode) or getattr(before, 'st_file_attributes', 0) & 0x400:
            raise Hold('Nonregular source input')
        if root_fd is None:
            requested = parent / parts[-1]
            descriptor = os.open(requested, os.O_RDONLY | os.O_BINARY)
        else:
            descriptor = os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK | os.O_CLOEXEC,
                                 dir_fd=parent)
        try:
            opened = os.fstat(descriptor)
            if not stat.S_ISREG(opened.st_mode) or not os.path.samestat(before, opened):
                raise Hold('Source file changed while opening')
            if root_fd is None:
                verify_windows_source_handle(descriptor, requested)
            with os.fdopen(descriptor, 'rb', closefd=False) as stream:
                yield stream, stat.S_IMODE(opened.st_mode)
        finally:
            os.close(descriptor)


def sources(root, *, check_ignored=False, indexed=None, index_file=None):
    names = set(indexed) if indexed is not None else set(git(root, 'ls-files', '-z').decode().split('\0'))
    names.update(git(root, 'ls-files', '--others', '--exclude-standard', '-z',
                     index_file=index_file).decode().split('\0'))
    records = []
    with source_boundary(root) as root_fd:
        if check_ignored:
            ignored = set(git(root, 'ls-files', '--others', '--ignored', '--exclude-standard', '-z',
                              index_file=index_file).split(b'\0'))
            ignored.discard(b'')
            outputs = {SMOKE_BUILD_LINUX.encode(), SMOKE_BUILD_WINDOWS.encode()}
            if ignored - outputs:
                raise Hold('Ignored checkout files may affect candidate evidence; move them outside the checkout')
            for name in sorted(ignored):
                # Smoke uses fresh build outputs. Their existing paths still
                # need the same regular-file and link boundaries as sources.
                with source_file(root, root_fd, name.decode('ascii')):
                    pass
        for name in sorted(names - {''}):
            # A missing path is outside the postimage. Git deletions are
            # validated separately against the historical tree.
            try:
                with source_file(root, root_fd, name) as (stream, mode):
                    sha = hashlib.file_digest(stream, 'sha256').hexdigest()
                    records.append([name, sha, mode])
            except FileNotFoundError:
                continue
    if not records:
        raise Hold('Empty source inventory')
    return records


def git_index(root, *, index_file=None):
    indexed = {}
    for record in git(root, 'ls-files', '--stage', '-z', index_file=index_file).split(b'\0'):
        if not record:
            continue
        metadata, path = record.split(b'\t', 1)
        mode, blob, stage = metadata.decode('ascii').split()
        if stage != '0':
            raise Hold('Unmerged Git index entry in source inventory')
        name = path.decode('utf-8')
        if name in indexed:
            raise Hold('Duplicate Git index entry in source inventory')
        indexed[name] = (mode, blob)
    return indexed


def git_route_marker(root):
    marker = root / '.git'
    meta = marker.lstat()
    if getattr(meta, 'st_file_attributes', 0) & 0x400:
        raise Hold('Git index route is a reparse point')
    if stat.S_ISDIR(meta.st_mode):
        return meta.st_dev, meta.st_ino, None
    if not stat.S_ISREG(meta.st_mode):
        raise Hold('Git index route is not a regular file or directory')
    flags = os.O_BINARY if os.name == 'nt' else os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(marker, os.O_RDONLY | flags), 'rb') as stream:
        if not os.path.samestat(meta, os.fstat(stream.fileno())):
            raise Hold('Git index route changed while opening')
        if os.name == 'nt':
            verify_windows_source_handle(stream.fileno(), marker)
        return meta.st_dev, meta.st_ino, stream.read()


def read_git_index(git_dir):
    with source_boundary(git_dir) as root_fd:
        with source_file(git_dir, root_fd, 'index') as (stream, _):
            return stream.read()


def self_contained_index(raw):
    if not raw.startswith(b'DIRC'):
        return False
    # Required split/sparse extensions can refer to entries outside this
    # file. Recognize any plausible extension frame without parsing entries.
    # An index filename containing "link" is not an extension frame.
    for signature, minimum in ((b'link', 20), (b'sdir', 0)):
        for match in re.finditer(signature, raw):
            size_start = match.end()
            remaining = len(raw) - size_start - 4 - 20  # minimum checksum length
            if remaining >= minimum and minimum <= int.from_bytes(
                    raw[size_start:size_start + 4], 'big') <= remaining:
                return False
    return True


@contextlib.contextmanager
def binding_index(root, work):
    root = Path(os.path.abspath(root))
    if not work or not (root / '.git').exists() or any(
            name in os.environ for name in ('GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_COMMON_DIR')):
        yield None, None, None, None
        return
    marker = git_route_marker(root)
    git_dir = Path(git(root, 'rev-parse', '--absolute-git-dir').decode().strip())
    if git_route_marker(root) != marker:
        raise Hold('Git index route changed during source binding')
    try:
        raw = read_git_index(git_dir)
    except FileNotFoundError:
        raw = b''
    if not self_contained_index(raw):
        yield None, None, None, None
        return
    work = safe_directory(work)
    if work == root or root in work.parents:
        raise Hold('Git index snapshot scratch must be outside source')

    with tempfile.TemporaryDirectory(prefix='index-', dir=work) as scratch:
        snapshot = Path(scratch) / 'index'
        with snapshot.open('xb') as output:
            output.write(raw)

        def verify():
            try:
                if read_git_index(git_dir) != raw or git_route_marker(root) != marker:
                    raise Hold('Git index changed during source binding')
                if read_git_index(snapshot.parent) != raw:
                    raise Hold('Private Git index snapshot changed during source binding')
            except FileNotFoundError as error:
                raise Hold('Git index changed during source binding') from error

        yield git_index(root, index_file=snapshot), snapshot, str(git_dir), verify
        if git_route_marker(root) != marker:
            raise Hold('Git index route changed during source binding')


def git_modes(root, postimage, *, indexed=None):
    if indexed is None:
        indexed = git_index(root)
    honor_executable = git(root, 'config', '--type=bool', '--default=true',
                           '--get', 'core.filemode').strip() == b'true'
    result = []
    for name, _, filesystem_mode in postimage:
        index_mode = indexed[name][0] if name in indexed else '100644'
        if index_mode not in ('100644', '100755'):
            raise Hold('Nonregular Git mode in source inventory: ' + name)
        # Predict the tested mode Git would stage. The separate Git postimage
        # check still detects an incompatible mode already staged or committed.
        mode = ('100755' if filesystem_mode & stat.S_IXUSR else '100644') if honor_executable else index_mode
        result.append([name, mode])
    return result


def project_mirror_blobs(mirror, git_dir, postimage):
    names = [row[0].encode('utf-8') for row in postimage]
    context = ('--git-dir=' + git_dir, '--work-tree=' + str(mirror))
    attrs = git(mirror, *context, 'check-attr', '--stdin', '-z', 'filter',
                stdin=b'\0'.join(names) + b'\0').split(b'\0')
    if (len(attrs) != 3 * len(names) + 1 or attrs[-1] != b''
            or any(path != name or attribute != b'filter' or value not in (b'unspecified', b'unset')
                   for name, path, attribute, value in zip(names, attrs[::3], attrs[1::3], attrs[2::3]))):
        raise Hold('Source Git blob projection requires paths without external clean filters')
    # hash-object expects LF-delimited, C-quoted paths. It applies Git's
    # built-in clean representation without writing blob objects.
    quoted = [b'"' + name.replace(b'\\', b'\\\\').replace(b'"', b'\\"')
              .replace(b'\r', b'\\r').replace(b'\n', b'\\n') + b'"\n' for name in names]
    # check-attr uses the same output for sentinel values and literal driver
    # names. Disable those two driver names and require Git to reject their use.
    filter_guards = [arg for name in ('unspecified', 'unset')
                     for arg in ('-c', f'filter.{name}.clean=', '-c', f'filter.{name}.process=',
                                 '-c', f'filter.{name}.required=true')]
    try:
        blobs = git(mirror, *context, *filter_guards, 'hash-object', '--stdin-paths',
                    stdin=b''.join(quoted)).decode('ascii').splitlines()
    except subprocess.CalledProcessError as error:
        raise Hold('Git could not project source blobs safely') from error
    if len(blobs) != len(names) or any(not re.fullmatch(r'[0-9a-f]{40}|[0-9a-f]{64}', oid) for oid in blobs):
        raise Hold('Git blob projection returned an invalid inventory')
    return [[row[0], oid] for row, oid in zip(postimage, blobs)]


def git_attribute_paths(names):
    attribute_paths = {'.gitattributes'}
    for name in names:
        parts = source_parts(name)
        attribute_paths.update('/'.join(parts[:depth] + ['.gitattributes'])
                               for depth in range(1, len(parts)))
    return attribute_paths


def git_blobs(root, postimage, work, *, git_dir=None):
    work = safe_directory(work)
    root = Path(os.path.abspath(root))
    if work == root or root in work.parents:
        raise Hold('Git projection scratch must be outside source')
    names = {record[0] for record in postimage}
    attribute_paths = git_attribute_paths(names)
    verify_absent(root, attribute_paths - names, 'Unbound Git attribute file')
    if git_dir is None:
        git_dir = git(root, 'rev-parse', '--absolute-git-dir').decode().strip()
    # Git's batch interface opens paths itself. Only give it a private copy
    # of bytes obtained through the same guarded reader as the inventory.
    with tempfile.TemporaryDirectory(prefix='v-', dir=work) as scratch:
        mirror = Path(scratch)
        with source_boundary(root) as root_fd:
            for name, expected, mode in postimage:
                target = mirror.joinpath(*source_parts(name))
                target.parent.mkdir(parents=True, exist_ok=True)
                with source_file(root, root_fd, name) as (stream, actual_mode):
                    with target.open('xb') as output:
                        shutil.copyfileobj(stream, output)
                if actual_mode != mode or digest(target) != expected:
                    raise Hold('Source changed before Git blob projection: ' + name)
        return project_mirror_blobs(mirror, git_dir, postimage)


def git_tree(root, commit):
    records = {}
    for record in git(root, 'ls-tree', '-r', '-z', commit).split(b'\0'):
        if record:
            metadata, path = record.split(b'\t', 1)
            mode, _, blob = metadata.decode('ascii').split()
            records[path.decode('utf-8')] = (mode, blob)
    return records


def projected_git_entries(current):
    modes = dict(current['git_modes'])
    return {path: (modes[path], blob) for path, blob in current['git_blobs']}


def verify_git_postimage(root, current, base):
    target = projected_git_entries(current)
    head = git(root, 'rev-parse', 'HEAD').decode().strip()
    committed = git_tree(root, head)
    if head != base and committed != target:
        raise Hold('Git commit differs from the tested postimage')
    indexed = git_index(root)
    # Before staging, a path may still have its entry from the bound base.
    # Any other stage-zero entry must be the tested Git representation.
    for path in sorted(indexed.keys() | target.keys() | committed.keys()):
        if indexed.get(path) not in (target.get(path), committed.get(path)):
            raise Hold('Git index differs from the tested postimage: ' + path)


def tracked_at(root, base):
    return set(git(root, 'ls-tree', '-r', '--name-only', '-z', base).decode().split('\0')) - {''}


def verify_absent(root, names, description='A source expected to be deleted'):
    with source_boundary(root) as root_fd:
        for name in names:
            parts = source_parts(name)
            try:
                with source_parent(root, root_fd, parts[:-1]) as parent:
                    source_stat(parent, parts[-1])
            except FileNotFoundError:
                continue
            raise Hold(description + ' still exists: ' + name)


def deleted_sources(root, base, postimage):
    names = sorted(tracked_at(root, base) - {row[0] for row in postimage})
    verify_absent(root, names)
    return names


def verify_source_postimage(root, current, proof):
    base = proof.get('source_base')
    if not isinstance(base, str) or not re.fullmatch('[0-9a-f]{40,64}', base):
        raise Hold('Evidence has no valid historical source base')
    if deleted_sources(root, base, current['sources']) != proof.get('deleted_sources'):
        raise Hold('Evidence deletion inventory differs')
    verify_git_postimage(root, current, base)


def source_hygiene(root):
    forbidden = []
    for name in ('scripts', 'cmd', 'internal'):
        for path in (root / name).rglob('*'):
            if path.name == '__pycache__' or path.suffix in ('.pyc', '.pyo', '.syso') or path.name.endswith(('.test', '.test.exe')):
                forbidden.append(path.relative_to(root).as_posix())
    if forbidden:
        raise Hold('Generated artifacts in persistent source: ' + ', '.join(forbidden[:10]))
    return {'generated_source_artifact_count': 0}


def environment(work, create=True):
    env = os.environ.copy()
    for key, child in [('GOCACHE', 'go-build'), ('GOMODCACHE', 'modules'), ('GOPATH', 'gopath'),
                       ('GOTMPDIR', 'go-tmp'), ('TEMP', 'tmp'), ('TMP', 'tmp'), ('TMPDIR', 'tmp'),
                       ('GOLANGCI_LINT_CACHE', 'lint-cache'), ('XDG_CACHE_HOME', 'xdg-cache'),
                       ('XDG_CONFIG_HOME', 'xdg-config'), ('XDG_DATA_HOME', 'xdg-data'),
                       ('DOTNET_CLI_HOME', 'dotnet')]:
        path = work / child
        if create:
            path.mkdir(exist_ok=True)
        safe_directory(path)
        env[key] = str(path)
    env.update(GOTOOLCHAIN='local', GOENV='off', GOWORK='off', GOPROXY='off', GOSUMDB='off',
               GOTELEMETRY='off', GOFLAGS='-mod=vendor -p=1 -count=1', GOEXPERIMENT='',
               FLASHGATE_WORK_ROOT=str(work), PYTHONDONTWRITEBYTECODE='1',
               POWERSHELL_TELEMETRY_OPTOUT='1', GIT_OPTIONAL_LOCKS='0',
               DOTNET_SKIP_FIRST_TIME_EXPERIENCE='1')
    return env


def tools_binding(env):
    result = {}
    for name in ('go', 'golangci-lint', 'pwsh', 'git'):
        executable = shutil.which(name, path=env['PATH'])
        if not executable:
            raise Hold('Required executable unavailable: ' + name)
        result[name] = {'path': str(Path(executable).resolve()), 'sha256': digest(executable)}
    return result


def native_shell_paths(search):
    paths = {}
    for name in NATIVE_SHELL_FIXED:
        path = NATIVE_SHELL_BIN / name
        paths['shell:fixed:' + name] = str(path) if path.is_file() and os.access(path, os.X_OK) else None
    for name in NATIVE_SHELL_SEARCHED:
        paths['shell:PATH:' + name] = shutil.which(name, path=search) if search is not None else None
    return paths


def native_runtime_file(path):
    original = Path(path)
    resolved = original.resolve()
    # Debian-derived systems may store the standard startup file under /etc.
    startup = (re.fullmatch(r'/usr/lib/python\d+\.\d+/sitecustomize\.py', str(original))
               and resolved == Path('/etc') / original.parent.name / original.name)
    if not original.is_absolute() or not (startup or any(resolved.is_relative_to(root) for root in NATIVE_RUNTIME_ROOTS)):
        raise Hold('Native shell runtime path outside the supported system layout')
    return resolved


def native_shell_loader():
    loader = NATIVE_SHELL_LOADERS.get(platform.machine())
    if loader is None:
        return None
    resolved = native_runtime_file(loader)
    return loader if resolved.is_file() and os.access(resolved, os.X_OK) else None


def native_shell_runtime(root, env, helpers, tools):
    # Probe only the declared system programs used by the native shell gates.
    # The glibc loader lists their resolved objects without running the helpers.
    paths = [helpers.get('bash'), tools.get('git', {}).get('path'),
             *(value for key, value in helpers.items() if key.startswith(('shell:fixed:', 'shell:PATH:')))]
    search = env.get('PATH', '')
    overrides = ('BASH_ENV', 'ENV', 'GCONV_PATH', 'GIT_EXEC_PATH', 'LOCPATH',
                 'PYTHONHOME', 'PYTHONPATH', 'PYTHONSTARTUP', 'PYTHONUSERBASE')
    cache = Path('/etc/ld.so.cache')
    if (not cache.is_file() or os.path.lexists('/etc/ld.so.preload')
            or not all(Path(part).is_absolute() for part in search.split(os.pathsep))
            or any(env.get(key) for key in overrides)
            or any(value for key, value in env.items() if key.startswith(('LD_', 'BASH_FUNC_')))
            or not all(path and Path(path).resolve().parent == NATIVE_SHELL_BIN.resolve() for path in paths)):
        return None
    module_probe = '''import json, os, sys, encodings.utf_8
print(json.dumps([sys.path, sorted({p for m in sys.modules.values()
    for p in (getattr(m, '__file__', None), getattr(m, '__cached__', None)) if p})]))'''
    try:
        loader = native_shell_loader()
        if loader is None:
            return None
        runtime = {'shell:runtime:loader': str(loader), 'shell:runtime:cache': str(cache)}
        interpreter = helpers['shell:PATH:python3']
        python = subprocess.run([interpreter, '-B', '-c', module_probe], cwd=root, env=env,
                                capture_output=True, text=True, check=True, timeout=5)
        module_paths, modules = json.loads(python.stdout)
        extensions = set()
        for path in modules:
            source = native_runtime_file(path)
            runtime['shell:python:' + path] = str(source) if source.is_file() else None
            if source.suffix == '.so':
                extensions.add(source)
        for path in filter(None, module_paths):
            source = native_runtime_file(path)
            if source.is_dir():
                for entry in sorted(source.glob('*.pth')):
                    runtime['shell:python:' + str(entry)] = str(native_runtime_file(entry))
            elif source.suffix == '.zip':
                runtime['shell:python:' + path] = str(source) if source.is_file() else None
            else:
                raise Hold('Unresolved native Python import path')
        for program in sorted({Path(path).resolve() for path in paths} | extensions):
            output = subprocess.run([str(loader), '--list', str(program)], env={**env, 'LC_ALL': 'C'},
                                    capture_output=True, text=True, check=True, timeout=5).stdout
            if output.strip() == 'statically linked':
                # This also covers extension modules with no ELF NEEDED entries.
                runtime['shell:runtime:static:' + str(program)] = str(program)
                continue
            objects = []
            for line in output.splitlines():
                row = line.strip()
                if row.startswith('linux-vdso.so.'):
                    continue
                match = re.fullmatch(r'(?:[^ ]+ => )?(/.+) \(0x[0-9a-f]+\)', row)
                if not match:
                    raise Hold('Unresolved native shell loader dependency')
                library = native_runtime_file(match[1])
                if not library.is_file():
                    raise Hold('Missing native shell loader dependency')
                objects.append(library)
            if not objects:
                raise Hold('Native shell loader dependency list is empty')
            for library in objects:
                runtime['shell:runtime:' + str(program) + ':' + str(library)] = str(library)
    except (OSError, Hold, ValueError, TypeError, KeyError, subprocess.SubprocessError):
        return None
    return runtime


def validation_helpers(root, env, tools):
    bash = Path(r'C:\Program Files\Git\bin\bash.exe') if os.name == 'nt' else Path('/usr/bin/bash')
    paths = {'bash': str(bash) if bash.is_file() else None}
    search = env.get('PATH')
    if search is not None:
        for name in ('gcc', 'g++', 'clang', 'clang++', 'cc', 'c++', 'ar', 'as', 'ld', 'pkg-config'):
            paths[name] = shutil.which(name, path=search)
        for key in ('CC', 'CXX', 'AR', 'PKG_CONFIG'):
            if value := env.get(key):
                paths[key] = shutil.which(value, path=search)
    if 'go' in tools:
        go_root = Path(env.get('GOROOT') or Path(tools['go']['path']).parent.parent)
        for directory in sorted((go_root / 'pkg' / 'tool').glob('*')):
            for name in ('compile', 'link', 'asm', 'cgo', 'vet', 'cover'):
                path = directory / (name + ('.exe' if os.name == 'nt' else ''))
                if path.is_file():
                    paths['go:' + directory.name + '/' + name] = str(path)
    if 'pwsh' in tools:
        directory = Path(tools['pwsh']['path']).parent
        for name in ('System.Management.Automation.dll', 'Microsoft.CodeAnalysis.dll',
                     'Microsoft.CodeAnalysis.CSharp.dll', 'pwsh.runtimeconfig.json'):
            path = directory / name
            paths['pwsh:' + name] = str(path) if path.is_file() else None
    if os.name == 'nt':
        directory = bash.parent.parent / 'usr' / 'bin'
        for name in ('bash.exe', 'msys-2.0.dll', 'msys-iconv-2.dll', 'msys-intl-8.dll'):
            path = directory / name
            paths['git-bash:' + name] = str(path) if path.is_file() else None
        system = Path(env.get('SYSTEMROOT') or env.get('SystemRoot') or 'C:/Windows') / 'System32'
        for name in ('ntdll.dll', 'kernel32.dll', 'ucrtbase.dll'):
            path = system / name
            paths[name] = str(path) if path.is_file() else None
    else:
        paths.update(native_shell_paths(search))
        runtime = native_shell_runtime(root, env, paths, tools)
        if runtime is not None:
            paths.update(runtime)
    resolved = {name: Path(path).resolve() if path else None for name, path in paths.items()}
    hashes = {path: digest(path) for path in set(resolved.values()) if path is not None}
    return {name: [str(path), hashes[path]] if path is not None else None for name, path in resolved.items()}


def binding(root, env, *, check_ignored=True):
    # Keep the complete tested postimage for integrity and independent review.
    # Phase input projections are separate from this candidate identity.
    names = {'PATH', 'PATHEXT', 'AR', 'CC', 'CXX', 'FC', 'GCCGO', 'GCCGOTOOLDIR',
             'PKG_CONFIG', 'PKG_CONFIG_PATH', 'PKG_CONFIG_LIBDIR', 'PKG_CONFIG_SYSROOT_DIR',
             'CFLAGS', 'CPPFLAGS', 'CXXFLAGS', 'FFLAGS', 'LDFLAGS', 'CPATH',
             'C_INCLUDE_PATH', 'CPLUS_INCLUDE_PATH', 'LIBRARY_PATH', 'COMPILER_PATH',
             'GCC_EXEC_PREFIX', 'SDKROOT', 'MACOSX_DEPLOYMENT_TARGET', 'INCLUDE', 'LIB', 'LIBPATH',
             'GIT_DIR', 'GIT_WORK_TREE', 'FLASHGATE_TASK_ROOT', 'FLASHGATE_WORK_ROOT',
             'TEMP', 'TMP', 'TMPDIR', 'SystemRoot', 'COMSPEC', 'PSModulePath',
             'DOTNET_ROOT', 'DOTNET_HOME', 'BASH_ENV', 'ENV', 'HOME', 'USERPROFILE',
             'MSYSTEM', 'LANG', 'LC_ALL', 'TZ', 'PYTHONPATH', 'PYTHONHOME'}
    names.update(('AWKPATH', 'AWKLIBPATH', 'BASHOPTS', 'SHELLOPTS', 'POSIXLY_CORRECT',
                  'GCONV_PATH', 'GIT_EXEC_PATH', 'LOCPATH'))
    # Include architecture, cgo security flags and future Go build settings.
    # Record hashes only, including the distinction between absent and empty.
    names.update(name for name in env if name.startswith(
        ('GO', 'CGO_', 'PKG_CONFIG_', 'LD_', 'DYLD_', 'LC_', 'DOTNET_', 'GIT_CONFIG_', 'PYTHON', 'BASH_FUNC_')))
    work = env.get('FLASHGATE_WORK_ROOT')
    with binding_index(root, work) as (indexed, index_file, git_dir, verify_index):
        postimage = sources(root, check_ignored=check_ignored, indexed=indexed, index_file=index_file)
        tools = tools_binding(env)
        helpers = validation_helpers(root, env, tools)
        if verify_index is not None:
            verify_index()  # Recheck at the former separate mode observation.
        modes = git_modes(root, postimage, indexed=indexed)
        blobs = git_blobs(root, postimage, work, git_dir=git_dir)
    native_shell_reusable = os.name == 'nt' or 'shell:runtime:loader' in helpers
    return {'sources': postimage, 'git_modes': modes,
              'git_blobs': blobs, 'tools': tools,
              'helpers': helpers,
              'native_shell_reusable': native_shell_reusable,
            'os': [platform.system(), platform.release(), platform.machine(), platform.version()],
            'python': [sys.version, digest(sys.executable)],
             'environment': {name: identity(env.get(name.upper() if os.name == 'nt' else name))
                             for name in sorted(names)},
            'actor': os.getuid() if hasattr(os, 'getuid') else os.environ.get('USERNAME', '')}


@contextlib.contextmanager
def checkout_descriptor(root):
    """Open the actual directory through nonfollowing, directory-relative FDs."""
    root = Path(os.path.abspath(root))
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW | os.O_CLOEXEC
    descriptor = None
    try:
        try:
            descriptor = os.open(root.anchor, flags)
            for component in root.parts[1:]:
                child = os.open(component, flags, dir_fd=descriptor)
                os.close(descriptor)
                descriptor = child
            if not stat.S_ISDIR(os.fstat(descriptor).st_mode):
                raise Hold('Checkout lock requires a directory')
        except OSError as error:
            raise Hold('Nonfollowing checkout directory lock unavailable') from error
        yield descriptor
    finally:
        if descriptor is not None:
            os.close(descriptor)


@contextlib.contextmanager
def heavy_lock(resource, root):
    # Linux locks the existing checkout directory inode without creating or
    # writing a lock file. Separate work roots share that same kernel lock.
    # OS locks release on death; independent checkouts remain separate.
    if os.name == 'nt':
        import ctypes
        from ctypes import wintypes
        kernel = ctypes.WinDLL('kernel32', use_last_error=True)
        kernel.CreateMutexW.argtypes = [ctypes.c_void_p, wintypes.BOOL, wintypes.LPCWSTR]
        kernel.CreateMutexW.restype = wintypes.HANDLE
        kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
        kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        kernel.ReleaseMutex.argtypes = [wintypes.HANDLE]
        # No shared filesystem write or machine-wide lock. Every Windows
        # task for this checkout, including its native stage, uses this key.
        handle = kernel.CreateMutexW(None, False, 'Local\\FlashGateValidation-' + identity(str(root).casefold()))
        if not handle:
            raise Hold('Checkout mutex unavailable')
        acquired = False
        try:
            state = kernel.WaitForSingleObject(handle, 0)
            acquired = state in (0, 0x80)
            if state == 0x102:
                raise ResourceHold('Checkout heavy validation active')
            if state != 0:
                raise Hold('Checkout lock ownership unconfirmed')
            yield
        finally:
            if acquired:
                kernel.ReleaseMutex(handle)
            kernel.CloseHandle(handle)
        return
    import fcntl
    with checkout_descriptor(root) as descriptor:
        try:
            fcntl.flock(descriptor, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as error:
            raise ResourceHold('Checkout heavy validation active') from error
        except OSError as error:
            raise Hold('Checkout heavy validation active or filesystem lock unavailable') from error
        try:
            with checkout_descriptor(root) as current:
                before, after = os.fstat(descriptor), os.fstat(current)
                if (before.st_dev, before.st_ino) != (after.st_dev, after.st_ino):
                    raise Hold('Checkout directory binding changed while acquiring its lock')
            yield
        finally:
            fcntl.flock(descriptor, fcntl.LOCK_UN)


def run_process(root, work, name, argv, env, timeout=1800):
    stdout, stderr = work / (name + '.stdout'), work / (name + '.stderr')
    start = time.monotonic()
    if os.name == 'nt':
        request, result = work / (name + '.request.json'), work / (name + '.process.json')
        write(request, {'executable': argv[0], 'arguments': argv[1:], 'directory': str(root),
                        'stdout': str(stdout), 'stderr': str(stderr), 'timeout_ms': int(timeout * 1000)})
        # Reuse the C# Windows process-tree owner, not taskkill/PID discovery.
        bridge = Path(__file__).with_name('validation-process.ps1')
        child = subprocess.run([shutil.which('pwsh', path=env['PATH']), '-NoProfile', '-NonInteractive',
                                '-File', str(bridge), '-RequestPath', str(request), '-ResultPath', str(result)],
                               env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                               timeout=timeout + 120, check=False)
        if child.returncode or not result.is_file():
            raise Hold('Windows process bridge did not confirm completion')
        process = load(result)
    else:
        # Reuse the existing Linux session/start-identity owner directly. Its
        # CLI's short fixture budget is independent of this suite budget.
        spec = importlib.util.spec_from_file_location('bounded_validation', Path(__file__).with_name('bounded-process-runner.py'))
        module = importlib.util.module_from_spec(spec)
        sys.modules[spec.name] = module
        spec.loader.exec_module(module)
        args = argparse.Namespace(command=argv, working_directory=str(root), timeout_seconds=timeout,
                                  maximum_bytes=33554432, stdout_file=str(stdout), stderr_file=str(stderr))
        previous = os.environ.copy()
        try:
            os.environ.update(env)
            fields = module._run_bounded_process(args)
        finally:
            os.environ.clear()
            os.environ.update(previous)
        process = {'status': fields[1], 'exit_code': None if fields[2] == 'none' else int(fields[2]),
                   'timed_out': fields[3] == 'true', 'failure_reason': fields[5], 'output_limit': fields[4] == 'true'}
    process['seconds'] = round(time.monotonic() - start, 3)
    process['artifacts'] = [[p.name, digest(p)] for p in (stdout, stderr)]
    reason = process['failure_reason']
    if process['exit_code'] is None or any(word in reason for word in ('Unknown', 'Unconfirmed', 'CleanupFailure', 'CleanupUnconfirmed')):
        process['status'] = 'HOLD'
    return process


def assert_no_competing_go():
    """Observe names only; process discovery never authorizes termination."""
    if os.name == 'nt':
        import csv
        executable = str(Path(os.environ.get('SystemRoot', 'C:/Windows')) / 'System32/tasklist.exe')
        result = subprocess.run([executable, '/FO', 'CSV', '/NH'], capture_output=True, timeout=15, check=False)
        if result.returncode:
            raise Hold('Competing process state unavailable')
        names = [row[0].casefold() for row in csv.reader(result.stdout.decode(errors='replace').splitlines()) if row]
        busy = any(name == 'go.exe' or name.endswith('.test.exe') for name in names)
    else:
        busy = False
        for entry in Path('/proc').iterdir():
            if not entry.name.isdecimal():
                continue
            try:
                name = (entry / 'comm').read_text().strip()
                busy = busy or name == 'go' or name.endswith('.test')
            except (FileNotFoundError, ProcessLookupError):
                continue
            except PermissionError as error:
                raise Hold('Competing process state unavailable') from error
    if busy:
        raise ResourceHold('Competing Go process observed; no process was stopped')


def project_markdown(name):
    return name in DOCUMENT_ROOT_FILES or (name.startswith('docs/') and name.endswith('.md'))


def bound_source_bytes(root, name, record):
    with source_boundary(root) as root_fd, source_file(root, root_fd, name) as (stream, mode):
        body = stream.read()
    if (hashlib.sha256(body).hexdigest(), mode) != record:
        raise Hold('Source changed during scope selection: ' + name)
    return body


def documentation_asset(name):
    return (name.startswith(('docs/', 'assets/branding/', 'assets/diagrams/'))
            and PurePosixPath(name).suffix in DOCUMENT_IMAGES)


def image_shape(name, body):
    if name.endswith('.png'):
        return body.startswith(b'\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR')
    if name.endswith(('.jpg', '.jpeg')):
        return body.startswith(b'\xff\xd8\xff') and body.endswith(b'\xff\xd9')
    if name.endswith('.gif'):
        return body.startswith((b'GIF87a', b'GIF89a')) and body.endswith(b';')
    if len(body) > 8 * 1024 * 1024 or b'<!DOCTYPE' in body or b'<!ENTITY' in body:
        return False
    try:
        return ET.fromstring(body).tag == '{http://www.w3.org/2000/svg}svg'
    except ET.ParseError:
        return False


def referenced_images(root, tree, blobs, postimage):
    result = set()
    for name in sorted(tree.keys() | postimage.keys()):
        if not project_markdown(name):
            continue
        texts = []
        if name in tree and tree[name][0] == '100644':
            texts.append(bytes(blobs[tree[name][1]]))
        if name in postimage:
            texts.append(bound_source_bytes(root, name, postimage[name]))
        for text in texts:
            try:
                body = text.decode('utf-8')
            except UnicodeDecodeError:
                continue
            for target in re.findall(r'!\[[^\]\n]*\]\(<?([^\s)>]+)>?(?:\s+"[^"\n]*")?\)', body):
                result.add(posixpath.normpath(posixpath.join(posixpath.dirname(name), target)))
    return result


def document_scope(name, old, new, go_directories, referenced):
    if (name in TECHNICAL_DOCUMENTS or name.startswith(('docs/generated/', 'docs/testdata/'))
            or any(str(parent) in go_directories for parent in PurePosixPath(name).parents)):
        return 'technical-documentation'
    versions = [body for body in (old, new) if body is not None]
    if not versions:
        return 'unknown'
    if project_markdown(name):
        try:
            prose = all(body.decode('utf-8').startswith('# ') and b'\x00' not in body for body in versions)
        except UnicodeDecodeError:
            prose = False
        if prose:
            return 'documentation-contract' if name in ARCHIVE_NAMING_INPUTS else 'documentation'
    if name in referenced and all(image_shape(name, body) for body in versions):
        return 'documentation'
    return 'unknown'


def base_blobs(root, tree):
    """Read immutable Git bytes, including differences hidden by clean conversion."""
    oids = sorted({oid for mode, oid in tree.values() if mode in ('100644', '100755')})
    raw = git(root, 'cat-file', '--batch', stdin=''.join(oid + '\n' for oid in oids).encode())
    position = 0
    blobs = {}
    for oid in oids:
        end = raw.find(b'\n', position)
        header = raw[position:end].split()
        if end == -1 or len(header) != 3 or header[:2] != [oid.encode(), b'blob'] or not header[2].isdigit():
            raise Hold('Invalid Git base blob inventory')
        position = end + 1 + int(header[2])
        if raw[position:position + 1] != b'\n':
            raise Hold('Incomplete Git base blob')
        blobs[oid] = memoryview(raw)[end + 1:position]
        position += 1
    if position != len(raw):
        raise Hold('Unexpected Git base blob inventory')
    return blobs


def path_scope(name):
    if name == 'VERSION':
        return 'release-freeze'
    if name == 'CHANGELOG.md':
        return 'release-source'
    if (re.fullmatch(r'cmd/doccheck/(?:benchmark_(?:acceptance|history|inventory|proof)|workflow_acceptance)(?:_test)?\.go', name)
            or re.fullmatch(r'internal/gotest/[^/]+\.go', name)):
        return 'validation-infrastructure'
    if re.fullmatch(r'cmd/doccheck/[^/]+\.go', name):
        return 'development-tool'
    if re.fullmatch(r'cmd/releaseaudit/[^/]+\.go', name):
        return 'release-tool'
    if name.startswith(('.github/workflows/', 'cmd/mcpcheck/')) or name in (
            'cmd/server/native_directory_acceptance_test.go', 'cmd/server/resource_wire_test.go',
            'scripts/validation.py', 'scripts/test-validation.py', 'scripts/test.ps1',
            'scripts/Test-GoCoverage.ps1', 'scripts/check-coverage-baseline.py', 'scripts/coverage-baseline.json',
            'scripts/test_coverage_baseline.py', 'scripts/coverage_validation.py'):
        return 'validation-infrastructure'
    if name.startswith('cmd/server/testdata/'):
        return 'platform-security'
    if re.fullmatch(r'(?:cmd/server|internal/(?:[^/]+/)*[^/]+)/[^/]+\.go', name):
        # These packages own the native request boundary. Classify their
        # contracts consistently even when filenames carry no platform suffix.
        if (name.startswith(('internal/security/', 'internal/fs/', 'internal/fsapp/', 'internal/config/',
                             'internal/capability/', 'internal/mcp/', 'internal/protocol/', 'internal/runtimecheck/',
                             'internal/roots/', 'internal/rootdiscovery/', 'internal/execution/',
                             'internal/operation/', 'internal/resource/', 'internal/strictjson/',
                             'internal/diagnostics/', 'internal/wiretrace/'))
                or re.search(r'_(windows|linux|unix|other)(?:_test)?\.go$', name)):
            return 'platform-security'
        if name.startswith(('cmd/server/', 'internal/audit/', 'internal/host', 'internal/job',
                            'internal/lifecycle/')):
            return 'host-lifecycle'
        return 'product-test' if name.endswith('_test.go') else 'product'
    if name.startswith(('internal/mcptest/testdata/', 'internal/version/testdata/')):
        return 'test-fixture'
    return 'unknown'


def checkout_line_endings(root, names):
    autocrlf = git(root, 'config', '--default=false', '--get', 'core.autocrlf').removesuffix(b'\n').lower()
    if autocrlf not in (b'true', b'false', b'input'):
        autocrlf = git(root, 'config', '--type=bool', '--get', 'core.autocrlf').strip()
    eol = git(root, 'config', '--default=native', '--get', 'core.eol').removesuffix(b'\n').lower()
    path_attributes = {name.encode('utf-8'): {} for name in names}
    raw = git(root, 'check-attr', '--all', '--stdin', '-z', stdin=b'\0'.join(path_attributes) + b'\0')
    fields = raw.split(b'\0')
    if fields[-1] or (len(fields) - 1) % 3:
        raise Hold('Git checkout attribute readback is incomplete')
    for path, key, value in zip(fields[0:-1:3], fields[1:-1:3], fields[2:-1:3]):
        if path not in path_attributes or key in path_attributes[path] or not key:
            raise Hold('Git checkout attribute readback is inconsistent')
        path_attributes[path][key] = value
    return autocrlf, eol, path_attributes


def allows_checkout_crlf(autocrlf, configured_eol, attributes):
    # Git's legacy crlf attribute and other checkout transformations are
    # outside this LF-to-CRLF exception. check-attr never runs the transforms.
    if (attributes.keys() & {b'crlf', b'filter', b'working-tree-encoding'}
            or attributes.get(b'ident') not in (None, b'unset')):
        return False
    text, eol = attributes.get(b'text'), attributes.get(b'eol')
    if text not in (None, b'set', b'auto') or eol not in (None, b'lf', b'crlf'):
        return False
    if eol is not None:
        return eol == b'crlf'
    if autocrlf == b'true':
        return True
    return (autocrlf == b'false' and text is not None
            and (configured_eol == b'crlf' or (configured_eol == b'native' and os.name == 'nt')))


def unchanged_scope_paths(root, names, tree, blobs, postimage, projected):
    unchanged, crlf_candidates = set(), {}
    for name in names:
        entry = tree.get(name)
        if entry != projected.get(name) or entry is None or entry[0] not in ('100644', '100755'):
            continue
        sha, mode = postimage[name]
        original = blobs[entry[1]]
        if hashlib.sha256(original).hexdigest() == sha:
            unchanged.add(name)
            continue
        regular_modes = ((0o666,) if os.name == 'nt'
                         else (0o700, 0o755) if entry[0] == '100755' else (0o600, 0o644))
        if mode not in regular_modes:
            continue
        canonical = bytes(original)
        if (b'\n' not in canonical or canonical.startswith(b'\xef\xbb\xbf')
                or re.search(rb'[\x00-\x08\x0b-\x1f\x7f]', canonical)):
            continue
        try:
            text = canonical.decode('utf-8')
        except UnicodeDecodeError:
            continue
        if re.search(r'[\x80-\x9f]', text):
            continue
        representation = canonical.replace(b'\n', b'\r\n')
        if hashlib.sha256(representation).hexdigest() == sha:
            crlf_candidates[name] = representation
    if not crlf_candidates:
        return unchanged

    attribute_paths = git_attribute_paths(crlf_candidates)
    present_attributes = sorted(attribute_paths & postimage.keys())
    verify_absent(root, attribute_paths - postimage.keys(), 'Unbound Git attribute file')
    for name in present_attributes:
        bound_source_bytes(root, name, postimage[name])
    autocrlf, eol, attributes = checkout_line_endings(root, crlf_candidates)
    for name, representation in crlf_candidates.items():
        if (bound_source_bytes(root, name, postimage[name]) == representation
                and allows_checkout_crlf(autocrlf, eol, attributes[name.encode('utf-8')])):
            unchanged.add(name)
    if checkout_line_endings(root, crlf_candidates) != (autocrlf, eol, attributes):
        raise Hold('Git checkout attributes or configuration changed during scope selection')
    verify_absent(root, attribute_paths - postimage.keys(), 'Unbound Git attribute file')
    for name in present_attributes:
        bound_source_bytes(root, name, postimage[name])
    return unchanged


def change_scopes(root, current, base, extra=()):
    tree = git_tree(root, base)
    blobs = base_blobs(root, tree)
    postimage = {name: (sha, mode) for name, sha, mode in current['sources']}
    modes = dict(current['git_modes'])
    projected = projected_git_entries(current)
    names = sorted(tree.keys() | postimage.keys() | set(extra))
    for name in names:
        source_parts(name)
    unchanged = unchanged_scope_paths(root, names, tree, blobs, postimage, projected)
    go_directories = {str(PurePosixPath(name).parent) for name in tree.keys() | postimage.keys()
                      if name.endswith('.go')}
    images = None
    scopes = {}
    for name in names:
        before = tree.get(name)
        after = postimage.get(name)
        old = blobs[before[1]] if before and before[0] in ('100644', '100755') else None
        sha = after[0] if after else None
        if name in unchanged and name not in extra:
            continue
        if before and after and before[0] != modes[name]:
            scopes[name] = 'unknown-mode-change'
            continue
        if (before and old is None) or (after and after[1] & (stat.S_ISUID | stat.S_ISGID | stat.S_ISVTX)):
            raise Hold('Source or Git base mode cannot be bound: ' + name)
        scope = path_scope(name)
        is_asset = documentation_asset(name)
        if project_markdown(name) or is_asset or name in TECHNICAL_DOCUMENTS:
            if ((before and before[0] != '100644') or
                    (after and (modes[name] != '100644' or
                                after[1] not in ((0o666,) if os.name == 'nt' else (0o600, 0o644))))):
                scopes[name] = 'unknown-mode-change'
                continue
            if is_asset and images is None:
                images = referenced_images(root, tree, blobs, postimage)
            new = bound_source_bytes(root, name, after) if after is not None else None
            scope = document_scope(name, bytes(old) if old is not None else None, new,
                                   go_directories, images or set())
        if name == 'CHANGELOG.md' and old is not None and after is not None:
            with source_boundary(root) as root_fd, source_file(root, root_fd, name) as (stream, mode):
                payload = stream.read()
            if hashlib.sha256(payload).hexdigest() != sha or mode != after[1]:
                raise Hold('Changelog changed during classification')
            if RELEASE_HEADING.findall(old) != RELEASE_HEADING.findall(payload):
                scope = 'release-freeze'
            elif not payload.startswith(b'# ') or not bytes(old[:2]) == b'# ':
                scope = 'unknown'
        elif scope in ('product', 'product-test') and (old is None or after is None):
            scope = 'unknown'
        scopes[name] = scope
    return scopes


def fast_packages(root, env, go, scopes):
    products = {name for name, scope in scopes.items() if scope in GO_SCOPES | HOST_SCOPES}
    packages = {name.split('/testdata/', 1)[0] if '/testdata/' in name else
                str(PurePosixPath(name).parent) for name in products}
    if all(name.endswith('_test.go') and '/testdata/' not in name for name in products):
        return sorted('./' + name for name in packages)
    # Resolve reverse dependencies of changed implementation packages, including
    # test-only import edges. Failure to resolve the graph keeps the full suite.
    command = [go, 'list', '-json=ImportPath,Dir,Imports,TestImports,XTestImports,EmbedFiles,TestEmbedFiles,XTestEmbedFiles',
               './...']
    try:
        output = subprocess.run(command, cwd=root, env=env, capture_output=True, check=True,
                                timeout=60, encoding='utf-8').stdout
        decoder = json.JSONDecoder()
        graph = {}
        while output.strip():
            row, end = decoder.raw_decode(output.lstrip())
            output = output.lstrip()[end:]
            directory = Path(row['Dir']).relative_to(root).as_posix()
            if directory in graph:
                return ['./...']
            graph[directory] = row
        if not packages <= graph.keys():
            return ['./...']
        # A Go file used as an embedded resource has an additional consumer.
        impacted = {graph[name]['ImportPath'] for name in packages}
        for directory, row in graph.items():
            fields = ('EmbedFiles', 'TestEmbedFiles', 'XTestEmbedFiles')
            if any(f'{directory}/{path}' in products for field in fields for path in row.get(field, [])):
                impacted.add(row['ImportPath'])
        while True:
            expanded = impacted | {row['ImportPath'] for row in graph.values()
                                   if any(impacted.intersection(row.get(field, []))
                                          for field in ('Imports', 'TestImports', 'XTestImports'))}
            if expanded == impacted:
                break
            impacted = expanded
        return sorted('./' + name for name, row in graph.items() if row['ImportPath'] in impacted)
    except (OSError, KeyError, ValueError, subprocess.SubprocessError):
        return ['./...']


def packages_for_plan(mode, root, env, current, scopes, integration_bound):
    kinds = set(scopes.values())
    broad = kinds & FULL_VALIDATION_SCOPES
    if (integration_bound and kinds & (GO_SCOPES | HOST_SCOPES)
            and (not broad or (mode == 'FAST' and broad == {'validation-infrastructure'}))):
        return fast_packages(root, env, current['tools']['go']['path'], scopes)
    return None


def require_fast_selection(changed):
    if not changed or '' in changed:
        raise Hold('FAST needs a changed source or an explicit --changed path')


def native_inventory_inputs(root, current):
    # mcpcheck reads these helpers directly, outside the Go import graph.
    postimage = {name: (sha, mode) for name, sha, mode in current['sources']}
    if NATIVE_INVENTORY_HELPERS not in postimage:
        return None
    body = bound_source_bytes(root, NATIVE_INVENTORY_HELPERS, postimage[NATIVE_INVENTORY_HELPERS])
    try:
        paths = json.loads(body.decode('utf-8'))
        if (not isinstance(paths, list) or not paths or
                any(not isinstance(path, str) or not re.fullmatch(r'[A-Za-z0-9_./-]+\.go', path)
                    or path not in postimage for path in paths)
                or len({path.lower() for path in paths}) != len(paths)):
            return None
        for path in paths:
            source_parts(path)
    except (ValueError, Hold):
        return None
    return set(paths)


def plan(mode, changed, root, work, tools, *, scopes=None, packages=None, integration_bound=True, source_base=None,
         inventory_inputs=(), coverage_budgets=None):
    go, pwsh, lint = (tools[name]['path'] for name in ('go', 'pwsh', 'golangci-lint'))
    ps = [pwsh, '-NoProfile', '-NonInteractive', '-File']
    host = 'windows' if os.name == 'nt' else 'linux'
    steps = []
    def add(name, args, heavy=False):
        steps.append({'name': name, 'argv': args, 'heavy': heavy})
    scopes = scopes if scopes is not None else {p: path_scope(p) for p in changed}
    kinds = set(scopes.values())
    validation_change = 'validation-infrastructure' in kinds
    full = (not integration_bound or not kinds or packages == ['./...'] or inventory_inputs is None
            or bool(kinds & (FULL_VALIDATION_SCOPES - {'validation-infrastructure'}))
            or (mode == 'CANDIDATE' and validation_change))
    product = bool(kinds & (GO_SCOPES | HOST_SCOPES))
    local_host = full or bool(kinds & HOST_SCOPES)
    release = bool(kinds & {'release-tool', 'release-source', 'release-freeze'})
    developer = 'development-tool' in kinds
    docs = full or (mode == 'CANDIDATE' and product) or developer or bool(
        kinds & (DOCUMENT_SCOPES | {'release-source'}))
    shell = full or (validation_change and any(path.startswith(('.github/', 'scripts/')) for path in changed))
    mcpcheck_changed = any(path.startswith('cmd/mcpcheck/') for path in changed)
    whole_mcpcheck = mode == 'FAST' and not full and (mcpcheck_changed or './cmd/mcpcheck' in (packages or ()))
    # Any test file in this package can acquire or drop a selected native test.
    # The Go contract resolves the active files and exact identities.
    if (full or whole_mcpcheck or mcpcheck_changed or
            any(path in inventory_inputs or re.fullmatch(r'cmd/server/[^/]+_test\.go', path) for path in changed)):
        selection = [] if whole_mcpcheck else ['-run', '^TestCoverageInventoryMatchesActiveSource$']
        add('mcp-inventory', [go, 'test', '-json', *selection, './cmd/mcpcheck'])
    if docs:
        if os.name == 'nt':
            add('documentation-wrapper', ps + ['scripts/Test-DocumentationConsistency.ps1'])
        else:
            add('documentation', [go, 'run', './cmd/doccheck'])
    if ('documentation-contract' in kinds and not full
            and not {'./...', './internal/version'}.intersection(packages or ())):
        add('release-doc-contract', [go, 'test', '-count=1', '-run',
                                     '^TestReleaseAndCandidateArtifactNameParity$', './internal/version'], True)
    if full or validation_change:
        add('runner-regressions', [sys.executable, '-B', 'scripts/test-validation.py'])
    if full or any(name.startswith('.github/') or name in (
            'cmd/releaseaudit/workflow_policy_test.go', 'cmd/releaseaudit/workflow_policy_mutation_test.go',
            'scripts/tdqs-requirements-windows.txt') for name in changed):
        add('workflow-policy', [go, 'test', '-mod=vendor', '-count=1', '-json',
                                '-run', '^TestWorkflow(?:DependencyPolicy|Policy.*)$', './cmd/releaseaudit'])
    if shell:
        if os.name == 'nt':
            add('shell', ps + ['scripts/Test-ShellScripts.ps1'])
            add('shell-fixtures', ps + ['scripts/Test-ShellScripts.Tests.ps1', '-WorkingPath', str(work)])
        else:
            add('shell', ['/usr/bin/bash', 'scripts/test-shell-scripts.sh'])
            add('shell-fixtures', ['/usr/bin/bash', 'scripts/test-shell-scripts.tests.sh'])
    if os.name == 'nt' and mode == 'CANDIDATE' and full:
        add('snapshot-fixtures', ps + ['scripts/Test-GitSnapshotSecurity.ps1', '-WorkingPath', str(work)])
    if release:
        add('release-audit', [go, 'run', './cmd/releaseaudit', 'source', '--root', str(root)])
    focused = set()
    if release:
        focused.add('./cmd/releaseaudit')
    if developer:
        focused.add('./cmd/doccheck')
    if product and not full:
        focused.update(packages if packages is not None else ['./...'])
    if mode == 'FAST':
        require_fast_selection(changed)
        if full:
            focused = {'./...'}
        elif validation_change:
            focused.update('./' + str(PurePosixPath(path).parent) for path, scope in scopes.items()
                           if scope == 'validation-infrastructure' and path.endswith('.go'))
            if any(path in ('scripts/Test-GoCoverage.ps1', 'scripts/check-coverage-baseline.py',
                            'scripts/coverage-baseline.json', 'scripts/test_coverage_baseline.py',
                            'scripts/coverage_validation.py') for path in changed):
                add('coverage-fixtures', [sys.executable, '-B', 'scripts/test_coverage_baseline.py'])
        if whole_mcpcheck:
            focused.discard('./cmd/mcpcheck')
        if focused:
            add('focused-tests', [go, 'test', '-json', *(['./...'] if './...' in focused else sorted(focused))], True)
        return steps
    if full or focused:
        add('format', [lint, 'fmt', '--diff'])
        add('vet', [go, 'vet', *(['./...'] if full else sorted(focused))])
        add('lint', [lint, 'run'])
    if not full:
        if focused:
            add('focused-tests', [go, 'test', '-json', *sorted(focused)], True)
        if os.name != 'nt' and focused and (local_host or release or developer):
            add('race', [go, 'test', '-race', '-json', *sorted(focused)], True)
    if not local_host:
        return steps
    if full:
        settings = coverage_budgets or {name: limits[0] for name, limits in coverage_contract.BUDGETS.items()}
        coverage = [sys.executable, '-B', 'scripts/check-coverage-baseline.py', '--pwsh', pwsh,
                    '--platform', host, '--summary', str(work / 'coverage' / host / 'summary.json'),
                    coverage_contract.budget_option(coverage_contract.PACKAGE_SECONDS),
                    str(settings[coverage_contract.PACKAGE_SECONDS])]
        # Report tuning leaves the measuring command and its binding unchanged.
        measure = [*coverage, '--phase', 'measure',
                   coverage_contract.budget_option(coverage_contract.MEASUREMENT_SECONDS),
                   str(settings[coverage_contract.MEASUREMENT_SECONDS])]
        add(coverage_contract.MEASUREMENT_GATE, measure, True)
        steps[-1]['timeout_seconds'] = settings[coverage_contract.MEASUREMENT_SECONDS]
        coverage.extend(('--phase', 'report', coverage_contract.budget_option(coverage_contract.REPORT_SECONDS),
                         str(settings[coverage_contract.REPORT_SECONDS])))
        if source_base is not None:
            coverage.extend(('--base-revision', source_base))
        add('coverage', coverage, True)
        steps[-1]['timeout_seconds'] = settings[coverage_contract.REPORT_SECONDS]
        if os.name != 'nt':
            add('race', [go, 'test', '-race', '-json', './...'], True)
        add('mcp', [go, 'run', '-mod=vendor', './cmd/mcpcheck', '-report', str(work / 'mcp.md'),
                    '-coverage-evidence', str(work / coverage_log(host))], True)
        add(NATIVE_DIRECTORY_GATE, [go, 'run', '-mod=vendor', './cmd/mcpcheck', '-native-directory',
                                    '-report', str(work / NATIVE_DIRECTORY_REPORT)], True)
    binary = work / 'smoke-checkout' / (SMOKE_BUILD_WINDOWS if os.name == 'nt' else SMOKE_BUILD_LINUX)
    add('build', [go, 'build', '-o', str(binary), './cmd/server'], True)
    if os.name == 'nt':
        for name, script, extra in [('smoke', 'smoke-jsonrpc.ps1', []), ('smoke-read', 'smoke-jsonrpc.ps1', ['-ReadOnly']),
                                    ('smoke-negative', 'smoke-jsonrpc-negative.ps1', []), ('startup-negative', 'smoke-startup-negative.ps1', [])]:
            add(name, ps + [str(work / 'smoke-checkout' / 'scripts' / script)] + extra)
    else:
        for name, script, extra in [('smoke', 'smoke-jsonrpc.sh', []), ('smoke-read', 'smoke-jsonrpc.sh', ['--read-only']),
                                    ('smoke-negative', 'smoke-jsonrpc-negative.sh', []), ('startup-negative', 'smoke-startup-negative.sh', [])]:
            add(name, ['/usr/bin/bash', str(work / 'smoke-checkout' / 'scripts' / script)] + extra)
    return steps


def verify_evidence(path, expected, current, steps, *, root, native_probe=None, scopes=None, integration=None):
    with admitted_summary(path, expected) as (proof, raw, base, root_fd):
        verify_evidence_results(proof, current, steps, scopes=scopes, integration=integration)
        verify_resume_origins(proof, base, root_fd)
        if native_probe:
            native_probe(path, proof)
    verify_source_postimage(root, current, proof)
    return hashlib.sha256(raw).hexdigest(), len(raw)


@contextlib.contextmanager
def admitted_summary(path, expected):
    if not expected:
        raise Hold('Evidence requires an independently retained matching SHA-256')
    path = Path(path).absolute()
    base = path.parent
    with source_boundary(base) as root_fd:
        with evidence_file(base, root_fd, path.name) as stream:
            summary_bytes = stream.read()
        summary_digest = hashlib.sha256(summary_bytes).hexdigest()
        if summary_digest != expected.lower():
            raise Hold('Evidence requires an independently retained matching SHA-256')
        proof = parse_json_object(summary_bytes.decode('utf-8'))
        if evidence_inventory(base, root_fd) != proof.get('artifacts'):
            raise Hold('Evidence artifact missing or manipulated, or inventory changed')
        yield proof, summary_bytes, base, root_fd


def successful_result(row):
    return (row.get('status') == 'PASS' and type(row.get('exit_code')) is int
            and row['exit_code'] == 0 and row.get('timed_out') is False
            and not row.get('output_limit') and row.get('failure_reason') in ('', 'None', None))


def verify_evidence_results(proof, current, steps, *, scopes=None, integration=None):
    schema = proof.get('schema')
    if schema not in (1, LOCAL_EVIDENCE_SCHEMA) or proof.get('status') != 'PASS' or proof.get('binding') != current:
        raise Hold('Evidence failed, incomplete or invalidated')
    if scopes is not None and (schema != LOCAL_EVIDENCE_SCHEMA or proof.get('mode') != 'CANDIDATE'
                               or proof.get('scopes') != scopes or proof.get('binding_sha256') != identity(current)
                               or proof.get('platform') != platform.system()):
        raise Hold('Evidence is not a bound candidate for the required change scope')
    if proof.get('plan') != steps:
        raise Hold('Evidence gate/argument scope differs')
    if integration is not None and proof.get('integration') != integration:
        raise Hold('Evidence Hosted-CI contract differs')
    if current.get('native_shell_reusable') is False and any(
            step['name'] in ('shell', 'shell-fixtures', *BUILD_SMOKE_GATES[1:]) for step in steps):
        raise Hold('Native shell helper/runtime binding incomplete')
    results = proof.get('results', [])
    if not isinstance(results, list) or not all(isinstance(row, dict) for row in results):
        raise Hold('Invalid result matrix')
    if [r.get('name') for r in results] != [s['name'] for s in steps]:
        raise Hold('Evidence matrix incomplete')
    for result in results:
        if not successful_result(result):
            raise Hold('Unsuccessful evidence cannot be reused')
    if not proof.get('artifacts'):
        raise Hold('Evidence has no artifacts')


def phase_binding(binding, gate):
    if gate == 'native-linux':
        # Windows toolchain and process environment do not identify the
        # separately probed native execution. Keep the transport and Git subject.
        return {k: binding[k] for k in ('sources', 'git_modes', 'git_blobs', 'native_config')}
    result = {k: v for k, v in binding.items() if k != 'native_config'}
    if gate in SHELL_GATES:
        # These checks parse shell sources or use private task fixtures.
        # Their checkout guards still bind all shell bytes, paths and Git
        # modes. Go test sources are not interpreted by these gates.
        for field in ('sources', 'git_modes', 'git_blobs'):
            if field in result:
                result[field] = [row for row in result[field]
                                 if not re.fullmatch(r'(?:cmd|internal)/.+_test\.go', row[0])]
    # Coverage, MCP and native directory report on wider inventories.
    # Unknown gate dependencies retain the complete local input.
    return result


def resume_step(step, run):
    # Normalize only declared run-local paths. The MCP input has its own
    # independently checked producer binding.
    output_args = {'coverage': ('-OutputRoot', 'coverage'), 'mcp': ('-report', 'mcp.md'),
                   NATIVE_DIRECTORY_GATE: ('-report', NATIVE_DIRECTORY_REPORT),
                   'shell-fixtures': ('-WorkingPath', ''), 'snapshot-fixtures': ('-WorkingPath', '')}
    argv = list(step['argv'])
    paths = [output_args[step['name']]] if step['name'] in output_args else []
    if step['name'] in ('coverage', coverage_contract.MEASUREMENT_GATE):
        paths.append(('--summary', f'coverage/{platform.system().lower()}/summary.json'))
    if step['name'] == 'mcp':
        paths.append(('-coverage-evidence', coverage_log(platform.system())))
    for option, relative in paths:
        if argv.count(option) == 1:
            index = argv.index(option)
            if argv[index:index + 2] == [option, str(run / relative)]:
                argv[index + 1] = '<run>/' + relative
    if step['name'] in BUILD_SMOKE_GATES:
        target = run / 'smoke-checkout'
        for index, value in enumerate(argv):
            if Path(value).is_relative_to(target):
                relative = Path(value).relative_to(run).as_posix()
                argv[index] = '<run>/' + relative
    return {**step, 'argv': argv}


def coverage_log(system):
    return 'coverage/' + system.lower() + '/test.log'


def uses_coverage(steps):
    return any(row['name'] == 'mcp' and '-coverage-evidence' in row['argv'] for row in steps)


def capture_coverage_input(run, result, system):
    name = coverage_log(system)
    files = dict(result['artifacts'])
    with source_boundary(run) as root_fd:
        summary = 'coverage/' + system.lower() + '/summary.json'
        with evidence_file(run, root_fd, summary) as stream:
            raw = stream.read()
        data = parse_json_object(raw.decode('utf-8'))
        if (hashlib.sha256(raw).hexdigest() != files[summary]
                or data.get('status') != 'PASS' or data.get('platform') != system.lower()
                or data.get('test_log_format') != 'go-test-json'
                or ('measurement_sha256' in result and data.get('measurement_sha256') != result['measurement_sha256'])
                or Path(data.get('test_log', '')) != run / name):
            raise Hold('Coverage producer summary does not admit its Go test log')
        with evidence_file(run, root_fd, name) as stream:
            size = os.fstat(stream.fileno()).st_size
    return {'path': name, 'sha256': files[name], 'bytes': size, 'origin': run.name}


def coverage_input(result, system):
    if result is None or not successful_result(result) or result.get('name') != 'coverage':
        raise Hold('Successful Coverage producer required for MCP')
    row = result.get('coverage_input')
    name = coverage_log(system)
    if (not isinstance(row, dict) or set(row) != {'path', 'sha256', 'bytes', 'origin'}
            or row['path'] != name or not isinstance(row['sha256'], str)
            or re.fullmatch('[0-9a-f]{64}', row['sha256']) is None
            or dict(result.get('artifacts', [])).get(name) != row['sha256']
            or type(row['bytes']) is not int or row['bytes'] <= 0
            or not isinstance(row['origin'], str)
            or re.fullmatch('validation-[0-9a-f]{12}', row['origin']) is None):
        raise Hold('Coverage input does not match its gate artifact binding')
    return row


def coverage_arguments(row):
    return ['-coverage-sha256', row['sha256'], '-coverage-bytes', str(row['bytes']),
            '-coverage-origin', row['origin']]


def admit_coverage(run, result, system):
    row = coverage_input(result, system)
    with source_boundary(run) as root_fd, evidence_file(run, root_fd, row['path']) as stream:
        if (os.fstat(stream.fileno()).st_size != row['bytes']
                or hashlib.file_digest(stream, 'sha256').hexdigest() != row['sha256']):
            raise Hold('Coverage evidence drifted before MCP consumption')
    return row


def admit_coverage_measurement(run, measurement, system, root_fd):
    gate = coverage_contract.MEASUREMENT_GATE
    if measurement is None or measurement.get('name') != gate or not successful_result(measurement):
        raise Hold('Coverage report requires a successfully completed Go measurement')
    record_name = coverage_contract.coverage_path(system, coverage_contract.MEASUREMENT_RECORD)
    with evidence_file(run, root_fd, record_name) as stream:
        raw = stream.read()
    files = dict(measurement['artifacts'])
    if hashlib.sha256(raw).hexdigest() != files.get(record_name):
        raise Hold('Coverage measurement record changed')
    record = parse_json_object(raw.decode('utf-8'))
    inputs = record.get('inputs')
    if (record.get('schema') != coverage_contract.MEASUREMENT_SCHEMA or record.get('platform') != system.lower()
            or type(record.get('go_exit_code')) is not int or record['go_exit_code'] != 0
            or not isinstance(inputs, dict) or set(inputs) != {'source_revision', 'sha256'}
            or not re.fullmatch('[0-9a-f]{40}', str(inputs['source_revision']))
            or not re.fullmatch('[0-9a-f]{64}', str(inputs['sha256']))
            or set(record.get('artifacts', {})) != set(coverage_contract.MEASUREMENT_FILES)):
        raise Hold('Coverage measurement record is incomplete')
    for leaf, expected in record['artifacts'].items():
        name = coverage_contract.coverage_path(system, leaf)
        with evidence_file(run, root_fd, name) as stream:
            observed = {'bytes': os.fstat(stream.fileno()).st_size,
                        'sha256': hashlib.file_digest(stream, 'sha256').hexdigest()}
        if observed != expected or observed['sha256'] != files.get(name):
            raise Hold('Coverage measurement artifact changed: ' + leaf)
    return files[record_name]


def verify_coverage_link(proof, base, root_fd):
    rows = {row['name']: row for row in proof['results'] if successful_result(row)}
    gate = coverage_contract.MEASUREMENT_GATE
    if any(step['name'] == gate for step in proof['plan']):
        measurement = rows.get(gate)
        bound = admit_coverage_measurement(base, measurement, proof['platform'], root_fd) if measurement else None
        if 'coverage' in rows and (not bound or rows['coverage'].get('measurement_sha256') != bound):
            raise Hold('Coverage report is detached from its completed measurement')
    if not uses_coverage(proof['plan']):
        return
    if 'coverage' not in rows and 'mcp' not in rows:
        return
    coverage = rows.get('coverage')
    system = proof['platform']
    row = coverage_input(coverage, system)
    if coverage.get('reused_from') is None and row['origin'] != base.name:
        raise Hold('Fresh Coverage producer origin differs')
    with evidence_file(base, root_fd, row['path']) as stream:
        if os.fstat(stream.fileno()).st_size != row['bytes']:
            raise Hold('Coverage artifact length differs')
    if 'mcp' in rows and rows['mcp'].get('coverage_input') != row:
        raise Hold('MCP evidence is detached from its Coverage producer')


def required_gate_files(gate, system, schema=LOCAL_EVIDENCE_SCHEMA, *, protocol_smoke=False):
    files = {gate + '.stdout', gate + '.stderr'}
    if system == 'Windows':
        files.update((gate + '.request.json', gate + '.process.json'))
    if gate == 'mcp':
        files.update(('mcp.md', 'mcp.md.tests.jsonl'))
    if gate == NATIVE_DIRECTORY_GATE:
        files.update((NATIVE_DIRECTORY_REPORT, NATIVE_DIRECTORY_REPORT + '.tests.jsonl'))
    if gate == 'coverage':
        files.update('coverage/' + system.lower() + '/' + name for name in (
            'coverage.html', 'coverage.out', 'coverage.txt', 'product-packages.txt', 'summary.json', 'test.log'))
    if gate == coverage_contract.MEASUREMENT_GATE:
        files.update(coverage_contract.coverage_path(system, name)
                     for name in (*coverage_contract.MEASUREMENT_FILES, coverage_contract.MEASUREMENT_RECORD))
    if gate == 'build' and schema >= 2:
        files.add('smoke-checkout/' + (SMOKE_BUILD_WINDOWS if system == 'Windows' else SMOKE_BUILD_LINUX))
    if protocol_smoke and gate in SMOKE_PROTOCOL_GATES:
        files.add(gate + '.mcp.json')
    if gate == 'native-linux':
        files.update(('native-evidence/summary.json', 'native-evidence/native-context.json',
                      'native.request.json', 'snapshot.request.json', 'snapshot.result.json',
                      'source.manifest.json', 'source.tar'))
    return files


def gate_artifact_binding(gate, system, inventory, schema=LOCAL_EVIDENCE_SCHEMA, *, protocol_smoke=False):
    required = required_gate_files(gate, system, schema, protocol_smoke=protocol_smoke)
    files = dict(inventory)
    if not required <= files.keys():
        raise Hold('Missing required gate artifacts: ' + gate)
    if gate == 'native-linux':
        required.update(name for name in files if name.startswith('native-evidence/'))
    if gate == 'coverage':
        prefix = 'coverage/' + system.lower() + '/'
        required.update(name for name in files if name.startswith(prefix)
                        and re.fullmatch(rf'{COVERAGE_INVENTORY_DIRECTORY}/expected\.out', name[len(prefix):]))
    return [[name, files[name]] for name in sorted(required)]


def verify_gate_artifacts(result, proof):
    schema = proof.get('schema', LOCAL_EVIDENCE_SCHEMA)
    protocol_smoke = any(row[0] == SMOKE_PROTOCOL_RUNNER for row in proof.get('binding', {}).get('sources', []))
    expected = gate_artifact_binding(result['name'], proof['platform'], proof['artifacts'], schema,
                                     protocol_smoke=protocol_smoke)
    if result.get('artifacts') != expected:
        raise Hold('Gate artifact binding differs: ' + result['name'])


def verify_smoke_link(proof):
    if proof.get('schema') not in (2, LOCAL_EVIDENCE_SCHEMA):
        return
    rows = {row['name']: row for row in proof['results'] if successful_result(row)}
    if not any(name in rows for name in BUILD_SMOKE_GATES):
        return
    build = rows.get('build', {})
    relative = 'smoke-checkout/' + (SMOKE_BUILD_WINDOWS if proof['platform'] == 'Windows' else SMOKE_BUILD_LINUX)
    binary = dict(build.get('artifacts', [])).get(relative)
    if not binary or any(rows[name].get('smoke_binary_sha256') != binary for name in BUILD_SMOKE_GATES if name in rows):
        raise Hold('Build and smoke evidence do not identify the original binary')


def verify_native_projection(base, root_fd, inventory):
    projected = {name.removeprefix('native-evidence/'): expected for name, expected in inventory
                 if name.startswith('native-evidence/')}
    try:
        expected = projected.pop('summary.json')
        projected.pop('native-context.json')
    except KeyError as error:
        raise Hold('Complete native export required') from error
    with evidence_file(base, root_fd, 'native-evidence/summary.json') as stream:
        raw = stream.read()
    if hashlib.sha256(raw).hexdigest() != expected:
        raise Hold('Native exported summary changed')
    original = parse_json_object(raw.decode('utf-8'))
    if projected != dict(original['artifacts']):
        raise Hold('Native export differs from original summary inventory')


def capture_gate_artifacts(run, result, system, *, protocol_smoke=False):
    gate = result['name']
    files = required_gate_files(gate, system, protocol_smoke=protocol_smoke)
    with source_boundary(run) as root_fd:
        if gate == 'coverage':
            coverage_dir = ('coverage', system.lower())
            with source_parent(run, root_fd, coverage_dir) as parent:
                files.update('/'.join((*coverage_dir, leaf, 'expected.out')) for leaf in os.listdir(parent)
                             if re.fullmatch(COVERAGE_INVENTORY_DIRECTORY, leaf))
        inventory = []
        for name in sorted(files):
            try:
                with evidence_file(run, root_fd, name) as stream:
                    inventory.append([name, hashlib.file_digest(stream, 'sha256').hexdigest()])
            except FileNotFoundError as error:
                raise Hold('Missing required gate artifact: ' + name) from error
        if gate == 'native-linux':
            with evidence_file(run, root_fd, 'native-linux.stdout') as stream:
                lines = stream.read().decode('utf-8').splitlines()
            if (not lines or parse_json_object(lines[-1]).get('summary_sha256')
                    != dict(inventory)['native-evidence/summary.json']):
                raise Hold('Native export does not match the child original summary')
            nested = artifact_inventory(run / 'native-evidence')
            inventory.extend(['native-evidence/' + name, expected] for name, expected in nested
                             if name != 'native-context.json')
            verify_native_projection(run, root_fd, inventory)
    if not all(row in inventory for row in result['artifacts']):
        raise Hold('Process artifacts changed after gate completion: ' + gate)
    return gate_artifact_binding(gate, system, inventory, protocol_smoke=protocol_smoke)


def verify_resume_origins(proof, base, root_fd):
    origins = {}
    for result in proof['results']:
        if successful_result(result):
            verify_gate_artifacts(result, proof)
        key = result.get('reused_from')
        if key is None:
            continue
        if not isinstance(key, str) or not re.fullmatch('[0-9a-f]{64}', key):
            raise Hold('Invalid original gate provenance')
        if key not in origins:
            with evidence_file(base, root_fd, 'origins/' + key + '.json') as stream:
                raw = stream.read()
            if hashlib.sha256(raw).hexdigest() != key:
                raise Hold('Original gate provenance changed')
            origins[key] = parse_json_object(raw.decode('utf-8'))
        original = origins[key]
        terminal = {k: v for k, v in result.items() if k != 'reused_from'}
        if terminal not in original['results']:
            raise Hold('Original result differs from reused gate')
        verify_gate_artifacts(terminal, original)
        if proof.get('schema') == LOCAL_EVIDENCE_SCHEMA:
            name = terminal['name']
            if (original.get('schema') != LOCAL_EVIDENCE_SCHEMA or original.get('mode') != 'CANDIDATE'
                    or any(original.get(key) != proof.get(key) for key in ('platform', 'checkout', 'source_base'))
                    or original.get('binding_sha256') != identity(original.get('binding'))
                    or not re.fullmatch('validation-[0-9a-f]{12}', original.get('run', ''))):
                raise Hold('Original candidate context differs from reused gate')
            old = [step for step in original['plan'] if step['name'] == name]
            new = [step for step in proof['plan'] if step['name'] == name]
            if (len(old) != 1 or len(new) != 1
                    or resume_step(old[0], base.parent / original['run']) != resume_step(new[0], base)
                    or phase_binding(original['binding'], name) != phase_binding(proof['binding'], name)):
                raise Hold('Original gate inputs differ from the current required gate')
        if terminal['name'] == 'coverage' and uses_coverage(proof['plan']):
            row = coverage_input(terminal, proof['platform'])
            if original.get('run') != row['origin']:
                raise Hold('Resumed Coverage origin does not match its original summary')
    verify_coverage_link(proof, base, root_fd)
    verify_smoke_link(proof)


def copy_evidence_artifact(base, root_fd, run, name, expected):
    target = run.joinpath(*source_parts(name))
    target.parent.mkdir(parents=True, exist_ok=True)
    with evidence_file(base, root_fd, name) as origin, target.open('xb') as output:
        shutil.copyfileobj(origin, output)
    if digest(target) != expected:
        raise Hold('Evidence changed before restoration: ' + name)


def retain_native_checkpoint(proof, source_run, root_fd, run, *, allow_pass=False):
    artifacts = dict(proof['artifacts'])
    for prefix in ('native-evidence/', 'native-checkpoint/'):
        checkpoint = {}
        for name in ('native-context.json', 'summary.json'):
            source = prefix + name
            if source not in artifacts:
                break
            with evidence_file(source_run, root_fd, source) as stream:
                raw = stream.read()
            if hashlib.sha256(raw).hexdigest() != artifacts[source]:
                raise Hold('Native checkpoint changed')
            checkpoint[name] = raw
        else:
            summary = parse_json_object(checkpoint['summary.json'].decode('utf-8'))
            admitted = ('HOLD', 'FAIL', 'PASS') if allow_pass else ('HOLD', 'FAIL')
            if summary.get('resumable') is not True or summary.get('status') not in admitted:
                continue
            context = parse_json_object(checkpoint['native-context.json'].decode('utf-8'))
            # Keep the partial reference even when a Windows HOLD prevents a
            # native dispatch. The full artifact inventory remains at the
            # original native run and must pass admission before any reuse.
            retained = run / 'native-checkpoint'
            retained.mkdir()
            for name, data in checkpoint.items():
                with (retained / name).open('xb') as output:
                    output.write(data)
            return {'source': context['source'], 'run': context['run'],
                    'sha256': artifacts[prefix + 'summary.json']}
    return None


def resume_results(path, expected, root, work, run, current, steps, base_commit,
                   deletions, *, allow_native, native_probe, strict=False, preview=False):
    path = Path(path).absolute()
    source_run = path.parent
    if (path.name != 'summary.json' or source_run.parent != work
            or not re.fullmatch('validation-[0-9a-f]{12}', source_run.name)):
        raise Hold('Resume needs an anchored run in the current task work root')
    with admitted_summary(path, expected) as (proof, raw, source_run, root_fd):
        schema = proof.get('schema')
        if (schema not in (1, 2, 3, 4, LOCAL_EVIDENCE_SCHEMA) or proof.get('mode') != 'CANDIDATE'
                or proof.get('platform') != platform.system() or proof.get('checkout') != str(root)
                or proof.get('status') not in ('PASS', 'PARTIAL', 'HOLD', 'FAIL')
                or proof.get('resumable') is not True):
            raise Hold('Resume origin or process completion is not proven')
        verify_resume_origins(proof, source_run, root_fd)
        previous = proof['binding']
        if proof.get('binding_sha256') != identity(previous):
            raise Hold('Invalid original candidate binding')
        # A stage or commit may keep the same tested postimage. Base/OID drift
        # cannot transplant the evidence to a different candidate.
        if proof.get('source_base') != base_commit or (not strict and proof.get('deleted_sources') != deletions):
            raise Hold('Resume base or deletion inventory differs')
        old_steps = {row['name']: resume_step(row, source_run) for row in proof['plan']}
        new_steps = {row['name']: resume_step(row, run) for row in steps}
        if len(old_steps) != len(proof['plan']) or (not strict and list(old_steps) != list(new_steps)):
            raise Hold('Resume gate plan identity differs')
        actual_names = [row['name'] for row in proof['results'] if row['name'] != 'coordinator']
        if len(actual_names) != len(set(actual_names)) or actual_names != [
                name for name in old_steps if name in actual_names]:
            raise Hold('Resume origin has invalid gate order')
        reused = {}
        invalidated = {}
        for row in proof['results']:
            name = row['name']
            if name not in new_steps:
                continue
            if not successful_result(row):
                invalidated[name] = 'prior result was not successful'
                continue
            if schema != LOCAL_EVIDENCE_SCHEMA:
                invalidated[name] = 'prior evidence predates the current gate input contract'
                continue
            if (name in ('shell', 'shell-fixtures', *BUILD_SMOKE_GATES[1:])
                    and current.get('native_shell_reusable') is False):
                invalidated[name] = 'native shell helper/runtime binding incomplete'
                continue
            old_input = phase_binding(previous, name)
            new_input = phase_binding(current, name)
            if old_input != new_input:
                changed = ', '.join(sorted(key for key in old_input.keys() | new_input.keys()
                                           if old_input.get(key) != new_input.get(key)))
                invalidated[name] = 'gate input changed: ' + changed if strict else 'platform binding changed'
                continue
            if old_steps[name] != new_steps[name]:
                invalidated[name] = 'gate arguments changed'
                continue
            if name == 'coverage' and uses_coverage(steps) and 'coverage_input' not in row:
                invalidated[name] = 'Coverage producer provenance unavailable'
                continue
            if name == 'native-linux':
                if not allow_native:
                    continue
                if preview:
                    invalidated[name] = 'requires live native evidence readback'
                    continue
                if not native_probe(path, proof):
                    invalidated[name] = 'native evidence binding changed'
                    continue
            reused[name] = {**row, 'reused_from': row.get('reused_from', expected.lower())}
        build_hashes = {reused[name].get('smoke_binary_sha256')
                        for name in BUILD_SMOKE_GATES if name in reused}
        if (not all(name in reused for name in BUILD_SMOKE_GATES)
                or len(build_hashes) != 1 or None in build_hashes):
            for name in BUILD_SMOKE_GATES:
                if name in reused:
                    del reused[name]
                    invalidated[name] = 'build and smoke must be reused together'
        measure = coverage_contract.MEASUREMENT_GATE
        if measure in new_steps and 'coverage' in reused and measure not in reused:
            del reused['coverage']
            invalidated['coverage'] = 'Coverage report needs a valid native measurement'
        if uses_coverage(steps) and 'mcp' in reused and 'coverage' not in reused:
            del reused['mcp']
            invalidated['mcp'] = 'MCP needs a valid Coverage producer'
        if preview:
            return reused, invalidated, None
        origins = {row['reused_from'] for row in reused.values()}
        reused_artifacts = {name for row in reused.values() for name, _ in row['artifacts']}
        for name, artifact_hash in proof['artifacts']:
            if (name in reused_artifacts
                    or name in {'origins/' + digest + '.json' for digest in origins}):
                copy_evidence_artifact(source_run, root_fd, run, name, artifact_hash)
        if expected.lower() in origins:
            (run / 'origins').mkdir(exist_ok=True)
            with (run / 'origins' / (expected.lower() + '.json')).open('xb') as original:
                original.write(raw)
        native_checkpoint = None
        if allow_native and 'native-linux' in new_steps and 'native-linux' not in reused:
            same_transport = phase_binding(previous, 'native-linux') == phase_binding(current, 'native-linux')
            same_native_root = previous.get('native_config') == current.get('native_config')
            if same_transport or (strict and schema == LOCAL_EVIDENCE_SCHEMA and same_native_root):
                native_checkpoint = retain_native_checkpoint(proof, source_run, root_fd, run,
                                                             allow_pass=strict and schema == LOCAL_EVIDENCE_SCHEMA)
        return reused, invalidated, native_checkpoint


@contextlib.contextmanager
def evidence_file(base, root_fd, name):
    with source_file(base, root_fd, name) as (stream, _):
        before = os.fstat(stream.fileno())
        yield stream
        readback = os.fstat(stream.fileno())
        parts = source_parts(name)
        with source_parent(base, root_fd, parts[:-1]) as parent:
            after = source_stat(parent, parts[-1])
        if (not os.path.samestat(before, after) or not stat.S_ISREG(after.st_mode)
                or getattr(after, 'st_file_attributes', 0) & 0x400
                or (before.st_size, before.st_mtime_ns, before.st_ctime_ns)
                != (readback.st_size, readback.st_mtime_ns, readback.st_ctime_ns)
                or (before.st_size, before.st_mtime_ns) != (after.st_size, after.st_mtime_ns)):
            raise Hold('Evidence changed while reading: ' + name)


def evidence_inventory(base, root_fd):
    directories = [()]
    artifacts = []
    while directories:
        parts = directories.pop()
        with source_parent(base, root_fd, parts) as parent:
            for leaf in os.listdir(parent):
                if not parts and leaf == 'summary.json':
                    continue
                name = '/'.join((*parts, leaf))
                meta = source_stat(parent, leaf)
                if getattr(meta, 'st_file_attributes', 0) & 0x400:
                    raise Hold('Evidence contains a reparse point: ' + name)
                if stat.S_ISDIR(meta.st_mode):
                    directories.append((*parts, leaf))
                elif stat.S_ISREG(meta.st_mode):
                    artifacts.append(Path(*parts, leaf))
                else:
                    raise Hold('Evidence contains a nonregular artifact: ' + name)
    inventory = []
    for artifact in sorted(artifacts):
        name = artifact.as_posix()
        with evidence_file(base, root_fd, name) as stream:
            inventory.append([name, hashlib.file_digest(stream, 'sha256').hexdigest()])
    return inventory


def artifact_inventory(work):
    with source_boundary(work) as root_fd:
        return evidence_inventory(work, root_fd)


def checkpoint_coverage(run, context, steps, results, scopes, phase):
    """Seal the completed measurement with the ordinary candidate resume format."""
    snapshot = run.parent / ('validation-' + uuid.uuid4().hex[:12])
    snapshot.mkdir()
    with source_boundary(run) as root_fd:
        inventory = evidence_inventory(run, root_fd)
        for name, sha256 in inventory:
            copy_evidence_artifact(run, root_fd, snapshot, name, sha256)
    def relocate(arg):
        path = Path(arg)
        return str(snapshot / path.relative_to(run)) if path.is_relative_to(run) else arg
    plan = [{**step, 'argv': [relocate(arg) for arg in step['argv']]} for step in steps]
    return write_validation_summary(snapshot, context, plan, results, inventory, scopes,
                                    'PARTIAL', True, {}, phase, checkpoint=coverage_contract.MEASUREMENT_GATE)


def write_validation_summary(run, context, steps, results, inventory, scopes, status, resumable, invalidated, phase,
                             *, checkpoint=None):
    ordering = {step['name']: index for index, step in enumerate(steps)}
    ordered = sorted(results, key=lambda row: ordering.get(row['name'], len(steps)))
    proof = {**context, 'run': run.name, 'status': status, 'resumable': resumable,
             'plan': steps, 'results': ordered, 'artifacts': inventory, 'invalidated': invalidated,
             'gates': gate_dispositions(steps, scopes, ordered, invalidated, status=status, phase=phase)}
    if checkpoint:
        proof['checkpoint'] = checkpoint
    summary = run / 'summary.json'
    write(summary, proof)
    return summary


def smoke_binary_identity(root):
    name = SMOKE_BUILD_WINDOWS if os.name == 'nt' else SMOKE_BUILD_LINUX
    with source_boundary(root) as root_fd, evidence_file(root, root_fd, name) as binary:
        return hashlib.file_digest(binary, 'sha256').hexdigest()


def prepare_smoke_checkout(root, run, current):
    scratch = run / 'smoke-checkout'
    (scratch / 'build').mkdir(parents=True)
    (scratch / 'scripts' / 'testdata').mkdir(parents=True)
    suffix = '.ps1' if os.name == 'nt' else '.sh'
    expected = {name: (sha, mode) for name, sha, mode in current['sources']}
    scripts = ['scripts/' + name + suffix for name in SMOKE_SCRIPTS]
    if os.name == 'nt':
        scripts.append('scripts/WindowsConfigFixture.ps1')
    snapshots = sorted(name for name in expected if SMOKE_PROTOCOL_SNAPSHOT.fullmatch(name))
    names = (SMOKE_READ_FIXTURE, SMOKE_PROTOCOL_MATRIX, SMOKE_PROTOCOL_RUNNER, *scripts, *snapshots)
    with source_boundary(root) as root_fd:
        for name in names:
            target = scratch.joinpath(*source_parts(name))
            target.parent.mkdir(parents=True, exist_ok=True)
            with source_file(root, root_fd, name) as (source, mode), target.open('xb') as output:
                shutil.copyfileobj(source, output)
            if expected.get(name) != (digest(target), mode):
                raise Hold('Smoke fixture differs from tested source: ' + name)


def wsl_path(path):
    value = str(Path(path).resolve()).replace('\\', '/')
    if len(value) < 3 or value[1:3] != ':/':
        raise Hold('WSL transport requires a local drive path')
    return '/mnt/' + value[0].lower() + value[2:]


def reviewed_candidate_identity(manifest):
    # Portable content identity used by the external Classic outcome contract.
    # No private workflow module or reviewer authentication service is needed.
    entries = []
    for row in manifest['Entries']:
        row = dict(row)
        if 'TargetPath' in row:
            row['Path'] = row.pop('TargetPath')
        entries.append(row)
    technical = manifest['TechnicalCandidate']
    subject = {**manifest, 'Entries': sorted(entries, key=lambda row: row['Path']),
               'TechnicalCandidate': {**technical, 'PayloadBindings': sorted(technical['PayloadBindings'], key=lambda row: row['Path'])}}
    return hashlib.sha256(json.dumps(subject, ensure_ascii=False, sort_keys=True, separators=(',', ':')).encode('utf-8')).hexdigest()


def verify_classic_review(path, expected, manifest_path, root, current, summary_identity):
    if not path or not isinstance(expected, str) or not manifest_path or digest(path) != expected.lower():
        raise Hold('Independent Classic decision, matching digest and reviewed manifest required')
    review, manifest = load(path), load(manifest_path)
    validate_classic_outcome(review, manifest, root, current, summary_identity)


def validate_classic_outcome(review, manifest, root, current, summary_identity):
    fields = {'ContractVersion', 'EvidenceClass', 'TaskId', 'ArtifactClass', 'TransitionType',
              'HandoffSHA256', 'ReviewActorClass', 'SelfApproval', 'ReviewOutcome',
              'ClassicFocusedDeltaReviewOutcome', 'ReviewedPostimageIdentity', 'ReviewedCommitIdentity'}
    if not isinstance(review, dict) or set(review) != fields:
        raise Hold('Independent Classic outcome contract required; test/fixture markers are forbidden')
    contracts = {'TECHNICAL_IMPLEMENTATION': ('IMPLEMENTATION_TO_INDEPENDENT_FULL_REVIEW', 'NOT_APPLICABLE'),
                 'FINDING_CORRECTION': ('BUNDLED_CORRECTION_TO_FOCUSED_DELTA_REVIEW', 'PASS')}
    expected_contract = contracts.get(review['ArtifactClass']) if isinstance(review['ArtifactClass'], str) else None
    if (review['ContractVersion'] != '1.0.0' or review['EvidenceClass'] != 'CLASSIC_REVIEW_OUTCOME'
            or review['ReviewActorClass'] != 'CHATGPT_CLASSIC' or review['SelfApproval'] is not False
            or review['ReviewOutcome'] != 'PASS' or expected_contract is None
            or (review['TransitionType'], review['ClassicFocusedDeltaReviewOutcome']) != expected_contract
            or review['ReviewedCommitIdentity'] is not None
            or not isinstance(review['HandoffSHA256'], str) or not re.fullmatch('[0-9a-f]{64}', review['HandoffSHA256'])):
        raise Hold('Independent Classic PASS required; synthetic or self approval is not a review')
    candidate = validate_classic_candidate(manifest, root, current, summary_identity)
    if review['TaskId'] != manifest['TaskId'] or review['ReviewedPostimageIdentity'] != candidate:
        raise Hold('Independent review does not bind this candidate and scope')


def validate_classic_candidate(manifest, root, current, summary_identity):
    if (not isinstance(manifest, dict) or set(manifest) != {'ContractVersion', 'TaskId', 'Entries', 'TechnicalCandidate'}
            or manifest['ContractVersion'] != '1.0.0' or not isinstance(manifest['TaskId'], str)
            or not re.fullmatch(r'[A-Z][A-Z0-9]*(?:-[A-Z][A-Z0-9]*)*-[0-9]+(?:-[A-Z0-9]+)*', manifest['TaskId'])
            or not isinstance(manifest['TechnicalCandidate'], dict)):
        raise Hold('Reviewed work-item identity differs')
    technical = manifest['TechnicalCandidate']
    if (set(technical) - {'RepositoryTree'} != {'Scope', 'BaseBindings', 'DependencyBindings', 'PayloadBindings'}
            or technical['Scope'] != 'FULL_WORK_ITEM:' + manifest['TaskId']
            or not all(isinstance(value, list) for value in (manifest['Entries'], technical['BaseBindings'],
                                                            technical['DependencyBindings'], technical['PayloadBindings']))):
        raise Hold('Complete reviewed work-item scope required')
    # The actual reviewed manifest must cover this complete current checkout.
    # Current bytes/modes come from the fresh binding, not caller assertions.
    def key(path):
        if not isinstance(path, str) or not Path(path).is_absolute() or '..' in Path(path).parts:
            raise Hold('Invalid reviewed source path')
        return os.path.normcase(os.path.abspath(path))
    actual = {}
    for row in current['sources']:
        if len(row) != 3 or row[1] == 'DELETED':
            raise Hold('Complete current source inventory required')
        actual[key(str(root / row[0]))] = (row[1], row[2])
    if not actual:
        raise Hold('Empty reviewed checkout')
    supplied = {}
    for row in manifest['Entries'] + technical['DependencyBindings']:
        if not isinstance(row, dict) or not isinstance(row.get('SHA256'), str):
            raise Hold('Invalid reviewed source binding')
        entry = row in manifest['Entries']
        fields = {'Path', 'SHA256', 'FileType', 'Mode', 'PackagePath'} if entry else {'Path', 'SHA256'}
        if set(row) != fields and not (entry and set(row) == fields | {'TargetPath'}):
            raise Hold('Unexpected reviewed source fields')
        name = key(row.get('TargetPath', row.get('Path')))
        if name in supplied or name not in actual or row['SHA256'] != actual[name][0]:
            raise Hold('Reviewed source missing, duplicated, outside checkout or changed')
        if entry and (row.get('FileType') != 'REGULAR_FILE'
                or type(row.get('Mode')) is not int or row['Mode'] != actual[name][1]):
            raise Hold('Reviewed source type or mode differs')
        supplied[name] = row['SHA256']
    if set(supplied) != set(actual):
        raise Hold('Review does not cover the complete checkout')
    for rows, fields in ((technical['BaseBindings'], {'Path', 'SHA256'}),
                         (technical['PayloadBindings'], {'Path', 'SHA256', 'Length'})):
        if any(not isinstance(row, dict) or set(row) != fields
               or not isinstance(row['Path'], str) or not row['Path']
               or not isinstance(row['SHA256'], str) or not re.fullmatch('[0-9a-f]{64}', row['SHA256'])
               or ('Length' in fields and (type(row['Length']) is not int or row['Length'] < 0)) for row in rows):
            raise Hold('Unexpected reviewed base or payload fields')
        if len({row['Path'] for row in rows}) != len(rows):
            raise Hold('Duplicate reviewed base or payload path')
    summary_digest, summary_length = summary_identity
    if not any(row['SHA256'] == summary_digest and row['Length'] == summary_length
               for row in technical['PayloadBindings']):
        raise Hold('Actual validation evidence is absent from the reviewed payload')
    if 'RepositoryTree' in technical:
        validate_classic_tree(technical['RepositoryTree'], root, current, technical['PayloadBindings'])
    try:
        return reviewed_candidate_identity(manifest)
    except (KeyError, TypeError) as error:
        raise Hold('Invalid reviewed candidate manifest') from error


def validate_classic_tree(tree, root, current, payload):
    if (not isinstance(tree, dict) or set(tree) != {'Root', 'TreeOID', 'Entries'}
            or not isinstance(tree['Root'], str) or not Path(tree['Root']).is_absolute()
            or Path(tree['Root']) != root or not isinstance(tree['TreeOID'], str)
            or not re.fullmatch(r'[0-9a-f]{40}|[0-9a-f]{64}', tree['TreeOID'])
            or not isinstance(tree['Entries'], list)):
        raise Hold('Invalid reviewed Git tree')
    modes, blobs = dict(current['git_modes']), dict(current['git_blobs'])
    full_source = {row[0] for row in current['sources']}
    if set(modes) != full_source or set(blobs) != full_source:
        raise Hold('Complete current Git inventory required')
    payload_hashes = {row['Path']: row['SHA256'] for row in payload}
    seen = set()
    nodes = {}
    for row in tree['Entries']:
        if not isinstance(row, dict) or set(row) != {'Path', 'Mode', 'PackagePath', 'SHA256'}:
            raise Hold('Invalid reviewed Git entry')
        name = row['Path']
        if (not isinstance(name, str) or name in seen or name not in modes
                or row['Mode'] not in ('100644', '100755') or row['Mode'] != modes[name]
                or row['PackagePath'] != 'source/' + name or row['PackagePath'] not in payload_hashes
                or row['SHA256'] != payload_hashes[row['PackagePath']]):
            raise Hold('Reviewed Git entry differs from the current source or payload inventory')
        seen.add(name)
        parts = source_parts(name)
        directory = nodes
        for part in parts[:-1]:
            directory = directory.setdefault(part, {})
        directory[parts[-1]] = (modes[name], bytes.fromhex(blobs[name]))
    if seen != full_source:
        raise Hold('Reviewed Git tree does not cover the complete checkout')

    algorithm = 'sha1' if len(tree['TreeOID']) == 40 else 'sha256'

    def tree_digest(directory):
        records = []
        for name, entry in sorted(directory.items(), key=lambda item: (
                item[0] + ('/' if isinstance(item[1], dict) else '')).encode('utf-8')):
            mode, oid = ('40000', tree_digest(entry)) if isinstance(entry, dict) else entry
            records.append(mode.encode('ascii') + b' ' + name.encode('utf-8') + b'\0' + oid)
        raw = b''.join(records)
        return hashlib.new(algorithm, b'tree ' + str(len(raw)).encode('ascii') + b'\0' + raw).digest()

    if tree_digest(nodes).hex() != tree['TreeOID']:
        raise Hold('Reviewed Git tree differs from the current Git postimage')


def native_config(path):
    config = load(path)
    if set(config) - {'source_root'} != {'distribution', 'user', 'task_root', 'go', 'lint', 'pwsh'}:
        raise Hold('Native config needs distribution, user, task_root, go, lint, pwsh only')
    for key in ('task_root', 'go', 'lint', 'pwsh', *(['source_root'] if 'source_root' in config else [])):
        if not isinstance(config[key], str) or not config[key].startswith('/home/') or '..' in Path(config[key]).parts:
            raise Hold('Native paths must be explicit native /home paths')
    return config


def prepare_native(root, run, config, env, current, base, deletions, checkpoint=None, coverage_budgets=None):
    request, result = run / 'snapshot.request.json', run / 'snapshot.result.json'
    archive, manifest = run / 'source.tar', run / 'source.manifest.json'
    write(request, {'operation': 'snapshot', 'directory': str(root), 'archive': str(archive), 'manifest': str(manifest)})
    completed = subprocess.run([shutil.which('pwsh', path=env['PATH']), '-NoProfile', '-NonInteractive', '-File',
                                str(root / 'scripts/validation-process.ps1'), '-RequestPath', str(request), '-ResultPath', str(result)],
                               env=env, capture_output=True, timeout=120, check=False)
    if completed.returncode or load(result).get('status') != 'PASS':
        raise Hold('Existing source snapshot producer failed')
    captured = load(manifest)
    if {row['Path']: row['SHA256'] for row in captured['files']} != {
            row[0]: row[1] for row in current['sources']}:
        raise Hold('Snapshot files differ from the bound postimage')
    verify_absent(root, deletions)
    task = dict(config)
    if coverage_budgets is not None:
        task['coverage_budgets'] = coverage_budgets
    if checkpoint:
        if task.get('source_root', checkpoint['source']) != checkpoint['source']:
            raise Hold('Native checkpoint belongs to a different source root')
        task.update(source_root=checkpoint['source'], resume=checkpoint)
    task.update(archive=wsl_path(archive), manifest=wsl_path(manifest), archive_sha256=digest(archive),
                manifest_sha256=digest(manifest), export_root=wsl_path(run / 'native-evidence'),
                git_dir=wsl_path(git(root, 'rev-parse', '--absolute-git-dir').decode().strip()),
                base=base, deleted_sources=deletions)
    path = run / 'native.request.json'
    write(path, task)
    return ['C:/Windows/System32/wsl.exe', '--distribution', config['distribution'], '--user', config['user'],
            '--cd', config['task_root'], '--exec', '/usr/bin/python3', '-B',
            wsl_path(root / 'scripts/validation.py'), '--native-stage', wsl_path(path)]


def remove_native_deletions(source, names, snapshot):
    # Only verified deletions from this isolated checkout's base reach here.
    with checkout_descriptor(source) as root_fd:
        for name in names:
            path = Path(snapshot.normalize_path(name))
            with contextlib.ExitStack() as descriptors:
                parent_fd = root_fd
                try:
                    for part in path.parts[:-1]:
                        parent_fd = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW,
                                            dir_fd=parent_fd)
                        descriptors.callback(os.close, parent_fd)
                    meta = os.stat(path.name, dir_fd=parent_fd, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                if not stat.S_ISREG(meta.st_mode) or meta.st_nlink != 1:
                    raise Hold('Native deletion target is not a singly linked regular file: ' + name)
                os.unlink(path.name, dir_fd=parent_fd)


def native_stage(path):
    request = load(path)
    task = safe_directory(request['task_root'])
    if task.stat().st_uid != os.getuid() or not str(task).startswith('/home/'):
        raise Hold('Native task ownership or root mismatch')
    spec = importlib.util.spec_from_file_location('native_work_root', Path(__file__).with_name('safe-work-root.py'))
    native_work_root = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(native_work_root)
    try:
        with checkout_descriptor(task) as descriptor:
            native_work_root.require_native_filesystem(descriptor)
    except (OSError, native_work_root.SafetyError) as error:
        raise Hold('Native filesystem not proven') from error
    try:
        assert_no_competing_go()
    except ResourceHold:
        print(json.dumps({'status': 'HOLD', 'resumable': True, 'stage': 'preflight'}))
        return 2
    if digest(request['archive']) != request['archive_sha256'] or digest(request['manifest']) != request['manifest_sha256']:
        raise Hold('Native source transport drift')
    reuse = 'source_root' in request
    if reuse:
        source = safe_directory(request['source_root'])
        if task not in source.parents or source.stat().st_uid != os.getuid():
            raise Hold('Existing native source is outside the owned task root')
        stage = safe_directory(source.parent)
        state = load(stage / 'source-state.json')
        head = git(source, 'rev-parse', 'HEAD').decode().strip()
        if state.get('base') != request['base'] or head != request['base']:
            raise Hold('Existing native source base changed')
        if {row[0]: row[1] for row in sources(source)} != state.get('sources'):
            raise Hold('Existing native source changed outside the validator')
    else:
        stage = task / ('validation-' + uuid.uuid4().hex[:12])
        stage.mkdir()
        source = stage / 'source'
    work, extracted = stage / 'work', stage / ('verified-' + uuid.uuid4().hex[:10])
    work.mkdir(exist_ok=True)
    safe_directory(work)
    spec = importlib.util.spec_from_file_location('snapshot', Path(__file__).with_name('validate-snapshot.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    import tarfile
    manifest = module.load_manifest(Path(request['manifest']))
    with tarfile.open(request['archive'], 'r:') as archive:
        members = module.validate_archive(archive, manifest)
        module.extract_regular_files(archive, members, extracted)
    module.verify_extracted(extracted, manifest)
    # This is an isolated validation checkout, never the leading repository.
    # Callers must authorize creating its local Git context before execution.
    clone_env = os.environ.copy()
    clone_env.update(GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL='/dev/null', GIT_TERMINAL_PROMPT='0', GIT_OPTIONAL_LOCKS='0')
    if not reuse:
        subprocess.run(['/usr/bin/git', '-c', 'core.hooksPath=/dev/null', 'clone', '--no-hardlinks', '--no-checkout',
                        '--quiet', request['git_dir'], str(source)], env=clone_env, check=True, timeout=120)
        subprocess.run(['/usr/bin/git', '-c', 'core.hooksPath=/dev/null', '-C', str(source), 'checkout', '--detach',
                        '--quiet', request['base']], env=clone_env, check=True, timeout=120)
    deletions = sorted(tracked_at(source, request['base']) - set(manifest))
    if deletions != request.get('deleted_sources'):
        raise Hold('Native snapshot deletion paths differ from the bound base')
    obsolete = set(state['sources']) - set(manifest) if reuse else set()
    remove_native_deletions(source, sorted(set(deletions) | obsolete), module)
    module.overlay_verified_files(extracted, source, manifest)
    actual = {row[0]: row[1] for row in sources(source)}
    if actual != {name: value[1] for name, value in manifest.items()}:
        raise Hold('Native checkout does not exactly match the source snapshot')
    # Retain every previous state. The current pointer changes only after the
    # exact verified overlay, never after a failed or ambiguous preparation.
    state_record = dict(schema=1, base=request['base'], sources=actual)
    state_path = stage / ('source-state-' + uuid.uuid4().hex[:10] + '.json')
    write(state_path, state_record)
    (stage / 'source-state.json').write_bytes(state_path.read_bytes())
    env = environment(work)
    directories = [str(Path(request[key]).parent) for key in ('go', 'lint', 'pwsh')]
    for key in ('go', 'lint', 'pwsh'):
        if not Path(request[key]).is_file():
            raise Hold('Native tool missing: ' + key)
    env.update(PATH=os.pathsep.join(directories + [os.environ['PATH']]))
    previous_summaries = set(work.glob('validation-*/summary.json'))
    argv = [sys.executable, '-B', str(source / 'scripts/validation.py'), '--mode', 'CANDIDATE',
            '--work-root', str(work)]
    if 'coverage_budgets' in request:
        argv.extend(coverage_contract.budget_arguments(request['coverage_budgets']))
    if 'resume' in request:
        checkpoint = request['resume']
        prior = safe_directory(checkpoint['run'])
        if prior.parent != work or str(source) != checkpoint['source']:
            raise Hold('Native resume run is not in the bound checkout work root')
        argv += ['--resume', str(prior / 'summary.json'), '--resume-sha256', checkpoint['sha256']]
    result = subprocess.run(argv, cwd=source, env=env, check=False)
    summaries = [path for path in set(work.glob('validation-*/summary.json')) - previous_summaries
                 if load(path).get('checkpoint') != coverage_contract.MEASUREMENT_GATE]
    if len(summaries) != 1:
        raise Hold('Native candidate summary missing or ambiguous')
    original = summaries[0].read_bytes()
    proof = parse_json_object(original.decode('utf-8'))
    export = Path(request['export_root'])
    safe_directory(export.parent)
    if export.exists() or export.is_symlink():
        raise Hold('Native export must be fresh')
    shutil.copytree(summaries[0].parent, export)
    write(export / 'native-context.json', {'source': str(source), 'work': str(work),
                                           'run': str(summaries[0].parent), 'tools': directories})
    print(json.dumps({'status': proof.get('status', 'HOLD'), 'native_root': str(stage),
                       'resumable': proof.get('resumable') is True,
                      'summary_sha256': hashlib.sha256(original).hexdigest()}))
    return 0 if proof.get('status') == 'PASS' and result.returncode == 0 else 2


def native_verify(context_path, summary_path, subject):
    observed = Path(context_path).read_bytes()
    if hashlib.sha256(observed).hexdigest() != subject['context_sha256']:
        raise Hold('Native context identity changed')
    context = parse_json_object(observed.decode('utf-8'))
    if set(context) != {'source', 'work', 'run', 'tools'}:
        raise Hold('Complete native execution context required')
    source, work = safe_directory(context['source']), safe_directory(context['work'])
    run = Path(context['run'])
    task = safe_directory(subject['task_root'])
    if (task not in source.parents or work != source.parent / 'work' or run.parent != work
            or not re.fullmatch('validation-[0-9a-f]{12}', run.name)
            or context['tools'] != subject['tools']
            or any(path.stat().st_uid != os.getuid() for path in (task, source, work))):
        raise Hold('Native reuse is outside the bound actor, task or tool paths')
    env = environment(work, create=False)
    env['PATH'] = os.pathsep.join(context['tools'] + [os.environ['PATH']])
    current = binding(source, env)
    if (identity([[name, digest] for name, digest, _ in current['sources']]) != subject['source_hashes']
            or identity(current['git_modes']) != subject['git_modes']
            or identity(current['git_blobs']) != subject['git_blobs']):
        raise Hold('Native evidence does not cover the combined source and Git postimage')
    raw = Path(summary_path).read_bytes()
    if hashlib.sha256(raw).hexdigest() != subject['summary_sha256']:
        raise Hold('Native summary identity changed')
    proof = parse_json_object(raw.decode('utf-8'))
    if (proof.get('platform') != 'Linux' or proof.get('mode') != 'CANDIDATE'
            or proof.get('source_base') != subject['source_base']
            or proof.get('deleted_sources') != subject['deleted_sources']
            or proof.get('checkout') != str(source)):
        raise Hold('Native base, platform, deletion or checkout mismatch')
    scopes = change_scopes(source, current, subject['source_base'])
    integration = integration_requirements(current)
    integration_bound = integration['state'] == 'PENDING_HOSTED_CI'
    packages = packages_for_plan('CANDIDATE', source, env, current, scopes, integration_bound)
    steps = plan('CANDIDATE', list(scopes), source, run, current['tools'], scopes=scopes,
                 packages=packages, integration_bound=integration_bound, source_base=subject['source_base'],
                 coverage_budgets=subject.get('coverage_budgets'))
    verify_evidence_results(proof, current, steps, scopes=scopes, integration=integration)
    with admitted_summary(run / 'summary.json', subject['summary_sha256']) as (original, _, base, root_fd):
        verify_resume_origins(original, base, root_fd)
    verify_source_postimage(source, current, proof)
    print(json.dumps({'status': 'PASS', 'quality_processes_started': 0}))
    return 0


def check_native_reuse(root, summary, config, env, proof, coverage_budgets=None):
    base = Path(summary).absolute().parent / 'native-evidence'
    artifacts = dict(proof['artifacts'])
    with source_boundary(base.parent) as root_fd:
        verify_native_projection(base.parent, root_fd, proof['artifacts'])
    try:
        context_hash = artifacts['native-evidence/native-context.json']
        summary_hash = artifacts['native-evidence/summary.json']
    except KeyError as error:
        raise Hold('Complete native artifacts required') from error
    windows = proof['binding']
    subject = {'task_root': config['task_root'],
               'tools': [str(Path(config[key]).parent).replace('\\', '/') for key in ('go', 'lint', 'pwsh')],
               'context_sha256': context_hash, 'summary_sha256': summary_hash,
               'source_hashes': identity([[name, digest] for name, digest, _ in windows['sources']]),
               'git_modes': identity(windows['git_modes']), 'git_blobs': identity(windows['git_blobs']),
               'source_base': proof['source_base'], 'deleted_sources': proof['deleted_sources']}
    if coverage_budgets is not None:
        subject['coverage_budgets'] = coverage_budgets
    command = ['C:/Windows/System32/wsl.exe', '--distribution', config['distribution'], '--user', config['user'],
               '--cd', config['task_root'], '--exec', '/usr/bin/python3', '-B',
               wsl_path(root / 'scripts/validation.py'), '--native-verify',
               wsl_path(base / 'native-context.json'), wsl_path(base / 'summary.json')]
    completed = subprocess.run(command, env=env, capture_output=True, check=False, timeout=90,
                               input=json.dumps(subject, separators=(',', ':')).encode('utf-8'))
    if completed.returncode:
        raise Hold('Native evidence is no longer current')
    try:
        actual = json.loads(completed.stdout)
    except ValueError as error:
        raise Hold('Native verification result unknown') from error
    if actual != {'status': 'PASS', 'quality_processes_started': 0}:
        raise Hold('Native verification result invalid')


def confirmed_native_hold(run, result):
    if (result.get('exit_code') != 2 or result.get('timed_out') is not False
            or result.get('output_limit') or result.get('status') not in ('HOLD', 'FAIL')
            or result.get('failure_reason') not in ('', 'None', 'NonZeroExit', None)):
        return False
    try:
        line = (run / 'native-linux.stdout').read_text(encoding='utf-8').splitlines()[-1]
        state = parse_json_object(line)
        if state == {'status': 'HOLD', 'resumable': True, 'stage': 'preflight'}:
            return not (run / 'native-evidence').exists()
        summary = run / 'native-evidence' / 'summary.json'
        if state.get('status') not in ('HOLD', 'FAIL') or state.get('resumable') is not True:
            return False
        proof = load(summary)
        return (digest(summary) == state.get('summary_sha256')
                and proof.get('status') == state['status'] and proof.get('resumable') is True)
    except (OSError, ValueError, Hold, IndexError):
        return False


def recorded_base(path, expected):
    if not expected:
        raise Hold('Evidence requires an independently retained matching SHA-256')
    path = Path(path).absolute()
    with source_boundary(path.parent) as root_fd, evidence_file(path.parent, root_fd, path.name) as stream:
        raw = stream.read()
    if hashlib.sha256(raw).hexdigest() != expected.lower():
        raise Hold('Evidence requires an independently retained matching SHA-256')
    proof = parse_json_object(raw.decode('utf-8'))
    base = proof.get('source_base')
    if proof.get('mode') != 'CANDIDATE' or not isinstance(base, str) or not re.fullmatch('[0-9a-f]{40,64}', base):
        raise Hold('Evidence has no valid historical candidate base')
    return base


def integration_requirements(current):
    observed = next((sha for name, sha, _ in current['sources'] if name == CI_WORKFLOW), None)
    if observed != CI_WORKFLOW_SHA256:
        return {'state': 'HOLD', 'workflow': CI_WORKFLOW, 'workflow_sha256': observed,
                'reason': 'Hosted workflow differs from the verified integration contract; run locally'}
    return {'state': 'PENDING_HOSTED_CI', 'workflow': CI_WORKFLOW, 'workflow_sha256': observed,
            'repository': CI_REPOSITORY,
            'event': 'pull_request', 'base_ref_pattern': r'main|maintenance/(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)',
            'jobs': list(HOSTED_JOBS),
            'checkout': 'exact PR head for project quality; current two-parent PR merge for product checks and Lint',
            'required_check_aggregation': 'Test (windows) and Test (linux) require all native product, directory, and Linux race records'}


def verify_hosted_readback(contract, readback, head, *, pr_base, pr_number, expected_tree):
    """Check normalized facts from a fresh provider readback before merge."""
    if contract['state'] != 'PENDING_HOSTED_CI' or not isinstance(readback, dict):
        raise Hold('Hosted integration requirements are not bound')
    fresh, run, jobs = (readback.get(key) for key in ('target', 'run', 'jobs'))
    if not isinstance(fresh, dict) or not isinstance(run, dict) or not isinstance(jobs, list):
        raise Hold('Hosted integration needs a fresh target and one workflow run attempt')
    merge = fresh.get('merge')
    base_ref = fresh.get('base_ref')
    if (head == pr_base or fresh.get('head') != head or fresh.get('base') != pr_base
            or not isinstance(base_ref, str) or not re.fullmatch(contract['base_ref_pattern'], base_ref)
            or fresh.get('state') != 'open'
            or fresh.get('draft') is not False
            or type(fresh.get('number')) is not int or fresh['number'] != pr_number
            or fresh.get('repository') != contract['repository']
            or not isinstance(merge, str) or not re.fullmatch('[0-9a-f]{40}', merge)
            or merge in (head, pr_base) or fresh.get('merge_parents') != [pr_base, head]
            or fresh.get('merge_tree') != expected_tree
            or fresh.get('workflow_sha256') != contract['workflow_sha256']):
        raise Hold('Hosted integration target, reviewed workflow, head, base or merge tree differs')
    if (any(run.get(key) != fresh[key] for key in ('repository', 'number', 'head', 'base', 'merge'))
            or run.get('path') != contract['workflow']
            or run.get('event') != contract['event']
            or run.get('status') != 'completed' or run.get('conclusion') != 'success'
            or type(run.get('id')) is not int or run['id'] < 1
            or type(run.get('attempt')) is not int or run['attempt'] < 1
            or fresh.get('latest_run_id') != run['id'] or fresh.get('latest_run_attempt') != run['attempt']):
        raise Hold('Required CI run is stale, failed, or incomplete')
    if any(not isinstance(row, dict) or not isinstance(row.get('name'), str) for row in jobs):
        raise Hold('Hosted CI job inventory is invalid')
    selected = [row for row in jobs if row['name'] in contract['jobs']]
    if (sorted(row['name'] for row in selected) != sorted(contract['jobs'])
            or any(row.get('run_id') != run['id'] or row.get('run_attempt') != run['attempt']
                   or row.get('status') != 'completed' or row.get('conclusion') != 'success'
                   for row in selected)):
        raise Hold('Hosted CI jobs are missing, ambiguous, skipped or unsuccessful')
    return {'state': 'PASS', 'run_id': run['id'], 'run_attempt': run['attempt'], 'pr': pr_number,
            'head': head, 'base': pr_base, 'base_ref': base_ref, 'merge': merge, 'merge_tree': expected_tree,
            'jobs': list(contract['jobs'])}


def needs_native(mode, scopes, *, integration_bound=True, packages=None):
    return (os.name == 'nt' and mode == 'CANDIDATE'
            and (not integration_bound or not scopes or packages == ['./...']
                 or bool(set(scopes.values()) & (FULL_VALIDATION_SCOPES | HOST_SCOPES | {'release-tool'}))))


GATE_GROUPS = {
    'documentation': ['T02'], 'documentation-wrapper': ['T02'],
    'release-doc-contract': ['T02', 'T04', 'T12'], 'release-audit': ['T12'],
    'shell': ['T01', 'T06'], 'shell-fixtures': ['T04', 'T06'],
    'snapshot-fixtures': ['T04', 'T05', 'T06'],
    'runner-regressions': ['T03', 'T04', 'T05'],
    'workflow-policy': ['T04', 'T05', 'T12'],
    'mcp-inventory': ['T04', 'T05', 'T07'],
    'focused-tests': ['T03', 'T04', 'T05', 'T06', 'T07'],
    'format': ['T01'], 'vet': ['T01'], 'lint': ['T01'],
    'coverage-fixtures': ['T04', 'T08'], 'coverage': ['T03', 'T04', 'T05', 'T06', 'T07', 'T08'],
    coverage_contract.MEASUREMENT_GATE: ['T03', 'T04', 'T05', 'T06', 'T08'],
    'race': ['T09'], 'mcp': ['T04', 'T05', 'T07'],
    NATIVE_DIRECTORY_GATE: ['T04', 'T06', 'T10'], 'native-linux': ['T06'],
    **{gate: ['T06', 'T07', 'T11'] for gate in BUILD_SMOKE_GATES},
}
HOSTED_GATE_JOBS = {
    'documentation': HOSTED_REGRESSION,
    'documentation-wrapper': ['Project quality (exact PR head)'],
    'workflow-policy': ['Project quality (exact PR head)'],
    'shell': ['Project quality (exact PR head)', 'Regression (linux-amd64)', 'Regression (linux-arm64)'],
    'shell-fixtures': ['Project quality (exact PR head)', 'Regression (linux-amd64)', 'Regression (linux-arm64)'],
    'lint': ['Lint'], 'focused-tests': HOSTED_REGRESSION,
    'coverage': HOSTED_REGRESSION,
    coverage_contract.MEASUREMENT_GATE: HOSTED_REGRESSION,
    'runner-regressions': HOSTED_REGRESSION,
    'mcp-inventory': HOSTED_REGRESSION,
    'mcp': HOSTED_REGRESSION,
    NATIVE_DIRECTORY_GATE: HOSTED_DIRECTORY,
    'race': HOSTED_RACE,
    **{gate: HOSTED_REGRESSION for gate in ('format', 'vet', *BUILD_SMOKE_GATES)},
}


def gate_dispositions(steps, scopes, results=(), invalidated=None, *, status=None, phase=None, preview=False):
    invalidated = invalidated or {}
    required = {step['name'] for step in steps}
    known = GATE_GROUPS.keys()
    rows = {row['name']: row for row in results}
    scope_reason = ', '.join(sorted(set(scopes.values()))) or 'clean checkout'
    dispositions = {}
    for name in sorted(known | required):
        if name not in required:
            dispositions[name] = {'state': 'NOT_REQUIRED_LOCALLY', 'reason': scope_reason}
        elif name in rows:
            result = rows[name]
            state = ('REUSE_ELIGIBLE' if preview else 'REUSED') if result.get('reused_from') else result['status']
            dispositions[name] = {'state': state, 'reason': scope_reason}
            if name in invalidated:
                dispositions[name]['reason'] = invalidated[name]
        else:
            pending_phase = ((phase == 'local' and name == 'native-linux') or (phase == 'native' and name != 'native-linux'))
            dispositions[name] = {'state': 'BLOCKED' if status in ('HOLD', 'FAIL') and not pending_phase else 'REQUIRED',
                                  'reason': invalidated.get(name, 'other platform phase' if pending_phase else scope_reason)}
        dispositions[name].update(
            groups=GATE_GROUPS.get(name, []),
            local_platform='Linux' if name == 'native-linux' else platform.system(),
            hosted_before_merge=HOSTED_GATE_JOBS.get(name, []),
            reuse_inputs=('shell inputs, toolchain, environment and arguments' if name in SHELL_GATES
                          else 'complete applicable source, producer inputs, environment and arguments'))
    return dispositions


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--mode', choices=['FAST', 'CANDIDATE', 'PUBLISH'], default='FAST')
    parser.add_argument('--work-root', required=True, help='Existing external task-owned root; never OS temp')
    parser.add_argument('--resource-root', help='Optional existing external resource directory; never selects the checkout lock domain')
    parser.add_argument('--changed', action='append', help='Add a relative path to automatic FAST selection')
    parser.add_argument('--evidence', help='Existing candidate summary.json')
    parser.add_argument('--evidence-sha256', help='Digest retained outside the evidence being verified')
    parser.add_argument('--review', help='Independent Classic decision JSON; PUBLISH only')
    parser.add_argument('--review-sha256', help='Digest of the actual independent decision')
    parser.add_argument('--review-manifest', help='Actual content-bound manifest covered by the independent Classic outcome')
    parser.add_argument('--hosted-readback', help='Fresh normalized provider facts for the pre-merge CI check; optional in PUBLISH')
    parser.add_argument('--hosted-readback-sha256', help='Separately retained hash of the readback')
    parser.add_argument('--hosted-pr-base', help='Current PR base OID from the independent live PR binding')
    parser.add_argument('--hosted-pr-number', type=int, help='PR number from the independent live PR binding')
    parser.add_argument('--native-config', help='Explicit native task root and existing tool paths; Windows candidate requires it')
    parser.add_argument('--platform-phase', choices=['local', 'native'],
                        help='Run only this phase of a Windows candidate, retaining a partial summary')
    parser.add_argument('--resume', help='Retained candidate summary in this task work root')
    parser.add_argument('--resume-sha256', help='Separately retained SHA-256 of the resume summary')
    parser.add_argument('--plan-only', action='store_true')
    coverage_contract.add_budget_arguments(parser)
    args = parser.parse_args(argv)
    coverage_budgets = coverage_contract.selected_budgets(args)
    if any(value is not None for value in (args.hosted_readback, args.hosted_readback_sha256,
                                          args.hosted_pr_base, args.hosted_pr_number)):
        if (args.mode != 'PUBLISH' or args.plan_only
                or not args.hosted_readback or not args.hosted_readback_sha256):
            raise Hold('A separately bound Hosted-CI readback applies only to PUBLISH evidence checks')
        if (not re.fullmatch('[0-9a-f]{40}', args.hosted_pr_base or '')
                or args.hosted_pr_number is None or args.hosted_pr_number < 1):
            raise Hold('Hosted integration needs an independently bound current PR base and number')
    if (bool(args.resume) != bool(args.resume_sha256)
            or ((args.resume or args.platform_phase) and
                (args.mode != 'CANDIDATE' or args.evidence))
            or (args.platform_phase and (os.name != 'nt' or args.plan_only))):
        raise Hold('Resume applies to candidate planning or execution; phase selection needs Windows candidate execution')
    if args.changed is not None and args.mode != 'FAST':
        raise Hold('Explicit paths can only add to automatic FAST selection')
    if args.mode == 'FAST' and (args.evidence or args.evidence_sha256):
        raise Hold('Candidate evidence requires CANDIDATE or PUBLISH')
    extra = args.changed or []
    if '' in extra:
        require_fast_selection(extra)
    root = Path(__file__).resolve().parent.parent
    work = safe_directory(args.work_root)
    if work == root or root in work.parents:
        raise Hold('Work root must be outside source')
    resource = safe_directory(args.resource_root or work)
    env = environment(work, create=args.mode != 'PUBLISH')
    hygiene = source_hygiene(root)
    check_ignored = True
    current = binding(root, env, check_ignored=check_ignored)
    source_base = git(root, 'rev-parse', 'HEAD').decode().strip()
    if args.resume:
        prior_path = Path(args.resume).absolute()
        if (prior_path.parent.parent != work or prior_path.name != 'summary.json'
                or not re.fullmatch('validation-[0-9a-f]{12}', prior_path.parent.name)):
            raise Hold('Resume needs an anchored run in the current task work root')
        source_base = recorded_base(prior_path, args.resume_sha256)
    if args.evidence:
        source_base = recorded_base(args.evidence, args.evidence_sha256)
    verify_git_postimage(root, current, source_base)
    scopes = change_scopes(root, current, source_base, extra)
    changes = list(scopes)
    if args.mode == 'FAST':
        require_fast_selection(changes)
    mode = 'CANDIDATE' if args.mode == 'PUBLISH' else args.mode
    integration = integration_requirements(current)
    integration_bound = integration['state'] == 'PENDING_HOSTED_CI'
    inventory_inputs = native_inventory_inputs(root, current)
    packages = (['./...'] if inventory_inputs is None else
                packages_for_plan(mode, root, env, current, scopes, integration_bound))
    config = None
    native_required = needs_native(mode, scopes, integration_bound=integration_bound, packages=packages)
    if native_required:
        if not args.native_config and (not args.plan_only or args.resume):
            raise Hold('The required native Linux gates need --native-config')
        if args.native_config:
            config = native_config(args.native_config)
            current['native_config'] = config
    elif args.platform_phase == 'native':
        raise Hold('The candidate does not require the native Linux phase')
    run = work / ('validation-' + uuid.uuid4().hex[:12])
    # Bind stable artifact paths to the original run for evidence verification.
    plan_work = Path(args.evidence).resolve().parent if args.evidence else run
    steps = plan(mode, changes, root, plan_work, current['tools'], scopes=scopes, packages=packages,
                 integration_bound=integration_bound, source_base=source_base, inventory_inputs=inventory_inputs,
                 coverage_budgets=coverage_budgets)
    if native_required:
        native_argv = ['native-config', identity(config) if config else '<required>']
        if any(coverage_budgets[name] != limits[0] for name, limits in coverage_contract.BUDGETS.items()):
            native_argv.extend(coverage_contract.budget_arguments(coverage_budgets))
        steps.append({'name': 'native-linux', 'argv': native_argv, 'heavy': True})
    if args.plan_only:
        reused, invalidated = {}, {}
        if args.resume:
            reused, invalidated, _ = resume_results(
                args.resume, args.resume_sha256, root, work, run, current, steps, source_base,
                deleted_sources(root, source_base, current['sources']),
                allow_native=config is not None, native_probe=None, strict=True, preview=True)
        if native_required and not config:
            invalidated['native-linux'] = 'native configuration required for execution'
        output = {'mode': args.mode, 'binding_sha256': identity(current), 'source_base': source_base,
                  'integration': integration, 'scopes': scopes, 'quality_processes_started': 0,
                  'gates': gate_dispositions(steps, scopes, reused.values(), invalidated, preview=True)}
        if args.mode == 'PUBLISH':
            output.update(plan=[], candidate_plan=steps, evidence_required=['candidate', 'classic-review'])
        else:
            output['plan'] = steps
        print(json.dumps(output, indent=2))
        return 0
    if args.evidence:
        native_probe = (lambda path, proof: check_native_reuse(root, path, config, env, proof, coverage_budgets)) if config else None
        summary_identity = verify_evidence(args.evidence, args.evidence_sha256, current, steps,
                                           root=root, native_probe=native_probe, scopes=scopes, integration=integration)
        if args.mode == 'PUBLISH':
            verify_classic_review(args.review, args.review_sha256, args.review_manifest, root, current, summary_identity)
        if args.hosted_readback:
            path = Path(args.hosted_readback).absolute()
            with source_boundary(path.parent) as root_fd, evidence_file(path.parent, root_fd, path.name) as stream:
                body = stream.read()
            if hashlib.sha256(body).hexdigest() != args.hosted_readback_sha256.lower():
                raise Hold('Hosted readback bytes differ')
            head = git(root, 'rev-parse', 'HEAD').decode().strip()
            if git_tree(root, head) != projected_git_entries(current):
                raise Hold('Hosted integration HEAD tree differs from the tested postimage')
            expected_tree = git(root, 'rev-parse', head + '^{tree}').decode().strip()
            integration = verify_hosted_readback(
                integration, parse_json_object(body.decode('utf-8')), head, pr_base=args.hosted_pr_base,
                pr_number=args.hosted_pr_number, expected_tree=expected_tree)
        print(json.dumps({'status': 'PASS', 'reused': True, 'quality_processes_started': 0,
                          'binding_sha256': identity(current), 'integration': integration,
                          'external_operations_authorized': False}))
        return 0
    if args.mode == 'PUBLISH':
        raise Hold('PUBLISH requires candidate evidence; it never launches a test matrix')
    deletions = deleted_sources(root, source_base, current['sources'])
    run.mkdir()
    system = platform.system()
    context = {'schema': LOCAL_EVIDENCE_SCHEMA, 'mode': args.mode, 'platform': system, 'binding': current,
               'binding_sha256': identity(current), 'checkout': str(root), 'source_base': source_base,
               'deleted_sources': deletions, 'source_hygiene': hygiene, 'scopes': scopes, 'integration': integration}
    results = []
    status = 'FAIL'
    resumable = False
    invalidated = {}
    try:
        reused = {}
        native_checkpoint = None
        smoke_hash = None
        if args.resume:
            def native_probe(path, proof):
                try:
                    check_native_reuse(root, path, config, env, proof, coverage_budgets)
                except Hold:
                    return False
                return True

            reused, invalidated, native_checkpoint = resume_results(
                args.resume, args.resume_sha256, root, work, run, current, steps, source_base, deletions,
                allow_native=config is not None, native_probe=native_probe, strict=True)
            results.extend(reused.values())
        # Retain the work root's caches between runs; outputs are always fresh.
        for step in steps:
            name = step['name']
            if name in reused:
                continue
            if ((args.platform_phase == 'local' and name == 'native-linux')
                    or (args.platform_phase == 'native' and name != 'native-linux')):
                continue
            observed = binding(root, env, check_ignored=check_ignored)
            if config:
                observed['native_config'] = config
            if observed != current:
                raise Hold('Source/toolchain/environment changed during validation')
            verify_absent(root, deletions)
            verify_git_postimage(root, observed, source_base)
            print(json.dumps({'status': 'RUNNING', 'gate': step['name']}), flush=True)
            guard = heavy_lock(resource, root) if step['heavy'] else contextlib.nullcontext()
            with guard:
                # The explicit native-only path uses Windows for the guarded
                # snapshot and bridge. The native stage proves its filesystem
                # and checks Go processes before running any Linux gate.
                if step['heavy'] and not (name == 'native-linux' and args.platform_phase == 'native'):
                    assert_no_competing_go()
                if name == 'build':
                    prepare_smoke_checkout(root, run, current)
                if name in BUILD_SMOKE_GATES[1:] and smoke_binary_identity(run / 'smoke-checkout') != smoke_hash:
                    raise Hold('Smoke input differs from the completed build')
                command = (prepare_native(root, run, config, env, current, source_base, deletions,
                                          native_checkpoint, coverage_budgets)
                           if step['name'] == 'native-linux' else step['argv'])
                if name == 'coverage':
                    measurement = next((row for row in results if row['name'] == coverage_contract.MEASUREMENT_GATE), None)
                    with source_boundary(run) as root_fd:
                        measurement_sha256 = admit_coverage_measurement(run, measurement, system, root_fd)
                    command = [*command, '--measurement-sha256', measurement_sha256]
                if name == 'mcp':
                    coverage = next((row for row in results if row['name'] == 'coverage'), None)
                    admitted = admit_coverage(run, coverage, platform.system())
                    command = [*command, *coverage_arguments(admitted)]
                timeout = step.get('timeout_seconds',
                                   {'native-linux': 10800, NATIVE_DIRECTORY_GATE: NATIVE_DIRECTORY_TIMEOUT}.get(name, 1800))
                gate_env = env
                if name in SMOKE_PROTOCOL_GATES:
                    system_name, _, machine, _ = current['os']
                    architectures = {'amd64': 'amd64', 'x86_64': 'amd64', 'arm64': 'arm64', 'aarch64': 'arm64'}
                    if machine.lower() not in architectures:
                        raise Hold('Local native architecture is not in the MCP STDIO smoke contract')
                    gate_env = dict(env, FLASHGATE_MCP_TEST_TARGET=f'{system_name.lower()}-{architectures[machine.lower()]}',
                                    FLASHGATE_MCP_TEST_OUTPUT=str(run / (name + '.mcp.json')))
                result = run_process(root, run, name, command, gate_env, timeout=timeout)
                if name == 'coverage':
                    result['measurement_sha256'] = measurement_sha256
                if name == 'mcp':
                    result['coverage_input'] = admitted
                if step['name'] == 'native-linux' and result.get('timed_out'):
                    result['status'] = 'HOLD'  # Killing wsl.exe proves no Linux descendant termination.
                if step['name'] == 'native-linux':
                    native_summary = run / 'native-evidence/summary.json'
                    native_state = load(native_summary).get('status') if native_summary.is_file() else 'HOLD'
                    if native_state != 'PASS':
                        result['status'] = native_state if native_state in ('FAIL', 'HOLD') else 'HOLD'
                if name in BUILD_SMOKE_GATES and successful_result(result):
                    binary_hash = smoke_binary_identity(run / 'smoke-checkout')
                    if name != 'build' and smoke_hash != binary_hash:
                        raise Hold('Smoke binary changed while the gate was running')
                    smoke_hash = binary_hash
                    result['smoke_binary_sha256'] = binary_hash
            result['name'] = step['name']
            if args.mode == 'CANDIDATE' and successful_result(result):
                result['artifacts'] = capture_gate_artifacts(run, result, platform.system(),
                                                             protocol_smoke=name in SMOKE_PROTOCOL_GATES)
                if name == 'coverage':
                    result['coverage_input'] = capture_coverage_input(run, result, platform.system())
            results.append(result)
            if name == coverage_contract.MEASUREMENT_GATE and successful_result(result):
                observed = binding(root, env, check_ignored=check_ignored)
                if config:
                    observed['native_config'] = config
                if observed != current:
                    raise Hold('Candidate drifted during the native coverage measurement')
                verify_absent(root, deletions)
                verify_git_postimage(root, observed, source_base)
                with source_boundary(run) as root_fd:
                    admit_coverage_measurement(run, result, system, root_fd)
                checkpoint = checkpoint_coverage(run, context, steps, results, scopes, args.platform_phase)
                print(json.dumps({'status': 'CHECKPOINT', 'gate': name,
                                  'report_path': str(checkpoint), 'sha256': digest(checkpoint)}), flush=True)
            if result['status'] != 'PASS':
                status = result['status']
                if name == 'native-linux':
                    resumable = confirmed_native_hold(run, result)
                elif name == 'coverage' and result.get('timed_out') and result.get('failure_reason') == 'Timeout':
                    # The bounded owner confirmed termination of the reporting
                    # phase. Its previously sealed Go measurement can be reused.
                    resumable = not result.get('output_limit')
                else:
                    resumable = (status == 'FAIL' and result.get('exit_code') is not None
                                 and not result.get('timed_out')
                                 and result.get('failure_reason') in ('', 'None', 'NonZeroExit', None)
                                 and not result.get('output_limit'))
                break
        else:
            observed = binding(root, env, check_ignored=check_ignored)
            if config:
                observed['native_config'] = config
            if observed != current:
                raise Hold('Candidate drifted during validation')
            verify_absent(root, deletions)
            verify_git_postimage(root, observed, source_base)
            hygiene = source_hygiene(root)
            status = 'PASS' if len(results) == len(steps) else 'PARTIAL'
            resumable = True
    except ResourceHold as error:
        status = 'HOLD'
        resumable = True
        results.append({'name': 'coordinator', 'status': status, 'error': str(error)})
    except (Hold, subprocess.TimeoutExpired, KeyboardInterrupt) as error:
        status = 'HOLD'
        results.append({'name': 'coordinator', 'status': status, 'error': type(error).__name__ + ': ' + str(error)})
    finally:
        inventory = artifact_inventory(run)
        proof = {'schema': LOCAL_EVIDENCE_SCHEMA, 'binding': current, 'plan': steps,
                 'results': results, 'platform': system, 'artifacts': inventory}
        if args.mode == 'CANDIDATE':
            try:
                for row in results:
                    if successful_result(row):
                        verify_gate_artifacts(row, proof)
                verify_smoke_link(proof)
                with source_boundary(run) as root_fd:
                    verify_coverage_link(proof, run, root_fd)
            except Hold as error:
                status, resumable = 'HOLD', False
                results.append({'name': 'coordinator', 'status': status, 'error': str(error)})
        context['source_hygiene'] = hygiene
        summary = write_validation_summary(run, context, steps, results, inventory, scopes, status,
                                           resumable, invalidated, args.platform_phase)
        print(json.dumps({'status': status, 'report_path': str(summary), 'sha256': digest(summary)}), flush=True)
    return 0 if status == 'PASS' else 2


if __name__ == '__main__':
    try:
        if len(sys.argv) == 3 and sys.argv[1] == '--native-stage':
            raise SystemExit(native_stage(sys.argv[2]))
        if len(sys.argv) == 4 and sys.argv[1] == '--native-verify':
            raise SystemExit(native_verify(sys.argv[2], sys.argv[3], parse_json_object(sys.stdin.read())))
        raise SystemExit(main())
    except (OSError, ValueError, Hold, subprocess.SubprocessError) as error:
        print(json.dumps({'status': 'HOLD', 'error': type(error).__name__ + ': ' + str(error)}))
        raise SystemExit(2)
