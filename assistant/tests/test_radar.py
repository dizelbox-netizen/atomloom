"""Проактивный радар событий (промпт 03/30, T1502): EventSignal, ingestion,
детекторы, маршрутизация, API.

Обязательные кейсы промпта (раздел 7):
- один входной event трижды → одна карточка;
- шторм из 100 сигналов → группировка, нет 100 уведомлений;
- истёкший источник → видимый degraded, не «всё в порядке»;
- ложная тревога после dismiss не повторяется до изменения сигнала;
- недостаточные права на внешний источник → нет обхода разрешений.

Плюс: детекторы overdue_wait/status_change/metric_anomaly, snooze,
create-task (повтор — 409), корреляция ответа чата с WaitingFor.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, main, radar, store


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
    monkeypatch.setattr(config, "RADAR", tmp_path / "radar")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.UNCERTAINTY, config.RADAR):
        d.mkdir(parents=True)


# --- модель и валидация ------------------------------------------------------

def test_ingest_requires_source_and_type(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        radar.ingest("", "overdue_wait")
    with pytest.raises(ValueError):
        radar.ingest("tasks", "")
    with pytest.raises(ValueError):
        radar.ingest("tasks", "overdue_wait", severity="extreme")
    with pytest.raises(ValueError):
        radar.ingest("tasks", "overdue_wait", permission_scope="cosmic")


# --- кейс 1: один event трижды → одна карточка -------------------------------

def test_same_event_thrice_is_one_signal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    ev = {"source": "chatzone", "event_type": "mention",
          "source_event_id": "msg-42", "subject_ref": "2026-11-30-T001",
          "evidence": ["Коллега упомянул задачу"]}
    s1 = radar.ingest(**ev)
    s2 = radar.ingest(**ev)
    s3 = radar.ingest(**ev)
    assert s1["signal_id"] == s2["signal_id"] == s3["signal_id"]
    assert s2["count"] == 2 and s3["count"] == 3
    items = radar.list_signals()["items"]
    assert len(items) == 1


def test_same_content_without_id_dedupes_by_fingerprint(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    radar.ingest("chatzone", "reply", subject_ref="t1",
                 evidence=["тот же текст ответа"])
    radar.ingest("chatzone", "reply", subject_ref="t1",
                 evidence=["тот же текст ответа"])
    assert len(radar.list_signals()["items"]) == 1


# --- кейс 2: шторм → группировка --------------------------------------------

def test_storm_of_100_groups_bounded_by_group_max(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    for i in range(100):
        radar.ingest("metrics", "metric_anomaly", subject_ref="oms:errors",
                     evidence=[f"error rate {i}% spike"], severity="urgent",
                     source_event_id=f"m-{i}")
    items = radar.list_signals()["items"]
    cards = [s for s in items if s["event_type"] == "metric_anomaly"]
    # группировка шторма: не 100 карточек; GROUP_MAX=50 -> ровно 2 карточки
    assert len(cards) == 2
    total_count = sum(s["count"] for s in cards)
    assert total_count == 100  # ни одно событие не потеряно


# --- backfill пропущенного окна (F003) --------------------------------------

def test_backfill_reingests_missed_window_idempotently(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    events = [dict(event_type="mention", source_event_id="m-1",
                   subject_ref="t1", evidence=["упоминание 1"]),
              dict(event_type="mention", source_event_id="m-2",
                   subject_ref="t1", evidence=["упоминание 2"])]
    out = radar.backfill("chatzone", events)
    assert out["processed"] == 2
    # события одной группы сворачиваются в одну карточку (шторм-группировка)
    assert len(out["new_cards"]) == 1
    items = radar.list_signals()["items"]
    assert len(items) == 1 and items[0]["count"] == 2
    # повторный прогон того же окна — без новых карточек (дедуп)
    out2 = radar.backfill("chatzone", events)
    assert out2["processed"] == 2 and not out2["new_cards"]
    assert len(radar.list_signals()["items"]) == 1


def test_backfill_validates_before_ingest(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    events = [dict(event_type="mention", source_event_id="m-1",
                   evidence=["ok"]),
              dict(event_type="")]  # битое событие
    with pytest.raises(ValueError):
        radar.backfill("chatzone", events)
    # партия не принята частично
    assert len(radar.list_signals()["items"]) == 0
    with pytest.raises(PermissionError):
        radar.backfill("prod-db", [dict(event_type="row_change",
                                        permission_scope="external")])
    assert len(radar.list_signals()["items"]) == 0


def test_backfill_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    r = client.post("/api/radar/backfill", json=dict(
        source="chatzone",
        events=[dict(event_type="reply", source_event_id="r-1",
                     evidence=["ответ"])]))
    assert r.status_code == 200
    assert r.json()["processed"] == 1
    assert len(r.json()["new_cards"]) == 1
    # пустой список — 400
    r = client.post("/api/radar/backfill",
                    json=dict(source="chatzone", events=[]))
    assert r.status_code == 400
    # внешний источник от агента (атрибуция) без владельца — 403
    r = client.post("/api/radar/backfill", headers={
        "X-Assistant-Agent": "opencode"}, json=dict(
        source="prod-db",
        events=[dict(event_type="row_change", permission_scope="external")]))
    assert r.status_code == 403


# --- кейс 3: истёкший источник → degraded -----------------------------------

def test_expired_source_visible_as_degraded(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    radar.ingest("chatzone", "reply", evidence=["ответ"])
    healthy = radar.detectors_status()
    chat = [s for s in healthy["sources"] if s["source"] == "chatzone"][0]
    assert chat["degraded"] is False
    # состарим watermark сверх окна свежести
    wm = radar._read_json("watermarks.json", {})
    wm["chatzone"]["last_event_at"] = "2020-01-01T00:00:00Z"
    radar._write_json("watermarks.json", wm)
    stale = radar.detectors_status()
    chat = [s for s in stale["sources"] if s["source"] == "chatzone"][0]
    assert chat["degraded"] is True


# --- кейс 4: dismiss не повторяется до изменения сигнала ---------------------

def test_dismiss_suppresses_until_content_changes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    s = radar.ingest("monitoring", "alert", subject_ref="cpu",
                     evidence=["CPU 95%"])
    radar.dismiss(s["signal_id"], by="owner", reason="ложная тревога")
    # тот же контент — карточка не возрождается
    again = radar.ingest("monitoring", "alert", subject_ref="cpu",
                         evidence=["CPU 95%"])
    assert again["signal_id"] == s["signal_id"]
    assert again["status"] == "dismissed"
    assert len(radar.list_signals()["items"]) == 0  # dismissed скрыт
    # изменённое содержимое (новый fingerprint) → новая карточка
    new = radar.ingest("monitoring", "alert", subject_ref="cpu",
                       evidence=["CPU 99%, другой инцидент"])
    assert new["signal_id"] != s["signal_id"]
    assert new["status"] == "open"


def test_dismissed_signal_count_stays_frozen(tmp_path, monkeypatch):
    """Ревью T1932 R003в: счётчик повторов растёт только у открытой карточки —
    события закрытого (dismissed/resolved) сигнала счётчик не двигают."""
    _prep(tmp_path, monkeypatch)
    s = radar.ingest("monitoring", "alert", subject_ref="cpu",
                     evidence=["CPU 95%"])
    radar.dismiss(s["signal_id"], by="owner", reason="ложная тревога")
    again = radar.ingest("monitoring", "alert", subject_ref="cpu",
                         evidence=["CPU 95%"])
    assert again["status"] == "dismissed"
    assert again["count"] == 1  # закрытая карточка счётчик не наращивает


def test_include_hidden_shows_dismissed_and_snoozed(tmp_path, monkeypatch):
    """Ревью T1932 R003а: имя параметра соответствует смыслу — include_hidden
    показывает и dismissed, и активный snooze; прежний include_dismissed
    работает как алиас."""
    _prep(tmp_path, monkeypatch)
    d = radar.ingest("monitoring", "alert", subject_ref="cpu",
                     source_event_id="m-1", evidence=["CPU 95%"])
    radar.dismiss(d["signal_id"], by="owner", reason="ложная тревога")
    z = radar.ingest("monitoring", "alert", subject_ref="disk",
                     source_event_id="m-2", evidence=["диск 92%"])
    radar.snooze(z["signal_id"], minutes=30, by="owner", reason="ночью")
    o = radar.ingest("monitoring", "alert", subject_ref="mem",
                     source_event_id="m-3", evidence=["OOM"])
    assert len(radar.list_signals()["items"]) == 1  # только открытый
    full = radar.list_signals(include_hidden=True)["items"]
    assert {s["signal_id"] for s in full} == {d["signal_id"], z["signal_id"], o["signal_id"]}
    legacy = radar.list_signals(include_dismissed=True)["items"]
    assert {s["signal_id"] for s in legacy} == {d["signal_id"], z["signal_id"], o["signal_id"]}


# --- кейс 5: недостаточные права — нет обхода --------------------------------

def test_external_source_requires_permission(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(PermissionError):
        radar.ingest("prod-db", "row_change", permission_scope="external",
                     evidence=["чужая запись"])
    client = TestClient(main.app)
    r = client.post("/api/radar/ingest", headers={
        "X-Assistant-Agent": "opencode"}, json={
        "source": "prod-db", "event_type": "row_change",
        "permission_scope": "external", "evidence": ["чужая запись"]})
    assert r.status_code == 403
    assert len(radar.list_signals()["items"]) == 0  # ничего не просочилось


def test_external_permission_not_self_granted_via_payload(
        tmp_path, monkeypatch):
    """Ревью T1932 R001: вызывающий не выдаёт себе allow_external полем
    payload — право внешнего источника только у владельца (не-агентный
    loopback), атрибуция X-Assistant-Agent его не получает."""
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    r = client.post("/api/radar/ingest", headers={
        "X-Assistant-Agent": "opencode"},
        json={"source": "prod-db", "event_type": "row_change",
              "permission_scope": "external", "evidence": ["чужая запись"],
              "allow_external": True})
    assert r.status_code == 403
    r = client.post("/api/radar/backfill", headers={
        "X-Assistant-Agent": "opencode"},
        json={"source": "prod-db", "allow_external": True, "events": [
            {"event_type": "row_change", "permission_scope": "external"}]})
    assert r.status_code == 403
    assert len(radar.list_signals()["items"]) == 0
    # владелец (запрос без агентной атрибуции) тот же приём проходит
    r = client.post("/api/radar/ingest", json={
        "source": "prod-db", "event_type": "row_change",
        "permission_scope": "external", "evidence": ["чужая запись"]})
    assert r.status_code == 200
    assert radar.list_signals()["items"][0]["source"] == "prod-db"


# --- детекторы ---------------------------------------------------------------

def test_overdue_wait_detector(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Ждёт владельца")
    store.update_task(t["id"], status="waits_owner")
    radar.run_detectors()  # первый прогон — фиксирует waits_since
    radar._write_json("waits_since.json",
                      {t["id"]: "2020-01-01T00:00:00Z"})  # состарим
    radar.run_detectors()
    sig = [s for s in radar.list_signals()["items"]
           if s["event_type"] == "overdue_wait"]
    assert len(sig) == 1
    assert sig[0]["subject_ref"] == t["id"]
    assert sig[0]["severity"] == "needs_investigation"
    assert sig[0]["route"] == "suggest_task"


def test_status_change_detector(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Наблюдаемая задача")
    radar.run_detectors()  # первый прогон — watermarks статусов
    # статус изменился между прогонами
    radar._write_json("status_cache.json", {t["id"]: "in_progress"})
    out = radar.run_detectors()
    sigs = [s for s in radar.list_signals()["items"]
            if s["event_type"] == "status_change"]
    assert len(sigs) == 1
    assert sigs[0]["subject_ref"] == t["id"]
    assert "in_progress → " in sigs[0]["evidence_refs"][0]


def test_metric_anomaly_on_baseline(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    for v in [10.0, 11.0, 10.0, 10.0, 11.0, 10.0, 10.0, 11.0]:
        r = radar.record_metric("oms", "errors", v)
        assert r["anomaly"] is False
    r = radar.record_metric("oms", "errors", 95.0)
    assert r["anomaly"] is True
    assert "baseline_mean" in r and "signal" in r
    sigs = [s for s in radar.list_signals()["items"]
            if s["source"] == "metrics"]
    assert len(sigs) == 1 and sigs[0]["severity"] == "needs_investigation"


# --- действия ----------------------------------------------------------------

def test_snooze_and_wake(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    s = radar.ingest("monitoring", "alert", evidence=["x"])
    out = radar.snooze(s["signal_id"], 30)
    assert out["status"] == "snoozed"
    assert len(radar.list_signals()["items"]) == 0
    # истёкший snooze виден снова
    items = radar._signals()
    items[0]["snooze_until"] = "2020-01-01T00:00:00Z"
    radar._save_signals(items)
    assert len(radar.list_signals()["items"]) == 1
    with pytest.raises(ValueError):
        radar.snooze(s["signal_id"], -5)


def test_create_task_once_per_signal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    s = radar.ingest("monitoring", "alert", evidence=["ошибки растут"])
    out = radar.create_task_from_signal(s["signal_id"], by="owner",
                                        task_text="Проверить рост ошибок OMS")
    assert out["task"]["id"]
    assert out["signal"]["status"] == "resolved"
    with pytest.raises(FileExistsError):
        radar.create_task_from_signal(s["signal_id"])
    client = TestClient(main.app)
    r = client.post(f"/api/radar/signals/{s['signal_id']}/create-task", json={})
    assert r.status_code == 409


def test_correlate_reply_updates_waiting_task(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Вопрос владельцу")
    store.update_task(t["id"], status="waits_owner")
    out = radar.correlate_reply(t["id"], "Коллега: делаю, будет к вечеру",
                                source="chatzone", by="owner")
    sigs = radar.list_signals()["items"]
    assert any(s["event_type"] == "reply" for s in sigs)
    log = store.read_log(t["id"])
    assert "Радар] ответ (chatzone)" in log
    assert out["task_updated"] is True


def test_missing_correlate_task_404(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    r = client.post("/api/radar/correlate",
                    json={"task_id": "no-such", "text": "ответ"})
    assert r.status_code == 404


# --- API: фильтрация и статус ------------------------------------------------

def test_api_signals_filters_and_pagination(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    radar.ingest("monitoring", "alert", evidence=["a"], severity="urgent")
    radar.ingest("chatzone", "reply", evidence=["b"])
    client = TestClient(main.app)
    r = client.get("/api/radar/signals", params={"severity": "urgent"})
    assert r.status_code == 200
    assert r.json()["total"] == 1
    r = client.get("/api/radar/signals", params={"limit": 1, "offset": 1})
    assert len(r.json()["items"]) == 1
    st = client.get("/api/radar/detectors/status")
    assert st.status_code == 200
    assert len(st.json()["detectors"]) == 3


def test_detector_update_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    r = client.post("/api/radar/detectors", json={
        "source": "tasks", "scope": "waits_owner", "threshold": 48,
        "enabled": False})
    assert r.status_code == 200
    det = [d for d in r.json()["detectors"]
           if d["scope"] == "waits_owner"][0]
    assert det["threshold"] == 48 and det["enabled"] is False
