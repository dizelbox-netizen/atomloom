"""Combine the verified forward candidate and trace overlay on isolated sources."""
from pathlib import Path
import runpy
import shutil
import subprocess

HERE=Path(__file__).resolve().parent
LAB=HERE.parent
DOC=HERE.parents[2]/'docs/ui-audit/evidence/protection-join-2026-12-21'
joined=runpy.run_path(str(LAB/'protection_pending/joined.py'))
handoff=runpy.run_path(str(LAB/'protection_handoff/build.py'))
p,prev,co,stage,ensure,replace=(joined[k] for k in ('p','prev','co','stage','ensure','replace'))
source_id=handoff['q']['source_id']
ENV=dict(prev['reader'].audit.baseline.ENV,CGO_ENABLED='1')
PARENT='eec3a635ad5fd7c5e8cf9226323706dc3bf78df4c9a33303a57758cae5ba5d90'


def apply(src,rel):
    subprocess.run(['git','apply','--whitespace=error',str(LAB/rel)],cwd=src,check=True)


def merge(src,base,other):
    different=[]
    for trace in sorted(other.glob('*.go')):
        orig,head=base/trace.name,src/trace.name
        if not orig.exists():
            ensure(not head.exists() and trace.name in ('engine_lab_trace.go','engine_lab_trace_test.go'),'new file conflict')
            body=trace.read_text()
        elif trace.read_bytes()==orig.read_bytes():
            continue
        else:
            # Retain the optional profile diagnostics as well as the lot mismatch.
            if head.name=='decision_audit.go':
                signature='acts, envelope, err := observeDecision('
                with_mode='acts, envelope, err := observeDecisionWithMode('
                before=next(l for l in orig.read_text().splitlines() if signature in l)
                after=next(l for l in head.read_text().splitlines() if with_mode in l)
                for file in (orig,trace):
                    file.write_text(replace(file.read_text(),before,after))
            body=subprocess.check_output(['git','merge-file','-p',str(head),str(orig),str(trace)],text=True)
            if head.name=='engine_lab_guard.go':
                # Both the cycle and the single-error/backoff guard must agree.
                body=replace(body,'st.Code() != codes.Unavailable && st.Code() != codes.DeadlineExceeded {',
                             'st.Code() != codes.Unavailable && st.Code() != codes.DeadlineExceeded && st.Code() != codes.Internal {')
        head.write_text(body)
        different.append(head.name)
    ensure(len(different)==12 and not subprocess.check_output(['gofmt','-l',*different],cwd=src).strip(),
           'trace source layout changed')


def prepare(work):
    ensure(work.is_absolute() and work.name.startswith('build-') and Path(ENV['GOCACHE'])==work/'cache'
           and shutil.disk_usage(work).free>7*2**30,'use tools/clean_build.py with free space')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    src,base_id=handoff['prepare'](work,'forward')
    ensure(base_id==PARENT,'forward version changed')
    original=stage.stage(work/'reader')
    common=work/'common'
    shutil.copytree(original,common)
    for patch in co['candidate']['PATCHES'][:3]:
        apply(common,patch)
    trace=work/'trace'
    shutil.copytree(common,trace)
    for patch in ('protection_gaps/snapshot.patch','protection_trace/trace.patch'):
        apply(trace,patch)
    merge(src,common,trace)
    for tmp in (common,trace):
        shutil.rmtree(tmp)
    version=source_id(prev['inventory'](src))
    print('Подготовлена копия',version,flush=True)
    code=prev['compile_program'](src,ENV,work/'forward.dashboard')
    print('Собрана программа',code,flush=True)
    co['fixture'](original)
    return version,code


def tests(src,target):
    for args in (['vet'],['test','-c','-ldflags=-s -w','-o',str(target)]):
        prev['reader'].compile_offline(src,args+['-race','-trimpath','-p','2','-mod=readonly','.'],ENV)
