"""Совет экспертов (AI Council, промпт 05/30, T1503): независимость
экспертов, честные статусы решения, бюджет/таймаут, workspace-изоляция.

Обязательные кейсы промпта: два эксперта ошибаются одинаково — результат
НЕ становится verified; одна ветка падает — partial/inconclusive; доступен
только один исполнитель — нет ложной независимости; два code run не пишут
в один workspace; бюджет и таймаут ограничивают попытки.
"""
import json
import time

import pytest
from fastapi.testclient import TestClient

from server import config, council, llm, main, store


def _prep(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "INBOX", "RUNTIME", "SKILLS", "LEASES",
                 "RESULTS", "ARTIFACTS", "CLAIMS", "COUNCILS", "WORKSPACES",
                 "STATE"):
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for attr in ("TASKS", "META", "INBOX", "RUNTIME", "SKILLS", "LEASES",
                 "RESULTS", "ARTIFACTS", "CLAIMS", "COUNCILS", "WORKSPACES"):
        getattr(config, attr).mkdir(parents=True, exist_ok=True)


def _fake_llm(monkeypatch, answer_a, answer_b, reviewer_answer=None,
              sleep_s=0):
    """Фейковые провайдеры и роли: fake-a/fake-b — эксперты, fake-rev —
    adviser (reviewer)."""

    def make_fn(answer):
        def fn(model, messages, *, system=None, tools=None, temperature=None):
            if sleep_s:
                time.sleep(sleep_s)
            return llm.LLMResponse(text=answer)
        return fn

    llm.PROVIDERS["fake-a"] = make_fn(answer_a)
    llm.PROVIDERS["fake-b"] = make_fn(answer_b)
    if reviewer_answer is not None:
        llm.PROVIDERS["fake-rev"] = make_fn(reviewer_answer)
    roles = dict(
        exec=[dict(provider="fake-a", model="m-a"),
              dict(provider="fake-b", model="m-b")],
        adviser=[dict(provider="fake-rev", model="m-rev")],
    )
    monkeypatch.setattr(config, "llm_roles",
                        lambda role: list(roles.get(role) or []))


def _opinion(text):
    return json.dumps(dict(
        proposal=text, assumptions=["допущение 1"],
        evidence_refs=[], tests=["прогнать тесты"],
        failure_modes=["может не взойти"],
        confidence_description="уверен на 7/10"))


def _review(selected, sel_status="preference"):
    return json.dumps(dict(
        scores=dict(корректность=dict(
            E01="сильная сторона: простота", E02="слабее по рискам")),
        selected=selected, selected_status=sel_status,
        unresolved=["расходятся в оценке стоимости"], summary="итог"))


def _wait_done(task_id, timeout_s=10):
    deadline = time.monotonic() + timeout_s
    while time.monotonic() < deadline:
        run = council.council_get(task_id)
        if run and run.get("status") in ("completed", "failed"):
            return run
        time.sleep(0.05)
    raise AssertionError("совет не завершился за %s c" % timeout_s)


# --- обязательные кейсы ------------------------------------------------------

def test_identical_experts_not_verified(tmp_path, monkeypatch):
    """Два эксперта ошибаются одинаково: reviewer выбирает вариант, но без
    фактических проверок verified_by пуст — результат не verified."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Сложная архитектурная задача")
    _fake_llm(monkeypatch, _opinion("вариант А"), _opinion("вариант А"),
              reviewer_answer=_review("E01", "verified"))
    run = council.run_council(t["id"], background=False, max_experts=2)
    assert run["status"] == "completed"
    assert len(run["opinions"]) == 2
    assert run["decision"]["selected"] == "E01"
    assert run["comparison"]["selected_status"] == "preference"  # понижен
    assert run["decision"]["verified_by"] == []
    assert any("verified" in u for u in run["decision"]["unresolved"])


def test_one_branch_failed_is_not_decided(tmp_path, monkeypatch):
    """Одна ветка падает: по политике — partial/inconclusive (меньше двух
    мнений), упавшая ветка названа в unresolved, ложного verified нет."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("вариант А"), "модель сломалась",
              reviewer_answer=_review("E01"))
    run = council.run_council(t["id"], background=False, max_experts=2)
    assert len(run["opinions"]) == 1
    assert run["experts"][1]["status"] == "failed"
    assert run["decision"]["status"] in ("partial", "inconclusive")
    assert any("упавшие ветки" in u for u in run["decision"]["unresolved"])


