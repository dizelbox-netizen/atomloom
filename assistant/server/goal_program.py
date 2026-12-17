"""Долгосрочная цель поверх очереди, независимого ревью и тика goals."""
from __future__ import annotations

import calendar
import hashlib
import json
import os
from datetime import datetime, timedelta, timezone

from server import economic_evaluator, goals, opportunity_finder, results, store


def settings(raw) -> dict | None:
    if raw is None:
        return None
    if not isinstance(raw, dict):
        raise goals.GoalError("Нужны параметры программы", "bad_program")
    months = raw.get("months", 12)
    daily = raw.get("daily_tasks", 2)
    if type(months) is not int or not 1 <= months <= 120:
        raise goals.GoalError("Горизонт планирования от 1 до 120 месяцев", "bad_program")
    if type(daily) is not int or not 1 <= daily <= 20:
        raise goals.GoalError("Дневной лимит от 1 до 20 задач", "bad_program")
    target = raw.get("monthly_profit")
    if target is not None:
        target = float(economic_evaluator.amount(target, minimum=0.01))
    return dict(months=months, daily_tasks=daily, monthly_profit=target)


def roadmap(start: datetime, months: int) -> list:
    def due(offset):
        y, m = divmod(start.month - 1 + offset, 12)
        d = min(start.day, calendar.monthrange(start.year + y, m + 1)[1])
        return start.replace(year=start.year + y, month=m + 1, day=d).isoformat()
    return [dict(at=due(i), objective=(
        "Сверить фактический эффект, затраты и план следующего периода" if i == months else
        "Сравнить методы и перераспределить бюджет" if i % 3 == 0 else
        "Проверить результаты экспериментов и обновить список возможностей"))
        for i in range(1, months + 1)]


def new_state(doc: dict) -> dict:
    now = datetime.now(timezone.utc)
    return dict(roadmap=roadmap(now, doc["program"]["months"]), window_start=now.isoformat(),
                window_used=1, day_start=now.isoformat(), day_used=1, queue=[], stats={},
                method="discovery", economics={}, reports=[], recent=[], next_at="")


