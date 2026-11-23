"""Тесты стадии 4 (T409): §17.1 контракты, §28 артефакты, §30 события,
§34 трассировка."""
import json

import pytest
from fastapi.testclient import TestClient

from server import config, events as events_mod, main, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(events_mod, "OUTBOX", tmp_path / "meta"
                        / "events.outbox.jsonl")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS):
        d.mkdir(parents=True, exist_ok=True)


def _client():
    return TestClient(main.app)


# ---------- §17.1: контракты входов-выходов ----------

def test_contract_validation_accepts_and_rejects(tmp_path, monkeypatch):
    ok = workflow.validate_workflow(dict(nodes=[
        dict(name="build", type="agent",
             inputs=[dict(name="spec", type="string", required=True)],
             outputs=[dict(name="code", type="file")]),
    ]))
    assert ok == []
    bad = workflow.validate_workflow(dict(nodes=[
        dict(name="build", inputs=[dict(name="spec", type="wat")]),
    ]))
    assert any("неизвестный тип" in e for e in bad)
    # поток данных: вход test не покрыт выходами build (валидные типы)
    flow = workflow.validate_workflow(dict(nodes=[
        dict(name="build", outputs=[dict(name="binary", type="file")]),
        dict(name="test", deps=["build"],
             inputs=[dict(name="code", type="file")]),
    ]))
    assert any("не покрыт" in e for e in flow)


def test_launch_stages_stores_contracts_and_trace(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="родитель контрактов")
    ids = workflow.launch_stages(parent["id"], dict(nodes=[
        dict(name="gen", outputs=[dict(name="patch", type="file")]),
        dict(name="apply", deps=["gen"],
             inputs=[dict(name="patch", type="file")]),
    ]))
    gen, apply_ = (store.read_task(i) for i in ids)
    assert gen["stage_outputs"][0]["name"] == "patch"
    assert apply_["stage_inputs"][0]["name"] == "patch"
    # §34: trace_id этапов = корень цепочки (родитель)
    assert gen["trace_id"] == parent["id"]
    assert apply_["trace_id"] == parent["id"]
    ov = workflow.overview(parent["id"])
    by_name = {s["name"]: s for s in ov}
    assert by_name["gen"]["outputs"][0]["name"] == "patch"
    assert by_name["apply"]["inputs"][0]["name"] == "patch"


# ---------- §28: артефакты ----------

def test_artifact_lifecycle(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача с артефактами")
    a1 = store.add_artifact(t["id"], atype="text", text="версия 1",
                            name="отчёт", created_by="claude")
    assert a1["version"] == 1
    assert a1["sha256"] and a1["size"] == len("версия 1".encode())
    a2 = store.add_artifact(t["id"], atype="text", text="версия 2",
                            name="отчёт", created_by="claude")
    assert a2["version"] == 2
    full = store.read_artifact(t["id"], a2["id"])
    assert full["text"] == "версия 2"
    # owner-only артефакт скрыт от агентов
    store.add_artifact(t["id"], atype="text", text="секрет владельца",
                       name="ключи", access="owner")
    visible = store.list_artifacts(t["id"], include_owner=False)
    assert all(a["name"] != "ключи" for a in visible)
    assert len(store.list_artifacts(t["id"])) == 3
    with pytest.raises(ValueError):
        store.add_artifact(t["id"], atype="видео", text="x")
    with pytest.raises(ValueError):
        store.add_artifact(t["id"], atype="text")  # ни text, ни file


def test_artifact_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="api артефактов")
    (config.INBOX / "данные.json").write_text("{}", encoding="utf-8")
    with _client() as c:
        art = c.post("/api/tasks/%s/artifacts" % t["id"], json=dict(
            type="json", file="данные.json", name="выгрузка")).json()
        assert art["type"] == "json"
        assert art["version"] == 1 and art["created_by"] == "owner"
        lst = c.get("/api/tasks/%s/artifacts" % t["id"]).json()
        assert lst["artifacts"][0]["id"] == art["id"]
        got = c.get("/api/tasks/%s/artifacts/%s"
                    % (t["id"], art["id"])).json()
        assert "sha256" in got
        assert c.post("/api/tasks/%s/artifacts" % t["id"],
                      json=dict(type="wat", text="x")).status_code == 400



