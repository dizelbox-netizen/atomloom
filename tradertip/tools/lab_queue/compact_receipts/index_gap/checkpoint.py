"""Validate new paired receipts, then append an immutable checkpoint for this cohort."""
import json
import os
from pathlib import Path
import sys
import tempfile
import time

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.index_gap.replay import DATA, ROOT, inputs, save_once, sha, ensure
from tools.lab_queue.compact_receipts.index_gap.verify import load, verify


def ready(work,names):
    return [name for name in names if all((work/label/'results'/(name+suffix)).is_file()
            for label in ('original','candidate') for suffix in ('.json.gz','.pins'))]


def checkpoint(work,dest,names):
    archive=dest/'receipts'
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,'Private directory required')
    for label in ('original','candidate'):
        target=archive/label
        (target/'results').mkdir(mode=0o700,parents=True,exist_ok=True)
        save_once(target/'binary.sha256',(sha((work/label/'replay').read_bytes())+'\n').encode())
    with tempfile.TemporaryDirectory(dir=work) as scratch:
        temp=Path(scratch)/'verified'
        verify(work,temp,partial=True)
        report=json.loads((temp/'results.json').read_bytes())
        ensure(report['checked']==len(names),'Cohort changed during validation')
        for name in names:
            for label in ('original','candidate'):
                for suffix in ('.json.gz','.pins'):
                    path=Path(label)/'results'/(name+suffix)
                    save_once(archive/path,(work/path).read_bytes())
        for name,(job,_) in inputs().items():
            if name in names:
                for label in ('original','candidate'):
                    load(archive,name,job,label)
        snap=dest/('checkpoint-%02d'%len(names))
        snap.mkdir(exist_ok=True,mode=0o700)
        for f in ['proofs.json','scenarios.csv','results.json']:
            save_once(snap/f,(temp/f).read_bytes())
        paths=[snap/f for f in ['proofs.json','scenarios.csv','results.json']]
        for label in ('original','candidate'):
            paths.append(archive/label/'binary.sha256')
            for name in names:
                paths.extend(archive/label/'results'/(name+suffix) for suffix in ('.json.gz','.pins'))
        save_once(snap/'SHA256SUMS',''.join(sha(f.read_bytes())+'  '+str(f.relative_to(dest))+'\n'
                                             for f in paths).encode())


def run(work,dest,watch=False):
    jobs=inputs()
    last=[]
    start=time.monotonic()
    while True:
        names=ready(work,jobs)
        if names and names!=last:
            checkpoint(work,dest,names)
            print('Verified',len(names),'of',len(jobs),flush=True)
            last=names
            start=time.monotonic()
        if not watch or len(names)==len(jobs):
            return
        ensure(time.monotonic()-start<1900, 'No new replay for over 31 minutes')
        time.sleep(15)


if __name__=='__main__':
    os.umask(0o077)
    run(Path(sys.argv[1]).resolve(),DATA,'--watch' in sys.argv[2:])
