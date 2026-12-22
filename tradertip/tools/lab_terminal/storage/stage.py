"""Rebuild r807 from its own archive or replay both verified patches over r805."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import tarfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
RELEASE = ROOT / 'data/sandbox-tests/SFB1/pilot-20261118/dashboard-release'
BASE = '466f44e47c1a8df27fd74244c2e16f38867149a6586b657f3b98016f96deed73'
ARCHIVE = '022baec170fabef87d06c69aed4b7ba0c49bd29f87a1ca1ab67847674d23e15c'
PATCH = 'c7ae1c09f9d831a27b986e5331b18e71400a8060a82fb813ec570c991da9b6c1'
RECONCILED = '6003eb28a6474726df3762b7b875fd815fb011b7e92a9111cbfe492cd3e889eb'
RESERVE = 'c645e01ed5ae4700c361a4f4dba4297b31b93eb5f6f6a13030116714c21de7ce'
SOURCE = 'd7b48a5bf30ad679cd424a7654193669950ad63880319fdd1905f28b3c976bf1'
SOURCE_ARCHIVE = '5e82ef3bbefd686502844252af10ea35c656981295791970955318f517d8adff'
BINARY = '61fb0fa9bc381a817d827e05ba4f8c7632ebdea0e6d68ca0d50c5fbc8a7babca'
WORKER = 'c6d8094a2a0541c7b118ef21be523a2dd7b49831e7ba228a75c03deebbe615a9'


def digest(data):
    return hashlib.sha256(data).hexdigest()


def checked(path, expected):
    if path.resolve(strict=True) != path:
        raise ValueError('Unexpected link in build inputs')
    data = path.read_bytes()
    if digest(data) != expected:
        raise ValueError(f'Digest mismatch for {path.name}')
    return data


def unpack(src, revision, manifest_hash, archive_hash):
    manifest = checked(RELEASE / f'dashboard-{revision}-source-files.json', manifest_hash)
    pins = json.loads(manifest)
    archive = checked(RELEASE / f'dashboard-{revision}-source.tar.gz', archive_hash)
    with tarfile.open(fileobj=io.BytesIO(archive), mode='r:gz') as tar:
        for item in tar:
            name = item.name.removeprefix('src/')
            rel = PurePosixPath(name)
            if (not item.isfile() or rel.is_absolute() or name not in pins or str(rel) != name
                    or any(part.startswith('.') for part in rel.parts)):
                raise ValueError('Unexpected archive member')
            raw = tar.extractfile(item).read()
            if digest(raw) != pins.pop(name):
                raise ValueError(f'Source mismatch for {name}')
            target = src / rel
            target.parent.mkdir(parents=True, exist_ok=True)
            with target.open('xb') as output:
                output.write(raw)
    if pins:
        raise ValueError('Incomplete archive')
    return manifest


def stage(work, *, from_r805=False):
    work = work.resolve()
    if work.is_relative_to(ROOT):
        raise ValueError('Use a new staging directory outside the checkout')
    work.mkdir(mode=0o700)
    src = work / 'source'
    src.mkdir(mode=0o700)
    # Only fall back when both r807 artifacts are absent. A damaged release
    # must be reported even if a complete older archive is available.
    current = ('dashboard-r807-source-files.json', 'dashboard-r807-source.tar.gz')
    if not from_r805 and any(os.path.lexists(RELEASE / name) for name in current):
        raw = unpack(src, 'r807', SOURCE, SOURCE_ARCHIVE)
        patches = []
    else:
        raw = unpack(src, 'r805', BASE, ARCHIVE)
        patches = [('reconciliation.patch', PATCH, RECONCILED), ('reserve.patch', RESERVE, SOURCE)]
    for name, pin, target in patches:
        patch = checked(HERE / name, pin)
        subprocess.run(['git', 'apply', '--whitespace=error', '-'], cwd=src, input=patch, check=True)
        manifest = {p.relative_to(src).as_posix(): digest(p.read_bytes()) for p in src.rglob('*') if p.is_file()}
        raw = (json.dumps(manifest, sort_keys=True, indent=2) + '\n').encode()
        if digest(raw) != target:
            raise ValueError(f'Unexpected sources after {name}')
    (work / 'dashboard-r807-source-files.json').write_bytes(raw)
    return src


def build(work, *, from_r805=False):
    src = stage(work, from_r805=from_r805)
    env = dict(os.environ, GOPROXY='off', GOENV='off', GOWORK='off', CGO_ENABLED='1', GOMAXPROCS='3')
    worker_id = subprocess.check_output(
        ['go', 'list', '-trimpath', '-mod=readonly', '-export', '-f', '{{.BuildID}}', './internal/minutetrial'],
        cwd=src, env=env)
    if digest(worker_id.strip()) != WORKER:
        raise ValueError('Minute replay implementation changed')
    binary = src.parent / 'tradertip-r807'
    subprocess.run(['go', 'build', '-trimpath', '-mod=readonly', '-buildvcs=false', '-ldflags',
                    '-X tradertip/internal/minutetrial.replayBuildSHA256=' + WORKER, '-o', str(binary), '.'],
                   cwd=src, env=env, check=True)
    checked(binary, BINARY)
    probe = subprocess.check_output(['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)(deny network*)',
                                     str(binary), '--worker-implementation'], timeout=8, text=True)
    if probe.strip() != WORKER:
        raise ValueError('Unexpected minute replay binary')
    print(json.dumps(dict(source=SOURCE, worker=WORKER, bin=BINARY, path=str(binary))))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path)
    parser.add_argument('--from-r805', action='store_true', help='reproduce r807 using the original patches')
    args = parser.parse_args()
    build(args.work, from_r805=args.from_r805)
