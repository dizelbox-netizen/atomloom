"""Validate guarded RV5 research versions only after a confirmed constant-correlation stop."""
from collections import Counter, defaultdict
from copy import deepcopy
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.extended import portfolio as base
from tools.lab_queue.compact_receipts.window_guard.expressions import candidate, replace
from tools.lab_queue.compact_receipts.window_guard.replay import (
    BINARY, DEST, LIMITS, ROOT, SANDBOX, ensure, save_once, sha, signature, wire)

HOME = DEST/'extended'
PROTOCOL = 'e1afd10f427d1c2e84ba590c23f9270d9bf3506ef4e104a6bee9de14e47239d9'
ORIGINAL = base.DATA/'remaining'/'receipts'
GROUP = ('9137','9143','9149','9179','9216','9220','9222','9230','9234','9277')
PAIRED = ('9143','9179','9277')


def corrected(name, entry):
    if name not in PAIRED:
        ensure(entry.count('corr(') == 1 and 'let(a,corr(rr,lag(loc*vr,1),34),' in entry,
               'Unsupported single correlation')
        return candidate(entry)
    a = 'corr(rr,vr,34)'
    b = 'corr(vr,lag(vr,1),21)'
    ensure(entry.count('corr(') == 2 and entry.count('lag(ready,') == 1 and
           entry.count('when(ready>0') == 1 and
           'rr-lag('+a+'*std(rr,34)/max(std(vr,34),0.000000001),1)' in entry and
           'let(b,'+b+',let(sa,lag(std(a,55),1),let(sb,lag(std(b,55),1),' in entry,
           'Unsupported regression')
    # Each factor is an exact integer between 0 and 33. Reuse the adjacent
    # changes for the lagged operand instead of computing another nested sum.
    masks = ('let(ch,sumw(when(vr!=lag(vr,1),1,0),20),'
             'let(oka,when(sumw(when(rr!=lag(rr,1),1,0),33)*'
             'sumw(when(vr!=lag(vr,1),1,0),33)>0,1,0),'
             'let(okb,when(ch*lag(ch,1)>0,1,0),')
    result = replace(entry,'let(a,',masks+'let(a,')+')))'
    result = replace(result,a,'when(oka>0,'+a+',0)')
    result = replace(result,b,'when(okb>0,'+b+',0)')
    result = replace(result,'let(ready,when(sa>',
                     'let(ready,when(sumw(lag(oka,1)*okb,56)==56 and sa>')
    # Equivalent extrema over the same finite columns. None of the
    # thresholds, history depth or 1,424 training samples may change.
    result = replace(result,'sa>0.000000001 and sb>0.000000001 and abs(za)<=3.5 and abs(zb)<=3.5',
                     'min(sa,sb)>0.000000001 and max(abs(za),abs(zb))<=3.5')
    result = replace(result,'bars.volume>0 and bars.low>0 and bars.close>0 and bars.open>0',
                     'min(min(bars.volume,bars.low),min(bars.close,bars.open))>0')
    lag = 12 if name=='9179' else 8
    result = replace(result,
        f'lag(ready,{lag})>0 and low(bars.volume,{lag+1})>0 and low(bars.low,{lag+1})>0 and ep>0 and bars.close>0',
        f'min(lag(ready,{lag}),min(low(min(bars.volume,bars.low),{lag+1}),min(ep,bars.close)))>0')
    if lag==12:
        import re
        # The clipped scores are consumed only as signs. The time comparison
        # uses integral minutes, including both ends of [630,900].
        for key in ('x','y'):
            ensure(len(re.findall(r'\b'+key+r'\b',result))==2 and 'when('+key+'>0,1,0)' in result,
                   'Unexpected use of clipped feature')
        result = replace(result,'let(x,bounded(za,-3,3),let(y,bounded(zb,-3,3),','let(x,za,let(y,zb,')
        result = replace(result,'lag(tod,12)>=630 and lag(tod,12)<=900','abs(lag(tod,12)-765)<=135')
    ensure(len(result) <= 4096 and result.count('(') == result.count(')'), 'Bad expression')
    return result


