"""Предпросмотр последствий (Dry Run) — фича 21/30, T1499.

Обязательные тесты промпта (раздел 7): preview без побочных эффектов,
stale plan, повторный apply, неизвестный target, честное предупреждение
без rollback; плюс негативные сценарии и сквозной сценарий через TestClient.
"""
import pytest
from fastapi.testclient import TestClient

from server import actions, config, main, store


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


@pytest.fixture()
def client(prep):
    return TestClient(main.app)


_SEQ = [0]


def _task(**kw):
    _SEQ[0] += 1
    return store.create_task(text=f"задача номер {_SEQ[0]}", **kw)


def _plan_update(task_ids, fields, **kw):
    step = dict(task_ids=task_ids, fields=fields)
    kw.setdefault("actions", [step])
    kw.setdefault("tool_id", "task.update")
    kw.setdefault("requester", "owner")
    return actions.preview(**kw)


# --- 1. Preview не меняет состояние ------------------------------------------

def test_preview_has_no_side_effects(prep):
    t1, t2 = _task(), _task()
    rev1, rev2 = store.read_task(t1["id"])["rev"], store.read_task(t2["id"])["rev"]
    before = len(store.list_tasks())

    plan = _plan_update([t1["id"], t2["id"]],
                        dict(importance="high"), title="Массовая правка")

    assert plan["status"] == "preview"
    assert plan["supported"] is True
    assert plan["targets_count"] == 2
    assert plan["hash_ok"] is True
    # состояние не изменилось: задачи те же, ревизии те же, поля прежние
    assert len(store.list_tasks()) == before
    assert store.read_task(t1["id"])["rev"] == rev1
    assert store.read_task(t2["id"])["importance"] == "normal"
    # diff «было → стало» посчитан честно
    d = plan["diff"][0]
    assert d["was"] == dict(importance="normal")
    assert d["will"] == dict(importance="high")


# --- 2. Объект изменился после preview → apply отклонён -----------------------

def test_stale_plan_rejected_after_target_change(prep):
    t = _task()
    rev_before = t["rev"]
    plan = _plan_update([t["id"]], dict(importance="high"))
    actions.approve(plan["plan_id"])
    store.update_task(t["id"], title="чужая правка параллельного агента")

    out = actions.apply(plan["plan_id"], idempotency_key="k1", actor="owner")
    assert out["status"] == "stale"
    assert out["result"]["applied"] == []
    assert out["result"]["conflicts"]
    # ревизия задачи не изменилась apply-ом
    assert store.read_task(t["id"])["rev"] == rev_before + 1  # только чужая правка


# --- 3. Повторный apply не дублирует ------------------------------------------

def test_repeated_apply_is_idempotent(prep):
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    actions.approve(plan["plan_id"])

    first = actions.apply(plan["plan_id"], idempotency_key="same-key", actor="owner")
    assert first["already_applied"] is False
    assert first["status"] == "applied"
    assert store.read_task(t["id"])["importance"] == "high"
    rev = store.read_task(t["id"])["rev"]

    second = actions.apply(plan["plan_id"], idempotency_key="same-key", actor="owner")
    assert second["already_applied"] is True
    assert second["result"] == first["result"]
    assert store.read_task(t["id"])["rev"] == rev  # исполнение не повторилось

    # apply с другим ключом тоже отклонён: план одноразовый
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        actions.apply(plan["plan_id"], idempotency_key="other-key", actor="owner")
    assert ei.value.code == "plan_already_applied"


# --- 4. Неизвестный target ------------------------------------------------------

def test_unknown_target_rejected(prep):
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        _plan_update(["no-such-task-id"], dict(importance="high"))
    assert ei.value.code == "unknown_target"
    # и журнал пуст: план с неизвестной целью не создан
    assert actions.plans_list() == []


# --- 5. Без rollback — честное предупреждение -----------------------------------

def test_no_rollback_warns(prep):
    # task.update: компенсация известна — rollback есть, без warning
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    assert plan["rollback"]
    assert not [w for w in plan["warnings"] if "отката" in w]

    # task.create: автоматического отката нет — план честно предупреждает
    plan2 = actions.preview(tool_id="task.create",
                            actions=[dict(text="задача без отката")],
                            requester="owner")
    assert plan2["rollback"] is None
    assert any("отката" in w for w in plan2["warnings"])


# --- Негативные: не-владелец не одобряет, unsupported tool честен ----------------

def test_agent_cannot_approve_own_plan(client, prep):
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"), requester="claude")
    r = client.post(f"/api/actions/{plan['plan_id']}/approve", json=dict(),
                    headers={"X-Assistant-Agent": "claude"})
    assert r.status_code == 403


