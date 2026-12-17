import unittest
from unittest.mock import patch

from search import pack
from trading_windows import build_variants, entry_clock, sma_proposals, variant
from worker import make_plan


def source(ticker="OZON"):
    return dict(number=166,version="parent",idea="idea",modes={ticker:"long"},covered=True,
                source=dict(entryFrom=630,entryUntil=860),
                rules=dict(universeFormula='bars(30,"OZON","A")',entryFormula="sma(bars.close, 34) > sma(bars.close, 89)",
                           exitFormula="position.age_seconds >= 28800"))


class TradingWindowsTest(unittest.TestCase):
    def test_clock_includes_both_endpoints_only(self):
        for start,end in ((0,0),(0,1439),(605,605),(630,860),(659,660),(840,1112)):
            text=entry_clock(start,end)
            code=compile(text,"test-clock","eval")
            clock=type("Clock",(),{})()
            for minute in range(1440):
                clock.hour_msk,clock.minute_msk=divmod(minute,60)
                self.assertEqual(eval(code,{"__builtins__":{}},{"clock":clock}),start<=minute<=end)
        for start,end in ((1,0),(None,120),(-1,5),(True,124),(1,1440),(30.0,40)):
            with self.assertRaises(ValueError):entry_clock(start,end)

    def test_group_by_revision_and_keep_original(self):
        g=[source(),source("A")]
        before=pack(g)
        rows=list(sma_proposals({"rows":g}))
        self.assertEqual(pack(g),before)
        self.assertEqual([r["number"] for r in rows],[960200166,960300166,960400166])
        for i,r in enumerate(rows):
            self.assertNotIn("idea",r)
            self.assertEqual((r["parent"],r["parentVersion"]),(166,"parent"))
            self.assertEqual(r["modes"],{"OZON":"long","A":"long"})
            self.assertEqual(r["rules"]["exitFormula"],g[0]["rules"]["exitFormula"])
            self.assertEqual("cross_up(" in r["rules"]["entryFormula"],i!=0)
            self.assertEqual("when(" in r["rules"]["entryFormula"],i!=1)

    def test_refuse_mixed_and_incomplete_parent(self):
        for other in [source(),dict(source("A"),version="other"),dict(source("A"),idea="different"),
                      dict(source("A"),modes={"A":"short"}),dict(source("A"),source={}),
                      dict(source("A"),source=dict(entryFrom=660,entryUntil=860))]:
            rejected=[]
            self.assertFalse(list(sma_proposals({"rows":[source(),other]},rejected)))
            self.assertEqual(len(rejected),1)
        self.assertFalse(list(sma_proposals({"rows":[dict(source(),covered=False),dict(source(),archived=True)]})))

    def test_only_standalone_state(self):
        for expr in ("sma(bars.close, 89) > sma(bars.close, 34)","sma(bars.close, 34) > sma(bars.close, 89) and false",
                     "sma(bars.close, 8) > sma(bars.close, 8)","cross_up(sma(bars.close, 1), sma(bars.close, 2))"):
            s=source()
            s["rules"]["entryFormula"]=expr
            with self.assertRaises(ValueError):variant(s,1,10,timed=False,cross=True)
            self.assertFalse(list(sma_proposals({"rows":[s]})))

    def test_daily_and_short(self):
        s=source()
        s["rules"]["universeFormula"]='bars(1440,"OZON")'
        self.assertEqual(variant(s,605,605,timed=True,cross=False),s["rules"])
        for a,b in [(605,606),(600,600)]:
            with self.assertRaises(ValueError):variant(s,a,b,timed=True,cross=False)
        with self.assertRaises(ValueError):variant(dict(source(),modes={"A":"short"}),630,860,timed=True,cross=True)

    def test_score_exit_requires_unambiguous_negative_signal(self):
        s=source()
        s["rules"].update(exitFormula="position.side*signal.score < 0.0 or position.age_seconds >= 300")
        with self.assertRaises(ValueError):variant(s,630,860,timed=True,cross=False)
        with self.assertRaises(ValueError):variant(s,630,860,timed=False,cross=True)
        s["rules"].update(entryFormula="signal(bars.close - bars.open)")
        r=variant(s,630,860,timed=True,cross=False)
        self.assertIn("min((bars.close - bars.open), 0)",r["entryFormula"])
        self.assertEqual(r["exitFormula"],s["rules"]["exitFormula"])
        s["rules"]["exitFormula"]="signal.score < 0.5"
        with self.assertRaises(ValueError):variant(s,630,860,timed=True,cross=False)

    def test_protocol_and_compiler_versions(self):
        s=source()
        p=dict(s["source"],version=s["version"],number=s["number"],ticker="OZON")
        def build(ref):
            return build_variants({"strategies":[s]},{(166,"OZON"):ref},timed=True,cross=False,offset=300)
        for k,value in (("version","new"),("ticker","A"),("number",1)):
            with self.assertRaises(ValueError):build(dict(p,**{k:value}))
        def reply(v):return pack(dict(result=dict(symbols=["OZON"],strategyVersionSHA256=v,minutes=30)))+b"\n"
        for mock in [b"",reply("other")+reply("new"),reply("parent")*2]:
            with patch("trading_windows.offline",return_value=mock),self.assertRaises(ValueError):build(p)
        with patch("trading_windows.offline",return_value=reply("parent")+reply("new")):
            self.assertEqual(build(p)["strategies"][0]["version"],"new")

    def test_new_study_requires_recompiled_parent_for_symbol(self):
        catalog=dict(rows=[source()])
        proposals=list(sma_proposals(catalog))
        compiled=lambda v:pack(dict(result=dict(symbols=["OZON"],strategyVersionSHA256=v)))+b"\n"
        for first,count in [("changed",0),("parent",4)]:
            raw=compiled(first)+b"".join(compiled(str(i)) for i in range(3))
            with patch("worker.plan_warmup"),patch("worker.experiments",return_value=proposals),patch("worker.offline",return_value=raw):
                cases,excluded=make_plan(catalog)
            self.assertEqual(len(cases),count)
            self.assertEqual(len(excluded),4-count)
