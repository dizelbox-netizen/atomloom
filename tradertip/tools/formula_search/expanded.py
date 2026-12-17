"""Extend the search to previously unsupported Laboratory pairs. Read-only and network-free."""
import argparse
from collections import Counter
import fcntl
import json
import os
from pathlib import Path
import re
import time

from catalog import CARDS, current_cards
from compare import load_roster
from engine_order import bind_order, calibration_for
from ranking import combine, summarize
from risk_review import review
from search import (CAL, DIVIDENDS, PERIODS, ROOT, STATE, file_digest, offline,
                    pack, pins, save, sha, validate)
from session import simulate, replay_scope
from stability import ledger, pairs
from worker import watchlist

HOME = STATE/'expanded'
SAFE = dict(executionAuthorized=False, validatedOOS=False)
DIGEST = re.compile('[a-f0-9]{64}')


def read(path):
    if path.is_symlink():
        raise ValueError('unexpected symlink')
    return json.loads(path.read_bytes())


def checked(path, digest):
    if path.is_symlink() or not DIGEST.fullmatch(digest):
        raise ValueError('invalid study input')
    raw = path.read_bytes()
    if sha(raw) != digest:
        raise ValueError('changed study input')
    return json.loads(raw)


def calendar(period, recent):
    if period not in PERIODS or type(recent) is not bool:
        raise ValueError('unknown study window')
    cal = read(CAL/(('late' if recent else period)+'-130.json'))
    if (cal['executionAuthorized'] is not False or cal['validatedOOS'] is not False
            or cal['dataKind']!='PREVIOUSLY_VIEWED_HISTORY' or len(cal['warmupDays'])!=30
            or cal['warmupDays']+cal['days']!=sorted(set(cal['warmupDays']+cal['days']))):
        raise ValueError('not a development calendar')
    if not recent:
        return cal
    days = cal['days']
    if len(days)!=171 or days[0]!='2026-06-01' or days[-1]!='2026-11-30':
        raise ValueError('unexpected recent calendar')
    start,end = (30,100) if period=='early' else (100,171)
    return dict(cal, days=days[start:end], warmupDays=days[start-30:start])


def dates(recent):
    values = [calendar(period,recent) for period in PERIODS]
    return {d for cal in values for d in cal['days']+cal['warmupDays']}


def covered(manifest, ticker, required):
    values = manifest['Verified'].get(ticker,{})
    missing = manifest['Missing'].get(ticker,{})
    return all(day not in missing and DIGEST.fullmatch(values.get(day,'')) for day in required)


def source():
    bg = read(STATE/'background.json')
    if (not all(DIGEST.fullmatch(bg[k]) for k in ('scope','plan'))
            or bg['state'] not in ('complete','waiting','incomplete')):
        raise ValueError('no stable primary plan')
    plan = checked(STATE/bg['scope']/(bg['plan']+'.plan.json'),bg['plan'])
    cat = checked(STATE/'catalog.json',plan['catalog'])
    if (sha(pack(plan['scope']))!=bg['scope'] or plan['scope']['inputs']!=pins()
            or any(cat[k] is not False or plan['scope'][k] is not False for k in SAFE)):
        raise ValueError('invalid development plan')
    return bg['plan'],plan,cat


def select_rows(plan,cat):
    excluded={(x['number'],ticker) for x in plan['excluded'] if x['reason']=='formula_version'
              for ticker in x['tickers']}
    rows=[]
    for row in cat['rows']:
        ticker,=row['modes']
        if not row['covered'] or (row['number'],ticker) in excluded:
            if row['modes'][ticker]!='long' or row['version']+'-'+ticker in plan['cases']:
                raise ValueError('unexpected routing or duplicate study')
            rows.append(row)
    return rows


