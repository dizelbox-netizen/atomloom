"""Independently reproduce the portfolio added between ledger records 69731 and 69746."""
from contextlib import closing
import csv
from decimal import Decimal
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts.index_gap.replay import FIELDS
from tools.lab_queue.compact_receipts.portfolio_screen import decode_meta
from tools.lab_queue.compact_receipts.screen import CARDS, REGISTRY, ROOT, readonly, sha, wire, ensure
from tools.lab_queue.compact_receipts.window_guard import history

DATA = ROOT/'docs/ui-audit/evidence/registry-update-2026-12-20'
PROTOCOL = '0f2ae0c4bde7d2f32f9bc5bbdbb052cead3af7024cfcce0fdb8a594aed64ec86'
COHORT = 'c091f3325dde0fc9d0dfd3917faf3bc2fe0b2031e85be1aad3ea347c3ce321ff'


def source():
    table = DATA/'delta/portfolios.csv'
    ensure(sha((DATA/'PROTOCOL.md').read_bytes())==PROTOCOL and sha(table.read_bytes())==COHORT,
           'changed scope')
    with table.open(encoding='utf-8-sig') as f:
        expected, = csv.DictReader(f)
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        row, = db.execute("""SELECT r.rowid,r.idea,r.trial,r.version,r.sha256,t.recorded_at,
            t.specification,t.result_sha256,p.sha256,p.document,r.receipt,t.data_sha256,c.document,c.sha256
            FROM factory_minute_screen r JOIN trial t ON t.id=r.trial
            JOIN specification p ON p.id=t.specification JOIN specification c ON c.id=r.idea
            WHERE r.rowid BETWEEN 69732 AND 69746 AND r.ticker=''""").fetchall()
    meta = decode_meta(row[:10])
    name = expected['number']
    ensure(not meta['short'] and meta['pin']==expected['receipt']==sha(row[10])
           and meta['pos']==int(expected['rowid']) and sha(row[12])==row[13] and name=='3294',
           'portfolio record mismatch')
    card = json.loads(row[12])
    current = json.loads((CARDS/(meta['idea']+'.json')).read_bytes())
    rules = {key:card[key] for key in FIELDS}
    ensure(all(current[k]==v for k,v in rules.items()) and current['id']==meta['idea']
           and meta['version']==card['strategyVersionSHA256']==expected['version'],'strategy changed')
    spec = json.loads(row[9])
    report = json.loads(row[10],parse_float=Decimal)
    ensure(report['protocolSHA256']==meta['document'] and report['trialID']==meta['trial']
           and report['ideaID']==meta['idea'] and not report['executionAuthorized']
           and not report['validatedOOS'],'unmatched result')
    policy = spec['policy']
    days = spec['inventory']
    ensure(sha(json.dumps(days,ensure_ascii=False,separators=(',',':')).encode())==row[11]
           and [x['day'] for x in days]==policy['warmupDays']+meta['dates']
           and [x['day'] for x in report['days']]==meta['dates']
           and len(meta['dates'])==162 and len(policy['warmupDays'])==48,'calendar mismatch')
    request = dict(ArchiveRoot=str(ROOT/'ai_strategy_data/raw'),
                   TermsRoot=str(ROOT/'data/archive/lab-minute-panel/terms'),
                   Policy=policy['execution'],Days=days,warmupSessions=len(policy['warmupDays']))
    job = dict(Request=request,Cases=[dict(Name=name,Rules=rules)])
    return name, (job,meta['version'],report,len(meta['dates'])), expected


def run(work,store):
    binary = work/'original/replay'
    ensure(work.resolve()==work and not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077
           and binary.resolve()==binary and sha(binary.read_bytes())==history.BINARY
           and shutil.disk_usage(work).free>6<<30,'private r807 and space required')
    name,(job,*_),_ = source()
    store.mkdir(mode=0o700,exist_ok=False)
    result = subprocess.run([*history.SANDBOX,str(binary)],input=wire(job),capture_output=True,
                            env=dict(history.LIMITS,GOMEMLIMIT='1200MiB'),timeout=2700)
    ensure(result.returncode==0 and sha(binary.read_bytes())==history.BINARY,'offline replay failed')
    obj = dict(input=history.signature(job),output=result.stdout.decode(),digest=sha(result.stdout))
    history.save_once(store/(name+'.json.gz'),gzip.compress(wire(obj),mtime=0))


def check(store,out):
    name,task,expected = source()
    obj = json.loads(gzip.decompress((store/(name+'.json.gz')).read_bytes()))
    (item,_), = history.CHECK['saved'](obj['output'].encode())
    original = {k:v for k,v in task[2].items() if k not in ('trialID','protocolSHA256','ideaID')}
    ensure(item['Result']==original,'calculation differs from registered result')
    history.verify(store,out,{name:task},False)
    with (out/'portfolios.csv').open(encoding='utf-8-sig') as f:
        replay, = csv.DictReader(f)
    for field in ('capital','days','incompleteEntryDays'):
        ensure(Decimal(replay[field])==Decimal(expected[field]),'changed inputs')
    for k in expected:
        if k.startswith(('base_','stress_')):
            ensure(Decimal(replay[k])==Decimal(expected[k]),'changed '+k)
    ensure(replay['changedDays']=='0' and replay['complete']==expected['complete']=='True'
           and replay['passed']==expected['passed'],'changed result')


if __name__=='__main__':
    os.umask(0o077)
    action,first,second = sys.argv[1:]
    ensure(action in ('run','check'),'expected run or check')
    (run if action=='run' else check)(Path(first),Path(second))
