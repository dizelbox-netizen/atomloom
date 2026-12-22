"""Exercise the real JSON indexes and stock r807 readers on disposable SQLite copies."""
from contextlib import closing, contextmanager, ExitStack
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[2]))
from tools.lab_queue.compact_receipts import wal_snapshot as wal, store
from tools.lab_queue.compact_receipts.screen import REGISTRY, readonly, ensure, wire, sha, dump
from tools.lab_terminal.storage.stage import stage

DATA = wal.EVIDENCE.parent / 'registry-schema-2026-12-20'
SCHEMA = 'c51bea2b646ee7f1e9b5bdca282ffe2a8367988228079125c32359ff2766da17'
OMITTED = {'lab_minute_catalog_v1', 'lab_specification_by_idea'}
TABLES = ('specification', 'trial', 'trial_event', 'factory_minute_screen', 'factory_minute_chart')
SNAPSHOTS = ('plain', 'packed', 'restored')


def schema(db):
    return db.execute("""SELECT type,name,sql FROM sqlite_schema WHERE sql IS NOT NULL
                         ORDER BY type DESC,name""").fetchall()


@contextmanager
def fresh(root, name, statements):
    path = root / (name+'.sqlite')
    ensure(name in SNAPSHOTS and root.resolve() == root and root.parent == Path('/private/tmp')
           and root.name.startswith('tt-schema.') and not root.stat().st_mode & 0o077,
           'Expected isolated database')
    path.touch(mode=0o600, exist_ok=False)
    with closing(sqlite3.connect(path.as_uri()+'?mode=rw', uri=True, isolation_level=None)) as db:
        db.executescript('PRAGMA foreign_keys=ON; PRAGMA page_size=4096; PRAGMA synchronous=FULL;')
        ensure(db.execute('PRAGMA journal_mode=WAL').fetchone() == ('wal',), 'WAL unavailable')
        ddl = [row for row in statements if name != 'packed' or row[1] not in OMITTED]
        for _, _, sql in ddl:
            db.execute(sql)
        ensure(ddl == schema(db), 'Unexpected DDL')
        yield db


def readers(src, ids):
    marks = ','.join('?' for _ in ids)
    records = []
    digest = hashlib.sha256()
    sql = wal.SQL.replace('WHERE r.trial=?', 'WHERE r.rowid=?')
    for pos in ids:
        row = src.execute(sql, (pos,)).fetchone()
        ensure(row is not None, 'Missing trial')
        trial, idea, version, ticker, pin, _, spec, doc, _, _, chart, blob = row
        digest.update(wire([pos,trial,pin,doc,chart,sha(blob) if blob else None]))
        records.append(dict(Spec=spec, Trial=trial, Idea=idea, Version=version, Ticker=ticker,
                            Document=doc, Receipt=pin))
    expected = json.loads((wal.EVIDENCE/'results.json').read_bytes())['sampleSHA256']
    ensure(digest.hexdigest() == expected, 'Sample drift')
    trials = tuple(r['Trial'] for r in records)
    docs = {r['Spec']:r['Document'] for r in records}
    ideas = {r['Idea'] for r in records}
    ensure(len(set(trials)) == len(docs) == 1024 and len(ideas) == 641 and not docs.keys() & ideas,
           'Duplicate or overlapping keys')
    specs = tuple(sorted(docs.keys() | ideas))
    where = {t:('trial IN ('+marks+')', trials) for t in TABLES}
    where['specification'] = ('id IN ('+','.join('?' for _ in specs)+')', specs)
    where['trial'] = ('id IN ('+marks+')', trials)
    where['factory_minute_screen'] = ('rowid IN ('+marks+')', tuple(ids))
    return records, docs, where, expected


def recode(table, row, docs, packing):
    # SELECT rowid,* keeps the original integer keys in addition to all named fields.
    if table == 'specification':
        limit, column, pin = store.DOCUMENT, 3, row[2]
        if row[1] not in docs:
            store.checked(row[column], pin, limit)
            return row
        ensure(pin == docs[row[1]], 'Wrong protocol')
    elif table == 'factory_minute_screen':
        limit, column, pin = store.REPORT, 6, row[5]
    else:
        return row
    raw = row[column]
    new = store.pack(store.checked(raw, pin, limit)) if packing else store.checked(store.unpack(raw, limit), pin, limit)
    return row[:column]+(new,)+row[column+1:]


def put(db, table, row):
    # The sequence column is an alias for rowid in trial_event.
    values = row[1:] if table == 'trial_event' else row
    if table == 'trial_event':
        ensure(row[0] == row[1], 'Unexpected event sequence')
        cols = ''
    else:
        cols = '(rowid,'+','.join(r[1] for r in db.execute('PRAGMA table_info('+table+')'))+')'
    db.execute('INSERT INTO '+table+cols+' VALUES('+','.join('?' for _ in values)+')', values)


def catalog_counts(db):
    docs = db.execute("""SELECT count(*) FROM specification INDEXED BY lab_specification_by_idea
                         WHERE COALESCE(json_extract(document,'$.ideaID'),
                         json_extract(document,'$.protocol.ideaID')) IS NOT NULL""").fetchone()[0]
    reports = db.execute("""SELECT count(*) FROM factory_minute_screen INDEXED BY lab_minute_catalog_v1
                            WHERE json_valid(receipt)""").fetchone()[0]
    return dict(withIdea=docs, reports=reports)