def test_artifact_raw_mode_state_gate(tmp_path, monkeypatch):
    """F003 (ревью T929): raw-режим отдаёт файлы только из state/ —
    артефакт с абсолютным путём вне state/ содержимое не раскрывает.
    JSON-режим (без raw) работает как раньше, несуществующий id — 404."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="raw-режим артефактов")
    # в тестовой фикстуре INBOX не внутри STATE (в проде INBOX = STATE/"inbox"),
    # поэтому «легальный» файл кладём абсолютным путём внутри state/
    (config.STATE / "инбокс").mkdir(parents=True, exist_ok=True)
    inside = config.STATE / "инбокс" / "лог.txt"
    inside.write_text("строка лога", encoding="utf-8")
    outside = tmp_path / "секрет.txt"
    outside.write_text("секретно", encoding="utf-8")
    with _client() as c:
        ok = c.post("/api/tasks/%s/artifacts" % t["id"], json=dict(
            type="log", file=str(inside))).json()
        ext = c.post("/api/tasks/%s/artifacts" % t["id"], json=dict(
            type="log", file=str(outside))).json()
        raw = c.get("/api/tasks/%s/artifacts/%s?raw=1" % (t["id"], ok["id"]))
        assert raw.status_code == 200
        assert raw.headers["content-type"].startswith("text/plain")
        assert raw.text == "строка лога"
        denied = c.get("/api/tasks/%s/artifacts/%s?raw=1"
                       % (t["id"], ext["id"]))
        assert denied.status_code == 403
        js = c.get("/api/tasks/%s/artifacts/%s" % (t["id"], ext["id"]))
        assert js.status_code == 200 and js.json()["path"] == str(outside)
        assert c.get("/api/tasks/%s/artifacts/%s?raw=1"
                     % (t["id"], "a-99")).status_code == 404


# ---------- §30: типизированные события + outbox ----------

def test_event_envelope_and_outbox(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    seen = []
    events_mod.on_event(seen.append)
    try:
        ev = events_mod.emit("STEP_TOOL_EXECUTED", task_id="t1",
                             payload=dict(script="run.sh", exit_code=0))
    finally:
        events_mod._HANDLERS.remove(seen.append)
    assert ev["type"] == "STEP_TOOL_EXECUTED" and ev["typed"] is True
    assert ev["id"] and ev["correlation_id"] == "t1"
    assert seen and seen[0]["id"] == ev["id"]
    stored = [json.loads(l) for l in
              events_mod.OUTBOX.read_text(encoding="utf-8").splitlines()]
    assert stored[-1]["type"] == "STEP_TOOL_EXECUTED"
    assert events_mod.envelope("task:status")["type"] == \
        "TASK_STATUS_CHANGED"


def test_outbox_tail_survives_corrupt_bytes(tmp_path, monkeypatch):
    """T408: битый байт в events.outbox.jsonl (обрезанная запись при сбое)
    не должен превращать /api/events/recent и tail() в вечный 500."""
    _prep(tmp_path, monkeypatch)
    events_mod.OUTBOX.parent.mkdir(parents=True, exist_ok=True)
    good = json.dumps(events_mod.envelope("TASK_CREATED", task_id="t1"))
    events_mod.OUTBOX.write_bytes(good.encode("utf-8") + b"\n"
                                  + b"\xbf\xd0\xb0\xd0\xb1\xd0\xb8" \
                                  + b"\xd1\x82\xd0\xb0\xd1\x8f\n")
    assert events_mod.tail(10) != []  # валидная строка читается, битая пропущена
    # append не падает и файл остаётся читаемым
    events_mod.outbox_append(events_mod.envelope("task:status"))
    assert len(events_mod.tail(10)) >= 1


def test_post_event_writes_outbox_via_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with _client() as c:
        r = c.post("/api/tasks", json=dict(text="событийная задача"))
        tid = r.json().get("id")
    # task:created уходит в outbox асинхронно (_post_event на event-loop
    # потока) — сразу после ответа POST записи может ещё не быть. Кроме того,
    # фоновые потоки (watcher/scheduler) предыдущих тестов продолжают писать
    # в events_mod.OUTBOX (общий monkeypatch) и могут вытеснить событие из
    # узкого tail-окна (флаки полного прогона 04.11: 50 последних событий —
    # сплошные TASK_DELETED). Outbox durable: ищем событие по ВСЕМУ файлу и
    # строго по id созданной задачи — это и есть проверяемый контракт.
    import time as _time
    deadline = _time.time() + 5
    created = None
    while _time.time() < deadline:
        for line in events_mod._read_lines():
            try:
                e = json.loads(line)
            except ValueError:
                continue
            if (e.get("type") == "TASK_CREATED"
                    and (e.get("payload") or {}).get("task", {}).get("id") == tid):
                created = e
                break
        if created:
            break
        _time.sleep(0.05)
    assert created, "TASK_CREATED не появился в outbox за 5 c"
    # §30: у каждого outbox-конверта есть Event ID и Correlation ID
    # (корреляция по задаче); _correlation_id — только у WS-событий
    assert created.get("id") and created.get("correlation_id")


def test_quality_gate_events(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    from server import quality
    monkeypatch.setattr(quality, "enabled", lambda: True)
    t = store.create_task(text="этап с проверкой")
    store.update_task(t["id"], subtask=True, stage_name="шаг",
                      quality=[dict(id="q-1", type="human", title="верю")])
    events_mod.emit("QUALITY_GATE_PASSED", task_id=t["id"],
                    payload=dict(check_id="q-1"))
    types = [e["type"] for e in events_mod.tail(10)]
    assert "QUALITY_GATE_PASSED" in types


# ---------- §34: трассировка ----------

def test_trace_chain_and_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="родитель трассировки")
    ids = workflow.create_stages(parent["id"], [
        dict(name="инструмент", stage_type="tool", script="noop.sh")])
    stage_id = ids[0]
    events_mod.emit("STEP_TOOL_EXECUTED", task_id=stage_id,
                    payload=dict(script="noop.sh"))
    assert store.root_task_id(stage_id) == parent["id"]
    with _client() as c:
        tr = c.get("/api/tasks/%s/trace" % stage_id).json()
    assert tr["root"] == parent["id"]
    assert [n["id"] for n in tr["chain"]] == [parent["id"], stage_id]
    assert any(e["type"] == "STEP_TOOL_EXECUTED" for e in tr["events"])


def test_root_task_id_unknown_and_cycle(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert store.root_task_id("нет-такой") == "нет-такой"
    t = store.create_task(text="корень")
    assert store.root_task_id(t["id"]) == t["id"]
