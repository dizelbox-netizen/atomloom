"""Run isolated r807 window regressions. Reuse the original first-day witness."""
import argparse
from contextlib import closing
from copy import deepcopy
import csv
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[3]))
from tools.lab_queue.compact_receipts.constant_window import DATA, get_job, REGISTRY, readonly, ROOT, ensure, wire, sha
from tools.lab_queue.compact_receipts.extended.plan import LIMITS, SANDBOX
from tools.lab_queue.compact_receipts.extended.portfolio import BINARY, save_once
from tools.lab_queue.compact_receipts.window_guard.expressions import candidate, shifted

DEST=DATA.parent/'constant-guards-2026-12-20'
SHIFTED={'3941','3961','4068','4078','4079','4087','4109'}
ENTRY_SET='735ec2420886acb9f2be7eab51c2c0d1fb5e0045ff8ff917889a94b004b1a5b0'


def tests():
    with (DATA/'delta/stops.csv').open(encoding='utf-8-sig') as f:
        pool={x['number']:x for x in csv.DictReader(f)}
    with (DATA/'windows/windows.csv').open() as f:
        traces={r['number']:r for r in csv.DictReader(f)}
    jobs={}
    pins={}
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        for n,t in sorted(traces.items()):
            row=pool[n]
            job=get_job(db,row)
            failure=json.loads(gzip.decompress((DATA/'windows'/(n+'.json.gz')).read_bytes()))
            ensure(failure['input']==sha(wire(job)) and t['day']==row['base_day'] and t['bothMatched']=='True'
                   and any(t['constant'+k]==t['zero'+k]=='true' for k in 'XY'),'Unverified incident')
            spec,pin,original=db.execute("""SELECT s.document,s.sha256,f.receipt FROM factory_minute_screen f
                JOIN trial r ON r.id=f.trial JOIN specification s ON s.id=r.specification
                WHERE f.rowid=?""",(row['rowid'],)).fetchone()
            ensure(sha(spec)==pin and sha(original)==row['receipt'],'Specification mismatch')
            spec=json.loads(spec)
            prepared=deepcopy(job)
            q=prepared['Request']
            start=spec['policy']['days'].index(t['day'])
            history=spec['inventory'][start-1:start+q['warmupSessions']]
            ensure(start>0 and history[1:]==q['Days'][:-1] and history[-1]['day']<t['day'],'Prior date')
            q['Days']=history
            rules=job['Cases'][0]['Rules']
            pins[n]=sha(rules['entryFormula'].encode())
            guarded=candidate(rules['entryFormula'])
            revision=deepcopy(job)
            revision['Cases'][0]['Rules']['entryFormula']=guarded
            previous=deepcopy(prepared)
            previous['Cases'][0]['Rules']['entryFormula']=guarded
            jobs[n]=dict(incident=revision,previous=previous,baseline=prepared)
            old,=json.loads(failure['output'])['rows']
            observed=old['Result']['days'][0]['scenarios']
            if all(x['unconditional']['state']=='MISSING_DATA' for x in observed.values()):
                ensure(all(x['formula']['reason']==x['unconditional']['reason'] for x in observed.values()),
                       'Unrelated control failure')
                comparison=deepcopy(job)
                comparison['Cases'][0]['Rules']['entryFormula']='signal(when(clock.hour_msk>=0 and bars.close>0,0,0))'
                jobs[n]['reference']=comparison
            final=guarded
            if n in SHIFTED:
                final=shifted(rules['entryFormula'])
                for old,new in [('incident','repaired'),('previous','before')]:
                    updated=deepcopy(jobs[n][old])
                    updated['Cases'][0]['Rules']['entryFormula']=final
                    jobs[n][new]=updated
            days=json.loads(original)['days']
            for index,day in enumerate(days[:start]):
                if not any(x['formula']['entries'] for x in day['scenarios'].values()):
                    continue
                if index and any(x['formula']['residualShares'] for x in days[index-1]['scenarios'].values()):
                    continue
                example=deepcopy(job)
                history=spec['inventory'][index:index+q['warmupSessions']+1]
                ensure(history[-1]['day']==day['day']<t['day'],'Unverified active date')
                example['Request']['Days']=history
                jobs[n]['active']=example
                copy=deepcopy(example)
                copy['Cases'][0]['Rules']['entryFormula']=final
                jobs[n]['repeated']=copy
                break
    ensure(len(jobs)==64 and sha(wire(pins))==ENTRY_SET,'Unpinned strategy revisions')
    ensure(sum('active' in job for job in jobs.values())==15,'Missing positive controls')
    ensure(sum('reference' in job for job in jobs.values())==20,'Unexpected original control coverage')
    return jobs


GROUPS=dict(incident=('incident',),prior=('baseline','previous'),retry=('repaired','before'),
            activity=('active','repeated'),controls=('reference',))


def signature(job):
    return sha(wire([BINARY,job]))


def collect(work,group):
    binary=work/'original/replay'
    ensure(__debug__ and not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077
           and binary.resolve()==binary and sha(binary.read_bytes())==BINARY,'Detached r807 required')
    folder=work/'guard'/group
    folder.mkdir(mode=0o700,parents=True,exist_ok=True)
    ensure(folder.resolve()==folder,'Untrusted directory')
    for i,(n,job) in enumerate(tests().items(),1):
        names=GROUPS[group]
        for name in names:
            if name not in job:
                continue
            path=folder/(n+'-'+name+'.json.gz')
            key=signature(job[name])
            if not path.exists():
                ensure(sha(binary.read_bytes())==BINARY,'Program mismatch')
                proc=subprocess.run([*SANDBOX,str(binary)],input=wire(job[name]),env=LIMITS,
                                    capture_output=True,timeout=300)
                ensure(proc.returncode==0,n+' '+proc.stderr[:180].decode(errors='replace'))
                record=dict(input=key,output=proc.stdout.decode(),digest=sha(proc.stdout))
                save_once(path,gzip.compress(wire(record),mtime=0))
            record=json.loads(gzip.decompress(path.read_bytes()))
            ensure(record['input']==key and sha(record['output'].encode())==record['digest'],'Changed repeat')
        if i%8==0:
            print(group,i,flush=True)


if __name__=='__main__':
    os.umask(0o077)
    cli=argparse.ArgumentParser(description=__doc__)
    cli.add_argument('work',type=Path)
    cli.add_argument('group',choices=tuple(GROUPS))
    args=cli.parse_args()
    collect(args.work.resolve(),args.group)
