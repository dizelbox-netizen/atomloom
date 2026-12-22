"""Explain changes before the original R² failure on strategy 3952. Offline only."""
from collections import Counter, defaultdict
from copy import deepcopy
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard.history import (
    BINARY, CHECK, FOLDER, FORMULAS, LIMITS, PROFIT, ROOT, SANDBOX, SIDES,
    dump, ensure, jobs, save_once, sha, signature, tests, verify_arm, wire)
from tools.lab_queue.compact_receipts.window_guard.verify import audit, same_control, equivalent
from tools.lab_queue.compact_receipts.window_guard.expressions import replace

NUMBER = '3952'
DATES = ('2026-07-20', '2026-07-24')


def trials():
    job, version, original, idx = jobs()[NUMBER]
    prefix = deepcopy(job)
    prefix['Cases'] = tests()[NUMBER]['baseline']['Cases']
    q = prefix['Request']
    size = q['warmupSessions']
    ensure(idx == 42 and size == 47, 'Original period changed')
    q['Days'] = q['Days'][:idx + size]
    yield NUMBER, prefix
    entry = job['Cases'][0]['Rules']['entryFormula']
    train, current = 'lag(okinput,4)>0 and ', 'okinput>0 and tod>=630'
    expressions = {
        'original': prefix['Cases'][0]['Rules']['entryFormula'],
        'value': replace(replace(entry, train, ''), current, 'tod>=630'),
        'current': replace(entry, train, ''),
        'training': replace(entry, current, 'tod>=630'),
        'both': entry,
        'float': replace(entry, 'sumw(when(lc!=lag(lc,1),1,0),20)>0', 'std(lc,21)>0')
    }
    for key in ('value','current','training','float','both'):
        supplement = deepcopy(prefix)
        supplement['Cases'][0]['Rules']['entryFormula'] = expressions[key]
        yield 'prefix-' + key, supplement
    for day in DATES:
        i = [d['day'] for d in original['days'][:idx]].index(day)
        ensure(i > 0 and all(not a['formula']['residualShares']
                              for a in original['days'][i-1]['scenarios'].values()), 'Initial position')
        for key, formula in expressions.items():
            sample = deepcopy(prefix)
            sample['Request']['Days'] = q['Days'][i:i+size+1]
            sample['Cases'][0]['Rules']['entryFormula'] = formula
            yield day + '-' + key, sample


def collect(work):
    binary = work/'original/replay'
    folder = work/'changes'
    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077
           and folder.resolve() == folder and binary.resolve() == binary, 'Private build required')
    folder.mkdir(mode=0o700, exist_ok=True)
    for name, job in trials():
        path = folder/(name+'.json.gz')
        if path.exists():
            read(path, job)
            continue
        ensure(sha(binary.read_bytes()) == BINARY, 'Wrong r807')
        proc = subprocess.run([*SANDBOX, str(binary)], input=wire(job), env=LIMITS,
                              capture_output=True, timeout=1800)
        ensure(proc.returncode == 0, name + ' failed ' + proc.stderr[:130].decode(errors='replace'))
        obj = dict(input=signature(job), output=proc.stdout.decode(), digest=sha(proc.stdout))
        save_once(path, gzip.compress(wire(obj), mtime=0))
        read(path, job)
        print(name, flush=True)


def read(path, job):
    obj = json.loads(gzip.decompress(path.read_bytes()))
    raw = obj['output'].encode()
    ensure(obj['input'] == signature(job) and sha(raw) == obj['digest']
           and json.loads(raw)['registry'] == FORMULAS, 'Receipt mismatch')
    (row, digest), = CHECK['saved'](raw)
    r = row['Result']
    ensure(row['Name'] == NUMBER and not r['executionAuthorized'] and not r['validatedOOS']
           and r['capitalRub'] == 1000000 and len(r['symbols']) == 15, 'Portfolio mismatch')
    return row, dict(input=obj['input'], output=obj['digest'], receipt=digest, fills=row['SHA'],
                     version=r['strategyVersionSHA256'])


