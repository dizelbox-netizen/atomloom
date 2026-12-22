"""Exercise the TTG1 chart reader, writer and rollback on a private r807 registry."""
from contextlib import closing
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tempfile

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts import schema_snapshot as schema
from tools.lab_queue.compact_receipts.screen import REGISTRY, readonly, ensure, wire, sha, dump
from tools.lab_terminal.storage.stage import stage
from tools.formula_search import chart_storage as charts

EVIDENCE = schema.DATA.parent
DATA = EVIDENCE/'chart-schema-2026-12-20'
HERE = Path(__file__).resolve().parent
PINS = {
    'chart-storage-2026-12-17/grids.patch':'eb5207863cf219c4b9e4e30297a7aa95270e4b2dd8eb452dfa26517deaa00cf6',
    'packed-ledger-2026-12-17/compat.patch':'70df7a54c10792db8b9691172e4fd6f7f41a5c3c93150365f85baffa1178231a'
}
PROTOCOL = 'bdcc10a9f197a3588269efba534176e5db316b5e0413fe18f727dc62cd721cd6'


def run_test(root, target, names, payload=None):
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    proc = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/target),
                           '-test.run=^('+'|'.join(names)+')$','-test.timeout=15m','-test.v'],
                          input=wire(payload), env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                          cwd=root, capture_output=True, timeout=930)
    output = proc.stdout.decode(errors='replace')
    ensure(proc.returncode==0 and all('--- PASS: '+name+' ' in output for name in names),
           'Reader test failed '+(output+proc.stderr.decode(errors='replace'))[:340])
    return output


def build(root):
    tree = stage(root/'reader')
    for filename,pin in PINS.items():
        patch = EVIDENCE/filename
        ensure(sha(patch.read_bytes())==pin,'Patch drift')
        subprocess.run(['git','apply','--whitespace=error',str(patch)],cwd=tree,check=True)
    test = tree/'internal/minutetrial/chart_schema_test.go'
    test.write_bytes((HERE/'chart_schema_test.go.in').read_bytes())
    env = dict(os.environ,GOENV='off',GOWORK='off',GOAUTH='off',GOPROXY='off',GOMAXPROCS='2',
               GOTOOLCHAIN='local',TT_OFFLINE='1')
    binaries = {}
    for pkg,target,tests in [('./internal/minutetrial','charts.test',['TestSharedGridStorage']),
                             ('.','web.test',['TestNewSharedChartStorageIsExplicit','TestWebChartSharedThenRollback'])]:
        subprocess.run(['go','test','-c','-trimpath','-p','2','-mod=readonly','-o',str(root/target),pkg],
                       cwd=tree,env=env,check=True,timeout=240)
        run_test(root,target,tests)
        binaries[pkg] = dict(binary=sha((root/target).read_bytes()),tests=tests)
        print(pkg,'verified',flush=True)
    return binaries


def native(root, mode, items):
    logs = run_test(root,'charts.test',['TestStudyChartStorage'],dict(Mode=mode,Items=items))
    line, = [s for s in logs.splitlines() if s.startswith('study '+mode+' ')]
    shared,legacy,other,rejected = map(int,line.split()[2:])
    ensure(shared==rejected and shared+legacy==len(items), 'Legacy acceptance mismatch')
    print(mode,shared,legacy,flush=True)
    return dict(shared=shared,legacy=legacy,noncanonical=other,legacyRefusals=rejected)


