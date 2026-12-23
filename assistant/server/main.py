import asyncio
import gzip
import hashlib
import json
import logging
import mimetypes
import os
import re
import shutil
import signal
import socket
import sqlite3
import subprocess
import threading
import time
from collections import OrderedDict
from contextlib import asynccontextmanager
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit

from fastapi import BackgroundTasks, FastAPI, File, Header, HTTPException, Request, Response, UploadFile, WebSocket, WebSocketDisconnect
from fastapi.responses import FileResponse, JSONResponse, PlainTextResponse, Response
from fastapi.staticfiles import StaticFiles

from server import loom_api, chief_api, chief_of_staff, board_cache, runtime_control
from server import (actions_api, agent, test_factory_api, bug_reproducer_api, digests, agents, audit, backup, checkpoints, clarify, cost, flow, workflow, goals, goals_api, knowledge as knowledge_engine, quality_dash, bridge, compute_api, cache, config, harness, profiles, quality, evals, improve, context as context_search, leases,
                    decisions,
                    contacts as contacts_mod,
                    email as email_mod, llm, llm_health, mcp, model_registry, model_router,
                    routing,
                    notify, orchestrator, observability, plan,
                    queue_service, resources, review, procs, runner, scheduler, search_index,
                    results, settings, store, system, learning, watch, execution_api, security as security_mod,
                    preferences,
                    skill_factory,
                    feedback as feedback_mod,
                    events as events_mod, policy, note_kind)

_PROC_START = time.time()  # рестарт-детектор (T427/P0-2): mtime кода vs старт процесса

clients: set[WebSocket] = set()
_MAIN_LOOP: asyncio.AbstractEventLoop | None = None


def _patch_uvicorn_log_ts() -> None:
    """Таймстемпы в server.log (рекомендация анализов 23–25.10, 3-й день):
    uvicorn-строки без даты делают ошибки недатируемыми. uvicorn настраивает
    логгеры ДО импорта приложения, поэтому правим fmt прямо в его форматтерах.
    Вызов идёт при импорте модуля — до старта lifespan."""
    import logging

    for name in ("uvicorn", "uvicorn.error", "uvicorn.access"):
        for h in logging.getLogger(name).handlers:
            f = h.formatter
            if f is None:
                continue
            # logging.Formatter хранит формат в _style._fmt, атрибут _fmt —
            # legacy-копия; uvicorn.formatMessage идёт через _style.format()
            style = getattr(f, "_style", None)
            style_fmt = getattr(style, "_fmt", "") if style else ""
            if style_fmt and "%(asctime)s" not in style_fmt:
                style._fmt = f"%(asctime)s {style_fmt}"  # noqa: SLF001
                f.datefmt = "%Y-%m-%dT%H:%M:%S%z"

    # Предупреждения модульных логгеров (bridge: причины 502 моста и т.п.)
    # не имеют handler'а и уходят в logging.lastResort — сырой строкой БЕЗ
    # даты, поэтому анализатор дня не может их атрибутировать дню (14.11:
    # 370 предупреждений 502 посчитаны «0 ошибок за день»). Подвешиваем
    # готовый handler uvicorn.error (уже с датированным форматтером выше).
    uv = logging.getLogger("uvicorn.error")
    for name in ("bridge", "telegram"):
        # telegram: poll-ошибки без даты (анализ 29.11, T1473: ~19 700 строк
        # за день недатируемы — анализатор считает «0 ошибок»)
        lg = logging.getLogger(name)
        if uv.handlers and not lg.handlers:
            for h in uv.handlers:
                lg.addHandler(h)
            lg.setLevel(logging.INFO)
            lg.propagate = False


_patch_uvicorn_log_ts()


def _cleanup_browser_tabs() -> None:
    """Закрыть playwright-вкладки моста (вызывается фоном после release).
    Это вкладки агентов по определению — они не переживают задачу. Safari-вкладки
    владельца не трогаем (их чистит сам solve_script, напр. trap в run-daily.sh
    навыка «дачи»; см. scripts/close-safari-tabs.sh).
    T445: окна Safari, открытые скриптами агентов в СВОИХ окнах (журнал
    state/logs/safari-agent-windows.log, expire +30 мин), закрываем
    страховкой safari-agent-windows-cleanup.sh — скрипт сам закрывает своё
    окно, но при крэше мог не успеть."""
    if config.EVAL_REPLAY:
        return  # Изолированный replay не управляет браузером владельца.
    import subprocess
    try:
        subprocess.run(["bash", "scripts/browser-tabs-clean.sh"],
                       capture_output=True, timeout=90)
    except (OSError, subprocess.SubprocessError):
        pass
    try:
        subprocess.run(["bash", "scripts/safari-agent-windows-cleanup.sh"],
                       capture_output=True, timeout=120)
    except (OSError, subprocess.SubprocessError):
        pass


def _event_loop() -> asyncio.AbstractEventLoop | None:
    """Цикл событий сервера для _post_event из sync-хендлеров (threadpool):
    в worker-потоке asyncio.get_running_loop() отсутствует — берём главный
    цикл, сохранённый в lifespan. None (тесты без lifespan) — события
    просто не рассылаются, хендлер не падает."""
    if _MAIN_LOOP is not None and not _MAIN_LOOP.is_closed():
        return _MAIN_LOOP
    try:
        return asyncio.get_running_loop()
    except RuntimeError:
        return None


_BG_TASKS: set[asyncio.Task] = set()


def _spawn_bg(coro) -> None:
    """Фоновая задача с удержанием сильной ссылки (фикс 23.10, п. «висящие
    задачи»): event loop держит таски слабой ссылкой — без реестра GC мог
    собрать таск посреди работы (симптом: «задача молча зависла in_progress»,
    «harvest вечно собирает»)."""
    loop = _event_loop()
    if loop is None or loop.is_closed():
        coro.close()
        return
    def start():
        task = loop.create_task(coro)
        _BG_TASKS.add(task)
        task.add_done_callback(_BG_TASKS.discard)
    try:
        loop.call_soon_threadsafe(start)
    except RuntimeError:
        coro.close()


def _open_tasks_excluding_parents() -> list[dict]:
    """Открытые задачи для исполнения, КРОМЕ родителей (у них подзадачи:
    собираются агрегатором, а сами на исполнение не берутся)."""
    return queue_service.open_tasks()


async def _launch_subtasks(child_ids: list[str]) -> None:
    """Параллельный старт подзадач: каждая едет на своём потоке/исполнителе,
    пока не упрёмся в RUNNER_MAX_CONCURRENT (остальных подхватит автопилот).
    По завершении ребёнка пробуем собрать результаты в родителя."""
    loop = _event_loop()
    if not config.llm_roles("exec"):
        # исполнитель движка не задан — подзадачи решает ИИ-агент (из очереди)
        return
    for cid in child_ids:
        if runner.active_count() >= config.RUNNER_MAX_CONCURRENT:
            break
        child = store.read_task(cid) or {}
        if str(child.get("runner") or "").strip().lower() in {
            "any", "claude", "codex", "opencode",
        }:
            # Явный выбор из UI предназначен локальным агентам. Дети остаются
            # открытыми и попадут в их очередь вместо встроенного движка.
            continue

        def on_line(line: str, _cid=cid) -> None:
            _post_event(loop, {"type": "agent:step", "task_id": _cid, "line": line})

        def on_done(res: dict, _cid=cid) -> None:
            plan.maybe_aggregate_parent(_cid)
            t = store.read_task(_cid) or {}
            _post_event(loop, {"type": "task:status", "task_id": _cid,
                               "status": t.get("status", "open")})
            _post_event(loop, {"type": "agent:done", "task_id": _cid,
                               "ok": bool(res.get("ok")), "error": res.get("error")})

        executor = (store.read_task(cid) or {}).get("executor") or {}
        res = await asyncio.to_thread(runner.start, cid, on_line=on_line,
                                      on_done=on_done, executor=executor)
        if not res.get("ok"):
            break  # занят/лимит — остальные ждут автопилота


async def _maybe_take_next_open_task() -> None:
    """Автопилот: движок решает ТОЛЬКО подзадачи (распараллеливание больших
    задач — plan.maybe_decompose_task создаёт детей, `_launch_subtasks` и
    автопилот запускают их, пока не упрёмся в RUNNER_MAX_CONCURRENT).
    Обычные задачи из очереди движок НЕ берёт — их решают локальные агенты
    (claude code / codex / opencode) по AGENTS.md."""
    if config.EXECUTOR in ("engine", "autopilot"):
        if not config.llm_roles("exec"):
            return  # исполнители не выбраны — задачу решает ИИ-агент
        if runner.active_limit_reached():
            return  # лимит одновременных runner'ов исчерпан — ждём освобождения
        tasks = [t for t in await asyncio.to_thread(_open_tasks_excluding_parents)
                 if t.get("parent") and leases.eligible(t, "engine", config.ENGINE_CAPS)]
        if not tasks:
            return
        task_id = tasks[0]["id"]
        loop = _event_loop()

        def on_line(line: str) -> None:
            _post_event(loop, {"type": "agent:step", "task_id": task_id, "line": line})

        def on_done(res: dict) -> None:
            plan.maybe_aggregate_parent(task_id)
            t = store.read_task(task_id)
            _post_event(loop, {"type": "task:status", "task_id": task_id,
                               "status": (t or {}).get("status", "open")})
            _post_event(loop, {"type": "agent:done", "task_id": task_id,
                               "ok": bool(res.get("ok")), "error": res.get("error")})

        await asyncio.to_thread(runner.start, task_id, on_line=on_line, on_done=on_done)
        return
    for t in await asyncio.to_thread(store.list_tasks, status="in_progress"):
        if agent.agent_running(t["id"]):
            return  # агент занят текущей задачей
    tasks = [t for t in await asyncio.to_thread(_open_tasks_excluding_parents)
             if str(t.get("runner") or "").strip().lower() not in {
                 "any", "claude", "codex", "opencode",
             }]
    if not tasks:
        return
    _spawn_bg(_run_task(tasks[0]["id"]))


_OPEN_IDLE = {"since": 0.0, "alerted": 0.0}


def _queue_idle_reasons() -> str:
    """Диагностика «почему открытая задача не берётся» (T444): раньше алерт
    всегда обвинял probe/квоту CLI, даже когда реальной причиной были занятые
    слоты или выключенный владельцем агент — владелец шёл чинить не то.
    Возвращаем фактические причины по каждому известному агенту."""
    reasons: list[str] = []
    try:
        st = orchestrator.status()
        active_leases = leases.active()
    except Exception:
        return "диагностика недоступна (сбой orchestrator/leases)"
    for name, info in st.get("agents", {}).items():
        if not info.get("enabled"):
            reasons.append(f"{name}: выключен владельцем")
            continue
        desired = max(1, len(info.get("desired_slots") or [1]))
        active_n = int(info.get("active") or 0)
        if active_n >= desired:
            busy = ", ".join(sorted(
                tid for tid, l in active_leases.items()
                if str(l.get("agent") or "").split("#")[0] == name))
            reasons.append(f"{name}: все {desired} слот(ов) заняты ({busy or 'аренды не найдены'})")
        elif not info.get("alive_slots"):
            reason = "цикл не запущен (CLI не установлен или упал)"
            # probe-файлы цикла:(ok-until — probe проходил, probe-until — бэкофф после сбоя)
            ok_until = config.RUNTIME / f"agent-loop-{name}.ok-until"
            probe_until = config.RUNTIME / f"agent-loop-{name}.probe-until"
            try:
                now_ts = time.time()
                if probe_until.exists() and float(probe_until.read_text().strip() or 0) > now_ts:
                    reason = (f"probe CLI не проходит, перепроверка через "
                              f"{int(float(probe_until.read_text().strip()) - now_ts)//60} мин "
                              f"(квота/авторизация)")
                elif ok_until.exists() and float(ok_until.read_text().strip() or 0) > now_ts:
                    reason = "цикл не запущен (probe проходил — смотрим супервизора)"
            except (OSError, ValueError):
                pass
            reasons.append(f"{name}: {reason}")
        else:
            # Живой цикл со свободными слотами тоже может не брать задачи:
            # активный probe-бэкофф (пинг CLI падает; T1021 15.11: ночь
            # 01:00-07:20 алерт обвинял только выключенный codex, реальная
            # причина — probe claude). Видна здесь, а не только в agent-loop
            # логе.
            now_ts = time.time()
            pu = config.RUNTIME / f"agent-loop-{name}.probe-until"
            try:
                ts = float(pu.read_text().strip() or 0)
            except (OSError, ValueError):
                ts = 0.0
            if ts > now_ts:
                reasons.append(
                    f"{name}: probe CLI не проходит (цикл жив, задачи не "
                    f"берёт), перепроверка через {int(ts - now_ts) // 60} мин")
    if not reasons:
        reasons.append("видимых причин нет: агенты включены, слоты свободны — возможен сбой claim/next")
    return "; ".join(reasons)