def trace(work):
    from tools.lab_terminal.storage.stage import stage
    from datetime import datetime, timezone, timedelta
    from struct import pack, unpack
    import math
    def iso(epoch):
        return datetime.fromtimestamp(int(epoch), timezone(timedelta(hours=3))).isoformat()

    ensure(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077,
           'Private build required')
    import tempfile
    tree = stage(Path(tempfile.mkdtemp(dir=work))/'flat-trace')
    evaluator = tree/'internal/strategyformula/evaluator.go'
    anchor = 'result.Number = statistic(op, x, times, param)'
    extra = """
        if op == "r_squared" && size == 21 && slices.Min(x) == slices.Max(x) {
            println("flat", f.input.Ticker, f.input.At.Unix(), offset,
                reference[0].EventAt.Unix(), reference[len(reference)-1].EventAt.Unix(),
                math.Float64bits(x[0]), math.Float64bits(avg(x)), math.Float64bits(cov(x,x)),
                math.Float64bits(result.Number))
        }"""
    evaluator.write_text(replace(evaluator.read_text(), anchor, anchor + extra))
    for name in ['runner', 'serial']:
        src = Path(__file__).resolve().parents[2]/'portfolio_family'/(name+'.go.in')
        (tree/(name+'.go')).write_bytes(src.read_bytes())
    binary = tree.parent/'trace'
    env = dict(os.environ, GOENV='off', GOWORK='off', GOPROXY='off', GOAUTH='off',
               GOMAXPROCS='2', GOTOOLCHAIN='local', TT_OFFLINE='1')
    subprocess.run(['go','build','-p','1','-trimpath','-mod=readonly','-buildvcs=false',
                    '-o',str(binary),'runner.go','serial.go'], cwd=tree, env=env, check=True)
    for name, job in trials():
        if not name.endswith('-original'):
            continue
        path = work/'changes'/(name+'.json.gz')
        _, proof = read(path, job)
        proc = subprocess.run([*SANDBOX, str(binary)], input=wire(job), env=LIMITS,
                              capture_output=True, timeout=300, check=True)
        registry = json.loads(proc.stdout)['registry'].encode()
        ensure(len(registry) == 64 and proc.stdout.count(registry) == 1 and
               sha(proc.stdout.replace(registry, FORMULAS.encode())) == proof['output'],
               'Instrumented result differs')
        observations = {}
        for line in proc.stderr.decode().splitlines():
            if not line.startswith('flat '):
                continue
            _, ticker, at, offset, start, end, *bits = line.split()
            x, mean, var, r2 = [unpack('>d', pack('>Q', int(v)))[0] for v in bits]
            avg = 0.0
            for _ in range(21):
                avg += x
            avg /= 21
            cov = 0.0
            for _ in range(21):
                cov += (x-avg)*(x-avg)
            ensure(int(start) < int(end) <= int(at) and iso(at)[:10] == name[:10] and mean == avg
                   and mean != x and var == cov > 0 and math.isfinite(r2), 'Unexpected constant series')
            key = (ticker, start, end)
            observation = dict(ticker=ticker, first=iso(start), last=iso(end),
                               seen=iso(at), offset=int(offset), ulps=abs(int(bits[1])-int(bits[0])),
                               varianceSum=var, rSquared=r2, bits=bits)
            observations.setdefault(key, observation)
        print(name, len(observations), Counter(t for t, _, _ in observations))
        dump(work/'changes'/(name+'.trace.json'), dict(proof=proof, registry=registry.decode(), windows=[
            observations[k] for k in sorted(observations)]))


