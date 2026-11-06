"""Тесты Фазы 5 (T384): Knowledge Engine.

Проверяются: создание записей (status=proposed по умолчанию), валидация
(scope/kind/status, обязательные поля kind=rejected), решения владельца
(validate/reject/supersede/stale/archive + история), обновление с версией,
совместимость с легаси-файлами state/knowledge/*.md, гибридный поиск
отклонённых рекомендаций (service/code_ref/текст), сборка контекста
(collect: наследование скоупов, пометка proposed), флаг движка.
"""
import pytest

from server import config, knowledge


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    (tmp_path / "knowledge").mkdir(parents=True)


# --- создание и валидация ----------------------------------------------------

def test_create_defaults_proposed(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(scope="service:oms-shard", kind="rule",
                              title="Шардировать по заказу",
                              body="Правило шардирования.", actor="agent"))
    assert e["id"].startswith("k-")
    assert e["status"] == "proposed"
    assert e["version"] == 1
    assert e["history"][0]["action"] == "created"
    # файл создан и читается обратно
    back = knowledge.get(e["id"])
    assert back is not None
    assert back["title"] == "Шардировать по заказу"
    assert back["body"] == "Правило шардирования."
    assert back["version"] == 1


def test_create_validation_errors(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        knowledge.create(dict(scope="неверно", title="x"))
    with pytest.raises(ValueError):
        knowledge.create(dict(scope="service", title="уточнение обязано"))
    with pytest.raises(ValueError):
        knowledge.create(dict(kind="нет-такого", title="x"))
    with pytest.raises(ValueError):
        knowledge.create(dict(status="нет-такого", title="x"))
    with pytest.raises(ValueError):
        knowledge.create(dict(title=""))  # пустой title
    with pytest.raises(ValueError):
        knowledge.create(dict(title="x", applies_to="не-список"))


def test_create_rejected_requires_decision_fields(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # память отклонённой рекомендации без decided_by/revisit_if бессмысленна
    with pytest.raises(ValueError):
        knowledge.create(dict(scope="service:oms", kind="rejected",
                              title="Отклонено"))
    e = knowledge.create(dict(scope="service:oms", kind="rejected",
                              title="Кэш отложен",
                              body="Отклонено: усложняет инвалю.",
                              decided_by="owner", decided_at="2026-11-03",
                              revisit_if="если p99 инвалю > 200мс"))
    assert e["status"] == "proposed"
    assert e["revisit_if"] == "если p99 инвалю > 200мс"


# --- решения владельца и версии ----------------------------------------------

def test_decide_flow_and_history(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(scope="global", kind="practice",
                              title="Практика", body="b"))
    kid = e["id"]
    v = knowledge.decide(kid, "validate", comment="Проверено", by="owner")
    assert v["status"] == "validated"
    assert v["version"] == 2
    assert v["reviewed"]
    assert v["history"][-1]["action"] == "validate"
    v = knowledge.decide(kid, "stale")
    assert v["status"] == "stale"
    assert v["version"] == 3
    v = knowledge.decide(kid, "archive")
    assert v["status"] == "archived"
    with pytest.raises(ValueError):
        knowledge.decide(kid, "нет-такого")
    with pytest.raises(ValueError):
        knowledge.decide("k-нет", "validate")


def test_update_bumps_version(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(scope="global", kind="rule", title="V1"))
    v = knowledge.update(e["id"], dict(title="V2", actor="owner"))
    assert v["title"] == "V2"
    assert v["version"] == 2
    assert v["history"][-1]["action"] == "updated"
    assert "title" in v["history"][-1]["fields"]
    with pytest.raises(ValueError):
        knowledge.update("k-нет", dict(title="V3"))


# --- совместимость с легаси --------------------------------------------------

def test_legacy_files_are_validated_global(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    p = config.KNOWLEDGE / "external-net-via-browser.md"
    p.write_text("---\ntitle: Внешний интернет\nupdated: 2026-10-16\n---\n\n"
                 "Канал через браузерный MCP.\n", encoding="utf-8")
    entries = knowledge.list_entries()
    legacy = [e for e in entries if e["id"] == "external-net-via-browser"]
    assert legacy, "легаси-файл должен попасть в список"
    e = legacy[0]
    assert e["legacy"] is True
    assert e["scope"] == "global"
    assert e["status"] == "validated"
    assert e["kind"] == "reference"
    assert e["title"] == "Внешний интернет"
    assert "браузерный MCP" in e["body"]
    # легаси нельзя править через движок
    with pytest.raises(ValueError):
        knowledge.update("external-net-via-browser", dict(title="x"))
    assert knowledge.get("external-net-via-browser")["legacy"] is True


def test_list_filters(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    knowledge.create(dict(scope="service:oms-shard", kind="rule", title="A"))
    knowledge.create(dict(scope="global", kind="pitfall", title="B"))
    assert [e["title"] for e in knowledge.list_entries(scope="service:oms-shard")] == ["A"]
    assert [e["title"] for e in knowledge.list_entries(kind="pitfall")] == ["B"]
    assert len(knowledge.list_entries(include_legacy=False)) == 2


# --- память отклонённых рекомендаций -----------------------------------------

def test_search_rejected_hybrid(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    knowledge.create(dict(
        scope="service:oms-shard", kind="rejected", status="validated",
        title="Кэширование инвалю отложено",
        body="Отклонено: усложняет инвалидацию, выигрыш 3%.",
        service="oms-shard", code_ref="server/invalidation.py:invalidate",
        decided_by="owner", revisit_if="если p99 инвалю вырастет"))
    knowledge.create(dict(
        scope="service:other", kind="rejected", status="validated",
        title="Индексы по логам отклонены",
        body="Отклонено: раздувает диск.",
        service="other", code_ref="other/log.py:write",
        decided_by="owner", revisit_if="диск подешевеет"))
    # структурное совпадение по сервису
    hits = knowledge.search_rejected(service="oms-shard")
    assert len(hits) == 1
    assert hits[0]["service"] == "oms-shard"
    assert "service=oms-shard" in hits[0]["match_reason"]
    # структурное совпадение по code_ref (файл + символ)
    hits = knowledge.search_rejected(code_ref="server/invalidation.py:invalidate")
    assert len(hits) == 1 and hits[0]["match_score"] >= 4.0
    # текстовое совпадение без структурных полей
    hits = knowledge.search_rejected(query="усложняет инвалидацию выигрыш")
    assert hits and hits[0]["service"] == "oms-shard"
    # нерелевантный запрос ничего не находит (both others)
    assert knowledge.search_rejected(service="zzz") == []
    # archived-записи не подсказываются
    kid = knowledge.list_entries(kind="rejected",
                                 service="oms-shard")[0]["id"]
    knowledge.decide(kid, "archive")
    assert knowledge.search_rejected(service="oms-shard") == []

    # вызов без фильтров ("выгрузи всю активную память", §10.3): активные
    # rejected-записи видны, архивные — нет; сортировка по свежести
    hits = knowledge.search_rejected()
    assert len(hits) == 1
    assert hits[0]["service"] == "other"
    assert hits[0]["match_score"] == 0.0


# --- сборка контекста --------------------------------------------------------

def test_collect_scope_inheritance(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    g = knowledge.create(dict(scope="global", kind="rule", title="Глобал"))
    knowledge.create(dict(scope="service:oms-shard", kind="rule",
                          title="Сервис"))
    knowledge.create(dict(scope="skill:audit", kind="practice",
                          title="Навык"))
    # proposed помечается как неподтверждённое
    knowledge.create(dict(scope="global", kind="rule", title="Предложено"))
    entries = knowledge.collect([])
    titles = [e["title"] for e in entries]
    assert "Глобал" in titles and "Предложено" in titles
    assert "Сервис" not in titles  # без цепочки скоупов — только глобальные
    prop = [e for e in entries if e["title"] == "Предложено"][0]
    assert prop["confidence"] == "proposed"
    # цепочка: частное раньше общего
    chain = ["task:t1", "service:oms-shard", "global"]
    entries = knowledge.collect(chain)
    ordered = [e["title"] for e in entries]
    assert "Сервис" in ordered and "Глобал" in ordered
    assert ordered.index("Сервис") < ordered.index("Глобал")
    # query повышает релевантные
    entries = knowledge.collect(chain, query="шардирование сервиса")
    assert entries[0]["title"] == "Сервис"
    assert g["id"]  # глобал доступен


def test_enabled_flag(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert knowledge.enabled() is True
    monkeypatch.setattr(config, "KNOWLEDGE_ENGINE_ENABLED", False)
    assert knowledge.enabled() is False
