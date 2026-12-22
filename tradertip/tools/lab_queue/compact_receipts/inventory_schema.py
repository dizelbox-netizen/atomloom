"""Shared minute inventory on private r807 snapshots. Never connect to a writable live registry."""
from collections import Counter
from contextlib import closing
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts import chart_capacity, chart_schema as charts, schema_snapshot as schema
from tools.lab_queue.compact_receipts.screen import REGISTRY, readonly, sha, ensure, wire, dump
from tools.lab_queue.compact_receipts.store import checked, DOCUMENT
from tools.lab_terminal.storage.stage import stage

HERE = Path(__file__).resolve().parent
DATA = charts.EVIDENCE / 'inventory-schema-2026-12-20'
PROTOCOL = '7a7d04b0e7e4ee7460d097be2196b259c0e03db07c253105f42ff0e2d5f025f8'
MARK = 'TTI1:'
DDL = """
CREATE TABLE minute_day (
    id INTEGER PRIMARY KEY, pin TEXT UNIQUE NOT NULL,
    payload BLOB NOT NULL CHECK(length(payload) BETWEEN 2 AND 4194304 AND json_type(payload)='object')
);
CREATE TABLE minute_inventory (
    pin TEXT PRIMARY KEY, keys_json TEXT NOT NULL
        CHECK(json_type(keys_json)='array' AND json_array_length(keys_json) BETWEEN 1 AND 4096),
    bytes INTEGER NOT NULL CHECK(bytes BETWEEN 2 AND 4194304)
) WITHOUT ROWID;
CREATE VIEW minute_full_specification AS
SELECT s.rowid AS original_rowid, s.id, s.sha256,
    CASE WHEN substr(json_extract(s.document,'$.inventory'),1,5)='TTI1:' THEN
        (SELECT CASE WHEN count(d.id)=json_array_length(i.keys_json)
                        AND sum(length(d.payload))+count(*)+1=i.bytes
                        AND i.bytes+length(s.document)-71<=4194304 THEN
            CAST(replace(CAST(s.document AS TEXT),'"TTI1:'||i.pin||'"',
                 '['||group_concat(CAST(d.payload AS TEXT),',' ORDER BY j.key)||']') AS BLOB)
            ELSE NULL END
         FROM minute_inventory i JOIN json_each(i.keys_json) j
         LEFT JOIN minute_day d ON d.id=j.value AND j.type='integer'
         WHERE i.pin=substr(json_extract(s.document,'$.inventory'),6))
    ELSE s.document END AS document,
    s.registered_at,s.trial_budget,s.status
FROM specification s;
"""
INDEXES = [
    """SELECT id,COALESCE(json_extract(document,'$.ideaID'),json_extract(document,'$.protocol.ideaID'))
       FROM specification INDEXED BY lab_specification_by_idea
       WHERE COALESCE(json_extract(document,'$.ideaID'),json_extract(document,'$.protocol.ideaID'))>'' ORDER BY id""",
    """SELECT trial,CAST(json_extract(receipt,'$.capitalRub') AS REAL),
       json_extract(receipt,'$.totals."double-cost-delay".formula'),json_array_length(receipt,'$.days')
       FROM factory_minute_screen INDEXED BY lab_minute_catalog_v1 WHERE json_valid(receipt) ORDER BY trial"""
]


def fields(pairs):
    result = dict(pairs)
    ensure(len(result) == len(pairs), 'duplicate field')
    return result


def separate(doc, data_pin):
    # Only share inventories whose exact original wire bytes can be reconstructed.
    # No assumptions about the preceding or following key. Reject ambiguous markers.
    doc_json = json.loads(doc, object_pairs_hook=fields)
    items = doc_json.get('inventory')
    ensure(isinstance(items,list) and 0 < len(items) <= 4096 and
           all(isinstance(item,dict) for item in items), 'inventory list required')
    days = [json.dumps(x,ensure_ascii=False,separators=(',',':'),allow_nan=False).encode() for x in items]
    raw = checked(b'['+b','.join(days)+b']',data_pin,DOCUMENT)
    marker = wire(MARK+data_pin)
    ensure(len(marker)==71 and marker not in doc and doc.count(raw)==1, 'ambiguous inventory')
    short = doc.replace(raw,marker)
    ensure(json.loads(short)['inventory']==MARK+data_pin and short.replace(marker,raw)==doc,
           'unrecoverable inventory')
    return short,raw,days


