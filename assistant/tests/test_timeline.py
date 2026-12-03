"""Машина времени выполнения (T1498, промпт 16/30): timeline, attempts, compare."""
import json
import time

import pytest

from server import config, queue_service, store, timeline


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


def _task(**kw):
    return store.create_task(text="задача", **kw)


def _append_outbox(task_id, etype, payload, ts=None, event_id=None):
    ev = {
        "id": event_id or ("ev-%s-%s" % (etype.lower(), _payload_hash([etype, payload]))),
        "schema": 1, "type": etype, "typed": True,
        "ts": ts or "2026-11-30T12:00:00+00:00",
        "task_id": task_id, "correlation_id": task_id,
        "payload": payload,
    }
    config.META.mkdir(parents=True, exist_ok=True)
    with (config.META / "events.outbox.jsonl").open("a", encoding="utf-8") as f:
        f.write(json.dumps(ev, ensure_ascii=False) + "\n")
    return ev


def _payload_hash(value) -> str:
    import hashlib
    return hashlib.sha256(json.dumps(value, sort_keys=True, default=str).encode()).hexdigest()[:16]


def test_timeline_repeated_event_id_not_duplicated(prep):
    """Повторное чтение того же набора событий не создаёт дубли (дедуп по event_id)."""
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="r1")
    _append_outbox(t["id"], "AGENT_STEP", {"step": "модель"})
    queue_service.append_history(t["id"], from_status="in_progress", to_status="done",
                                 actor="opencode", reason="готово", run_id="r1")
    first = timeline.timeline(t["id"])
    ids1 = [e["event_id"] for e in first["events"]]
    assert len(ids1) == len(set(ids1))
    second = timeline.timeline(t["id"])
    assert [e["event_id"] for e in second["events"]] == ids1
    assert first["total"] == second["total"]


def test_attempts_of_same_task_are_separated(prep):
    """Разные попытки одного Task разделены: у каждой свои агент, старт и финал."""
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="run-1")
    queue_service.append_history(t["id"], from_status="in_progress", to_status="open",
                                 actor="opencode", reason="не успел", run_id="run-1")
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="claude", reason="claim", run_id="run-2")
    queue_service.append_history(t["id"], from_status="in_progress", to_status="done",
                                 actor="claude", reason="готово", run_id="run-2")
    data = timeline.attempts(t["id"])
    ids = [a["attempt_id"] for a in data["attempts"]]
    assert ids == ["run-1", "run-2"]
    by_id = {a["attempt_id"]: a for a in data["attempts"]}
    assert by_id["run-1"]["agent"] == "opencode"
    assert by_id["run-1"]["status"] == "open"
    assert by_id["run-2"]["agent"] == "claude"
    assert by_id["run-2"]["status"] == "done"


def test_timeline_does_not_expose_secrets(prep):
    """API не раскрывает env/ключи: секретные ключи payload маскируются."""
    t = _task()
    _append_outbox(t["id"], "AGENT_STEP", {
        "step": "запрос модели",
        "api_key": "sk-super-secret",
        "Authorization": "Bearer abc",
        "safe": "обычный текст",
    })
    data = timeline.timeline(t["id"])
    out_events = [e for e in data["events"] if e["source"] == "outbox"]
    assert out_events, "событие outbox должно попасть в timeline"
    payload = json.dumps(out_events[0]["payload"], ensure_ascii=False)
    assert "sk-super-secret" not in payload
    assert "Bearer abc" not in payload
    assert out_events[0]["payload"]["safe"] == "обычный текст"


def test_missing_release_visible_as_gap(prep):
    """Попытка с захватом, но без записи о завершении — маркер GAP,
    выдуманных событий о завершении нет."""
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="run-x")
    data = timeline.timeline(t["id"])
    gaps = [e for e in data["events"] if e["type"] == "GAP"]
    assert gaps and gaps[0]["attempt_id"] == "run-x"
    finished = [e for e in data["events"]
                if e["attempt_id"] == "run-x" and e["payload"].get("to") in
                ("done", "blocked", "open", "waits_owner", "dropped")]
    assert not finished, "финальное событие выдумывать запрещено"


