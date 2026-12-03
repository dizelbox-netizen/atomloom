"""Умные дайджесты (промпт 12/30, T1508): обязательные кейсы промпта.

- один период не отправляется дважды (digest_id + run-файл);
- источник недоступен — предупреждающий текст, confidence=partial;
- пустой день — нет длинного дайджеста (skipped_empty);
- событие чужого scope не появляется;
- тихие часы соблюдаются (postponed);
- технические события исключаются;
- состояние переживает рестарт (run-файлы, watermark);
- API: preview/settings/history/test-send (400 без тестового чата).
"""
import json
from datetime import datetime, timedelta, timezone

import pytest

from server import config, digests, events, store


def _now():
    return datetime(2026, 11, 30, 10, 0, 0, tzinfo=timezone.utc)


@pytest.fixture(autouse=True)
def _no_real_send(monkeypatch):
    """Тесты никогда не трогают реальный Telegram: send_text стаб."""
    monkeypatch.setattr(digests, "send_text",
                        lambda text, chat_id=None: True)


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "DIGESTS", tmp_path / "digests")
    monkeypatch.setattr(events, "OUTBOX", tmp_path / "outbox.jsonl")
    (tmp_path / "outbox.jsonl").write_text("", encoding="utf-8")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.DIGESTS):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def _emit(etype, task_id, ts, payload=None, event_id="ev1"):
    ev = events.envelope(etype, task_id, payload)
    ev["id"] = event_id
    ev["ts"] = ts.isoformat()
    with events.OUTBOX.open("a", encoding="utf-8") as f:
        f.write(json.dumps(ev, ensure_ascii=False) + "\n")
    return ev


