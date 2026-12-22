"""Метрики используют один временной срез и показывают неполноту фактов."""
from datetime import datetime, timezone

import pytest

from server import quality_dash, results


NOW = datetime(2026, 11, 17, 12, tzinfo=timezone.utc)


@pytest.fixture()
def metrics(monkeypatch):
    class Clock(datetime):
        @classmethod
        def now(cls, tz=None):
            return NOW if tz else NOW.replace(tzinfo=None)

    monkeypatch.setattr(quality_dash, "datetime", Clock)
    tasks, contracts = [], {}
    monkeypatch.setattr(quality_dash.store, "list_tasks", lambda **kwargs: tasks)
    monkeypatch.setattr(results, "read_result", lambda tid: contracts.get(tid))
    monkeypatch.setattr(results, "read_result_full", lambda tid:
                        {"result": contracts[tid]} if tid in contracts else None)
    return tasks, contracts


def event(to, at="2026-11-16T12:00:00", frm="open", **kwargs):
    return dict(to=to, at=at, **{"from": frm}, **kwargs)


def task(tid, history=None, **kwargs):
    return dict(id=tid, status="done", created="2026-10-01T00:00:00",
                updated="2026-11-16T12:00:00", history=history or [], **kwargs)


def test_reopen_rate_counts_distinct_tasks_in_both_parts(metrics):
    tasks, _ = metrics
    tasks.extend([
        task("reworked", [event("done"), event("open", frm="done"),
                          event("done"), event("open", frm="done"), event("done")]),
        task("clean", [event("in_progress"), event("done")]),
    ])
    d = quality_dash.dashboard()
    assert (d["reopened"], d["reopened_tasks"], d["reopen_denominator"]) == (2, 1, 2)
    assert d["reopen_rate"] == 0.5


def test_empty_sample_is_not_zero_percent_success(metrics):
    d = quality_dash.dashboard()
    assert d["reopen_rate"] is None
    assert d["first_try_rate"] is None
    assert d["avg_attempts"] is None
    assert d["false_completion_rate"] is None


def test_unknown_attempts_and_old_reopen_are_not_first_try(metrics):
    tasks, _ = metrics
    tasks.extend([
        task("unknown", [event("done")]),
        task("retry", [event("open", "2026-10-20T12:00:00", frm="done"),
                       event("in_progress"), event("done")], attempts=0),
        task("clean", [event("in_progress"), event("done")], attempts=1),
    ])
    d = quality_dash.dashboard()
    assert (d["first_try_done"], d["retried_done"], d["first_try_unknown"]) == (1, 1, 1)
    assert d["first_try_rate"] == 0.5
    assert d["attempts_measured"] == 2
    assert d["attempts_unknown"] == 1
    assert d["avg_attempts"] == 1


def test_attempt_counter_prevents_false_first_try(metrics):
    tasks, _ = metrics
    tasks.append(task("retry", [event("in_progress"), event("done")], attempts=3))
    d = quality_dash.dashboard()
    assert d["first_try_done"] == 0
    assert d["retried_done"] == 1
    assert d["avg_attempts"] == 3


def test_completion_uses_status_time_and_duration_uses_same_window(metrics):
    tasks, _ = metrics
    tasks.extend([
        task("old", [event("in_progress", "2026-10-01T00:00:00"),
                     event("done", "2026-10-01T03:00:00")]),
        task("new", [event("in_progress", "2026-11-16T11:58:00"), event("done")]),
    ])
    d = quality_dash.dashboard()
    assert d["done"] == 1  # поздняя заметка не становится новым завершением
    assert d["median_solve_s"] == 120
    assert d["solved_measured"] == 1


def test_blocked_duration_and_missing_created_are_measurable(metrics):
    tasks, _ = metrics
    t = task("blocked", [event("in_progress", "2026-11-16T11:59:00"),
                         event("blocked")])
    t.update(status="blocked", created=None)
    tasks.append(t)
    d = quality_dash.dashboard()
    assert (d["median_solve_s"], d["solved_measured"]) == (60, 1)


def test_legacy_completion_is_explicitly_estimated(metrics):
    tasks, _ = metrics
    tasks.append(task("legacy"))
    d = quality_dash.dashboard()
    assert (d["done"], d["done_time_estimated"], d["first_try_unknown"]) == (1, 1, 1)
    assert d["avg_attempts"] is None
    assert d["data_quality"]["history_missing_tasks"] == 1


def test_capped_history_does_not_claim_exact_attempts_or_duration(metrics):
    tasks, _ = metrics
    tasks.append(task("capped", [event("open")] * 98 + [event("in_progress"), event("done")]))
    d = quality_dash.dashboard()
    assert d["first_try_unknown"] == 1
    assert d["avg_attempts"] is None
    assert d["median_solve_s"] is None
    assert d["data_quality"]["history_capped_tasks"] == 1


