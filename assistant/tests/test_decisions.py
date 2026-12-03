"""Тесты реестра решений (промпт 20/30, волна P0, T1496).

Обязательные сценарии промпта (раздел 7): отклонённое решение найдено при
повторной формулировке; нет прав на проект → нет доступа к решению;
изменённые условия → новое предложение при сохранённом старом решении;
AI не может утвердить нормативное решение от имени владельца.
Плюс негативные валидации, история и связка propose-revisit.
"""
import pytest

from server import config, decisions


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    (tmp_path / "knowledge").mkdir(parents=True)


# --- создание и валидация -----------------------------------------------------

def test_create_accepted_owner_decision(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = decisions.create(dict(
        scope="project:oms", decision_type="accepted",
        topic="Кэширование постингов", problem="Нужен быстрый кэш статусов",
        alternatives=["Redis", "memcached"], choice="memcached",
        reason="Redis не даёт выигрыша при текущей нагрузке",
        service="oms-core", code_ref="server/cache.py", actor="owner"),
        actor="owner")
    assert e["kind"] == "decision"
    assert e["decision_type"] == "accepted"
    assert e["status"] == "validated"
    assert e["topic_norm"]  # нормализованный ключ похожести записан
    back = decisions.get(e["id"])
    assert back["choice"] == "memcached"
    assert "Почему" in back["body"]


def test_create_validation_errors(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", topic="x", reason="y"))
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="нет",
                              topic="x", reason="y"))
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="accepted",
                              topic="x", reason="y"))  # нет choice
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="rejected",
                              topic="x", reason="y", decided_by="owner"))
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="rejected",
                              topic="x", reason="y", revisit_if="если p99 > 200мс"))
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="accepted",
                              topic="x", reason="y", choice="z",
                              alternatives="не-список"))


