"""Bounded WAL/restore experiment on detached, disposable SQLite databases."""
from collections import Counter
from contextlib import closing, contextmanager
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import sys
import tempfile

ROOT=Path(__file__).resolve().parents[3]
sys.path.insert(0,str(ROOT))
from tools.lab_queue.compact_receipts import store
from tools.lab_queue.compact_receipts.screen import REGISTRY, readonly, ensure, wire, sha, dump

EVIDENCE=ROOT/'docs/ui-audit/evidence/registry-wal-2026-12-20'
PRIOR=EVIDENCE.parent/'registry-screen-2026-12-20'
LIMIT=69731
SQL="""SELECT r.trial,r.idea,r.version,r.ticker,r.sha256,r.receipt,t.specification,p.sha256,p.document,
 t.recorded_at,c.sha256,c.chart FROM factory_minute_screen r
 JOIN trial t ON t.id=r.trial AND t.result_sha256=r.sha256 JOIN specification p ON p.id=t.specification
 LEFT JOIN factory_minute_chart c ON c.trial=r.trial
 WHERE r.trial=? AND length(r.receipt) BETWEEN 1 AND 8388608 AND length(p.document) BETWEEN 1 AND 4194304
 AND (c.trial IS NULL OR (c.result_sha256=r.sha256 AND length(c.chart) BETWEEN 1 AND 8388608))"""
ARCHIVE="""
CREATE TABLE blobs(id TEXT PRIMARY KEY,sha256 TEXT NOT NULL,body BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE trial(id TEXT PRIMARY KEY,specification TEXT NOT NULL REFERENCES blobs(id),
 result_sha256 TEXT NOT NULL,recorded_at TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE reports(trial TEXT PRIMARY KEY REFERENCES trial(id),idea TEXT NOT NULL,version TEXT NOT NULL,
 ticker TEXT NOT NULL,sha256 TEXT NOT NULL,body BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE factory_minute_chart(trial TEXT PRIMARY KEY REFERENCES reports(trial),
 result_sha256 TEXT NOT NULL,sha256 TEXT NOT NULL,chart BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE catalog(trial TEXT PRIMARY KEY REFERENCES reports(trial),capital REAL,score TEXT,
 sessions INTEGER NOT NULL) WITHOUT ROWID;
"""
VIEWS="""
CREATE TEMP VIEW specification AS SELECT id,sha256,tt_document(body,sha256) AS document FROM main.blobs;
CREATE TEMP VIEW factory_minute_screen AS SELECT trial,idea,version,ticker,sha256,
 tt_result(body,sha256) AS receipt FROM main.reports;
"""


def decode_doc(blob,pin):
    return store.checked(store.unpack(blob,store.DOCUMENT),pin,store.DOCUMENT)


