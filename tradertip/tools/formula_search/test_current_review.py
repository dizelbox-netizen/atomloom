import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import compare
import worker
from rebound import variants
from search import pack, save, sha


class CurrentReviewTest(unittest.TestCase):
    def setUp(self):
        root = TemporaryDirectory()
        self.addCleanup(root.cleanup)
        self.dir = Path(root.name)
        self.out = self.dir / "comparison"
        save(self.out/"roster.json", {})
        save(self.dir/"background.json", dict(state="waiting", plan="old"))
        save(self.out/"review-status.json", dict(sourcePlan="old", pending=4))

    def order(self, success=True):
        log = []
        with patch.object(worker, "STATE", self.dir), \
             patch.object(worker, "run", side_effect=lambda b,w: log.append(("primary",b,w))), \
             patch.object(worker, "refresh_comparison", side_effect=lambda p,b,w: log.append(("current",b,w)) or success):
            worker.process_batch(2,3)
        return log

    def test_prioritizes_current_budget_without_running_two_workers_twice(self):
        self.assertEqual(self.order(), [("current",2,2), ("primary",2,3)])

    def test_new_plan_and_invalid_state_require_rebuild(self):
        for prior in (dict(state="waiting",plan="new"),dict(state="failed",plan="old"),{}):
            save(self.dir/"background.json",prior)
            self.assertEqual(self.order(), [("primary",2,3), ("current",2,2)])

    def test_new_published_variants_do_not_postpone_current_budget(self):
        scope, catalog = {"schema": 2}, {"rows": []}
        doc = dict(scope=scope, catalog=sha(pack(catalog)), cases={"new": {}})
        plan = sha(pack(doc))
        folder = self.dir/sha(pack(scope))
        save(self.dir/"catalog.json", catalog)
        save(self.dir/"background.json", dict(state="waiting", plan=plan, scope=folder.name))
        save(folder/(plan+".plan.json"), doc)
        self.assertFalse(worker.review_first(self.dir))
        save(folder/(plan+".ranking.json"), dict(plan=plan))
        for pending in (0, 4):
            save(self.out/"review-status.json", dict(sourcePlan="old", pending=pending))
            self.assertEqual(self.order(), [("current",2,2), ("primary",2,3)])
        save(self.dir/"catalog.json", {"rows": ["changed"]})
        self.assertFalse(worker.review_first(self.dir))
        save(self.dir/"catalog.json", catalog)
        save(folder/(plan+".plan.json"), dict(doc, cases={}))
        self.assertFalse(worker.review_first(self.dir))

    def test_failed_comparison_can_retry_after_refresh(self):
        self.assertEqual(self.order(False), [("current",2,2), ("primary",2,3), ("current",2,2)])

    def test_portfolio_failure_stops_progress_without_erasing_previous_result(self):
        save(self.out/"latest.json",{"previous":1})
        scope = "a"*64
        def fail(*args):
            save(self.out/"review-status.json",dict(state="running", stage="portfolio", scope=scope,
                                                    started=compare.time.time(),done=614,period="late"))
            raise RuntimeError("comparison failure")
        with patch.object(compare, "run", side_effect=fail), self.assertRaises(RuntimeError):
            compare.refresh(self.out)
        for p in [self.out,self.out/scope]:
            status = json.loads((p/"review-status.json").read_bytes())
            self.assertEqual((status["done"],status["state"],status["period"]), (614,"failed","late"))
        self.assertEqual((self.out/"latest.json").read_bytes(),pack({"previous":1}))

    def test_prior_failure_never_changes_a_published_review(self):
        path = self.out/"review-status.json"
        save(path,dict(state="complete", started=1, scope="a"*64, done=2))
        old = path.read_bytes()
        with patch.object(compare,"run",side_effect=RuntimeError()), self.assertRaises(RuntimeError):
            compare.refresh(self.out)
        self.assertEqual(path.read_bytes(),old)

    def test_rebound_does_not_modify_exit_or_reuse_parent_identity(self):
        base = dict(number=5762,idea="original",version="v2",modes={"A":"long","B":"long"},
                    rules=dict(universeFormula='bars(5,"A","B")', exitFormula="position.age_seconds >= 3600",
                               entryFormula="bars.low <= bars.open * 0.9775 and bars.close < bars.open * 0.98"))
        original = pack(base)
        home = dict(variants(base, ["A"]))
        remote = dict(variants(base, ["C","D"], True))
        self.assertEqual(pack(base),original)
        self.assertEqual(home["original"]["rules"],base["rules"])
        self.assertEqual(home["original"]["modes"],{"A":"long"})
        self.assertIn("lag(bars.low, 1)",home["recovery"]["rules"]["entryFormula"])
        self.assertIn("clock.minute_msk",home["recovery"]["rules"]["entryFormula"])
        for group in [home, remote]:
            for row in group.values():
                self.assertEqual(row["rules"]["exitFormula"],base["rules"]["exitFormula"])
                if row["number"] != 5762:
                    self.assertNotIn("idea",row)
                    self.assertEqual(row["parentVersion"],"v2")
        self.assertEqual(len({r["number"] for s in [home,remote] for r in s.values()}),6)
        with self.assertRaises(ValueError):
            list(variants(base,["C"]))


if __name__ == "__main__":
    unittest.main()