def test_thousands_of_events_paged_by_cursor(prep):
    """Тысячи событий отдаются постранично: курсор двигается, дублей нет."""
    t = _task()
    with (config.META / "events.outbox.jsonl").open("a", encoding="utf-8") as f:
        for i in range(1200):
            f.write(json.dumps({
                "id": "ev-bulk-%04d" % i, "schema": 1, "type": "AGENT_STEP",
                "typed": True, "ts": "2026-11-30T12:%02d:%02d+00:00" % (i // 60 % 60, i % 60),
                "task_id": t["id"], "correlation_id": t["id"],
                "payload": {"step": "шаг %d" % i},
            }, ensure_ascii=False) + "\n")
    page1 = timeline.timeline(t["id"], cursor=0, limit=100)
    assert len(page1["events"]) == 100
    assert page1["next_cursor"] == 100
    page2 = timeline.timeline(t["id"], cursor=page1["next_cursor"], limit=100)
    ids1 = {e["event_id"] for e in page1["events"]}
    ids2 = {e["event_id"] for e in page2["events"]}
    assert not (ids1 & ids2), "страницы не должны пересекаться"
    total = page1["total"]
    last = timeline.timeline(t["id"], cursor=total - 100, limit=100)
    assert len(last["events"]) == 100
    assert last["next_cursor"] is None


def test_timeline_pagination_beyond_total(prep):
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="r1")
    page = timeline.timeline(t["id"], cursor=500, limit=50)
    assert page["events"] == []
    assert page["total"] > 0


def test_timeline_kind_filter(prep):
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="r1")
    errors = timeline.timeline(t["id"], kind="errors")
    assert all(timeline._is_error(e) for e in errors["events"])


def test_compare_attempts_differs(prep):
    """compare показывает различия попыток: агент, статус, сводка."""
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="run-1")
    queue_service.append_history(t["id"], from_status="in_progress", to_status="open",
                                 actor="opencode", reason="не успел", run_id="run-1")
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="claude", reason="claim", run_id="run-2")
    queue_service.append_history(t["id"], from_status="in_progress", to_status="done",
                                 actor="claude", reason="готово", run_id="run-2")
    cmp = timeline.compare(t["id"], "run-1", "run-2")
    assert cmp["same"] is False
    fields = {d["field"] for d in cmp["differences"]}
    assert {"agent", "status"} <= fields
    assert cmp["left"]["attempt_id"] == "run-1"
    assert cmp["right"]["attempt_id"] == "run-2"


def test_compare_rejects_unknown_and_equal(prep):
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="run-1")
    with pytest.raises(ValueError):
        timeline.compare(t["id"], "nope", "run-1")
    with pytest.raises(ValueError):
        timeline.compare(t["id"], "run-1", "run-1")


def test_timeline_unknown_task_raises(prep):
    with pytest.raises(KeyError):
        timeline.timeline("no-such-task")


def test_timeline_schema_fields(prep):
    """Контракт ExecutionEvent: стабильные поля, schema_version."""
    t = _task()
    queue_service.append_history(t["id"], from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="r1")
    data = timeline.timeline(t["id"])
    assert data["schema_version"] == timeline.SCHEMA_VERSION
    for ev in data["events"]:
        for key in ("event_id", "type", "at", "actor", "task_id", "summary", "source"):
            assert key in ev


def test_api_timeline_endpoints(prep):
    """API-контракт: валидация, 404, повторный вызов идемпотентен."""
    from fastapi.testclient import TestClient
    from server import main
    client = TestClient(main.app)
    tid = _task()["id"]
    queue_service.append_history(tid, from_status="open", to_status="in_progress",
                                 actor="opencode", reason="claim", run_id="r1")
    r1 = client.get(f"/api/tasks/{tid}/timeline")
    assert r1.status_code == 200
    body = r1.json()
    assert body["task_id"] == tid and body["total"] >= 1
    # повторный вызов — тот же результат (idempotent GET)
    assert client.get(f"/api/tasks/{tid}/timeline").json() == body
    # курсор за пределами — пустая страница, не ошибка
    assert client.get(f"/api/tasks/{tid}/timeline?cursor=9999").json()["events"] == []
    # неизвестная задача — 404
    assert client.get("/api/tasks/no-such-task/timeline").status_code == 404
    # некорректный kind — 400
    assert client.get(f"/api/tasks/{tid}/timeline?kind=bogus").status_code == 400
    # attempts + compare через API
    assert client.get(f"/api/tasks/{tid}/attempts").json()["count"] == 1
    assert client.get(f"/api/tasks/{tid}/attempts/compare?left=r1&right=r1").status_code == 400
    assert client.get(f"/api/tasks/{tid}/attempts/compare?left=x&right=r1").status_code == 400