def selection():
    ensure(json.loads((PRIOR/'bound.json').read_bytes())['limit']==LIMIT,'Unfrozen boundary')
    ids=[1+i*(LIMIT-257)//767 for i in range(768)]+list(range(LIMIT-255,LIMIT+1))
    ensure(ids==sorted(set(ids)) and len(ids)==1024,'Invalid sample')
    return ids


def validate(row):
    trial,idea,version,symbol,sig,receipt,key,h,doc,when,chart_sig,chart=row
    d=json.loads(store.checked(doc,h,store.DOCUMENT))
    r=json.loads(store.checked(receipt,sig))
    ensure(d['id']==key and d['ideaID']==idea==r['ideaID'] and r['trialID']==trial and r['protocolSHA256']==h
           and d['strategyVersionSHA256']==version==r['strategyVersionSHA256'] and d['ticker']==symbol==r.get('ticker','')
           and all(v[k] is False for v in (r,d) for k in ('executionAuthorized','validatedOOS')),'Trial identity')
    days=[s['day'] for s in r['days']]
    ensure(days==d['policy']['days']==sorted(set(days)) and 0<len(days)<=366,'Dates')
    ensure((chart_sig is None)==(chart is None),'Unlinked chart')
    if chart is not None:
        raw=store.chart_storage._verified(chart,chart_sig)
        v=json.loads(raw)
        ensure(v['ticker']==symbol and [s['day'] for s in v['days']]==days,'Chart mismatch')


@contextmanager
def connection(root,name,create=False):
    ensure(root.is_absolute() and root==root.resolve() and not root.is_relative_to(ROOT) and
           not root.stat().st_mode & 0o077 and name in ('plain','packed','restored'),'Private storage required')
    path=root/(name+'.sqlite')
    if create:
        path.touch(mode=0o600,exist_ok=False)
    ensure(path.resolve(strict=True)==path and path.stat().st_nlink==1,'Linked database')
    with closing(sqlite3.connect(path.as_uri()+'?mode=rw',uri=True,timeout=0,isolation_level=None)) as db:
        db.executescript('PRAGMA foreign_keys=ON; PRAGMA temp_store=MEMORY; PRAGMA synchronous=FULL;')
        if create:
            db.execute('PRAGMA page_size=4096')
            ensure(db.execute('PRAGMA journal_mode=WAL').fetchone()==('wal',),'WAL required')
            db.executescript(ARCHIVE if name=='packed' else store.ORIGINAL)
        ensure(db.execute('PRAGMA journal_mode').fetchone()==('wal',),'Lost WAL')
        if name=='packed':
            db.create_function('tt_document',2,decode_doc,deterministic=True)
            db.create_function('tt_result',2,store.receipt,deterministic=True)
            db.executescript(VIEWS)
        yield db


def insert(db,row,packed):
    ensure(db.in_transaction,'Atomic insertion required')
    trial,idea,version,symbol,sig,receipt,key,h,doc,when,chart_sig,chart=row
    if packed:
        db.execute('INSERT INTO blobs VALUES(?,?,?)',(key,h,store.pack(doc)))
        db.execute('INSERT INTO trial VALUES(?,?,?,?)',(trial,key,sig,when))
        db.execute('INSERT INTO reports VALUES(?,?,?,?,?,?)',(trial,idea,version,symbol,sig,store.pack(receipt)))
        db.execute('INSERT INTO catalog '+store.CATALOG+' AND trial=?',(trial,))
        ensure(db.execute('SELECT changes()').fetchone()==(1,),'Catalog incomplete')
    else:
        db.execute('INSERT INTO specification VALUES(?,?,?)',(key,h,doc))
        db.execute('INSERT INTO trial VALUES(?,?,?,?)',(trial,key,sig,when))
        db.execute('INSERT INTO factory_minute_screen VALUES(?,?,?,?,?,?)',(trial,idea,version,symbol,sig,receipt))
    if chart is not None:
        db.execute('INSERT INTO factory_minute_chart VALUES(?,?,?,?)',(trial,sig,chart_sig,chart))


def count(db):
    return db.execute('SELECT count(*) FROM trial').fetchone()[0]


def conflicts(root,first,last):
    with connection(root,'packed') as reader,connection(root,'packed') as left,connection(root,'packed') as right:
        reader.execute('BEGIN')
        n=count(reader)
        left.execute('BEGIN IMMEDIATE')
        insert(left,first,True)
        try:
            right.execute('BEGIN IMMEDIATE')
        except sqlite3.OperationalError as err:
            ensure(err.sqlite_errorcode==sqlite3.SQLITE_BUSY,'Unexpected locking error')
        else:
            raise AssertionError('Conflicting writer acquired lock')
        ensure(count(reader)==n and count(right)==n,'Dirty read')
        left.commit()
        ensure(count(reader)==n and count(right)==n+1,'Snapshot changed')
        right.execute('BEGIN IMMEDIATE')
        insert(right,last,True)
        right.commit()
        ensure(count(reader)==n and count(left)==n+2,'Reader lost snapshot')
        reader.commit()
        ensure(count(reader)==n+2,'New writes invisible')
        for table,column,key,value in [('blobs','id',first[6],'document'),('reports','trial',first[0],'receipt')]:
            left.execute('BEGIN IMMEDIATE')
            left.execute('UPDATE '+table+' SET body=? WHERE '+column+'=?',(store.pack(b'changed'),key))
            view='specification' if value=='document' else 'factory_minute_screen'
            try:
                left.execute('SELECT '+value+' FROM '+view+' WHERE '+column+'=?',(key,)).fetchone()
            except sqlite3.OperationalError as err:
                ensure('user-defined function raised exception' in str(err),'Wrong corruption failure')
            else:
                raise AssertionError('Tampered payload decoded')
            finally:
                left.rollback()
        return dict(prior=n,after=count(reader),writerConflict='SQLITE_BUSY',retry=True,stableSnapshot=True,
                    rejectedCorruption=['document','receipt'])


def checkpoint(db):
    ensure(not db.in_transaction and db.execute('PRAGMA integrity_check').fetchall()==[('ok',)]
           and db.execute('PRAGMA foreign_key_check').fetchall()==[],'Database integrity')
    ensure(db.execute('PRAGMA wal_checkpoint(TRUNCATE)').fetchone()==(0,0,0),'WAL not flushed')


def fetch(db,key):
    row=db.execute(SQL,(key,)).fetchone()
    ensure(row is not None,'Linked record unavailable')
    return row


def experiment(root):
    ids=selection()
    digest=hashlib.sha256()
    stats=Counter()
    keys=[]
    pending=[]
    source_sql=SQL.replace('WHERE r.trial=?','WHERE r.rowid=?')
    with closing(readonly(REGISTRY)) as src,connection(root,'plain',True) as plain,connection(root,'packed',True) as packed:
        src.execute('PRAGMA query_only=ON')
        ensure(src.execute('PRAGMA query_only').fetchone()==(1,),'Source not read-only')
        for i,pos in enumerate(ids):
            if i%32==0:
                ensure(shutil.disk_usage(root).free>6<<30,'Insufficient free space')
                plain.execute('BEGIN IMMEDIATE')
                packed.execute('BEGIN IMMEDIATE')
            row=src.execute(source_sql,(pos,)).fetchone()
            ensure(row is not None,'Missing source row')
            validate(row)
            keys.append(row[0])
            digest.update(wire([pos,row[0],row[4],row[7],row[10],sha(row[11]) if row[11] else None]))
            stats['instrument' if row[3] else 'portfolio']+=1
            if row[11] is not None:
                stats['charts']+=1
            elif row[3]:
                stats['instrumentWithoutChart']+=1
            stats['chartBytes']+=len(row[11] or b'')
            insert(plain,row,False)
            if i<len(ids)-2:
                insert(packed,row,True)
            else:
                pending.append(row)
            if i%32==31:
                plain.commit()
                packed.commit()
            if (i+1)%256==0:
                print('Loaded',i+1,flush=True)
        ensure(len(keys)==len(set(keys)) and not src.in_transaction,'Sample or transaction error')
        checkpoint(plain)
        checkpoint(packed)
        packed.execute('BEGIN IMMEDIATE')
        insert(packed,pending[0],True)
        # Exit the connection without committing. This private write must disappear.
    with connection(root,'packed') as reopened:
        ensure(count(reopened)==len(keys)-2 and not reopened.execute('SELECT 1 FROM blobs WHERE id=?',
               (pending[0][6],)).fetchone(),'Uncommitted record survived')
    concurrency=conflicts(root,*pending)
    concurrency['rollbackOnClose']=True
    with connection(root,'packed') as compact,connection(root,'restored',True) as restored,connection(root,'plain') as old:
        for i,key in enumerate(keys):
            if i%32==0:
                restored.execute('BEGIN IMMEDIATE')
            row=fetch(compact,key)
            validate(row)
            ensure(row==fetch(old,key),'Archive changed bytes')
            insert(restored,row,False)
            if i%32==31:
                restored.commit()
        for db in (compact,restored,old):
            checkpoint(db)
    with connection(root,'packed') as compact,connection(root,'restored') as restored,connection(root,'plain') as old:
        for db in (compact,restored,old):
            db.execute('PRAGMA query_only=ON')
            for table in ['trial','specification','factory_minute_screen','factory_minute_chart']:
                expected=stats['charts'] if table=='factory_minute_chart' else len(keys)
                ensure(db.execute('SELECT count(*) FROM '+table).fetchone()==(expected,),'Extra or missing rows')
        for key in keys:
            ensure(fetch(restored,key)==fetch(old,key),'Restore changed bytes')
        for name,sql in [('detail',store.DETAIL+' ORDER BY r.trial'),('catalog',store.CATALOG+' ORDER BY trial')]:
            a=old.execute(sql).fetchall()
            b=compact.execute(sql).fetchall()
            c=restored.execute(sql).fetchall()
            ensure(a==b==c and len(a)==len(keys),'Projection changed')
            if name=='catalog':
                ensure(a==compact.execute('SELECT * FROM catalog ORDER BY trial').fetchall(),'Bad catalog')
            stats[name+'SHA256']=sha(wire(a))
    sizes={k:(root/(k+'.sqlite')).stat().st_size for k in ('plain','packed','restored')}
    ensure(not list(root.glob('*.sqlite-wal')),'Residual WAL')
    return dict(protocol=sha((EVIDENCE/'PROTOCOL.md').read_bytes()),boundary=LIMIT,sampleSHA256=digest.hexdigest(),
                exactRecords=len(keys),stats=stats,concurrency=concurrency,bytes=sizes,
                savedBytes=sizes['plain']-sizes['packed'],executionAuthorized=False,validatedOOS=False)


def main(path):
    os.umask(0o077)
    ensure(not path.exists(),'Choose a new output file')
    with tempfile.TemporaryDirectory(prefix='tt-wal-',dir='/private/tmp') as tmp:
        result=experiment(Path(tmp).resolve())
    dump(path,result)
    print(wire(result).decode())


if __name__=='__main__':
    main(Path(sys.argv[1]))