def brief(doc: dict, choice: dict) -> str:
    state = (doc.get("run") or {}).get("program") or {}
    context = [f"Долгосрочная программа. Горизонт {doc['program']['months']} мес. "
               f"Лимит {doc['program']['daily_tasks']} задач за сутки. "
               f"Цель по чистой прибыли за месяц, ₽: {doc['program'].get('monthly_profit') or 'не задана'}.",
               "Не трать реальные деньги, не заключай договоры, не публикуй и не связывайся с людьми. "
               "Никаких реальных сделок, внешних обязательств и включения нового кода в рабочий контур. "
               "Используй разрешённые источники и изолированные локальные тесты."]
    if state.get("roadmap"):
        context.append("Ближайшая сверка: " + json.dumps(state["roadmap"][0], ensure_ascii=False))
    if state.get("reports"):
        context.append(f"Архив проверок с источниками: GET /api/goals/{doc['goal_id']}/research "
                       "(offset, limit). Сверь с ним выбор метода и прошлые причины отказа.")
    if choice.get("candidate"):
        context.append("Предложение из прошлого опыта. Перепроверь факты и оценки: "
                       + json.dumps(choice["candidate"], ensure_ascii=False))
    if state.get("tools"):
        context.append("Проверенные инструменты. Сначала проверь применимость и запусти тесты локально: "
                       + json.dumps(state["tools"], ensure_ascii=False))
    if state.get("failures"):
        context.append("Отброшенные подходы и причины. Повтор допустим лишь с новыми фактами: "
                       + json.dumps(state["failures"], ensure_ascii=False))
    for h in state.get("recent", []):
        context.append(f"{h['hypothesis']} — {h['verdict']}. {h['finding']}")
    if state.get("lessons"):
        context.append("Поправки к методике по результатам независимых проверок. "
                       "Применяй только к сопоставимым условиям: "
                       + json.dumps(state["lessons"], ensure_ascii=False))
    if state.get("stats", {}).get("methods"):
        context.append("По методам [подтвердилось, проверено]: "
                       + json.dumps(state["stats"]["methods"], ensure_ascii=False))
    method = choice.get("method", "discovery")
    if method == "tool":
        context.append("Создай локальный инструмент с тестами, инструкцией, примером входа и выхода. "
                       "Передай код на независимое ревью. Не устанавливай его глобально.")
    elif method == "discovery":
        context.append("Сопоставь независимые направления, конкурентов, цены, спрос и риски, "
                       "собери проверяемую таблицу, обоснуй отбор и отсев. Для TraderTip сравни "
                       "семейства сигналов, режимы рынка и издержки. Не подгоняй число идей под квоту.")
    else:
        context.append("До эксперимента зафиксируй способ опровержения и контроль. "
                       "Проверь результат на независимых данных и предложи следующий этап.")
    context.extend([
        "В report обязательны hypothesis, finding и verdict (supported, rejected или inconclusive). "
        "В opportunities передай до 100 объектов: title (отдельная гипотеза или недостающий инструмент), "
        "kind (research, algorithm, prototype, tool, validation, sales), reason (обоснование и способ проверки), "
        "ref (ссылка из evidence_refs), risk (low, medium, high, unknown), rejected (true для отсева). "
        "При наличии обоснования укажи gain (ожидаемый чистый эффект за месяц в рублях), hours (часы проверки). "
        "Для возврата к отклонённой идее сохрани её исходное название, дай новый источник ref "
        "и укажи revisit (какие новые факты меняют вывод). "
        "Нужны продажи или согласование — пометь sales. Не выполняй их. "
        "Если нужно дождаться данных по всем направлениям, передай not_before (ISO с зоной) "
        "и объясни причину. В lesson опиши одну проверенную поправку к методу для следующих задач "
        "с условием применимости (до 500 символов).",
        "Если есть финансовые данные, передай report.economics: basis (actual, sandbox, backtest), "
        "month (ГГГГ-ММ), revenue (суммарный доход за месяц в рублях), costs (все расходы, комиссии и налоги), "
        "ref (ссылка на расчёт из evidence_refs). Для actual используй только закрытый месяц с реальными "
        "поступлениями. Не выдавай тесты и прогнозы за заработок.",
        "Для выбранного варианта укажи advance (true или false), только если есть обоснованное "
        "решение о переходе на следующий этап. Если подтверждена прибыль именно этого варианта, "
        "передай candidate_economics в формате economics с basis=actual. Не копируй итог всей программы. "
        "Отдельные сверки источников передай в source_checks, до 20 объектов с полями source, ref "
        "(два независимых источника из evidence_refs) и confirmed (true или false). "
        "Если данных нет, пропусти поле.",
        "Для подтверждения разработки инструмента или прототипа укажи в report.artifact "
        "ссылку file: из evidence_refs на локальный файл с кодом. Приведи команду тестов и их результат. "
        "Сохрани результаты и источники в задаче для независимой проверки. "
        "Отчёт должен совпадать с данными evaluate. При доработке отправь исправленную оценку.",
    ])
    return "\n".join(context)


