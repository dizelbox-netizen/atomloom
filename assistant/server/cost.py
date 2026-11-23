"""Полная стоимость и скорость поручения (assistant-013, волна 0, T740).

Счётчик цены результата: связывает task -> attempt -> model/tool call ->
result по уже существующей телеметрии (без новых инструментов):
- время — из истории задач (frontmatter history: claim/release/PATCH);
- токены/модель — из логов o3-прокси (scripts/llm-usage.py): duration,
  cache_write, tool_calls, X-Stainless-Retry-Count (T740);
- неизвестные части (CLI-токены вне атрибуции сессии) показываются как
  unknown, а не нулём — «происхождение затрат объяснимо, неизвестное видно».

Разбивка времени: очередь (open), решение (in_progress), ожидание владельца
(blocked/beta). Модельное время — подмножество решения; остаток решения —
инструменты и локальная работа CLI.
"""
from datetime import datetime, timezone

# Статусы, время которых относим на фазы. Терминальные (done/dropped/
# archived) времени не добавляют.
_QUEUE = set(("open", "scheduled"))
_WORK = set(("in_progress",))
_OWNER = set(("blocked", "beta", "waits_owner"))
_DONE = set(("done", "dropped", "archived"))


def _parse_dt(s):
    try:
        value = datetime.fromisoformat(str(s).replace("Z", "+00:00"))
        if value.tzinfo is not None:
            value = value.astimezone(timezone.utc)
        return value.replace(tzinfo=None)
    except (ValueError, TypeError):
        return None


def time_breakdown(history, created, status, now):
    """Фазы времени задачи по истории статусов.

    Интервал [событие i, событие i+1) классифицируется статусом, который
    событие i УСТАНОВИЛО (поле to): claim (to=in_progress) -> работа,
    release to=open -> очередь, to=blocked/beta -> ожидание владельца,
    терминальные — время не добавляют. До первого события — «open» от
    created. Возвращает (фазы, попытки): фазы — суммарные секунды,
    попытки — интервалы работы поагентно."""
    now = _parse_dt(now) or datetime.now(timezone.utc).replace(tzinfo=None)
    phases = dict(queue_s=0.0, work_s=0.0, owner_wait_s=0.0, review_s=0.0, unknown_s=0.0)
    attempts = []
    state, t = "open", _parse_dt(created)
    cur = None
    events = history or []
    if isinstance(events, str):
        import json as _json
        try:
            events = _json.loads(events)
        except ValueError:
            events = []
    if not isinstance(events, list):
        events = []
    events = sorted((ev for ev in events if isinstance(ev, dict)
                     and _parse_dt(ev.get("at")) is not None
                     and _parse_dt(ev["at"]) <= now), key=lambda ev: _parse_dt(ev["at"]))
    if not events and status not in _QUEUE:
        state = "unknown"
    t = t or (_parse_dt(events[0]["at"]) if events else now)
    for ev in events + [None]:
        nxt = _parse_dt(ev["at"]) if ev else now
        nxt = max(t, min(nxt, now))
        dur = max(0.0, (nxt - t).total_seconds())
        if state in _QUEUE:
            phases["queue_s"] += dur
        elif state in _WORK:
            phases["work_s"] += dur
        elif state in _OWNER:
            phases["owner_wait_s"] += dur
        elif state == "review":
            phases["review_s"] += dur
        elif state not in _DONE:
            phases["unknown_s"] += dur
        if ev is None:
            if cur is not None:
                cur["end"] = nxt.isoformat(sep=" ")
            break
        to = str(ev.get("to") or "")
        new_attempt = to in _WORK and (state not in _WORK or ev.get("reason") == "claim")
        if cur is not None and (to and to not in _WORK or new_attempt):
            cur["end"] = nxt.isoformat(sep=" ")
            cur = None
        if new_attempt:
            cur = dict(agent=str(ev.get("actor") or ""), run_id=ev.get("run_id"),
                       start=nxt.isoformat(sep=" "), end=None, wall_s=0.0)
            attempts.append(cur)
        if to:
            state = to
        t = nxt
    # попытка без конца (задача in_progress сейчас) — закрыть на now
    for a in attempts:
        if a["end"] is None:
            a["end"] = now.isoformat(sep=" ")
        s, e = _parse_dt(a["start"]), _parse_dt(a["end"])
        a["wall_s"] = max(0.0, (e - s).total_seconds()) if s and e else 0.0
    return phases, attempts


