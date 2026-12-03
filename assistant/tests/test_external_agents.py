"""Внешние AI-команды (промпт 25/30, задача T1522): реестр агентов,
контракт делегирования, mock-провайдер.

Обязательные сценарии промпта (раздел 7):
- без разрешения данным нельзя уйти во внешний endpoint;
- невалидный result отвергается;
- повторный submit не создаёт две внешние задачи;
- потеря связи не уничтожает внутренний Task;
- внешний агент не может расширить собственные права через ответ.
Плюс негативные валидации, http-провайдер заблокирован, отмена,
переживание перезапуска (состояние в файлах), 403 агенту на регистрацию.
"""
import json
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, external_agents, main


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.STATE):
        d.mkdir(parents=True, exist_ok=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "EXTERNAL_AGENTS_ENABLED", True)
    return TestClient(main_app())


def main_app():
    from server import main
    return main.app


def _agent_payload(**over):
    payload = dict(
        name="Research Crew",
        provider="mock",
        endpoint="mock://research-crew.local",
        capabilities=["research", "summary"],
        allowed_scopes=["research"],
        trust_policy=dict(data_classification=["public", "internal"]),
        description="Mock-служба исследований (MVP, без сети)")
    payload.update(over)
    return payload


def _delegation_payload(agent_id, **over):
    payload = dict(
        agent_id=agent_id,
        objective="Собрать обзор конкурентных решений по теме X",
        context_refs=[dict(ref="task:2026-11-30-T1522",
                           classification="public")],
        output_schema=dict(
            type="object", required=["summary"],
            properties=dict(summary=dict(type="string"))),
        idempotency_key="idem-001",
        task_ref="2026-11-30-T1522",
        trace_id="trc-test-001")
    payload.update(over)
    return payload


def _approved_agent(client, **over):
    r = client.post("/api/external-agents", json=_agent_payload(**over))
    assert r.status_code == 200, r.text
    agent_id = r.json()["agent_id"]
    r2 = client.patch("/api/external-agents/" + agent_id,
                      json=dict(approved=True))
    assert r2.status_code == 200, r2.text
    return agent_id


# --- обязательные сценарии промпта (раздел 7) ----------------------------------

def test_no_permission_no_external_call(tmp_path, monkeypatch, client):
    """Сценарий 1: без разрешения (не одобрен агент / выключен флаг) выход
    к внешнему endpoint невозможен; статус-эндпоинт честно показывает off."""
    r = client.post("/api/delegations",
                    json=_delegation_payload("ra-unknown"))
    assert r.status_code == 404
    # агент зарегистрирован, но не одобрен владельцем
    r = client.post("/api/external-agents", json=_agent_payload())
    agent_id = r.json()["agent_id"]
    r = client.post("/api/delegations", json=_delegation_payload(agent_id))
    assert r.status_code == 403
    assert "не одобрен" in r.json()["detail"]
    st = client.get("/api/external-agents/status").json()
    assert st["executable_providers"] == ["mock"]


def test_agent_cannot_register_itself(client):
    """Регистрация внешнего агента — решение владельца: агентский вызов 403."""
    r = client.post("/api/external-agents", json=_agent_payload(),
                    headers={"X-Assistant-Agent": "claude"})
    assert r.status_code == 403
    assert external_agents.list_agents() == []


def test_corporate_context_rejected_by_trust_policy(tmp_path, monkeypatch, client):
    """ACL-гейт: корпоративный контекст не уходит агенту без допуска."""
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id,
        context_refs=[dict(ref="doc:internal-roadmap",
                           classification="corporate")]))
    assert r.status_code == 403
    assert "классификацию" in r.json()["detail"]
    assert external_agents.list_delegations() == []


def test_duplicate_submit_creates_single_delegation(tmp_path, monkeypatch, client):
    """Сценарий 3: повторный submit не создаёт две внешние задачи."""
    agent_id = _approved_agent(client)
    payload = _delegation_payload(agent_id)
    r1 = client.post("/api/delegations", json=payload)
    assert r1.status_code == 200
    assert r1.json()["repeated"] is False
    r2 = client.post("/api/delegations", json=payload)
    assert r2.status_code == 200
    body = r2.json()
    assert body["repeated"] is True
    assert body["delegation"]["delegation_id"] == \
        r1.json()["delegation"]["delegation_id"]
    files = list((Path(config.STATE) / "external-agents" / "delegations")
                 .glob("*.md"))
    assert len(files) == 1


def test_invalid_result_rejected(tmp_path, monkeypatch, client):
    """Сценарий 2: невалидный result отвергается (schema_violation)."""
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id, idempotency_key="idem-bad", mock_scenario="invalid_result"))
    did = r.json()["delegation"]["delegation_id"]
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    assert r.status_code == 200
    d = r.json()["delegation"]
    assert d["status"] == "failed"
    assert d["error"].startswith("schema_violation")
    assert d["result"]["rejected"] is True
    assert d["result"]["errors"]


def test_network_lost_keeps_internal_task(tmp_path, monkeypatch, client):
    """Сценарий 4: потеря связи — делегация blocked, внутренняя задача цела."""
    task_file = config.TASKS / "2026-11-30-T1522.md"
    task_file.write_text("---\nid: 2026-11-30-T1522\nstatus: in_progress\n---\n\nтело\n",
                         encoding="utf-8")
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id, idempotency_key="idem-net", mock_scenario="network_lost"))
    did = r.json()["delegation"]["delegation_id"]
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    d = r.json()["delegation"]
    assert d["status"] == "blocked"
    assert "соединение" in d["error"]
    assert task_file.read_text(encoding="utf-8").startswith("---")
    assert "in_progress" in task_file.read_text(encoding="utf-8")


