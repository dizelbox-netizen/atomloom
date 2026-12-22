"""Cross-check the guard-repair demonstration in a separate, stock CLI."""
import asyncio
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from atomloom import AsyncEngine, Engine, EngineError


ROOT = Path(__file__).resolve().parents[2]
DATA = ROOT / "examples" / "guard-repair"
BINARY = os.environ.get("ATOMLOOM_TEST_BINARY")
DEMO = os.environ.get("ATOMLOOM_TEST_GUARD_REPAIR")


@unittest.skipUnless(BINARY and DEMO, "build the stock CLI and the guard-repair example")
class GuardRepairIntegration(unittest.TestCase):
    def test_frozen_document_on_independent_cases(self):
        sync = Engine(BINARY)
        asynchronous = AsyncEngine(BINARY)
        original = json.loads((DATA / "broken.loom.json").read_bytes())
        contract = {
            "description": "Check stock routing with the original operation allowlist",
            "inputs": original["inputs"],
            "outputs": {"result": "object"},
            "allow": sorted({s["use"] for s in original["steps"]}),
        }

        async def verify(folder):
            contract_path = folder / "contract.json"
            formula_path = folder / "candidate.loom.json"
            cases_path = folder / "replay.json"
            contract_path.write_text(json.dumps(contract))
            frozen_plan = None
            for args, filename, failures in (([], "holdout.json", []), (["shift"], "shift.json", [1])):
                experiment = json.loads(subprocess.check_output(
                    [DEMO, *args], cwd=ROOT, timeout=30, stdin=subprocess.DEVNULL,
                ))
                search = experiment["search"]
                verdict = experiment["verification"]
                self.assertEqual(search["status"], "review_only")
                self.assertEqual(verdict["status"], "not_passed" if failures else "passed")
                self.assertEqual("receipt" in verdict, not failures)
                self.assertEqual(verdict["counterexamples"], failures)
                plan = search["winner"]["plan_sha256"]
                self.assertEqual(plan, verdict["candidate"]["plan_sha256"])
                if frozen_plan is None:
                    frozen_plan = plan
                    formula_path.write_text(json.dumps(search["document"]))
                else:
                    self.assertEqual(plan, frozen_plan)
                    self.assertEqual(json.loads(formula_path.read_bytes()), search["document"])

                raw = (DATA / filename).read_bytes()
                self.assertEqual(hashlib.sha256(raw).hexdigest(), verdict["candidate"]["suite_sha256"])
                rows = json.loads(raw)["cases"]
                cases = [{"case_id": r["case_id"], "input": r["input"], "expected": {"result": r["expected"]}}
                         for r in rows]
                cases_path.write_text(json.dumps(cases))
                pins = dict(expect_plan=frozen_plan, expect_cases=hashlib.sha256(cases_path.read_bytes()).hexdigest())
                files = (contract_path, formula_path, cases_path)
                scored = sync.replay_formula(*files, **pins)
                self.assertEqual(scored, await asynchronous.replay_formula(*files, **pins))
                self.assertEqual(scored.correct, len(rows) - len(failures))
                self.assertEqual(scored.rejected, 0)
                self.assertEqual([r.case_index for r in scored.cases if r.outcome == "wrong"], failures)
                actual = [sync.run(formula_path, case["input"]) for case in cases]
                self.assertEqual([i for i, case in enumerate(cases) if actual[i] != case["expected"]], failures)
                if failures:
                    self.assertEqual(actual[1]["result"], {"queue": "picking", "decision": "reserve"})
                    self.assertTrue(rows[1]["must_review"])

            # A different document with the same ports cannot replace the winner.
            formula_path.write_text(json.dumps(original))
            with self.assertRaisesRegex(EngineError, "conflict"):
                sync.replay_formula(*files, **pins)

        with tempfile.TemporaryDirectory() as tmp:
            asyncio.run(verify(Path(tmp)))
