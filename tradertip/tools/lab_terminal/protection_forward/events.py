"""Read-only r807 journal observations. A cycle alone never proves a protection check."""
import hashlib,json,re,os
from datetime import timedelta
from pathlib import Path
from collections import Counter
from tools.lab_terminal.decision_audit.audit import at,ensure

M=timedelta(minutes=1)


def read_frames(f,limit):
    ensure(f.resolve()==f and f.is_file(),'redirected journal')
    with f.open('rb') as stream:
        ensure(os.fstat(stream.fileno()).st_size>=limit,'shrinking journal')
        last=session=None
        seq=0
        while stream.tell()<limit:
            line=stream.readline(min(limit-stream.tell(),16*2**20))
            ensure(line.endswith(b'\n'),'truncated journal')
            row=json.loads(line)
            digest=row['Digest']
            ensure(re.fullmatch('[0-9a-f]{64}',digest),'bad digest')
            marker=b'"Digest":"'+digest.encode()+b'"'
            ensure(line.count(marker)==1 and hashlib.sha256(line.strip().replace(marker,b'"Digest":""')).hexdigest()==digest,
                   'record digest mismatch')
            if not seq:
                ensure(row['Stage']=='session_start' and not row.get('Previous'),'unanchored journal')
                session=row['Session']
            else:
                ensure(row['Previous']==last and row['Session']==session,'broken journal')
            seq+=1
            ensure(row['Sequence']==seq,'journal sequence')
            last=digest
            yield at(row['At']),row


def inventory(release,start):
    files={}
    for pattern in ('session-*/decisions/events.jsonl','session-*/decisions/segments/????-??-??/[0-9]*/events.jsonl'):
        for f in release.glob(pattern):
            ensure(f.resolve()==f and f.is_file(),'redirected journal')
            s=f.stat()
            if s.st_mtime>=start.timestamp()-86400:
                files[f]=(s.st_dev,s.st_ino,s.st_size)
    return files


def frames(release,start,until):
    before=inventory(release,start)
    seen=set()
    for f,signature in sorted(before.items()):
        for t,row in read_frames(f,signature[-1]):
            if t<start or t>until:
                continue
            ensure(row['Digest'] not in seen,'duplicate journal frame')
            seen.add(row['Digest'])
            yield t,row
    after=inventory(release,start)
    ensure(before.keys()==after.keys() and all(after[f][:2]==v[:2] and after[f][2]>=v[2] for f,v in before.items()),
           'journal rotated during capture')


def exit_kind(reason):
    label=reason.lower()
    for phrase,name in [('проактивная фиксация','profitLock'),('проактивное сопровождение','rescue'),
                        ('панический стоп','stop'),('формул','formula')]:
        if phrase in label:
            return name
    return 'other'


def request(a):
    return (a.get('positionLifeId'),a['Ticker'],a['Shares'],a['Price'],a['IsBuy'],a['Short'],
            a.get('Cover'),a['Reason'])


def observe(book,events):
    active={}
    for item in book:
        item.update(cycles=[],orders=[],issues=Counter())
    for t,r in events:
        stage=r['Stage']
        if r.get('RecordingGap'):
            g=r['RecordingGap']
            for p in book:
                if at(g['FirstAt'])<=p['end'] and at(g['LastAt'])>=p['begin']:
                    p['issues']['reportedGap']+=1
        key=r['Session'],r['Cycle']
        if stage=='decision':
            for p in book:
                if p['begin']<=t<=p['end']:
                    positions=r['Envelope']['Input']['State']['Positions'] or {}
                    qty=positions.get(p['ticker'],0)
                    if not qty:
                        p['issues']['heldNotInDecision']+=1
                        continue
                    if qty!=p['qty']:
                        p['issues']['changedHolding']+=1
                        continue
                    ensure(key not in active,'ambiguous position cycle')
                    active[key]=dict(p=p,start=t,rebalance=None,candidates=None,orders={})
            continue
        if key not in active:continue
        c=active[key]
        p=c['p']
        if stage=='after_rebalance':
            ensure(c['rebalance'] is None and c['start']<=t,'rebalance order')
            c['rebalance']=t
        elif stage=='execution_candidates':
            ensure(c['candidates'] is None and c['rebalance'] and c['rebalance']<=t,'candidates order')
            ensure('LabProtection' not in r,'new journal version requires direct evidence reader')
            c['candidates']=t
            for i,a in enumerate(r['Actions'] or []):
                if a['Ticker']!=p['ticker'] or a['IsBuy'] or a['Short'] or a.get('Cover'): continue
                o=dict(kind=exit_kind(a['Reason']),qty=a['Shares'],signal=t,steps=[])
                c['orders'][i]=(request(a),o)
                p['orders'].append(o)
        elif stage=='execution_outcome':
            ensure(len(r['Actions'] or [])==1,'ambiguous order')
            a=r['Actions'][0]
            i=r['ActionIndex']
            if i not in c['orders']:
                ensure(a['Ticker']!=p['ticker'] or a['IsBuy'] or a['Short'] or a.get('Cover'),'orphan sale')
                continue
            expected,o=c['orders'][i]
            ensure(expected==request(a) and t>=(o['steps'][-1][0] if o['steps'] else o['signal']),'changed order')
            o['steps'].append((t,r['Outcome']))
        elif stage=='cycle_end':
            if c['candidates'] and c['candidates']<=t:
                p['cycles'].append((c['start'],c['rebalance'],c['candidates'],t))
            else:
                p['issues']['incompleteCycle']+=1
            del active[key]
    for c in active.values():
        c['p']['issues']['openCycle']+=1
