"""Reconcile a generated split sale and its actual checks after journal rotation."""
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal as D
from pathlib import Path
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parent))
from prepare import HERE,LAB,DOC,stage,tests,prepare,ENV,joined,co,p,prev,replace,ensure,apply,source_id

NAME='TestProtectionTransition'
CHECK='TestEarlierSegments'
FOCUS=['TestLabGuardCycle','TestLabAccountRetryBudget','TestInternalRetryBudget',
       'TestLabTraceClock','TestLabTraceIncomplete','TestLabTraceInvalid','TestLabTraceWriteFailure',
       'TestLabCashGuard','TestCoverageOnSealedData','TestLabShareHistory','TestLabShareCoverage']
SUITE=(LAB/'protection_quotes/tests.list').read_text().split()
ensure(len(SUITE)==len(set(SUITE))==161 and all(re.fullmatch('Test[A-Za-z0-9]+',t) for t in SUITE),'scope')
PRIOR=sorted(set(SUITE)-set(FOCUS))


def fixtures(root,work):
    with tempfile.TemporaryDirectory(dir=work) as folder:
        src=Path(folder)/'r807'
        shutil.copytree(work/'reader/source',src)
        shutil.copyfile(HERE/'original_test.go.in',src/'original_test.go')
        tests(src,root/'original.test')
    src=root/'stand'
    shutil.copytree(work/'forward/source',src)
    joined['fixture'](src)
    file=src/'transition_test.go'
    mark='// For each corruption use a fresh copy.'
    file.write_text(replace(file.read_text(),mark,
        'testAdjacent(t,at,bids,path,first,next,previousName,code,closedSales,expected)\n'+mark))
    with tempfile.TemporaryDirectory(dir=root) as d:
        reader=prev['reader'].stage(Path(d))
        apply(reader,'protection_settlement/settlement.patch')
        for stem in ('coverage','coverage_test','binding','cash','binding_test'):
            f=reader/('guard_'+stem+'.go')
            shutil.copyfile(f,src/f.name)
    for stem in ('shares','shares_test'):
        shutil.copyfile(LAB/('protection_trace/'+stem+'.go.in'),src/('guard_'+stem+'.go'))
    file=src/'guard_coverage_test.go'
    file.write_text(replace(file.read_text(),'r.LabProtection = nil','r.LabProtection, r.LabTiming = nil, nil'))
    file=src/'guard_coverage.go'
    text=replace(file.read_text(),'type protectionCoverage struct {','type protectionCoverage struct {\n history *shareHistory')
    mark='if s.Qty != x.Shares || c.decision.At.Before(s.Entered) {'
    file.write_text(replace(text,mark,'''if a.history!=nil {
        if event.LabTiming==nil || event.LabTiming.Account==nil {return fmt.Errorf("no timed account")}
        qty,ok:=a.history.stable(event.LabTiming.Account.Started,x.At)
        if !ok {return fmt.Errorf("ambiguous holding")}
        s.Qty=qty
    }
    '''+mark))
    for stem in ('bridge','cross_test'):
        shutil.copyfile(HERE/(stem+'.go.in'),src/(stem+'.go'))
    budget=(LAB/'protection_recovery/delay_test.go.in').read_text()
    start=budget.index('func TestLabAccountRetryBudget')
    extra=budget[start:].replace('TestLabAccountRetryBudget','TestInternalRetryBudget').replace('codes.Unavailable','codes.Internal')
    (src/'retry_delay_test.go').write_text(budget+'\n'+extra)
    subprocess.run(['gofmt','-w','transition_test.go','bridge.go','cross_test.go','guard_coverage.go',
        'guard_coverage_test.go','retry_delay_test.go'],cwd=src,check=True)
    tests(src,root/'forward.test')
    print('Собраны проверяющие программы',flush=True)


