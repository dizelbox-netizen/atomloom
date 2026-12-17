from copy import deepcopy
import unittest

from assignment_overlap import unique_assignments


class AssignmentOverlapTest(unittest.TestCase):
    def setUp(self):
        self.snap=dict(tickers=['SBER','OZON'],strategies=[
            dict(number=1,idea='z',version='v1',modes={'SBER':'long','OZON':'long'}),
            dict(number=7,idea='a',version='v1',modes={'SBER':'long'}),
            dict(number=9,idea='b',version='v2',modes={'SBER':'long'}),
            dict(number=3,idea='c',version='v1',modes={'SBER':'long_short'})])

    def test_partial_overlap_keeps_first_revision_and_other_modes(self):
        old=deepcopy(self.snap)
        reduced,removed=unique_assignments(self.snap)
        self.assertEqual(old,self.snap)
        self.assertEqual(removed,[dict(ticker='SBER',mode='long',preferred=7,duplicate=1,formulaVersion='v1')])
        self.assertEqual([r['number'] for r in reduced['strategies']],[1,7,9,3])
        self.assertEqual(reduced['strategies'][0]['modes'],{'OZON':'long'})
        self.assertEqual(unique_assignments(reduced),(reduced,[]))
        reduced['strategies'][1]['modes'].clear()
        self.assertEqual(old,self.snap)

    def test_total_overlap_and_more_than_two_copies(self):
        self.snap['strategies'][0]['modes'].pop('OZON')
        self.snap['strategies'][2]['version']='v1'
        reduced,removed=unique_assignments(self.snap)
        self.assertEqual([r['number'] for r in reduced['strategies']],[7,3])
        self.assertEqual([r['duplicate'] for r in removed],[9,1])
        self.snap['strategies'].reverse()
        self.assertEqual(unique_assignments(self.snap)[1],removed)

    def test_refuse_ambiguous_or_off_universe(self):
        for change in [dict(idea='a'),dict(idea=''),dict(number=7),dict(replayRevision='a'),dict(version=''),
                       dict(modes={}),dict(modes={'A':'long'}),dict(modes={'OZON':'short'})]:
            with self.subTest(change=change),self.assertRaises(ValueError):
                case=deepcopy(self.snap)
                case['strategies'][0].update(change)
                unique_assignments(case)
        with self.assertRaises(ValueError):
            unique_assignments(dict(strategies=[]))