def prepare(plan,cat,binaries,manifest):
    rows=select_rows(plan,cat)
    if not rows:
        return {}, {}, []
    requirements=offline(str(binaries/'requirements'),stdin=b''.join(pack(x['rules'])+b'\n' for x in rows))
    compiled=[json.loads(x) for x in requirements.splitlines()]
    if len(compiled)!=len(rows):
        raise ValueError('missing compile response')
    full,recent,missing={},{},[]
    long_days,short_days=dates(False),dates(True)
    for row,meta in zip(rows,compiled):
        t,=row['modes']
        if meta['version']!=row['version']:
            raise ValueError('wrong compiler version')
        key=row['version']+'-'+t
        rule={k:row[k] for k in ('cardSHA256','idea','modes','number','rules','title','version')}
        if not isinstance(meta['history'],int) or meta['history']<0:
            raise ValueError('invalid compiler warmup')
        if t not in cat['symbols'] and not covered(manifest,t,short_days):
            missing.append(dict(number=row['number'],ticker=t,reason='minute_coverage'))
            continue
        case=dict(rule=bind_order(dict(strategies=[rule]))['strategies'][0],ids=[row['number']],
                  warmup=dict(extendedWarmup=max(30,meta['history'])))
        if key in recent:
            raise ValueError('duplicate revision and instrument')
        recent[key]=case
        if t in cat['symbols'] or covered(manifest,t,long_days):
            full[key]=case
    return full,recent,missing


def audit(data,selection,period):
    validate(data,selection,period,calendar=calendar(period,selection['recentCalendar']))
    if data['Policy'].get('dailyArchiveSHA256')!=selection['expandedDaily']:
        raise ValueError('incorrect daily archive')
    for run in data['Runs']:
        ledger(run,set(pairs(selection)))


def execute(folder,selection,period,*,engines):
    program=engines/'expanded'
    digest=file_digest(program)
    key=sha(pack(selection))
    path=folder/(key+'.'+period+'.json')
    filename=folder/(key+'.selection.json')
    if filename.is_symlink() or path.is_symlink():
        raise ValueError('unexpected selection or receipt link')
    if not filename.is_file() or file_digest(filename)!=key:
        save(filename,selection)
    if path.exists():
        try:
            row=read(path)
            data=row['data']
            if row['sha256']==sha(pack(data)) and row['engineSHA256']==digest:
                audit(data,selection,period)
                return data
        except (ValueError,TypeError,KeyError,IndexError,AttributeError):
            pass
    data=simulate(filename,period,DIVIDENDS,str(program))
    audit(data,selection,period)
    if file_digest(program)!=digest:
        raise ValueError('replay changed')
    save(path,dict(data=data,engineSHA256=digest,sha256=sha(pack(data))))
    return data


def programs(tag, identity=None):
    if not re.fullmatch(r'r[0-9]+',tag) or HOME.is_symlink():
        raise ValueError('invalid simulator directory')
    binaries=HOME/('programs-'+tag)
    if binaries.is_symlink():
        raise ValueError('invalid simulator folder')
    if identity is None:
        identity=file_digest(binaries/'identity.json')
    build=checked(binaries/'identity.json',identity)
    if (build['tag']!=tag or any(build[k] is not False for k in SAFE)
            or set(build['programs'])!={'coverage','expanded','requirements'}
            or any((binaries/n).is_symlink() or file_digest(binaries/n)!=sig for n,sig in build['programs'].items())):
        raise ValueError('expanded binary has changed')
    old=build['previousDaily']
    if not DIGEST.fullmatch(old) or file_digest(ROOT/'data/archive/lab-minute-panel/terms/daily'/(old+'.json'))!=old:
        raise ValueError('invalid previous daily pin')
    return binaries,identity


