"""Тесты Фазы 10 (T384): жизненный цикл знаний (§39.4) — устаревание,
повторное использование при следующем запуске, учёт отклонённых
рекомендаций при повторном анализе (мастер-промпт §10)."""
from server import config, knowledge


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES):
        d.mkdir(parents=True)


# устаревание: stale-запись отдаётся с confidence=stale, а не как факт
def test_stale_knowledge_marked_not_fact(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(
        scope="service:oms-core", kind="practice",
        title="Индексировать по order_id", body="Индекс ускоряет выборку",
        service="oms-core"))
    knowledge.decide(e["id"], "validate", by="owner")
    knowledge.decide(e["id"], "stale", comment="условия изменились",
                     by="owner")
    got = knowledge.collect(["service:oms-core"],
                            query="индекс order_id")
    assert got, "stale-знание должно оставаться в контексте"
    item = [g for g in got if g["id"] == e["id"]][0]
    assert item["confidence"] == "stale"
    assert item["status"] == "stale"


# повторное использование: знание навыка подтягивается в контекст нового
# запуска по скоупу skill
def test_knowledge_reused_on_next_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(
        scope="skill:oms-audit", kind="decision",
        title="Проверять ретраи клиентов", body="Ретраи с backoff",
        service="oms-core"))
    knowledge.decide(e["id"], "validate", by="owner")
    # «следующий запуск» — collect по цепочке скоупов находит решение
    got = knowledge.collect(["skill:oms-audit", "global"],
                            query="ретраи")
    assert any(g["id"] == e["id"] for g in got)
    item = [g for g in got if g["id"] == e["id"]][0]
    assert item["confidence"] == "validated"
    # а без цепочки скоупов навыковые знания не утекают
    assert not any(g["id"] == e["id"]
                   for g in knowledge.collect([], query="ретраи"))


# отклонённая рекомендация учитывается при повторном анализе
def test_rejected_recommendation_surfaced_on_reanalysis(tmp_path,
                                                        monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(
        scope="service:oms-core", kind="rejected",
        title="Перевести сервис на async-очереди",
        body="Отклонено: рост латентности p99",
        service="oms-core", code_ref="orders/handler.py:process",
        decided_by="owner",
        revisit_if="если требования к латентности изменятся"))
    hits = knowledge.search_rejected(
        service="oms-core", code_ref="orders/handler.py:process",
        query="async очереди")
    assert any(h["id"] == e["id"] for h in hits)
    hit = [h for h in hits if h["id"] == e["id"]][0]
    assert hit["needs_revisit"] is False  # отклонение активно
    assert "service=oms-core" in hit["match_reason"]
    # после устаревания пометка «пересмотреть» включается
    knowledge.decide(e["id"], "stale", by="owner")
    hit2 = [h for h in knowledge.search_rejected(
        service="oms-core", code_ref="orders/handler.py:process",
        query="async очереди") if h["id"] == e["id"]][0]
    assert hit2["needs_revisit"] is True


# изоляция областей: знание одного сервиса не попадает в контекст другого
def test_scope_isolation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = knowledge.create(dict(
        scope="service:oms-shard-100", kind="practice",
        title="Шардировать по customer_id", body="Равномерное распределение",
        service="oms-shard-100"))
    knowledge.decide(e["id"], "validate", by="owner")
    got = knowledge.collect(["service:oms-shard-200"],
                            query="шардировать customer_id")
    assert not any(g["id"] == e["id"] for g in got)
