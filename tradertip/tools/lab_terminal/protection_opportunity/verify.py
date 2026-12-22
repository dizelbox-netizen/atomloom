"""Assertions for the closed cohort and small fixtures for timing, price and volume."""
from datetime import datetime, timedelta
import json
from decimal import Decimal as D
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from opportunity import DOC, PROTOCOL, evaluate, summarize, M, price, check


def synthetic():
    first=datetime.fromisoformat('2026-12-15T12:15:00+03:00')
    pos=dict(qty=1,paid='100',sold='100',net='-.1',tick='.01',closed=(first+6*M).isoformat())
    seq=[[first.isoformat(),'100.25','99.5',20]]
    clock=dict(minutes=1,index=1,ticker='A',overlap=[0])
    pos.update(index=1,ticker='A')
    def inspect(first_open,vol,second_open):
        rows={first+2*M:(D(first_open),0,0,vol),first+5*M:(D(second_open),0,0,20)}
        stamp,zero,events=evaluate(pos,seq,rows,False,clock)
        assert zero==D('100.11') and stamp==first and events[0]['after'] and events[0]['peakOK']
        return events
    assert price(D('100.2'),D('.01'),False)==D('100.09')
    r=inspect('100.25',20,'100.25')
    assert summarize(r,(2,5))['nonnegative']==1 and not summarize(r,(2,5))['byLimit']
    for quote,vol,state in [('100.25',19,'volume'),('99.4',20,'price'),('99.4',19,'both')]:
        r=inspect(quote,vol,'100.25')
        assert r[0]['trials'][2]['state']==state and not summarize(r,(2,5))['possible']
        assert summarize(r,(5,))['possible']==1
    offset=timedelta(minutes=1)
    for shift in (-offset,offset):
        rows={first+2*M+shift:(D('120'),0,0,90)}
        events=evaluate(pos,seq,rows,False,clock)[2]
        assert summarize(events,(2,))['states']=={'missing':1}
    seq[0][2]='99.51'
    assert evaluate(pos,seq,{},True,clock)[0] is None


def verify():
    d=json.loads((DOC/'opportunities.json').read_bytes())
    assert d['protocol']==PROTOCOL and not d['executionAuthorized'] and not d['validatedOOS']
    rows=d['positions']
    assert len(rows)==20 and sum(r['minutes'] for r in rows)==3931
    losses=[r for r in rows if D(r['actual'])<0]
    assert len(losses)==12 and sum(D(r['actual']) for r in rows)==D('-3087.0361750')
    assert sum(r['highOK'] for r in losses)==7 and sum(r['minutes'] for r in losses)==2350
    below=[r for r in losses if r['firstDrop']]
    assert len(below)==7 and sum(D(r['actual']) for r in below)==D('-4934.4125750')
    for method in ('last','bid'):
        for row in rows:
            for name,g in row['versions'][method].items():
                a,b,c=g['two'],g['five'],g['both']
                assert a['total']==b['total']==c['total']<=row['minutes']
                for x in (a,b):
                    assert x['total']==sum(x['states'].values())
                    assert x['possible']==x['states'].get('possible',0)
                for x in (a,b,c):
                    assert 0<=x['byLimit']<=x['nonnegative']<=x['possible']<=x['total']
                    assert (x['nonnegative']>0)==bool(x['firstZero'])
                    if x['firstZero']:
                        r=x['firstZero']
                        for lag,s in r['trials'].items():
                            assert datetime.fromisoformat(s['at'])-datetime.fromisoformat(r['time'])==int(lag)*M
                            assert s['vol']>=20*row['qty'] and D(s['price'])>=max(D(row['breakEven']),D(r['limit']))
                for k in ('possible','better','byLimit','nonnegative'):
                    assert c[k]<=min(a[k],b[k])
        for name in ('all','overlap','after','overlapAfter'):
            group=lambda r:r['versions'][method][name]
            ids=lambda delay,k:[r['index'] for r in losses if group(r)[delay][k]]
            after=name in ('after','overlapAfter')
            assert [r['index'] for r in losses if group(r)['limitOK']]==([] if after else [3,6,16,18])
            for delay in ('two','five','both'):
                assert ids(delay,'nonnegative')==([] if after else [3] if delay=='both' else [3,16])
                assert ids(delay,'byLimit')==([] if after else [3])
            assert ids('both','better')==([2,6,10,11,16] if after else [2,3,6,10,11,13,16])
        after=[r['versions'][method]['after']['both'] for r in below]
        assert sum(a['total'] for a in after)==1136
        assert sum(a['better'] for a in after)==(92 if method=='last' else 90)
    s=json.loads((DOC/'rerun.json').read_bytes())
    assert s['minutes']==dict(full=3931,decision=3678,within=3658,overlap=3681)
    for scenario in ('last','bid'):
        assert set(s['comparison'][scenario])==set(s['minutes'])
        for group in s['comparison'][scenario].values():
            assert group['signals']==8 and not group['last']['Signal'] and group['last']['Minutes']==226


if __name__=='__main__':
    if not __debug__:
        raise ValueError('checks must be enabled')
    synthetic()
    verify()
    print('Подтверждены 20 сделок, 3 931 минута и сравнение выходов после падения на 0,5%.')
