"""Test a fixed H1 pullback family on the entire eligible archive and outside its source instrument."""
import argparse
import json
import os
from pathlib import Path

from catalog import additional, instruments
from compare import adapt, versions
from ranking import combine, summarize
from search import PERIODS, pack, pins, replay, save, sha
from worker import make_plan


def formulas(parent,symbols):
    if (parent["number"] != 1198 or parent["modes"] != {"VTBR":"long"} or
            not parent["rules"]["universeFormula"].startswith("bars(60,")):
        raise ValueError("unexpected parent")
    universe = "bars(60, "+", ".join(map(json.dumps,symbols))+")"
    source = parent["rules"]
    for i,period in enumerate((89,60,120)):
        rules = dict(source, universeFormula=universe)
        if period!=89:
            for field in ("entryFormula","exitFormula"):
                if ",89)" not in source[field]:
                    raise ValueError("unrecognized source window")
                rules[field] = source[field].replace(",89)",","+str(period)+")")
        yield dict(number=930000000+i, rules=rules, modes=dict.fromkeys(symbols,"long"),
                   parent=parent["number"],parentVersion=parent["version"],title=f"Возврат после падения H1 · {period}")


def transfer(source, work, engines):
    report = json.loads(source.read_bytes())
    if report["executionAuthorized"] is not False or report["validatedOOS"] is not False:
        raise ValueError("expected a development study")
    base = report["portfolios"]["lab"]["selection"]
    parent, = [r for r in base["strategies"] if r["number"]==1198]
    account = {k:base[k] for k in ("environment","longCapacity","maxOrderShare","trading","uncappedEntries")}
    extra = additional()
    symbols = sorted(set(instruments()) | set(extra))
    if "VTBR" not in symbols or len(symbols)<3:
        raise ValueError("expected original and two other symbols")
    variants = list(formulas(parent,symbols))
    cases,errors = make_plan(dict(rows=[], extra=extra),variants)
    if errors or len(cases)!=len(symbols)*len(variants):
        raise ValueError("incomplete compiled family")
    frozen = versions(engines)
    selections = {}
    for variant in variants:
        group = [adapt(case,frozen) for case in cases.values() if case["rule"]["number"]==variant["number"]]
        for name, universe in (("all",symbols),("others",[t for t in symbols if t!="VTBR"])):
            rows = [c for c in group if next(iter(c["rule"]["modes"])) in universe]
            selections[str(variant["number"])+"-"+name] = dict(combine(account,rows),tickers=symbols)
    manifest = dict(parent=parent,source=sha(pack(report)),inputs=pins(),engines=frozen,selections=selections,
                    criteria="Positive after removing VTBR, after costs and without the best five days. Both periods, both delays.",
                    dataKind="PREVIOUSLY_VIEWED_HISTORY",validatedOOS=False,executionAuthorized=False)
    folder = work/sha(pack(manifest))
    save(folder/"plan.json",manifest)
    print(folder.name, len(symbols), flush=True)
    scores = {}
    for name,selection in selections.items():
        raw = [replay(folder,selection,p,engines=engines) for p in PERIODS]
        scores[name] = summarize(raw,joint=True)
        print(name,scores[name]["flags"],[(r["Closed"],r["NetRub"],r["WithoutBestFiveRub"]) for r in scores[name]["metrics"].values()],flush=True)
        save(folder/"progress.json",scores)
    if versions(engines)!=frozen or pins()!=manifest["inputs"]:
        raise ValueError("research inputs have changed")
    passed = [variant["number"] for variant in variants if all(scores[str(variant["number"])+"-"+group]["candidate"] for group in ("all","others"))]
    save(folder/"results.json",dict(plan=folder.name,scores=scores,passed=passed,executionAuthorized=False,validatedOOS=False))
    return folder


if __name__=="__main__":
    cli=argparse.ArgumentParser()
    cli.add_argument("comparison",type=Path)
    cli.add_argument("work",type=Path)
    cli.add_argument("engines",type=Path)
    args=cli.parse_args()
    os.umask(0o077)
    transfer(args.comparison,args.work.resolve(),args.engines.resolve())
