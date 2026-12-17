import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import capture
import compare
import search


def settings():
    return dict(environment="SANDBOX", formulaTiming=True, manual=False, proactive=True,
                uncappedEntries=True, trading=dict(short=False, maxLongPositions=1,
                maxEntriesDay=0, maxEntryAttemptsDay=0, maxPosShare=.05, maxOrderShare=.05,
                minPositionRub=1000, minEntryIntervalSeconds=120, maxDailyLoss=.05, perTradeRisk=.008))


class PolicyTest(unittest.TestCase):
    def test_replay_uses_actual_budget_and_hash(self):
        current = capture.policy(settings())
        old = dict(current, trading=dict(current["trading"], maxDailyLoss=.001))
        for item, limit in ((old, .001), (current, .05)):
            self.assertEqual(search.replay_budget(item), dict(DailyLossFraction=limit, AttemptSeconds=120))
        self.assertNotEqual(search.sha(search.pack(old)), search.sha(search.pack(current)))
        for k, value in (("maxDailyLoss", 0), ("maxDailyLoss", 1), ("maxDailyLoss", float("nan")),
                         ("minEntryIntervalSeconds", 3601), ("minEntryIntervalSeconds", False)):
            with self.assertRaises(ValueError):
                search.replay_budget(dict(trading=dict(current["trading"], **{k:value})))

    def test_unsupported_configuration_refused(self):
        cfg = settings()
        for change in (dict(environment="LIVE"), dict(formulaTiming=False), dict(manual=True),
                       dict(proactive=False), dict(uncappedEntries=False)):
            with self.assertRaises(ValueError):
                capture.policy(dict(cfg, **change))
        for change in (dict(maxOrderShare=.1), dict(maxLongPositions=2), dict(maxEntriesDay=10),
                       dict(maxDailyLoss=-1), dict(maxEntryAttemptsDay=False), dict(short=True)):
            with self.assertRaises(ValueError):
                capture.policy(dict(cfg, trading=dict(cfg["trading"], **change)))
        with self.assertRaises(ValueError):
            capture.LocalOnly().redirect_request(None, None, 302, None, {}, "http://example.org")

    def test_assignment_identity_and_mode(self):
        source = dict(strategyID=1, idea="IDEA-"+"a"*64, version="b"*64,
                      enabled=True, canExecute=True, modes={"SBER":"long"})
        def read(*rows):
            return capture.assignments(dict(canExecute=True, strategies=rows))
        self.assertEqual(read(source)[0]["number"], 1)
        with self.assertRaises(ValueError):
            read(source,source)
        for change in (dict(strategyID=True), dict(strategyID=0), dict(enabled=False), dict(canExecute=False),
                       dict(version="a"), dict(modes={}), dict(modes={"SBER":"short"})):
            with self.assertRaises(ValueError):
                read(dict(source,**change))

    def test_changed_capture_is_never_published(self):
        item = dict(number=1, idea="IDEA-" + "a"*64, version="b"*64, modes={"SBER":"long"})
        with tempfile.TemporaryDirectory() as temp:
            folder = Path(temp)
            search.save(folder/(item["idea"]+".json"), dict(id=item["idea"]))
            expected = dict(result=dict(strategyVersionSHA256=item["version"], symbols=["SBER"]))
            with patch.object(capture, "CARDS",folder), patch.object(capture,"read",return_value=settings()), \
                    patch.object(capture, "release_hash",side_effect=["b"*64, "c"*64]), \
                    patch.object(capture, "current_cards",return_value={item["idea"]:(1,1)}), \
                    patch.object(capture, "assignments",return_value=[item]), \
                    patch.object(capture, "offline",return_value=search.pack(expected)):
                with self.assertRaises(ValueError):
                    capture.capture(folder/"roster.json")
                self.assertFalse((folder/"roster.json").exists())

    def test_roster_tampering_and_authorization_refused(self):
        sel = dict(capture.policy(settings()), strategies=[{"number":1}])
        raw = dict(selection=sel, sha256=search.sha(search.pack(sel)), executionAuthorized=False, validatedOOS=False)
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)/"roster.json"
            search.save(path, raw)
            self.assertEqual(compare.load_roster(path), raw)
            for change in (dict(executionAuthorized=True), dict(validatedOOS=True), dict(sha256="d"*64)):
                search.save(path,dict(raw,**change))
                with self.assertRaises(ValueError):
                    compare.load_roster(path)

    def test_engine_change_and_wrong_warmup_pin_on_resume(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(search, "simulate",return_value={"ok":1}) as sim, \
                patch.object(search,"validate"):
            home = Path(temp)
            engine = home/"replay"
            for version in (b"old", b"old", b"new"):
                engine.write_bytes(version)
                search.replay(home, {}, "early", engines=home)
            self.assertEqual(sim.call_count, 2)
            long = home/"replay-long"
            long.write_bytes(b"one")
            original = dict(warmup=dict(extendedWarmup=42, warmupEngine="x"))
            case = compare.adapt(original, {"replay-long":search.sha(b"one")})
            self.assertEqual(original["warmup"]["warmupEngine"],"x")
            search.replay(home,case["warmup"], "late", engines=home)
            long.write_bytes(b"two")
            with self.assertRaises(ValueError):
                search.replay(home,case["warmup"], "late", engines=home)

    def test_locked_comparison_does_not_replace_running_status(self):
        import fcntl
        from worker import refresh_comparison
        with tempfile.TemporaryDirectory() as temp, patch.object(compare, "run") as run:
            home = Path(temp)
            search.save(home/"roster.json", {})
            search.save(home/"status.json", dict(state="running", started=1))
            before = (home/"status.json").read_bytes()
            with (home/"comparison.lock").open("a") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                refresh_comparison(home)
            self.assertEqual((home/"status.json").read_bytes(), before)
            run.assert_not_called()
            self.assertTrue(compare.refresh(home))
            run.assert_called_once()

    def test_background_failure_never_replaces_primary_or_last_good_result(self):
        import json
        from worker import refresh_comparison
        with tempfile.TemporaryDirectory() as temp, patch.object(compare,"refresh",side_effect=ValueError("missing")) as run:
            home = Path(temp)
            refresh_comparison(home)
            run.assert_not_called()
            search.save(home/"roster.json",{})
            search.save(home/"latest.json",dict(scope="previous"))
            refresh_comparison(home)
            self.assertEqual(json.loads((home/"status.json").read_bytes())["state"], "failed")
            self.assertEqual(json.loads((home/"latest.json").read_bytes()),dict(scope="previous"))

    def test_verified_receipt_budget_cannot_use_previous_daily_loss(self):
        cfg = capture.policy(settings())
        selection = dict(cfg,strategies=[dict(modes=dict(SBER="long"))],tickers=["SBER"])
        policy = dict(CapitalRub=1000000, CommissionBP=5, HalfSpreadBP=4, SlipBP=3, MaxEntries=0,
                      SessionFrom=600, EntryFrom=605, EntryUntil=1112, SessionUntil=1120, VolumeShare=.05,
                      dividendArchiveSHA256=search.DIVIDENDS, carryPositions=True, markResidual=True,
                      rankEntries=True, uncappedEntries=True, entryLimits=dict(capitalShare=.05, minimumRub=1000),
                      historySessions=30)
        rows = [dict(Period="early", From="a", Through="b", Delay=d, Sessions=2, Warmup=30,
                     ReplayBudget=search.replay_budget(selection)) for d in (2,5)]
        receipt = dict(ExecutionAuthorized=False, ValidatedOOS=False, Excluded=None,
                       SelectionSHA256=search.sha(search.pack(selection)), Tickers=["SBER"],
                       Pairs=1, Strategies=1, Policy=policy, Runs=rows)
        with tempfile.TemporaryDirectory() as temp, patch.object(search,"CAL",Path(temp)):
            search.save(Path(temp)/"early-130.json",dict(warmupDays=["x"]*30,days=["a","b"]))
            search.validate(receipt,selection,"early")
            rows[1]["ReplayBudget"]["DailyLossFraction"]=.001
            with self.assertRaisesRegex(ValueError, "risk budget"):
                search.validate(receipt,selection,"early")

    def test_reuse_only_complete_verified_offline_pairs_on_dashboard_rebuild(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(search, "validate") as validate:
            out = Path(temp)
            engines = out / "bin"
            engines.mkdir()
            (engines / "replay").write_bytes(b"offline build")
            binary = search.file_digest(engines / "replay")
            prior = dict(inputs={"days": "calendar"}, roster="roster", engines={"replay": binary},
                         release="old", executionAuthorized=False, validatedOOS=False)
            old = search.sha(search.pack(prior))
            folder = out / old
            report = dict(scope=prior)
            search.save(folder / "comparison.json", report)
            search.save(out / "latest.json", dict(scope=old, sha256=search.sha(search.pack(report))))
            selection = {"tickers": ["VKCO"]}
            key = search.sha(search.pack(selection))
            search.save(folder / (key + ".selection.json"), selection)
            record = dict(data={"ok": True}, sha256=search.sha(search.pack({"ok": True})), engineSHA256=binary)
            scope = dict(prior, release="new")
            early, late = [folder / (key + "." + p + ".json") for p in search.PERIODS]
            search.save(early, record)
            self.assertEqual(compare.seed_replays(out, scope, engines), 0)
            for bad in (dict(record, sha256="wrong"), dict(record, engineSHA256="wrong"),
                        dict(record, data={"edited": True})):
                search.save(late, bad)
                self.assertEqual(compare.seed_replays(out, scope, engines), 0)
            search.save(late, record)
            for change in (dict(inputs={}), dict(roster="other"), dict(engines={}), dict(executionAuthorized=True)):
                self.assertEqual(compare.seed_replays(out, dict(scope, **change), engines), 0)
            validate.side_effect = ValueError("invalid calendar or budget")
            self.assertEqual(compare.seed_replays(out, scope, engines), 0)
            validate.side_effect = None
            self.assertEqual(compare.seed_replays(out, scope, engines), 1)
            self.assertEqual(compare.seed_replays(out, scope, engines), 0)
            dest = out / search.sha(search.pack(scope))
            for path in (early, late):
                self.assertEqual(path.read_bytes(), (dest / path.name).read_bytes())
            self.assertFalse((dest / "comparison.json").exists())