def test_exception_requires_valid_until(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        decisions.create(dict(scope="project:oms", decision_type="exception",
                              topic="Лимит выше нормы", reason="распродажа",
                              choice="лимит 10000"))
    e = decisions.create(dict(scope="project:oms", decision_type="exception",
                              topic="Лимит выше нормы", reason="распродажа",
                              choice="лимит 10000",
                              valid_until="2030-01-01T00:00:00+00:00"),
                         actor="owner")
    assert e["status"] == "validated"


# --- обязательный сценарий 1: отклонённое найдено при повторной формулировке --

def test_rejected_found_on_rephrase(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    decisions.create(dict(
        scope="project:oms", decision_type="rejected",
        topic="Отказ от Redis", problem="Предложен Redis для кэша",
        rejected_options=["Redis"], choice="остаться на memcached",
        reason="дополнительная инфраструктура не окупается",
        decided_by="owner", revisit_if="p99 кэша выше 200мс стабильно"),
        actor="owner")
    hits = decisions.search(scope="project:oms",
                            query="давайте используем redis для кэширования",
                            actor="owner")
    assert hits, "отклонённое решение должно находиться по повторной формулировке"
    top = hits[0]
    assert top["already_decided"] is True
    assert "revisit_if" in top
    assert "memcached" in (top.get("body") or "") + (top.get("reason") or "")


# --- обязательный сценарий 2: нет прав на проект → нет доступа ----------------

def test_project_acl_blocks_other_actor(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = decisions.create(dict(
        scope="project:alpha", decision_type="accepted",
        topic="Схема шардирования", choice="по заказу", reason="равномерность",
        acl=["owner", "alice"]), actor="owner")
    assert decisions.get(e["id"], actor="bob") is None
    assert decisions.get(e["id"], actor="alice") is not None
    assert decisions.get(e["id"], actor="owner") is not None
    assert decisions.search(scope="project:alpha", query="шардирование",
                            actor="bob") == []
    with pytest.raises(PermissionError):
        decisions.history(e["id"], actor="bob")


# --- обязательный сценарий 3: изменённые условия → предложение, старое цело ---

def test_changed_conditions_create_revisit_proposal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    old = decisions.create(dict(
        scope="project:oms", decision_type="rejected",
        topic="Отказ от Redis", reason="нет выигрыша", choice="memcached",
        decided_by="owner", revisit_if="p99 кэша выше 200мс"), actor="owner")
    proposal = decisions.propose_revisit(
        old["id"], dict(conditions="p99 кэша стабильно 350мс после роста RPS",
                        reason="условие revisit_if выполнено"),
        actor="agent")
    # предложение — новая proposed-запись, связанная со старым решением
    assert proposal["decision_type"] == "proposed"
    assert proposal["status"] == "proposed"
    assert proposal["revisits"] == old["id"]
    # старое решение не изменилось
    back = decisions.get(old["id"])
    assert back["decision_type"] == "rejected"
    assert back["status"] == "rejected"
    h = decisions.history(old["id"], actor="owner")
    actions = [r["action"] for r in h["history"]]
    assert "revisit-proposed" in actions
    assert any(r["id"] == proposal["id"] for r in h["revisions"])
    with pytest.raises(ValueError):
        decisions.propose_revisit(old["id"], dict(), actor="owner")


# --- обязательный сценарий 4: AI не утверждает нормативное решение ------------

def test_agent_cannot_accept_normative_decision(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # агент запрашивает сразу принятое (нормативное) решение — запись
    # принудительно сохраняется как proposed
    e = decisions.create(dict(
        scope="global", decision_type="accepted", normative=True,
        topic="Хранить ПДн только в зашифрованных бэкапах",
        choice="включить шифрование бэкапов", reason="требование безопасности"),
        actor="agent")
    assert e["decision_type"] == "proposed"
    assert e["status"] == "proposed"
    # владелец подтверждает штатным решением по записи
    validated = config and None  # noqa: F841 — читаемость ниже
    from server import knowledge
    v = knowledge.decide(e["id"], "validate", by="owner")
    assert v["status"] == "validated"


# --- история и совместимость ---------------------------------------------------

def test_history_versions_and_restart_persistence(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = decisions.create(dict(scope="project:oms", decision_type="accepted",
                              topic="Выбор очереди", choice="Kafka",
                              reason="уже в эксплуатации"), actor="owner")
    decisions.propose_revisit(e["id"], dict(conditions="квоты Kafka исчерпаны"),
                              actor="agent")
    # «перезапуск»: чтение из файлов заново (модуль не держит кэша)
    h = decisions.history(e["id"], actor="owner")
    assert h["entry"]["version"] >= 2  # annotate bumped version
    assert h["entry"]["history"][0]["action"] == "created"
    assert len(h["revisions"]) == 1
    assert h["revisions"][0]["status"] == "proposed"


def test_search_no_filter_lists_all_visible(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    decisions.create(dict(scope="project:oms", decision_type="accepted",
                          topic="Выбор очереди", choice="Kafka", reason="знакомо"),
                     actor="owner")
    hits = decisions.search(actor="owner")
    assert len(hits) == 1
    assert hits[0]["topic"] == "Выбор очереди"


# --- интеграция: пользовательский сценарий промпта через HTTP API --------------
# «В проекте отказались от Redis. Через месяц другой агент предлагает его
# снова; реестр находит решение, объясняет отказ и проверяет, изменились
# ли условия» — изолированный state, без production.

def test_api_redis_scenario_end_to_end(tmp_path, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main

    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    with TestClient(main.app) as c:
        # месяц назад: владелец отказался от Redis
        r = c.post("/api/decisions", json=dict(
            scope="project:oms", decision_type="rejected",
            topic="Отказ от Redis", problem="Предложен Redis под кэш статусов",
            rejected_options=["Redis"], choice="memcached",
            reason="лишняя инфраструктура, memcached закрывает нагрузку",
            decided_by="owner",
            revisit_if="p99 кэша выше 200мс стабильно", actor="owner"))
        assert r.status_code == 200, r.text
        old_id = r.json()["entry"]["id"]
        # месяц спустя: другой агент снова предлагает Redis
        r = c.get("/api/decisions", params=dict(
            scope="project:oms", q="использовать redis для кэширования"))
        assert r.status_code == 200
        hits = r.json()["entries"]
        assert hits and hits[0]["already_decided"], \
            "реестр должен найти старое решение при повторной формулировке"
        assert "memcached" in hits[0]["body"]
        assert hits[0]["revisit_if"]
        # условия изменились — предложение пересмотра, старое решение цело
        r = c.post(f"/api/decisions/{old_id}/propose-revisit", json=dict(
            conditions="p99 кэша стабильно 350мс после роста нагрузки",
            actor="agent"))
        assert r.status_code == 200, r.text
        proposal = r.json()["entry"]
        assert proposal["decision_type"] == "proposed"
        assert proposal["revisits"] == old_id
        r = c.get(f"/api/decisions/{old_id}/history")
        assert r.status_code == 200
        hist = r.json()
        assert hist["entry"]["status"] == "rejected"
        assert any(h["action"] == "revisit-proposed" for h in hist["history"])
        assert any(rv["id"] == proposal["id"] for rv in hist["revisions"])
        # ACL: решение проекта alpha не видно чужому актору
        r = c.post("/api/decisions", json=dict(
            scope="project:alpha", decision_type="accepted",
            topic="Схема шардирования", choice="по заказу",
            reason="равномерность", acl=["owner", "alice"], actor="owner"))
        alpha_id = r.json()["entry"]["id"]
        assert c.get(f"/api/decisions/{alpha_id}/history",
                     params={"actor": "bob"}).status_code == 403
        assert c.get(f"/api/decisions/{alpha_id}/history",
                     params={"actor": "alice"}).status_code == 200
        # нормативное решение от агента не проходит как принятое
        r = c.post("/api/decisions", json=dict(
            scope="global", decision_type="accepted", normative=True,
            topic="Шифровать бэкапы", choice="включить шифрование",
            reason="требование безопасности", actor="agent"))
        assert r.status_code == 200
        assert r.json()["entry"]["status"] == "proposed"
