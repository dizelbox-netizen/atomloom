"""Accounting, eligibility and invalidation tests. No project database access."""
from pathlib import Path
import tempfile
import unittest
from decimal import Decimal as D
from .completed_pairs import cache_read, digest, identity, reconcile, score, wire


def fill(buy, price, shares, minute):
    return dict(buy=buy, price=price, shares=shares, minute=minute, confirmedMinute=minute+1)


def day(net, opened=1, closed=1, rest=0):
    return dict(entries=opened, closed=closed, residualShares=rest, netRub=net)


class Receipts(unittest.TestCase):
    def test_strict_boundary_before_rounding(self):
        for price, above in [('108', False), ('108.000000001', True), ('107.999999999', False)]:
            r = reconcile(['d'], [day(D(price)-100)],
                          [[fill(True,100,1,615),fill(False,price,1,620)]],D(0))
            self.assertEqual(r['turnoverPct'],'8.000000')
            self.assertEqual(r['turnover8'],above)

    def test_partial_exit_two_dates_fees_on_both_sides(self):
        fills = [[fill(True,'100.25',3,615),fill(False,'105.75',2,620)],[fill(False,98,1,640)]]
        r = reconcile(['a','b'],[day('10.794',1,0,1),day('-2.349125',0)],fills,D('.0005'))
        self.assertEqual((r['closed'],r['wins'],r['trades'][0][4]),(1,1,2))
        self.assertEqual(D(r['fees']),D('0.305125'))
        self.assertEqual(D(r['realized']),D('8.444875'))
        self.assertEqual(D(r['bought']),D('300.75'))

    def test_open_is_not_closed_profit(self):
        r = reconcile(['d'],[day('20',1,0,1)],[[fill(True,100,2,615),fill(False,120,1,620)]],D(0))
        self.assertEqual((r['closed'],r['residual'],r['turnoverPct'],r['turnover8']),(0,1,'',False))

    def test_no_silent_loss(self):
        for days, rows, fills in [
                (['a','b'],[day(0,0,0)], [[]]), (['a'],[day(0,0,0)],[]),
                (['a'],[day(None,0,0)],[[]]), (['a'],[dict(day(0,0,0),dividendNetRub=1)],[[]]),
                (['a'],[day(0,0,0)],[[fill(False,100,1,615)]]),
                (['a'],[day(1)],[[fill(True,100,1,615),fill(False,100,1,620)]])]:
            with self.assertRaises(ValueError):
                reconcile(days,rows,fills,D(0))

    def test_calendar_and_scenario(self):
        with self.assertRaises(ValueError):
            score({'days':[{'day':'b'}]},None,['a'],'base')
        with self.assertRaises(ValueError):
            score({'days':[{'day':'a'}]},None,['a'],'other')

    def test_immutable_keys_and_corruption(self):
        job=dict(idea='i',attempt='1',plan='p')
        pin=['trial','ticker','result','reference','status','protocol','chart','link']
        key=identity(job,'version',[pin])
        for k in job:
            self.assertNotEqual(key,identity(dict(job,**{k:'new'}),'version',[pin]))
        self.assertNotEqual(key,identity(job,'other',[pin]))
        for i in range(len(pin)):
            changed=pin[:]
            changed[i]='modified'
            self.assertNotEqual(key,identity(job,'version',[changed]))
        with tempfile.TemporaryDirectory() as folder:
            cache=Path(folder)
            path=cache/(key+'.json')
            result=[dict(net='300')]
            path.write_bytes(wire(dict(result=result,checksum=digest(wire([key,result])))))
            self.assertEqual(cache_read(cache,key),result)
            path.write_bytes(path.read_bytes().replace(b'300',b'301'))
            self.assertIsNone(cache_read(cache,key))
            path.write_bytes(b'{')
            self.assertIsNone(cache_read(cache,key))

if __name__=='__main__':
    unittest.main()
