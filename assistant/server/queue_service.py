"""Сервис очереди: жизненный цикл задачи и история переходов.

Здесь собраны операции, которые раньше были размазаны по API/runner/leases.
История переходов хранится во frontmatter задачи (`history`) и отображается
в UI/диагностике; backoff и dead-letter защищают от бесконечных перезапусков.
"""
from __future__ import annotations

from datetime import datetime, timedelta, timezone

from server import audit, config, leases, orchestrator, plan, store, workflow


def open_tasks() -> list[dict]:
    # is_parent — по уже распарсенной карточке: раньше на каждую открытую
    # задачу файл перечитывался заново (двойной скан на каждый тик health/
    # автопилота; фикс 23.10)
    # Фаза 2 (T384): этапы workflow с невыполненными зависимостями
    # (stage_deps) очереди не выдаются — эквивалент BLOCKED.
    return [t for t in store.list_tasks(status="open") if not plan.is_parent(t)
            and workflow.is_runnable(t)]


def _ready(t: dict, now: datetime | None = None) -> bool:
    now = now or datetime.now(timezone.utc)
    raw = t.get("next_claim_after")
    if not raw:
        return True
    try:
        return store.parse_dt(raw) <= now
    except (ValueError, TypeError):
        return True


def _lease_live_held(task_id: str) -> bool:
    """Расинхрон «файл open + живая аренда»: задача отдаётся next/peek, но
    claim на ней даёт LeaseHeld — цикл агента, увидев задачу, молотит
    health→next→claim без пауз (28.10 T294: 11 339 холостых 409/ч;
    29.10 T314: 14 574 за два окна). Такие задачи из очереди не выдаём:
    пусть аренду снимет sweep/release, тогда статус и аренда снова синхронны.
    """
    try:
        return not leases.stale(task_id) and leases.info(task_id) is not None
    except Exception:
        return False


def ready_tasks(exclude: set[str] | None = None) -> list[dict]:
    skip = exclude or set()
    tasks = store.list_tasks()
    active_by_skill: dict[str, int] = {}
    for task in tasks:
        skill = str(task.get("skill") or "")
        if skill and task.get("status") == "in_progress":
            active_by_skill[skill] = active_by_skill.get(skill, 0) + 1
    limits: dict[str, int] = {}
    for skill in active_by_skill:
        try:
            meta = store.read_skill(skill) or {}
            limits[skill] = max(1, int(meta.get("max_concurrent") or 1))
        except (OSError, TypeError, ValueError):
            limits[skill] = 1
    # t.get("id"): битая/недописанная карточка задачи без id (гонка создания или
    # частичная запись) роняла next/health целиком с KeyError: 'id' (24.10, 2× в
    # server.log) — вместо «у всех пропала очередь» тихо пропускаем такой файл.
    return [t for t in tasks
            if t.get("status") == "open" and not plan.is_parent(t)
            if t.get("id") and t["id"] not in skip and _ready(t)
            and (not t.get("skill") or
                 active_by_skill.get(str(t["skill"]), 0) <
                 limits.get(str(t["skill"]), 1))
            and not _lease_live_held(t["id"])
            and workflow.is_runnable(t)]


def _history_entry(task_id: str, from_status: str | None, to_status: str,
                   actor: str, reason: str = "") -> dict:
    return {
        "at": store.now_iso(),
        "from": from_status or "",
        "to": to_status,
        "actor": actor,
        "reason": reason[:500],
    }


def append_history(task_id: str, *, from_status: str | None, to_status: str,
                   actor: str, reason: str = "") -> dict:
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    hist = list(t.get("history") or [])
    hist.append(_history_entry(task_id, from_status, to_status, actor, reason))
    return store.update_task(task_id, history=hist[-100:])


def finish_fastpath(task_id: str, *, status: str, result: str) -> bool:
    """Finish the deterministic skill runner through the normal lease lifecycle.

    The caller must have claimed the task as ``fastpath``. Releasing the lease
    while the task is still in_progress prevents another worker from claiming
    it between lease removal and the final status write.
    """
    if status not in ("open", "done", "blocked"):
        raise ValueError("status: open|done|blocked")
    old = store.read_task(task_id)
    if not old or old.get("status") != "in_progress" or old.get("assignee") != "fastpath":
        return False
    if not leases.release(task_id, "fastpath"):
        return False
    fields = {"status": status, "result": (result or "")[:2000],
              "assignee": "", "lease_until": ""}
    if status == "open":
        fails = dict(old.get("agent_fail_at") or {})
        fails["fastpath"] = store.now_iso()
        fields["agent_fail_at"] = fails
        fields["released_open_at"] = store.now_iso()
        fields["next_claim_after"] = None
    task = store.update_task(task_id, **fields)
    append_history(task_id, from_status="in_progress", to_status=status,
                   actor="fastpath", reason=result[:200] or "skill script")
    store.append_log(task_id, f"✔ fastpath завершил: {status}"
                              + (f" — {result[:200]}" if result else ""))
    audit.record("task.release", actor="fastpath", resource=task_id,
                 result=status, reason=(result or "")[:200])
    if status == "done":
        if task.get("skill") and result:
            try:
                store.append_experience(task["skill"], task_id, result)
            except (KeyError, OSError, ValueError):
                pass
        from server import learning
        learning.record_outcome(task, "fastpath", "done")
        orchestrator.record_result("fastpath", task, "done")
    return True


