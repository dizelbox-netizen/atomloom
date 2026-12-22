"""Test the existing Observe.weak decision as a second exit before an 80% recovery."""
import inspect
import os
from pathlib import Path
import shutil
import sys
import tempfile
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'proactive_week'))
import experiment as study
import audit_defense as audit
from experiment import EV, file_digest, ensure, replace
from weekly_capture import write

PROTOCOL='8c32e47f81e842d8b5da887704183adbfec0880131518783c5158d37b296a0e6'
DOC=EV/'protection-weak-2026-12-20'

SIGNAL="""
    if mode=="active" && (d.State=="watch" || d.State=="recovering") {
        copyBefore:=prev
        basic:=copyBefore.Observe(p,opened,at,q.Entry,q.Close,q.Tick,q.Net,q.Floor)
        if basic.State=="weak" {return "weak_exit",d}
    }
"""


def install(tree):
    study.compiler.install(tree)
    f=tree/'internal/formulamarket/exits.go'
    marker='if d.State=="profit_exit"'
    f.write_text(replace(f.read_text(),marker,SIGNAL+'    '+marker))


def verify_signal():
    ap=audit.ap
    ensure(file_digest(Path(ap.__file__))=='23f90fb0618f2d917aa6f5a9fb693d31e35fcbde911dd7e3ea991a19d5783532',
           'portfolio verifier drift')
    extra="""if kind=='weak_exit':
                assert name=='active' and now[3]<=e['Entry']*.9965+1e-8 and net<=M('-.005')+M('1e-12')
                assert ext['Low'] > e['Entry']*.995-1e-8 or ext['Top'] < .8*e['Entry']+.2*ext['Low']+1e-8
                assert at-3*minute>=pl.stamp(k[1])
                assert old[4]>0 and prev[4]>0 and now[4]>0
            elif kind=='cushion_exit':"""
    s=replace(inspect.getsource(ap.verify_trace),"if kind=='cushion_exit':",extra)
    scope=vars(ap).copy()
    exec(compile(s,'<frozen minute verification plus weak exit>','exec'),scope)
    return scope['verify_trace']


def compare(work):
    ensure(__debug__ and file_digest(DOC/'PROTOCOL.md')==PROTOCOL,'protocol drift')
    ensure(file_digest(Path(audit.__file__))=='2132290be72824591f0e8585ee11e65face7ece540003a844aae60ec8debf167'
           and file_digest(Path(study.__file__))=='11b32f2e602f2aa0c3e1c4d58463272f691dc144ddc15f383917b622725c928f',
           'study drift')
    with patch.object(study,'install',install):
        study.prepare(work)
    study.run(work,'baseline',work/'compare/bin/reentry')
    for run in ('defense','repeat'):
        ensure(shutil.disk_usage(work).free>4*1024**3,'disk reserve')
        study.run(work,run,work/'variant/reentry')
    scope=vars(audit).copy()
    scope['verifier']=verify_signal
    s=replace(inspect.getsource(audit.check),"'persistent_exit'","'weak_exit'")
    exec(compile(s,'<frozen portfolio comparison plus weak exit>','exec'),scope)
    data=scope['check'](work)
    data.update(protocol=PROTOCOL,signal='weak_exit')
    data['passed']=data['passed'] and sum(x['filled'] for x in data['results'])>0
    return data


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-decline.') as d:
        ensure(shutil.disk_usage(d).free>5*1024**3,'disk reserve')
        write(Path(sys.argv[1]),compare(Path(d)))
