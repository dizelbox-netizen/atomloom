"""Measure shared reads on a private r807. Never install or replace an active worker."""
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
import gzip
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.extended import portfolio as base
from tools.lab_queue.compact_receipts.window_guard.expressions import replace
from tools.lab_terminal.storage.stage import stage

ensure, wire, sha = base.ensure, base.wire, base.sha
TEMPLATE = Path(__file__).resolve().parents[2]/'portfolio_family'
HOME = base.DATA.parent/'rv5-family-2026-12-20'
GROUP = ('9184','9289')
LIMITS = dict(base.LIMITS, GOMEMLIMIT='1900MiB', GOMAXPROCS='2')
PROTOCOL = 'c08fedb9359a58092aa44edd26e01f190ab666842335c9ce822e007d58b96257'


def request(count):
    jobs = base.jobs(base.DATA)
    first = jobs[GROUP[0]][0]['Request']
    ensure(sha((HOME/'PROTOCOL.md').read_bytes()) == PROTOCOL and
           all(jobs[n][0]['Request'] == first for n in GROUP)
           and first['Policy']['warmupByTicker'] and first['warmupSessions']==183
           and first['Policy']['historySessions']==180 and len(first['Days'])==511,
           'Changed protocol or study group')
    q = deepcopy(first)
    q['Days'] = q['Days'][:q['warmupSessions']+count]
    return dict(Request=q, Cases=[jobs[n][0]['Cases'][0] for n in GROUP])


def build(work):
    tree = stage(work/'family')
    pkg = tree/'internal/formulamarket'
    path = pkg/'minute_portfolio.go'
    header = 'func (q MinutePortfolioRequest) Replay(ctx context.Context) (MinutePortfolio, error) {'
    code = replace(path.read_text(), header, header + """
    return q.replayWithSessionLoader(ctx,loadMinuteSession)
}
func (q MinutePortfolioRequest) replayWithSessionLoader(ctx context.Context, readSession func(context.Context, string, *minuteTermsReader, MinutePolicy, MinutePortfolioDay, []string) ([]minuteTape, string)) (MinutePortfolio, error) {""")
    path.write_text(replace(code,'inputs, issue := loadMinuteSession(ctx,','inputs, issue := readSession(ctx,'))
    # Warm-up uses its own per-symbol reader. Only ordinary scored dates go
    # through the gate. Preserve the original offset for non-ticker plans.
    text = (TEMPLATE/'family.go.in').read_text()
    text = replace(text,' || q.Policy.WarmupByTicker ||',' ||')
    text = replace(text,'gate := &familyGate{', '''firstShared := 0
    if first.Policy.WarmupByTicker {
        firstShared = first.WarmupSessions
    }
    gate := &familyGate{''')
    text = replace(text,'ordinal: -1','ordinal: firstShared-1')
    text = replace(text,'next := 0','next := firstShared')
    (pkg/'minute_family.go').write_text(text)
    checks = (TEMPLATE/'family_test.go.in').read_text()
    for before,after in [
        ('len(job.Cases) != 4','len(job.Cases) != 2'),
        ('make([]MinutePortfolioRequest, 4)','make([]MinutePortfolioRequest, 2)'),
        ('len(out) != 4','len(out) != 2'),('len(r.Days) != 14','len(r.Days) != 2'),
        ('60*time.Second','750*time.Second'),
        ('func(q *MinutePortfolioRequest) { q.WarmupSessions-- },',
         'func(q *MinutePortfolioRequest) { q.Policy.WarmupByTicker=false },\n'
         'func(q *MinutePortfolioRequest) { q.WarmupSessions-- },')]:
        checks = replace(checks,before,after)
    (pkg/'minute_family_test.go').write_text(checks)
    for key in ('runner','batch'):
        (tree/(key+'.go')).write_bytes((TEMPLATE/(key+'.go.in')).read_bytes())
    env = dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOMAXPROCS='2',
               GOTOOLCHAIN='local',TT_OFFLINE='1')
    binary = work/'family/batch'
    gate = work/'family/race.test'
    subprocess.run(['gofmt','-w',path,pkg/'minute_family.go',pkg/'minute_family_test.go'],check=True)
    for command,sources,output in [(['build'],['runner.go','batch.go'],binary),
                                  (['test','-race','-c'],['./internal/formulamarket'],gate)]:
        subprocess.run(['go',*command,'-p','2','-trimpath','-mod=readonly','-buildvcs=false',
                        '-o',str(output),*sources],cwd=tree,env=env,check=True)
    print('Testing synchronization with race detector',flush=True)
    tests = subprocess.run([*base.SANDBOX,str(gate),'-test.run=^TestFamily(Barrier|Cancel|Plan)$',
                            '-test.timeout=800s','-test.v'],input=wire(request(2)),cwd=work,
                           capture_output=True,timeout=840,env=dict(LIMITS,GORACE='halt_on_error=1'))
    if tests.returncode:
        print(tests.stdout.decode(errors='replace')[-500:],tests.stderr.decode(errors='replace')[:400])
    ensure(tests.returncode == 0 and all(b'--- PASS: TestFamily'+x+b' ' in tests.stdout
           for x in (b'Barrier',b'Cancel',b'Plan')), 'Failed race checks')
    result = dict(batch=sha(binary.read_bytes()), race=sha(gate.read_bytes()), fixture=sha(wire(request(2))),
                  tests=['Barrier','Cancel','Plan'],passed=True)
    base.dump(work/'family/build.json',result)
    print(result,flush=True)


