"""Reconstruct applicable calendar segments independently of r807, using receipt times."""
from pathlib import Path
from hashlib import sha256
from datetime import timedelta
from collections import Counter
from bisect import bisect_right
import re,json,sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from capture import RAW,ARCHIVE,ROOT,DAYS,manifest
from windows import DOC,at,ensure
SCHEDULE=ROOT/'data/sandbox-tests/SFB1/watchlist-calendar/evidence'
TICKERS=('LKOH','VKCO','OZON','MAGN')
MINUTE=60*10**9


def ns(t):
    if isinstance(t,str):
        m=re.fullmatch(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.(\d{1,9}))?(?:Z|[+-]\d\d:\d\d)',t)
        ensure(m,'timestamp')
        return int(at(t).replace(microsecond=0).timestamp())*10**9+int((m[1] or '').ljust(9,'0'))
    return int(t.replace(microsecond=0).timestamp())*10**9+t.microsecond*1000


def load(path,pin=None):
    ensure(path.resolve()==path and path.is_file(),'untrusted input')
    raw=path.read_bytes()
    digest=sha256(raw).hexdigest()
    ensure(not pin or pin==digest,'broken reference')
    return json.loads(raw),digest


def verified(day,names,reference):
    # Causal input is restricted to the engine's verified receipt stream.
    # The publisher archive is checked separately, never used as a fallback.
    published={}
    for f in sorted(SCHEDULE.glob(day.replace('-','')+'-*/current.json')):
        doc,pin=load(f)
        result,_=load(f.parent/'result.json')
        ensure(pin==result['publicationSHA256'] and ns(result['observed'])==ns(doc['ObservedAt']) and
               ns(result['validUntil'])==ns(doc['ValidUntil']) and pin not in published,'publisher reference')
        published[pin]=f.parent.name
    paths=day.replace('-','/')
    versions=[]
    for name in names:
        r,_=load(ARCHIVE/'receipts'/paths/(name+'.json'),name)
        key=r['PublicationSHA256']
        doc,_=load(ARCHIVE/'publications'/paths/(key+'.json'),key)
        ensure(key in published and doc['Schema']=='tqbr-runtime-schedule-v1' and doc['Calendar']['Board']=='TQBR','version')
        seen,received,expires=map(ns,(r['ObservedAt'],r['ReceivedAt'],doc['ValidUntil']))
        ensure(seen==ns(doc['ObservedAt'])<=received<expires and str(at(r['ObservedAt']).date())==day,'receipt clocks')
        records=doc['Calendar']['Records']
        phases={}
        for rec in records:
            symbol=rec.get('Ticker','')
            if symbol and symbol not in TICKERS: continue
            ensure(symbol not in phases and rec['Day']==day and ns(rec['KnownAt'])<=seen and
                   len(rec['Phases'])==1,'unexpected record shape')
            window,=rec['Phases']
            ensure(window['Mode']=='CONTINUOUS','new noncontinuous phase')
            begin,end=ns(window['From']),ns(window['Until'])
            ensure(begin%MINUTE==end%MINUTE==0 and begin<end,'phase edges')
            phases[symbol]=begin,end
        ensure('' in phases and all(z==phases[''] for z in phases.values()),'different instrument phase')
        versions.append(dict(received=received,expires=expires,seen=seen,board=phases[''],symbols=set(phases)-{''},
                             key=key,boardOnly=len(records)==1))
    versions.sort(key=lambda v:v['received'])
    seen={v['key'] for v in versions}
    ensure(len(seen)==len(versions) and all(a['seen']<b['seen'] and a['received']<b['received']
           for a,b in zip(versions,versions[1:])),'duplicate, conflicting or regressing publication')
    reference[day]=dict(received=len(versions),published=len(published),withoutReceipt=sorted(set(published)-seen),
                        boardOnly=sum(v['boardOnly'] for v in versions))
    return versions


def build(names):
    ensure(names==manifest(),'receipt selection changed')
    info={}
    versions={d:verified(d,names[d],info) for d in DAYS}
    return versions,info


def classify(version,symbol,end,now):
    if version is None:return 'no_receipt'
    if now>=version['expires']:return 'expired'
    if symbol not in version['symbols']:return 'missing_symbol'
    left,right=version['board']
    return 'eligible' if left<=end-MINUTE and end<=now<right else 'phase'


def segments(versions,symbol,end,until):
    stamps=[v['received'] for v in versions]
    cuts={end,until}
    for v in versions:
        cuts.update(t for t in (v['received'],v['expires'],*v['board']) if end<t<until)
    result=[]
    for a,b in zip(sorted(cuts),sorted(cuts)[1:]):
        index=bisect_right(stamps,a)
        status=classify(versions[index-1] if index else None,symbol,end,a)
        if result and result[-1]['State']==status:
            result[-1]['To']=b
        else:
            result.append(dict(From=a,To=b,State=status))
    return result


def combined(parts):
    merged=[]
    for x in parts:
        ensure(x['From']<x['To'] and (not merged or merged[-1]['To']==x['From']),'gap in result')
        if merged and x['State']==merged[-1]['State']:
            merged[-1]['To']=x['To']
        else:merged.append(dict(x))
    return merged
