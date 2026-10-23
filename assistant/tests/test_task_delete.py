"""DELETE /api/tasks/<id> — физическое удаление системных задач (по поручению
владельца 22.10: экземпляры системных навыков не копятся в архиве)."""

import pytest
from fastapi.testclient import TestClient

from server import config, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    from server import main
    return main


def test_delete_system_task(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        t = c.post("/api/tasks", json={"text": "системная", "source": "skill"}).json()
        tid = t["id"]
        r = c.delete(f"/api/tasks/{tid}")
        assert r.status_code == 200
        assert store_check(tmp_path, tid) is False
        # повторно — 404
        assert c.delete(f"/api/tasks/{tid}").status_code == 404


def test_delete_owner_task_rejected(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        t = c.post("/api/tasks", json={"text": "задача владельца"}).json()
        tid = t["id"]
        r = c.delete(f"/api/tasks/{tid}")
        assert r.status_code == 409
        assert store_check(tmp_path, tid) is True


def store_check(tmp_path, tid):
    from server.store import _task_path
    return _task_path(tid).exists()
