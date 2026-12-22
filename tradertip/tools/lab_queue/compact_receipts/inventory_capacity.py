"""Joint chart and inventory experiment on the same bounded 400 r807 trials."""
from contextlib import closing
from fractions import Fraction
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.formula_search import chart_storage
from tools.lab_queue.compact_receipts import inventory_schema as inv
from tools.lab_queue.compact_receipts.inventory_schema import DATA, HERE, REGISTRY, charts, schema, checked
from tools.lab_queue.compact_receipts.screen import ensure, readonly, sha, wire, dump

PROTOCOL = '9c69dc235af9406402c02dd26be3fdc486c0b84dcf29c4d626e9502db1d3e5bd'
N = 373


def build(root):
    tree = inv.stage(root/'reader')
    for filename,pin in charts.PINS.items():
        patch = charts.EVIDENCE/filename
        ensure(sha(patch.read_bytes())==pin,'chart patch changed')
        subprocess.run(['git','apply','--whitespace=error',str(patch)],cwd=tree,check=True)
    # Keep the pinned Go codec, SQL writer and checks. Parameterize the test cohort only.
    source = (HERE/'chart_schema_test.go.in').read_text()
    for n,old,new in [(2,'!=970','!='+str(N)),(1,'Mode string','Mode string\n        Mixed bool'),
                      (2,'i%8==0','(request.Mixed && i%8==0)')]:
        ensure(source.count(old)==n,'unknown chart test')
        source = source.replace(old,new)
    with (tree/'internal/minutetrial/inventory_capacity_test.go').open('x') as file:
        file.write(source)
    target = root/'combined.test'
    env = dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOMAXPROCS='2',
               GOTOOLCHAIN='local',TT_OFFLINE='1')
    subprocess.run(['go','test','-c','-trimpath','-p','2','-mod=readonly','-o',str(target),
                    './internal/minutetrial'],cwd=tree,env=env,check=True,timeout=240)
    return target


def copy_recent(src,db,ids):
    rows = [src.execute("""SELECT r.trial,t.specification,r.idea FROM factory_minute_screen r
             JOIN trial t ON t.id=r.trial AND t.result_sha256=r.sha256 WHERE r.rowid=?""",(i,)).fetchone()
            for i in ids]
    keys,specs,ideas = zip(*rows)
    ensure(len(set(keys))==len(set(specs))==400 and not set(specs)&set(ideas),'nonunique scope')
    counts = {}
    for table in schema.TABLES:
        values = tuple(sorted(set(specs+ideas))) if table=='specification' else keys
        col = 'id' if table in ('specification','trial') else 'trial'
        sql = 'SELECT rowid,* FROM '+table+' WHERE '+col+' IN ('+','.join('?'*len(values))+') ORDER BY rowid'
        db.execute('BEGIN IMMEDIATE')
        for row in src.execute(sql,values):
            schema.put(db,table,row)
        db.commit()
        counts[table] = db.execute('SELECT count(*) FROM '+table).fetchone()[0]
    ensure(counts['factory_minute_screen']==counts['trial']==400 and counts['factory_minute_chart']==N,
           'unexpected recent trials')
    for key in keys:
        schema.wal.validate(schema.wal.fetch(db,key))
    return counts


def components(db,mapped):
    result = {}
    dictionary = {}
    days = {}
    for i,name in enumerate(('instruments','portfolios')):
        items = db.execute("""SELECT length(p.document),length(s.receipt),coalesce(length(c.chart),0),
           t.data_sha256,json_type(p.document,'$.inventory')
           FROM factory_minute_screen s JOIN trial t ON t.id=s.trial AND t.result_sha256=s.sha256
           JOIN specification p ON p.id=t.specification LEFT JOIN factory_minute_chart c ON c.trial=s.trial
           WHERE (s.ticker='')=?""",(i,)).fetchall()
        ensure(len(items)==(27 if i else N),'wrong group size')
        docs,reports,graph = (sum(row[k] for row in items) for k in range(3))
        pins = set(row[3] for row in items if row[4]=='text')
        ensure(not pins or mapped,'unexpected initial key')
        extra = 0
        for pin in sorted(pins):
            ensure(pin not in dictionary,'shared inventory across categories')
            keys, = db.execute('SELECT keys_json FROM minute_inventory WHERE pin=?',(pin,)).fetchone()
            dictionary[pin] = name
            extra += len(keys.encode())+len(pin)+8
            for key in json.loads(keys):
                if key not in days:
                    h,raw = db.execute('SELECT pin,payload FROM minute_day WHERE id=?',(key,)).fetchone()
                    checked(raw,h,inv.DOCUMENT)
                    days[key] = name
                    extra += len(raw)+len(h)
                ensure(days[key]==name,'shared days across categories')
        if mapped and not i:
            graph += db.execute('SELECT sum(length(sha256)+length(payload)) FROM factory_minute_prices').fetchone()[0]
        result[name] = dict(records=len(items),byComponent=dict(protocol=docs+extra,report=reports,chart=graph))
    if mapped:
        ensure(db.execute('SELECT count(*) FROM minute_day').fetchone()==(len(days),) and
               db.execute('SELECT count(*) FROM minute_inventory').fetchone()==(len(dictionary),),'unused dictionary')
    return result


