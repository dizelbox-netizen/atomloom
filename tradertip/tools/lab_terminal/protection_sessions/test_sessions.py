"""Check receipt boundaries, eligibility and each historical result."""
from pathlib import Path
from datetime import timedelta
import csv,gzip,unittest,sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from current import received,phase_state
from schedule import ns,segments,combined,MINUTE,at,DOC
from analyze import classify,load


class Boundaries(unittest.TestCase):
    def test_precise_fractional_seconds(self):
        self.assertEqual(ns('2026-12-17T09:00:00.000000001+03:00')-ns('2026-12-17T06:00:00Z'),1)
        self.assertEqual(ns('2026-12-17T09:00:00.999999999+03:00')-ns('2026-12-17T06:00:01Z'),-1)

    def test_last_nanosecond_is_not_retroactive(self):
        t=2*MINUTE
        phase=(0,5*MINUTE)
        v=dict(received=t+MINUTE-1,expires=t+MINUTE,board=phase,symbols={'TEST'})
        parts=segments([v],'TEST',t,t+MINUTE)
        before=classify(t,t+MINUTE,[phase],parts,[(t,t+MINUTE-2)],True)
        after=classify(t,t+MINUTE,[phase],parts,[(t,t+MINUTE-1)],True)
        self.assertEqual(before['assessment'],'cycle_outside')
        self.assertEqual(after['assessment'],'possible')
        self.assertEqual(after['eligibleNs'],1)
        self.assertFalse(after['contained'])
        self.assertEqual(segments([v],'TEST',t,t+MINUTE-1)[0]['State'],'no_receipt')

    def test_expiry_and_new_receipt_same_instant(self):
        t=2*MINUTE
        left=dict(received=t-1,expires=t,board=(0,5*MINUTE),symbols={'TEST'})
        right=dict(left,received=t,expires=t+MINUTE,symbols=set())
        self.assertEqual(segments([left],'TEST',t,t+MINUTE)[0]['State'],'expired')
        self.assertEqual(segments([left,right],'TEST',t,t+MINUTE)[0]['State'],'missing_symbol')

    def test_close_at_end_of_phase(self):
        t=2*MINUTE
        phase=(0,t)
        x=classify(t,t+MINUTE,[phase],[dict(From=t,To=t+MINUTE,State='expired')],[(t,t)],True)
        self.assertEqual(x['assessment'],'boundary')
        self.assertFalse(x['eligibleCycle'])

    def test_overlapping_outputs(self):
        first=dict(From=1,To=3,State='expired')
        for start in (2,4):
            with self.assertRaises(ValueError):combined([first,dict(From=start,To=6,State='expired')])

    def test_no_partial_first_minute(self):
        instant=at('2026-12-17T09:17:12+03:00')
        entry=instant.replace(minute=16)
        p=dict(begin=entry,ticker='VKCO')
        self.assertEqual(phase_state(p,None,instant),'first_full_candle_pending')
        self.assertEqual(phase_state(p,None,instant+timedelta(minutes=1)),'no_receipt')

    def test_real_receipt_boundaries(self):
        for stamp,symbol,state in [
             ('17T07:07:22','OZON','expired'),('17T09:15:45','VKCO','missing_symbol'),
             ('17T09:15:48','VKCO','possible_by_receipt'),('18T20:05:35','VKCO','expired'),
             ('18T20:05:37','VKCO','possible_by_receipt'),('20T10:16:00','OZON','missing_symbol')]:
            now=at('2026-12-'+stamp+'+03:00')
            p=dict(begin=now-timedelta(hours=1),ticker=symbol)
            self.assertEqual(phase_state(p,received(now),now),state)

    def test_complete_signal_comparisons(self):
        with gzip.open(DOC/'minutes.csv.gz','rt') as f:
            rows=list(csv.DictReader(f))
        with (DOC/'signals.csv').open() as f:
            modes=list(csv.DictReader(f))
        seen=set()
        for r in modes:
            idx=r['index']
            key=idx,r['mode']
            self.assertNotIn(key,seen)
            seen.add(key)
            x=[a for a in rows if a['index']==idx and int(a['traded'])]
            use={'all':lambda a:True,'calendar':lambda a:int(a['eligibleNs']),
                 'overlap':lambda a:int(a['eligibleCycle']),'inside':lambda a:int(a['contained'])}[r['mode']]
            allowed={at(a['end']) for a in x if use(a)}
            self.assertEqual(len(allowed),int(r['minutes']))
            if r['signal']:self.assertIn(at(r['signalAt']),allowed)
            changed=(r['signal'],r['signalAt'])!=(r['original'],r['originalAt'])
            self.assertEqual(changed,bool(int(r['changed'])))
            if int(x[0]['loss']):self.assertFalse(changed)
        self.assertEqual(len(seen),80)

    def test_reason_totals(self):
        with (DOC/'summary.csv').open() as f:
            rows=list(csv.DictReader(f))
        for r in rows:
            total=lambda *keys:sum(int(r[k]) for k in keys)
            self.assertEqual(int(r['traded']),total('blocked','eligibleWithoutOverlap','possible'))
            self.assertEqual(int(r['blocked']),total('outside','boundary','expired','missingSymbol','expiredThenMissing'))
        for group in ('day','ticker','position'):
            for k in ('wall','traded','outside','missingSymbol','possible','noOverlap','eligible'):
                self.assertEqual(int(rows[0][k]),sum(int(r[k]) for r in rows if r['group']==group))
        snap=load(DOC/'current.json')[0]
        self.assertIsNone(snap['evaluatedMinutes'])
        self.assertFalse(snap['executionAuthorized'])
        self.assertEqual(snap['environment'],'SANDBOX')


if __name__=='__main__':
    unittest.main()
