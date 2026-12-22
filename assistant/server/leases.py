"""Аренды задач (leases): координация нескольких ИИ-агентов на одной очереди.

Задача берётся атомарно: захват = создание каталога state/leases/<task_id>
(mkdir — атомарен на POSIX), внутри owner.json с владельцем и сроком.
Пока владелец продлевает аренду (heartbeat), другие агенты задачу не
возьмут; протухшая аренда (lease_until в прошлом) снимается sweep'ом —
задача возвращается в open, чтобы её взял кто-то другой. Так падение
агента не подвешивает задачу навсегда (инцидент 04.11, T407/T408: sweep
не сносит аренду по мёртвому pid, пока lease_until жив — pid может
принадлежать короткоживущему процессу-помощнику при живом агенте).

Роутинг возможностей: поле задачи `runner` (claude|opencode|codex|engine|any)
назначает исполнителя, поле `needs` (строка/список токенов, напр. "mcp")
перечисляет требования — агент берёт задачу, только если его возможности
(caps) покрывают needs (eligible()).
"""
from __future__ import annotations

import json
import os
import subprocess
import threading
import time
import uuid
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config, note_kind, procs, store


class LeaseHeld(Exception):
    """Задача занята живым владельцем."""


class TooManyAttempts(Exception):
    """Слишком много неудачных попыток решить задачу (краши агентов)."""


def base_agent(agent: str) -> str:
    """Базовое имя слота (`claude#2` -> `claude`)."""
    name = str(agent or "").strip().lower()
    return name.split("#", 1)[0] if "#" in name else name


def _independent_reviewer(task: dict, agent: str) -> bool:
    """A runner change or takeover must not let another slot review its own work."""
    if task.get("source") != "review" and not task.get("review_of"):
        return True
    author = task.get("review_author")
    if not author and task.get("review_of"):
        # Reviews queued before the author was pinned in the review task.
        from server import results
        try:
            full = results.read_result_full(task["review_of"]) or {}
        except (ValueError, OSError):
            return False
        author = (full.get("meta") or {}).get("saved_by")
    return bool(author and base_agent(author) != base_agent(agent))


# Все мутации аренд (claim/heartbeat/release/sweep) сериализуются этим локом:
# все они идут через процессы сервера (API, runner, headless), поэтому
# in-process блокировки исключают гонки sweep-vs-claim и claim-vs-heartbeat.
# Внешний файловый fallback (mkdir при лежащем сервере) с сервером не
# пересекается по определению — сервер тогда не работает.
_LOCK = threading.RLock()


def _dir(task_id: str) -> Path:
    return config.LEASES / task_id


def _now() -> datetime:
    return datetime.now(timezone.utc)


def _read_owner(task_id: str) -> dict | None:
    p = _dir(task_id) / "owner.json"
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def _write_owner(task_id: str, owner: dict) -> None:
    # Через atomic_write_text (T506, P1-аудит родителя T498): owner.json —
    # горячий файл аренды (claim/heartbeat/release на каждом шаге).
    # Атомарная замена + fsync переживают отключение питания и не оставляют
    # обрывок, который _read_owner прочитала бы как битый JSON (аренда
    # «протухла» без реального истечения).
    store.atomic_write_text(_dir(task_id) / "owner.json",
                            json.dumps(owner, ensure_ascii=False, indent=2))


def _ttl(lease_s: int | None) -> int:
    return int(lease_s) if lease_s and int(lease_s) > 0 else config.LEASE_TTL_S


def _managed_processes_gone(owner: dict) -> bool:
    """Ранний возврат только для локального цикла с известными PID."""
    loop = owner.get("loop_pid") or 0
    worker = owner.get("worker_pid") or 0
    if not loop or not worker or owner.get("host") != _local_host():
        return False
    try:
        if (_now() - store.parse_dt(owner["started"])).total_seconds() < 15:
            return False
    except (KeyError, ValueError, TypeError):
        return False
    return not procs.pid_alive(loop) and not procs.pid_alive(worker)


def stale(task_id: str) -> bool:
    """Аренда протухла: истёк lease_until. Владелец без живого pid обязан
    продлевать heartbeat — тогда аренда живёт; иначе sweep снимет её не
    позднее lease_until."""
    d = _dir(task_id)
    if not d.exists():
        return False
    owner = _read_owner(task_id)
    if not owner:
        return True  # каталог без owner.json — мусор, считаем протухшим
    return _owner_stale(owner)


