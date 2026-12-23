"""GoalSpecification (server/goal_spec.py): сборка контракта цели —
ожидаемый результат, критерии, ограничения, неизвестные и знания.
"""
from server import goal_spec, goals


def _validated(**over):
    payload = dict(title="Уменьшить p95 latency", direction="decrease",
                   baseline=400.0, target=300.0, unit="ms",
                   allowed_actions=["task.create"], scope="stg")
    payload.update(over)
    return payload, goals._validate(payload)


def test_expected_result_from_metric():
    payload, validated = _validated()
    spec = goal_spec.build_spec(payload, validated)
    assert spec["expected_result"] == ("Уменьшить p95 latency: снизить метрики ms "
                                       "с 400.0 до 300.0 (область: stg)")
    assert spec["complexity"]


def test_expected_result_overridden_by_owner():
    payload, validated = _validated(expected_result="p95 ниже 300 мс на стенде")
    spec = goal_spec.build_spec(payload, validated)
    assert spec["expected_result"] == "p95 ниже 300 мс на стенде"


def test_metric_criterion_and_check_criteria():
    payload, validated = _validated(success_criteria=["сверить с дашбордом", "  "])
    spec = goal_spec.build_spec(payload, validated)
    kinds = [c["kind"] for c in spec["success_criteria"]]
    assert kinds == ["metric", "check"]
    assert spec["success_criteria"][0]["statement"].startswith("Снизить до 300.0 ms")
    assert spec["success_criteria"][1]["statement"] == "сверить с дашбордом"


def test_constraints_include_budget_deadline_risk():
    payload, validated = _validated(
        resource_budget=dict(max_tasks=2, max_wallclock_s=3600, max_model_calls=None),
        deadline="2026-12-31", risk_class="medium")
    spec = goal_spec.build_spec(payload, validated)
    joined = "\n".join(spec["constraints"])
    assert "разрешённые действия: task.create" in joined
    assert "не более 2 задач" in joined
    assert "не более 3600 секунд работы" in joined
    assert "модель" not in joined.replace("модельных", "") or "max_model_calls" not in joined
    assert "срок: 2026-12-31" in joined
    assert "класс риска: medium" in joined


def test_unknowns_for_missing_scope_unit_deadline():
    payload, validated = _validated(scope="", unit=None)
    spec = goal_spec.build_spec(payload, validated)
    assert any("scope" in u for u in spec["unknowns"])
    assert any("единица метрики" in u for u in spec["unknowns"])
    assert any("срок" in u for u in spec["unknowns"])


def test_no_deadline_unknown_with_program():
    payload, validated = _validated()
    validated = dict(validated, program=dict(mode="auto"))
    spec = goal_spec.build_spec(payload, validated)
    assert not any("срок" in u for u in spec["unknowns"])


def test_knowledge_refs_tolerate_registry_failure(monkeypatch):
    import server.decisions as decisions

    def boom(query, limit):
        raise RuntimeError("реестр недоступен")

    monkeypatch.setattr(decisions, "search", boom)
    payload, validated = _validated()
    spec = goal_spec.build_spec(payload, validated)
    assert spec["knowledge_refs"] == []


def test_knowledge_refs_from_registry(monkeypatch):
    import server.decisions as decisions

    def fake_search(query, limit):
        return [dict(id="d1", topic="кэширование", status="decided",
                     already_decided=True)]

    monkeypatch.setattr(decisions, "search", fake_search)
    payload, validated = _validated()
    spec = goal_spec.build_spec(payload, validated)
    assert spec["knowledge_refs"] == [dict(id="d1", topic="кэширование",
                                           status="decided", already_decided=True)]


def test_tokens_limit_and_stopwords():
    text = "Цель задачи: уменьшить latency запросов метрик до 300"
    tokens = goal_spec._tokens(text)
    assert "цель" not in tokens and "задач" not in tokens and "метрик" not in tokens
    assert "latency" in tokens
    assert len(tokens) <= 12
