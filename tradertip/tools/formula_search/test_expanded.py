from copy import deepcopy
import fcntl
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import expanded as ex
import expanded_setup as setup
import expanded_service as service
from search import PERIODS, pack, save, sha
import worker


class ExpansionTest(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)/'expanded'
        self.home.mkdir()
        for module in (ex, service, setup):
            ctx = patch.object(module,'HOME',self.home)
            ctx.start()
            self.addCleanup(ctx.stop)

    def test_chronological_windows_and_warmup(self):
        base = ex.calendar('late',False)
        a,b = [ex.calendar(p,True) for p in PERIODS]
        self.assertEqual([len(a['days']),len(b['days'])],[70,71])
        self.assertEqual(a['warmupDays']+a['days']+b['days'],base['days'])
        self.assertEqual(b['warmupDays'],a['days'][-30:])
        self.assertLess(a['days'][-1],b['days'][0])
        for changed in (dict(executionAuthorized=True),dict(validatedOOS=True),
                        dict(days=base['days'][1:]),dict(warmupDays=base['days'][:30])):
            with patch.object(ex,'read',return_value=dict(base,**changed)),self.assertRaises(ValueError):
                ex.calendar('early',True)

    def test_warmup_is_part_of_coverage_and_conflicting_days_fail(self):
        recent = ex.dates(True)
        pins = dict.fromkeys(recent,'a'*64)
        m = dict(Verified=dict(A=pins),Missing={})
        self.assertTrue(ex.covered(m,'A',recent))
        self.assertFalse(ex.covered(m,'A',ex.dates(False)))
        self.assertFalse(ex.covered(m,'B',recent))
        d = min(recent)
        m['Missing']['A'] = {d:'pin'}
        self.assertFalse(ex.covered(m,'A',recent))
        del m['Missing']['A']
        pins[d] = 'invalid'
        self.assertFalse(ex.covered(m,'A',recent))

    def test_select_only_unprocessed_lab_revisions(self):
        base = dict(number=1,version='v',covered=True)
        rows = [dict(base,modes={t:'long'},covered=t!='C') for t in ('A','B','C')]
        plan = dict(excluded=[dict(number=1,reason='formula_version',tickers=['B'])], cases={'v-A':{}})
        self.assertEqual(ex.select_rows(plan,dict(rows=rows)),rows[1:])
        plan['cases']['v-B'] = {}
        with self.assertRaises(ValueError):
            ex.select_rows(plan,dict(rows=rows))
        del plan['cases']['v-B']
        rows[2]['modes']['C']='short'
        with self.assertRaises(ValueError):
            ex.select_rows(plan,dict(rows=rows))

    def test_compiler_version_and_incomplete_minutes(self):
        row = dict(number=1,version='v',covered=False,modes={'T':'long'},rules={},title='sample',
                   cardSHA256='b'*64,idea='IDEA-'+'a'*64)
        plan,cat = dict(excluded=[],cases={}),dict(rows=[row],symbols=[])
        manifest = dict(Verified={'T':dict.fromkeys(ex.dates(True),'a'*64)},Missing={})
        with patch.object(ex,'offline',return_value=pack(dict(version='changed',history=30))),self.assertRaises(ValueError):
            ex.prepare(plan,cat,self.home,manifest)
        with patch.object(ex,'offline',return_value=pack(dict(version='v',history=71))):
            full,recent,missing = ex.prepare(plan,cat,self.home,manifest)
            self.assertEqual((full,missing),({},[]))
            self.assertEqual(recent['v-T']['warmup']['extendedWarmup'],71)
            self.assertEqual(recent['v-T']['rule']['replayRevision'],row['idea'])
            del manifest['Verified']['T'][min(ex.dates(True))]
            full,recent,missing = ex.prepare(plan,cat,self.home,manifest)
            self.assertFalse(full or recent)
            self.assertEqual(missing[0]['reason'],'minute_coverage')

    def test_cannot_reuse_changed_binary_or_inconsistent_cache(self):
        sel = {'version':1}
        program = self.home/'expanded'
        program.write_bytes(b'first')
        with patch.object(ex,'audit') as audit,patch.object(ex,'simulate',return_value={'ok':True}) as replay:
            def call():
                return ex.execute(self.home,sel,'early',engines=self.home)
            call()
            manifest=self.home/(sha(pack(sel))+'.selection.json')
            save(manifest,{'other':'selection'})
            call()
            self.assertEqual(ex.read(manifest),sel)
            self.assertEqual(replay.call_count,1)
            self.assertEqual(audit.call_count,2)
            program.write_bytes(b'different')
            call()
            path=self.home/(sha(pack(sel))+'.early.json')
            save(path,dict(ex.read(path),data={'ok':False}))
            self.assertEqual(call(),{'ok':True})
            self.assertEqual(replay.call_count,3)

    def test_bad_pins_and_unrelated_daily_archive_are_rejected(self):
        p = self.home/'test'
        save(p,{'old':1})
        with self.assertRaises(ValueError):
            ex.checked(p,sha(b'bad'))
        with self.assertRaises(ValueError):
            ex.programs('../another')
        with patch.object(ex,'validate'),self.assertRaises(ValueError):
            ex.audit({'Policy':{'dailyArchiveSHA256':'other'}},{'recentCalendar':True,'expandedDaily':'expected'},'early')

    def test_approval_requires_all_eight_unchanged_scenarios(self):
        controls = [dict(label=name,period=p,delay=d,pairs=3,netBefore='5',netAfter='5',differentFields=[],
                         source='a'*64,comparison='b'*64)
                    for name in ('lab','active') for p in PERIODS for d in (2,5)]
        proof = dict(config={'release':'capture'},controls=controls,**ex.SAFE)
        setup.check_controls(proof,proof['config'])
        for change in (dict(executionAuthorized=True),dict(validatedOOS=True),dict(controls=controls[:-1]),
                       dict(config={}),dict(controls=controls[::-1])):
            with self.assertRaises(ValueError):
                setup.check_controls(dict(proof,**change),proof['config'])
        for change in (dict(differentFields=['Fills']),dict(netAfter='6'),dict(source='')):
            rows = deepcopy(controls)
            rows[2].update(change)
            with self.assertRaises(ValueError):
                setup.check_controls(dict(proof,controls=rows),proof['config'])

    def test_failed_or_busy_pass_never_overwrites_main_search(self):
        self.assertEqual(service.summary()['state'],'not_configured')
        save(self.home/'enabled.json',{})
        save(self.home/'status.json',{'state':'running','started':1})
        save(self.home.parent/'background.json',{'state':'complete'})
        with (self.home/'batch.lock').open('a') as lock:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
            self.assertIsNone(service.background(2,2))
            self.assertEqual(service.summary()['state'],'interrupted')
        with patch.object(service,'approved',side_effect=ValueError('sensitive arguments')):
            self.assertEqual(service.background(2,2),'failed')
            self.assertNotIn('sensitive',str(service.summary()))
        self.assertEqual(ex.read(self.home.parent/'background.json'),{'state':'complete'})

    def test_worker_uses_extension_after_primary_and_limits_concurrency(self):
        log = []
        save(self.home/'enabled.json',{})
        with patch.object(worker,'STATE',self.home.parent),patch.object(worker,'run',side_effect=lambda b,w:log.append('primary')), \
             patch.object(worker,'refresh_comparison',side_effect=lambda *a:log.append('comparison')), \
             patch.object(service,'background',side_effect=lambda b,w:log.append((b,w))):
            worker.process_batch(9,3)
        self.assertEqual(log,['primary','comparison',(9,2)])

    def test_status_hides_stale_rankings(self):
        cfg={'version':1}
        config=dict(config=cfg,roster='frozen')
        scope=dict(config=cfg,roster='frozen',dataKind='PREVIOUSLY_VIEWED_HISTORY',**ex.SAFE)
        folder=sha(pack(scope))
        rating=self.home/'recent'/folder/'review-results.json'
        save(rating,[])
        progress=dict(state='complete',sourcePlan='first',total=1,done=1,pending=0,errors=0,resumed=1,
                      candidates=0,positive=1,issues={},**ex.SAFE)
        result=dict(sourcePlan='first',scope=scope,primaryExcluded=1,unavailable=[],**ex.SAFE,
                    byWindow={'recent':dict(folder=folder,progress=progress,ranking=sha(pack([])))})
        save(self.home/'latest.json',result)
        save(self.home/'enabled.json',config)
        save(self.home/'status.json',dict(state='complete',updated=1,result=sha(pack(result)),setup=sha(pack(config))))
        with patch.object(service,'approved',return_value=config),patch.object(service,'source',return_value=('first',)):
            self.assertEqual(service.summary()['state'],'complete')
            with patch.object(service,'source',return_value=('new',)):
                self.assertEqual(service.summary()['state'],'unverified')
            save(rating,[1])
            self.assertNotIn('byWindow',service.summary())
        with patch.object(service,'approved',side_effect=ValueError('changed release')):
            self.assertNotIn('byWindow',service.summary())
