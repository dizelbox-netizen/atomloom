"""Sample newly created Go work directories without reading their contents."""
from collections import Counter, defaultdict
from pathlib import Path
import json
import os
import re
import subprocess
import sys
import tempfile
import time

sys.path.insert(0,str(Path(__file__).resolve().parent))
import go_cache_activity as activity

ROOT = Path(tempfile.gettempdir()).resolve()
BUILD = re.compile(r'go-build[0-9]+')
UNIT = re.compile(r'b[0-9]+')
OUTPUTS = {'importcfg','importcfg.link','embedcfg','_pkg_.a','_go_.o','vet.cfg','vet.out'}


def jobs():
    found = {}
    for d in ROOT.glob('go-build[0-9]*'):
        if not BUILD.fullmatch(d.name):
            continue
        try:
            s=d.lstat()
            if d.is_symlink() or not d.is_dir() or s.st_uid != os.getuid() or s.st_mode & 0o077:
                continue
            found[d]=(s.st_dev,s.st_ino)
        except FileNotFoundError:
            continue
    return found


def targets(folder):
    # Only sample Go's intermediate files and working directories. Ignore
    # hidden names, links, user sources and the executable under exe/.
    yield folder
    for entry in folder.iterdir():
        if not UNIT.fullmatch(entry.name) or entry.is_symlink() or not entry.is_dir():
            continue
        yield entry
        for p in entry.iterdir():
            if p.name in OUTPUTS and not p.is_symlink() and p.is_file():
                yield p


def users(paths):
    if not paths:
        return
    owners={pid:group for pid,_,group in activity.processes()}
    if not owners:
        return
    files=list(paths)[:1000]
    p=subprocess.run(['/usr/sbin/lsof','-nP','-a','-p',','.join(owners),'-Fpan','--',*files],
                     capture_output=True,text=True,timeout=10)
    pid,mode=None,None
    for part in p.stdout.splitlines():
        if part.startswith('p'):
            pid,mode=part[1:],None
        elif part.startswith('a'):
            mode=part[1:]
        elif part.startswith('n') and pid in owners and part[1:] in paths:
            yield paths[part[1:]],owners[pid],mode in ('w','u')


def sample(seconds):
    start=activity.sample()
    old=jobs()
    end=time.monotonic()+seconds
    seen=set()
    opened=defaultdict(set)
    writers=defaultdict(set)
    while time.monotonic()<end:
        paths={}
        for d,identity in jobs().items():
            if old.get(d)==identity:
                continue
            seen.add(identity)
            try:
                for p in targets(d):
                    paths[str(p)]=identity
            except FileNotFoundError:
                continue
        for identity,group,writable in users(paths):
            opened[identity].add(group)
            if writable:
                writers[identity].add(group)
        time.sleep(.35)
    remaining=set(jobs().values()) & seen
    counts=Counter()
    for identity in seen:
        groups=opened[identity]
        label='unknown' if not groups else next(iter(groups)) if len(groups)==1 else 'multiple'
        counts[label,'observed']+=1
        counts[label,'presentAtEnd']+=int(identity in remaining)
        counts[label,'openedWritable']+=int(bool(writers[identity]))
    finish=activity.sample()
    return dict(start=start,finish=finish,previous=len(old),observed=len(seen),presentAtEnd=len(remaining),
                groups={g:{k:counts[g,k] for k in ('observed','openedWritable','presentAtEnd')}
                        for g in sorted({g for g,k in counts})})


if __name__=='__main__':
    duration=int(sys.argv[1]) if len(sys.argv)>1 else 90
    if not 1<=duration<=300 or activity.CACHE.resolve()!=activity.CACHE or not activity.CACHE.is_dir():
        raise SystemExit('Expected macOS Go cache and duration from 1 to 300 seconds')
    print(json.dumps(sample(duration),indent=2))
