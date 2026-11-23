"""Файловый watcher: превращает прямые правки state/ в WS-события.

Зачем: интерактивный o3-агент (исполнитель) пишет статус/результат прямо в
state/tasks/*.md и шаги в state/runtime/*.log — сервер об этом не узнаёт и UI не
обновляется. Watcher следит за state/tasks, state/runtime, state/context и
state/knowledge и пушит события клиентам, чтобы всё в ассистенте обновлялось
динамично, без перезагрузки страницы.

Дубли с движком: движок/headless-агент сами шлют agent:step через on_line, а
лог-файл тоже растёт. Чтобы не слать дважды, watcher стримит лог только для
задач, которые сейчас НЕ исполняются runner'ом/агентом (они исполняются только
в задачном режиме; для интерактивного агента — нет).
"""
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

def tasks_diff(old: dict[str, tuple[int, int]],
               new: dict[str, tuple[int, int]]) -> tuple[list[str], list[str], list[str]]:
    """Возвращает (созданные, изменённые, удалённые) id по снапшотам
    {id: (mtime_ns, size)}."""
    created = [t for t in new if t not in old]
    changed = [t for t in new if t in old and old[t] != new[t]]
    removed = [t for t in old if t not in new]
    return created, changed, removed


def task_snapshot() -> dict[str, tuple[int, int]]:
    snap: dict[str, tuple[int, int]] = {}
    if not config.TASKS.exists():
        return snap
    for p in config.TASKS.rglob("*.md"):
        try:
            st = p.stat()
        except OSError:
            continue
        snap[p.stem] = (st.st_mtime_ns, st.st_size)
    return snap


def log_delta(path: Path, offset: int) -> tuple[int, list[str]]:
    """Новые полные строки лог-файла после offset.

    Возвращает (новый offset, строки). Недописанный хвост (без завершающего
    \n) не эмитится и не выбрасывается: он появится в следующем тике, дописав
    строку с новой строкой.
    """
    try:
        data = path.read_bytes()
    except OSError:
        return offset, []
    size = len(data)
    if size <= offset:
        return size, []
    raw = data[offset:]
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


def _fingerprint(dir_path: Path) -> tuple[int, int]:
    """Лёгкий отпечаток каталога: (макс. mtime_ns, сумма размеров) по файлам."""
    if not dir_path.exists():
        return (0, 0)
    mtime = 0
    total = 0
    for p in dir_path.iterdir():
        try:
            st = p.stat()
        except OSError:
            continue
        if not p.is_file():
            continue
        mtime = max(mtime, st.st_mtime_ns)
        total += st.st_size
    return (mtime, total)


# --- тик и жизненный цикл ---------------------------------------------------

def make_state() -> dict:
    return {
        "tasks": task_snapshot(),
        "logs": {},
        "context": _fingerprint(config.CONTEXT),
        "knowledge": _fingerprint(config.KNOWLEDGE),
    }


def tick(emit, state: dict) -> None:
    """Один проход watcher'а. emit(event) вызывается для каждого WS-события."""
    # задачи: новый файл / изменение / удаление
    snap = task_snapshot()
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
    if config.RUNTIME.exists():
        for p in sorted(config.RUNTIME.glob("*.log")):
            tid = p.stem
            try:
                size = p.stat().st_size
            except OSError:
                continue
            off = state["logs"].get(tid, 0)
            if size < off:
                off = 0  # файл пересоздан — читаем заново
            off_new, lines = log_delta(p, off)
            if off_new == off and not lines:
                continue  # нет нового вывода — дальше не тратимся
            if tid not in state["tasks"]:
                # служебные логи (server.log) — без файла задачи, не стримим
                state["logs"].pop(tid, None)
                continue
            if _is_running(tid):
                # движок сам шлёт шаги; просто не отстаём от файла
                state["logs"].pop(tid, None)
                continue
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
