from datetime import datetime, timezone

import pytest

from server import config, economic_evaluator, goal_program, goal_tradertip, goals, opportunity_finder


def _idea(title, **changes):
    return dict(dict(title=title, reason="Сравнить предложения", ref="metrics:prices", kind="algorithm",
                     risk="low", hours=2, gain=200, rejected=False), **changes)


def test_ranking_and_repeat_guard():
    options = [_idea("Слабый", gain=20), _idea("Отсев", rejected=True), _idea("Продажа", kind="sales"),
               _idea("Быстрый", hours=1), _idea("Риск", risk="high"), _idea("Проверенный"),
               _idea("Слабый!"), _idea("Без оценки", hours=None)]
    report = opportunity_finder.validate(dict(verdict="rejected", opportunities=options), ["metrics:prices"])
    record = dict(report, hypothesis="Проверенный", method="algorithm")
    queue, stats = opportunity_finder.rank([record], [])
    assert [r["title"] for r in queue] == ["Быстрый", "Риск", "Слабый", "Без оценки"]
    assert stats["sales"] == 1 and stats["discarded"] == 1 and stats["explored"] == 7
    assert stats["methods"] == {"algorithm": [0, 1]}
    state = {"queue": queue, "reports": [1, 2, 3]}
    doc = {"run": {"program": state}}
    assert goal_program.choose(doc)["focus"] == "Без оценки"
    state["reports"].append(4)
    assert goal_program.choose(doc)["method"] == "discovery"


def test_model_waits_for_labels_and_beats_constant_on_later_examples():
    rows = [dict(candidate=_idea(str(i), risk="low" if i % 2 else "high"),
                 verdict="supported" if i % 2 else "rejected") for i in range(100)]
    assert opportunity_finder.controller(rows[:99]) is None
    assert opportunity_finder.controller([rows[0]] * 110) is None
    model = opportunity_finder.controller(rows)
    assert model["validation"] == 20 and model["loss"] < model["baseline"]
    shifted = [dict(row, verdict="supported" if row["verdict"] == "rejected" else "rejected")
               for row in rows[-20:]]
    assert opportunity_finder.controller(rows[:80] + shifted) is None


def test_monthly_measurement_handles_loss_corrections_and_open_month():
    data = dict(basis="actual", month="2025-03", revenue="100.01", costs=120, ref="metrics:x")
    first = economic_evaluator.evaluate(data, ["metrics:x"])
    assert first["net"] == -19.99
    later = economic_evaluator.evaluate(dict(data, costs=100), ["metrics:x"])
    assert later["net"] == .01
    assert economic_evaluator.latest([{"economics": first}, {"economics": later}]) == {"actual": later}
    now = datetime.now(timezone.utc).strftime("%Y-%m")
    with pytest.raises(goals.GoalError):
        economic_evaluator.evaluate(dict(data, month=now), ["metrics:x"])
    with pytest.raises(goals.GoalError):
        economic_evaluator.evaluate(data, ["task:1"])


def test_months_do_not_drift_on_leap_year():
    start = datetime(2024, 1, 31, tzinfo=timezone.utc)
    dates = goal_program.roadmap(start, 24)
    assert dates[0]["at"].startswith("2024-02-29") and dates[1]["at"].startswith("2024-03-31")
    assert dates[-1]["at"].startswith("2026-01-31")


def test_tradertip_reads_only_valid_local_lab_snapshots(tmp_path, monkeypatch):
    import json
    monkeypatch.setattr(config, "ROOT", tmp_path / "assistant")
    folder = tmp_path / "tradertip" / "research" / "lab-session-reports"
    folder.mkdir(parents=True)
    g = {"title": "Допустить две стратегии TraderTip"}
    assert goal_tradertip.snapshot(g) is None
    for i in range(1, 4):
        day = f"2025-11-0{i}"
        row = dict(schema="tradertip-lab-session-report-v1", day=day, executionAuthorized=False,
                   modelCoverage=[dict(stage=s, registered=0) for s in ("S3", "S4", "S5")])
        (folder / (day + ".json")).write_text(json.dumps(row))
    (folder / "2025-11-04.json").write_text("invalid")
    pilot = goal_tradertip.snapshot(g)
    assert pilot["days"] == 3 and pilot["empty"] and pilot["counts"] == [0, 0, 0]
    assert goal_tradertip.snapshot({"title": "Другая цель"}) is None


def test_old_lab_report_is_only_a_recheck_suggestion(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "RUNTIME", tmp_path)
    tid = "2025-05-01-T222"
    (tmp_path / (tid + "-report.md")).write_text(
        "| Вариант | Было | По заявленному правилу |\n"
        "| а/10д | −0.500 | **+0.200** |\n| б/20д | −0.400 | **+0.600** |\n"
        "| в/10д | −0.200 | **+0.300** |\n")
    result = goal_tradertip._position_recheck({"run": {"task_ids": [tid]}})
    assert result["candidates"] == ["б/20д", "в/10д"] and result["changed"] == 3


def test_reopen_only_on_new_source_and_reviewed_reason():
    old = _idea("Композит / 10д", rejected=True)
    base = dict(method="discovery", hypothesis="Сетка сигналов", verdict="rejected", opportunities=[old])
    def ranked(item):
        change = dict(base, opportunities=[item])
        return opportunity_finder.rank([base, change], [])[0]
    assert not ranked(dict(old, rejected=False, ref="metrics:new"))
    assert not ranked(dict(old, rejected=False, revisit="Уточнили учёт позиций"))
    updated = dict(old, rejected=False, revisit="Изменено правило перекрытия позиций", ref="metrics:new")
    assert ranked(updated)[0]["ref"] == "metrics:new"
    checked = dict(base, opportunities=[], candidate=updated)
    assert not opportunity_finder.rank([base, dict(base, opportunities=[updated]), checked], [])[0]


def test_hundred_opportunities_do_not_become_a_hundred_queue_tasks():
    items = [_idea(f"Вариант {i}", rejected=i < 85, gain=100*i) for i in range(100)]
    data = opportunity_finder.validate(dict(verdict="supported", opportunities=items), ["metrics:prices"])
    queue, stats = opportunity_finder.rank([dict(data, hypothesis="Обзор", method="discovery")], [])
    assert (stats["explored"], stats["discarded"], stats["pending"]) == (100, 85, 15)
    state = dict(queue=queue, reports=["one"])
    assert goal_program.choose({"run": {"program": state}})["focus"] == "Вариант 99"
