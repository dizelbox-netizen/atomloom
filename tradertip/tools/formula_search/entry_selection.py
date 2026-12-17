"""Measure replacement trades after removing repeat losers from an already observed roster."""
import argparse
from collections import Counter
from decimal import Decimal as D
import os
from pathlib import Path

from entry_study import (HOME, SAFE, PERIODS, approved, checked, read, save, sha, pack, file_digest,
                         settings, reference, load_roster, pairs, verify, receipt, arm, ledger,
                         replay_scope, summarize)
from expanded import execute
from stability import remove

COSTS=('base','double-cost-delay')


def early_screen(selection, period):
    if [(r['Period'], r['Delay']) for r in period['Runs']] != [('early',2), ('early',5)]:
        raise ValueError('selection must use two early runs only')
    allowed = set(pairs(selection))
    records = {item:[] for item in sorted(allowed)}
    for run in period['Runs']:
        for cost in COSTS:
            data = arm(run,cost)
            book = ledger(data,allowed,scenario=cost)
            count,total = Counter(),Counter()
            for trade in book['trades']:
                k = trade['number'],trade['ticker']
                count[k]+=1
                total[k]+=D(trade['netRub'])
            for k,history in records.items():
                history.append(dict(cost=cost,delay=run['Delay'],closed=count[k],net=str(total[k])))
    return classify(records)


def classify(records):
    losses,profits,rows=[],[],[]
    for key,history in records.items():
        if [(r['delay'],r['cost']) for r in history]!=[(delay,cost) for delay in (2,5) for cost in COSTS]:
            raise ValueError('incomplete selection history')
        if all(r['closed']>=10 and D(r['net'])<0 for r in history):
            losses.append(key)
        if all(r['closed'] and D(r['net'])>0 for r in history):
            profits.append(key)
        rows.append(dict(number=key[0],ticker=key[1],history=history))
    return dict(losses=losses,profits=profits,rows=rows,**SAFE)


def groups(sel,screen):
    allowed=set(pairs(sel))
    tests={}
    if screen['losses']:
        tests['without_losses']=remove(sel,set(map(tuple,screen['losses'])))
        for pair in screen['losses']:
            tests['without_%d_%s'%tuple(pair)]=remove(sel,{tuple(pair)})
    if screen['profits']:
        tests['positive']=remove(sel,allowed-set(map(tuple,screen['profits'])))
    return tests


def main(dest,build):
    setup=approved()
    engines,_,_=settings(setup['config'])
    roster=load_roster(dest/'snapshot.json')
    meta=read(build/'study-build.json')
    program=build/'study'
    protocol=read(dest/'protocol.json')
    if (protocol['setup']!=setup or protocol['roster']!=roster['sha256'] or protocol['build']!=meta
            or program.is_symlink() or file_digest(program)!=meta['program']):
        raise ValueError('incompatible baseline')
    home=HOME/'entry-study'/sha(pack(protocol))
    sel,controls=reference(roster,setup['config'])
    key=sha(pack(sel))
    early=read(home/(key+'.early.json'))
    if early['engine']!=meta['program'] or early['digest']!=sha(pack(early['data'])):
        raise ValueError('changed baseline')
    verify(early['data'],sel,'early',controls['early'])
    screen=early_screen(sel,early['data'])
    choices=groups(sel,screen)
    report=dict(scope=home.name,early=early['digest'],screen=screen,
                selections={k:sha(pack(v)) for k,v in choices.items()},**SAFE)
    save(dest/'early-screen.json',report)
    out=dict(screen=sha(pack(report)),results={},**SAFE)
    # Empirical exclusion effects require rerunning the entire book. Reproduce
    # the stress arm on the independent uninstrumented build as an extra check.
    with replay_scope():
        for name,selection in choices.items():
            p='late'
            control=execute(home/'control',selection,p,engines=engines)
            data=receipt(home,program,meta['program'],selection,p,control)
            rows=[]
            for r in data['Runs']:
                for cost in COSTS:
                    v=arm(r,cost)
                    f=v['Formula']
                    rows.append(dict(cost=cost,delay=r['Delay'],net=f['NetRub'],closed=f['Closed'],
                                     closedNet=f['ClosedNetRub'],expenses=f['ClosedExecutionCostRub'],
                                     withoutBest=f['WithoutBestFiveRub'],entries=f['Entries'],checks=f['Checks']))
            out['results'][name]=dict(receipt=sha(pack(data)),rows=rows,pairs=len(pairs(selection)))
            print(name,[r['net'] for r in rows],flush=True)
    if approved()!=setup or roster!=load_roster(dest/'snapshot.json'):
        raise ValueError('stale selection inputs')
    save(dest/'exclusions.json',out)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('dest',type=Path)
    parser.add_argument('build',type=Path)
    args=parser.parse_args()
    os.umask(0o077)
    main(args.dest,args.build.resolve())
