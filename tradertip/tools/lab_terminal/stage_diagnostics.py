"""Reproduce the r795 dashboard without launching TraderTip or accessing a broker."""
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage import BASE, ROOT, digest, verify, stage as stage_794

EVIDENCE = ROOT / 'docs/ui-audit/evidence/settings-diagnostics-2026-12-16'
RESULT = '8f01ffbcc02db7a8e969152ed4f39c82858f0dcc0e06bd662da3c301f66d1d41'


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and not any(work.iterdir()), 'Нужен пустой временный каталог вне проекта')
    source = stage_794(base, work)
    patch = EVIDENCE / 'r794-to-r795.patch'
    verify(digest(patch.read_bytes()) == 'e2ab409f2821b5a5128fbd48657063350c33ef5041ddda2129b30aba0fc41e67', 'Патч изменился')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=source, check=True)
    files = {str(p.relative_to(source)): digest(p.read_bytes()) for p in source.rglob('*') if p.is_file()}
    verify(digest((json.dumps(files, sort_keys=True, indent=2) + '\n').encode()) == RESULT,
           'Состав сборки отличается от r795')
    for js in ('terminal', 'settings', 'settings_diagnostics'):
        subprocess.run(['node', '--check', f'webui/assets/{js}.js'], cwd=source, check=True)
    print('Verified r795', RESULT)
    return source


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
