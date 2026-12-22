"""Reproduce both receipts from scratch, then compare the observations and tables."""
from pathlib import Path
import os, subprocess, sys, tempfile

HERE=Path(__file__).resolve().parent
REFERENCE=Path(sys.argv[1])
with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-fixed-') as folder:
    work=Path(folder)
    target=work/'result'
    target.mkdir()
    scratch=work/'scratch'
    scratch.mkdir()
    subprocess.run([sys.executable,'-IB','tools/clean_build.py','--',sys.executable,
                    '-IB',str(HERE/'guard.py'),str(target)],check=True,
                   env=dict(os.environ,TMPDIR=str(scratch),TEMP=str(scratch),TMP=str(scratch)))
    if any(scratch.iterdir()):
        raise ValueError('temporary build directory remains')
    print('Каталог сборки удалён.',flush=True)
    subprocess.run([sys.executable,'-IB',str(HERE/'analyze.py'),str(target),'--save'],check=True)
    for name in ('observations.json.gz','terms.json.gz','effects.csv','positions.csv.gz'):
        if (target/name).read_bytes()!=(REFERENCE/name).read_bytes():
            raise ValueError('different output '+name)
if work.exists():
    raise ValueError('scratch data left')
print('Наблюдения, справочник и обе таблицы совпали побайтно. Временные данные удалены.')