class Inventory:
    def __init__(self):
        self.arrays = {}
        self.days = {}
        self.totals = Counter()

    def observe(self, doc, data_pin):
        short,raw,days = separate(doc,data_pin)
        self.totals.update(documents=1,documentBytes=len(doc),arrayBytes=len(raw),days=len(days),
                           dailyBytes=sum(map(len,days)))
        old = self.arrays.setdefault(data_pin, raw)
        ensure(old==raw,'array mismatch')
        for day in days:
            self.days.setdefault(day,len(day))
        return short,raw,days

    def stats(self):
        return dict(self.totals,distinctArrays=len(self.arrays),distinctDays=len(self.days),
                    uniqueArrayBytes=sum(map(len,self.arrays.values())),uniqueDayBytes=sum(self.days.values()))


class Dictionary:
    def __init__(self,db):
        self.db = db
        self.keys = {}
        self.arrays = set()
        self.shared = 0

    def insert(self,pin,raw,days):
        ensure(self.db.in_transaction,'transaction required')
        self.shared += 1
        if pin in self.arrays:
            return
        ids = []
        for day in days:
            if day not in self.keys:
                self.keys[day] = self.db.execute('INSERT INTO minute_day(pin,payload) VALUES(?,?)',
                                                 (sha(day),day)).lastrowid
            ids.append(self.keys[day])
        self.db.execute('INSERT INTO minute_inventory VALUES(?,?,?)',(pin,wire(ids).decode(),len(raw)))
        self.arrays.add(pin)


def measure(db):
    schema.wal.checkpoint(db)
    query = lambda sql: db.execute(sql).fetchone()[0]
    size = query('PRAGMA page_size')
    length = query('PRAGMA page_count')*size
    path = Path(db.execute('PRAGMA database_list').fetchone()[2])
    ensure(length==path.stat().st_size, 'file size')
    return dict(bytes=length,freeBytes=size*query('PRAGMA freelist_count'),
                documentBytes=query('SELECT sum(length(document)) FROM specification'))


def write_documents(plain,db,ids,*,mixed=True):
    rows = plain.execute("""SELECT s.rowid,s.*,t.data_sha256,r.rowid FROM specification s
        LEFT JOIN trial t ON t.specification=s.id LEFT JOIN factory_minute_screen r ON r.trial=t.id
        ORDER BY s.rowid""")
    ranks = {key:i for i,key in enumerate(ids,1)}
    inventory, storage = Inventory(), Dictionary(db)
    selected = []
    db.executescript(DDL)
    db.execute('BEGIN IMMEDIATE')
    for record in rows:
        row,pin,index = record[:-2],record[-2],record[-1]
        raw = checked(row[3],row[2],DOCUMENT)
        if index is not None:
            short,array,days = inventory.observe(raw,pin)
            if not mixed or ranks[index]%8:
                storage.insert(pin,array,days)
                row = row[:3]+(short,)+row[4:]
                selected.append(row[1])
        schema.put(db,'specification',row)
    db.commit()
    expected = len(ids)-len(ids)//8 if mixed else len(ids)
    ensure(inventory.totals['documents']==len(ids) and len(selected)==expected,'coverage')
    return dict(source=inventory.stats(),shared=storage.shared,legacy=len(ids)-storage.shared,
                uniqueDays=len(storage.keys),uniqueInventories=len(storage.arrays),
                bytesDays=db.execute('SELECT sum(length(payload)) FROM minute_day').fetchone()[0],
                bytesKeys=db.execute('SELECT sum(length(keys_json)) FROM minute_inventory').fetchone()[0]),selected