async def _autopilot_loop() -> None:
    while True:
        try:
            await _maybe_take_next_open_task()
            # Алерт «очередь простаивает» (25.10, владелец: «задача не должна
            # простаивать»): открытая задача без аренды висит >10 минут —
            # работоспособных агентов нет (probe не проходит: квота/авторизация
            # CLI). T500 06.11, владелец: «До сих пор приходят письма… не
            # присылать и решить первопричину» — простаивание очереди в дни,
            # когда агенты выключены/заняты долгими задачами, ШТАТНО, а письма
            # раз в 30 мин — спам. Отправку на каналы убрали; причина остаётся
            # видна в server.log и в диагностике (/api/health, search_index).
            try:
                open_now = await asyncio.to_thread(queue_service.open_tasks)
                now_ts = time.time()
                if open_now:
                    if not _OPEN_IDLE["since"]:
                        _OPEN_IDLE["since"] = now_ts
                    elif (now_ts - _OPEN_IDLE["since"] > 600
                          and now_ts - _OPEN_IDLE["alerted"] > 1800):
                        _OPEN_IDLE["alerted"] = now_ts
                        ids = ", ".join(str(t.get("id")) for t in open_now[:3])
                        idle_min = int((now_ts - _OPEN_IDLE["since"]) // 60)
                        # T444: в сообщении — реальная причина простоя, а не
                        # шаблон «probe/квота» (инцидент 05.11: владелец
                        # получал обвинение квоты, когда все слоты были
                        # заняты долгими задачами).
                        logging.getLogger(__name__).warning(
                            "Очередь простаивает: открытые задачи (%s) без "
                            "аренды >%d мин. Причины: %s",
                            ids, idle_min, await asyncio.to_thread(_queue_idle_reasons))
                else:
                    _OPEN_IDLE["since"] = 0.0
            except Exception:
                pass  # алерт не должен ломать автопилот
            observability.record_ok("autopilot")
        except Exception:
            observability.record_fail("autopilot", "сбой тика автопилота")
        await asyncio.sleep(config.AUTOPILOT_POLL_S)


_ORPHAN_HB_RE = re.compile(r"while true.*?/api/tasks/([\w-]+)/heartbeat")
# (T3424, 08.12) Второй класс зомби: долгоживущий Python-цикл ФАЙЛОМ
# (state/runtime/<id>-hb-loop.py): cmdline — 'Python …/x-hb-loop.py',
# без 'while true', поэтому bash-регулярка его не видит (шторм T3174:
# осиротевший pid 11 часов молотил 409 раз в минуту). Признаки ищем в
# САМОМ файле скрипта: URL heartbeat-ручки и бесконечный цикл.
_PY_HB_RE = re.compile(r"/api/tasks/([\w-]+)/heartbeat")
_PY_LOOP_RE = re.compile(r"while\s+(?:True|1|true)\b", re.IGNORECASE)
_orphan_hb_tick = 0


def _reap_orphan_heartbeats() -> list[int]:
    """Гасит осиротевшие БЕСКОНЕЧНЫЕ heartbeat-циклы агентов. Два класса:
    1) `bash -c 'while true; do sleep 60; curl …/tasks/<id>/heartbeat; done' &`
       — признак прямо в cmdline (T307: утечка с 28.10, 972×409 за 30.10);
    2) долгоживущий цикл ФАЙЛОМ (state/runtime/<id>-hb-loop.py или
       bash-вариант <id>-hb.sh), cmdline без 'while true' — признаки ищем
       в самом файле скрипта (T3424: Python-шторм T3174, 617×409 за 11 ч;
       T4442: bash-шторм t4333-hb.sh, 462×409 — старый reap брал только .py).
    Убиваем ТОЛЬКО процессы, чья задача сейчас БЕЗ аренды (их удары всё
    равно 409); продлеватели живых аренд и компаньонов agent-loop.sh не
    трогаем."""
    try:
        out = subprocess.run(["ps", "-axo", "pid=,command="],
                             capture_output=True, text=True, timeout=10)
    except Exception:
        return []
    killed: list[int] = []
    for line in out.stdout.splitlines():
        pid_s = line.strip().split(None, 1)[0]
        try:
            pid = int(pid_s)
        except ValueError:
            continue
        if pid == os.getpid():
            continue
        tid = None
        m = _ORPHAN_HB_RE.search(line)
        if m:
            tid = m.group(1)
        else:
            # Скрипт файлом (Python ИЛИ bash): cmdline без 'while true' —
            # признаки зомби ищем в самом файле (T3424: класс
            # t3174-hb-loop.py; T4442: класс bash t4333-hb.sh — 462×409,
            # старый reap брал только .py). ТОЛЬКО скрипты из рабочих
            # каталогов ассистента (state/): без этого ограничения реап
            # убивал любой процесс, читающий .py со строками heartbeat
            # (кейс: pytest по тесту самого реапа был убит живым сервером).
            for tok in line.split():
                if (not tok.endswith((".py", ".sh"))
                        or "state/" not in tok):
                    continue
                try:
                    src = Path(tok).read_text(errors="ignore")
                except OSError:
                    continue
                m2 = _PY_HB_RE.search(src)
                if m2 and _PY_LOOP_RE.search(src):
                    tid = m2.group(1)
                    break
        if not tid:
            continue
        if leases.info(tid):
            continue  # аренда жива — это легальный продлеватель
        try:
            os.kill(pid, signal.SIGKILL)
            killed.append(pid)
            store.append_log("agent-loop",
                             f"🧹 sweep: погашен осиротевший heartbeat-цикл "
                             f"pid={pid} (задача {tid} без аренды)")
        except OSError:
            pass
    return killed


async def _lease_sweep_loop() -> None:
    """Sweep аренд: агенты, умершие без release, возвращают задачи в очередь."""
    while True:
        try:
            touched = await asyncio.to_thread(queue_service.sweep)
            # раз в ~5 тиков sweep (легко, но не на каждый тик): чистка
            # осиротевших while-true heartbeat-циклов агентов
            global _orphan_hb_tick
            _orphan_hb_tick += 1
            if _orphan_hb_tick % 5 == 0:
                await asyncio.to_thread(_reap_orphan_heartbeats)
            await asyncio.to_thread(resources.sweep)
            # Сторож дедлока ревью (T3349): открытая задача-ревью, которую
            # никто не берёт, а проверяемая висит в review
            for tid_stalled in await asyncio.to_thread(review.sweep_stalled):
                t_stalled = store.read_task(tid_stalled) or {}
                _post_event(_event_loop(), {
                    "type": "task:status", "task_id": tid_stalled,
                    "status": t_stalled.get("status", "open")})
            loop = _event_loop()
            for tid in touched:
                t = store.read_task(tid) or {}
                _post_event(loop, {"type": "task:status", "task_id": tid,
                                   "status": t.get("status", "open")})
            # record_ok обязателен: без него health вечно показывает последний
            # сбой (25.10: «сбой sweep'а аренд» с 02:05 висел 10 часов, хотя
            # sweep работал — ошибок просто больше не было)
            observability.record_ok("lease_sweep")
        except Exception as e:
            observability.record_fail("lease_sweep", f"сбой sweep'а аренд: {e!r}")
        await asyncio.sleep(max(5, config.LEASE_SWEEP_S))


async def _agent_loop_supervisor() -> None:
    """Держит headless-циклы (scripts/agent-loop.sh) живыми для агентов из
    config.AGENT_LOOP_AGENTS (по умолчанию opencode и claude): циклы разбирают
    очередь задач, когда живой агент не на связи. У каждого агента СВОЙ
    pid-файл, heartbeat и эксклюзивный лок — opencode и claude работают
    параллельно (глобальный лок запрещал второй цикл, и задачи с
    runner: claude оставались «открыты, но никто не берёт»). Живость — по
    pid-файлам И heartbeat-файлу цикла (обновляется каждые 30 с — работает
    даже там, где ps/kill запрещены). CLI нет в PATH — цикл не спавним и не
    спамим перезапусками. Из песочницы циклы НЕ спавнятся: они там всё равно
    откажутся работать (нет записи в $HOME), см. config.is_sandboxed."""
    script = config.ROOT / "scripts" / "agent-loop.sh"
    supervise_s = max(30, config.AGENT_LOOP_SUPERVISE_S)
    while True:
        try:
            suppressed = (config.RUNTIME / "agent-loop.suppress").exists()
            if not suppressed and script.exists() and not config.is_sandboxed():
                for agent_name in config.AGENT_LOOP_AGENTS:
                    if not agents.is_enabled(agent_name):
                        continue  # агент выключен владельцем (T365) — цикл не поднимаем
                    alive = _loop_alive(agent_name, supervise_s)
                    cur_ino = script.stat().st_ino
                    ino_file = config.RUNTIME / f"agent-loop-{agent_name}.script-inode"
                    try:
                        rec_ino = int(ino_file.read_text().strip())
                    except Exception:
                        rec_ino = 0
                    # T420-бэкстоп: agent-loop.sh изменился на диске, а живой
                    # цикл старого поколения (запущен до inode-самопроверки
                    # в самом скрипте, 02.11) исполняет уже прочитанный код и
                    # сам не перезапустится. Снимаем его ТОЛЬКО между задачами
                    # (чужую аренду не трогаем - задача дорешивается),
                    # супервизор поднимет цикл уже на новой версии.
                    if alive and rec_ino != cur_ino and not _loop_lease_active(agent_name):
                        if rec_ino:
                            store.append_log(
                                "agent-loop", f"♻ супервизор: agent-loop.sh изменился - "
                                f"перезапускаю цикл {agent_name} на новой версии")
                        for rel in (f"agent-loop-{agent_name}.lock/pid",
                                    f"agent-loop-{agent_name}.pid"):
                            try:
                                pid = int((config.RUNTIME / rel).read_text().strip())
                            except (OSError, ValueError):
                                continue
                            try:
                                os.kill(pid, signal.SIGTERM)
                            except OSError:
                                pass
                            break
                        try:
                            (config.RUNTIME /
                             f"agent-loop-{agent_name}.heartbeat").unlink()
                        except OSError:
                            pass
                        continue
                    if alive:
                        continue
                    if not shutil.which(_LOOP_CLI.get(agent_name, agent_name)):
                        continue  # CLI не установлен — не спавним и не спамим
                    subprocess.Popen(
                        ["bash", str(script), agent_name, "run"],
                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                        start_new_session=True, cwd=str(config.ROOT))
                    store.append_log(
                        "agent-loop", f"▶ супервизор: (пере)запущен цикл {agent_name} "
                        f"({store.now_iso()})")
        except Exception:
            observability.record_fail("agent_supervisor", "сбой супервизора циклов")
        try:
            await asyncio.to_thread(orchestrator.autoscale_tick)
            observability.record_ok("orchestrator", {"autoscale": "tick"})
        except Exception:
            observability.record_fail("orchestrator", "сбой масштабирования")
        await asyncio.sleep(supervise_s)


_LOOP_CLI = {"opencode": "opencode", "claude": "claude", "codex": "codex"}


def _pid_is_agent_loop(pid: int, agent_name: str) -> bool:
    """Точно ли pid — процесс нашего цикла (agent-loop.sh <agent>), а не чужой
    процесс, переиспользовавший освободившийся номер pid из протухшего
    pid-файла (os.kill(pid,0) по чужому живому процессу врал бы «жив»)."""
    try:
        out = subprocess.run(["ps", "-o", "command=", "-p", str(pid)],
                             capture_output=True, text=True, timeout=5)
    except Exception:
        return False  # ps недоступен — консервативно считаем «не наш»
    parts = out.stdout.split()
    return any("agent-loop.sh" in p for p in parts) and agent_name in parts


def _loop_alive(agent_name: str, supervise_s: int) -> bool:
    """Жив ли headless-цикл агента: по эксклюзивному локу/pid-файлу ИЛИ по
    heartbeat-файлу (обновляется самим циклом каждые 30 с, гасится вместе с
    циклом — правда о живости там, где ps запрещён песочницей).
    pid-файлу верим ТОЛЬКО когда по pid реально идёт наш цикл (см.
    _pid_is_agent_loop): переиспользованный номер + os.kill = ложное «жив»,
    и мёртвый цикл навсегда остаётся без перезапуска — «агенты перестают
    решать задачи»."""
    for rel in (f"agent-loop-{agent_name}.lock/pid",
                f"agent-loop-{agent_name}.pid"):
        try:
            pid = int((config.RUNTIME / rel).read_text().strip())
        except (OSError, ValueError):
            continue
        if not _pid_is_agent_loop(pid, agent_name):
            continue  # чужим/переиспользованным pid не доверяем
        try:
            os.kill(pid, 0)
            return True   # живой процесс И это именно наш цикл
        except OSError:
            continue
    try:
        age = time.time() - (config.RUNTIME /
                             f"agent-loop-{agent_name}.heartbeat").stat().st_mtime
        return 0 <= age < 3 * max(30, supervise_s)
    except OSError:
        return False


def _loop_lease_active(agent_name: str) -> bool:
    """Держит ли цикл сейчас задачу (аренда owner.json.agent == agent_name):
    смену версии agent-loop.sh применяем только между задачами - начатую
    задачу цикл дорешивает, inode-самопроверка новой версии погасит его
    сразу после release (T420)."""
    import json as _json
    try:
        if not config.LEASES.exists():
            return False
        for d in config.LEASES.iterdir():
            try:
                owner = _json.loads((d / "owner.json").read_text())
            except Exception:
                continue
            if owner.get("agent") == agent_name:
                return True
    except Exception:
        return True  # не уверены в состоянии аренд - цикл не трогаем
    return False


async def _schedule_loop() -> None:
    """Планировщик повторяющихся задач: раз в SCHEDULER_POLL_S порождает
    экземпляры задач со статусом scheduled, у которых наступил schedule_next.
    Не зависит от headless: создаёт только задачи, решает их агент."""
    while True:
        try:
            created = await asyncio.to_thread(scheduler.tick)
            for parent_id in created:
                t = store.read_task(parent_id) or {}
                _post_event(_event_loop(), {
                    "type": "task:created",
                    "task": {**t, "text": (t.get("text") or ""),
                             "schedule_note": "порождён планировщиком"},
                })
        except Exception:
            observability.record_fail("scheduler", "сбой тика планировщика")
        try:
            created_tasks, reviews = await asyncio.to_thread(chief_of_staff.tick)
            for task in created_tasks:
                chief_api.announce_task(task)
            for review in reviews:
                if review["telegram"]:
                    if review["kind"] == "urgent":
                        entry_id = review["chief_entry_id"]
                        await notify.tg_send(
                            f"<b>{review['title']}</b>",
                            kb={"inline_keyboard": [[{"text": "Открыть дело",
                                                      "callback_data": f"b:chief_item:{entry_id}"}]]}
                        )
                        continue
                    if review["kind"] == "decision":
                        # редизайн реестра (апрув 20.11): дело ждёт решения —
                        # WS-событие (бейдж/звук/тост) + Telegram с кнопкой
                        try:
                            entry = chief_of_staff.details(review["chief_entry_id"])["entry"]
                            chief_api.announce_entry(entry)
                            title = entry.get("title", "").strip() or review["chief_entry_id"]
                            await notify.tg_send(
                                f"<b>⏳ {review['title']}</b>\n{notify._esc(title)}"
                                + ("\nПлан и ответ готовы в карточке дела."
                                   if review.get("has_product") else ""),
                                kb={"inline_keyboard": [[{"text": "Открыть дело",
                                                          "callback_data": f"b:chief_item:{entry['id']}"}]]}
                            )
                        except Exception:
                            observability.record_fail("chief-of-staff", "сбой уведомления о деле")
                        continue
                    counts = review["counts"]
                    await notify.tg_send(
                        f"<b>{review['title']}</b>\n"
                        f"В работе: {counts['active']} · Нужно решение: {counts['waiting_owner']}\n"
                        f"Ждут ответа: {counts['waiting_external']} · Просрочено: {counts['overdue']}"
                    )
        except Exception:
            observability.record_fail("chief-of-staff", "сбой сверки реестра")
        await asyncio.sleep(getattr(config, "SCHEDULER_POLL_S", 15))


async def _safari_windows_cleanup_loop() -> None:
    """T445 (уточнение владельца 05.11): окна Safari агентов не должны висеть
    часами, даже если задача не завершается (release не скоро). Страховка
    safari-agent-windows-cleanup.sh каждые SAFARI_CLEANUP_S (по умолчанию
    5 мин) — сама скрипт-чистка безопасна: трогает только миниатюризированные
    окна агентов из журнала и пустышки favorites://."""
    import subprocess
    interval = max(120, getattr(config, "SAFARI_CLEANUP_S", 300))
    while True:
        await asyncio.sleep(interval)
        try:
            await asyncio.to_thread(
                subprocess.run, ["bash", "scripts/safari-agent-windows-cleanup.sh"],
                timeout=120, capture_output=True)
        except Exception:
            pass


async def _digest_loop() -> None:
    """Умные дайджесты (промпт 12/30, T1508): раз в DIGEST_POLL_S проверяет
    созревшую утреннюю отправку (окно 24 ч, settings дайджеста). Prod-рассылка
    только при settings.send_enabled; skipped/empty/postponed не шлют."""
    interval = max(30, getattr(config, "DIGEST_POLL_S", 60))
    while True:
        await asyncio.sleep(interval)
        try:
            run = await asyncio.to_thread(digests.tick)
            if run and run.get("delivery_status") == "pending":
                # send_enabled выключен/тихие часы не дают здесь pending:
                # осталась только неудавшаяся доставка — повтор на след. тике
                pass
        except Exception:
            observability.record_fail("digests", "сбой тика дайджестов")


@asynccontextmanager
async def _lifespan(_app):
    from server.loom_runtime import managed_host
    from server.inbox_automation import migrate_rules
    with managed_host():
        if not config.EVAL_REPLAY:
            try:
                migrate_rules()
            except (OSError, ValueError, loom_api.LoomError):
                logging.getLogger("uvicorn").exception("Migration of saved inbox triggers failed")
        async with _assistant_lifespan(_app):
            yield


@asynccontextmanager
async def _assistant_lifespan(_app):
    global _MAIN_LOOP
    from server import data_layout, goal_learning
    data_layout.ensure_directories(config.STATE)
    if config.EVAL_REPLAY:
        _MAIN_LOOP = asyncio.get_running_loop()
        try:
            await asyncio.to_thread(search_index.rebuild)
            yield
        finally:
            pending = [t for t in list(_BG_TASKS) if t.get_loop() is asyncio.get_running_loop()]
            for task in pending:
                task.cancel()
            await asyncio.gather(*pending, return_exceptions=True)
            _MAIN_LOOP = None
        return
    # T442 (третий раунд): синхронные хендлеры FastAPI исполняются в пуле
    # потоков anyio (по умолчанию 40). Долгие bridge/exec (pytest, сборки —
    # до 10 мин на вызов) + запросы UI при активной очереди упирались в
    # этот лимит: POST note владельца ждал свободный поток (~10 с при
    # нагрузке). 64 потоков — запас без риска.
    import anyio.to_thread
    anyio.to_thread.current_default_thread_limiter().total_tokens = 64
    autopilot = None
    if config.AUTOPILOT_POLL_S > 0:
        autopilot = asyncio.create_task(_autopilot_loop())
    scheduler_task = asyncio.create_task(_schedule_loop())
    learning_task = asyncio.create_task(goal_learning.run_loop())
    loop_supervisor = asyncio.create_task(_agent_loop_supervisor()) \
        if config.AGENT_LOOP_SUPERVISE_S > 0 else None
    lease_sweeper = asyncio.create_task(_lease_sweep_loop())
    safari_cleanup = asyncio.create_task(_safari_windows_cleanup_loop())
    digest_loop = asyncio.create_task(_digest_loop()) \
        if config.DIGESTS_ENABLED and config.DIGEST_POLL_S > 0 else None
    backup_task = None
    if config.BACKUP_INTERVAL_S > 0:
        backup_task = asyncio.create_task(_backup_loop())
    log_rotation = asyncio.create_task(_log_rotation_loop())
    self_probe = asyncio.create_task(_self_probe_loop())
    probe_storm_watcher = asyncio.create_task(_probe_storm_alert_loop()) \
        if config.PROBE_STORM_CHECK_INTERVAL_S > 0 else None
    disk_watcher = asyncio.create_task(_disk_alert_loop()) \
        if config.DISK_ALERT_CHECK_INTERVAL_S > 0 else None
    llm_prober = asyncio.create_task(_llm_probe_loop()) \
        if config.LLM_PROBE_INTERVAL_S > 0 else None
    # retention голосовых запросов (T1512): раз в час чистит state/voice
    voice_retention = asyncio.create_task(voice_mod.retention_loop())
    # каналы уведомлений/управления (T040): Telegram long-poll + email poller;
    # конфиг читается на каждом тике — включение в «Подключениях» без рестарта
    notify.start()
    # письма-задачи (T002 24.10): механический поллер ящиков с галочкой
    # «собирать почту» — новые письма от разрешённых отправителей становятся
    # задачами, письма с T<n> в теме — уточнениями к задачам
    email_mod.start_poller()
    # живые входящие (T2916, этап 1): Exchange-ящики с галочкой «собирать»
    # текут в универсальный Inbox (server/inbox.py); конфиг — ключ «inbox»
    # в settings.json, читается на каждом тике
    from server import inbox_collector
    inbox_collector.start()
    if config.is_sandboxed():
        # честное предупреждение: сервер работает, но headless-агенты из него
        # не стартуют; лечится перезапуском вне песочницы (scripts/fix-net.sh)
        store.append_log("agent-loop", "⚠ сервер запущен в песочнице агента "
                         "(нет записи в $HOME): headless-цикл отключён. "
                         "Владелец:  ! bash scripts/fix-net.sh")
    # watcher: прямые правки state/* (агент интерактивный пишет в файлы сам)
    # превращаются в WS-события -> UI обновляется динамично
    loop = _event_loop()
    _MAIN_LOOP = loop
    stop_watcher = threading.Event()
    watcher = watch.start(lambda ev: _post_event(loop, ev), stop=stop_watcher)
    # фаза 7 (T2594): значимые переходы целей — в Telegram (events.on_event)
    if notify.on_goal_event not in events_mod._HANDLERS:
        events_mod.on_event(notify.on_goal_event)
    if _loom_update not in events_mod._HANDLERS:
        events_mod.on_event(_loom_update)
    # Поисковые данные восстанавливаются после открытия порта. Запись
    # блокируется только на время публикации одной актуальной карточки.
    async def prepare_search():
        try:
            await asyncio.to_thread(search_index.refresh_startup, stop_watcher)
            if stop_watcher.is_set():
                return
            _index_state["status"] = "warming_context"
            await asyncio.to_thread(context_search._docs_cached)
            _index_state["status"] = "ready"
        except Exception as exc:
            observability.record_fail("search_index", exc)
            _index_state["status"] = "error"

    _index_state["status"] = "warming"
    warmup = asyncio.create_task(prepare_search())
    try:
        yield
    finally:
        stop_watcher.set()
        if autopilot:
            autopilot.cancel()
        scheduler_task.cancel()
        learning_task.cancel()
        if loop_supervisor:
            loop_supervisor.cancel()
        lease_sweeper.cancel()
        if backup_task:
            backup_task.cancel()
        log_rotation.cancel()
        self_probe.cancel()
        if probe_storm_watcher:
            probe_storm_watcher.cancel()
        if disk_watcher:
            disk_watcher.cancel()
        if llm_prober:
            llm_prober.cancel()
        if digest_loop:
            digest_loop.cancel()
        voice_retention.cancel()
        # assistant-014 (аудит 12.11): lifecycle не отменял safari_cleanup,
        # email-поллер и фоновые задачи _spawn_bg — оставались запущенными
        # при остановке сервера
        safari_cleanup.cancel()
        email_mod.stop_poller()
        inbox_collector.stop()
        for bg in list(_BG_TASKS):
            bg.cancel()
        notify.stop()
        await asyncio.to_thread(watcher.join)
        await asyncio.gather(warmup, return_exceptions=True)
        _MAIN_LOOP = None
        await asyncio.to_thread(mcp.close_sessions)


async def _self_probe_loop() -> None:
    """Self-probe exec (T427/P0-3): раз в минуту сервер проверяет, что может
    породить подпроцесс. Инцидент 03.11 (сервер 12 мин жил на промежуточной
    версии bridge.py) и каскад fd/DNS 04.11 ловятся здесь — до первой задачи,
    которая упадёт непонятно почему. Результат — в observability (loops)."""
    while True:
        try:
            def _probe():
                r = subprocess.run(["bash", "-c", "echo probe-ok"],
                                   capture_output=True, text=True, timeout=10)
                return r.returncode == 0 and "probe-ok" in (r.stdout or "")
            ok = await asyncio.wait_for(asyncio.to_thread(_probe), timeout=15)
            if ok:
                observability.record_ok("self_probe")
            else:
                observability.record_fail("self_probe", "подпроцесс не ответил")
        except asyncio.CancelledError:
            raise
        except Exception as e:
            observability.record_fail("self_probe", e)
        await asyncio.sleep(60)


async def _llm_probe_loop() -> None:
    """Обратный зонд исключённых моделей (T699, п. 3.1): раз в
    LLM_PROBE_INTERVAL_S дешёвый вызов llm.probe() по каждой паре,
    исключённой circuit breaker'ом за повторные сбои; успех возвращает
    модель в роутинг. Первая проба — через минуту после старта, не сразу."""
    await asyncio.sleep(60)
    while True:
        try:
            await asyncio.to_thread(llm_health.probe_tick)
            observability.record_ok("llm_probe")
        except asyncio.CancelledError:
            raise
        except Exception as e:
            observability.record_fail("llm_probe", e)
        await asyncio.sleep(max(60, config.LLM_PROBE_INTERVAL_S))


async def _probe_storm_alert_loop() -> None:
    """Разовый алерт о probe-шторме (2026-11-25-T1418): раз в
    PROBE_STORM_CHECK_INTERVAL_S супервизор проверяет непрерывный probe-простой
    агентов (leases.probe_storm_alert по артефактам agent-loop.sh, T1059) и
    шлёт владельцу одно уведомление — не чаще раза в PROBE_STORM_ALERT_COOLDOWN_S.
    Простой очереди из-за сбоев o3-шлюза иначе невидим: health показывает
    loop_alive=True, а задачи не берутся часами (ночь 24→25.11 — 13 ч 22 мин).
    От алерта по чужому старому шторму при рестарте защищает не задержка
    старта, а probe_stall_s: шторм засчитывается только при активном
    бэкоффе (probe-until в будущем, протухший игнорируется), а кулдаун-маркер
    state/runtime/probe-storm-alert.last переживает рестарт.
    Первый тик — через 2 мин после старта, как у соседних циклов
    (_llm_probe_loop): дать сервису подняться."""
    await asyncio.sleep(120)
    while True:
        try:
            text = await asyncio.to_thread(leases.probe_storm_alert)
            if text:
                await notify.notify_all(text)
            observability.record_ok("probe_storm")
        except asyncio.CancelledError:
            raise
        except Exception as e:
            observability.record_fail("probe_storm", e)
        await asyncio.sleep(max(60, config.PROBE_STORM_CHECK_INTERVAL_S))


async def _disk_alert_loop() -> None:
    """Разовый алерт о дисковом давлении (system.disk_pressure_alert): раз в
    DISK_ALERT_CHECK_INTERVAL_S проверяет свободное место на томе состояния
    и шлёт владельцу одно уведомление — не чаще раза в кулдаун. Забитый том
    (21.11, 18.12) роняет sqlite и ручки 500-м, а бэкапы и health ломаются
    молча — увидим до инцидента, а не по окну Errno 28 в логе."""
    await asyncio.sleep(120)
    while True:
        try:
            text = await asyncio.to_thread(system.disk_pressure_alert)
            if text:
                await notify.notify_all(text)
            # T4150: гигиена — по факту давления, независимо от кулдауна
            # уведомления (F001 кросс-ревью T4155): кулдаун глушит только
            # текст алерта. Скрипт идемпотентен, живые аренды пропускает;
            # повторные запуски гасит свой маркер в run_disk_hygiene.
            if await asyncio.to_thread(system.disk_pressure):
                cleaned = await asyncio.to_thread(system.run_disk_hygiene)
                if cleaned:
                    print(f"[disk_alert] гигиена: {cleaned}")
            observability.record_ok("disk_alert")
        except asyncio.CancelledError:
            raise
        except Exception as e:
            observability.record_fail("disk_alert", e)
        await asyncio.sleep(max(60, config.DISK_ALERT_CHECK_INTERVAL_S))


async def _backup_loop() -> None:
    # Первый тик — через 10 мин, не сразу при старте (T687): 11.11 каждый из
    # 10 рестартов порождал полный бэкап 752 МБ, а промежуточный сервер
    # pid 1155 (жил 18 с) оставил усечённый tar.gz. Сдвиг гасит и шторм
    # рестартов (несколько копий подряд), и копии от короткоживущих процессов.
    await asyncio.sleep(min(600, max(300, config.BACKUP_INTERVAL_S)))
    while True:
        try:
            await asyncio.to_thread(backup.create_backup, "auto")
            observability.record_ok("backup")
        except Exception as e:
            observability.record_fail("backup", e)
        await asyncio.sleep(max(300, config.BACKUP_INTERVAL_S))


async def _log_rotation_loop() -> None:
    """Раз в сутки: архив логов задач старше 14 дней, обрезка логов циклов
    и loops.jsonl (поручение 23.10: 44 МБ за неделю без ротации).
    Логика — в scripts/rotate-logs.sh, чтобы её можно было запускать руками."""
    while True:
        try:
            await asyncio.sleep(6 * 3600)   # проверка 4 раза в сутки, сама ротация — по дате
            proc = await asyncio.create_subprocess_exec(
                "bash", str(config.ROOT / "scripts" / "rotate-logs.sh"),
                stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.STDOUT,
                cwd=str(config.ROOT))
            out, _ = await asyncio.wait_for(proc.communicate(), timeout=120)
            observability.record_ok("log_rotation")
            if proc.returncode != 0:
                observability.record_fail(
                    "log_rotation", f"rc={proc.returncode}: {(out or b'')[-200:]!r}")
        except asyncio.CancelledError:
            raise
        except Exception as e:
            observability.record_fail("log_rotation", e)


app = FastAPI(title="Личный ИИ-ассистент", lifespan=_lifespan)
app.include_router(loom_api.router)
app.include_router(bridge.router)
app.include_router(email_mod.router)
app.include_router(settings.router)
app.include_router(system.router)
app.include_router(compute_api.router)
app.include_router(execution_api.router)
app.include_router(actions_api.router)
app.include_router(goals_api.router)
app.include_router(test_factory_api.router)
app.include_router(test_factory_api.list_router)
app.include_router(bug_reproducer_api.router)
app.include_router(bug_reproducer_api.list_router)
app.include_router(chief_api.router)
from server import voice as voice_mod
app.include_router(voice_mod.router)
from server import reqmetrics as _reqmetrics


@app.middleware("http")
async def _trace_http_middleware(request, call_next):
    """HTTP-спан на каждый запрос (T520): имя = шаблон маршрута (низкая
    кардинальность), статус, длительность. Тела запросов не пишутся.
    T3469: параллельно агрегируем метрики (GET /api/reqmetrics, диагностика)."""
    sp = observability.start_span("http", level="api")
    status_code = 500
    err = None
    _t0 = time.perf_counter()
    try:
        response = await call_next(request)
        status_code = response.status_code
        route = request.scope.get("route")
        sp["name"] = getattr(route, "path", "") or _reqmetrics.normalize_path(request.url.path)
        return response
    except Exception as exc:
        route = request.scope.get("route")
        sp["name"] = getattr(route, "path", "") or _reqmetrics.normalize_path(request.url.path)
        err = exc
        raise
    finally:
        try:
            name = sp.get("name") or request.url.path
            # rework F001 (T3469): long-poll держит соединение в ожидании —
            # его total_s это время ожидания клиента, а не работа сервера,
            # в топе по total_s он дезинформирует; помечаем для отдельной секции
            is_long_poll = (
                name == "/api/tasks/next"
                and request.query_params.get("wait_s", "0").isdigit()
                and int(request.query_params.get("wait_s", "0")) > 0)
            _reqmetrics.record(name, status_code,
                               time.perf_counter() - _t0,
                               long_poll=is_long_poll)
        except Exception:
            pass
        try:
            sp["attrs"]["http_status"] = status_code
            observability.finish_span(sp, status=str(status_code), error=err)
        except Exception:
            pass  # телеметрия не ломает обработку запроса


def _origin_ok(origin: str | None, request_host: str = "") -> bool:
    """CSWSH-защита: браузер всегда шлёт Origin. Чужие сайты отклоняем,
    локальные (любой порт, в т.ч. vite dev), запросы с этого же сервера
    (мобильная версия в локальной сети, T038: Origin = LAN-адрес ассистента)
    и вызовы без Origin (curl) — пускаем."""
    if not origin:
        return True
    host = (urlsplit(origin).hostname or "").lower()
    if host in ("127.0.0.1", "localhost", "::1"):
        return True
    req_host = (urlsplit(request_host if "//" in request_host else "//" + request_host).hostname or "").lower()
    return bool(req_host) and host == req_host


@app.middleware("http")
async def _origin_guard(request: Request, call_next):
    if request.method in ("POST", "PUT", "PATCH", "DELETE"):
        if not _origin_ok(request.headers.get("origin"), request.headers.get("host", "")):
            return JSONResponse(status_code=403, content={
                "code": "forbidden_origin",
                "message": "запрос не из локального интерфейса"})
    response = await call_next(request)
    # HTML всегда ре-валидируется (ETag/304): Safari/Chrome иначе кэшируют
    # index.html эвристически и держат старый бандл после пересборки фронта
    # (жалоба T048: «в Safari воспроизводится» — старая вкладка, старый JS).
    p = request.url.path
    if p == "/" or p.endswith("/index.html"):
        response.headers["Cache-Control"] = "no-cache"
    return response


@app.middleware("http")
async def _api_access_guard(request: Request, call_next):
    """P0-фикс T503: весь /api/* (кроме /api/health) требует локального
    клиента или валидный токен; чужой Host — 403 (DNS rebinding). Мост
    дополнительно проверяет токен сам (require_bridge_access)."""
    p = request.url.path
    if p.startswith("/api/") and p != "/api/health":
        ok, code, msg = security_mod.api_access(request)
        if not ok:
            return JSONResponse(status_code=code, content={
                "code": "forbidden_api", "message": msg})
    return await call_next(request)


_WITH_CARD_EVENTS = ("task:status", "task:updated", "agent:done")


def _with_card(event: dict) -> dict:
    """В события о задаче подкладывает полную карточку (со свежим скорингом),
    чтобы клиент обновлялся без лишнего HTTP-запроса /api/tasks/{id}."""
    if event.get("type") not in _WITH_CARD_EVENTS or event.get("task"):
        return event
    tid = event.get("task_id")
    if not tid or tid == "harvest":
        return event
    try:
        card = _task_card_any(tid)
    except Exception:
        card = None
    if card is not None:
        event["task"] = card
    return event


def _loom_update(event: dict) -> None:
    if not event["type"].startswith("ATOMLOOM.") or not event.get("task_id"):
        return
    loop = _event_loop()
    if loop is not None:
        # Never do transport work under a queue or version lock.
        loop.call_soon_threadsafe(_post_event, loop, {
            "type": "task:status", "task_id": event["task_id"],
            "loom_run": event["correlation_id"]})


def _post_event(loop: asyncio.AbstractEventLoop | None, event: dict) -> None:
    """Рассылка события по WS-клиентам; можно вызывать из любого потока.
    loop=None (нет цикла: sync-хендлер в threadpool без lifespan, тесты) —
    уведомления в каналы всё равно уходят, WS-рассылка пропускается."""
    _with_card(event)
    # T442: в WS уходит ЛЁГКАЯ карточка (хвост заметок + notes_count, текст-
    # превью) — иначе каждое событие о большой задаче несло >1 МБ всем клиентам.
    if event.get("task"):
        event["task"] = _brief_card(event["task"])
    try:
        # каналы уведомлений (T040): новые задачи и завершения дублируются
        # в Telegram/email, если настроены; сбои каналов не роняют API
        notify.on_task_event(event)
    except Exception:
        pass
    # §30 (T409): типизированный конверт + durable outbox ДО рассылки.
    # Мета-поля дублируются в само событие (WS-клиенты незнакомые поля
    # игнорируют) — совместимость фронта сохранена.
    try:
        tid = event.get("task_id") or (event.get("task") or {}).get("id")
        env = events_mod.envelope(
            str(event.get("type") or "unknown"), task_id=tid,
            payload={k: v for k, v in event.items() if k != "type"})
        event["_event_id"] = env["id"]
        event["_correlation_id"] = env["correlation_id"]
        event["_typed"] = env["typed"]
        events_mod.outbox_append(env)
    except Exception:
        pass
    if loop is None or loop.is_closed():
        return  # цикла нет (тесты/завершение) — WS-события уже некому слать
    async def _send() -> None:
        for ws in list(clients):
            try:
                await ws.send_json(event)
            except Exception:
                clients.discard(ws)
    asyncio.run_coroutine_threadsafe(_send(), loop)


def _finite_of(obj):
    """NaN/Inf в карточке роняли JSON-ответ целиком: FastAPI сериализует с
    allow_nan=False, один нечисловой float (гонка чтения данных задачи во
    время записи) превращал GET /api/tasks/<id> в 500 (13.11 T852, разово).
    Заменяем нечисловые float на None — карточка отдаётся, дефект виден."""
    import math

    def _w(o):
        if isinstance(o, dict):
            return {k: _w(v) for k, v in o.items()}
        if isinstance(o, list):
            return [_w(v) for v in o]
        if isinstance(o, float) and not math.isfinite(o):
            return None
        return o

    return _w(obj)


def _task_card_any(task_id: str) -> dict | None:
    """Как _task_card, но без 404: None, если задачи нет (для фоновых событий)."""
    t_task = store.read_task(task_id)
    if not t_task:
        return None
    return _finite_of(results.task_verification_view(t_task))


def _task_card(task_id: str, *, file_version=False) -> dict:
    t = store.read_task(task_id, file_version=file_version)
    if not t:
        raise HTTPException(404, "task not found")
    return _finite_of(results.task_verification_view(t))


# Лимиты лёгкой карточки (T442): текст в списке/WS — превью для карточки
# (полный текст всё равно режется до 200 символов в UI), заметки — только
# хвост для открытого чата. Полный вид остаётся в GET /api/tasks/{id}.
_BRIEF_TEXT_LIMIT = 400
_BRIEF_NOTES_TAIL = 5
_BRIEF_NOTE_LIMIT = 4000


def _pending_clarify_view(card: dict, notes: list[str]) -> dict | None:
    if card.get("status") in ("done", "dropped", "archived"):
        return None
    return clarify.pending_view(notes, str(card.get("id") or ""))


def _brief_card(card: dict, tail: bool = True, *, verification_normalized: bool = False) -> dict:
    """Лёгкая карточка задачи для списка и WS-рассылки.

    Полная карточка большой задачи (T376) — >1 МБ (notes + дублированный
    text/body), список из 360 задач — 24.5 МБ: UI качал его при загрузке,
    сверке каждые 20 с и в каждом WS-событии — отсюда лаги при открытии
    чата, создании задачи и уточнениях. Лёгкая карточка (~1-3 КБ) режет
    text/body до превью, notes до хвоста (+notes_count) и убирает history/
    journal; флаг brief позволяет клиенту смержить хвост заметок с уже
    загруженными (панель задачи). Совместимость: классические клиенты,
    передающие brief=false, получают полную карточку как раньше."""
    out = dict(card if verification_normalized else results.task_verification_view(card))
    text = out.get("text") or ""
    if len(text) > _BRIEF_TEXT_LIMIT:
        text = text[:_BRIEF_TEXT_LIMIT]
        out["text"] = text
        out["body"] = text
    notes = out.pop("notes", None) or []
    # После release аренда очищена. Для списка и WS сохраняем автора
    # последнего результата, пропуская служебный переход review → done.
    history = out.get("history")
    if out.get("status") == "in_progress":
        events = [h for h in (history or []) if isinstance(h, dict) and h.get("at") and h.get("reason") != "heartbeat"]
        stamps = [str(h["at"]) for h in events[-1:]]
        stamps.extend(str(n).split(": ", 1)[0] for n in notes[-1:] if re.match(r"^\d{4}-\d\d-\d\dT", str(n)))
        out["progress_at"] = max(stamps, default=out.get("created"))
    if out.get("status") in ("done", "review", "blocked", "waits_owner") and isinstance(history, list):
        for entry in reversed(history):
            if not isinstance(entry, dict) or entry.get("to") not in ("done", "blocked", "waits_owner"):
                continue
            actor = str(entry.get("actor") or "").strip()
            if actor and actor not in ("system", "owner", "user", "lease-sweep", "unknown"):
                out["result_agent"] = actor
                break
    for k in ("history", "journal"):
        out.pop(k, None)
    # каждая заметка хвоста обрезана: последние отчёты бывают по 50-100 КБ
    # (T376 — 90 КБ на 5 заметок), а хвост нужен лишь как дельта для открытого
    # чата; полные версии панель доберёт очередным GET /api/tasks/{id}
    # tail=False — режим списка (T442, второй раунд): борду хвост заметок не
    # нужен (карточка показывает только notes_count), а полный чат панель
    # задачи всё равно тянет через GET /api/tasks/{id}. Хвост оставляем только
    # в WS-событиях — там он служит дельтой для открытого чата.
    if tail:
        if isinstance(card.get("notes"), list):
            out["pending_clarify"] = _pending_clarify_view(card, notes)
        out["notes_tail"] = [
            n if len(n) <= _BRIEF_NOTE_LIMIT
            else n[:_BRIEF_NOTE_LIMIT] + "…"
            for n in notes[-_BRIEF_NOTES_TAIL:]
        ]
    else:
        out.pop("pending_clarify", None)
    out["notes_count"] = card.get("notes_count", 0) if card.get("brief") and "notes" not in card else len(notes)
    out["brief"] = True
    return out


_BRIEF_RESULT_LIMIT = 300


def _list_brief(card: dict, *, verification_normalized: bool = False) -> dict:
    """Ещё более лёгкая карточка для СПИСКА задач (T442): без notes_tail,
    plan, body-дубля; result — превью. Доска использует только статус/текст/
    счётчики; план и полный результат панель задачи берёт из GET детали.
    T3469 (09.12): intent и handoff тоже уходят из списка — борда их не
    читает, а на больших карточках они стоят больше половины payload
    (5.8 МБ списка: intent 2.7 МБ + handoff 0.7 МБ); панель задачи берёт
    их из GET /api/tasks/{id}."""
    out = _brief_card(card, tail=False, verification_normalized=verification_normalized)
    out.pop("plan", None)
    out.pop("body", None)
    out.pop("intent", None)
    out.pop("handoff", None)
    r = out.get("result")
    if r and len(r) > _BRIEF_RESULT_LIMIT:
        out["result"] = r[:_BRIEF_RESULT_LIMIT] + "…"
    return out


def _brief_if(card, brief):
    """_brief_card, если brief и карточка есть; иначе карточка как есть."""
    return _brief_card(card) if (brief and card is not None) else card


# пары (task_id, agent), по которым зомби-heartbeat уже уведомлён (см.
# heartbeat_task: одно уведомление на пару, а не на каждый холостой 409)
_zombie_notified: set[tuple[str, str]] = set()
# счётчик 409-heartbeat на пару (task_id, agent) — см. heartbeat_task:
# ПЕРВЫЙ 409 — штатный финальный бит companion-цикла (release у агента
# случается раньше, чем цикл успевает убить бийт, окно гонки до ~60 с),
# письмо шлём только если отправитель ИГНОРИРУЕТ 409 и стучит повторно
# (T466: письмо на каждый release — 9 с после release T465 в 11:37:06)
_zombie_409: dict[tuple[str, str], int] = {}


def _zombie_health() -> dict:
    """Осиротевшие продлеватели (409-heartbeat по задачам без аренды) для
    /api/health: top-виновники и сумма. Шторм T3174 (08.12, 617×409 за 11 ч)
    был виден только грепом access-лога — теперь виден в health сразу."""
    top = sorted(_zombie_409.items(), key=lambda kv: -kv[1])[:5]
    return {"total": sum(_zombie_409.values()),
            "top": [{"task_id": t, "agent": a, "count": n} for (t, a), n in top
                    if n >= 2]}


def _agent_heartbeat_age() -> float | None:
    """Сколько секунд назад ИИ-агент последний раз подтвердил, что он на
    связи и следит за очередью. Файл state/runtime/agent.heartbeat пишет сам
    агент (каждая проверка очереди). None — агент ещё ни разу не появлялся."""
    try:
        st = (config.RUNTIME / "agent.heartbeat").stat()
    except OSError:
        return None
    return max(0.0, time.time() - st.st_mtime)


def _lan_ip() -> str | None:
    """LAN-адрес этой машины (этап 1 мобильной версии, T038): соединение на
    публичный DNS-адрес не отправляет пакетов, но выбирает исходящий интерфейс."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(("8.8.8.8", 80))
        return s.getsockname()[0]
    except OSError:
        return None
    finally:
        s.close()


@app.get("/api/mobile/info")
async def mobile_info():
    """Данные для QR «мобильная версия» (T038): URL, по которому телефон
    в локальной сети открывает сайт. bind_all=false — сервер слушает только
    loopback, QR не покажется (нужен рестарт с ASSISTANT_HOST=0.0.0.0)."""
    ip = _lan_ip()
    bind_all = os.environ.get("ASSISTANT_HOST", "0.0.0.0") not in ("127.0.0.1", "localhost", "::1")
    url = f"http://{ip}:8700/" if ip else None
    return {"lan_ip": ip, "port": 8700, "url": url, "bind_all": bind_all}


@app.get("/api/mobile/qr")
async def mobile_qr_url(request: Request):
    """Ссылка для QR С ТОКЕНОМ моста: телефон, отсканировавший её, получает
    полный функционал (мост). Endpoint отвечает ТОЛЬКО loopback-клиентам —
    токен не утекает в локальную сеть через API."""
    client = (request.client.host if request.client else "") or ""
    if not security_mod._is_local_client(client):
        raise HTTPException(403, "доступно только локально")
    ip = _lan_ip()
    if not ip:
        return {"url": None, "reason": "нет LAN-интерфейса"}
    token = security_mod.bridge_expected_token()
    url = f"http://{ip}:8700/" + (f"?bt={token}" if token else "")
    return {"url": url, "with_token": bool(token)}


@app.get("/api/mobile/qr.svg")
async def mobile_qr_svg(request: Request):
    """QR-код мобильной ссылки (то же, что /api/mobile/qr, картинкой SVG).
    Только loopback — токен моста не раздаётся по сети."""
    client = (request.client.host if request.client else "") or ""
    if not security_mod._is_local_client(client):
        raise HTTPException(403, "доступно только локально")
    ip = _lan_ip()
    if not ip:
        raise HTTPException(404, "нет LAN-интерфейса")
    token = security_mod.bridge_expected_token()
    url = f"http://{ip}:8700/" + (f"?bt={token}" if token else "")
    try:
        import io

        import qrcode
        import qrcode.image.svg

        img = qrcode.make(url, image_factory=qrcode.image.svg.SvgPathImage, box_size=8, border=2)
        buf = io.BytesIO()
        img.save(buf)
        return Response(content=buf.getvalue(), media_type="image/svg+xml")
    except ImportError:
        raise HTTPException(503, "сервер без модуля qrcode (uv pip install qrcode)")


def _safe_stats(fn):
    """Опциональная статистика не должна ломать health: ночью 21.11 сбой
    sqlite-кэша (том 97%, sqlite не мог создать WAL) ронял /api/health
    500-м, а по нему следят циклы и вотчдог (задача 2026-11-21-T1358)."""
    try:
        return fn()
    except Exception:
        return {"error": True}


def _disk_stats() -> dict:
    """Свободное место на томе состояния: при забитом диске sqlite не может
    создать WAL/временные файлы и роняет ручки (21.11, 03:57–04:35 МСК)."""
    try:
        usage = shutil.disk_usage(config.STATE)
        return {"free_gb": round(usage.free / (1 << 30), 1),
                "total_gb": round(usage.total / (1 << 30), 1),
                "percent_used": round(usage.used / usage.total * 100, 1)}
    except Exception:
        return {"error": True}


# T3174 (09.12): тяжёлая часть /api/health — stuck-скан каталога задач и
# статус оркестратора (оба читают все ~1900 карточек). Health поллят все
# циклы (каждые 8–60 с), вотчдог и UI; под нагрузкой скан растягивался до
# 10 с, probe-таймаут циклов (curl -m 3) не проходил — агенты считали
# сервер мёртвым, не брали задачи и очередь стояла часами. Кэш 10 с
# (double-checked под lock'ом): первый запрос считает, остальные получают
# готовое. Дешёвые поля (mcp.stats, llm-метрики) остаются живыми.
_HEALTH_HEAVY_TTL_S = 10.0
_health_heavy_cache: dict = {"ts": 0.0, "open_count": None, "stuck": None, "orchestrator": None}
_HEALTH_HEAVY_LOCK = threading.Lock()


def _health_heavy(open_count: int, *, idle: bool = False) -> tuple[dict, dict]:
    """Stuck-детект и статус оркестратора с кэшем 10 с (см. комментарий выше)."""
    c = _health_heavy_cache
    now_ts = time.time()
    if (c["stuck"] is not None and c["open_count"] == open_count
            and now_ts - c["ts"] < _HEALTH_HEAVY_TTL_S):
        return c["stuck"], c["orchestrator"]
    with _HEALTH_HEAVY_LOCK:
        now_ts = time.time()
        if (c["stuck"] is not None and c["open_count"] == open_count
                and now_ts - c["ts"] < _HEALTH_HEAVY_TTL_S):
            return c["stuck"], c["orchestrator"]
        # Подозрения на зависание (T623, P3 из анализа T460): in_progress с
        # протухшей арендой, in_progress вовсе без аренды, задачи в backoff
        # (attempts>=3 или next_claim_after ещё не наступил). Помогает замечать
        # залипшие задачи без ручного grep по state/tasks.
        now_utc = datetime.now(timezone.utc)
        stuck = {
            "total": 0,
            "expired_lease": [],   # in_progress, аренда есть, но lease_until в прошлом
            "no_lease": [],        # in_progress, аренды нет вовсе
            "backoff": [],         # attempts>=3 или ждёт next_claim_after
            "starved": [],         # open, недоступные ни одному включённому агенту (runner/needs)
        }
        snapshot = None
        try:
            active_leases = leases.active()
            if idle:
                snapshot = []
            elif store.observed_tasks() is not None:
                snapshot = store.list_tasks(queue_order=False, use_snapshot=True)
            else:
                snapshot = store.list_tasks(queue_order=False)
            for t in snapshot:
                if t.get("status") != "in_progress":
                    continue
                tid = t.get("id") or ""
                if not tid:
                    continue
                if tid not in active_leases:
                    stuck["no_lease"].append(tid)
                    continue
                info = active_leases[tid]
                raw_until = info.get("lease_until") or t.get("lease_until") or ""
                try:
                    if info.get("stale") or (
                            raw_until and store.parse_dt(str(raw_until)) < now_utc):
                        stuck["expired_lease"].append(tid)
                except (ValueError, TypeError):
                    stuck["expired_lease"].append(tid)
            for t in snapshot:
                if t.get("status") != "open":
                    continue
                tid = t.get("id") or ""
                if not tid:
                    continue
                try:
                    attempts = int(t.get("attempts") or 0)
                except (TypeError, ValueError):
                    attempts = 0
                raw_after = str(t.get("next_claim_after") or "")
                waiting = False
                if raw_after:
                    try:
                        waiting = store.parse_dt(raw_after) > now_utc
                    except (ValueError, TypeError):
                        waiting = False
                if attempts >= 3 or waiting:
                    stuck["backoff"].append(tid)
            try:
                starved = queue_service.starved_open_tasks(snapshot)
            except Exception:  # диагностика не должна ломать health
                starved = []
            stuck["starved"] = [s["id"] for s in starved]
            stuck["total"] = (len(stuck["expired_lease"]) + len(stuck["no_lease"])
                              + len(stuck["backoff"]) + len(stuck["starved"]))
        except Exception:  # диагностика не должна ломать health
            stuck = {"total": 0, "expired_lease": [], "no_lease": [], "backoff": [],
                     "starved": [], "error": True}
        orch_status = orchestrator.status(open_count, snapshot=snapshot)
        c["ts"], c["stuck"], c["orchestrator"], c["open_count"] = time.time(), stuck, orch_status, open_count
        return stuck, orch_status


_index_state = {"status": "ready"}
_health_detail = {}
_health_detail_locks = [threading.RLock() for _ in range(32)]
_quality_report_lock = threading.Lock()


def _detail(name, load, ttl=10):
    # Статистика меняется медленнее операций очереди. Аренды, счётчики
    # запущенных задач и признаки готовности всегда получаем заново.
    key = (config.STATE, name)
    if config.EVAL_REPLAY:
        return load()
    # Quality reports can touch thousands of records. Never share their lock
    # with liveness probes, even in case of a hash collision.
    lock = (_quality_report_lock if isinstance(name, tuple) and name[0] == "quality-report"
            else _health_detail_locks[hash(key) % len(_health_detail_locks)])
    with lock:
        row = _health_detail.get(key)
        if not row or time.monotonic() - row[0] >= ttl:
            value = load()
            if len(_health_detail) >= 64:
                _health_detail.clear()
            row = (time.monotonic(), value)
            _health_detail[key] = row
        return row[1]


def _newest_server_code():
    # рестарт-детектор (T427/P0-2): самый свежий mtime server/*.py против
    # старта процесса. Правки «на диске, но не в рантайме» висели днями —
    # теперь это видно в health и в бейдже «Диагностики».
    code_newest = 0.0
    code_newest_name = ""
    try:
        server_root = config.ROOT / "server"
        for directory, dirs, files in os.walk(server_root):
            dirs[:] = [d for d in dirs if not d.startswith(".") and d != "__pycache__"]
            for name in files:
                if not name.endswith(".py"):
                    continue
                path = Path(directory) / name
                _mt = path.stat().st_mtime
                if _mt > code_newest:
                    code_newest, code_newest_name = _mt, str(path.relative_to(server_root))
    except OSError:
        pass
    return code_newest, code_newest_name


@app.get("/api/health")
async def health_http(live: bool = False):
    """A liveness poll needs only a responsive event loop. Preserve full diagnostics by default."""
    if live:
        return {"ok": True}
    from starlette.concurrency import run_in_threadpool
    return await run_in_threadpool(health)


def health():
    """Живой честный статус: не «сервер отвечает», а реально ли ассистент
    может и работает. engine_ready=false — решающие LLM выключены, решение
    задач берёт на себя ИИ-агент (интерактивный исполнитель); на связи ли он —
    показывает agent_alive/agent_last_seen (heartbeat агента)."""
    engine_mode = config.EXECUTOR in ("engine", "autopilot")
    # T499: провайдер может быть настроен, но выключен владельцем
    # (llm.disabled) — считать его готовым нельзя, иначе фронт показывает
    # AI-кнопки («Распараллелить»), а сервер падает в фолбэк.
    exec_roles = config.enabled_llm_roles("exec")
    llm_readiness = llm.readiness()
    # счётчики статусов — из SQLite-индекса (group by), а НЕ два полных скана
    # каталога задач (health поллит каждый агент каждые ~60 с; фикс 23.10)
    if _index_state["status"] == "warming":
        index_stats = search_index.startup_stats()
    else:
        index_stats = _detail(("search-stats", search_index.revision()), search_index.stats, ttl=2)
    by_status: dict = index_stats.get("by_status") or {}
    if not by_status and _index_state["status"] not in ("warming", "warming_context"):
        by_status = {}
        for t in store.list_tasks(queue_order=False, use_snapshot=True):
            by_status[t.get("status", "open")] = by_status.get(t.get("status", "open"), 0) + 1
    open_count = int(by_status.get("open", 0))
    hb = _agent_heartbeat_age()
    active_leases = leases.active()
    loops = observability.status()
    loop_hb = None
    flags = agents.read_flags()
    for agent_name in config.AGENT_LOOP_AGENTS:
        if not flags.get(agents._norm(agent_name), True):
            continue
        # CLI нет — цикл не заведётся, из живости его исключаем
        cli = _LOOP_CLI.get(agent_name, agent_name)
        if not _detail(("cli", cli, tuple(os.get_exec_path())), lambda: shutil.which(cli), ttl=5):
            continue
        try:  # живость headless-цикла: файл обновляет сам цикл каждые 30 с
            age = max(0.0, time.time() - (config.RUNTIME /
                      f"agent-loop-{agent_name}.heartbeat").stat().st_mtime)
        except OSError:
            continue
        loop_hb = age if loop_hb is None else min(loop_hb, age)
    if not config.AGENT_LOOP_AGENTS:
        try:  # совместимость: список агентов пуст — смотрим старый opencode-файл
            loop_hb = max(0.0, time.time() -
                          (config.RUNTIME / "agent-loop-opencode.heartbeat").stat().st_mtime)
        except OSError:
            pass
    code_newest, code_newest_name = _detail(("server-code", config.ROOT), _newest_server_code, ttl=2)
    restart_needed = bool(code_newest) and code_newest > _PROC_START + 5

    try:
        if _index_state["status"] == "warming":
            stuck = dict(total=0, expired_lease=[], no_lease=[], backoff=[], starved=[])
            orch_status = orchestrator.status(open_count, snapshot=[])
        else:
            stuck, orch_status = _health_heavy(open_count, idle=not (open_count or by_status.get("in_progress") or active_leases))
    except Exception:  # диагностика не должна ломать health
        stuck = {"total": 0, "expired_lease": [], "no_lease": [], "backoff": [], "starved": [],
                 "error": True}
        orch_status = orchestrator.status(open_count)

    return {
        "ok": True,
        "executor": config.EXECUTOR,
        "code": {
            "newest_mtime": store.fmt_dt(datetime.fromtimestamp(
                code_newest, timezone.utc)) if code_newest else None,
            "newest_file": code_newest_name,
            "proc_started": store.fmt_dt(datetime.fromtimestamp(
                _PROC_START, timezone.utc)),
            "restart_needed": restart_needed,
        },
        "autopilot_s": config.AUTOPILOT_POLL_S if engine_mode else 0,
        "exec_roles": len(exec_roles),
        "engine_ready": llm_readiness["exec"]["available"],
        # Этап 05 (T517): честные состояния READY/DEGRADED/UNAVAILABLE
        # по каждой настроенной паре provider/model — с причиной неготовности
        "llm_readiness": llm_readiness,
        # советник настроен? — фронт прячет AI-кнопки, пока моделей нет
        # (раньше кнопки были всегда и падали 502 «...None»);
        # T499: выключенные провайдеры (llm.disabled) не считаются готовыми
        "adviser_ready": llm_readiness["adviser"]["available"],
        "sandboxed": config.is_sandboxed(),
        "running": runner.active_count(),
        "in_progress": int(by_status.get("in_progress", 0)),
        "open_tasks": open_count,
        "agent_alive": hb is not None and hb < 600,
        "agent_last_seen": hb,
        "stuck_tasks": stuck,
        "loop_alive": loop_hb is not None and loop_hb < 3 * max(30, config.AGENT_LOOP_SUPERVISE_S),
        "loop_last_seen": loop_hb,
        "leases": {tid: {"agent": l.get("agent"), "started": l.get("started"),
                         "lease_until": l.get("lease_until"),
                         "stale": l.get("stale")}
                   for tid, l in active_leases.items()},
        "loops": loops,
        "search_index": {**index_stats, "status": _index_state["status"]},
        "queue_metrics": {
            "oldest_open": index_stats.get("oldest_open"),
            "oldest_in_progress": index_stats.get("oldest_in_progress"),
            "avg_claim_latency_s": index_stats.get("avg_claim_latency_s"),
            "last_terminal": index_stats.get("last_terminal"),
        },
        "llm_metrics": _detail("llm_metrics", lambda: llm.llm_metrics(limit=20)),
        "mcp": mcp.stats(),
        "orchestrator": orch_status,
        "cache": _detail("cache", lambda: _safe_stats(cache.stats)),
        "disk": _detail("disk", lambda: _disk_stats()),
        "zombie_heartbeats": _zombie_health(),
        "learning": _detail("learning", lambda: learning.stats()),
        "resources": resources.active(),
    }


@app.get("/api/quality/dashboard")
def quality_dashboard(window_days: int = 14):
    """Метрики качества очереди (T427/P4-17): reopen-rate, доля blocked,
    медианное время решения, тренд done по дням. Данные — из history задач."""
    days = max(1, min(window_days, 60))
    return _detail(("quality-report", config.TASKS, days), lambda: quality_dash.dashboard(window_days=days), ttl=30)


@app.post("/api/notify")
async def api_notify(payload: dict):
    """Инфраструктурные алерты агентских циклов (auth-надзор, повторные сбои)
    владельцу: {text}. Ограничение частоты — на стороне вызывающего."""
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(422, "пустой text")
    await notify.notify_all(text[:2000])
    return {"ok": True}


# Только версии файлов и статусы проверки. Перед каждой сверкой перечитываем
# актуальные версии, включая прямые правки Markdown без изменения rev.
_board_versions: OrderedDict[str, dict] = OrderedDict()
_board_lock = threading.Lock()


_board_wire = {}
_last_board_tag = None


def _tasks_etag(rows, *, brief: bool, board: bool):
    global _last_board_tag
    # Одна версия списка неизменяема до следующей публикации board_cache.
    last = _last_board_tag
    if board and last and last[0] is rows:
        return last[1]
    fingerprint = hashlib.sha1(
        (json.dumps(rows) + str(bool(brief))).encode()).hexdigest()[:16]
    etag = f'W/"tasks-{fingerprint}"'
    if board:
        _last_board_tag = (rows, etag)
    return etag


def _board_changes(etag, base, rows, tasks):
    versions = {tid: (version, verification) for tid, version, verification in rows}
    if len(versions) != len(rows):  # дубли id нельзя однозначно слить
        return None
    with _board_lock:
        prior = _board_versions.get(base)
        _board_versions[etag] = versions
        _board_versions.move_to_end(etag)
        while len(_board_versions) > 12:
            _board_versions.popitem(last=False)
    if prior is None:
        return None
    return {
        "base": base,
        "removed": sorted(prior.keys() - versions.keys()),
        "changed": [t if t.get("brief") else _list_brief(t, verification_normalized=True) for t in tasks
                    if versions[t["id"]] != prior.get(t["id"])],
    }


@app.get("/api/overview/day")
def day_overview():
    from server import briefing
    return _detail("day-overview", briefing.overview, ttl=30)


@app.get("/api/duty/threads")
def duty_threads():
    from server import briefing
    try:
        reg = briefing.registry()
    except (OSError, ValueError):
        raise HTTPException(503, "Реестр временно недоступен")
    fields = ("id channel link title author created last_at last_author reply_count needs_reply status draft "
              "drafted_at solution review_verdict review_feedback review_rounds reviewed_at review_requested_at "
              "sent_at resolved_at owner_refine owner_refine_at owner_refine_done_at messages facts link_check "
              "draft_history").split()
    try:
        evidence = json.loads((config.SKILLS / "дежурство-oms-duty" / "thread-evidence.json").read_text())
    except (OSError, ValueError):
        evidence = {}
    rows = []
    for t in reg["threads"]:
        if not isinstance(t, dict) or not re.fullmatch(r"[a-zA-Z0-9_-]+", str(t.get("id") or "")):
            continue
        entry = {k: t[k] for k in fields if k in t}
        if isinstance(evidence, dict) and t["id"] in evidence:
            entry["evidence"] = evidence[t["id"]]
        rows.append(entry)
    return dict(updated_at=reg.get("updated_at"), threads=rows)


@app.get("/api/duty/instances")
def duty_instances():
    """Только состояние экземпляров дежурства. Нет текстов и журналов чужих задач."""
    def load():
        cards, _ = board_cache.read(lambda card: _finite_of(_list_brief(card)), reuse=not config.EVAL_REPLAY)
        return [{k: row.get(k) for k in ("id", "status", "skill", "created", "updated")}
                for row in cards if row.get("skill") == "дежурство-oms-duty"]
    return load()


@app.get("/api/tasks")
def list_tasks(response: Response, status: str | None = None, tag: str | None = None,
               q: str | None = None, brief: bool = False,
               if_none_match: str | None = Header(default=None),
               changes: bool = False, accept_encoding: str = Header(default="")):
    """brief=1 — превью без истории. Для доски changes=1 разрешает ответ
    с изменениями относительно If-None-Match. После рестарта, вытеснения
    версии или при первом запросе передаём полный список."""
    board = changes and brief and not (status or tag or q)
    if board:
        try:
            out, rows = board_cache.read(lambda card: _finite_of(_list_brief(card)), reuse=not config.EVAL_REPLAY)
        except (OSError, ValueError, TypeError, KeyError, sqlite3.Error):
            # Индекс одноразовый, источник данных доступен независимо от него.
            out, rows = None, []
    if not board or out is None:
        out = [results.task_verification_view(t) for t in store.list_tasks(
            status=status, tag=tag, q=q, file_version=True, queue_order=not board)]
        out.sort(key=lambda t: t.get("updated", ""), reverse=True)
        rows = [(t["id"], t.pop("_file_version"), t.get("verification")) for t in out]
    etag = _tasks_etag(rows, brief=brief, board=board)
    headers = {"ETag": etag}
    if board:
        # Дельту может применить только клиент с соответствующей базой.
        headers.update({"Cache-Control": "no-store", "Vary": "Accept-Encoding"})
    if if_none_match == etag:
        return Response(status_code=304, headers=headers)
    if not board:
        if brief:
            out = [_list_brief(t, verification_normalized=True) for t in out]
        # Сериализация всей истории в event loop задерживает даже /health.
        return _list_response(out, accept_encoding, headers)

    cache_key = (str(config.STATE), etag, "gzip" in [enc.strip().lower() for enc in accept_encoding.split(",")])
    cached = _board_wire.get(cache_key) if not if_none_match else None
    if cached:
        return Response(cached[0], media_type="application/json", headers=cached[1])
    data = _board_changes(etag, if_none_match, rows, out)
    if data is None:
        data = [t if t.get("brief") else _list_brief(t, verification_normalized=True) for t in out]
        result = _list_response(data, accept_encoding, headers)
        with _board_lock:
            if len(_board_wire) >= 2:
                _board_wire.clear()
            _board_wire[cache_key] = (result.body, dict(result.headers))
        return result
    return _list_response(data, accept_encoding, headers)


def _list_response(data, accept_encoding: str, headers: dict, *, if_none_match=None):
    """Готовим большие списки в рабочем потоке, до возврата в цикл событий."""
    data = _finite_of(data)
    try:
        result = JSONResponse(data, headers=headers)
    except TypeError:  # редкие старые значения frontmatter (set, bytes)
        from fastapi.encoders import jsonable_encoder
        result = JSONResponse(jsonable_encoder(data), headers=headers)
    if "ETag" not in headers:
        # Снимок входящих учитывает область, статус и истечение отложений.
        etag = 'W/"inbox-' + hashlib.sha256(result.body).hexdigest()[:24] + '"'
        headers["ETag"] = etag
        if if_none_match == etag:
            return Response(status_code=304, headers=headers)
        result.headers["ETag"] = etag
    if len(result.body) >= 4096 and any(
            enc.strip().lower() == "gzip" for enc in accept_encoding.split(",")):
        headers["Content-Encoding"] = "gzip"
        return Response(gzip.compress(result.body, compresslevel=1),
                        media_type="application/json", headers=headers)
    return result


@app.get("/api/tasks/{task_id}/log")
def task_log(task_id: str, tail: int = 10):
    """История шагов задачи отдельным эндпоинтом: карточка задачи больше
    не тащит весь лог в каждом чтении (list_tasks(N) = N чтений логов).
    T676 (11.11): при выводе в чате решаемой задачи лог ограничен
    последними 10 строками (дефолт tail); больше — только явно ?tail=N."""
    return {"id": task_id, "log": store.read_log(task_id, tail=max(1, min(tail, 5000)))}


# --- Потребление LLM по задаче (T620, уточнение владельца 08.11) ------------

_LLM_USAGE_MOD = None
_LLM_USAGE_MOD_MTIME = 0.0
_LLM_USAGE_SNAPSHOT: dict = dict(ts=0.0, reqs=None, windows=None)


def _llm_usage_module():
    """Загружает scripts/llm-usage.py (дефис в имени — обычный import нельзя).

    Модуль перезагружается при изменении файла скрипта (T620, 09.11): правки
    учёта подхватываются эндпоинтом без рестарта сервера. Иначе фикс живёт
    в файле, а эндпоинт молчит по старому коду — дважды вводил владельца
    в заблуждение (таймзонный фикс 09.11 не был виден в UI)."""
    global _LLM_USAGE_MOD, _LLM_USAGE_MOD_MTIME
    path = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))),
                        "scripts", "llm-usage.py")
    try:
        mtime = os.path.getmtime(path)
    except OSError:
        mtime = 0.0
    if _LLM_USAGE_MOD is not None and mtime and mtime != _LLM_USAGE_MOD_MTIME:
        _LLM_USAGE_MOD = None                      # скрипт изменился — сброс
        _LLM_USAGE_SNAPSHOT.update(ts=0.0, reqs=None, windows=None)
    if _LLM_USAGE_MOD is None:
        import importlib.util
        spec = importlib.util.spec_from_file_location("assistant_llm_usage", path)
        if spec is None or spec.loader is None:
            raise FileNotFoundError(path)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        _LLM_USAGE_MOD = mod
        _LLM_USAGE_MOD_MTIME = mtime
    return _LLM_USAGE_MOD


@app.get("/api/tasks/{task_id}/llm-usage")
def task_llm_usage(task_id: str):
    """Потребление ИИ-запросов задачей (T620): расчёт по логам локального
    o3-прокси (scripts/llm-usage.py), атрибуция CLI-сессий к окнам
    claim->release из истории задач. Снимок прокси-логов кэшируется на 120 с:
    обход ~50 МБ jsonl занимает секунды, а панель задачи опрашивает часто."""
    out = dict(ok=False, task_id=task_id, matched=0, windows=[],
               rows=[], total=dict(requests=0, input=0, output=0, cache=0))
    try:
        mod = _llm_usage_module()
    except Exception as e:  # скрипта нет/не читается — UI просто не покажет бейдж
        out["error"] = "llm-usage module unavailable: %s" % e
        return out
    now = time.time()
    snap = _LLM_USAGE_SNAPSHOT
    if snap["reqs"] is None or now - snap["ts"] > 120:
        try:
            reqs = mod.load_requests()
            windows = mod.load_task_windows()
            mod.assign_tasks(reqs, windows)
        except Exception as e:
            out["error"] = "llm-usage snapshot failed: %s" % e
            return out
        snap.update(ts=now, reqs=reqs, windows=windows)
    from collections import defaultdict
    rows = defaultdict(lambda: [0, 0, 0, 0])
    for r in snap["reqs"]:
        if r.get("task") != task_id:
            continue
        out["matched"] += 1
        v = rows[(r["agent"], r["model"])]
        v[0] += 1
        v[1] += r["in"]
        v[2] += r["out"]
        v[3] += r["cache"]
    out["rows"] = [dict(agent=a, model=m, requests=v[0], input=v[1],
                        output=v[2], cache=v[3])
                   for (a, m), v in sorted(rows.items(), key=lambda kv: -kv[1][1])]
    total = out["total"]
    for v in rows.values():
        total["requests"] += v[0]
        total["input"] += v[1]
        total["output"] += v[2]
        total["cache"] += v[3]
    out["windows"] = [dict(agent=a, start=s.isoformat(sep=" "), end=e.isoformat(sep=" "))
                      for a, s, e in snap["windows"].get(task_id) or []]
    out["ok"] = True
    return out


# --- Полная стоимость и скорость поручения (assistant-013, волна 0, T740) ---

def _usage_snapshot():
    """Общий снимок прокси-логов для /llm-usage-подобных эндпоинтов (кэш 120 с):
    обход ~50 МБ jsonl занимает секунды, а панель задачи опрашивает часто.
    Возвращает модуль llm-usage; reqs/windows берёт из _LLM_USAGE_SNAPSHOT."""
    mod = _llm_usage_module()
    now = time.time()
    snap = _LLM_USAGE_SNAPSHOT
    if snap["reqs"] is None or now - snap["ts"] > 120:
        reqs = mod.load_requests()
        windows = mod.load_task_windows()
        mod.assign_tasks(reqs, windows)
        snap.update(ts=now, reqs=reqs, windows=windows)
    return mod


@app.get("/api/tasks/{task_id}/cost")
def task_cost(task_id: str):
    """Полная стоимость задачи (assistant-013, T740): время по фазам
    (очередь / решение / модель / инструменты / ожидание владельца) из
    истории задач + токены, кэш, повторы, ошибки и вызовы инструментов из
    логов o3-прокси. Неатрибутированные запросы окна — отдельным блоком
    unknown (CLI-токены вне атрибуции не равны нулю)."""
    task = store.read_task(task_id)
    if task is None:
        raise HTTPException(status_code=404, detail="task not found")
    try:
        _usage_snapshot()
    except Exception as e:
        return dict(ok=False, task_id=task_id, error="usage snapshot failed: %s" % e)
    snap = _LLM_USAGE_SNAPSHOT
    return cost.task_cost(task, snap["reqs"], snap["windows"])


@app.get("/api/cost/pending")
def cost_pending():
    """Сводка затрат незавершённых/неуспешных задач (assistant-013, T740):
    цена и задержка принятого результата против затрат незавершённых.
    Бейдж незавершённых в UI берётся отсюда (кэш общего снимка 120 с)."""
    try:
        _usage_snapshot()
    except Exception as e:
        return dict(ok=False, error="usage snapshot failed: %s" % e)
    snap = _LLM_USAGE_SNAPSHOT
    return cost.pending_summary(store.list_tasks(), snap["reqs"], snap["windows"])


@app.get("/api/tasks/search")
def search_tasks(q: str, status: str | None = None, limit: int = 50):
    def _search():
        return search_index.search(q, status=status, limit=max(1, min(limit, 200)))
    result, hit = cache.get_or_set(cache.key("tasks-search-v2", q, status, limit,
                                           search_index.revision()), _search, ttl_s=60)
    return result


@app.get("/api/context/search")
def search_context(q: str, limit: int = 8, browse: bool = False, kind: str = "all",
                   order: str = "relevance", offset: int = 0):
    cap = max(1, min(limit, 50))
    if browse:
        if (kind not in ("all", "task", "knowledge", "skill", "context", "inbox")
                or order not in ("relevance", "newest") or offset < 0):
            raise HTTPException(400, "Проверьте фильтр, сортировку и номер страницы")
        q = q.strip()
        key = cache.key("context-page-v1", q, kind, order, offset, cap,
                        search_index.revision(), context_search._DOC_CACHE.get("built"))
        return cache.recent(key, lambda: context_search.search_page(
            q, kind=kind, order=order, offset=offset, limit=cap), ttl_s=5)

    def _search():
        hits = context_search.current_task_hits(context_search.search(q, limit=cap), q)
        # T776: FTS-хиты задач (полный текст с журналом) вперёд размытого
        # скоринга — дословный поиск по ID/кодам из хода работы важнее
        # морфологического совпадения; дубли по task_id убираем.
        fts = context_search.fts_task_hits(q, limit=min(5, cap))
        seen = set(h.get("task_id") for h in fts)
        return fts + [h for h in hits if h.get("task_id") not in seen][:max(0, cap - len(fts))]
    result, hit = cache.get_or_set(cache.key("context-search-v2", q, limit,
                                           search_index.revision(),
                                           context_search._DOC_CACHE.get("built")), _search, ttl_s=5)
    return result


@app.get("/api/llm/metrics")
def llm_metrics():
    return llm.llm_metrics(limit=200)


@app.get("/api/reqmetrics")
def req_metrics(limit: int = 20):
    """Метрики HTTP-запросов (T3469): агрегат по шаблонам маршрутов с
    рестарта сервера — счётчики, ошибки, средняя/p95/max латентность,
    суммарное время. Топ по total_s показывает, куда уходит время сервера."""
    snapshot = _reqmetrics.snapshot(limit=limit)
    snapshot["pressure"] = runtime_control.pressure()
    snapshot["slow"] = runtime_control.slow_routes(_reqmetrics.snapshot(limit=128))
    snapshot["index"] = _index_state["status"]
    return snapshot


# --- Этап 05 (T517): готовность моделей, registry, router, learning ---------

@app.get("/api/llm/readiness")
def llm_readiness():
    """Честные состояния READY/DEGRADED/UNAVAILABLE по ролям и парам
    provider/model — с причиной неготовности каждой."""
    return llm.readiness()


@app.get("/api/llm/registry")
def llm_registry():
    """Model Capability Registry: паспортные и проверенные свойства пар."""
    return {"models": model_registry.read_all()}


@app.post("/api/llm/probe")
async def llm_probe(payload: dict):
    """Реальная проба модели (минимальный вызов) + запись в registry."""
    provider = str(payload.get("provider") or "").strip()
    model = str(payload.get("model") or "").strip()
    if not provider:
        raise HTTPException(400, "provider required")
    return await asyncio.to_thread(
        model_registry.probe_and_record, provider, model)


@app.get("/api/learning/evaluate")
def learning_evaluate():
    """Holdout-оценка и калибровка модели успешности (для владельца/UI)."""
    return learning.evaluate()


@app.post("/api/learning/promote-shadow")
def learning_promote_shadow():
    """Промоут shadow-модели (фактический успех) в основную — осознанное
    действие владельца; shadow до этого в маршрутизации не участвует."""
    return learning.promote_shadow()


# --- Обучение на действиях владельца (промпт 04/30, T1513) ------------------

@app.post("/api/learning/feedback")
def learning_feedback(payload: dict):
    """Захват исправления владельца как FeedbackExample + proposed-правило."""
    if not preferences.enabled():
        raise HTTPException(403, "learning-by-demonstration выключен (ASSISTANT_PREFERENCES=0)")
    task_id = str(payload.get("task_id") or "").strip()
    instruction = str(payload.get("user_instruction") or "").strip()
    if not task_id or not instruction:
        raise HTTPException(400, "task_id и user_instruction обязательны")
    res = preferences.capture_feedback(
        task_id=task_id,
        user_instruction=instruction,
        original=str(payload.get("original") or ""),
        edited=str(payload.get("edited") or ""),
        context_scope=payload.get("context_scope") or {},
        event_id=str(payload.get("event_id") or "") or None,
        actor=str(payload.get("actor") or "owner"),
    )
    if res.get("error"):
        raise HTTPException(422, res["error"])
    return res


@app.get("/api/learning/proposals")
def learning_proposals():
    """Предложенные правила, ожидающие решения владельца."""
    return {"proposals": preferences.list_proposals(),
            "enabled": preferences.enabled()}


@app.post("/api/learning/rules")
def remember_rule(payload: dict, request: Request):
    security_mod.require_owner_decision(request, "learning.rules")
    if not preferences.enabled():
        raise HTTPException(403, "Правила отключены")
    try:
        return {"rule": preferences.remember(payload.get("text"), payload.get("tags", []))}
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/learning/rules/{rule_id}/enable")
@app.post("/api/learning/rules/{rule_id}/delete")
def learning_rule_manage(rule_id: str, request: Request):
    security_mod.require_owner_decision(request, "learning.rules")
    try:
        if request.url.path.endswith("/delete"):
            return {"rule": preferences.delete_rule(rule_id)}
        return {"rule": preferences.decide_rule(rule_id, "enable")}
    except KeyError:
        raise HTTPException(404, "Правило не найдено")


@app.get("/api/learning/rules")
def learning_rules(status: str = ""):
    return {"rules": preferences.list_rules(status=status),
            "stats": preferences.stats()}


@app.get("/api/learning/rules/for-task/{task_id}")
def learning_rules_for_task(task_id: str):
    """Правила, применимые к задаче (scope по тегам) + лог применений."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    if not preferences.enabled():
        return {"applied": [], "conflicts": [], "weaker": []}
    m = preferences.match_rules(tags=t.get("tags") or [],
                                task_type=str(t.get("category") or ""))
    for r in m["applied"]:
        try:
            preferences.record_usage(r["rule_id"], task_id,
                                     reason="matched by scope",
                                     run_id="")
        except KeyError:
            continue
    return m


@app.post("/api/learning/rules/{rule_id}/approve")
def learning_rule_approve(rule_id: str, payload: dict):
    try:
        r = preferences.decide_rule(
            rule_id, "approve", by=str(payload.get("by") or "owner"),
            text=payload.get("text"), scope=payload.get("scope"))
    except KeyError:
        raise HTTPException(404, "rule not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    return {"rule": r}


@app.post("/api/learning/rules/{rule_id}/reject")
def learning_rule_reject(rule_id: str, payload: dict):
    try:
        r = preferences.decide_rule(rule_id, "reject",
                                    by=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "rule not found")
    return {"rule": r}


@app.post("/api/learning/rules/{rule_id}/disable")
def learning_rule_disable(rule_id: str, payload: dict):
    try:
        r = preferences.decide_rule(rule_id, "disable",
                                    by=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "rule not found")
    return {"rule": r}


@app.get("/api/learning/rules/{rule_id}/usage")
def learning_rule_usage(rule_id: str):
    try:
        return preferences.rule_usage(rule_id)
    except KeyError:
        raise HTTPException(404, "rule not found")


@app.post("/api/model-router/rank")
def model_router_rank(payload: dict):
    """Диагностика роутера: упорядоченные кандидаты под задачу (без вызовов)."""
    task = payload.get("task") or {}
    role = str(payload.get("role") or "exec")
    return {"enabled": model_router.enabled(),
            "candidates": model_router.rank(task, role)}


# --- Умная экономия моделей (фича 26/30, T1500) ------------------------------

@app.get("/api/models/capabilities")
def models_capabilities():
    """Возможности моделей: паспортные и проверенные свойства пар
    (расширение /api/llm/registry контрактом schema_version фичи 26)."""
    return {"schema_version": routing.SCHEMA_VERSION,
            "models": model_registry.read_all()}


@app.post("/api/routing/simulate")
def routing_simulate(payload: dict):
    """RouteDecision без выполнения и без записи: hard-фильтры, ранжирование,
    selected + reason (симуляция «что выберет роутер»)."""
    task = payload.get("task") or {}
    role = str(payload.get("role") or "exec")
    return routing.decide(task, role, persist=False)


@app.get("/api/routing/decisions/{task_id}")
def routing_decision(task_id: str):
    """Последнее RouteDecision задачи («почему выбрана модель» для UI)."""
    decision = routing.load_decision(task_id)
    if not decision:
        raise HTTPException(404, "нет записи маршрутизации для задачи")
    return decision


@app.get("/api/routing/config")
def routing_config():
    """Canary-конфиг и статистика; при регрессии ok-rate canary против
    базы — автоматический rollback (фиксируется actor=auto-rollback)."""
    return {"config": routing.get_config(),
            "rollback": routing.maybe_rollback()}


@app.post("/api/routing/config/canary")
def routing_canary_config(request: Request, payload: dict):
    """Canary-режим: доля задач на перестановку роутером. Только владелец
    (require_owner_decision): агенты и UI-кнопки согласием не являются."""
    security_mod.require_owner_decision(request, "routing.canary")
    enabled = payload.get("enabled")
    percent = payload.get("canary_percent")
    actor = (request.headers.get("x-assistant-agent") or "owner").strip() or "owner"
    try:
        cfg = routing.save_config(
            enabled=bool(enabled) if enabled is not None else None,
            canary_percent=int(percent) if percent is not None else None,
            actor=actor)
    except (TypeError, ValueError) as e:
        raise HTTPException(400, str(e))
    return {"config": cfg}


def _caps(payload_or_param) -> set[str]:
    if isinstance(payload_or_param, str):
        return {c.strip().lower() for c in payload_or_param.split(",") if c.strip()}
    if isinstance(payload_or_param, (list, tuple)):
        return {str(c).strip().lower() for c in payload_or_param if str(c).strip()}
    return set()


def _recall_to_log(task_id: str, card: dict, run_id: str | None = None) -> None:
    """Авто-recall знаний при взятии задачи (T427/P2-11): top-3 релевантных
    записей из state/knowledge (структурированные + markdown) — прямо в живой
    лог, чтобы агент решал с опытом, а не с чистого листа. Ошибки глушатся:
    recall не должен ломать claim."""
    try:
        hits = knowledge_engine.recall(context_search.task_query(card), limit=3)
    except Exception:
        return
    if not hits:
        return
    parts = []
    for h in hits:
        snip = re.sub(r"\s+", " ", str(h.get("snippet") or "")).strip()
        if len(snip) > 120:
            cut = snip[:120]
            sp = cut.rfind(" ")
            if sp > 60:
                cut = cut[:sp]
            snip = cut.rstrip(" ,;:—-") + "…"
        parts.append(str(h.get("title") or "?") + ": " + snip)
    try:
        if run_id and (leases.info(task_id) or {}).get("run_id") != run_id:
            return
        store.append_log(task_id,
                         "📚 Авто-recall знаний (справка из базы знаний, не комментарии): "
                         + "; ".join(parts))
    except (OSError, ValueError, KeyError):
        pass


@app.get("/api/tasks/next")
async def next_task(request: Request, agent: str, caps: str = "", lease_s: int | None = None,
                    exclude: str = "", pid: int | None = None, peek: int = 0,
                    wait_s: int = 0, id_only: bool = False):
    """Взять задачу в работу (для ИИ-агентов: claude/opencode/codex).

    Атомарно: берёт самую приоритетную открытую задачу, подходящую агенту по
    роутингу (`runner`/`needs`), захватывает аренду и переводит её в
    in_progress. 404 — подходящих открытых задач нет. Дальше агент решает
    задачу, продлевает аренду (heartbeat) и завершает (release со статусом).
    `exclude` — id задач через запятую, которые агенту СЕЙЧАС нельзя
    (backoff после неудачной попытки: не сжигаем attempts мгновенными
    повторами).
    `peek=1` — сухой прогон: вернуть задачу БЕЗ захвата аренды (циклы
    агентов: peek → проверка работоспособности → claim конкретной задачи).
    С `peek=1&id_only=1` передаём только id для последующего claim.
    `wait_s` — long-poll (реальное время, 25.10): если задач сейчас нет,
    запрос держится открытым до wait_s секунд и отвечает сразу, как только
    задача появится (задержка взятия ≈ 0.5 с вместо периода опроса).
    """
    agent = (agent or "").strip()
    if not agent:
        raise HTTPException(400, "agent required")
    if not agents.is_enabled(agent):
        raise HTTPException(403, f"агент «{agent}» выключен владельцем — "
                                 "задачи не берёт (включить: POST /api/agents/"
                                 f"{agents._norm(agent)}/enabled)")
    caps_set = _caps(caps)
    skip = {s.strip() for s in (exclude or "").split(",") if s.strip()}
    task = await asyncio.to_thread(
        queue_service.next_for, agent, caps_set, lease_s=lease_s, exclude=skip,
        pid=pid, peek=bool(peek))
    if not task and wait_s > 0:
        deadline = time.time() + min(wait_s, 120)
        # Эскалация интервала пустого long-poll (T3469): каждый ждущий агент
        # сканирует каталог задач целиком (~1900 карточек, ~30 мс CPU на скан),
        # фиксированная 1 с давала 2–3 полных скана/с круглосуточно (~10% ядра)
        # даже при пустой очереди. Растём 1→3 с: задержка взятия новой задачи
        # не превышает 3 с — на фоне медианного ожидания в очереди (минуты)
        # это незаметно. Первый тик остаётся 1 с — короткие ожидания не меняются.
        poll = 1.0
        while time.time() < deadline and not task:
            if leases.restart_waiting():
                raise HTTPException(404, "Обновление сервера. Повторите опрос после запуска.")
            await asyncio.sleep(poll)
            if await request.is_disconnected():
                return Response(status_code=204)
            poll = min(3.0, poll + 1.0)
            task = await asyncio.to_thread(
                queue_service.next_for, agent, caps_set, lease_s=lease_s,
                exclude=skip, pid=pid, peek=bool(peek))
    if task:
        if peek:
            if id_only:
                return {"id": task["id"]}
            return _finite_of(task)   # карточка без lease — аренда не захватывалась
        card = queue_service.read_card(task["id"])
        lease = task["lease"]
        _spawn_bg(asyncio.to_thread(_recall_to_log, task["id"], card, lease.get("run_id")))
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task["id"],
                           "status": "in_progress"})
        return _finite_of({**card, "lease": lease, "resume": await asyncio.to_thread(checkpoints.claimed_context, task["id"])})
    # Диагностика вместо немого 404: отличаем «действительно пусто» от «задачи
    # открыты, но скрыты cooldown-ом/бэкоффом/капсами» (инцидент 23.10: health
    # показывал open>0, а next отвечал «нет задач» — выглядело как ложь).
    # Плюс (жалоба владельца 24.10 «агенты не в курсе, кто чем занят»): в 404
    # всегда перечисляем, кто сейчас решает какие задачи и что заблокировано —
    # агент, опрашивающий очередь, видит полную картину и может её доложить.
    parts: list[str] = []
    busy = []
    all_t = await asyncio.to_thread(store.list_tasks, queue_order=False, use_snapshot=True)
    for t in all_t:
        if t.get("status") == "in_progress":
            lu = t.get("lease_until") or ""
            busy.append(f"{t['id']} — {t.get('assignee') or '?'}"
                        + (f" (аренда до {lu})" if lu else ""))
    blocked_ids = [t["id"] for t in all_t if t.get("status") == "blocked"]
    if busy:
        parts.append("в работе: " + "; ".join(busy))
    if blocked_ids:
        parts.append("приостановлены: " + ", ".join(blocked_ids))
    waiting_ids = [t["id"] for t in all_t if t.get("status") == "waits_owner"]
    if waiting_ids:
        parts.append("ожидают ответа владельца: " + ", ".join(waiting_ids))
    hidden = len(await asyncio.to_thread(queue_service.open_tasks, all_t))
    if hidden:
        parts.append(f"открыто, но скрыто для вас (cooldown/backoff/капсы): {hidden}")
    if parts:
        raise HTTPException(404, "нет подходящих открытых задач — " + ". ".join(parts))
    raise HTTPException(404, "нет подходящих открытых задач (очередь действительно пуста)")


