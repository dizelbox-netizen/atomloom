"""Сервис очереди: жизненный цикл задачи и история переходов.

Здесь собраны операции, которые раньше были размазаны по API/runner/leases.
История переходов хранится во frontmatter задачи (`history`) и отображается
в UI/диагностике; backoff и dead-letter защищают от бесконечных перезапусков.
"""
from __future__ import annotations

from datetime import datetime, timedelta, timezone

from server import agents, audit, config, leases, orchestrator, plan, store, workflow


def open_tasks(snapshot: list[dict] | None = None) -> list[dict]:
    # is_parent — по уже распарсенной карточке: раньше на каждую открытую
    # задачу файл перечитывался заново (двойной скан на каждый тик health/
    # автопилота; фикс 23.10). Родитель с завершёнными подзадачами очереди
    # выдаётся (T775): иначе реоупненный родитель после release open агента
    # зависал open навсегда — циклы его пропускали, а новых подзадач нет.
    # Фаза 2 (T384): этапы workflow с невыполненными зависимостями
    # (stage_deps) очереди не выдаются — эквивалент BLOCKED.
    tasks = snapshot if snapshot is not None else store.list_tasks(status="open")
    return [t for t in tasks
            if t.get("status") == "open" and not (plan.is_parent(t) and plan.has_live_children(t))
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


def ready_tasks(exclude: set[str] | None = None, *, use_snapshot: bool = False) -> list[dict]:
    skip = exclude or set()
    tasks = [t for t in store.list_tasks(queue_order=False, use_snapshot=use_snapshot)
             if t.get("status") in ("open", "in_progress")]
    tasks.sort(key=lambda t: (store.scoring.compute_score(t)[0], t.get("created", "")), reverse=True)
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
            if t.get("status") == "open"
            and not (plan.is_parent(t) and plan.has_live_children(t))
            if t.get("id") and t["id"] not in skip and _ready(t)
            and (not t.get("skill") or
                 active_by_skill.get(str(t["skill"]), 0) <
                 limits.get(str(t["skill"]), 1))
            and not _lease_live_held(t["id"])
            and workflow.is_runnable(t)]


def starved_open_tasks(snapshot: list[dict] | None = None) -> list[dict]:
    """Открытые задачи-«голодранцы» (анализ 20.11, T1346): ни один включённый
    агент не может взять задачу по роутингу runner/needs — например,
    runner=opencode + needs=mcp. Такая задача висит
    open неограниченно долго: её нельзя даже claim-нуть, чтобы отдать
    release blocked. Диагностика для health; решение (снять needs или
    сменить runner) — за владельцем."""
    out = []
    tasks = snapshot if snapshot is not None else store.list_tasks(status="open")
    for t in tasks:
        if t.get("status") != "open":
            continue
        tid = str(t.get("id") or "")
        if not tid or (plan.is_parent(t) and plan.has_live_children(t)):
            continue
        if any(agents.is_enabled(a) and leases.eligible(t, a, orchestrator.caps_for(a))
               for a in orchestrator.known_agents()):
            continue
        out.append(dict(id=tid, runner=str(t.get("runner") or ""),
                        needs=str(t.get("needs") or "")))
    return out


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
                   actor: str, reason: str = "", run_id: str = "", at: str = "") -> dict:
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    hist = list(t.get("history") or [])
    entry = _history_entry(task_id, from_status, to_status, actor, reason)
    if run_id:
        entry["run_id"] = run_id
    if at:
        entry["at"] = at
    hist.append(entry)
    return store.update_task(task_id, history=hist[-100:])


def finish_fastpath(task_id: str, *, status: str, result: str) -> bool:
    """Finish the deterministic skill runner through the normal lease lifecycle.

    The caller must have claimed the task as ``fastpath``. Keep lease removal
    and the final status write under the same locks as claim and recovery.
    """
    if status not in ("open", "done", "blocked"):
        raise ValueError("status: open|done|blocked")
    with leases._LOCK, store._WRITE_LOCK:
        old = store.read_task(task_id)
        if not old or old.get("status") != "in_progress" or old.get("assignee") != "fastpath":
            return False
        # run_id попытки берём из живой аренды (assistant-006): finish_fastpath
        # вызывает тот же процесс, что и claim, — fencing пропустит; без него
        # строгий fencing (аренда с run_id) отклонил бы штатное завершение
        info = leases.info(task_id) or dict()
        if not leases.release(task_id, "fastpath",
                              run_id=str(info.get("run_id") or "")):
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
    failures = t.get("agent_fail_at")
    if not isinstance(failures, dict):
        return False
    base = orchestrator.base_agent(agent)
    now = datetime.now(timezone.utc)
    cooldown = config.AGENT_FAIL_COOLDOWN_S
    for name, timestamp in failures.items():
        if orchestrator.base_agent(name) != base:
            continue
        try:
            if (now - store.parse_dt(timestamp)).total_seconds() < cooldown:
                return True
        except (ValueError, TypeError):
            continue
    return False


