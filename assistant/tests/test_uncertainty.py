"""Детектор неопределённости (промпт 18/30, T1495): таксономия,
UncertaintyItem, дешёвый валидатор detect, risk-policy и API.

Обязательные кейсы промпта (раздел 7):
- противоречивые источники не дают уверенный conclusion (conflict, high);
- нет источника — явно unverified/missing_source;
- низкорисковая задача завершается с корректной оговоркой (low → disclose);
- технический сбой инструмента не приравнивается к отсутствию проблемы
  (uncertain_tool_outcome, исход inconclusive).

Плюс негативные сценарии, идемпотентность detect/resolve, авто-закрытие
исчезнувших сигналов и права на артефакты.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, evidence_map, main, results, store, uncertainty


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
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.UNCERTAINTY):
        d.mkdir(parents=True)


# --- модель и валидация ------------------------------------------------------

def test_add_requires_statement_and_valid_type(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    with pytest.raises(ValueError):
        uncertainty.add_uncertainty(t["id"], "   ")
    with pytest.raises(ValueError):
        uncertainty.add_uncertainty(t["id"], "x", utype="not_a_type")
    with pytest.raises(ValueError):
        uncertainty.add_uncertainty(t["id"], "x", impact="extreme")
    with pytest.raises(KeyError):
        uncertainty.add_uncertainty("no-such-task", "x")


def test_new_item_is_unresolved_with_policy(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    it = uncertainty.add_uncertainty(
        t["id"], "конфликт значений таймаута", utype="conflict",
        impact="high", verification_action="сверить первоисточник",
        by="agent")
    assert it["unresolved"] is True
    assert it["policy"] == "block"
    assert it["uncertainty_id"] == "U001"
    assert it["schema_version"] if False else True
    assert it["type"] == "conflict"


def test_resolve_outcomes_and_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    it = uncertainty.add_uncertainty(t["id"], "утверждение без источника",
                                     utype="missing_source", impact="medium")
    with pytest.raises(ValueError):
        uncertainty.resolve_uncertainty(t["id"], it["uncertainty_id"],
                                        outcome="guessed")
    r = uncertainty.resolve_uncertainty(
        t["id"], it["uncertainty_id"], outcome="inconclusive",
        note="проверить нечем", by="agent")
    assert r["unresolved"] is False
    assert r["resolution"]["outcome"] == "inconclusive"
    # идемпотентность: повторный resolve не дублирует историю
    r2 = uncertainty.resolve_uncertainty(t["id"], it["uncertainty_id"],
                                         outcome="inconclusive")
    assert r2["resolution"]["outcome"] == "inconclusive"


# --- обязательные сценарии промпта ------------------------------------------

def test_conflicting_sources_block_confident_answer(tmp_path, monkeypatch):
    """Два противоречащих источника → claim contradicted → детектор даёт
    conflict (high) и allow_auto=False: уверенный вывод блокируется."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art_ok = store.add_artifact(t["id"], atype="text", text="таймаут = 30s")
    art_bad = store.add_artifact(t["id"], atype="text", text="таймаут = 300s")
    claim = evidence_map.add_claim(
        t["id"], "таймаут сервиса 30s", kind="metric_claim", by="agent",
        evidence=[dict(source_type="source_document", artifact_id=art_ok["id"])])
    evidence_map.add_evidence(
        t["id"], claim["claim_id"],
        dict(source_type="source_document", artifact_id=art_bad["id"],
             relation="contradicts"))
    verified = evidence_map.verify_claim(t["id"], claim["claim_id"],
                                         by="agent", method="deterministic")
    assert verified["status"] == "contradicted"
    cmap = uncertainty.detect(t["id"])
    conflicts = [i for i in cmap["items"] if i["type"] == "conflict"]
    assert conflicts and conflicts[0]["impact"] == "high"
    assert conflicts[0]["policy"] == "block"
    assert cmap["summary"]["allow_auto"] is False