def check_rows(plain,db,expanded):
    index_counts = []
    for sql in INDEXES:
        original = plain.execute(sql).fetchall()
        ensure(len(original)==1024 and original==db.execute(sql).fetchall(),'index results')
        index_counts.append(len(original))
    for table in schema.TABLES:
        query = 'SELECT rowid,* FROM '+table+' ORDER BY rowid'
        actual = 'SELECT * FROM minute_full_specification ORDER BY original_rowid' if (
            expanded and table=='specification') else query
        for a,b in zip(plain.execute(query),db.execute(actual),strict=True):
            ensure(a==b,'changed '+table)
    if expanded:
        for pin,payload in db.execute('SELECT pin,payload FROM minute_day'):
            checked(payload,pin,DOCUMENT)
    else:
        ensure(schema.schema(db)==schema.schema(plain),'schema not restored')
    return index_counts


def read_full(db,key):
    row = db.execute("""SELECT p.document,p.sha256,t.data_sha256 FROM minute_full_specification p
         JOIN trial t ON t.specification=p.id WHERE p.id=?""",(key,)).fetchone()
    ensure(row and row[0] is not None,'missing inventory')
    return checked(row[0],row[1],DOCUMENT),row[2]


def restore_batch(db,keys):
    ensure(db.in_transaction,'transaction required')
    db.execute('SAVEPOINT recover_inventory')
    try:
        for key in keys:
            doc,pin = read_full(db,key)
            short,_,_ = separate(doc,pin)
            changed = db.execute('UPDATE specification SET document=? WHERE id=? AND document=?',
                                 (doc,key,short)).rowcount
            ensure(changed==1,'unmatched reference')
    except BaseException:
        db.execute('ROLLBACK TO recover_inventory')
        raise
    finally:
        db.execute('RELEASE recover_inventory')



def faults(db,keys):
    def dependency(key):
        pin = db.execute('SELECT data_sha256 FROM trial WHERE specification=?',(key,)).fetchone()[0]
        return json.loads(db.execute('SELECT keys_json FROM minute_inventory WHERE pin=?',(pin,)).fetchone()[0])
    first = keys[0]
    deps = set(dependency(first))
    second,ref = next((k,d) for k in keys[1:] for d in dependency(k) if d not in deps)
    initial = db.execute('SELECT document FROM specification WHERE id=?',(first,)).fetchone()[0]
    payload = db.execute('SELECT payload FROM minute_day WHERE id=?',(ref,)).fetchone()[0]
    corrupt = bytearray(payload)
    ensure(corrupt[:2]==b'{"' and chr(corrupt[2]).isalpha(),'unknown day encoding')
    corrupt[2] ^= 32  # Same length and valid JSON, different bytes.
    cases = {'missing':'missing inventory','changed':'wrong content length or SHA-256'}
    for case,message in cases.items():
        db.execute('BEGIN IMMEDIATE')
        try:
            if case=='missing':
                db.execute('DELETE FROM minute_day WHERE id=?',(ref,))
            else:
                db.execute('UPDATE minute_day SET payload=? WHERE id=?',(bytes(corrupt),ref))
            before = db.total_changes
            try:
                restore_batch(db,[first,second])
            except ValueError as err:
                ensure(str(err)==message and db.total_changes==before+1 and db.execute(
                    'SELECT document FROM specification WHERE id=?',(first,)).fetchone()==(initial,),
                    'unexpected failure or incomplete undo')
            else:
                raise AssertionError('damaged inventory accepted')
        finally:
            db.rollback()
        read_full(db,second)
    return dict(missing=True,changedSameSize=True,undoneFirstUpdate=True)


