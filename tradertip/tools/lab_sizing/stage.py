"""Reproduce and test the isolated r785 tree without touching a broker or a running service."""
import argparse
import hashlib
import json
import sys
import subprocess
import tarfile
from pathlib import Path, PurePosixPath

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.clean_build import workspace

ROOT = Path(__file__).resolve().parents[2]
EVIDENCE = ROOT / 'docs/ui-audit/evidence/lab-sizing-2026-12-16'
BASE = ROOT / 'data/sandbox-tests/SFB1/pilot-20261118/dashboard-release'
MANIFEST = '7d474ed0ea8cfeca446f4f85a1a2869f22daf8a3b4a5cf6386ddffa9ca158eb8'
ARCHIVE = 'de9aeb949a3b961e8eeb06b509cc5c0912f9c9edbd31aa53c7f186328ab047ff'
SIZING = '7453baf7e431a275a20bf4990e1a4a7caa082ce0bbd0ecb3c46f833b7a6701ed'


READS = '40423758432bb2997d52865af57feac7d786cdcb90f1113b354fd68d3d2832ea'


R783 = '460e455f3f01ca402b7a2ebeed227f856362b9a1be8dcead42f9951866b965a8'


R784 = '4d9086f9ce2f162a5261c8fb151b1506b5b6f5c569ea74bc0bf74df9fa57be4e'


RESULT = 'c814aeafb5a29bf9dfb494168a65eae25975cbd0c23002ee9e6805ad052f5448'


def digest(data):
    return hashlib.sha256(data).hexdigest()


def verify(test, description):
    if not test:
        raise ValueError(description)


def stage(base, work):
    archive = base / 'dashboard-r780-source.tar.gz'
    manifest = (base / 'dashboard-r780-source-files.json').read_bytes()
    verify(digest(manifest) == MANIFEST and digest(archive.read_bytes()) == ARCHIVE, 'Wrong r780 archive')
    pins = json.loads(manifest)
    source = work / 'source'
    source.mkdir(mode=0o700, parents=True, exist_ok=False)
    with tarfile.open(archive) as bundle:
        for entry in bundle:
            path = PurePosixPath(entry.name)
            verify(entry.isfile() and entry.name in pins and not path.is_absolute() and
                   all(not part.startswith('.') for part in path.parts), 'Unexpected archive member')
            data = bundle.extractfile(entry).read()
            verify(digest(data) == pins.pop(entry.name), 'Unverified source file')
            dest = source / path
            dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            with dest.open('xb') as f:
                f.write(data)
    verify(not pins, 'Missing source files')
    sequence = [(EVIDENCE / 'r781.patch', SIZING),
                (EVIDENCE.parent / 'lab-read-2026-12-16' / 'r782.patch', READS),
                (EVIDENCE.parent / 'profit-watch-2026-12-16' / 'r783.patch', R783),
                (EVIDENCE.parent / 'lab-navigation-2026-12-16' / 'r784.patch', R784),
                (EVIDENCE.parent / 'lab-symbol-2026-12-16' / 'r785.patch', RESULT)]
    for patch, expected in sequence:
        subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=source, check=True)
        files = {str(f.relative_to(source)): digest(f.read_bytes()) for f in source.rglob('*') if f.is_file()}
        verify(digest((json.dumps(files, sort_keys=True, indent=2) + '\n').encode()) == expected, 'Patched files differ')
    print(f'Verified {len(files)} files, source {RESULT}', flush=True)
    return source


def check_source(source):
    with workspace() as env:
        env.update(GOWORK='off', GOENV='off', GOPROXY='off', GOMAXPROCS='2')
        subprocess.run(['go', 'test', '-mod=readonly', '-count=1', '-run',
                        '^Test(LabRecentSale|LabRebuy|LabProtection|RuntimeTrading|RuntimeSettings|DashboardSettings|RefillNever|SharedLabEntries|LabProfitLock|MinuteBooksConcurrent|MinuteEntryReuse|ResearchSizing|ResearchReceiptPage|ResearchInstrumentStudy|LabMinute|ResearchStrategyTrials|MayOpenShort|DailyFormula|MinuteSignedSignal|MinutePriorityRanks)',
                        '.', './internal/strategyformula', './internal/formulamarket', './internal/labqueue'], cwd=source, env=env, check=True)
        for fn in ('settings.js', 'profit_watch.js', 'research_overview.js', 'research_strategy_trials.js'):
            subprocess.run(['node', '--check', str(source / 'webui/assets' / fn)], env=env, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path, help='private build directory without a source subdirectory')
    parser.add_argument('--base', type=Path, default=BASE)
    args = parser.parse_args()
    source = stage(args.base, args.work.resolve())
    check_source(source)


if __name__ == '__main__':
    main()
