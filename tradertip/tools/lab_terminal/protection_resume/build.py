"""Build the same isolated candidate and simulated broker as the rotation experiment."""
from pathlib import Path
import json
import os
import runpy
import shutil
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
BASE=HERE.parent/'protection_join'
EV=HERE.parents[2]/'docs/ui-audit/evidence'
DOC=EV/'protection-resume-2026-12-21'
prior=runpy.run_path(str(BASE/'proof.py'))
ensure,stage,tests,ENV,prev,replace,source_id=(prior[k] for k in (
    'ensure','stage','tests','ENV','prev','replace','source_id'))
ref=json.loads((EV/'protection-join-2026-12-21/joined.json').read_bytes())
code=ref['program']


def root():
    base=Path(os.environ['TT_BUILD_DIR'])
    ensure(base.is_absolute() and base.name.startswith('build-') and base/'cache'==Path(ENV['GOCACHE']),
           'use clean_build.py')
    return base


def build():
    work=root()
    source,program=prior['prepare'](work)
    ensure(ref['source']==source and program==code and ref['original']==stage.SOURCE,
           'different programs')
    base=work/'producer'
    base.mkdir(mode=0o700)
    prior['fixtures'](base,work)
    print('Готов стенд с проверенной версией программы и исходным читателем.',flush=True)


def check():
    work=root()
    ensure(source_id(prev['inventory'](work/'forward/source'))==ref['source'] and
           stage.digest((work/'forward.dashboard').read_bytes())==code,'modified program')
    return work/'producer'


def observer(producer):
    """Keep the old rotation reader unchanged and build a separate restart path."""
    pending=BASE.parent/'protection_pending'
    financial=(pending/'joined.go.in').read_text()
    trace=(BASE/'bridge.go.in').read_text()
    # Share the native segment checks and all the existing trade, allocation,
    # commission, price and signal checks. Only the boundary differs.
    def part(src,start,stop=None):
        ensure(src.count(start)==1 and (not stop or src.count(stop)==1),'template changed')
        return src[src.index(start):src.index(stop) if stop else None].rstrip()
    common=part(financial,'if !validResearchHash(code)','if a.Session==b.Session')
    sale=part(financial,'t:=closed[0]')
    sale=replace(sale,'mid.Ledger[t.Ticker].Quantity!=link.AddedShares',
                 'mid.Ledger[t.Ticker].Quantity!=remaining')
    sale=replace(sale,'mid.Snapshot.Cash,start.Snapshot.Cash+dispatch.FilledNotionalRub-dispatch.CommissionRub',
                 'mid.Snapshot.Cash,openingCash')
    sale=replace(sale,'last.Snapshot.Cash,mid.Snapshot.Cash+link.AddedNotionalRub-link.AddedCommissionRub',
                 'last.Snapshot.Cash,start.Snapshot.Cash+exit.CumulativeNotional-exit.CumulativeCommission')
    coverage=part(trace,'trade:=closed[0]')
    coverage=replace(coverage,'follow==0','(follow==0)!=w.Early')
    body=(HERE/'reader.go.in').read_text()
    for mark,block in [('SEGMENTS',common),('TRADE',sale),('COVERAGE',coverage)]:
        body=replace(body,'// '+mark,block)
    with tempfile.TemporaryDirectory(dir=producer,prefix='observer-') as folder:
        src=Path(folder)/'source'
        shutil.copytree(producer/'stand',src)
        # Capture the actual startup inputs on both sides of SyncWorking,
        # before the engine creates its opening observation. Test fixture only.
        file=src/'transition_test.go'
        s=file.read_text()
        mark='audit := filepath.Join(root, "segment-"+phase)'
        file.write_text(replace(s,mark,'''if phase=="settle" {
            sync:=runtimeChainInputs{Checkpoint:read(state), Fills:read(state+".fills.jsonl"),
                Submissions:read(state+".submissions.jsonl"), Preflights:read(state+".entry-preflights.jsonl")}
            fmt.Printf("boundary %s %s\\n",boundaryStamp(before),boundaryStamp(sync))
        }
        '''+mark))
        (src/'restart_reader_test.go').write_text(body)
        shutil.copyfile(HERE/'reader_test.go.in',src/'restart_checks_test.go')
        subprocess.run(['gofmt','-w','transition_test.go','restart_reader_test.go',
                        'restart_checks_test.go'],cwd=src,check=True)
        tests(src,producer/'restart.test')
    ensure(not Path(folder).exists(),'test sources remain')
    print('Собран независимый читатель',flush=True)
