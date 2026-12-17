"""Compare all stress scenarios, then replay the eligible set on one account."""
import csv
import io
import json
from decimal import Decimal as D

from search import STATE, PERIODS, pack, pins, replay, save, sha, validate


def score(run, joint=False):
    problems = []
    formula = run["Formula"]
    control = run["UnconditionalControl"]
    for side in (formula, control):
        checks = side["Checks"]
        if (side["Covered"] != run["Sessions"] or side["FirstCoverageGap"] or checks["errors"] or
                checks["unavailable"] or not checks["evaluated"] or side["NetRub"] is None):
            problems.append("coverage")
            break
    if formula["Closed"] < 10:
        problems.append("few_closes")
    if formula["Entries"] != formula["Closed"]:
        problems.append("open")
    if "coverage" not in problems:
        net = D(formula["NetRub"])
        closed = D(formula["ClosedNetRub"])
        if closed != D(formula["ClosedGrossRub"]) - D(formula["ClosedExecutionCostRub"]):
            raise ValueError("invalid trade accounting")
        if min(net, closed) <= 0:
            problems.append("loss")
        if net <= D(control["NetRub"]):
            problems.append("control")
        if D(formula["WithoutBestFiveRub"]) <= 0 or (not joint and
                any(D(row["WithoutBestFiveRub"]) <= 0 for row in formula["ClosedByStrategy"].values())):
            problems.append("best_five")
    return problems


def summarize(receipts, joint=False):
    runs = [r for period in receipts for r in period["Runs"]]
    if [(r["Period"], r["Delay"]) for r in runs] != [(p, d) for p in PERIODS for d in (2, 5)]:
        raise ValueError("missing stress test")
    problems = sorted({issue for r in runs for issue in score(r, joint)})
    metrics = {}
    for r in runs:
        form = r["Formula"]
        tag = r["Period"] + str(r["Delay"])
        metrics[tag] = {k: form[k] for k in ("Closed", "Entries", "ClosedNetRub", "NetRub",
                                            "WithoutBestFiveRub", "MaxDrawdownPct", "ClosedExecutionCostRub")}
        metrics[tag].update(controlNetRub=r["UnconditionalControl"]["NetRub"], receipt=r["ReceiptSHA256"],
                            **{k: r[k] for k in ("From", "Through", "Sessions", "Warmup") if k in r})
    worst = None if "coverage" in problems else min(D(x["ClosedNetRub"]) for x in metrics.values())
    return dict(metrics=metrics, flags=problems, worstClosedRub=None if worst is None else str(worst),
                profitable=worst is not None and worst > 0 and all(D(x["NetRub"]) > 0 for x in metrics.values()),
                candidate=not problems)


def combine(account, rows):
    selected = {}
    for row in rows:
        s = row["rule"]
        added = selected.setdefault(s["number"], dict(s, modes={}))
        if added["version"] != s["version"]:
            raise ValueError("multiple revisions for a single family")
        added["modes"].update(s["modes"])
    extended = [row["warmup"] for row in rows if "warmup" in row]
    warmup = {}
    for source in extended:
        for k, v in source.items():
            if k == "extendedWarmup":
                warmup[k] = max(warmup.get(k, 30), v)
            elif warmup.setdefault(k, v) != v:
                raise ValueError("different simulator versions")
    return dict(account, strategies=[selected[k] for k in sorted(selected)], **warmup)