def trusted(work):
    evidence = json.loads((work/'family/build.json').read_bytes())
    serial, batch = work/'original/replay', work/'family/batch'
    ensure(evidence['passed'] and evidence['fixture']==sha(wire(request(2))) and
           serial.resolve()==serial and batch.resolve()==batch and
           sha(serial.read_bytes())==base.BINARY and sha(batch.read_bytes())==evidence['batch'],
           'Calculator or fixture changed')
    return serial, batch


def canonical():
    members = []
    for n in GROUP:
        src = base.DATA/'receipts'
        raw = gzip.decompress((src/(n+'.json.gz')).read_bytes())
        job,_ = base.jobs(base.DATA)[n]
        ensure((src/(n+'.pins')).read_bytes()==wire([sha(wire([base.BINARY,job])),sha(raw)]),
               'Original receipt changed')
        members.append(raw)
    return combine(members)


def combine(members):
    head = b'{"registry":"' + base.REGISTRY.encode() + b'","rows":['
    tail = b']}\n'
    ensure(len(members)==len(GROUP) and
           all(v.startswith(head) and v.endswith(tail) for v in members),'Unexpected response envelope')
    return head + b','.join(v[len(head):-len(tail)] for v in members) + tail


def describe(data, count):
    reports = []
    for row,digest in base.CHECK['saved'](data):
        result = row['Result']
        ensure(not result['executionAuthorized'] and not result['validatedOOS'] and
               len(result['days'])==count and len(result['symbols'])==15,'Unexpected scope')
        reports.append(dict(number=row['Name'], result=digest, withFills=row['SHA'],
                            fills=len(row['Fills']), formulaFills=sum(
                                f['Arm']=='formula' for f in row['Fills'])))
    ensure(tuple(x['number'] for x in reports)==GROUP, 'Wrong group')
    return reports


def timed(binary, q):
    raw = wire(q)
    proc = subprocess.run(['/usr/bin/time','-l',*base.SANDBOX,str(binary)],env=LIMITS,
                          input=raw,capture_output=True,timeout=2400)
    ensure(proc.returncode==0,proc.stderr[:180].decode(errors='replace'))
    wall, user, system = re.search(rb'([\d.]+) real\s+([\d.]+) user\s+([\d.]+) sys',proc.stderr).groups()
    rss = re.search(rb'(\d+)\s+maximum resident set size',proc.stderr)[1]
    return proc.stdout,dict(request=sha(raw), output=sha(proc.stdout), wall=float(wall),
                            user=float(user),system=float(system),rssBytes=int(rss))


def measure(work, mode, count, expected):
    serial, batch = trusted(work)
    q = request(count)
    jobs = [dict(Request=q['Request'], Cases=[case]) for case in q['Cases']]
    start = time.monotonic()
    if mode == 'parallel':
        with ThreadPoolExecutor(max_workers=2) as executor:
            results = list(executor.map(lambda job:timed(serial,job),jobs))
    elif mode == 'serial':
        results = [timed(serial,job) for job in jobs]
    else:
        ensure(mode=='batch','Unknown variant')
        results = [timed(batch,q)]
    elapsed = time.monotonic()-start
    raw = results[0][0] if mode=='batch' else combine([a for a,b in results])
    ensure(raw==expected if expected is not None else mode=='serial','Changed report or executions')
    info = dict(mode=mode, count=count, wall=elapsed, processes=[b for a,b in results],
                output=sha(raw), reports=describe(raw,count))
    print(mode, count, round(elapsed,2),info['output'],flush=True)
    return raw, info


def run(work, track):
    folder = work/'family'
    if track == 'history':
        raw, info = measure(work,'batch',328,canonical())
        measurements = [info]
    elif track == 'bench':
        raw,measurements = None,[]
        for mode in ['serial','parallel','batch','batch','parallel','serial']:
            raw, info = measure(work,mode,14,raw)
            measurements.append(info)
    else:
        raise ValueError('No such trial')
    base.save_once(folder/(track+'.json.gz'),gzip.compress(raw,mtime=0))
    base.save_once(folder/(track+'.json'),wire(dict(protocol=PROTOCOL, results=measurements,
                                                    limits=LIMITS, serial=base.BINARY)))


if __name__ == '__main__':
    os.umask(0o077)
    work = Path(sys.argv[2]).resolve()
    ensure(__debug__ and not work.is_relative_to(base.ROOT) and not work.stat().st_mode & 0o077,
           'Private temporary directory required')
    if sys.argv[1]=='build':
        build(work)
    elif sys.argv[1] in ('history','bench'):
        run(work,sys.argv[1])
    else:
        raise SystemExit('Unknown operation')
