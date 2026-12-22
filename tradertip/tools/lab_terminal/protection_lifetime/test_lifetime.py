from hashlib import sha256
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from lifetime import intervals, stable, eligible, validate, check_cycles, MINUTE, ns
from ledger import signature, journal, select

M=MINUTE
Z='2026-12-14T12:00:00+03:00'
L='2026-12-14T12:03:00+03:00'
S=ns(Z)
RAW=b'synthetic data\n'


def sample():
    return dict(schema='acknowledged-native-order-history-v1',status='ready',readOnly=True,recoveryBlocked=False,
                truncated=False,legacyRecords=0,beyondCheckpointBytes=0,prefixBytes=len(RAW),
                prefixSHA256=sha256(RAW).hexdigest(),capturedAt=L,checkpointSavedAt=Z,totalRecordedOrders=1,
                rows=[dict(orderId='sample',id='history:sample',readOnly=True,lastRecordedAt=Z,
                           recordedDeltas=2,filledShares=10,isBuy=True)])


class Journal(unittest.TestCase):
    def test_header(self):
        signature(sample())
        for k,v in [('status','blocked'),('truncated',True),('recoveryBlocked',True),('prefixBytes',0),
                    ('readOnly',False),('legacyRecords',1),('totalRecordedOrders',2),('beyondCheckpointBytes',2)]:
            with self.subTest(k=k), self.assertRaises(ValueError):
                signature(dict(sample(),**{k:v}))

    def test_orders(self):
        for k,v in [('isBuy',1),('readOnly',False),('recordedDeltas',0),('lastRecordedAt',L)]:
            h=sample()
            h['rows'][0][k]=v
            with self.subTest(k=k), self.assertRaises(ValueError):
                signature(h)
        h=sample()
        h['rows']*=2
        h['totalRecordedOrders']=2
        with self.assertRaises(ValueError):
            signature(h)

    def test_single_matching_file(self):
        with tempfile.TemporaryDirectory() as work:
            root=Path(work).resolve()
            p=root/'one'/'engine_state.json.fills.jsonl'
            q=root/'two'/p.name
            for f in (p,q):
                f.parent.mkdir()
            p.write_bytes(RAW)
            q.symlink_to(p)
            self.assertEqual(journal(sample(),root),RAW)
            q.unlink()
            q.write_bytes(RAW)
            with self.assertRaises(ValueError):
                journal(sample(),root)
            q.unlink()
            p.write_bytes(b'!'+RAW[1:])
            with self.assertRaises(ValueError):
                journal(sample(),root)

    def test_week_boundary(self):
        with self.assertRaises(ValueError):
            select([dict(strategy='strategy',entryTime=Z,exitTime='2026-12-21T00:00:00+03:00')],False)


class Timeline(unittest.TestCase):
    def test_complete_minute(self):
        self.assertEqual(list(intervals([[0,4],[2*M,0]])),[(M,2*M)])
        self.assertEqual(list(intervals([[1,4],[2*M,0]])),[])
        self.assertEqual(list(intervals([[1,4],[2*M+1,0]])),[(2*M,2*M+1)])

    def test_delta(self):
        points=[[S,4],[S+M,10],[S+2*M,6],[S+3*M,0]]
        trade=dict(entryTime=Z,exitTime=L,qty=10,cashFlow=dict(Events=4,NativeEvents=4))
        validate(trade,points)
        for i,qty in enumerate((4,10,6)):
            self.assertEqual(stable(points,S+i*M+1,S+(i+1)*M-1),qty)
            self.assertIsNone(stable(points,S+i*M,S+i*M+1))
            self.assertIsNone(stable(points,S+i*M+1,S+(i+1)*M))
        self.assertIsNone(stable(points,S-1,S-1))
        self.assertIsNone(stable(points,S+3*M+1,S+3*M+1))
        with self.assertRaises(ValueError):
            validate(dict(trade,qty=6),points)
        with self.assertRaises(ValueError):
            validate(trade,[points[0],points[2],points[1],points[3]])

    def test_change_during_cycle(self):
        c=dict(read=1,decision=2,after_rebalance=3,execution_candidates=4,index=1)
        p=dict(index=1,cycles=[c,dict(issue='decision_capture_unavailable')])
        self.assertEqual(check_cycles(p,[[0,4],[5,0]],1,4),([(3,4)],1))
        for stamp in (1,2,3,4):
            with self.subTest(stamp=stamp), self.assertRaises(ValueError):
                check_cycles(p,[[0,4],[stamp,6],[5,0]],1,4)

    def test_publish_and_expire(self):
        phases={'':[(0,3*M)],'X':[(0,2*M)]}
        a=(M+1,0,M+5,phases)
        b=(M+5,1,M+10,phases)
        self.assertEqual(eligible([a,b],'X',M,2*M),[[M+1,M+10]])
        self.assertEqual(eligible([a,b],'X',M,M+2),[[M+1,M+2]])
        self.assertEqual(eligible([a,b],'Y',M,2*M),[])
        self.assertEqual(eligible([],'X',M,2*M),[])

    def test_replacement(self):
        phases={'':[(0,4*M)],'X':[(0,2*M)]}
        a=(0,0,4*M,phases)
        b=(M+1,1,3*M,{'':[(0,4*M)]})
        self.assertEqual(eligible([a,b],'X',M,2*M),[[M,M+1]])
        self.assertEqual(eligible([a],'X',2*M,3*M),[])
        self.assertEqual(eligible([(0,0,4*M,dict(phases,X=[(M,4*M)]))],'X',M,2*M),[])


if __name__=='__main__':
    unittest.main()
