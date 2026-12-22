import asyncio
from dataclasses import asdict, replace
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, EngineError
from atomloom.reviewed_catalog import (
    CandidateRejection, ReviewedCandidate, ReviewedFormula, ReviewedSelection, TypedGoal,
    inspect_reviewed_candidates, prepare_reviewed_workspace, select_reviewed,
)

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN = "a" * 64
GOAL = TypedGoal("inspect", {"rows": "records"}, {"result": "records"})
FORMULA = b'{"schema":1,"name":"fixture","inputs":{"rows":"records"},"steps":[],"outputs":{"result":{"ref":"inputs.rows"}}}'


def entry(id="candidate", raw=FORMULA, plan=PLAN, inputs=None, outputs=None):
    return ReviewedFormula(
        id, "inspect", inputs if inputs is not None else {"rows": "records"},
        outputs if outputs is not None else {"result": "records"},
        raw, sha256(raw).hexdigest(), plan,
    )


class NeverExecute:
    def __init__(self, failure=None):
        self.calls = []
        self.failure = failure

    async def validate(self, formula, inputs):
        self.calls.append("validate")
        if self.failure:
            raise self.failure
        return {"valid": True, "inputs_checked": True, "plan_hash": PLAN}

    async def explain(self, formula):
        self.calls.append("explain")
        return {"hash": PLAN, "outputs": {"result": "records"}}

    async def run(self, *args, **kwargs):
        raise AssertionError("selector must not run a formula")