def prepare(doc: dict, evaluation: dict, report: dict, actor: str) -> dict:
    """Непроверенное измерение не меняет ни метрику, ни сводку программы."""
    run = doc["run"]
    refs = evaluation["evidence_refs"]
    check = evaluation["report"]
    if not check.get("hypothesis") or not check.get("finding") or all(
            ref.startswith("task:") for ref in refs):
        raise goals.GoalError("Для программы нужны гипотеза, вывод и источник измерения", "bad_report")
    research = opportunity_finder.validate(report, refs)
    economy = economic_evaluator.evaluate(report.get("economics"), refs)
    if "advance" in report or "candidate_economics" in report:
        if not run["program"].get("candidate"):
            raise goals.GoalError("Сначала выберите проверяемый вариант", "bad_report")
        if "advance" in report:
            if type(report["advance"]) is not bool or research["verdict"] == "inconclusive":
                raise goals.GoalError("Переход требует определённого вывода", "bad_report")
            research["advance"] = report["advance"]
        if "candidate_economics" in report:
            individual = economic_evaluator.evaluate(report["candidate_economics"], refs)
            if not individual or individual["basis"] != "actual":
                raise goals.GoalError("Нужна фактическая прибыль варианта", "bad_report")
            research["candidate_economics"] = individual
    checks = report.get("source_checks", [])
    if not isinstance(checks, list) or len(checks) > 20:
        raise goals.GoalError("Допустимо до 20 сверок источников", "bad_report")
    research["source_checks"] = []
    for pair in checks:
        if (not isinstance(pair, dict) or type(pair.get("confirmed")) is not bool
                or pair.get("source") == pair.get("ref")
                or any(pair.get(k) not in refs or pair[k].startswith("task:") for k in ("source", "ref"))):
            raise goals.GoalError("Для сверки нужны два разных источника и вывод", "bad_report")
        research["source_checks"].append({k: pair[k] for k in ("source", "ref", "confirmed")})
    task = store.read_task(evaluation["task_id"]) or {}
    if task.get("status") != "in_progress" or not evaluation.get("task_id"):
        raise goals.GoalError("Отчёт нужно сдать до завершения своей задачи", "stale_iteration")
    if any(not ref.startswith(("task:", "file:", "https://", "http://", "metrics:")) for ref in refs):
        raise goals.GoalError("Укажите файл, адрес источника или ссылку на метрику", "bad_evidence")
    if run["program"]["method"] in ("tool", "prototype") and research["verdict"] == "supported":
        artifact = report.get("artifact")
        if artifact not in refs or not artifact.startswith("file:") or not os.path.isfile(artifact[5:]):
            raise goals.GoalError("Для инструмента или прототипа нужен файл с кодом", "bad_evidence")
        research["artifact"] = artifact
    attempt = task.get("attempts", 0)
    review_count = task.get("auto_review_count", 0)
    old = run.get("pending") or {}
    if old.get("attempt") == attempt and old.get("review_count") == review_count:
        raise goals.GoalError("Отчёт этой попытки уже ожидает проверки", "stale_iteration")
    run["pending"] = dict(evaluation=evaluation, research=research, economics=economy,
                          actor=actor, attempt=attempt, review_count=review_count)
    run["stage"] = goals.RUN_VERIFYING
    run["next_action"] = "Жду независимую проверку измерений, источников и вывода"
    run["stage_since"] = goals._now_iso()
    doc["revision"] += 1
    goals._append(doc, "research_submitted", actor, evaluation["task_id"])
    return goals._view(doc)


def _record_path(doc, task_id):
    return goals._goals_dir() / doc["goal_id"] / (task_id + ".json")


def history(doc: dict, ids: list | None = None) -> list:
    if ids is None:
        ids = doc["run"]["program"]["reports"]
    try:
        return [json.loads(_record_path(doc, tid).read_text(encoding="utf-8")) for tid in ids]
    except (OSError, ValueError) as exc:
        raise goals.GoalError("Архив исследований недоступен. Проверьте файлы отчётов.",
                              "history_unavailable") from exc


def fingerprint(pending: dict) -> str:
    return hashlib.sha256(json.dumps(pending, sort_keys=True).encode()).hexdigest()


def review_fingerprint(task: dict) -> str:
    gid = next((t for t in task.get("tags", []) if t.startswith("g-")), "")
    try:
        pending = (goals.get_goal(gid).get("run") or {}).get("pending") or {}
    except goals.GoalError:
        return ""
    if pending.get("evaluation", {}).get("task_id") != task["id"]:
        return ""
    return fingerprint(pending)


