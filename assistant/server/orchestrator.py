"""Оркестратор мультиагентной очереди.

Слой не заменяет существующие агенты и аренды. Он добавляет:
- динамический выбор задачи для конкретного агента (приоритет + прогноз);
- статус загрузки агентов;
- автоматический запуск дополнительных worker-слотов при наплыве задач.

Слоты обозначаются `opencode#1`, `claude#2`; базовый слот сохраняет старое имя
`opencode` / `claude`, поэтому текущие циклы и задачи остаются совместимыми.
"""
from __future__ import annotations

import json
import os
import shutil
import subprocess
import threading
import time
from pathlib import Path
from typing import Any

from server import agents, config, leases, scoring, store

_LOCK = threading.RLock()
_AGENT_CAPS = {
    "opencode": {"bash", "web", "files"},
    "claude": {"bash", "web", "files", "mcp"},
    "codex": {"bash", "web", "files", "mcp"},
}


def base_agent(agent: str) -> str:
    name = str(agent or "").strip().lower()
    return name.split("#", 1)[0] if "#" in name else name


def slot_of(agent: str) -> int:
    name = str(agent or "").strip().lower()
    if "#" not in name:
        return 0
    try:
        return max(0, int(name.split("#", 1)[1]))
    except ValueError:
        return 0


def agent_id(base: str, slot: int) -> str:
    return base if slot == 0 else f"{base}#{slot}"


def caps_for(agent: str) -> set[str]:
    base = base_agent(agent)
    if base in _AGENT_CAPS:
        return set(_AGENT_CAPS[base])
    return set()


def known_agents() -> list[str]:
    return [a for a in config.AGENT_LOOP_AGENTS if a in _AGENT_CAPS]


def _loop_prefix(agent: str) -> str:
    slot = slot_of(agent)
    return agent if slot == 0 else f"{base_agent(agent)}#{slot}"


def _pid_is_loop_process(pid: int) -> bool:
    """Точно ли pid — процесс headless-цикла (agent-loop.sh), а не чужой
    процесс, переиспользовавший освободившийся номер из протухшего
    pid-файла: os.kill(pid,0) по чужому живому процессу врал бы «жив» —
    мёртвый слот навсегда оставался бы «alive» и не перезапускался
    («агенты перестают решать новые задачи»)."""
    try:
        out = subprocess.run(["ps", "-o", "command=", "-p", str(pid)],
                             capture_output=True, text=True, timeout=5)
    except Exception:
        return False  # ps недоступен — консервативно «не наш»
    return "agent-loop.sh" in out.stdout


def slot_alive(agent: str) -> bool:
    prefix = _loop_prefix(agent)
    # Свежий heartbeat уже достаточен. Без него проверяем процесс по PID.
    try:
        hb = config.RUNTIME / f"agent-loop-{prefix}.heartbeat"
        if time.time() - hb.stat().st_mtime < 180:
            return True
    except OSError:
        pass
    for rel in (f"agent-loop-{prefix}.lock/pid", f"agent-loop-{prefix}.pid"):
        p: Path = config.RUNTIME / rel
        try:
            pid = int(p.read_text(encoding="utf-8").strip())
        except (OSError, ValueError):
            continue
        if not _pid_is_loop_process(pid):
            continue  # чужим/переиспользованным pid не доверяем
        try:
            os.kill(pid, 0)
            return True
        except OSError:
            continue
    return False


def active_by_base() -> dict[str, int]:
    out = {a: 0 for a in known_agents()}
    for owner in leases.active().values():
        base = base_agent(str(owner.get("agent") or ""))
        if base in out:
            out[base] += 1
    return out


def alive_slots() -> dict[str, list[int]]:
    out = {a: [] for a in known_agents()}
    for a in known_agents():
        if slot_alive(a):
            out[a].append(0)
        for slot in range(1, config.AGENT_MAX_REPLICAS):
            aid = agent_id(a, slot)
            if slot_alive(aid):
                out[a].append(slot)
    return out


def rank_task(task: dict, agent: str, caps: set[str]) -> float:
    """Контекстно-важностный скор: базовый приоритет + прогноз успеха.

    Прогноз приходит из онлайн-модели learning.py. Задачи с большим числом
    брошенных попыток получают штраф, но не исключаются до dead-letter.
    """
    from server import learning
    base = scoring.compute_score(task)[0]
    success = learning.predict_success(task, agent)
    from server import research_models
    base += research_models.task_bonus(task, base_agent(agent))
    attempts = int(task.get("attempts") or 0)
    tags = {str(t).lower() for t in (task.get("tags") or [])}
    skill_bonus = 0.12 if task.get("skill") else 0.0
    feedback = float(task.get("feedback_score") or 0.0)
    # Фаза 4 (T384): профиль роли — бонус агенту из preferred_agents.
    # Не привязываем жёстко (runner не переписываем), но совместимый
    # предпочтительный агент получает приоритет при равном скоринге.
    profile_bonus = 0.0
    prof_name = str(task.get("profile") or "").strip()
    if prof_name:
        from server import profiles as _profiles
        if base_agent(agent) in _profiles.preferred(prof_name):
            profile_bonus = 0.3
    return base + 0.55 * success + skill_bonus + feedback * 0.1 - attempts * 0.05 \
        + (0.05 if "urgent" in tags else 0.0) + profile_bonus