def _agent_failed_recently(t: dict, agent: str) -> bool:
    """Персональный cooldown агента на задачу после его же неудачи (release
    со status=open): не даём циклам дербанить задачу по кругу — пусть берут
    другие агенты или истечёт пауза AGENT_FAIL_COOLDOWN_S."""
    raw = (t.get("agent_fail_at") or {}).get(agent) \
        if isinstance(t.get("agent_fail_at"), dict) else None
    if not raw:
        return False
    try:
        dt = store.parse_dt(raw)
    except (ValueError, TypeError):
        return False
    cooldown = int(getattr(config, "AGENT_FAIL_COOLDOWN_S", 300))
    return (datetime.now(timezone.utc) - dt).total_seconds() < cooldown


def next_for(agent: str, caps: set[str], *, lease_s: int | None = None,
             exclude: set[str] | None = None, pid: int | None = None,
             peek: bool = False) -> dict | None:
    skip = exclude or set()
    ready = [t for t in ready_tasks(exclude=skip)
             if not _agent_failed_recently(t, agent)]
    task = orchestrator.select_task(ready, agent, caps)
    if task is None:
        return None
    # peek: показать задачу без захвата (сухой next). Нужен циклам агентов:
    # сначала смотрим, ЕСТЬ ли работа, потом проверяем работоспособность
    # агента (probe) и только затем захватываем аренду — неработоспособный
    # агент больше не держит задачу 90 секунд и не дёргает «взял/вернул»
    # (25.10, владелец: «алгоритм взятия задач полностью переделать»).
    if peek:
        return read_card(task["id"])
    for t in [task]:
        try:
            # pid агента (не сервера!): иначе stale-детект аренды видит
            # живой uvicorn вместо умершего цикла и задача висит весь TTL
            # (инцидент 24.10, T221 залипла на 30 мин после падения headless)
            lease = leases.claim(t["id"], agent, lease_s=lease_s, pid=pid)
        except (leases.LeaseHeld, leases.TooManyAttempts):
            continue
        from_status = t.get("status")
        append_history(t["id"], from_status=from_status, to_status="in_progress",
                       actor=agent, reason="claim")
        card = read_card(t["id"])
        store.append_log(t["id"], f"▶ Задачу взял агент «{agent}» "
                                  f"(lease до {lease.get('lease_until')})")
        audit.record("task.claim", actor=agent, resource=t["id"],
                     result="in_progress")
        return {**card, "lease": {k: lease[k] for k in
                                  ("agent", "started", "lease_until")}}
    return None


def read_card(task_id: str) -> dict:
    from server import scoring
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    prio, reason = scoring.compute_score(t)
    return {**t, "priority": prio, "score_reason": reason}


def mark_backoff(task_id: str, agent: str = "unknown") -> None:
    """После потери lease даём задаче exponential backoff."""
    t = store.read_task(task_id)
    if not t:
        return
    attempts = max(1, int(t.get("attempts") or 1))
    base = max(5, int(getattr(config, "LEASE_BACKOFF_BASE_S", 30)))
    maximum = max(base, int(getattr(config, "LEASE_BACKOFF_MAX_S", 3600)))
    delay = min(maximum, base * (2 ** max(0, attempts - 1)))
    next_at = datetime.now(timezone.utc) + timedelta(seconds=delay)
    store.update_task(task_id, next_claim_after=store.fmt_dt(next_at))
    store.append_log(task_id, f"⏳ backoff {delay} c после потери lease ({agent})")


def sweep() -> list[str]:
    touched = leases.sweep()
    for tid in touched:
        t = store.read_task(tid) or {}
        if t.get("status") in ("open", "blocked"):
            append_history(tid, from_status="in_progress", to_status=t["status"],
                           actor=str(t.get("assignee") or "lease-sweep"),
                           reason="lease expired")
        if t.get("status") == "open":
            mark_backoff(tid, str(t.get("assignee") or "unknown"))
        if t.get("status") == "blocked":
            orchestrator.record_result(str(t.get("assignee") or "unknown"), t, "blocked")
    # Призрачные аренды (T044 от 18.10, зависла >2 суток): задача в
    # in_progress с истёкшим lease_until, но каталог аренды уже исчез —
    # leases.sweep() ходит только по каталогам и такие никогда не видит.
    # Подчищаем: возвращаем в очередь тем же путём, что и обычный sweep.
    for t in store.list_tasks(status="in_progress"):
        tid = str(t.get("id") or "")
        if not tid or leases._dir(tid).exists():
            continue
        # грейс 120 c: lease_until пишется без микросекунд, сразу после claim
        # «свежая» аренда формально уже «в прошлом» — не трогаем.
        # parse_dt("") бросает ValueError: задача in_progress с пустым
        # lease_until (сбой fastpath/частичный claim) роняла ВЕСЬ тик sweep'а
        # исключением — призрачные аренды никогда не чистились, задача висела
        # в очереди часами (27.10, T264 простояла 05:05→09:37). Битый/пустой
        # штамп считаем просроченным: чистим, а не умираем.
        try:
            lease_expired = store.parse_dt(str(t.get("lease_until") or "")) < \
                datetime.now(timezone.utc) - timedelta(seconds=120)
        except (ValueError, TypeError):
            lease_expired = True
        if not lease_expired:
            continue
        store.update_task(tid, status="open", assignee="", lease_until="")
        store.update_task(tid, released_open_at=store.now_iso(), next_claim_after=None)
        append_history(tid, from_status="in_progress", to_status="open",
                       actor=str(t.get("assignee") or "lease-sweep"),
                       reason="lease expired (lease-каталог отсутствовал)")
        mark_backoff(tid, str(t.get("assignee") or "unknown"))
        touched.append(tid)
    return touched
