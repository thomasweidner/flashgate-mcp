"""Read back release leak evidence at workflow and native output boundaries."""

import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import stat
import sys


STANDALONE_SCHEMA = 'flashgate-release-leak-scan/v1'
ARCHIVE_SCHEMA = 'flashgate-release-leak-scan/v2'
MAX_ARCHIVE = 4 * (64 << 20) + (64 << 10)
MAX_REPORT = 1 << 20
REPORT_FIELDS = {'schema', 'status', 'artifact', 'scannedEntries', 'findings', 'allowedMarkers', 'errors'}


def regular(info):
    return stat.S_ISREG(info.st_mode) and not (
        getattr(info, 'st_file_attributes', 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT
    )


@contextmanager
def open_original(path, limit):
    expected = path.lstat()
    if not regular(expected) or not 0 < expected.st_size <= limit:
        raise ValueError('input is not a bounded regular file')
    flags = os.O_RDONLY | getattr(os, 'O_BINARY', 0) | getattr(os, 'O_NOFOLLOW', 0) | getattr(os, 'O_NONBLOCK', 0)
    with os.fdopen(os.open(path, flags), 'rb') as stream:
        actual = os.fstat(stream.fileno())
        if not regular(actual) or not os.path.samestat(expected, actual) or actual.st_size != expected.st_size:
            raise ValueError('input changed while opening')
        yield stream, expected.st_size


def read_original(path, limit):
    with open_original(path, limit) as (stream, size):
        data = stream.read(limit + 1)
        if len(data) != size:
            raise ValueError('input size changed while reading')
    return data


def archive_digest(path):
    with open_original(path, MAX_ARCHIVE) as (stream, size):
        digest = hashlib.sha256()
        remaining = size
        while remaining:
            block = stream.read(min(remaining, 1 << 20))
            if not block:
                raise ValueError('archive shortened while reading')
            digest.update(block)
            remaining -= len(block)
        if stream.read(1):
            raise ValueError('archive grew while reading')
    return digest.hexdigest()


def unique_fields(pairs):
    fields = {}
    for key, value in pairs:
        if key in fields:
            raise ValueError('duplicate report field')
        fields[key] = value
    return fields


def read_report(path, name, schema):
    data = read_original(path, MAX_REPORT)
    report = json.loads(data.decode('utf-8'), object_pairs_hook=unique_fields)
    fields = REPORT_FIELDS if schema == STANDALONE_SCHEMA else REPORT_FIELDS | {'archiveSha256', 'checksumSha256'}
    if (not isinstance(report, dict) or report.keys() != fields or report['schema'] != schema
            or report['status'] != 'PASS' or report['artifact'] != name
            or type(report['scannedEntries']) is not int or report['scannedEntries'] < 1
            or report['findings'] != [] or report['errors'] != [] or not isinstance(report['allowedMarkers'], list)):
        raise ValueError('unexpected leak report contract')
    return data, report


def verify_archive(archive, checksum, report_path):
    if not archive.name.endswith(('.zip', '.tar.gz')) or checksum.name != archive.name + '.sha256':
        raise ValueError('unexpected archive or checksum name')
    report_data, report = read_report(report_path, archive.name, ARCHIVE_SCHEMA)
    archive_hash = archive_digest(archive)
    expected_checksum = (archive_hash + '  ' + archive.name + '\n').encode('utf-8')
    checksum_data = read_original(checksum, len(expected_checksum))
    checksum_hash = hashlib.sha256(checksum_data).hexdigest()
    if checksum_data != expected_checksum or report['archiveSha256'] != archive_hash or report['checksumSha256'] != checksum_hash:
        raise ValueError('archive or checksum evidence digest mismatch')
    return archive_hash, checksum_hash, hashlib.sha256(report_data).hexdigest()


def verify_standalone(binary, report_path):
    _, report = read_report(report_path, binary.name, STANDALONE_SCHEMA)
    if report['scannedEntries'] != 1:
        raise ValueError('standalone report must describe exactly one input')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_subparsers(dest='mode', required=True)
    archive = mode.add_parser('archive')
    archive.add_argument('artifact', type=Path)
    archive.add_argument('checksum', type=Path)
    archive.add_argument('report', type=Path)
    standalone = mode.add_parser('standalone')
    standalone.add_argument('artifact', type=Path)
    standalone.add_argument('report', type=Path)
    args = parser.parse_args()
    try:
        if args.mode == 'archive':
            print(*verify_archive(args.artifact, args.checksum, args.report))
        else:
            verify_standalone(args.artifact, args.report)
    except (OSError, ValueError, RecursionError):
        print('Release leak evidence verification failed.', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
