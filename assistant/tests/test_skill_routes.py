"""Разделение маршрутизации и параметров скила (server/skill_routes.py):
одно ревизио́нное правило, доверенные условия апрува не редактируются
напрямую через route-view.
"""
import pytest

from server import approval_skill, skill_routes
from server.loom_client import LoomError


def _guard(repos="oms/repo-a, oms/repo-b"):
    return [dict(field="repository", op="in", value=repos),
            dict(field="review", op="equals", value="true")]


def _group():
    return [dict(field="member_of", op="equals", value="oms-local"),
            dict(field="channel_type", op="equals", value="direct"),
            *_guard()]


def _rule(groups=None, **over):
    rule = dict(action="skill", skill=approval_skill.NAME, source="chatzone",
                groups=groups if groups is not None else [_group()],
                enabled=True)
    rule.update(over)
    return rule


def test_policy_for():
    assert skill_routes.policy_for(_rule()) is skill_routes.POLICIES[approval_skill.NAME]
    assert skill_routes.policy_for(_rule(action="webhook")) is None
    assert skill_routes.policy_for(_rule(skill="other")) is None


def test_split_keeps_skill_fields_out_of_routes():
    routes, guards = skill_routes.split([_group()], skill_routes.POLICIES[approval_skill.NAME])
    assert [c["field"] for c in routes[0]] == ["member_of", "channel_type"]
    assert guards[0] == _guard()


def test_route_view_marks_configured():
    view = skill_routes.route_view(_rule())
    assert [c["field"] for c in view["groups"][0]] == ["member_of", "channel_type"]
    assert view["group_refs"] == [0]
    assert view["configured"] is True
    assert skill_routes.route_view(_rule(groups=[_group()[:2]]))["configured"] is False


def test_route_view_passthrough_for_non_skill():
    rule = _rule(action="webhook")
    assert skill_routes.route_view(rule) is rule


def test_parameters_view_simple_guard():
    view = skill_routes.parameters_view(_rule())
    assert view["parameters"] == [dict(repositories=["oms/repo-a", "oms/repo-b"], locked=False)]


def test_parameters_view_locked_on_complex_guard():
    guard = _guard() + [dict(field="repository", op="equals", value="oms/extra")]
    view = skill_routes.parameters_view(_rule(groups=[_group()[:2] + guard]))
    assert view["parameters"][0]["locked"] is True


def test_restore_passthrough_for_non_skill():
    body = _rule(action="webhook")
    skill_routes.restore(body, None)
    assert "group_refs" not in body


def test_restore_wrong_source():
    body = _rule(source="email")
    with pytest.raises(LoomError) as ei:
        skill_routes.restore(body, None)
    assert ei.value.args[0] == "wrong_source"


def test_restore_rejects_supplied_guards():
    body = _rule()
    with pytest.raises(LoomError) as ei:
        skill_routes.restore(body, None)
    assert ei.value.args[0] == "invalid_input"


def test_restore_bad_refs_length():
    body = _rule()
    body["groups"] = [_group()[:2]]
    body["group_refs"] = [0, 1]
    with pytest.raises(LoomError) as ei:
        skill_routes.restore(body, None)
    assert ei.value.args[0] == "invalid_input"


def test_restore_stale_ref():
    old = _rule(groups=[_group()[:2] + _guard(), _group()[:2] + _guard("oms/other")])
    body = _rule(groups=[_group()[:2]])
    body["group_refs"] = [5]
    with pytest.raises(LoomError) as ei:
        skill_routes.restore(body, old)
    assert ei.value.args[0] == "stale"


def test_restore_equal_guards_merged_without_refs():
    old = _rule()
    body = _rule(groups=[_group()[:2]])
    body["group_refs"] = [None]
    skill_routes.restore(body, old)
    assert body["groups"][0] == _group()
    assert "group_refs" not in body and "configured" not in body


def test_restore_different_guards_require_configuration():
    old = _rule(groups=[_group()[:2] + _guard("oms/one"), _group()[:2] + _guard("oms/two")])
    body = _rule(groups=[_group()[:2]])
    body["group_refs"] = [None]
    with pytest.raises(LoomError) as ei:
        skill_routes.restore(body, old)
    assert ei.value.args[0] == "configure_skill"


def test_restore_int_ref_picks_old_guard():
    old = _rule(groups=[_group()[:2] + _guard("oms/one"), _group()[:2] + _guard("oms/two")])
    body = _rule(groups=[_group()[:2]])
    body["group_refs"] = [1]
    skill_routes.restore(body, old)
    assert "oms/two" in body["groups"][0][2]["value"]


def test_configure_extends_groups_and_disables():
    rule = _rule(groups=[_group()[:2]])
    updated = skill_routes.configure(rule, [dict(repositories=["oms/new"])])
    assert updated["enabled"] is False
    assert "oms/new" in updated["groups"][0][2]["value"]
    assert [c["field"] for c in updated["groups"][0]] == ["member_of", "channel_type",
                                                          "repository", "review"]


def test_configure_locked_guard_rejected():
    guard = _guard() + [dict(field="repository", op="equals", value="oms/extra")]
    rule = _rule(groups=[_group()[:2] + guard])
    with pytest.raises(LoomError) as ei:
        skill_routes.configure(rule, [dict(repositories=["oms/new"])])
    assert ei.value.args[0] == "complex_scope"


def test_configure_bad_values():
    rule = _rule(groups=[_group()[:2]])
    with pytest.raises(LoomError):
        skill_routes.configure(rule, [dict(extra=1)])
    with pytest.raises(LoomError):
        skill_routes.configure(rule, [dict(repositories=["bad path"])])
    with pytest.raises(LoomError):
        skill_routes.configure(rule, [dict(repositories=[])])


def test_configure_wrong_values_length():
    with pytest.raises(LoomError):
        skill_routes.configure(_rule(groups=[_group()[:2]]), [])
