"""Build an isolated queue display candidate from r797. Never restart a service."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_release import BASE, ROOT, digest, identity, stage as stage_release, verify

PATCH = '400187640e95460d9c4c32e918f27d6205d28fb0f1de58c5283e8f621cff0b62'
VERSION = '9f8999fe2367136e542b42d4b6ed1993a78729cb64f71fdf7dbb96a64599dd20'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/queue-release-2026-12-17/plan-progress.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч прогресса подготовки')
    src = stage_release(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    subprocess.run(['node', '--check', 'webui/assets/research_queue.js'], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Контрольная сумма сборки изменилась')
    print('Verified planning progress', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))