def next_for(agent: str, caps: set[str], *, lease_s: int | None = None,
             exclude: set[str] | None = None, pid: int | None = None,
             peek: bool = False) -> dict | None:
    skip = exclude or set()
    # Idle long polls share a short-lived file inventory. Claims still select and
    # validate against fresh files. App writes invalidate the inventory immediately.
    candidates = ready_tasks(exclude=skip, use_snapshot=True) if peek else ready_tasks(exclude=skip)
    ready = [t for t in candidates
             if not _agent_failed_recently(t, agent)]
    for t in orchestrator.ranked_tasks(ready, agent, caps):
        try:
            if peek:
                return read_card(t["id"])
            lease = leases.claim(t["id"], agent, lease_s=lease_s, pid=pid, caps=caps)
        except (KeyError, leases.LeaseHeld, leases.TooManyAttempts):
            # Другой слот успел взять задачу или она изменилась после отбора.
            continue
        from_status = lease.get("from_status") or t.get("status")
        append_history(t["id"], from_status=from_status, to_status="in_progress",
                       actor=agent, reason="claim", run_id=lease.get("run_id") or "")
        card = read_card(t["id"])
        store.append_log(t["id"], f"▶ Задачу взял агент «{agent}» "
                                  f"(lease до {lease.get('lease_until')})")
        audit.record("task.claim", actor=agent, resource=t["id"],
                     result="in_progress")
        return {**card, "lease": {k: lease[k] for k in
                                  ("agent", "started", "lease_until", "run_id")}}
    return None


def read_card(task_id: str) -> dict:
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    return t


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
    from server import loom, loom_repo
    touched = leases.sweep()
    for tid in touched:
        t = store.read_task(tid) or {}
        if loom.is_formula_task(t):
            loom.reconcile_interruption(t)
            continue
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
    # Only installations with formula runs also need open/blocked attempts
    # left by a partial sweep and committed tasks awaiting publication.
    try:
        has_runs = loom_repo.path("runs", "probe").parent.is_dir()
        pending = loom_repo.prepared_ids() if has_runs else set()
    except (loom.LoomError, OSError):
        has_runs, pending = False, set()
    for snapshot in store.list_tasks(status=None if has_runs else "in_progress", queue_order=False):
        tid = str(snapshot.get("id") or "")
        if not tid or tid in touched:
            continue
        if loom.is_formula_task(snapshot):
            status = snapshot.get("status")
            if (status == "in_progress" or snapshot.get("loom_run") in pending
                    or status == "open" and snapshot.get("loom_run")
                    or status == "blocked" and snapshot.get("loom_run")
                    and (not snapshot.get("loom_commit") or snapshot.get("dead_lettered"))
                    and snapshot.get("loom_interrupted") != snapshot.get("run_id")):
                if loom.reconcile_interruption(snapshot):
                    touched.append(tid)
            continue
        if snapshot.get("status") != "in_progress":
            continue
        # release убирает аренду и пишет итог под теми же блокировками.
        # Проверяем свежую карточку, чтобы снимок между этими записями не
        # вернул уже завершённую задачу в очередь.
        with leases._LOCK, store._WRITE_LOCK:
            t = store.read_task(tid)
            if not t or t.get("status") != "in_progress" or leases._dir(tid).exists():
                continue
            try:
                lease_expired = store.parse_dt(str(t.get("lease_until") or "")) < \
                    datetime.now(timezone.utc) - timedelta(seconds=120)
            except (ValueError, TypeError):
                lease_expired = True
            if not lease_expired:
                continue
            if loom.is_formula_task(t):
                continue
            store.update_task(tid, status="open", assignee="", lease_until="",
                              released_open_at=store.now_iso(), next_claim_after=None)
            append_history(tid, from_status="in_progress", to_status="open",
                           actor=str(t.get("assignee") or "lease-sweep"),
                           reason="lease expired (lease-каталог отсутствовал)")
            mark_backoff(tid, str(t.get("assignee") or "unknown"))
            touched.append(tid)
    # T529: backstop — родители, реоупненные уточнением до фикса, висели
    # open вечно (агенты пропускают их по is_parent). Хвостовое уточнение
    # оформляем подзадачей; id идут в touched, чтобы WS увидел обновление.
    try:
        touched.extend(plan.unstrand_reopened_parents())
    except Exception:
        pass
    return touched


def finish_formula(task_id: str, run_id: str, revision: int, *, status: str,
                   summary: str, question: str = "", prepared: dict | None = None) -> dict | None:
    """Fence the deterministic runner before applying any outcome to the task."""
    from server import loom, loom_repo, results
    if status not in {"done", "waits_owner", "blocked", "dropped"}:
        raise ValueError("invalid formula status")
    with loom_repo.LOCK, results._RESULT_LOCK, leases._LOCK, store._WRITE_LOCK:
        task = store.read_task(task_id)
        lease = leases.info(task_id)
        if (not task or task.get("status") != "in_progress"
                or task.get("assignee") != "fastpath" or not lease
                or not run_id or task.get("run_id") != run_id or lease.get("agent") != "fastpath"
                or lease.get("run_id") != run_id or leases.stale(task_id)):
            return None
        if task.get("rev") != revision:
            status, summary, question = "blocked", "Условия задачи изменились", ""
            prepared = None
        if ((prepared or status == "done")
                and not loom.valid_preparation(task, prepared, status)):
            status, summary, question = "blocked", "Не удалось сверить сохранённый результат формулы.", ""
            prepared = None
        entry = _history_entry(task_id, "in_progress", status, "fastpath", "AtomLoom")
        entry["run_id"] = run_id
        # This is the commit point. Keep the lease until the status, attempt,
        # history and digests are durable in a single revision. release() will
        # see an empty assignee and therefore won't create another revision.
        fields = dict(loom_commit=prepared["checksum"] if prepared else None,
                      loom_result=prepared.get("result_digest") if prepared else None)
        if status == "done":
            fields["verification"] = "completed_unverified"
        done = store.update_task(task_id, expected_rev=task["rev"], status=status, result=summary[:2000],
                                 owner_question=question, assignee="", lease_until="",
                                 history=[*(task.get("history") or []), entry][-100:], **fields)
        leases.release(task_id, "fastpath", run_id=run_id)
        store.append_log(task_id, f"AtomLoom · {status}")
        audit.record("task.release", actor="fastpath", resource=task_id, result=status,
                     reason="AtomLoom")
        return done
