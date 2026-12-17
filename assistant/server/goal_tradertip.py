"""Только чтение отчётов лаборатории. Счётчики этапов не доказывают допуск."""
from __future__ import annotations

import json
import re
from datetime import date

from server import config


def _position_recheck(doc: dict) -> dict | None:
    """Прежний отчёт о расхождении правил позиций — источник идей, не доказательство."""
    ids = (doc.get("run") or {}).get("task_ids") or []
    if not ids or not re.fullmatch(r"\d{4}-\d{2}-\d{2}-T\d+", ids[-1]):
        return None
    path = config.RUNTIME / (ids[-1] + "-report.md")
    try:
        if path.is_symlink() or path.stat().st_size > 500_000:
            return None
        report = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    if "По заявленному правилу" not in report:
        return None
    rows = re.findall(r"^\| ([\w-]+/\d+д) \| [−-]\d+\.\d+ \| \*\*\+(\d+\.\d+)\*\* \|", report, re.M)
    if not rows:
        return None
    names = [name for name, _ in sorted(rows, key=lambda pair: -float(pair[1]))]
    return dict(source=str(path), changed=len(rows), candidates=names[:2])


def snapshot(doc: dict) -> dict | None:
    scope = str(doc.get("scope") or "").casefold()
    if not scope.startswith("tradertip") and "tradertip" not in doc["title"].casefold():
        return None
    folder = config.ROOT.parent / "tradertip" / "research" / "lab-session-reports"
    days = []
    for path in sorted(folder.glob("????-??-??.json"), reverse=True):
        if len(days) == 7:
            break
        try:
            if path.is_symlink() or path.stat().st_size > 10_000_000:
                continue
            row = json.loads(path.read_text(encoding="utf-8"))
            if (row["schema"] != "tradertip-lab-session-report-v1" or
                    row["day"] != path.stem or date.fromisoformat(path.stem) > date.today()):
                continue
            stages = {s["stage"]: s["registered"] for s in row["modelCoverage"]}
            counts = [stages[k] for k in ("S3", "S4", "S5")]
            if any(type(n) is not int or n < 0 for n in counts):
                continue
            days.append(dict(day=path.stem, stages=counts, source=str(path)))
        except (OSError, TypeError, KeyError, ValueError):
            continue
    if not days:
        return None
    last = days[0]
    blocked = all(not any(row["stages"]) for row in days)
    recheck = _position_recheck(doc) if blocked else None
    if recheck:
        suggestion = ("Восстановить исходные данные, исключить одновременные позиции по одной бумаге "
                      "и повторить S1 для " + " и ".join(recheck["candidates"]) +
                      ". Сравнить со случайными входами и пересчитать комиссии на независимой выборке.")
    elif blocked:
        suggestion = ("Проверить причины отсева до S3. Воспроизвести расчёт позиций "
                      "и комиссий на независимой выборке до отбора новых параметров.")
    else:
        suggestion = "Проверить по каждой модели допуск и итог после комиссий в Sandbox."
    from server import research_models
    archive = research_models.load("tradertip").get("archive") or {}
    names = [f"«{row['title']}» (закрытых сделок — {row['trades']})" for row in archive.get("candidates", [])
             if row.get("title")]
    if names and blocked:
        suggestion = ("Сначала проверить на новых данных " + " и ".join(names[:2]) +
                      ". На прежней истории сделок мало. Зафиксировать правила до проверки, "
                      "сверить позиции, затраты и сравнить со случайными входами. "
                      "Сохранить действующие условия допуска.")
    return dict(start=days[-1]["day"], end=last["day"], days=len(days),
                counts=last["stages"], empty=blocked, source=last["source"],
                recheck=recheck, suggestion=suggestion)


def brief(doc: dict) -> str:
    data = snapshot(doc)
    if not data:
        return ""
    source = (data.get("recheck") or {}).get("source", "")
    from server import research_models
    archive = research_models.load("tradertip").get("archive") or {}
    if archive:
        source += (" Архив ранее просмотренной истории. Для проверки на новых данных "
                   "сверь идентификаторы проб, число сделок, правила позиций, комиссии и причины "
                   "прошлых отказов. Прогноз относится только к стресс-сценарию. "
                   + json.dumps(dict(source=archive["source"], candidates=archive["candidates"],
                                     reasons=archive["reasons"]), ensure_ascii=False))
    return (f"Лаборатория TraderTip, {data['end']}. Зарегистрировано на S3, S4, S5: "
            f"{data['counts']}. {data['suggestion']} Источник: {data['source']}. {source} "
            "Сверь с более свежими данными. Не считай регистрацию допуском или доходом.")
