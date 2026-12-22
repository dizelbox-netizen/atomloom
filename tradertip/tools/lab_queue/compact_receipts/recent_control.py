"""Isolate the effect of short entry windows on the registered PLZL control."""
from decimal import Decimal
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts import recent_stock as stock
from tools.lab_queue.compact_receipts.recent_stock import DATA, PROFIT, sha, wire, ensure, dump

PROTOCOL = 'd5e14131c353d1c3d8dbfd52ea2567f6358b2812f0e31e702eb7f93977e81900'
EXPECTED = '17e20f28571144e7f5a653a10e9825560fc9bd67e82df14bb43ab905b07a9a7a'


def prepare(folder):
    tree=stock.stage(folder/'trace')
    path=tree/'internal/formulamarket/minute_screen.go'
    text=path.read_text()
    edits = [
        ('if err := account.fill(instrument.rows[i], at, execution, budget); err != nil {',
         '''priorSize := account.quantity
            if err := account.fill(instrument.rows[i], at, execution, budget); err != nil {'''),
        ('\n\t\t}\n\t\tif dailyFormula && !dailyDecision || !account.orderAt.IsZero() {',
         '''
            if control && account.quantity != priorSize {
                println("fill",day,stress.id,minute,account.quantity-priorSize)
            }
        }
        if dailyFormula && !dailyDecision || !account.orderAt.IsZero() {'''),
        ('type minuteStress struct {','var BlockControlMinute map[string]map[int]bool\n\ntype minuteStress struct {'),
        ('signal, err := evaluation.signal, evaluation.err',
         '''signal, err := evaluation.signal, evaluation.err
            if control && !held && err == nil && BlockControlMinute[day+"/"+stress.id][minute] {
                err = strategyformula.ErrShortWindow
            }'''),
        ('warmup[instrument.ticker] = true',
         '''if control { println("skip",day,stress.id,minute) }
            warmup[instrument.ticker] = true'''),
        ('entryReady[instrument.ticker] = true',
         '''if control && !entryReady[instrument.ticker] {
                println("first",day,stress.id,minute,initial.String())
            }
            entryReady[instrument.ticker] = true''')]
    for key,replacement in edits:
        ensure(text.count(key)==1,'changed r807 probe point')
        text=text.replace(key,replacement)
    path.write_text(text)
    code=Path(__file__).with_name('recent_stock.go.in').read_text()
    original='if json.NewDecoder(os.Stdin).Decode(&q) != nil {'
    ensure(code.count(original)==1,'input format changed')
    new='decoder:=json.NewDecoder(os.Stdin)\nif decoder.Decode(&q)!=nil || decoder.Decode(&formulamarket.BlockControlMinute)!=nil {'
    (tree/'control.go').write_text(code.replace(original,new))
    binary=folder/'control'
    env=dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOTOOLCHAIN='local',
             GOMAXPROCS='2',TT_OFFLINE='1')
    subprocess.run(['go','build','-trimpath','-mod=readonly','-p','2','-buildvcs=false',
                    '-o',str(binary),'control.go'],cwd=tree,env=env,check=True,timeout=240)
    return binary


def run(binary,request,block):
    proc=subprocess.run([*stock.portfolio.SANDBOX,str(binary)],input=wire(request)+b'\n'+wire(block),
                        capture_output=True,env=stock.portfolio.LIMITS,timeout=1800)
    ensure(proc.returncode==0,'r807 replay failed')
    raw,chart,end=proc.stdout.split(b'\n')
    report=json.loads(raw,parse_float=Decimal)
    ensure(not end and not report['executionAuthorized'] and not report['validatedOOS'],'wrong result')
    days={x['day']:x['scenarios'] for x in report['days']}
    ensure(list(days)==[d['day'] for d in request['Days'][-328:]],'wrong dates')
    first,skips,fills={},{},{}
    for line in proc.stderr.decode().splitlines():
        op,day,mode,minute,*cash=line.split()
        key=day+'/'+mode
        if op=='fill':
            ensure(day in days and mode in PROFIT and len(cash)==1 and int(cash[0])!=0,'bad fill')
            fills.setdefault(key,[]).append((int(minute),int(cash[0])))
            continue
        ensure(op in ('first','skip') and day in days and mode in PROFIT and 615<=int(minute)<=860,
               'unexpected trace')
        if op=='first':
            ensure(len(cash)==1 and key not in first,'duplicate opening')
            first[key]=(int(minute),Decimal(cash[0]))
        else:
            ensure(not cash and key not in first and minute not in skips.setdefault(key,{}),'bad skip')
            skips[key][minute]=True
    return days,first,skips,dict(result=sha(raw),chart=sha(chart)),fills


