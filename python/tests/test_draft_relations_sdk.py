import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import DraftRelationReport, Engine, EngineError
from atomloom.async_engine import AsyncEngine

_FILES = ("contract.json","policy.json","roster.json","blind.json")
_EXACT = {
    "contract.json":"64f0828515e2edae5c0429fb2923c57e8ad200f970234e881f3fece71abad7b1",
    "policy.json":"47471284e50da2fdb246dda5acc3d64686d031484c8b62aef6c163be66e17ba3",
    "roster.json":"3497b16cfce8efc6536dedbae2b50dce6dbad251714e618bbf84bbb1a43f64a5",
    "blind.json":"6d3a62c8c3286eb60050fc9ab52aa0ef366d75eaf7a961af2da2d2f0a891eef9",
}
_PINS = dict(expect_policy="a"*64,expect_roster="b"*64,expect_blind="c"*64)


def _wire(complete=False):
    def row(n, outcome):
        return dict(candidate=n,passed=int(outcome=="pass"),mismatch=0,incomplete=int(outcome=="incomplete"),
                    results=[dict(pair=1,status=outcome)])
    candidates=[row(1,"pass"),row(2,"pass" if complete else "incomplete")]
    if complete:
        for i,row_ in enumerate(candidates):
            row_["native_calls"]=i*2
    return dict(schema=1,status="blind_relations",pairs=1,comparable=complete,candidates=candidates)


def _json(doc):
    return (json.dumps(doc,separators=(",",":"))+"\n").encode()


@unittest.skipUnless(os.name=="posix", "bounded synchronous local transport")
class DraftRelationsSDK(unittest.TestCase):
    def test_closed_synthetic_local_subprocess(self):
        with TemporaryDirectory() as work:
            root=Path(work)
            paths=[root/name for name in _FILES]
            argv=["audit-draft-relations",str(paths[0]),str(paths[1]),_PINS["expect_policy"],
                  str(paths[2]),_PINS["expect_roster"],str(paths[3]),_PINS["expect_blind"]]
            exe,out,err,code,marker=(root/name for name in ("fake","stdout","stderr","exit","spawned"))
            exe.write_text("#!"+sys.executable+"\nimport os,sys\nfrom pathlib import Path\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {argv!r}\n"
                f"os.write(1,Path({str(out)!r}).read_bytes())\nos.write(2,Path({str(err)!r}).read_bytes())\n"
                f"sys.exit(int(Path({str(code)!r}).read_bytes()))\n",encoding="utf-8")
            exe.chmod(0o700)
            for client,async_mode in ((Engine(exe),False),(AsyncEngine(exe,parallelism=1),True)):
                def call(argv_=paths, **options):
                    result=client.audit_draft_relations(*argv_,**{**_PINS,**options})
                    return asyncio.run(result) if async_mode else result
                marker.unlink(missing_ok=True)
                err.write_bytes(b"");code.write_bytes(b"0")
                for p,options in [(paths,{"expect_blind":"C"*64}),([*paths[:3],"-"],{})]:
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                        call(p,**options)
                    self.assertFalse(marker.exists())
                out.write_bytes(_json(_wire()))
                got=call()
                self.assertIsInstance(got,DraftRelationReport)
                self.assertEqual([r.native_calls for r in got.candidates],[None,None])
                with self.assertRaises(FrozenInstanceError):
                    got.candidates[0].results[0].status="mismatch"
                out.write_bytes(_json(_wire(True)))
                self.assertEqual([r.native_calls for r in call().candidates],[0,2])
                with_counter=_wire();with_counter["candidates"][0]["native_calls"]=1
                wrong_count=_wire();wrong_count["candidates"][1]["incomplete"]=False
                wrong_order=_wire();wrong_order["candidates"][0]["results"][0]["pair"]=2
                label=_wire();label["candidates"][0]["results"][0]["secret"]="private"
                over=_wire(True);over["candidates"][0]["native_calls"]=257
                for raw in (_json(with_counter),_json(wrong_count),_json(wrong_order),_json(label),_json(over),
                            _json(_wire())[:-1],_json(_wire()).replace(b'"schema":1',b'"schema":1,"schema":1'),
                            _json(_wire(True)).replace(b'"comparable":true',b'"comparable":1')):
                    out.write_bytes(raw)
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                        call()
                out.write_bytes(b"x"*((16<<10)+1))
                with self.assertRaisesRegex(EngineError,"^AtomLoom: output_limit$"):
                    call()
                out.write_bytes(_json(_wire()))
                err.write_bytes(b'{"code":"conflict","message":"private"}\n');code.write_bytes(b"1")
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    call()

    @unittest.skipUnless(os.getenv("ATOMLOOM_RELATIONS_TEST_BIN") and os.getenv("ATOMLOOM_RELATIONS_TEST_FIXTURE"),
                         "requires compatible stock CLI and independent synthetic fixture")
    def test_actual_independent_audit_and_incomplete_counter_rule(self):
        binary=Path(os.environ["ATOMLOOM_RELATIONS_TEST_BIN"]).resolve()
        kit=Path(os.environ["ATOMLOOM_RELATIONS_TEST_FIXTURE"]).resolve()
        files=[kit/name for name in _FILES]
        for item in files:
            self.assertEqual(sha256(item.read_bytes()).hexdigest(),_EXACT[item.name])
        args=dict(expect_policy=_EXACT["policy.json"],expect_roster=_EXACT["roster.json"],expect_blind=_EXACT["blind.json"])
        engine, async_engine=Engine(binary),AsyncEngine(binary)
        report=engine.audit_draft_relations(*files,**args)
        self.assertEqual(report,asyncio.run(async_engine.audit_draft_relations(*files,**args)))
        self.assertFalse(report.comparable)
        self.assertEqual(report.pairs,8)
        self.assertEqual([(r.passed,r.mismatch,r.incomplete) for r in report.candidates],
                         [(7,0,1),(6,1,1),(6,2,0),(6,2,0)])
        self.assertTrue(all(r.native_calls is None for r in report.candidates))
        self.assertEqual([p.status for p in report.candidates[0].results],["pass"]*7+["incomplete"])
        for key in args:
            with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                engine.audit_draft_relations(*files,**{**args,key:"0"*64})
        with TemporaryDirectory() as work:
            # Counter witness only: derivative of the same blinded fixture, not new evidence.
            complete=Path(work)/"complete.json"
            raw=_json(json.loads(files[3].read_bytes())[:7])
            complete.write_bytes(raw)
            observed=asyncio.run(async_engine.audit_draft_relations(
                *files[:3],complete,**{**args,"expect_blind":sha256(raw).hexdigest()}))
            self.assertEqual(observed.pairs,7)
            self.assertTrue(observed.comparable)
            self.assertEqual([r.native_calls for r in observed.candidates],[28,28,0,42])


if __name__=="__main__":
    unittest.main()
