"""Маршруты и правила инбокса (server/inbox_automation.py): envelope,
валидация правила, save_trigger (save/pause/delete/stale), обзор скилов,
миграция старых правил, активные каналы, лимиты доставки и воркер очереди.
"""
import json
from datetime import datetime, timedelta, timezone

import pytest

from server import approval_skill, config, inbox, inbox_collector, inbox_rules
from server import inbox_automation as auto, skill_routes
from server.loom_client import LoomError

SKILL = approval_skill.NAME


# --- окружение -----------------------------------------------------------------

def _prep(tmp_path, monkeypatch):
    state = tmp_path / "state"
    state.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "STATE", state)
    monkeypatch.setattr(config, "SKILLS", state / "skills")
    return state


def _skill(name=SKILL, enabled=True):
    d = config.SKILLS / name
    d.mkdir(parents=True, exist_ok=True)
    (d / "skill.md").write_text(
        "---\ntitle: %s\nenabled: %s\nrun_mode: manual\n---\n\nтело\n" % (name, str(enabled).lower()),
        encoding="utf-8")


def _chat_item(**over):
    item = dict(item_id="inb-0000000001", source="chatzone", external_id="v-post-0001",
                scope="work", channel_type="direct", channel="", channel_id="c" * 26,
                sender="u" * 26, thread_ref="v-post-0001", is_mention=False,
                body="https://gitlab.ozon.ru/oms/qa/-/merge_requests/7",
                title="MR", classification="mr",
                received_at="2026-12-22T18:00:00+00:00", content_version="1",
                processing_status="new")
    item.update(over)
    return item


def _email_item(**over):
    item = dict(item_id="inb-0000000002", source="email", external_id="mail-1",
                scope="work", classification="unclassified", content_version="1",
                received_at="2026-12-22T18:00:00+00:00", processing_status="new")
    item.update(over)
    return item


def _condition(field="channel_type", op="equals", value="direct"):
    return dict(field=field, op=op, value=value)


def _rule_body(**over):
    body = dict(name="Письма в архив", source="email", action="archive",
                groups=[[_condition(field="sender", op="contains", value="ozon")]],
                enabled=False, rev=0)
    body.update(over)
    return body


def _settings(**over):
    base = dict(enabled=True, chatzone=dict(enabled=True), jit=False,
                calendar=False)
    base.update(over)
    return base


# --- envelope -------------------------------------------------------------------