def recent(root,ddl):
    baseline = json.loads((charts.DATA/'capacity.json').read_bytes())
    ensure(baseline==chart_capacity.bounds(),'recent boundary changed')
    ids = list(range(baseline['first'],baseline['last']+1))
    result = {}
    # Only specification rows and their dictionary are counted for this slice.
    # Both sides retain the idea expression index and original rowids.
    with closing(readonly(REGISTRY)) as src:
        src.execute('PRAGMA query_only=ON')
        with schema.fresh(root,'plain',ddl) as a,schema.fresh(root,'restored',ddl) as b:
            b.executescript(DDL)
            scope = Inventory()
            table = Dictionary(b)
            a.execute('BEGIN IMMEDIATE')
            b.execute('BEGIN IMMEDIATE')
            for rank,pos in enumerate(ids,1):
                row = src.execute("""SELECT p.rowid,p.*,t.data_sha256 FROM factory_minute_screen r
                    JOIN trial t ON t.id=r.trial AND t.result_sha256=r.sha256
                    JOIN specification p ON p.id=t.specification WHERE r.rowid=?""",(pos,)).fetchone()
                row,pin = row[:-1],row[-1]
                schema.put(a,'specification',row)
                short,array,days = scope.observe(checked(row[3],row[2],DOCUMENT),pin)
                if rank%8:
                    table.insert(pin,array,days)
                    row = row[:3]+(short,)+row[4:]
                schema.put(b,'specification',row)
            a.commit()
            b.commit()
            ensure(scope.totals['documentBytes']==sum(q['byComponent']['protocol'] for q in baseline['sample'].values()),
                   'recent document totals')
            for x,y in zip(a.execute('SELECT rowid,* FROM specification ORDER BY rowid'),
                           b.execute('SELECT * FROM minute_full_specification ORDER BY original_rowid'),strict=True):
                ensure(x==y,'recent bytes changed')
            ensure(a.execute(INDEXES[0]).fetchall()==b.execute(INDEXES[0]).fetchall(),'recent idea index')
            result=dict(source=scope.stats(),shared=table.shared,plain=measure(a),mixed=measure(b),
                        first=ids[0],last=ids[-1],sample=baseline['sampleSHA256'])
    return result


def populate(plain,db,where,ids):
    with closing(readonly(REGISTRY)) as src:
        src.execute('PRAGMA query_only=ON')
        for table in schema.TABLES:
            condition,keys = where[table]
            query = 'SELECT rowid,* FROM '+table+' WHERE '+condition+' ORDER BY rowid'
            plain.execute('BEGIN IMMEDIATE')
            for i,row in enumerate(src.execute(query,keys)):
                if not i%64:
                    ensure(shutil.disk_usage('/private/tmp').free>6<<30,'insufficient space')
                schema.put(plain,table,row)
            plain.commit()
    base = measure(plain)
    ensure(base['bytes']==json.loads((schema.DATA/'results.json').read_bytes())['bytes']['plain'],
           'unexpected base size')
    source,keys = write_documents(plain,db,ids)
    for table in schema.TABLES[1:]:
        db.execute('BEGIN IMMEDIATE')
        for row in plain.execute('SELECT rowid,* FROM '+table+' ORDER BY rowid'):
            schema.put(db,table,row)
        db.commit()
    small = measure(db)
    print('mixed',source,base,small,flush=True)
    return source,keys,base,small


def recover(root,db,keys):
    with closing(sqlite3.connect((root/'restored.sqlite').as_uri()+'?mode=ro',uri=True,
                                 isolation_level=None)) as reader:
        reader.execute('PRAGMA query_only=ON')
        reader.execute('BEGIN')
        find = 'SELECT document FROM specification WHERE id=?'
        first = (keys[0],)
        old = reader.execute(find,first).fetchone()
        full,_ = read_full(reader,keys[0])
        ensure(old!=(full,), 'legacy reference')
        db.execute('BEGIN IMMEDIATE')
        try:
            restore_batch(db,keys)
            ensure(db.execute("""SELECT count(*) FROM specification
                WHERE json_type(document,'$.inventory')='text'""").fetchone()==(0,), 'dangling markers')
            for item in ('VIEW minute_full_specification','TABLE minute_inventory','TABLE minute_day'):
                db.execute('DROP '+item)
            db.commit()
        except BaseException:
            db.rollback()
            raise
        peak = (root/'restored.sqlite-wal').stat().st_size
        ensure(reader.execute(find,first).fetchone()==old and read_full(reader,keys[0])[0]==full,'unstable read')
        reader.commit()
        ensure(reader.execute(find,first).fetchone()==(full,),'stale read')
    return dict(snapshotPreserved=True,walBytesAtCommit=peak,restored=len(keys))


def ledger(root,records,keys,mode):
    target = 'expanded.test' if mode=='expanded' else 'stock.test'
    logs = charts.run_test(root,target,['TestInventoryRead'],dict(Mode=mode,Records=records,References=keys))
    line, = [s for s in logs.splitlines() if s.startswith('read '+mode+' ')]
    exact,mismatches = map(int,line.split()[2:])
    expected = len(keys) if mode=='legacy' else 0
    ensure(mismatches==expected and exact+mismatches==1024,'Go reader counts')
    print(line,flush=True)
    return dict(exact=exact,different=mismatches)


