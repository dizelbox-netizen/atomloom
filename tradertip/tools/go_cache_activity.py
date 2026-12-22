"""Sample the macOS Go cache. Only aggregate sizes and process counts leave the observer."""
from collections import defaultdict
from datetime import datetime
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time
from zoneinfo import ZoneInfo

CACHE = Path.home()/'Library/Caches/go-build'
MSK = ZoneInfo('Europe/Moscow')


def sample():
    kib = int(subprocess.check_output(['/usr/bin/du', '-sk', CACHE]).split()[0])
    return dict(at=datetime.now(MSK).isoformat(timespec='seconds'), sharedKiB=kib,
                freeKiB=shutil.disk_usage('.').free//1024)


def processes():
    rows = subprocess.check_output(['/bin/ps', '-A', '-o', 'pid=,ppid=,ucomm='], text=True)
    tree = {}
    for row in rows.splitlines():
        fields = row.strip().split(None, 2)
        if len(fields)==3:
            pid, ppid, name = fields
            tree[pid] = ppid, name.strip()
    jobs = subprocess.check_output(['/bin/launchctl', 'list'], text=True)
    labels = {}
    for row in jobs.splitlines():
        parts = row.split()
        if len(parts)==3 and parts[0].isdigit():
            if re.fullmatch(r'(?:local\.atomloom\.studio|(?:org|ru|o3)\.tradertip\.[\w.-]+)', parts[-1]):
                labels[parts[0]] = parts[-1]
    for pid, (_, name) in tree.items():
        if name not in ('go', 'compile', 'link', 'vet'):
            continue
        node = pid
        for _ in range(16):
            if node in labels or node not in tree:
                break
            node = tree[node][0]
        yield pid, name, labels.get(node, 'other')


def observe(seconds):
    start = sample()
    seen, opened, writable = defaultdict(set), defaultdict(set), defaultdict(set)
    end = time.monotonic()+seconds
    while time.monotonic()<end:
        owners = {}
        for pid, name, group in processes():
            if name=='go':
                seen[group].add(pid)
            owners[pid] = group
        if owners:
            files = subprocess.run(['/usr/sbin/lsof', '-nP', '-p', ','.join(owners), '-Fpan'],
                                   stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=10)
            pid, mode = '', b''
            prefix = b'n'+bytes(CACHE)+b'/'
            for part in files.stdout.splitlines():
                if part.startswith(b'p'):
                    pid, mode = part[1:].decode('ascii'), b''
                elif part.startswith(b'a'):
                    mode = part
                elif pid in owners and part.startswith(prefix):
                    opened[owners[pid]].add(pid)
                    if mode in (b'aw', b'au'):
                        writable[owners[pid]].add(pid)
        time.sleep(.45)
    finish = sample()
    return dict(start=start, finish=finish, sharedDeltaKiB=finish['sharedKiB']-start['sharedKiB'],
                groups={g:dict(goProcesses=len(seen[g]), processesWithCacheOpen=len(opened[g]),
                               processesWithCacheWritable=len(writable[g]))
                        for g in sorted(set(seen)|set(opened))})


if __name__ == '__main__':
    seconds = int(sys.argv[1]) if len(sys.argv)>1 else 60
    if not 1<=seconds<=300 or CACHE.resolve()!=CACHE or not CACHE.is_dir():
        raise SystemExit('Expected local macOS Go cache and sample duration of 1–300 seconds')
    print(json.dumps(observe(seconds), indent=2))
