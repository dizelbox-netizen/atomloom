"""Файловый watcher: превращает прямые правки state/ в WS-события.

Зачем: интерактивный o3-агент (исполнитель) пишет статус/результат прямо в
state/tasks/*.md и шаги в state/logs/*.log — сервер об этом не узнаёт и UI не
обновляется. Watcher следит за state/tasks, state/logs, state/context и
state/knowledge и пушит события клиентам, чтобы всё в ассистенте обновлялось
динамично, без перезагрузки страницы.

Дубли с движком: движок/headless-агент сами шлют agent:step через on_line, а
лог-файл тоже растёт. Чтобы не слать дважды, watcher стримит лог только для
задач, которые сейчас НЕ исполняются runner'ом/агентом (они исполняются только
в задачном режиме; для интерактивного агента — нет).
"""
import os
import threading
from pathlib import Path

from server import agent, config, runner, search_index, store


def _card(task_id: str) -> dict | None:
    """Полная карточка задачи; None, если файла нет."""
    t = store.read_task(task_id)
    if not t:
        return None
    return t


def _is_running(task_id: str) -> bool:
    try:
        if runner.active(task_id):
            return True
    except Exception:
        pass
    try:
        if agent.agent_running(task_id):
            return True
    except Exception:
        pass
    return False


# --- состояния и диффы (чистые функции, покрыты тестами) --------------------

def tasks_diff(old: dict[str, tuple[int, ...]],
               new: dict[str, tuple[int, ...]]) -> tuple[list[str], list[str], list[str]]:
    """Возвращает (созданные, изменённые, удалённые) id по снапшотам
    {id: (mtime_ns, size)}."""
    created = [t for t in new if t not in old]
    changed = [t for t in new if t in old and old[t] != new[t]]
    removed = [t for t in old if t not in new]
    return created, changed, removed


def task_snapshot() -> dict[str, tuple[int, ...]]:
    snap: dict[str, tuple[int, ...]] = {}
    if not config.TASKS.exists():
        return snap
    for p, st in store.task_files():
        snap[p.stem] = (st.st_mtime_ns, st.st_size, st.st_ino, st.st_ctime_ns)
    return snap


def log_delta(path: Path, offset: int) -> tuple[int, list[str]]:
    """Новые полные строки лог-файла после offset.

    Возвращает (новый offset, строки). Недописанный хвост (без завершающего
    \n) не эмитится и не выбрасывается: он появится в следующем тике, дописав
    строку с новой строкой.
    """
    try:
        with path.open("rb") as stream:
            size = stream.seek(0, 2)
            if size <= offset:
                return size, []
            stream.seek(offset)
            raw = stream.read(size - offset)
    except OSError:
        return offset, []
    if not raw.endswith(b"\n"):
        cut = raw.rfind(b"\n")
        if cut == -1:
            return offset, []  # одна недописанная строка — ждём продолжения
        raw, _pending = raw[: cut + 1], raw[cut + 1 :]
    text = raw.decode("utf-8", errors="replace")
    lines = text.split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    return offset + len(raw), lines


def _fingerprint(dir_path: Path) -> tuple[int, ...]:
    """Лёгкий отпечаток каталога: (макс. mtime_ns, сумма размеров) по файлам."""
    if not dir_path.exists():
        return (0, 0)
    mtime = 0
    total = 0
    with os.scandir(dir_path) as entries:
        for entry in entries:
            if entry.name.startswith("."):
                continue
            try:
                if not entry.is_file(follow_symlinks=False):
                    continue
                st = entry.stat(follow_symlinks=False)
            except OSError:
                continue
            mtime = max(mtime, st.st_mtime_ns)
            total += st.st_size
    return (mtime, total)


# --- тик и жизненный цикл ---------------------------------------------------

def make_state() -> dict:
    tasks = store.observe_task_files()
    # Existing logs are history (served by /log), not new WebSocket events.
    logs = {}
    for p in config.LOGS.glob("*.log"):
        if p.stem in tasks and not p.is_symlink():
            try:
                logs[p.stem] = p.stat().st_size
            except OSError:
                continue
    return {
        "tasks": tasks,
        "logs": logs,
        "context": _fingerprint(config.CONTEXT),
        "knowledge": _fingerprint(config.KNOWLEDGE),
    }


def tick(emit, state: dict) -> None:
    """Один проход watcher'а. emit(event) вызывается для каждого WS-события."""
    # задачи: новый файл / изменение / удаление
    snap = store.observe_task_files()
    created, changed, removed = tasks_diff(state["tasks"], snap)
    for tid in created:
        with store._WRITE_LOCK:
            card = _card(tid)
            store._index_upsert(card)
        if card:
            emit({"type": "task:created", "task": card})
    for tid in changed:
        with store._WRITE_LOCK:
            card = _card(tid)
            store._index_upsert(card)
        if card:
            emit({"type": "task:updated", "task": card})
    for tid in removed:
        with store._WRITE_LOCK:
            # A task may have been recreated since the directory snapshot.
            card = _card(tid)
            if card:
                store._index_upsert(card)
            else:
                try:
                    from server import board_cache
                    board_cache.invalidate()
                    search_index.remove_task(tid)
                except Exception:
                    pass  # Markdown/UI stay usable when the optional index fails.
        if card:
            emit({"type": "task:updated", "task": card})
        else:
            emit({"type": "task:deleted", "task_id": tid})
    state["tasks"] = snap

    # логи: стримим только неисполняемые сейчас задачи (исполняемые шлют сами).
    # Горячий путь (лог без нового вывода) — один stat на файл: раньше здесь
    # на КАЖДЫЙ .log делались read_task (парс md) + agent_running каждые 0.4 с
    # (50 полных чтений задач в секунду при 20 логах, фикс 23.10).
    if config.LOGS.exists():
        with os.scandir(config.LOGS) as entries:
            logs = [e for e in entries if e.name.endswith(".log") and not e.name.startswith(".")]
        for entry in logs:
            tid = entry.name[:-4]
            if tid not in snap:
                state["logs"].pop(tid, None)
                continue
            try:
                if not entry.is_file(follow_symlinks=False):
                    continue
                size = entry.stat(follow_symlinks=False).st_size
            except OSError:
                continue
            off = state["logs"].get(tid, 0)
            if size < off:
                off = 0  # файл пересоздан — читаем заново
            if size == off:
                continue
            if _is_running(tid):
                state["logs"][tid] = size
                continue
            off_new, lines = log_delta(Path(entry.path), off)
            state["logs"][tid] = off_new
            for line in lines:
                emit({"type": "agent:step", "task_id": tid, "line": line})

    # контекст/знания: harvest дополнил — панель обновляется сама
    cf = _fingerprint(config.CONTEXT)
    if cf != state["context"]:
        state["context"] = cf
        emit({"type": "context:changed"})
    kf = _fingerprint(config.KNOWLEDGE)
    if kf != state["knowledge"]:
        state["knowledge"] = kf
        emit({"type": "knowledge:changed"})


def _loop(emit, state: dict, interval: float, stop: threading.Event) -> None:
    while not stop.wait(interval):
        try:
            tick(emit, state)
        except Exception:
            pass  # сбой тика не должен ронять сервер


def start(emit, interval: float = 0.4, *, stop: threading.Event | None = None) -> threading.Thread:
    """Запускает watcher в фоновом (daemon) потоке. Возвращает поток."""
    t = threading.Thread(target=_loop, args=(emit, make_state(), interval, stop or threading.Event()),
                         name="state-watcher", daemon=True)
    t.start()
    return t
