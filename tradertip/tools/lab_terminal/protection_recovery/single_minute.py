"""Omit each full minute once. Add back each unobserved minute separately as a second control."""
from decimal import Decimal as D
from hashlib import sha256
import json
from pathlib import Path
import signal
import subprocess
import shutil
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'protection_opportunity'))
import refresh
from tools.clean_build import build_environment
check, ensure = refresh.check, refresh.ensure
DOC = refresh.DATA.parent/'protection-opportunity-2026-12-20'


def template():
    # Preserve the exact quote arithmetic, activation and state transitions
    # of the pinned corrected replay. Only vary the sequence fed to it.
    text = (check.HERE/'week_test.go.in').read_text()
    before, loop = text.split('for _, r := range trades {')
    inner, after = loop.split('out = append(out, trace)\n\t}')
    before = before.replace('FromBid        bool','FromBid bool\n Included []bool')
    return before + 'run := func(r weekTrade) weekTrace {' + inner + r'''
        return trace
    }
    var observed []weekTrace
    for i,r:=range trades {
        if len(r.Included)!=len(r.Bars){ t.Fatal("missing clock") }
        baseline:=run(r)
        out=append(out,baseline)
        subset:=r
        subset.Bars=nil
        for j,b:=range r.Bars {
            if r.Included[j] { subset.Bars=append(subset.Bars,b) }
        }
        control:=run(subset)
        observed=append(observed,control)
        if control.Signal!=baseline.Signal || !control.First["signal"].Equal(baseline.First["signal"]) ||
            control.FirstLimit!=baseline.FirstLimit { t.Fatal("changed reference signal") }
        for _,restore:=range []bool{false,true}{
            trials:=0
            for j:=range r.Bars{
                if restore && r.Included[j] {continue}
                row:=r
                row.Bars=nil
                for k,b:=range r.Bars{
                    if (!restore && k!=j) || (restore && (r.Included[k] || k==j)){
                        row.Bars=append(row.Bars,b)
                    }
                }
                result:=run(row)
                trials++
                if result.Signal==baseline.Signal && result.First["signal"].Equal(baseline.First["signal"]) &&
                    result.FirstLimit==baseline.FirstLimit {continue}
                changed:=struct{
                    Trade,Index int
                    Restore bool
                    Kind string
                    At time.Time
                    Limit float64
                }{i,j,restore,result.Signal,result.First["signal"],result.FirstLimit}
                data,err:=json.Marshal(changed)
                if err!=nil { t.Fatal(err) }
                fmt.Println("change",string(data))
            }
            fmt.Printf("tested %d %t %d\n",i,restore,trials)
        }
    }
    filtered, err := json.Marshal(observed)
    if err!=nil {t.Fatal(err)}
    fmt.Println("observed",string(filtered))
''' + after


def replay(root, name, trades, bars, clocks, reference):
    payload, expected = [], []
    for i,(t,seq,c) in enumerate(zip(trades,bars,clocks,strict=True)):
        seen = set(c['overlap'])
        ensure(c['index']==t['index']==i+1 and c['ticker']==t['ticker'] and c['minutes']==len(seq)
               and len(seen)==c['candidateOverlap'] and seen<=set(range(len(seq))), 'incorrect exposure')
        expected += [f'tested {i} false {len(seq)}', f'tested {i} true {len(seq)-len(seen)}']
        payload.append(dict(FromBid=name=='bid', Opened=t['opened'], Closed=t['closed'], Paid=float(t['paid']),
                            Qty=t['qty'], Tick=float(t['tick']), Included=[j in seen for j in range(len(seq))],
                            Bars=[dict(End=end,High=float(h),Close=float(c)) for end,h,c,_ in seq]))
    p = subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
                        str(root/'single.test'),'-test.run=^TestWeekTrace$','-test.v'],
                       cwd=root, env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                       text=True, capture_output=True, input=json.dumps(payload), timeout=150)
    lines = p.stdout.splitlines()
    ensure(p.returncode==0 and '--- PASS: TestWeekTrace ' in p.stdout and not p.stderr and
           [x for x in lines if x.startswith('tested ')]==expected,'missing replay')
    def control(prefix, group):
        rows, = [json.loads(x[len(prefix):]) for x in lines if x.startswith(prefix)]
        for row in rows:
            row.pop('Quotes')
        digest = sha256(json.dumps(rows,sort_keys=True).encode()).hexdigest()
        ensure(digest==reference[name][group]['digest'], group+' simulation changed')
        return rows
    baseline = control('week ', 'full')
    control('observed ', 'overlap')
    changes = []
    for line in lines:
        if not line.startswith('change '):
            continue
        x = json.loads(line[7:])
        i,j = x['Trade'],x['Index']
        t,seq,c = trades[i],bars[i],clocks[i]
        minute = seq[j][0]
        previous = check.signal(baseline[i])
        new = None
        if x['Kind']:
            close, = [D(b[2]) for b in seq if b[0]==x['At']]
            _, limit = check.prices(close,D(t['tick']),name=='bid')
            ensure(D(str(x['Limit']))==limit and (x['Restore'] or x['At']!=minute),'changed limit')
            new = dict(kind=x['Kind'], at=x['At'], limit=x['Limit'])
        ensure(previous!=new and (not x['Restore'] or j not in c['overlap']), 'invalid change')
        changes.append(dict(index=i+1,ticker=t['ticker'],strategy=t['number'],loss=D(t['net'])<0,
                            mode='restore' if x['Restore'] else 'omit',minute=minute,
                            possibleCheck=j in c['overlap'],before=previous,after=new))
    return changes


def run(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'scratch space')
    audit=check.audit
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz', audit.SOURCE_ARCHIVE)
    src=audit.stage(root/'week')
    env=build_environment(root,audit.baseline.ENV)
    (src/'single_minute_test.go').write_text(template())
    subprocess.run(['go','test','-c','-race','-trimpath','-mod=readonly','-p','2','-o',str(root/'single.test'),
                    'single_minute_test.go'],cwd=src,env=env,check=True,timeout=480)
    trades=check.audit.read('trades.json')['cases']
    bars,clocks=refresh.series(DOC)
    ref=json.loads((DOC/'rerun.json').read_bytes())
    n=sum(map(len,bars))
    m=sum(len(c['overlap']) for c in clocks)
    ensure((len(trades),n,m)==(20,3931,3681),'wrong snapshot')
    changes={name:replay(root,name,trades,bars,clocks,ref['comparison']) for name in ('last','bid')}
    def events(rows):
        return [(r['index'],r['mode'],r['minute'],[(r[k] or {}).get('at') for k in ('before','after')],
                 [(r[k] or {}).get('kind') for k in ('before','after')]) for r in rows]
    return dict(positions=len(trades),omissions=n,restorations=n-m,
                sameSensitivity=events(changes['last'])==events(changes['bid']),changes=changes,
                executionAuthorized=False,validatedOOS=False)


def interrupt(signum, frame):
    raise SystemExit(128+signum)


if __name__=='__main__':
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, interrupt)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-single-minute.') as tmp:
        result=run(Path(tmp))
    ensure(not Path(tmp).exists(),'working directory remains')
    refresh.write(Path(sys.argv[1])/'minutes.json',result)
    print('Изменений при двух способах округления',*[len(v) for v in result['changes'].values()])
