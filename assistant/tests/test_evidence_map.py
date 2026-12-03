"""Карта доказательств (промпт 17/30, T1494): claims, evidence, статусы,
verificaция связки claim→evidence, права доступа, карта из находок.

Обязательные кейсы промпта: ссылка есть, но ничего не доказывает (unverified);
источник устарел (stale); нет доступа к источнику — отказ без утечки; два
противоречащих источника (contradicted); markdown-ответ без claims работает
как раньше. Плюс негативные сценарии и идемпотентность verify.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, evidence_map, main, results, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS):
        d.mkdir(parents=True)


def _claim_with_artifact(tmp_path, monkeypatch, relation="supports",
                         access="agents", by="owner"):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art = store.add_artifact(t["id"], atype="log", text="тест прошёл",
                             created_by="claude", access=access)
    claim = evidence_map.add_claim(
        t["id"], "причина инцидента — деградация зависимости",
        kind="causal_link", by=by,
        evidence=[dict(source_type="log_excerpt", artifact_id=art["id"],
                       relation=relation)])
    return t, art, claim


# --- модель и статусы --------------------------------------------------------

def test_new_claim_is_unverified_even_with_refs(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art = store.add_artifact(t["id"], atype="log", text="фрагмент лога")
    claim = evidence_map.add_claim(t["id"], "утверждение", by="claude",
                                   evidence=[dict(source_type="log_excerpt",
                                                  artifact_id=art["id"])])
    assert claim["status"] == "unverified"
    assert claim["evidence_records"][0]["hash"] == art["sha256"]


def test_verify_deterministic_does_not_support(tmp_path, monkeypatch):
    # ссылка существует, но ничего не доказывает — unverified
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    out = evidence_map.verify_claim(t["id"], claim["claim_id"],
                                    by="owner", method="deterministic")
    assert out["status"] == "unverified"
    assert out["verification"]["facts"][0]["integrity"] == "intact"


def test_verify_human_and_llm_support(tmp_path, monkeypatch):
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    out = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                    method="human", note="подтверждаю по логу")
    assert out["status"] == "supported"
    assert out["verification"]["method"] == "human"
    out = evidence_map.add_evidence(
        t["id"], claim["claim_id"],
        dict(source_type="test_result", artifact_id=art["id"]), by="owner")
    # добавление нового источника сбрасывает статус на unverified
    assert out["status"] == "unverified"
    out = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                    method="llm")
    assert out["status"] == "supported"
    assert out["verification"]["llm"] is True  # LLM-оценка маркирована отдельно


def test_stale_source_after_verify(tmp_path, monkeypatch):
    # источник устарел: файл изменён после проверки
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                              method="human")
    Path(art["path"]).write_text("лог перезаписан", encoding="utf-8")
    out = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                    method="human")
    assert out["status"] == "stale"
    assert any("изменён" in p for p in out["verification"]["problems"])


def test_contradicted_by_two_sources(tmp_path, monkeypatch):
    # два противоречащих источника → contradicted
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    art2 = store.add_artifact(t["id"], atype="log", text="зависимость здорова")
    evidence_map.add_evidence(t["id"], claim["claim_id"],
                              dict(source_type="log_excerpt",
                                   artifact_id=art2["id"],
                                   relation="contradicts"), by="owner")
    out = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                    method="human")
    assert out["status"] == "contradicted"


def test_missing_source_is_stale_after_support(tmp_path, monkeypatch):
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                              method="human")
    Path(art["path"]).unlink()
    out = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                    method="human")
    assert out["status"] == "stale"


def test_verify_idempotent(tmp_path, monkeypatch):
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch)
    first = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                      method="human")
    second = evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                                       method="human")
    assert first["status"] == second["status"] == "supported"
    assert first["checked_at"] == second["checked_at"]


# --- права доступа -----------------------------------------------------------

def test_owner_artifact_rejects_agent_without_leak(tmp_path, monkeypatch):
    # нет доступа к источнику — отказ без утечки содержимого
    t, art, claim = _claim_with_artifact(tmp_path, monkeypatch, access="owner")
    with pytest.raises(PermissionError):
        evidence_map.add_claim(t["id"], "второе утверждение", by="claude",
                               evidence=[dict(source_type="log_excerpt",
                                              artifact_id=art["id"])])
    # добавленный владельцем owner-evidence агенту в превью не отдаётся
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="owner",
                              method="human")
    with pytest.raises(PermissionError):
        evidence_map.evidence_preview(claim["evidence_records"][0]["evidence_id"],
                                      viewer="agent")
    # карта для агента помечает restricted, содержимое не раскрывает
    m = evidence_map.claims_map(t["id"], include_owner=False)
    assert m["claims"][0]["effective_status"] == "stale"
    ev = m["claims"][0]["evidence"][0]
    assert not ev.get("excerpt") and not ev.get("text")


# --- карта из находок результата ---------------------------------------------

def test_map_from_findings_and_gaps(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art = store.add_artifact(t["id"], atype="text", text="доказательство")
    results.save_result(t["id"], dict(
        schema_version="1.0", task_id=t["id"], attempt_id="run-001",
        status="completed", outcome="verification_pending", summary="итог",
        findings=[
            dict(id="F001", title="с подтверждением", severity="low",
                 verification_status="confirmed", evidence_refs=[art["id"]]),
            dict(id="F002", title="без доказательств", severity="info",
                 verification_status="unverified", evidence_refs=[]),
        ]), by="claude")
    m = evidence_map.claims_map(t["id"])
    by_id = dict((c["claim_id"], c) for c in m["claims"])
    assert by_id["F:F001"]["status"] == "supported"
    # находка без доказательств — явный пробел (gap), не claim
    assert len(m["gaps"]) == 1 and m["gaps"][0]["claim_id"] == "F:F002"
    assert "F:F002" not in by_id
    # stale находки: артефакт изменён после сохранения
    Path(art["path"]).write_text("изменено", encoding="utf-8")
    m = evidence_map.claims_map(t["id"])
    assert dict((c["claim_id"], c) for c in m["claims"])[
        "F:F001"]["status"] == "stale"


def test_markdown_task_without_claims_unchanged(tmp_path, monkeypatch):
    # задача без claims: старые эндпоинты и markdown-ответ работают как раньше
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    t = store.create_task(text="Простая задача")
    store.append_note(t["id"], "markdown-отчёт")
    r = client.get("/api/tasks/%s/claims" % t["id"])
    assert r.status_code == 200
    assert r.json() == dict(task_id=t["id"], claims=[], gaps=[],
                            updated_at=None)
    r2 = client.get("/api/tasks/%s" % t["id"])
    assert r2.status_code == 200  # чтение задачи не сломано
    assert "Простая задача" in str(r2.json())
    r3 = client.post("/api/tasks/%s/result" % t["id"], json=dict(
        schema_version="1.0", status="completed",
        outcome="verification_pending", summary="ответ"))
    assert r3.status_code == 200  # старый контракт результата работает


# --- негативные сценарии -----------------------------------------------------

def test_negative_cases(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    with pytest.raises(ValueError):
        evidence_map.add_claim(t["id"], "   ")  # пустой текст
    with pytest.raises(ValueError):
        evidence_map.add_claim(t["id"], "текст", kind="неизвестный")
    with pytest.raises(ValueError):
        evidence_map.add_claim(t["id"], "текст",
                               evidence=[dict(source_type="чужой",
                                              artifact_id="a-1")])
    with pytest.raises(ValueError):
        evidence_map.add_claim(t["id"], "текст",
                               evidence=[dict(source_type="metric",
                                              artifact_id="a-999")])
    with pytest.raises(KeyError):
        evidence_map.add_claim("нет-такой", "текст")
    with pytest.raises(ValueError):
        evidence_map.verify_claim(t["id"], "C001", method="магия")
    with pytest.raises(KeyError):
        evidence_map.verify_claim(t["id"], "C999")


# --- API ---------------------------------------------------------------------

def test_api_claims_flow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    t = store.create_task(text="Задача")
    client.post("/api/tasks/%s/artifacts" % t["id"], json=dict(
        type="log", text="лог: деградация 5xx", created_by="claude"))
    r = client.post("/api/tasks/%s/claims" % t["id"], json=dict(
        text="причина — деградация зависимости", kind="causal_link",
        by="claude", evidence=[dict(source_type="log_excerpt",
                                    artifact_id="a-1")]))
    assert r.status_code == 200
    claim = r.json()
    assert claim["status"] == "unverified"
    # verify без суждения — unverified; с суждением — supported
    v1 = client.post("/api/claims/%s/verify" % claim["claim_id"],
                     json=dict(by="owner")).json()
    assert v1["status"] == "unverified"
    v2 = client.post("/api/claims/%s/verify" % claim["claim_id"],
                     json=dict(by="owner", method="human",
                               note="лог подтверждает")).json()
    assert v2["status"] == "supported"
    # evidence и preview
    ev = client.get("/api/claims/%s/evidence" % claim["claim_id"]).json()
    assert ev["evidence"][0]["integrity"] == "intact"
    pv = client.get("/api/evidence/%s/preview"
                    % ev["evidence"][0]["evidence_id"]).json()
    assert "деградация" in pv["excerpt"]
    # негативные API-коды
    assert client.get("/api/claims/C999/evidence").status_code == 404
    assert client.post("/api/claims/C999/verify", json=dict()).status_code == 404
    assert client.get("/api/evidence/E999/preview").status_code == 404
    assert client.get("/api/tasks/нет/claims").status_code == 404
    bad = client.post("/api/tasks/%s/claims" % t["id"], json=dict(text="x",
                      evidence=[dict(source_type="log_excerpt",
                                     artifact_id="нет")]))
    assert bad.status_code == 400
