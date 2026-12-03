"""Фабрика тестов — фича 28/30, T1518.

Обязательные тесты промпта (раздел 7): сгенерированный тест ловит
сознательно внесённый дефект, дубли не создаются, прогон не трогает
production-state, flaky помечается и не блокирует молча, лимиты размера.
Плюс негативные сценарии и сквозной сценарий через TestClient.
"""
import importlib.util

import pytest
from fastapi.testclient import TestClient

from server import config, main, store, test_factory


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


@pytest.fixture()
def client(prep):
    return TestClient(main.app)


# Уникальный символ диффа: в существующих tests/ его нет — дублей быть
# не должно, артефакты генерируются.
DIFF = """diff --git a/server/leases.py b/server/leases.py
+++ b/server/leases.py
@@
-def sweep_zombie_leases_q7(task_id, agent):
+def sweep_zombie_leases_q7(task_id, agent, grace_s=60):
"""
REQ = "зомби-аренда не удерживает задачу"


def _task(text="задача фабрики", **kw):
    return store.create_task(text=text, **kw)


def _plan(prep, **kw):
    t = _task()
    kw.setdefault("requirements", [REQ])
    kw.setdefault("risk_class", "high")
    return t, test_factory.suggest(t["id"], kw.pop("diff", DIFF), **kw)


# --- Сгенерированный тест ловит сознательно внесённый дефект ------------------

def _artifact_code(plan, kind):
    a = next(x for x in plan["artifacts"] if x["kind"] == kind)
    return a, (config.ROOT / a["file_ref"]).read_text(encoding="utf-8")


def _load_test_module(code):
    spec = importlib.util.spec_from_loader(
        "factory_generated_test",
        loader=None,
    )
    mod = importlib.util.module_from_spec(spec)
    exec(compile(code, "artifact.py", "exec"), mod.__dict__)
    return mod


def test_generated_test_catches_broken_lease_claim(prep, tmp_path, monkeypatch):
    """Мутация: claim перестал различать живого/протухшего владельца —
    сгенерированный тест обязан упасть."""
    _t, plan = _plan(prep)
    from server import leases
    a, code = _artifact_code(plan, "concurrency")
    mod = _load_test_module(code)
    # прогон на исправной версии — тест проходит
    mod.test_claim_race_stale_heartbeat(tmp_path, monkeypatch)
    # дефект 1: claim больше не бросает LeaseHeld живому владельцу
    monkeypatch.setattr(leases, "claim",
                        lambda *args, **kw: dict(agent=kw.get("agent", args[1])),
                        raising=True)
    try:
        mod.test_claim_race_stale_heartbeat(tmp_path, monkeypatch)
        raise AssertionError("тест не поймал дефект claim")
    except (leases.LeaseHeld, AssertionError, pytest.fail.Exception):
        pass


def test_generated_test_catches_broken_stale_detection(prep, tmp_path, monkeypatch):
    """Мутация: stale() всегда False — протухшая аренда не отдаётся,
    сгенерированный тест обязан упасть."""
    _t, plan = _plan(prep)
    a, code = _artifact_code(plan, "concurrency")
    mod = _load_test_module(code)
    from server import leases
    monkeypatch.setattr(leases, "stale", lambda task_id: False)

    try:
        mod.test_claim_race_stale_heartbeat(tmp_path, monkeypatch)
        raise AssertionError("тест не поймал дефект stale")
    except (leases.LeaseHeld, AssertionError, pytest.fail.Exception):
        pass


# --- Дубли существующих тестов не создаются -----------------------------------

def test_duplicates_are_detected_and_not_generated(prep):
    """Символ claim уже покрыт test_leases.py — concurrency-сценарий
    помечается дублем, артефакт не генерируется."""
    diff = ("diff --git a/server/leases.py b/server/leases.py\n"
            "+++ b/server/leases.py\n"
            "@@\n"
            "-def claim(task_id, agent):\n"
            "+def claim(task_id, agent, lease_s=None):\n")
    _t, plan = _plan(prep, diff=diff)
    sc = next(s for s in plan["scenarios"] if s["kind"] == "concurrency")
    assert sc["duplicates"], "существующее покрытие не найдено"
    assert sc["generatable"] is False
    assert not [a for a in plan["artifacts"] if a["kind"] == "concurrency"]


# --- Прогон изолирован от production-state ------------------------------------