@app.post("/api/tasks/{task_id}/claim")
async def claim_task(task_id: str, payload: dict):
    """Захват конкретной задачи: {agent, lease_s?, pid?}."""
    agent_name = str(payload.get("agent") or "").strip()
    if not agent_name:
        raise HTTPException(400, "agent required")
    if not agents.is_enabled(agent_name):
        raise HTTPException(403, f"агент «{agent_name}» выключен владельцем — "
                                 "задачи не берёт (включить: POST /api/agents/"
                                 f"{agents._norm(agent_name)}/enabled)")
    caps = _caps(payload["caps"]) if "caps" in payload else orchestrator.caps_for(agent_name)
    deadline = payload.get("claim_before")
    if deadline is not None and type(deadline) is not int:
        raise HTTPException(400, "invalid claim_before")
    try:
        lease = await asyncio.to_thread(
            leases.claim, task_id, agent_name, caps=caps, claim_before=deadline,
            lease_s=payload.get("lease_s"), pid=payload.get("pid"),
            managed_loop=payload.get("managed_loop") is True)
    except KeyError:
        raise HTTPException(404, "task not found")
    except leases.LeaseHeld as e:
        raise HTTPException(409, str(e))
    except leases.TooManyAttempts as e:
        raise HTTPException(429, str(e))
    store.append_log(task_id, f"▶ Задачу взял агент «{agent_name}» (lease до "
                              f"{lease.get('lease_until')})")
    old = store.read_task(task_id) or {}
    _spawn_bg(asyncio.to_thread(_recall_to_log, task_id, old, lease.get("run_id")))
    # Прежний статус берём из lease (leases.claim фиксирует его под локом ДО
    # перезаписи): чтение после claim всегда видело «in_progress» (T639).
    await asyncio.to_thread(queue_service.append_history, task_id,
                                 from_status=lease.get("from_status")
                                 or old.get("status"),
                                 to_status="in_progress", actor=agent_name,
                                 reason="claim", run_id=lease.get("run_id") or "")
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": "in_progress"})
    return {"ok": True, "task_id": task_id,
            "lease": {k: lease[k] for k in
                      ("agent", "started", "lease_until", "run_id")},
            "resume": await asyncio.to_thread(checkpoints.claimed_context, task_id)}


@app.post("/api/tasks/{task_id}/heartbeat")
async def heartbeat_task(task_id: str, payload: dict):
    """Продлить аренду: {agent, lease_s?}. Пока агент жив — задачу не отдадут."""
    agent_name = str(payload.get("agent") or "").strip()
    if not agent_name:
        raise HTTPException(400, "agent required")
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        lease = await asyncio.to_thread(leases.heartbeat, task_id, agent_name,
                                        lease_s=payload.get("lease_s"),
                                        pid=payload.get("pid"),
                                        worker_pid=payload.get("worker_pid"),
                                        run_id=payload.get("run_id"))
    except leases.LeaseHeld as e:
        # зомби-companion: сессия, решавшая задачу, умерла/отпустила её, а её
        # фоновый heartbeat-цикл жив и стучится дальше (27.10, T256: 789
        # холостых 409 за день). НО первый 409 после release — НЕ зомби:
        # штатный companion бьёт раз в ~60 с и гаснет по 409, а release у
        # агента случается раньше, чем цикл убивает бийт (гонка до ~60 с).
        # Письмо на первый 409 = спам на КАЖДОЙ решённой задаче (T466).
        # Уведомляем только если отправитель игнорирует 409 и стучит повторно
        # — это настоящий зомби; на пару (задача, агент) — одно уведомление.
        key = (task_id, agent_name)
        n409 = _zombie_409.get(key, 0) + 1
        _zombie_409[key] = n409
        if len(_zombie_409) > 500:  # защита от роста на века
            _zombie_409.clear()
            _zombie_409[key] = n409
        if n409 >= 2 and key not in _zombie_notified:
            _zombie_notified.add(key)
            # Дубль в server.log: письмо владельцу не грепается при разборе
            # дня, а access-строка 409 не называет агента (12.11 T729: 24x409
            # за 30 мин, виновника по логам не найти).
            logging.getLogger(__name__).warning(
                "Зомби-heartbeat: агент %s бьёт 409 по задаче %s "
                "(%d подряд): %s", agent_name, task_id, n409, e)
            if len(_zombie_notified) > 500:  # защита от роста на века
                _zombie_notified.clear()
            try:
                await notify.notify_all(
                    f"⏱ Зомби-heartbeat: {agent_name} продолжает продлевать "
                    f"аренду задачи {task_id} после потери аренды "
                    f"({n409} x 409 подряд). Цикл сессии-владельца не погас "
                    f"по 409 после release — убей/перезапусти его. ({e})")
            except Exception:
                pass
        raise HTTPException(409, str(e))
    _zombie_409.pop((task_id, agent_name), None)
    return {"ok": True, "task_id": task_id,
            "lease": {k: lease[k] for k in
                      ("agent", "started", "lease_until", "run_id")}}