def _blank_tokens():
    return dict(requests=0, input=0, output=0, cache_read=0, cache_write=0,
                model_s=0.0, errors=0, retries=0, tool_calls=0, cache_absent=0)


def _add_tokens(acc, r):
    acc["requests"] += 1
    acc["input"] += r.get("in") or 0
    acc["output"] += r.get("out") or 0
    acc["cache_read"] += r.get("cache") or 0
    acc["cache_write"] += r.get("cache_w") or 0
    # прокси пишет поля кэша не для всех моделей — где полей нет, кэш
    # «неизвестен» (не ноль); считаем такие запросы отдельно
    if not r.get("cache_seen") and not (r.get("cache") or r.get("cache_w")):
        acc["cache_absent"] += 1
    acc["model_s"] += r.get("duration") or 0.0
    if r.get("status") != 200:
        acc["errors"] += 1
    if r.get("retry"):
        acc["retries"] += 1
    acc["tool_calls"] += r.get("tool_calls") or 0


def model_breakdown(task_id, attempts, reqs):
    """Токены и модельное время по попыткам задачи.

    Атрибуция — по сессиям (r['task'] от llm-usage.assign_tasks); запросы
    ОКНА попытки того же CLI без атрибуции сессии = unknown этой попытки
    (CLI-токены вне атрибуции не равны нулю). Возвращает
    (tokens, unknown, per_attempt); в unknown.agents — CLI-агенты, чьи
    запросы остались неатрибутированными (T1166: подпись unknown агентом)."""
    tokens, unknown = _blank_tokens(), _blank_tokens()
    unknown_agents = set()   # T1166: агенты неатрибутированных запросов окна
    # сессия — первичный источник атрибуции: считаем ВСЕ запросы задачи,
    # включая выпадающие из окон попыток (история неточнее прокси-лога)
    for r in reqs:
        if r.get("task") == task_id:
            _add_tokens(tokens, r)
    per_attempt = []
    for a in attempts:
        s, e = _parse_dt(a["start"]), _parse_dt(a["end"])
        pa, pa_unknown = _blank_tokens(), _blank_tokens()
        base = (a.get("agent") or "").split("#")[0]
        if s and e:
            for r in reqs:
                dt = _parse_dt(r.get("dt"))
                if dt is None or not (s <= dt < e):
                    continue
                if r.get("task") == task_id:
                    _add_tokens(pa, r)
                elif not r.get("task") and r.get("agent") == base:
                    # запрос окна без сопоставленной сессии — неизвестная часть
                    _add_tokens(pa_unknown, r)
                    _add_tokens(unknown, r)
                    unknown_agents.add(str(r.get("agent") or "unknown"))
        a["model_s"] = round(pa["model_s"], 1)
        per_attempt.append(dict(agent=a["agent"], start=a["start"], end=a["end"],
                                tokens=pa, unknown=pa_unknown))
    unknown["agents"] = sorted(unknown_agents)
    return tokens, unknown, per_attempt


