"""Этап 03 (T515): структурированные результаты и Quality Engine v2.

Проверяются: L1-валидация по JSON Schema (встроенный валидатор), Result
Registry (категории, нормализация, реестр), Artifact Registry (происхождение,
sha256, целостность), Evidence Validator (резолв evidence_refs), Acceptance
Engine (success_criteria из Task), уровни проверки L1-L5 (required по риску
и категории, achieved по фактам, гейт verified), Independent Reviewer
(reviewe не совпадает с автором), Rework Controller (адресный возврат),
false_completion_rate в дашборде качества и API-эндпоинты.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, main, quality, results, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS):
        d.mkdir(parents=True)


def _minimal_result(**over):
    r = dict(schema_version="1.0", task_id="t", attempt_id="run-001",
             status="completed", outcome="verification_pending",
             summary="сделано")
    r.update(over)
    return r


# --- L1: JSON Schema ---------------------------------------------------------

def test_validate_result_ok_and_bad():
    assert results.validate_result(_minimal_result()) == []
    errs = results.validate_result(_minimal_result(schema_version="9.9"))
    assert len(errs) == 1 and "schema_version" in errs[0]
    r = _minimal_result()
    del r["summary"]
    assert any("summary" in e for e in results.validate_result(r))
    r = _minimal_result(extra="недопустимое поле")
    assert any("extra" in e for e in results.validate_result(r))
    r = _minimal_result(status="неизвестный")
    assert any("status" in e for e in results.validate_result(r))
    assert results.validate_result("не объект") == ["результат — объект"]


# --- Result Registry ---------------------------------------------------------

def test_save_and_read_result(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    store.update_task(t["id"], attempts=3)
    data = _minimal_result(category="audit")
    del data["attempt_id"]  # не задан: сервер возьмёт номер попытки из задачи
    r = results.save_result(t["id"], data, by="claude")
    assert r["task_id"] == t["id"]
    assert r["attempt_id"] == "run-003"  # из attempts задачи
    assert r["category"] == "audit"
    assert r["findings"] == []
    assert results.read_result(t["id"])["summary"] == "сделано"
    full = results.read_result_full(t["id"])
    assert full["meta"]["saved_by"] == "claude"
    reg = results.registry()
    assert len(reg) == 1 and reg[0]["task_id"] == t["id"]
    assert results.registry(category="development") == []
    assert results.registry(category="audit")[0]["category"] == "audit"
    with pytest.raises(ValueError):
        results.save_result(t["id"], _minimal_result(status="мусор"))


def test_result_version_updates_linked(tmp_path, monkeypatch):
    """assistant-012 (шаг 3): исправление обновляет связанную версию —
    meta.version растёт, supersedes указывает на заменённую попытку."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    r1 = results.save_result(t["id"], _minimal_result(attempt_id="run-001"))
    full1 = results.read_result_full(t["id"])
    assert full1["meta"]["version"] == 1
    assert full1["meta"]["supersedes"] is None
    # rework: новый прогон сохраняет результат заново
    r2 = results.save_result(t["id"],
                             _minimal_result(attempt_id="run-002",
                                             summary="исправлено"))
    full2 = results.read_result_full(t["id"])
    assert full2["meta"]["version"] == 2
    assert full2["meta"]["supersedes"] == "run-001"
    assert full2["result"]["summary"] == "исправлено"
    # в реестре по-прежнему один результат задачи (не россыпь)
    assert len(results.registry()) == 1