def ranked_tasks(tasks: list[dict], agent: str, caps: set[str]) -> list[dict]:
    candidates = [t for t in tasks if leases.eligible(t, agent, caps)]
    if config.ORCHESTRATOR_ENABLED:
        candidates.sort(key=lambda t: rank_task(t, agent, caps), reverse=True)
    return candidates


def select_task(tasks: list[dict], agent: str, caps: set[str]) -> dict | None:
    return next(iter(ranked_tasks(tasks, agent, caps)), None)


def desired_replicas(open_count: int, active: int, pinned: int = 0) -> int:
    """Сколько слотов нужно базовому агенту: 1 базовый + допслоты при наплыве.
    2-й слот — с AGENT_SCALE_UP_QUEUE открытых задач, 3-й — только при
    большом наплыве AGENT_SCALE_UP_QUEUE_2 (07.11: 3-й слот при open>15).
    `pinned` — открытые задачи, запиненные на этого агента (runner): ревью
    к маленькой задаче достаточно одного допслота, иначе пинованная задача
    вечно ждёт слот, занятый родителем, который ждёт её же (дедлок,
    инцидент 07.12, T3349)."""
    threshold = max(1, config.AGENT_SCALE_UP_QUEUE)
    extra = 0
    if open_count >= threshold:
        extra += 1
    if open_count >= config.AGENT_SCALE_UP_QUEUE_2:
        extra = min(config.AGENT_MAX_REPLICAS - 1, extra + 1)
    if pinned:
        extra = min(config.AGENT_MAX_REPLICAS - 1, max(extra, 1))
    return min(config.AGENT_MAX_REPLICAS, max(1, active, 1 + extra))


def status(open_tasks_count: int | None = None, *, snapshot: list[dict] | None = None) -> dict:
    from server import queue_service
    open_tasks = queue_service.open_tasks(snapshot) if snapshot is not None else queue_service.open_tasks()
    if open_tasks_count is None:
        open_tasks_count = len(open_tasks)
    # Открытые задачи, запиненные на конкретного агента (runner): каждая
    # требует своего слота, иначе висит, пока слот занят (T3349).
    pinned: dict[str, int] = {}
    for t in open_tasks:
        r = base_agent(t.get("runner"))
        if r:
            pinned[r] = pinned.get(r, 0) + 1
    rows: dict[str, dict] = {}
    active = active_by_base()
    alive = alive_slots()
    for a in known_agents():
        enabled = agents.is_enabled(a)
        desired = desired_replicas(open_tasks_count, active[a],
                                   pinned.get(a, 0)) \
            if config.AGENT_AUTOSCALE_ENABLED else 1
        # выключенный владельцем агент не масштабируется и не поднимается
        # супервизором/autoscale (T365); живой цикл сам прекращает брать задачи
        desired = desired if enabled else 0
        rows[a] = {
            "enabled": enabled,
            "active": active[a],
            "alive_slots": alive[a],
            "desired_slots": list(range(desired)),
            "pinned": pinned.get(a, 0),
            "caps": sorted(caps_for(a)),
            "load": active[a] / max(1, desired) if enabled else 0.0,
        }
    return {
        "enabled": bool(config.ORCHESTRATOR_ENABLED),
        "autoscale": bool(config.AGENT_AUTOSCALE_ENABLED),
        "open_tasks": open_tasks_count,
        "agents": rows,
    }


def _start_slot(base: str, slot: int, script: Path) -> bool:
    if base_agent(base) not in known_agents() or not shutil.which(_agent_cli(base)):
        return False
    if not agents.is_enabled(base):
        return False  # агент выключен владельцем (T365)
    aid = agent_id(base, slot)
    if slot_alive(aid):
        return True
    env = os.environ.copy()
    env["ASSISTANT_AGENT_SLOT"] = str(slot)
    subprocess.Popen(
        ["bash", str(script), base, "run"], env=env,
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        start_new_session=True, cwd=str(config.ROOT))
    store.append_log("agent-loop", f"▶ оркестратор: запущен слот {aid}")
    return True


def _agent_cli(base: str) -> str:
    return {"opencode": "opencode", "claude": "claude", "codex": "codex"}.get(base, base)