def invoke(binary,folder,pin,names,phase='',path='',mode=''):
    readonly=not phase or phase=='legacy'
    policy='(version 1)(allow default)(deny network*)'
    policy+='(deny file-write*)' if readonly else f'(deny file-write* (require-not (subpath "{folder}")))'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',GORACE='atexit_sleep_ms=0',TMPDIR=str(folder),
             TEST_TRANSITION='isolated',TT_BOUNDARY='isolated',TRADERTIP_DECISION_PARAMETERS_CODE_ID=pin,
             PHASE=phase,PATH_CASE=path,MODE=mode)
    if names in (FOCUS,PRIOR):
        policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{folder}")))'
    result=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),'-test.v',
        '-test.run=^('+'|'.join(names)+')$','-test.timeout=7m'],cwd=folder,env=env,
        capture_output=True,text=True,timeout=440)
    out=result.stdout+result.stderr
    passed=re.findall(r'(?m)^\s*--- PASS: (\S+) ',out)
    if result.returncode or 'DATA RACE' in out or '--- SKIP:' in out or '--- FAIL:' in out:
        # Only these synthetic test logs are available in the isolated directory.
        print([line.strip()[:160] for line in out.splitlines() if re.match(
            r'^\s*(?:[a-z_]+_test.go:[0-9]+:|--- FAIL:|WARNING: DATA RACE|panic:|sandbox-exec:)', line)][:9],flush=True)
        raise ValueError('offline case failed '+phase+' '+path+' '+mode)
    ensure(len(passed)==len(set(passed)) and set(names)=={s for s in passed if '/' not in s},'missing tests')
    return out,passed


def account(root,source,case):
    path,kind,timing,manual=case
    ensure(timing=='same','unexpected timing')
    mode=kind+'_same_'+('manual' if manual else 'auto')
    key=path+'_'+mode
    bid=D('100.70') if path=='peak' else D('99.83')
    first=0 if kind=='wait' else 2
    price=first*bid+(5-first)*(bid+D('.05'))
    cash=format(D('9499.75')+price*D('.9995'),'.8f')
    expected=['buy 5 1 5 9499.75000000 1','arm 6 0 5 9499.75000000 2',
              'legacy rejected',f'send 1 0 {cash} 5 {str(manual).lower()}']
    with tempfile.TemporaryDirectory(dir=root,prefix='account-') as d:
        w=Path(d)
        sealed={}
        for phase,receipt in zip(('buy','arm','legacy','send'),expected,strict=True):
            old=phase in ('buy','legacy')
            name='original' if old else 'forward'
            before=prev['inventory'](w)
            out,_=invoke(root/(name+'.test'),w,stage.BINARY if old else source,[NAME],
                         phase,path,mode if phase=='send' else 'control')
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[receipt],'bad transition')
            after=prev['inventory'](w)
            ensure(all(after.get(f)==v for f,v in sealed.items()),'modified earlier records')
            if phase=='legacy':
                ensure(before==after,'legacy wrote data')
            else:
                files={f:v for f,v in after.items() if f.startswith('segment-'+phase+'/')}
                ensure(sum(f.endswith('/events.jsonl') for f in files)==(3 if phase=='send' else 1),'segment count')
                sealed.update(files)
        [row]=re.findall(r'(?m)^joined (\d+ \d+ \d+ \d+ \d+)$',out)
        initial,later,follow,evaluated,mutations=map(int,row.split())
        ensure(initial==first and later==5-first and follow>=1 and mutations==20+int(path=='rebound'),'wrong sale summary')
        for name,pin in [('original',stage.BINARY),('forward',source)]:
            invoke(root/(name+'.test'),w,pin,[CHECK])
        ensure(prev['inventory'](w)==after,'reader changed the account')
    ensure(not w.exists(),'account was not removed')
    print('Проверен сценарий',key,flush=True)
    return key,dict(initial=initial,added=later,postChecks=follow,evaluated=evaluated,
                    invalid=mutations,orders=1,sales=1,cashRub=cash)


