"""Test generated masks against the archived expression evaluator with controlled bars."""
import os
from pathlib import Path
import subprocess
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_terminal.storage.stage import stage
from tools.lab_queue.compact_receipts.window_guard.expressions import change,available
from tools.lab_queue.compact_receipts.window_guard.replay import HERE, SANDBOX, LIMITS, wire


def check(work):
    tree=stage(work/'checks')
    pkg=tree/'internal/strategyformula'
    with (pkg/'study_window_guard_test.go').open('xb') as f:
        f.write((HERE/'windows_test.go.in').read_bytes())
    binary=work/'guard.test'
    env=dict(os.environ,GOENV='off',GOWORK='off',GOAUTH='off',GOMAXPROCS='2',GOPROXY='off',
             GOTOOLCHAIN='local',TT_OFFLINE='1')
    subprocess.run(['nice','-n','17','go','test','-p','2','-c','-trimpath','-mod=readonly',
                    '-o',str(binary),'./internal/strategyformula'],check=True,cwd=tree,env=env)
    flag=lambda condition:'when('+condition+',1,0)'
    short=flag(change('bars.close',21))
    history='sumw(okstat,56)==56'
    offset=history+' and sumw(lag(okstat,13),56)==56'
    rows=dict(short=short,long=flag(change('bars.close',34)),
              pair=flag(available('bars.close','bars.open',34)),
              original='lag(corr(bars.close,bars.open,34),1)',
              shifted='corr(lag(bars.close,1),lag(bars.open,1),34)',
              prior='corr(bars.close,bars.open,34)',
              history='let(okstat,'+short+','+flag(history)+')',
              offset='let(okstat,'+short+','+flag(offset)+')')
    result=subprocess.run([*SANDBOX,str(binary),'-test.run=^TestStudyAvailability$','-test.v'],
                          env=LIMITS,cwd=work,input=wire(rows),stdout=subprocess.PIPE,timeout=60)
    print(result.stdout.decode(),end='')
    if result.returncode or b'--- PASS: TestStudyAvailability ' not in result.stdout:
        raise RuntimeError('Native availability test did not pass')


if __name__=='__main__':
    check(Path(sys.argv[1]).resolve())
