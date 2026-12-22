"""Compare synthetic partial executions with three independently supplied views."""
from decimal import Decimal
from pathlib import Path
import json
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
b=runpy.run_path(str(HERE/'build.py'))
q,prev,stage,ensure=(b[k] for k in ('q','prev','stage','ensure'))
MODULES={'partial_fee_review.go':'review.go.in','partial_fee_review_test.go':'review_test.go.in'}


def join(results):
    ref=stage.ROOT/'docs/ui-audit/evidence/protection-cancel-2026-12-20/checks.json'
    tests=json.loads(ref.read_bytes())['cases']['fixed']
    selected={}
    for k,case in tests.items():
        if case['again']['confirmedFee']:
            continue
        path,mode,reason=k.split('_')
        ensure(path in results and mode in ('auto','manual') and reason in ('nofee','feeidentity'),'scope')
        row=results[path]
        for phase in ('settle','again'):
            item=case[phase]
            ensure(item['buyDenied'] and item['uncertain']==(reason=='feeidentity') and
                   not item['confirmedFee'] and item['sold']==3 and item['deltas']==2,'prior case')
            for raw,field in [('cash','cash'),('fee','recorded'),('brokerFee','observed'),('notional','notional')]:
                ensure(Decimal(item[raw])==Decimal(row[field]),'old amount differs')
        selected[k]=dict(difference=row['difference'],entryDenied=True,uncertain=reason=='feeidentity')
    ensure(len(selected)==8,'eight references')
    return selected


def run(binary,path):
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{path}")))'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(path),GORACE='atexit_sleep_ms=0')
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),'-test.run=^Test','-test.v','-test.timeout=2m'],
                      cwd=path,env=env,text=True,capture_output=True,timeout=140)
    log=p.stdout+p.stderr
    if p.returncode or any(w in log for w in ('--- FAIL:', '--- SKIP:', 'DATA RACE','panic:')):
        print([s.strip()[:135] for s in log.splitlines() if 'partial_fee_review_test.go:' in s or
               s.startswith(('panic:','sandbox-exec:','--- FAIL:','WARNING: DATA RACE'))][:8],flush=True)
        raise ValueError('fixture failure')
    return log


def verify(root,env,original):
    src=root/'base'/'source'
    hashes={}
    for dest,name in MODULES.items():
        data=(HERE/name).read_bytes()
        hashes['internal/reconciliation/'+dest]=stage.digest(data)
        (src/'internal/reconciliation'/dest).write_bytes(data)
    binary=b['build'](root,env,'review')
    with tempfile.TemporaryDirectory(dir=root,prefix='review-') as d:
        log=run(binary,Path(d))
    ensure(not Path(d).exists(),'temporary account')
    tests=prev['passes'](log)
    fresh=[s for s in tests if s.startswith('TestPartialFeeReview')]
    ensure(len(original)==85 and sorted(tests)==sorted(original+fresh) and len(fresh)==55,'test scope')
    report={}
    for line in log.splitlines():
        if line.startswith('feeReview '):
            _,path,recorded,observed,difference,notional,cash=line.split()
            ensure(path not in report and Decimal(observed)-Decimal(recorded)==Decimal(difference)==Decimal('.01'),'totals')
            report[path]=dict(recorded=recorded,observed=observed,difference=difference,notional=notional,cash=cash)
    ensure(set(report)=={'peak','rebound'},'both paths')
    files=prev['inventory'](src)
    ensure(all(files.pop(k)==v for k,v in hashes.items()) and q['source_id'](files)==stage.SOURCE,'source changed')
    return dict(archive=stage.SOURCE_ARCHIVE,source=stage.SOURCE,modules=hashes,tests=fresh,baseline=original,
                results=report,cases=join(report),readOnly=True,installed=False,mayClearHolds=False,executionAuthorized=False)


def main(dest):
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-fee-review-') as folder:
        root=Path(folder)
        env=q['co']['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
            CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
        result=verify(root,env,b['baseline'](root,env))
    ensure(not Path(folder).exists(),'private cache')
    prev['write'](dest/'checks.json',result)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,q['co']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    main(Path(sys.argv[1]))
