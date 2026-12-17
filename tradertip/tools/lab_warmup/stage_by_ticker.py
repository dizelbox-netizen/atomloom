"""Reproduce the r796 warmup code without launching TraderTip or accessing a broker."""
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_diagnostics import BASE, ROOT, digest, verify, stage as stage_795

EVIDENCE = ROOT / 'docs/ui-audit/evidence/warmup-by-ticker-2026-12-16'
RESULT = 'f30e259c8775edfce5105643f34d4cda66bec3880cf38795a8c4051429fe5fdc'


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and not any(work.iterdir()), 'Нужен пустой временный каталог вне проекта')
    source = stage_795(base, work)
    patch = EVIDENCE / 'r795-to-r796.patch'
    verify(digest(patch.read_bytes()) == '688d0b29a45d6ee8b0b0069edc4b00abe3f0865c81b16f085335311fa6821992', 'Патч изменился')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=source, check=True)
    files = {str(p.relative_to(source)): digest(p.read_bytes()) for p in source.rglob('*') if p.is_file()}
    verify(digest((json.dumps(files, sort_keys=True, indent=2) + '\n').encode()) == RESULT,
           'Состав сборки отличается от r796')
    for js in ('terminal', 'settings', 'settings_diagnostics'):
        subprocess.run(['node', '--check', f'webui/assets/{js}.js'], cwd=source, check=True)
    print('Verified r796', RESULT)
    return source


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
