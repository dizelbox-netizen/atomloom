"""Rebuild the verified direction reuse changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_unified_settings import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = 'cd7033740bf41b9b4a72f64f300c75e8646522947f9a5293a703077d712bd995'
VERSION = '7014c94b8a2cddf2b1b900f321b2a46b3221c2c6caf4d0d702906fa97705d00d'


PACKED = 'e49580429cfd149bc5cb8ba04f09e78960b5fa1ae4130f825e168da75b892d9b'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/long-receipts-2026-12-17/directions.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч direction reuse')
    src = prior(base, work.resolve())
    verify(identity(src) == '213a733b91888ce6563da08b1968672e6082f692ecff512bedb33dc85abbba2f', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified direction reuse', VERSION, flush=True)
    compact = ROOT / 'docs/ui-audit/evidence/minute-cache-2026-12-17/minute_cache.patch'
    verify(digest(compact.read_bytes()) == 'fc7b63f685397bf205ce1cf6364af53acad7b1a9ae77fd8d1b476b6203faead1', 'Изменился патч минутного архива')
    subprocess.run(['git','apply','--whitespace=error',str(compact)],cwd=src,check=True)
    verify(identity(src) == PACKED, 'Изменилась версия расчётчика')
    print('Verified packed replay', PACKED, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