def _owner_stale(owner: dict) -> bool:
    raw = owner.get("lease_until") or ""
    try:
        if _now() > store.parse_dt(str(raw)):
            return True
    except (ValueError, TypeError):
        return True
    # Мёртвый pid в owner.json НЕ делает аренду протухшей, пока lease_until
    # жив (инцидент 04.11, T407/T408): pid мог принадлежать короткоживущему
    # процессу-помощнику (file-fallback, одноразовый скрипт), а живой агент
    # продолжает решать и может молчать в логе дольше окна активности
    # (фоновые прогоны тестов, долгие LLM-вызовы). Раньше sweep сносил такой
    # каталог по мёртвому pid — задача «испаряется» у работающего агента.
    # Контракт аренды — lease_until: владелец без heartbeat освободит задачу
    # не позднее его истечения; при истечении sweep ещё раз проверит живой
    # лог (_recent_activity в sweep()) и продлит аренду работающему агенту.
    # pid=0 (file-fallback) — явная пометка «живость определяет lease_until»,
    # pid-проверка для него и раньше никогда не выполнялась.
    return _managed_processes_gone(owner)


def _local_host() -> str:
    return os.uname().nodename


def restart_waiting() -> bool:
    """Use the server's own drain marker even if a loop runs in another checkout."""
    try:
        owner, deadline = (config.RUNTIME / "service-restart.pending").read_text("ascii").split()
        return int(deadline) > time.time() and procs.pid_alive(int(owner))
    except (OSError, ValueError, OverflowError):
        return False


def claim(task_id: str, agent: str, *, lease_s: int | None = None,
          pid: int | None = None, caps: set[str] | None = None,
          managed_loop: bool = False, claim_before: int | None = None,
          resume_formula: str | None = None) -> dict:
    """Атомарно захватывает задачу. Бросает LeaseHeld, если занята живым
    владельцем; TooManyAttempts, если попыток решения уже слишком много."""
    agent = (agent or "").strip()
    if not agent:
        raise ValueError("agent required")
    with _LOCK:
        # A timed-out client may already be polling for its next task. A
        # managed slot must never accumulate multiple unattended leases.
        if managed_loop:
            if restart_waiting():
                raise LeaseHeld("Обновление сервера. Повторите запрос после запуска.")
            for held_id, owner in active().items():
                if owner.get("loop_pid") and owner.get("agent") == agent and not owner["stale"]:
                    raise LeaseHeld(f"{agent} уже выполняет {held_id}")
        if base_agent(agent) == "dot":
            if agent != "dot" or managed_loop or caps is None:
                raise LeaseHeld("Dot: нужен отдельный интерактивный исполнитель с явными caps")
            for held_id, owner in active().items():
                if owner.get("agent") == "dot" and not stale(held_id):
                    raise LeaseHeld("Dot уже держит живую аренду")
        task, lease = _claim_lease(task_id, agent, lease_s, pid, caps, managed_loop, claim_before, resume_formula)
        _prepare_claimed_workspace(task_id, task)
        return lease


