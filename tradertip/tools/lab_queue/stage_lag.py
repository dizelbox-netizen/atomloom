"""Reconstruct the historical lag-window candidate with a distinct implementation ID."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_rolling import BASE, ROOT, digest, identity, stage as stage_rolling, verify

HERE = ROOT/'docs/ui-audit/evidence/worker-throughput-2026-12-17'
PATCH = '6f42fbe1abeacbbbf901cfe8ce4220390295cfc3cc2f27d9647fd6acc50f68ac'
VERSION = 'd1a47cb66eefe4f3dcd3c17e399b147db49afddab97c855232805aeb64ff9f07'


def stage(base, work):
    patch = HERE/'lag-windows.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменились правила кэширования окон')
    source = stage_rolling(base, work.resolve())
    subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified lag replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE,Path(sys.argv[1]))
