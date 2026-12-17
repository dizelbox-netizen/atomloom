"""Тесты audit-журнала (без секретов) и координации ресурсов (TTL-локи)."""
import json
import time

import pytest

from server import audit, config, resources, store


@pytest.fixture()
def state(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    return tmp_path


def test_audit_record_and_rows(state):
    audit.record("task.claim", actor="opencode", resource="2026-10-23-T001",
                 result="in_progress")
    audit.record("task.release", actor="opencode", resource="2026-10-23-T001",
                 result="done", reason="готово")
    rows = audit.rows()
    assert [r["action"] for r in rows] == ["task.claim", "task.release"]
    assert rows[-1]["metadata"]["reason"] == "готово"


def test_audit_rows_skips_broken_lines(state):
    p = config.AUDIT / "actions-audit.jsonl"
    p.write_text('{"at": "x", "action": "ok"}\nНЕ-JSON-МУСОР\n', encoding="utf-8")
    rows = audit.rows()
    assert len(rows) == 1 and rows[0]["action"] == "ok"


def test_audit_rows_limit(state):
    p = config.AUDIT / "actions-audit.jsonl"
    p.write_text("\n".join(json.dumps({"at": "x", "action": f"a{i}"})
                           for i in range(10)) + "\n", encoding="utf-8")
    assert len(audit.rows(limit=3)) == 3


def test_resource_acquire_release_roundtrip(state):
    resources.acquire("test-browser", "opencode", ttl_s=60)
    with pytest.raises(FileExistsError):
        resources.acquire("test-browser", "claude")
    assert set(resources.active()) == {"test-browser"}
    assert resources.release("test-browser", "opencode") is True
    assert resources.active() == {}
    # чужой release не снимает чужой ресурс
    resources.acquire("test-browser", "claude")
    assert resources.release("test-browser", "opencode") is False
    assert set(resources.active()) == {"test-browser"}


def test_resource_stale_ttl_reacquire(state):
    resources.acquire("deploy", "opencode", ttl_s=1)
    # бэкдейтинг owner.json вместо sleep: часы в песочнице могут скакать
    p = config.RUNTIME / "resources" / "deploy" / "owner.json"
    owner = json.loads(p.read_text(encoding="utf-8"))
    owner["until"] = store.fmt_dt(store.parse_dt(owner["until"])
                                  - __import__("datetime").timedelta(seconds=30))
    p.write_text(json.dumps(owner), encoding="utf-8")
    # протухший лок снимается и перезахватывается другим агентом
    resources.acquire("deploy", "claude", ttl_s=600)
    info = resources.active()["deploy"]
    assert info["owner"] == "claude" and info["stale"] is False


def test_resource_name_sanitized(state):
    resources.acquire("Название с ПРОБЕЛАМИ/../..", "opencode")
    names = list(resources.active())
    assert len(names) == 1
    assert "/" not in names[0] and ".." not in names[0]