def settings(cfg):
    if (not DIGEST.fullmatch(cfg['manifest']) or not DIGEST.fullmatch(cfg['build'])
            or any(cfg[k] is not False for k in SAFE)):
        raise ValueError('invalid expansion settings')
    binaries,_=programs(cfg['tag'],cfg['build'])
    build=checked(binaries/'identity.json',cfg['build'])
    manifest=checked(HOME/(cfg['manifest']+'.json'),cfg['manifest'])
    daily=manifest['DailySHA256']
    if not DIGEST.fullmatch(daily) or file_digest(ROOT/'data/archive/lab-minute-panel/terms/daily'/(daily+'.json'))!=daily:
        raise ValueError('invalid daily pin')
    snap=load_roster(STATE/'comparison/roster.json')
    if build['release']!=snap['release']:
        raise ValueError('rebuild required for captured version')
    calibration=calibration_for(STATE/'comparison/engine-order',build['release'])
    if (calibration['inputs']!=pins() or calibration['exactControls']!=20 or calibration['matchedDecision'] is not True
            or any(calibration[k] is not False for k in SAFE)):
        raise ValueError('outdated engine calibration')
    return binaries,snap,manifest


def run(cfg,batch,workers):
    binaries,snap,manifest=settings(cfg)
    plan_id,plan,cat=source()
    full,recent,missing=prepare(plan,cat,binaries,manifest)
    base=dict(snap['selection'],strategies=[],tickers=[],extraCoverage=cfg['manifest'],
              expandedDaily=manifest['DailySHA256'])
    scope=dict(config=cfg,roster=snap['sha256'],inputs=plan['scope']['inputs'],release=snap['release'],
               dataKind='PREVIOUSLY_VIEWED_HISTORY',**SAFE)
    result=dict(scope=scope,sourcePlan=plan_id,unavailable=missing,primaryExcluded=len(recent)+len(missing),
                byWindow={},started=time.time(),**SAFE)
    active=current_cards()
    for case in recent.values():
        r=case['rule']
        if (active.get(r['idea'],(None,))[0]!=r['number']
                or file_digest(CARDS/(r['idea']+'.json'))!=r['cardSHA256']):
            raise ValueError('changed or archived strategy')
    for kind,cases in [('full',full),('recent',recent)]:
        if not cases:
            continue
        account=dict(base,recentCalendar=kind=='recent')
        folder=HOME/kind/sha(pack(scope))
        if folder.is_symlink() or folder.parent.is_symlink():
            raise ValueError('unexpected receipt directory')
        rows,progress=review(folder,account,cases,[],{},binaries,plan_id,batch,workers,runner=execute)
        print(kind,progress,flush=True)
        outcome=dict(folder=folder.name,progress=progress,portfolios={},
                     reasons=dict(Counter(x for r in rows for x in r['flags'])))
        result['byWindow'][kind]=outcome
        if progress['state']!='complete':
            continue
        for name in ('profitable','candidate'):
            selected=[cases[r['key']] for r in rows if r[name]]
            if selected:
                sel=combine(account,selected)
                sel=watchlist(sel,[s for rule in sel['strategies'] for s in rule['modes']])
                trials=[execute(folder,sel,p,engines=binaries) for p in PERIODS]
                outcome['portfolios'][name]=dict(pairs=len(selected),selection=sha(pack(sel)),
                                               **summarize(trials,joint=True))
        outcome['ranking']=file_digest(folder/'review-results.json')
    if (source()[0]!=plan_id or settings(cfg)[1]['sha256']!=snap['sha256'] or active!=current_cards()):
        raise ValueError('study changed before publication')
    result['updated']=time.time()
    save(HOME/(sha(pack([scope,plan_id]))+'.report.json'),result)
    save(HOME/'latest.json',result)
    return result


def refresh(cfg,batch,workers):
    if batch < 1 or workers not in (1,2) or HOME.is_symlink() or (HOME/'batch.lock').is_symlink():
        raise ValueError('invalid study settings')
    with (HOME/'batch.lock').open('a') as lock:
        try:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        except BlockingIOError:
            return
        with replay_scope():
            return run(cfg,batch,workers)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('--config',type=Path,required=True)
    parser.add_argument('--batch',type=int,default=24)
    parser.add_argument('--workers',type=int,choices=(1,2),default=2)
    args=parser.parse_args()
    os.umask(0o077)
    refresh(read(args.config),args.batch,args.workers)