def test_agent_header_without_lease_rejected(client, prep):
    # заголовок X-Assistant-Agent без живой аренды не даёт прав агента
    # (Policy Engine: claimed_agent_without_lease) — preview/apply отклонены
    headers = {"X-Assistant-Agent": "ghost", "X-Assistant-Task": "T000"}
    r = client.post("/api/actions/preview",
                    json=dict(tool_id="task.update", actions=[]), headers=headers)
    assert r.status_code == 403
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    r = client.post(f"/api/actions/{plan['plan_id']}/apply",
                    json=dict(idempotency_key="k1"), headers=headers)
    assert r.status_code == 403


def test_apply_requires_owner_approval(prep):
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        actions.apply(plan["plan_id"], idempotency_key="k", actor="owner")
    assert ei.value.code == "plan_not_approved"


def test_unsupported_tool_is_honest(prep):
    plan = actions.preview(tool_id="bash", actions=[dict(cmd="rm -rf /")],
                           requester="owner")
    assert plan["supported"] is False
    assert plan["status"] == "preview"
    assert any("не поддерживает" in w for w in plan["warnings"])
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        actions.approve(plan["plan_id"])
    assert ei.value.code == "unsupported_tool"


def test_modified_plan_invalidates_approve(prep):
    """Модифицированный план (другое содержимое = другой hash) требует нового
    approve: approve привязан к hash, исполнение — к тому же hash."""
    t = _task()
    p1 = _plan_update([t["id"]], dict(importance="high"))
    actions.approve(p1["plan_id"])
    # «модификация»: новый preview с теми же целями, но другими полями —
    # это ДРУГОЙ план с другим hash; одобрение первого на него не переносится
    p2 = _plan_update([t["id"]], dict(status="dropped"))
    assert p2["hash"] != p1["hash"]
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        actions.apply(p2["plan_id"], idempotency_key="k", actor="owner")
    assert ei.value.code == "plan_not_approved"


def test_cancelled_plan_not_applied(prep):
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    actions.approve(plan["plan_id"])
    actions.cancel(plan["plan_id"])
    import pytest
    with pytest.raises(actions.ActionError) as ei:
        actions.apply(plan["plan_id"], idempotency_key="k", actor="owner")
    assert ei.value.code == "plan_cancelled"


# --- Частичное исполнение ---------------------------------------------------------

def test_partial_execution_reports_honestly(prep):
    t1, t2 = _task(), _task()
    plan = _plan_update([t1["id"], t2["id"]], dict(importance="high"))
    actions.approve(plan["plan_id"])
    # между preview и apply одну из целей изменили: она отклонится,
    # вторая применится честно
    store.update_task(t2["id"], title="правка")

    out = actions.apply(plan["plan_id"], idempotency_key="k", actor="owner")
    assert out["status"] == "partial"
    assert [a["task_id"] for a in out["result"]["applied"]] == [t1["id"]]
    assert store.read_task(t1["id"])["importance"] == "high"
    assert out["result"]["failed_count"] == 1


# --- Сквозной сценарий (промпт, раздел 1): массовое изменение задач -----------------

def test_e2e_bulk_update_scenario(client, prep):
    t1, t2, t3 = _task(), _task(), _task()
    ids = [t1["id"], t2["id"], t3["id"]]

    r = client.post("/api/actions/preview", json=dict(
        tool_id="task.update", requester="owner",
        actions=[dict(task_ids=ids, fields=dict(importance="high"))],
        title="Массовое повышение важности"))
    assert r.status_code == 200, r.text
    plan = r.json()
    assert plan["targets_count"] == 3

    r = client.post(f"/api/actions/{plan['plan_id']}/approve", json=dict())
    assert r.status_code == 200
    assert r.json()["status"] == "approved"

    r = client.post(f"/api/actions/{plan['plan_id']}/apply",
                    json=dict(idempotency_key="e2e-1"))
    assert r.status_code == 200
    assert r.json()["status"] == "applied"
    for tid in ids:
        assert store.read_task(tid)["importance"] == "high"

    # журнал apply доступен и содержит обе записи
    r = client.get(f"/api/actions/{plan['plan_id']}/audit")
    assert r.status_code == 200
    events = r.json()["events"]
    assert [e["event"] for e in events] == ["created", "approved", "applied"]


def test_state_survives_restart(prep):
    """Состояние планов живёт в append-only журнале META — читается заново
    после «перезапуска» (любой вызов перечитывает файл с диска)."""
    t = _task()
    plan = _plan_update([t["id"]], dict(importance="high"))
    pid = plan["plan_id"]
    actions.approve(pid)
    st = actions.plan_state(pid)  # «после рестарта»: свежее чтение с диска
    assert st["status"] == "approved"
    assert st["hash_ok"] is True
    assert st["hash"] == plan["hash"]
