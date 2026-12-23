"""Память проверок цели (server/goal_search.py): фильтры полномочий,
валидация отчёта, дедупликация вариантов, прогресс и выбор направления.
"""
import pytest

from server import goals, goal_search
from server.loom_client import LoomError  # noqa: F401 — рядом с LoomError-стилем ошибок


def _doc(**run_over):
    run = dict(stage=goals.RUN_PLANNED, next_action="", task_ids=[],
               adapt_actions=[], last_evaluation=None, focus="фокус")
    run.update(run_over)
    return dict(goal_id="g1", title="Проверка подхода", status=goals.GOAL_ACTIVE,
                max_iterations=5, scope="stg", baseline=400.0,
                success_metric=dict(direction="decrease", criterion_id="c1"),
                spec=dict(expected_result="результат", success_criteria=[], constraints=[]),
                evaluations=[], run=run)


def test_key_normalizes():
    assert goal_search._key("Проверка, MR-подхода!") == "проверка mr подхода"


def test_research_option_allows_plain_research():
    assert goal_search.research_option("Собрать данные по latency и проверить гипотезу")


@pytest.mark.parametrize("text", [
    "Согласовать доступ к прод-данным",
    "Нужно апрув владельца на публикацию",
    "Предлагаю снизить порог алертинга до 100 мс",
    "Поменять критерии допуска модели",
    "owner approval required before publishing",
])
def test_research_option_blocks_authority_requests(text):
    assert not goal_search.research_option(text)


def test_requires_decision():
    assert goal_search.requires_decision("Можно ли публиковать отчёт?")
    assert goal_search.requires_decision("Согласовать доступ")
    assert not goal_search.requires_decision("Изучить независимые источники по теме")


def test_local_option_recovers_research_proposal():
    report = dict(
        question="Следующая итерация цели g1: собрать локальный инструмент проверки метрик "
                 "либо предоставить доступ к внутреннему дашборду")
    idea = goal_search.local_option(report)
    assert idea.startswith("собрать локальный инструмент")


def test_local_option_ignores_plain_questions():
    assert goal_search.local_option(dict(question_kind="research")) == ""
    assert goal_search.local_option(dict(question="Изучить источники?")) == ""


def test_report_none_is_empty():
    assert goal_search.report(None) == dict()


def test_report_rejects_non_dict():
    with pytest.raises(goals.GoalError):
        goal_search.report("отчёт")


def test_report_limits_alternatives():
    with pytest.raises(goals.GoalError):
        goal_search.report(dict(alternatives=["в" + str(i) for i in range(7)]))


def test_report_cleans_and_validates():
    out = goal_search.report(dict(
        hypothesis="  гипотеза   с пробелами  ",
        finding="находка", question="вопрос",
        question_kind="research",
        alternatives=["  вариант  ", ""],
        checks=["ref1"]))
    assert out["hypothesis"] == "гипотеза с пробелами"
    assert out["alternatives"] == ["вариант"]
    assert out["question_kind"] == "research"


def test_report_requires_question_with_kind():
    with pytest.raises(goals.GoalError):
        goal_search.report(dict(question_kind="research"))
    with pytest.raises(goals.GoalError):
        goal_search.report(dict(question_kind="bad", question="вопрос"))


def test_report_checks_must_be_strings():
    with pytest.raises(goals.GoalError):
        goal_search.report(dict(checks=[1]))


def test_alternatives_dedupes_tried_hypotheses():
    doc = _doc()
    doc["evaluations"] = [dict(report=dict(
        hypothesis="гипотеза А", alternatives=["гипотеза А", "гипотеза Б"]))]
    assert goal_search.alternatives(doc) == ["гипотеза Б"]


def test_alternatives_filters_authority_requests():
    doc = _doc()
    doc["evaluations"] = [dict(report=dict(
        hypothesis="измерение",
        alternatives=["согласовать доступ к прод", "проверить контрольную выборку"]))]
    assert goal_search.alternatives(doc) == ["проверить контрольную выборку"]


