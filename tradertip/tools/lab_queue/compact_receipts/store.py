"""Compact, authenticated research snapshots. Never modify a production registry.

The owning connection is private SQLite in memory. Each view returns the exact
signed bytes of the original JSON. Price and inventory dictionaries never outlive
that connection. The small catalog is populated only after the full records match.
"""
import hashlib,json,sqlite3,zlib
from tools.formula_search import chart_storage

DOCUMENT=4<<20
REPORT=8<<20

def check(ok,msg):
    if not ok:raise ValueError(msg)

def sha(x):return hashlib.sha256(x).hexdigest()

def checked(raw,signature,limit=REPORT):
    check(isinstance(raw,bytes) and 0<len(raw)<=limit and sha(raw)==signature,'wrong content length or SHA-256')
    return raw

def pack(raw):return zlib.compress(raw,1)

def unpack(raw,limit=REPORT):
    check(isinstance(raw,bytes) and 0<len(raw)<=limit+65536,'invalid compressed record')
    try:
        d=zlib.decompressobj()
        data=d.decompress(raw,limit+1)
    except zlib.error as err:
        raise ValueError('broken archive') from err
    check(d.eof and not d.unused_data and not d.unconsumed_tail and 0<len(data)<=limit,'incomplete, oversized or concatenated stream')
    return data

def separate_document(doc):
    token=b',"inventory":'
    check(doc.count(token)==1,'unsupported inventory layout')
    start=doc.index(token)+len(token)
    stop=doc.index(b',"implementationSHA256":',start)
    check(doc[start:start+1]==b'[' and doc[stop-1:stop]==b']','expected inventory array')
    return doc[:start]+b'\0'+doc[stop:],doc[start:stop]

def split_chart(data):
    text=data.decode()
    token=',"days":['
    start=text.index(token)+len(token)
    check(text.startswith('{"ticker":') and text.endswith(']}'),'wrong chart layout')
    grids=[];fills=[]
    for day,original in chart_storage._array(text[:-1],start):
        check(len(grids)<366 and isinstance(day,dict),'chart days')
        where=original.find(',"fills":')
        if where<0:
            grids.append(original);fills.append('null')
        else:
            at=where+len(',"fills":')
            obj,end=json.JSONDecoder().raw_decode(original,at)
            check(isinstance(obj,dict) and obj,'wrong fills')
            grids.append(original[:where]+original[end:])
            fills.append(original[at:end])
    return (text[:start]+','.join(grids)+']}').encode(),('['+','.join(fills)+']').encode()

def document(body,data,sig,pin):
    head=unpack(body,DOCUMENT)
    inventory=checked(unpack(data,DOCUMENT),sig,DOCUMENT)
    check(head.count(b'\0')==1 and len(head)+len(inventory)-1<=DOCUMENT,'wrong inventory reference')
    return checked(head.replace(b'\0',inventory),pin,DOCUMENT)

def receipt(body,pin):return checked(unpack(body),pin)

def chart(grid,delta,key,pin):
    prices=checked(unpack(grid),key)
    actions=unpack(delta)
    check(len(prices)+len(actions)<=2*REPORT,'invalid chart reference')
    return checked(chart_storage._join(prices,actions),pin)

# A correlated primary-key lookup avoids materializing every expanded chart on
# a LEFT JOIN. Missing references reach the decoder and fail closed.
SCHEMA="""
CREATE TABLE inventory(pin TEXT PRIMARY KEY, payload BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE grids(pin TEXT PRIMARY KEY, payload BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE docs(id TEXT PRIMARY KEY, sha256 TEXT NOT NULL, body BLOB NOT NULL,
 inventory TEXT NOT NULL REFERENCES inventory(pin)) WITHOUT ROWID;
CREATE TABLE trial(id TEXT PRIMARY KEY,specification TEXT NOT NULL REFERENCES docs(id),
 result_sha256 TEXT NOT NULL, recorded_at TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE reports(trial TEXT PRIMARY KEY REFERENCES trial(id),idea TEXT NOT NULL,
 version TEXT NOT NULL,ticker TEXT NOT NULL,sha256 TEXT NOT NULL,body BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE charts(trial TEXT PRIMARY KEY REFERENCES reports(trial),result_sha256 TEXT NOT NULL,
 sha256 TEXT NOT NULL,grid TEXT NOT NULL REFERENCES grids(pin),delta BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE catalog(trial TEXT PRIMARY KEY REFERENCES reports(trial),capital REAL,score TEXT,
 sessions INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE detail(trial TEXT PRIMARY KEY REFERENCES reports(trial), idea TEXT NOT NULL,
 version TEXT NOT NULL,ticker TEXT NOT NULL,receiptSHA TEXT NOT NULL,specSHA TEXT NOT NULL,
 execution TEXT NOT NULL,start TEXT NOT NULL,end TEXT NOT NULL,totals TEXT NOT NULL) WITHOUT ROWID;
CREATE VIEW specification AS SELECT d.id,d.sha256,tt_doc(d.body,(SELECT payload FROM inventory WHERE pin=d.inventory),d.inventory,d.sha256) AS document
 FROM docs d;
CREATE VIEW factory_minute_screen AS SELECT trial,idea,version,ticker,sha256,tt_result(body,sha256) AS receipt FROM reports;
CREATE VIEW factory_minute_chart AS SELECT c.trial,c.result_sha256,c.sha256,tt_chart((SELECT payload FROM grids WHERE pin=c.grid),c.delta,c.grid,c.sha256) AS chart
 FROM charts c;
"""
DETAIL="""SELECT r.trial,r.idea,r.version,r.ticker,r.sha256,p.sha256,
 json_extract(p.document,'$.policy.execution'),json_extract(r.receipt,'$.days[0].day'),
 json_extract(r.receipt,'$.days[#-1].day'),json_extract(r.receipt,'$.totals')
 FROM factory_minute_screen r JOIN trial t ON r.trial=t.id AND r.sha256=t.result_sha256
 JOIN specification p ON p.id=t.specification"""