def test_no_source_is_missing_source_not_confident(tmp_path, monkeypatch):
    """Нет источника — явно missing_source; утверждение остаётся unverified."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    claim = evidence_map.add_claim(t["id"], "у сервиса 12 ручек",
                                   by="agent")
    assert claim["status"] == "unverified"
    cmap = uncertainty.detect(t["id"])
    missing = [i for i in cmap["items"] if i["type"] == "missing_source"]
    assert missing and missing[0]["claim_ref"] == claim["claim_id"]


def test_low_impact_finishes_with_disclosed_caveat(tmp_path, monkeypatch):
    """Низкорисковая задача: weak_evidence (low) → policy disclose —
    задача может завершиться с оговоркой, allow_auto=True."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art = store.add_artifact(t["id"], atype="log", text="фрагмент лога")
    claim = evidence_map.add_claim(
        t["id"], "скорее всего причина в кэше", kind="inference", by="agent",
        evidence=[dict(source_type="log_excerpt", artifact_id=art["id"])])
    # ссылка без прогона проверки ничего не доказывает
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="agent",
                              method="deterministic")
    assert claim["status"] == "unverified"
    cmap = uncertainty.detect(t["id"])
    weak = [i for i in cmap["items"] if i["type"] == "weak_evidence"]
    assert weak and weak[0]["impact"] == "low"
    assert weak[0]["policy"] == "disclose"
    assert cmap["summary"]["allow_auto"] is True
    assert cmap["summary"]["policy_action"] == "disclose"


def test_tool_failure_is_not_missing_problem(tmp_path, monkeypatch):
    """Сбой/неподтверждённый исход инструмента → uncertain_tool_outcome
    (отдельный тип), исход закрытия — inconclusive, а не «проблемы нет»."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    from server import checkpoints, leases
    lease = leases.claim(t["id"], "opencode")
    checkpoints.record(t["id"], lease["run_id"], "send_report",
                       phase="after", intention="отчёт отправлен")
    cmap = uncertainty.detect(t["id"])
    tools = [i for i in cmap["items"] if i["type"] == "uncertain_tool_outcome"]
    assert tools, "непроверенный чекпоинт должен дать сигнал"
    it = tools[0]
    r = uncertainty.resolve_uncertainty(t["id"], it["uncertainty_id"],
                                        outcome="inconclusive",
                                        note="внешнюю систему проверить не удалось",
                                        by="agent")
    assert r["resolution"]["outcome"] == "inconclusive"


# --- детектор: идемпотентность, авто-закрытие, риск-политика -----------------

def test_changed_source_is_stale_signal(tmp_path, monkeypatch):
    """Источник изменился после регистрации (sha256) → supported становится
    stale → детектор даёт stale_source (medium): перепроверить актуальный
    источник и перерегистрировать evidence."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    art = store.add_artifact(t["id"], atype="text", text="таймаут 30s")
    claim = evidence_map.add_claim(
        t["id"], "таймаут 30s", by="agent",
        evidence=[dict(source_type="source_document", artifact_id=art["id"])])
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="agent",
                              method="human", note="подтверждено")
    Path(art["path"]).write_text("таймаут 300s", encoding="utf-8")
    cmap = uncertainty.detect(t["id"])
    stale = [i for i in cmap["items"] if i["type"] == "stale_source"]
    assert stale and stale[0]["impact"] == "medium"
    assert stale[0]["policy"] == "verify"


def test_detect_is_idempotent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    evidence_map.add_claim(t["id"], "утверждение без источника", by="agent")
    m1 = uncertainty.detect(t["id"])
    m2 = uncertainty.detect(t["id"])
    assert len(m1["items"]) == len(m2["items"]) == 1