def unresolved(root,code,case):
    path,kind,timing,manual=case
    ensure(kind=='lost' and timing=='restart','unknown failed attempt')
    mode='lost_restart_'+('manual' if manual else 'auto')
    key=path+'_'+mode
    price=D('100.70') if path=='peak' else D('99.83')
    cash=format(D('9499.75')+5*price*D('.9995'),'.8f')
    with tempfile.TemporaryDirectory(dir=root,prefix='account-') as d:
        w=Path(d)
        prior={}
        sealed={}
        for step in ('buy','arm','send','settle','again'):
            old=step=='buy'
            out,_=invoke(root/('original.test' if old else 'forward.test'),w,stage.BINARY if old else code,
                         [NAME],step,path,'control' if step in ('buy','arm') else mode)
            expected={'buy':'buy 5 1 5 9499.75000000 1','arm':'arm 6 0 5 9499.75000000 2',
                      'send':f'send 1 0 {cash} 4 {str(manual).lower()}',
                      'settle':f'settle 0 0 {cash} 5 {str(manual).lower()}',
                      'again':f'again 0 0 {cash} 6 {str(manual).lower()}'}[step]
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[expected],'lost response behavior')
            current=prev['inventory'](w)
            ensure(all(current.get(k)==v for k,v in sealed.items()),'modified sealed session')
            records={k:v for k,v in current.items() if k.startswith('segment-'+step+'/')}
            ensure(sum(k.endswith('/events.jsonl') for k in records)==(2 if step=='send' else 1),'lost journal')
            if step in ('settle','again'):
                ensure(not any(k.endswith('/opening.json') for k in records),'unconfirmed account opening')
                for k in ('engine.json.fills.jsonl','engine.json.submissions.jsonl','order.json',
                          'engine.json.entry-preflights.jsonl','engine.json.runtime-settings.json'):
                    ensure(prior[k]==current[k],'unverified fill or repeated request')
            sealed.update(records)
            prior=current
    ensure(not w.exists(),'unresolved account remains')
    print('Проверена потеря ответа',key,flush=True)
    return key,dict(cashRub=cash,requests=1,confirmed=0,brokerShares=0,localShares=5,reviewRequired=True)


def run(work,version,code):
    ensure(source_id(prev['inventory'](work/'forward/source'))==version and
           stage.digest((work/'forward.dashboard').read_bytes())==code,'changed program')
    with tempfile.TemporaryDirectory(dir=work,prefix='join-') as folder:
        root=Path(folder)
        fixtures(root,work)
        all_passed=set()
        for names in (FOCUS,PRIOR):
            with tempfile.TemporaryDirectory(dir=root) as scratch:
                _,passed=invoke(root/'forward.test',Path(scratch),code,names)
            ensure(not all_passed.intersection(passed),'duplicate regression')
            all_passed.update(passed)
            print('Пройдено проверок',len(passed),flush=True)
        ensure(len(all_passed)==728,'suite count')
        cases=[c for c in p['CASES'] if c[2]=='same']
        first=account(root,code,cases[0])
        with ThreadPoolExecutor(2) as pool:
            records=dict([first,*pool.map(lambda c:account(root,code,c),cases[1:])])
            lost=dict(pool.map(lambda c:unresolved(root,code,c),[c for c in p['CASES'] if c[1]=='lost']))
        ensure(len(records)==12 and not list(root.glob('account-*')),'case count')
        totals={name:sum(t==name or t.startswith(name+'/') for t in all_passed) for name in FOCUS}
        ensure(totals['TestLabAccountRetryBudget']==totals['TestInternalRetryBudget']==19,'retry budget')
        ref=json.loads((DOC.parent/'protection-pending-2026-12-20/checks.json').read_bytes())
        ensure(all(v['cashRub']==ref['cases'][k]['cashRub'] for k,v in records.items()),'financial regression')
        ensure(len(lost)==4 and all(v['cashRub']==ref['cases'][k]['cashRub'] and ref['cases'][k]['reviewRequired']
                                  for k,v in lost.items()),'incorrect unconfirmed amount')
    ensure(not root.exists(),'test directory remains')
    return dict(source=version,program=code,original=stage.SOURCE,checks=totals,accounts=records,
                unresolved=lost,totalChecks=len(all_passed),regressions=len(PRIOR),
                race=True,vet=True,installed=False,network=False,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    args=sys.argv[1:]
    work=Path(os.environ['TT_BUILD_DIR'])
    ensure(work.is_absolute() and Path(ENV['GOCACHE'])==work/'cache' and work.name.startswith('build-'),'private cache')
    if args in ([],['--save']):
        pins=prepare(work)
    else:
        ensure(len(args)==3 and args[0] in ('check','save') and all(re.fullmatch('[0-9a-f]{64}',s) for s in args[1:]),'options')
        pins=args[1:]
    result=run(work,*pins)
    raw=(json.dumps(result,indent=2,sort_keys=True)+'\n').encode()
    f=DOC/'joined.json'
    if args and args[0] in ('save','--save'):
        with f.open('xb') as out:
            out.write(raw)
    elif not args or f.exists():
        ensure(raw==f.read_bytes(),'different outcome')
    print('Сверены исполнения и остатки на тестовых счетах.')