def inputs():
    ensure(sha((HOME/'PROTOCOL.md').read_bytes()) == PROTOCOL, 'Research protocol changed')
    jobs = base.jobs(base.DATA,True)
    group = tuple(n for n,(job,_) in jobs.items() if 'corr(' in job['Cases'][0]['Rules']['entryFormula'])
    ensure(group == GROUP, 'Changed cohort')
    for n in group:
        job, version = jobs[n]
        revised = deepcopy(job)
        rules = revised['Cases'][0]['Rules']
        rules['entryFormula'] = corrected(n,rules['entryFormula'])
        yield n,job,version,revised


def versions(work):
    from tools.lab_terminal.storage.stage import stage
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077, 'Private build required')
    tree = stage(work/'versions')
    source = Path(__file__).with_name('compile_extended.go.in')
    (tree/'versions.go').write_bytes(source.read_bytes())
    binary = work/'versions/check'
    env = dict(os.environ, GOENV='off', GOWORK='off', GOPROXY='off', GOAUTH='off',
               GOMAXPROCS='2', GOTOOLCHAIN='local', TT_OFFLINE='1')
    subprocess.run(['go','build','-p','2','-trimpath','-mod=readonly','-buildvcs=false',
                    '-o',str(binary),'versions.go'], cwd=tree, env=env, check=True)
    plans = []
    for n, job, version, revised in inputs():
        reference = deepcopy(revised)
        reference['Cases'][0]['Rules']['entryFormula'] = job['Cases'][0]['Rules']['entryFormula']
        ensure(reference==job, 'Changed exit or execution policy')
        plans.append(dict(Number=n,Version=version, Before=job['Cases'][0]['Rules'],
                          After=revised['Cases'][0]['Rules']))
    raw = subprocess.check_output([*SANDBOX,str(binary)],input=wire(plans),env=LIMITS,timeout=60)
    pins = json.loads(raw)
    ensure(tuple(p['Number'] for p in pins)==GROUP and len({p['Revised'] for p in pins})==10,
           'Missing or duplicate versions')
    base.dump(work/'versions.json',pins)


def read(folder, name, job):
    raw = gzip.decompress((folder/(name+'.json.gz')).read_bytes())
    ensure((folder/(name+'.pins')).read_bytes() == wire([signature(job),sha(raw)]) and
           json.loads(raw)['registry'] == base.REGISTRY, 'Unverified input or binary')
    (row,_), = base.CHECK['saved'](raw)
    ensure(row['Name']==name and not row['Result']['executionAuthorized'] and
           not row['Result']['validatedOOS'], 'Unexpected scope')
    return row


def incident(row):
    failures = []
    for cost in base.PROFIT:
        index = next(((i,d['scenarios'][cost]['formula'].get('reason',''))
                      for i,d in enumerate(row['Result']['days'])
                      if d['scenarios'][cost]['formula']['state'] not in ('COMPLETE','OPEN_POSITION')),None)
        failures.append(index)
    if not failures[0] or failures[0] != failures[1]:
        return None
    i, reason = failures[0]
    return i if reason.endswith('Undefined correlation in a constant window') else None


def collect(work, names):
    binary = work/'original/replay'
    store = work/'guard-extended'
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077 and
           store.resolve() == store and binary.resolve() == binary and sha(binary.read_bytes())==BINARY,
           'Expected private r807')
    store.mkdir(mode=0o700,exist_ok=True)
    for n,job,version,revised in inputs():
        if n not in names:
            continue
        old = read(ORIGINAL,n,job)
        ensure(version == old['Result']['strategyVersionSHA256'] and incident(old) is not None,
               'No confirmed incident')
        path = store/(n+'.json.gz')
        if not path.exists():
            ensure(sha(binary.read_bytes())==BINARY and shutil.disk_usage(work).free > 6<<30,
                   'Program or disk changed')
            print('Start',n,flush=True)
            proc = subprocess.run([*SANDBOX,str(binary)],input=wire(revised),capture_output=True,
                                  env=dict(LIMITS,GOMAXPROCS='2',GOMEMLIMIT='1200MiB'),timeout=3600)
            ensure(proc.returncode == 0, proc.stderr[:160].decode(errors='replace'))
            save_once(store/(n+'.pins'),wire([signature(revised),sha(proc.stdout)]))
            save_once(path,gzip.compress(proc.stdout,mtime=0))
        read(store,n,revised)
        print('Completed',n,flush=True)