class ReviewedCatalogTests(unittest.IsolatedAsyncioTestCase):
    async def test_zero_and_ambiguous_and_local_rejection(self):
        spy = NeverExecute()
        request = {"rows": [{"n": (1 << 63) - 1}]}
        unmatched = replace(entry(), intent="different_intent")
        self.assertEqual(await select_reviewed(spy, [unmatched], GOAL, request),
                         ReviewedSelection("no_match", None, None, ()))
        self.assertEqual(spy.calls, [])
        ambiguous = await select_reviewed(spy, [entry("two"), entry("one")], GOAL, request)
        self.assertEqual(ambiguous, ReviewedSelection("ambiguous", None, None, ()))
        self.assertEqual(spy.calls, ["validate", "explain", "validate", "explain"])
        stale = NeverExecute(EngineError("invalid_version", node="private"))
        self.assertEqual(await select_reviewed(stale, [entry()], GOAL, request),
                         ReviewedSelection("no_match", None, None,
                                           (CandidateRejection("candidate", "invalid_version"),)))
        self.assertEqual(stale.calls, ["validate"])
        drift = NeverExecute()
        self.assertEqual(await select_reviewed(drift, [entry(plan="f" * 64)], GOAL, request),
                         ReviewedSelection("no_match", None, None,
                                           (CandidateRejection("candidate", "plan_drift"),)))
        self.assertEqual(drift.calls, ["validate"])

    async def test_not_a_match_cannot_hide_bad_catalog_or_infrastructure(self):
        request = {"rows": []}
        bad_sha = replace(entry(), source_sha256="0" * 64)
        bad_doc = entry(raw=FORMULA.replace(b'"schema":1', b'"schema":1,"schema":1'))
        wrong_ports = entry(raw=FORMULA, inputs={"different": "records"})
        for group, code in (([bad_sha], "invalid_catalog"), ([bad_doc], "invalid_catalog"),
                            ([wrong_ports], "invalid_catalog"), ([entry(), entry()], "invalid_catalog"),
                            ([entry(str(i)) for i in range(17)], "limit"),
                            ([entry(f"candidate{i}") for i in range(5)], "limit")):
            with self.subTest(code=code), self.assertRaises(EngineError) as caught:
                await select_reviewed(NeverExecute(), group, GOAL, request)
            self.assertEqual(caught.exception.code, code)
        spy = NeverExecute(EngineError("deadline", stage="private-stage", node="private-node"))
        with self.assertRaises(EngineError) as caught:
            await select_reviewed(spy, [entry()], GOAL, request)
        self.assertEqual(caught.exception.code, "deadline")
        self.assertEqual(caught.exception.stage, "")
        self.assertEqual(caught.exception.node, "")

    async def test_invalid_and_bounded_input_is_never_sent(self):
        loop = []
        loop.append(loop)
        for rows, code in (
            ([{"n": 1 << 63}], "invalid_input"),
            ([{"n": 1.0}], "invalid_input"),
            ([{5: "would coerce key"}], "invalid_input"),
            ([{"text": "x" * (256 << 10)}], "limit"),
            ([{"cycle": loop}], "limit"),
        ):
            spy = NeverExecute()
            with self.subTest(code=code), self.assertRaises(EngineError) as caught:
                await select_reviewed(spy, [entry()], GOAL, {"rows": rows})
            self.assertEqual(caught.exception.code, code)
            self.assertEqual(spy.calls, [])

    async def test_input_catalog_and_formula_bound_before_await(self):
        request = {"rows": [{"n": -(1 << 63)}]}
        inputs = {"rows": "records"}
        outputs = {"result": "records"}
        goal = TypedGoal("inspect", inputs, outputs)
        formulas = [entry("first", inputs=inputs, outputs=outputs),
                    entry("second", inputs=inputs, outputs=outputs)]
        calls = []

        class MutatingEngine(NeverExecute):
            async def validate(self, formula, snapshot):
                calls.append("validate")
                self_outer.assertEqual(snapshot["rows"][0]["n"], -(1 << 63))
                self_outer.assertEqual(formula["name"], "fixture")
                await asyncio.sleep(0)
                request["rows"][0]["n"] = 17
                inputs.clear()
                outputs.clear()
                formulas.clear()
                snapshot["rows"][0]["n"] = 18
                formula["name"] = "mutated"
                return {"valid": True, "inputs_checked": True, "plan_hash": PLAN}

            async def explain(self, formula):
                calls.append("explain")
                self_outer.assertEqual(formula["name"], "fixture")
                return {"hash": PLAN, "outputs": {"result": "records"}}

        self_outer = self
        got = await select_reviewed(MutatingEngine(), formulas, goal, request)
        self.assertEqual(got, ReviewedSelection("ambiguous", None, None, ()))
        self.assertEqual(calls, ["validate", "explain", "validate", "explain"])

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_real_pure_cli_selects_exact_review_candidate_without_run(self):
        class Guarded(AsyncEngine):
            def __init__(self):
                super().__init__(BINARY)
                self.operations = []

            async def _call(self, op, payload):
                self.operations.append(op)
                if op not in ("validate", "explain"):
                    raise AssertionError("preview selector executed an unapproved wire operation")
                return await super()._call(op, payload)

        fixture = ROOT / "examples" / "evaluated-worker-handoff"
        raw = (ROOT / "examples" / "new-open-items" / "flow.loom.json").read_bytes()
        oracle_review = json.loads((fixture / "native-review.json").read_bytes())
        self.assertEqual(sha256(raw).hexdigest(), oracle_review["candidate_sha256"])
        exact = oracle_review["plan_sha256"]
        bad = raw.replace(b"records.count@1.0.0", b"records.count@999.0.0")
        self.assertNotEqual(raw, bad)
        fields = {"before": "records", "now": "records"}
        outputs = {"items": "records", "count": "int64"}
        requested = json.loads((fixture / "job.json").read_bytes())["input"]
        self.assertEqual(requested["now"][0]["source_revision"], (1 << 63) - 1)
        engine = Guarded()
        got = await select_reviewed(engine, [
            ReviewedFormula("a-stale", "new-open-items", fields, outputs, bad, sha256(bad).hexdigest(), exact),
            ReviewedFormula("b-reviewed", "new-open-items", fields, outputs, raw, sha256(raw).hexdigest(), exact),
        ], TypedGoal("new-open-items", fields, outputs), requested)
        self.assertEqual(got, ReviewedSelection("review_candidate", "b-reviewed", exact,
                                                (CandidateRejection("a-stale", "invalid_version"),)))
        self.assertEqual(engine.operations, ["validate", "validate", "explain"])
        wire = json.dumps(asdict(got))
        self.assertNotIn("9223372036854775807", wire)
        self.assertNotIn("source_revision", wire)
        self.assertNotIn("records.count", wire)

    async def test_shortlist_contains_only_verified_metadata(self):
        spy = NeverExecute()
        known = [entry("z"), entry("stale", plan="b"*64), entry("a")]
        report = await inspect_reviewed_candidates(spy, known, GOAL, {"rows":[{"private":"hidden"}]})
        self.assertEqual(report.candidates, (ReviewedCandidate("a",PLAN), ReviewedCandidate("z",PLAN)))
        self.assertEqual(report.rejections, (CandidateRejection("stale","plan_drift"),))
        self.assertNotIn("hidden", json.dumps(asdict(report)))
        self.assertNotIn("steps", json.dumps(asdict(report)))

    async def test_workspace_rejects_unknown_wrong_and_malformed_before_export(self):
        class WorkspaceSpy(NeverExecute):
            async def check_workspace(self, path, *, expect_workspace):
                self.calls.append(path)
                self.asserted = sha256(path.read_bytes()).hexdigest() == expect_workspace
                return {"plan_hash": PLAN, "unexpected": "private"}

        engine = WorkspaceSpy()
        for choice, expected in ((ReviewedCandidate("unknown", PLAN), "invalid_input"),
                                 (ReviewedCandidate("candidate", "b" * 64), "conflict")):
            with self.assertRaises(EngineError) as caught:
                await prepare_reviewed_workspace(engine, [entry()], GOAL, {"rows": []}, choice=choice)
            self.assertEqual(caught.exception.code, expected)
        self.assertEqual(engine.calls, [])
        with self.assertRaises(EngineError) as caught:
            await prepare_reviewed_workspace(engine, [entry()], GOAL, {"rows": []},
                                             choice=ReviewedCandidate("candidate", PLAN))
        self.assertEqual(caught.exception.code, "invalid_engine_response")
        self.assertTrue(engine.asserted)
        self.assertFalse(engine.calls[0].exists())

    @unittest.skipUnless(BINARY, "native stock binary required")
    async def test_native_threshold_shortlist_then_explicit_split(self):
        class CompileOnly(AsyncEngine):
            async def _call(self, op, payload):
                if op not in ("validate", "explain"):
                    raise AssertionError("unexpected execution")
                return await super()._call(op,payload)

        engine = CompileOnly(BINARY)
        contracts = {"inputs":{"samples":"array"}, "outputs":{"counts":"object"}}
        base = {"schema":1,"name":"threshold","inputs":contracts["inputs"],
                "outputs":{"counts":{"ref":"steps.count"}}}
        choices = []
        for threshold in (5, 7):
            formula = {**base, "steps":[{"id":"count","use":"metrics.threshold_count@1.0.0",
                        "with":{"samples":{"ref":"inputs.samples"},"threshold":{"value":threshold}}}]}
            raw = json.dumps(formula).encode()
            pin = (await engine.explain(formula))["hash"]
            choices.append(ReviewedFormula(f"limit{threshold}", "quality-threshold", **contracts,
                            formula_json=raw,source_sha256=sha256(raw).hexdigest(),plan_sha256=pin))
        known = [choices[1], replace(choices[0],id="stale",plan_sha256="0"*64), choices[0]]
        goal = TypedGoal("quality-threshold", **contracts)
        report = await inspect_reviewed_candidates(engine,known,goal,{"samples":[0,(1<<63)-1]})
        self.assertEqual(report.candidates,tuple(ReviewedCandidate(x.id,x.plan_sha256) for x in choices))
        self.assertEqual(report.rejections,(CandidateRejection("stale","plan_drift"),))
        self.assertEqual((await select_reviewed(engine,known,goal,{"samples":[0]})).status,"ambiguous")

        class WorkspaceOnly(AsyncEngine):
            async def _local_command(self, args, **kwargs):
                if args[0] != "check-workspace":
                    raise AssertionError("workspace preparation attempted execution")
                return await super()._local_command(args, **kwargs)

        studio = WorkspaceOnly(BINARY)
        choice = report.candidates[1]
        sample = {"samples": [6, 7, (1 << 63)-1]}
        workspace = await prepare_reviewed_workspace(studio, known, goal, sample, choice=choice)
        self.assertEqual((workspace.formula_id, workspace.plan_sha256), (choice.formula_id, choice.plan_sha256))
        self.assertEqual(workspace.workspace_sha256, sha256(workspace.workspace_json).hexdigest())
        self.assertEqual(json.loads(workspace.workspace_json), {
            "format": "atomloom.studio.workspace", "version": 1,
            "formula": choices[1].formula_json.decode(), "inputs": json.dumps(sample, separators=(",", ":")),
        })
        with self.assertRaises(EngineError) as caught:
            await prepare_reviewed_workspace(studio, known, goal, sample,
                                             choice=ReviewedCandidate("stale", "0"*64))
        self.assertEqual(caught.exception.code, "conflict")

        # Explicit caller choice and evaluation; no shortlist API executes anything.
        incumbent,candidate=choices
        with TemporaryDirectory() as tmp:
            folder=Path(tmp)
            workspace_file = folder / "review.json"
            workspace_file.write_bytes(workspace.workspace_json)
            explicit = await AsyncEngine(BINARY).run_workspace(
                workspace_file, expect_plan=workspace.plan_sha256,
                expect_workspace=workspace.workspace_sha256,
            )
            self.assertEqual(explicit, {"counts": {"good": 2, "total": 3}})
            c,old,new,known_cases,fresh=(folder / n for n in ("c.json","old.json","new.json","known.json","fresh.json"))
            c.write_text(json.dumps({"description":"published local thresholds",**contracts,
                                    "allow":["metrics.threshold_count@1.0.0"]}))
            old.write_bytes(incumbent.formula_json)
            new.write_bytes(candidate.formula_json)
            for file,case_id,family,values,count in (
                (known_cases,"historical","known",[6,7,8],2),
                (fresh,"unseen","fresh",[7,(1<<63)-1],1),
            ):
                file.write_text(json.dumps([{"case_id":case_id,"family":family,"input":{"samples":values},
                                            "expected":{"counts":{"good":count,"total":len(values)}}}]))
            run=subprocess.run([BINARY,"compare-drafts-split",c,old,new,known_cases,fresh,
                                "--expect-incumbent",incumbent.plan_sha256],capture_output=True,check=True,timeout=15)
            verified=json.loads(run.stdout)
            self.assertEqual(verified["status"],"draft_split_comparison")
            self.assertEqual(verified["regression"]["improvements"],1)
            self.assertEqual(verified["fresh"]["improvements"],1)

    @unittest.skipUnless(os.getenv("ATOMLOOM_TEST_CUSTOM_BINARY"), "custom native engine required")
    async def test_custom_native_effect_rejection(self):
        engine = AsyncEngine(os.environ["ATOMLOOM_TEST_CUSTOM_BINARY"])
        goal = TypedGoal("inspection",{"n":"int64"},{"result":"int64"})
        pure = {"schema":1,"name":"demo","inputs":goal.inputs,
                "steps":[{"id":"mirror","use":"custom.mirror@1.0.0","with":{"n":{"ref":"inputs.n"}}}],
                "outputs":{"result":{"ref":"steps.mirror"}}}
        pin = (await engine.explain(pure))["hash"]
        raw = json.dumps(pure).encode()
        effect = raw.replace(b"custom.mirror",b"custom.read_fixture")
        candidates=[ReviewedFormula(name,goal.intent,goal.inputs,goal.outputs,doc,sha256(doc).hexdigest(),pin)
                    for name,doc in (("pure",raw),("read",effect))]
        report=await inspect_reviewed_candidates(engine,candidates,goal,{"n":-(1<<63)})
        self.assertEqual(report.candidates,(ReviewedCandidate("pure",pin),))
        self.assertEqual(report.rejections,(CandidateRejection("read","policy_denied"),))