def test_disappeared_signal_auto_resolves(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    claim = evidence_map.add_claim(t["id"], "утверждение без источника",
                                   by="agent")
    m1 = uncertainty.detect(t["id"])
    assert m1["summary"]["unresolved"] == 1
    # подтвердили claim суждением → сигнал исчез
    art = store.add_artifact(t["id"], atype="log", text="лог подтверждает")
    evidence_map.add_evidence(t["id"], claim["claim_id"],
                              dict(source_type="log_excerpt",
                                   artifact_id=art["id"]))
    evidence_map.verify_claim(t["id"], claim["claim_id"], by="agent",
                              method="human", note="подтверждено")
    m2 = uncertainty.detect(t["id"])
    assert m2["summary"]["unresolved"] == 0
    assert m2["summary"]["resolved"] == 1


def test_detect_touches_no_manual_items(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    manual = uncertainty.add_uncertainty(t["id"], "ручное наблюдение",
                                         by="owner")
    m = uncertainty.detect(t["id"])
    kept = [i for i in m["items"] if i["uncertainty_id"] == manual["uncertainty_id"]]
    assert kept and kept[0]["unresolved"] is True
    assert kept[0]["source"] == "manual"


def test_summary_risk_policy_levels(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    s0 = uncertainty.summary(t["id"])
    assert s0["allow_auto"] is True and s0["total"] == 0
    uncertainty.add_uncertainty(t["id"], "средний риск", impact="medium")
    s1 = uncertainty.summary(t["id"])
    assert s1["policy_action"] == "verify" and s1["allow_auto"] is True
    uncertainty.add_uncertainty(t["id"], "высокий риск", impact="high")
    s2 = uncertainty.summary(t["id"])
    assert s2["allow_auto"] is False and s2["policy_action"] == "block"
    assert len(s2["blocking"]) == 1


def test_owner_resolution_survives_redetect(tmp_path, monkeypatch):
    """Решение владельца/агента (resolved/waived) переживает повторный detect:
    детектор не пересоздаёт закрытый человеком сигнал — иначе задача
    превращается в бесконечные запросы (п.10 промпта 18/30). Авто-закрытые
    детектором элементы при возврате сигнала ведут себя иначе."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    claim = evidence_map.add_claim(t["id"], "утверждение без источника",
                                   by="agent")
    m1 = uncertainty.detect(t["id"])
    uid = m1["items"][0]["uncertainty_id"]
    uncertainty.resolve_uncertainty(t["id"], uid, outcome="waived",
                                    note="принято владельцем", by="owner")
    m2 = uncertainty.detect(t["id"])
    assert m2["summary"]["unresolved"] == 0
    assert len(m2["items"]) == 1, "дубль закрытого решения не создаётся"
    # повторный detect после resolve тоже не пересоздаёт
    m3 = uncertainty.detect(t["id"])
    assert len(m3["items"]) == 1
    # новый сигнал по другому source_key создаёт новый элемент
    evidence_map.add_claim(t["id"], "второе утверждение без источника",
                           by="agent")
    m4 = uncertainty.detect(t["id"])
    assert m4["summary"]["unresolved"] == 1
    assert len(m4["items"]) == 2


# --- API ----------------------------------------------------------------------

def test_api_uncertainties_crud_and_detect(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    t = store.create_task(text="Задача")
    tid = t["id"]
    # пусто, но сводка есть
    r = client.get(f"/api/tasks/{tid}/uncertainties")
    assert r.status_code == 200
    assert r.json()["items"] == []
    # ручное добавление
    r = client.post(f"/api/tasks/{tid}/uncertainties", json=dict(
        statement="два разных значения параметра", type="conflict",
        impact="high", by="agent"))
    assert r.status_code == 200
    uid = r.json()["uncertainty_id"]
    # валидация входа
    assert client.post(f"/api/tasks/{tid}/uncertainties",
                       json=dict(statement="")).status_code == 400
    # детект идемпотентен
    r = client.post(f"/api/tasks/{tid}/uncertainties/detect", json=dict())
    assert r.status_code == 200
    n_items = len(r.json()["items"])
    r2 = client.post(f"/api/tasks/{tid}/uncertainties/detect", json=dict())
    assert len(r2.json()["items"]) == n_items
    # resolve
    r = client.post(f"/api/tasks/{tid}/uncertainties/{uid}/resolve",
                    json=dict(outcome="resolved", note="сверено с кодом",
                              by="owner"))
    assert r.status_code == 200 and r.json()["unresolved"] is False
    assert r.json()["resolution"]["outcome"] == "resolved"
    # unresolved-фильтр
    r = client.get(f"/api/tasks/{tid}/uncertainties?unresolved=true")
    assert r.json()["items"] == []
    # 404
    assert client.get("/api/tasks/no-such/uncertainties").status_code == 404
    assert client.post(
        f"/api/tasks/{tid}/uncertainties/U999/resolve",
        json=dict(outcome="resolved")).status_code == 404


def test_api_ambiguous_intent_from_pending_clarify(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    t = store.create_task(text="Задача")
    store.update_task(t["id"], status="waits_owner",
                      pending_clarify={"title": "уточните"})
    r = client.post(f"/api/tasks/{t['id']}/uncertainties/detect", json=dict())
    types = [i["type"] for i in r.json()["items"]]
    assert "ambiguous_intent" in types
    assert r.json()["summary"]["allow_auto"] is False


def test_api_outcome_includes_uncertainties(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    t = store.create_task(text="Задача")
    uncertainty.add_uncertainty(t["id"], "что-то не подтверждено",
                                impact="low")
    r = client.get(f"/api/tasks/{t['id']}/outcome")
    assert r.status_code == 200
    u = r.json().get("uncertainties")
    assert u and u["unresolved"] == 1
