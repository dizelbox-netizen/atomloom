"""Compare identical read-only scopes and reject lost references and corrupt streams."""
from collections import Counter
from contextlib import closing
from pathlib import Path
from time import monotonic
import sys,sqlite3,json,hashlib,statistics
from screen import ROOT,sha,wire,dump,REGISTRY,readonly,ensure
sys.path.insert(0,str(ROOT))
from tools.lab_queue.compact_receipts import store

SQL="""SELECT r.trial,r.idea,r.version,r.ticker,r.sha256,r.receipt,t.specification,p.sha256,p.document,
 t.recorded_at,c.sha256,c.chart FROM factory_minute_screen r
 JOIN trial t ON t.id=r.trial AND t.result_sha256=r.sha256 JOIN specification p ON p.id=t.specification
 LEFT JOIN factory_minute_chart c ON c.trial=r.trial AND c.result_sha256=r.sha256
 WHERE r.trial=? AND length(r.receipt) BETWEEN 1 AND 8388608 AND length(p.document) BETWEEN 1 AND 4194304
 AND (c.trial IS NULL OR length(c.chart) BETWEEN 1 AND 8388608)"""
DETAIL=store.DETAIL+' ORDER BY r.trial'
def total(db,table,field):
    return db.execute('SELECT coalesce(sum(length('+field+')),0) FROM '+table).fetchone()[0]
def size(db):
    return db.execute('pragma page_size').fetchone()[0]*db.execute('pragma page_count').fetchone()[0]
def bench(db,sql):
    t=monotonic()
    values=sorted(db.execute(sql))
    return values,round((monotonic()-t)*1000,3)
def original(db,row):
    k,i,v,t,s,r,spec,pin,doc,when,ch,c=row
    db.execute('INSERT INTO specification VALUES(?,?,?)',(spec,pin,doc))
    db.execute('INSERT INTO trial VALUES(?,?,?,?)',(k,spec,s,when))
    db.execute('INSERT INTO factory_minute_screen VALUES(?,?,?,?,?,?)',(k,i,v,t,s,r))
    if c is not None:db.execute('INSERT INTO factory_minute_chart VALUES(?,?,?,?)',(k,s,ch,c))
def run(src,out):
    start=monotonic()
    limit=json.loads((src/'bound.json').read_bytes())['limit']
    stats=Counter();pins=hashlib.sha256()
    with closing(readonly(REGISTRY))as source,closing(store.memory(False))as old,closing(store.memory())as new:
        source.execute('PRAGMA query_only=ON')
        keys=source.execute('SELECT trial FROM factory_minute_screen WHERE rowid<=? ORDER BY rowid DESC LIMIT 400',(limit,)).fetchall()
        ensure(len(keys)==400,'changed batch')
        for key in keys:
            row=source.execute(SQL,key).fetchone()
            ensure(row and bool(row[-1])==bool(row[3]),'invalid links')
            original(old,row)
            store.add(new,row)
            stats['instrument' if row[3] else 'portfolio']+=1
            stats.update(dict(reports=len(row[5]),docs=len(row[8]),charts=len(row[-1] or b'')))
            pins.update(wire([row[0],row[4],row[7],row[10]]))
        old.commit();new.commit()
        print('Stored',dict(stats),round(monotonic()-start,2),flush=True)
        for db in old,new:
            ensure(db.execute('PRAGMA integrity_check').fetchall()==[('ok',)] and not db.execute('PRAGMA foreign_key_check').fetchall(),'integrity')
            db.execute('PRAGMA query_only=ON')
        stats.update(dict(originalPagesBytes=size(old),compactPagesBytes=size(new),
                          dictionaries=total(new,'inventory','payload'),heads=total(new,'docs','body'),
                          packedReceipts=total(new,'reports','body'),prices=total(new,'grids','payload'),
                          deltas=total(new,'charts','delta'),inventories=new.execute('SELECT count(*) FROM inventory').fetchone()[0],
                          grids=new.execute('SELECT count(*) FROM grids').fetchone()[0]))
        times={'baseline':[],'catalog':[]}
        index=store.CATALOG.replace(' WHERE json_valid',' INDEXED BY lab_minute_catalog_v1 WHERE json_valid')
        for order in [0,1,1,0]:
            for tag,db,sql in ([('baseline',old,index),('catalog',new,'SELECT * FROM catalog')][::1 if not order else -1]):
                vals,ms=bench(db,sql);times[tag].append(ms)
                if tag=='baseline':a=vals
                else:b=vals
            ensure(a==b and len(a)==400,'different catalog')
        c,ms=bench(old,DETAIL);d,ms2=bench(new,DETAIL)
        fast,ms3=bench(new,'SELECT * FROM detail ORDER BY trial')
        ensure(c==d==fast and len(c)==400,'different view')
        for k in keys:
            one=old.execute(SQL,k).fetchone();two=new.execute(SQL,k).fetchone()
            ensure(one[:-1]==two[:-1],'legacy fields differ')
            if one[-1] is not None:ensure(store.chart_storage._verified(one[-1],one[-2])==two[-1],'different prices or fills')
            else:ensure(two[-1] is None,'unexpected chart')
        report=dict(rows=len(keys),limit=limit,scopeSHA256=pins.hexdigest(),detailSHA256=sha(wire(c)),
           indexSHA256=sha(wire(a)),stats=stats,pageSavingPct=round(100*(1-size(new)/size(old)),3))
        dump(out/'storage.json',report)
        print(json.dumps(report),flush=True)
        print('Catalog ms',times,'detail ms original/decode/summary',ms,ms2,ms3,'seconds',round(monotonic()-start,3))
if __name__=='__main__':run(Path(sys.argv[1]),Path(sys.argv[2]))
