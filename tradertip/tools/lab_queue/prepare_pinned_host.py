"""Rebuild the r801 replay host for r798/r800/r801 plans. Stage only, never activate."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from tools.lab_queue.stage_portfolio_suffix import identity, PARENT, VERSION

RELEASE = ROOT / 'research/early-sandbox-2026-11-18'
WORKERS = ROOT / 'research/lab-work/backtest-protocols/workers'
PINS = {
    'r798': '37f637657228c6b7064fac1d6e6d609eb5ab9e8e6f46b707b9c0d995ce792fcf',
    'r800': 'c5a2d0eb36af10b70a962a0376238601d029bf9ce9c2978bd5add92a4595c92d',
    'r801': 'cb8566fbf1b033bb9d71470b7cc7e0d2ae56dd474c0b8a23f4e6437a32d89082',
}
IMPL = '356a67f738db25b5af1fb07341a26d60e8198b78917fefeeec62287bbbe92ac0'
DENY_NET = ['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)(deny network*)']


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def probe(path):
    return subprocess.check_output([str(path), '--worker-implementation'], text=True,
                                   env={'PATH': '/usr/bin:/bin'}, timeout=12).strip()


def build(old, candidate, dest):
    require(dest.parent.is_relative_to(Path('/private/tmp')) and not dest.is_relative_to(ROOT)
            and not dest.exists() and not dest.is_symlink(), 'expected a new private output folder')
    require(identity(old) == PARENT and identity(candidate) == VERSION, 'unknown source')
    os.umask(0o077)
    dest.mkdir(mode=0o700)
    env = dict(os.environ, GOMAXPROCS='2', GOENV='off', GOPROXY='off', GOWORK='off', CGO_ENABLED='1')

    def go(src, *args):
        return subprocess.check_output(['go', *args], cwd=src, env=env, text=True).strip()

    def package(src):
        name, obj = go(src, 'list', '-trimpath', '-mod=readonly', '-export', '-f',
                       '{{.BuildID}}\n{{.Export}}', './internal/minutetrial').splitlines()
        # These releases hashed the ID without LF. Never change an existing
        # binding to the newer CLI convention or override an unexpected ID.
        return dict(buildID=name, implementation=sha(name.encode()),
                    withLF=sha((name + '\n').encode()), objectSHA256=sha(Path(obj).read_bytes()))

    info = package(old)
    new = package(candidate)
    require(info['implementation'] == IMPL != new['implementation'], 'unexpected replay identity')
    versions = {}
    for version, expected in PINS.items():
        raw = (RELEASE / ('dashboard-' + version + '-build.json')).read_bytes()
        require(sha(raw) == expected, 'release manifest changed')
        spec = json.loads(raw)
        require(spec['minuteReplayImplementationSHA256'] == IMPL and spec['release'] == version,
                'release mismatch')
        if version == 'r801':
            require(spec['sourceSHA256'] == PARENT, 'unexpected r801 source')
        pin = spec['binarySHA256']
        file = WORKERS / (IMPL + '-' + pin + '.worker')
        require(not file.is_symlink() and sha(file.read_bytes()) == pin and probe(file) == IMPL,
                'pinned worker mismatch')
        versions[version] = pin

    workers = dest / 'workers'
    workers.mkdir()
    for name, target in [('dashboard', '.'), ('host', './cmd/minuteworkerhost')]:
        out = dest / name
        go(old, 'build', '-trimpath', '-mod=readonly', '-buildvcs=false', '-ldflags',
           '-X tradertip/internal/minutetrial.replayBuildSHA256=' + info['implementation'],
           '-o', str(out), target)
        require(package(old) == info and probe(out) == IMPL, 'package drift')
        pin = sha(out.read_bytes())
        if name == 'dashboard':
            require(pin == versions['r801'], 'could not reproduce dashboard byte for byte')
    require(identity(old) == PARENT and identity(candidate) == VERSION, 'source changed')
    out.rename(workers / (IMPL + '-' + pin + '.host'))
    binding = dict(implementationSHA256=IMPL, binarySHA256=pin)
    (workers / (IMPL + '.host.json')).write_text(json.dumps(binding) + '\n')
    report = dict(compiler=go(old, 'version'), source=PARENT, candidateSource=VERSION, binaries=versions,
                  original=info, candidate=new, byteIdentical=True, binding=binding)
    (dest / 'identity.json').write_text(json.dumps(report, indent=2) + '\n')
    return report


if __name__ == '__main__':
    if len(sys.argv) == 4:
        # Enter sandbox once. Nested sandbox-exec invocations fail on macOS.
        subprocess.run(DENY_NET + [sys.executable, '-B', __file__, '--offline', *sys.argv[1:]], check=True)
    elif len(sys.argv) == 5 and sys.argv[1] == '--offline':
        print(json.dumps(build(*(Path(p).resolve() for p in sys.argv[2:])), indent=2))
    else:
        sys.exit('prepare_pinned_host.py R801_SOURCE CANDIDATE_SOURCE NEW_PRIVATE_FOLDER')