def compare(store, out, names):
    from tools.lab_queue.compact_receipts.index_gap.verify import complete_length
    totals, tapes = Counter(), defaultdict(dict)
    books, rows, proofs = [], [], []
    for n,job,version,revised in inputs():
        if n not in names:
            continue
        old, new = read(ORIGINAL,n,job), read(store,n,revised)
        a, b = old['Result'], new['Result']
        pin, = (r for r in json.loads((HOME/'versions.json').read_bytes()) if r['Number']==n)
        ensure(pin['Original']==version and pin['Revised']==b['strategyVersionSHA256'],
               'Independent compiler version mismatch')
        idx = incident(old)
        ensure(idx is not None and idx > 0 and a['strategyVersionSHA256']==version
               and version != b['strategyVersionSHA256'], 'Not the intended comparison')
        _, _, before = base.check(ORIGINAL,n,job,version,totals,tapes)
        scenarios, book, after = base.check(store,n,revised,b['strategyVersionSHA256'],totals,tapes)
        rows.extend(scenarios)
        ensure(a['symbols']==b['symbols'] and all(
            complete_length(a['days'],s,'formula')==idx for s in base.PROFIT), 'Different original stop')
        day = a['days'][idx]['day']
        signals = [f for f in old['Fills'] if f['Arm']=='formula' and f['SourceMinute'][:10]<day]
        same = signals == [f for f in new['Fills'] if f['Arm']=='formula' and f['SourceMinute'][:10]<day]
        changes = [d['day'] for d,e in zip(a['days'][:idx],b['days'][:idx],strict=True) if d!=e]
        controls = {}
        for scenario in base.PROFIT:
            length = complete_length(a['days'],scenario,'unconditional')
            ensure(length >= idx and complete_length(b['days'],scenario,'unconditional') >= length,
                   'Lost original control sessions')
            dates = {d['day'] for d in a['days'][:length]}
            def control(row):
                return ([d['scenarios'][scenario]['unconditional'] for d in row['Result']['days'][:length]],
                        [f for f in row['Fills'] if f['Scenario']==scenario and f['Arm']=='unconditional'
                         and f['SourceMinute'][:10] in dates])
            ensure(control(old) == control(new), 'Control changed')
            controls[scenario] = length
        book.update(priorDays=idx, changedDays=len(changes), sameFormulaFills=same, passed=False)
        books.append(book)
        proofs.append(dict(number=n, day=day, original=before, revised=after, changed=changes,
                           priorFills=len(signals), sameFormulaFills=same, controlDays=controls))
    ensure(len(books)==len(names) and totals['fills']==totals['formulaFills']+totals['unconditionalFills'],
           'Missing portfolio or fill')
    for (day,ticker,pin),values in sorted(tapes.items()):
        tape = base.CHECK['observations'](base.CHECK['RAW'],day,ticker,pin)
        for at, pair in values.items():
            ensure((tape[at].opening,tape[at].volume)==pair, 'Minute mismatch')
    totals.update(sources=len(tapes),minutes=sum(map(len,tapes.values())))
    eligible = [b for b in books if b['changedDays']==0 and b['sameFormulaFills']]
    report = dict(checked=[b['number'] for b in books], protocol=PROTOCOL, checks=totals,
                  filters=base.summarize(eligible), executionAuthorized=False, validatedOOS=False)
    out.mkdir(mode=0o700)
    for key,items in [('scenarios',rows),('portfolios',books)]:
        base.writer(out/(key+'.csv'),items)
    base.dump(out/'proofs.json',proofs)
    base.dump(out/'results.json',report)
    print(base.wire(report).decode())


if __name__ == '__main__':
    os.umask(0o077)
    if __debug__ and len(sys.argv)==3 and sys.argv[1]=='versions':
        versions(Path(sys.argv[2]).resolve())
        sys.exit(0)
    ensure(__debug__ and len(sys.argv)>=4, 'Expected run WORK NUMBER ...')
    names = sys.argv[4:] if sys.argv[1]=='check' else sys.argv[3:]
    ensure(names and set(names)<=set(GROUP) and len(names)==len(set(names)), 'Study group only')
    if sys.argv[1]=='run':
        collect(Path(sys.argv[2]).resolve(),names)
    elif sys.argv[1]=='check':
        compare(Path(sys.argv[2]),Path(sys.argv[3]),names)
    else:
        raise SystemExit('Unknown operation')