def _claim_lease(task_id: str, agent: str, lease_s: int | None, pid: int | None,
                 caps: set[str] | None, managed_loop: bool, claim_before: int | None,
                 resume_formula: str | None = None) -> tuple[dict, dict]:
    """Проверяем назначение и сохраняем аренду до следующей правки карточки."""
    with store._WRITE_LOCK:
        task = store.read_task(task_id)
        if not task:
            raise KeyError(task_id)
        # A checkpoint is part of the same formula attempt. Keep the waiting
        # task intact until the lease (including capacity checks) is granted.
        if resume_formula is not None and (
                not resume_formula or agent != "fastpath" or caps is not None or managed_loop
                or task.get("loom_run") != resume_formula or task.get("status") != "waits_owner"):
            raise LeaseHeld(f"{task_id}: ожидание формулы изменилось")
        if agent != "fastpath" and (task.get("formula_pin") or task.get("loom_run")):
            raise LeaseHeld(f"{task_id}: закреплено за AtomLoom")
        if caps is None and not _independent_reviewer(task, agent):
            raise LeaseHeld(f"{task_id}: нужна независимая проверка другим агентом")
        # После peek владелец мог сменить runner или вернуть задачу на ревью.
        if caps is not None:
            if task.get("status") not in ("open", "in_progress"):
                raise LeaseHeld(f"{task_id}: захват закрыт, статус {task.get('status')}")
            if not eligible(task, agent, caps):
                raise LeaseHeld(f"{task_id}: назначение или возможности исполнителя изменились")
        # Прежний статус фиксируется ПОД локом ДО перезаписи: обработчик
        # claim читает задачу уже после update_task(in_progress) и в историю
        # попадал всегда «from: in_progress», даже когда задача была open
        # (T639: reopen через PATCH выглядел как «in_progress → in_progress»).
        from_status = task.get("status")
        if _dir(task_id).exists() and not stale(task_id):
            raise LeaseHeld(f"{task_id} занята живым владельцем")
        # Захват только нерешённых задач: циклы кэшируют id из очереди и могли
        # claim-нуть задачу, уже решённую другим агентом (22.10: opencode
        # перевёл готовые T034/T023 обратно в in_progress). Вернуть решённую
        # в работу можно только через resume (status=open).
        if resume_formula is None and task.get("status") in ("done", "blocked", "waits_owner", "dropped", "archived"):
            raise LeaseHeld(
                f"{task_id} уже {task.get('status')} — захват закрыт; "
                f"вернуть в работу можно уточнением с resume=true")
        if task.get("status") == "in_progress" and not _dir(task_id).exists():
            # Не перехватываем задачу в коротком промежутке между снятием
            # старой lease и записью terminal/open-статуса. Осиротевшую задачу
            # без каталога вернёт в open queue_service.sweep().
            raise LeaseHeld(
                f"{task_id} уже in_progress без lease — дождитесь queue sweep")
        skill = str(task.get("skill") or "")
        if skill:
            skill_meta = store.read_skill(skill) or {}
            try:
                max_concurrent = max(1, int(skill_meta.get("max_concurrent") or 1))
            except (TypeError, ValueError):
                max_concurrent = 1
            active = sum(
                1 for item in store.list_tasks(status="in_progress", queue_order=False)
                if item.get("skill") == skill
                and item.get("status") == "in_progress"
                and item.get("id") != task_id
            )
            if active >= max_concurrent:
                raise LeaseHeld(
                    f"навык {skill} достиг лимита параллельных запусков "
                    f"({active}/{max_concurrent})")
        # Явный release open — добровольный возврат (передача между сессиями,
        # СТОП-гейт постановки), а не краш попытки: компенсируем инкремент
        # этого claim'а независимо от паузы до следующего взятия. Раньше окно
        # было только 120 c — задачи с гейтами, чьи попытки разнесены на
        # минуты, выжигали лимит без единой реальной работы (волна P1/P2
        # 30.11, T1536: 20 задач в dead_lettered).
        # Компенсация стоит ДО проверки лимита (30.11, T1539): иначе задача,
        # выжженная СТОП-гейтами до появления компенсации (dead_lettered при
        # attempts>=MAX и установленном released_open_at), заблокирована
        # навсегда — claim не проходит, компенсация не наступает.
        # Краш-петли это не прячет: sweep при истечении lease
        # released_open_at не ставит — attempts там растёт как прежде.
        attempts = int(task.get("attempts") or 0)
        if resume_formula is not None:
            attempts = max(0, attempts - 1)
        elif str(task.get("released_open_at") or "").strip():
            try:
                store.parse_dt(str(task.get("released_open_at")))
                attempts = max(0, attempts - 1)  # компенсируем этот claim
            except (ValueError, TypeError):
                pass
        if attempts >= config.LEASE_MAX_ATTEMPTS:
            # краш-цикл: задача брошена MAX раз — честно блокируем, чтобы не
            # висела открытой, которую никто не может взять
            store.update_task(task_id, status="blocked",
                              dead_lettered=True,
                              result=f"Слишком много неудачных попыток "
                                     f"({task.get('attempts')}) — снята с исполнения")
            store.append_log(task_id, f"⏱ Слишком много неудачных попыток "
                                      f"({task.get('attempts')}) — задача заблокирована")
            raise TooManyAttempts(
                f"попыток: {task.get('attempts')}, лимит {config.LEASE_MAX_ATTEMPTS}")
        ttl = _ttl(lease_s)
        config.LEASES.mkdir(parents=True, exist_ok=True)
        # Check after waiting for the write lock and eligibility scans.
        if managed_loop and claim_before is not None and time.time() >= claim_before:
            raise LeaseHeld("Истекло время ожидания захвата задачи")
        d = _dir(task_id)
        try:
            d.mkdir()
        except FileExistsError:
            if not stale(task_id):
                raise LeaseHeld(f"{task_id} занята живым владельцем")
            # протухла — сносим и захватываем заново (mkdir после rmtree)
            import shutil
            shutil.rmtree(d, ignore_errors=True)
            try:
                d.mkdir()
            except FileExistsError:
                raise LeaseHeld(f"{task_id} только что захватил другой агент")
        now = _now()
        # Fencing (этап 02, T514): у каждой попытки решения свой Run ID и
        # монотонный номер поколения (generation). Старый процесс, потерявший
        # аренду, при heartbeat/release называет свой run_id — сервер видит,
        # что аренда уже у новой попытки, и отклоняет операцию (409). Совпадения
        # имени агента (claude#1) недостаточно: два процесса одного имени
        # неотличимы без устойчивого идентификатора попытки.
        run_id = uuid.uuid4().hex[:12]
        try:
            gen = int(task.get("lease_gen") or 0) + 1
        except (TypeError, ValueError):
            gen = 1
        owner = {
            "agent": agent,
            "owner_updates_version": note_kind.updates_version(note_kind.owner_updates(task)),
            "run_id": run_id,
            "gen": gen,
            # pid только если его ПЕРЕДАЛ агент (файловый fallback пишет свой).
            # Сервер свой pid подставлять НЕЛЬЗЯ (было os.getpid()): рестарт
            # сервера делал все такие аренды «протухшими» (мёртвый pid) — sweep
            # возвращал задачи в очередь под живыми агентами (инцидент 25.10,
            # T233: рестарт снёс аренду opencode прямо во время решения).
            # pid=0 → stale() пропускает pid-проверку, живость решает lease_until.
            "pid": int(pid) if pid else 0,
            "host": _local_host(),
            "started": store.fmt_dt(now),
            "lease_until": store.fmt_dt(now + timedelta(seconds=ttl)),
        }
        if managed_loop and owner["pid"] > 0:
            owner["loop_pid"] = owner["pid"]
        # attempts уже вычислены выше — с компенсацией добровольного
        # release open, ДО проверки лимита (T1539).
        try:
            _write_owner(task_id, owner)
            store.update_task(task_id, status="in_progress", assignee=agent,
                              lease_until=owner["lease_until"],
                              released_open_at="",
                              next_claim_after=None,
                              lease_gen=gen, run_id=run_id,
                              attempts=attempts + 1)
        except Exception:
            # не смогли обновить файл задачи — отпускаем аренду, чтобы не висела
            import shutil
            shutil.rmtree(d, ignore_errors=True)
            raise
        return task, dict(owner, task_id=task_id, from_status=from_status)


