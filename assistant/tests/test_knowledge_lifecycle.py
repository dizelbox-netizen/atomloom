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
        service="oms-core", source="https://example.test/retries"))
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


# --- assistant-003 (волна 1, 12.11): recall не выдаёт решения владельца
# (rejected/superseded/archived) как справки и не подмешивает personal ---
def test_recall_excludes_hidden_statuses_and_personal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    made = {}
    for key, kind, body in (
            ("rej", "practice", "кеш каталога в memcached с TTL"),
            ("sup", "decision", "шардировать каталог по customer_id"),
            ("arch", "practice", "батчить записи каталога пачками"),
            ("pers", "reference", "владелец предпочитает vim")):
        e = knowledge.create(dict(
            scope="personal:owner" if key == "pers" else "service:oms-core",
            kind=kind, title="Знание " + key, body=body))
        made[key] = e
    knowledge.decide(made["rej"]["id"], "reject", by="owner", comment="мимо")
    knowledge.decide(made["sup"]["id"], "supersede", by="owner")
    knowledge.decide(made["arch"]["id"], "archive", by="owner")
    # контроль: валидированный близнец по тем же токенам находится
    ok = knowledge.create(dict(
        scope="service:oms-core", kind="practice",
        title="Кеш каталога memcached TTL", body="кеш каталога в memcached"))
    knowledge.decide(ok["id"], "validate", by="owner")
    got = knowledge.recall(
        "кеш каталога memcached TTL шардировать customer_id vim предпочитает")
    titles = [g["title"] for g in got]
    assert not any("Знание rej" in t for t in titles)
    assert not any("Знание sup" in t for t in titles)
    assert not any("Знание arch" in t for t in titles)
    assert not any("Знание pers" in t for t in titles)
    assert any(g["title"] == "Кеш каталога memcached TTL" for g in got)


# assistant-003: обязательные ограничения (kind=rule, validated) — вне top-N
def test_collect_validated_rules_outside_topn(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rule = knowledge.create(dict(
        scope="service:oms-core", kind="rule",
        title="Запрет push в master", body="push только через MR"))
    knowledge.decide(rule["id"], "validate", by="owner")
    for n in range(12):
        e = knowledge.create(dict(
            scope="service:oms-core", kind="practice",
            title="Практика ретраев %d" % n, body="ретраи с backoff %d" % n))
        knowledge.decide(e["id"], "validate", by="owner")
    got = knowledge.collect(["service:oms-core"], query="ретраи", limit=3)
    # ограничение присутствует, несмотря на limit, и первым
    assert [g.get("mandatory") for g in got][0] is True
    assert got[0]["id"] == rule["id"]
    assert sum(1 for g in got if g.get("mandatory")) == 1
    assert len(got) == 4  # правило + limit справок
    # proposed-правило обязательным не считается (ждёт валидации)
    e2 = knowledge.create(dict(scope="service:oms-core", kind="rule",
                               title="Черновое правило", body="не подтверждено"))
    got2 = knowledge.collect(["service:oms-core"], query="ретраи", limit=3)
    assert not any(g["id"] == e2["id"] and g.get("mandatory") for g in got2)