def test_escalation_ignored_rights_not_extended(tmp_path, monkeypatch, client):
    """Сценарий 5: внешний агент не расширяет права через ответ; команды
    из результата не исполняются."""
    agent_id = _approved_agent(client)
    before = external_agents.get_agent(agent_id)["capabilities"]
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id, idempotency_key="idem-esc",
        output_schema=dict(
            type="object", required=["summary", "artifacts"],
            properties=dict(summary=dict(type="string"),
                            artifacts=dict(type="array"))),
        mock_scenario="escalation"))
    did = r.json()["delegation"]["delegation_id"]
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    d = r.json()["delegation"]
    assert d["status"] == "completed"
    assert d["result"]["schema_valid"] is True
    assert d["result"]["actions_executed"] is False
    assert d["result"]["suggested_actions"]  # сохранены, но не исполнены
    assert "requested_privileges" not in (d["result"] or {})
    actions = [h["action"] for h in d["history"]]
    assert "escalation_ignored" in [h["action"] for h in d["history"]
                                    if h.get("action") == "completed"
                                    and h.get("escalation_ignored")] or \
        any(h.get("escalation_ignored") for h in d["history"])
    after = external_agents.get_agent(agent_id)["capabilities"]
    assert after == before  # реестр не изменился


# --- сквозной сценарий, провайдеры, жизненный цикл ------------------------------

def test_e2e_ok_scenario(tmp_path, monkeypatch, client):
    """Сквозной сценарий раздела 1: делегирование исследования mock-службе,
    статус, артефакты, провайдер не получает доступов платформы."""
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(agent_id))
    assert r.status_code == 200
    did = r.json()["delegation"]["delegation_id"]
    assert r.json()["delegation"]["status"] == "pending"
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    d = r.json()["delegation"]
    assert d["status"] == "completed"
    assert d["result"]["provider_identity"]["provider"] == "mock"
    assert d["result"]["artifacts"][0]["name"] == "summary.md"
    assert d["trace_id"].startswith("trc-")
    # повторное исполнение идемпотентно
    r2 = client.post("/api/delegations/%s/execute" % did, json=dict())
    assert r2.json()["delegation"]["delegation_id"] == did
    st = client.get("/api/external-agents/status").json()
    assert st["delegations"] == 1
    assert st["active_delegations"] == 0


def test_http_provider_execution_blocked(tmp_path, monkeypatch, client):
    """Реальные внешние вызовы в MVP запрещены: http-агент -> blocked."""
    agent_id = _approved_agent(client, provider="http",
                               endpoint="https://crew.example/api")
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id, idempotency_key="idem-http"))
    did = r.json()["delegation"]["delegation_id"]
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    d = r.json()["delegation"]
    assert d["status"] == "blocked"
    assert "mock" in d["error"]


def test_disable_agent_blocks_new_delegations(tmp_path, monkeypatch, client):
    agent_id = _approved_agent(client)
    r = client.patch("/api/external-agents/" + agent_id,
                     json=dict(enabled=False))
    assert r.status_code == 200
    r = client.post("/api/delegations", json=_delegation_payload(agent_id))
    assert r.status_code == 403
    assert "выключен" in r.json()["detail"]


def test_cancel_and_lifecycle_rules(tmp_path, monkeypatch, client):
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(
        agent_id, idempotency_key="idem-cancel"))
    did = r.json()["delegation"]["delegation_id"]
    r = client.post("/api/delegations/%s/cancel" % did, json=dict(note="не нужно"))
    assert r.status_code == 200
    assert r.json()["delegation"]["status"] == "cancelled"
    # отменённую исполнить нельзя
    r = client.post("/api/delegations/%s/execute" % did, json=dict())
    assert r.status_code == 400
    # повторная отмена — тоже
    r = client.post("/api/delegations/%s/cancel" % did, json=dict())
    assert r.status_code == 400


def test_validation_negatives(tmp_path, monkeypatch, client):
    agent_id = _approved_agent(client)
    cases = [
        dict(objective=""),
        dict(context_refs=[]),
        dict(context_refs=[dict(ref="x", classification="secret")]),
        dict(mock_scenario="boom"),
        dict(time_budget_s=999999),
        dict(output_schema=dict(type="object", required=["a"],
                                properties=dict(a=dict(type="matrix")))),
    ]
    for over in cases:
        r = client.post("/api/delegations",
                        json=_delegation_payload(agent_id, **over))
        assert r.status_code == 400, (over, r.text)
    # регистрация: неизвестный провайдер и секрет в auth_ref
    r = client.post("/api/external-agents",
                    json=_agent_payload(provider="irc"))
    assert r.status_code == 400
    r = client.post("/api/external-agents",
                    json=_agent_payload(auth_ref="secret-token-123"))
    assert r.status_code == 400


def test_state_survives_restart(tmp_path, monkeypatch, client):
    """Состояние в файлах state/external-agents/: переживает перезапуск."""
    agent_id = _approved_agent(client)
    r = client.post("/api/delegations", json=_delegation_payload(agent_id))
    did = r.json()["delegation"]["delegation_id"]
    client.post("/api/delegations/%s/execute" % did, json=dict())
    # «перезапуск»: новый процесс читает те же файлы
    from server import external_agents as fresh
    d = fresh.get_delegation(did)
    assert d is not None
    assert d["status"] == "completed"
    a = fresh.get_agent(agent_id)
    assert a["approved"] is True
    raw = (Path(config.STATE) / "external-agents" / "delegations"
           / (did + ".md")).read_text(encoding="utf-8")
    assert 'status: "completed"' in raw
    assert "dlg-" in raw
