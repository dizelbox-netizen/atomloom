from copy import deepcopy
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
import execution_review as review
from search import pack,sha,save
from service import review_status


def fill(key='x',oid='o',symbol='VKCO',qty=3,cumulative=None,requested=None,n=135,rev='idea',
         start='2026-12-16T07:25:00Z',at='2026-12-16T07:31:00Z',when='2026-12-16T07:32:00Z',
         buy=True,price=100):
    cumulative=cumulative or qty
    origin=dict(strategyNumber=n,strategyRevisionID=rev)
    alloc=dict(origin,shares=qty,exit=not buy,entryDecisionID=key)
    market=dict(barBegin=start,observedAt=at,intervalMinutes=5)
    d=dict(strategyOrigin=origin,buy=buy,id=key,ticker=symbol,at=at,referencePrice=100,market=market)
    order=dict(ticker=symbol,order_id=oid,cumulative_shares=cumulative,requested_shares=requested or cumulative,
               buy=buy,cumulative_notional=cumulative*price,cumulative_commission=cumulative*.05)
    if buy:order['entryDecision']=d
    return dict(version=1,ticker=symbol,buy=buy,shares=qty,at=when,order=order,price=price,fee=qty*.05,
                fee_source='broker',strategyAllocations=[alloc])


def checkpoint(fills):
    orders={}
    raw=b''
    for f in fills:
        raw+=pack(f)+b'\n'
        o=f['order']
        key=o['order_id']
        row=orders.setdefault(key,dict(orderId=key,ticker=f['ticker'],isBuy=f['buy'],filledShares=0,recordedDeltas=0,
                               feeConfirmed=True,requestedShares=o['requested_shares'],notionalRUB=0,reportedCommissionRUB=0))
        row['filledShares']+=f['shares']
        row['recordedDeltas']+=1
        row['notionalRUB']+=f['shares']*f['price']
        row['reportedCommissionRUB']+=f['fee']
        row['averageFillPrice']=row['notionalRUB']/row['filledShares']
    return dict(status='ready',readOnly=True,truncated=False,recoveryBlocked=False,legacyRecords=0,
                beyondCheckpointBytes=0,rows=list(orders.values()),totalRecordedOrders=len(orders),
                prefixBytes=len(raw),prefixSHA256=sha(raw),capturedAt='2026-12-16T10:00:00Z'),raw


