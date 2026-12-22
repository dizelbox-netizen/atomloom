"""Boundary checks for calendar, journal, order outcomes and session preflight."""
from collections import Counter
from datetime import timedelta
from pathlib import Path
from tempfile import TemporaryDirectory
import hashlib,json,sys,unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
import review as rv
import events
from exposure import coverage,minutes,M,candles
T=rv.at('2026-12-21T10:00:00+03:00')
S=timedelta(seconds=1)


def trade():
    return dict(index=1,ticker='MAGN',begin=T,end=T+4*M,qty=5,closed=True,exact=True,exit='rescue',
                cycles=[],orders=[],issues=Counter())


class TimeTests(unittest.TestCase):
    def test_full_window_and_exclusive_end(self):
        self.assertEqual(list(minutes(T+S,T+3*M)),[(T+2*M,T+3*M)])
        self.assertEqual(list(minutes(T,T+M)),[])
        self.assertEqual(list(minutes(T,T+M+S)),[(T+M,T+M+S)])

    def test_empty_calendar_not_complete(self):
        x=rv.analyze([],T,T+M,False)
        self.assertEqual(x['state'],'no_exposure')
        self.assertIsNone(x['coveragePercent'])
        self.assertIsNone(x['evaluatedMinutes'])

    def test_multifill_lifecycle_not_reconstructed_from_final_size(self):
        p=dict(trade(),exact=False)
        report=rv.analyze([p],T,T+4*M,False)
        self.assertEqual(report['excludedMultiEvent'],1)
        self.assertFalse(report['rows'])
        self.assertIsNone(report['coveragePercent'])

    def test_separate_no_data_and_no_print(self):
        data={T+M:(1,1,0),T+2*M:(1,1,5)}
        row=coverage(trade(),lambda *args:data)
        counts=row['counts']
        self.assertEqual([counts[k] for k in ('wall','missing','silent','traded','absent')],[3,1,1,1,1])
        self.assertIsNone(row['evaluated'])
        missing=coverage(trade(),lambda *args:None)['counts']
        self.assertEqual((missing['missing'],missing['dataDaysMissing']),(3,1))

    def test_duplicate_candle_and_changed_reference(self):
        with TemporaryDirectory() as name:
            root=Path(name).resolve()
            parent=root/'2026/12/21'
            parent.mkdir(parents=True)
            line=T.isoformat()+'\t1\t2\t1\t1\t100\t@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":1}\n'
            f=parent/'MAGN.txt'
            f.write_text(line*2)
            with self.assertRaises(ValueError):candles(root,'MAGN',T.date())
            f.write_text(line)
            with self.assertRaisesRegex(ValueError,'archived candles changed'):
                coverage(trade(),lambda *args:candles(root,*args),[[(T+M).isoformat(),'2','1',101]])

    def test_overlapping_legacy_boundaries_are_not_checks(self):
        p=trade()
        p['cycles']=[(T,T+M-S,T+M,T+M+S),(T+2*M,)*4,(T+2*M+S,)*4]
        data={T+i*M:(1,1,10) for i in range(1,4)}
        row=coverage(p,lambda *args:data)
        c=row['counts']
        self.assertEqual((c['decision'],c['within'],c['straddledOnly'],c['absent']),(1,1,1,1))
        self.assertIsNone(row['priced'])

    def test_submission_is_not_execution(self):
        p=trade()
        o=dict(kind='rescue',qty=5,signal=T+M,steps=[(T+M,'placement_attempt')])
        p['orders']=[o]
        def counts():
            return coverage(p,lambda *args:{T+M:(1,1,100)})['counts']
        self.assertEqual((counts()['unresolved'],counts()['sending']),(1,0))
        o['steps'].append((T+M+S,'placement_returned_error'))
        self.assertEqual((counts()['errors'],counts()['sendingWithoutOverlap']),(1,1))
        o['steps'][-1]=(T+M+S,'placement_returned_success')
        self.assertEqual((counts()['accepted'],counts()['bracketed']),(1,0))
        o['steps'][-1]=(p['end'],'placement_returned_success')
        self.assertEqual(counts()['bracketed'],1)
        o['qty']=1
        self.assertEqual(counts()['bracketed'],0)
        o['steps']=[(T+M,'manual_proposal')]
        self.assertEqual(counts()['held'],1)
        o['steps']=[(T+M,'placement_returned_success')]
        with self.assertRaises(ValueError):counts()