def _prepare_claimed_workspace(task_id: str, task: dict) -> None:
    # assistant-006 (T516 -> производственный контур): после захвата
    # регистрируем заявленные задачей пути (пересечения не выдаются
    # очередью — workflow.is_runnable) и создаём worktree, когда задача
    # запросила изоляцию (workspace: worktree). Изоляция — лучшее
    # усилие: ошибка workspace не ломает взятие задачи.
    try:
        from server import workspace as _ws
        paths = task.get("workspace_paths") or []
        if paths:
            reg = _ws.register_paths(task_id, list(paths))
            if reg.get("conflicts"):
                store.append_log(
                    task_id, "⚠ workspace: пути заняты живыми задачами: "
                    + str(reg["conflicts"])[:200])
        if str(task.get("workspace") or "").strip().lower() == "worktree":
            wdir = _ws.prepare_worktree(
                task_id, repo=task.get("workspace_repo") or None)
            if wdir:
                store.update_task(task_id, workspace_dir=str(wdir))
                store.append_log(task_id, "🧩 workspace: изоляция "
                                          "worktree — " + str(wdir))
    except Exception:
        pass


def same_agent(owner_agent: str, agent: str) -> bool:
    """Совпадение агента с допуском базового имени: «opencode» считает
    своей аренду «opencode#1». Суффикс слота добавляет agent-loop.sh,
    а ручные вызовы агента (по документации: agent=opencode) его не знают —
    каждый такой heartbeat/release отбивался 409 и порождал ложные
    «зомби»-алерты владельцу (07.11, T592). Fencing по run_id сохраняется:
    устаревшая попытка по-прежнему отсекается независимо от имени."""
    a, o = (agent or "").strip(), (owner_agent or "").strip()
    return bool(a) and (a == o or o.startswith(a + "#"))


