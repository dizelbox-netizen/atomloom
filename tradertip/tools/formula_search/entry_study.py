"""Offline decision diagnostics for the exact captured Sandbox roster. Never submits orders."""
import argparse
import math
from copy import deepcopy
from datetime import datetime, timedelta
from pathlib import Path
import os
import time

from expanded import (DIVIDENDS, HOME, SAFE, PERIODS, audit, checked, file_digest,
                      ledger, load_roster, pack, pairs, read, replay_scope, save, settings,
                      sha, simulate)
from expanded_service import approved
from ranking import summarize

GATES = ('', 'frames', 'range', 'trend', 'joint')


def accepts(gate, obs):
    c, v = obs['Context'], obs['Votes']
    if (gate not in GATES or not 0 < v['BestCount'] <= v['Count'] or v['FirstInterval'] < 1 or v['Best'] <= 0
            or not all(math.isfinite(x) and x >= 0 for x in (v['Best'], c['RangeBP'], c['Turnover5']))
            or v['SeveralIntervals'] and v['Count'] < 2 or obs['EligibleTickers'] < 1
            or c['RangeOK'] != (c['RangeBP'] >= 96) or c['VolumeOK'] != (c['Turnover5'] >= 5000000)
            or not c['HourReady'] and (c['TrendOK'] or c['RangeOK'] or c['VolumeOK'])):
        raise ValueError('invalid observed context')
    frames = v['SeveralIntervals']
    trend = c['HourReady'] and c['TrendOK'] and c['VolumeOK']
    wide = c['HourReady'] and c['RangeOK']
    return {'': True, 'frames':frames, 'range':wide, 'trend':trend, 'joint':frames and trend and wide}[gate]


def arm(run,scenario):
    if scenario=='base':
        return dict(run,Fills=run['BaseFills'],Formula=run['BaseFormula'],UnconditionalControl=run['BaseControl'])
    if scenario!='double-cost-delay':
        raise ValueError('unknown scenario')
    return run


def orders(run,gate,allowed,scenario='double-cost-delay'):
    run=arm(run,scenario)
    counts = run['EntryBudgetCounts'][scenario]['formula']
    study = counts['Study'] or dict(Orders=[],Candidates=0,Rejected=0)
    rows = study['Orders'] or []
    if (len(rows) != counts['Attempts'] or not 0 <= study['Rejected'] <= study['Candidates']
            or not gate and study['Rejected'] or len(rows) > study['Candidates']-study['Rejected']):
        raise ValueError('mismatched entry counts')
    index = {}
    prev = None
    for row in rows:
        at = datetime.fromisoformat(row['At'])
        key = (at,row['Number'],row['Ticker'])
        if (at.utcoffset()!=timedelta(hours=3) or at.second or at.microsecond
                or prev is not None and prev >= at or key[1:] not in allowed
                or not run['From'] <= row['At'][:10] <= run['Through']
                or not accepts(gate,row)):
            raise ValueError('unbound or ineligible entry')
        index[key] = row
        prev = at
    matched=[]
    for f in run['Fills'] or []:
        if f['Entry']:
            at = datetime.fromisoformat(f['EligibleAt'])-timedelta(minutes=run['Delay'])
            key = (at,int(f['strategyID']),f['Ticker'])
            if key not in index:
                raise ValueError('no qualifying decision for fill')
            matched.append(index.pop(key))
    if len(matched)!=run['Formula']['Entries']:
        raise ValueError('incorrect entry count')
    return matched


def verify(data,sel,period,baseline, *, reference_run=None):
    gate = sel.get('studyGate','')
    copy = deepcopy(data)
    if (gate not in GATES or data['Policy']!=baseline['Policy']
            or len(data['Runs'])!=len(baseline['Runs']) or not data['Runs']):
        raise ValueError('unexpected study mode or number of scenarios')
    if reference_run is not None:
        if not gate or [v['BaseControl'] for v in data['Runs']]!=[v['BaseControl'] for v in reference_run['Runs']]:
            raise ValueError('normal-cost control changed')
    allowed=set(pairs(sel))
    for original,r,ref in zip(data['Runs'], copy['Runs'], baseline['Runs']):
        if r['ReplayBudget'].pop('StudyGate','') != gate:
            raise ValueError('unbound decision rule')
        for field in ('BaseFormula','Formula','BaseControl','UnconditionalControl'):
            side=r[field]
            checks=side['Checks']
            if (side['Covered']!=r['Sessions'] or side['FirstCoverageGap'] or checks['errors']
                    or checks['evaluated']<=0 or checks['unavailable']<0 or side['NetRub'] is None):
                raise ValueError('incomplete daily coverage or formula error')
        orders(original,gate,allowed)
        orders(original,gate,allowed,'base')
        ledger(arm(original,'base'),allowed,scenario='base')
        for k in ('BaseFormula','BaseControl','BaseFills'):
            r.pop(k)
        for scenario,counts in r['EntryBudgetCounts'].items():
            if (counts['unconditional'].pop('Study') is not None
                    or counts['unconditional']!=ref['EntryBudgetCounts'][scenario]['unconditional']):
                raise ValueError('decision study affected the control')
            counts['formula'].pop('Study')
        if r['UnconditionalControl']!=ref['UnconditionalControl']:
            raise ValueError('control changed')
    audit(copy,sel,period)
    if not gate and copy!=baseline:
        raise ValueError('observing the baseline changed decisions')


