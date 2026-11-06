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
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config, store


class LeaseHeld(Exception):
    """Задача занята живым владельцем."""


class TooManyAttempts(Exception):
    """Слишком много неудачных попыток решить задачу (краши агентов)."""


def base_agent(agent: str) -> str:
    """Базовое имя слота (`claude#2` -> `claude`)."""
    name = str(agent or "").strip().lower()
    return name.split("#", 1)[0] if "#" in name else name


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
    p = _dir(task_id) / "owner.json"
    p.write_text(json.dumps(owner, ensure_ascii=False, indent=2), encoding="utf-8")


def _ttl(lease_s: int | None) -> int:
    return int(lease_s) if lease_s and int(lease_s) > 0 else config.LEASE_TTL_S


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
    return False


def _local_host() -> str:
    return os.uname().nodename


def claim(task_id: str, agent: str, *, lease_s: int | None = None,
          pid: int | None = None) -> dict:
    """Атомарно захватывает задачу. Бросает LeaseHeld, если занята живым
    владельцем; TooManyAttempts, если попыток решения уже слишком много."""
    agent = (agent or "").strip()
    if not agent:
        raise ValueError("agent required")
    with _LOCK:
        task = store.read_task(task_id)
        if not task:
            raise KeyError(task_id)
        # Захват только нерешённых задач: циклы кэшируют id из очереди и могли
        # claim-нуть задачу, уже решённую другим агентом (22.10: opencode
        # перевёл готовые T034/T023 обратно в in_progress). Вернуть решённую
        # в работу можно только через resume (status=open).
        if task.get("status") in ("done", "blocked", "dropped", "archived"):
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
                1 for item in store.list_tasks()
                if item.get("skill") == skill
                and item.get("status") == "in_progress"
                and item.get("id") != task_id
            )
            if active >= max_concurrent:
                raise LeaseHeld(
                    f"навык {skill} достиг лимита параллельных запусков "
                    f"({active}/{max_concurrent})")
        if int(task.get("attempts") or 0) >= config.LEASE_MAX_ATTEMPTS:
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
        owner = {
            "agent": agent,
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
        _write_owner(task_id, owner)
        # защита от «быстрых перехватов»: если задачу только что (<=120 c)
        # отпустили со status=open, это передача между сессиями, а не краш —
        # attempts не растёт (иначе 5 мгновенных claims блокировали задачу)
        attempts = int(task.get("attempts") or 0)
        try:
            released_at = store.parse_dt(str(task.get("released_open_at") or ""))
            if (now - released_at).total_seconds() <= 120:
                attempts = max(0, attempts - 1)  # компенсируем этот claim
        except (ValueError, TypeError):
            pass
        try:
            store.update_task(task_id, status="in_progress", assignee=agent,
                              lease_until=owner["lease_until"],
                              released_open_at="",
                              next_claim_after=None,
                              attempts=attempts + 1)
        except Exception:
            # не смогли обновить файл задачи — отпускаем аренду, чтобы не висела
            import shutil
            shutil.rmtree(d, ignore_errors=True)
            raise
        return dict(owner, task_id=task_id)


def heartbeat(task_id: str, agent: str, *, lease_s: int | None = None,
              pid: int | None = None) -> dict:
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
        if (owner.get("agent") or "") != agent:
            raise LeaseHeld(f"{task_id}: аренда у {owner.get('agent')}")
        ttl = _ttl(lease_s)
        now = _now()
        owner["lease_until"] = store.fmt_dt(now + timedelta(seconds=ttl))
        try:
            new_pid = int(pid) if pid else 0
        except (ValueError, TypeError):
            new_pid = 0
        if new_pid > 0 and new_pid != int(owner.get("pid") or 0):
            owner["pid"] = new_pid  # живой pid решателя важнее исторического
        _write_owner(task_id, owner)
        store.update_task(task_id, lease_until=owner["lease_until"])
        return dict(owner, task_id=task_id)


def release(task_id: str, agent: str) -> bool:
    """Снимает свою аренду. Чужую не трогает (False)."""
    with _LOCK:
        d = _dir(task_id)
        if not d.exists():
            return False
        owner = _read_owner(task_id)
        if owner and (owner.get("agent") or "") != agent:
            return False
        import shutil
        shutil.rmtree(d, ignore_errors=True)
        t = store.read_task(task_id)
        if t and t.get("assignee") == agent:
            store.update_task(task_id, assignee="", lease_until="")
        return True


def info(task_id: str) -> dict | None:
    if not _dir(task_id).exists():
        return None
    owner = _read_owner(task_id)
    if not owner:
        return {"agent": "?", "stale": True, "task_id": task_id}
    return {**owner, "stale": stale(task_id), "task_id": task_id}


def _recent_activity(task_id: str) -> bool:
    """Задача реально в работе: живой лог (state/runtime/<id>.log) обновлялся
    недавно. Агент пишет в лог на каждом шаге — это честный признак жизни,
    даже если агент забыл heartbeat (поручение владельца 23.10: задача,
    взятая в работу, блокируется от других процессов; возвращать в очередь
    только если работы НЕТ)."""
    p = config.RUNTIME / f"{task_id}.log"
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
            if _recent_activity(task_id):
                try:
                    heartbeat(task_id, agent)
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


def eligible(task: dict, agent: str, caps) -> bool:
    """Может ли агент с возможностями caps взять эту задачу.

    - `runner` задачи (claude|opencode|codex|engine|any) — точное назначение;
      absent/any — кому угодно.
    - `needs` (напр. "mcp") — все токены должны входить в caps агента.
    """
    runner = str(task.get("runner") or "").strip().lower()
    slot_base = base_agent(agent)
    if slot_base == "engine" and runner in {"any", "*"}:
        # В UI «Любой» означает любого локального агента из списка Claude,
        # Codex и OpenCode; встроенный движок отдельным выбором не является.
        return False
    if runner and runner not in ("any", "*", agent, slot_base):
        return False
    need = _needs_tokens(task.get("needs"))
    if not need:
        return True
    have = {str(c).strip().lower() for c in (caps or []) if str(c).strip()}
    return need <= have