def _check_fencing(owner: dict, run_id: str | None, task_id: str) -> None:
    """Fencing по run_id (T514, assistant-006): переходы аренды (heartbeat,
    release, контрольные точки) обязаны предъявлять идентификатор попытки.
    Устаревший run_id И ПРОПУЩЕННЫЙ обязательный идентификатор отклоняются —
    иначе старый worker с тем же именем БЕЗ run_id мог продлить или завершить
    более новую попытку (аудит 12.11: omitted_run_id_can_renew/
    release_new_attempt = true). owner.json без run_id (файловый fallback,
    mkdir при лежащем сервере) сохраняет прежнее поведение: у такой аренды
    идентификатора нет по определению, проверять нечего (отказ T512/№3 —
    fallback не удалять)."""
    expected = str(owner.get("run_id") or "")
    if not expected:
        return
    if not run_id:
        raise LeaseHeld(
            f"{task_id}: требуется run_id попытки (из ответа claim или "
            f"leases.info) — переходы без идентификатора отклоняются")
    if run_id != expected:
        raise LeaseHeld(
            f"{task_id}: попытка {run_id} устарела — аренда у "
            f"новой попытки {expected}")


def heartbeat(task_id: str, agent: str, *, lease_s: int | None = None,
              pid: int | None = None, run_id: str | None = None,
              worker_pid: int | None = None) -> dict:
    """Продлевает аренду. Если аренды нет — считает, что агент её потерял
    (sweep вернул задачу в очередь): требует повторного claim.
    pid: если передан живой pid (решатель пережил смерть цикла-спавнера —
    29.10, T326: зомби-цикл спавнил headless-агента и умер, свип считал
    живую работу stale по мёртвому pid и отдавал задачу другим) —
    обновляем владельца, иначе осиротевшая аренда роняет решение."""
    with _LOCK:
        owner = _read_owner(task_id)
        if not _dir(task_id).exists() or not owner:
            raise LeaseHeld(f"{task_id}: аренды нет — сделайте claim заново")
        if not same_agent(owner.get("agent"), agent):
            raise LeaseHeld(f"{task_id}: аренда у {owner.get('agent')}")
        # Fencing: попытка без актуального run_id — устаревшая (её аренда
        # истекла и задачу взяли заново). Результаты/heartbeat старой попытки
        # не принимаются, иначе зомби-процесс вечно продлевал бы чужую аренду.
        # Пропущенный идентификатор тоже отклоняется (assistant-006).
        _check_fencing(owner, run_id, task_id)
        ttl = _ttl(lease_s)
        now = _now()
        owner["lease_until"] = store.fmt_dt(now + timedelta(seconds=ttl))
        try:
            new_pid = int(pid) if pid else 0
        except (ValueError, TypeError):
            new_pid = 0
        if new_pid > 0 and new_pid != int(owner.get("pid") or 0):
            owner["pid"] = new_pid  # живой pid решателя важнее исторического
        if owner.get("loop_pid") and type(worker_pid) is int and worker_pid > 0:
            owner["worker_pid"] = worker_pid
        _write_owner(task_id, owner)
        store.update_task(task_id, lease_until=owner["lease_until"])
        return dict(owner, task_id=task_id)


def release(task_id: str, agent: str, *, run_id: str | None = None) -> bool:
    """Снимает свою аренду. Чужую не трогает (False). С run_id: попытка,
    потерявшая аренду (задачу взяли заново), чужую аренду не сносит (False)."""
    with _LOCK:
        d = _dir(task_id)
        if not d.exists():
            return False
        owner = _read_owner(task_id)
        if owner and not same_agent(owner.get("agent"), agent):
            return False
        if owner:
            try:
                _check_fencing(owner, run_id, task_id)
            except LeaseHeld:
                return False  # устаревшая попытка или пропущен run_id:
                # аренда принадлежит новой, чужую не сносим
        import shutil
        shutil.rmtree(d, ignore_errors=True)
        # assistant-006: заявленные задачей пути (workspace-реестр)
        # освобождаются вместе с арендой — этапы-конкуренты снова runnable
        try:
            from server import workspace as _ws
            _ws.release_paths(task_id)
        except Exception:
            pass
        t = store.read_task(task_id)
        if t and t.get("assignee") == agent:
            store.update_task(task_id, assignee="", lease_until="")
        return True