def _slot_lease_held(base: str) -> bool:
    """Есть ли у агента живая аренда: начатая задача дорешивается, слот
    выключенного агента с арендой не трогаем (T365)."""
    leases = config.LEASES
    if not leases.exists():
        return False
    for d in leases.iterdir():
        try:
            owner = json.loads((d / "owner.json").read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        oa = str(owner.get("agent") or "").strip()
        if oa == base or oa.startswith(base + "#"):
            return True
    return False


def _stop_slot(base: str, slot: int, script: Path) -> bool:
    """Гасит дремлющий слот выключенного агента штатным stop-режимом цикла.

    Выключение владельца (T365) не убивало живые слоты: цикл оставался
    дремать (или зомби от старой версии — codex-цикл 22.11 полнил 403
    6 суток после выключения). Начатая задача дорешивается: слот с живой
    арендой не трогаем, гаснем только при свободных руках."""
    aid = agent_id(base, slot)
    if not slot_alive(aid) or _slot_lease_held(base):
        return False
    # Цикл сам в режиме паузы (агент выключен, маркер ставит agent-loop.sh):
    # он не берёт задачи, и гасить его нечем — launchd KeepAlive поднимет
    # снова. Пара «stop - respawn» давала шторм ~5400 циклов за 4 суток
    # (codex-плайст с 25.10, раскрыто 03.12 T3094).
    if (config.RUNTIME / ("agent-loop-%s.parked" % base)).exists():
        return False
    env = os.environ.copy()
    env["ASSISTANT_AGENT_SLOT"] = str(slot)
    subprocess.run(["bash", str(script), base, "stop"], env=env,
                   capture_output=True, text=True, timeout=30,
                   cwd=str(config.ROOT))
    store.append_log("agent-loop",
                     f"⏹ оркестратор: слот {aid} остановлен (агент выключен)")
    return True


def autoscale_tick() -> dict:
    """Запускает недостающие слоты и гасит слоты выключенных агентов;
    масштабирование выключается env-ом."""
    result: dict[str, Any] = {"started": [], "stopped": []}
    if not (config.ORCHESTRATOR_ENABLED and config.AGENT_AUTOSCALE_ENABLED):
        return result
    script = config.ROOT / "scripts" / "agent-loop.sh"
    if not script.exists() or config.is_sandboxed():
        return result
    from server.runtime_control import pressure
    st = status()
    limited = pressure()["limited"] and not config.EVAL_REPLAY
    with _LOCK:
        for base, info in st["agents"].items():
            target_slots = set(info["desired_slots"])
            current = set(info["alive_slots"])
            for slot in sorted(target_slots - current):
                # A pinned review must still get a second slot to unblock its parent.
                if limited and slot > 0 and not (slot == 1 and info.get("pinned")):
                    continue
                if _start_slot(base, slot, script):
                    result["started"].append(agent_id(base, slot))
            if not info["enabled"]:
                for slot in sorted(current):
                    if _stop_slot(base, slot, script):
                        result["stopped"].append(agent_id(base, slot))
    return result


def record_result(agent: str, task: dict, status: str) -> None:
    """Обновляет статистику оркестратора в JSONL (для дашборда и обучения)."""
    path = config.AUDIT / "orchestrator-events.jsonl"
    row = {
        "at": store.now_iso(), "agent": str(agent), "task_id": task.get("id"),
        "skill": task.get("skill"), "tags": task.get("tags") or [],
        "status": status,
    }
    try:
        config.AUDIT.mkdir(parents=True, exist_ok=True)
        with path.open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def ensure_runner_capacity(task: dict) -> dict:
    """Немедленный запуск исполнителя под задачу (кнопка «Решить», T453):
    не ждём ближайшего тика супервизора/autoscale.

    Ищем включённого агента, подходящего задаче по runner/needs. Если у него
    есть свободный живой цикл (активных аренд меньше живых слотов) — ничего
    не запускаем: long-poll очереди подхватит задачу сам за долю секунды.
    Если свободного слота нет (все заняты или цикл мёртв), а лимит реплик
    не исчерпан — поднимаем следующий слот немедленно.
    Возвращает dict(started=[agent_id], skipped=причина_пропуска).
    """
    result: dict[str, Any] = dict(started=[], skipped="")
    script = config.ROOT / "scripts" / "agent-loop.sh"
    if not script.exists() or config.is_sandboxed():
        result["skipped"] = "sandbox или нет scripts/agent-loop.sh"
        return result
    active = active_by_base()
    alive = alive_slots()
    for base in known_agents():
        if not agents.is_enabled(base):
            continue
        caps = caps_for(base)
        fits = any(leases.eligible(task, agent_id(base, s), caps)
                   for s in range(config.AGENT_MAX_REPLICAS))
        if not fits:
            continue
        slots = alive.get(base, [])
        if active.get(base, 0) < len(slots):
            # есть свободный живой цикл — задачу подхватит его long-poll
            result["skipped"] = base + ": есть свободный живой цикл"
            return result
        if len(slots) >= config.AGENT_MAX_REPLICAS:
            result["skipped"] = (base + ": все " + str(len(slots))
                                 + " слот(а) заняты, лимит реплик")
            continue
        free = next(s for s in range(config.AGENT_MAX_REPLICAS)
                    if s not in slots)
        if _start_slot(base, free, script):
            result["started"].append(agent_id(base, free))
            return result
        result["skipped"] = base + ": не удалось запустить слот"
    if not result["started"] and not result["skipped"]:
        result["skipped"] = "нет включённых агентов, подходящих задаче"
    return result
