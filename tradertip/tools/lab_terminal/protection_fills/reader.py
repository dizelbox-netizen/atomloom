"""Link the offline coverage reader to an independently verified, complete runtime chain."""
from pathlib import Path
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
sys.path.insert(0,str(Path(__file__).resolve().parent))
from proof import HERE, audit, ensure, write, build_environment

def stage(root):
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz',audit.SOURCE_ARCHIVE)
    src=audit.stage(root/'reader')
    for patch in (audit.baseline.HERE/'protection.patch',audit.HERE/'cycle.patch',HERE.parent/'protection_quotes/quotes.patch'):
        subprocess.run(['git','apply','--whitespace=error',str(patch)],cwd=src,check=True)
    cov=HERE.parent/'protection_coverage'
    code=(cov/'coverage.go.in').read_text()
    for mark,addition in [
        ('type protectionCoverage struct {','\n\tsales []labCashAttempt'),
        ('\t\tm.Attempts++',r'''
        if len(outcomes)<2 || outcomes[0].Actions[0].Reason!=c.candidates[index].Reason {
            return fmt.Errorf("changed sale reason")
        }
        d:=c.decision
        a.sales=append(a.sales,labCashAttempt{
            session:d.Session, code:d.CodeID, cycle:d.Cycle, decision:d.Envelope.Digest,
            action:fmt.Sprintf("%s/execution/%d",d.Cycle,index),
            at:d.At, attempted:outcomes[0].At, entered:s.Entered, ticker:ticker,
            reason:c.candidates[index].Reason,qty:s.Qty,limit:x.Limit,
        })''')]:
        ensure(code.count(mark)==1,'unexpected coverage reader')
        code=code.replace(mark,mark+addition)
    (src/'guard_coverage.go').write_text(code)
    shutil.copyfile(cov/'coverage_test.go.in',src/'guard_coverage_test.go')
    for key in ('binding','cash','binding_test'):
        shutil.copyfile(HERE/(key+'.go.in'),src/('guard_'+key+'.go'))
    subprocess.run(['gofmt','-w','guard_coverage.go'],cwd=src,check=True)
    return src

def compile_offline(src,args,env):
    # Guard the service reserve throughout the build, including other disk users.
    end=time.monotonic()+600
    with subprocess.Popen(['go',*args],cwd=src,env=env,start_new_session=True) as p:
        while p.poll() is None:
            if time.monotonic()>end or shutil.disk_usage(src).free<4.16*2**30:
                try:
                    os.killpg(p.pid,signal.SIGTERM)
                except ProcessLookupError:
                    pass
                raise ValueError('time or disk reserve reached')
            time.sleep(.25)
        ensure(p.returncode==0,'build failed')

def check(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'insufficient disk reserve')
    src=stage(root)
    env=build_environment(root,audit.baseline.ENV)
    for args in (['vet','-p','2','-mod=readonly','.'],
                 ['test','-c','-race','-trimpath','-ldflags=-s -w','-p','1','-mod=readonly','-o',str(root/'checks.test'),'.']):
        compile_offline(src,args,env)
    required=(HERE.parent/'protection_quotes/tests.list').read_text().split()
    names=sorted(set(required+['TestLabCashGuard','TestCoverageOnSealedData']))
    ensure(all(re.fullmatch('Test[A-Za-z0-9_]+',s) for s in names),'test names')
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/'checks.test'),'-test.v',
                      '-test.run=^('+'|'.join(names)+')$', '-test.timeout=4m'],cwd=root,capture_output=True,
                      text=True,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),timeout=260)
    output=p.stdout+p.stderr
    errors=re.findall(r'(?m)^\s*--- (?:SKIP|FAIL): (Test[\w/]+)',output)
    if p.returncode!=0:
        print([m for m in output.splitlines() if 'guard_binding_test.go:' in m or m.startswith('panic: testing:')][:4])
    ensure(p.returncode==0 and not errors and 'DATA RACE' not in output,'failed tests '+str(errors[:6]))
    passes=re.findall(r'(?m)^\s*--- PASS: (Test\S+) ',output)
    ensure(sorted(x for x in passes if '/' not in x)==names and len(set(passes))==len(passes),'incomplete suite')
    binding=sorted(x.split('/')[1] for x in passes if x.startswith('TestLabCashGuard/'))
    coverage=sum(x.startswith('TestCoverageOnSealedData/') for x in passes)
    ensure(len(binding)==29 and coverage==28,'binding coverage')
    return dict(stand='synthetic',functions=len(names),checks=len(passes),coverage=coverage,
                joins=binding,race=True,vet=True,skipped=0,installed=False,executionAuthorized=False)

if __name__=='__main__':
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-binding.') as tmp:
        r=check(Path(tmp))
        write(Path(sys.argv[1])/'reader.json',r)
        print('Проверки',r['checks'],'сверки',len(r['joins']))
