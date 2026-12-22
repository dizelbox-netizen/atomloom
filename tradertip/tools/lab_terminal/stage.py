"""Воспроизведение сборки r794 в отдельном каталоге без доступа к брокеру."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.clean_build import workspace
from tools.lab_queue.stage import BASE, ROOT, digest, verify, stage as previous

EVIDENCE = ROOT / 'docs/ui-audit/evidence/terminal-r787-2026-12-16'
UI = '5f326b7d97904099524fda856807fb292e6a5e90fa11a33a30c740c9bc8beeda'
RESULT = '95d0d2233588b3fbfb0e036ebe74af6c7aa66873a1f4857998fa808e42acee55'


BOARD = ROOT / 'docs/ui-audit/evidence/market-board-2026-12-16'
BOARD_RESULT = '9eeceebef3ce8bf9df7d261b8243c973d5a13c9056b7256897079e10576cf1a5'


STEADY_RESULT = '8bfdbe583f15d426088d5a78ec5efa280450a9c63d97df92e01d17415fd49959'


PAINT_RESULT = '2a620a0dec9d581dd1b735b45fd02ac396f4aade27c3e6f0a0a37298dbe0a5ee'


POLL_RESULT = 'aa4b70c8451134108c607d7135cd90a8d59e5868a90e774001f60ab9f4723179'


QUEUE_LAYOUT_RESULT = '0f628b996bfc46f496dcd103625a8bbc89683bb5b6fe1f541a7c75ab6c09ee22'


CYCLE_LAYOUT_RESULT = '8e22be097a130077204734a03d9e4c29b53d2fa6b84d932ef611588b3e02e82c'


def stage(base, work):
    source = previous(base, work)
    for folder, patch, expected in [(EVIDENCE, 'r786-to-r787.patch', UI), (EVIDENCE, 'r787-to-r788.patch', RESULT),
                                     (BOARD, 'r788-to-r789.patch', BOARD_RESULT),
                                     (BOARD / 'r790', 'r789-to-r790.patch', STEADY_RESULT),
                                     (BOARD / 'r791', 'r790-to-r791.patch', PAINT_RESULT),
                                     (BOARD / 'r792', 'r791-to-r792.patch', POLL_RESULT),
                                     (BOARD / 'r793', 'r792-to-r793.patch', QUEUE_LAYOUT_RESULT),
                                     (BOARD / 'r794', 'r793-to-r794.patch', CYCLE_LAYOUT_RESULT)]:
        subprocess.run(['git', 'apply', '--whitespace=error', str(folder / patch)],
                       cwd=source, check=True)
        files = {str(p.relative_to(source)): digest(p.read_bytes())
                 for p in source.rglob('*') if p.is_file()}
        manifest = (json.dumps(files, sort_keys=True, indent=2) + '\n').encode()
        verify(digest(manifest) == expected, 'Source mismatch after ' + patch)
        print('Verified', patch, expected, flush=True)
    return source


def check_source(source):
    with workspace() as env:
        env.update(GOWORK='off', GOENV='off', GOPROXY='off', GOMAXPROCS='3')
        for name in ('terminal.js', 'performance.js', 'session_chart.js', 'market_map.js', 'profit_watch.js', 'cycle_decision.js', 'research_queue.js'):
            subprocess.run(['node', '--check', 'webui/assets/' + name], cwd=source, env=env, check=True)
        subprocess.run(['go', 'test', '-mod=readonly', '-count=1', '-race', './internal/labqueue'],
                       cwd=source, env=env, check=True)
        subprocess.run(['go', 'test', '-mod=readonly', '-count=1', '-run',
                        '^Test(AnalyticsIntegrity|DashboardEnvironment|DashboardHandlerRoutes|'
                        'PositionFlowActualRoutesPartialStopAndAnalytics|LabQueue|LabProfitLock|MinuteQueue|MarketMap)',
                        '.'], cwd=source, env=env, check=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path)
    args = parser.parse_args()
    source = stage(BASE, args.work.resolve())
    check_source(source)
