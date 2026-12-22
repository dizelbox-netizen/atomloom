"""Offline replay of the 14 bounded ticker rows, plus a separate PLZL history check."""
from contextlib import closing
from decimal import Decimal
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.formula_search.chart_storage import chart_bytes
from tools.lab_queue.compact_receipts.extended import portfolio
from tools.lab_queue.compact_receipts.recent_portfolio import DATA, FIELDS
from tools.lab_queue.compact_receipts.screen import ROOT, PROFIT, REGISTRY, readonly, sha, ensure, wire, dump, arm
from tools.lab_terminal.storage.stage import stage

PROTOCOL = '1fef0fb1ee9c3678302c53d33c6692cc08d8cecf026da6bba65b883dd37d5930'
QUERY = """SELECT r.rowid,r.trial,r.idea,r.version,r.ticker,r.sha256,r.receipt,p.id,p.sha256,p.document,
           t.data_sha256,i.sha256,i.document,c.sha256,c.chart FROM factory_minute_screen r
           JOIN trial t ON t.id=r.trial AND t.result_sha256=r.sha256
           JOIN specification p ON p.id=t.specification JOIN specification i ON i.id=r.idea
           JOIN factory_minute_chart c ON c.trial=r.trial AND c.result_sha256=r.sha256
           WHERE r.rowid BETWEEN 69732 AND 69746 AND r.ticker<>'' ORDER BY r.rowid"""


def prepare(folder):
    tree = stage(folder/'r807')
    with (tree/'recent_stock.go').open('xb') as f:
        f.write(Path(__file__).with_name('recent_stock.go.in').read_bytes())
    binary = folder/'run'
    env = dict(os.environ,GOENV='off',GOWORK='off',GOAUTH='off',GOPROXY='off',GOMAXPROCS='2',
               GOTOOLCHAIN='local',TT_OFFLINE='1')
    subprocess.run(['go','build','-trimpath','-p','2','-mod=readonly','-buildvcs=false','-o',
                    str(binary),'recent_stock.go'],cwd=tree,env=env,check=True,timeout=240)
    return binary


def inputs():
    cards = json.loads((DATA/'current.json').read_bytes())
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        jobs = {}
        for pos,trial,idea,version,ticker,pin,raw,key,docpin,doc,daypin,rulepin,rules,cp,packed in db.execute(QUERY):
            ensure(sha(doc)==docpin and sha(raw)==pin and sha(rules)==rulepin,'ledger checksum')
            spec,report,card = map(json.loads,(doc,raw,rules))
            policy = spec['policy']
            days,history = policy['days'],policy.get('warmupDays',[])
            ensure(spec['id']==key and spec['ticker']==report['ticker']==ticker and
                   spec['ideaID']==report['ideaID']==idea and report['trialID']==trial and
                   card['strategyVersionSHA256']==spec['strategyVersionSHA256']==version==report['strategyVersionSHA256']
                   and report['protocolSHA256']==docpin and policy['dataKind']=='PREVIOUSLY_VIEWED_HISTORY'
                   and all(obj[k] is False for obj in (spec,report,policy) for k in ('executionAuthorized','validatedOOS')),
                   'different research scope')
            inventory = spec['inventory']
            ensure(history+days==sorted(set(history+days)) and days[-1]<='2026-12-02'
                   and [d['day'] for d in inventory]==history+days and [d['day'] for d in report['days']]==days
                   and sha(json.dumps(inventory,separators=(',',':'),ensure_ascii=False).encode())==daypin,
                   'calendar or input hash')
            q = dict(Ticker=ticker,ArchiveRoot=str(ROOT/'ai_strategy_data/raw'),
                     TermsRoot=str(ROOT/'data/archive/lab-minute-panel/terms'),warmupSessions=len(history),
                     Policy=policy['execution'],Days=inventory,Rules={k:card[k] for k in FIELDS})
            # The registered identity follows the embedded MinuteScreen object.
            suffix = b',"trialID":'
            ensure(raw.count(suffix)==1,'unknown receipt layout')
            result = raw[:raw.index(suffix)]+b'}'
            chart = chart_bytes(db,packed,cp)
            jobs[pos] = (cards[idea][0],q,result,chart,pin)
    ensure(sorted(jobs)==[n for n in range(69732,69747) if n!=69745],'missing scope')
    return jobs


