"""Свежесть знаний (промпт 19/30, T1497): stale по факту изменения
исходника, а не по возрасту; stale не подаётся как подтверждённый факт;
недоступный источник — не «verified»; supersede сохраняет историю."""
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
        d.mkdir(parents=True, exist_ok=True)


def _entry(tmp_path, monkeypatch, source_text="Индекс по order_id ускоряет выборку"):
    _prep(tmp_path, monkeypatch)
    src = tmp_path / "docs" / "guide.md"
    src.parent.mkdir(parents=True, exist_ok=True)
    src.write_text(source_text, encoding="utf-8")
    e = knowledge.create(dict(
        scope="service:oms-core", kind="practice",
        title="Индексировать по order_id", body="Индекс ускоряет выборку",
        service="oms-core", provenance_ref=str(src)))
    # первичная фиксация: revalidate записывает хэш исходника
    knowledge.revalidate(e["id"], by="owner")
    knowledge.decide(e["id"], "validate", by="owner")
    return e, src


# документ изменился → связанное знание stale, причина видна читателю
def test_source_change_marks_stale(tmp_path, monkeypatch):
    e, src = _entry(tmp_path, monkeypatch)
    assert knowledge.freshness(knowledge.get(e["id"]))["source_state"] == "tracked"
    src.write_text("Индексы больше не используются", encoding="utf-8")
    report = knowledge.scan_freshness()
    assert any(m["id"] == e["id"] for m in report["marked_stale"])
    got = knowledge.get(e["id"])
    assert got["status"] == "stale"
    view = knowledge.context_view(got)
    assert view["stale_by_source"] is True
    assert "исходник изменился" in view["warning"]
    assert view["requires_verification"] is True


# статичное историческое решение не устаревает лишь из-за возраста
def test_age_alone_does_not_stale(tmp_path, monkeypatch):
    e, _src = _entry(tmp_path, monkeypatch)
    knowledge.update(e["id"], dict(
        observed_at="2020-01-01T00:00:00+00:00"))
    f = knowledge.freshness(knowledge.get(e["id"]))
    assert f["source_state"] == "tracked"
    assert f["stale"] is False and f["reasons"] == []
    view = knowledge.context_view(knowledge.get(e["id"]))
    assert view["confidence"] == "validated"
    assert "устарело" not in view["warning"]


# stale-знание не подаётся как подтверждённый факт: warning, конец выдачи
def test_stale_not_served_as_fact(tmp_path, monkeypatch):
    e, src = _entry(tmp_path, monkeypatch)
    other = knowledge.create(dict(
        scope="service:oms-core", kind="practice",
        title="Шардировать по posting_id", body="Шардирование постингов",
        service="oms-core"))
    knowledge.decide(other["id"], "validate", by="owner")
    src.write_text("изменившийся документ", encoding="utf-8")
    knowledge.scan_freshness()
    got = knowledge.collect(["service:oms-core"], query="индекс шардирование")
    ids = [g["id"] for g in got]
    assert e["id"] in ids and other["id"] in ids
    stale_item = [g for g in got if g["id"] == e["id"]][0]
    assert stale_item["confidence"] == "stale"
    assert stale_item["warning"]
    # stale уходит в конец выдачи — не наравне с актуальным
    assert ids.index(e["id"]) > ids.index(other["id"])
    hit = [h for h in knowledge.recall("индекс по order_id")
           if h["id"] == e["id"]]
    assert hit and hit[0]["requires_verification"] is True


# недоступный источник не вызывает фиктивный «verified»
def test_missing_source_not_verified(tmp_path, monkeypatch):
    e, src = _entry(tmp_path, monkeypatch)
    src.unlink()
    report = knowledge.scan_freshness()
    assert any(m["id"] == e["id"] for m in report["marked_stale"])
    got = knowledge.get(e["id"])
    assert got["status"] == "stale"
    view = knowledge.context_view(got)
    assert view["confidence"] != "validated"
    assert "недоступен" in view["warning"]
    # revalidate по пропавшему источнику не изобретает verified
    res = knowledge.revalidate(e["id"], by="owner")
    assert res["source_state"] == "missing"
    assert knowledge.get(e["id"])["status"] == "stale"