def populate(src,plain,target):
    _,_,where,digest = schema.readers(src,schema.wal.selection())
    counts = {}
    for table in schema.TABLES:
        condition,keys = where[table]
        rows = src.execute('SELECT rowid,* FROM '+table+' WHERE '+condition+' ORDER BY rowid',keys)
        dests = (plain,) if table=='factory_minute_chart' else (plain,target)
        n = 0
        for n,row in enumerate(rows,1):
            if n%32==1:
                ensure(shutil.disk_usage('/private/tmp').free>6<<30,'Insufficient storage')
                for db in dests:
                    db.execute('BEGIN IMMEDIATE')
            for db in dests:
                schema.put(db,table,row)
                if n%32==0:
                    db.commit()
        for db in dests:
            db.commit()
        counts[table] = n
    ensure(list(counts.values())==[1665,1024,2049,1024,970],'Changed sample')
    items = [dict(ID=i,Trial=trial,Ticker=symbol,Receipt=receipt,Chart=pin)
             for i,trial,symbol,receipt,pin in plain.execute("""
        SELECT c.rowid,c.trial,s.ticker,c.result_sha256,c.sha256 FROM factory_minute_chart c
        JOIN factory_minute_screen s ON s.trial=c.trial AND s.sha256=c.result_sha256
        JOIN trial t ON t.id=c.trial AND t.result_sha256=c.result_sha256 ORDER BY c.rowid""")]
    ensure(len(items)==970,'Missing chart links')
    schema.wal.checkpoint(plain)
    schema.wal.checkpoint(target)
    return counts,items,digest


def metrics(db):
    schema.wal.checkpoint(db)
    scalar = lambda query: db.execute(query).fetchone()[0]
    pages = scalar('PRAGMA page_count')
    page_size = scalar('PRAGMA page_size')
    charts_total,linked,blobs = db.execute("""SELECT count(*),sum(substr(chart,1,4)=X'54544731'),
        sum(length(chart)) FROM factory_minute_chart""").fetchone()
    grids = grid_bytes = 0
    if scalar("SELECT count(*) FROM sqlite_schema WHERE name='factory_minute_prices'"):
        grids,grid_bytes = db.execute('SELECT count(*),sum(length(payload)) FROM factory_minute_prices').fetchone()
    file = Path(db.execute('PRAGMA database_list').fetchone()[2])
    ensure(file.stat().st_size==page_size*pages,'Database size mismatch')
    return dict(bytes=page_size*pages,freeBytes=page_size*scalar('PRAGMA freelist_count'),
                charts=charts_total,links=linked,grids=grids,gridBytes=grid_bytes,chartBytes=blobs)


def check(plain,db,items,mode):
    ensure(schema.catalog_counts(plain)==schema.catalog_counts(db)==dict(withIdea=1024,reports=1024),
           'Missing JSON index rows')
    for name in schema.TABLES[:-1]:
        sql = 'SELECT rowid,* FROM '+name+' ORDER BY rowid'
        for a,b in zip(plain.execute(sql),db.execute(sql),strict=True):
            ensure(a==b,'Changed metadata, protocol or report')
    sql = 'SELECT rowid,* FROM factory_minute_chart ORDER BY rowid'
    links,keys = [],set()
    for index,(source,current,item) in enumerate(zip(plain.execute(sql),db.execute(sql),items,strict=True)):
        ensure(source[:-1]==current[:-1] and tuple(source[:4])==(
            item['ID'],item['Trial'],item['Receipt'],item['Chart']),'Chart ID drift')
        pin = item['Chart']
        raw = charts.chart_bytes(plain,source[-1],pin)
        ensure(raw==charts.chart_bytes(db,current[-1],pin),'Different chart')
        if mode=='mixed':
            schema.wal.validate(schema.wal.fetch(plain,item['Trial']))
            if index%8==0:
                ensure(source[-1]==current[-1],'Changed pinned legacy blob')
        if current[-1].startswith(charts.TAG):
            ensure(mode=='mixed','Unexpected dependency after rollback')
            key = current[-1][4:68].decode()
            keys.add(key)
            links.append((item['Trial'],key))
        else:
            ensure(current[-1].startswith(b'\x1f\x8b'),'Missing gzip')
    if mode=='mixed':
        ensure(keys=={r[0] for r in db.execute('SELECT sha256 FROM factory_minute_prices')},
               'Orphan or missing prices')
        ensure([(t,n,s) for t,n,s in schema.schema(db) if n!='factory_minute_prices']==schema.schema(plain),
               'Unexpected schema change')
    else:
        ensure(schema.schema(db)==schema.schema(plain),'Original schema not restored')
    return links


def snapshot(db,trial):
    row = db.execute('SELECT chart,sha256 FROM factory_minute_chart WHERE trial=?',(trial,)).fetchone()
    return row[0],sha(charts.chart_bytes(db,*row))


