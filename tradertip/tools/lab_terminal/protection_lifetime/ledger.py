"""Match the confirmed local Sandbox journal to closed positions without saving identifiers."""
from base64 import b64encode
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE.parent/'protection_sessions'),str(HERE.parent/'protection_forward')]
from schedule import ns
from review import check_status, get, RELEASE, ensure, check_journal, START, FORWARD, settled, DATA
from tools.clean_build import workspace
from tools.lab_terminal.storage.stage import SOURCE_ARCHIVE, checked, stage

DATA_DIR=RELEASE.parents[1]/'runtime01/data'


def signature(h):
    ensure(h['schema']=='acknowledged-native-order-history-v1' and h['status']=='ready' and
           h['readOnly'] is True and h['recoveryBlocked'] is False and h['truncated'] is False and not h.get('issue')
           and h['legacyRecords']==h['beyondCheckpointBytes']==0 and type(h['prefixBytes']) is int and
           0<h['prefixBytes']<=64*2**20 and re.fullmatch('[0-9a-f]{64}',h['prefixSHA256']) and
           ns(h['capturedAt'])>=ns(h['checkpointSavedAt']),'incomplete checkpoint')
    seen=set()
    for row in h['rows']:
        key=row['orderId']
        ensure(key and row['id']=='history:'+key and key not in seen and row['readOnly'] is True and
               ns(row['lastRecordedAt'])<=ns(h['checkpointSavedAt']) and type(row['isBuy']) is bool and
               type(row['recordedDeltas']) is int and row['recordedDeltas']>0 and row['filledShares']>0,
               'inconsistent order history')
        seen.add(key)
    ensure(len(seen)==h['totalRecordedOrders']>0,'wrong order count')
    return (h['prefixBytes'],h['prefixSHA256'],h['rows'])


def journal(h,folder=DATA_DIR):
    size,pin,_=signature(h)
    ensure(folder.resolve()==folder and folder.is_dir(),'invalid history location')
    found=None
    for entry in folder.iterdir():
        if entry.name.startswith('.') or entry.is_symlink() or not entry.is_dir():
            continue
        path=entry/'engine_state.json.fills.jsonl'
        try:
            s=path.lstat()
        except FileNotFoundError:
            continue
        if not stat.S_ISREG(s.st_mode) or s.st_size!=size or path.resolve()!=path:
            continue
        with os.fdopen(os.open(path,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK),'rb') as f:
            now=os.fstat(f.fileno())
            ensure(os.path.samestat(s,now) and stat.S_ISREG(now.st_mode),'history changed')
            raw=f.read(size+1)
        if len(raw)==size and sha256(raw).hexdigest()==pin:
            ensure(found is None,'ambiguous checkpoint')
            found=raw
    ensure(found is not None,'no matching checkpoint')
    return found


def build(env):
    work=Path(env['TT_BUILD_DIR'])
    ensure(work.is_absolute() and work.name.startswith('build-') and Path(env['GOCACHE'])==work/'cache'
           and shutil.disk_usage(work).free>6*2**30,'private cache or free space')
    checked(RELEASE/'dashboard-r807-source.tar.gz',SOURCE_ARCHIVE)
    src=stage(work/'reader')
    body=(HERE.parent/'protection_trace/shares.go.in').read_text()
    marker='// The independent candle calendar'
    ensure(body.count(marker)==1,'history reader changed')
    (src/'points.go').write_text(body.split(marker)[0].rstrip()+'\n')
    shutil.copyfile(HERE/'stdin.go.in',src/'stdin.go')
    env=dict(env,GOENV='off',GOWORK='off',GOAUTH='off',GOPROXY='off',GOMAXPROCS='2',GOTOOLCHAIN='local')
    exe=work/'verify'
    for command in (['build','-buildvcs=false','-o',str(exe)],['vet']):
        subprocess.run(['go',*command,'-trimpath','-mod=readonly','-p','2','points.go','stdin.go'],
                       cwd=src,env=env,timeout=300,check=True)
    return exe


def invoke(exe,raw,trades,rows,*,expect_rejection=False):
    request=dict(journal=b64encode(raw).decode('ascii'),trades=trades,orders=[
        {k:r[k] for k in ('orderId','recordedDeltas','isBuy','filledShares','ticker')} for r in rows])
    policy='(version 1)(allow default)(deny network*)(deny file-write*)'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(exe)],cwd=exe.parent,env=dict(
        PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(exe.parent)),input=json.dumps(request,allow_nan=False).encode(),
        timeout=90,capture_output=True)
    if expect_rejection:
        ensure(p.returncode==3 and not p.stdout and not p.stderr,'expected explicit rejection')
        return
    ensure(p.returncode==0 and not p.stderr,'ledger verification failed')
    return json.loads(p.stdout)


def select(trades,week):
    lower=ns(START if week else FORWARD)
    selected=[]
    for t in trades:
        if t['strategy'].startswith('Sandbox QA '):
            continue
        a,b=ns(t['entryTime']),ns(t['exitTime'])
        if b<lower or (week and a>=ns(FORWARD)):
            continue
        ensure(a>=lower and a<b and (not week or b<ns(FORWARD)),'cross-period position requires review')
        settled(t)
        selected.append(t)
    selected.sort(key=lambda t:ns(t['entryTime']))
    if week:
        cases=json.loads((DATA/'trades.json').read_bytes())['cases']
        ensure(len(cases)==len(selected)==20,'control week changed')
        for ref,t in zip(cases,selected,strict=True):
            p=settled(t)
            ensure((ns(ref['opened']),ns(ref['closed']))==(ns(t['entryTime']),ns(t['exitTime'])) and
                   all(ref[k]==p[k] for k in ('ticker','number','qty','exit')) and
                   all(str(p[k])==ref[k] for k in ('gross','fees','net')),'control trade mismatch')
    return selected


def negative_checks(exe,raw,selected,rows):
    # Reject inconsistent input in memory. A crash or parse error is not a pass.
    altered=dict(rows[0],recordedDeltas=rows[0]['recordedDeltas']+1)
    trial=selected[:1]
    cases=((raw[:-1],trial,rows), (raw,trial,rows[1:]),
           (raw,trial,[altered,*rows[1:]]), (raw,trial*2,rows))
    for data,book,orders in cases:
        invoke(exe,data,book,orders,expect_rejection=True)
    return len(cases)


def collect(week,verify):
    state=check_status(get('execution/status'))
    trades=get('analytics/trades')
    check_journal(trades,get('analytics?group=strategy'))
    selected=select(trades,week)
    if not selected:
        ensure(not week and get('analytics/trades')==trades and check_status(get('execution/status'))==state,
               'state changed')
        return []
    with workspace() as env:
        exe=build(env)
        h=get('orders')['recordedHistory']
        raw=journal(h)
        points=invoke(exe,raw,selected,h['rows'])
        result=verify(selected,points)
        if week:
            result['rejectedControls']=negative_checks(exe,raw,selected,h['rows'])
        after=get('orders')['recordedHistory']
        ensure(signature(h)==signature(after) and journal(after)==raw and get('analytics/trades')==trades
               and check_status(get('execution/status'))==state,'state changed during audit')
    return result
