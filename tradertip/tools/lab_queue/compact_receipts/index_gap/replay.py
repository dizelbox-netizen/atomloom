"""Reproduce affected long-only portfolio trials outside the running service."""
import csv
from contextlib import closing
import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[3]))
from tools.lab_queue.compact_receipts.screen import ROOT, CARDS, REGISTRY, readonly, sha, wire, ensure
from tools.lab_queue.compact_receipts.portfolio_screen import decode_meta

DATA = ROOT/'docs/ui-audit/evidence/registry-screen-2026-12-20'
FIELDS = ('universeFormula','entryFormula','exitFormula','formulaSources','atomRegistrySHA256')
GAP = 'PLZL · 2026-07-11: в календаре расчёта пропущена дивидендная отсечка.'


def save_once(path, value):
    temp=path.with_name(path.name+'.'+str(os.getpid())+'.tmp')
    with temp.open('xb') as f:
        f.write(value)
    try:
        os.link(temp,path)
    except FileExistsError:
        ensure(path.read_bytes()==value,'Conflicting replay')
    finally:
        temp.unlink()


def inputs():
    with (DATA/'delta/portfolios.csv').open(encoding='utf-8-sig') as f:
        pool = [x for x in csv.DictReader(f) if x['complete']=='False' and int(x['rowid'])>61853]
    jobs = {}
    with closing(readonly(REGISTRY)) as db:
        db.execute("PRAGMA query_only=ON")
        for row in pool:
            result = db.execute("""SELECT f.rowid,f.idea,f.trial,f.version,f.sha256,t.recorded_at,
                t.specification,t.result_sha256,s.sha256,s.document,f.receipt
                FROM factory_minute_screen f JOIN trial t ON t.id=f.trial
                JOIN specification s ON s.id=t.specification WHERE f.rowid=? AND f.ticker=''""",
                (int(row['rowid']),)).fetchone()
            ensure(sha(result[-1])==row['receipt'], 'Changed receipt')
            r = json.loads(result[-1])
            if not any(d['scenarios']['base']['formula'].get('reason')==GAP for d in r['days']):
                continue
            meta = decode_meta(result[:-1])
            ensure(not meta['short'] and meta['pin']==row['receipt'] and meta['version']==row['version']
                   and r['trialID']==meta['trial'] and r['protocolSHA256']==meta['document']
                   and not r['executionAuthorized'] and not r['validatedOOS'], 'Receipt identity')
            spec = json.loads(result[-2])
            doc,h = db.execute("SELECT document,sha256 FROM specification WHERE id=?",(meta['idea'],)).fetchone()
            ensure(sha(doc)==h,'Strategy specification digest')
            registered = json.loads(doc)
            card = json.loads((CARDS/(meta['idea']+'.json')).read_bytes())
            rules = {k:card[k] for k in FIELDS}
            ensure(card['id']==meta['idea'] and registered['strategyVersionSHA256']==row['version']
                   and all(rules[k]==registered[k] for k in FIELDS),'Rules differ')
            policy = spec['policy']
            dates = policy['days']
            ensure([d['day'] for d in spec['inventory']]==policy['warmupDays']+dates
                   and [d['day'] for d in r['days']]==dates, 'Session list')
            n = dates.index('2026-07-13')
            ensure(dates[n-1]=='2026-07-10' and all(a['state']=='COMPLETE' and a['residualShares']==0
                   for pair in r['days'][n-1]['scenarios'].values() for a in pair.values()), 'Not flat')
            ensure(all(d in policy['execution']['index']['unpublished'] for d in ('2026-07-11','2026-07-12')),
                   'Unverified calendar')
            request = dict(Policy=policy['execution'], Days=spec['inventory'], warmupSessions=len(policy['warmupDays']),
                           ArchiveRoot=str(ROOT/'ai_strategy_data/raw'),
                           TermsRoot=str(ROOT/'data/archive/lab-minute-panel/terms'))
            name = row['number']
            ensure(name.isdigit() and name not in jobs,'Duplicate strategy')
            jobs[name] = (dict(Request=request,Cases=[dict(Name=name,Rules=rules)]), r)
    ensure(len(jobs)==11,'Changed cohort')
    return jobs


def replay(work, label, tail=False):
    ensure(not work.is_relative_to(ROOT) and label in ('original','candidate'),'Scratch directory required')
    binary=work/label/'replay'
    ensure(binary.resolve()==binary and binary.is_file(), 'Missing calculator')
    digest=sha(binary.read_bytes())
    dest=work/label/'results'
    dest.mkdir(exist_ok=True)
    jobs=inputs()
    for name in (reversed(jobs) if tail else jobs):
        job,r=jobs[name]
        path=dest/(name+'.json.gz')
        manifest=dest/(name+'.pins')
        signature=sha(wire([digest,job]))
        if not path.exists():
            if tail:
                # A low-priority second worker takes the last job while the first
                # one is still well away from the tail. Never schedule neighbours.
                todo=[n for n in jobs if not (dest/(n+'.json.gz')).exists()]
                if len(todo)<4 or name!=todo[-1]:
                    break
            proc=subprocess.run(['nice','-n','17','/usr/bin/sandbox-exec','-p',
                '(version 1)(allow default)(deny network*)(deny file-write*)',str(binary)],input=wire(job),
                capture_output=True,env={'PATH':'/usr/bin:/bin','GOMAXPROCS':'2','GOMEMLIMIT':'1100MiB'},timeout=1800)
            ensure(proc.returncode==0,proc.stderr.decode()[:250])
            data=proc.stdout
            if tail and next((n for n in jobs if not (dest/(n+'.json.gz')).exists()),None)==name:
                break
            if not path.exists():
                save_once(manifest,wire([signature,sha(data)]))
                save_once(path,gzip.compress(data,mtime=0))
        data=gzip.decompress(path.read_bytes())
        ensure(manifest.read_bytes()==wire([signature,sha(data)]) and sha(binary.read_bytes())==digest, 'Changed replay')
        row,=json.loads(data)['rows']
        result=row['Result']
        ensure(row['Name']==name and r['strategyVersionSHA256']==result['strategyVersionSHA256']
               and not result['executionAuthorized'] and not result['validatedOOS'],'Invalid result')
        if label=='original':
            ensure(all(result[k]==r[k] for k in ('days','totals','symbols')), 'Baseline differs')
        print(label,name,len(result['days']),len(row['Fills'] or []),flush=True)


if __name__=='__main__':
    os.umask(0o077)
    replay(Path(sys.argv[1]).resolve(),sys.argv[2],'--tail' in sys.argv[3:])