def probe(db, sample):
    baseline = catalog_counts(db)
    ensure(baseline == dict(withIdea=1024, reports=1024), 'Incomplete JSON indexes')
    db.execute('BEGIN IMMEDIATE')
    try:
        x = db.execute('SELECT document FROM specification WHERE id=?',(sample['Spec'],)).fetchone()[0]
        try:
            db.execute('UPDATE specification SET document=? WHERE id=?',(store.pack(x),sample['Spec']))
        except sqlite3.DatabaseError as exc:
            ensure('malformed JSON' in str(exc), 'Unrelated document error')
        else:
            raise ValueError('Unexpectedly accepted compressed document')
    finally:
        db.rollback()
    db.execute('BEGIN IMMEDIATE')
    try:
        x = db.execute('SELECT receipt FROM factory_minute_screen WHERE trial=?',(sample['Trial'],)).fetchone()[0]
        db.execute('UPDATE factory_minute_screen SET receipt=? WHERE trial=?',(store.pack(x),sample['Trial']))
        during = catalog_counts(db)
        ensure(during == dict(withIdea=1024, reports=1023), 'Unexpected catalog behavior')
    finally:
        db.rollback()
    ensure(baseline == catalog_counts(db), 'Rollback failed')
    return dict(baseline=baseline, documentRejected=True, afterReceiptChange=during, rollback=True)


def go_check(root, records):
    tree = stage(root/'reader')
    pkg = tree/'internal/minutetrial'
    with (pkg/'detached_schema_test.go').open('xb') as f:
        f.write((HERE/'schema_test.go.in').read_bytes())
    binary = root/'reader.test'
    env = dict(os.environ, GOENV='off', GOWORK='off', GOPROXY='off', GOAUTH='off',
               GOMAXPROCS='2', GOTOOLCHAIN='local', TT_OFFLINE='1')
    subprocess.run(['go','test','-p','2','-c','-trimpath','-mod=readonly','-o',str(binary),
                    './internal/minutetrial'], cwd=tree, env=env, check=True, timeout=180)
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    proc = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),
                           '-test.run=^TestDetachedSchema$','-test.timeout=5m'], cwd=root,
                          env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                          input=wire(dict(Directory=str(root),Records=records)), capture_output=True, timeout=320)
    expected = [name+' 1024' for name in SNAPSHOTS]+['PASS']
    ensure(proc.returncode == 0 and proc.stdout.decode().splitlines() == expected,
           'Native reader failure: '+(proc.stdout+proc.stderr)[:250].decode(errors='replace'))
    return dict(original=1024, archivedWithDifferentDigests=1024, restored=1024)


def experiment(root):
    counts = {}
    with ExitStack() as stack:
        src = stack.enter_context(closing(readonly(REGISTRY)))
        src.execute('PRAGMA query_only=ON')
        ddl = schema(src)
        ensure(sha(wire(ddl)) == SCHEMA and src.execute('PRAGMA query_only').fetchone() == (1,),
               'Unexpected source schema or mode')
        plain, packed, restored = [stack.enter_context(fresh(root,n,ddl)) for n in SNAPSHOTS]
        records, docs, where, digest = readers(src, wal.selection())
        for table in TABLES:
            condition, keys = where[table]
            query = 'SELECT rowid,* FROM '+table
            rows = src.execute(query+' WHERE '+condition+' ORDER BY rowid',keys)
            n = 0
            for n, row in enumerate(rows,1):
                if n%32 == 1:
                    ensure(shutil.disk_usage(root).free > 6<<30, 'Insufficient free space')
                    for db in (plain, packed):
                        db.execute('BEGIN IMMEDIATE')
                put(plain,table,row)
                put(packed,table,recode(table,row,docs,True))
                if n%32 == 0:
                    plain.commit()
                    packed.commit()
            plain.commit()
            packed.commit()
            counts[table] = n
            restored.execute('BEGIN IMMEDIATE')
            for row in packed.execute(query+' ORDER BY rowid'):
                put(restored,table,recode(table,row,docs,False))
            restored.commit()
            ordered = query+' ORDER BY rowid'
            for a,b in zip(plain.execute(ordered),restored.execute(ordered),strict=True):
                ensure(a == b, 'Restore changed a field')
            print(table,n,flush=True)
        ensure(list(counts.values()) == [1665,1024,2049,1024,970], 'Unexpected counts')
        indexes = probe(plain, records[0])
        ensure(catalog_counts(restored) == indexes['baseline'], 'Restored indexes changed')
        for db in (plain,packed,restored):
            wal.checkpoint(db)
        for row in records:
            old = wal.fetch(plain,row['Trial'])
            ensure(old == wal.fetch(restored,row['Trial']), 'Trial linkage changed')
            wal.validate(old)
    sizes = {n:(root/(n+'.sqlite')).stat().st_size for n in SNAPSHOTS}
    ensure(sizes['plain'] == sizes['restored'] and not list(root.glob('*.sqlite-wal')), 'Restore size or WAL')
    return dict(schema=SCHEMA, protocol=sha((DATA/'PROTOCOL.md').read_bytes()), sampleSHA256=digest,
                counts=counts,indexes=indexes,bytes=sizes,native=go_check(root,records),
                executionAuthorized=False,validatedOOS=False)


if __name__ == '__main__':
    os.umask(0o077)
    path = Path(sys.argv[1])
    ensure(not path.exists() and not path.is_symlink(), 'New output path required')
    with tempfile.TemporaryDirectory(prefix='tt-schema.',dir='/private/tmp') as tmp:
        result = experiment(Path(tmp).resolve())
    dump(path,result)
    print(result)