def _task_done_window(tmp_path, monkeypatch, scope="assistant"):
    """Окно с завершённой задачей."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Починить дайджесты")
    store.update_task(t["id"], status="done", result="готово")
    payload = dict(task_id=t["id"], status="done",
                   task=dict(id=t["id"], status="done", title="Починить дайджесты",
                             result="готово"))
    payload["scope"] = scope
    _emit("TASK_STATUS_CHANGED", t["id"], _now() - timedelta(hours=1),
          payload, event_id="ev-done")
    return t


def test_same_window_not_sent_twice(tmp_path, monkeypatch):
    _task_done_window(tmp_path, monkeypatch)
    now = _now()
    end = digests._quantize(now)
    dig = digests.build_digest(end - timedelta(hours=24), end, now=now)
    run1 = digests.deliver(dig, now=now)
    run2 = digests.deliver(dig, now=now)
    assert run1["digest_id"] == run2["digest_id"]
    assert run2["delivery_status"] == "skipped_send_disabled"  # флаг выключен
    digests.write_settings(dict(send_enabled=True))
    run3 = digests.deliver(dig, now=now)
    # повторная доставка того же окна невозможна: run уже записан
    assert run3["digest_id"] == dig["digest_id"]
    assert run3["delivery_status"] != "sent"


def test_digest_id_stable(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    start = _now() - timedelta(hours=24)
    end = digests._quantize(_now())
    assert digests.digest_id("assistant", start, end) == \
        digests.digest_id("assistant", start, end)


def test_source_unavailable_warning(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    (tmp_path / "outbox.jsonl").unlink()
    dig = digests.preview(hours=24, now=_now())
    assert dig["confidence"] == "partial"
    assert any("недоступен" in w for w in dig["warnings"])
    text = digests.render_text(dig)
    assert "⚠" in text


def test_empty_day_no_digest(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    now = _now()
    end = digests._quantize(now)
    dig = digests.build_digest(end - timedelta(hours=24), end, now=now)
    assert dig["empty"] is True
    run = digests.deliver(dig, now=now)
    assert run["delivery_status"] == "skipped_empty"


def test_foreign_scope_event_excluded(tmp_path, monkeypatch):
    _task_done_window(tmp_path, monkeypatch, scope="other-workspace")
    # переиздать событие с чужим scope
    dig = digests.preview(hours=24, now=_now())
    assert dig["counts"]["done"] == 0
    assert dig["sections"]["done"] == []


def test_quiet_hours_postponed(tmp_path, monkeypatch):
    _task_done_window(tmp_path, monkeypatch)
    digests.write_settings(dict(send_enabled=True, quiet_start=23, quiet_end=8,
                                timezone="Europe/Moscow"))
    # 10:00 UTC = 13:00 MSK — не тихие часы: отправка прошла бы
    now = _now()
    end = digests._quantize(now)
    dig = digests.build_digest(end - timedelta(hours=24), end, now=now)
    run_day = digests.deliver(dig, now=now)
    assert run_day["delivery_status"] == "sent"
    # 02:00 MSK — тихие часы: postponed
    night = datetime(2026, 11, 30, 23, 30, 0, tzinfo=timezone.utc)  # 02:30 MSK
    dig2 = digests.build_digest(end, digests._quantize(night), now=night)
    run_night = digests.deliver(dig2, now=night)
    assert run_night["delivery_status"] == "postponed"


def test_technical_events_excluded(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    for i in range(3):
        _emit("AGENT_STEP", "2026-11-30-T1", _now() - timedelta(minutes=i),
              dict(task_id="2026-11-30-T1", line="шаг"), event_id="ev-t" + str(i))
    dig = digests.preview(hours=24, now=_now())
    assert dig["source_event_ids"] == []
    assert dig["counts"]["done"] == 0


def test_restart_persistence(tmp_path, monkeypatch):
    _task_done_window(tmp_path, monkeypatch)
    now = _now()
    end = digests._quantize(now)
    dig = digests.build_digest(end - timedelta(hours=24), end, now=now)
    digests.deliver(dig, now=now)
    # «рестарт»: новые чтения из диска (модуль не держит состояния)
    runs = digests.list_runs(limit=10)
    assert any(r["digest_id"] == dig["digest_id"] for r in runs)
    wm = (config.DIGESTS / "watermark.json")
    assert wm.exists()
    assert "last_event_id" in wm.read_text(encoding="utf-8")


def test_send_disabled_by_default(tmp_path, monkeypatch):
    _task_done_window(tmp_path, monkeypatch)
    s = digests.read_settings()
    assert s["send_enabled"] is False


def _client(monkeypatch, tmp_path):
    from fastapi.testclient import TestClient
    from server import main
    _prep(tmp_path, monkeypatch)
    return TestClient(main.app)


def test_api_preview_settings_history_test_send(tmp_path, monkeypatch):
    c = _client(monkeypatch, tmp_path)
    r = c.get("/api/digests/preview?hours=24")
    assert r.status_code == 200
    assert "digest_id" in r.json()
    r = c.get("/api/digests/settings")
    assert r.status_code == 200
    assert r.json()["settings"]["send_enabled"] is False
    r = c.patch("/api/digests/settings",
                json=dict(send_hour=7, send_enabled=True, max_items=5))
    assert r.status_code == 200
    assert r.json()["settings"]["send_hour"] == 7
    r = c.patch("/api/digests/settings", json=dict(send_hour=99))
    assert r.status_code == 400
    r = c.get("/api/digests/history")
    assert r.status_code == 200
    assert r.json()["runs"] == []
    # test-send без настроенного тестового чата — 400 (production не задет)
    r = c.post("/api/digests/test-send", json=dict(hours=24))
    assert r.status_code == 400


def test_tick_same_hour_single_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Утренняя задача")
    store.update_task(t["id"], status="done", result="готово")
    _emit("TASK_STATUS_CHANGED", t["id"],
          datetime(2026, 11, 30, 5, 30, 0, tzinfo=timezone.utc),
          dict(task_id=t["id"], status="done", scope="assistant",
               task=dict(id=t["id"], status="done", title="Утренняя задача",
                         result="готово")),
          event_id="ev-morning")
    digests.write_settings(dict(send_enabled=True, send_hour=9,
                                timezone="Europe/Moscow"))
    # 10:00 MSK = 07:00 UTC — окно созрело; два тика в пределах часа
    now = datetime(2026, 11, 30, 7, 5, 0, tzinfo=timezone.utc)
    run1 = digests.tick(now=now)
    run2 = digests.tick(now=now.replace(minute=40))
    assert run1 is not None
    assert run2["digest_id"] == run1["digest_id"]
    assert run2["delivery_status"] == "sent"

def test_digest_command_helper(tmp_path, monkeypatch):
    """Команда /digest: helper роутера отдаёт текст дайджеста (без отправки)."""
    _task_done_window(tmp_path, monkeypatch)
    import asyncio
    from server.telegram import router
    text = asyncio.run(router._digest_preview())
    assert "Умный дайджест" in text