class Validation(unittest.TestCase):
    def test_anchored_journal_and_tampering(self):
        with TemporaryDirectory() as name:
            path=Path(name).resolve()/'events.jsonl'
            def row(seq,stage,prev):
                obj=dict(Digest='',Previous=prev,Session='unit',At=T.isoformat(),Stage=stage,Sequence=seq)
                dump=lambda:json.dumps(obj,separators=(',',':')).encode()
                obj['Digest']=hashlib.sha256(dump()).hexdigest()
                return dump()+b'\n',obj['Digest']
            first,pin=row(1,'session_start','')
            second,_=row(2,'session_end',pin)
            def read(raw):
                path.write_bytes(raw)
                return list(events.read_frames(path,len(raw)))
            self.assertEqual(len(read(first+second)),2)
            for bad in [second,first+second[:-1],first+row(3,'session_end',pin)[0],
                        first+row(2,'session_end','x')[0],first+second.replace(b'end',b'END')]:
                with self.assertRaises(ValueError):read(bad)

    def test_bind_and_validate_outcomes(self):
        p=trade()
        def record(kind,**data):
            return T+M,dict(Session='example',Cycle=1,Stage=kind,**data)
        seq=[record('decision',Envelope=dict(Input=dict(State=dict(Positions={'MAGN':5})))),
             record('after_rebalance')]
        order=dict(Ticker='MAGN',IsBuy=False,Short=False,Shares=5,Reason='Проактивное сопровождение',Price=18)
        seq.append(record('execution_candidates',Actions=[order]))
        events.observe([p],seq)
        self.assertEqual(p['issues']['openCycle'],1)
        with self.assertRaises(ValueError):
            events.observe([p],seq+[record('execution_outcome',ActionIndex=0,Actions=[dict(order,Price=17)],Outcome='placement_attempt')])
        with self.assertRaises(ValueError):
            events.observe([p],seq[:2]+[record('execution_candidates',LabProtection={},Actions=[])])

    def test_provisional_holdings_match_broker(self):
        portfolio=dict(sandbox=True,live=True,validUntil=(T+2*M).isoformat(),positions=[dict(ticker='MAGN',qty=5)])
        agent=dict(positions=[dict(ticker='MAGN',qty=5,owner='engine',entryTime=T.isoformat())])
        x=rv.current(portfolio,agent,T+M)
        self.assertFalse(x[0]['exact'])
        self.assertFalse(x[0]['closed'])
        agent['positions'][0]['qty']=4
        with self.assertRaises(ValueError):rv.current(portfolio,agent,T+M)
        with self.assertRaises(ValueError):rv.current(portfolio,agent,T+3*M)

    def test_awaiting_valuation_only_before_session(self):
        def status(*codes):
            return dict(environment='SANDBOX',sourceSHA256=rv.SOURCE,engineAvailable=True,readOnly=True,manual=False,
                executionAuthorized=False,truncated=False,proactiveBudgetReason=rv.VALUATION,
                totalRestrictions=len(codes),restrictions=[dict(scope='*',code=x) for x in codes])
        gate='PROACTIVE_BUDGET_BLOCKED'
        before=dict(status(gate,'SESSION_SCHEDULE_CLOSED'),proactiveBudgetPending=True)
        self.assertFalse(rv.check_status(before)['reviewValuation'])
        self.assertTrue(rv.check_status(status(gate))['reviewValuation'])
        for changes in [dict(truncated=True),dict(environment='LIVE'),dict(executionAuthorized=True),dict(sourceSHA256='other')]:
            with self.assertRaises(ValueError):rv.check_status(dict(before,**changes))


if __name__=='__main__':
    unittest.main()
