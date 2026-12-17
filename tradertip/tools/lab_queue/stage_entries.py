"""Reconstruct the compact entry-cache candidate with a distinct implementation ID."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_phase import BASE, ROOT, digest, identity, stage as stage_phase, verify

HERE = ROOT/'docs/ui-audit/evidence/entry-cache-2026-12-17'
PATCH = '703b470bf9d0e01ec334cbd8f22c681d22361d5eb1ce657afc5e7ca436a0cba3'
VERSION = 'a98d0b89d3c1073bc106c145d8a8fba8da1aac15ac1de748b07781a8d4d9c72a'


def stage(base, work):
    patch = HERE/'entries.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменились правила повторного использования сигналов входа')
    source = stage_phase(base, work.resolve())
    subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified compact entry replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE,Path(sys.argv[1]))
