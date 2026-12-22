"""Run the same native broker, formula and recovery tests on each variant."""
from pathlib import Path
import re
import runpy
import shutil
import tempfile

base = runpy.run_path(str(Path(__file__).with_name('build.py')))
prev,ensure = base['prev'],base['ensure']

def regression(w,name,code):
    source=w/name/'source'
    selected=r'Test(?:Dedupe|Urgent|ExitContinuation|ExitPreflight|SyncWorking|LabProfitLock|LabFormulaExit|PositionPrice|RefreshFinalFill|RecoveryInterruptedSubmission|RecoveryImmediatePartial|PanicStop|CancelOrder)\w*'
    methods = sorted(method for p in source.glob('engine*_test.go')
                     for method in re.findall('^func ('+selected+r')\(',p.read_text(),re.M))
    ensure(len(methods)>=60 and len(set(methods))==len(methods),'regression targets')
    with tempfile.TemporaryDirectory(dir=w,prefix='native-') as data:
        shutil.copyfile(source/'main.go',Path(data)/'main.go')
        log=prev['run_test'](w/(name+'.test'),Path(data),'^('+'|'.join(methods)+')$',code,write=True)
    ok=prev['passes'](log)
    ensure(sorted(t for t in ok if '/' not in t)==methods,'test coverage')
    return dict(functions=len(methods),checks=len(ok))


if __name__=='__main__':
    print(regression(base['workspace'](),'reader',base['stage'].BINARY))
