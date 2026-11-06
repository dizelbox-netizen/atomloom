"""Тесты Фазы 10 (T384): модель безопасности (§39.5, SECURITY_MODEL.md) —
запрет неразрешённых инструментов (caps/needs), запрет опасных операций без
подтверждения (read-only DB, approval_required), защиту секретов (маски DSN)
и сохранение аудита действий."""
import pytest

from server import audit, config, leases, pgdb, profiles


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES):
        d.mkdir(parents=True)


# 39.5.1: запрет неразрешённых инструментов — needs не покрывается caps
def test_needs_not_satisfied_task_not_eligible():
    task = dict(runner="any", needs="mcp")
    assert not leases.eligible(task, "opencode", ["bash", "web"])
    assert leases.eligible(task, "claude", ["bash", "web", "mcp"])
    # runner-назначение тоже фильтрует чужих агентов
    task2 = dict(runner="claude", needs="")
    assert not leases.eligible(task2, "opencode", ["bash", "web"])
    assert leases.eligible(task2, "claude", [])


# 39.5.2: SQL-инструмент read-only по умолчанию — опасные операции запрещены
def test_db_write_requires_explicit_approval_flag(monkeypatch):
    monkeypatch.setenv("ASSISTANT_DB_TEST_S", "")
    with pytest.raises(pgdb.DBError):
        pgdb._enforce_mode("DELETE FROM orders", False, "test-s")
    with pytest.raises(pgdb.DBError):
        pgdb._enforce_mode("DROP TABLE t", False, "test-s")
    # несколько операторов запрещены всегда
    with pytest.raises(pgdb.DBError):
        pgdb._enforce_mode("SELECT 1; SELECT 2", True, "test-s")
    # чтение разрешено
    pgdb._enforce_mode("SELECT count(*) FROM orders", False, "test-s")


# 39.5.3: защита секретов — пароль DSN маскируется в тексте ошибок
def test_dsn_password_masked():
    text = "connection failed: postgresql://oms:supersecret@db.host:5432/oms"
    masked = pgdb._mask_dsn(text)
    assert "supersecret" not in masked
    assert "postgresql://oms:***@db.host:5432/oms" in masked


# 39.5.4: опасные операции исполнителей — подтверждение владельца
def test_security_reviewer_profile_requires_approval():
    prof = profiles.get("security_reviewer")
    assert prof is not None
    assert prof["safety"]["approval_required"] is True
    # остальные дефолтные профили не требуют подтверждения
    for name, p in profiles.DEFAULT_PROFILES.items():
        if name != "security_reviewer":
            assert not p["safety"]["approval_required"], name


def test_approval_stage_blocks_auto_completion(tmp_path, monkeypatch):
    """Approval-этап не выдаётся очереди и не завершается автоматически —
    только решением владельца (§44 Quality: нельзя завершить процесс
    вопреки обязательному gate)."""
    from server import queue_service, store, workflow
    _prep(tmp_path, monkeypatch)
    t = store_create(tmp_path, monkeypatch)
    pid = t["id"]
    for s in workflow.stages(pid):
        if s.get("stage_type") == "approval":
            st = store.read_task(s["id"])
            assert not workflow.is_runnable(st)
            assert st["status"] in ("open", "blocked")
            break


def store_create(tmp_path, monkeypatch):
    import json as _json
    from server import store, workflow
    wf = dict(nodes=[
        dict(name="а", text="Агентный этап"),
        dict(name="ok", type="approval", deps=["а"]),
    ])
    store.ensure_skill("секьюрити", context="шаблон")
    d = config.SKILLS / "секьюрити"
    (d / "workflow.json").write_text(_json.dumps(wf, ensure_ascii=False),
                                     encoding="utf-8")
    return store.run_skill("секьюрити")


# 39.5.5: сохранение аудита действий
def test_audit_records_actions(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    audit.record("task.release", actor="claude#1", resource="t-1",
                 result="done", reason="тест")
    audit.record("workflow.cancel", actor="owner", resource="t-2",
                 result="3 stages")
    rows = audit.rows()
    actions = [r["action"] for r in rows]
    assert "task.release" in actions and "workflow.cancel" in actions
    row = [r for r in rows if r["action"] == "task.release"][0]
    assert row["actor"] == "claude#1" and row["result"] == "done"
    assert row["at"]  # временная метка есть
