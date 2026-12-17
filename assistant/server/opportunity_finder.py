"""Очередь проверяемых идей. Оценки затрат и эффекта поступают из исследований."""
from __future__ import annotations

import math
from datetime import datetime, timezone

from server import goals, goal_search
from server.economic_evaluator import amount

KINDS = ("research", "algorithm", "prototype", "tool", "validation", "sales")
VERDICTS = ("supported", "rejected", "inconclusive")


def _text(value, required=False):
    if not isinstance(value, str) or len(value) > 500 or (required and not value.strip()):
        raise goals.GoalError("Укажите содержание и основание гипотезы до 500 символов",
                              "bad_research")
    return " ".join(value.split())


def validate(report, refs: list[str]) -> dict:
    raw = report.get("opportunities", [])
    if not isinstance(raw, list) or len(raw) > 100:
        raise goals.GoalError("За один обзор можно передать до 100 возможностей", "bad_research")
    verdict = report.get("verdict")
    if verdict not in VERDICTS:
        raise goals.GoalError("Нужен вывод по гипотезе", "bad_research")
    items, seen = [], set()
    for row in raw:
        if not isinstance(row, dict) or row.get("kind") not in KINDS:
            raise goals.GoalError("Неизвестный тип проверки", "bad_research")
        title = _text(row.get("title"), True)
        key = goal_search._key(title)
        if not key or key in seen:
            continue
        seen.add(key)
        evidence = row.get("ref")
        if evidence not in refs or evidence.startswith("task:"):
            raise goals.GoalError("Нужен источник для каждого варианта", "evidence_required")
        risk = row.get("risk", "unknown")
        if risk not in ("low", "medium", "high", "unknown"):
            raise goals.GoalError("Неизвестная оценка риска", "bad_research")
        item = dict(title=title, kind=row["kind"], reason=_text(row.get("reason"), True),
                    risk=risk, ref=evidence, rejected=row.get("rejected") is True)
        if row.get("revisit"):
            item["revisit"] = _text(row["revisit"], True)
        if row.get("gain") is not None:
            item["gain"] = float(amount(row["gain"]))
        if row.get("hours") is not None:
            item["hours"] = float(amount(row["hours"], minimum=0.01))
        items.append(item)
    after = report.get("not_before")
    if after:
        try:
            date = datetime.fromisoformat(after)
            if date.tzinfo is None:
                raise ValueError
        except (TypeError, ValueError):
            raise goals.GoalError("Для ожидания нужна дата с часовым поясом", "bad_research")
        after = date.astimezone(timezone.utc).isoformat()
    return dict(opportunities=items, verdict=verdict, not_before=after or "",
                lesson=_text(report.get("lesson", "")))


def rank(history: list[dict], actions: list[dict], *, models=None) -> tuple[list[dict], dict]:
    """Сравнение ожидаемой отдачи за час с поправкой на риск и опыт метода."""
    attempted = {goal_search._key(a["focus"]) for a in actions if a.get("focus")}
    outcomes: dict[str, list[int]] = {}
    unique = {}
    past_sources: set[str] = set()
    for record in history:
        method = record["method"]
        attempted.add(goal_search._key(record["hypothesis"]))
        candidate = record.get("candidate") or {}
        if candidate:
            attempted.add(goal_search._key(candidate["title"]))
        if record["verdict"] in ("supported", "rejected"):
            hits = outcomes.setdefault(method, [0, 0])
            hits[0] += int(record["verdict"] == "supported")
            hits[1] += 1
        for item in record["opportunities"]:
            key = goal_search._key(item["title"])
            previous = unique.get(key)
            if item["rejected"]:
                attempted.add(key)
            elif previous and key in attempted:
                # Пересмотр возможен лишь после нового проверенного объяснения
                # и нового источника. Заявка на реальные продажи остаётся у владельца.
                if (not item.get("revisit") or item["ref"] in past_sources
                        or previous["kind"] == "sales"):
                    continue
                attempted.remove(key)
            unique[key] = item
        past_sources.update(record.get("refs") or [])
        past_sources.update(i["ref"] for i in record["opportunities"])

    from server import research_models
    previous = history[-1]["method"] if history else ""
    empty = 0
    for row in reversed(history):
        if row.get("progress_kind") != "flat":
            break
        empty += 1
    models = models or {}
    model = models.get("hypothesis")
    if model and model.get("state") == "active":
        model = {k: model[k] for k in ("loss", "baseline", "validation") if k in model}
    else:
        model = None
    queue = []
    for key, item in unique.items():
        if key in attempted or item["kind"] == "sales":
            continue
        wins, trials = outcomes.get(item["kind"], [0, 0])
        # Сглаживание Лапласа, без выдуманного измерения прибыли.
        weight = (wins + 1) / (trials + 2)
        factor, predictions = research_models.adjustments(models, item, previous, empty)
        risk = {"low": 1, "medium": .6, "unknown": .4, "high": .2}[item["risk"]]
        score = None
        if "gain" in item and "hours" in item:
            score = round(item["gain"] / item["hours"] * risk * weight * factor, 2)
        queue.append(dict(item, score=score, wins=wins, trials=trials, predictions=predictions, factor=factor))
    queue.sort(key=lambda i: (i["score"] is not None, i["score"] or 0, i["factor"]), reverse=True)
    return queue, dict(explored=len(unique), discarded=sum(i["rejected"] for i in unique.values()),
                       sales=sum(not i["rejected"] and i["kind"] == "sales" for i in unique.values()),
                       pending=len(queue), methods=outcomes, model=model)


def controller(history: list[dict]) -> dict | None:
    """Compatibility for offline evaluations of the hypothesis classifier."""
    from server import research_models
    rows = [(i, _features(h["candidate"]), int(h["verdict"] == "supported"))
            for i, h in enumerate(history)
            if h.get("candidate") and h["verdict"] in ("supported", "rejected")]
    model = research_models.fit("hypothesis", rows)
    return model if model["state"] == "active" else None


def _features(item):
    return [1., math.log1p(item.get("gain", 0)) / 10, math.log1p(item.get("hours", 0)) / 5,
            float(item["risk"] == "low"), float(item["risk"] == "high"),
            *(float(item["kind"] == kind) for kind in KINDS)]
