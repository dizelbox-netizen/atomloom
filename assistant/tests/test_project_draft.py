"""Проект из результата одним действием (промпт 30/30, T1516).

Обязательные кейсы промпта (раздел 7): повторное confirm не создаёт второй
проект; отклонённая рекомендация не добавляется как одобренная задача;
частичный сбой оставляет явный статус и путь восстановления; источник
доступен из каждой новой Task; отсутствие Goal Engine не блокирует MVP на
родительской Task. Плюс E2E на отчёте с 3 рекомендациями (1 confirmed,
1 refuted, 1 unverified) — автоматически включается только разрешённая часть.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, main, project_draft, results, store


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


def _audit_task(tmp_path, monkeypatch, findings=None, next_actions=None,
                outcome="completed_unverified"):
    """Завершённая задача-исследование со структурированным отчётом."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Аудит OMS: рекомендации по надёжности",
                          tags=["audit"])
    store.update_task(t["id"], status="done",
                      result="аудит завершён, 3 рекомендации")
    contract = dict(
        category="audit", status="completed", outcome=outcome,
        summary="Повысить надёжность обработки заказов",
        findings=findings if findings is not None else [
            dict(id="F001", title="Добавить ретраи в шлюз оплаты",
                 severity="high", verification_status="confirmed",
                 details="3 инцидента из-за таймаутов"),
            dict(id="F002", title="Удвоить лимит очереди",
                 severity="medium", verification_status="refuted",
                 details="проверка не воспроизвела проблему"),
            dict(id="F003", title="Настроить алерт по лагу",
                 severity="medium", verification_status="unverified",
                 details="требует проверки владельцем"),
        ],
        next_actions=next_actions or ["Собрать встречу по результатам"],
        limitations=["данные за один день"],
    )
    results.save_result(t["id"], contract, by="claude")
    return t


def _node_edit(key, decision):
    return dict(key=key, decision=decision)


# --- draft: классификация рекомендаций ---------------------------------------