def test_envelope_chatzone_direct_hides_channel(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    event = auto.envelope(_chat_item(), "любой-скил")
    assert event["source"] == "urn:assistant:chatzone"
    assert event["type"] == "inbox.message.v1"
    assert event["data"]["channel"] == "" and event["data"]["mention"] is False
    assert "repository" not in event["data"]


def test_envelope_policy_adds_review_data(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    event = auto.envelope(_chat_item(), SKILL)
    assert event["data"]["repository"] == "oms/qa"
    assert event["data"]["iid"] == "7"
    assert event["data"]["url"].endswith("/merge_requests/7")


def test_envelope_open_channel_keeps_name(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    item = _chat_item(channel_type="open", channel="oms-local", is_mention=True)
    event = auto.envelope(item, "любой-скил")
    assert event["data"]["channel"] == "oms-local"
    assert event["data"]["mention"] is True


def test_envelope_non_chatzone_minimal_data(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    item = _email_item()
    event = auto.envelope(item, "любой-скил")
    assert event["source"] == "urn:assistant:email"
    assert set(event["data"]) == {"item_id", "scope", "version", "classification"}


def test_envelope_browser_mode_adds_body_hash(tmp_path, monkeypatch):
    import hashlib
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(auto, "_mode", lambda skill: "browser")
    event = auto.envelope(_chat_item(), "браузерный")
    assert event["data"]["body_sha256"] == hashlib.sha256(_chat_item()["body"].encode()).hexdigest()


def test_envelope_policy_mapping_collision_rejected(tmp_path, monkeypatch):
    from dataclasses import replace
    _prep(tmp_path, monkeypatch)
    policy = skill_routes.POLICIES[SKILL]
    monkeypatch.setitem(skill_routes.POLICIES, SKILL,
                        replace(policy, event_data=lambda item: {"channel": "x"}))
    with pytest.raises(LoomError) as ei:
        auto.envelope(_chat_item(), SKILL)
    assert ei.value.code == "invalid_mapping"


# --- _allowed / _approval_inputs -------------------------------------------------

def test_allowed_requires_all_gates_and_actions():
    doc = dict(inputs={})
    ok = dict(channel=True, sender=True, repository=True, actions=approval_skill.ACTIONS)
    assert auto._allowed(doc, dict(id="e1"), ok) is True
    assert auto._allowed(doc, dict(id="e1"), dict(ok, channel=False)) is False
    assert auto._allowed(doc, dict(id="e1"), {k: v for k, v in ok.items() if k != "actions"}) is False


def test_allowed_observations_needs_inspect_request():
    doc = dict(inputs=["observations"])
    outputs = dict(channel=True, sender=True, repository=True, allowed=True,
                   request=dict(step="inspect_post", method="GET",
                                path="/api/v4/posts/e1"))
    assert auto._allowed(doc, dict(id="e1"), outputs) is True
    assert auto._allowed(doc, dict(id="e1"), dict(outputs, request={})) is False


def test_approval_inputs_adds_observations_when_needed():
    doc = dict(inputs=["event", "policy"])
    assert set(auto._approval_inputs(doc, dict(), dict(policy={"p": 1}))) == {"event", "policy"}
    doc = dict(inputs=["observations", "event", "policy"])
    from server.approval_formula import initial_observations
    args = auto._approval_inputs(doc, dict(), dict(policy={}))
    assert set(args) == {"event", "policy", "observations"}
    assert args["observations"] == initial_observations()


# --- _spec и save_trigger --------------------------------------------------------

def test_spec_rejects_bad_action_and_title():
    with pytest.raises(LoomError):
        auto._spec(_rule_body(action="webhook"))
    with pytest.raises(LoomError):
        auto._spec(_rule_body(name="x" * 121))


def test_spec_requires_skill_for_skill_action():
    with pytest.raises(LoomError) as ei:
        auto._spec(_rule_body(action="skill", source="chatzone",
                              groups=[[_condition(field="channel", value="~team")]]))
    assert ei.value.code == "missing_skill"


def test_spec_non_skill_action_limits_sources():
    with pytest.raises(LoomError) as ei:
        auto._spec(_rule_body(source="jira", action="seen"))
    assert ei.value.code == "invalid_input"
    spec = auto._spec(_rule_body(source="any"))
    assert spec["skill"] == "" and spec["action"] == "archive"


def test_save_trigger_save_pause_delete_roundtrip(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    saved = auto.save_trigger(_rule_body())
    assert saved["rev"] == 1 and saved["enabled"] is False and saved["id"]
    rid = saved["id"]
    paused = auto.save_trigger(dict(id=rid, rev=1, operation="pause"))
    assert paused["enabled"] is False and paused["rev"] == 2
    deleted = auto.save_trigger(dict(id=rid, rev=2, operation="delete"))
    assert deleted == {"deleted": rid}
    assert auto._load(rid) is None


def test_save_trigger_stale_rev_rejected(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    saved = auto.save_trigger(_rule_body())
    with pytest.raises(LoomError) as ei:
        auto.save_trigger(dict(_rule_body(id=saved["id"], rev=5)))
    assert ei.value.code == "stale"


def test_save_trigger_unknown_id_and_bad_operation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError) as ei:
        auto.save_trigger(dict(_rule_body(id="nope", rev=0)))
    assert ei.value.code == "not_found"
    with pytest.raises(LoomError):
        auto.save_trigger(dict(_rule_body(operation="drop")))
    with pytest.raises(LoomError):
        auto.save_trigger(dict(_rule_body(operation="delete")))


def test_save_trigger_rejects_unknown_keys(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError) as ei:
        auto.save_trigger(dict(_rule_body(surprise=1)))
    assert ei.value.code == "invalid_input"


def test_save_route_wraps_trigger_view(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    body = _rule_body(groups=[[_condition(field="sender", op="contains", value="ozon")]])
    view = auto.save_route(body)
    assert view["action"] == "archive" and view["groups"] == body["groups"]


# --- overview / skill_overview ---------------------------------------------------

def test_overview_rejects_unknown_view(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError) as ei:
        auto.overview("web")
    assert ei.value.code == "invalid_input"


def test_overview_legacy_lists_rules_and_skills(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    auto.save_trigger(_rule_body())
    _skill("почта-в-архив")
    view = auto.overview()
    assert view["schema"] == 2 and view["installed"] is False
    assert [r["name"] for r in view["rules"]] == ["Письма в архив"]
    assert any(s["name"] == "почта-в-архив" for s in view["skills"])
    assert view["recent"] == []


def test_overview_routes_marks_approval_rules(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill(SKILL)
    rule = _rule_body(action="skill", skill=SKILL, source="chatzone",
                      groups=[[_condition(field="member_of", value="~oms-local")]])
    saved = auto.save_trigger(rule)
    monkeypatch.setattr(inbox_collector, "config", _settings)
    monkeypatch.setattr(inbox, "get_sources",
                        lambda: [dict(source="chatzone", ok=False, error="401", at="2026-12-22T18:00:00+00:00")])
    monkeypatch.setattr(auto, "readiness", lambda: "disabled")
    view = auto.overview("routes")
    assert view["schema"] == 3
    health = view["approval"]
    assert health["source"] == "auth" and health["engine"] == "disabled"
    # выключенное правило не попадает в диагностику привязки
    assert health["rules"] == {}


def test_approval_health_reports_enabled_rules(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(inbox_collector, "config", _settings)
    monkeypatch.setattr(inbox, "get_sources",
                        lambda: [dict(source="chatzone", ok=True, at="2026-12-22T18:00:00+00:00")])
    monkeypatch.setattr(auto, "readiness", lambda: "ready")
    monkeypatch.setattr(auto, "_pin", lambda name: dict(skill_hash="h"))
    monkeypatch.setattr(auto.repo, "key", lambda *parts: "pin-key")
    rule = dict(id="r1", skill=SKILL, enabled=True, since="2026-12-22T17:00:00+00:00",
                target="pin-key")
    health = auto._approval_health([rule], [dict(rule="r1", status="ok", reason="",
                                                 task="t1", updated="2026-12-22T18:00:00+00:00")])
    row = health["rules"]["r1"]
    assert row["binding"] == "ready" and row["pending"] == 0
    assert row["outcome"]["status"] == "ok" and row["last"].endswith("+00:00")


def test_skill_overview_requires_existing_skill(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError) as ei:
        auto.skill_overview("Нет такого!")
    assert ei.value.code == "invalid_input"
    with pytest.raises(LoomError) as ei:
        auto.skill_overview("нет-такого")
    assert ei.value.code == "not_found"


def test_skill_overview_reports_observations(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("почта-в-архив")
    saved = auto.save_trigger(_rule_body(action="skill", skill="почта-в-архив",
                                         source="email", enabled=False,
                                         groups=[[_condition(field="sender", op="contains", value="ozon")]]))
    rid = saved["id"]
    auto.repo.save("processed", dict(id="r1", rule=rid, rule_rev=1, item_id="inb-1",
                                     status="blocked", reason="rule_changed",
                                     updated="2026-12-22T18:00:00+00:00"))
    view = auto.skill_overview("почта-в-архив")
    assert view["rules"][0]["id"] == rid
    assert view["observations"][rid]["pending"] == 0
    assert view["recent"][0]["status"] == "blocked"


# --- _target / _mode --------------------------------------------------------------

def test_target_for_policy_skill_adds_consent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill(SKILL)
    target = auto._target(dict(name=SKILL, title="Апрув MR"), consent=True)
    assert target["external"] is True and target["source"] == "chatzone"
    assert target["consent"] == approval_skill.CONSENT


def test_target_browser_mode(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("браузерный")
    monkeypatch.setattr(auto, "_mode", lambda name: "browser")
    target = auto._target(dict(name="браузерный"), consent=True)
    assert target["browser"] is True and "браузерной формулы" in target["consent"]


def test_target_plain_skill_external_false(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    target = auto._target(dict(name="обычный", title="Обычный"), consent=False)
    assert target["external"] is False and "consent" not in target


def test_mode_by_binding(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert auto._mode(SKILL) == "approve"
    assert auto._mode("нет-скила") == "task"
    monkeypatch.setattr(auto.repo, "get", lambda kind, ident, **kw: dict(inbox_link="x")
                        if kind == "skills" else None)
    assert auto._mode("браузерный") == "browser"
    monkeypatch.setattr(auto.repo, "get", lambda kind, ident, **kw: dict(name="x")
                        if kind == "skills" else None)
    assert auto._mode("формульный") == "formula"


# --- active_channels / watched_channel_ids ----------------------------------------

def test_active_channels_from_enabled_rules(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert auto.active_channels() == set()
    monkeypatch.setattr(auto, "_active", lambda: [dict(
        id="r1", action="skill", enabled=True, skill="s", groups=[[_condition(field="channel", value="~team-a")]])])
    assert auto.active_channels() == {"team-a"}


def test_watched_channel_ids_requires_browser_pin(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    cid = "a" * 26
    rule = dict(id="r1", action="skill", enabled=True, skill="браузерный", source="chatzone",
                groups=[[_condition(field="channel_id", value=cid)]], target="t")
    monkeypatch.setattr(auto, "_active", lambda: [rule])
    monkeypatch.setattr(auto, "_mode", lambda name: "browser")
    monkeypatch.setattr(auto, "_pin", lambda name: dict(skill_hash="h"))
    monkeypatch.setattr(auto.repo, "key", lambda *parts: "t")
    assert auto.watched_channel_ids() == [cid]
    monkeypatch.setattr(auto, "_mode", lambda name: "task")
    assert auto.watched_channel_ids() == []


# --- migrate_rules -----------------------------------------------------------------

def test_migrate_rules_noop_without_old(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert auto.migrate_rules() is None
    assert inbox_rules.load_rules() == []


def test_migrate_rules_copies_old_routes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    old = dict(id="legacy-1", rev=0, enabled=False, skill="почта-в-архив",
                   field="channel", op="equals", value="~team")
    auto.repo.save("inbox_rules", old)
    _skill("почта-в-архив")
    auto.migrate_rules()
    rows = inbox_rules.load_rules()
    assert len(rows) == 1 and rows[0]["id"] == "legacy-1"
    assert rows[0]["action"] == "skill" and rows[0]["skill"] == "почта-в-архив"
    assert rows[0]["groups"] == [[dict(field="channel", op="equals", value="~team")]]
    assert not auto.repo.path("inbox_rules", "legacy-1").exists()


# --- membership и lookup ------------------------------------------------------------

def _patch_reads(monkeypatch, responses):
    def fake(tool, fn, *args, **kwargs):
        return responses[tool]
    monkeypatch.setattr(auto, "_source_call", fake)


def test_member_pagination_and_result(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    pages = [dict(usernames=["someone-else"], next_cursor="p2"),
             dict(usernames=["mr-author"], next_cursor="")]
    calls = []

    def fake(tool, fn, _name, a):
        if tool == "find_users":
            return dict(users=[dict(id="u" * 26, username="mr-author")])
        if tool == "find_channels":
            return dict(channels=[dict(id="ch-1", name="team", type="open")])
        calls.append(a)
        return pages[len(calls) - 1]

    monkeypatch.setattr(auto, "_source_call", fake)
    assert auto.member("u" * 26, "team") is True
    assert calls[1].get("next") == "p2"


def test_member_rejects_unknown_sender(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)

    def fake(tool, fn, _name, a):
        if tool == "find_users":
            return dict(users=[])
        return dict(channels=[dict(id="ch-1", name="team", type="open")])

    monkeypatch.setattr(auto, "_source_call", fake)
    with pytest.raises(LoomError) as ei:
        auto.member("u" * 26)
    assert ei.value.code == "unknown_sender"


def test_member_not_in_team(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)

    def fake(tool, fn, _name, a):
        if tool == "find_users":
            return dict(users=[dict(id="u" * 26, username="mr-author")])
        if tool == "find_channels":
            return dict(channels=[dict(id="ch-1", name="team", type="open")])
        return dict(usernames=["other"], next_cursor="")

    monkeypatch.setattr(auto, "_source_call", fake)
    assert auto.member("u" * 26, "team") is False


# --- _delivery_limits ----------------------------------------------------------------

def test_delivery_limits_explains_each_reason(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    now = datetime.now(timezone.utc)
    monkeypatch.setattr(inbox_collector, "config", _settings)
    rule = dict(id="r1", enabled=True, since=(now - timedelta(hours=2)).isoformat())
    event = dict(source="urn:assistant:chatzone", id="e1",
                 time=(now - timedelta(minutes=10)).isoformat())
    assert auto._delivery_limits(rule, event) == []
    assert "paused" in auto._delivery_limits(dict(rule, enabled=False), event)
    monkeypatch.setattr(inbox_collector, "config", lambda: _settings(enabled=False))
    assert "source_disabled" in auto._delivery_limits(rule, event)
    monkeypatch.setattr(inbox_collector, "config", _settings)
    assert "before_activation" in auto._delivery_limits(
        rule, dict(event, time="2026-12-22T16:00:00+00:00"))
    assert "expired" in auto._delivery_limits(rule, dict(event, time="2020-01-01T00:00:00+00:00"))


def test_delivery_limits_already_seen(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(inbox_collector, "config", _settings)
    now = datetime.now(timezone.utc)
    rule = dict(id="r1", enabled=True, since=(now - timedelta(hours=2)).isoformat())
    event = dict(source="urn:assistant:chatzone", id="e1",
                 time=(now - timedelta(minutes=10)).isoformat())
    auto.repo.save("effects", dict(id=auto.repo.key(SKILL, "urn:assistant:chatzone", "e1"),
                                   task="t", run="run"))
    assert "already_seen" in auto._delivery_limits(rule, event)


# --- очередь: _next_job / process_one -------------------------------------------------

def _queue_job(repo, ident_suffix="j1", status="queued", event_time=None, **over):
    job = dict(id="r" + ident_suffix * 10, item_id="inb-0000000001", status=status,
               rule="r1", rule_rev=1,
               event=dict(source="urn:assistant:chatzone", id="post-1",
                          time=event_time or datetime.now(timezone.utc).isoformat(),
                          data=dict(item_id="inb-0000000001")),
               **over)
    repo.save("incoming", job)
    return job


def test_next_job_empty_and_fresh(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert auto._next_job() is None
    job = _queue_job(auto.repo)
    monkeypatch.setattr(auto, "_active", lambda: [])
    assert auto._next_job()["id"] == job["id"]


def test_next_job_skips_fresh_approval_while_host_recovers(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    from server import loom_runtime
    job = _queue_job(auto.repo)
    monkeypatch.setattr(auto, "_active", lambda: [dict(id="r1", rev=1, action="skill",
                                                       enabled=True, skill=SKILL)])
    monkeypatch.setattr(loom_runtime, "_managed", lambda: True)
    monkeypatch.setattr(auto, "readiness", lambda: "host_unavailable")
    assert auto._next_job() is None
    monkeypatch.setattr(loom_runtime, "_managed", lambda: False)
    assert auto._next_job()["id"] == job["id"]


def test_process_one_returns_false_without_jobs(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert auto.process_one() is False


def test_process_one_blocks_dispatch_failure(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    job = _queue_job(auto.repo)
    assert auto.process_one() is True
    saved = auto.repo.get("processed", job["id"])
    assert saved["status"] == "blocked" and saved["reason"] == "rule_changed"
    assert not auto.repo.path("incoming", job["id"]).exists()
    assert auto.process_one() is False


def test_process_one_interrupted_started_job(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    job = _queue_job(auto.repo, status="started")
    assert auto.process_one() is True
    saved = auto.repo.get("processed", job["id"])
    assert saved["status"] == "blocked" and saved["reason"] == "interrupted"
    assert saved.get("task") is None


# --- test_trigger ---------------------------------------------------------------------

def test_test_trigger_evaluates_saved_rule(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    res = inbox.ingest(dict(source="chatzone", external_id="post-x1", title="MR",
                            body="https://gitlab.ozon.ru/oms/qa/-/merge_requests/7",
                            channel_type="direct", channel="", scope="work"))
    item_id = res["item"]["item_id"]
    body = dict(_rule_body(action="skill", skill=SKILL, source="chatzone",
                           groups=[[_condition(field="channel_type")]]),
                rule=None)
    body.pop("rule")
    spec = auto._spec(_rule_body(action="skill", skill=SKILL, source="chatzone",
                                 groups=[[_condition(field="channel_type")]]))
    monkeypatch.setitem(skill_routes.POLICIES, SKILL,
                        skill_routes.POLICIES[SKILL])
    result = auto.test_trigger(dict(rule=dict(name=spec["name"], source=spec["source"],
                                              action=spec["action"], skill=spec["skill"],
                                              groups=spec["groups"]),
                                   item_id=item_id, scope="work"))
    assert result["matched"] is True and result["candidates"]
