"""Rebuild the private rolling-window replay candidate. No service operations."""
import argparse
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue import stage_priority, stage_mask
from tools.lab_queue.stage_priority import BASE, ROOT, digest, identity, verify

PATCH = '88fc6efc6d51e792328a20bf7e1d8ed4b74ede3a6ac443b7da99202cba6e6e6a'
BUFFER = '9c05d53f56f6c7a8e79ad8867048b67cb524f37b4c6bea8d637eabbd44fddb2d'
VERSION = '756eeeeaeb654abc9ffb14df49dd9d734c72ac8417092d3be51cf94575390691'


def stage(base, work, *, buffer_only=False):
    patch = ROOT / 'docs/ui-audit/evidence/replay-buffer-2026-12-17/buffer.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч буфера истории')
    layer = stage_priority if buffer_only else stage_mask
    expected = BUFFER if buffer_only else VERSION
    src = layer.stage(base, work.resolve())
    verify(identity(src) == layer.VERSION, 'Изменилась исходная сборка')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == expected, 'Сборка отличается от проверенной')
    print('Verified replay buffer', expected, flush=True)
    return src


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path)
    parser.add_argument('--buffer-only', action='store_true')
    args = parser.parse_args()
    stage(BASE, args.work, buffer_only=args.buffer_only)