def compare(folder, out):
    from struct import pack, unpack
    from math import isfinite
    from tools.lab_queue.compact_receipts.extended.portfolio import income
    task, version, original, idx = jobs()[NUMBER]
    full, full_proof = read(FOLDER/'receipts'/f'{NUMBER}.json.gz', task)
    ensure(full_proof['version'] == version, 'Research version mismatch')
    records, proofs, prefixes = {}, {}, {}
    reset_controls = []
    checks, tapes = Counter(), defaultdict(dict)
    entries, windows = [], {}
    for name, job in trials():
        row, proofs[name] = read(folder/(name+'.json.gz'), job)
        r = row['Result']
        q = job['Request']
        if name == NUMBER or name.startswith('prefix-'):
            variant = 'original' if name == NUMBER else name.split('-')[1]
            prefixes[variant] = row
            prefix = prefixes['original']
            if variant == 'original':
                ensure(r['days'] == original['days'][:idx]
                       and proofs[name]['version'] == original['strategyVersionSHA256'],
                       'Did not reproduce original history')
            if variant == 'both':
                ensure(r['days'] == full['Result']['days'][:idx]
                       and proofs[name]['version'] == version and row['Fills'] == [
                           f for f in full['Fills'] if f['SourceMinute'][:10] <= r['days'][-1]['day']],
                       'Long replay changed on truncation')
            if variant in ('value', 'float'):
                ensure(equivalent(prefix, row), 'Numeric control no longer reproduces original')
            ensure(len(r['days']) == idx and all(
                a['day'] == b['day'] and all(a['scenarios'][s]['unconditional'] ==
                  b['scenarios'][s]['unconditional'] for s in PROFIT) and (a == b or a['day'] in DATES)
                for a,b in zip(prefix['Result']['days'],r['days'],strict=True))
                and [f for f in row['Fills'] if f['Arm']=='unconditional'] ==
                    [f for f in prefix['Fills'] if f['Arm']=='unconditional'], 'Different prefix control')
            income(r, q)
            for scenario in PROFIT:
                for side in SIDES:
                    ensure(verify_arm(row,scenario,side,checks,tapes)['complete'], 'Short prefix')
            inventory = {d['day']: d['candles'] for d in q['Days'][q['warmupSessions']:]}
            ensure(all(f['DataSHA256'] == inventory[f['SourceMinute'][:10]][f['Ticker']]
                       for f in row['Fills']), 'Unexpected prefix source')
            continue
        day, variant = name[:10], name[11:]
        records[day,variant] = row
        session = audit(row, q, checks, tapes)
        ensure(session['day'] == day, 'Wrong day')
        ref = records[day,'original']
        same_control(ref, row)
        long = prefixes[variant]
        witness, = (d for d in long['Result']['days'] if d['day'] == day)
        ensure(r['strategyVersionSHA256'] == long['Result']['strategyVersionSHA256'], 'Different versions')
        for scenario in PROFIT:
            for side in SIDES:
                a, b = [[f for f in z['Fills'] if f['SourceMinute'][:10]==day
                         and f['Scenario']==scenario and f['Arm']==side] for z in (long,row)]
                if a == b and session['scenarios'][scenario][side] == witness['scenarios'][scenario][side]:
                    continue
                ensure(day == DATES[1] and side == 'unconditional' and scenario == 'double-cost-delay'
                       and a[0]['Ticker'] == b[0]['Ticker'] == 'LKOH' and
                       (a[0]['Shares'],b[0]['Shares']) == (190,205), 'Unexpected reset effect')
                reset_controls.append(variant)
        if variant == 'original':
            t = json.loads((folder/(name+'.trace.json')).read_text())
            ensure(t['proof'] == proofs[name] and
                   t['registry'] == 'bdca3f37e149a8bcc5276858f980a640ed20a5cdb0fb9459ee51c47e492835d8',
                   'Trace mismatch')
            flat = {}
            for item in t['windows']:
                x, mean, var, r2 = [unpack('>d',pack('>Q',int(v)))[0] for v in item['bits']]
                avg = 0.0
                for _ in range(21):
                    avg += x
                avg /= 21
                squared = 0.0
                for _ in range(21):
                    squared += (x-avg)*(x-avg)
                ensure(mean == avg != x and squared == var == item['varianceSum'] > 0
                       and isfinite(r2) and r2 == item['rSquared']
                       and item['first'] < item['last'] < item['seen'] and item['seen'][:10] == day
                       and item['offset'] > 0 and item['ulps'] == abs(int(item['bits'][1])-int(item['bits'][0])),
                       'Failed to reproduce rounding')
                key = item['ticker'],item['first'],item['last']
                ensure(key not in flat, 'Duplicate window')
                flat[key] = item['bits']
            ensure(Counter(k[0] for k in flat) == {'OZON':42, 'VTBR':48, 'SBER':21}
                   and (not windows or windows == flat), 'Different constant windows')
            windows = flat
        for scenario in PROFIT:
            order, = [f for f in row['Fills'] if f['Entry'] and f['Arm']=='formula'
                      and f['Scenario']==scenario]
            entries.append(dict(day=day, variant=variant, scenario=scenario, ticker=order['Ticker'],
                                minute=order['SourceMinute'][11:16], shares=order['Shares'],
                                netRub=session['scenarios'][scenario]['formula']['netRub']))
    ensure([a['day'] for a,b in zip(prefix['Result']['days'],full['Result']['days'][:idx],strict=True)
            if a != b] == list(DATES), 'Other day changed')
    for day in DATES:
        old, new = records[day,'original'], records[day,'both']
        ensure(not equivalent(old, new) and all(equivalent(old, records[day,k]) for k in ['value','float'])
               and equivalent(new,records[day,'current' if day==DATES[0] else 'training']),
               'Unexplained difference')
    ensure(equivalent(records[DATES[1],'original'],records[DATES[1],'current']), 'Current gate changed July 24')
    ensure(len(reset_controls) == len(prefixes) == 6, 'Incomplete reset comparison')
    for (day, ticker, pin), obs in sorted(tapes.items()):
        source = CHECK['observations'](CHECK['RAW'], day, ticker, pin)
        for at,candle in obs.items():
            ensure((source[at].opening, source[at].volume) == candle, 'Minute mismatch')
    checks.update(sources=len(tapes), minutes=sum(map(len,tapes.values())))
    out.mkdir(mode=0o700)
    CHECK['write'](out, 'entries.csv', entries)
    dump(out/'proofs.json',dict(reference=full_proof, samples=proofs))
    summary=dict(sessions=idx, prefixes=len(prefixes), changed=DATES, isolated=len(entries)//2,
                 resetControls=reset_controls, checks=checks, flat=len(windows),
                 executionAuthorized=False, validatedOOS=False)
    dump(out/'results.json',summary)
    print(summary)


if __name__ == '__main__':
    os.umask(0o077)
    ensure(__debug__, 'Enable checks')
    if sys.argv[1] == 'run':
        collect(Path(sys.argv[2]).resolve())
    elif sys.argv[1] == 'trace':
        trace(Path(sys.argv[2]).resolve())
    elif sys.argv[1] == 'check':
        compare(Path(sys.argv[2]), Path(sys.argv[3]))
    else:
        raise SystemExit('Expected run WORK, trace WORK or check RECEIPTS OUT')
