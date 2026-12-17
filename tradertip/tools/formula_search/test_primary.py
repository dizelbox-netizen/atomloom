from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import primary
import search
import snapshot
from search import pack, save, sha


class PrimaryTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        self.bin = self.home/"comparison/bin"
        for d in (self.home/"bin", self.bin):
            d.mkdir(parents=True)
            for name in ("replay","replay-long","replay-extra"):
                (d/name).write_bytes((d.parent.name+name).encode())
        self.base = dict(schema=2, account=dict(trading=dict(maxDailyLoss=.001), environment="SANDBOX"),
                         inputs={"rules":11}, validatedOOS=False, executionAuthorized=False)
        self.proof = dict(legacyScope=sha(pack(self.base)), legacyEngines=primary.versions(self.home/"bin"),
                          engines=primary.versions(self.bin), executionAuthorized=False, validatedOOS=False,
                          matches={"replay":8,"replay-extra":6,"replay-long":6}, mismatches=0)
        self.cfg = self.home/"acceleration.json"
        self.assertEqual(primary.accelerated(self.base,self.home),self.base)
        save(self.cfg, self.proof)
        state = patch.object(search, "STATE", self.home)
        state.start()
        self.addCleanup(state.stop)
        self.scope = primary.accelerated(self.base, self.home)
        self.study = primary.Study(self.scope, self.home)
        self.original = dict(self.base["account"], strategies=[],tickers=["SBER"])
        self.key = sha(pack(self.original))

    def record(self, directory, period, **overrides):
        path = directory/(self.key+"."+period+".json")
        payload = {"period":period}
        record = dict(data=payload, sha256=sha(pack(payload)))
        if directory == self.study.folder:
            record["engineSHA256"]=self.scope["engines"]["replay"]
        save(path, dict(record,**overrides))
        return path

    def test_does_not_join_different_builds_or_rewrite_prior_receipts(self):
        old, new = self.study.legacy, self.study.folder
        early = self.record(old,"early")
        before = early.read_bytes()
        self.record(new,"late")
        with patch.object(search, "validate"), patch.object(primary,"replay") as execute:
            self.assertIsNone(self.study.read(self.original))
            self.record(old,"late")
            self.assertEqual(self.study.read(self.original)[0], old.name)
            self.record(new,"early", engineSHA256="incorrect")
            self.assertEqual(self.study.read(self.original)[0], old.name)
            self.record(new,"early")
            self.assertEqual(self.study.read(self.original)[0], new.name)
            self.assertEqual(early.read_bytes(),before)
            execute.assert_not_called()

    def test_invalid_receipts_cannot_resume(self):
        with patch.object(search,"validate") as validate:
            self.record(self.study.legacy,"late")
            for overrides in (dict(sha256="bad"),dict(engineSHA256="fake"),dict(data={})):
                self.record(self.study.legacy,"early",**overrides)
                self.assertIsNone(self.study.read(self.original))
            self.record(self.study.legacy,"early")
            validate.side_effect = ValueError("different risk budget")
            self.assertIsNone(self.study.read(self.original))

    def test_unverified_binaries_and_other_markets_rejected(self):
        for change in (dict(inputs={"rules":12}),dict(account={}),dict(executionAuthorized=True)):
            with self.assertRaises(ValueError):
                primary.accelerated(dict(self.base, **change),self.home)
            with self.assertRaises(ValueError):
                primary.Study(dict(self.scope, **change),self.home)
        for change in (dict(matches={}),dict(mismatches=1),dict(engines={}),dict(validatedOOS=True)):
            save(self.cfg,dict(self.proof,**change))
            with self.assertRaises(ValueError):
                primary.accelerated(self.base,self.home)
        with self.assertRaises(ValueError):
            self.study.read(dict(self.original,trading=dict(maxDailyLoss=.05)))
        (self.bin/"replay-extra").write_bytes(b"other")
        with self.assertRaises(ValueError):
            self.study.execute(self.original)

    def test_extended_windows_use_correct_actual_engine_and_keep_original(self):
        old = self.proof["legacyEngines"]["replay-long"]
        case = dict(self.original, extendedWarmup=53, warmupEngine=old)
        with patch.object(primary,"replay",return_value={}) as execute:
            origin, records = self.study.execute(case)
            self.assertEqual(origin,self.study.folder.name)
            self.assertEqual(len(records),2)
            for call in execute.call_args_list:
                self.assertEqual(call.kwargs["engines"], self.bin)
                self.assertEqual(call.args[1]["warmupEngine"], self.proof["engines"]["replay-long"])
                self.assertEqual(call.args[0], self.study.folder)
        self.assertEqual(case["warmupEngine"],old)
        with self.assertRaises(ValueError):
            self.study.actual(dict(case,warmupEngine="other"))

    def test_snapshot_refuses_silent_loss_of_published_results(self):
        catalog = {"rows":[]}
        plan = dict(scope=self.scope, catalog=sha(pack(catalog)), cases={})
        key = sha(pack(plan))
        save(self.home/"catalog.json",catalog)
        save(self.study.folder/(key+".plan.json"),plan)
        state = dict(scope=self.study.folder.name,plan=key,done=1)
        save(self.home/"background.json",state)
        with patch.object(snapshot,"STATE",self.home), patch.object(snapshot,"pins",return_value=self.base["inputs"]):
            with self.assertRaisesRegex(ValueError,"published primary receipts"):
                snapshot.verified_results()
            save(self.home/"background.json",dict(state,done=0))
            self.assertEqual(snapshot.verified_results()[-1],[])

    def test_old_timeouts_run_first_but_do_not_inherit_backoff(self):
        save(self.study.legacy/"retry.json",{"c":{"after":9999999999},"d":{}})
        self.assertEqual(self.study.prioritize_retries(["b","d","a","c"]),["d","c","b","a"])
        self.assertFalse((self.study.folder/"retry.json").exists())


if __name__=="__main__":
    unittest.main()
