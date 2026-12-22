"""Слайды артефакта-презентации: роут GET /api/tasks/<id>/artifacts/<aid>/deck
(уточнение владельца 22.12: у «Результаты и артефакты» тоже должны быть
контролы просмотра, включая .pptx). Файл отдаётся только изнутри state/."""
from pathlib import Path

import pytest

pptx = pytest.importorskip("pptx")
from fastapi.testclient import TestClient  # noqa: E402
from pptx import Presentation  # noqa: E402

from server import config, main, results, store  # noqa: E402


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS):
        d.mkdir(parents=True)
    return TestClient(main.app)


def _make_pptx(path: Path):
    prs = Presentation()
    slide = prs.slides.add_slide(prs.slide_layouts[1])
    slide.shapes.title.text = "Титул"
    prs.save(str(path))


def test_artifact_deck_returns_slides(client, tmp_path):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    f = config.STATE / "demo.pptx"
    f.parent.mkdir(parents=True, exist_ok=True)
    _make_pptx(f)
    art = results.register_artifact(tid, "file", path=f)
    resp = client.get("/api/tasks/%s/artifacts/%s/deck" % (tid, art["id"]))
    assert resp.status_code == 200, resp.text
    deck = resp.json()
    assert deck["slides"] and deck["slides"][0]["title"] == "Титул"


def test_artifact_deck_404_for_text_artifact(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    art = results.register_artifact(tid, "log", content="лог прогона")
    resp = client.get("/api/tasks/%s/artifacts/%s/deck" % (tid, art["id"]))
    assert resp.status_code == 404


def test_artifact_deck_404_for_unknown(client):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    assert client.get(
        "/api/tasks/%s/artifacts/nope/deck" % tid).status_code == 404


def test_artifact_deck_403_outside_state(client, tmp_path):
    tid = client.post("/api/tasks", json=dict(text="Задача")).json()["id"]
    f = tmp_path / "вне-state.pptx"  # внутри ROOT, но вне config.STATE
    _make_pptx(f)
    art = results.register_artifact(tid, "file", path=f)
    resp = client.get("/api/tasks/%s/artifacts/%s/deck" % (tid, art["id"]))
    assert resp.status_code == 403
