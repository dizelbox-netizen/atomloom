from datetime import datetime, timedelta, timezone

from server import config, store
from server.scheduler import due_scheduled, tick


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)


def test_due_scheduled_interval_after_next(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="фоновый опрос", interval_s=60)
    # schedule_next считается от created; вручную отодвинем в прошлое
    now = datetime(2026, 10, 16, 12, 0, 0, tzinfo=timezone.utc)
    store.update_task(t["id"], schedule_next="2026-10-16T11:00:00")
    due = due_scheduled(now)
    assert [d["id"] for d in due] == [t["id"]]


def test_due_scheduled_not_open_yet(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="будущий", interval_s=3600)
    now = datetime(2026, 10, 16, 12, 0, 0, tzinfo=timezone.utc)
    # schedule_next в будущем -> не созрела
    store.update_task(t["id"], schedule_next="2026-10-16T13:00:00")
    assert due_scheduled(now) == []


def test_tick_spawns_instance_and_advances_next(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="повторяй отчёт", interval_s=60)
    store.update_task(t["id"], schedule_next="2026-10-16T11:00:00")
    now = datetime(2026, 10, 16, 12, 0, 0, tzinfo=timezone.utc)
    spawned = tick(now)
    assert spawned == [t["id"]]
    # создан экземпляр-задача (наследник), open, без расписания
    kids = [x for x in store.list_tasks()
            if x.get("schedule_parent") == t["id"]]
    assert len(kids) == 1
    assert kids[0]["status"] == "open"
    assert kids[0]["source"] == "schedule"
    # шаблон продвинул следующий запуск на interval (60 с) от now
    after = store.read_task(t["id"])
    assert store.parse_dt(after["schedule_next"]) >= now + timedelta(seconds=50)
    # повторный тик в ту же минуту не плодит ещё
    assert tick(now + timedelta(seconds=10)) == []
