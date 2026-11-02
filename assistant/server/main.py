import asyncio
import mimetypes
import os
import re
import shutil
import signal
import socket
import subprocess
import time
from contextlib import asynccontextmanager
from urllib.parse import urlsplit

from fastapi import FastAPI, File, HTTPException, Request, UploadFile, WebSocket, WebSocketDisconnect
from fastapi.responses import FileResponse, JSONResponse, Response
from fastapi.staticfiles import StaticFiles

from server import (agent, agents, audit, backup, bridge, cache, config, context as context_search, leases,
                    email as email_mod, llm, notify, orchestrator, observability, plan,
                    queue_service, resources, runner, scheduler, scoring, search_index,
                    settings, store, system, learning, watch, security as security_mod)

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


_patch_uvicorn_log_ts()


def _cleanup_browser_tabs() -> None:
    """Закрыть playwright-вкладки моста (вызывается фоном после release).
    Это вкладки агентов по определению — они не переживают задачу. Safari-вкладки
    владельца не трогаем (их чистит сам solve_script, напр. trap в run-daily.sh
    навыка «дачи»; см. scripts/close-safari-tabs.sh)."""
    import subprocess
    try:
        subprocess.run(["bash", "scripts/browser-tabs-clean.sh"],
                       capture_output=True, timeout=90)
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
    if _MAIN_LOOP is None or _MAIN_LOOP.is_closed():
        return
    t = _MAIN_LOOP.create_task(coro)
    _BG_TASKS.add(t)
    t.add_done_callback(_BG_TASKS.discard)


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
        tasks = [t for t in _open_tasks_excluding_parents()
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
    for t in store.list_tasks(status="in_progress"):
        if agent.agent_running(t["id"]):
            return  # агент занят текущей задачей
    tasks = [t for t in _open_tasks_excluding_parents()
             if str(t.get("runner") or "").strip().lower() not in {
                 "any", "claude", "codex", "opencode",
             }]
    if not tasks:
        return
    _event_loop().create_task(_run_task(tasks[0]["id"]))


_OPEN_IDLE = {"since": 0.0, "alerted": 0.0}


async def _autopilot_loop() -> None:
    while True:
        try:
            await _maybe_take_next_open_task()
            # Алерт «очередь простаивает» (25.10, владелец: «задача не должна
            # простаивать»): открытая задача без аренды висит >10 минут —
            # работоспособных агентов нет (probe не проходит: квота/авторизация
            # CLI). Сообщаем владельцу не чаще раза в 30 минут, пока простои.
            try:
                open_now = queue_service.open_tasks()
                now_ts = time.time()
                if open_now:
                    if not _OPEN_IDLE["since"]:
                        _OPEN_IDLE["since"] = now_ts
                    elif (now_ts - _OPEN_IDLE["since"] > 600
                          and now_ts - _OPEN_IDLE["alerted"] > 1800):
                        _OPEN_IDLE["alerted"] = now_ts
                        ids = ", ".join(str(t.get("id")) for t in open_now[:3])
                        await notify.notify_all(
                            f"⚠️ Открытые задачи ({ids}) висят в очереди >10 мин — "
                            f"работоспособных агентов нет (probe CLI не проходит: "
                            f"квота/авторизация). Проверь агентов.",
                            subject="Очередь простаивает")
                else:
                    _OPEN_IDLE["since"] = 0.0
            except Exception:
                pass  # алерт не должен ломать автопилот
            observability.record_ok("autopilot")
        except Exception:
            observability.record_fail("autopilot", "сбой тика автопилота")
        await asyncio.sleep(config.AUTOPILOT_POLL_S)


_ORPHAN_HB_RE = re.compile(r"while true.*?/api/tasks/([\w-]+)/heartbeat")
_orphan_hb_tick = 0


def _reap_orphan_heartbeats() -> list[int]:
    """Гасит осиротевшие БЕСКОНЕЧНЫЕ heartbeat-циклы агентов — `bash -c
    'while true; do sleep 60; curl …/tasks/<id>/heartbeat; done' &`:
    агент запустил такой цикл для продления аренды и забыл убить перед
    release — цикл живёт днями и молотит 409 по решённой задаче (T307:
    утечка с 28.10, 972×409 за один 30.10; T336: 155×). Убиваем ТОЛЬКО
    процессы, чья задача сейчас БЕЗ аренды (их удары всё равно 409);
    продлеватели живых аренд и компаньонов agent-loop.sh не трогаем
    (их cmdline не содержит 'while true')."""
    try:
        out = subprocess.run(["ps", "-axo", "pid=,command="],
                             capture_output=True, text=True, timeout=10)
    except Exception:
        return []
    killed: list[int] = []
    for line in out.stdout.splitlines():
        m = _ORPHAN_HB_RE.search(line)
        if not m:
            continue
        tid = m.group(1)
        if leases.info(tid):
            continue  # аренда жива — это легальный продлеватель
        pid_s = line.strip().split(None, 1)[0]
        try:
            pid = int(pid_s)
        except ValueError:
            continue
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
            orchestrator.autoscale_tick()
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
        await asyncio.sleep(getattr(config, "SCHEDULER_POLL_S", 15))


@asynccontextmanager
async def _lifespan(_app):
    autopilot = None
    if config.AUTOPILOT_POLL_S > 0:
        autopilot = asyncio.create_task(_autopilot_loop())
    scheduler_task = asyncio.create_task(_schedule_loop())
    loop_supervisor = asyncio.create_task(_agent_loop_supervisor()) \
        if config.AGENT_LOOP_SUPERVISE_S > 0 else None
    lease_sweeper = asyncio.create_task(_lease_sweep_loop())
    backup_task = None
    if config.BACKUP_INTERVAL_S > 0:
        backup_task = asyncio.create_task(_backup_loop())
    log_rotation = asyncio.create_task(_log_rotation_loop())
    # каналы уведомлений/управления (T040): Telegram long-poll + email poller;
    # конфиг читается на каждом тике — включение в «Подключениях» без рестарта
    notify.start()
    # письма-задачи (T002 24.10): механический поллер ящиков с галочкой
    # «собирать почту» — новые письма от разрешённых отправителей становятся
    # задачами, письма с T<n> в теме — уточнениями к задачам
    email_mod.start_poller()
    if config.is_sandboxed():
        # честное предупреждение: сервер работает, но headless-агенты из него
        # не стартуют; лечится перезапуском вне песочницы (scripts/fix-net.sh)
        store.append_log("agent-loop", "⚠ сервер запущен в песочнице агента "
                         "(нет записи в $HOME): headless-цикл отключён. "
                         "Владелец:  ! bash scripts/fix-net.sh")
    # watcher: прямые правки state/* (агент интерактивный пишет в файлы сам)
    # превращаются в WS-события -> UI обновляется динамично
    loop = _event_loop()
    global _MAIN_LOOP
    _MAIN_LOOP = loop
    watcher = watch.start(lambda ev: _post_event(loop, ev))
    try:
        await asyncio.to_thread(search_index.rebuild)
        yield
    finally:
        if autopilot:
            autopilot.cancel()
        scheduler_task.cancel()
        if loop_supervisor:
            loop_supervisor.cancel()
        lease_sweeper.cancel()
        if backup_task:
            backup_task.cancel()
        log_rotation.cancel()
        notify.stop()
        watcher.join(timeout=1)


async def _backup_loop() -> None:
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
app.include_router(bridge.router)
app.include_router(email_mod.router)
app.include_router(settings.router)
app.include_router(system.router)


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


def _post_event(loop: asyncio.AbstractEventLoop | None, event: dict) -> None:
    """Рассылка события по WS-клиентам; можно вызывать из любого потока.
    loop=None (нет цикла: sync-хендлер в threadpool без lifespan, тесты) —
    уведомления в каналы всё равно уходят, WS-рассылка пропускается."""
    _with_card(event)
    try:
        # каналы уведомлений (T040): новые задачи и завершения дублируются
        # в Telegram/email, если настроены; сбои каналов не роняют API
        notify.on_task_event(event)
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


def _task_card_any(task_id: str) -> dict | None:
    """Как _task_card, но без 404: None, если задачи нет (для фоновых событий)."""
    t_task = store.read_task(task_id)
    if not t_task:
        return None
    prio, reason = scoring.compute_score(t_task)
    return {**t_task, "priority": prio, "score_reason": reason}


def _task_card(task_id: str) -> dict:
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    prio, reason = scoring.compute_score(t)
    return {**t, "priority": prio, "score_reason": reason}


# пары (task_id, agent), по которым зомби-heartbeat уже уведомлён (см.
# heartbeat_task: одно уведомление на пару, а не на каждый холостой 409)
_zombie_notified: set[tuple[str, str]] = set()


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


@app.get("/api/health")
def health():
    """Живой честный статус: не «сервер отвечает», а реально ли ассистент
    может и работает. engine_ready=false — решающие LLM выключены, решение
    задач берёт на себя ИИ-агент (интерактивный исполнитель); на связи ли он —
    показывает agent_alive/agent_last_seen (heartbeat агента)."""
    engine_mode = config.EXECUTOR in ("engine", "autopilot")
    exec_roles = config.llm_roles("exec")
    # счётчики статусов — из SQLite-индекса (group by), а НЕ два полных скана
    # каталога задач (health поллит каждый агент каждые ~60 с; фикс 23.10)
    index_stats = search_index.stats()
    by_status: dict = index_stats.get("by_status") or {}
    if not by_status:
        by_status = {}
        for t in store.list_tasks():
            by_status[t.get("status", "open")] = by_status.get(t.get("status", "open"), 0) + 1
    open_count = int(by_status.get("open", 0))
    hb = _agent_heartbeat_age()
    active_leases = leases.active()
    loops = observability.status()
    loop_hb = None
    loop_checked = 0
    for agent_name in config.AGENT_LOOP_AGENTS:
        # CLI нет — цикл не заведётся, из живости его исключаем
        if not shutil.which(_LOOP_CLI.get(agent_name, agent_name)):
            continue
        loop_checked += 1
        try:  # живость headless-цикла: файл обновляет сам цикл каждые 30 с
            age = max(0.0, time.time() - (config.RUNTIME /
                      f"agent-loop-{agent_name}.heartbeat").stat().st_mtime)
        except OSError:
            continue
        loop_hb = age if loop_hb is None else min(loop_hb, age)
    if loop_checked == 0:
        try:  # совместимость: список агентов пуст — смотрим старый opencode-файл
            loop_hb = max(0.0, time.time() -
                          (config.RUNTIME / "agent-loop-opencode.heartbeat").stat().st_mtime)
        except OSError:
            pass
    return {
        "ok": True,
        "executor": config.EXECUTOR,
        "autopilot_s": config.AUTOPILOT_POLL_S if engine_mode else 0,
        "exec_roles": len(exec_roles),
        "engine_ready": bool(exec_roles),
        "sandboxed": config.is_sandboxed(),
        "running": runner.active_count(),
        "in_progress": int(by_status.get("in_progress", 0)),
        "open_tasks": open_count,
        "agent_alive": hb is not None and hb < 600,
        "agent_last_seen": hb,
        "loop_alive": loop_hb is not None and loop_hb < 3 * max(30, config.AGENT_LOOP_SUPERVISE_S),
        "loop_last_seen": loop_hb,
        "leases": {tid: {"agent": l.get("agent"), "started": l.get("started"),
                         "lease_until": l.get("lease_until"),
                         "stale": l.get("stale")}
                   for tid, l in active_leases.items()},
        "loops": loops,
        "search_index": index_stats,
        "queue_metrics": {
            "oldest_open": index_stats.get("oldest_open"),
            "oldest_in_progress": index_stats.get("oldest_in_progress"),
            "avg_claim_latency_s": index_stats.get("avg_claim_latency_s"),
            "last_terminal": index_stats.get("last_terminal"),
        },
        "llm_metrics": llm.llm_metrics(limit=20),
        "orchestrator": orchestrator.status(open_count),
        "cache": cache.stats(),
        "learning": learning.stats(),
        "resources": resources.active(),
    }


@app.post("/api/notify")
async def api_notify(payload: dict):
    """Инфраструктурные алерты агентских циклов (auth-надзор, повторные сбои)
    владельцу: {text}. Ограничение частоты — на стороне вызывающего."""
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(422, "пустой text")
    await notify.notify_all(text[:2000])
    return {"ok": True}


@app.get("/api/tasks")
def list_tasks(status: str | None = None, tag: str | None = None,
                     q: str | None = None):
    out = []
    for t in store.list_tasks(status=status, tag=tag, q=q):
        prio, reason = scoring.compute_score(t)
        out.append({**t, "priority": prio, "score_reason": reason})
    # T049: в списке задач — обратный хронологический порядок по времени
    # последнего обновления (очередь next при этом остаётся приоритетной)
    out.sort(key=lambda t: t.get("updated", ""), reverse=True)
    return out


@app.get("/api/tasks/{task_id}/log")
def task_log(task_id: str, tail: int = 500):
    """История шагов задачи отдельным эндпоинтом: карточка задачи больше
    не тащит весь лог в каждом чтении (list_tasks(N) = N чтений логов)."""
    return {"id": task_id, "log": store.read_log(task_id, tail=max(1, min(tail, 5000)))}


@app.get("/api/tasks/search")
def search_tasks(q: str, status: str | None = None, limit: int = 50):
    def _search():
        return search_index.search(q, status=status, limit=max(1, min(limit, 200)))
    result, hit = cache.get_or_set(cache.key("tasks-search", q, status, limit), _search, ttl_s=60)
    return result


@app.get("/api/context/search")
def search_context(q: str, limit: int = 8):
    def _search():
        return context_search.search(q, limit=max(1, min(limit, 20)))
    result, hit = cache.get_or_set(cache.key("context-search", q, limit), _search, ttl_s=120)
    return result


@app.get("/api/llm/metrics")
def llm_metrics():
    return llm.llm_metrics(limit=200)


def _caps(payload_or_param) -> set[str]:
    if isinstance(payload_or_param, str):
        return {c.strip().lower() for c in payload_or_param.split(",") if c.strip()}
    if isinstance(payload_or_param, (list, tuple)):
        return {str(c).strip().lower() for c in payload_or_param if str(c).strip()}
    return set()


@app.get("/api/tasks/next")
async def next_task(agent: str, caps: str = "", lease_s: int | None = None,
                    exclude: str = "", pid: int | None = None, peek: int = 0,
                    wait_s: int = 0):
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
        while time.time() < deadline and not task:
            await asyncio.sleep(0.5)
            task = await asyncio.to_thread(
                queue_service.next_for, agent, caps_set, lease_s=lease_s,
                exclude=skip, pid=pid, peek=bool(peek))
    if task:
        if peek:
            return task   # карточка без lease — аренда не захватывалась
        card = queue_service.read_card(task["id"])
        lease = task["lease"]
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task["id"],
                           "status": "in_progress"})
        return {**card, "lease": lease}
    # Диагностика вместо немого 404: отличаем «действительно пусто» от «задачи
    # открыты, но скрыты cooldown-ом/бэкоффом/капсами» (инцидент 23.10: health
    # показывал open>0, а next отвечал «нет задач» — выглядело как ложь).
    # Плюс (жалоба владельца 24.10 «агенты не в курсе, кто чем занят»): в 404
    # всегда перечисляем, кто сейчас решает какие задачи и что заблокировано —
    # агент, опрашивающий очередь, видит полную картину и может её доложить.
    parts: list[str] = []
    busy = []
    all_t = store.list_tasks()
    for t in all_t:
        if t.get("status") == "in_progress":
            lu = t.get("lease_until") or ""
            busy.append(f"{t['id']} — {t.get('assignee') or '?'}"
                        + (f" (аренда до {lu})" if lu else ""))
    blocked_ids = [t["id"] for t in all_t if t.get("status") == "blocked"]
    if busy:
        parts.append("в работе: " + "; ".join(busy))
    if blocked_ids:
        parts.append("заблокированы (нужен комментарий владельца): "
                     + ", ".join(blocked_ids))
    hidden = len(queue_service.open_tasks())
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
    try:
        lease = await asyncio.to_thread(
            leases.claim, task_id, agent_name,
            lease_s=payload.get("lease_s"), pid=payload.get("pid"))
    except KeyError:
        raise HTTPException(404, "task not found")
    except leases.LeaseHeld as e:
        raise HTTPException(409, str(e))
    except leases.TooManyAttempts as e:
        raise HTTPException(429, str(e))
    store.append_log(task_id, f"▶ Задачу взял агент «{agent_name}» (lease до "
                              f"{lease.get('lease_until')})")
    old = store.read_task(task_id) or {}
    queue_service.append_history(task_id, from_status=old.get("status"),
                                 to_status="in_progress", actor=agent_name,
                                 reason="claim")
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": "in_progress"})
    return {"ok": True, "task_id": task_id,
            "lease": {k: lease[k] for k in ("agent", "started", "lease_until")}}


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
                                        pid=payload.get("pid"))
    except leases.LeaseHeld as e:
        # зомби-companion: сессия, решавшая задачу, умерла/отпустила её, а её
        # фоновый heartbeat-цикл жив и стучится каждые ~60 с (27.10, T256:
        # 789 холостых 409 за день; 28.10: ещё 330). Владельцу — ОДНО
        # уведомление на пару (задача, агент), чтобы спам не повторялся.
        key = (task_id, agent_name)
        if key not in _zombie_notified:
            _zombie_notified.add(key)
            if len(_zombie_notified) > 500:  # защита от роста на века
                _zombie_notified.clear()
            try:
                await notify.notify_all(
                    f"⏱ Зомби-heartbeat: {agent_name} продлевает аренду задачи "
                    f"{task_id}, но аренды нет (409). Фоновый цикл сессии-"
                    f"владельца не завершился после release — стоит его найти "
                    f"и перезапустить. ({e})")
            except Exception:
                pass
        raise HTTPException(409, str(e))
    return {"ok": True, "task_id": task_id,
            "lease": {k: lease[k] for k in ("agent", "started", "lease_until")}}


