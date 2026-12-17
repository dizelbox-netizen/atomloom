"""Choose tie priority on 2017-21 trades, then lock it before running later periods."""
import argparse
import json
from pathlib import Path
from decimal import Decimal as D
from daily_shock import (SYMBOLS, KIND, WINDOWS, COSTS, SAFE, formula, protocol, replay_cases,
                         read, require, settings, pack, offline, sha, save, file_digest)
from daily_shock_history import decisions, prepare, evaluate, load

TRAIN=(('2017-01-01','2019-12-31'),('2020-01-01','2021-12-31'))


def rank(rows):
    if not rows or not all(len(blocks)==2 and all(type(x['n']) is int and x['n']>=0 and
            D(x['net']).is_finite() for x in blocks) for blocks in rows.values()):
        raise ValueError('two complete training blocks required')
    order=sorted(rows,key=lambda t:(-sum(D(r['net']) for r in rows[t])/(30+sum(r['n'] for r in rows[t])),t))
    return order,[t for t in order if all(r['n']>=10 and D(r['net'])>0 for r in rows[t])]


def train(data):
    if any(b['d']>TRAIN[-1][1] for rows in data.values() for b in rows):
        raise ValueError('later day in training')
    calendar,gaps=prepare(data)
    result={}
    for kind in KIND:
        labels=decisions(data,kind)
        records={}
        for t in SYMBOLS:
            rows=[]
            for bounds in TRAIN:
                observed=evaluate(calendar,gaps,labels,[t],bounds,'double-cost-delay')
                trades=observed['trades']
                require(all(bounds[0]<=v['signal']<v['entered']<v['exited']<=bounds[1] for v in trades))
                rows.append(dict(n=len(trades),net=str(sum((D(v['net']) for v in trades),D(0))),
                                 digest=sha(pack(trades)),gaps=observed['flagged'],stale=observed['staleMarks']))
            records[t]=rows
        order,picks=rank(records)
        result[kind]=dict(records=records,order=order,picks=picks)
    return result


def make_spec(dest,build,data):
    original=protocol(dest,build)
    pin=sha(pack(original))
    require(pin==file_digest(dest/'plan.json'))
    engine=settings(original['config']['config'])[0]/'requirements'
    training={t:[b for b in rs if b['d']<=TRAIN[-1][1]]for t,rs in data.items()}
    ranking=train(training)
    cases={}
    for kind,details in ranking.items():
        print('rank',kind,details['order'][:3],'passed',details['picks'],flush=True)
        template=original['selections'][kind+'-alphabetical']
        for label in ('order','picks'):
            symbols=details[label]
            if not symbols:
                continue
            # Leave a passive tape of the same securities in both runs.
            rules=formula(kind,details['order'])
            meta=json.loads(offline(str(engine),stdin=pack(rules)))
            require(meta['history']<=30)
            prior=template['strategies'][0]
            require(all(rules[key]==prior['rules'][key] for key in ('entryFormula','exitFormula','atomRegistrySHA256')))
            rule=dict(prior,rules=rules,version=meta['version'],modes=dict.fromkeys(symbols,'long'))
            cases[kind+'-'+label]=dict(template,strategies=[rule],tickers=details['order'])
    return dict(original,parent=pin,selectionDesign=file_digest(dest/'RANKING.md'),training=TRAIN,
                inputSHA256=sha(pack(training)),rank=ranking,selections=cases)


def main(dest,build):
    data=load(read(dest/'plan.json'),'2025-12-31')
    spec=make_spec(dest,build,data)
    pin=sha(pack(spec))
    registration=dest/'rank-plan.json'
    if registration.is_file():
        require(file_digest(registration)==pin)
    else:
        save(registration,spec)
    calendar,gaps=prepare(data)
    daily={}
    for name,sel in spec['selections'].items():
        kind=name.split('-')[0]
        events=decisions(data,kind)
        symbols=[t for t in sel['tickers'] if t in sel['strategies'][0]['modes']]
        for cost in COSTS:
            obs=evaluate(calendar,gaps,events,symbols,WINDOWS['second'],cost)
            daily[name+'/'+cost]=obs
            print('later',name,cost,obs['closed'],round(obs['net']),flush=True)
    scores=replay_cases(spec,build,pin)
    require(file_digest(registration)==pin and file_digest(dest/'RANKING.md')==spec['selectionDesign'])
    save(dest/'rank-results.json',dict(plan=pin,results=scores,daily=daily,**SAFE))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('dest',type=Path)
    cli.add_argument('build',type=Path)
    args=cli.parse_args()
    main(args.dest.resolve(),args.build.resolve())