@app.post("/api/tasks/{task_id}/checkpoint")
async def checkpoint_task(task_id: str, payload: dict):
    """Контрольная точка значимого действия (assistant-006).

    {run_id, action, phase?, intention?, idempotency_key?, response?,
    postcondition?, verified?, note?}. run_id обязателен и должен совпадать
    с живой арендой (fencing) — контрольная точка привязана к попытке и
    переживает потерю аренды: новый исполнитель продолжает с неё, повтор
    значимого действия не дублирует внешнее побочное действие."""
    action = str(payload.get("action") or "").strip()
    if not action:
        raise HTTPException(400, "action required")
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        rec = await asyncio.to_thread(
            checkpoints.record, task_id, payload.get("run_id"), action,
            phase=str(payload.get("phase") or "after"),
            agent=str(payload.get("agent") or ""),
            intention=payload.get("intention") or "",
            idempotency_key=str(payload.get("idempotency_key") or ""),
            response=payload.get("response") or "",
            postcondition=str(payload.get("postcondition") or ""),
            verified=payload.get("verified"),
            note=str(payload.get("note") or ""),
            outcome=str(payload.get("outcome") or ""))
    except checkpoints.CheckpointConflict as e:
        raise HTTPException(409, {"code": e.code, "message": str(e)})
    except leases.LeaseHeld as e:
        raise HTTPException(409, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    return {"ok": True, "checkpoint": rec}


@app.get("/api/tasks/{task_id}/checkpoints")
def checkpoints_list(task_id: str):
    """Контрольные точки задачи (для продолжения с подтверждённого состояния)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    rows = checkpoints.list_records(task_id)
    return {"ok": True, "checkpoints": rows, "last": rows[-1] if rows else None,
            "summary": checkpoints.summary(task_id)}


@app.post("/api/tasks/{task_id}/release")
async def release_task(task_id: str, payload: dict, background_tasks: BackgroundTasks):
    """Отпустить задачу с run_id и при необходимости owner_updates_version из /resume.

    waits_owner требует открытой clarify-формы или текста owner_question.
    Не владелец аренды получает 409."""
    agent_name = str(payload.get("agent") or "").strip()
    if not agent_name:
        raise HTTPException(400, "agent required")
    status = payload.get("status")
    if status not in (None, "open", "done", "blocked", "waits_owner", "dropped"):
        raise HTTPException(400, "status: open|done|blocked|waits_owner|dropped")
    owner_question = payload.get("owner_question")
    if "owner_question" in payload:
        if (status != "waits_owner" or not isinstance(owner_question, str)
                or not owner_question.strip()):
            raise HTTPException(400, "owner_question: непустой текст для status=waits_owner")
        owner_question = " ".join(owner_question.split())
    outcome = str(payload.get("outcome") or "").strip().lower()
    if outcome not in ("", "success", "failure", "neutral"):
        raise HTTPException(400, "outcome: success|failure|neutral")
    # Честный план (T428, уточнение по T427 — второй случай за вечер):
    # release done с невыполненными пунктами плана отклоняется — агент
    # обязан отметить выполненное (POST /plan/toggle) или явно подтвердить
    # (confirm_unchecked_plan=true), что план закрыт не полностью. Guard
    # стоит ДО снятия аренды: отклонённый release не должен её тратить.
    def commit_release(status):
        with leases._LOCK, store._WRITE_LOCK:
            old = store.read_task(task_id)
            if old is None:
                raise HTTPException(404, "task not found")
            lease = leases.info(task_id)
            if (lease and leases.same_agent(lease.get("agent"), agent_name)
                    and lease.get("run_id") == payload.get("run_id") and status):
                if old.get("status") == "dropped" and status != "dropped":
                    raise HTTPException(409, {"code": "task_cancelled", "message": "Владелец отменил задачу."})
                latest = note_kind.updates_version(note_kind.owner_updates(old))
                seen = payload.get("owner_updates_version", lease.get("owner_updates_version"))
                has_snapshot = "owner_updates_version" in lease or "owner_updates_version" in payload
                if status != "open" and has_snapshot and seen != latest:
                    raise HTTPException(409, {
                        "code": "owner_updates_changed",
                        "message": "Уточнения изменились. Перечитайте /resume и учтите их перед завершением.",
                    })
            pending = (clarify.pending_text(old.get("notes") or [])
                       if status in ("done", "blocked", "waits_owner") else None)
            question_root = plan.owner_question_root(old) if pending or status == "waits_owner" else None
            if question_root and question_root != task_id:
                if status == "waits_owner" or (status == "blocked" and pending):
                    raise HTTPException(409, {
                        "code": "owner_question_in_root", "task_id": question_root,
                        "message": "Опубликуйте вопрос в главной задаче. Завершённый этап закройте как done.",
                    })
                pending = None
            if pending:
                status = "waits_owner"
            elif status == "waits_owner" and not owner_question:
                raise HTTPException(400, "Опубликуйте clarify-форму или передайте owner_question")
            if status == "done":
                try:
                    checkpoints.assert_complete(task_id)
                except checkpoints.CheckpointConflict as error:
                    raise HTTPException(409, {"code": error.code, "message": str(error)})
                unchecked = store.unchecked_plan_items(old)
                pending_owner = [item for item in unchecked if item.startswith(
                    ("Уточнение владельца: ", "Уточнение владельца (изменено): "))]
                if pending_owner:
                    raise HTTPException(409, {
                        "code": "owner_clarifications_incomplete",
                        "message": "Выполните уточнения владельца и отметьте их в плане.",
                        "items": pending_owner[:10],
                    })
                if unchecked and not payload.get("confirm_unchecked_plan"):
                    preview = "; ".join(u[:80] for u in unchecked[:3])
                    raise HTTPException(
                        409, f"в плане {len(unchecked)} невыполненных пунктов "
                             f"(напр.: {preview}) — отметь выполненные через "
                             f"POST /plan/toggle или повтори release с "
                             f"confirm_unchecked_plan=true")
            try:
                released = leases.release(task_id, agent_name, run_id=payload.get("run_id"))
            except KeyError:
                raise HTTPException(404, "task not found")
            if not released:
                lease = leases.info(task_id)
                if lease:
                    raise HTTPException(409, "аренда не ваша или run_id попытки устарел")
                if old.get("run_id") and old["run_id"] != payload.get("run_id"):
                    raise HTTPException(409, "run_id попытки устарел — состояние задачи не изменено")
                # Без аренды нельзя завершить или приостановить попытку — это гонка
                # зомби-сессий (инцидент 23.10, T216: сессия с отвалившейся арендой
                # перезаписала готовый результат другим агентом). Разрешаем только
                # вернуть в очередь / отменить / снять аренду.
                if status in ("done", "blocked", "waits_owner"):
                    raise HTTPException(
                        409, "аренды нет — сделайте claim заново (защита от гонки сессий)")
            t = store.read_task(task_id) or {}
            result = str(payload.get("result") or "").strip()
            if status == "waits_owner" and not pending:
                title = "Нужен ваш ответ"
                card = {"title": title, "questions": [{"text": owner_question, "type": "text"}]}
                note = f"[агент] {title}.\n\n{store.CLARIFY_FENCE}\n{json.dumps(card)}\n```"
                if result:
                    note += f"\n\n{result[:2000]}"
                store.append_note(task_id, note)
            # T384/§37: зомби-сессия без аренды не должна откатывать завершённый
            # этап workflow (живой случай приёмки: двойной release агента вернул
            # done-этап в open и заблокировал агрегацию родителя). Доработка этапа
            # делается rework-механизмом качества, а не release open.
            if (status == "open" and old.get("status") == "done"
                    and (old.get("stage_name") or old.get("stage_type"))):
                raise HTTPException(409, "этап workflow уже завершён — повторный "
                                         "release open невозможен; доработка через "
                                         "качество (rework)")
            # anti-churn (T427/P1-9, из петли T364: 62 мин и сожжённые attempts):
            # завершённая задача не возвращается в очередь release-ом агента —
            # reopen только через уточнение владельца (note с resume).
            if status == "open" and old.get("status") == "done":
                raise HTTPException(409, "задача завершена (done) — возврат в open "
                                         "release-ом запрещён (anti-churn); reopen — "
                                         "только уточнением владельца в чате задачи")
            # Передача попытки (assistant-006): release фиксирует цель, сделанное,
            # доказательства, незавершённое, решения и следующий шаг — новый
            # исполнитель продолжает с проверенного состояния, а не с нуля. Текст
            # модели не объявляет непроверенное выполненным: за это отвечает
            # verified в контрольных точках и evidence здесь.
            handoff = payload.get("handoff")
            fields_handoff = {}
            if isinstance(handoff, dict) and any(
                    str(v or "").strip() for v in handoff.values()):
                cleaned = checkpoints.clean_handoff(handoff, old)
                cleaned["agent"] = agent_name
                cleaned["run_id"] = str(payload.get("run_id") or "")
                cleaned["at"] = store.now_iso()
                fields_handoff["handoff"] = cleaned
            if status or fields_handoff:
                fields = dict(fields_handoff)
                if status:
                    fields["status"] = status
                if result:
                    fields["result"] = result[:2000]
                if status == "open":
                    # метка для анти-«быстрого перехвата»: следующий claim в течение
                    # 120 c не считает себя неудачной попыткой (см. leases.claim)
                    fields["released_open_at"] = store.now_iso()
                    fields["next_claim_after"] = None
                    # анти-дребезг (T004 21.10: 9 попыток за 47 мин, 3 агента по кругу
                    # сдались): неудача агента ставит персональный cooldown на задачу
                    fails = dict(old.get("agent_fail_at") or {})
                    fails[agent_name] = store.now_iso()
                    fields["agent_fail_at"] = fails
                t = store.update_task(task_id, **fields)
                if status:  # handoff без смены статуса историю переходов не пишет
                    t = queue_service.append_history(task_id, from_status=old.get("status"),
                                                     to_status=status, actor=agent_name,
                                                     reason=result[:200] or "release", run_id=payload.get("run_id") or "")
                    store.append_log(task_id, f"✔ Агент «{agent_name}» завершил: {status}"
                                              + (f" — {result[:200]}" if result else ""))
                if status == "blocked":
                    note = result or "Исполнитель не указал причину."
                    t = store.append_note(task_id, f"[агент] Работа приостановлена.\n\n{note}")
            return t, status, result, fields_handoff

    t, status, result, fields_handoff = await asyncio.to_thread(commit_release, status)
    def after_release(callback, *args):
        try:
            callback(*args)
        except Exception:
            logging.getLogger(__name__).exception("Ошибка после завершения %s: %s", task_id, callback.__name__)

    if status or fields_handoff:
        # T622 (P1 из T558): родитель закрыт (done/blocked/dropped) —
        # открытые подзадачи закрываются каскадом, чтобы не висеть в
        # очереди и не разбираться агентами впустую
        if status == "dropped":
            # assistant-006: работа отменена — изолированный worktree задачи
            # больше не нужен (done/blocked сохраняют worktree: артефакты
            # правок могут понадобиться владельцу; уборка — assistant-015)
            try:
                from server import workspace as _ws
                if _ws.remove_worktree(task_id):
                    store.append_log(task_id,
                                     "🧹 workspace: worktree задачи удалён")
            except Exception:
                pass
        if status in ("done", "blocked", "dropped"):
            try:
                plan.superseed_children(
                    task_id, actor=agent_name,
                    reason="родитель закрыт (%s)%s" % (
                        status, ": " + result[:120] if result else ""))
            except (KeyError, OSError, ValueError):
                pass
        # T415 (уточнение 20:22): агент вернул задачу как заблокированную —
        # голосом «Требуется ручное действие по задаче T номер»
        if status == "waits_owner":
            background_tasks.add_task(after_release, notify.speak_owner_action, task_id)
        # Типизированная задача (навык): результат решения автоматически
        # накапливается в опыте навыка — следующие запуски идут уже с опытом.
        if status == "done" and t.get("skill") and result:
            try:
                store.append_experience(t["skill"], task_id, result)
            except (KeyError, OSError, ValueError):
                pass
        if status in ("done", "blocked", "dropped"):
            learn_status = ("done" if outcome == "success" or
                            (not outcome and status == "done") else
                            "failed" if outcome == "failure" else None)
            if learn_status:
                await asyncio.to_thread(learning.record_outcome, t, agent_name,
                                        learn_status)
            orchestrator.record_result(agent_name, t, status)
        # Фаза 2 (T384): хук завершения этапа workflow — пересчёт готовых
        # зависимых этапов и агрегация родителя (раньше работала только для
        # движковых путей; release локального агента родителя не собирал).
        if t.get("parent"):
            # T3657 (находка F001 кросс-ревью, 12.12): безусловное событие
            # статуса ниже (с actor и result) уже уходит всегда — дубль здесь
            # без actor дедуп уведомлений принимает за ручное закрытие
            # владельцем, и подзадача вне критерия ревью получает второй пуш
            # («Задача решена») к финальному «Итоговый ответ готов».
            # Событие нужно только для статусов без своего уведомления.
            if status not in ("done", "blocked", "waits_owner"):
                _post_event(_event_loop(), {"type": "task:status", "task_id": task_id,
                                   "status": t.get("status", "open")})
            workflow.on_step_done(task_id)
        # §36 (T384, проход 15): Self-Improvement — фоновый анализ фактов
        # завершённого экземпляра навыка -> предложения улучшений. Не
        # блокирует release: все ошибки глушатся внутри on_release.
        if t.get("skill") and status in ("done", "blocked"):
            background_tasks.add_task(after_release, improve.on_release, t)

        # assistant-004: штатный CLI-путь подключается к Result Registry —
        # на release done сохраняем структурированный результат (контракт
        # агента из payload["structured_result"] или честный минимальный,
        # собранный сервером) и артефакты попытки (runtime-лог, отчёт).
        # Ошибка глушится в лог — release не блокируется.
        if status == "done":
            try:
                from server import results as _results_engine
                _results_engine.save_cli_result(
                    task_id, payload, agent=agent_name,
                    run_id=str(payload.get("run_id") or ""))
            except Exception as e:  # noqa: BLE001 — release не блокируем
                store.append_log(task_id,
                                 "structured result не сохранён: " + str(e))
        # Автоматическое кросс-агентное ревью (T727, решение владельца
        # 12.11): release done подходящей задачи создаёт задачу независимого
        # ревью другому агенту. Фон — release не блокируется, ошибки
        # глушатся внутри maybe_auto_review.
        if status == "done":
            background_tasks.add_task(after_release, review.maybe_auto_review, t, agent_name)
            # T960 (владелец, 14.11): release done ЗАДАЧИ-РЕВЬЮ завершает
            # итерацию верификации исходной задачи — без замечаний цикл
            # финализируется (один итоговый ответ + одно уведомление).
            if t.get("source") == "review" and t.get("review_of"):
                background_tasks.add_task(after_release, review.on_review_done, t, agent_name)
        elif status == "blocked" and t.get("source") == "review" \
                and t.get("review_of"):
            # T960 (находка F001 кросс-ревью, 14.11): blocked задачи-ревью
            # тоже завершает итерацию — без хука исходная задача молча висит
            # без итогового ответа и уведомления (blocked-уведомление
            # notify.py покрывает только source=telegram/email).
            background_tasks.add_task(after_release, review.on_review_blocked, t, agent_name, result)
        audit.record("task.release", actor=agent_name, resource=task_id,
                     result=status, reason=result[:200])
        # T227: галочка «отправить результат на e-mail» — после успешного
        # завершения задачи шлём полный контент письмом (фон, без блокировки
        # release; перебор send-аккаунтов до первой успешной)
        # T960: для задач с авто-ревью письмо — один раз, на финальной
        # версии после цикла ревью (шлёт review._finalize_final_answer),
        # а не на каждом промежуточном done.
        if status == "done" and t.get("email_result") and not review.requires_review(t):
            background_tasks.add_task(after_release, email_mod.send_task_result, task_id)
        # Бага 24.10 (T001): после задач остаются открытые вкладки браузера.
        # Уборка на КАЖДОМ release (фон): playwright-вкладки моста закрываем
        # всегда — это вкладки агентов по определению.
        if status in ("done", "blocked", "waits_owner", "dropped"):
            background_tasks.add_task(after_release, _cleanup_browser_tabs)
        # Уточнение владельца 30.10 (T331): промежуточные шаги/мысли нужны
        # в чате только на время решения. После завершения (done/dropped)
        # лог уходит в архив и «## Журнал», живой лог удаляется, открытые
        # панели очищают блок «Чат исполнения» по WS-событию. При blocked
        # лог остаётся — владельцу нужен контекст, чтобы разблокировать.
        if status in ("done", "dropped"):
            await asyncio.to_thread(store.archive_log, task_id)
            _post_event(_event_loop(),
                        {"type": "agent:steps-clear", "task_id": task_id})
    else:
        store.append_log(task_id, f"⏏ Агент «{agent_name}» отпустил задачу "
                                  f"(статус {t.get('status')})")
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status", "open"),
                       "result": t.get("result") or "",
                       "actor": agent_name})
    return {"ok": True, "task_id": task_id, "task": t}


def _link_subtask(child_id: str, parent_id: str, actor: str = "owner") -> dict:
    """Структурная связь «дочерняя задача → родитель» (T789): бейдж
    «↖ Родительская задача» в UI работает только по полю parent, а подзадачи,
    создаваемые агентами через API (навыки), оставались без связки — родство
    жило лишь текстом задачи. По образцу plan.clarification_subtask:
    parent/subtask/trace_id у ребёнка + children у родителя + логи обеим."""
    parent_id = str(parent_id or "").strip()
    if not parent_id:
        raise HTTPException(400, "parent пуст")
    if parent_id == child_id:
        raise HTTPException(400, "задача не может быть родителем самой себя")
    parent = store.read_task(parent_id)
    if not parent:
        raise HTTPException(404, f"родительская задача не найдена: {parent_id}")
    # цикл: ребёнок уже в цепочке родителей нового родителя -> цикл
    # (A.parent=B при B.parent=A ломает task_chain/root_task_id)
    if any(c.get("id") == child_id for c in store.task_chain(parent_id)):
        raise HTTPException(400, f"цикл: {child_id} уже в цепочке "
                                 f"родителей {parent_id}")
    # перелинковка: чистим children старого родителя, иначе ребёнок
    # числится у двух родителей
    old_parent = str((store.read_task(child_id) or {})
                     .get("parent") or "").strip()
    if old_parent and old_parent != parent_id:
        op = store.read_task(old_parent) or {}
        if op:
            store.update_task(old_parent, children=[
                c for c in (op.get("children") or []) if c != child_id])
    child = store.update_task(child_id, parent=parent_id, subtask=True,
                              trace_id=store.root_task_id(parent_id))
    children = [c for c in (parent.get("children") or []) if c != child_id]
    store.update_task(parent_id, children=children + [child_id])
    store.append_log(child_id, f"🔗 Связь с родительской задачей: {parent_id}"
                               f" ({actor})")
    store.append_log(parent_id, f"🔗 Добавлена дочерняя задача: {child_id}"
                                f" ({actor})")
    return child


def _unlink_subtask(child_id: str, actor: str = "owner") -> dict:
    """Снять связь с родителем (PATCH parent=null): чистка children старого
    родителя + сброс parent/subtask/trace_id у ребёнка."""
    child = store.read_task(child_id) or {}
    old_parent = str(child.get("parent") or "").strip()
    if old_parent:
        parent = store.read_task(old_parent) or {}
        if parent:
            store.update_task(old_parent, children=[
                c for c in (parent.get("children") or []) if c != child_id])
            store.append_log(old_parent, f"⛓️ Удалена дочерняя задача: "
                                         f"{child_id} ({actor})")
    child = store.update_task(child_id, parent=None, subtask=None,
                              trace_id=None)
    store.append_log(child_id, f"⛓️ Связь с родительской задачей снята "
                               f"({actor})")
    return child


@app.post("/api/tasks")
def create_task(payload: dict):
    text = (payload.get("text") or "").strip()
    attachments = payload.get("attachments") or []
    if not text and not attachments:
        raise HTTPException(400, "text or attachments required")
    if not text:
        text = "Разобрать вложения: " + ", ".join(f"`{a}`" for a in attachments)
    try:
        t = store.create_task(
            text=text,
            attachments=attachments or None,
            source=payload.get("source") or "web",
            importance=payload.get("importance") or "normal",
            tags=payload.get("tags"),
            context_links=payload.get("context_links"),
            schedule=payload.get("schedule"),
            interval_s=payload.get("interval_s"),
            needs=payload.get("needs"),
            runner=payload.get("runner"),
            kind=payload.get("kind"),
            skill=payload.get("skill"),
            enabled=payload.get("enabled"),
            run_mode=payload.get("run_mode"),
            schedule_text=payload.get("schedule_text"),
            duration_min=payload.get("duration_min"),
        )
    except ValueError as e:
        raise HTTPException(400, str(e))
    if t.get("duplicate_of"):
        return t
    # T789: подзадача, создаваемая агентом/навыком, сразу связывается с
    # родителем (бейдж «↖ Родительская задача» в UI живёт по полю parent)
    if payload.get("parent"):
        _link_subtask(t["id"], str(payload["parent"]), actor="owner")
        t = store.read_task(t["id"]) or t
    # T227: галочка «отправить результат на e-mail» (по умолчанию выключена)
    if payload.get("email_result"):
        store.update_task(t["id"], email_result=True)
    audit.record("task.create", actor="owner", resource=t["id"], result="created")
    t = store.read_task(t["id"]) or t
    loop = _event_loop()
    _post_event(loop, {"type": "task:created", "task": t})
    # Разбиение на подзадачи (параллельные исполнители) — ТОЛЬКО по явному
    # флагу decompose=true (T018): раньше любая задача >1200 символов с
    # абзацами (двойными переносами) сама превращалась в parent+subtasks,
    # а владелец ждёт при создании ОДНУ задачу. Автозапуск детей работает
    # во всех режимах — внешние модели, если доступны.
    child_ids = (plan.maybe_decompose_task(store.read_task(t["id"]))
                 if payload.get("decompose") else None)
    if child_ids:
        t = store.read_task(t["id"]) or t
        _post_event(loop, {"type": "task:updated", "task": t})
        if loop is not None:
            _spawn_bg(_launch_subtasks(child_ids))
    # T479: галка «Распараллелить» — промт анализируется советником, по плану
    # строится флоу этапов (последовательные/параллельные блоки) и создаются
    # задачи-этапы. Родитель сразу уходит из очереди (иначе агент возьмёт
    # нераспараллеленную задачу, пока советник думает) — синхронно, сам
    # анализ фоном: LLM-вызов занимает десятки секунд.
    if payload.get("parallelize") and not payload.get("decompose") \
            and not t.get("schedule"):
        try:
            flow.begin_parallelize(t["id"])
            flow.run_in_background(t["id"])
            t = store.read_task(t["id"]) or t
        except (KeyError, OSError, ValueError) as e:
            store.append_log(t["id"],
                             "⚠ Распараллеливание не запущено: %s" % e)
    return t


# --- Фабрика навыков (P1-06, T1514): предложения из повторяемых задач ---
# Роуты регистрируются ДО /api/skills/{name}: иначе name="opportunities"
# перехватит GET.

@app.get("/api/skills/opportunities")
def skill_opportunities():
    """Предложения новых навыков из кластеров повторяемых done-задач."""
    if not skill_factory.enabled():
        raise HTTPException(400, "фабрика навыков выключена "
                                 "(ASSISTANT_SKILL_FACTORY=0)")
    return skill_factory.list_opportunities()


@app.post("/api/skills/opportunities/{cluster_id}/draft")
def skill_opportunity_draft(cluster_id: str):
    """Черновик навыка из предложения (idempotency по cluster_id).
    Навык НЕ создаётся — владелец проверяет и сохраняет в редакторе."""
    if not skill_factory.enabled():
        raise HTTPException(400, "фабрика навыков выключена "
                                 "(ASSISTANT_SKILL_FACTORY=0)")
    try:
        res = skill_factory.create_draft(cluster_id, actor="owner")
    except KeyError:
        raise HTTPException(404, "opportunity not found")
    audit.record("skill_factory.draft", actor="owner",
                 resource=cluster_id, result="drafted")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated",
                       "name": res["draft"].get("name")})
    return res


@app.post("/api/skills/opportunities/{cluster_id}/dismiss")
def skill_opportunity_dismiss(cluster_id: str):
    """Скрыть предложение навыка (решение владельца)."""
    if not skill_factory.enabled():
        raise HTTPException(400, "фабрика навыков выключена "
                                 "(ASSISTANT_SKILL_FACTORY=0)")
    o = skill_factory.dismiss_opportunity(cluster_id)
    if not o:
        raise HTTPException(404, "opportunity not found")
    audit.record("skill_factory.dismiss", actor="owner", resource=cluster_id,
                 result="dismissed")
    return {"ok": True}


# --- Типизированные задачи (навыки): сводки и накопление опыта ---

@app.get("/api/skills")
def list_skills(brief: bool = False):
    """The navigation only needs names and launch modes, never full histories."""
    return store.skill_catalog() if brief else store.list_skills()


@app.get("/api/skills/{name}")
def get_skill(name: str):
    """Навык целиком: skill.md («как и что работать») + опыт experience.md
    + индикаторы зрелости и актуальный рецепт (assistant-009)."""
    sk = store.read_skill(name)
    if not sk:
        raise HTTPException(404, "skill not found")
    try:
        sk["indicators"] = store.skill_indicators(name)
    except Exception:
        sk["indicators"] = {}
    sk["recipe"] = store.read_recipe(name)
    return sk


@app.get("/api/clone/status")
def clone_status_board():
    """Табло «Мой клон» (вкладка «Дела», уточнение владельца 18.11):
    текущее состояние дел на рабочих источниках - что кому отвечено,
    какие задачи в работе. Данные пишет scripts/clone_status.py навыка
    при прогоне; здесь только чтение файла, никаких отправок."""
    path = config.SKILLS / chief_of_staff.SKILL / "status.json"
    if not path.exists():
        path = config.SKILLS / chief_of_staff.LEGACY_SKILL / "status.json"
    if not path.exists():
        return dict(ok=False, reason="Табло ещё не собиралось - запустите "
                                     "навык «Личный управляющий» с чтением рабочих источников")
    try:
        board = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise HTTPException(500, "status.json не читается: %s" % exc)
    return dict(ok=True, board=board)


@app.get("/api/skills/{name}/metrics")
def skill_metrics(name: str):
    """Evaluation (Фаза 9, T384): метрики навыка из фактов - runs.jsonl +
    задачи-экземпляры, агрегация по версии шаблона (сравнение версий)."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    return evals.skill_metrics(name)


@app.get("/api/skills/{name}/evals")
def skill_evals(name: str):
    """Эталонный набор навыка (evals.jsonl): случаи id/title/inputs/criteria."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    return dict(skill=name, enabled=evals.enabled(),
                cases=evals.list_evals(name))


@app.post("/api/skills/{name}/evals")
def save_skill_evals(name: str, payload: dict):
    """Заменить эталонный набор: {"cases": [{id, title?, inputs?, criteria[]}]}.
    criteria - проверяемые условия готовности, а не исполнимый код."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        cases = evals.save_evals(name, payload.get("cases"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    return dict(ok=True, cases=cases)


@app.post("/api/skills/{name}/evals/run")
def run_skill_evals(name: str, payload: dict):
    """Запустить эталоны: {"case_ids"?: [...], "by"?}. На каждый случай
    создаётся обычный экземпляр навыка с критериями в тексте и тегом eval;
    решается штатной очередью."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        return evals.run_evals(name,
                               case_ids=(payload or {}).get("case_ids"),
                               by=str((payload or {}).get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/skills/{name}/improvements")
def skill_improvements(name: str):
    """Self-Improvement (§36, T384): предложения улучшений навыка
    (improvements.jsonl) — создаются анализом фактов запусков, применяются
    только по решению владельца."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    return dict(skill=name, enabled=improve.enabled(),
                proposals=improve.list_proposals(name))


@app.post("/api/skills/{name}/improvements/analyze")
def analyze_skill_improvements(name: str):
    """Запустить анализ фактов навыка вручную: ретраи, доработки, провалы
    проверок, медленные запуски, повторные блокировки -> предложения."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        return improve.analyze(name)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "skill not found")


@app.post("/api/skills/{name}/improvements/{iid}/decision")
def decide_skill_improvement(name: str, iid: str, payload: dict):
    """Решение владельца: {decision: accept|reject, comment?, run_evals?}.
    accept применяет черновое изменение (workflow.json / proposed-знание) и
    снапшотит черновую версию; публикация остаётся ручной (§36)."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        return improve.decide(name, iid,
                              decision=str((payload or {}).get("decision") or ""),
                              comment=str((payload or {}).get("comment") or ""),
                              by=str((payload or {}).get("by") or "owner"),
                              run_evals=bool((payload or {}).get("run_evals")))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "proposal not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/improve/scope")
def improve_scope():
    """Реестр областей самоулучшения (Этап 11, T523): что система может
    предлагать улучшать и что НИКОГДА не меняет самостоятельно."""
    return improve.scope()


@app.get("/api/skills/{name}/experiments")
def skill_experiments(name: str):
    """Контролируемые эксперименты навыка (Этап 11, T523):
    предложение -> экспериментальная версия -> эталоны -> сравнение
    -> безопасность -> одобрение/canary -> мониторинг -> promote/rollback."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    return dict(skill=name, enabled=improve.enabled(),
                experiments=improve.list_experiments(name))


@app.post("/api/skills/{name}/experiments/start")
def start_skill_experiment(name: str, payload: dict):
    """Запустить эксперимент: {iid, by?} — baseline + черновик-кандидат
    + прогон эталонного набора. Площадь изменения проверяется защитой
    запрещённых областей."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        return improve.start_experiment(
            name, iid=str((payload or {}).get("iid") or ""),
            by=str((payload or {}).get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "proposal not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


def _skill_experiment_action(name: str, eid: str, payload: dict, fn):
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    try:
        return fn()
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "experiment not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/skills/{name}/experiments/{eid}/compare")
def compare_skill_experiment(name: str, eid: str):
    """Сравнение с базовой версией по фактам эталонных запусков:
    verdict better/worse/insufficient; worse -> отклонение с сохранением
    вывода."""
    return _skill_experiment_action(
        name, eid, {}, lambda: improve.compare(name, eid))


@app.post("/api/skills/{name}/experiments/{eid}/safety")
def safety_skill_experiment(name: str, eid: str):
    """Проверка безопасности и прав (только для вердикта better)."""
    return _skill_experiment_action(
        name, eid, {}, lambda: improve.safety_check(name, eid))


@app.post("/api/skills/{name}/experiments/{eid}/approve")
def approve_skill_experiment(name: str, eid: str, payload: dict):
    """Одобрение владельца + canary-выпуск (by != owner -> 403)."""
    return _skill_experiment_action(
        name, eid, payload,
        lambda: improve.approve(name, eid,
                                by=str((payload or {}).get("by") or "owner"),
                                canary=bool((payload or {}).get("canary", True))))


@app.post("/api/skills/{name}/experiments/{eid}/monitor")
def monitor_skill_experiment(name: str, eid: str):
    """Мониторинг качества canary: регрессия -> rollback, иначе publish."""
    return _skill_experiment_action(
        name, eid, {}, lambda: improve.monitor(name, eid))


@app.post("/api/skills/{name}/experiments/{eid}/rollback")
def rollback_skill_experiment(name: str, eid: str, payload: dict):
    """Явный откат эксперимента к baseline: {reason?, by?}."""
    return _skill_experiment_action(
        name, eid, payload,
        lambda: improve.rollback(
            name, eid, by=str((payload or {}).get("by") or "owner"),
            reason=str((payload or {}).get("reason") or "")))


@app.post("/api/skills/{name}/experience")
def add_experience(name: str, payload: dict):
    """Дописать опыт навыка: {task_id?, text, kind?}. При завершении
    типизированной задачи опыт копится сам (kind=fact); этот роут — для
    ручных/агентских дополнений. kind — класс записи опыта (этап 06.5):
    fact | observation | proposed | validated | rejected | stale.
    Наблюдения агента пишутся kind=observation (не факт!), проверенное
    знание — kind=validated, ошибочные записи помечаются rejected."""
    task_id = str(payload.get("task_id") or "").strip() or "manual"
    text = str(payload.get("text") or "").strip()
    kind = str(payload.get("kind") or "observation").strip() or "observation"
    if not text:
        raise HTTPException(400, "text required")
    try:
        sk = store.append_experience(name, task_id, text, kind=kind)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(404, "skill not found")
    return sk

@app.post("/api/skills")
def create_skill(payload: dict):
    """Создать/обновить шаблон навыка (T030): {name?, title?, text,
    enabled?, run_mode?, schedule_text?, runner?, needs?, importance?}."""
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(400, "text required")
    name = str(payload.get("name") or "").strip() or store.skill_slug_from_text(text)
    try:
        with store._WRITE_LOCK:
            if payload.get("create_only") and store.read_skill(store._safe_slug(name)):
                raise HTTPException(409, "Скил с таким именем уже существует.")
            sk = store.ensure_skill(name, context=text)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(400, "cannot create skill")
    # применить остальные настройки шаблона
    fields = {k: payload.get(k) for k in (
        "title", "enabled", "run_mode", "schedule_text",
        "importance", "tags", "context_links",
        "runner", "needs",
        "duration_min", "until", "update_interval_min", "inputs",
        "success_criteria", "max_concurrent", "misfire_policy")
        if payload.get(k) is not None}
    if fields:
        try:
            sk = store.update_skill(sk["name"], **fields)
        except ValueError as e:
            raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.patch("/api/skills/{name}")
def patch_skill(name: str, payload: dict):
    """Редактировать шаблон навыка: {title?, text?, enabled?, run_mode?,
    schedule_text?, importance?, tags?, context_links?, runner?,
    needs?, duration_min?, until?, update_interval_min?, settings?}."""
    allowed = {"title", "text", "enabled", "run_mode", "schedule_text",
               "importance", "tags", "context_links",
               "runner", "needs", "email_result",
               "duration_min", "until", "update_interval_min", "inputs",
               "success_criteria", "max_concurrent", "misfire_policy",
               "lifecycle", "settings",
               # assistant-009: индикаторы области применимости/ограничений
               "applies_to", "limitations"}
    fields = {k: v for k, v in payload.items() if k in allowed}
    if not fields:
        raise HTTPException(400, "нет допустимых полей")
    try:
        sk = store.update_skill(name, **fields)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(404, "skill not found")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


def _skill_from_task_name(task: dict) -> str:
    """Имя навыка из задачи (S8.3): слаг из первых слов текста."""
    return store.skill_slug_from_text(task.get("text") or task["id"])[:48]


def _parse_llm_json(text: str):
    """Аккуратный разбор JSON из ответа модели (блок кода или целиком)."""
    import json as _json
    L = chr(123)
    R = chr(125)
    raw = (text or "").strip()
    if raw.startswith("```"):
        raw = raw.strip("`")
        if raw.startswith("json"):
            raw = raw[4:]
    try:
        start = raw.find(L)
        end = raw.rfind(R)
        if start >= 0 and end > start:
            data = _json.loads(raw[start:end + 1])
            return data if isinstance(data, dict) else None
    except ValueError:
        return None
    return None


@app.post("/api/tasks/{task_id}/to-skill")
def task_to_skill(task_id: str):
    """S8.3: «создать навык из задачи» — создаёт черновик навыка, шаблон
    предзаполняется текстом задачи. Существующий навык не перезаписывается."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    name = _skill_from_task_name(t)
    if store.read_skill(name) is not None:
        return dict(skill=store.read_skill(name), existed=True)
    store.ensure_skill(name)
    body = (t.get("text") or "").strip()
    sk = store.update_skill(name, text=body or f"Экземпляр задачи {task_id}")
    loop = _event_loop()
    _post_event(loop, dict(type="skill:updated", name=sk["name"]))
    return dict(skill=sk, existed=False)


@app.post("/api/skills/ai-draft")
def skill_ai_draft(payload: dict):
    """S8.2: черновик навыка по описанию владельца через модель-советника.
    Навык НЕ сохраняется — владелец проверяет и подтверждает в редакторе
    (сохранение = подтверждение). Возвращает draft + raw ответ модели."""
    prompt = str((payload or {}).get("prompt") or "").strip()
    if not prompt:
        raise HTTPException(400, "prompt required (описание навыка)")
    if not config.enabled_llm_roles("adviser"):
        raise HTTPException(400, "советник не настроен: выберите модель "
                                 "на странице «Подключения»")
    L = chr(123)
    Q = chr(34)
    spec = L + Q + "name" + Q + ": " + Q + "kebab-case-имя" + Q + ", " \
        + Q + "title" + Q + ": " + Q + "короткий заголовок" + Q + ", " \
        + Q + "text" + Q + ": " + Q + "что нужно сделать (конкретные шаги)" \
        + Q + ", " + Q + "inputs" + Q + ": [], " + Q + "success_criteria" \
        + Q + ": [], " + Q + "runner" + Q + ": " + Q + Q + "}"
    system = ("Ты проектируешь повторяемые навыки (шаблоны задач) для "
              "мультиагентного ассистента. Верни ТОЛЬКО JSON вида "
              + spec + " — без пояснений.")
    try:
        resp = llm.chat_with_fallback("", [
            dict(role="system", content=system),
            dict(role="user", content=prompt),
        ], role="adviser",
            # assistant-008: описание навыка — роутеру (shadow)
            task=dict(text=prompt),
            temperature=config.LLM_TEMPERATURE_ADVISER)
    except Exception as e:
        raise HTTPException(502, f"советник недоступен: {e}")
    draft = _parse_llm_json(resp.text or "")
    if not draft:
        draft = dict(name=store.skill_slug_from_text(prompt)[:48],
                     text=(resp.text or "").strip()[:4000])
    draft["name"] = store._safe_slug(str(draft.get("name") or "навык"))[:60]
    if isinstance(draft.get("success_criteria"), str):
        draft["success_criteria"] = [draft["success_criteria"]]
    if not isinstance(draft.get("inputs"), list):
        draft["inputs"] = []
    draft["raw"] = (resp.text or "")[:2000]
    return draft


@app.post("/api/tasks/{task_id}/suggest-stages")
def task_suggest_stages(task_id: str):
    """S26.3: для сложной задачи БЕЗ навыка советник предлагает разбиение
    на этапы. План НЕ применяется сам — владелец видит предложение и жмёт
    «Применить» (записывается в план задачи)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    if not config.enabled_llm_roles("adviser"):
        raise HTTPException(400, "советник не настроен: выберите модель "
                                 "на странице «Подключения»")
    L = chr(123)
    Q = chr(34)
    spec = L + Q + "summary" + Q + ": " + Q + "почему так" + Q + ", " \
        + Q + "stages" + Q + ": [{" + Q + "name" + Q + ": " + Q + "имя-этапа" \
        + Q + ", " + Q + "text" + Q + ": " + Q + "что сделать" + Q + ", " \
        + Q + "deps" + Q + ": []}]}".replace("[{", "[" + L)
    system = ("Ты декомпозируешь сложные задачи на этапы для мультиагентного "
              "ассистента. Верни ТОЛЬКО JSON вида " + spec +
              " — этапы по 1 предложению, 3-6 штук, без пояснений.")
    try:
        resp = llm.chat_with_fallback("", [
            dict(role="system", content=system),
            dict(role="user", content=(t.get("text") or "")[:6000]),
        ], role="adviser",
            # assistant-008: полная задача — роутеру (shadow)
            task=t,
            temperature=config.LLM_TEMPERATURE_ADVISER)
    except Exception as e:
        raise HTTPException(502, f"советник недоступен: {e}")
    data = _parse_llm_json(resp.text or "") or dict()
    stages = data.get("stages") if isinstance(data.get("stages"), list) else []
    return dict(summary=str(data.get("summary") or ""),
                stages=stages[:8],
                raw=(resp.text or "")[:2000])


@app.post("/api/skills/{name}/consolidate")
def consolidate_skill_experience(name: str, payload: dict | None = None):
    """Консолидация опыта (assistant-009): дедуп повторов, старые факты —
    в архив без потери источников; validated/technique/decision остаются.
    {keep_recent?: int}."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    keep = 12
    if payload and payload.get("keep_recent") is not None:
        keep = max(0, int(payload["keep_recent"]))
    return store.consolidate_experience(name, keep_recent=keep)


@app.post("/api/skills/{name}/recipe/build")
def build_skill_recipe(name: str, payload: dict):
    """Механическая сборка рецепта навыка (assistant-009): {apply?: bool}.
    apply=true — сохранить собранный рецепт в recipe.md (черновик)."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    built = store.build_recipe(name)
    if not built:
        raise HTTPException(400, "нет прогонов — рецепт собрать не из чего")
    if payload and payload.get("apply"):
        store.save_recipe(name, built["recipe"], comment="manual build")
    return built


@app.post("/api/skills/{name}/distill")
def distill_skill_experience(name: str):
    """Свернуть опыт навыка в «Шаги-подсказки» шаблона (T427/P3-14)."""
    try:
        res = store.distill_experience(name)
    except (KeyError, OSError, ValueError) as e:
        raise HTTPException(400, str(e))
    return res


@app.get("/api/skills/{name}/export")
def skill_export(name: str):
    """Пакет навыка (§7): все файлы каталога + sha256 для проверки при импорте.
    Клиент скачивает JSON как файл <имя>.skill-pack.json."""
    pack = store.export_skill(name)
    if not pack:
        raise HTTPException(404, "skill not found")
    return pack


@app.post("/api/skills/import")
def skill_import(payload: dict):
    """Импорт пакета навыка (§7): {pack, replace?}. Каждый файл проверяется
    по sha256 из пакета; существующий каталог перезаписывается только с
    replace=true."""
    pack = (payload or {}).get("pack")
    try:
        sk = store.import_skill(pack, replace=bool((payload or {}).get("replace")))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.post("/api/skills/{name}/preview")