def native(root,records,keys):
    tree = stage(root/'reader')
    env = dict(os.environ,GOENV='off',GOWORK='off',GOPROXY='off',GOAUTH='off',GOMAXPROCS='2',
               GOTOOLCHAIN='local',TT_OFFLINE='1')
    tests = {'web':('.', 'TestInventoryOverview'),'court':('cmd/strategycourt','TestInventoryCourt'),
             'ledger':('internal/minutetrial','TestInventoryRead')}
    results = {}
    for name,(pkg,test) in tests.items():
        if name!='ledger':
            with (tree/pkg/'inventory_portfolios_test.go').open('xb') as f:
                f.write((HERE/'inventory_portfolios_test.go.in').read_bytes())
        with (tree/pkg/'inventory_snapshot_test.go').open('xb') as f:
            f.write((HERE/('inventory_'+name+'_test.go.in')).read_bytes())
        for tag in (('stock','expanded') if name=='ledger' else (name,)):
            if tag=='expanded':
                # Redirect only the two full-document queries in the disposable Go source.
                file = tree/pkg/'ledger.go'
                text = file.read_text()
                for part in (' WHERE id=', ' p WHERE p.id='):
                    before = 'FROM specification'+part
                    ensure(text.count(before)==1,'r807 reader changed')
                    text = text.replace(before,'FROM minute_full_specification'+part)
                file.write_text(text)
            target = tag+'.test'
            subprocess.run(['go','test','-c','-p','2','-mod=readonly','-trimpath','-o',str(root/target),
                            './'+pkg],env=env,cwd=tree,check=True,timeout=240)
            if name!='ledger':
                messages = charts.run_test(root,target,[test])
                lines = [line for line in messages.splitlines() if line.startswith(('court ','overview '))]
                ensure(len(lines)==(3 if tag=='court' else 1),'missing native checks')
                results[tag] = lines
                print(tag,lines,flush=True)
    for mode in ('legacy','expanded'):
        results[mode] = ledger(root,records,keys,mode)
    return results


def experiment(root):
    ensure(sha((DATA/'PROTOCOL.md').read_bytes())==PROTOCOL,'protocol changed')
    ids = schema.wal.selection()
    with closing(readonly(REGISTRY)) as src:
        src.execute('PRAGMA query_only=ON')
        ddl = schema.schema(src)
        ensure(sha(wire(ddl))==schema.SCHEMA,'unexpected DDL')
        records,_,where,digest = schema.readers(src,ids)
    with tempfile.TemporaryDirectory(prefix='tt-schema.',dir='/private/tmp') as temp:
        latest = recent(Path(temp).resolve(),ddl)
    print('recent',latest,flush=True)
    with schema.fresh(root,'plain',ddl) as plain,schema.fresh(root,'restored',ddl) as db:
        source,keys,base,small = populate(plain,db,where,ids)
        indexes = check_rows(plain,db,True)
        damage = faults(db,keys)
        for record in records:
            schema.wal.validate(schema.wal.fetch(plain,record['Trial']))
        print('links and rollback checks OK',flush=True)
        go = native(root,records,keys)
        restored = recover(root,db,keys)
        check_rows(plain,db,False)
        final = measure(db)
        go['restored'] = ledger(root,records,[],'restored')
    return dict(protocol=PROTOCOL,schema=schema.SCHEMA,sample=digest,inventory=source,
                indexes=indexes,recent=latest,damage=damage,storage=dict(plain=base,mixed=small,restored=final),
                recovery=restored,native=go,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    os.umask(0o077)
    target=Path(sys.argv[1])
    ensure(__debug__ and not target.exists() and not target.is_symlink(),'new output required')
    with tempfile.TemporaryDirectory(prefix='tt-schema.',dir='/private/tmp') as work:
        result=experiment(Path(work).resolve())
    dump(target,result)
    print('restored',result['recovery'],result['storage']['restored'])
