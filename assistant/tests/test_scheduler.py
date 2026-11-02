from datetime import datetime, timedelta, timezone

import pytest

from server import config, leases, queue_service, store
from server.scheduler import due_scheduled, tick


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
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


def test_tick_recovers_existing_occurrence_without_duplicate(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    template = store.create_task(text="отчёт по расписанию", interval_s=60)
    occurrence = "2026-10-16T11:00:00"
    store.update_task(template["id"], schedule_next=occurrence)
    existing = store.create_task(
        text="уже созданный экземпляр", source="schedule",
        schedule_parent=template["id"], schedule_occurrence=occurrence,
        allow_duplicate=True)

    now = datetime(2026, 10, 16, 12, 0, 0, tzinfo=timezone.utc)
    assert tick(now) == [template["id"]]
    children = [t for t in store.list_tasks()
                if t.get("schedule_parent") == template["id"]]
    assert [t["id"] for t in children] == [existing["id"]]
    assert store.read_task(template["id"])["schedule_next"] != occurrence


def test_fastpath_finish_uses_lease_and_records_history(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    task = store.create_task(text="проверить детерминированный навык")
    lease = leases.claim(task["id"], "fastpath", lease_s=60)
    assert lease["agent"] == "fastpath"
    queue_service.append_history(task["id"], from_status="open",
                                 to_status="in_progress", actor="fastpath",
                                 reason="claim")

    assert queue_service.finish_fastpath(task["id"], status="done",
                                         result="проверка прошла")
    result = store.read_task(task["id"])
    assert result["status"] == "done"
    assert result["history"][-1]["actor"] == "fastpath"
    assert leases.info(task["id"]) is None


def test_scheduled_skill_inputs_preview_and_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.SKILLS.mkdir()
    store.ensure_skill("daily-summary", context="Собрать сводку")
    store.update_skill(
        "daily-summary",
        inputs=[{"name": "date", "type": "string", "required": True}],
        success_criteria=["Указать источники данных"],
    )

    import pytest
    with pytest.raises(ValueError, match="missing required"):
        store.preview_skill("daily-summary")
    preview = store.preview_skill("daily-summary", {"date": "2026-11-01"})
    assert "2026-11-01" in preview["text"]
    assert "Указать источники данных" in preview["text"]
    instance = store.run_skill("daily-summary", inputs={"date": "2026-11-01"})
    assert instance["skill_inputs"] == {"date": "2026-11-01"}
    assert "2026-11-01" in instance["text"]


def test_skill_runner_needs_inherited_by_instance(tmp_path, monkeypatch):
    """Исполнитель шаблона (runner) и требования (needs) наследуются
    экземпляром задачи — как ручной запуск, так и по расписанию (T352)."""
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.SKILLS.mkdir()
    store.ensure_skill("контроль-очереди", context="Проверить очередь")
    store.update_skill("контроль-очереди", runner="codex", needs="mcp")

    sk = store.read_skill("контроль-очереди")
    assert sk["runner"] == "codex"
    assert sk["needs"] == "mcp"

    inst = store.run_skill("контроль-очереди")
    assert inst["runner"] == "codex"
    assert inst["needs"] == "mcp"

    # снятие runner (пусто = любой) — экземпляр без ограничения исполнителя
    store.update_task(inst["id"], status="done")
    store.update_skill("контроль-очереди", runner="")
    inst2 = store.run_skill("контроль-очереди")
    assert not inst2.get("runner")


def test_supersede_stale_closes_overdue_weekly_instance(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.LEASES.mkdir(parents=True, exist_ok=True)
    config.SKILLS.mkdir(parents=True, exist_ok=True)
    store.ensure_skill("недельный", context="сделай дело")
    store.update_skill("недельный", run_mode="schedule", schedule_text="0 10 * * 2")
    old = store.run_skill("недельный")
    store.update_task(old["id"], status="in_progress", assignee="claude")
    from server.scheduler import _supersede_stale
    # экземпляру 130 ч при периоде 168 ч (> 3/4 периода) — устарел
    now = store.parse_dt(old["created"]) + timedelta(hours=130)
    assert _supersede_stale("недельный", "new-1", now) == [old["id"]]
    assert store.read_task(old["id"])["status"] == "dropped"
    # свежий экземпляр (моложе 3/4 периода) не трогаем
    fresh = store.run_skill("недельный")
    store.update_task(fresh["id"], status="in_progress", assignee="claude")
    now2 = store.parse_dt(fresh["created"]) + timedelta(hours=10)
    assert _supersede_stale("недельный", "new-2", now2) == []
    assert store.read_task(fresh["id"])["status"] == "in_progress"


def test_supersede_stale_ignores_frequent_skills(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.LEASES.mkdir(parents=True, exist_ok=True)
    config.SKILLS.mkdir(parents=True, exist_ok=True)
    store.ensure_skill("частый", context="проверь очередь")
    store.update_skill("частый", run_mode="schedule", schedule_text="*/5 * * * *")
    inst = store.run_skill("частый")
    store.update_task(inst["id"], status="in_progress", assignee="opencode")
    from server.scheduler import _supersede_stale
    # период 5 мин < порога суточности: долгий in_progress легален
    now = store.parse_dt(inst["created"]) + timedelta(days=30)
    assert _supersede_stale("частый", "new-1", now) == []
    assert store.read_task(inst["id"])["status"] == "in_progress"


def test_supersede_stale_keeps_live_lease(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.SKILLS.mkdir(parents=True)
    store.ensure_skill("недельный", context="сделай дело")
    store.update_skill("недельный", run_mode="schedule", schedule_text="0 10 * * 2")
    inst = store.run_skill("недельный")
    leases.claim(inst["id"], "codex", lease_s=600)
    from server.scheduler import _supersede_stale
    now = store.parse_dt(inst["created"]) + timedelta(hours=130)

    assert _supersede_stale("недельный", "new-1", now) == []
    assert store.read_task(inst["id"])["status"] == "in_progress"
    assert leases.info(inst["id"])["agent"] == "codex"


def test_queued_skill_respects_concurrency_limit(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    config.SKILLS.mkdir(parents=True)
    store.ensure_skill("ежедневный", context="проверь данные")
    store.update_skill("ежедневный", max_concurrent=1, misfire_policy="queue")

    running = store.run_skill("ежедневный")
    leases.claim(running["id"], "codex", lease_s=600)
    queue_service.append_history(running["id"], from_status="open",
                                 to_status="in_progress", actor="codex",
                                 reason="claim")
    waiting = store.run_skill("ежедневный", schedule_occurrence="2026-11-01T10:00:00",
                              trigger="schedule")

    assert waiting["status"] == "open"
    assert waiting["id"] not in {t["id"] for t in queue_service.ready_tasks()}
    with pytest.raises(leases.LeaseHeld, match="лимита параллельных запусков"):
        leases.claim(waiting["id"], "opencode", lease_s=600)

    leases.release(running["id"], "codex")
    store.update_task(running["id"], status="done")
    assert waiting["id"] in {t["id"] for t in queue_service.ready_tasks()}