def preview_skill(name: str, payload: dict | None = None):
    try:
        preview = store.preview_skill(name, (payload or {}).get("inputs"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not preview:
        raise HTTPException(404, "skill not found")
    return preview


# debounce ручных запусков (T427/P0-4): 4 дубля oms-service-audit за сутки —
# дребезг кнопки в UI. У формул разные входы создают разные задания.
_SKILL_RUN_AT: dict = {}
_SKILL_RUN_LOCK = threading.Lock()
SKILL_RUN_DEBOUNCE_S = 60


def _manual_run_key(name, skill, supplied):
    from server import loom, loom_repo
    binding = loom_repo.get("skills", loom_repo.key(name), optional=True)
    if not binding:
        return name
    if "inbox_link" in binding:
        raise ValueError("Эту формулу запускает только правило входящих. Для проверки используйте пример ссылки.")
    version = loom_repo.version_of(loom_repo.get("definitions", binding["name"]), binding["version"])
    args = loom._resolve_inputs(binding, version, store._validated_skill_inputs(skill, supplied))
    return (name, loom_repo.key(binding["name"], binding["version"], binding["hash"], args))


@app.post("/api/skills/{name}/run")
def run_skill(name: str, request: Request, payload: dict | None = None):
    """Запустить навык вручную: создать экземпляр задачи из шаблона (T030)."""
    sk = store.read_skill(name)
    if not sk:
        raise HTTPException(404, "skill not found")
    if sk.get("enabled") is False:
        raise HTTPException(400, "навык выключен")
    force = bool((payload or {}).get("force"))
    try:
        key = _manual_run_key(name, sk, (payload or {}).get("inputs"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    except loom_api.LoomError as exc:
        raise loom_api.http_error(exc)
    with _SKILL_RUN_LOCK:
        now = time.monotonic()
        while _SKILL_RUN_AT:
            oldest = next(iter(_SKILL_RUN_AT))
            if now - _SKILL_RUN_AT[oldest] < SKILL_RUN_DEBOUNCE_S:
                break
            _SKILL_RUN_AT.pop(oldest)
        if not force and key in _SKILL_RUN_AT:
            raise HTTPException(
                429, f"навык «{name}» запущен {int(now - _SKILL_RUN_AT[key])} с назад — debounce "
                     f"{SKILL_RUN_DEBOUNCE_S} с (дубль не создан; повторите позже "
                     "или передайте force=true)")
        _SKILL_RUN_AT.pop(key, None)
        _SKILL_RUN_AT[key] = now
    try:
        from server.loom_http_skill import OwnerLaunch
        t = store.run_skill(name, inputs=(payload or {}).get("inputs"), http_launch=OwnerLaunch(request))
    except (ValueError, HTTPException) as e:
        with _SKILL_RUN_LOCK:
            if _SKILL_RUN_AT.get(key) == now:
                _SKILL_RUN_AT.pop(key, None)
        if isinstance(e, HTTPException):
            raise
        raise HTTPException(400, str(e))
    if not t:
        raise HTTPException(400, "не удалось создать задачу из шаблона")
    loop = _event_loop()
    _post_event(loop, {"type": "task:created", "task": t})
    if t.get("loom_run") and t["status"] == "done" and t.get("formula_pin"):
        from server import loom
        run = loom.committed_run(t)
        if run and run["status"] == "succeeded":
            return dict(t, formula_output=run["outputs"])
        return dict(t, formula_result_pending=True)
    return t


@app.get("/api/skills/{name}/versions")
def skill_versions(name: str):
    """История версий шаблона навыка (v, ts, comment, sha256)."""
    items = store.skill_versions(name)
    if items is None:
        raise HTTPException(404, "skill not found")
    return dict(versions=items)


@app.get("/api/skills/{name}/versions/{v}")
def skill_version_text(name: str, v: int):
    """Неизменяемый снапшот версии: version, meta, text (skill.md целиком)."""
    found = store.read_skill_version(name, v)
    if not found:
        raise HTTPException(404, "version not found")
    return found


@app.get("/api/skills/{name}/workflow")
def get_skill_workflow(name: str):
    """workflow.json навыка (граф этапов многоагентного процесса).
    404 — навык не имеет workflow (запускается одиночной задачей)."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    wf = store.read_skill_workflow(name)
    if wf is None:
        raise HTTPException(404, "workflow.json не найден")
    return {"workflow": wf, "errors": workflow.validate_workflow(
        wf, scripts_dir=store._skill_dir(store._safe_slug(name)) / "scripts")}


@app.post("/api/skills/{name}/workflow")
def put_skill_workflow(name: str, payload: dict):
    """Сохранить (и провалидировать) workflow.json навыка. Тело:
    {"workflow": {...}} или сам граф {...}. Невалидный граф не сохраняется."""
    if not store.read_skill(name):
        raise HTTPException(404, "skill not found")
    defn = payload.get("workflow") if isinstance(payload, dict) else None
    if defn is None:
        defn = payload
    if not isinstance(defn, dict):
        raise HTTPException(400, "workflow должен быть объектом")
    # T419: пустой граф (nodes отсутствует или пуст) = навык без
    # многоэтапного процесса — удаляем workflow.json, навык снова
    # запускается одиночной задачей (один базовый этап).
    if not isinstance(defn.get("nodes"), list) or not defn.get("nodes"):
        removed = store.delete_skill_workflow(name)
        loop = _event_loop()
        _post_event(loop, {"type": "skill:updated", "name": name})
        return {"ok": True, "removed": bool(removed), "workflow": defn}
    errs = workflow.validate_workflow(
        defn, scripts_dir=store._skill_dir(store._safe_slug(name)) / "scripts")
    if errs:
        raise HTTPException(400, "; ".join(errs))
    store.save_skill_workflow(name, defn)
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": name})
    return {"ok": True, "workflow": defn}


@app.get("/api/agent-profiles")
def list_agent_profiles():
    """Agent Profiles (Фаза 4): роли исполнителей с caps/предпочтениями.
    Встроенные дефолты + оверрайды state/meta/agent-profiles.json."""
    return {"profiles": profiles.read_all(),
            "known_caps": list(profiles.KNOWN_CAPS),
            "adapters": list(profiles.ADAPTERS)}


@app.get("/api/agent-profiles/{name}")
def get_agent_profile(name: str):
    prof = profiles.get(name)
    if prof is None:
        raise HTTPException(404, "profile not found")
    return {"name": name, "profile": prof,
            "recommended_agent": profiles.pick_agent(name)}


@app.put("/api/agent-profiles/{name}")
def put_agent_profile(name: str, payload: dict):
    """Сохранить оверрайд профиля. Невалидный профиль — 400."""
    if not isinstance(payload, dict):
        raise HTTPException(400, "профиль должен быть объектом")
    try:
        saved = profiles.save(name, payload)
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    _post_event(_event_loop(), {"type": "agents:updated"})
    return {"ok": True, "name": name, "profile": saved}


@app.delete("/api/agent-profiles/{name}")
def delete_agent_profile(name: str):
    """Удалить оверрайд (профиль возвращается к дефолту)."""
    if not profiles.delete(name):
        raise HTTPException(404, "оверрайд профиля не найден")
    _post_event(_event_loop(), {"type": "agents:updated"})
    return {"ok": True}


@app.get("/api/harness")
def list_harness_adapters():
    """Harness Gateway (Фаза 4): адаптеры-исполнители с ЧЕСТНЫМИ
    возможностями (launch/events/result/cancel, mcp, llm)."""
    return {"adapters": harness.list_adapters()}


@app.get("/api/knowledge/entries")
def list_knowledge(scope: str = "", kind: str = "", status: str = "",
                   service: str = "", legacy: str = "1"):
    """Knowledge Engine (Фаза 5): структурированные записи знаний + легаси-
    файлы state/knowledge/*.md (compat: scope=global, validated, reference)."""
    return dict(entries=knowledge_engine.list_entries(
                    scope=scope, kind=kind, status=status, service=service,
                    include_legacy=legacy != "0"),
                scopes=list(knowledge_engine.SCOPES), kinds=list(knowledge_engine.KINDS),
                statuses=list(knowledge_engine.STATUSES),
                enabled=knowledge_engine.enabled())


@app.post("/api/knowledge/entries")
def create_knowledge(payload: dict):
    """Создать запись знания. По умолчанию status=proposed — агентские
    знания ждут валидации владельцем (дизайн §4). kind=rejected — память
    отклонённой рекомендации (decided_by и revisit_if обязательны)."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен "
                                 "(ASSISTANT_KNOWLEDGE_ENABLED=0)")
    try:
        entry = knowledge_engine.create(payload)
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=entry)


@app.get("/api/knowledge/entries/rejected")
def search_rejected_knowledge(service: str = "", code_ref: str = "",
                              q: str = "", limit: int = 10):
    """Память отклонённых рекомендаций (мастер-промпт §10): гибридный поиск
    по структурным полям (service, code_ref=путь:символ) + текст.
    Агент ОБЯЗАН вызвать перед новым аудитом и не выдавать отклонённое
    как новое без выполненного revisit_if."""
    return dict(entries=knowledge_engine.search_rejected(
        service=service, code_ref=code_ref, query=q, limit=limit))


@app.get("/api/knowledge/entries/item")
def get_knowledge_entry(kid: str):
    entry = knowledge_engine.get(kid)
    if entry is None:
        raise HTTPException(404, "знание не найдено")
    return dict(entry=entry)


@app.patch("/api/knowledge/entries/item")
def patch_knowledge_entry(kid: str, payload: dict):
    """Обновить запись (создаёт новую версию + запись в history)."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    try:
        entry = knowledge_engine.update(kid, payload)
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=entry)


@app.post("/api/knowledge/entries/item/decision")
def decide_knowledge_entry(kid: str, payload: dict):
    """Решение владельца: validate|reject|supersede|stale|archive
    (+ comment). Отклонённое не удаляется — остаётся управляемым знанием."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        entry = knowledge_engine.decide(kid, str(payload.get("decision") or ""),
                                 comment=str(payload.get("comment") or ""),
                                 by=str(payload.get("by") or "owner"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=entry)


# --- Свежесть знаний (промпт 19/30, волна P0, T1497) -------------------------

@app.get("/api/knowledge/stale")
def list_stale_knowledge():
    """Записи, требующие проверки: изменившийся/недоступный исходник
    (provenance_ref), истёкший valid_until. Возраст сам по себе знание
    не помечает. Возвращает причины и метрики (stale share, время проверки)."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    return knowledge_engine.stale_report()


@app.post("/api/knowledge/scan-freshness")
def scan_knowledge_freshness():
    """Скан всех записей: изменившиеся/пропавшие исходники помечаются
    stale (с историей); rejected — только пометка needs_revisit."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    return knowledge_engine.scan_freshness()


@app.post("/api/knowledge/entries/item/revalidate")
def revalidate_knowledge_entry(kid: str, payload: dict | None = None):
    """«Проверить актуальность»: сверить исходник с записанным хэшем,
    зафиксировать last_checked_at/историю. Статус не меняет — решение
    за владельцем. Повторный вызов идемпотентен."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    try:
        result = knowledge_engine.revalidate(
            kid, by=str((payload or {}).get("by") or "owner"))
    except ValueError as exc:
        status = 404 if "не найдено" in str(exc) else 400
        raise HTTPException(status, str(exc))
    return dict(ok=True, **result)


@app.post("/api/knowledge/entries/item/supersede")
def supersede_knowledge_entry(kid: str, payload: dict):
    """Заменить знание новой версией: новая запись (supersedes), старая —
    superseded + superseded_by. История старой записи сохраняется."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        entry = knowledge_engine.supersede(
            kid, payload, by=str(payload.get("actor") or "owner"))
    except ValueError as exc:
        status = 404 if "не найдено" in str(exc) else 400
        raise HTTPException(status, str(exc))
    return dict(ok=True, entry=entry)


# --- Умные дайджесты (промпт 12/30, волна P1, T1508) -------------------------
# Персональные обзоры изменений из events.outbox + снимка задач:
# server/digests.py. Prod-рассылка выключена по умолчанию (send_enabled),
# test-send только в разрешённый тестовый чат.

@app.get("/api/digests/preview")
def digests_preview(hours: int = 24):
    """Dry-run сборка дайджеста за окно (run не пишется, ничего не шлётся)."""
    if not config.DIGESTS_ENABLED:
        raise HTTPException(403, "дайджесты выключены (ASSISTANT_DIGESTS_ENABLED=0)")
    try:
        return digests.preview(hours=hours)
    except ValueError as exc:
        raise HTTPException(400, str(exc))


@app.get("/api/digests/settings")
def digests_get_settings():
    return dict(settings=digests.read_settings(),
                enabled=config.DIGESTS_ENABLED)


@app.patch("/api/digests/settings")
def digests_patch_settings(payload: dict):
    """DigestDefinition: frequency/timezone/send_hour/quiet_*/max_items/
    send_enabled/test_chat_id. Производственная рассылка включается только
    осознанно владельцем (send_enabled)."""
    try:
        s = digests.write_settings(payload or dict(), actor="owner")
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(settings=s)


@app.get("/api/digests/history")
def digests_history(limit: int = 20):
    return dict(runs=digests.list_runs(limit=limit))


@app.post("/api/digests/test-send")
def digests_test_send(payload: dict | None = None):
    """Тестовая отправка дайджеста ТОЛЬКО в разрешённый тестовый чат
    (settings.test_chat_id); не настроен -> 400. Production-канал не
    затрагивается."""
    if not config.DIGESTS_ENABLED:
        raise HTTPException(403, "дайджесты выключены (ASSISTANT_DIGESTS_ENABLED=0)")
    try:
        dig = digests.test_send(hours=(payload or dict()).get("hours", 24))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=dig.get("delivery_status") == "sent",
                digest=dig)


# --- Реестр решений (промпт 20/30, волна P0, T1496) --------------------------
# Управляемое хранилище существенных решений поверх Knowledge Engine:
# server/decisions.py — фасад над kind=decision/rejected записями.

@app.get("/api/decisions")
def list_decisions(scope: str = "", q: str = "", type: str = "",
                   status: str = "", service: str = "", code_ref: str = "",
                   actor: str = "owner", limit: int = 50):
    """Поиск по реестру решений: гибрид (service/code_ref/тема/текст).
    Перед выдачей рекомендации агент вызывает search по соответствующему
    scope — повтор старого отклонённого предложения помечается
    already_decided с причиной и условием пересмотра."""
    try:
        entries = decisions.search(scope=scope, query=q, service=service,
                                   code_ref=code_ref, d_type=type,
                                   status=status, actor=actor, limit=limit)
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(entries=entries, types=list(decisions.TYPES),
                enabled=knowledge_engine.enabled())


@app.post("/api/decisions")
def create_decision(payload: dict):
    """Создать запись реестра решений. Запись от агента всегда остаётся
    proposed: неподтверждённое предложение агента — не решение владельца."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        entry = decisions.create(payload, actor=str(payload.get("actor") or "owner"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=entry)


@app.post("/api/decisions/{decision_id}/propose-revisit")
def propose_decision_revisit(decision_id: str, payload: dict):
    """Предложение пересмотра: новая proposed-запись, связанная со старым
    решением (revisits). Старое решение не отменяется автоматически."""
    if not knowledge_engine.enabled():
        raise HTTPException(403, "knowledge engine выключен")
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        entry = decisions.propose_revisit(decision_id, payload,
                                          actor=str(payload.get("actor") or "owner"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=entry)


@app.get("/api/decisions/{decision_id}/history")
def decision_history(decision_id: str, actor: str = "owner"):
    """История решения: версии, статусы, связанные предложения пересмотра."""
    try:
        return decisions.history(decision_id, actor=actor)
    except ValueError as exc:
        raise HTTPException(404, str(exc))
    except PermissionError as exc:
        raise HTTPException(403, str(exc))


# server/contacts.py — Relationship Context (промпт 11/30, T1509).

def _contacts_or_403():
    if not contacts_mod.enabled():
        raise HTTPException(403, "contacts выключен")
    if not config.CONTACTS_ENABLED:
        raise HTTPException(403, "contacts выключены")


@app.get("/api/contacts")
def list_contacts(q: str = "", scope: str = "", actor: str = "owner"):
    """Поиск контактов по идентификаторам/имени. Личное (personal) видно
    только владельцу; одинаковое имя не объединяет контакты."""
    _contacts_or_403()
    return dict(entries=contacts_mod.list_contacts(q=q, scope=scope, actor=actor),
                enabled=contacts_mod.enabled())


@app.post("/api/contacts")
def create_contact(payload: dict):
    """Создать контакт: identifiers (email:/handle:), scope, display_name.
    Имя не является ключом идентичности — только identifiers."""
    _contacts_or_403()
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        contact = contacts_mod.create_contact(
            payload, actor=str(payload.get("actor") or "owner"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    return dict(ok=True, entry=contact)


@app.get("/api/contacts/{contact_id}/context")
def contact_context(contact_id: str, actor: str = "owner"):
    """Контекстная карточка: обязательства, последние темы, открытые вопросы,
    факты с источниками. Только факты с источниками; stale/удалённые
    источники помечены и активными не считаются."""
    _contacts_or_403()
    try:
        return contacts_mod.context_card(contact_id, actor=actor)
    except LookupError as exc:
        raise HTTPException(404, str(exc))


@app.post("/api/contacts/{contact_id}/facts")
def add_contact_fact(contact_id: str, payload: dict):
    """Добавить факт с обязательным source_ref (task:<id>)."""
    _contacts_or_403()
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        fact = contacts_mod.add_fact(contact_id, payload,
                                     actor=str(payload.get("actor") or "owner"))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    except LookupError as exc:
        raise HTTPException(404, str(exc))
    return dict(ok=True, entry=fact)


@app.post("/api/contacts/{contact_id}/merge")
def merge_contact(contact_id: str, payload: dict):
    """Объединение контактов только вручную и с подтверждением
    (confirm=true); повторное объединение уже объединённого — 409."""
    _contacts_or_403()
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    other_id = str(payload.get("other_id") or "").strip()
    if not other_id:
        raise HTTPException(400, "other_id обязателен")
    try:
        contact = contacts_mod.merge_contacts(
            contact_id, other_id, actor=str(payload.get("actor") or "owner"),
            confirm=bool(payload.get("confirm")))
    except ValueError as exc:
        if "уже объединён" in str(exc):
            raise HTTPException(409, str(exc))
        raise HTTPException(400, str(exc))
    except LookupError as exc:
        raise HTTPException(404, str(exc))
    return dict(ok=True, entry=contact)


@app.post("/api/contacts/{contact_id}/split")
def split_contact(contact_id: str, payload: dict):
    """Разделение ошибочно объединённого контакта с подтверждением;
    история merge/split сохраняется у обеих записей."""
    _contacts_or_403()
    if not isinstance(payload, dict):
        raise HTTPException(400, "payload должен быть объектом")
    try:
        contact = contacts_mod.split_contact(
            contact_id, list(payload.get("identifiers") or []),
            actor=str(payload.get("actor") or "owner"),
            confirm=bool(payload.get("confirm")))
    except ValueError as exc:
        raise HTTPException(400, str(exc))
    except LookupError as exc:
        raise HTTPException(404, str(exc))
    return dict(ok=True, entry=contact)


@app.post("/api/skills/{name}/publish")
def publish_skill(name: str, payload: dict | None = None):
    """Опубликовать версию навыка: текущий черновик фиксируется как
    неизменяемая v<N> (published_version в frontmatter); экземпляры,
    созданные после публикации, фиксируют эту версию при запуске."""
    sk = store.publish_skill_version(
        name, comment=str((payload or {}).get("comment") or "").strip())
    if not sk:
        raise HTTPException(404, "skill not found")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.post("/api/skills/{name}/rollback")
def rollback_skill(name: str, payload: dict):
    """Откат черновика к версии v: тело {v: <номер>}. Опубликованные версии
    не перезаписываются; текущий черновик перед откатом снапшотится."""
    try:
        v = int((payload or {}).get("v"))
    except (TypeError, ValueError):
        raise HTTPException(400, "v required (номер версии)")
    try:
        sk = store.rollback_skill_version(name, v)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(404, "skill not found")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.post("/api/skills/{name}/rename")
def rename_skill(name: str, payload: dict):
    """Переименовать навык (T043): переносит каталог навыка целиком и
    перепривязывает его экземпляры-задачи. Тело: {name: <новое имя>}."""
    new_name = str(payload.get("name") or "").strip()
    if not new_name:
        raise HTTPException(400, "имя не задано")
    try:
        sk = store.rename_skill(name, new_name)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(404, "skill not found")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.post("/api/skills/{name}/clone")
def clone_skill(name: str, payload: dict):
    """Клонировать навык (§23.1/§32): копия шаблона, опыта, скриптов и
    workflow; версии и история запусков у клона свои (v1 — снапшот клона).
    Тело: {name: <новое имя>}."""
    new_name = str(payload.get("name") or "").strip()
    if not new_name:
        raise HTTPException(400, "имя не задано")
    try:
        sk = store.clone_skill(name, new_name)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(404, "skill not found")
    loop = _event_loop()
    _post_event(loop, {"type": "skill:updated", "name": sk["name"]})
    return sk


@app.get("/api/tasks/{task_id}/stages")
def task_stages_overview(task_id: str):
    """Обзор графа этапов workflow родителя (Фаза 2, T384) + paused (§25:
    кнопки паузы/отмены процесса в панели этапов)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    return {"task_id": task_id, "stages": workflow.overview(task_id),
            "paused": bool(t.get("paused"))}


# --- Стадия 4 (T409): §28 артефакты, §30 события, §34 трассировка ---
@app.get("/api/events/recent")
def events_recent_endpoint(limit: int = 50):
    """Хвост durable-outbox типизированных событий (§30)."""
    return {"events": events_mod.tail(limit)}


@app.get("/api/tasks/{task_id}/trace")
def task_trace_endpoint(task_id: str):
    """Сквозная трассировка (§34): цепочка родитель -> агент -> инструмент
    + события outbox с correlation_id = корень цепочки."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    root = store.root_task_id(task_id)
    evs = [e for e in events_mod.tail(500)
           if e.get("correlation_id") == root]
    return {"root": root, "chain": store.task_chain(task_id),
            "events": evs}


@app.get("/api/traces/recent")
def traces_recent_endpoint(limit: int = 200, trace_id: str | None = None,
                           task_id: str | None = None,
                           level: str | None = None):
    """Хвост спанов сквозной трассировки (T520)."""
    return dict(spans=observability.trace_tail(
        limit, trace_id=trace_id, task_id=task_id, level=level))


@app.get("/api/tasks/{task_id}/artifacts")
def artifacts_list_endpoint(task_id: str, include_owner: bool = True):
    """Артефакты задачи (§28); include_owner=False — скрыть owner-only."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    return {"artifacts": store.list_artifacts(task_id,
                                              include_owner=include_owner)}


@app.post("/api/tasks/{task_id}/artifacts")
def artifact_create_endpoint(task_id: str, payload: dict):
    """Создать артефакт (§28): {type, text?|file?, name?, access?,
    created_by?}. file — имя файла в state/inbox/."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        art = store.add_artifact(
            task_id,
            atype=str(payload.get("type") or ""),
            text=payload.get("text"),
            file_path=payload.get("file"),
            name=payload.get("name"),
            created_by=str(payload.get("created_by") or "owner"),
            access=str(payload.get("access") or "agents"),
            origin=payload.get("origin"), note=payload.get("note"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    _post_event(_event_loop(), {
        "type": "artifact:created", "task_id": task_id,
        "artifact": dict(art, path=None)})
    return art


@app.get("/api/tasks/{task_id}/artifacts/{artifact_id}")
def artifact_read_endpoint(task_id: str, artifact_id: str, raw: bool = False):
    """Артефакт с содержимым (текстовые типы отдают text).
    raw=true — отдать содержимое как файл: текстовые типы — text/plain,
    файловые — как есть по сохранённому пути (для кликабельных артефактов в UI)."""
    art = store.read_artifact(task_id, artifact_id)
    if not art:
        raise HTTPException(404, "artifact not found")
    if not raw:
        return art
    p = art.get("path")
    if p and Path(p).is_file():
        # F003 (ревью T929): raw-режим отдаёт файлы только из state/ —
        # артефакт с абсолютным путём вне state/ содержимое не раскрывает.
        if not Path(p).resolve().is_relative_to(config.STATE.resolve()):
            raise HTTPException(403, "файл артефакта вне state/ не отдаётся")
        media_type = ("text/plain; charset=utf-8"
                      if art.get("type") in ("text", "json", "log") else None)
        return FileResponse(p, media_type=media_type,
                            filename=art.get("name") or Path(p).name)
    if art.get("text") is not None:
        return Response(content=str(art["text"]),
                        media_type="text/plain; charset=utf-8")
    return art


@app.get("/api/tasks/{task_id}/artifacts/{artifact_id}/deck")
def artifact_deck_endpoint(task_id: str, artifact_id: str):
    """Слайды артефакта-презентации или офисного документа/таблицы в
    формате deck-JSON — данные для кнопки «Просмотр» у «Результаты и
    артефакты» (уточнение владельца 22.12; расширение на doc/xls/csv —
    уточнение 21:31). Файл отдаётся только изнутри state/ — как в
    raw-режиме выше."""
    art = store.read_artifact(task_id, artifact_id)
    if not art:
        raise HTTPException(404, "artifact not found")
    p = art.get("path")
    from server.office_deck import OFFICE_EXTS, is_office_file
    if not (p and Path(p).is_file()
            and (str(p).lower().endswith(".pptx") or is_office_file(str(p)))):
        raise HTTPException(404, "артефакт не является файлом .pptx или %s"
                            % ", ".join(OFFICE_EXTS))
    if not Path(p).resolve().is_relative_to(config.STATE.resolve()):
        raise HTTPException(403, "файл артефакта вне state/ не отдаётся")
    return _file_to_deck(Path(p))


@app.get("/api/deck-render/{key}/{name}")
def deck_render_png(key: str, name: str):
    """PNG слайда из кэша рендера pptx (server/pptx_render.py): ключ —
    sha256 содержимого файла, имя — slide-N.png. Только чтение из
    state/runtime/pptx-cache/; недопустимые ключ/имя — 404."""
    from server import pptx_render
    p = pptx_render.cache_png_path(key, name)
    if not p:
        raise HTTPException(404, "слайд не найден")
    return FileResponse(p, media_type="image/png")


@app.post("/api/tasks/{task_id}/stages/{stage_name}/decision")
def decide_stage_endpoint(task_id: str, stage_name: str, payload: dict,
                          request: Request):
    """Решение владельца по HUMAN_APPROVAL-этапу: {"decision": "approve"|
    "reject", "comment": "..."}. approve -> этап завершён, зависимые
    запускаются; reject -> этап на доработку.
    assistant-007: решение принимает только владелец — агент не может
    одобрить собственный approval (атрибуция -> 403); не-loopback —
    только с owner-токеном; loopback не-агент = владелец (ADR-0002)."""
    security_mod.require_owner_decision(request, "stage.decision")
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    try:
        st = workflow.decide_stage(
            task_id, stage_name,
            str(payload.get("decision") or ""),
            str(payload.get("comment") or "").strip())
    except KeyError:
        raise HTTPException(404, "этап не найден")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    # T442: decide_stage возвращает read_task — дублирующее событие с той же
    # карточкой убрано (каждое WS-событие = рассылка всем клиентам)
    _post_event(loop, {"type": "task:updated", "task": st})
    return st


@app.post("/api/tasks/{task_id}/workflow/cancel")
def workflow_cancel_endpoint(task_id: str):
    """Остановка многоагентного процесса (§27): незавершённые этапы -> dropped,
    родитель -> dropped с итогом. Завершённые этапы остаются в истории."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        out = workflow.cancel_workflow(task_id)
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": "dropped"})
    return {"ok": True, **out}


@app.post("/api/tasks/{task_id}/workflow/pause")
def workflow_pause_endpoint(task_id: str, payload: dict):
    """Пауза/возобновление многоагентного процесса (§27):
    {"paused": true|false}. На паузе этапы не выдаются и не исполняются."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        out = workflow.set_workflow_paused(
            task_id, bool(payload.get("paused")))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    _post_event(_event_loop(), {"type": "task:updated",
                                "task": store.read_task(task_id)})
    return out


@app.get("/api/tasks/{task_id}/quality")
def task_quality_overview(task_id: str):
    """Сводка проверок качества задачи/этапа (Фаза 6, T384): проверки,
    счётчик доработок, непройденные."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    return quality.overview(task_id)


@app.post("/api/tasks/{task_id}/quality")
def task_quality_add(task_id: str, payload: dict):
    """Добавить проверку: {"type": "script"|"human"|"agent", "title", ...}.
    script — скрипт навыка (exit 0 = passed); human/agent — решение
    записывается через /result."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        checks = quality.add_check(task_id, payload,
                                   actor=str(payload.get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    return {"checks": checks}


@app.post("/api/tasks/{task_id}/quality/{check_id}/result")
def task_quality_result(task_id: str, check_id: str, payload: dict):
    """Записать результат проверки: {"status": "passed"|"failed"|
    "needs_rework"|"blocked"|"inconclusive", "result"?, "evidence"?: [
    {kind, ref}], "by"?}. failed/needs_rework возвращают этап на доработку
    (предел max_rework, по умолчанию 3)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        t = quality.set_result(
            task_id, check_id, str(payload.get("status") or ""),
            result=str(payload.get("result") or ""),
            evidence=payload.get("evidence"),
            by=str(payload.get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "проверка не найдена")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, {"type": "task:updated", "task": t})
    return t

@app.post("/api/tasks/{task_id}/quality/{check_id}/waive")
def task_quality_waive(task_id: str, check_id: str, payload: dict):
    """Промпт 02/30 (Proof of Work): прощение гейта — ТОЛЬКО владелец,
    с обязательной причиной и аудитом. waived не блокирует завершение,
    но и не считается пройденным (уровень проверки не поднимает).
    Тело: {"reason": "...", "by"?} — by != owner даёт 403."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        t = quality.waive_check(
            task_id, check_id, str(payload.get("reason") or ""),
            by=str(payload.get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "проверка не найдена")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, {"type": "task:updated", "task": t})
    return t


# --- Структурированные результаты (этап 03, T515) -------------------------

@app.post("/api/tasks/{task_id}/result")
def task_result_submit(task_id: str, payload: dict):
    """Сохранить структурированный результат задачи: JSON-контракт по
    server/schemas/task_result.schema.json рядом с человекочитаемым
    Markdown-отчётом. Тело — сам контракт либо {"result": {...}, "by"?}.
    Возвращает результат и сводку Quality Gate (уровни L1-L5)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    data = payload.get("result") if isinstance(payload.get("result"), dict) \
        else dict((k, v) for k, v in (payload or {}).items() if k != "by")
    try:
        r = results_engine.save_result(
            task_id, data, by=str(payload.get("by") or "agent"),
            attempt_id=payload.get("attempt_id"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return dict(task_id=task_id, result=r,
                verification=results_engine.verification(task_id))


@app.get("/api/tasks/{task_id}/results/structured")
def task_result_blocks_get(task_id: str):
    """Интерактивные блоки результата чата (T1520): зарегистрированные на
    сервере блоки (table/diff/chart/approval) с текущими ревизиями и
    решениями владельца."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import result_blocks
    return result_blocks.list_blocks(task_id)


@app.post("/api/tasks/{task_id}/results/blocks")
def task_result_blocks_publish(task_id: str, payload: dict):
    """Прямая публикация блоков (без заметки): payload.blocks — список
    валидных блоков; повторная публикация с изменёнными данными — rev+1."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import result_blocks
    raw = payload.get("blocks")
    if not isinstance(raw, list) or not raw:
        raise HTTPException(400, "blocks: непустой массив")
    try:
        blocks = [result_blocks.validate_block(b) for b in raw]
        doc = result_blocks.publish(task_id, blocks,
                                    actor=str(payload.get("actor") or "agent"),
                                    attempt_id=payload.get("attempt_id"))
    except result_blocks.ResultBlockError as e:
        raise HTTPException(422, str(e))
    except KeyError:
        raise HTTPException(404, "task not found")
    _post_event(_event_loop(), {"type": "task:updated", "task": store.read_task(task_id)})
    return {"task_id": task_id, "blocks": doc["blocks"]}


@app.post("/api/tasks/{task_id}/results/blocks/{block_id}/actions/{action_id}")
def task_result_block_action(task_id: str, block_id: str, action_id: str,
                             payload: dict):
    """Применить решение владельца к approval-действию блока. Ревизия
    проверяется сервером: устаревший блок (409) требует перечитать
    актуальную версию; повторный вызов идемпотентен."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import result_blocks
    try:
        out = result_blocks.apply_action(
            task_id, block_id, action_id,
            decision=str(payload.get("decision") or ""),
            actor=str(payload.get("actor") or "owner"),
            expected_revision=payload.get("expected_revision"),
            comment=payload.get("comment"))
    except result_blocks.ResultRevisionConflict as e:
        raise HTTPException(409, {"code": "result_block_revision",
                                  "block_id": e.block_id,
                                  "revision": e.revision})
    except result_blocks.ResultBlockError as e:
        raise HTTPException(422, str(e))
    except KeyError as e:
        raise HTTPException(404, f"не найдено: {e.args[0]}")
    _post_event(_event_loop(), {"type": "task:updated", "task": store.read_task(task_id)})
    return {"task_id": task_id, "block": out["block"],
            "already_applied": out["already_applied"]}


@app.get("/api/tasks/{task_id}/result")
def task_result_get(task_id: str):
    """Структурированный результат + доказательства, приёмка (Acceptance
    Engine) и сводка проверки по уровням L1-L5."""
    task = store.read_task(task_id)
    if not task:
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    data = results_engine.read_result_full(task_id)
    if not data:
        raise HTTPException(404, "структурированный результат не сохранён")
    evidence = results_engine.validate_evidence(task_id, data["result"])
    return dict(data,
                assessment=results_engine.assessment(task, data, evidence),
                verification=results_engine.verification(task_id, record=data, evidence=evidence),
                acceptance=results_engine.acceptance(task_id, data["result"]),
                evidence=evidence)


@app.get("/api/tasks/{task_id}/outcome")
def task_outcome_get(task_id: str):
    """Промпт 02/30: исход задачи раздельно — исполнение (статус задачи,
    результат реестра) и проверка (уровни L1-L5, гейты, evidence)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    from server import uncertainty as uncertainty_engine
    t = store.read_task(task_id)
    data = results_engine.read_result_full(task_id)
    return dict(
        task_id=task_id,
        execution_status=str(t.get("status") or ""),
        execution_result=str(t.get("result") or "")[:2000],
        outcome=results_engine.get_outcome(task_id) or None,
        verification=results_engine.verification(task_id),
        uncertainties=uncertainty_engine.summary(task_id),
        saved_by=(data.get("meta") or dict()).get("saved_by") if data else None,
        last_verify=(data.get("meta") or dict()).get("last_verify") if data else None,
    )


@app.get("/api/tasks/{task_id}/evidence")
def task_evidence_get(task_id: str):
    """Промпт 02/30: EvidenceRegistry задачи — зарегистрированные артефакты
    (sha256, попытка-производитель, scope) + статусы проверки ссылок
    evidence_refs результата. Наличие ссылки само по себе не делает её
    доказательством: целостность и существование проверяются фактическим
    чтением артефакта."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    data = results_engine.read_result_full(task_id)
    evidence = results_engine.validate_evidence(
        task_id, data["result"] if data else None)
    return dict(task_id=task_id,
                artifacts=results_engine.artifacts(task_id),
                evidence=evidence,
                last_verify=(data.get("meta") or dict()).get("last_verify")
                if data else None)


@app.post("/api/tasks/{task_id}/verify")
def task_verify(task_id: str, payload: dict):
    """Промпт 02/30: серверная перевалидация результата — L1-схема,
    целостность evidence, приёмка. При проблемах outcome понижается до
    needs_rework (в т.ч. после verified — evidence stale). Движок НЕ
    выставляет verified: правильность подтверждают независимое ревью (L4)
    и владелец (L5). Тело: {"by"?}."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    from server import uncertainty as uncertainty_engine
    try:
        out = results_engine.verify_result(
            task_id, by=str(payload.get("by") or "system"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    # детектор неопределённости: дешёвый прогон при каждой перевалидации;
    # verdict информативный — решение о блокировке принимает risk-policy
    uncertainty_engine.detect(task_id, by="system")
    out = dict(out, uncertainties=uncertainty_engine.summary(task_id))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return out


@app.get("/api/results")
def results_registry(category: str = "", outcome: str = ""):
    """Result Registry: сохранённые типизированные результаты (опционально
    ?category=development|audit|research|oms_answer|calculation|general)."""
    from server import results as results_engine
    return dict(results=results_engine.registry(category or None, outcome or None))


# --- Карта доказательств (промпт 17/30, T1494) -------------------------------

def _find_claim(claim_id):
    """Claim по id в любом файле state/claims/ (id уникальны в пределах
    задачи; при коллизии между задачами — ошибка неоднозначности)."""
    from server import evidence_map
    matches = []
    if config.CLAIMS.exists():
        for p in sorted(config.CLAIMS.glob("*.json")):
            try:
                data = json.loads(p.read_text(encoding="utf-8"))
            except (OSError, ValueError):
                continue
            for c in (data or dict()).get("claims") or []:
                if c.get("claim_id") == claim_id:
                    matches.append((data.get("task_id") or p.stem, c))
    if not matches:
        return None, None
    if len(matches) > 1:
        raise HTTPException(400, "claim_id неоднозначен: укажите task_id")
    return matches[0]


@app.get("/api/tasks/{task_id}/claims")
def task_claims_get(task_id: str, include_owner: bool = True):
    """Карта доказательств задачи (промпт 17/30): ручные claims, claims из
    находок результата и явные пробелы (gaps). include_owner=False —
    владелец-only артефакты скрыты (агенты)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import evidence_map
    return evidence_map.claims_map(task_id, include_owner=include_owner)


@app.post("/api/tasks/{task_id}/claims")
def task_claim_create(task_id: str, payload: dict):
    """Добавить утверждение с опциональными подтверждениями: {"text", "kind"?,
    "attempt_id"?, "by"?, "evidence"?: [{"source_type", "artifact_id",
    "relation"?, "note"?, "origin"?}]}. Новый claim всегда unverified —
    статус меняет только POST /api/claims/<claim_id>/verify."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import evidence_map
    try:
        claim = evidence_map.add_claim(
            task_id, payload.get("text"),
            kind=str(payload.get("kind") or "assertion"),
            attempt_id=str(payload.get("attempt_id") or ""),
            by=str(payload.get("by") or "owner"),
            evidence=payload.get("evidence"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return claim


@app.get("/api/claims/{claim_id}/evidence")
def claim_evidence_get(claim_id: str, include_owner: bool = True):
    """Подтверждения утверждения (промпт 17/30): записи Evidence с
    источником, sha256 и статусом целостности. Владелец-only артефакты
    от не-владельца скрываются без раскрытия содержимого."""
    from server import evidence_map
    task_id, claim = _find_claim(claim_id)
    if claim is None:
        raise HTTPException(404, "claim not found")
    records, restricted = [], []
    for rec in claim.get("evidence_records") or []:
        art, integrity = evidence_map._artifact_state(task_id, rec.get("artifact_id"))
        art_full = store.read_artifact(task_id, rec.get("artifact_id")) or dict()
        hidden = art_full.get("access") == "owner" and not include_owner
        item = dict(rec, integrity=integrity, artifact=dict(
            id=art_full.get("id"), name=art_full.get("name"),
            type=art_full.get("type"), sha256=art_full.get("sha256"),
            origin=art_full.get("origin"), access=art_full.get("access")))
        if hidden:
            item = dict(evidence_id=rec.get("evidence_id"),
                        restricted=True, reason="доступен только владельцу")
            restricted.append(rec.get("evidence_id"))
        records.append(item)
    return dict(claim_id=claim_id, task_id=task_id,
                text=claim.get("text"), status=claim.get("status"),
                verification=claim.get("verification"),
                evidence=records, restricted=restricted)


@app.post("/api/claims/{claim_id}/verify")
def claim_verify(claim_id: str, payload: dict):
    """Перевалидация связки claim→evidence (промпт 17/30): целостность
    sha256 источников, противоречия, актуальность. Идемпотентна; supported
    присваивается только при суждении (method=human|llm), детерминированная
    проверка фиксирует факты. Тело: {"by"?, "method"?, "note"?}."""
    from server import evidence_map
    task_id, claim = _find_claim(claim_id)
    if claim is None:
        raise HTTPException(404, "claim not found")
    try:
        updated = evidence_map.verify_claim(
            task_id, claim_id,
            by=str(payload.get("by") or "owner"),
            method=str(payload.get("method") or "deterministic"),
            note=str(payload.get("note") or ""))
    except KeyError:
        raise HTTPException(404, "claim not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return dict(claim_id=claim_id, task_id=task_id,
                status=updated.get("status"),
                checked_at=updated.get("checked_at"),
                verification=updated.get("verification"))


@app.get("/api/evidence/{evidence_id}/preview")
def evidence_preview_endpoint(evidence_id: str, viewer: str = "owner"):
    """Компактное превью подтверждения (промпт 17/30): источник, sha256,
    excerpt содержимого артефакта. viewer=agent и owner-only артефакт —
    403 без содержимого (отказ без утечки)."""
    from server import evidence_map
    try:
        return evidence_map.evidence_preview(evidence_id, viewer=viewer)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError as e:
        raise HTTPException(404, str(e))


# --- Совет экспертов (AI Council, промпт 05/30, T1503) ------------------------

@app.get("/api/tasks/{task_id}/council")
def task_council_get(task_id: str):
    """Совет экспертов задачи (промпт 05/30): прогон, мнения экспертов,
    сравнение reviewer и решение. 404, если совет не запускался."""
    from server import council
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    run = council.council_get(task_id)
    if run is None:
        raise HTTPException(404, "council not found: прогон не запускался")
    return run


@app.post("/api/tasks/{task_id}/council/run")
def task_council_run(task_id: str, payload: dict):
    """Запустить совет экспертов (промпт 05/30): независимые варианты от
    разных пар provider/model по общему брифу, сравнение reviewer по рубрике.
    Тело: {"max_experts"?, "criteria"?, "timeout_s"?, "budget"?,
    "idempotency_key"?, "actor"?}. Повторный вызов с тем же
    idempotency_key возвращает существующий прогон. Исполнение фоновое —
    статус смотрите в GET /api/tasks/{task_id}/council."""
    from server import council
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        run = council.run_council(
            task_id,
            max_experts=int(payload.get("max_experts") or council.DEFAULT_MAX_EXPERTS),
            criteria=payload.get("criteria"),
            timeout_s=int(payload.get("timeout_s") or council.DEFAULT_TIMEOUT_S),
            budget=int(payload.get("budget") or council.DEFAULT_BUDGET),
            idempotency_key=str(payload.get("idempotency_key") or ""),
            actor=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return run


@app.post("/api/tasks/{task_id}/council/decision")
def task_council_decision(task_id: str, payload: dict):
    """Решение владельца по совету: {"selected", "comment"?, "by"?,
    "verified_by"?: [{"kind", "ref"}]}. verified_by — только фактические
    проверки (тесты/артефакты); предпочтение reviewer проверкой не является
    и в UI помечается отдельно."""
    from server import council
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        run = council.owner_decision(
            task_id, str(payload.get("selected") or ""),
            comment=str(payload.get("comment") or ""),
            by=str(payload.get("by") or "owner"),
            verified_by=payload.get("verified_by"))
    except KeyError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return run


# --- Живая карта проектов (промпт 23/30, T1519) -------------------------------

@app.get("/api/graph/neighbors")
def graph_neighbors(kind: str, id: str, viewer: str = "owner"):
    """Рёбра сущности карты (промпт 23/30): производные из frontmatter state/
    + подтверждённые/предложенные ручные. viewer=agent — personal/acl-записи
    знаний скрыты до выборок (рёбра к ним не возвращаются, даже идентификатор)."""
    if not config.GRAPH_ENABLED:
        raise HTTPException(404, "карта проектов выключена")
    from server import graph_map
    if kind not in graph_map.KINDS:
        raise HTTPException(400, "kind — одно из %s" % "|".join(graph_map.KINDS))
    return graph_map.neighbors(kind, id, viewer=viewer)


@app.get("/api/graph/impact")
def graph_impact(kind: str, id: str, depth: int = 3, max_nodes: int = 200,
                 viewer: str = "owner"):
    """Радиус влияния сущности (промпт 23/30): обратная достижимость с
    ограничением глубины и числа узлов. Что затронет изменение сущности —
    задачи, решения, документация, скилы. Только чтение, ничего не меняет."""
    if not config.GRAPH_ENABLED:
        raise HTTPException(404, "карта проектов выключена")
    from server import graph_map
    if kind not in graph_map.KINDS:
        raise HTTPException(400, "kind — одно из %s" % "|".join(graph_map.KINDS))
    try:
        return graph_map.impact(kind, id, depth=depth, max_nodes=max_nodes,
                                viewer=viewer)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/graph/edges/propose")
def graph_edge_propose(payload: dict):
    """Предложить ручное ребро карты: {"from": {kind,id}, "to": {kind,id},
    "relation", "note"?, "by"?, "source_ref"?}. Независимо от автора ребро
    создаётся status=proposed — подтверждает владелец (approve)."""
    if not config.GRAPH_ENABLED:
        raise HTTPException(404, "карта проектов выключена")
    from server import graph_map
    try:
        edge = graph_map.propose_edge(
            payload.get("from"), payload.get("to"),
            str(payload.get("relation") or ""),
            note=str(payload.get("note") or ""),
            by=str(payload.get("by") or "agent"),
            source_ref=str(payload.get("source_ref") or "manual"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    return edge


@app.post("/api/graph/edges/{edge_id}/approve")
def graph_edge_approve(edge_id: str, payload: dict):
    """Решение владельца по proposed-ребру: {"approve": true|false, "by"?} —
    confirmed либо rejected. Только владелец."""
    if not config.GRAPH_ENABLED:
        raise HTTPException(404, "карта проектов выключена")
    from server import graph_map
    if str(payload.get("by") or "owner") != "owner":
        raise HTTPException(403, "подтверждение связи — решение владельца")
    try:
        edge = graph_map.approve_edge(edge_id, by="owner",
                                      approve=bool(payload.get("approve", True)))
    except KeyError:
        raise HTTPException(404, "edge not found")
    return edge


# --- Протоколы встреч (промпт 10/30, T1511) -----------------------------------

@app.post("/api/meetings/import")
def meeting_import(payload: dict):
    """Импорт стенограммы встречи (промпт 10/30): {"transcript_text",
    "title"?, "occurred_at"?, "timezone"?, "participants"?, "source_ref"?,
    "by"?}. Разрешён только текст (аудио/видео отклоняются явно — STT
    недоступен, молчаливой конвертации нет). Повторный импорт той же
    стенограммы (sha256) возвращает существующую запись без дублей."""
    from server import meetings
    if payload.get("audio_base64") or payload.get("audio_url") or payload.get("video_url"):
        raise HTTPException(
            422, "STT недоступен: распознавание аудио не подключено. "
                 "Передайте текстовую стенограмму (транскрипт встречи).")
    try:
        rec, created = meetings.import_meeting(
            payload.get("transcript_text"),
            title=str(payload.get("title") or ""),
            occurred_at=payload.get("occurred_at"),
            timezone=str(payload.get("timezone") or "Europe/Moscow"),
            participants=payload.get("participants"),
            source_ref=str(payload.get("source_ref") or ""),
            permissions_note=str(payload.get("permissions_note") or ""),
            by=str(payload.get("by") or "owner"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="meetings:changed", meeting_id=rec["meeting_id"]))
    return dict(meeting_id=rec["meeting_id"], created=created,
                meeting=meetings.meeting_summary(rec))


@app.get("/api/meetings")
def meetings_list(viewer: str = "owner"):
    """Список импортированных встреч (промпт 10/30) со статусом протокола."""
    from server import meetings
    return dict(meetings=meetings.list_meetings(viewer=viewer))


@app.get("/api/meetings/{meeting_id}")
def meeting_get(meeting_id: str, viewer: str = "owner"):
    """Запись встречи с черновиком протокола. viewer, не входящий в список
    участников (и не владелец), получает 403 без содержимого."""
    from server import meetings
    try:
        rec = meetings.get_meeting(meeting_id, viewer=viewer)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "meeting not found")
    return dict(rec, minutes=meetings._minutes(rec))


@app.post("/api/meetings/{meeting_id}/minutes")
def meeting_minutes_update(meeting_id: str, payload: dict):
    """Правка пунктов протокола: {"findings": [{"finding_id", "text"?,
    "owner"?, "due_at"?, "verification"?, "action_task_id"?}], "by"?}.
    Черновик правится на месте; правка после approve создаёт новую ревизию."""
    from server import meetings
    try:
        rec = meetings.update_findings(meeting_id, payload.get("findings"),
                                       by=str(payload.get("by") or "owner"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    except KeyError:
        raise HTTPException(404, "meeting not found")
    loop = _event_loop()
    _post_event(loop, dict(type="meetings:changed", meeting_id=meeting_id))
    return dict(meeting_id=meeting_id,
                minutes=meetings._minutes(rec), status=rec.get("status"))


@app.post("/api/meetings/{meeting_id}/minutes/approve")
def meeting_minutes_approve(meeting_id: str, payload: dict = None):
    """Утвердить протокол: {"approved_by"?}. Только из черновика; до approve
    внешние обязательства не создаются. Идемпотентен."""
    from server import meetings
    try:
        rec, changed = meetings.approve_minutes(
            meeting_id, approved_by=str((payload or {}).get("approved_by") or "owner"))
    except KeyError:
        raise HTTPException(404, "meeting not found")
    loop = _event_loop()
    _post_event(loop, dict(type="meetings:changed", meeting_id=meeting_id))
    return dict(meeting_id=meeting_id, changed=changed,
                minutes=meetings._minutes(rec), status=rec.get("status"))


@app.post("/api/meetings/{meeting_id}/create-actions")
def meeting_create_actions(meeting_id: str, payload: dict = None):
    """Создать задачи из ПОДТВЕРЖДЁННЫХ поручений (только из утверждённого
    протокола; повторный вызов дублей не создаёт). {"by"?}."""
    from server import meetings
    try:
        created = meetings.create_actions(meeting_id,
                                          by=str((payload or {}).get("by") or "owner"))
    except ValueError as e:
        raise HTTPException(409, str(e))
    except KeyError:
        raise HTTPException(404, "meeting not found")
    loop = _event_loop()
    _post_event(loop, dict(type="meetings:changed", meeting_id=meeting_id))
    return dict(meeting_id=meeting_id, created=created, created_count=len(created))


@app.get("/api/meetings/{meeting_id}/minutes.md")
def meeting_minutes_export(meeting_id: str, viewer: str = "owner"):
    """Экспорт протокола в Markdown (промпт 10/30, п.7)."""
    from server import meetings
    try:
        rec = meetings.get_meeting(meeting_id, viewer=viewer)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "meeting not found")
    return PlainTextResponse(meetings.minutes_markdown(rec),
                             media_type="text/markdown; charset=utf-8")


# --- Проект из результата (промпт 30/30, T1516) ------------------------------

@app.post("/api/tasks/{task_id}/to-project/preview")
def task_to_project_preview(task_id: str):
    """Черновик проекта из результата завершённой задачи (промпт 30/30):
    подтверждённые рекомендации (confirmed/evidence_ok) становятся одобренными
    этапами, refuted исключаются, unverified — proposed (требуют явного решения
    владельца). Задачи НЕ создаются — только предложение для предпросмотра
    и правок; подтверждение — POST .../to-project/confirm."""
    from server import project_draft
    try:
        draft = project_draft.build_draft(task_id)
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return draft


@app.post("/api/tasks/{task_id}/to-project/confirm")
def task_to_project_confirm(task_id: str, payload: dict):
    """Создать проект из черновика: {"draft_id", "idempotency_key"?,
    "nodes"?: [{key, decision?, title?, text?}], "title"?, "goal"?,
    "confirm_duplicate"?, "by"?}. Идемпотентно: повторный вызов с тем же
    idempotency_key возвращает существующий проект, второй не создаётся.
    Отклонённая (refuted) рекомендация одобрена быть не может."""
    from server import project_draft
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        out = project_draft.confirm_draft(
            task_id, payload,
            actor=str((payload or dict()).get("by") or "owner"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    except RuntimeError as e:
        raise HTTPException(500, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return out


@app.get("/api/project-drafts/{draft_id}")
def project_draft_get(draft_id: str):
    """Черновик проекта по id (повторный предпросмотр после обновления
    страницы; сохранённые правки владельца возвращаются)."""
    from server import project_draft
    draft = project_draft.get_draft(draft_id)
    if not draft:
        raise HTTPException(404, "draft not found")
    return draft


# --- Детектор неопределённости (промпт 18/30, T1495) --------------------------

@app.get("/api/tasks/{task_id}/uncertainties")
def task_uncertainties_get(task_id: str, detect: bool = False,
                           unresolved: bool = False):
    """Элементы неопределённости задачи (промпт 18/30): таксономия
    (missing_source, stale_source, conflict, ambiguous_intent,
    weak_evidence, uncertain_tool_outcome), impact и risk-policy. ?detect=1
    сначала запускает дешёвый детерминированный валидатор (идемпотентный):
    конфликты/stale из карты доказательств, находки и ограничения без
    источников, непроверенные контрольные точки, открытые уточнения."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import uncertainty
    if detect:
        uncertainty.detect(task_id)
    return uncertainty.list_uncertainties(
        task_id, unresolved=True if unresolved else None)


@app.post("/api/tasks/{task_id}/uncertainties")
def task_uncertainty_create(task_id: str, payload: dict):
    """Добавить элемент неопределённости вручную: {"statement", "type"?,
    "impact"?, "claim_ref"?, "evidence_refs"?, "verification_action"?,
    "by"?}. Новый элемент всегда unresolved — закрывает его только
    POST .../uncertainties/<id>/resolve."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import uncertainty
    try:
        item = uncertainty.add_uncertainty(
            task_id, payload.get("statement"),
            utype=str(payload.get("type") or "weak_evidence"),
            impact=str(payload.get("impact") or "medium"),
            claim_ref=str(payload.get("claim_ref") or ""),
            evidence_refs=payload.get("evidence_refs"),
            verification_action=str(payload.get("verification_action") or ""),
            by=str(payload.get("by") or "owner"),
            attempt_id=str(payload.get("attempt_id") or ""))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return item


@app.post("/api/tasks/{task_id}/uncertainties/detect")
def task_uncertainty_detect(task_id: str, payload: dict = None):
    """Запустить дешёвый валидатор неопределённости (идемпотентный):
    сигналы → элементы, исчезнувшие сигналы закрываются. Возвращает карту
    со сводкой и risk-policy verdict (allow_auto=false при нерешённом
    high-impact элементе)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import uncertainty
    try:
        return uncertainty.detect(
            task_id, by=str((payload or {}).get("by") or "agent"))
    except KeyError:
        raise HTTPException(404, "task not found")


@app.post("/api/tasks/{task_id}/uncertainties/{uncertainty_id}/resolve")
def task_uncertainty_resolve(task_id: str, uncertainty_id: str,
                             payload: dict):
    """Закрыть элемент неопределённости: {"outcome": "resolved"|
    "inconclusive"|"waived", "note"?, "by"?}. inconclusive — проверка не
    дала основания: исход честно остаётся неподтверждённым (п. 7 промпта),
    без выдуманных оснований. Идемпотентно."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import uncertainty
    try:
        item = uncertainty.resolve_uncertainty(
            task_id, uncertainty_id,
            outcome=str(payload.get("outcome") or "resolved"),
            note=str(payload.get("note") or ""),
            by=str(payload.get("by") or "owner"))
    except KeyError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return item


# --- Автоматический исследователь (промпт 22/30, T1504) -----------------------

@app.get("/api/research/runs")
def research_runs_list(task_id: str = ""):
    """Список ResearchRun (новые сверху); ?task_id= — фильтр по задаче."""
    from server import research
    return dict(runs=research.list_runs(task_id or None))


@app.post("/api/research/runs")
def research_run_create(payload: dict):
    """Создать ResearchRun по брифу: {"task_id", "question", "scope"?,
    "prohibited_sources"?, "hypothesis_limit"?, "experiment_budget"?,
    "deadline"?, "expected_evidence"?, "by"?}. Связь с задачей
    обязательна; бюджеты ограничивают автономность цикла."""
    from server import research
    try:
        run = research.create_run(
            str(payload.get("task_id") or ""), payload.get("question"),
            scope=str(payload.get("scope") or ""),
            prohibited_sources=payload.get("prohibited_sources"),
            hypothesis_limit=payload.get("hypothesis_limit")
            or research.DEFAULT_HYPOTHESIS_LIMIT,
            experiment_budget=payload.get("experiment_budget")
            or research.DEFAULT_EXPERIMENT_BUDGET,
            deadline=str(payload.get("deadline") or ""),
            expected_evidence=str(payload.get("expected_evidence") or ""),
            by=str(payload.get("by") or "agent"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated",
                           task=store.read_task(run["task_id"])))
    return run


@app.get("/api/research/runs/{run_id}")
def research_run_get(run_id: str):
    """Полное состояние ResearchRun: бриф, гипотезы с наблюдениями,
    бюджет, отчёт (после завершения)."""
    from server import research
    try:
        return research.read_run(run_id)
    except KeyError:
        raise HTTPException(404, "research not found")


@app.post("/api/research/runs/{run_id}/hypotheses")
def research_hypothesis_add(run_id: str, payload: dict):
    """Добавить гипотезу вручную: {"claim", "prediction"?,
    "evidence_needed"?, "by"?}. Новый статус всегда untested."""
    from server import research
    try:
        return research.add_hypothesis(
            run_id, payload.get("claim"),
            prediction=str(payload.get("prediction") or ""),
            evidence_needed=str(payload.get("evidence_needed") or ""),
            by=str(payload.get("by") or "agent"))
    except KeyError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/research/runs/{run_id}/observations")
def research_observation_add(run_id: str, payload: dict):
    """Привязать наблюдение к гипотезе: {"hypothesis_id", "source_type",
    "artifact_id", "relation"?, "text"?, "by"?, "judge"?}. judge=human|llm —
    суждение о поддержке; без него наблюдение статус гипотезы не меняет.
    Запрещённые брифом источники и дубликаты отклоняются."""
    from server import research
    try:
        return research.add_observation(
            run_id, str(payload.get("hypothesis_id") or ""),
            str(payload.get("source_type") or ""),
            str(payload.get("artifact_id") or ""),
            relation=str(payload.get("relation") or "supports"),
            text=str(payload.get("text") or ""),
            by=str(payload.get("by") or "agent"),
            judge=str(payload.get("judge") or ""))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/research/runs/{run_id}/continue")
def research_run_continue(run_id: str, payload: dict = None):
    """Один шаг цикла исследования (генерация гипотез / reconcile /
    критерии остановки). Возвращает структурированный результат шага;
    завершение run — через отчёт в ответе (HTTP не удерживается)."""
    from server import research
    try:
        return research.continue_run(
            run_id, by=str((payload or {}).get("by") or "agent"))
    except KeyError:
        raise HTTPException(404, "research not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/research/runs/{run_id}/stop")
def research_run_stop(run_id: str, payload: dict):
    """Остановить исследование: {"reason"?, "by"?}. Частичный итог —
    честный: нерешённые гипотезы остаются uncertain."""
    from server import research
    try:
        return research.stop_run(
            run_id, reason=str(payload.get("reason") or "human_decision"),
            by=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "research not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


# --- Центр «Нужен ты» (промпт 09/30, T1505) ------------------------------------

@app.get("/api/attention")
def attention_list(filter: str = "pending", group_by: str = ""):
    """Единый агрегатор блокирующих решений владельца: уточнения задач
    (waits_owner), приостановленные (blocked), гейты качества, заявки
    на гранты policy. filter: pending|urgent|all; group_by=task — группы
    по задачам. Ранжирование прозрачное (item.ranking)."""
    from server import attention
    try:
        return attention.list_items(filter=filter, group_by=group_by)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/attention/count")
def attention_count():
    """Счётчик для бейджа «Нужен ты»: {pending, urgent, by_origin}."""
    from server import attention
    return attention.count()


@app.get("/api/attention/digest")
def attention_digest(limit: int = 10):
    """Компактная подборка открытых пунктов для Telegram/почты."""
    from server import attention
    return attention.digest(limit=min(int(limit or 10), 20))


@app.post("/api/attention/{attention_id}/act")
def attention_act(attention_id: str, payload: dict, request: Request):
    """Решение владельца: {"choice": "answer|resume|drop|waive|approve|
    reject", "note"?, "expected_revision"?}. Действие агента от имени
    владельца отклоняется (403, проверка на сервере по X-Assistant-Agent,
    а не по полю by из payload); повторный вызов с тем же выбором при той
    же ревизии не повторяет внешний эффект; устаревшая ревизия — 409."""
    security_mod.require_owner_decision(request, "attention.act")
    from server import attention
    try:
        out = attention.act(
            attention_id, str((payload or {}).get("choice") or ""),
            by=str((payload or {}).get("by") or "owner"),
            note=str((payload or {}).get("note") or ""),
            expected_revision=payload.get("expected_revision"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except store.RevisionConflict as e:
        raise HTTPException(409, str(e))
    except KeyError:
        raise HTTPException(404, "пункт не найден: %s" % attention_id)
    except ValueError as e:
        raise HTTPException(400, str(e))
    effect = (out.get("decision") or dict()).get("effect") or dict()
    if effect.get("task_id"):
        task = store.read_task(effect["task_id"])
        if task:
            loop = _event_loop()
            _post_event(loop, dict(type="task:updated", task=task))
    return out


@app.post("/api/attention/{attention_id}/snooze")
def attention_snooze(attention_id: str, payload: dict, request: Request):
    """Спрятать пункт до срока: {"until_s": 60..604800}. Истёкший snooze
    гаснет сам; повторный snooze перезаписывает срок. Решение владельца —
    агентам запрещено (403, проверка на сервере)."""
    security_mod.require_owner_decision(request, "attention.snooze")
    from server import attention
    raw_until = (payload or {}).get("until_s")
    try:
        return attention.snooze(
            attention_id,
            3600 if raw_until is None else int(raw_until),
            by=str((payload or {}).get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except KeyError:
        raise HTTPException(404, "пункт не найден: %s" % attention_id)
    except ValueError as e:
        raise HTTPException(400, str(e))


# --- Универсальный Inbox (промпт 08/30, T1507) ---------------------------------
# ВАЖНО: FastAPI матчит роуты в порядке регистрации. Порядок в этой секции:
# 1) литеральные GET-роуты (items/count/sources/settings/rules) — иначе их
#    односегментные пути перехватывает файловый роут (T3616: /api/inbox/count
#    и items отдавали 404 "file not found", бейдж и triage-панель UI сломаны);
# 2) карточка, тред и связи — перед файловым роутом, который принимает
#    любое число сегментов. Файлы без подпапки различаем по формату item_id.
# Элементы triage — state/inbox_items/.


@app.get("/api/inbox/triggers")
def inbox_triggers_get(request: Request, response: Response, view: str = "legacy", skill: str | None = None):
    from server import inbox_automation
    loom_api.owner(request, response)
    if view not in ("routes", "legacy"):
        raise HTTPException(422, "invalid_input")
    if skill is not None:
        if view != "legacy":
            raise HTTPException(422, "invalid_input")
        return loom_api.checked(inbox_automation.skill_overview, skill)
    return loom_api.checked(inbox_automation.overview, view)


@app.get("/api/inbox/chatzone/login")
def chatzone_login_status(request: Request, response: Response):
    from server import gateway_auth
    loom_api.owner(request, response)
    return {"status": gateway_auth.status() if gateway_auth.available() else "unavailable"}


@app.post("/api/inbox/chatzone/login")
async def chatzone_login(request: Request, response: Response):
    from server import gateway_auth
    loom_api.owner(request, response)
    if await loom_api.request_body(request):
        raise HTTPException(422, "invalid_input")
    return {"status": await asyncio.to_thread(gateway_auth.start)}


@app.post("/api/inbox/triggers")
async def inbox_triggers_change(request: Request, response: Response):
    from server import inbox_automation
    loom_api.owner(request, response)
    body = await loom_api.request_body(request)
    op = body.pop("command", "save")
    if op not in ("save", "preview", "route"):
        raise HTTPException(422, "Неизвестная команда")
    fn = {"preview": inbox_automation.test_trigger, "route": inbox_automation.save_route,
          "save": inbox_automation.save_trigger}[op]
    try:
        return await asyncio.to_thread(fn, body)
    except ValueError as exc:
        raise HTTPException(422, str(exc)) from exc
    except (KeyError, TypeError, RecursionError):
        raise HTTPException(422, "Проверьте поля правила") from None
    except loom_api.LoomError as exc:
        raise loom_api.http_error(exc) from exc
    except OSError as exc:
        raise HTTPException(503, "Не удалось прочитать или сохранить правила") from exc


@app.get("/api/inbox/items")
def inbox_items(filter: str = "new", scope: str = "all",
                group_direct: bool = True,
                if_none_match: str | None = Header(default=None),
                accept_encoding: str = Header(default="")):
    """Очередь triage: filter — new|triaged|archived|snoozed|all; scope —
    all|personal|work. Новые личные сообщения сгруппированы по отправителю.
    group_direct=false возвращает исходные сообщения для фильтрации и правил."""
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        page = inbox.list_items(filter, scope, group_direct=group_direct)
    except ValueError as e:
        raise HTTPException(400, str(e))
    return _list_response(page, accept_encoding,
                          {"Cache-Control": "no-store", "Vary": "Accept-Encoding"},
                          if_none_match=if_none_match)


@app.get("/api/inbox/count")
def inbox_count():
    """Компактный счётчик для бейджа UI: сколько новых, сколько без класса."""
    from server import inbox
    return inbox.count()


@app.get("/api/inbox/sources")
def inbox_sources():
    """Реестр источников: живость (degraded) и watermark каждого канала."""
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    return dict(sources=inbox.get_sources())


@app.post("/api/inbox/sources/status")
def inbox_source_status(payload: dict):
    """Heartbeat/отказ источника (degraded) + watermark (переживает рестарт)."""
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        return inbox.set_source_status(
            str((payload or {}).get("source") or ""),
            ok=bool((payload or {}).get("ok")),
            error=str((payload or {}).get("error") or ""),
            watermark=str((payload or {}).get("watermark") or ""))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/ingest")
def inbox_ingest(payload: dict):
    """Идемпотентный ingest события: source + external_id + content_version.
    Повтор — существующий элемент без дубля; автоклассификация с
    обоснованием; uncertain действий не создаёт."""
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        return inbox.ingest(payload or {})
    except ValueError as e:
        raise HTTPException(400, str(e))


_INBOX_SETTINGS_KEYS = ("enabled", "poll_s", "lookback_h", "max_per_pass",
                        "owner_handle", "jit", "jit_jql", "jit_limit",
                        "calendar", "calendar_days")


@app.get("/api/inbox/settings")
def inbox_settings_get():
    """Настройки коллектора «Входящих» + правила (уточнение владельца
    03.12: список каналов чатзона и JIT-выборка настраиваются в UI)."""
    from server import inbox_collector, inbox_rules
    return dict(settings=inbox_collector.config(),
                rules=inbox_rules.legacy_list())


@app.post("/api/inbox/settings")
def inbox_settings_set(payload: dict, request: Request):
    """Обновить ключ «inbox» в settings.json (подхватывается коллектором
    на следующем тике, без рестарта). Решение владельца."""
    security_mod.require_owner_decision(request, "inbox.settings")
    from server import inbox_collector
    from server.settings import read_settings, write_settings
    payload = payload or {}
    data = read_settings()
    cfg = dict(data.get("inbox") or {})
    for key in _INBOX_SETTINGS_KEYS:
        if key in payload:
            cfg[key] = payload[key]
    cz_in = payload.get("chatzone")
    cz = dict(cfg.get("chatzone") or {})
    if isinstance(cz_in, dict):
        for key in ("enabled", "channels", "mention_only_in", "poll_s", "direct_messages", "mentions"):
            if key in cz_in:
                cz[key] = cz_in[key]
    cfg["chatzone"] = cz
    data["inbox"] = cfg
    write_settings(data)
    return dict(settings=inbox_collector.config())


@app.get("/api/inbox/rules")
def inbox_rules_list():
    """Правила входящих (Outlook-подобные): что делать с типовыми
    письмами/постами автоматически."""
    from server import inbox_rules
    return dict(rules=inbox_rules.legacy_list())


@app.post("/api/inbox/rules")
def inbox_rules_add(payload: dict, request: Request):
    """Добавить правило (решение владельца; применяется при сборе)."""
    security_mod.require_owner_decision(request, "inbox.rules")
    from server import inbox_rules
    try:
        return dict(rule=inbox_rules.add_rule(payload or {}))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/rules/preview")
def inbox_rules_preview(payload: dict):
    from server import inbox
    try:
        return inbox.preview_rule(payload.get("rule"), payload.get("scope", "work"))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/rules/apply")
def inbox_rules_apply(payload: dict, request: Request):
    security_mod.require_owner_decision(request, "inbox.rules")
    from server import inbox
    try:
        return inbox.apply_history(payload.get("rule"), payload.get("scope", "work"), payload.get("targets"))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/inbox/{item_id}/rules")
def inbox_rules_explain(item_id: str, scope: str = "work"):
    from server import inbox
    try:
        return inbox.explain_rules(item_id, scope)
    except LookupError:
        raise HTTPException(404, "Сообщение не найдено")


@app.post("/api/inbox/rules/delete")
def inbox_rules_delete(payload: dict, request: Request):
    """Удалить правило по id."""
    security_mod.require_owner_decision(request, "inbox.rules")
    from server import inbox_rules
    try:
        return inbox_rules.delete_rule(str((payload or {}).get("id") or ""))
    except LookupError as e:
        raise HTTPException(404, str(e))


@app.get("/api/inbox/{item_id}")
def inbox_get(item_id: str, scope: str = "all"):
    """Элемент очереди; рабочая выборка (scope=work) не видит личные."""
    if not re.fullmatch(r"inb-[0-9a-f]{10}", item_id):
        return inbox_file(item_id)
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        return inbox.get_scoped(item_id, scope)
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)


@app.get("/api/inbox/{item_id}/thread")
def inbox_thread(item_id: str, cursor: str = "", limit: int = 30):
    """Полный тред чатзона для карточки (уточнение владельца 03.12 19:33:
    «отображать полный тред сообщений с функциями подгрузить ещё»).
    cursor — next_cursor предыдущей страницы (более старые ответы).
    Чтение, решения владельца не требует."""
    from server import inbox, inbox_collector
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        return inbox_collector.chatzone_thread(item_id, cursor=cursor,
                                               limit=limit)
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except ValueError as e:
        raise HTTPException(400, str(e))
    except Exception as e:  # MCPError/RuntimeError — чатзон недоступен
        raise HTTPException(502, "чатзон недоступен: %s" % e)


@app.get("/api/inbox/{item_id}/links")
def inbox_links(item_id: str):
    """Кандидаты на присоединение (пересечение с открытыми задачами)."""
    from server import inbox
    if not inbox.enabled():
        raise HTTPException(404, "универсальный inbox выключен")
    try:
        return dict(suggestions=inbox.suggest_links(item_id))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)


@app.get("/api/inbox/deck/{file:path}")
def inbox_file_deck(file: str):
    """Слайды файла презентации или офисного документа/таблицы в формате
    deck-JSON — данные для кнопки «Просмотр» у ссылок на файлы (уточнение
    владельца 22.12; расширение на doc/xls/csv — уточнение 21:31).
    Чтение, owner-решения не требует; роут объявлен ДО catch-all
    /api/inbox/{file:path}, иначе он поглотит путь."""
    from server.office_deck import OFFICE_EXTS, is_office_file
    if not (file.lower().endswith(".pptx") or is_office_file(file)):
        raise HTTPException(404, "просмотр поддерживается для .pptx и %s"
                            % ", ".join(OFFICE_EXTS))
    try:
        p = store.inbox_file_path(file)
    except ValueError:
        raise HTTPException(404, "file not found")
    if not p.is_file():
        raise HTTPException(404, "file not found")
    return _file_to_deck(Path(p))


def _file_to_deck(p: Path) -> dict:
    """Deck-JSON для презентации или офисного документа/таблицы: .pptx
    разбирается python-pptx (текстовый фолбэк + картинки рендера),
    остальные офисные форматы — «живой» документ из блоков текста и таблиц
    (уточнение владельца 23.12: word/excel — как текстовые, не картинками);
    если разбор недоступен, PNG-слайды страниц (LibreOffice → PDF → PNG,
    server/office_deck.py)."""
    from server import office_deck
    if not p.name.lower().endswith(".pptx"):
        doc = office_deck.office_document(p)
        if doc:
            return doc
        try:
            return office_deck.office_to_deck(p)
        except ValueError as e:
            raise HTTPException(501, str(e))
    from server import pptx_deck
    try:
        deck = pptx_deck.pptx_to_deck(p)
    except ImportError:
        raise HTTPException(501, "python-pptx недоступен в окружении сервера")
    except ValueError as e:
        raise HTTPException(400, str(e))
    # Полноценный рендер (уточнение владельца 22.12: текстовый разбор
    # «упрощённый» — нужен вид с реальными стилями и фоном); при недоступности
    # рендера отдаётся текстовый deck как фолбэк.
    from server import pptx_render
    return pptx_render.deck_with_images(deck, p)


@app.get("/api/inbox/{file:path}")
def inbox_file(file: str):
    try:
        p = store.inbox_file_path(file)
    except ValueError:
        raise HTTPException(404, "file not found")
    if not p.is_file():
        raise HTTPException(404, "file not found")
    media_type = mimetypes.guess_type(p.name)[0] or "application/octet-stream"
    return FileResponse(p, media_type=media_type, filename=p.name)


@app.post("/api/inbox/{item_id}/classify")
def inbox_classify(item_id: str, payload: dict, request: Request):
    """Классификация владельцем: task|idea|event|reference|ignore."""
    security_mod.require_owner_decision(request, "inbox.classify")
    from server import inbox
    try:
        return inbox.classify_item(
            item_id, str((payload or {}).get("classification") or ""),
            actor=str((payload or {}).get("by") or "owner"),
            rationale=str((payload or {}).get("rationale") or ""))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/{item_id}/link")
def inbox_link(item_id: str, payload: dict, request: Request):
    """Присоединить элемент к существующей задаче."""
    security_mod.require_owner_decision(request, "inbox.link")
    from server import inbox
    try:
        return inbox.link(item_id, str((payload or {}).get("task_id") or ""),
                          actor=str((payload or {}).get("by") or "owner"))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/{item_id}/unlink")
def inbox_unlink(item_id: str, payload: dict, request: Request):
    """Отвязать задачу от элемента."""
    security_mod.require_owner_decision(request, "inbox.unlink")
    from server import inbox
    try:
        return inbox.unlink(item_id, str((payload or {}).get("task_id") or ""),
                            actor=str((payload or {}).get("by") or "owner"))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))


@app.post("/api/inbox/{item_id}/create-task")
def inbox_create_task(item_id: str, payload: dict, request: Request):
    """Создать задачу из элемента через штатный Task API с трассировкой
    первоисточника; повторный вызов дубль не плодит."""
    security_mod.require_owner_decision(request, "inbox.create_task")
    from server import inbox
    try:
        return inbox.create_task(item_id,
                                 actor=str((payload or {}).get("by")
                                           or "owner"))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))


@app.post("/api/inbox/{item_id}/archive")
def inbox_archive(item_id: str, payload: dict, request: Request):
    """Архивировать элемент (safe bulk-совместимо, undo доступен)."""
    security_mod.require_owner_decision(request, "inbox.archive")
    from server import inbox
    try:
        return inbox.archive(item_id,
                             actor=str((payload or {}).get("by") or "owner"))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))


@app.post("/api/inbox/{item_id}/undo")
def inbox_undo(item_id: str, payload: dict, request: Request):
    """Отмена последнего действия владельца над элементом (один уровень)."""
    security_mod.require_owner_decision(request, "inbox.undo")
    from server import inbox
    try:
        return inbox.undo(item_id, expected_version=payload.get("expected_version"),
                          actor=str((payload or {}).get("by") or "owner"))
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))


@app.post("/api/inbox/{item_id}/snooze")
def inbox_snooze(item_id: str, payload: dict, request: Request):
    """Отложить элемент до срока (уточнение владельца 03.12: «отложить
    на 60 минут или до определённой даты»): until — ISO-дата возврата
    в «Новые», пусто — снять отложение. Решение владельца."""
    security_mod.require_owner_decision(request, "inbox.snooze")
    from server import inbox
    try:
        return inbox.snooze(item_id, str((payload or {}).get("until") or ""),
                            actor="owner")
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/{item_id}/apply-rules")
def inbox_apply_rules(item_id: str, request: Request):
    """Принудительный прогон правил по элементу (кнопка «Обработать по
    правилам», дизайн 21.12): тот же пайплайн, что при первом сборе,
    скил-правила — с обходом since по явному решению владельца."""
    security_mod.require_owner_decision(request, "inbox.apply_rules")
    from server import inbox
    try:
        return inbox.apply_rules_now(item_id, actor="owner")
    except LookupError:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/bulk")
def inbox_bulk(payload: dict, request: Request):
    """Массовое безопасное действие: archive | classify (value — класс) |
    email-seen (письма: прочитанным в ящике best effort + карточка в архив,
    T3437). Лимит 100 id, результат по-элементный, undo — по каждому."""
    security_mod.require_owner_decision(request, "inbox.bulk")
    from server import inbox
    try:
        return inbox.bulk(list((payload or {}).get("ids") or []),
                          str((payload or {}).get("action") or ""),
                          str((payload or {}).get("value") or ""),
                          actor=str((payload or {}).get("by") or "owner"))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/{item_id}/email-seen")
def inbox_email_seen(item_id: str, payload: dict, request: Request):
    """Пометить письмо прочитанным (EWS UpdateItem IsRead=true). Элемент
    обязан быть source=email с известным аккаунтом; решение владельца."""
    security_mod.require_owner_decision(request, "inbox.email_seen")
    from server import exchange_mail, inbox
    try:
        return inbox.email_seen(item_id, actor="owner")
    except LookupError as e:
        raise HTTPException(404, "элемент не найден: %s" % e)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except exchange_mail.MailError as e:
        # MailError - наследник ValueError: ветка должна идти раньше,
        # иначе сбой почтового сервера отдаётся как 400 (бага T3182)
        raise HTTPException(502, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/inbox/{item_id}/reply")
def inbox_reply(item_id: str, payload: dict, request: Request):
    """Ответить в чатзон прямо из карточки входящего (MCP send_post).
    Элемент обязан быть source=chatzone; текст — message (1..4000 знаков);
    тред — reply_to, иначе пост в канал. Решение владельца."""
    security_mod.require_owner_decision(request, "inbox.reply")
    from server import inbox
    from server import mcp as mcp_mod
    entry = inbox.get(item_id)
    if entry is None:
        raise HTTPException(404, "элемент не найден: %s" % item_id)
    if entry.get("source") != "chatzone":
        raise HTTPException(400, "элемент не из чатзона: source=%s"
                            % entry.get("source"))
    message = str((payload or {}).get("message") or "").strip()
    if not message:
        raise HTTPException(400, "message обязателен")
    arguments = dict(message=message[:4000])
    thread_ref = str(entry.get("thread_ref") or "").strip()
    if thread_ref:
        arguments["reply_to"] = thread_ref
    else:
        channel = str(entry.get("channel") or "").strip()
        if not channel:
            raise HTTPException(400, "у элемента нет ни треда, ни канала")
        arguments["channel"] = channel
    try:
        result = mcp_mod.call("chatzone", "send_post", arguments, timeout_s=30)
    except mcp_mod.MCPError as e:
        raise HTTPException(502, "чатзон недоступен: %s" % e)
    if not result.get("ok"):
        raise HTTPException(502, "чатзон отклонил публикацию")
    return dict(sent=True, item_id=item_id,
                channel=str(entry.get("channel") or ""),
                thread_ref=thread_ref)


# --- Диспетчер обязательств (промпт 07/30, T1506) -----------------------------

@app.get("/api/commitments")
def commitments_list(filter: str = "all"):
    """Список обязательств: filter — all|proposed|waiting|overdue.
    Просроченные — первыми, затем по ближайшему сроку."""
    from server import commitments
    if not commitments.enabled():
        raise HTTPException(404, "диспетчер обязательств выключен")
    try:
        return commitments.list_commitments(filter)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/commitments/waiting")
def commitments_waiting():
    """Живые обязательства (waiting/reply_detected) со сводкой:
    сколько ждём, сколько просрочено."""
    from server import commitments
    if not commitments.enabled():
        raise HTTPException(404, "диспетчер обязательств выключен")
    return commitments.list_commitments("waiting")


@app.get("/api/commitments/count")
def commitments_count():
    """Компактный счётчик для бейджа UI."""
    from server import commitments
    return commitments.count()


@app.get("/api/commitments/extract")
def commitments_extract(text: str, other_party: str = "", source_ref: str = ""):
    """Предложение обязательства из текста (без сохранения): действие,
    участник, срок, уверенность. Неоднозначная фраза — confidence=low,
    без срока; фактом не становится."""
    from server import commitments
    try:
        return commitments.extract_proposal(
            text, other_party=other_party, source_ref=source_ref)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments")
def commitments_create(payload: dict):
    """Сохранить предложение обязательства. Тот же (subject, other_party)
    не создаёт дубль: пополняются source_refs, перенос срока — событием
    rescheduled (идемпотентно)."""
    from server import commitments
    if not commitments.enabled():
        raise HTTPException(404, "диспетчер обязательств выключен")
    try:
        return commitments.propose(payload or {})
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/commitments/{commitment_id}")
def commitments_get(commitment_id: str):
    from server import commitments
    entry = commitments.get(commitment_id)
    if entry is None:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    return entry


@app.patch("/api/commitments/{commitment_id}")
def commitments_patch(commitment_id: str, payload: dict, request: Request):
    """Правка полей с оптимистичной блокировкой: {"expected_revision": N}.
    Чужая ревизия — 409; повтор тех же значений — идемпотентен."""
    security_mod.require_owner_decision(request, "commitments.patch")
    from server import commitments
    try:
        return commitments.patch(
            commitment_id, payload or {},
            actor=str((payload or {}).get("by") or "owner"),
            expected_revision=(payload or {}).get("expected_revision"))
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except store.RevisionConflict as e:
        raise HTTPException(409, str(e))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/confirm")
def commitments_confirm(commitment_id: str, payload: dict, request: Request):
    """Подтвердить предложение владельцем: proposed/reply_detected → waiting.
    Решение владельца — агентам запрещено (403)."""
    security_mod.require_owner_decision(request, "commitments.confirm")
    from server import commitments
    try:
        return dict(commitment=commitments.confirm(
            commitment_id, actor=str((payload or {}).get("by") or "owner")),
            repeated=False)
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/resolve")
def commitments_resolve(commitment_id: str, payload: dict, request: Request):
    """Закрыть обязательство (владелец): waiting/reply_detected → resolved."""
    security_mod.require_owner_decision(request, "commitments.resolve")
    from server import commitments
    try:
        return dict(commitment=commitments.resolve(
            commitment_id,
            actor=str((payload or {}).get("by") or "owner"),
            note=str((payload or {}).get("note") or "")),
            repeated=False)
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/cancel")
def commitments_cancel(commitment_id: str, payload: dict, request: Request):
    """Отменить обязательство (владелец): → cancelled."""
    security_mod.require_owner_decision(request, "commitments.cancel")
    from server import commitments
    try:
        return dict(commitment=commitments.cancel(
            commitment_id,
            actor=str((payload or {}).get("by") or "owner"),
            note=str((payload or {}).get("note") or "")),
            repeated=False)
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/snooze")
def commitments_snooze(commitment_id: str, payload: dict, request: Request):
    """Отложить контроль: {"until_s": 60..604800}. Истёкший snooze сам
    возвращает запись в контроль сроков."""
    security_mod.require_owner_decision(request, "commitments.snooze")
    from server import commitments
    raw_until = (payload or {}).get("until_s")
    try:
        return dict(commitment=commitments.snooze(
            commitment_id,
            3600 if raw_until is None else int(raw_until),
            actor=str((payload or {}).get("by") or "owner")),
            repeated=False)
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/propose-reminder")
def commitments_propose_reminder(commitment_id: str, payload: dict,
                                 request: Request):
    """Подготовить черновик напоминания: адресат, текст, основание видны
    целиком. Отправки НЕТ (нет внешнего канала/политики) — черновик ждёт
    решения владельца. Повторный вызов — тот же черновик."""
    security_mod.require_owner_decision(request, "commitments.propose-reminder")
    from server import commitments
    try:
        return commitments.propose_reminder(
            commitment_id, actor=str((payload or {}).get("by") or "owner"))
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/{commitment_id}/match-reply")
def commitments_match_reply(commitment_id: str, payload: dict):
    """Сопоставить входящее сообщение с обязательством: {"subject",
    "sender", "text", "source_ref"?}. Достаточная релевантность →
    reply_detected (НЕ resolved: подтверждение за владельцем); сомнение —
    только событие reply_unmatched, автозакрытия нет."""
    from server import commitments
    data = payload or {}
    try:
        return commitments.match_reply(
            commitment_id, subject=str(data.get("subject") or ""),
            sender=str(data.get("sender") or ""),
            text=str(data.get("text") or ""),
            source_ref=str(data.get("source_ref") or ""))
    except LookupError:
        raise HTTPException(404, "обязательство не найдено: %s" % commitment_id)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/commitments/sweep")
def commitments_sweep():
    """Плановый контроль сроков: записи с наступившим next_check/сроком
    получают черновик-эскалацию в самой записи (без внешней отправки).
    Повторный вызов до нового next_check — идемпотентен."""
    from server import commitments
    return dict(escalated=[e["commitment_id"] for e in commitments.due_sweep()])


# --- Внешние AI-команды (промпт 25/30, T1522) ---------------------------------
# Локальный MVP (решение владельца 30.11, вариант 1): реестр внешних агентных
# служб с ручным апрувом и делегирование через mock-провайдер без сети.
# Флаг EXTERNAL_AGENTS_ENABLED по умолчанию выключен.

@app.get("/api/external-agents/status")
def external_agents_status():
    """Статус фичи: флаг, контракт, провайдеры. Доступен и при выключенном
    флаге — UI показывает честный disabled-статус."""
    from server import external_agents
    return external_agents.status()


@app.get("/api/external-agents")
def external_agents_list():
    from server import external_agents
    return dict(items=external_agents.list_agents(),
                status=external_agents.status())


@app.post("/api/external-agents")
def external_agents_create(payload: dict, request: Request):
    """Регистрация внешней агентной службы — решение владельца (403 агенту)."""
    security_mod.require_owner_decision(request, "external-agents.create")
    from server import external_agents
    try:
        return external_agents.create_agent(payload or {}, actor="owner")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.patch("/api/external-agents/{agent_id}")
def external_agents_patch(agent_id: str, payload: dict, request: Request):
    """Апрув/выключение агента и правка доверия — решение владельца."""
    security_mod.require_owner_decision(request, "external-agents.patch")
    from server import external_agents
    try:
        return external_agents.patch_agent(agent_id, payload or {},
                                           actor="owner")
    except LookupError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/delegations")
def delegations_list(filter: str = "all"):
    from server import external_agents
    if not external_agents.enabled():
        raise HTTPException(404, "внешние AI-команды выключены")
    return dict(items=external_agents.list_delegations(filter),
                status=external_agents.status())


@app.post("/api/delegations")
def delegations_create(payload: dict):
    """Делегировать задачу одобренному внешнему агенту. Повторный submit
    с тем же idempotency_key возвращает существующую делегацию."""
    from server import external_agents
    if not external_agents.enabled():
        raise HTTPException(404, "внешние AI-команды выключены")
    try:
        res = external_agents.create_delegation(payload or {})
        return dict(delegation=res["delegation"],
                    repeated=res["repeated"])
    except LookupError as e:
        raise HTTPException(404, str(e))
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/delegations/{delegation_id}")
def delegations_get(delegation_id: str):
    from server import external_agents
    entry = external_agents.get_delegation(delegation_id)
    if entry is None:
        raise HTTPException(404, "делегация не найдена: %s" % delegation_id)
    return entry


@app.post("/api/delegations/{delegation_id}/cancel")
def delegations_cancel(delegation_id: str, payload: dict):
    """Отменить делегацию (pending/running/blocked)."""
    from server import external_agents
    data = payload or {}
    try:
        return dict(delegation=external_agents.cancel_delegation(
            delegation_id,
            actor=str(data.get("by") or "owner"),
            note=str(data.get("note") or "")))
    except LookupError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/delegations/{delegation_id}/execute")
def delegations_execute(delegation_id: str, payload: dict):
    """Исполнить делегацию через mock-провайдер (MVP, без сети). Результат
    провайдера валидируется схемой; команды из результата не исполняются."""
    from server import external_agents
    if not external_agents.enabled():
        raise HTTPException(404, "внешние AI-команды выключены")
    try:
        entry = external_agents.execute_delegation(
            delegation_id, actor=str((payload or {}).get("by") or "agent"))
        return dict(delegation=entry)
    except LookupError as e:
        raise HTTPException(404, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


# --- Проактивный радар событий (промпт 03/30, T1502) --------------------------

@app.get("/api/radar/signals")
def radar_signals_get(status: str = "", severity: str = "", source: str = "",
                      include_hidden: bool = False, limit: int = 100,
                      offset: int = 0, include_dismissed: bool = False):
    """Сигналы радара с фильтрацией по статусу/важности/источнику и
    пагинацией. Истёкший snooze возвращается в open автоматически.
    include_hidden — показать также скрытые (dismissed/активный snooze);
    прежний include_dismissed принят для совместимости (ревью T1932 R003а)."""
    from server import radar
    try:
        return radar.list_signals(
            status=status, severity=severity, source=source,
            include_hidden=include_hidden or include_dismissed,
            limit=max(1, min(500, limit)), offset=max(0, offset))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/radar/ingest")
def radar_ingest(payload: dict, request: Request):
    """Идемпотентный приём события: {"source", "event_type",
    "source_event_id"?, "subject_ref"?, "severity"?, "evidence"?,
    "observed_at"?, "permission_scope"?}. Тот же (source, event_id) или
    fingerprint не создаёт вторую карточку; шторм группируется.
    permission_scope="external" разрешён только владельцу (не-агентный
    loopback, ADR-0002): атрибуция X-Assistant-Agent права не даёт —
    ревью T1932 R001."""
    from server import radar
    try:
        sig = radar.ingest(
            str(payload.get("source") or ""), str(payload.get("event_type") or ""),
            source_event_id=str(payload.get("source_event_id") or ""),
            subject_ref=str(payload.get("subject_ref") or ""),
            severity=str(payload.get("severity") or "informational"),
            evidence=payload.get("evidence"),
            observed_at=str(payload.get("observed_at") or ""),
            permission_scope=str(payload.get("permission_scope") or "read"),
            confidence=float(payload.get("confidence") or 0.6),
            category=str(payload.get("category") or ""),
            actor=str(payload.get("actor") or "owner"),
            allow_external=not (request.headers.get("x-assistant-agent")
                                or "").strip())
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    if sig.get("severity") == "urgent":
        _post_event(loop, dict(type="radar:signal", signal=sig))
    return sig


@app.post("/api/radar/metrics")
def radar_metric(payload: dict):
    """Точка метрики аномалий: {"source", "name", "value", "ts"?}.
    Аномалия против измеримого baseline (mean + z*std окна) — карточка
    needs_investigation."""
    from server import radar
    try:
        return radar.record_metric(
            str(payload.get("source") or ""), str(payload.get("name") or ""),
            float(payload.get("value")), ts=str(payload.get("ts") or ""))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/radar/detect")
def radar_detect(payload: dict = None):
    """Прогон детекторов (идемпотентный): overdue_wait, status_change.
    Возвращает id созданных сигналов."""
    from server import radar
    return radar.run_detectors(by=str((payload or {}).get("by") or "system"))

@app.post("/api/radar/backfill")
def radar_backfill(payload: dict, request: Request):
    """Повторный приём пропущенного окна (п.4 постановки): события за окно
    после простоя источника подаются повторно; дедуп делает прогон
    идемпотентным. Внешний источник разрешён только владельцу (не-агентный
    loopback, ADR-0002) — ревью T1932 R001."""
    from server import radar
    try:
        return radar.backfill(
            str(payload.get("source") or ""), payload.get("events") or [],
            actor=str(payload.get("by") or "owner"),
            allow_external=not (request.headers.get("x-assistant-agent")
                                or "").strip())
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/radar/correlate")
def radar_correlate(payload: dict):
    """Ответ из рабочего чата: {"task_id", "text", "source"?}. Связывает
    событие с задачей в waits_owner, пишет в лог дела и закрывает сигнал
    overdue_wait."""
    from server import radar
    try:
        out = radar.correlate_reply(
            str(payload.get("task_id") or ""), str(payload.get("text") or ""),
            source=str(payload.get("source") or "chatzone"),
            by=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except PermissionError as e:
        raise HTTPException(403, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated",
                           task=store.read_task(str(payload.get("task_id")))))
    return out


@app.post("/api/radar/signals/{signal_id}/dismiss")
def radar_signal_dismiss(signal_id: str, payload: dict = None):
    """Ложная тревога: {"reason"?, "by"?}. Тот же контент не создаёт новую
    карточку, пока сигнал не изменится (fingerprint)."""
    from server import radar
    try:
        return radar.dismiss(
            signal_id, by=str((payload or {}).get("by") or "owner"),
            reason=str((payload or {}).get("reason") or ""))
    except KeyError:
        raise HTTPException(404, "signal not found")


@app.post("/api/radar/signals/{signal_id}/snooze")
def radar_signal_snooze(signal_id: str, payload: dict):
    """Отложить сигнал: {"minutes", "reason"?, "by"?}. После snooze_until
    сигнал снова виден."""
    from server import radar
    try:
        return radar.snooze(
            signal_id, int(payload.get("minutes") or 0),
            by=str(payload.get("by") or "owner"),
            reason=str(payload.get("reason") or ""))
    except KeyError:
        raise HTTPException(404, "signal not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/radar/signals/{signal_id}/create-task")
def radar_signal_create_task(signal_id: str, payload: dict = None):
    """Сигнал → задача ассистента: {"task_text"?, "by"?}. Повторный вызов
    по тому же сигналу — 409 (одно событие — одна задача)."""
    from server import radar
    try:
        return radar.create_task_from_signal(
            signal_id, by=str((payload or {}).get("by") or "owner"),
            task_text=str((payload or {}).get("task_text") or ""))
    except KeyError:
        raise HTTPException(404, "signal not found")
    except FileExistsError as e:
        raise HTTPException(409, "задача уже создана: %s" % (e,))
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/radar/detectors/status")
def radar_detectors_status():
    """Статус детекторов и здоровья источников (без секретов): пороги,
    cooldown, включённость; degraded у источников старше окна свежести."""
    from server import radar
    return radar.detectors_status()


@app.post("/api/radar/detectors")
def radar_detectors_update(payload: dict):
    """Правка чувствительности детектора: {"source", "scope", "threshold"?,
    "cooldown_s"?, "enabled"?, "by"?} — управление шумом из UI."""
    from server import radar
    try:
        return {"detectors": radar.update_detector(
            str(payload.get("source") or ""), str(payload.get("scope") or ""),
            threshold=payload.get("threshold"),
            cooldown_s=payload.get("cooldown_s"),
            enabled=payload.get("enabled"))}
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/tasks/{task_id}/review")
def task_review_request(task_id: str, payload: dict):
    """Independent Reviewer: запросить независимое ревью результата другим
    агентом: {"reviewer"?, "by"?}. reviewer не может совпадать с автором
    результата; результат ревью записывается назначенным reviewer через
    /api/tasks/<id>/quality/<check_id>/result."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    try:
        out = results_engine.request_independent_review(
            task_id, reviewer=str(payload.get("reviewer") or ""),
            by=str(payload.get("by") or "owner"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return out


@app.post("/api/tasks/{task_id}/rework")
def task_rework_request(task_id: str, payload: dict):
    """Rework Controller: адресный возврат на исправление по находкам
    структурированного результата: {"finding_ids": ["F001"], "comment"?,
    "by"?}. Без повторного выполнения всей задачи; для этапа workflow —
    штатный rework-цикл качества."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    try:
        out = results_engine.request_rework(
            task_id, payload.get("finding_ids") or [],
            comment=str(payload.get("comment") or ""),
            by=str(payload.get("by") or "reviewer"),
            expected_version=payload.get("expected_version"),
            expected_attempt_id=payload.get("expected_attempt_id"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except results_engine.ResultVersionConflict as e:
        raise HTTPException(409, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return out

@app.post("/api/tasks/{task_id}/review-findings")
def task_review_findings(task_id: str, payload: dict):
    """assistant-004: замечания независимого ревью добавляются в
    структурированный результат отдельными находками (тело — объект с
    ключом findings; элемент: title обязателен, severity/details
    опциональны). Затем адресный rework делается по finding_id через
    POST /api/tasks/<id>/rework — конкретное замечание исправляется без
    повторного исследования всей задачи."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    from server import results as results_engine
    try:
        res = results_engine.add_review_findings(
            task_id, payload.get("findings") or [],
            by=str(payload.get("by") or "reviewer"),
            expected_version=payload.get("expected_version"),
            expected_attempt_id=payload.get("expected_attempt_id"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except results_engine.ResultVersionConflict as e:
        raise HTTPException(409, str(e))
    except ValueError as e:
        raise HTTPException(400, str(e))
    loop = _event_loop()
    _post_event(loop, dict(type="task:updated", task=store.read_task(task_id)))
    return dict(task_id=task_id, result=res)


@app.post("/api/tasks/{task_id}/stages")
def task_stages_create(task_id: str, payload: dict):
    """Создать подзадачи-этапы по структуре: stages: [{name, text, deps, join,
    runner, needs}]. Родитель должен быть без подзадач. Существующие механизмы
    (очередь, аренды, агрегация) переиспользуются как есть."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    specs = payload.get("stages") or []
    if not isinstance(specs, list):
        raise HTTPException(400, "stages must be a list")
    try:
        ids = workflow.create_stages(task_id, specs)
    except KeyError:
        raise HTTPException(404, "task not found")
    except ValueError as e:
        raise HTTPException(400, str(e))
    # T508: план родителя перестраивается по факту флоу — иначе после
    # перезапуска/перепланирования в плане остаются только старые пункты,
    # и по плану не видно, какие этапы реально созданы
    try:
        store.set_plan(task_id, flow._plan_items(
            "Флоу этапов: %d шт. (перечислены ниже)" % len(ids), specs, ids))
    except (KeyError, ValueError, OSError):
        pass
    t = store.read_task(task_id)
    _post_event(_event_loop(), {"type": "task:status", "task_id": task_id,
                                "status": t.get("status", "open")})
    return {"ok": True, "task_id": task_id, "stage_ids": ids}


@app.get("/api/tasks/{task_id}")
def get_task(task_id: str, response: Response,
             if_none_match: str | None = Header(default=None),
             notes_limit: int | None = None):
    """Карточка задачи целиком (с notes/history). ETag по updated: панель
    задачи опрашивает карточку каждые 10 с — без изменений приходит 304
    без тела, и большая задача (T376, >1 МБ) не парсится заново (T442).

    notes_limit (T657) — серверная пагинация чата: возвращаются только
    ПОСЛЕДНИЕ N заметок + notes_offset (индекс первой в полном списке) и
    notes_total. Старые сообщения панель добирает через
    GET /api/tasks/{id}/notes. В оконном ответе text/body содержат постановку
    без служебных секций уточнений. Без параметра — полная карточка как раньше
    (совместимость: классические клиенты и agent-loop.sh)."""
    t = _task_card(task_id, file_version=True)
    file_version = t.pop("_file_version", "")
    notes = t.get("notes") or []
    notes_offset = 0
    windowed = notes_limit is not None and notes_limit >= 0
    if windowed:
        notes_offset = max(0, len(notes) - notes_limit)
    representation = (task_id, file_version, t.get("verification"), notes_offset,
                      "statement-v4" if windowed else "full")
    fp = hashlib.sha256(json.dumps(representation).encode()).hexdigest()[:32]
    etag = f'W/"task-{fp}"'
    response.headers["ETag"] = etag
    if if_none_match == etag:
        return Response(status_code=304, headers={"ETag": etag})
    if windowed:
        t = dict(t)
        t["notes"] = notes[notes_offset:]
        t["pending_clarify"] = _pending_clarify_view(t, notes)
        # _user_text retains notes for solver compatibility. The UI explicitly
        # requests a notes window and must not receive the same history again
        # through its text/body fields.
        text = t.get("text")
        body = t.get("body")
        if isinstance(text, str):
            t["text"] = store.task_statement_view(text)
        if isinstance(body, str):
            t["body"] = t["text"] if body == text else store.task_statement_view(body)
    t["notes_offset"] = notes_offset
    t["notes_total"] = len(notes)
    return t


@app.get("/api/tasks/{task_id}/notes")
def get_task_notes(task_id: str, before: int = 0, limit: int = 50):
    """Чанк уточнений для подгрузки старых сообщений чата (T657).

    Возвращает заметки с индексами [max(0, before-limit), before) полного
    списка — то есть до limit штук, заканчивающихся на позиции before
    (самой ранней уже загруженной). Ответ: notes, offset (индекс первой),
    total, has_more (есть ли ещё более старые)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    notes = t.get("notes") or []
    limit = max(1, min(limit, 200))
    before = max(0, min(before, len(notes)))
    start = max(0, before - limit)
    return dict(ok=True, task_id=task_id,
                notes=notes[start:before],
                offset=start, total=len(notes),
                has_more=start > 0)


@app.get("/api/tasks/{task_id}/report")
def get_task_report(task_id: str):
    """Полный текст итогового отчёта задачи (T981, 14.11): в Telegram-боте
    чат задачи недоступен и внутренние ссылки не открываются — владелец
    читает решение прямо в боте. Источник: state/runtime/<id>-report.md,
    который вёл автор через все итерации ревью (review._report_text);
    фолбэк — result задачи."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    return dict(ok=True, task_id=task_id, text=review._report_text(task_id))


@app.get("/api/tasks/{task_id}/notes-count")
def get_task_notes_count(task_id: str):
    """Лёгкий счётчик уточнений для цикла агента (T502). Полная карточка
    большой задачи — мегабайты, а agent-loop.sh опрашивает уточнения каждые
    5 с во время решения. Считаем тем же парсером, что и сервер
    (store._parse_notes): заметки агентов помечены маркером и уточнениями
    владельца не считаются (инцидент 06.11: решённая done задача
    возвращалась циклом в очередь по ложному «необработанные уточнения» и
    подхватывалась другим агентом — T501, T470, T482, T496, T498, T499)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    notes = t.get("notes") or []
    updates = note_kind.owner_updates(t)
    return {"ok": True, "notes": len(notes), "owner_notes": len(updates),
            "owner_updates_version": note_kind.updates_version(updates), "status": t.get("status"),
            "last_is_agent": bool(notes) and "[агент]" in str(notes[-1])[:40]}


@app.patch("/api/tasks/{task_id}")
def patch_task(task_id: str, payload: dict):
    allowed = {"status", "importance", "urgency", "tags",
               "context_links", "attachments", "owner", "result",
               "needs", "runner", "email_result", "intent",
               "duration_min", "until", "update_interval_min",
               "parent", "title"}
    skill_allowed = {"enabled", "run_mode", "schedule_text", "duration_min"}
    fields = {k: v for k, v in payload.items() if k in allowed or k in skill_allowed}
    # intent-карточка цели (assistant-001, 12.11): одно опциональное
    # поле-словарь, для старых задач отсутствует. Не-словарь — 400;
    # неизвестные ключи отбрасываем, intent=None снимает карточку.
    if "intent" in fields:
        it = fields["intent"]
        if it is not None and not isinstance(it, dict):
            raise HTTPException(400, "intent должен быть словарём")
        if isinstance(it, dict):
            fields["intent"] = {k: it[k] for k in store.INTENT_KEYS if k in it}
            # капа списков (T3469): intent — компактная карточка, а не архив;
            # без капы карточка растёт неограниченно (T3174: intent = 2 МБ)
            for key in ("requirements", "constraints", "changes"):
                if isinstance(fields["intent"].get(key), list):
                    fields["intent"][key] = note_kind._cap_intent_strings(
                        fields["intent"][key])
    # T789: parent — не сырая правка поля, а структурная связка
    # (_link_subtask/_unlink_subtask: children родителя, trace_id, логи);
    # null/"" снимает связь. parent-only PATCH тоже валиден.
    parent_patch = fields.pop("parent", None)
    has_parent_patch = "parent" in payload
    if not fields and not has_parent_patch:
        raise HTTPException(400, "нет допустимых полей")
    old = store.read_task(task_id)
    if not old:
        raise HTTPException(404, "task not found")
    try:
        t = store.update_task(task_id, **fields)
    except store.RevisionConflict as e:
        # 409: задачу изменили после чтения клиентом — правка не применена,
        # клиенту нужно перечитать задачу и повторить поверх свежей ревизии
        raise HTTPException(409, str(e))
    if has_parent_patch:
        if parent_patch:
            t = _link_subtask(task_id, str(parent_patch), actor="owner")
        else:
            t = _unlink_subtask(task_id, actor="owner")
    # правка параметров навыка (вкл/выкл, режим, расписание) — пересчитываем
    # расписание и статус по правилам create_task (T015)
    if any(k in skill_allowed for k in fields):
        t = store.recalc_skill(task_id)
    # T622 (P1 из T558): владелец закрыл родителя (done/blocked/dropped) —
    # открытые подзадачи закрываются каскадом
    if fields.get("status") in ("done", "blocked", "dropped"):
        try:
            plan.superseed_children(
                task_id, actor="owner",
                reason="родитель закрыт владельцем (%s)" % fields["status"])
        except (KeyError, OSError, ValueError):
            pass
    # Смена статуса PATCH-ом (напр. reopen done-задачи) не должна быть
    # молчаливой: без записи в историю/лог повторный claim выглядел
    # беспричинным (T639: done 21:34:28 → PATCH open 21:34:42 → claim
    # 21:34:47, в истории reopen не виден вовсе).
    if "status" in fields and t.get("status") != old.get("status"):
        queue_service.append_history(
            task_id, from_status=old.get("status"),
            to_status=t.get("status"), actor="owner",
            reason="правка владельца через PATCH")
        store.append_log(task_id, "✎ Статус изменён правкой владельца: "
                                  f"{old.get('status')} → {t.get('status')}")
    # Закрытый PATCH-ом ребёнок разблокирует родителя, застрявшего в blocked.
    # Открытому родителю агрегация не нужна — его перевыдаёт очередь.
    if t.get("parent") and (store.read_task(t["parent"]) or {}).get("status") == "blocked":
        try:
            plan.maybe_aggregate_parent(task_id)
        except (KeyError, OSError, ValueError) as error:
            store.append_log(task_id, "Сводка родителя не обновилась: " + str(error))
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status")})
    return t


async def _run_task(task_id: str) -> None:
    loop = _event_loop()
    # UI сразу должен увидеть «Решается» и кнопку «Остановить»
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": "in_progress"})

    def on_line(line: str) -> None:
        _post_event(loop, {"type": "agent:step", "task_id": task_id, "line": line})

    try:
        res = await asyncio.to_thread(agent.run_agent, task_id, on_line=on_line)
        ok, status, error = res.get("ok"), res.get("status"), res.get("error")
    except Exception as e:
        # фоновый сбой не должен оставлять задачу в in_progress навсегда
        store.append_log(task_id, f"✖ Внутренняя ошибка: {e}")
        store.update_task(task_id, status="blocked", result=f"Внутренняя ошибка: {e}")
        ok, status, error = False, None, str(e)
    t = store.read_task(task_id) or {}
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status", "open")})
    _post_event(loop, {"type": "agent:done", "task_id": task_id,
                       "ok": ok, "status": status, "error": error})
    # если это подзадача — пробуем собрать результат в родителя
    plan.maybe_aggregate_parent(task_id)


@app.post("/api/tasks/{task_id}/run")
async def run_task(task_id: str):
    task = store.read_task(task_id)
    if not task:
        raise HTTPException(404, "task not found")
    if plan.is_parent(task_id):
        raise HTTPException(409, "задача разбита на подзадачи — собирается "
                                 "автоматически; решаются подзадачи")
    selected_runner = str(task.get("runner") or "").strip().lower()
    if selected_runner in {"any", "claude", "codex", "opencode"}:
        if task.get("status") == "in_progress":
            raise HTTPException(409, "задача уже решается")
        # Назначение из списка относится к локальным агентам очереди. Не
        # передаём такую задачу встроенному движку/headless Claude: иначе
        # кнопка «Решать» могла обойти выбранного исполнителя.
        store.append_log(task_id, f"▶ Задача передана очереди локальных агентов "
                                  f"(допуск: {selected_runner})")
        # «Решить» — немедленный запуск (T453): снимаем паузу после
        # остановки и сразу поднимаем свободный слот подходящего агента,
        # не дожидаясь тика супервизора/autoscale.
        store.update_task(task_id, next_claim_after=None)
        await asyncio.to_thread(orchestrator.ensure_runner_capacity, task)
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task_id,
                           "status": task.get("status", "open")})
        return {"ok": True, "task_id": task_id, "executor": "agents",
                "runner": selected_runner}
    if config.EXECUTOR in ("engine", "autopilot"):
        if not config.llm_roles("exec"):
            # исполнители движка не выбраны — «Решать» передаёт задачу ИИ-агенту
            store.append_log(task_id, "▶ Исполнитель движка не задан — задачу "
                                      "решает ИИ-агент (интерактивный)")
            store.update_task(task_id, next_claim_after=None)
            await asyncio.to_thread(orchestrator.ensure_runner_capacity, task)
            loop = _event_loop()
            _post_event(loop, {"type": "task:status", "task_id": task_id,
                               "status": "open"})
            return {"ok": True, "task_id": task_id, "executor": "interactive"}
        if not task.get("parent"):
            # движок не берёт задачи из очереди: модели — только для
            # распараллеливания больших задач (подзадачи). Обычную задачу
            # решает локальный агент (claude code / codex / opencode).
            store.append_log(task_id, "▶ Задачу из очереди решает локальный "
                                      "агент (claude/opencode/codex); движок — "
                                      "только подзадачи больших задач")
            store.update_task(task_id, next_claim_after=None)
            await asyncio.to_thread(orchestrator.ensure_runner_capacity, task)
            loop = _event_loop()
            _post_event(loop, {"type": "task:status", "task_id": task_id,
                               "status": "open"})
            return {"ok": True, "task_id": task_id, "executor": "agents"}
        if runner.active(task_id):
            raise HTTPException(409, "уже выполняется")
        loop = _event_loop()

        def on_line(line: str) -> None:
            _post_event(loop, {"type": "agent:step", "task_id": task_id, "line": line})

        def on_done(res: dict) -> None:
            plan.maybe_aggregate_parent(task_id)
            t = store.read_task(task_id)
            _post_event(loop, {"type": "task:status", "task_id": task_id,
                               "status": (t or {}).get("status", "open")})
            _post_event(loop, {"type": "agent:done", "task_id": task_id,
                               "ok": bool(res.get("ok")), "error": res.get("error")})

        res = await asyncio.to_thread(runner.start, task_id,
                                      on_line=on_line, on_done=on_done)
        if not res.get("ok"):
            error = res.get("error")
            if error == "max_concurrent":
                detail = "движок занят другой задачей"
            elif error == "claimed_by_other":
                detail = "задачу уже взял другой агент (lease)"
            elif error == "too_many_attempts":
                detail = res.get("output") or "слишком много неудачных попыток"
            else:
                detail = "уже выполняется"
            raise HTTPException(409, detail)
        _post_event(loop, {"type": "task:status", "task_id": task_id,
                           "status": "in_progress"})
        return {"ok": True, "task_id": task_id, "executor": "engine"}
    if config.EXECUTOR == "interactive":
        # o3-окружение: headless `claude -p` не работает, кнопку «Решать»
        # исполняет живой o3-агент (текущая сессия) по AGENTS.md. Не спавним
        # подпроцесс: только помечаем в логе, статус остаётся open, чтобы
        # агент сам взял задачу из state/tasks.
        store.append_log(task_id, "▶ Решение передано интерактивному o3-агенту"
                                  " (текущая сессия): агент возьмёт задачу и напишет результат")
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task_id,
                           "status": "open"})
        return {"ok": True, "task_id": task_id, "executor": "interactive"}
    if agent.agent_running(task_id):
        raise HTTPException(409, "уже выполняется")
    _spawn_bg(_run_task(task_id))
    return {"ok": True, "task_id": task_id}


@app.post("/api/tasks/{task_id}/confirm")
def confirm_task(task_id: str, payload: dict | None = None,
                 request: Request = None):
    """T618 (мера 4): подтверждение беты владельцем. Родитель с бета-гейтом
    после сведения этапов имеет статус beta (не done); подтверждение
    закрывает его — POST /api/tasks/<id>/confirm {comment?}. Замечания
    вместо подтверждения — обычным уточнением в чат (задача вернётся в
    работу через clarification-подзадачу, после доработки снова beta).
    assistant-007: только владелец (агент не подтверждает сам себя)."""
    if request is not None:
        security_mod.require_owner_decision(request, "task.confirm")
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    if t.get("status") != "beta":
        raise HTTPException(409, "задача не в статусе beta (сейчас: %s)"
                            % t.get("status"))
    comment = str((payload or {}).get("comment") or "").strip()
    t = store.update_task(task_id, status="done")
    queue_service.append_history(task_id, from_status="beta",
                                 to_status="done", actor="owner",
                                 reason="beta confirmed"
                                        + (": " + comment if comment else ""))
    store.append_log(task_id, "✅ Бета подтверждена владельцем — задача "
                              "закрыта" + (": " + comment if comment else ""))
    _post_event(_event_loop(), {"type": "task:status", "task_id": task_id,
                                "status": "done"})
    return t


# --- Гранты владельца (assistant-007, T742) ----------------------------------
# Подтверждение владельца отделено от заявления агента: destructive/публикации
# MCP требуют заранее данного разрешения; confirm=true из аргументов
# инструмента согласием не является. Журнал — server/policy.py (единый
# Policy Engine), append-only JSONL в state/meta/owner-grants.jsonl.

_GRANT_OPS = (policy.GRANT_OP_DESTRUCTIVE, policy.GRANT_OP_PUBLISH)


@app.get("/api/policy/grants")
def grants_list_endpoint(status: str = ""):
    """Список грантов с актуальным статусом (read — всем локальным)."""
    out = policy.grants_list()
    if status:
        out = [g for g in out if g.get("status") == status]
    return {"grants": out}


@app.post("/api/policy/grants/request")
def grant_request_endpoint(payload: dict, request: Request):
    """Заявка на разрешение (агент с живой арендой). Решение принимает
    только владелец: POST /api/policy/grants/<id>/decision {"decision":
    "grant"|"deny", "ttl_s"?}. Заявка видна в Диагностике (UI) и в WS
    событии grant:updated."""
    ctx = policy.context_for(
        request, agent=str(payload.get("agent") or ""),
        task_id=str(payload.get("task") or ""))
    op = str(payload.get("op") or "")
    if op not in _GRANT_OPS:
        raise HTTPException(400, "op: " + "|".join(_GRANT_OPS))
    row = policy.request_grant(
        op=op, task_id=ctx.task_id or str(payload.get("task") or ""),
        agent=ctx.agent or str(payload.get("agent") or ""),
        server=str(payload.get("server") or ""),
        tool=str(payload.get("tool") or ""),
        target=str(payload.get("target") or ""),
        text=str(payload.get("text") or ""),
        summary=str(payload.get("summary") or ""),
        reason=str(payload.get("reason") or ""),
        ttl_s=payload.get("ttl_s"))
    _post_event(_event_loop(), {"type": "grant:updated", "grant": dict(row)})
    return row


@app.post("/api/policy/grants/{grant_id}/decision")
def grant_decision_endpoint(grant_id: str, payload: dict, request: Request):
    """Решение владельца по заявке: {"decision": "grant"|"deny",
    "ttl_s"?, "comment"?}. Агент не может обработать свою заявку."""
    security_mod.require_owner_decision(request, "grant.decision")
    try:
        g = policy.decide_grant(grant_id, str(payload.get("decision") or ""),
                                comment=str(payload.get("comment") or ""),
                                ttl_s=payload.get("ttl_s"))
    except KeyError:
        raise HTTPException(404, "заявка не найдена")
    except ValueError as e:
        raise HTTPException(400, str(e))
    _post_event(_event_loop(), {"type": "grant:updated", "grant": dict(g)})
    return g


@app.post("/api/policy/grants/{grant_id}/revoke")
def grant_revoke_endpoint(grant_id: str, payload: dict, request: Request):
    """Отзыв разрешения владельцем: ещё не выполненные действия блокируются
    (грант проверяется перед каждым вызовом)."""
    security_mod.require_owner_decision(request, "grant.revoke")
    try:
        g = policy.revoke_grant(grant_id,
                                comment=str((payload or {}).get("comment") or ""))
    except KeyError:
        raise HTTPException(404, "грант не найден")
    _post_event(_event_loop(), {"type": "grant:updated", "grant": dict(g)})
    return g


_NOTE_ACTS = ("clarify", "scope", "decision")


def _plan_progress(plan):
    """Счётчик (выполнено, всего) по дереву пунктов плана."""
    total = done = 0
    stack = list(plan or [])
    while stack:
        n = stack.pop()
        if not isinstance(n, dict):
            continue
        total += 1
        if n.get("done"):
            done += 1
        stack.extend(n.get("children") or [])
    return done, total


def _post_status_note(task_id: str, t: dict) -> None:
    """assistant-002: вопрос о статусе — краткий ответ из фактов выполнения
    (статус, исполнитель, план, попытки) заметкой агента. Заметка с маркером
    [агент] не возобновляет задачу и уточнением владельца не считается —
    решатель из-за вопроса «что там?» не перезапускается, полезная работа
    не обнуляется (приёмка T744)."""
    done, total = _plan_progress(t.get("plan"))
    st = str(t.get("status") or "?")
    parts = ["Статус: " + st]
    if st == "in_progress" and t.get("assignee"):
        parts.append("решает " + str(t["assignee"]))
    if total:
        parts.append("план: %d/%d" % (done, total))
    if t.get("attempts"):
        parts.append("попыток: %s" % t["attempts"])
    store.append_note(task_id, "[агент] 📊 " + ", ".join(parts))


@app.post("/api/tasks/{task_id}/note")
def note_task(task_id: str, payload: dict):
    # Канонический порядок локов leases._LOCK -> store._WRITE_LOCK (как в
    # claim/heartbeat/commit_release): внутри _append_task_note на
    # resume/cancel зовётся leases.force_release (T2870) — при обратном
    # порядке это ABBA-дедлок с heartbeat (T3241, 04.12).
    with leases._LOCK, store._WRITE_LOCK:
        t = _append_task_note(task_id, payload)
    # T1520: фенсы ```result-blocks в заметке — регистрация интерактивных
    # блоков как серверной истины; ошибки валидации не ломают заметку
    try:
        from server import result_blocks
        result_blocks.register_from_note(task_id, str(payload.get("text") or ""),
                                         actor=str(payload.get("actor") or "owner"))
    except Exception:
        pass
    _post_event(_event_loop(), {"type": "task:status", "task_id": task_id,
                               "status": t.get("status")})
    return _brief_card(t)


def _append_task_note(task_id: str, payload: dict):
    """Уточнение/комментарий к задаче. Дописывается в тело задачи (движок и
    агент увидят его при решении). resume=true — вернуть задачу в работу, если
    она была решена/заблокирована (статус -> open).
    kind — тип сообщения владельца (assistant-002): статус/уточнение/
    объём/решение/отмена/обсуждение; без kind — консервативный
    авто-детект (см. server/note_kind.py).

    actor="agent" — заметка самого агента (публикация отчёта в чат задачи,
    правило T020). Заметки агентов НЕ возобновляют задачу и не считаются
    уточнением владельца (инцидент 25.10: отчёт агента, отправленный после
    release done, реоупенил решённую задачу — она уходила в бесконечную
    карусель claim/release; та же заметка детектилась циклом как «новое
    уточнение» и перезапускала решателя, раздувая файл задачи до 100+ КБ).
    """
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(400, "текст уточнения пуст")
    original = store.read_task(task_id)
    if not original:
        raise HTTPException(404, "task not found")
    attachments = [str(a) for a in (payload.get("attachments") or [])]
    registry_tag = str(payload.get("registry_tag") or "") or None
    actor = str(payload.get("actor") or "owner").strip() or "owner"
    is_agent_note = actor == "agent"
    # assistant-002 (13.11): тип сообщения владельца. Явный kind из UI
    # приоритетнее авто-детекта; без kind — консервативный авто-детект
    # (только статус и отмена), неопознанное — уточнение (прежнее поведение).
    kind = str(payload.get("kind") or "").strip() or None
    if is_agent_note:
        kind = "clarify"
    if kind and kind not in note_kind.KINDS:
        raise HTTPException(400, "kind: " + "|".join(note_kind.KINDS))
    if not kind:
        kind = note_kind.detect_kind(text) or "clarify"
    owner_text = text
    explicit_intent = None
    if "intent" in payload and not is_agent_note:
        if kind not in _NOTE_ACTS:
            raise HTTPException(400, "изменение intent требует уточнения или решения")
        try:
            explicit_intent = note_kind.validate_intent(payload["intent"])
        except ValueError as e:
            raise HTTPException(400, str(e))
    text = note_kind.tagged(text, kind)
    if is_agent_note:
        # маркер нужен и в файле: цикл агента по нему отличает сообщения
        # агента от уточнений владельца (notes_count), UI — видит автора
        text = "[агент] " + text
    question_root = None
    if is_agent_note and store.CLARIFY_FENCE in text and clarify.pending_text([text]):
        question_root = plan.owner_question_root(original)
        if question_root and question_root != task_id:
            raise HTTPException(409, {
                "code": "owner_question_in_root", "task_id": question_root,
                "message": "Опубликуйте форму в главной задаче.",
            })
    t = store.append_note(task_id, text, attachments=attachments,
                          registry_tag=registry_tag)
    # Обучение на действиях владельца (P1-04, T1513): уточнение с
    # предпочтением («для этой команды отвечай кратко») — источник
    # FeedbackExample и proposed-правила. Захват на сервере, безопасный:
    # ошибка извлечения не ломает заметку.
    if not is_agent_note and preferences.enabled():
        try:
            fb_cat = feedback_mod.classify_note(text)["category"]
            if fb_cat == "preference" or kind == "preference":
                preferences.capture_feedback(
                    task_id=task_id,
                    user_instruction=note_kind.content(text) or owner_text,
                    original="",
                    edited="",
                    context_scope={"tags": list(t.get("tags") or []),
                                   "task_type": str(t.get("category") or "")},
                    event_id="note:" + task_id + ":"
                             + hashlib.sha1(owner_text.encode("utf-8")).hexdigest()[:12],
                    actor="owner")
        except Exception:
            pass
    # T021: уточнение по задаче-навыку — в опыт навыка. Тогда последующие
    # запуски (новые экземпляры) уже идут с учётом замечаний владельца.
    if t.get("skill") and not is_agent_note and kind in _NOTE_ACTS:
        try:
            store.append_experience(t["skill"], task_id,
                                    "уточнение владельца: " + text[:500],
                                    kind="observation")
        except (KeyError, OSError, ValueError):
            pass
    # T442 (третий раунд): один update_task вместо двух-трёх — каждый был
    # полным перечитыванием+перезаписью файла задачи (для большой задачи —
    # мегабайты под _WRITE_LOCK). Сброс попыток и resume объединены сюда же.
    updates: dict = dict()
    if question_root == task_id and t.get("status") in ("open", "blocked") and not t.get("assignee"):
        queue_service.append_history(task_id, from_status=t.get("status"),
                                    to_status="waits_owner", actor="system",
                                    reason="в главной задаче опубликована форма")
        updates["status"] = "waits_owner"
    if not is_agent_note:
        intent = note_kind.amend_intent(t, owner_text, kind,
                                        at=store.now_iso(), explicit=explicit_intent)
        if intent is not None:
            updates["intent"] = intent
    # вмешательство владельца сбрасывает счётчик неудачных попыток: иначе
    # задача с attempts>=MAX навсегда заблокирована и её нельзя ни взять,
    # ни закрыть вручную («закрыть задачу» не срабатывал именно поэтому)
    if (not is_agent_note and kind in _NOTE_ACTS
            and (int(t.get("attempts") or 0) > 0 or t.get("agent_fail_at"))):
        updates["attempts"] = 0
        updates["agent_fail_at"] = {}
        store.append_log(task_id, "▶ Уточнение владельца: счётчик попыток сброшен")
    # Уточнение к задаче В РАБОТЕ — зеркало в живой лог: агент (и владелец в
    # UI) видит его сразу, а не после release; поручение владельца 23.10 —
    # уточнения во время решения обязаны учитываться в итоговом результате.
    # Цикл агента (agent-loop.sh) параллельно следит за ростом «## Уточнения»
    # и перезапускает решатель с полным списком доработок.
    if not is_agent_note and t.get("status") == "in_progress":
        if kind in _NOTE_ACTS:
            store.append_log(task_id,
                             f"⚠ Уточнение владельца (задача в работе): {text[:400]}")
        elif kind == "status":
            store.append_log(task_id,
                             "💬 Вопрос о статусе (ответ из фактов, решатель не перезапускается): "
                             + text[:200])
        elif kind == "cancel":
            store.append_log(task_id, "🛑 Отмена владельца: " + text[:200])
    # Уточнение владельца на решённой задаче = задача снова в работе
    # (resume теперь по умолчанию; замечание 22.10: уточнения на done
    # «полностью игнорировались»). Явный resume=false это отключает.
    # Заметки агентов задачу не трогают (см. docstring выше).
    resume = (bool(payload.get("resume", True)) and not is_agent_note
              and kind in _NOTE_ACTS)
    if resume and t.get("next_claim_after"):
        updates["next_claim_after"] = None
    if resume and t.get("status") in ("done", "blocked", "dropped",
                                      "waits_owner", "review"):
        # history тоже: без этого циклы claims выглядят разрывом (25.10:
        # «done 15:05 → claim 15:14 from in_progress» — reopen не виден)
        queue_service.append_history(task_id, from_status=t.get("status"),
                                     to_status="open", actor="owner",
                                     reason="уточнение владельца — снова в работе")
        store.append_log(task_id, "▶ Возобновлено пользователем: добавлено "
                                  "уточнение — задача снова в работе")
        updates["status"] = "open"
        # ghost-аренда (T2870): реоупен при живом каталоге аренды оставлял
        # задачу невидимой для next до истечения lease_until — снимаем
        try:
            leases.force_release(task_id)
        except Exception:
            pass
        if t.get("children") and plan.owner_question_root(t) != task_id:
            # T529: родитель из очереди не берётся (is_parent) — реоупненный
            # уточнением родитель висел open вечно: агенты его пропускают,
            # этапы workflow завершены. Уточнение оформляется подзадачей;
            # по её завершении aggregate() пересоберёт родителя.
            try:
                plan.clarification_subtask(task_id, text)
            except Exception:
                pass
    # assistant-002: вопрос о статусе — отвечаем из фактов (заметка [агент],
    # задачу не трогает); отмена — состояние остановки: статус dropped,
    # решатель остановит agent-loop.sh, увидев dropped.
    if not is_agent_note and kind == "status":
        try:
            _post_status_note(task_id, t)
        except (KeyError, OSError, ValueError):
            pass
    elif not is_agent_note and kind == "cancel" and t.get("status") not in ("done", "dropped"):
        updates["status"] = "dropped"
        queue_service.append_history(task_id, from_status=t.get("status"),
                                     to_status="dropped", actor="owner",
                                     reason="отмена владельца (kind=cancel)")
        store.append_log(task_id,
                         "🛑 Задача отменена владельцем — решатель остановлен")
        try:
            leases.force_release(task_id)
        except Exception:
            pass
    t = store.update_task(task_id, **updates)
    if not is_agent_note and kind in _NOTE_ACTS:
        try:
            t = store.append_plan_item(task_id, "Уточнение владельца: " + text[:120])
        except (KeyError, OSError, ValueError):
            pass
    return t


@app.put("/api/tasks/{task_id}/plan")
def put_plan(task_id: str, payload: dict):
    """Записывает план задачи (дерево пунктов). План пишет ИИ-агент сразу
    после взятия задачи: как он будет её выполнять. Пункты — {text, done,
    children: [...]}, вложенность любая; принимается и плоский список строк.
    По умолчанию план дорасширяется (T428): прежние пункты и их выполненность
    сохраняются; replace=true — полная замена."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    items = payload.get("plan")
    if not isinstance(items, list):
        raise HTTPException(400, "поле plan должно быть списком пунктов")
    t = store.set_plan(task_id, items,
                       replace=bool(payload.get("replace")))
    loop = _event_loop()
    _post_event(loop, {"type": "task:updated", "task": t})
    return t


@app.post("/api/tasks/{task_id}/plan/toggle")
def toggle_plan(task_id: str, payload: dict):
    """Отметить пункт плана выполненным/невыполненным (чекбокс в UI).
    path — путь индексов в дереве: [2, 0, 1] = 3-й пункт → 1-й вложенный →
    2-й глубже. done — новое состояние (по умолчанию инверсия текущего)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    path = payload.get("path")
    if (not isinstance(path, list) or not path
            or not all(isinstance(i, int) for i in path)):
        raise HTTPException(400, "path должен быть непустым списком индексов")
    # текущее состояние пункта — инверсия по умолчанию
    node = t.get("plan") or []
    try:
        cur = None
        for i in path:
            cur = node[i]
            node = cur.get("children") or []
        current_done = bool(cur.get("done")) if cur else False
    except (IndexError, KeyError, TypeError):
        raise HTTPException(404, "пункт плана не найден")
    done = payload.get("done")
    if not isinstance(done, bool):
        done = not current_done
    try:
        t = store.toggle_plan(task_id, path, done)
    except (KeyError, IndexError):
        raise HTTPException(404, "пункт плана не найден")
    loop = _event_loop()
    _post_event(loop, {"type": "task:updated", "task": t})
    return t


@app.delete("/api/tasks/{task_id}/plan")
def delete_plan(task_id: str):
    """Удалить план задачи (например, агент перестроил его с нуля)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    t = store.set_plan(task_id, [])
    loop = _event_loop()
    _post_event(loop, {"type": "task:updated", "task": t})
    return t


@app.delete("/api/tasks/{task_id}")
def delete_task(task_id: str):
    """Физическое удаление СИСТЕМНОЙ задачи (по поручению владельца 22.10:
    экземпляры системных навыков, например «контроль-очереди», после успешного
    выполнения удаляются, а не копятся в архиве). Защита от случайного сноса:
    разрешено только задачам с owner=agent или source=skill; задачи владельца
    (source web/owner=owner) удаляются через UI/вручную, а не этим эндпоинтом."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    if t.get("source") != "skill":
        raise HTTPException(409, "удалять можно только системные задачи-экземпляры навыков (source=skill); задача владельца — нет")
    try:
        res = store.delete_task(task_id)
    except FileNotFoundError:
        raise HTTPException(404, "task not found")
    try:
        search_index.remove_task(task_id)
    except Exception:
        pass
    # призрачной аренды у системных задач быть не должно, но подчищаем на всякий
    shutil.rmtree(leases._dir(task_id), ignore_errors=True)
    loop = _event_loop()
    _post_event(loop, {"type": "task:deleted", "task_id": task_id})
    return res


@app.delete("/api/tasks/{task_id}/note/{index}")
def delete_note(task_id: str, index: int):
    with store._WRITE_LOCK:
        t = _delete_task_note(task_id, index)
    _post_event(_event_loop(), {"type": "task:updated", "task": t})
    return t


def _delete_task_note(task_id: str, index: int):
    """Удаление уточнения по индексу (0-based, порядок как в GET). Чистка
    дублирующихся заметок-реестров (дежурство OMS)."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    notes = t.get("notes") or []
    if index < 0 or index >= len(notes):
        raise HTTPException(404, "note index out of range")
    previous = notes[index]
    try:
        t = store.delete_note(task_id, index)
    except IndexError:
        raise HTTPException(404, "note index out of range")
    intent = note_kind.amend_intent(t, "", "chat", at=store.now_iso(), previous=previous)
    if intent is not None:
        t = store.update_task(task_id, intent=intent)
    if not any(u["text"] == note_kind.content(previous) for u in note_kind.owner_updates(t)):
        revised_plan = note_kind.amend_plan(t.get("plan") or [], previous, "", "chat")
        if revised_plan is not None:
            t = store.set_plan(task_id, revised_plan, replace=True)
    return t


@app.patch("/api/tasks/{task_id}/note/{index}")
def edit_note(task_id: str, index: int, payload: dict):
    # Канонический порядок локов — см. note_task (T3241).
    with leases._LOCK, store._WRITE_LOCK:
        t = _edit_task_note(task_id, index, payload)
    _post_event(_event_loop(), {"type": "task:status", "task_id": task_id,
                               "status": t.get("status")})
    return t


def _edit_task_note(task_id: str, index: int, payload: dict):
    """Редактирование уточнения владельца по индексу (T961, уточнение
    14.11: «в этой задаче я писал уточнение — и там нет кнопки
    редактирования»). Текст заменяется, метка времени сохраняется (заметка
    остаётся на месте в хронологии), в конец дописывается «(изменено …)».

    Правка работает как новое уточнение владельца: сброс счётчика неудачных
    попыток, пункт в план, зеркало в живой лог для решающейся задачи, resume
    done/blocked → open («после редактирования уточнение снова в работу»).
    Заметки агентов ([агент]) и заметки-реестры ([registry:*]) не
    редактируются владельцем — это отчёты исполнителя, а не постановка
    владельца.

    Исключение (поручение владельца 03.12, T2885): агент может править СВОЮ
    заметку — PATCH с actor="agent" (галочки плана этапа в карточке :::plan
    по факту выполнения пунктов). Только замена текста с сохранением
    префикса «[агент] »; семантика уточнения владельца (intent, сброс
    попыток, пункт в план, реоупен) не применяется."""
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(400, "текст уточнения пуст")
    notes = t.get("notes") or []
    if index < 0 or index >= len(notes):
        raise HTTPException(404, "note index out of range")
    old_head = notes[index].split("\n", 1)[0]
    old_body = old_head.split(": ", 1)[-1]
    agent_edit = (old_body.startswith("[агент]")
                  and str(payload.get("actor") or "") == "agent")
    if old_body.startswith("[агент]") and not agent_edit:
        raise HTTPException(400, "заметка агента не редактируется")
    if old_body.startswith("[registry:"):
        raise HTTPException(400, "заметка-реестр не редактируется")
    if agent_edit:
        if not text.startswith("[агент]"):
            text = "[агент] " + text
        try:
            t = store.edit_note(task_id, index, text)
        except IndexError:
            raise HTTPException(404, "note index out of range")
        except ValueError as e:
            raise HTTPException(400, str(e))
        store.append_log(task_id, "✏ Заметка агента изменена ("
                         + old_head[:120] + ")")
        return t
    kind = str(payload.get("kind") or "").strip() or None
    if kind and kind not in note_kind.KINDS:
        raise HTTPException(400, "kind: " + "|".join(note_kind.KINDS))
    kind = (kind or note_kind.stored_kind(text) or note_kind.stored_kind(notes[index])
            or note_kind.detect_kind(text) or "clarify")
    owner_text = note_kind.content(text)
    explicit_intent = None
    if "intent" in payload:
        if kind not in _NOTE_ACTS:
            raise HTTPException(400, "изменение intent требует уточнения или решения")
        try:
            explicit_intent = note_kind.validate_intent(payload["intent"])
        except ValueError as e:
            raise HTTPException(400, str(e))
    text = note_kind.tagged(owner_text, kind)
    try:
        t = store.edit_note(task_id, index, text)
    except IndexError:
        raise HTTPException(404, "note index out of range")
    except ValueError as e:
        raise HTTPException(400, str(e))
    store.append_log(task_id, "✏ Уточнение владельца изменено (было: "
                     + old_head[:160] + ")")
    updates: dict = {}
    intent = note_kind.amend_intent(t, owner_text, kind, at=store.now_iso(),
                                    previous=notes[index], explicit=explicit_intent)
    if intent is not None:
        updates["intent"] = intent
    if kind in _NOTE_ACTS and (int(t.get("attempts") or 0) > 0 or t.get("agent_fail_at")):
        updates["attempts"] = 0
        updates["agent_fail_at"] = {}
    if kind in _NOTE_ACTS and t.get("status") == "in_progress":
        store.append_log(task_id,
                         "⚠ Уточнение владельца (изменено, задача в работе): "
                         + text[:400])
    elif (kind in _NOTE_ACTS and payload.get("resume", True)
          and t.get("status") in ("done", "blocked", "dropped", "review", "waits_owner")):
        queue_service.append_history(task_id, from_status=t.get("status"),
                                     to_status="open", actor="owner",
                                     reason="уточнение владельца изменено — снова в работе")
        store.append_log(task_id,
                         "▶ Возобновлено пользователем: уточнение изменено "
                         "— задача снова в работе")
        updates["status"] = "open"
        # ghost-аренда (T2870): реоупен при живом каталоге аренды оставлял
        # задачу невидимой для next до истечения lease_until — снимаем
        try:
            leases.force_release(task_id)
        except Exception:
            pass
    if kind == "status":
        try:
            _post_status_note(task_id, t)
        except (KeyError, OSError, ValueError):
            pass
    elif kind == "cancel" and t.get("status") not in ("done", "dropped"):
        updates["status"] = "dropped"
        queue_service.append_history(task_id, from_status=t.get("status"),
                                     to_status="dropped", actor="owner",
                                     reason="отмена владельца (kind=cancel)")
        store.append_log(task_id, "🛑 Задача отменена владельцем — решатель остановлен")
        try:
            leases.force_release(task_id)
        except Exception:
            pass
    if updates:
        t = store.update_task(task_id, **updates)
    previous_text = note_kind.content(notes[index])
    keep_previous = any(u["text"] == previous_text for u in note_kind.owner_updates(t))
    revised_plan = (None if keep_previous else
                    note_kind.amend_plan(t.get("plan") or [], notes[index], owner_text, kind))
    try:
        if revised_plan is not None:
            t = store.set_plan(task_id, revised_plan, replace=True)
        elif kind in _NOTE_ACTS and not (keep_previous and owner_text == previous_text):
            t = store.append_plan_item(task_id, "Уточнение владельца (изменено): " + text[:120])
        else:
            t = store.read_task(task_id) or t
    except (KeyError, OSError, ValueError):
        pass
    return t


@app.post("/api/tasks/{task_id}/stop")
async def stop_task(task_id: str, request: Request):
    from server import loom, security
    task = store.read_task(task_id)
    if not task:
        raise HTTPException(404, "task not found")
    if loom.is_formula_task(task):
        security.require_owner_decision(request, "atomloom.control")
        try:
            status = await asyncio.to_thread(loom.stop_task_run, task_id)
        except loom_api.LoomError as exc:
            raise loom_api.http_error(exc) from exc
        _post_event(_event_loop(), dict(type="task:status", task_id=task_id, status=status))
        return dict(ok=True, task_id=task_id, status=status)
    if config.EXECUTOR in ("engine", "autopilot"):
        if runner.stop(task_id):
            store.append_log(task_id, "⏹ Остановлено пользователем: движок остановлен")
            t = store.read_task(task_id) or dict()
            loop = _event_loop()
            _post_event(loop, dict(type="task:status", task_id=task_id,
                                   status=t.get("status", "open")))
            return dict(ok=True, task_id=task_id, status=t.get("status"))
        # runner не активен — задачу, возможно, решает внешний агент очереди
        # (claude/codex/opencode через agent-loop.sh). «Остановить» обязан
        # гасить и его процессы (T453): раньше сбрасывался только статус,
        # а CLI-агент продолжал решать, его heartbeat держал аренду, и
        # завершённый прогон перезаписывал результат остановки. Гасим детей
        # владельца аренды (CLI и его скрипты), сам цикл остаётся жив —
        # он увидит смерть ребёнка и отпустит задачу штатно.
        lease = leases.info(task_id) or dict()
        lease_agent = str(lease.get("agent") or "")
        lease_pid = int(lease.get("pid") or 0)
        parts = []
        if lease_agent == "fastpath" or lease_pid == os.getpid():
            raise HTTPException(409, "Исполнитель задачи изменился. Обновите карточку задачи.")
        if lease_pid > 0 and procs.pid_alive(lease_pid):
            killed = await asyncio.to_thread(procs.kill_tree, lease_pid, False)
            if killed:
                shown = ",".join(str(x) for x in killed[:5])
                more = "…" if len(killed) > 5 else ""
                parts.append("остановлены процессы решателя " + lease_agent
                             + " (pid " + shown + more + ")")
        leases.release(task_id, lease_agent,
                       run_id=str(lease.get("run_id") or ""))
        t = store.read_task(task_id) or dict()
        if t.get("status") == "in_progress":
            t = store.update_task(task_id, status="open")
        # Пауза на повторное взятие: остановленная владельцем задача не
        # должна мгновенно пере-захватываться очередью; «Решить» снимает.
        if t.get("status") == "open":
            pause_until = datetime.now(timezone.utc) + timedelta(seconds=300)
            store.update_task(task_id, next_claim_after=store.fmt_dt(pause_until))
        store.append_log(task_id, "⏹ Остановлено пользователем: "
                         + ("; ".join(parts) if parts else "исполнитель не был активен")
                         + "; задача в очереди (пауза 5 мин, «Решить» снимает)")
        t = store.read_task(task_id) or dict()
        loop = _event_loop()
        _post_event(loop, dict(type="task:status", task_id=task_id,
                               status=t.get("status", "open")))
        return dict(ok=True, task_id=task_id, status=t.get("status"))
    if config.EXECUTOR == "interactive":
        # Подпроцесса нет — «Остановить» снимает in_progress (→ open), чтобы
        # задача не висела «решающейся», и сообщает агенту (и UI) об остановке.
        store.append_log(task_id, "⏹ Остановлено пользователем: интерактивному агенту"
                                  " не нужно решать задачу")
        t = store.update_task(task_id, status="open")
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task_id,
                           "status": t.get("status", "open")})
        return {"ok": True, "task_id": task_id, "status": t.get("status")}
    stopped = agent.stop_agent(task_id)
    return {"ok": stopped, "task_id": task_id}


@app.post("/api/upload")
async def upload(files: list[UploadFile] = File(...)):
    saved = []
    for f in files:
        data = await f.read()
        rel = store.save_inbox_attachment(f.filename or "file", data)
        saved.append(rel)
    return {"files": saved}


async def _run_harvest() -> None:
    loop = _event_loop()

    def on_line(line: str) -> None:
        _post_event(loop, {"type": "agent:step", "task_id": "harvest", "line": line})

    try:
        res = await asyncio.to_thread(agent.run_harvest, on_line=on_line)
        ok, error = res.get("ok"), res.get("error")
    except Exception as e:
        # без события harvest:done UI будет «Собираю…» вечно
        ok, error = False, str(e)
        store.append_log("harvest", f"✖ Внутренняя ошибка: {e}")
    _post_event(loop, {"type": "harvest:done", "ok": ok, "error": error})


@app.post("/api/harvest")
async def harvest():
    _spawn_bg(_run_harvest())
    return {"ok": True}


@app.get("/api/knowledge")
def knowledge():
    return store.read_knowledge()


@app.get("/api/context")
def context():
    return store.read_context()


@app.get("/api/context/{file:path}")
def context_file(file: str):
    try:
        return {"content": store.read_context_file(file)}
    except ValueError:
        raise HTTPException(404, "file not found")


# --- Ревизор ненужной работы (промпт 29/30, T1515): waste findings ---

@app.get("/api/optimization/findings")
def optimization_findings(kind: str | None = None,
                          status: str | None = None, live: bool = False):
    """Список находок WasteFinding (сортировка по риску). Фильтры kind/status."""
    from server import optimization
    try:
        return optimization.list_findings(kind=kind, status=status, live=live)
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.post("/api/optimization/analyze")
def optimization_analyze():
    """Read-only прогон ревизора: реестр задач/скиллов/скриптов, upsert
    находок по key (отклонённое до revisit_if подавляется). Состояние
    задач/скиллов НЕ меняет; идемпотентен."""
    from server import optimization
    return optimization.analyze()


@app.post("/api/optimization/findings/{finding_id}/decision")
def optimization_decision(finding_id: str, payload: dict):
    """Решение владельца: {"decision": keep|merge_later|dismiss|approve,
    "reason"?, "revisit_if"?}. Автоисполнения нет — статус находки + запись
    OptimizationDecision в историю."""
    from server import optimization
    try:
        return optimization.decide(
            finding_id, str(payload.get("decision") or ""),
            actor=str(payload.get("actor") or "owner"),
            reason=str(payload.get("reason") or ""),
            revisit_if=payload.get("revisit_if"))
    except KeyError:
        raise HTTPException(404, "finding not found")
    except ValueError as e:
        raise HTTPException(400, str(e))


@app.get("/api/optimization/findings/{finding_id}/decisions")
def optimization_decisions(finding_id: str):
    """История исключений по находке (OptimizationDecision)."""
    from server import optimization
    return optimization.list_decisions(finding_id)


@app.post("/api/optimization/findings/{finding_id}/preview")
def optimization_preview(finding_id: str):
    """Dry run: affected resources + план отката. Файлы и состояние НЕ меняет."""
    from server import optimization
    try:
        return optimization.preview(finding_id)
    except KeyError:
        raise HTTPException(404, "finding not found")


# --- Автопланировщик дня (промпт 14/30, T1510) ---------------------------------

@app.get("/api/day-plan")
def day_plan_get(date: str = ""):
    """План на дату (промпт 14/30). Без date — сегодня по Europe/Moscow.
    Плана на дату может не быть — это empty state, а не ошибка."""
    from server import day_planner
    day = date or day_planner.today()
    try:
        day = day_planner._check_day(day)
    except ValueError as e:
        raise HTTPException(400, str(e))
    return dict(plan=day_planner.get_plan(day), day=day)


@app.post("/api/day-plan/generate")
def day_plan_generate(payload: dict):
    try:
        """Собрать/пересобрать план дня из активных задач: {"date"?, "reason"?,
        "by"?}. Детерминирован: повторный вызов с теми же задачами даёт тот же
        план (ревизия растёт, история сохраняется)."""
        from server import day_planner
        plan = day_planner.generate(
            str(payload.get("date") or day_planner.today()),
            actor=str(payload.get("by") or "owner"),
            reason=str(payload.get("reason") or ""))
        loop = _event_loop()
        _post_event(loop, dict(type="dayplan:changed", day=plan["day"]))
        return dict(plan=plan)


    except chief_of_staff.Conflict as exc:
        raise HTTPException(409, str(exc)) from exc
    except KeyError as exc:
        raise HTTPException(404, str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
@app.patch("/api/day-plan/{day}")
def day_plan_patch(day: str, payload: dict):
    try:
        """Правка плана с ревизией: {"revision", "availability"?, "item"?} —
        доступность целиком или одно действие над пунктом (move/skip/complete/
        reopen). Расхождение ревизии — 409."""
        from server import day_planner
        revision = payload.get("revision")
        if revision is None:
            raise HTTPException(400, "нужна ревизия плана (revision)")
        actor = str(payload.get("by") or "owner")
        if "availability" in payload:
            plan = day_planner.set_availability(day, revision,
                                                payload.get("availability"), actor)
        elif payload.get("item"):
            item = payload.get("item") or dict()
            plan = day_planner.patch_item(
                day, revision, str(item.get("item_id") or ""),
                str(item.get("action") or ""),
                start=item.get("start"), end=item.get("end"), actor=actor)
        else:
            raise HTTPException(400, "нужен availability или item")
        loop = _event_loop()
        _post_event(loop, dict(type="dayplan:changed", day=day))
        return dict(plan=plan)


    except chief_of_staff.Conflict as exc:
        raise HTTPException(409, str(exc)) from exc
    except KeyError as exc:
        raise HTTPException(404, str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
@app.post("/api/day-plan/{day}/accept")
def day_plan_accept(day: str, payload: dict):
    try:
        """Подтверждение плана владельцем. Календарь и внешние встречи не
        затрагиваются — меняется только статус плана."""
        from server import day_planner
        revision = payload.get("revision")
        if revision is None:
            raise HTTPException(400, "нужна ревизия плана (revision)")
        plan = day_planner.accept(day, revision, str(payload.get("by") or "owner"))
        loop = _event_loop()
        _post_event(loop, dict(type="dayplan:changed", day=day))
        return dict(plan=plan)


    except chief_of_staff.Conflict as exc:
        raise HTTPException(409, str(exc)) from exc
    except KeyError as exc:
        raise HTTPException(404, str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
@app.post("/api/day-plan/{day}/replan")
def day_plan_replan(day: str, payload: dict):
    try:
        """Инкрементальная перестройка: {"revision", "reason"?}. Остаются
        done/skipped/accepted, оставшиеся пересчитываются; история ревизий —
        в плане."""
        from server import day_planner
        revision = payload.get("revision")
        if revision is None:
            raise HTTPException(400, "нужна ревизия плана (revision)")
        plan = day_planner.replan(day, revision,
                                  reason=str(payload.get("reason") or ""),
                                  actor=str(payload.get("by") or "owner"))
        loop = _event_loop()
        _post_event(loop, dict(type="dayplan:changed", day=day))
        return dict(plan=plan)


    except chief_of_staff.Conflict as exc:
        raise HTTPException(409, str(exc)) from exc
    except KeyError as exc:
        raise HTTPException(404, str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
@app.websocket("/ws/tasks")
async def ws_tasks(websocket: WebSocket):
    if not _origin_ok(websocket.headers.get("origin")):
        await websocket.close(code=1008)
        return
    await websocket.accept()
    clients.add(websocket)
    try:
        await websocket.send_json({"type": "hello"})
        while True:
            msg = await websocket.receive_text()
            if msg == "ping":
                await websocket.send_text("pong")
    except WebSocketDisconnect:
        pass
    finally:
        clients.discard(websocket)


if config.WEB_DIST.exists():

    @app.middleware("http")
    async def _no_cache_index(request, call_next):
        # T030: index.html должен всегда проходить валидацию — иначе Safari
        # держит старый бандл и владелец видит предыдущую версию фронта.
        response = await call_next(request)
        if request.url.path in ("/", "/index.html"):
            response.headers["Cache-Control"] = "no-cache"
        return response

    app.mount("/", StaticFiles(directory=str(config.WEB_DIST), html=True),
              name="static")