def damage(db,links):
    first, key = links[0]
    second,other = next((trial,k) for trial,k in links if k!=key)
    a,b = snapshot(db,first),snapshot(db,second)
    flags = {}
    for action,query in [('missing','DELETE FROM factory_minute_prices WHERE sha256=?'),
                         ('damaged',"UPDATE factory_minute_prices SET payload=X'01' WHERE sha256=?")]:
        db.execute('BEGIN IMMEDIATE')
        try:
            ensure(db.execute(query,(other,)).rowcount==1,'Missing test target')
            before = db.total_changes
            try:
                charts.restore_gzip(db,[first,second])
            except ValueError as e:
                ensure(str(e) in ('missing price grid','chart checksum mismatch') and db.total_changes==before+1
                       and snapshot(db,first)==a,'Did not undo first update')
                flags[action] = True
            else:
                raise ValueError('Bad grid accepted')
        finally:
            db.rollback()
        ensure(snapshot(db,second)==b,'Corrupt dependency persisted')
    return flags


def restore(root,db,links):
    path = root/'restored.sqlite'
    ensure(path.resolve()==path and Path(db.execute('PRAGMA database_list').fetchone()[2])==path,
           'Private copy required')
    first = links[0][0]
    with closing(sqlite3.connect(path.as_uri()+'?mode=ro',uri=True,isolation_level=None)) as reader:
        reader.execute('PRAGMA query_only=ON')
        reader.execute('BEGIN')
        before,pin = snapshot(reader,first)
        ensure(before.startswith(charts.TAG),'Not a mixed database')
        db.execute('BEGIN IMMEDIATE')
        try:
            changed = charts.restore_gzip(db,[n for n,_ in links])
            ensure(changed==len(links) and db.execute(
                "SELECT count(*) FROM factory_minute_chart WHERE substr(chart,1,4)=X'54544731'").fetchone()==(0,),
                'Not all dependencies removed')
            db.execute('DROP TABLE factory_minute_prices')
            db.commit()
        except Exception:
            db.rollback()
            raise
        peak = Path(str(path)+'-wal').stat().st_size
        ensure(snapshot(reader,first)==(before,pin),'Inconsistent read snapshot')
        reader.commit()
        after,check_pin = snapshot(reader,first)
        ensure(after.startswith(b'\x1f\x8b') and check_pin==pin,'Stale reader')
    return dict(changed=changed,snapshotPreserved=True,walBytesAtCommit=peak)


def experiment(root):
    ensure(sha((DATA/'PROTOCOL.md').read_bytes())==PROTOCOL,'Changed protocol')
    builds = build(root)
    with closing(readonly(REGISTRY)) as src:
        src.execute('PRAGMA query_only=ON')
        ddl = schema.schema(src)
        ensure(src.execute('PRAGMA query_only').fetchone()==(1,) and sha(wire(ddl))==schema.SCHEMA,'Schema drift')
        with schema.fresh(root,'plain',ddl) as plain, schema.fresh(root,'restored',ddl) as db:
            counts,items,digest = populate(src,plain,db)
            stats = {'plain':metrics(plain),'withoutCharts':metrics(db)}
            print('Loaded',counts,flush=True)
            original = native(root,'write',items)
            stats['mixed'] = metrics(db)
            links = check(plain,db,items,'mixed')
            ensure(original['shared']==len(links)==stats['mixed']['links'],'Inconsistent counts')
            print('Verified mixed format',len(links),flush=True)
            faults = damage(db,links)
            rollback = restore(root,db,links)
            stats['restored'] = metrics(db)
            check(plain,db,items,'restored')
            old = native(root,'restored',items)
            ensure(old['legacy']==970 and stats['restored']['grids']==0,'Legacy restoration failed')
    return dict(protocol=PROTOCOL,schema=schema.SCHEMA,sample=digest,counts=counts,builds=builds,
                mixed=original,restored=old,storage=stats,damage=faults,rollback=rollback,
                executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    os.umask(0o077)
    output = Path(sys.argv[1])
    ensure(__debug__ and not output.exists() and not output.is_symlink(),'New output required')
    with tempfile.TemporaryDirectory(prefix='tt-schema.',dir='/private/tmp') as temp:
        result = experiment(Path(temp).resolve())
    dump(output,result)
    print(result['storage'])