@app.post("/api/tasks/{task_id}/release")
async def release_task(task_id: str, payload: dict):
    """Отпустить задачу: {agent, status?, result?}.

    status: open (вернуть в очередь), done (решена), blocked (не решена).
    Не владелец аренды получает 409."""
    agent_name = str(payload.get("agent") or "").strip()
    if not agent_name:
        raise HTTPException(400, "agent required")
    status = payload.get("status")
    if status not in (None, "open", "done", "blocked", "dropped"):
        raise HTTPException(400, "status: open|done|blocked|dropped")
    outcome = str(payload.get("outcome") or "").strip().lower()
    if outcome not in ("", "success", "failure", "neutral"):
        raise HTTPException(400, "outcome: success|failure|neutral")
    try:
        released = await asyncio.to_thread(leases.release, task_id, agent_name)
    except KeyError:
        raise HTTPException(404, "task not found")
    if not released:
        lease = leases.info(task_id)
        if lease and (lease.get("agent") or "") != agent_name:
            raise HTTPException(409, "аренда не ваша или уже снята")
        # аренды нет вовсе: завершать (done/blocked) нельзя — это гонка
        # зомби-сессий (инцидент 23.10, T216: сессия с отвалившейся арендой
        # перезаписала готовый результат другим агентом). Разрешаем только
        # вернуть в очередь / отменить / снять аренду.
        if status in ("done", "blocked"):
            raise HTTPException(
                409, "аренды нет — сделайте claim заново (защита от гонки сессий)")
    t = store.read_task(task_id) or {}
    result = str(payload.get("result") or "").strip()
    old = store.read_task(task_id) or {}
    if status:
        fields = {"status": status}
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
        queue_service.append_history(task_id, from_status=old.get("status"),
                                     to_status=status, actor=agent_name,
                                     reason=result[:200] or "release")
        store.append_log(task_id, f"✔ Агент «{agent_name}» завершил: {status}"
                                  + (f" — {result[:200]}" if result else ""))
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
        audit.record("task.release", actor=agent_name, resource=task_id,
                     result=status, reason=result[:200])
        # T227: галочка «отправить результат на e-mail» — после успешного
        # завершения задачи шлём полный контент письмом (фон, без блокировки
        # release; перебор send-аккаунтов до первой успешной)
        if status == "done" and t.get("email_result"):
            import threading
            threading.Thread(target=email_mod.send_task_result,
                             args=(task_id,), daemon=True).start()
        # Бага 24.10 (T001): после задач остаются открытые вкладки браузера.
        # Уборка на КАЖДОМ release (фон): playwright-вкладки моста закрываем
        # всегда — это вкладки агентов по определению.
        if status in ("done", "blocked", "dropped"):
            import threading
            threading.Thread(target=_cleanup_browser_tabs, daemon=True).start()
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
    prio, reason = scoring.compute_score(t)
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status", "open"),
                       "result": t.get("result") or "",
                       "actor": agent_name})
    return {"ok": True, "task_id": task_id,
            "task": {**t, "priority": prio, "score_reason": reason}}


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
    # T227: галочка «отправить результат на e-mail» (по умолчанию выключена)
    if payload.get("email_result"):
        store.update_task(t["id"], email_result=True)
    audit.record("task.create", actor="owner", resource=t["id"], result="created")
    prio, reason = scoring.compute_score(t)
    t = store.update_task(t["id"], priority=prio)
    loop = _event_loop()
    _post_event(loop, {"type": "task:created", "task": {**t, "score_reason": reason}})
    # Разбиение на подзадачи (параллельные исполнители) — ТОЛЬКО по явному
    # флагу decompose=true (T018): раньше любая задача >1200 символов с
    # абзацами (двойными переносами) сама превращалась в parent+subtasks,
    # а владелец ждёт при создании ОДНУ задачу. Автозапуск детей работает
    # во всех режимах — внешние модели, если доступны.
    child_ids = (plan.maybe_decompose_task(store.read_task(t["id"]))
                 if payload.get("decompose") else None)
    if child_ids:
        t = store.read_task(t["id"]) or t
        _post_event(loop, {"type": "task:updated",
                           "task": {**t, "score_reason": reason}})
        if loop is not None:
            _spawn_bg(_launch_subtasks(child_ids))
    return {**t, "score_reason": reason}


