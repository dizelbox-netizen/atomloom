"""One predeclared alternate signal. Never patch the dashboard engine."""
from pathlib import Path
import inspect
import os
import sys
import tempfile
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
sys.path.insert(0,str(HERE.parent/'proactive_week'))
import experiment as study
import audit_defense as audit
from experiment import EV, file_digest, ensure, replace
from weekly_capture import write
from effects import divergence

PROTOCOL='d166ff049021e5323d27b64da855ef3289eb27f209b4f4eb0664b299b1e56fb6'
SIGNAL="""
    if mode=="active" && d.State=="recovering" && h.Negative>=p.Wait &&
        prev.Prev-prev.Close+eps>=q.Tick && prev.Close-q.Close+eps>=q.Tick &&
        h.Top-q.Close+eps>=d.Retreat && h.Top-q.Bid+eps>=d.Retreat && q.Bid<prev.Close &&
        q.Net>=-p.Loss && q.Net<0 && q.Limit>h.Low {return "partial_recovery_exit",d}
"""

def install(tree):
    study.compiler.install(tree)
    target=tree/'internal/formulamarket/exits.go'
    marker='if d.State=="profit_exit"'
    target.write_text(replace(target.read_text(),marker,SIGNAL+'    '+marker))


def verifier():
    ap=audit.ap
    ensure(file_digest(Path(ap.__file__))=='23f90fb0618f2d917aa6f5a9fb693d31e35fcbde911dd7e3ea991a19d5783532',
           'portfolio validator changed')
    # Keep the independent fee, two consecutive declines, time, volume,
    # opportunity, price and fill checks on every extra event.
    src=replace(inspect.getsource(ap.verify_trace),"if kind=='cushion_exit':","""if kind=='partial_recovery_exit':
                assert name=='active' and ext['Negative']>=10 and ext['Low']<=e['Entry']*.995+1e-8
                assert ext['Top'] < .8*e['Entry']+.2*ext['Low']+1e-8
                assert ext['Top']-now[3]+1e-8>=ext['Retreat'] and ext['Retreat']>=float(tick)*2-1e-8
                assert M('-.005000001')<=net<0 and float(lim)>ext['Low']
            elif kind=='cushion_exit':""")
    scope=vars(ap).copy()
    exec(compile(src,'<pinned partial recovery check>','exec'),scope)
    return scope['verify_trace']


def execute(work):
    ensure(__debug__ and file_digest(EV/'protection-cycle-2026-12-20/PROTOCOL.md')==PROTOCOL,'protocol changed')
    ensure(file_digest(Path(audit.__file__))=='2132290be72824591f0e8585ee11e65face7ece540003a844aae60ec8debf167'
           and file_digest(Path(study.__file__))=='11b32f2e602f2aa0c3e1c4d58463272f691dc144ddc15f383917b622725c928f',
           'comparison changed')
    with patch.object(study,'install',install):
        study.prepare(work)
    study.run(work,'baseline',work/'compare/bin/reentry')
    for run in ('defense','repeat'):
        study.run(work,run,work/'variant/reentry')
    scope=vars(audit).copy()
    scope['verifier']=verifier
    src=replace(inspect.getsource(audit.check),"'persistent_exit'","'partial_recovery_exit'")
    exec(compile(src,'<pinned portfolio comparison>','exec'),scope)
    result=scope['check'](work)
    result.update(protocol=PROTOCOL,signal='partial_recovery_exit')
    result['passed']=result['passed'] and sum(i['filled'] for i in result['results'])>0
    return result


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-decline.') as d:
        result=execute(Path(d))
        write(Path(sys.argv[2]),divergence(Path(d),result))
        write(Path(sys.argv[1]),result)