def receipt(home,program,digest,sel,period,baseline):
    key=sha(pack(sel))
    path=home/(key+'.'+period+'.json')
    name=home/(key+'.selection.json')
    if path.is_symlink() or name.is_symlink():
        raise ValueError('unexpected receipt link')
    save(name,sel)
    if path.is_file():
        row=read(path)
        if row['engine']!=digest or sha(pack(row['data']))!=row['digest']:
            raise ValueError('changed replay')
        data=row['data']
    else:
        data=simulate(name,period,DIVIDENDS,str(program))
    verify(data,sel,period,baseline)
    if file_digest(program)!=digest:
        raise ValueError('simulator changed')
    if not path.is_file():
        save(path,dict(engine=digest,digest=sha(pack(data)),data=data))
    return data


def reference(roster,cfg):
    engines,snap,manifest=settings(cfg)
    if roster['release']!=snap['release'] or roster['sha256']!=snap['sha256']:
        raise ValueError('refresh the research snapshot')
    from engine_order import bind_order
    sel=bind_order(dict(roster['selection'],recentCalendar=False,expandedDaily=manifest['DailySHA256'],
                        extraCoverage=cfg['manifest'],extendedWarmup=30))
    key=sha(pack(sel))
    checked(HOME/'controls'/(key+'.selection.json'),key)
    data={}
    for period in PERIODS:
        row=read(HOME/'controls'/(key+'.'+period+'.json'))
        if row['engineSHA256']!=file_digest(engines/'expanded') or row['sha256']!=sha(pack(row['data'])):
            raise ValueError('invalid control')
        audit(row['data'],sel,period)
        data[period]=row['data']
    return sel,data


def main(dest,build):
    setup=approved()
    roster=load_roster(dest/'snapshot.json')
    meta=read(build/'study-build.json')
    program=build/'study'
    if (build.is_symlink() or program.is_symlink() or file_digest(program)!=meta['program']
            or meta['release']!=roster['release'] or any(meta[k] is not False for k in SAFE)):
        raise ValueError('invalid study binary')
    base,controls=reference(roster,setup['config'])
    protocol=dict(roster=roster['sha256'],release=roster['release'],setup=setup,build=meta,
                  gates=list(GATES),baseline=sha(pack(controls)),dataKind='PREVIOUSLY_VIEWED_HISTORY',**SAFE)
    home=HOME/'entry-study'/sha(pack(protocol))
    if home.is_symlink() or home.parent.is_symlink():
        raise ValueError('unexpected study directory')
    save(dest/'protocol.json',protocol)
    out=dict(protocol=home.name,results={},**SAFE)
    with replay_scope():
        for gate in GATES:
            sel=dict(base,studyGate=gate) if gate else base
            runs=[]
            for period in PERIODS:
                started=time.monotonic()
                rec=receipt(home,program,meta['program'],sel,period,controls[period])
                runs.append(rec)
                print(gate or 'original',period,round(time.monotonic()-started,2),
                      [(r['Formula']['Entries'],r['Formula']['NetRub']) for r in rec['Runs']],flush=True)
            normal=[dict(Runs=[arm(r,'base') for r in d['Runs']]) for d in runs]
            if gate:
                for rec,ref in zip(runs,original):
                    if [r['BaseControl'] for r in rec['Runs']]!=[r['BaseControl'] for r in ref['Runs']]:
                        raise ValueError('normal-cost control changed')
            else:
                original=runs
            out['results'][gate or 'original']=dict(base=summarize(normal,joint=True),selection=sha(pack(sel)),receipts=[sha(pack(v)) for v in runs],
                                                    **summarize(runs,joint=True))
    if setup!=approved() or roster!=load_roster(dest/'snapshot.json'):
        raise ValueError('study changed before publication')
    save(dest/'results.json',out)


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('dest',type=Path)
    cli.add_argument('build',type=Path)
    args=cli.parse_args()
    os.umask(0o077)
    main(args.dest,args.build.resolve())
