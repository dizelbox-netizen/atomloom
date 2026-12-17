import unittest
from copy import deepcopy
from impulse_event import BASE, LEAVE, CASES, entry, event_at, experiment
from search import sha,pack


def compile_one(rules):
    return sha(pack(rules))


class ImpulseEventTest(unittest.TestCase):
    def setUp(self):
        rules=dict(entryFormula=BASE,exitFormula=LEAVE)
        self.item=dict(number=135,rules=rules,version=compile_one(rules),modes={'VKCO':'long'})
        self.closes=[100+0.1*(-1)**i for i in range(23)]

    def test_positive_events_and_clock_boundaries(self):
        for name,tail in [('mean',[99.5,100.5]),('break',[100,104]),('return',[96,100])]:
            for minute in (614,615,860,861):
                self.assertTrue(event_at(name,False,minute,self.closes+tail))
                self.assertEqual(event_at(name,True,minute,self.closes+tail),615<=minute<=860)
            self.assertFalse(event_at(name,False,615,self.closes+tail[::-1]))
            self.assertFalse(event_at(name,False,615,[99]*24+[103]))
            self.assertFalse(event_at(name,False,615,[97]+[99]*24))
        self.assertFalse(event_at('mean',False,650,self.closes+[101,102]))

    def test_malformed_inputs(self):
        for args in [('state',False,615),('mean',1,615),('mean',True,-1),('mean',True,1440),('mean',True,False)]:
            with self.assertRaises(ValueError):event_at(*args,self.closes+[96,100])
        for values in (self.closes,[0]*25,[1]*24+[float('nan')],[1]*24+[float('inf')]):
            with self.assertRaises(ValueError):event_at('break',False,0,values)
        with self.assertRaises(ValueError):entry('bogus',True)

    def test_new_labels_keep_exit_and_parent(self):
        before=deepcopy(self.item)
        found=set()
        for k,t,c in CASES:
            out=experiment(self.item,'VKCO',k,t,c,compile_one)
            self.assertEqual(out['modes'],{'VKCO':'long'})
            self.assertEqual(out['rules']['exitFormula'],LEAVE)
            self.assertEqual(out['version'],compile_one(out['rules']))
            if k=='state':
                self.assertEqual(out['number'],135)
                if t or c:
                    self.assertEqual(out['entryWindows']['VKCO'],
                                     dict(From=615 if t else 605,Until=860 if t else 1112,MaxEntries=int(c)))
            else:
                self.assertIs(out['studyOnly'],True)
                self.assertEqual('clock.' in out['rules']['entryFormula'],t)
                found.add(out['number'])
        self.assertEqual(len(found),6)
        self.assertEqual(len(CASES),10)
        self.assertEqual(self.item,before)

    def test_refuse_different_strategy_version_or_direction(self):
        for edit in (dict(version='wrong'),dict(number=1),dict(modes={'VKCO':'long_short'}),dict(entryWindows={}),
                     dict(rules=dict(entryFormula='false',exitFormula=LEAVE))):
            with self.assertRaises(ValueError):experiment(dict(self.item,**edit),'VKCO','mean',False,False,compile_one)
        with self.assertRaises(ValueError):experiment(self.item,'VKCO','mean',False,True,compile_one)
