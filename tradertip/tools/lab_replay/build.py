"""Assemble the Laboratory changes against the checked release in an empty folder."""
from __future__ import annotations
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
RESTORE = ROOT / 'docs/ui-audit/evidence/replay-speed-2026-12-16/restore.py'
SOURCES = Path(__file__).with_name('sources.json')


def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def verify(value, message):
    if not value:
        raise ValueError(message)


def assemble(release: Path, out: Path):
    os.umask(0o077)
    manifest = json.loads(SOURCES.read_bytes())
    pins = (release / 'dashboard-r780-source-files.json').read_bytes()
    verify(sha(pins) == manifest['baseSourceSHA256'], 'unexpected release manifest')
    out.mkdir(mode=0o700, parents=True, exist_ok=False)
    src = out / 'source'
    subprocess.run([sys.executable, '-B', str(RESTORE), str(release), str(src)], check=True)
    env = dict(os.environ, GOPROXY='off', GOWORK='off', GOMAXPROCS='2', CGO_ENABLED='1')
    patches = []
    for entry in manifest['patches']:
        patch = ROOT / entry['path']
        verify(patch.resolve().is_relative_to(ROOT), 'external patch')
        data = patch.read_bytes()
        verify(sha(data) == entry['sha256'], 'changed patch ' + patch.name)
        subprocess.run(['git', 'apply', '--no-index', '--whitespace=error', '-'],
                       cwd=src, input=data, check=True)
        patches.append(sha(data))

    expected = {**json.loads(pins), **manifest['changes']}
    found = {}
    for p in src.rglob('*'):
        verify(not p.is_symlink(), 'symlink in build')
        if p.is_file():
            found[p.relative_to(src).as_posix()] = sha(p.read_bytes())
    verify(len(found) == manifest['files'] and expected == found, 'source inventory mismatch')
    data = (json.dumps(found, sort_keys=True, indent=2) + '\n').encode()
    verify(sha(data) == manifest['sourceSHA256'], 'source digest mismatch')
    (out / 'source-files.json').write_bytes(data)

    def go(*args):
        return subprocess.check_output(['go', *args], env=env, cwd=src).strip()
    worker = sha(go('list', '-trimpath', '-mod=readonly', '-export', '-f',
                    '{{.BuildID}}', './internal/minutetrial'))
    exe = out / 'tradertip-offline'
    go('build', '-trimpath', '-mod=readonly', '-buildvcs=false', '-ldflags',
       '-X tradertip/internal/minutetrial.replayBuildSHA256=' + worker, '-o', str(exe), '.')
    claimed = subprocess.check_output(
        ['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)(deny network*)(deny file-write*)',
         str(exe), '--worker-implementation'], env={'PATH': '/usr/bin:/bin'}, cwd=out,
        timeout=15, text=True).strip()
    verify(claimed == worker, 'compiled worker mismatch')
    report = dict(base=manifest['base'], sourceSHA256=sha(data), sourceFiles=len(found),
                  changes=len(manifest['changes']), patches=patches,
                  binarySHA256=sha(exe.read_bytes()), worker=worker,
                  go=go('version').decode(), installation=False)
    (out / 'build.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps(report, indent=2))


if __name__ == '__main__':
    if len(sys.argv) != 3:
        raise SystemExit('build.py R780_RELEASE NEW_OUTPUT_DIRECTORY')
    assemble(*(Path(p).resolve() for p in sys.argv[1:]))
