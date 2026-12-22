"""Evaluate a single predeclared defensive exit on the stable historical replay."""
from pathlib import Path
import os
import shutil
import subprocess
import sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from engine_replay import ROOT, HERE, ENV, stage, RELEASE, SOURCE_ARCHIVE, ensure
EV=ROOT/'docs/ui-audit/evidence'
sys.path.insert(0,str(EV/'entry-clock-2026-12-20'))
import trial
from trial import pack, read, save, sha, st, sim, file_digest, fetch, CONTROL
sys.path.insert(0,str(EV/'adaptive-causal-2026-12-17'))
import compile_replay as compiler


def replace(s,a,b):
    ensure(s.count(a)==1,'unexpected simulator')
    return s.replace(a,b)


def install(tree):
    compiler.install(tree)
    shutil.copyfile(HERE/'persistent.go.in',tree/'internal/proactive/rescue/persistent.go')
    target=tree/'internal/formulamarket/exits.go'
    s=replace(target.read_text(),'series rescue.History','series rescue.History\n    decline rescue.Persistent')
    s=replace(s,'if d.State=="unavailable"', '''cut:=s.decline.Observe(p,at,q,prev,d)
    if d.State=="unavailable"''')
    s=replace(s,'if d.State=="profit_exit"','if cut && mode=="active" {return "persistent_exit",d}\n    if d.State=="profit_exit"')
    target.write_text(s)


def prepare(work):
    ensure(work.parent==Path('/private/tmp') and work.name.startswith('tt-decline.') and
           not work.stat().st_mode & 0o077 and not any(work.iterdir()),'fresh private work directory required')
    ensure(file_digest(RELEASE/'dashboard-r807-source.tar.gz')==SOURCE_ARCHIVE,'missing r807')
    os.environ.update(ENV)
    source=stage(work/'verified')
    source.rename(work/'src')
    (work/'compare').mkdir()
    subprocess.run(['bash',str(EV/'compact-receipts-2026-12-18/ozon/build.sh'),str(work)],cwd=ROOT,env=ENV,check=True)
    compiler.validated=work/'src'
    compiler.prior.build.base.reentry_overlay.install=install
    meta=read(EV/'reentry-2026-12-16/build.json')['build']
    compiler.prior.build.base.expanded_build.build(meta['tag'],meta['release'],work/'variant',
            entry_study=True,pullback=True,reentry=True)


def run(work,label,exe):
    cases,manifest=trial.plan(work/'compare')
    selection=cases['control']
    pin=manifest['selection']['control']
    dest=work/label
    dest.mkdir()
    request=dest/(pin+'.selection.json')
    save(request,selection)
    digest=file_digest(exe)
    ensure(file_digest(request)==pin and not exe.is_symlink() and digest==read(exe.with_name('reentry-build.json'))['program']
           and (digest==trial.base.PROGRAM)==(label=='baseline'),'executable or selection')
    def offline(program,*args):
        ensure(program==str(exe),'unrecognized replay')
        return ['nice','-n','17','/usr/bin/sandbox-exec','-p',
                '(version 1)(allow default)(deny network*)(deny file-write*)',str(exe),*args]
    st.session.command=offline
    with st.replay_scope():
        for part in sim.PERIODS:
            data=st.simulate(request,part,st.DIVIDENDS,str(exe))
            ensure(len(data['Runs'])==2 and data['SelectionSHA256']==pin and file_digest(exe)==digest,'invalid replay')
            record=dict(data=data,sha=sha(pack(data)))
            if label=='baseline':ensure(record['sha']==CONTROL[part],'baseline drift')
            save(dest/(pin+'.'+part+'.json'),record)
            print(label,part,record['sha'],flush=True)


if __name__=='__main__':
    os.umask(0o077)
    w=Path(sys.argv[1]).resolve()
    prepare(w)
    run(w,'baseline',w/'compare/bin/reentry')
    for replica in ('defense','repeat'):
        run(w,replica,w/'variant/reentry')
