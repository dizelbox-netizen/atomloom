"""Check the offline reader with closed test journals and replay two sets of minutes."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_cycle'))
import audit
from audit import DATA,ensure,write


def build(root):
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz',audit.SOURCE_ARCHIVE)
    tree=audit.stage(root/'reader')
    for p in (audit.baseline.HERE/'protection.patch',audit.HERE/'cycle.patch'):
        subprocess.run(['git','apply','--whitespace=error',str(p)],cwd=tree,check=True)
    shutil.copyfile(audit.baseline.HERE/'week_test.go.in',tree/'proactive_week_test.go')
    for stem in ('coverage','coverage_test'):
        shutil.copyfile(HERE/(stem+'.go.in'),tree/('guard_'+stem+'.go'))
    for args in (['vet','-p','2','-mod=readonly','.'],
                 ['test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(root/'replay.test'),'.']):
        subprocess.run(['go',*args],cwd=tree,env=audit.baseline.ENV,timeout=600,check=True)


def verify(root,document):
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/'replay.test'),'-test.v',
                      '-test.run=^TestCoverageOnSealedData$','-test.timeout=3m'],
                     cwd=root,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                     capture_output=True,text=True,timeout=200)
    tests=re.findall(r'(?m)^\s*--- PASS: TestCoverageOnSealedData/(\w+) ',p.stdout)
    ensure(p.returncode==0 and not re.search('--- (SKIP|FAIL):|DATA RACE',p.stdout+p.stderr)
           and len(set(tests))==len(tests)==28,'coverage tests')
    evidence={}
    for line in p.stdout.splitlines():
        if line.startswith('coverage '):
            _,key,raw=line.split(' ',2)
            ensure(key in tests and key not in evidence,'duplicate scenario')
            evidence[key]=json.loads(raw)
    ensure(len(evidence)==14 and all(r['Fills'] is None for r in evidence.values()),'fill inference')
    data=json.loads(document.read_bytes())
    reference=json.loads((DATA.parent/'protection-cycle-2026-12-20/replay.json').read_bytes())
    original=audit.compare(root)
    ensure(original==reference,'regression')
    minutes=audit.read('minutes.json')
    replay={}
    for name in ('within','overlap'):
        bars=[[seq[i] for i in row[name]] for seq,row in zip(minutes,data['rows'],strict=True)]
        rows,_=audit.run(root,bars,False)
        changed=[]
        for before,after in zip(original['rows'],rows,strict=True):
            signal=dict(at=after['First']['signal'],kind=after['Signal']) if after['Signal'] else None
            if signal!=before['all']:
                changed.append(dict(index=before['index'],loss=before['loss'],before=before['all'],after=signal))
        replay[name]=dict(minutes=sum(map(len,bars)),changed=changed)
    return dict(regression=original['suite'],readerTests=sorted(tests),measures=evidence,replay=replay,
                executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-coverage.') as d:
        root=Path(d)
        build(root)
        result=verify(root,Path(sys.argv[1]))
        write(Path(sys.argv[2]),result)
        print('verified',len(result['readerTests']),result['replay'])