def accept(doc: dict, task: dict) -> None:
    """Принимается только текущая версия с независимой проверкой."""
    run = doc["run"]
    state = run["program"]
    pending = run["pending"]
    evaluation = pending["evaluation"]
    tid = task["id"]
    full = results.read_result_full(tid) or {}
    meta = full.get("meta") or {}
    from server import review
    reviewer = review._agent_base(meta.get("verified_by"))
    author = review._agent_base(meta.get("saved_by"))
    rt = store.read_task(meta["review_task_id"]) if meta.get("review_task_id") else None
    if (pending["attempt"] != task.get("attempts", 0) or tid != evaluation["task_id"]
            or not reviewer or not author or author == reviewer
            or (pending["actor"] != "owner" and review._agent_base(pending["actor"]) != author)
            or not rt or rt.get("status") != "done" or rt.get("review_of") != tid
            or rt.get("goal_report_hash") != fingerprint(pending) or not review._review_matches(rt, full)
            or (full.get("result") or {}).get("outcome") != "verified"
            or meta.get("reviewed_version") != meta.get("version")
            or meta.get("reviewed_attempt_id") != meta.get("attempt_id")
            or meta.get("evidence_problems")):
        raise goals.GoalError("Нужна независимая проверка текущей версии отчёта и источников",
                              "review_required")
    goals._validate_evidence(evaluation["evidence_refs"])
    record = dict(task_id=tid, method=state["method"], candidate=state.get("candidate"),
                  hypothesis=evaluation["report"]["hypothesis"],
                  finding=evaluation["report"]["finding"], at=goals._now_iso(),
                  refs=evaluation["evidence_refs"], economics=pending["economics"],
                  verified_by=reviewer, review_task_id=rt["id"], version=meta["version"],
                  **pending["research"])
    records = history(doc) + [record]
    from server import research_models
    models = research_models.load(doc["goal_id"]).get("models", {})
    record["progress_kind"] = evaluation["progress_kind"]
    if record["progress_kind"] == "flat" and (
            (record["candidate"] and record["verdict"] != "inconclusive") or record.get("artifact")):
        record["progress_kind"] = "finding"
    queue, stats = opportunity_finder.rank(records, run.get("adapt_actions", []), models=models)
    state["queue"] = queue[:10]
    if len(queue) > 10 and all(i["score"] is not None for i in state["queue"]):
        unpriced = next((i for i in queue if i["score"] is None), None)
        if unpriced:
            state["queue"].append(unpriced)
    stats["reviewed"] = len(records)
    stats["rejected"] = sum(r["verdict"] == "rejected" for r in records)
    stats["tools"] = sum(r["method"] == "tool" and r["verdict"] == "supported" for r in records)
    stats["prototypes"] = sum(r["method"] == "prototype" and r["verdict"] == "supported" for r in records)
    stats["algorithms"] = sum(r["method"] == "algorithm" for r in records)
    if record["progress_kind"] == "flat" and stats["explored"] > state["stats"].get("explored", 0):
        record["progress_kind"] = "finding"
    evaluation["progress_kind"] = record["progress_kind"]
    state["stats"] = stats
    state["lessons"] = [dict(method=r["method"], lesson=r["lesson"], task_id=r["task_id"])
                        for r in records if r.get("lesson") and r["verdict"] != "inconclusive"][-5:]
    state["tools"] = [dict(title=r["hypothesis"], artifact=r["artifact"], task_id=r["task_id"])
                      for r in records if r.get("artifact") and r["method"] == "tool"][-8:]
    state["failures"] = [dict(hypothesis=r["hypothesis"], reason=r["finding"], task_id=r["task_id"])
                         for r in records if r["verdict"] == "rejected"][-6:]
    state["economics"] = economic_evaluator.latest(records)
    state["recent"] = [{k: row[k] for k in ("hypothesis", "finding", "verdict", "method")}
                       for row in records[-5:]]
    state["reports"].append(tid)
    state["next_at"] = record["not_before"]
    # Новые формулировки сами по себе не оправдывают бессрочный расход лимита.
    if len(records) >= 3 and all(r["verdict"] == "inconclusive" for r in records[-3:]):
        evaluation["report"]["question"] = (evaluation["report"].get("question") or
            "Три проверки подряд не дали определённого результата. Какой источник можно добавить "
            "или какое ограничение уточнить? Последний вывод — " + record["finding"][:240])
    store.atomic_write_text(_record_path(doc, tid), json.dumps(record, ensure_ascii=False))
    run.pop("pending")
    evaluation["passed"] = evaluation["passed"] and record["verdict"] == "supported"
    target = doc["program"].get("monthly_profit")
    if target:
        actual = state["economics"].get("actual") or {}
        evaluation["passed"] = bool(evaluation["passed"] and actual.get("net", -1) >= target
                                    and actual.get("month") == economic_evaluator.closed_month())
    evaluation["reviewed_by"] = reviewer
    run["warning"] = ""
    goals._commit_evaluation(doc, evaluation, pending["actor"])


