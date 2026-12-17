import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import engine_order as order
from search import save, pack, sha


class EngineOrderTest(unittest.TestCase):
    def setUp(self):
        tmp=TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home=Path(tmp.name)
        self.dst=self.home/"engine-order"
        self.report=dict(sourcePlan="rank")
        self.source=sha(pack(self.report))
        self.scope=dict(engines={"replay":"digest"},release="r",inputs={},executionAuthorized=False,validatedOOS=False)
        self.proof=dict(self.scope,exactControls=20,matchedDecision=True)
        self.value=dict(scope=dict(self.scope,tieBreak="revision"),source=self.source,sourceVerified=42,
                        dataKind="PREVIOUSLY_VIEWED_HISTORY",executionAuthorized=False,validatedOOS=False,
                        portfolios={"active":dict(pairs=3,flags=["loss"],metrics={"late5":{"NetRub":"-10"}})})
        save(self.home/"latest.json",dict(sha256=self.source))
        save(self.dst/"calibration.json",self.proof)

    def summary(self):return order.summary(self.home,self.source,True)

    def publish(self):
        value=self.value
        save(self.dst/sha(pack(value["scope"]))/(sha(pack(value))+".json"),value)
        with patch.object(order,"compare_assignments",return_value=value):
            order.publish(self.home,self.report)

    def test_order_identity(self):
        a=dict(number=200,idea="IDEA-"+"a"*64,modes={"OZON":"long"})
        b=dict(number=68,idea="IDEA-"+"c"*64)
        original=dict(strategies=[a,b],setting=42)
        before=pack(original)
        bound=order.bind_order(original)
        self.assertEqual(pack(original),before)
        self.assertEqual(bound["setting"],42)
        self.assertEqual(bound["strategies"],[dict(r,replayRevision=r["idea"])for r in [a,b]])
        for rules in [[],[a,a],[a,dict(b,number=200)],[dict(a,number=False)],[dict(a,parent=1)],
                      [dict(a,idea="xxx")],[dict(a,idea=None)],bound["strategies"]]:
            with self.assertRaises(ValueError):order.bind_order(dict(strategies=rules))

    def test_summary_requires_matching_report_and_proof(self):
        self.publish()
        self.assertEqual(self.summary()["portfolios"]["active"]["netRub"]["late5"],"-10")
        self.assertEqual(order.summary(self.home,"different",True),dict(state="outdated"))
        self.assertEqual(order.summary(self.home,self.source,False),dict(state="snapshot_changed"))
        for key,value in [("exactControls",19),("engines",{}),("release","other"),("matchedDecision",False),("inputs",{"a":0})]:
            save(self.dst/"calibration.json",dict(self.proof,**{key:value}))
            self.assertEqual(self.summary(),dict(state="unverified"))
        save(self.dst/"calibration.json",self.proof)
        save(self.dst/"latest.json",dict(source=self.source,scope="../",result="x"))
        self.assertEqual(self.summary(),dict(state="unverified"))

    def test_stale_or_modified_data_has_no_metrics(self):
        for k,v in (("dataKind","REAL"),("executionAuthorized",True),("validatedOOS",True)):
            with patch.dict(self.value,{k:v}):
                self.publish()
                self.assertEqual(self.summary(),dict(state="unverified"))
        self.publish()
        (self.dst/sha(pack(self.value["scope"]))/(sha(pack(self.value))+".json")).write_bytes(b"{}")
        self.assertEqual(self.summary(),dict(state="unverified"))
        save(self.home/"latest.json",dict(sha256="newer"))
        with self.assertRaises(ValueError):self.publish()

    def test_optional_study_failure_does_not_change_numeric_results(self):
        self.publish()
        before=(self.home/"latest.json").read_bytes()
        with patch.object(order,"compare_assignments",side_effect=ValueError("drift")):
            order.publish_optional(self.home,self.report)
        self.assertEqual(before,(self.home/"latest.json").read_bytes())
        self.assertEqual(self.summary(),dict(state="unverified"))
        self.publish()
        self.assertEqual(self.summary()["state"],"verified")

    def test_new_release_needs_independent_pinned_confirmation(self):
        release="a"*64
        ref=dict(self.proof,experiment="b"*64,receipt="c"*64)
        save(self.dst/"calibration.json", ref)
        with self.assertRaises(ValueError):
            order.calibration_for(self.dst,release)
        evidence=dict(reference=sha(pack(ref)),release=release,decision=ref["receipt"],
                      controls=ref["experiment"],orderSource="d"*64,exactControls=20,
                      matchedDecision=True,executionAuthorized=False,validatedOOS=False)
        file=self.dst/"confirmations"/(release+".json")
        save(file,evidence)
        confirmed=order.calibration_for(self.dst,release)
        self.assertEqual(confirmed["confirmation"],sha(pack(evidence)))
        self.assertEqual(order.calibration_for(self.dst,"r"),ref)
        self.value["scope"].update(release=release,confirmation=confirmed["confirmation"])
        self.publish()
        self.assertEqual(self.summary()["state"],"verified")
        for key,value in (("reference","other"),("release","other"),("decision","other"),("controls","other"),
                          ("exactControls",19),("matchedDecision",False),("executionAuthorized",True),
                          ("validatedOOS",True),("orderSource","f"*64)):
            save(file,dict(evidence,**{key:value}))
            self.assertEqual(self.summary(),dict(state="unverified"))