class ExecutionReviewTest(unittest.TestCase):
    def setUp(self):
        self.roster=[dict(number=135,idea='idea',version='hash',modes={'VKCO':'long','MAGN':'long'})]
        self.protos={(135,t):dict(version='hash',entryFrom=615,entryUntil=860,maxEntries=1)for t in ('VKCO','MAGN')}

    def run_fills(self,*items):
        return review.compare_fills(*checkpoint(items),self.roster,self.protos)

    def test_entry_boundaries_are_candle_time_not_execution(self):
        for start,expected in [('07:09',True),('07:10',False),('11:15',False),('11:16',True)]:
            r=self.run_fills(fill(start='2026-12-16T'+start+':00Z',at='2026-12-16T11:24:00Z',when='2026-12-16T11:25:00Z'))
            self.assertEqual(r['rows'][0]['outsideClock'],expected)
        self.assertEqual(review.stamp('2026-12-16T21:00:00.001456789Z').isoformat(),'2026-12-17T00:00:00.001456+03:00')
        for invalid in (None,'bad','2026-12-16T07:30:00'):
            with self.assertRaises(ValueError):review.stamp(invalid)

    def test_no_fill_partial_fills_and_extra_order(self):
        self.assertEqual(self.run_fills()['compared'],0)
        r=self.run_fills(fill(qty=1,requested=3),fill(qty=2,cumulative=3),fill(oid='o2',qty=4))
        self.assertEqual((r['orders'],r['compared'],r['rows'][0]['shares']),(2,1,7))
        self.assertNotIn('closed',r['rows'][0])
        self.assertEqual(r['differences'],0)

    def test_full_exit_and_more_expensive_reentry(self):
        sale=fill(oid='s',buy=False,price=102,when='2026-12-16T07:35:00Z')
        again=fill('x2','b2',price=103,when='2026-12-16T07:44:00Z',at='2026-12-16T07:43:00Z')
        first,second=self.run_fills(fill(),sale,again)['rows']
        self.assertEqual(first['closed']['netAfterFees'],5.7)
        self.assertEqual(second['reentry'],dict(afterSeconds=540,aboveExitRub=1))
        self.assertTrue(second['beyondCount'])
        self.assertNotIn('closed',self.run_fills(fill(),fill(oid='s',qty=1,buy=False))['rows'][0])
        for wrong in (fill(oid='s',buy=False,qty=4),fill(oid='s',buy=False,rev='wrong'),
                      fill(oid='s',buy=False,when='2026-12-16T07:31:55Z')):
            with self.assertRaises(ValueError):self.run_fills(fill(),wrong)

    def test_counts_by_moscow_day_and_ticker(self):
        next_day=fill('new','new',when='2026-12-16T21:00:00Z')
        r=self.run_fills(fill(),fill('other','other','MAGN'),next_day)
        self.assertEqual(r['beyondCount'],0)
        self.assertTrue(r['rows'][-1]['crossDate'])
        self.assertEqual(r['differences'],1)

    def test_wrong_revision_unselected_and_nonlab_are_reported(self):
        misc=fill('z','z')
        del misc['order']['entryDecision'],misc['strategyAllocations']
        del self.protos[135,'VKCO']
        r=self.run_fills(misc,fill('a','a',rev='past'),fill())
        self.assertEqual(r['skippedBuyDeltas'],dict(notLaboratory=1,notCurrentRevision=1,noSelectedMinuteReceipt=1))
        self.assertEqual(r['compared'],0)

    def test_reject_crosslinks_and_wrong_amount(self):
        for other in (fill(oid='y',n=23),fill(oid='y',symbol='MAGN'),fill(oid='y',rev='other')):
            with self.assertRaises(ValueError):self.run_fills(fill(),other)
        for change in (lambda f:f.update(fee_source='estimated'),lambda f:f['order'].update(cumulative_shares=2),
                       lambda f:f['order'].update(cumulative_commission=10),lambda f:f.update(price=101),
                       lambda f:f['strategyAllocations'][0].update(shares=1),lambda f:f.update(at='2026-12-16T07:30:01Z'),
                       lambda f:f['order']['entryDecision']['market'].update(observedAt='2026-12-16T07:32:00Z')):
            f=fill()
            change(f)
            with self.assertRaises(ValueError):self.run_fills(f)
        self.protos[135,'VKCO']['version']='changed'
        with self.assertRaises(ValueError):self.run_fills(fill())

    def test_damaged_checkpoint_or_api_total(self):
        h,raw=checkpoint([fill()])
        for bad in (dict(truncated=True),dict(recoveryBlocked=True),dict(prefixBytes=0),dict(beyondCheckpointBytes=1),
                    dict(prefixSHA256='0'*64),dict(totalRecordedOrders=0),dict(legacyRecords=1),dict(status='unknown')):
            with self.assertRaises(ValueError):list(review.verified_prefix(dict(h,**bad),raw))
        for k in ('recordedDeltas','averageFillPrice','filledShares','notionalRUB','reportedCommissionRUB'):
            bad=deepcopy(h)
            bad['rows'][0][k]+=1
            with self.assertRaises(ValueError):list(review.verified_prefix(bad,raw))
        for data in (raw[:-1],raw[:-5],raw.replace(b'100',b'101')):
            with self.assertRaises(ValueError):list(review.verified_prefix(h,data))

    def test_one_matching_file_or_attested_empty(self):
        with TemporaryDirectory() as tmp:
            root=Path(tmp)
            h,raw=checkpoint([fill()])
            self.assertEqual(review.verified_journal(checkpoint([])[0],root),b'')
            with self.assertRaises(ValueError):review.verified_journal(h,root)
            for folder in ('a','.private','b'):
                (root/folder).mkdir()
                (root/folder/'engine_state.json.fills.jsonl').write_bytes(raw)
                if folder!='b':self.assertEqual(review.verified_journal(h,root),raw)
            with self.assertRaises(ValueError):review.verified_journal(h,root)

    def test_saved_snapshot_and_live_sandbox_are_distinct(self):
        with TemporaryDirectory() as tmp:
            home=Path(tmp)
            stored=review_status(home)
            self.assertFalse(stored['liveDashboardChecked'])
            self.assertEqual(stored['comparisonBasis'],'storedSnapshot')
            h,raw=checkpoint([fill()])
            sel=dict(strategies=self.roster)
            save(home/'comparison/roster.json',dict(selection=sel,asOf='then',release='old',sha256=sha(pack(sel))))
            with patch.object(review,'STATE',home),patch.object(review,'release_hash',return_value='new'), \
                 patch.object(review,'settings_info',return_value={}),patch.object(review,'assignments',return_value=self.roster), \
                 patch.object(review,'evidence',return_value=(self.protos,{})),patch.object(review,'verified_journal',return_value=raw), \
                 patch.object(review,'read',return_value=dict(recordedHistory=h)) as read:
                fresh=review.review({},home)
                self.assertTrue(fresh['liveDashboardChecked'] and fresh['sameAssignmentsAsResearch'])
                self.assertFalse(fresh['sameReleaseAsResearch'])
                read.side_effect=[{},dict(recordedHistory=h),dict(recordedHistory=dict(h,prefixBytes=0))]
                with self.assertRaises(ValueError):review.review({},home)