def test_single_provider_no_false_independence(tmp_path, monkeypatch):
    """Доступен один исполнитель: три вызова одной модели не совет —
    experts_independent=False и решение inconclusive."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    llm.PROVIDERS["fake-a"] = (
        lambda m, ms, **kw: llm.LLMResponse(text=_opinion("единственный")))
    monkeypatch.setattr(
        config, "llm_roles",
        lambda role: [dict(provider="fake-a", model="m-a")]
        if role == "exec" else [])
    run = council.run_council(t["id"], background=False, max_experts=2)
    assert len(run["experts"]) == 1
    assert run["experts_independent"] is False
    assert run["decision"]["status"] in ("inconclusive", "partial")
    assert any("независимость" in u for u in run["decision"]["unresolved"])


def test_expert_workspaces_unique(tmp_path, monkeypatch):
    """Два code run не пишут в один workspace: каждому эксперту — свой."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), _opinion("Б"),
              reviewer_answer=_review("E02"))
    run = council.run_council(t["id"], background=False, max_experts=2)
    ws = [e["workspace"] for e in run["experts"]]
    assert len(ws) == len(set(ws))
    assert all(w.endswith("e01") or w.endswith("e02") for w in ws)


def test_budget_limits_attempts(tmp_path, monkeypatch):
    """Бюджет ограничивает попытки: при budget=2 reviewer не вызван,
    решение inconclusive, лишних вызовов модели нет."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    calls = []

    def fn(model, messages, *, system=None, tools=None, temperature=None):
        calls.append(model)
        return llm.LLMResponse(text=_opinion("вариант"))

    llm.PROVIDERS["fake-a"] = fn
    llm.PROVIDERS["fake-b"] = fn
    monkeypatch.setattr(
        config, "llm_roles",
        lambda role: [dict(provider="fake-a", model="m-a"),
                      dict(provider="fake-b", model="m-b")])
    run = council.run_council(t["id"], background=False, budget=2, max_experts=2)
    assert run["decision"]["status"] == "inconclusive"
    assert run["comparison"] is None  # бюджет не дошёл до reviewer
    assert len(calls) == 2


def test_timeout_marks_branch(tmp_path, monkeypatch):
    """Таймаут ограничивает попытку: зависший эксперт — timeout-ветка."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), "", reviewer_answer=_review("E01"))

    def slow(model, messages, *, system=None, tools=None, temperature=None):
        time.sleep(8)
        return llm.LLMResponse(text=_opinion("медленно"))

    llm.PROVIDERS["fake-b"] = slow
    run = council.run_council(t["id"], background=False, timeout_s=5, max_experts=2)
    statuses = dict((e["candidate_id"], e["status"]) for e in run["experts"])
    assert statuses["E02"] == "timeout"


def test_idempotent_repeat_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), _opinion("Б"),
              reviewer_answer=_review("E01"))
    r1 = council.run_council(t["id"], background=False, max_experts=2, idempotency_key="k1")
    r2 = council.run_council(t["id"], background=False, max_experts=2, idempotency_key="k1")
    assert r1["run_id"] == r2["run_id"]


def test_active_run_not_duplicated(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), _opinion("Б"),
              reviewer_answer=_review("E01"), sleep_s=3)
    r1 = council.run_council(t["id"], background=True, max_experts=2)  # фоновый, ещё идёт
    r2 = council.run_council(t["id"], background=False, max_experts=2)
    assert r2["run_id"] == r1["run_id"]
    _wait_done(t["id"], timeout_s=20)


def test_owner_decision_verified(tmp_path, monkeypatch):
    """verified_by заполняет только владелец фактическими проверками."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), _opinion("Б"),
              reviewer_answer=_review("E02"))
    council.run_council(t["id"], background=False, max_experts=2)
    run = council.owner_decision(t["id"], "E02", comment="тесты прошли",
                                 verified_by=[dict(kind="test", ref="pytest")])
    assert run["decision"]["selected"] == "E02"
    assert run["decision"]["verified"] is True
    with pytest.raises(ValueError):
        council.owner_decision(t["id"], "E09")


def test_council_api_flow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    _fake_llm(monkeypatch, _opinion("А"), _opinion("Б"),
              reviewer_answer=_review("E01"))
    client = TestClient(main.app)
    assert client.get("/api/tasks/%s/council" % t["id"]).status_code == 404
    r = client.post("/api/tasks/%s/council/run" % t["id"],
                    json=dict(criteria=["цена"]))
    assert r.status_code == 200
    run = _wait_done(t["id"])
    assert run["decision"]["selected"] in ("E01", "E02")
    got = client.get("/api/tasks/%s/council" % t["id"]).json()
    assert got["schema_version"] == council.SCHEMA_VERSION
    assert client.post("/api/tasks/%s/council/decision" % t["id"],
                       json=dict(selected="E01")).status_code == 200
    assert client.post("/api/tasks/%s/council/decision" % t["id"],
                       json=dict(selected="E09")).status_code == 400
    assert client.post("/api/tasks/nope/council/run",
                       json=dict()).status_code == 404


def test_should_council_off_for_simple_tasks(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="привет")
    assert council.should_council(t) is False


def test_extract_json_tolerates_wrappers():
    text = "Вот мой ответ:\n" + json.dumps(dict(proposal="ок"))
    assert council._extract_json(text)["proposal"] == "ок"
    assert council._extract_json("нет здесь ничего") is None
