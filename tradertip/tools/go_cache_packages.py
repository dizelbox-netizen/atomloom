"""Summarize Go cache storage using archive headers and package identifiers only."""
from collections import Counter, defaultdict
from datetime import datetime
import json
import os
from pathlib import Path
import re
import stat
from struct import unpack
from zoneinfo import ZoneInfo

CACHE=Path.home()/'Library/Caches/go-build'
MSK=ZoneInfo('Europe/Moscow')
MAGIC=b'\0go120ld'
PROJECTS=('tradertip','atomloom')


def project(name):
    # Match exact module or path components. Exclude type, file and generic names.
    if not re.fullmatch(rb'[a-zA-Z0-9_./%-]+',name):
        return ''
    for part in name.lower().split(b'/'):
        for label in PROJECTS:
            if part==label.encode('ascii'):
                return label
    return ''


def identify(fd,size,package_counts=None):
    def read(at,n):
        if n<0 or at<0 or n>65536 or at+n>size:
            raise ValueError()
        b=os.pread(fd,n,at)
        if len(b)!=n:
            raise ValueError()
        return b
    if size<68 or read(0,8)!=b'!<arch>\n':
        return 'nonArchive'
    at=8
    for _ in range(4):
        header=read(at,60)
        if header[58:]!=b'\x60\n':
            return 'unknownHeader'
        length=int(header[48:58])
        at+=60
        if length<0 or at+length>size:
            raise ValueError()
        if header[:16].rstrip()==b'_go_.o':
            break
        at+=length+length%2
    else:
        return 'unknownArchive'
    tag=read(at,min(length,512))
    prefix=tag.find(b'\n!\n'+MAGIC)
    if not tag.startswith(b'go object ') or prefix<0:
        return 'unknownObject'
    start=at+prefix+3
    flags,*offsets=unpack('<20I',read(start+16,80))
    if offsets!=sorted(offsets) or offsets[-1]>at+length-start or offsets[0]<96:
        raise ValueError()
    if flags&16:
        return 'standard'
    def ident(ref):
        n,pos=unpack('<2I',ref)
        if pos<96 or pos+n>offsets[0] or n>300:
            return b''
        return read(start+pos,n)
    def names(block,stride,limit):
        lo,hi=offsets[block:block+2]
        if (hi-lo)%stride:
            raise ValueError()
        b=read(start+lo,min(hi-lo,limit*stride))
        for index in range(0,len(b),stride):
            yield ident(b[index:index+8])
    own=set()
    prefixes=set()
    for sym in names(3,21,24):
        # Only use the package prefix before the symbol name.
        end=sym.find(b'.',sym.rfind(b'/')+1)
        if end<=0:
            continue
        key=project(sym[:end])
        if key:
            own.add(key)
            prefixes.add(sym[:end])
    if len(own)==len(prefixes)==1:
        key=own.pop()
        if package_counts is not None:
            package_counts[key][prefixes.pop()]+=1
        return 'defined_'+key
    imported={project(n) for n in names(0,16,256)}-{''}
    if len(imported)==1:
        return 'imports_'+imported.pop()
    return 'otherArchive'


def survey():
    if CACHE.resolve()!=CACHE or not CACHE.is_dir():
        raise ValueError('expected shared cache')
    since=datetime.now(MSK)
    groups=defaultdict(Counter)
    counts=defaultdict(Counter)
    def add(s,kind):
        if s.st_birthtime>since.timestamp():
            return
        c=groups[kind]
        c['files']+=1
        c['bytes']+=s.st_blocks*512
        if since.timestamp()-s.st_birthtime<=3600:
            c['lastHourBytes']+=s.st_blocks*512
    for shard in CACHE.iterdir():
        if not re.fullmatch('[a-f0-9]{2}',shard.name) or shard.is_symlink() or not shard.is_dir():
            continue
        for p in shard.iterdir():
            if not re.fullmatch('[a-f0-9]{64}-[ad]',p.name):
                continue
            try:
                s=p.lstat()
                if stat.S_ISDIR(s.st_mode):
                    for item in p.iterdir():
                        if item.name.startswith('.'):
                            continue
                        t=item.lstat()
                        if stat.S_ISREG(t.st_mode):
                            k=next((x for x in PROJECTS if x in item.name.lower()),'other')
                            add(t,'exe_'+k if t.st_mode&0o111 else 'otherFile')
                elif stat.S_ISREG(s.st_mode):
                    if p.name.endswith('-a'):
                        add(s,'index')
                    elif s.st_uid==os.getuid() and s.st_nlink==1 and s.st_size>=65536:
                        fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK)
                        try:
                            info=os.fstat(fd)
                            if info.st_ino!=s.st_ino or info.st_dev!=s.st_dev or not stat.S_ISREG(info.st_mode):
                                continue
                            try:
                                if s.st_birthtime>since.timestamp():
                                    continue
                                label=identify(fd,s.st_size,counts)
                            except ValueError:
                                label='notClassified'
                            add(s,label)
                        finally:
                            os.close(fd)
                    else:
                        add(s,'smallOrSkipped')
            except FileNotFoundError:
                continue
    distribution={k:dict(packages=len(c),archives=sum(c.values()),largestCount=max(c.values()),
                         multiple=sum(n>1 for n in c.values()),tenOrMore=sum(n>=10 for n in c.values()))
                  for k,c in counts.items()}
    return dict(at=since.isoformat(timespec='seconds'),groups=dict(groups),definitionCounts=distribution)


if __name__=='__main__':
    print(json.dumps(survey(),indent=2,sort_keys=True))
