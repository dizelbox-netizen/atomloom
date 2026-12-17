"""Stage shared chart storage and its matching reader, without activating either."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_dense import BASE, ROOT, VERSION as DENSE, digest, identity, stage as prior, verify

EVIDENCE = ROOT / 'docs/ui-audit/evidence'
HERE = EVIDENCE / 'packed-ledger-2026-12-17'
VERSION = '733613ee78d0c2d4b298ba73eb08d6259bd822f054848b0db4e9c8caf556cf3f'
PATCHES = (
    (EVIDENCE / 'chart-storage-2026-12-17/grids.patch',
     'eb5207863cf219c4b9e4e30297a7aa95270e4b2dd8eb452dfa26517deaa00cf6',
     '47d496da139d477fa0cbeaa98908a411236fe03d2ebc5a667ce149625d5e2042'),
    (HERE / 'compat.patch',
     '70df7a54c10792db8b9691172e4fd6f7f41a5c3c93150365f85baffa1178231a', VERSION),
)


def apply_to_private_copy(src):
    src = src.resolve()
    verify(not src.is_relative_to(ROOT) and identity(src) == DENSE, 'Нужна отдельная проверенная копия M15')
    for patch, pin, after in PATCHES:
        verify(digest(patch.read_bytes()) == pin, 'Изменился патч хранилища')
        subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
        verify(identity(src) == after, 'Изменился состав сборки')
    return src


def stage(base, work):
    return apply_to_private_copy(prior(base, work.resolve()))


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
    print('Verified chart storage (shared writes off by default)', VERSION)