def due(doc: dict, now: datetime) -> str:
    """Только явно выбранная программа получает новый период. Общие лимиты сохраняются."""
    state = doc["run"]["program"]
    dates = [state["next_at"]] if state.get("next_at") else []
    for prefix, limit, seconds in (("day", doc["program"]["daily_tasks"], 86400),
                                    ("window", doc["max_iterations"], goals.GLOBAL_WALLCLOCK_S)):
        start = datetime.fromisoformat(state[prefix + "_start"])
        end = start + timedelta(seconds=seconds)
        if end <= now:
            state[prefix + "_start"] = now.isoformat()
            state[prefix + "_used"] = 0
            if prefix == "window":
                doc["run"]["window_started_at"] = now.isoformat()
        elif state[prefix + "_used"] >= limit:
            dates.append(end.isoformat())
    return max((d for d in dates if datetime.fromisoformat(d) > now), default="")


def choose(doc: dict) -> dict:
    state = doc["run"]["program"]
    queue = state["queue"]
    # Периодический обзор защищает от зацикливания на одной группе вариантов.
    count = len(state["reports"])
    if not queue or count % 4 == 0:
        return dict(action="RESEARCH", method="discovery",
                    focus="Найти новые направления, проверить спрос и сравнить с уже изученными подходами")
    item = queue[0]
    # У вариантов без оценок должен быть шанс на дешёвую проверку.
    if count % 4 == 3:
        item = next((i for i in queue if i["score"] is None), item)
    return dict(action="BUILD_TOOL" if item["kind"] == "tool" else "CHANGE_HYPOTHESIS",
                method=item["kind"], focus=item["title"], candidate=item,
                importance="high" if (item["score"] or 0) > 0 and item["wins"] else "normal")


def priority(doc: dict) -> float:
    """Ожидаемый эффект на час для следующего шага с поправкой на расход лимита."""
    run = doc.get("run") or {}
    if not run.get("program") or run["stage"] != goals.RUN_PLANNED:
        return 0.
    candidate = choose(doc).get("candidate") or {}
    return (candidate.get("score") or 0.) / (1 + run["program"]["day_used"])


def summary(doc: dict) -> dict:
    state = (doc.get("run") or {}).get("program")
    if not state:
        return {}
    return dict(settings=doc["program"], tools=state.get("tools", []), summaries=state.get("summaries", [])[-12:], **{k: state[k] for k in (
        "queue", "stats", "economics", "recent", "next_at", "day_used", "window_used",
        "method", "roadmap")})


def checkpoint(doc: dict) -> None:
    """Ежемесячная сводка на фактах. Долгое ожидание не блокирует отчёт."""
    run = doc["run"]
    state = run["program"]
    now = datetime.now(timezone.utc)
    if datetime.fromisoformat(state["roadmap"][0]["at"]) > now:
        return
    records = history(doc)
    while state["roadmap"] and datetime.fromisoformat(state["roadmap"][0]["at"]) <= now:
        point = state["roadmap"].pop(0)
        since = (state.get("summaries") or [{"at": run["started_at"]}])[-1]["at"]
        rows = [r for r in records if since <= r["at"] < point["at"]]
        state.setdefault("summaries", []).append(dict(
            at=point["at"], reviewed=len(rows), rejected=sum(r["verdict"] == "rejected" for r in rows),
            tools=sum(r["method"] == "tool" and r["verdict"] == "supported" for r in rows),
            algorithms=sum(r["method"] == "algorithm" for r in rows),
            prototypes=sum(r["method"] == "prototype" and r["verdict"] == "supported" for r in rows),
            sales=sum(i["kind"] == "sales" and not i["rejected"] for r in rows for i in r["opportunities"]),
            opportunities=len({i["title"] for r in rows for i in r["opportunities"]}),
            economics=economic_evaluator.latest(rows)))
    if not state["roadmap"]:
        state["roadmap"] = roadmap(now, doc["program"]["months"])
    last = state["summaries"][-1]
    doc["revision"] += 1
    goals._append(doc, "monthly_report", "goal-loop",
                  f"Проверок за месяц — {last['reviewed']}, отклонено — {last['rejected']}.")
    goals._emit("GOAL_MONTHLY_REPORT", doc["goal_id"], dict(title=doc["title"], **last))
