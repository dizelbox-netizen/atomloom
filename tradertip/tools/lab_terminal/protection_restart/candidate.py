"""Build the dashboard itself from pinned r807, without any offline readers or fixtures."""
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
proof=runpy.run_path(str(HERE/'proof.py'))
from tools.lab_terminal.storage import stage
from tools.clean_build import build_environment
reader,ensure,write=proof['reader'],proof['ensure'],proof['write']
PATCHES=('proactive_week/protection.patch','protection_cycle/cycle.patch','protection_quotes/quotes.patch',
         'protection_settlement/rebuy.patch','protection_recovery/account.patch','protection_restart/activation.patch')


def build(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    src=stage.stage(root/'tree')
    original=json.loads((src.parent/'dashboard-r807-source-files.json').read_bytes())
    env=build_environment(root,dict(reader.audit.baseline.ENV,CGO_ENABLED='1'))
    worker=subprocess.check_output(['go','list','-trimpath','-mod=readonly','-export','-f','{{.BuildID}}',
                                    './internal/minutetrial'],cwd=src,env=env,timeout=480)
    ensure(stage.digest(worker.strip())==stage.WORKER,'unexpected worker identity')
    binary=root/'dashboard'
    def compile_dashboard():
        reader.compile_offline(src,['build','-trimpath','-mod=readonly','-buildvcs=false','-ldflags',
                                   '-X tradertip/internal/minutetrial.replayBuildSHA256='+stage.WORKER,
                                   '-o',str(binary),'.'],env)
        digest=stage.digest(binary.read_bytes())
        output=subprocess.check_output(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
                                        str(binary),'--worker-implementation'],text=True,timeout=12,cwd=root,
                                       env=dict(PATH='/usr/bin:/bin',TMPDIR=str(root),GOMAXPROCS='2'))
        binary.unlink()
        ensure(output.strip()==stage.WORKER,'different minute calculator')
        return digest
    ensure(compile_dashboard()==stage.BINARY,'r807 binary not reproduced')
    print('Исходная программа совпала с r807.',flush=True)
    changes={}
    for name in PATCHES:
        patch=(HERE.parent/name).read_bytes()
        changes[name]=stage.digest(patch)
        subprocess.run(['git','apply','--whitespace=error','-'],input=patch,cwd=src,check=True)
    def inventory():
        return {p.relative_to(src).as_posix():stage.digest(p.read_bytes()) for p in src.rglob('*') if p.is_file()}
    files=inventory()
    changed=sorted(k for k,v in files.items() if original.get(k)!=v)
    ensure(set(original)<=set(files) and all('/' not in k or k in ('webui/index.html','webui/assets/cycle_decision.js')
           for k in changed),'unexpected source change')
    ensure(not {'guard_binding.go','guard_coverage.go','protection_cash_recovery.go','native_settlement_test.go',
                'restart_test.go','guard_cash.go','interruption_test.go'} & set(files),'analysis code present')
    source=stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())
    digest=compile_dashboard()
    ensure(digest!=stage.BINARY,'candidate equals old binary')
    print('Собрана проверочная версия, идентификатор расчёта сохранился.',flush=True)
    reader.compile_offline(src,['vet','-mod=readonly','-p','2','.'],env)
    # The standalone coverage reader and its test are checked by proof.py.
    # All other names must already exist in the executable's own package.
    names=set((HERE.parent/'protection_quotes/tests.list').read_text().split())
    names.remove('TestCoverageOnSealedData')
    names.update((HERE/'extra.list').read_text().split())
    ensure(len(names)==185 and all(re.fullmatch('Test[A-Za-z0-9_]+',n) for n in names),'native suite changed')
    test=root/'dashboard.test'
    reader.compile_offline(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly',
                                '-o',str(test),'.'],env)
    out=proof['outcomes'](root,test,'^('+'|'.join(sorted(names))+')$')
    passed=proof['passes'](out)
    ensure([n for n in passed if '/' not in n]==sorted(names) and '--- FAIL:' not in out,'incomplete native tests')
    ensure(inventory()==files,'source modified during build')
    return dict(archive=stage.SOURCE_ARCHIVE,originalBinary=stage.BINARY,worker=stage.WORKER,patches=changes,
                source=source,changed=changed,binary=digest,functions=len(names),checks=len(passed),
                vet=True,race=True,skipped=0,installed=False,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,proof['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-dashboard-check.') as work:
        result=build(Path(work))
    ensure(not Path(work).exists(),'build folder remains')
    write(Path(sys.argv[1])/'candidate.json',result)
    print('Проверки обычной сборки',result['checks'])
