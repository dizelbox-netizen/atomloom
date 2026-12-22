"""Build isolated serial and grouped historical runners against the same verified version."""
from pathlib import Path
import sys,subprocess
HERE=Path(__file__).resolve().parent
ROOT=HERE.parents[2]
sys.path.insert(0,str(ROOT))
from tools.lab_terminal.stage_readiness import restore,identity,VERSION,verify
def replace(s,src,dst):
    verify(s.count(src)==1,'Unexpected r805 portfolio implementation')
    return s.replace(src,dst)

def build(path,mode):
    verify(mode in ('serial','batch') and path.is_absolute() and not path.is_relative_to(ROOT)
           and not path.is_symlink() and path.resolve()==path and path.stat().st_mode&0o077==0,'Private build directory required')
    src=path/(mode+'-src')
    src.mkdir(mode=0o700)
    restore(src)
    verify(identity(src)==VERSION,'Changed r805 manifest')
    if mode=='batch':
        pkg=src/'internal/formulamarket'
        source=pkg/'minute_portfolio.go'
        header='func (q MinutePortfolioRequest) Replay(ctx context.Context) (MinutePortfolio, error) {'
        code=replace(source.read_text(),header,header+"""
    return q.replayWithSessionLoader(ctx,loadMinuteSession)
}

func (q MinutePortfolioRequest) replayWithSessionLoader(ctx context.Context, readSession func(context.Context, string, *minuteTermsReader, MinutePolicy, MinutePortfolioDay, []string) ([]minuteTape, string)) (MinutePortfolio, error) {""")
        source.write_text(replace(code,'inputs, issue := loadMinuteSession(ctx,','inputs, issue := readSession(ctx,'))
        (pkg/'minute_family.go').write_bytes((HERE/'family.go.in').read_bytes())
        subprocess.run(['gofmt','-w',str(source)],check=True)
    for f in ('runner',mode):
        (src/(f+'.go')).write_bytes((HERE/(f+'.go.in')).read_bytes())
    subprocess.run(['nice','-n','17','go','build','-p','2','-trimpath','-mod=readonly','-buildvcs=false',
                    '-o',str(path/mode),'runner.go',mode+'.go'],cwd=src,check=True)
if __name__=='__main__':build(Path(sys.argv[1]),sys.argv[2])