def estimate(db,plan,mapped):
    storage = charts.metrics(db)
    parts = components(db,mapped)
    totals = dict.fromkeys(('protocol','chart','report'),Fraction(0))
    for k,actual in parts.items():
        sample = plan['sample'][k]
        ensure(sample['records']==actual['records'],'group size changed')
        if not mapped:
            ensure(sample['byComponent']==actual['byComponent'],'baseline changed')
        for type_,size in actual['byComponent'].items():
            totals[type_] += Fraction(size*sample['steps'],sample['records'])
    projected = round(sum(totals.values()))
    ensure(mapped or projected==plan['projectedBytes'],'different projection')
    need = min(plan['spaceAboveReserve'],plan['registryHeadroom'])
    blocks = 190*storage['bytes']
    return dict(storage=storage,groups=parts,content={k:round(v) for k,v in totals.items()},
                projected=projected,contentGap=projected-need,blocks190=blocks,blocksGap=blocks-need)


def verify(plain,db):
    for sql in inv.INDEXES:
        original = plain.execute(sql).fetchall()
        ensure(len(original)==400 and db.execute(sql).fetchall()==original,'changed JSON index')
    for table in schema.TABLES[:-1]:
        sql = 'SELECT rowid,* FROM '+table+' ORDER BY rowid'
        query = 'SELECT * FROM minute_full_specification ORDER BY original_rowid' if table=='specification' else sql
        for a,b in zip(plain.execute(sql),db.execute(query),strict=True):
            ensure(a==b,'different '+table)
    sql = 'SELECT rowid,* FROM factory_minute_chart ORDER BY rowid'
    keys = set()
    for a,b in zip(plain.execute(sql),db.execute(sql),strict=True):
        ensure(a[:-1]==b[:-1] and chart_storage.chart_bytes(plain,a[-1],a[-2])==
               chart_storage.chart_bytes(db,b[-1],b[-2]),'different chart')
        if b[-1].startswith(chart_storage.TAG):
            keys.add(b[-1][4:68].decode())
    ensure(keys=={k for k, in db.execute('SELECT sha256 FROM factory_minute_prices')},'price links')


def run_case(binary,plan,mixed):
    ensure(shutil.disk_usage('/private/tmp').free>6<<30,'disk reserve')
    ids = list(range(plan['first'],plan['last']+1))
    with tempfile.TemporaryDirectory(prefix='tt-schema.',dir='/private/tmp') as folder,closing(readonly(REGISTRY)) as src:
        root = Path(folder).resolve()
        src.execute('PRAGMA query_only=ON')
        ddl = schema.schema(src)
        ensure(sha(wire(ddl))==schema.SCHEMA,'schema changed')
        with schema.fresh(root,'plain',ddl) as plain,schema.fresh(root,'restored',ddl) as db:
            counts = copy_recent(src,plain,ids)
            base = estimate(plain,plan,False)
            stats,_ = inv.write_documents(plain,db,ids,mixed=mixed)
            for table in schema.TABLES[1:-1]:
                db.execute('BEGIN IMMEDIATE')
                for row in plain.execute('SELECT rowid,* FROM '+table+' ORDER BY rowid'):
                    schema.put(db,table,row)
                db.commit()
            schema.wal.checkpoint(db)
            items = [dict(ID=i,Trial=trial,Ticker=symbol,Receipt=receipt,Chart=pin)
                     for i,trial,symbol,receipt,pin in plain.execute("""
                SELECT c.rowid,c.trial,s.ticker,c.result_sha256,c.sha256 FROM factory_minute_chart c
                JOIN factory_minute_screen s ON s.trial=c.trial AND s.sha256=c.result_sha256
                JOIN trial t ON t.id=c.trial AND t.result_sha256=c.result_sha256 ORDER BY c.rowid""")]
            ensure(len(items)==N,'incomplete chart list')
            logs = charts.run_test(root,binary,['TestStudyChartStorage'],dict(Mode='write',Mixed=mixed,Items=items))
            line, = [s for s in logs.splitlines() if s.startswith('study write ')]
            shared,legacy,other,rejected = map(int,line.split()[2:])
            ensure(shared==rejected and shared+legacy==N and other==0,'different chart coverage')
            verify(plain,db)
            result = estimate(db,plan,True)
            ensure(result['storage']['links']==shared,'chart link count')
            result['protocolLinks'] = stats['shared']
            print(line,result['projected'],result['contentGap'],result['blocksGap'],flush=True)
            return counts,base,result


def experiment():
    ensure(sha((DATA/'COMBINED.md').read_bytes())==PROTOCOL,'study protocol')
    plan = inv.chart_capacity.bounds()
    ensure(plan==json.loads((charts.DATA/'capacity.json').read_bytes()),'capacity sample')
    with tempfile.TemporaryDirectory(prefix='tt-combined.',dir='/private/tmp') as folder:
        binary = build(Path(folder).resolve())
        counts,base,mixed = run_case(binary,plan,True)
        check,again,shared = run_case(binary,plan,False)
        ensure(counts==check and base==again,'baseline drift')
    return dict(protocol=PROTOCOL,sample=plan['sampleSHA256'],asOf=plan['asOf'],counts=counts,
                disk=plan['spaceAboveReserve'],limit=plan['registryHeadroom'],
                baseline=base,mixed=mixed,shared=shared,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    os.umask(0o077)
    out = Path(sys.argv[1])
    ensure(__debug__ and not out.exists() and not out.is_symlink(),'new output required')
    dump(out,experiment())