# --- Типизированные задачи (навыки): сводки и накопление опыта ---

@app.get("/api/skills")
def list_skills():
    """Все навыки (сводки: имя, число запусков, последняя задача)."""
    return store.list_skills()


@app.get("/api/skills/{name}")
def get_skill(name: str):
    """Навык целиком: skill.md («как и что работать») + опыт experience.md."""
    sk = store.read_skill(name)
    if not sk:
        raise HTTPException(404, "skill not found")
    return sk


@app.post("/api/skills/{name}/experience")
def add_experience(name: str, payload: dict):
    """Дописать опыт навыка: {task_id?, text}. При завершении типизированной
    задачи опыт копится сам; этот роут — для ручных/агенстких дополнений."""
    task_id = str(payload.get("task_id") or "").strip() or "manual"
    text = str(payload.get("text") or "").strip()
    if not text:
        raise HTTPException(400, "text required")
    sk = store.append_experience(name, task_id, text)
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
        sk = store.ensure_skill(name, context=text)
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not sk:
        raise HTTPException(400, "cannot create skill")
    # применить остальные настройки шаблона
    fields = {k: payload.get(k) for k in (
        "title", "enabled", "run_mode", "schedule_text",
        "importance", "priority", "tags", "context_links",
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
    schedule_text?, importance?, priority?, tags?, context_links?, runner?,
    needs?, duration_min?, until?, update_interval_min?}."""
    allowed = {"title", "text", "enabled", "run_mode", "schedule_text",
               "importance", "priority", "tags", "context_links",
               "runner", "needs", "email_result",
               "duration_min", "until", "update_interval_min", "inputs",
               "success_criteria", "max_concurrent", "misfire_policy"}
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


@app.post("/api/skills/{name}/preview")
def preview_skill(name: str, payload: dict | None = None):
    try:
        preview = store.preview_skill(name, (payload or {}).get("inputs"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not preview:
        raise HTTPException(404, "skill not found")
    return preview


@app.post("/api/skills/{name}/run")
def run_skill(name: str, payload: dict | None = None):
    """Запустить навык вручную: создать экземпляр задачи из шаблона (T030)."""
    sk = store.read_skill(name)
    if not sk:
        raise HTTPException(404, "skill not found")
    if sk.get("enabled") is False:
        raise HTTPException(400, "навык выключен")
    try:
        t = store.run_skill(name, inputs=(payload or {}).get("inputs"))
    except ValueError as e:
        raise HTTPException(400, str(e))
    if not t:
        raise HTTPException(400, "не удалось создать задачу из шаблона")
    prio, reason = scoring.compute_score(t)
    t = store.update_task(t["id"], priority=prio)
    loop = _event_loop()
    _post_event(loop, {"type": "task:created", "task": {**t, "score_reason": reason}})
    return {**t, "score_reason": reason}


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


@app.get("/api/tasks/{task_id}")
def get_task(task_id: str):
    return _task_card(task_id)


@app.patch("/api/tasks/{task_id}")
def patch_task(task_id: str, payload: dict):
    allowed = {"status", "importance", "urgency", "tags",
               "context_links", "attachments", "owner", "result",
               "needs", "runner", "email_result",
               "duration_min", "until", "update_interval_min"}
    skill_allowed = {"enabled", "run_mode", "schedule_text", "duration_min"}
    fields = {k: v for k, v in payload.items() if k in allowed or k in skill_allowed}
    if not fields:
        raise HTTPException(400, "нет допустимых полей")
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    t = store.update_task(task_id, **fields)
    # правка параметров навыка (вкл/выкл, режим, расписание) — пересчитываем
    # расписание и статус по правилам create_task (T015)
    if any(k in skill_allowed for k in fields):
        t = store.recalc_skill(task_id)
    prio, reason = scoring.compute_score(t)
    if "priority" not in fields:
        t = store.update_task(task_id, priority=prio)
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status")})
    return {**t, "priority": prio, "score_reason": reason}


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


@app.post("/api/tasks/{task_id}/note")
def note_task(task_id: str, payload: dict):
    """Уточнение/комментарий к задаче. Дописывается в тело задачи (движок и
    агент увидят его при решении). resume=true — вернуть задачу в работу, если
    она была решена/заблокирована (статус -> open).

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
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    attachments = [str(a) for a in (payload.get("attachments") or [])]
    registry_tag = str(payload.get("registry_tag") or "") or None
    actor = str(payload.get("actor") or "owner").strip() or "owner"
    is_agent_note = actor == "agent"
    if is_agent_note:
        # маркер нужен и в файле: цикл агента по нему отличает сообщения
        # агента от уточнений владельца (notes_count), UI — видит автора
        text = "[агент] " + text
    t = store.append_note(task_id, text, attachments=attachments,
                          registry_tag=registry_tag)
    # T021: уточнение по задаче-навыку — в опыт навыка. Тогда последующие
    # запуски (новые экземпляры) уже идут с учётом замечаний владельца.
    if t.get("skill") and not is_agent_note:
        try:
            store.append_experience(t["skill"], task_id,
                                    "уточнение владельца: " + text[:500])
        except (KeyError, OSError, ValueError):
            pass
    # вмешательство владельца сбрасывает счётчик неудачных попыток: иначе
    # задача с attempts>=MAX навсегда заблокирована и её нельзя ни взять,
    # ни закрыть вручную («закрыть задачу» не срабатывал именно поэтому)
    if not is_agent_note and (int(t.get("attempts") or 0) > 0 or t.get("agent_fail_at")):
        t = store.update_task(task_id, attempts=0, agent_fail_at={})
        store.append_log(task_id, "▶ Уточнение владельца: счётчик попыток сброшен")
    # Уточнение к задаче В РАБОТЕ — зеркало в живой лог: агент (и владелец в
    # UI) видит его сразу, а не после release; поручение владельца 23.10 —
    # уточнения во время решения обязаны учитываться в итоговом результате.
    # Цикл агента (agent-loop.sh) параллельно следит за ростом «## Уточнения»
    # и перезапускает решатель с полным списком доработок.
    if not is_agent_note and t.get("status") == "in_progress":
        store.append_log(task_id,
                         f"⚠ Уточнение владельца (задача в работе): {text[:400]}")
    # Уточнение владельца на решённой задаче = задача снова в работе
    # (resume теперь по умолчанию; замечание 22.10: уточнения на done
    # «полностью игнорировались»). Явный resume=false это отключает.
    # Заметки агентов задачу не трогают (см. docstring выше).
    resume = bool(payload.get("resume", True)) and not is_agent_note
    if resume and t.get("status") in ("done", "blocked", "dropped"):
        prev_status = t.get("status")
        t = store.update_task(task_id, status="open")
        # history тоже: без этого циклы claims выглядят разрывом (25.10:
        # «done 15:05 → claim 15:14 from in_progress» — reopen не виден)
        queue_service.append_history(task_id, from_status=prev_status,
                                     to_status="open", actor="owner",
                                     reason="уточнение владельца — снова в работе")
        store.append_log(task_id, "▶ Возобновлено пользователем: добавлено "
                                  "уточнение — задача снова в работе")
    prio, reason = scoring.compute_score(t)
    t = store.update_task(task_id, priority=prio)
    loop = _event_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status")})
    return {**t, "priority": prio, "score_reason": reason}


@app.put("/api/tasks/{task_id}/plan")
def put_plan(task_id: str, payload: dict):
    """Полная замена плана задачи (дерево пунктов). План пишет ИИ-агент сразу
    после взятия задачи: как он будет её выполнять. Пункты — {text, done,
    children: [...]}, вложенность любая; принимается и плоский список строк."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    items = payload.get("plan")
    if not isinstance(items, list):
        raise HTTPException(400, "поле plan должно быть списком пунктов")
    t = store.set_plan(task_id, items)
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
    """Удаление уточнения по индексу (0-based, порядок как в GET). Чистка
    дублирующихся заметок-реестров (дежурство OMS)."""
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    try:
        return store.delete_note(task_id, index)
    except IndexError:
        raise HTTPException(404, "note index out of range")


@app.post("/api/tasks/{task_id}/stop")
async def stop_task(task_id: str):
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    if config.EXECUTOR in ("engine", "autopilot"):
        stopped = runner.stop(task_id)
        if not stopped:
            # runner уже завершился; просто снимаем in_progress
            t = store.read_task(task_id) or {}
            if t.get("status") == "in_progress":
                store.update_task(task_id, status="open")
        store.append_log(task_id, "⏹ Остановлено пользователем: движок остановлен")
        t = store.read_task(task_id) or {}
        loop = _event_loop()
        _post_event(loop, {"type": "task:status", "task_id": task_id,
                           "status": t.get("status", "open")})
        return {"ok": True, "task_id": task_id, "status": t.get("status")}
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
async def knowledge():
    return store.read_knowledge()


@app.get("/api/context")
async def context():
    return store.read_context()


@app.get("/api/context/{file:path}")
async def context_file(file: str):
    try:
        return {"content": store.read_context_file(file)}
    except ValueError:
        raise HTTPException(404, "file not found")


@app.get("/api/inbox/{file:path}")
async def inbox_file(file: str):
    try:
        p = store.inbox_file_path(file)
    except ValueError:
        raise HTTPException(404, "file not found")
    if not p.is_file():
        raise HTTPException(404, "file not found")
    media_type = mimetypes.guess_type(p.name)[0] or "application/octet-stream"
    return FileResponse(p, media_type=media_type, filename=p.name)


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