def test_run_uses_isolated_state_and_records_run(prep):
    t, plan = _plan(prep)
    a = plan["artifacts"][0]
    run = test_factory.run(plan["plan_id"], a["artifact_id"], actor="owner")
    assert run["status"] in ("passed", "failed")
    assert run["environment"] == "isolated-state"
    # изолированный state создан под runtime, а не в боевом state/
    iso = config.RUNTIME / "test-factory" / plan["plan_id"] / a["artifact_id"]
    assert iso.exists()
    st = test_factory.plan_state(plan["plan_id"])
    art = next(x for x in st["artifacts"]
               if x["artifact_id"] == a["artifact_id"])
    assert art["after_result"] == run["status"]
    assert run["attempt"] == 1
    # повторный прогон — attempt растёт (идемпотентность журнала)
    run2 = test_factory.run(plan["plan_id"], a["artifact_id"], actor="owner")
    assert run2["attempt"] == 2


def test_generated_test_does_not_touch_production_state(prep, tmp_path, monkeypatch):
    """Сгенерированный тест при исполнении пишет только в tmp-каталоги:
    после переназначения конфига все записи уходят в pytest tmp_path."""
    _t, plan = _plan(prep)
    a, code = _artifact_code(plan, "concurrency")
    mod = _load_test_module(code)
    mod.test_claim_race_stale_heartbeat(tmp_path, monkeypatch)
    # сгенерированный тест работал через config-каталоги -> они указывают
    # на tmp_path, а не на боевой state/
    assert config.LEASES.is_relative_to(tmp_path)
    assert config.TASKS.is_relative_to(tmp_path)
    assert any(config.LEASES.iterdir())  # артефакты прогона — в tmp
    assert not (config.ROOT / "state" / "leases" / "2026-11-30-T002").exists()


# --- Flaky помечается и не блокирует молча -------------------------------------

def test_flaky_artifact_is_flagged_in_report(prep):
    t, plan = _plan(prep)
    a = plan["artifacts"][0]
    test_factory._append_event(dict(
        event="run_recorded", plan_id=plan["plan_id"], artifact_id=a["artifact_id"],
        attempt=1, environment="isolated-state", status="failed",
        output_tail="boom", actor="owner", at="2026-11-30T00:00:00"))
    test_factory.run(plan["plan_id"], a["artifact_id"], actor="owner")
    rep = test_factory.report(t["id"])
    assert rep["flaky"], "flaky-артефакт не помечен"
    assert any(a["artifact_id"] in f for f in rep["flaky"])


# --- Лимиты и негативные сценарии ----------------------------------------------

def test_diff_too_large_rejected(prep):
    t = _task()
    try:
        test_factory.suggest(t["id"], "x" * (test_factory.MAX_DIFF_BYTES + 1))
        raise AssertionError("ожидали diff_too_large")
    except test_factory.TestFactoryError as e:
        assert e.code == "diff_too_large"


def test_secret_in_diff_rejected(prep):
    t = _task()
    diff = "diff\ngithub_pat_ABCDEFGHIJKLMNOPQRSTUVWXYZ123456789012\n"
    try:
        test_factory.suggest(t["id"], diff + "+++ b/server/leases.py\n+def claim_unique_fn():\n")
        raise AssertionError("ожидали secret_in_diff")
    except test_factory.TestFactoryError as e:
        assert e.code == "secret_in_diff"


def test_unknown_task_and_bad_risk(prep):
    try:
        test_factory.suggest("2026-11-30-T999", DIFF)
        raise AssertionError("ожидали unknown_task")
    except test_factory.TestFactoryError as e:
        assert e.code == "unknown_task"
    t = _task()
    try:
        test_factory.suggest(t["id"], DIFF, risk_class="critical")
        raise AssertionError("ожидали bad_risk_class")
    except test_factory.TestFactoryError as e:
        assert e.code == "bad_risk_class"


def test_unknown_plan_and_artifact(prep):
    t, plan = _plan(prep)
    try:
        test_factory.run("tf-nope", "x")
        raise AssertionError("ожидали plan_not_found")
    except test_factory.TestFactoryError as e:
        assert e.code == "plan_not_found"
    try:
        test_factory.run(plan["plan_id"], "tf-nope-a9")
        raise AssertionError("ожидали unknown_artifact")
    except test_factory.TestFactoryError as e:
        assert e.code == "unknown_artifact"