def experiment(binary):
    ensure(sha((DATA/'CONTROL.md').read_bytes())==PROTOCOL and sha((DATA/'stocks.json').read_bytes())==EXPECTED,
           'study inputs changed')
    evidence=json.loads((DATA/'stocks.json').read_bytes())
    prior,=[v for v in evidence['registered'] if v['rowid']==69735]
    more=evidence['extended']
    _,req,*_=stock.inputs()[69735]
    extended,_=stock.extended(req)
    old,first,skipped,a,old_fills=run(binary,req,{})
    new,early,now,b,new_fills=run(binary,extended,{})
    ensure(all(v[k]==pins[k] for v,pins in [(prior,a),(more,b)] for k in ('chart','result')) and not now,
           'instrumentation changed result or left a short window')
    def side(row,mode):
        return row[mode]['unconditional']
    absent=set()
    modes={}
    for mode in PROFIT:
        missing={d for d in old if side(old[d],mode)['state']=='MISSING_DATA'}
        full=sorted(set(old)-missing)
        ensure(len(missing)==121 and len(full)==207 and (not absent or missing==absent),'different gaps')
        absent=missing
        ensure(all(old[d][mode]['formula']==new[d][mode]['formula'] for d in full),'strategy changed')
        changed=[d for d in full if side(old[d],mode)!=side(new[d],mode)]
        ensure(changed==more['modes'][mode]['changed'],'different control discrepancy')
        times=[]
        for d in full:
            key=d+'/'+mode
            if key not in first or key not in early:
                ensure(key not in first and key not in early and d not in changed,'different participation')
                continue
            t,c=first[key]
            u,f=early[key]
            if t!=u or d in changed:
                previous=old_fills.get(key,[])
                updated=new_fills.get(key,[])
                times.append(dict(day=d,oldMinute=t,newMinute=u,oldOpening=c,newOpening=f,
                                  oldBought=sum(q for _,q in previous if q>0),
                                  newBought=sum(q for _,q in updated if q>0),
                                  oldFills=previous,newFills=updated,
                                  changed=d in changed,oldNet=side(old[d],mode)['netRub'],
                                  newNet=side(new[d],mode)['netRub']))
        modes[mode]=dict(priorDays=len(full),changed=len(changed),earlier=sum(t['newMinute']<t['oldMinute'] for t in times),
                         changedAndEarlier=sum(t['changed'] and t['newMinute']<t['oldMinute'] for t in times),
                         days=times)
    print('Validated unmodified observations',flush=True)
    comparisons={}
    for case,dates in [('absent',absent),('prior',set(old)-absent),('all',set(old))]:
        block={k:v for k,v in skipped.items() if k.split('/')[0] in dates}
        days,_,repeated,pins,fills=run(binary,extended,block)
        ensure(pins['chart']==b['chart'] and all(days[d][m]['formula']==new[d][m]['formula']
               for d in new for m in PROFIT),'changed strategy arm')
        ensure(block==repeated,'did not restore exact skipped entry minutes')
        if case=='all':
            ensure(fills==old_fills,'control executions changed')
        metrics={}
        for m in PROFIT:
            diff={d for d in old if side(old[d],m)!=side(days[d],m)}
            metrics[m]=dict(priorDifferent=len(diff-absent),absentDifferent=len(diff&absent),
                            changedPreviouslyComplete=sorted(diff-absent))
        comparisons[case]=dict(result=pins,minutes=sum(map(len,block.values())),control=metrics)
        print(case,[(m,x['priorDifferent'],x['absentDifferent']) for m,x in metrics.items()],flush=True)
    return dict(protocol=PROTOCOL,binary=sha(binary.read_bytes()),inputs=EXPECTED,
                modes=modes,checks=comparisons,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    out=Path(sys.argv[1])
    os.umask(0o077)
    ensure(__debug__ and not out.exists() and not out.is_symlink(),'new output required')
    with tempfile.TemporaryDirectory(prefix='tt-control.',dir='/private/tmp') as folder:
        result=experiment(prepare(Path(folder).resolve()))
    dump(out,result)
