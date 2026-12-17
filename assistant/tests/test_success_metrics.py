"""Тесты метрик успеха (T524): расчёт 11 показателей, baseline, цели, API."""
from __future__ import annotations

import json

import pytest

from server import config, store, success_metrics as sm


@pytest.fixture()
def env(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "RUNTIME", "LEASES", "SKILLS"):
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
        getattr(config, attr).mkdir(parents=True, exist_ok=True)
    return tmp_path


def _iso(epoch: float) -> str:
    from datetime import datetime, timezone
    return datetime.fromtimestamp(epoch, timezone.utc).isoformat()


def _mk_task(tid: str, *, status="open", history=None, result="",
             tags=None, parent="", skill="", quality=None, rework_count=0):
    t = store.create_task(text=f"задача {tid}", tags=tags or [])
    fields = {"status": status}
    if history is not None:
        fields["history"] = history
    if result:
        fields["result"] = result
    if parent:
        fields["parent"] = parent
    if skill:
        fields["skill"] = skill
    if quality is not None:
        fields["quality"] = quality
    if rework_count:
        fields["rework_count"] = rework_count
    return store.update_task(t["id"], **fields)


def _hist(*events):
    return [{"at": _iso(ts), "from": f, "to": t, "reason": r}
            for ts, f, t, r in events]


def test_first_pass_and_rework(env):
    now = 1_700_000_000.0
    # чистое выполнение с первой попытки
    _mk_task("a1", status="done", result="готово",
             history=_hist((now - 7200, "open", "in_progress", "claim"),
                           (now - 3600, "in_progress", "done", "OK")))
    # выполнение с просрочкой аренды и возвратом в очередь
    _mk_task("a2", status="done", result="готово",
             history=_hist((now - 90000, "open", "in_progress", "claim"),
                           (now - 80000, "in_progress", "open", "lease expired"),
                           (now - 70000, "open", "in_progress", "claim"),
                           (now - 60000, "in_progress", "done", "OK")))
    d = sm.compute()
    m = d["metrics"]
    assert m["first_pass_success"]["value"] == pytest.approx(0.5)
    assert m["lease_failure_rate"]["expired"] == 1
    assert m["recovery_success"]["recovered"] == 1
    assert m["recovery_success"]["n"] == 1
    assert m["completion_time"]["n"] == 2


def test_false_completion_window(env):
    now = 1_700_000_000.0
    # переоткрытие в окне подтверждения — не false completion
    _mk_task("b1", status="done", result="готово",
             history=_hist((now - 7200, "open", "in_progress", "claim"),
                           (now - 5000, "in_progress", "done", "OK"),
                           (now - 4000, "done", "open",
                            "уточнение владельца — снова в работе"),
                           (now - 3000, "open", "in_progress", "claim"),
                           (now - 2000, "in_progress", "done", "OK")))
    # переоткрытие после окна (55 ч) — false completion
    _mk_task("b2", status="open", result="готово",
             history=_hist((now - 202000, "open", "in_progress", "claim"),
                           (now - 200000, "in_progress", "done", "OK"),
                           (now - 1000, "done", "open", "release")))
    d = sm.compute()
    m = d["metrics"]
    assert m["false_completion_rate"]["reopened_late"] == 1
    assert m["false_completion_rate"]["reopened_total"] == 2
    assert m["rework_rate"]["value"] == pytest.approx(1.0)
    # verified: b1 остаётся подтверждённой, b2 — нет
    assert m["verified_success_rate"]["value"] == pytest.approx(0.5)


def test_verified_strict_requires_quality(env):
    now = 1_700_000_000.0
    _mk_task("c1", status="done", result="ок",
             quality=[{"id": "q1", "type": "script", "title": "проверка",
                       "status": "passed"}],
             history=_hist((now - 100, "open", "in_progress", "claim"),
                           (now - 50, "in_progress", "done", "OK")))
    _mk_task("c2", status="done", result="ок",
             quality=[{"id": "q1", "type": "script", "title": "проверка",
                       "status": "pending"}],
             history=_hist((now - 100, "open", "in_progress", "claim"),
                           (now - 50, "in_progress", "done", "OK")))
    m = sm.compute()["metrics"]
    v = m["verified_success_rate"]
    assert v["n"] == 2
    assert v["strict_value"] == pytest.approx(0.5)


def test_tool_reliability_and_cost(env, tmp_path):
    rows = [{"at": "2026-11-06T10:00:00+00:00", "tool": "exec", "ok": True},
            {"at": "2026-11-06T10:01:00+00:00", "tool": "exec", "ok": False},
            {"at": "2026-11-06T10:02:00+00:00", "tool": "fetch", "ok": True}]
    (config.AUDIT / "bridge-audit.jsonl").write_text(
        "\n".join(json.dumps(r) for r in rows) + "\n", encoding="utf-8")
    llm_rows = [{"ok": True, "usage": {"total_tokens": 100}},
                {"ok": False, "usage": {"total_tokens": 999}}]
    (config.AUDIT / "llm-metrics.jsonl").write_text(
        "\n".join(json.dumps(r) for r in llm_rows) + "\n", encoding="utf-8")
    (config.AUDIT / "actions-audit.jsonl").write_text(
        json.dumps({"at": "x", "action": "policy.deny"}) + "\n"
        + json.dumps({"at": "x", "action": "policy.violation"}) + "\n",
        encoding="utf-8")
    m = sm.compute()["metrics"]
    assert m["tool_reliability"]["bridge"]["ok"] == 2
    assert m["tool_reliability"]["bridge"]["total"] == 3
    assert m["cost_per_verified_task"]["llm_tokens_ok_total"] == 100
    assert m["security_policy_violations"]["denies"] == 1
    assert m["security_policy_violations"]["recorded_violations"] == 1


