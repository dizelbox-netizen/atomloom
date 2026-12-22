"""Read the macOS CPU clocks of this checkout's Laboratory, without command arguments."""
from collections import Counter
import os
from pathlib import Path
import re
import subprocess
import sys
import time


def cpu_seconds(value):
    parts = value.split(':')
    if len(parts) not in (2, 3):
        raise ValueError('invalid process clock')
    return float(parts[-1]) + 60 * int(parts[-2]) + (3600 * int(parts[0]) if len(parts) == 3 else 0)


def parse_clocks(raw):
    # LC_ALL=C fixes lstart to five columns. PID alone does not identify a process after a restart.
    clocks = {}
    for line in raw.splitlines():
        fields = line.split(None, 8)
        if len(fields) == 9 and fields[0].isdigit() and fields[1].isdigit():
            pid, parent = map(int, fields[:2])
            clocks[pid] = (parent, tuple(fields[2:7]), cpu_seconds(fields[7]), fields[8].strip())
    return clocks


def classify(clocks, paths, lab):
    roots = set()
    groups = {}
    workers = lab / 'backtest-protocols/workers'
    release = lab.parents[1] / 'data'
    for pid, path in paths.items():
        if (pid in clocks and release in path.parents and path.parent.name == 'dashboard-release'
                and re.fullmatch(r'tradertip-r[0-9]+', path.name)):
            groups[pid] = 'dashboard'
            roots.add(pid)
    for pid, (parent, start, seconds, name) in clocks.items():
        if parent not in roots:
            continue
        path = paths.get(pid)
        if name == 'sqlite3':
            groups[pid] = 'sqlite'
        elif (path and path.parent == workers
              and re.fullmatch(r'[0-9a-f]{64}-[0-9a-f]{64}\.host', path.name)):
            groups[pid] = 'labHost'
    # Several releases can coexist in one checkout. Do not attribute a second
    # release or its SQLite children to the running calculation.
    owners = {clocks[p][0] for p in groups if groups[p] == 'labHost'}
    return {(pid, clocks[pid][1], clocks[pid][0], label): clocks[pid][2]
            for pid, label in groups.items()
            if (pid if label == 'dashboard' else clocks[pid][0]) in owners}


def sample(lab):
    if sys.platform != 'darwin':
        return None
    def ps(*args):
        return subprocess.check_output(['/bin/ps', *args], env={'LC_ALL': 'C', 'PATH': '/bin:/usr/bin'},
                                       timeout=4, text=True, errors='replace', stderr=subprocess.DEVNULL)
    try:
        t = time.monotonic()
        clocks = parse_clocks(ps('-U', str(os.getuid()), '-o', 'pid=,ppid=,lstart=,time=,ucomm='))
        stamp = (t + time.monotonic()) / 2
        roots = {p for p, (_, _, _, n) in clocks.items() if n.startswith('tradertip-r')}
        candidates = roots | {p for p, (pp, _, _, n) in clocks.items()
                              if pp in roots and re.fullmatch('[a-f0-9]{15,64}', n)}
        if not roots:
            return None
        paths = {}
        for line in ps('-ww', '-p', ','.join(map(str, candidates)), '-o', 'pid=,comm=').splitlines():
            pid, name = line.strip().split(None, 1)
            paths[int(pid)] = Path(name.strip())
        return stamp, classify(clocks, paths, lab)
    except (OSError, subprocess.SubprocessError, ValueError):
        return None


def usage(first, last, cores):
    if not first or not last or last[0] <= first[0] or not cores:
        return {'available': False}
    elapsed = last[0] - first[0]
    a, b = first[1], last[1]
    same = {k for k in a.keys() & b.keys() if b[k] >= a[k]}
    if not any(k[-1] == 'dashboard' for k in same) or not any(k[-1] == 'labHost' for k in same):
        return {'available': False}
    values = Counter()
    for k in same:
        values[k[-1]] += (b[k] - a[k]) / elapsed
    return dict(available=True, seconds=round(elapsed, 3), logicalCores=cores,
                averageCores={k: round(v, 3) for k, v in sorted(values.items())},
                measuredCapacityPct=round(100 * sum(values.values()) / cores, 2),
                matchedHosts=sum(k[-1] == 'labHost' for k in same),
                changedProcesses=len(a.keys() | b.keys()) - len(same),
                persistentProcessesOnly=True)
