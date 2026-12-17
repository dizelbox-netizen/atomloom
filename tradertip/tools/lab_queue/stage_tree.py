"""Reconstruct the bounded replay-cache candidate with a distinct implementation ID."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_session import BASE, ROOT, digest, identity, stage as stage_session, verify

HERE = ROOT/'docs/ui-audit/evidence/lag-tree-2026-12-17'
PATCH = 'a39eff9b395e0850541868beae02a22cf216b1d10372c1a7cf4df1e05a9060dd'
VERSION = 'bffbf989657a3ed99d1bede16e21df310730f0dec020726dfc11df564ed772d5'


def stage(base, work):
    patch = HERE/'lag-tree.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменились правила кэширования сдвигов')
    source = stage_session(base, work.resolve())
    subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified lag tree replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE,Path(sys.argv[1]))
