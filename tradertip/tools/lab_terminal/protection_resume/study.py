"""Observe a synthetic order across fresh engine processes. No live inputs."""
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal as D
from pathlib import Path
import base64
import json
import re
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parent))
from build import DOC,prior,prev,stage,ensure,code,check,build,ref,observer

FINANCIAL={'Checkpoint':'','Fills':'.fills.jsonl','Submissions':'.submissions.jsonl',
           'Preflights':'.entry-preflights.jsonl'}
SESSION={'Events':'events.jsonl','Profiles':'parameter-profiles.jsonl','Opening':'opening.json'}


def capture(w,step):
    folder=w/('segment-'+step)
    if step=='send':
        [folder]=folder.glob('segments/????-??-??/000002')
    frame={k:(w/('engine.json'+v)).read_bytes() for k,v in FINANCIAL.items()}
    frame.update({k:(folder/v).read_bytes() for k,v in SESSION.items()})
    return frame


def stamp(frame):
    return stage.digest(''.join(stage.digest(frame[k]) for k in FINANCIAL).encode())


def read_only(root,w,frames,path,witness,first):
    def encode(frame):
        return dict(CodeID=code,**{k:base64.b64encode(v).decode() for k,v in frame.items()})
    packet=dict(Before=encode(frames[0]),After=encode(frames[1]),Path=path,First=first,Witness=witness)
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',GORACE='atexit_sleep_ms=0',TMPDIR=str(w),
             TT_BOUNDARY='isolated',TRADERTIP_DECISION_PARAMETERS_CODE_ID=code)
    out=subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
            str(root/'restart.test'),'-test.v','-test.run=^TestResumedProtection$','-test.timeout=4m'],
            cwd=w,env=env,input=json.dumps(packet),capture_output=True,text=True,timeout=255)
    logs=out.stdout+out.stderr
    if out.returncode or 'DATA RACE' in logs or '--- PASS: TestResumedProtection ' not in logs:
        print([s.strip()[:105] for s in logs.splitlines() if 'restart_checks_test.go:' in s or
               s.startswith(('panic:','sandbox-exec:','WARNING: DATA RACE'))][:3],flush=True)
        raise ValueError('observer failed')
    [receipt]=re.findall(r'(?m)^resumed (\d+ \d+ \d+ \d+ \d+ \d+)$',logs)
    initial,added,follow,evaluated,errors,identities=map(int,receipt.split())
    ensure(initial==first and added==5-first and (follow==0)==witness['Early'] and
           (errors,identities)==(13,5),'unknown observer result')
    return dict(initial=initial,added=added,postChecks=follow,evaluated=evaluated,
                rejected=errors,identityTests=identities,orders=1,sales=1,early=witness['Early'])


