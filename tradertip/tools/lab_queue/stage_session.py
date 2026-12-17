"""Reconstruct the clock-aware laboratory candidate with a distinct implementation ID."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_lag import BASE, ROOT, digest, identity, stage as stage_lag, verify

HERE = ROOT/'docs/ui-audit/evidence/complete-sessions-2026-12-17'
PATCH = 'cd0ae0d8f3e707bc229240f0016803074017f68da694eb849f042ecba9912475'
VERSION = '4fd4e954eb787287a59657dcc7a5698ead7b30c58e84072a1e12ed8d3ce85631'


def stage(base, work):
    patch = HERE/'complete-window.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменились правила расчёта торговой сессии')
    source = stage_lag(base, work.resolve())
    subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified complete session replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE,Path(sys.argv[1]))
