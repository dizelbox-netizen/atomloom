"""Mock hostile transport tests plus opt-in installed SDK/native command proof."""
import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch, AsyncMock

from atomloom import AsyncEngine, Engine, EngineError, LiteralCandidateReport

def digest(raw):
    return sha256(raw).hexdigest()

def wire(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()

def goal(profile):
    return dict(schema=1, **({"input":"int64","max_depth":2} if profile=="chain" else
        {"inputs":{"a":"int64","b":"int64"},"max_calls":2}),
        output="int64", allow=["integer.add@1.0.0"],
        literals=[{"kind":"int64","value":9223372036854775807}],
        max_states=10,max_candidates=2)

def result(profile, pin):
    ref=lambda s:dict(ref=s)
    val={"value":9223372036854775807}
    op="integer.add@1.0.0";inputs={"value":"int64"} if profile=="chain" else {"a":"int64","b":"int64"}
    steps=([dict(id="step1",use=op,**{"with":{"a":ref("inputs.value"),"b":val}})] if profile=="chain" else
        [dict(id="step1",use=op,**{"with":{"a":ref("inputs.a"),"b":val}}),
         dict(id="step2",use=op,**{"with":{"a":ref("steps.step1"),"b":ref("inputs.b")}})])
    f=json.dumps(dict(schema=1,name="literal_"+profile,inputs=inputs,steps=steps,outputs={"result":ref("steps.step"+str(len(steps)))}),separators=(",",":"))
    return dict(schema=1,goal_sha256=pin,report=dict(schema=1,catalog_sha256="a"*64,search_states=3,
        candidates=[dict(id="candidate1",formula_sha256=digest(f.encode()),plan_sha256="b"*64,formula_json=f,operations=[op]*len(steps))]))

class LiteralCandidatesSDK(unittest.TestCase):
    def test_sync_async_closed_receipt_and_exact_bytes(self):
        for profile in ("chain","expression"):
            with TemporaryDirectory() as td:
                p=Path(td)/"goal.json";p.write_bytes(wire(goal(profile)));pin=digest(p.read_bytes())
                d=result(profile,pin);raw=wire(d)
                for mode in ("sync","async"):
                    if mode=="sync":
                        with patch("atomloom._bounded_cli.read_process",return_value=raw) as proc:
                            got=getattr(Engine("fixture"),f"literal_{profile}_candidates")(p,expect_goal=pin,expect_catalog="a"*64)
                            self.assertEqual(proc.call_args.args[1],[f"literal-{profile}-candidates",str(p),"--expect-goal",pin])
                            self.assertEqual(proc.call_args.kwargs["stdout_limit"],65536)
                    else:
                        with patch.object(AsyncEngine,"_exchange",new_callable=AsyncMock,return_value=(0,raw,b"")) as proc:
                            got=asyncio.run(getattr(AsyncEngine("fixture"),f"literal_{profile}_candidates")(p,expect_goal=pin,expect_catalog="a"*64))
                            self.assertEqual(proc.call_args.args[0],[f"literal-{profile}-candidates",str(p),"--expect-goal",pin])
                    self.assertIsInstance(got,LiteralCandidateReport)
                    self.assertEqual(got.candidates[0].formula_json,d["report"]["candidates"][0]["formula_json"].encode())
                    self.assertIn(b"9223372036854775807",got.candidates[0].formula_json)
                    self.assertEqual(got.candidates[0].plan_sha256,"b"*64)
                    with self.assertRaises(FrozenInstanceError):
                        got.search_states=1

    def test_malformed_replies_and_invalid_goal(self):
        with TemporaryDirectory() as td:
            p=Path(td)/"goal.json";p.write_bytes(wire(goal("chain")));pin=digest(p.read_bytes())
            for edit in (
                lambda d:d.update(extra=1),
                lambda d:d.update(goal_sha256="0"*64),
                lambda d:d["report"].update(search_states=True),
                lambda d:d["report"].update(search_states=11),
                lambda d:d["report"].update(catalog_sha256="c"*64),
                lambda d:d["report"]["candidates"][0].update(formula_sha256="0"*64),
                lambda d:d["report"]["candidates"][0].update(plan_sha256="x"*64),
                lambda d:d["report"]["candidates"][0].update(operations=["integer.subtract@1.0.0"]),
                lambda d:d["report"]["candidates"][0].update(id="candidate2"),
                lambda d:d["report"]["candidates"].extend(d["report"]["candidates"]*2),
            ):
                d=result("chain",pin);edit(d)
                with patch("atomloom._bounded_cli.read_process",return_value=wire(d)):
                    with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                        Engine("fixture").literal_chain_candidates(p,expect_goal=pin,expect_catalog="a"*64)
            d=result("chain",pin);c=d["report"]["candidates"][0];f=json.loads(c["formula_json"])
            f["steps"][0]["with"]["b"]["value"]=0;c["formula_json"]=json.dumps(f);c["formula_sha256"]=digest(c["formula_json"].encode())
            for raw in (wire(d), b'{"schema":1,"schema":1}\n', b"x"*65537):
                with patch.object(AsyncEngine,"_exchange",new_callable=AsyncMock,return_value=(0,raw,b"")):
                    with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                        asyncio.run(AsyncEngine("fixture").literal_chain_candidates(p,expect_goal=pin))
            with patch("atomloom._bounded_cli.read_process") as proc:
                with self.assertRaisesRegex(EngineError,"conflict"):
                    Engine("fixture").literal_chain_candidates(p,expect_goal="0"*64)
                proc.assert_not_called()

    def test_native_installed_fixture(self):
        binary=os.getenv("ATOMLOOM_LITERAL_TEST_BIN")
        directory=os.getenv("ATOMLOOM_LITERAL_TEST_EXAMPLES")
        expected_sha=os.getenv("ATOMLOOM_LITERAL_TEST_BIN_SHA")
        if not binary or not directory or not expected_sha:
            self.skipTest("provide exact stock CLI, digest and examples directory")
        self.assertEqual(digest(Path(binary).read_bytes()),expected_sha)
        for profile,count in (("chain",4),("expression",8)):
            p=Path(directory)/f"literal-{profile}-lab"/"goal.json";pin=digest(p.read_bytes())
            cli=lambda *a:subprocess.check_output([binary,*map(str,a)],timeout=20)
            raw=json.loads(cli(f"literal-{profile}-candidates",p,"--expect-goal",pin))
            expected=raw["report"]["catalog_sha256"]
            method=f"literal_{profile}_candidates"
            a=getattr(Engine(binary),method)(p,expect_goal=pin,expect_catalog=expected)
            b=asyncio.run(getattr(AsyncEngine(binary),method)(p,expect_goal=pin,expect_catalog=expected))
            self.assertEqual(a,b);self.assertEqual(len(a.candidates),count)
            with TemporaryDirectory() as td:
                for c,r in zip(a.candidates,raw["report"]["candidates"]):
                    self.assertEqual(c.formula_json,r["formula_json"].encode())
                    self.assertEqual(digest(c.formula_json),c.formula_sha256)
                    f=Path(td)/f"{c.id}.json";f.write_bytes(c.formula_json)
                    self.assertEqual(json.loads(cli("contract",f))["plan_hash"],c.plan_sha256)
            with self.assertRaisesRegex(EngineError,"conflict"):
                getattr(Engine(binary),method)(p,expect_goal="0"*64)

if __name__=="__main__":
    unittest.main()