def force_release(task_id: str) -> bool:
    """Снимает аренду без владельца — отменой задачи (cancel владельца).
    Инцидент 03.12 (T2870, T2869): cancel на задаче с живой арендой ставил
    dropped, но каталог аренды оставался; реоупен уточнением возвращал
    задачу в open, а next/claim отказывали («занята живым владельцем») до
    истечения lease_until — очередь молчала. Счётчик попыток и историю не
    трогает: решение задачи не завершалось."""
    with _LOCK:
        d = _dir(task_id)
        if not d.exists():
            return False
        import shutil
        shutil.rmtree(d, ignore_errors=True)
        # assistant-006: заявленные задачей пути (workspace-реестр)
        # освобождаются вместе с арендой — этапы-конкуренты снова runnable
        try:
            from server import workspace as _ws
            _ws.release_paths(task_id)
        except Exception:
            pass
        t = store.read_task(task_id)
        if t:
            store.update_task(task_id, assignee="", lease_until="")
        return True


def info(task_id: str) -> dict | None:
    if not _dir(task_id).exists():
        return None
    owner = _read_owner(task_id)
    if not owner:
        return {"agent": "?", "stale": True, "task_id": task_id}
    return {**owner, "stale": _owner_stale(owner), "task_id": task_id}


def _recent_activity(task_id: str) -> bool:
    """Задача реально в работе: живой лог (state/logs/<id>.log) обновлялся
    недавно. Агент пишет в лог на каждом шаге — это честный признак жизни,
    даже если агент забыл heartbeat (поручение владельца 23.10: задача,
    взятая в работу, блокируется от других процессов; возвращать в очередь
    только если работы НЕТ)."""
    p = config.LOGS / f"{task_id}.log"
    try:
        return (time.time() - p.stat().st_mtime) < config.LEASE_ACTIVITY_S
    except OSError:
        return False


def sweep() -> list[str]:
    """Снимает протухшие аренды, возвращает задачи в open (или blocked после
    лимита попыток). Возвращает id затронутых задач (для WS-событий)."""
    touched: list[str] = []
    if not config.LEASES.exists():
        return touched
    with _LOCK:
        for d in sorted(config.LEASES.iterdir()):
            if not d.is_dir():
                continue
            task_id = d.name
            if not stale(task_id):
                continue
            owner = _read_owner(task_id) or {}
            agent = str(owner.get("agent") or "?")
            # РАБОТА ИДЁТ: живой лог обновляется свежее окна активности —
            # продлеваем аренду вместо возврата в очередь. Иначе задача,
            # взятая в работу, отбиралась бы при каждом протухшем heartbeat
            # (следcsv: тот же агент гоняет её по кругу с бэкоффом).
            processes_gone = _managed_processes_gone(owner)
            if not processes_gone and _recent_activity(task_id):
                try:
                    # продлеваем С run_id владельца (assistant-006): без него
                    # fencing сам бы отклонил продление живой работе
                    heartbeat(task_id, agent,
                              run_id=str(owner.get("run_id") or ""))
                    continue
                except LeaseHeld:
                    pass  # не удалось продлить — снимаем как обычно
            import shutil
            shutil.rmtree(d, ignore_errors=True)
            # защиту от гонки проверяем: пока мы сносили каталог, живой агент
            # мог успеть захватить задачу заново (mkdir) — не трогаем её статус
            if _dir(task_id).exists():
                continue
            task = store.read_task(task_id)
            if not task or task.get("status") != "in_progress":
                continue  # владелец успел завершить — статус не трогаем
            if processes_gone:
                store.append_log(task_id, "Цикл и исполнитель завершились. Аренда снята досрочно.")
            attempts = int(task.get("attempts") or 0)
            if attempts >= config.LEASE_MAX_ATTEMPTS:
                store.update_task(task_id, status="blocked", assignee="",
                                  lease_until="",
                                  dead_lettered=True,
                                  result=f"Lease истекал {config.LEASE_MAX_ATTEMPTS} раз "
                                         f"(последний владелец: {agent}) — снято с исполнения")
                store.append_log(task_id, f"⏱ Lease истёк ({agent}): слишком много "
                                          f"неудачных попыток — задача заблокирована")
            else:
                store.update_task(task_id, status="open", assignee="", lease_until="")
                store.append_log(task_id, f"⏱ Lease истёк ({agent}): задача возвращена "
                                          f"в очередь")
            touched.append(task_id)
    return touched


def active() -> dict[str, dict]:
    """Все живые аренды {task_id: owner} — для health/UI."""
    out: dict[str, dict] = {}
    if not config.LEASES.exists():
        return out
    for d in sorted(config.LEASES.iterdir()):
        if d.is_dir():
            owner = info(d.name)
            if owner:
                out[d.name] = owner
    return out


# --- Роутинг возможностей (needs/runner) -----------------------------------

