from decimal import Decimal as D
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from dispatch import dispatch, account_net
from volume import VolumeBook


class JointVolume(unittest.TestCase):
    def test_exact_boundary_and_refusal(self):
        b = VolumeBook()
        self.assertTrue(b.take('A',60,10,600,20))
        self.assertFalse(b.take('A',60,10,600,20))
        self.assertTrue(b.take('A',60,10,600,10))
        self.assertFalse(b.take('A',60,10,600,10))
        self.assertEqual(b.stats(),dict(minutes=1,fills=2,sharedMinutes=1,maxOrders=2))

    def test_shares_and_lots(self):
        b = VolumeBook()
        self.assertFalse(b.take('A',60,10,199,10))
        self.assertFalse(b.take('A',60,10,0,10))
        self.assertEqual(b.stats()['minutes'],0)
        for params in [(60,10,400,11),(61,10,400,10),(60,0,400,10),
                       (60,10,None,10),(60,10,400,True),(60,10,400,0)]:
            with self.assertRaises(ValueError):
                b.take('A',*params)

    def test_independent_keys(self):
        b = VolumeBook()
        self.assertTrue(b.take('A',60,10,200,10))
        self.assertTrue(b.take('A',120,10,200,10))
        self.assertTrue(b.take('B',60,10,200,10))
        for lot,volume in [(5,200),(10,400)]:
            with self.assertRaises(ValueError):
                b.take('A',60,lot,volume,10)
        self.assertEqual(b.stats()['sharedMinutes'],0)


class Dispatch(unittest.TestCase):
    def play(self, bars, mode='all', native=(), signals=(60,120,240)):
        limits = {t:(D('101'),D('.01')) for t in signals}
        return dispatch(signals,native,limits,2,1,bars.get,lambda op,tick,m:D(op),5,D(100),mode)

    def test_omitting_first_can_unlock_a_new_signal(self):
        bars = {180:(100,0,0,0,100),240:(101,0,0,0,100),360:(105,0,0,0,100)}
        original = self.play(bars)
        self.assertEqual([(x['At'],x['State']) for x in original],[(60,'price'),(240,'filled')])
        self.assertEqual(self.play(bars,'first_only'),original[:1])
        missed = self.play(bars,'miss_first')
        self.assertEqual([(x['At'],x['State']) for x in missed],[(120,'filled')])
        self.assertEqual(missed[0]['Net'],D('4.4975'))

    def test_cancellation_at_print_is_not_credited(self):
        for t in [120,180]:
            out = self.play({180:(101,0,0,0,100)},native=[t],signals=[60])
            self.assertEqual(out[0]['State'],'conflict')
            self.assertEqual(out[0]['atOpen'],t==180)
            self.assertTrue(out[0]['exposed'])
            self.assertEqual(out[0]['Net'],0)
            self.assertEqual(account_net(out,D('-7'),[],str),-7)

    def test_confirmation_precedes_decision(self):
        out = self.play({180:(101,0,0,0,100)},native=[240],signals=[60,120,300])
        self.assertEqual([x['State'] for x in out],['filled'])
        payments = [dict(Day='240',Rub='2'),dict(Day='241',Rub='10')]
        self.assertEqual(account_net(out,0,payments,str),D('6.4975'))

    def test_market_data(self):
        for bar,why in [(None,'no_print'),((110,0,0,0,0),'no_print'),((101,0,0,0,99),'volume'),
                        ((100,0,0,0,99),'both'),((101,0,0,0,100.0),'filled')]:
            self.assertEqual(self.play({180:bar})[0]['State'],why)
        with self.assertRaises(ValueError):
            self.play({180:(101,0,0,0,100.1)})

    def test_reject_ambiguous_sequence(self):
        for times in [(60,120,120),(180,60),(60,240)]:
            with self.assertRaises(ValueError):
                self.play({},native=[240],signals=times)
        self.assertFalse(self.play({},mode='miss_first',signals=(60,)))


if __name__=='__main__':
    unittest.main()
