"""Rebuild the audited r786 source in a fresh directory. No broker access."""
from pathlib import Path
import argparse,sys,subprocess,json
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.clean_build import workspace
from tools.lab_sizing.stage import BASE, ROOT, digest, verify, stage as prior
E=ROOT/'docs/ui-audit/evidence'
QUEUE='074906522752640b0a1f669fac63ef0f71f0b0b968b40c5f93853c03cf7f90ec'
RESULT='823ea41033ee2411b76fca9770f422da608c5b9c1836392c9de4e990ac12674a'
def stage(base,work):
    src=prior(base,work)
    for patch,expected in [(E/'window-speed-2026-12-16/r786.patch',QUEUE),
                           (E/'proactive-rescue-2026-12-16/r786-protection.patch',RESULT)]:
        subprocess.run(['git','apply','--whitespace=error',str(patch)],cwd=src,check=True)
        files={str(p.relative_to(src)):digest(p.read_bytes()) for p in src.rglob('*') if p.is_file()}
        verify(digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())==expected,'wrong patched release')
    for name in ('rescue.go','rescue_test.go'):
        path=Path('internal/proactive/rescue')/name
        verify((src/path).read_bytes()==(ROOT/path).read_bytes(),'simulator differs from release')
    print('Verified r786',RESULT,flush=True)
    return src


def check_source(source):
    with workspace() as env:
        env.update(GOWORK='off', GOENV='off', GOPROXY='off', GOMAXPROCS='2')
        for fn in ('profit_watch.js','settings.js'):
            subprocess.run(['node','--check','webui/assets/'+fn], cwd=source, env=env, check=True)
        subprocess.run(['go','test','-mod=readonly','-count=1','-race','./internal/labqueue','./internal/proactive/rescue'],cwd=source,env=env,check=True)
        subprocess.run(['go','test','-mod=readonly','-count=1','-run',
            '^Test(LabRecentSale|LabRebuy|LabProtection|LabProfitLock|RuntimeTrading|DashboardSettings|MinuteSignedSignal|MayOpenShort|SharedLabEntries|MinuteEntryReuse)',
            '.','./internal/strategyformula','./internal/formulamarket'],cwd=source,env=env,check=True)


if __name__=='__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work',type=Path)
    args=parser.parse_args()
    src=stage(BASE,args.work.resolve())
    check_source(src)