def _needs_tokens(needs) -> set[str]:
    if isinstance(needs, str):
        raw = needs.replace(";", ",").replace(" ", ",")
        return {t.strip().lower() for t in raw.split(",") if t.strip()}
    if isinstance(needs, (list, tuple)):
        return {str(t).strip().lower() for t in needs if str(t).strip()}
    return set()


def probe_stall_s(agent: str, now: float | None = None) -> float:
    """Длительность ТЕКУЩЕГО probe-простоя агента, сек (0 — не в простое).

    Признаки берём из артефактов цикла agent-loop.sh:
    - `agent-loop-<agent>*.probe-until` в будущем — цикл сейчас в бэкоффе
      после проваленного probe-пинга (журнал причин — T1059);
    - `agent-loop-probe-fails.log` — восстанавливаем по нему, сколько длится
      непрерывная полоса сбоев (записи идут каждый ретрай; разрыв больше
      окна считается концом полосы);
    - свежий `*.ok-until` — probe недавно проходил, значит полоса сбоев
      уже прервана успехом (простоя нет).

    Решение владельца (17.11, T1058): простой дольше PROBE_STALL_TAKEOVER_S
    разрешает другим агентам снимать runner-задачи стоящего агента.
    Квотный бэкофф (исчерпана квота CLI, ретрай раз в 6 ч, в алерте дата
    сброса) takeover НЕ включает: это не транзиентный сбой шлюза, у простоя
    есть известная дата конца, и судьбу задач решает владелец (ревью F001).
    """
    now = time.time() if now is None else now
    # активный бэкофф: хотя бы один слот цикла ждёт перепроверки.
    # Квотный бэкофф отличаем по высоте окна: обычный ретрай <= 600 с
    # (+ пинг до 150 с), квотный — 21600 с; порог 1800 с разделяет их
    # с запасом (ревью F001).
    in_backoff = False
    quota_only = True
    for f in config.RUNTIME.glob(f"agent-loop-{agent}*.probe-until"):
        try:
            pu = float(f.read_text().strip() or 0)
        except (OSError, ValueError):
            continue
        if pu <= now:
            continue
        in_backoff = True
        if pu - now <= _PROBE_QUOTA_MIN_S:
            quota_only = False
    if not in_backoff:
        return 0.0
    if quota_only:
        return 0.0

    entries: list[float] = []  # эпохи сбоев этого агента (любой слот), по возрастанию
    fails = config.LOGS / "agent-loop-probe-fails.log"
    try:
        for line in fails.read_text(encoding="utf-8", errors="replace").splitlines():
            parts = line.split(" ", 2)
            if len(parts) < 2:
                continue
            agent_id, ts = parts[1], parts[0]
            if agent_id != agent and not agent_id.startswith(agent + "#"):
                continue
            try:
                entries.append(datetime.fromisoformat(ts).timestamp())
            except ValueError:
                continue
    except OSError:
        return 0.0
    if not entries:
        return 0.0
    entries.sort()
    last = entries[-1]
    # полоса сбоев оборвана: ретраи не идут дольше окна (цикл ожил или умер)
    if now - last > _PROBE_STALL_GAP_S:
        return 0.0
    # непрерывная полоса: идём с конца, пока разрыв между ретраями мал
    streak_start = last
    for prev in reversed(entries[:-1]):
        if last - prev > _PROBE_STALL_GAP_S:
            break
        streak_start = prev
    # полоса оборвана успехом: probe проходил позже начала полосы
    for f in config.RUNTIME.glob(f"agent-loop-{agent}*.ok-until"):
        try:
            if f.stat().st_mtime >= streak_start:
                return 0.0
        except OSError:
            continue
    return max(0.0, now - streak_start)


# Разрыв между ретраями probe внутри одной полосы сбоев: максимальный бэкофф
# цикла 600 с (+ пинг до 150 с), квотный — 21600 с; окно с запасом.
_PROBE_STALL_GAP_S = max(config.PROBE_STALL_TAKEOVER_S, 6 * 3600) // 2
# Ниже этого окна бэкофф считается обычным ретраем (макс. 600 с + пинг 150 с),
# выше — квотным (21600 с); takeover квоту не включает (ревью F001).
_PROBE_QUOTA_MIN_S = 1800


def longest_probe_stall(agents=None, now: float | None = None) -> tuple[str, float]:
    """Самый долгий ТЕКУЩИЙ probe-простой среди агентов цикла: (агент, сек).
    Пустая строка и 0.0 — простоя нет ни у кого. Признаки простоя — те же,
    что в probe_stall_s (артефакты agent-loop.sh, T1059)."""
    now = time.time() if now is None else now
    best_agent, best_s = "", 0.0
    for a in (agents or config.AGENT_LOOP_AGENTS):
        s = probe_stall_s(a, now=now)
        if s > best_s:
            best_agent, best_s = a, s
    return best_agent, best_s


