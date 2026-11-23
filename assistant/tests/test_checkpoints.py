"""Контрольные точки длинных задач (assistant-006): запись до/после значимого
действия, привязка к run_id попытки, переживание потери аренды."""
import json
import time

import pytest

from server import checkpoints, config, leases, store


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


def test_record_requires_action(prep):
    t = store.create_task(text="длинная задача")
    with pytest.raises(ValueError):
        checkpoints.record(t["id"], "abc", "  ")


def test_record_requires_live_lease(prep):
    t = store.create_task(text="длинная задача")
    with pytest.raises(leases.LeaseHeld, match="живой аренды нет"):
        checkpoints.record(t["id"], "abc", "отправить письмо")


def test_record_requires_run_id(prep):
    t = store.create_task(text="длинная задача")
    leases.claim(t["id"], "opencode")
    with pytest.raises(leases.LeaseHeld, match="run_id"):
        checkpoints.record(t["id"], None, "отправить письмо")
    with pytest.raises(leases.LeaseHeld, match="run_id"):
        checkpoints.record(t["id"], "", "отправить письмо")


def test_record_rejects_stale_run_id(prep):
    t = store.create_task(text="длинная задача")
    old = leases.claim(t["id"], "opencode", lease_s=1)
    time.sleep(1.1)
    leases.claim(t["id"], "opencode", lease_s=600)
    with pytest.raises(leases.LeaseHeld, match="устарела"):
        checkpoints.record(t["id"], old["run_id"], "отправить письмо")


def test_record_and_list_roundtrip(prep):
    t = store.create_task(text="длинная задача")
    lease = leases.claim(t["id"], "opencode")
    rid = lease["run_id"]
    rec = checkpoints.record(
        t["id"], rid, "отправить письмо", phase="before",
        intention="уведомить владельца", idempotency_key="mail-2026-11-12-1")
    assert rec["agent"] == "opencode"
    assert rec["phase"] == "before"
    rec2 = checkpoints.record(
        t["id"], rid, "отправить письмо", phase="after",
        response="SMTP 250 OK", postcondition="письмо в «Отправленных»",
        verified=True)
    rows = checkpoints.list_records(t["id"])
    assert [r["phase"] for r in rows] == ["before", "after"]
    assert rows[-1]["verified"] is True
    assert checkpoints.last(t["id"])["response"] == "SMTP 250 OK"
    # неверифицированная запись не объявляет успех
    rec3 = checkpoints.record(t["id"], rid, "git push", phase="after",
                              response="rejected")
    assert rec3["verified"] is None
    # точки привязаны к попытке
    assert all(r["run_id"] == rid for r in rows + [rec3])
    # файл переживает потерю аренды (JSONL на диске)
    raw = (config.META / "checkpoints" / (t["id"] + ".jsonl")).read_text(
        encoding="utf-8")
    assert len([json.loads(x) for x in raw.splitlines()]) == 3