def test_draft_classifies_findings(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    by_key = dict((n["origin"] + ":" + (n.get("provenance") or dict()).get("finding_id", ""), n)
                  for n in draft["task_nodes"])
    assert by_key["finding:F001"]["decision"] == "approved"
    assert by_key["finding:F002"]["decision"] == "excluded"
    assert by_key["finding:F003"]["decision"] == "proposed"
    # следующий шаг предлагается, но не утверждается сам
    assert all(n["decision"] != "approved" for n in draft["task_nodes"]
               if n["origin"] == "next_action")
    # provenance сохранён (ТЗ п.8)
    p = by_key["finding:F001"]["provenance"]
    assert p["source_task"] == t["id"]
    assert p["source_result_hash"]
    assert draft["source_attempt"]


def test_preview_requires_structured_result(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача без контракта")
    with pytest.raises(ValueError):
        project_draft.build_draft(t["id"])


def test_preview_is_deterministic(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    d1 = project_draft.build_draft(t["id"])
    d2 = project_draft.build_draft(t["id"])
    assert d1["draft_id"] == d2["draft_id"]
    assert d1["idempotency_key"] == d2["idempotency_key"]


# --- confirm: создание проекта ------------------------------------------------

def test_confirm_creates_parent_and_stages(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    # владелец явно одобряет unverified-рекомендацию F003 (proposed -> approved)
    out = project_draft.confirm_draft(t["id"], dict(
        draft_id=draft["draft_id"],
        nodes=[_node_edit(draft["task_nodes"][2]["key"], "approved")]))
    parent_id = out["parent"]["id"]
    parent = store.read_task(parent_id)
    assert parent is not None and parent.get("parent") is None
    stage_ids = out["stages"]
    assert len(stage_ids) == 2  # F001 (approved) + F003 (одобрена владельцем)
    texts = [store.read_task(s)["text"] for s in stage_ids]
    # refuted F002 не стала задачей; unverified F003 вошла только по решению
    joined = "\n".join(texts)
    assert "Удвоить лимит очереди" not in joined
    assert "Настроить алерт по лагу" in joined
    # источник доступен из каждой новой Task (ТЗ п.8 и раздел 7)
    for txt in texts:
        assert "Источник: находка" in txt and t["id"] in txt
    # ConversionRun зарегистрирован и подтверждён
    runs = project_draft.list_runs(source_task=t["id"])
    assert len(runs) == 1 and runs[0]["status"] == "confirmed"
    assert runs[0]["created_task_ids"] == stage_ids


def test_confirm_does_not_touch_workflow_children_of_source(tmp_path, monkeypatch):
    # исходная задача остаётся нетронутой, проект — отдельный родитель
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    out = project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    assert out["parent"]["id"] != t["id"]
    assert (store.read_task(t["id"]).get("children") or []) == []


# --- идемпотентность и дубли --------------------------------------------------

def test_repeat_confirm_returns_same_project(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    out1 = project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    out2 = project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    assert out2["reused"] is True
    assert out2["run"]["parent_id"] == out1["parent"]["id"]
    # второй проект не создан
    runs = project_draft.list_runs(source_task=t["id"], status="confirmed")
    assert len(runs) == 1


def test_duplicate_project_is_detected(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    # повторная конвертация того же источника видна как дубль ещё на preview
    d2 = project_draft.build_draft(t["id"])
    assert any(m.get("match") == "source" for m in d2["duplicates"])
    # тот же источник перехватывает идемпотентность — reused, без нового проекта
    out = project_draft.confirm_draft(t["id"], dict(draft_id=d2["draft_id"]))
    assert out["reused"] is True
    # другой источник с той же целью — семантический дубль, confirm
    # отклоняется без явного подтверждения (ТЗ п.6)
    t2 = store.create_task(text="Аудит OMS: рекомендации по надёжности (повтор)",
                           tags=["audit"])
    store.update_task(t2["id"], status="done")
    contract = results.read_result(t["id"])
    results.save_result(t2["id"], contract, by="claude")
    d3 = project_draft.build_draft(t2["id"])
    assert any(m.get("match") == "goal" for m in d3["duplicates"])
    with pytest.raises(ValueError) as e:
        project_draft.confirm_draft(t2["id"], dict(draft_id=d3["draft_id"]))
    assert "уже существует" in str(e.value)


def test_refuted_cannot_be_approved(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    refuted = next(n for n in draft["task_nodes"]
                   if n["verification_status"] == "refuted")
    with pytest.raises(ValueError):
        project_draft.confirm_draft(t["id"], dict(
            draft_id=draft["draft_id"],
            nodes=[_node_edit(refuted["key"], "approved")]))


def test_unknown_node_edit_rejected(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    with pytest.raises(ValueError):
        project_draft.confirm_draft(t["id"], dict(
            draft_id=draft["draft_id"],
            nodes=[_node_edit("no-such-key", "approved")]))


# --- частичный сбой и восстановление -----------------------------------------

def test_partial_failure_leaves_clear_status(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    from server import workflow
    real = workflow.create_stages
    calls = []

    def flaky(parent_id, specs):
        calls.append(parent_id)
        real(parent_id, specs[:1])  # один этап успел создаться
        raise RuntimeError("storage exploded mid-flight")

    monkeypatch.setattr(project_draft.workflow, "create_stages", flaky)
    with pytest.raises(RuntimeError):
        project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    runs = project_draft.list_runs(source_task=t["id"])
    assert len(runs) == 1 and runs[0]["status"] == "failed"
    assert runs[0]["error"]
    # родитель и частично созданный этап закрыты (компенсация),
    # частичный проект не висит открытым
    parent = store.read_task(runs[0]["parent_id"])
    assert parent["status"] == "dropped"
    for sid in parent.get("children") or []:
        assert store.read_task(sid)["status"] == "dropped"
    # восстановление: ретрай тем же ключом создаёт проект заново
    monkeypatch.setattr(project_draft.workflow, "create_stages", real)
    out = project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    assert out["reused"] is False and out["run"]["status"] == "confirmed"


def test_source_hash_change_blocks_confirm(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    # источник изменился после preview — подтверждение отклоняется честно
    data = results.read_result_full(t["id"])
    data["result"]["summary"] = "другая цель"
    results.save_result(t["id"], data["result"], by="review")
    with pytest.raises(ValueError):
        project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))


def test_no_goal_engine_needed(tmp_path, monkeypatch):
    # MVP: проект = родительская Task + этапы; ни Project Store, ни Goal
    # Engine, ни workflow.json не требуются
    t = _audit_task(tmp_path, monkeypatch)
    draft = project_draft.build_draft(t["id"])
    out = project_draft.confirm_draft(t["id"], dict(draft_id=draft["draft_id"]))
    parent = store.read_task(out["parent"]["id"])
    assert parent.get("kind") == "normal"
    assert not (config.SKILLS / "projects").exists()
    assert len(out["stages"]) == 1


# --- E2E: API-сценарий на отчёте с 3 рекомендациями ---------------------------

def test_api_e2e_three_recommendations(tmp_path, monkeypatch):
    t = _audit_task(tmp_path, monkeypatch)  # 1 confirmed, 1 refuted, 1 unverified
    client = TestClient(main.app)
    r = client.post("/api/tasks/%s/to-project/preview" % t["id"])
    assert r.status_code == 200
    draft = r.json()
    approved = [n for n in draft["task_nodes"] if n["decision"] == "approved"]
    proposed = [n for n in draft["task_nodes"] if n["decision"] == "proposed"]
    excluded = [n for n in draft["task_nodes"] if n["decision"] == "excluded"]
    assert len(approved) == 1 and len(proposed) == 2 and len(excluded) == 1
    # подтверждение владельца с одобрением proposed-алерта
    edits = [_node_edit(proposed[0]["key"], "approved")]
    r2 = client.post("/api/tasks/%s/to-project/confirm" % t["id"],
                     json=dict(draft_id=draft["draft_id"], nodes=edits,
                               title="Надёжность OMS", by="owner"))
    assert r2.status_code == 200
    out = r2.json()
    assert out["run"]["status"] == "confirmed"
    # повторный confirm — тот же проект, второй не создан
    r3 = client.post("/api/tasks/%s/to-project/confirm" % t["id"],
                     json=dict(draft_id=draft["draft_id"]))
    assert r3.status_code == 200 and r3.json()["reused"] is True
    # сохранённый черновик читается по id (предпросмотр после обновления)
    r4 = client.get("/api/project-drafts/%s" % draft["draft_id"])
    assert r4.status_code == 200 and r4.json()["status"] == "confirmed"


def test_api_negative_paths(tmp_path, monkeypatch):
    client = TestClient(main.app)
    assert client.post("/api/tasks/2026-01-01-T999/to-project/preview").status_code == 404
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Без результата")
    assert client.post("/api/tasks/%s/to-project/preview" % t["id"]).status_code == 400
    assert client.post("/api/tasks/%s/to-project/confirm" % t["id"],
                       json=dict(draft_id="nope")).status_code == 400
    assert client.get("/api/project-drafts/nope").status_code == 404
