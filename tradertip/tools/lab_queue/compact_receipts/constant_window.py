"""Reproduce each first failed decision date with its exact registered history and log undefined windows."""
from collections import Counter
from contextlib import closing
import csv
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[2]))
from tools.lab_queue.compact_receipts.index_gap.replay import DATA, FIELDS
from tools.lab_queue.compact_receipts.screen import ROOT, REGISTRY, PROFIT, readonly, ensure, sha, wire, dump
from tools.lab_terminal.storage.stage import stage


def compile_trace(folder):
    ensure(not folder.is_relative_to(ROOT) and not folder.stat().st_mode & 0o077,'Private directory required')
    tree=stage(folder/'trace')
    path=tree/'internal/strategyformula/evaluator.go'
    source=path.read_text()
    for marker,values in [
        ('if vx == 0 || vy == 0 {','vx==0, vy==0, slices.Min(x)==slices.Max(x), slices.Min(y)==slices.Max(y)'),
        ('result.Number = statistic(op, x, times, param)','squaredDeviation(x,avg(x))==0, false, slices.Min(x)==slices.Max(x), false')]:
        ensure(source.count(marker)==1,'Wrong evaluator version')
        condition='true' if marker.startswith('if') else 'math.IsNaN(result.Number) || math.IsInf(result.Number,0)'
        report='println("window", f.input.Ticker, f.input.At.Unix(), op, size, reference[0].EventAt.Unix(), reference[len(reference)-1].EventAt.Unix(), '+values+')'
        source=source.replace(marker,marker+'\n if '+condition+' { '+report+' }')
    path.write_text(source)
    for name in ('runner','serial'):
        (tree/(name+'.go')).write_bytes((HERE.parent/'portfolio_family'/(name+'.go.in')).read_bytes())
    binary=tree.parent/'trace'
    env=dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',
             GOMAXPROCS='2',GOTOOLCHAIN='local',TT_OFFLINE='1')
    subprocess.run(['nice','-n','17','go','build','-p','1','-trimpath','-mod=readonly','-buildvcs=false',
                    '-o',str(binary),'runner.go','serial.go'],cwd=tree,env=env,check=True)
    return binary


def get_job(db,row):
    receipt,h,document,pin,formula,version=db.execute("""
        SELECT f.receipt,t.result_sha256,s.document,s.sha256,i.document,i.sha256
        FROM factory_minute_screen f JOIN trial t ON t.id=f.trial
        JOIN specification s ON s.id=t.specification JOIN specification i ON i.id=f.idea
        WHERE f.rowid=? AND f.ticker=''""",(row['rowid'],)).fetchone()
    ensure(sha(receipt)==h==row['receipt'] and sha(document)==pin and sha(formula)==version,'Digest mismatch')
    r,s,c=map(json.loads,(receipt,document,formula))
    ensure(c['strategyVersionSHA256']==s['strategyVersionSHA256']==r['strategyVersionSHA256']==row['version']
           and s['ideaID']==r['ideaID'] and r['protocolSHA256']==pin and not r['executionAuthorized']
           and not r['validatedOOS'], 'Unexpected scope')
    p=s['policy']
    e=p['execution']
    n=p['days'].index(row['base_day'])
    size=e['historySessions']
    ensure(n>0 and size==len(p['warmupDays']) and not e.get('warmupByTicker')
           and [d['day'] for d in s['inventory']]==p['warmupDays']+p['days']
           and [d['day'] for d in r['days']]==p['days'] and p['days'][-1]=='2026-12-02'
           and all(r['days'][n-1]['scenarios'][k]['formula']['residualShares']==0 for k in PROFIT),
           'Cannot isolate this decision date')
    request=dict(Policy=e,Days=s['inventory'][n:n+size+1],warmupSessions=size,
                 ArchiveRoot=str(ROOT/'ai_strategy_data/raw'),TermsRoot=str(ROOT/'data/archive/lab-minute-panel/terms'))
    return dict(Request=request,Cases=[dict(Name=row['number'],Rules={k:c[k] for k in FIELDS})])