CATALOG="""SELECT trial,CAST(json_extract(receipt,'$.capitalRub') AS REAL),
 json_extract(receipt,'$.totals."double-cost-delay".formula'),json_array_length(receipt,'$.days')
 FROM factory_minute_screen WHERE json_valid(receipt)"""
ORIGINAL="""
CREATE TABLE specification(id TEXT PRIMARY KEY,sha256 TEXT NOT NULL,document BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE trial(id TEXT PRIMARY KEY,specification TEXT NOT NULL REFERENCES specification(id),
 result_sha256 TEXT NOT NULL,recorded_at TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE factory_minute_screen(trial TEXT PRIMARY KEY REFERENCES trial(id),idea TEXT NOT NULL,
 version TEXT NOT NULL,ticker TEXT NOT NULL,sha256 TEXT NOT NULL,receipt BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE factory_minute_chart(trial TEXT PRIMARY KEY REFERENCES factory_minute_screen(trial),
 result_sha256 TEXT NOT NULL,sha256 TEXT NOT NULL,chart BLOB NOT NULL) WITHOUT ROWID;
CREATE INDEX lab_minute_catalog_v1 ON factory_minute_screen(trial,CAST(json_extract(receipt,'$.capitalRub') AS REAL),
 json_extract(receipt,'$.totals."double-cost-delay".formula'),json_array_length(receipt,'$.days')) WHERE json_valid(receipt);
"""
def memory(compact=True):
    db=sqlite3.connect(':memory:')
    db.executescript('PRAGMA temp_store=MEMORY;PRAGMA foreign_keys=ON;PRAGMA page_size=4096;')
    if compact:
        for name,n,func in [('tt_doc',4,document),('tt_result',2,receipt),('tt_chart',4,chart)]:
            db.create_function(name,n,func,deterministic=True)
    db.executescript(SCHEMA if compact else ORIGINAL)
    return db

def dictionary(db,table,raw):
    check(table in ('inventory','grids'),'unknown dictionary')
    pin=sha(raw)
    old=db.execute('SELECT payload FROM '+table+' WHERE pin=?',(pin,)).fetchone()
    if old is None:
        db.execute('INSERT INTO '+table+' VALUES(?,?)',(pin,pack(raw)))
    else:
        check(unpack(old[0])==raw,'compressed dictionary mismatch')
    return pin

def add(db,row):
    # The caller may pass only a new in-memory snapshot. Never accept a path.
    check(db.execute('PRAGMA database_list').fetchall()==[(0,'main','')],'private in-memory main required')
    trial,idea,version,ticker,sig,data,spec,docpin,doc,when,csha,source=row
    a=json.loads(checked(doc,docpin,DOCUMENT));b=json.loads(checked(data,sig))
    check(a['id']==spec and b['protocolSHA256']==docpin and b['trialID']==trial and
          a['ideaID']==b['ideaID']==idea and a['strategyVersionSHA256']==b['strategyVersionSHA256']==version and
          a['ticker']==b.get('ticker','')==ticker and (ticker or b.get('symbols')),'scope mismatch')
    check(a['executionAuthorized'] is False and b['executionAuthorized'] is False and
          a['validatedOOS'] is False and b['validatedOOS'] is False,'research only')
    days=a['policy']['days']
    check(days==[d['day']for d in b['days']] and 0<len(days)<=366 and days==sorted(set(days)),'calendar')
    check((csha is not None)==(source is not None) and (not source or ticker),'chart link')
    db.execute('SAVEPOINT add_record')
    try:
        block,inv=separate_document(doc)
        key=dictionary(db,'inventory',inv)
        db.execute('INSERT INTO docs VALUES(?,?,?,?)',(spec,docpin,pack(block),key))
        db.execute('INSERT INTO trial VALUES(?,?,?,?)',(trial,spec,sig,when))
        db.execute('INSERT INTO reports VALUES(?,?,?,?,?,?)',(trial,idea,version,ticker,sig,pack(data)))
        if source is not None:
            raw=chart_storage._verified(source,csha)
            scope=json.loads(raw)
            check(scope['ticker']==ticker and days==[d['day'] for d in scope['days']],'chart calendar')
            prices,delta=split_chart(raw)
            price_key=dictionary(db,'grids',prices)
            db.execute('INSERT INTO charts VALUES(?,?,?,?,?)',(trial,sig,csha,price_key,pack(delta)))
            check(db.execute('SELECT chart FROM factory_minute_chart WHERE trial=?',(trial,)).fetchone()==(raw,),'chart roundtrip')
        check(db.execute('SELECT document FROM specification WHERE id=?',(spec,)).fetchone()==(doc,),'document roundtrip')
        check(db.execute('SELECT receipt FROM factory_minute_screen WHERE trial=?',(trial,)).fetchone()==(data,),'result roundtrip')
        db.execute('INSERT INTO catalog '+CATALOG+' AND trial=?',(trial,))
        check(db.execute('SELECT changes()').fetchone()==(1,),'catalog row missing')
        db.execute('INSERT INTO detail '+DETAIL+' WHERE r.trial=?',(trial,))
        check(db.execute('SELECT changes()').fetchone()==(1,),'detail missing')
    except BaseException:
        db.execute('ROLLBACK TO add_record')
        raise
    finally:
        db.execute('RELEASE add_record')