# supersede: старые ссылки и история сохранены, связь двусторонняя
def test_supersede_preserves_history(tmp_path, monkeypatch):
    e, src = _entry(tmp_path, monkeypatch)
    src.write_text("обновлённая методичка", encoding="utf-8")
    old_history = knowledge.get(e["id"])["history"]
    new = knowledge.supersede(e["id"], dict(
        title="Индексировать по order_id (v2)",
        body="Актуальная рекомендация после изменения метода"),
        by="owner")
    assert new["supersedes"] == e["id"]
    old = knowledge.get(e["id"])
    assert old["status"] == "superseded"
    assert old["superseded_by"] == new["id"]
    assert old["history"][:len(old_history)] == old_history
    assert old["history"][-1]["action"] == "supersede"
    # replaced-запись больше не выдаётся как факт
    assert not any(g["id"] == e["id"] for g in
                   knowledge.collect(["service:oms-core"], query="индекс"))


# revalidate идемпотентен и не меняет статус без решения владельца
def test_revalidate_idempotent(tmp_path, monkeypatch):
    e, _src = _entry(tmp_path, monkeypatch)
    r1 = knowledge.revalidate(e["id"], by="owner")
    r2 = knowledge.revalidate(e["id"], by="owner")
    assert r1["source_state"] == r2["source_state"] == "tracked"
    assert knowledge.get(e["id"])["status"] == "validated"
    assert r2["recommendation"] == "исходник не менялся с последней проверки"


# rejected: статус решён владельцем, но изменение исходника открывает
# пересмотр (needs_revisit) — только по факту, не по возрасту
def test_rejected_needs_revisit_on_change(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    src = tmp_path / "docs" / "offer.md"
    src.parent.mkdir(parents=True, exist_ok=True)
    src.write_text(" async-очереди: латентность p99 +40%", encoding="utf-8")
    e = knowledge.create(dict(
        scope="service:oms-core", kind="rejected",
        title="Перевести на async-очереди",
        body="Отклонено: рост латентности", service="oms-core",
        provenance_ref=str(src), decided_by="owner",
        revisit_if="если требования к латентности изменятся"))
    knowledge.revalidate(e["id"], by="owner")
    knowledge.decide(e["id"], "reject", by="owner", comment="не нужно")
    src.write_text("требования к латентности изменились", encoding="utf-8")
    report = knowledge.scan_freshness()
    assert any(r["id"] == e["id"] for r in report["rejected_needs_revisit"])
    got = knowledge.get(e["id"])
    assert got["status"] == "rejected"  # решение владельца не перевёрнуто
    assert got["history"][-1]["action"] == "needs_revisit"


# API: stale-список, revalidate, supersede
def test_api_freshness_endpoints(tmp_path, monkeypatch):
    import pytest
    from fastapi.testclient import TestClient
    from server import main
    _prep(tmp_path, monkeypatch)
    e, src = _entry(tmp_path, monkeypatch)
    src.write_text("документ изменён", encoding="utf-8")
    with TestClient(main.app) as c:
        r = c.get("/api/knowledge/stale")
        assert r.status_code == 200
        body = r.json()
        assert body["schema_version"] == 1
        ids = [x["id"] for x in body["entries"]]
        assert e["id"] in ids
        item = [x for x in body["entries"] if x["id"] == e["id"]][0]
        assert any("исходник изменился" in r for r in item["reasons"])
        assert body["metrics"]["scanned"] >= 1
        r2 = c.post("/api/knowledge/entries/item/revalidate?kid=" + e["id"],
                    json={"by": "owner"})
        assert r2.status_code == 200
        assert r2.json()["source_state"] == "changed"
        r3 = c.post("/api/knowledge/entries/item/revalidate?kid=k-missing",
                    json={})
        assert r3.status_code == 404
        r4 = c.post("/api/knowledge/entries/item/supersede?kid=" + e["id"],
                    json={"title": "v2", "body": "новая версия"})
        assert r4.status_code == 200
        assert r4.json()["entry"]["supersedes"] == e["id"]
        r5 = c.post("/api/knowledge/entries/item/supersede?kid=k-missing",
                    json={"title": "x"})
        assert r5.status_code == 404
    with pytest.raises(Exception):
        knowledge.supersede("k-missing", dict(title="x"))


# первая фиксация исходника: не «changed», а unverified с записью хэша
def test_revalidate_first_observation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    src = tmp_path / "docs" / "new.md"
    src.parent.mkdir(parents=True, exist_ok=True)
    src.write_text("свежий документ", encoding="utf-8")
    e = knowledge.create(dict(
        scope="service:oms-core", kind="reference", title="Новое знание",
        body="тело", provenance_ref=str(src)))
    r = knowledge.revalidate(e["id"], by="owner")
    assert r["source_state"] == "unverified"
    assert r["recommendation"] == "исходник впервые зафиксирован"
    got = knowledge.get(e["id"])
    assert got["source_hash"] and got["status"] == "proposed"
    assert knowledge.freshness(got)["source_state"] == "tracked"