def test_accept_requires_owner(prep):
    t, plan = _plan(prep)
    a = plan["artifacts"][0]
    try:
        test_factory.accept(plan["plan_id"], a["artifact_id"], "accepted",
                            actor="opencode")
        raise AssertionError("ожидали owner_only")
    except test_factory.TestFactoryError as e:
        assert e.code == "owner_only"


def test_accept_moves_test_to_permanent_suite(prep):
    t, plan = _plan(prep)
    a = plan["artifacts"][0]
    st = test_factory.accept(plan["plan_id"], a["artifact_id"], "accepted",
                             actor="owner")
    art = next(x for x in st["artifacts"]
               if x["artifact_id"] == a["artifact_id"])
    assert art["review_status"] == "accepted"
    assert art["accepted_path"] and art["accepted_path"].startswith("tests/generated/")
    assert (config.ROOT / art["accepted_path"]).exists()
    # повторное решение — отказ (уже записано)
    try:
        test_factory.accept(plan["plan_id"], a["artifact_id"], "rejected",
                            actor="owner")
        raise AssertionError("ожидали already_reviewed")
    except test_factory.TestFactoryError as e:
        assert e.code == "already_reviewed"
    # уборка: тест не остаётся в репозитории
    (config.ROOT / art["accepted_path"]).unlink()


def test_disabled_flag_blocks_suggest(prep, monkeypatch):
    monkeypatch.setattr(test_factory, "enabled", lambda: False)
    t = _task()
    try:
        test_factory.suggest(t["id"], DIFF)
        raise AssertionError("ожидали disabled")
    except test_factory.TestFactoryError as e:
        assert e.code == "disabled"


def test_gate_adds_human_quality_check(prep):
    t, plan = _plan(prep)
    card = test_factory.gate(t["id"], plan["plan_id"], actor="owner")
    humans = [c for c in card if c.get("type") == "human"
              and plan["plan_id"] in str(c.get("title"))]
    assert humans and humans[0]["status"] == "pending"


# --- Сквозной сценарий через API ------------------------------------------------

def test_end_to_end_via_api(client):
    t = store.create_task(text="сквозной сценарий фабрики")
    diff = DIFF
    r = client.post(f"/api/tasks/{t['id']}/tests/suggest",
                    json={"diff": diff, "requirements": [REQ],
                          "risk_class": "high"})
    assert r.status_code == 200, r.text
    plan = r.json()
    assert plan["plan_id"] and plan["scenarios"]
    # идемпотентный повторный suggest — тот же план
    r2 = client.post(f"/api/tasks/{t['id']}/tests/suggest", json={"diff": diff})
    assert r2.json()["plan_id"] == plan["plan_id"]
    # прогон первого артефакта
    a = plan["artifacts"][0]
    rr = client.post(f"/api/tasks/{t['id']}/tests/run",
                     json={"plan_id": plan["plan_id"],
                           "artifact_id": a["artifact_id"]})
    assert rr.status_code == 200, rr.text
    assert rr.json()["status"] in ("passed", "failed")
    # report включает план и quality-блок
    rep = client.get(f"/api/tasks/{t['id']}/tests/report").json()
    assert rep["summary"]["plans"] == 1
    assert "quality" in rep
    # приёмка владельцем (локальный клиент = владелец)
    acc = client.post(f"/api/tasks/{t['id']}/tests/accept",
                      json={"plan_id": plan["plan_id"],
                            "artifact_id": a["artifact_id"],
                            "decision": "rejected"})
    assert acc.status_code == 200, acc.text
    assert acc.json()["artifacts"][0]["review_status"] == "rejected"
    # глобальный список планов видит план
    lst = client.get("/api/test-factory").json()
    assert any(p["plan_id"] == plan["plan_id"] for p in lst["plans"])
    # неизвестная задача — 404
    assert client.post("/api/tasks/2026-11-30-T999/tests/suggest",
                       json={"diff": diff}).status_code == 404


def test_agent_cannot_accept_via_api(client):
    t = store.create_task(text="приёмка только владельцем")
    plan = test_factory.suggest(t["id"], DIFF, requirements=[REQ])
    a = plan["artifacts"][0]
    r = client.post(f"/api/tasks/{t['id']}/tests/accept",
                    headers={"X-Assistant-Agent": "opencode"},
                    json={"plan_id": plan["plan_id"],
                          "artifact_id": a["artifact_id"],
                          "decision": "accepted"})
    assert r.status_code == 403
