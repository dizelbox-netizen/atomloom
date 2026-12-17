"""Тесты файлового watcher: прямые правки state/ превращаются в WS-события.

Покрывают чистые функции watch.py: определение созданных/изменённых задач,
стриминг дозаписанных строк лога, тик со сбором событий, пропуск дублей для
задач, исполняемых движком (движок сам шлёт agent:step)."""
import pytest
import threading
from server import watch


def test_watcher_stops_at_shutdown(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    stop = threading.Event()
    watcher = watch.start(lambda event: None, interval=60, stop=stop)
    stop.set()
    watcher.join(timeout=1)
    assert not watcher.is_alive()


def _prep(tmp_path, monkeypatch, *, has_tasks=True, has_runtime=True):
    monkeypatch.setattr(watch.config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(watch.config, "LOGS", tmp_path / "watch-logs")
    monkeypatch.setattr(watch.config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(watch.config, "KNOWLEDGE", tmp_path / "knowledge")
    if has_tasks:
        (tmp_path / "tasks").mkdir()
    if has_runtime:
        (tmp_path / "watch-logs").mkdir()
    (tmp_path / "context").mkdir()
    (tmp_path / "knowledge").mkdir()
    # движок/агент в тестах не исполняют задачи
    monkeypatch.setattr(watch.runner, "active", lambda tid: False)
    monkeypatch.setattr(watch.agent, "agent_running", lambda tid: False)


def _task_file(tmp_path, tid: str, status="open", text="спросить кого-то"):
    p = tmp_path / "tasks" / f"{tid}.md"
    p.write_text(
        f"---\nid: {tid}\nstatus: {status}\npriority: 0.5\ncreated: 2026-10-16T12:00:00\n"
        f"---\n## Что нужно сделать\n\n{text}\n\n## Журнал\n",
        encoding="utf-8",
    )
    return p


# --- tasks_diff ------------------------------------------------------------

def test_tasks_diff_detects_created_changed_removed():
    old = {"a": (1, 10), "b": (2, 20)}
    new = {"b": (7, 99), "c": (3, 30)}  # b изменён, c создан, a нет в new
    created, changed, removed = watch.tasks_diff(old, new)
    assert created == ["c"]
    assert changed == ["b"]
    assert removed == ["a"]


def test_tasks_diff_ignores_unchanged():
    old = {"a": (1, 10)}
    created, changed, removed = watch.tasks_diff(old, dict(old))
    assert created == [] and changed == [] and removed == []


def test_task_snapshot_reads_dir(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _task_file(tmp_path, "T1")
    _task_file(tmp_path, "T2")
    snap = watch.task_snapshot()
    assert set(snap) == {"T1", "T2"}
    _, size, inode, changed = snap["T1"]
    assert inode and changed
    assert size > 0


# --- log_delta -------------------------------------------------------------

def test_log_delta_returns_new_complete_lines(tmp_path):
    p = tmp_path / "run.log"
    p.write_text("строка1\nстрока2\n", encoding="utf-8")
    offset, lines = watch.log_delta(p, 0)
    assert lines == ["строка1", "строка2"]
    # повторный вызов с новым offset ничего не даёт
    offset2, lines2 = watch.log_delta(p, offset)
    assert lines2 == [] and offset2 == offset


def test_log_delta_waits_for_incomplete_trailing_line(tmp_path):
    p = tmp_path / "run.log"
    p.write_text("полная\nчастичн", encoding="utf-8")
    offset, lines = watch.log_delta(p, 0)
    assert lines == ["полная"]
    # частичная строка не "съедается": после дописывания она появится
    with p.open("a", encoding="utf-8") as f:
        f.write("ая строка\n")
    offset2, lines2 = watch.log_delta(p, offset)
    assert lines2 == ["частичная строка"]
    assert offset2 == p.stat().st_size


# --- tick ------------------------------------------------------------------

def test_tick_emits_full_card_and_steps(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    events: list[dict] = []
    state = watch.make_state()  # стартовый снапшот до появления файла
    _task_file(tmp_path, "TX", status="in_progress")
    (tmp_path / "watch-logs" / "TX.log").write_text("шаг первый\n", encoding="utf-8")
    watch.tick(lambda ev: events.append(ev), state)

    created = [e for e in events if e["type"] == "task:created"]
    assert created, "новый файл задачи должен пушить task:created"
    assert created[0]["task"]["status"] == "in_progress"
    assert "priority" not in created[0]["task"]  # T984: параметр убран

    steps = [e for e in events if e["type"] == "agent:step"]
    assert steps == [{"type": "agent:step", "task_id": "TX", "line": "шаг первый"}]


def test_tick_skips_logs_without_task_file(tmp_path, monkeypatch):
    """Служебные логи (server.log) не должны стримиться как шаги задачи."""
    _prep(tmp_path, monkeypatch)
    (tmp_path / "watch-logs" / "server.log").write_text("INFO: служебная строка\n", encoding="utf-8")
    events: list[dict] = []
    state = watch.make_state()
    watch.tick(lambda ev: events.append(ev), state)
    steps = [e for e in events if e["type"] == "agent:step"]
    assert steps == [], "лог без файла задачи не должен превращаться в шаг"


def test_tick_does_not_duplicate_steps_for_active_runner(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(watch.runner, "active", lambda tid: tid == "TRY")
    (tmp_path / "watch-logs" / "TRY.log").write_text("движок пишет сам\n", encoding="utf-8")

    events: list[dict] = []
    state = watch.make_state()
    watch.tick(lambda ev: events.append(ev), state)
    steps = [e for e in events if e["type"] == "agent:step"]
    assert steps == [], "активная задача уже шлёт шаги через on_line — watcher не дублирует"


def test_tick_detects_task_change_and_pushes_updated(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _task_file(tmp_path, "TZ", status="open")
    events: list[dict] = []
    state = watch.make_state()
    watch.tick(lambda ev: events.append(ev), state)  # первичный проход: task:created
    # прямой правкой агент меняет status в файле -> следующий тик шлёт task:updated
    _task_file(tmp_path, "TZ", status="done")
    events.clear()
    watch.tick(lambda ev: events.append(ev), state)
    updated = [e for e in events if e["type"] == "task:updated"]
    assert len(updated) == 1 and updated[0]["task"]["status"] == "done"


def test_tick_pushes_context_and_knowledge_changes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    events: list[dict] = []
    state = watch.make_state()
    watch.tick(lambda ev: events.append(ev), state)

    (tmp_path / "context" / "2026-10-16.md").write_text("дайджест", encoding="utf-8")
    (tmp_path / "knowledge" / "owner.md").write_text("знание", encoding="utf-8")
    events.clear()
    watch.tick(lambda ev: events.append(ev), state)
    types = [e["type"] for e in events]
    assert "context:changed" in types and "knowledge:changed" in types


def test_tick_skips_service_and_unchanged_log_reads(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _task_file(tmp_path, "T1")
    service = tmp_path / "watch-logs" / "server.log"
    task = tmp_path / "watch-logs" / "T1.log"
    service.write_text("ожидание\n")
    task.write_text("предыдущая сессия\n")
    state = watch.make_state()
    original = watch.log_delta
    calls = []
    def tracked(path, off):
        calls.append((path.name, off))
        return original(path, off)
    monkeypatch.setattr(watch, "log_delta", tracked)
    monkeypatch.setattr(watch, "_is_running", lambda _: False)
    captured = []
    watch.tick(captured.append, state)
    assert not captured and not calls
    offset = task.stat().st_size
    with task.open("a") as out:
        out.write("новая запись\n")
    watch.tick(captured.append, state)
    assert calls == [("T1.log", offset)] and captured[0]["line"] == "новая запись"
