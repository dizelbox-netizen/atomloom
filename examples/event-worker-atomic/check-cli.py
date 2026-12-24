"""Explicit synthetic CLI integration; every command owns a fresh subprocess."""
from pathlib import Path
from datetime import datetime, timedelta, timezone
import hashlib,json,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
binary=Path(sys.argv[1]).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==sys.argv[2]
def call(*args,ok=True,raw=False):
    p=subprocess.run([str(binary),*map(str,args)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
    if not ok:
        assert p.returncode!=0 and not p.stdout,(args[0],p.returncode,p.stdout);return json.loads(p.stderr)
    assert p.returncode==0 and not p.stderr,(args[0],p.returncode,p.stderr)
    return p.stdout if raw else json.loads(p.stdout)
def ts(t):return t.isoformat(timespec='microseconds').replace('+00:00','Z')
with tempfile.TemporaryDirectory(prefix='atomloom-event-worker-atomic-cli-') as directory:
    d=Path(directory);store=d/'private-state';state=store/'state.json'
    def write(name,obj):
        p=d/name;p.write_text(json.dumps(obj,separators=(',',':'),ensure_ascii=True));p.chmod(0o600);return p
    eventdoc=d/'event-plan.json';workerdoc=d/'worker-plan.json'
    for f,p in [('event.loom',eventdoc),('worker.loom',workerdoc)]:p.write_bytes(call('compile-text',root/f,raw=True));p.chmod(0o600)
    eventplan=call('validate',eventdoc)['hash'];workerplan=call('validate',workerdoc)['hash']
    profile=dict(schema=1,event_sha256=sha(eventdoc.read_bytes()),event_plan_sha256=eventplan,worker_sha256=sha(workerdoc.read_bytes()),worker_plan_sha256=workerplan,attempts=2,queue_profile='local-v1')
    spec=write('route.json',profile);common=['--event-document',eventdoc,'--worker-document',workerdoc,'--route-spec',spec,'--expect-route-spec',sha(spec.read_bytes())]
    review=call('event-worker-review',*common);assert review['schema']==1 and review['event_plan_sha256']==eventplan and review['worker_plan_sha256']==workerplan and not store.exists()
    def args(id='synthetic-route',binding=review['binding'],path=store):return [*common,'--store',path,'--id',id,'--expect-binding',binding]
    def op(name,*extra,**kw):return call('event-worker-'+name,*args(),*extra,**kw)
    now=datetime.now(timezone.utc);env=json.loads((root/'event.json').read_bytes());env['time']=ts(now-timedelta(seconds=1))
    arm=['--source',env['source'],'--type',env['type'],'--not-before',ts(now-timedelta(minutes=1)),'--deadline',ts(now+timedelta(minutes=5))]
    ev=write('event.json',env);signal=['--event',ev,'--expect-event-file',sha(ev.read_bytes()),'--revision','1']
    call('event-worker-status',*args(),ok=False);assert not store.exists()
    call('event-worker-arm',*args(binding='0'*64),*arm,ok=False);assert not store.exists()
    call('event-worker-arm',*args(),*arm[:-1],'not-a-time',ok=False);assert not store.exists()
    bad=common[:];bad[-1]='0'*64
    call('event-worker-review',*bad,ok=False);assert not store.exists()
    link=d/'linked-event-plan.json';link.symlink_to(eventdoc)
    bad=common[:];bad[1]=link
    call('event-worker-review',*bad,ok=False);assert not store.exists()
    a=op('arm',*arm);assert a['changed'] is True and a['record']['status']=='armed' and a['record']['revision']==1
    before=state.read_bytes();assert b'"workerqueue/v1"' not in before
    view=op('status');assert view['record']==a['record'] and state.read_bytes()==before
    op('signal',*signal[:-1],'01',ok=False);assert state.read_bytes()==before
    wrong=signal[:];wrong[3]='0'*64
    op('signal',*wrong,ok=False);assert state.read_bytes()==before
    s=op('signal',*signal);r=s['record'];assert s['changed'] is True and r['status']=='accepted' and r['revision']==2 and 'accepted_envelope' not in r and 'worker_inputs' not in r
    before=state.read_bytes();assert b'"workerqueue/v1"' not in before
    assert op('signal',*signal)['changed'] is False and state.read_bytes()==before
    advance=['--revision','2','--expect-event',r['event_sha256']]
    op('advance','--revision','1','--expect-event',r['event_sha256'],ok=False);assert state.read_bytes()==before
    op('advance','--revision','2','--expect-event','0'*64,ok=False);assert state.read_bytes()==before
    q=op('advance',*advance);r=q['record'];assert q['changed'] is True and r['status']=='admitted' and r['revision']==3
    assert r['worker_inputs']==json.loads((root/'expected-worker-input.json').read_bytes())
    admission=r['admission'];assert admission['plan_sha256']==workerplan
    before=state.read_bytes();assert b'"workerqueue/v1"' in before
    again=op('advance',*advance);assert again['changed'] is False and again['record']==r and state.read_bytes()==before
    assert op('signal',*signal)['changed'] is False and state.read_bytes()==before
    op('cancel','--revision','3',ok=False);assert state.read_bytes()==before
    # An unrelated valid queued task must remain untouched by exact claim.
    other=write('unrelated.json',dict(schema=1,id='unrelated',max_attempts=2,inputs={'n':9223372036854775807},formula=dict(schema=1,name='unrelated',inputs={'n':'int64'},steps=[],outputs={'result':{'ref':'inputs.n'}})))
    otherid=call('queue-submit','--dir',store,'--job',other,'--include-identity')
    # A raw snapshot of the unrelated record is a stronger proof than just status.
    def other_record():
        v=json.loads(state.read_bytes());return v['Body']['Data']['workerqueue/v1/job/unrelated']
    # FileStore envelope uses a RawMessage named Body; guard the exact key.
    unrelated=other_record()
    run=['--revision','3','--job',admission['job'],'--expect-worker-plan',workerplan,'--expect-task',admission['task_sha256'],'--node','local-a']
    before=state.read_bytes();wrong=run[:];wrong[3]='unrelated'
    op('run',*wrong,ok=False);assert state.read_bytes()==before
    completed=op('run',*run)
    assert completed['claimed'] is True and completed['worker']['status']=='succeeded' and completed['worker']['attempt']==1
    assert other_record()==unrelated
    result=call('queue-result-pinned','--dir',store,'--job',admission['job'],'--expect-plan',workerplan,'--expect-task',admission['task_sha256'])
    assert result['result']==json.loads((root/'expected-worker-output.json').read_bytes())
    before=state.read_bytes();replay=op('run',*run)
    assert replay['claimed'] is False and replay['worker']['status']=='succeeded' and state.read_bytes()==before
    assert op('status')['record']==r and state.read_bytes()==before
    # Cancel a different accepted route and prove no admission or replay mutation.
    b=args('synthetic-cancel');call('event-worker-arm',*b,*arm);accepted=call('event-worker-signal',*b,*signal)
    canceled=call('event-worker-cancel',*b,'--revision','2');assert canceled['record']['status']=='canceled'
    before=state.read_bytes();assert call('event-worker-signal',*b,*signal)['changed'] is False and state.read_bytes()==before
    call('event-worker-advance',*b,'--revision','2','--expect-event',accepted['record']['event_sha256'],ok=False);assert state.read_bytes()==before
print('PASS explicit per-process event route review/arm/signal/advance/status/cancel and pinned Worker; exact replays, unrelated job untouched.')