def run(folder,out,stored=False):
    from datetime import datetime,timezone,timedelta
    def local(stamp):
        return datetime.fromtimestamp(int(stamp),timezone(timedelta(hours=3))).isoformat()
    with (DATA/'delta/stops.csv').open(encoding='utf-8-sig') as f:
        cases=[r for r in csv.DictReader(f) if 'недостаточно доступных наблюдений' in r['base_reason']]
    ensure(len(cases)==64,'Unexpected cohort')
    if not stored:
        binary=compile_trace(folder)
    out.mkdir(exist_ok=False,mode=0o700)
    traces=[]
    for case in cases:
        name=case['number']
        with closing(readonly(REGISTRY)) as db:
            db.execute('PRAGMA query_only=ON')
            job=get_job(db,case)
        filename=name+'.json.gz'
        if stored:
            pack=(folder/filename).read_bytes()
        else:
            proc=subprocess.run(['nice','-n','17','/usr/bin/sandbox-exec','-p',
                '(version 1)(allow default)(deny network*)(deny file-write*)',str(binary)],
                input=wire(job),capture_output=True,env={'PATH':'/usr/bin:/bin','GOMAXPROCS':'2','GOMEMLIMIT':'768MiB'},
                timeout=240)
            ensure(proc.returncode==0,proc.stderr[:160].decode(errors='replace'))
            lines=[l.split() for l in proc.stderr.decode().splitlines() if l.startswith('window ')]
            pack=gzip.compress(wire(dict(input=sha(wire(job)),trace=lines,output=proc.stdout.decode())),mtime=0)
        (out/filename).write_bytes(pack)
        info=json.loads(gzip.decompress(pack))
        ensure(info['input']==sha(wire(job)),'Inputs changed')
        row,=json.loads(info['output'])['rows']
        r=row['Result']
        day,=r['days']
        ensure(row['Name']==name and r['strategyVersionSHA256']==case['version'] and
               day['day']==case['base_day']==case['stress_day'] and not r['executionAuthorized'] and
               not r['validatedOOS'],'Scope changed')
        matched=all(day['scenarios'][cost]['formula'].get('reason')==case[label+'_reason']
                    for cost,label in zip(PROFIT,('base','stress'),strict=True))
        ticker=case['base_reason'].split(' ')[0]
        lines=[x for x in info['trace'] if x[1]==ticker]
        line=lines[0] if lines else None
        trace=dict(number=name,day=day['day'],ticker=ticker,bothMatched=matched,
                   decision='',op='',width='',start='',end='',zeroX='',zeroY='',constantX='',constantY='')
        if line:
            _,_,stamp,op,width,start,end,zx,zy,cx,cy=line
            ensure(local(stamp)[:10]==day['day'] and int(start)<int(end)<=int(stamp),'Invalid time')
            trace.update(decision=local(stamp),op=op,width=int(width),start=local(start),end=local(end),
                         zeroX=zx,zeroY=zy,constantX=cx,constantY=cy)
        traces.append(trace)
        if len(traces)%8==0:
            print(len(traces),sum(t['bothMatched'] for t in traces),flush=True)
    with (out/'windows.csv').open('x',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(traces[0]),lineterminator='\n')
        w.writeheader()
        w.writerows(traces)
    stats=dict(total=len(traces),bothMatched=sum(t['bothMatched'] for t in traces),
               operations=Counter((t['op']+' '+str(t['width'])).strip() for t in traces),
               zeroAndConstant=sum(any(t['zero'+k]==t['constant'+k]=='true' for k in 'XY') for t in traces),
               executionAuthorized=False,validatedOOS=False)
    dump(out/'results.json',stats)
    print(stats)


if __name__=='__main__':
    os.umask(0o077)
    run(Path(sys.argv[1]).resolve(),Path(sys.argv[2]),'--stored' in sys.argv[3:])
