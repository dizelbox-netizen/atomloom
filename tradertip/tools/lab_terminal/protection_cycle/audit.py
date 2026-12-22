"""Replay the same price rules with and without the unmatched observation times."""
from pathlib import Path
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'proactive_week'))
import engine_replay as baseline
from weekly_capture import DATA, ensure, write
from tools.lab_terminal.storage.stage import RELEASE, SOURCE_ARCHIVE, stage, checked


def build(root):
    checked(RELEASE/'dashboard-r807-source.tar.gz', SOURCE_ARCHIVE)
    tree = stage(root/'reader')
    for patch in (baseline.HERE/'protection.patch', HERE/'cycle.patch'):
        subprocess.run(['git','apply','--whitespace=error',str(patch)],cwd=tree,check=True)
    shutil.copyfile(baseline.HERE/'week_test.go.in',tree/'proactive_week_test.go')
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(root/'replay.test'),'.'],
                   cwd=tree,env=baseline.ENV,check=True,timeout=600)


def read(name):
    return json.loads((DATA/name).read_bytes())


def run(root, bars, suite):
    cases = read('trades.json')['cases']
    payload = [dict(Opened=t['opened'], Closed=t['closed'], Paid=float(t['paid']), Qty=t['qty'], Tick=float(t['tick']),
                    Bars=[dict(End=end, High=float(h), Close=float(c)) for end,h,c,_ in seq])
               for t,seq in zip(cases,bars,strict=True)]
    names = ['TestWeekTrace']
    if suite:
        names += (HERE/'tests.txt').read_text().split()
    ensure(len(names)==len(set(names)) and all(re.fullmatch('Test[A-Za-z0-9_]+',s) for s in names),'test list')
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    proc = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/'replay.test'),
                           '-test.run=^('+'|'.join(names)+')$','-test.timeout=3m','-test.v'],
                          cwd=root,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                          input=json.dumps(payload).encode(),capture_output=True,timeout=210)
    out = proc.stdout.decode(errors='replace')
    passed = re.findall(r'(?m)^\s*--- PASS: ([^ ]+) ', out)
    failed = re.findall(r'(?m)^\s*--- (?:SKIP|FAIL): ([^ ]+) ',out)
    ensure(proc.returncode==0 and not failed and set(names)=={s for s in passed if '/' not in s}
           and 'DATA RACE' not in out, 'Tests failed or skipped '+str(failed[:4]))
    row, = [json.loads(s[5:]) for s in out.splitlines() if s.startswith('week ')]
    ensure([r['Minutes'] for r in row]==list(map(len,bars)),'missing minutes')
    return row,dict(tests=len(names),checks=len(passed),guard=sum(s.startswith('TestLabGuard') for s in passed),
                    skipped=0,race=True,network=False)


def compare(root):
    cases = read('trades.json')['cases']
    bars = read('minutes.json')
    matched = []
    for seq,c in zip(bars,read('decisions.json'),strict=True):
        missing = set(c['withoutMatchingMinute'])
        keep = [b for i,b in enumerate(seq) if i not in missing]
        ensure(len(keep)==c['minutesWithDecision'] and len(keep)+len(missing)==len(seq),'alignment')
        matched.append(keep)
    all_rows,suite = run(root,bars,True)
    ensure(all_rows==read('trace.json'),'price rule changed')
    subset,_ = run(root,matched,False)
    def signal(r):
        if r['Signal']:
            return dict(kind=r['Signal'],at=r['First']['signal'])
    rows = [dict(index=t['index'],ticker=t['ticker'],strategy=t['number'],loss=float(t['net'])<0,
                 fullMinutes=a['Minutes'],matchedMinutes=b['Minutes'],all=signal(a),matched=signal(b))
            for t,a,b in zip(cases,all_rows,subset,strict=True)]
    losses = [r for r in rows if r['loss']]
    return dict(suite=suite,priceTraceUnchanged=True,full=sum(map(len,bars)),matched=sum(map(len,matched)),
                changed=[r['index'] for r in rows if r['all']!=r['matched']],
                lossChanged=[r['index'] for r in losses if r['all']!=r['matched']],
                lossNoSignal=[r['index'] for r in losses if not r['all']],
                executionAuthorized=False,validatedOOS=False,rows=rows)


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-cycle.') as d:
        root=Path(d)
        build(root)
        result=compare(root)
        write(Path(sys.argv[1]),result)
        print(json.dumps({k:v for k,v in result.items() if k!='rows'}))
