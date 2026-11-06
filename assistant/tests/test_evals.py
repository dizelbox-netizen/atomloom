"""Тесты Фазы 9 (T384): Evaluation & Improvement.

Проверяются: метрики навыка из runs.jsonl + задач-экземпляров (агрегация по
версиям шаблона, done_rate, длительность, фидбек), эталонный набор
(evals.jsonl: сохранение с валидацией, дубли id, пустые criteria), запуск
эталонов (создание обычных экземпляров с критериями и тегом eval, флаг
ASSISTANT_EVALS_ENABLED), API эндпоинты metrics/evals/evals/run.
"""
import json

import pytest
from fastapi.testclient import TestClient

from server import config, evals, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES):
        d.mkdir(parents=True)


def _mk_task_file(task_id, status="done", version=None,
                  created="2026-11-01T10:00:00", updated="2026-11-01T10:30:00",
                  feedback=None):
    meta = dict(id=task_id, status=status, created=created, updated=updated)
    if version:
        meta["skill_version"] = version
    if feedback is not None:
        meta["feedback_score"] = feedback
    (config.TASKS / (task_id + ".md")).write_text(
        "---\n" + "\n".join("%s: %s" % (k, json.dumps(v, ensure_ascii=False))
                              for k, v in meta.items()) +
        "\n---\n\nтело задачи\n", encoding="utf-8")


def _mk_run(name, task_id, version=None, status="done",
            created="2026-11-01T10:00:00", updated="2026-11-01T10:30:00",
            feedback=None):
    runs_p = config.SKILLS / name / "runs.jsonl"
    with runs_p.open("a", encoding="utf-8") as f:
        f.write(json.dumps(dict(at=created, task_id=task_id,
                                trigger="manual")) + "\n")
    _mk_task_file(task_id, status=status, version=version, created=created,
                  updated=updated, feedback=feedback)


def test_metrics_aggregates_by_version(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = "навык-метрики"
    store.ensure_skill(name, context="шаблон")
    _mk_run(name, "t1", version=1, status="done",
            updated="2026-11-01T10:30:00", feedback=1)
    _mk_run(name, "t2", version=1, status="done",
            updated="2026-11-01T10:10:00", feedback=0)
    _mk_run(name, "t3", version=2, status="blocked")
    m = evals.skill_metrics(name)
    assert m["runs"] == 3
    v1 = next(v for v in m["versions"] if v["version"] == "1")
    v2 = next(v for v in m["versions"] if v["version"] == "2")
    assert v1["runs"] == 2 and v1["done_rate"] == 1.0
    assert v1["avg_duration_s"] == 1200
    assert v1["avg_feedback"] == 0.5
    assert v2["blocked"] == 1 and v2["done_rate"] == 0


def test_evals_save_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = "навык-эталоны"
    store.ensure_skill(name, context="шаблон")
    cases = evals.save_evals(name, [
        dict(id="c1", title="простой случай", inputs=dict(date="2026-11-01"),
             criteria=["таблица с цифрами", "указаны источники"]),
        dict(criteria=["минимальный без id"]),
    ])
    assert [c["id"] for c in cases] == ["c1", "case-2"]
    # персистентность
    assert evals.list_evals(name)[0]["title"] == "простой случай"
    # дубли id
    with pytest.raises(ValueError):
        evals.save_evals(name, [dict(id="x", criteria=["a"]),
                                dict(id="x", criteria=["b"])])
    # пустые criteria
    with pytest.raises(ValueError):
        evals.save_evals(name, [dict(id="y")])
    # пустой список
    with pytest.raises(ValueError):
        evals.save_evals(name, [])


def test_evals_run_creates_instances_with_criteria(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "WORKFLOW_ENABLED", False)
    name = "навык-запуск-эталонов"
    store.ensure_skill(name, context="шаблон")
    evals.save_evals(name, [dict(id="c1", criteria=["критерий один"])])

    r = evals.run_evals(name, by="owner")
    assert r["ok"] and len(r["created"]) == 1
    tid = r["created"][0]["task_id"]
    t = store.read_task(tid)
    assert t["skill"] == name
    assert "критерий один" in t["text"]
    assert evals.eval_case_of_task(t) == "c1"
    assert "eval" in (t.get("tags") or [])


def test_evals_run_respects_flag(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "EVALS_ENABLED", False)
    name = "навык-флаг"
    store.ensure_skill(name, context="шаблон")
    evals.save_evals(name, [dict(id="c1", criteria=["a"])])
    with pytest.raises(PermissionError):
        evals.run_evals(name)


def test_api_metrics_and_evals(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "WORKFLOW_ENABLED", False)
    from server import main
    client = TestClient(main.app)
    name = "навык-api"
    store.ensure_skill(name, context="шаблон")
    _mk_run(name, "t9", version=1, status="done")

    r = client.get("/api/skills/" + name + "/metrics")
    assert r.status_code == 200
    assert r.json()["runs"] == 1

    r = client.post("/api/skills/" + name + "/evals",
                    json=dict(cases=[dict(id="c1", criteria=["ok"])]))
    assert r.status_code == 200

    r = client.get("/api/skills/" + name + "/evals")
    assert r.status_code == 200 and r.json()["cases"][0]["id"] == "c1"

    r = client.post("/api/skills/" + name + "/evals/run", json=dict())
    assert r.status_code == 200
    assert len(r.json()["created"]) == 1

    # невалидный набор - 400
    r = client.post("/api/skills/" + name + "/evals", json=dict(cases=[]))
    assert r.status_code == 400

    # неизвестный навык - 404
    assert client.get("/api/skills/нет-такого/metrics").status_code == 404