def extended(q):
    (job,version) = portfolio.jobs(portfolio.DATA,True)['9137']
    base = job['Request']
    ensure(base['warmupSessions']==185 and q['warmupSessions']==114 and q['Ticker']=='PLZL'
           and q['Rules']==job['Cases'][0]['Rules'] and q['Policy']['allowShort'] is True,
           'PLZL scope')
    allowed = {'historySessions','noTradesSHA256','splitBasisSHA256','warmupByTicker'}
    policy = dict(q['Policy'],**{k:base['Policy'][k] for k in allowed})
    ensure(policy==dict(base['Policy'],allowShort=True),'non-calendar policy change')
    days = [dict(day=r['day'],dataSHA256=r['candles']['PLZL'],termsSHA256=r['termsSHA256']) for r in base['Days']]
    ensure(days[71:]==q['Days'] and len(days)==513,'different 442 input dates or pins')
    return dict(q,Policy=policy,Days=days,warmupSessions=185),version


def simulate(binary,pin,request):
    ensure(sha(binary.read_bytes())==pin and shutil.disk_usage(binary.parent).free>6<<30,'binary or disk')
    run = subprocess.run([*portfolio.SANDBOX,str(binary)],input=wire(request),capture_output=True,
                         timeout=1800,env=portfolio.LIMITS)
    ensure(run.returncode==0,'offline r807 exit '+str(run.returncode))
    raw,chart = run.stdout.split(b'\n')[:-1]
    report = json.loads(raw,parse_float=Decimal)
    plots = json.loads(chart)
    days = [x['day'] for x in request['Days'][request['warmupSessions']:]]
    ensure(not report['executionAuthorized'] and not report['validatedOOS'] and
           request['Ticker']==report['ticker']==plots['ticker'] and [x['day'] for x in report['days']]==days
           and [x['day'] for x in plots['days']]==days,'scope mismatch')
    return raw,chart,report


def score(report,original=None):
    summary = {}
    for mode in PROFIT:
        flags = []
        for d in report['days']:
            f = d['scenarios'][mode]['formula']
            flags.append(f['state'] in ('COMPLETE','OPEN_POSITION') and f.get('netRub') is not None and
                         (not f.get('residualShares') or f.get('markedNetRub') is not None))
        s = arm(report,mode)
        ensure(bool(s)==all(flags),'differing completeness')
        row = dict(missing=len(flags)-sum(flags),scores=s)
        if original:
            old = original['days']
            prior = [i for i,x in enumerate(old) if x['scenarios'][mode]['formula']['state'] in ('COMPLETE','OPEN_POSITION')]
            ensure(len(prior)==207,'different original coverage')
            row['prior'] = len(prior)
            row['changed'] = [old[i]['day'] for i in prior if old[i]['scenarios'][mode]!=report['days'][i]['scenarios'][mode]]
            row['changedFormula'] = sum(old[i]['scenarios'][mode]['formula']!=report['days'][i]['scenarios'][mode]['formula'] for i in prior)
        summary[mode] = row
    return summary


def replay(binary):
    pin = sha(binary.read_bytes())
    rows = []
    jobs = inputs()
    for pos,(n,q,expected,source,signature) in jobs.items():
        raw,chart,report = simulate(binary,pin,q)
        ensure(raw==expected and chart==source,'different receipt or chart at '+str(pos))
        rows.append(dict(rowid=pos,number=n,ticker=q['Ticker'],allowShort=bool(q['Policy'].get('allowShort',False)),
                         days=len(report['days']),input=sha(wire(q)),registered=signature,
                         result=sha(raw),chart=sha(chart),modes=score(report)))
        print('Matched',pos,flush=True)
    ensure(sum(row['allowShort'] for row in rows)==13,'direction change')
    _,q,expected,source,_ = jobs[69735]
    more,version = extended(q)
    raw,chart,report = simulate(binary,pin,more)
    original = json.loads(expected,parse_float=Decimal)
    ensure(report['strategyVersionSHA256']==version==original['strategyVersionSHA256'],'different version')
    a,b = (json.loads(data,parse_float=Decimal)['days'] for data in (source,chart))
    modes = score(report,original)
    changes = [x['day'] for x,y in zip(a,b,strict=True) if x!=y]
    extra = dict(rowid=69735,ticker='PLZL',allowShort=True,number=9137,warmupSessions=185,
                 days=len(report['days']),input=sha(wire(more)),version=version,chart=sha(chart),
                 result=sha(raw),modes=modes,changedChartDays=changes)
    print('PLZL',[(mode,r['missing'],r['changedFormula']) for mode,r in modes.items()],flush=True)
    return dict(protocol=PROTOCOL,binary=pin,registered=rows,extended=extra,
                executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    os.umask(0o077)
    out = Path(sys.argv[1])
    ensure(__debug__ and not out.exists() and not out.is_symlink()
           and sha((DATA/'REPLAY.md').read_bytes())==PROTOCOL,'invalid output or replay protocol')
    with tempfile.TemporaryDirectory(prefix='tt-single.',dir='/private/tmp') as temp:
        result = replay(prepare(Path(temp).resolve()))
    dump(out,result)