def probe_storm_alert(now: float | None = None) -> str:
    """Разовый алерт о probe-шторме (2026-11-25-T1418, из анализа T1417).

    Простой очереди из-за probe-бэкоффа невидим в health: loop_alive=True,
    а задачи не берутся часами (ночь 24→25.11 — 13 ч 22 мин). Возвращает
    текст уведомления владельцу, когда какой-то агент стоит в непрерывном
    probe-простое дольше config.PROBE_STORM_ALERT_AFTER_S, иначе "".
    Спам гасится маркером state/runtime/probe-storm-alert.last: повторное
    уведомление не раньше чем через config.PROBE_STORM_ALERT_COOLDOWN_S —
    шторм, начавшийся после паузы длиннее кулдауна, алертуется заново.
    Квотный бэкофф (известная дата сброса квоты) штормом не считается:
    probe_stall_s его уже исключает (ревью F001 к T1058). Отправку делает
    супервизор (_probe_storm_alert_loop в main.py) через notify.notify_all.
    """
    now = time.time() if now is None else now
    agent, stall = longest_probe_stall(now=now)
    if stall < config.PROBE_STORM_ALERT_AFTER_S:
        return ""
    marker = config.RUNTIME / "probe-storm-alert.last"
    try:
        last = float(marker.read_text().strip() or 0)
    except (OSError, ValueError):
        last = 0.0
    if now - last < config.PROBE_STORM_ALERT_COOLDOWN_S:
        return ""
    marker.write_text(str(now), encoding="utf-8")
    mins = int(stall // 60)
    return (f"🚨 Probe-шторм o3-шлюза: агент {agent} не проходит probe уже "
            f"{mins} мин подряд — цикл в бэкоффе, задачи из очереди не "
            f"берутся. Журнал: state/logs/agent-loop-probe-fails.log. "
            f"Повтор этого алерта — не раньше чем через "
            f"{config.PROBE_STORM_ALERT_COOLDOWN_S // 3600} ч.")


def eligible(task: dict, agent: str, caps) -> bool:
    """Может ли агент с возможностями caps взять эту задачу.

    - `runner` задачи (claude|opencode|codex|engine|any) — точное назначение;
      absent/any — кому угодно. Исключение (решение владельца 17.11, T1058):
      runner-задачи агента, стоящего в probe-простое дольше
      PROBE_STALL_TAKEOVER_S, может снять другой агент — ночные сбои
      o3-шлюза больше не держат очередь до утра. Takeover НЕ открывает
      очередь движку (engine подзадачи больших задач, очередь не разбирает —
      ревью F002).
    - `needs` (напр. "mcp") — все токены должны входить в caps агента
      (в т.ч. при снятии runner: без нужной возможности чужую задачу
      не берём).
    """
    runner = str(task.get("runner") or "").strip().lower()
    slot_base = base_agent(agent)
    if not _independent_reviewer(task, agent):
        return False
    # Локальный исполнитель уже управляет этой задачей. Простой ИИ-агентов
    # не даёт им права перехватывать вызовы и повторять побочные эффекты.
    if task.get("formula_pin") or task.get("loom_run") or runner == "fastpath":
        return agent == "fastpath"
    if slot_base == "dot":
        # Метка карточки остаётся codex; права и идентификатор Dot независимы.
        have = {str(c).strip().lower() for c in (caps or []) if str(c).strip()}
        return agent == "dot" and runner == "codex" and _needs_tokens(task.get("needs")) <= have
    if slot_base == "engine" and runner not in ("", "engine"):
        # В UI «Любой» означает любого локального агента из списка Claude,
        # Codex и OpenCode; встроенный движок отдельным выбором не является.
        # Takeover runner-задач движку тоже не открывается (ревью F002).
        return False
    if runner and runner not in ("any", "*", agent, slot_base):
        if probe_stall_s(runner) < config.PROBE_STALL_TAKEOVER_S:
            return False
        # runner-задачу простаивающего агента снимает другой агент —
        # дальше обычная проверка needs (см. docstring)

    need = _needs_tokens(task.get("needs"))
    if not need:
        return True
    have = {str(c).strip().lower() for c in (caps or []) if str(c).strip()}
    return need <= have