def test_retrieval_quality_is_na(env):
    m = sm.compute()["metrics"]
    assert m["retrieval_quality"]["status"] == "n/a"
    assert m["retrieval_quality"]["value"] is None


def test_goals_respect_min_sample(env):
    d = sm.compute()
    g = sm.goals_document(d)
    # выборок нет — количественные цели не ставятся
    assert g["global"]["verified_success_rate"]["target"] is None
    assert g["by_category"] == {}
    assert any("n >=" in r for r in g["rules"])


def test_goals_with_sufficient_sample(env):
    now = 1_700_000_000.0
    hist = _hist((now - 100, "open", "in_progress", "claim"),
                 (now - 50, "in_progress", "done", "OK"))
    for i in range(sm.MIN_SAMPLE_FOR_TARGET):
        _mk_task(f"w{i}", status="done", result="ок", tags=["subtask"],
                 parent="p1", history=hist)
    d = sm.compute()
    g = sm.goals_document(d)
    assert g["global"]["verified_success_rate"]["target"] is not None
    wf = g["by_category"].get("workflow")
    assert wf and wf["target_verified_rate"] == pytest.approx(1.0)


def test_baseline_write_idempotent(env):
    d = sm.compute()
    doc1 = sm.write_baseline(goals=sm.goals_document(d))
    assert (config.META / "metrics-baseline.json").exists()
    doc2 = sm.write_baseline(goals=sm.goals_document(d))
    # идемпотентность: без replace=True прежний baseline не теряется
    assert doc2.get("previous_captured_at") == doc1["captured_at"]
    loaded = sm.read_baseline()
    assert loaded["baseline"]["sample"]["done_total"] >= 0


def test_api_metrics_success(env):
    from fastapi.testclient import TestClient
    client = TestClient(__import__("server.main", fromlist=["app"]).app)
    r = client.get("/api/metrics/success")
    assert r.status_code == 200
    body = r.json()
    # 11 исходных метрик + 3 новых (assistant-005, T739):
    # accepted_result_quality, owner_effort, continuation_reliability
    assert len(body["current"]["metrics"]) == 14
    r2 = client.post("/api/metrics/success/baseline", json={})
    assert r2.status_code == 200
    assert r2.json()["captured_at"]
    r3 = client.get("/api/metrics/success")
    assert r3.json()["captured_at"]
    assert r3.json()["goals"]


def test_feedback_and_continuation_metrics(env):
    # assistant-005 (T739): разметка обратной связи, усилия владельца,
    # надёжность продолжения, полная цена (p50 в cost)
    now = 1_700_000_000.0
    t = _mk_task("f1", status="done", result="готово",
                 history=_hist((now - 9000, "open", "in_progress", "claim"),
                               (now - 8000, "in_progress", "done", "OK"),
                               (now - 7000, "in_progress", "open", "release"),
                               (now - 6000, "open", "in_progress", "claim"),
                               (now - 5000, "in_progress", "done", "OK")))
    store.update_task(t["id"], feedback_score=0.8)
    store.append_note(t["id"], "что там?")
    store.append_note(t["id"], "добавь ещё таблицу")
    _mk_task("f2", status="open",
             history=_hist((now - 900, "open", "in_progress", "claim"),
                           (now - 800, "in_progress", "open", "release")))
    d = sm.compute()
    m = d["metrics"]
    cont = m["continuation_reliability"]
    assert cont["n"] == 2
    assert cont["resumed_done"] == 1
    assert cont["value"] == pytest.approx(0.5)
    effort = m["owner_effort"]
    assert effort["n"] == 1
    assert effort["owner_notes_on_done"] == 2
    assert effort["by_class"]["status_question"] == 1
    assert effort["by_class"]["new_scope"] == 1
    acc = m["accepted_result_quality"]
    assert acc["n"] == 1
    assert acc["avg_feedback"] == pytest.approx(0.8)
    assert "completion_p50_h" in m["cost_per_verified_task"]


def test_owner_notes_exclude_agent_notes(env):
    # заметки агентов не считаются усилиями владельца
    now = 1_700_000_000.0
    t = _mk_task("g1", status="done", result="готово",
                 history=_hist((now - 3000, "open", "in_progress", "claim"),
                               (now - 2000, "in_progress", "done", "OK")))
    store.append_note(t["id"], "[агент] T739: шаг сделан")
    store.append_note(t["id"], "неверный вывод")
    d = sm.compute()
    effort = d["metrics"]["owner_effort"]
    assert effort["owner_notes_on_done"] == 1
    assert effort["by_class"]["error_fix"] == 1
    assert effort["by_class"].get("other", 0) == 0