def test_save_result_normalizes_findings(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    r = results.save_result(t["id"], _minimal_result(findings=[
        dict(title="Проблема", severity="high"),
        dict(id="X1", title="Вторая"),
    ]))
    assert [f["id"] for f in r["findings"]] == ["F001", "X1"]
    assert r["findings"][0]["verification_status"] == "unverified"


# --- Artifact Registry -------------------------------------------------------

def test_artifacts_register_and_verify(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    a1 = results.register_artifact(t["id"], "log", content="лог прогона",
                                   origin="state/logs/x.log")
    assert a1["type"] == "log" and a1["size"] == len("лог прогона".encode())
    assert len(a1["sha256"]) == 64
    assert a1["origin"] == "state/logs/x.log"
    src = tmp_path / "report.md"
    src.write_text("отчёт", encoding="utf-8")
    a2 = results.register_artifact(t["id"], "report", path=src,
                                   origin="агент", note="итоговый отчёт")
    assert a2["type"] == "text"  # маппинг доменного вида на реестр §28
    arts = results.artifacts(t["id"])
    assert [a["id"] for a in arts] == [a1["id"], a2["id"]]
    assert results.verify_artifact(t["id"], a2["id"])
    # подмена содержимого файла — целостность нарушена
    Path(a2["path"]).write_text("подмена", encoding="utf-8")
    assert not results.verify_artifact(t["id"], a2["id"])
    with pytest.raises(ValueError):
        results.register_artifact(t["id"], "unknown", content="x")
    with pytest.raises(ValueError):
        results.register_artifact(t["id"], "log", path=src, content="x")
    with pytest.raises(ValueError):
        results.register_artifact(t["id"], "log")
    with pytest.raises(ValueError):
        results.register_artifact(t["id"], "file", path="/etc/passwd")


# --- Evidence Validator ------------------------------------------------------

def test_evidence_validator(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    a = results.register_artifact(t["id"], "test_run", content="12 passed")
    r = results.save_result(t["id"], _minimal_result(findings=[
        dict(id="F001", title="Тесты зелёные", severity="info",
             evidence_refs=[a["id"]]),
        dict(id="F002", title="Без доказательств"),
        dict(id="F003", title="Битая ссылка", severity="high",
             evidence_refs=["artifact-log-99"]),
    ]))
    ev = results.validate_evidence(t["id"], r)
    assert ev["findings"]["F001"] == "evidence_ok"
    assert ev["findings"]["F002"] == "unverified"
    assert ev["findings"]["F003"] == "evidence_failed"
    assert any("F003" in p and "artifact-log-99" in p
               for p in ev["problems"])
    ev0 = results.validate_evidence("2026-11-06-T999")
    assert ev0["problems"] == [] and ev0["findings"] == dict()


# --- Acceptance Engine -------------------------------------------------------

def test_acceptance_engine(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    store.update_task(t["id"], success_criteria=[
        "отчёт в чате", "тесты зелёные"])
    acc = results.acceptance(t["id"])
    assert acc["unmet"] == ["отчёт в чате", "тесты зелёные"]
    results.save_result(t["id"], _minimal_result(
        summary="Подготовлен отчёт в чате, тесты зелёные",
        checks=[dict(name="тесты зелёные", status="passed")]))
    acc = results.acceptance(t["id"])
    assert acc["covered"] and acc["unmet"] == []
    t2 = store.create_task(text="Без критериев")
    assert results.acceptance(t2["id"])["covered"]


# --- уровни L1-L5 ------------------------------------------------------------

def test_required_level(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    assert results.required_level(t["id"]) == "L2"  # риск normal
    results.save_result(t["id"], _minimal_result(category="audit"))
    assert results.required_level(t["id"]) == "L3"  # категория поднимает
    t2 = store.create_task(text="Рискованная")
    store.update_task(t2["id"], risk="critical")
    assert results.required_level(t2["id"]) == "L5"
    store.update_task(t2["id"], verify_level="L1")
    assert results.required_level(t2["id"]) == "L1"
    # verify_level из шаблона навыка (Skill определяет уровень, ТЗ этапа 03)
    store.update_task(t2["id"], skill="тест-навык", verify_level=None)
    store.ensure_skill("тест-навык", context="шаблон")
    sd = config.SKILLS / "тест-навык"
    sm = sd / "skill.md"
    sm.write_text(sm.read_text(encoding="utf-8").replace(
        "---\n", "---\nverify_level: L4\n", 1), encoding="utf-8")
    assert results.required_level(t2["id"]) == "L4"


def test_achieved_and_verified(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    assert results.achieved_level(t["id"]) is None
    a = results.register_artifact(t["id"], "report", content="доказательство")
    r = results.save_result(t["id"], _minimal_result(
        findings=[dict(id="F001", title="находка",
                       evidence_refs=[a["id"]])]))
    # script-проверок нет, находка с доказательством -> L3
    assert results.achieved_level(t["id"]) == "L3"
    v = results.verification(t["id"])
    assert v["required"] == "L2" and v["achieved"] == "L3"
    assert v["verified"] is True
    assert v["correctness"] == "not_claimed_by_engine"
    # требуемый уровень выше достигнутого — не verified
    store.update_task(t["id"], risk="high")  # требует L4
    assert results.verification(t["id"])["verified"] is False
    # L4: независимое ревью другим агентом
    cs = results.request_independent_review(t["id"], reviewer="opencode",
                                            by="owner")
    check_id = cs["checks"][-1]["id"]
    quality.set_result(t["id"], check_id, "passed", by="opencode")
    assert results.achieved_level(t["id"]) == "L4"
    # L5: human-одобрение
    hc = quality.add_check(t["id"], dict(type="human", title="одобрение"))
    quality.set_result(t["id"], hc[-1]["id"], "passed", by="owner")
    assert results.achieved_level(t["id"]) == "L5"
    assert results.verification(t["id"])["verified"] is True


def test_l3_blocked_by_missing_evidence(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    results.save_result(t["id"], _minimal_result(findings=[
        dict(id="F001", title="Без доказательств")]))
    # находка без ссылок: L3 не достигается, остаёмся на L2
    assert results.achieved_level(t["id"]) == "L2"


def test_check_evidence_on_result_read(client, monkeypatch):
    tid = client.post("/api/tasks", json={"text": "Сверить итог"}).json()["id"]
    endpoint = f"/api/tasks/{tid}/result"
    artifact = results.register_artifact(tid, "test_run", content="12 passed")
    ref = artifact["id"]
    check = dict(name="Прогон тестов", status="passed", evidence_refs=[ref])
    finding = dict(title="Результат прогона", evidence_refs=[ref])
    results.save_cli_result(tid, dict(structured_result=_minimal_result(
        category="audit", checks=[check, check], findings=[finding])))

    calls = []
    verify_file = results._artifact_intact

    def count(record):
        calls.append(record["id"])
        return verify_file(record)

    monkeypatch.setattr(results, "_artifact_intact", count)
    data = client.get(endpoint).json()
    assert calls == [ref]
    assert data["evidence"]["checks"] == ["evidence_ok", "evidence_ok"]
    assert data["evidence"]["artifacts"] == {ref: "intact"}
    assert data["verification"]["achieved"] == "L3"
    assert not data["verification"]["independent_review"]

    Path(artifact["path"]).write_text("changed", encoding="utf-8")
    changed = client.get(endpoint).json()
    assert changed["evidence"]["artifacts"] == {ref: "invalid"}
    assert changed["evidence"]["checks"] == ["evidence_failed", "evidence_failed"]
    assert changed["verification"]["achieved"] == "L2"
    assert not changed["verification"]["verified"]


@pytest.mark.parametrize("status,ref,level", [
    (None, None, "L2"), ("passed", None, "L2"), ("passed", "missing", "L2"),
    ("pending", "file", "L2"), ("failed", "file", "L2"), ("skipped", "file", "L2"),
    ("passed", "file", "L3"),
])
def test_l3_requires_observed_checks(tmp_path, monkeypatch, status, ref, level):
    _prep(tmp_path, monkeypatch)
    tid = store.create_task(text="Проверить результат")["id"]
    artifact = results.register_artifact(tid, "test_run", content="Запись проверки")
    refs = [artifact["id"]] if ref == "file" else [ref] if ref else []
    checks = [dict(name="Доставка", status=status, evidence_refs=refs)] if status else []
    results.save_result(tid, _minimal_result(category="audit", checks=checks))
    assert results.achieved_level(tid) == level
    if ref == "missing":
        assert results.validate_evidence(tid)["artifacts"] == {"missing": "missing"}


# --- Independent Reviewer ----------------------------------------------------

def test_independent_review_guard(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    results.save_result(t["id"], _minimal_result(), by="claude")
    with pytest.raises(ValueError):
        results.request_independent_review(t["id"], reviewer="claude")
    cs = results.request_independent_review(t["id"], reviewer="opencode")
    check = cs["checks"][-1]
    assert check["type"] == "agent" and check["reviewer"] == "opencode"
    with pytest.raises(ValueError):
        quality.set_result(t["id"], check["id"], "passed", by="claude")
    quality.set_result(t["id"], check["id"], "passed", by="opencode")
    assert quality.overview(t["id"])["checks"][-1]["status"] == "passed"


# --- Rework Controller -------------------------------------------------------

def test_rework_controller(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    results.save_result(t["id"], _minimal_result(findings=[
        dict(id="F001", title="А"), dict(id="F002", title="Б")]))
    store.update_task(t["id"], status="done", result="готово")
    with pytest.raises(ValueError):
        results.request_rework(t["id"], ["F999"])
    with pytest.raises(ValueError):
        results.request_rework(t["id"], [])
    results.request_rework(t["id"], ["F002"],
                           comment="не подтверждено источником",
                           by="opencode")
    full = results.read_result_full(t["id"])
    assert full["result"]["outcome"] == "needs_rework"
    assert full["rework_log"][-1]["finding_ids"] == ["F002"]
    assert full["rework_log"][-1]["by"] == "opencode"
    # обычная завершённая задача без аренды возвращается в очередь
    assert store.read_task(t["id"])["status"] == "open"
    # повторное сохранение результата сохраняет rework-историю
    results.save_result(t["id"], _minimal_result(), by="claude")
    assert results.read_result_full(t["id"])["rework_log"]


def test_rework_stage_uses_quality_cycle(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Этап")
    store.update_task(t["id"], stage_name="Этап X", status="done")
    results.save_result(t["id"], _minimal_result(findings=[
        dict(id="F001", title="Проблема", severity="high")]))
    results.request_rework(t["id"], ["F001"], comment="исправить")
    t2 = store.read_task(t["id"])
    assert t2["status"] == "open"
    assert t2["rework_count"] == 1
    assert "[rework] Адресная доработка" in "\n".join(t2.get("notes") or [])


# --- false_completion_rate ---------------------------------------------------

def test_false_completion_rate(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    from server import quality_dash
    assert quality_dash.dashboard()["false_completion_rate"] is None
    t1 = store.create_task(text="ок")
    checks = quality.add_check(t1["id"], dict(type="human", title="проверка"))
    quality.set_result(t1["id"], checks[-1]["id"], "passed", by="owner")
    store.update_task(t1["id"], status="done")
    t2 = store.create_task(text="переделка")
    quality.add_check(t2["id"], dict(type="human", title="проверка"))
    store.update_task(t2["id"], status="done", rework_count=1)
    d = quality_dash.dashboard()
    assert d["checked_done"] == 2
    assert d["false_completed"] == 1
    assert d["false_completion_rate"] == 0.5
    # непроверенная завершённая не попадает в знаменатель
    t3 = store.create_task(text="без проверок")
    store.update_task(t3["id"], status="done")
    d = quality_dash.dashboard()
    assert d["checked_done"] == 2 and d["false_completion_rate"] == 0.5


# --- API ---------------------------------------------------------------------

@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    return TestClient(main.app)


def test_api_result_endpoints(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    resp = client.post("/api/tasks/%s/result" % tid,
                       json=dict(result=_minimal_result(category="research"),
                                 by="claude"))
    assert resp.status_code == 200
    assert resp.json()["verification"]["required"] == "L3"
    resp = client.post("/api/tasks/%s/result" % tid,
                       json=dict(result=_minimal_result(status="мусор")))
    assert resp.status_code == 400
    resp = client.get("/api/tasks/%s/result" % tid)
    assert resp.status_code == 200
    assert resp.json()["acceptance"]["covered"] is True
    tid2 = client.post("/api/tasks", json=dict(text="Другая")).json()["id"]
    assert client.get("/api/tasks/%s/result" % tid2).status_code == 404
    resp = client.get("/api/results")
    assert resp.status_code == 200 and len(resp.json()["results"]) == 1


def test_api_artifacts_review_rework(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    client.post("/api/tasks/%s/result" % tid,
                json=dict(result=_minimal_result(findings=[
                    dict(id="F001", title="Проблема", severity="high")]),
                    by="claude"))
    resp = client.post("/api/tasks/%s/artifacts" % tid, json=dict(type="???"))
    assert resp.status_code == 400
    resp = client.post("/api/tasks/%s/artifacts" % tid,
                       json=dict(type="log", text="строка лога",
                                 origin="runtime", created_by="claude"))
    assert resp.status_code == 200, resp.text
    aid = resp.json()["id"]
    resp = client.get("/api/tasks/%s/artifacts" % tid)
    assert [a["id"] for a in resp.json()["artifacts"]] == [aid]
    resp = client.post("/api/tasks/%s/review" % tid,
                       json=dict(reviewer="claude"))
    assert resp.status_code == 400
    resp = client.post("/api/tasks/%s/review" % tid,
                       json=dict(reviewer="opencode"))
    assert resp.status_code == 200
    check_id = resp.json()["checks"][-1]["id"]
    resp = client.post("/api/tasks/%s/quality/%s/result" % (tid, check_id),
                       json=dict(status="passed", by="claude"))
    assert resp.status_code == 400
    resp = client.post("/api/tasks/%s/quality/%s/result" % (tid, check_id),
                       json=dict(status="failed",
                                 result="находка не подтверждена",
                                 by="opencode"))
    assert resp.status_code == 200
    resp = client.post("/api/tasks/%s/rework" % tid,
                       json=dict(finding_ids=["F001"], comment="переделать"))
    assert resp.status_code == 200
    assert resp.json()["result"]["outcome"] == "needs_rework"
    resp = client.post("/api/tasks/%s/rework" % tid,
                       json=dict(finding_ids=["F999"]))
    assert resp.status_code == 400


def test_quality_overview_includes_result_verification(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    client.post("/api/tasks/%s/result" % tid,
                json=dict(result=_minimal_result(), by="claude"))
    resp = client.get("/api/tasks/%s/quality" % tid)
    assert resp.status_code == 200
    v = resp.json()["result_verification"]
    assert v["correctness"] == "not_claimed_by_engine"
    assert v["achieved"] in ("L2", "L3")


# --- assistant-004: CLI-путь -> save_cli_result на release done --------------

def test_save_cli_result_minimal_contract(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    r = results.save_cli_result(
        t["id"], dict(result="готово, 12 находок", run_id="abc123"),
        agent="claude#1")
    assert r["attempt_id"] == "abc123"          # attempt_id = run_id попытки
    assert r["summary"] == "готово, 12 находок"
    assert r["status"] == "completed"
    full = results.read_result_full(t["id"])
    assert full["meta"]["saved_by"] == "claude#1"
    assert any("не передан агентом" in x for x in r["limitations"])


def test_save_cli_result_intent_requirements_and_constraints(tmp_path, monkeypatch):
    """assistant-004 (шаг 2): каждое существенное требование intent связано
    с проверкой (checks pending) или ограничением (limitations)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    store.update_task(t["id"], intent=dict(
        mode="execute", requirements=["тест зелёный", "дифф приложен"],
        constraints=["не коммитить"]))
    r = results.save_cli_result(t["id"], dict(result="готово"))
    assert [c["status"] for c in r["checks"]] == ["pending", "pending"]
    assert any("тест зелёный" in c["name"] for c in r["checks"])
    assert any("не коммитить" in x for x in r["limitations"])


def test_save_cli_result_registers_attempt_artifacts(tmp_path, monkeypatch):
    """assistant-004 приёмка: все ссылки на артефакты доступны и относятся
    к нужной попытке (sha256 проверяется)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    (config.LOGS / (t["id"] + ".log")).write_text(
        "шаг 1\nшаг 2\n", encoding="utf-8")
    (config.RUNTIME / (t["id"] + "-report.md")).write_text(
        "# Отчёт\n", encoding="utf-8")
    r = results.save_cli_result(t["id"], dict(result="готово"))
    assert len(r["artifacts"]) == 2
    arts = dict((str(a["id"]), a) for a in results.artifacts(t["id"]))
    for aid in r["artifacts"]:
        assert aid in arts
    # снапшот: содержимое артефакта соответствует файлам попытки
    t1 = store.read_artifact(t["id"], r["artifacts"][0])
    t2 = store.read_artifact(t["id"], r["artifacts"][1])
    assert "шаг 1" in str(t1.get("text") or "")
    assert "Отчёт" in str(t2.get("text") or "")


def test_save_cli_result_agent_contract_passthrough(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    raw = _minimal_result(
        category="development",
        checks=[dict(name="pytest зелёный", status="passed")])
    r = results.save_cli_result(
        t["id"], dict(result="готово", structured_result=raw),
        agent="claude", run_id="r009")
    assert r["category"] == "development"
    assert r["attempt_id"] == "r009"
    assert r["checks"][0]["status"] == "passed"
    assert results.validate_result(r) == []


def test_save_cli_result_contract_error_partial(tmp_path, monkeypatch):
    """assistant-004 (шаг 1): ошибка контракта — неполный результат, виден
    владельцу; правдоподобный JSON вместо доказательств не подставляется."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    raw = _minimal_result(schema_version="9.9")
    r = results.save_cli_result(
        t["id"], dict(result="готово", structured_result=raw), agent="claude")
    assert r["status"] == "partial"
    assert any("L1-валидация" in x for x in r["limitations"])
    import pathlib
    fp = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md"))
    assert "L1-валидацию" in fp.read_text(encoding="utf-8")


def test_add_review_findings_addressed_rework(tmp_path, monkeypatch):
    """assistant-004 приёмка: конкретное замечание → адресный rework без
    повторного исследования всей задачи; нумерация F00N продолжается,
    коллизии id отклоняются."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    results.save_cli_result(t["id"], dict(result="готово"))
    res = results.add_review_findings(
        t["id"], [dict(title="цифра 34 не сходится", severity="high")],
        by="opencode")
    assert [f["id"] for f in res["findings"]] == ["F001"]
    assert res["findings"][0]["verification_status"] == "unverified"
    out = results.request_rework(t["id"], ["F001"], comment="пересчитать")
    assert out["result"]["outcome"] == "needs_rework"
    res2 = results.add_review_findings(t["id"], [dict(title="второе")])
    assert [f["id"] for f in res2["findings"]] == ["F001", "F002"]
    with pytest.raises(ValueError):
        results.add_review_findings(
            t["id"], [dict(title="дубль", id="F001")])
    with pytest.raises(ValueError):
        results.request_rework(t["id"], ["F999"])


def test_release_done_saves_cli_result(client):
    """assistant-004: хук на release done — структурированный результат
    сохранён (attempt_id = run_id), артефакты попытки зарегистрированы."""
    tid = client.post("/api/tasks", json=dict(
        text="код правки", tags=["development"])).json()["id"]
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json=dict(agent="opencode")).json()["lease"]
    (config.LOGS / (tid + ".log")).write_text("шаги\n", encoding="utf-8")
    r = client.post(f"/api/tasks/{tid}/release", json=dict(
        agent="opencode", status="done", result="готово",
        run_id=lease["run_id"],
        structured_result=dict(schema_version="1.0",
                               summary="полный контракт")))
    assert r.status_code == 200
    data = client.get(f"/api/tasks/{tid}/result").json()
    assert data["result"]["attempt_id"] == lease["run_id"]
    assert data["result"]["artifacts"], "runtime-лог не зарегистрирован"
    assert data["verification"]["achieved"] is not None


def test_api_review_findings_endpoint(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json=dict(agent="opencode")).json()["lease"]
    client.post(f"/api/tasks/{tid}/release", json=dict(
        agent="opencode", status="done", result="готово",
        run_id=lease["run_id"]))
    r = client.post(f"/api/tasks/{tid}/review-findings", json=dict(
        findings=[dict(title="замечание ревьюера", severity="medium")]))
    assert r.status_code == 200
    assert r.json()["result"]["findings"][0]["id"] == "F001"
    # адресный rework по finding_id из ревью
    rw = client.post(f"/api/tasks/{tid}/rework", json=dict(
        finding_ids=["F001"], comment="исправить"))
    assert rw.status_code == 200
    assert rw.json()["result"]["outcome"] == "needs_rework"


# --- Промпт 02/30 (Proof of Work): waive / verify / evidence stale ----------

def test_waive_owner_only_and_audit(tmp_path, monkeypatch):
    """Право waive отсутствует — API отказывает; waive владельцем пишет
    reason и аудит (by, checked_at, событие)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    cs = quality.add_check(t["id"], dict(type="human", title="одобрение"))
    cid = cs[-1]["id"]
    # не-владелец не может прощать гейт
    with pytest.raises(PermissionError):
        quality.waive_check(t["id"], cid, "не нужно", by="claude")
    with pytest.raises(PermissionError):
        quality.waive_check(t["id"], cid, "не нужно", by="claude#1")
    # без причины — отказ
    with pytest.raises(ValueError):
        quality.waive_check(t["id"], cid, "  ", by="owner")
    # владелец прощает с причиной
    t2 = quality.waive_check(t["id"], cid, "риск принят, исправление не требуется",
                             by="owner")
    check = next(c for c in t2["quality"] if c["id"] == cid)
    assert check["status"] == "waived"
    assert check["by"] == "owner"
    assert "риск принят" in check["result"]
    assert check["checked_at"]
    assert "waived (владельцем)" in (config.LOGS / (t["id"] + ".log")).read_text(encoding="utf-8")
    # waived не блокирует завершение, но и не passed
    assert quality.blocking(t2) == []
    assert not quality.all_passed(t2)
    assert quality.all_resolved(t2)


def test_waive_unknown_check_and_disabled(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    with pytest.raises(KeyError):
        quality.waive_check(t["id"], "q-99", "причина", by="owner")
    monkeypatch.setattr(config, "QUALITY_ENABLED", False)
    with pytest.raises(PermissionError):
        quality.waive_check(t["id"], "q-1", "причина", by="owner")


def test_verify_evidence_stale(tmp_path, monkeypatch):
    """«Источник изменился после проверки — evidence stale»: изменение файла
    артефакта ломает sha256; POST verify понижает outcome до needs_rework,
    в том числе после независимого ревью (verified)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art_file = config.RUNTIME / "report.txt"
    art_file.write_text("первая версия", encoding="utf-8")
    art = results.register_artifact(t["id"], "file", path=str(art_file),
                                    attempt_id="run-001", scope="code")
    assert art["attempt_id"] == "run-001" and art["scope"] == "code"
    r = results.save_result(t["id"], _minimal_result(
        checks=[dict(name="тесты прошли", status="passed",
                     evidence_refs=[art["id"]])]), by="claude")
    # первый verify: артефакт цел — проблем нет, outcome не завышается
    out = results.verify_result(t["id"], by="system")
    assert out["problems"] == [] and out["lowered"] is False
    assert out["outcome"] == "completed_unverified"
    assert out["evidence"]["artifacts"][art["id"]] == "intact"
    # источник изменился после проверки — evidence stale
    art_file.write_text("изменённая версия", encoding="utf-8")
    out2 = results.verify_result(t["id"], by="system")
    assert out2["lowered"] is True
    assert out2["outcome"] == "needs_rework"
    assert any("целостность" in p for p in out2["problems"])
    meta = results.read_result_full(t["id"])["meta"]
    assert meta["last_verify"]["lowered"] is True and meta["last_verify"]["problems"]
    # повторный verify идемпотентен (уже needs_rework — не понижается дважды)
    out3 = results.verify_result(t["id"], by="system")
    assert out3["outcome"] == "needs_rework"


def test_verify_without_protocol_is_inconclusive(tmp_path, monkeypatch):
    """Агент написал «тесты прошли», но протокола (проверки/доказательств)
    нет — verified не выставляется, гейты остаются непройденными."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    store.update_task(t["id"], risk="high")
    results.save_result(t["id"], _minimal_result(
        summary="исправил баг, тесты прошли"), by="claude")
    v = results.verification(t["id"])
    assert v["verified"] is False
    assert v["correctness"] == "not_claimed_by_engine"
    # без findings/checks уровень не поднимается выше L1-L2
    assert v["achieved"] in (None, "L1", "L2")


def test_rework_cycle_limit_regular_task(tmp_path, monkeypatch):
    """Промпт 02/30 п.7: число rework-циклов обычной задачи ограничено —
    после max_rework автопереоткрытие прекращается."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    results.save_result(t["id"], _minimal_result(findings=[
        dict(id="F001", title="Проблема")]), by="claude")
    store.update_task(t["id"], status="done", assignee="")
    limit = quality.max_rework(t)
    for i in range(limit):
        results.request_rework(t["id"], ["F001"], comment="цикл %d" % i)
        store.update_task(t["id"], status="done", assignee="")
    # следующий rework не переоткрывает задачу
    out = results.request_rework(t["id"], ["F001"], comment="сверх предела")
    assert out["result"]["outcome"] == "needs_rework"
    assert store.read_task(t["id"])["status"] == "done"
    assert any("Предел доработок" in n
               for n in store.read_task(t["id"]).get("notes") or [])


def test_api_waive_outcome_evidence_verify(client):
    """API контракты: waive (403 не-владельцу), /outcome разделяет
    исполнение и проверку, /evidence показывает артефакты и статусы,
    /verify — серверная перевалидация."""
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    client.post("/api/tasks/%s/result" % tid,
                json=dict(result=_minimal_result(), by="claude"))
    resp = client.post("/api/tasks/%s/quality" % tid,
                       json=dict(type="human", title="одобрение"))
    assert resp.status_code == 200
    cid = resp.json()["checks"][-1]["id"]
    # право waive отсутствует — API отказывает
    resp = client.post("/api/tasks/%s/quality/%s/waive" % (tid, cid),
                       json=dict(reason="хочу", by="claude"))
    assert resp.status_code == 403
    # без причины — 400
    resp = client.post("/api/tasks/%s/quality/%s/waive" % (tid, cid),
                       json=dict(reason=" ", by="owner"))
    assert resp.status_code == 400
    # владелец прощает
    resp = client.post("/api/tasks/%s/quality/%s/waive" % (tid, cid),
                       json=dict(reason="риск принят владельцем", by="owner"))
    assert resp.status_code == 200
    assert resp.json()["quality"][-1]["status"] == "waived"
    # /outcome: исполнение и проверка раздельно
    resp = client.get("/api/tasks/%s/outcome" % tid)
    assert resp.status_code == 200
    body = resp.json()
    assert body["execution_status"] in ("open", "done")
    assert body["outcome"] == "completed_unverified"
    # независимое ревью не проводилось — verified движком не выставляется
    assert body["verification"]["independent_review"] is False
    # /evidence: реестр + статусы ссылок
    resp = client.get("/api/tasks/%s/evidence" % tid)
    assert resp.status_code == 200
    assert resp.json()["artifacts"] == []
    assert resp.json()["evidence"]["problems"] == []
    # /verify идемпотентен и не завышает outcome
    resp = client.post("/api/tasks/%s/verify" % tid, json=dict(by="system"))
    assert resp.status_code == 200
    assert resp.json()["outcome"] == "completed_unverified"
    assert resp.json()["problems"] == []
    # несуществующая задача — 404
    assert client.get("/api/tasks/nope/outcome").status_code == 404
    # старая задача без структурированного результата по-прежнему отображается
    tid2 = client.post("/api/tasks", json=dict(text="Без результата")).json()["id"]
    resp = client.get("/api/tasks/%s/outcome" % tid2)
    assert resp.status_code == 200 and resp.json()["outcome"] is None
    assert client.get("/api/tasks/%s/evidence" % tid2).status_code == 200


def test_comparison_and_conflicting_checks(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    task = store.create_task(text="Сверить доказательства")
    r = _minimal_result(summary="См. 2026-10-10-T99999 и https://example.org/test",
        checks=[dict(name="Сверка", status=status) for status in ["passed", "failed"]])
    for i in range(2):
        results.save_result(task["id"], dict(r, attempt_id="run-%d" % i))
    data = results.read_result_full(task["id"])
    assert data["versions"][-1]["text"] == r["summary"]
    info = results.assessment(task, data, {})
    assert len(info["warnings"]) == 2 and info["external"] == 1
    assert info["refs"] == [dict(id="2026-10-10-T99999", found=False)]