def observe(root,case):
    path,kind,timing,manual=case
    mode='_'.join((kind,timing,'manual' if manual else 'auto'))
    key=path+'_'+mode
    bid=D('100.70' if path=='peak' else '99.83')
    first={'wait':0,'split':2,'status':2}[kind]
    total=first*bid+(5-first)*(bid+D('.05'))
    def cash(amount):
        return format(D('9499.75')+amount*D('.9995'),'.8f')
    flag=str(manual).lower()
    expected={'buy':'buy 5 1 5 9499.75000000 1','arm':'arm 6 0 5 9499.75000000 2',
              'send':f'send 1 {5-first} {cash(first*bid)} 4 {flag}',
              'settle':f'settle 0 0 {cash(total)} 5 {flag}',
              'again':f'again 0 0 {cash(total)} 6 {flag}'}
    with tempfile.TemporaryDirectory(dir=root,prefix='account-') as directory:
        w=Path(directory)
        # Brand-new synthetic account with an owned, initially empty hold journal.
        holds=w/'engine.json.holds.jsonl'
        holds.touch(mode=0o600,exist_ok=False)
        sealed={}
        frames=[]
        witness={'Early':timing=='early'}
        for step,receipt in expected.items():
            old=step=='buy'
            before=prev['inventory'](w)
            out,_=prior['invoke'](root/('original.test' if old else 'restart.test'),w,
                stage.BINARY if old else code,[prior['NAME']],step,path,
                'control' if step in ('buy','arm') else mode)
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[receipt],'transition '+key+' '+step)
            after=prev['inventory'](w)
            ensure(holds.read_bytes()==b'' and before[holds.name]==after[holds.name],'hold source changed')
            ensure(all(after.get(f)==v for f,v in sealed.items()),'rewritten journal')
            logs={k:v for k,v in after.items() if k.startswith('segment-'+step+'/')}
            ensure(sum(k.endswith('/events.jsonl') for k in logs)==(2 if step=='send' else 1),'segment count')
            sealed.update(logs)
            keep=[]
            if step in ('send','settle','again'):
                keep+=['engine.json.runtime-settings.json','engine.json.entry-preflights.jsonl']
            if step in ('settle','again'):
                keep+=['engine.json.submissions.jsonl']
            if step=='again':
                keep+=['engine.json.fills.jsonl','order.json']
            ensure(all(after[k]==before[k] for k in keep),'modified financial evidence')
            if step in ('send','settle'):
                frames.append(capture(w,step))
            if step=='send':
                witness['Sent']=stamp(frames[0])
            elif step=='settle':
                [(loaded,synced)]=re.findall(r'(?m)^boundary ([0-9a-f]{64}) ([0-9a-f]{64})$',out)
                ensure(loaded==witness['Sent'],'different startup bytes')
                witness.update(Loaded=loaded,Synced=synced)
        result=read_only(root,w,frames,path,witness,first)
        ensure(after==prev['inventory'](w),'observer changed account')
    ensure(not w.exists(),'cannot remove account')
    print('Проверен',key,flush=True)
    return key,dict(**result,cashRub=cash(total),commissionRub=format((D(500)+total)*D('.0005'),'.8f'),
                    realizedRub=format(D(cash(total))-10000,'.8f'))


def run(root):
    cases=[c for c in prior['p']['CASES'] if c[2]!='same']
    outcomes=[c for c in cases if c[1]!='lost']
    pending=[c for c in cases if c[1]=='lost']
    expected=json.loads((DOC.parent/'protection-pending-2026-12-20/checks.json').read_bytes())['cases']
    with ThreadPoolExecutor(2) as pool:
        sales={}
        failures=[]
        futures=[(c,pool.submit(observe,root,c)) for c in outcomes]
        for case,f in futures:
            try:
                name,row=f.result()
                sales[name]=row
            except (ValueError,RuntimeError) as exc:
                print('Проверка не прошла',case,str(exc)[:80],flush=True)
                failures.append(case)
        ensure(not failures,'failed cases '+str(failures))
        gaps=dict(pool.map(lambda c:prior['unresolved'](root,code,c),pending))
    ensure(len(sales)==20 and sum(v['early'] for v in sales.values())==8 and
           len(gaps)==4 and gaps==ref['unresolved'],'unreconciled orders')
    for k,v in sales.items():
        r=expected[k]
        ensure(all(v[field]==r[field] for field in ('cashRub','realizedRub','commissionRub')) and
               r['localSales']==v['sales']==1 and r['localShares']==0 and not r['reviewRequired'],
               'different settlement')
    ensure(not list(root.glob('account-*')) and not list(root.glob('observer-*')),'unused files')
    return dict(accounts=sales,unresolved=gaps,program=code,original=stage.SOURCE,source=ref['source'],
                readOnlyObserver=True,network=False,installed=False,executionAuthorized=False,
                validatedOOS=False,vet=True,race=True)


if __name__=='__main__':
    args=sys.argv[1:]
    if args in ([],['--save']):
        build()
    root=check()
    if args==['test']:
        observer(root)
    elif args==['sample']:
        with ThreadPoolExecutor(2) as pool:
            print(dict(pool.map(lambda t:observe(root,('peak','split',t,False)),('restart','early'))))
    elif args in ([],['--save'],['verify'],['save']):
        if args in ([],['--save']):
            observer(root)
        results=run(root)
        raw=(json.dumps(results,sort_keys=True,indent=2)+'\n').encode()
        target=DOC/'restart.json'
        if args in (['save'],['--save']):
            with target.open('xb') as file:
                file.write(raw)
        else:
            ensure(target.read_bytes()==raw,'different results')
        print('Проверены 20 исполнений после перезапуска и 4 потери ответа.')
    else:
        raise ValueError('unknown mode')