def task_cost(task, reqs, windows, now=None):
    """Полная карточка стоимости задачи (assistant-013).

    task — meta из store.read_task; reqs — запросы прокси (llm-usage,
    уже после assign_tasks); windows — окна claim->release. Историческая
    задача без окон в прокси-логе даёт нули в токенах — происхождение
    затрат объяснимо пустотой источника, а не ошибкой."""
    if now is None:
        now = datetime.now(timezone.utc).replace(tzinfo=None)
    now = _parse_dt(now) or datetime.now(timezone.utc).replace(tzinfo=None)
    updated = _parse_dt(task.get("updated"))
    if task.get("status") in _DONE and updated:
        now = min(now, updated)
    tid = task.get("id") or ""
    phases, attempts = time_breakdown(history=task.get("history"),
                                      created=task.get("created"),
                                      status=task.get("status"), now=now)
    tokens, unknown, per_attempt = model_breakdown(tid, attempts, reqs)
    from server import checkpoints, execution
    observed = execution.status(tid, run_limit=None) if tid else {"runs": [], "totals": {}, "usage_known": False}
    engine_s = observed["totals"].get("model_s", 0.0)
    proxy_engine_s = sum((r.get("duration") or 0.0) for r in reqs
                         if r.get("task") == tid and r.get("agent") == "engine")
    proxy_other_s = max(0.0, tokens["model_s"] - proxy_engine_s)
    ambiguous_s = sum((r.get("duration") or 0.0) for r in reqs
                      if r.get("task") == tid and not r.get("agent")) if engine_s else 0.0
    model_s = proxy_other_s - ambiguous_s + max(engine_s, proxy_engine_s + ambiguous_s)
    runs = {row["run_id"]: row for row in observed["runs"]}
    for attempt, details in zip(attempts, per_attempt):
        run = runs.get(attempt.get("run_id"))
        if run and (attempt.get("agent") or "").split("#")[0] == "engine":
            start, end = _parse_dt(attempt["start"]), _parse_dt(attempt["end"])
            overlap = sum((r.get("duration") or 0.0) for r in reqs
                          if r.get("task") == tid and r.get("agent") in ("engine", "", None)
                          and (dt := _parse_dt(r.get("dt"))) is not None and start <= dt < end)
            attempt["model_s"] = max(0.0, attempt["model_s"] - overlap) + max(run.get("model_s", 0.0), overlap)
            details["engine_model_s"] = run.get("model_s", 0.0)
        details["run_id"] = attempt.get("run_id")
    # Расчёт использует все попытки; ответ интерфейсу остаётся ограниченным.
    observed["runs"] = observed["runs"][-30:]
    tool_and_other_s = max(0.0, phases["work_s"] - model_s)
    try:
        actions = checkpoints.summary(tid) if tid else {}
        recovery = {"verified_count": actions.get("verified_count", 0),
                    "pending_count": actions.get("pending_count", 0)}
    except checkpoints.CheckpointConflict as error:
        recovery = {"verified_count": 0, "pending_count": 0, "error": str(error)}
    return dict(
        ok=True,
        task_id=tid,
        status=task.get("status"),
        created=task.get("created"),
        time=dict(
            queue_s=round(phases["queue_s"], 1),
            work_s=round(phases["work_s"], 1),
            model_s=round(model_s, 1),
            proxy_model_s=round(tokens["model_s"], 1),
            engine_model_s=round(engine_s, 1),
            ambiguous_model_s=round(ambiguous_s, 1),
            tool_and_other_s=round(tool_and_other_s, 1),
            owner_wait_s=round(phases["owner_wait_s"], 1),
            review_s=round(phases["review_s"], 1),
            unknown_s=round(phases["unknown_s"], 1),
        ),
        attempts=[dict(agent=a["agent"], run_id=a.get("run_id"), start=a["start"], end=a["end"],
                       wall_s=round(a["wall_s"], 1),
                       model_s=round(a.get("model_s") or 0.0, 1))
                  for a in attempts],
        tokens=tokens,
        unknown=unknown,
        per_attempt=per_attempt,
        execution=observed,
        recovery=recovery,
        budget=task.get("execution_budget") or {},
        coverage=dict(proxy_requests=tokens["requests"],
                      unattributed_requests=unknown["requests"],
                      engine_usage_known=observed["usage_known"],
                      model_time_complete=not ambiguous_s and not (engine_s and proxy_engine_s)
                                          and not observed.get("errors"),
                      cli_usage_complete=False,
                      history_available=bool(task.get("history"))),
    )


def pending_summary(tasks, reqs, windows, now=None):
    """Сводка затрат незавершённых/неуспешных задач (assistant-013, шаг 2).

    Незавершённые = не в терминальном статусе: для каждой — карточка
    стоимости; суммарные токены и unknown отдельно. Ограничение вывода —
    50 задач по суммарному input."""
    if now is None:
        now = datetime.now(timezone.utc).replace(tzinfo=None)
    items, total, unk = [], _blank_tokens(), _blank_tokens()
    unk_agents = set()   # T1166: агенты неатрибутированных запросов
    attempts = []
    for t in tasks:
        st = str(t.get("status") or "")
        if st in _DONE:
            continue
        c = task_cost(t, reqs, windows, now=now)
        attempts.extend(c["attempts"])
        items.append(dict(task_id=c["task_id"], status=st,
                          time=c["time"], tokens=c["tokens"],
                          unknown=c["unknown"]))
        for k in total:
            total[k] += c["tokens"][k]
    for request in reqs:
        if request.get("task"):
            continue
        dt = _parse_dt(request.get("dt"))
        if dt is not None and any(
                (a.get("agent") or "").split("#")[0] == request.get("agent")
                and _parse_dt(a["start"]) <= dt < _parse_dt(a["end"]) for a in attempts):
            _add_tokens(unk, request)
            unk_agents.add(str(request.get("agent") or "unknown"))
    unk["agents"] = sorted(unk_agents)
    items.sort(key=lambda x: -(x["tokens"]["input"] + x["unknown"]["input"]))
    return dict(ok=True, count=len(items), items=items[:50],
                total=dict(tokens=total, unknown=unk))