def test_pending_contract_and_pending_checks_do_not_count_as_checked(metrics):
    tasks, contracts = metrics
    tasks.extend([
        task("pending", [event("done")]),
        task("auto-verified", [event("done")]),
        task("checked", [event("done")], quality=[dict(status="passed")]),
        task("quality-pending", [event("done")], quality=[dict(status="pending")]),
    ])
    contracts.update({
        "pending": dict(outcome="verification_pending", checks=[dict(status="pending")]),
        "auto-verified": dict(outcome="verified", checks=[dict(status="pending")]),
    })
    d = quality_dash.dashboard()
    assert (d["checked_done"], d["unchecked_done"], d["check_coverage"]) == (1, 3, 0.25)
    assert d["false_completion_rate"] == 0


def test_reopen_for_new_scope_is_not_proof_of_bad_result(metrics):
    tasks, contracts = metrics
    tasks.extend([
        task("scope", [event("done"), event("open", frm="done"), event("done")]),
        task("bad", [event("done")]),
    ])
    contracts.update({
        "scope": dict(checks=[dict(status="passed")]),
        "bad": dict(outcome="needs_rework"),
    })
    d = quality_dash.dashboard()
    assert (d["checked_done"], d["false_completed"], d["false_completion_rate"]) == (2, 1, 0.5)


def test_version_bound_independent_review_counts_as_check(metrics, monkeypatch):
    tasks, _ = metrics
    tasks.append(task("reviewed", [event("done")]))
    monkeypatch.setattr(results, "read_result_full", lambda tid: dict(
        result=dict(outcome="verified", checks=[]),
        meta=dict(version=2, attempt_id="a2", verification_method="independent_review",
                  reviewed_version=2, reviewed_attempt_id="a2")))
    d = quality_dash.dashboard()
    assert d["checked_done"] == 1
    assert d["check_coverage"] == 1


def test_invalid_history_is_reported_without_crashing(metrics):
    tasks, _ = metrics
    tasks.extend([task("bad-entry", [None, "bad", event("done")]),
                  task("bad-json", "{broken")])
    d = quality_dash.dashboard()
    assert d["data_quality"]["history_invalid_tasks"] == 2
    assert d["first_try_unknown"] == 2


def test_future_events_excluded_and_trend_uses_moscow_day(metrics):
    tasks, _ = metrics
    tasks.extend([
        task("evening", [event("done", "2026-11-16T22:00:00Z")]),
        task("future", [event("done", "2026-11-18T12:00:00Z"),
                        event("open", "2026-11-18T13:00:00Z", frm="done")]),
    ])
    d = quality_dash.dashboard()
    assert d["done"] == 1
    assert d["reopened"] == 0
    assert d["trend"] == [dict(day="2026-11-17", done=1)]


def test_offset_agent_notes_are_not_owner_interventions(metrics):
    tasks, _ = metrics
    tasks.append(task("notes", [event("done")], notes=[
        "2026-11-16T15:00:00+03:00: [агент] отчёт",
        "2026-11-16T12:00:00.123Z: уточнение владельца",
        "2026-11-18T12:00:00: будущее уточнение",
    ]))
    d = quality_dash.dashboard()
    assert d["owner_interventions"] == 1


def test_same_run_claim_is_counted_once(metrics):
    tasks, _ = metrics
    tasks.append(task("one-run", [event("in_progress", run_id="r1"),
                                  event("in_progress", run_id="r1"), event("done")]))
    d = quality_dash.dashboard()
    assert d["first_try_done"] == 1
    assert d["avg_attempts"] == 1


def test_owner_message_and_its_automatic_reopen_are_one_intervention(metrics):
    tasks, _ = metrics
    tasks.append(task("owner", [
        event("done"), event("open", frm="done", actor="owner",
                             reason="уточнение владельца — снова в работе"),
        event("done", frm="open", actor="owner", reason="PATCH"),
    ], notes=["2026-11-16T12:00:00: Уточнение владельца",
              "2026-11-16T12:00:00: [rework] автоматический возврат",
              "2026-11-16T12:00:00: [quality] провал проверки",
              "2026-11-16T12:00:00: [агент] ответ",
              "2026-11-16T12:00:00: [registry:final-answer] итог"]))
    d = quality_dash.dashboard()
    assert d["owner_notes"] == 1
    assert d["owner_status_changes"] == 1
    assert d["owner_interventions"] == 2
    assert d["system_notes_excluded"] == 4