def test_alternatives_local_option_with_program():
    doc = _doc()
    doc["program"] = dict(mode="auto")
    doc["evaluations"] = [dict(report=dict(
        hypothesis="измерение",
        question="Следующая итерация цели g1: собрать локальный инструмент анализа данных "
                 "либо предоставить доступ к дашборду"))]
    options = goal_search.alternatives(doc)
    assert any(option.startswith("собрать локальный инструмент") for option in options)


def test_progress_flat_for_task_refs_only():
    doc = _doc()
    doc["evaluations"] = []
    assert goal_search.progress(doc, 100.0, ["task:t1"], dict()) == "flat"


def test_progress_improved():
    doc = _doc()
    doc["evaluations"] = [dict(observed_value=350.0, evidence_refs=["ref1"])]
    assert goal_search.progress(doc, 300.0, ["ref2"], dict()) == "improved"


def test_progress_no_improvement_is_flat_without_finding():
    doc = _doc()
    doc["evaluations"] = [dict(observed_value=350.0, evidence_refs=["ref1"])]
    check = dict(finding="просто наблюдение", hypothesis="гипотеза")
    assert goal_search.progress(doc, 350.0, ["ref1"], check) == "flat"


def test_progress_finding_counts_as_progress():
    doc = _doc()
    doc["evaluations"] = [dict(observed_value=350.0, evidence_refs=["ref1"],
                               report=dict(finding="старая находка"))]
    check = dict(finding="новая находка с цифрой", hypothesis="новая гипотеза")
    assert goal_search.progress(doc, 350.0, ["ref2", "task:x"], check) == "finding"


def test_direction_prefers_pending_alternative():
    doc = _doc()
    doc["evaluations"] = [dict(report=dict(hypothesis="старая", alternatives=["новая идея"]))]
    action = goal_search.direction(doc, "REPLAN")
    assert action == dict(action="CHANGE_HYPOTHESIS", focus="новая идея", candidate=True)


def test_direction_walks_unused_methods():
    doc = _doc()
    action = goal_search.direction(doc, "REPLAN")
    assert action == dict(action="REPLAN", focus=goal_search.METHODS["REPLAN"])


def test_direction_exhausted_returns_none():
    doc = _doc()
    doc["run"]["adapt_actions"] = [
        dict(action=name) for name in
        ("RESEARCH", "CHANGE_HYPOTHESIS", "CHANGE_TOOL", "REPLAN")]
    assert goal_search.direction(doc, "RESEARCH") is None


def test_plan_steps_flattens_nested_items():
    items = [dict(text="a", children=[dict(text="b"), dict(text="")]),
             dict(text="c")]
    assert [s["text"] for s in goal_search.plan_steps(items)] == ["b", "a", "c"]


def test_brief_contains_focus_and_checks():
    doc = _doc()
    doc["spec"] = dict(expected_result="ожидание",
                       success_criteria=[dict(kind="check", statement="сверить цифры")],
                       constraints=["не трогать прод"])
    doc["run"]["owner_guidance"] = "используй стенд"
    text = goal_search.brief(doc, "проверить контрольную выборку")
    assert "Что проверить сейчас: проверить контрольную выборку" in text
    assert "Обязательная проверка: сверить цифры" in text
    assert "не трогать прод" in text
    assert "используй стенд" in text


def test_question_generic_without_program():
    doc = _doc()
    doc["run"]["last_evaluation"] = dict(report=dict(question=""))
    assert goal_search.question(doc) == (
        "Какой ещё источник данных или ограничение стоит учесть перед новой проверкой?")


def test_question_from_last_report_for_owner_decision():
    doc = _doc()
    doc["program"] = dict(mode="auto")
    doc["run"]["last_evaluation"] = dict(
        report=dict(question="Предоставить доступ?", question_kind="owner"))
    assert goal_search.question(doc) == "Предоставить доступ?"


def test_report_rejects_too_long_item():
    with pytest.raises(goals.GoalError):
        goal_search.report(dict(alternatives=["x" * 501]))


def test_requires_decision_english_permission_phrases():
    assert goal_search.requires_decision("Do you approve the deployment plan?")
    assert goal_search.requires_decision("Please grant access to the dashboard")
