"""Stage an offline, hash-checked test release and a private copy of derived market references."""
import json, os,sys,hashlib,shutil,sqlite3,tarfile
from pathlib import Path,PurePosixPath
from contextlib import closing
root=Path(__file__).resolve().parents[2]
source=Path(__file__).resolve().parent
panel=Path('data/archive/lab-minute-panel')
ledger=Path('research/2026-12-05-baseline/lab-trials.sqlite3')
proof='af84a30e0538ef1b3ec3f4165ae38fc7e52924e2426988dbccde4e4c07b5ae3f'
def sha(b):return hashlib.sha256(b).hexdigest()
def copy(p,q):
    if p.is_symlink() or q.is_symlink():raise ValueError('symlink')
    q.parent.mkdir(exist_ok=True,parents=True)
    with q.open('xb')as f:f.write(p.read_bytes())
def stage(release,work):
    os.umask(0o077)
    if not __debug__:raise ValueError("checks required")
    meta=(release/'dashboard-r767-source-files.json').read_bytes()
    assert sha(meta)==proof
    manifest=json.loads(meta)
    src=work/'source';src.mkdir()
    with tarfile.open(release/'dashboard-r767-source.tar.gz') as archive:
        for item in archive:
            name=PurePosixPath(item.name)
            assert item.isfile() and not name.is_absolute() and not any(p.startswith('.') for p in name.parts)
            pin=manifest.pop(item.name)
            data=archive.extractfile(item).read()
            assert sha(data)==pin
            out=src/item.name
            out.parent.mkdir(exist_ok=True,parents=True)
            with out.open('xb') as f:f.write(data)
    assert not manifest
    # Private test registry contains only the reservation calendar. No user account, assignment, or order data.
    db=work/ledger
    db.parent.mkdir(exist_ok=True,parents=True)
    with closing(sqlite3.connect((root/ledger).as_uri()+'?mode=ro',uri=True))as a,closing(sqlite3.connect(db))as b:
        rows=a.execute("select first_day,before_day from court_reserve").fetchall() if a.execute("select 1 from sqlite_master where type='table' and name='court_reserve'").fetchone()else []
        b.execute('create table court_reserve (first_day text,before_day text)')
        b.executemany("insert into court_reserve values (?,?)",rows);b.commit()
    for fn in ('history-status.json','coverage.json','protocol.json'):
        copy(root/panel/fn,work/panel/fn)
    for name in ('court-registrations','terms/verified','terms/split-basis','terms/splits','terms/dividends','terms/minute-no-trades'):
        for f in (root/panel/name).rglob('*'):
            if f.is_file() and all(not k.startswith('.')for k in f.relative_to(root/panel/name).parts):
                copy(f,work/f.relative_to(root))
    for f in (root/panel/'terms').glob('20??-??.zip'):copy(f,work/f.relative_to(root))
    print('Staged',proof,len(rows),'reserved ranges')
if __name__=='__main__':
    stage(*[Path(x).resolve()for x in sys.argv[1:]])