def table(ranking):
    out = io.StringIO()
    writer = csv.writer(out, delimiter=";")
    types = {"new": "Новая формула", "variant": "Вариант", "lab": "Лаборатория"}
    issues = {"best_five": "Зависимость от 5 лучших дней", "coverage": "Не все данные подтверждены",
              "few_closes": "Меньше 10 закрытий", "open": "Осталась позиция", "control": "Не лучше контроля",
              "loss": "Есть нулевой или отрицательный итог"}
    periods = {"early2": "Период 1 · 2 мин", "early5": "Период 1 · 5 мин",
               "late2": "Период 2 · 2 мин", "late5": "Период 2 · 5 мин"}
    labels = ["early2", "early5", "late2", "late5"]
    writer.writerow(["ID", "Акция", "Тип", "Исходная стратегия", "Худший чистый итог закрытий, ₽",
                     "Плюс в четырёх сценариях", "Прошла отбор", "Причины", "Прогрев, сессий"] +
                    [f"Период {i} · {what}" for i in (1, 2) for what in ("С", "По", "Сессий")] +
                    [f"{periods[tag]} · {what}" for tag in labels for what in
                     ("Закрыто", "Чистый итог закрытий, ₽", "С оценкой остатка, ₽", "Без лучших пяти дней, ₽", "Просадка, %", "SHA256")])
    for r in ranking:
        writer.writerow([" / ".join(map(str, r["ids"])), r["ticker"], types[r["kind"]], r.get("parent"), str(r["worstClosedRub"] or "").replace(".", ","),
                         int(r["profitable"]), int(r["candidate"]), ", ".join(issues[f] for f in r["flags"])] +
                        [r["metrics"]["early2"].get("Warmup", "")] +
                        [r["metrics"][tag].get(k, "") for tag in ("early2", "late2") for k in ("From", "Through", "Sessions")] +
                        [str(r["metrics"][tag][k]).replace(".", ",") if r["metrics"][tag][k] is not None else "" for tag in labels for k in
                         ("Closed", "ClosedNetRub", "NetRub", "WithoutBestFiveRub", "MaxDrawdownPct", "receipt")])
    return out.getvalue()


def rank(folder, manifest):
    account = manifest["scope"]["account"]
    results = []
    for key, case in manifest["cases"].items():
        rule = case["rule"]
        selection = dict(account, strategies=[rule])
        receipts = []
        for period in PERIODS:
            record = json.loads((folder / f"{sha(pack(selection))}.{period}.json").read_bytes())
            if sha(pack(record["data"])) != record["sha256"]:
                raise ValueError("changed receipt")
            validate(record["data"], selection, period)
            receipts.append(record["data"])
        kind = "variant" if "parent" in rule else "new" if "idea" not in rule else "lab"
        results.append(dict(key=key, ids=case["ids"], ticker=next(iter(rule["modes"])), kind=kind,
                            parent=rule.get("parent"), **summarize(receipts)))
    results.sort(key=lambda r: (not r["candidate"], not r["profitable"], -D(r["worstClosedRub"] or "-Infinity"), r["key"]))
    report = dict(plan=sha(pack(manifest)), dataKind="PREVIOUSLY_VIEWED_HISTORY", executionAuthorized=False,
                  validatedOOS=False, total=len(results), positive=sum(r["profitable"] for r in results),
                  candidates=sum(r["candidate"] for r in results), ranking=results, portfolios={})
    for flag in ("profitable", "candidate"):
        rows = [manifest["cases"][r["key"]] for r in results if r[flag]]
        if rows:
            selection = combine(account, rows)
            runs = [replay(folder, selection, p) for p in PERIODS]
            report["portfolios"][flag] = dict(selection=selection, **summarize(runs, joint=True))
    save(folder / (report["plan"] + ".ranking.json"), report)
    return report


def current():
    status = json.loads((STATE / "progress.json").read_bytes())
    if status["state"] != "complete":
        raise ValueError("incomplete search")
    folder = STATE / status["scope"]
    manifest = json.loads((folder / (status["plan"] + ".plan.json")).read_bytes())
    if (sha(pack(manifest)) != status["plan"] or sha(pack(manifest["scope"])) != status["scope"] or
            manifest["scope"]["inputs"] != pins()):
        raise ValueError("updated search inputs")
    return folder, manifest


if __name__ == "__main__":
    report = rank(*current())
    print({k: report[k] for k in ("plan", "total", "positive", "candidates")})
    for row in report["ranking"][:6]:
        print(row["ids"], row["ticker"], row["flags"], [m["ClosedNetRub"] for m in row["metrics"].values()])
