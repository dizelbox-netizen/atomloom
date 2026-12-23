"""Функциональные тесты доставки инбокса (server/inbox_automation.py):
трасса доставки (_DeliveryTrace, _source_call), _dispatch_one по всем режимам
(ignored / created / running / browser / approve), guard/reserve/resolve,
адаптеры одобрения (_ApprovalSteps, _ApprovalPorts, _ApprovalRequests)
и сверка факта доставки (_committed_delivery).

Все внешние вызовы (ChatZone, whoami, AtomLoom, Safari) подменены через
monkeypatch — тесты не ходят в сеть.
"""
import asyncio
from datetime import datetime, timezone
from types import SimpleNamespace
from urllib.parse import quote

import pytest
from unittest import mock

from server import approval_evidence, approval_skill, chatzone_preview, config, inbox
from server import inbox_collector, inbox_safari, loom_inbox_browser, loom_runtime
from server import loom_repo as repo, store
from server import inbox_automation as auto
from server.approval_formula import initial_observations
from server.approval_skill import NAME as SKILL, TEAM, ACTIONS, SOURCE
from server.loom_client import LoomError, LocalEngine

MR_URL = "https://gitlab.ozon.ru/oms/qa/-/merge_requests/7"
SENDER = "u" * 26
CHANNEL_ID = "c" * 26
POST_ID = "p" * 26
PIN_HASH = "a" * 64
OWNER = dict(user_id="o" * 26, username="owner")


# --- окружение -------------------------------------------------------------------

def _prep(tmp_path, monkeypatch):
    state = tmp_path / "state"
    state.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "STATE", state)
    monkeypatch.setattr(config, "SKILLS", state / "skills")
    return state


def _skill(name, enabled=True):
    d = config.SKILLS / name
    d.mkdir(parents=True, exist_ok=True)
    # ast.literal_eval в _parse_frontmatter понимает только Python-литералы
    (d / "skill.md").write_text(
        "---\ntitle: %s\nenabled: %s\nrun_mode: manual\n---\n\nтело\n" % (name, enabled),
        encoding="utf-8")


def _settings(**over):
    base = dict(enabled=True, chatzone=dict(enabled=True), jit=False, calendar=False)
    base.update(over)
    return base


def _patch_collector(monkeypatch):
    monkeypatch.setattr(inbox_collector, "config", lambda: _settings())


def _patch_cz(monkeypatch, *, member=True, owner=None):
    """Подменяет все внешние чтения ChatZone для пути доставки."""
    _patch_collector(monkeypatch)
    owner = dict(owner or OWNER)
    monkeypatch.setattr(inbox_collector, "_cz_identity", lambda: dict(owner))
    monkeypatch.setattr(inbox_collector, "_cz_clean_text", lambda s: s)
    monkeypatch.setattr(chatzone_preview, "selected_post",
                        lambda pid, read: dict(id=pid, author_id=SENDER, channel_id=CHANNEL_ID,
                                               root_id=POST_ID, message=MR_URL))
    monkeypatch.setattr(auto, "_read", lambda tool, **args:
                        dict(channels=[dict(id=CHANNEL_ID, type="direct", name="")]))
    monkeypatch.setattr(auto, "member", lambda *a, **k: member)
    return owner


def _ingest_chat(**over):
    payload = dict(source="chatzone", external_id=POST_ID, title="MR", text=MR_URL,
                   channel_type="direct", channel="", channel_id=CHANNEL_ID, sender=SENDER,
                   thread_ref=POST_ID, is_mention=False, scope="work",
                   received_at=datetime.now(timezone.utc).isoformat())
    payload.update(over)
    return inbox.ingest(payload)["item"]


def _ingest_email(**over):
    payload = dict(source="email", external_id="mail-1", title="Отчёт за неделю",
                   text="Прошу посмотреть отчёт",
                   received_at=datetime.now(timezone.utc).isoformat())
    payload.update(over)
    return inbox.ingest(payload)["item"]


def _job(item, rule, event):
    source = event["source"]
    external = event["id"] if source == SOURCE else item["item_id"]
    return dict(id=repo.key(source, external, rule["id"]), item_id=item["item_id"],
                event=event, rule=rule["id"], rule_rev=rule["rev"], status="queued")


def _save_definition(ident, *, inputs, scope, name=None, hash_=PIN_HASH):
    doc = dict(name=name or ident, schema=1, inputs=inputs, steps=[], outputs={})
    repo.save("definitions", dict(
        id=ident, active=1, paused=False, rev=0, history=[],
        versions=[dict(version=1, status="published", document=doc, sample={}, expected={},
                       plan=dict(hash=hash_, nodes=[]), inputs=inputs, scope=scope,
                       evidence="e", purpose="тест", origin="manual", hybrid=False)]))
    return doc


def _task_skill_env(tmp_path, monkeypatch, source, skill, *, member=True, owner=None):
    """Окружение обычного скила (mode task): элемент, правило, событие, job."""
    _prep(tmp_path, monkeypatch)
    _skill(skill)
    if source == "chatzone":
        _patch_cz(monkeypatch, member=member, owner=owner)
        groups = [[dict(field="member_of", op="equals", value="~" + TEAM)]]
        item = _ingest_chat()
    else:
        _patch_collector(monkeypatch)
        groups = [[dict(field="title", op="contains", value="Отчёт")]]
        item = _ingest_email()
    rule = auto.save_trigger(dict(name="Задача из инбокса", source=source, action="skill",
                                  skill=skill, enabled=True, authorize="enable",
                                  groups=groups, rev=0))
    event = auto.envelope(item, skill)
    return SimpleNamespace(item=item, rule=rule, event=event, job=_job(item, rule, event),
                           owner=dict(owner or OWNER))


def _formula_env(tmp_path, monkeypatch, *, hash_=PIN_HASH):
    """Окружение скила с подключённой формулой (mode formula)."""
    _prep(tmp_path, monkeypatch)
    _skill("formula-demo")
    _patch_collector(monkeypatch)
    monkeypatch.setattr(auto, "enabled", lambda: True)
    _save_definition("formula-demo", inputs=dict(event="object"), scope=[], hash_=hash_)
    repo.save("skills", dict(id=repo.key("formula-demo"), name="formula-demo", version=1,
                             mapping=dict(event="event"), hash=hash_, rev=0))
    item = _ingest_email()
    rule = auto.save_trigger(dict(name="Формула из письма", source="email", action="skill",
                                  skill="formula-demo", enabled=True, authorize="enable",
                                  groups=[[dict(field="title", op="contains", value="Отчёт")]], rev=0))
    event = auto.envelope(item, "formula-demo")
    return SimpleNamespace(item=item, rule=rule, event=event, job=_job(item, rule, event))


@pytest.fixture
def approve_env(tmp_path, monkeypatch):
    """Полное окружение одобрения: опубликованный рецепт v2, биндинг, правило."""
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(auto, "enabled", lambda: True)
    monkeypatch.setattr(loom_runtime, "_managed", lambda: False)
    _skill(SKILL)
    case = approval_skill.template_v2()
    doc = case["document"]
    version = dict(version=1, status="published", document=doc, sample=case["sample"],
                   expected=case["expected"], plan=dict(hash=PIN_HASH, nodes=[]),
                   inputs=doc["inputs"], scope=sorted(approval_skill.CAPABILITIES),
                   evidence="e", purpose="тест", origin="managed", hybrid=False)
    repo.save("definitions", dict(id=SKILL, active=1, paused=False, rev=0,
                                  history=[], versions=[version]))
    mapping = dict(zip(doc["inputs"], doc["inputs"]))
    repo.save("skills", dict(id=repo.key(SKILL), name=SKILL, version=1,
                             mapping=mapping, hash=PIN_HASH, rev=0))
    owner = _patch_cz(monkeypatch)
    item = _ingest_chat()
    legacy = dict(team=TEAM, channels=[], direct=True, repositories=["oms/qa"])
    rule = auto.save_trigger(dict(name="Апрув MR команды", source="chatzone", action="skill",
                                  skill=SKILL, enabled=True, authorize="external",
                                  groups=approval_skill.legacy_groups(legacy), rev=0))
    event = auto.envelope(item, SKILL)
    policy = auto._group_policy(rule["groups"][0], item, owner, lambda team: True)
    raw = auto._fresh(event, item, owner)
    job = _job(item, rule, event)
    return SimpleNamespace(owner=owner, item=item, rule=rule, event=event, job=job,
                           policy=policy, raw=raw, doc=doc)


def _saved_run(env, *, steps, input, **over):
    run = dict(id=repo.key("inbox", env.job["id"]), rev=0, steps=steps, history=[],
               evidence=dict(), hash=PIN_HASH, task="task-1", task_rev=1, attempt=None,
               origin="inbox", input=input, total=len(steps), **over)
    repo.save("runs", run)
    return run


def _patch_lease_guard(monkeypatch, env):
    """store.read_task для guard: живая задача без заметок на нужном run."""
    loom_run = repo.key("inbox", env.job["id"])
    monkeypatch.setattr(store, "read_task",
                        lambda tid: dict(id=tid, rev=1, loom_run=loom_run))
    monkeypatch.setattr(approval_evidence, "intent", lambda *a, **k: dict(step="запись"))


def _patch_simulate(monkeypatch, outputs, hash_=PIN_HASH):
    def fake(self, action, **fields):
        assert action == "simulate"
        return dict(hash=hash_, outputs=outputs)
    monkeypatch.setattr(LocalEngine, "call", fake)


# --- трасса доставки ---------------------------------------------------------------

def test_delivery_trace_rows():
    tr = auto._DeliveryTrace()
    assert tr.step == "check_source" and tr.rows == []
    tr.step = "inspect_post"
    tr.add(dict(method="MCP", target="get_thread", status="ok"))
    tr.skip("click_approve", "Approve")
    assert tr.rows == [dict(step="inspect_post", method="MCP", target="get_thread", status="ok"),
                       dict(step="click_approve", method="SKIP", target="Approve", status="existing")]


def test_dispatch_sets_and_resets_trace():
    seen = dict()

    def spy(job):
        trace = auto._delivery_trace.get()
        seen["inside"] = trace
        trace.add(dict(method="MCP", target="whoami", status="ok"))
        return "created"

    with mock.patch.object(auto, "_dispatch_one", spy):
        assert auto._dispatch(dict()) == "created"
    assert isinstance(seen["inside"], auto._DeliveryTrace)
    assert seen["inside"].rows
    assert auto._delivery_trace.get() is None


def test_dispatch_resets_trace_on_exception():
    def boom(job):
        assert auto._delivery_trace.get() is not None
        raise ValueError("бум")

    with mock.patch.object(auto, "_dispatch_one", boom):
        with pytest.raises(ValueError):
            auto._dispatch(dict())
    assert auto._delivery_trace.get() is None


def test_source_call_passthrough_without_trace():
    calls = []
    assert auto._source_call("whoami", lambda *a: calls.append(a) or 42, 1) == 42
    assert calls == [(1,)]


def test_source_call_traces_listed_tool():
    tr = auto._DeliveryTrace()
    token = auto._delivery_trace.set(tr)
    try:
        assert auto._source_call("whoami", lambda: dict(user_id="o1")) == dict(user_id="o1")
        assert tr.rows == [dict(step="check_source", method="MCP", target="whoami", status="ok")]
    finally:
        auto._delivery_trace.reset(token)


def test_source_call_marks_failure_and_reraises():
    tr = auto._DeliveryTrace()
    token = auto._delivery_trace.set(tr)
    try:
        def broken():
            raise RuntimeError("сеть")
        with pytest.raises(RuntimeError):
            auto._source_call("find_users", broken)
        assert tr.rows[0]["status"] == "failed"
    finally:
        auto._delivery_trace.reset(token)


def test_source_call_non_dict_result_marked_failed():
    tr = auto._DeliveryTrace()
    token = auto._delivery_trace.set(tr)
    try:
        assert auto._source_call("get_thread", lambda: "текст") == "текст"
        assert tr.rows[0]["status"] == "failed"
    finally:
        auto._delivery_trace.reset(token)


def test_source_call_unlisted_tool_not_traced():
    tr = auto._DeliveryTrace()
    token = auto._delivery_trace.set(tr)
    try:
        assert auto._source_call("other_tool", lambda: dict(x=1)) == dict(x=1)
        assert tr.rows == []
    finally:
        auto._delivery_trace.reset(token)


def test_require_raises_policy_denied():
    with pytest.raises(LoomError) as ei:
        auto._require(False)
    assert ei.value.code == "policy_denied"
    auto._require(True)


# --- чистые помощники --------------------------------------------------------------

def test_group_policy_from_group_and_owner():
    group = [dict(field="channel_type", op="equals", value="direct"),
             dict(field="channel", op="in", value="team-a, team-b"),
             dict(field="repository", op="in", value="oms/qa")]
    policy = auto._group_policy(group, dict(sender=SENDER), dict(user_id="owner-1"),
                                lambda team: True)
    assert policy == dict(team=TEAM, owner_id="owner-1", member_ids=[SENDER], direct=True,
                          channels=["team-a", "team-b"], repositories=["oms/qa"])
    outsider = auto._group_policy(group, dict(sender=SENDER), dict(user_id="owner-1"),
                                  lambda team: False)
    assert outsider["member_ids"] == [] and outsider["direct"] is True


def test_allowed_and_approval_inputs_gen2_and_gen4():
    doc = dict(inputs=dict(event="object", policy="object"))
    ok = dict(channel=True, sender=True, repository=True, actions=list(ACTIONS))
    assert auto._allowed(doc, dict(id="e1"), ok) is True
    assert auto._allowed(doc, dict(id="e1"), dict(ok, repository=False)) is False
    assert auto._allowed(doc, dict(id="e1"), dict(ok, actions=["chatzone.approved"])) is False
    doc4 = dict(inputs=dict(event="object", policy="object", observations="object"))
    event = dict(id=POST_ID)
    inspect_path = "/api/v4/posts/" + quote(POST_ID, safe="")
    good = dict(channel=True, sender=True, repository=True, allowed=True,
                request=dict(step="inspect_post", method="GET", path=inspect_path))
    assert auto._allowed(doc4, event, good) is True
    assert auto._allowed(doc4, event, dict(good, request=dict())) is False
    event0, policy0 = dict(id="e1"), dict(policy=1)
    args = auto._approval_inputs(doc, event0, policy0)
    assert args == dict(event=event0, policy=policy0)
    args4 = auto._approval_inputs(doc4, event0, policy0)
    assert sorted(args4) == ["event", "observations", "policy"]
    assert args4["observations"] == initial_observations()


def test_now_is_utc():
    assert auto._now().tzinfo is not None


# --- _dispatch_one: режим task ------------------------------------------------------

def test_process_one_creates_task_for_email_rule(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "email", "почтарь")
    repo.save("incoming", env.job)
    assert auto.process_one() is True
    row = repo.get("processed", env.job["id"])
    assert row["status"] == "created" and row["task"] and row["rule"] == env.rule["id"]
    tasks = [t for t in store.list_tasks() if t.get("schedule_occurrence") == env.job["id"]]
    assert len(tasks) == 1 and tasks[0]["status"] == "open" and tasks[0]["skill"] == "почтарь"
    assert inbox.get(env.item["item_id"])["linked_task_ids"] == [tasks[0]["id"]]
    assert not repo.path("incoming", env.job["id"]).exists()
    assert auto.process_one() is False


def test_process_one_blocks_when_task_unavailable(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "email", "почтарь")
    monkeypatch.setattr(store, "run_skill", lambda *a, **k: None)
    repo.save("incoming", env.job)
    assert auto.process_one() is True
    row = repo.get("processed", env.job["id"])
    assert row["status"] == "blocked" and row["reason"] == "task_unavailable"


def test_process_one_marks_started_job_with_task_interrupted(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "email", "почтарь")
    job = dict(env.job, status="started", task="task-x")
    repo.save("incoming", job)
    assert auto.process_one() is True
    row = repo.get("processed", job["id"])
    assert row["status"] == "blocked" and row["reason"] == "interrupted" and row["task"] == "task-x"


def test_dispatch_ignores_non_member(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "chatzone", "чат-задача", member=False)
    assert auto._dispatch(env.job) == "ignored"


def test_dispatch_ignores_self_post(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "chatzone", "чат-задача",
                          owner=dict(user_id=SENDER, username="owner"))
    assert auto._dispatch(env.job) == "ignored"


def test_dispatch_blocks_unknown_owner(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "chatzone", "чат-задача")
    monkeypatch.setattr(inbox_collector, "_cz_identity", lambda: dict())
    with pytest.raises(LoomError) as ei:
        auto._dispatch(env.job)
    assert ei.value.code == "unknown_owner"


# --- _dispatch_one: режим formula ---------------------------------------------------

def test_dispatch_formula_run_starts(tmp_path, monkeypatch):
    env = _formula_env(tmp_path, monkeypatch)
    _patch_simulate(monkeypatch, outputs=dict())
    monkeypatch.setattr(auto.loom, "start",
                        lambda *a, **k: dict(status="running", reason=""))
    assert auto._dispatch(env.job) == "running"
    assert env.job["task"] and env.job["reason"] == ""
    task = store.read_task(env.job["task"])
    assert task["status"] == "open" and task["formula_pin"]["hash"] == PIN_HASH
    assert task["runner"] == "fastpath"
    assert inbox.get(env.item["item_id"])["linked_task_ids"] == [task["id"]]


def test_dispatch_formula_hash_mismatch_blocks(tmp_path, monkeypatch):
    env = _formula_env(tmp_path, monkeypatch)
    _patch_simulate(monkeypatch, outputs=dict(), hash_="b" * 64)
    with pytest.raises(LoomError) as ei:
        auto._dispatch(env.job)
    assert ei.value.code == "binding_changed"


# --- _dispatch_one: режим browser ---------------------------------------------------

def test_dispatch_browser_ignores_post_without_number(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("браузерный")
    _patch_cz(monkeypatch)
    monkeypatch.setattr(auto, "enabled", lambda: True)
    monkeypatch.setattr(loom_inbox_browser, "pin",
                        lambda binding, version, skill_hash, *, definition=None:
                        dict(skill_hash=skill_hash, formula="browser-def", version=1,
                             hash=PIN_HASH, binding_rev=0))
    _save_definition("browser-def", inputs=dict(event="object"), scope=[])
    repo.save("skills", dict(id=repo.key("браузерный"), name="browser-def", version=1,
                             mapping=dict(), hash=PIN_HASH, rev=0,
                             inbox_link="https://messenger.example/m/123"))
    item = _ingest_chat()
    rule = auto.save_trigger(dict(
        name="Браузерное правило", source="chatzone", action="skill", skill="браузерный",
        enabled=True, authorize="external",
        groups=[[dict(field="channel_type", op="equals", value="direct"),
                 dict(field="member_of", op="equals", value="~" + TEAM)]], rev=0))
    event = auto.envelope(item, "браузерный")
    job = _job(item, rule, event)
    monkeypatch.setattr(loom_inbox_browser, "message_number", lambda link, text: None)
    assert auto._dispatch(job) == "ignored"


# --- _dispatch_one: режим approve ----------------------------------------------------

def test_process_one_blocks_already_attempted(approve_env, monkeypatch):
    env = approve_env
    _patch_simulate(monkeypatch, dict(channel=True, sender=True, repository=True,
                                      actions=list(ACTIONS)))
    repo.save("effects", dict(id=repo.key(SKILL, SOURCE, POST_ID), task="t", run="r"))
    repo.save("incoming", env.job)
    assert auto.process_one() is True
    row = repo.get("processed", env.job["id"])
    assert row["status"] == "blocked" and row["reason"] == "already_attempted"
    assert not repo.path("incoming", env.job["id"]).exists()


def test_dispatch_approve_denied_by_plan_is_ignored(approve_env, monkeypatch):
    env = approve_env
    _patch_simulate(monkeypatch, dict(channel=True, sender=True, repository=True, actions=[]))
    assert auto._dispatch(env.job) == "ignored"


# --- адаптер gen 2: _ApprovalSteps ---------------------------------------------------

class _Browser2:
    url = MR_URL
    existing = False
    sha = "b" * 40

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False

    def inspect_post(self):
        return "verified"

    def open_mr(self):
        return "opened"

    def find_approve(self):
        return "ready"

    def click_approve(self):
        return "approved"

    def confirm_approval(self):
        return True

    def react_approved(self):
        return "reacted"


def test_approval_steps_gen2_full_delivery(approve_env, monkeypatch):
    env = approve_env
    env.job["task"] = "task-1"
    _patch_lease_guard(monkeypatch, env)
    monkeypatch.setattr(inbox_safari, "ApprovalBrowser", lambda *a, **k: _Browser2())
    steps = [s["id"] for s in env.doc["steps"]]
    run = _saved_run(env, steps=steps, input=dict(event=env.event, policy=env.policy))
    answers = dict(find_approve="ready", click_approve="approved")
    order = list(approval_skill.STEPS)
    exp = dict(channel=True, sender=True, repository=True,
               data=env.event["data"], url=env.event["data"]["url"])
    state = dict(k=0)

    def engine(self, action, **fields):
        assert action == "run"
        k = state["k"]
        state["k"] += 1
        if k >= len(order):
            return dict(status="succeeded")
        step = order[k]
        n = run["steps"].index(step)
        prefix = run["steps"][:n]
        question = dict(op="assistant." + step, step=step, request=step)
        if step == "open_mr":
            question["url"] = _Browser2.url
        result = dict(status="waiting", question=question, hash=run["hash"],
                      total=run["total"], completed=n,
                      checkpoint=dict(binding="bd", results=[exp[s] for s in prefix]))
        exp[step] = answers.get(step, True)
        return result

    monkeypatch.setattr(LocalEngine, "call", engine)
    version = dict(version=1, document=env.doc, scope=sorted(approval_skill.CAPABILITIES))
    adapter = auto._ApprovalSteps(env.job, env.owner, env.raw)
    result = adapter.execute(run, version)
    assert result["status"] == "succeeded"
    assert adapter.answers == dict(inspect_post="verified", open_mr="opened",
                                   find_approve="ready", click_approve="approved",
                                   confirm_approval=True, react_approved="reacted",
                                   resolve_inbox="resolved")
    saved = repo.get("runs", run["id"])
    ev = saved["evidence"]
    assert ev["verified"] is True and ev["approval"] == "approved"
    assert ev["reaction"] is True and ev["resolved"] is True
    assert saved["write_intents"]["safari.approve"] == dict(step="запись")
    assert inbox.get(env.item["item_id"])["processing_status"] == "archived"
    outputs = dict(actions=list(ACTIONS), button="ready", clicked="approved", channel=True,
                   sender=True, repository=True, inspected=True, opened=True, confirmed=True,
                   reacted=True)
    adapter(run, outputs)
    with pytest.raises(LoomError):
        adapter(run, dict(outputs, clicked="existing"))


def test_approval_steps_execute_requires_gen2(approve_env):
    env = approve_env
    run = _saved_run(env, steps=list(approval_skill.STEPS),
                     input=dict(event=env.event, policy=env.policy))
    adapter = auto._ApprovalSteps(env.job, env.owner, env.raw)
    with pytest.raises(LoomError):
        adapter.execute(run, dict(version=1, document=env.doc, scope=[]))


# --- адаптер gen 3: _ApprovalPorts ---------------------------------------------------

class _Browser3:
    url = MR_URL
    existing = False
    sha = "b" * 40

    def inspect_post(self):
        return "verified"

    def open_mr(self):
        return "opened"

    def find_approve(self, *, selector, labels):
        return "ready"

    def click_approve(self):
        return "approved"

    def read_mr(self):
        return dict(viewer="17", approvers=["2", "17"], sha=self.sha,
                    state="opened", draft=False)

    def react_approved(self):
        return "reacted"


def test_approval_ports_individual_effects(approve_env, monkeypatch):
    env = approve_env
    _patch_lease_guard(monkeypatch, env)
    browser = _Browser3()
    run = _saved_run(env, steps=["channel", "sender", "repository", *approval_skill.PORTS],
                     input=dict(event=env.event, policy=env.policy))
    adapter = auto._ApprovalPorts(env.job, env.owner, env.raw)
    adapter.answers = dict()
    guard = auto._guard_for(env.job, run, env.owner, env.raw)
    gates = dict(channel=True, sender=True, repository=True)
    assert adapter._port("inspect_post", dict(), browser, run, guard,
                         seen=gates, receipts=dict()) is True
    assert adapter._port("open_mr", dict(browser="Safari"), browser, run, guard,
                         seen=dict(), receipts=dict(inspect_post=True)) is True
    find = adapter._port("find_approve", dict(selector="s", labels=["Approve"]),
                         browser, run, guard, seen=dict(), receipts=dict(open_mr=True))
    assert find == dict(button="ready", sha=browser.sha)
    assert adapter.answers["find_approve"] == "ready"
    assert adapter._port("click_approve", dict(target=find), browser, run, guard,
                         seen=dict(), receipts=dict(find_approve=find)) == "approved"
    run["evidence"]["sha"] = browser.sha
    run["evidence"]["approval"] = "approved"
    row = browser.read_mr()
    assert adapter._port("read_mr", dict(), browser, run, guard,
                         seen=dict(), receipts=dict(click_approve="approved")) == row
    seen = dict(read_mr=row, confirmed=True)
    assert adapter._port("react_approved", dict(emoji="approved"), browser, run, guard,
                         seen=seen, receipts=dict(read_mr=row)) is True
    assert adapter._port("resolve_inbox", dict(item=env.job["item_id"]), browser, run, guard,
                         seen=dict(), receipts=dict(react_approved=True)) is True
    assert inbox.get(env.item["item_id"])["processing_status"] == "archived"
    with pytest.raises(LoomError) as ei:
        adapter._port("unknown_step", dict(), browser, run, guard, seen=dict(), receipts=dict())
    assert ei.value.code == "policy_denied"


# --- адаптер gen 4: _ApprovalRequests ------------------------------------------------

def test_approval_requests_gen4_full_delivery(approve_env, monkeypatch):
    env = approve_env
    env.job["task"] = "task-1"
    _patch_lease_guard(monkeypatch, env)
    reaction = dict(post_id=POST_ID, user_id=env.owner["user_id"], emoji_name="approved")
    reactions = []

    class Browser:
        url = MR_URL
        sha = "b" * 40
        existing = False

        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

        def find_approve(self, *, selector, labels):
            return "existing"

        def inspect_post(self):
            return "verified"

        def open_mr(self):
            return "opened"

        def click_approve(self):
            return "approved"

        def read_mr(self):
            return dict(viewer="17", approvers=["2", "17"], sha=self.sha,
                        state="opened", draft=False)

        def list_reactions(self):
            return list(reactions)

        def submit_reaction(self):
            reactions.append(dict(reaction))

    monkeypatch.setattr(inbox_safari, "ApprovalBrowser", lambda *a, **k: Browser())
    run = _saved_run(env, steps=list(approval_skill.REQUEST_STEPS),
                     input=dict(event=env.event, policy=env.policy,
                                observations=initial_observations()))
    with_find = next(s["with"] for s in approval_skill.template_v3()["document"]["steps"]
                     if s["id"] == "find_approve")
    query = dict(selector=with_find["selector"]["value"],
                 labels=with_find["labels"]["value"])
    post = "/api/v4/posts/" + quote(POST_ID, safe="")
    mr = "/api/v4/projects/" + quote("oms/qa", safe="") + "/merge_requests/7"
    seq = [
        ("inspect_post", dict(step="inspect_post", method="GET", path=post), dict()),
        ("open_mr", dict(step="open_mr", browser="Safari", url=Browser.url), dict()),
        ("find_approve", dict(step="find_approve", url=Browser.url, **query), dict()),
        ("read_mr", dict(step="read_mr", method="GET", path=mr), dict()),
        ("list_reactions",
         dict(step="list_reactions", method="GET", path=post + "/reactions"), dict()),
        ("react_approved", dict(step="react_approved", method="POST", path="/api/v4/reactions",
                                body=reaction), dict(reacted=False)),
        ("verify_reaction",
         dict(step="verify_reaction", method="GET", path=post + "/reactions"), dict()),
        ("resolve_inbox", dict(step="resolve_inbox", item=env.job["item_id"]), dict()),
    ]
    idx = dict(i=0)

    def out_for(request, **extra):
        base = dict(channel=True, sender=True, repository=True, allowed=True, request=request,
                    confirmed=True, reacted=True, resolved=True)
        base.update(extra)
        return base

    def engine(self, action, **fields):
        assert action == "run"
        i = idx["i"]
        idx["i"] += 1
        if i == len(seq):
            return dict(status="succeeded", hash=run["hash"], completed=run["total"],
                        total=run["total"], outputs=out_for(dict()))
        step, request, extra = seq[i]
        return dict(status="succeeded", hash=run["hash"], completed=run["total"],
                    total=run["total"], outputs=out_for(request, **extra))

    monkeypatch.setattr(LocalEngine, "call", engine)
    doc4 = approval_skill.template_v4()["document"]
    schema = dict(channel="bool", sender="bool", repository="bool", allowed="bool",
                  request="object", confirmed="bool", reacted="bool", resolved="bool")
    version = dict(version=2, document=doc4, scope=[],
                   plan=dict(hash=PIN_HASH, nodes=[], outputs=schema))
    adapter = auto._ApprovalRequests(env.job, env.owner, env.raw)
    result = adapter.execute(run, version)
    assert result["status"] == "succeeded"
    saved = repo.get("runs", run["id"])
    ev = saved["evidence"]
    assert ev["verified"] is True and ev["reaction"] is True and ev["resolved"] is True
    assert ev["approval"] == "existing"
    assert saved["skipped"] == dict(click_approve="existing")
    assert "execution_trace" in saved
    assert inbox.get(env.item["item_id"])["processing_status"] == "archived"
    outputs = dict(request=dict(), confirmed=True, reacted=True, resolved=True)
    adapter(run, outputs)
    with pytest.raises(LoomError):
        adapter(run, dict(outputs, resolved=False))


# --- _committed_delivery --------------------------------------------------------------

def _committed_task(job, **over):
    task = dict(id="task-1", rev=1, status="done", runner="fastpath", skill="почтарь",
                source="skill", formula_pin=dict(formula="formula-demo", version=1, hash=PIN_HASH),
                schedule_occurrence=job["id"], loom_run=repo.key("inbox", job["id"]),
                inbox_event=job["event"], run_id="attempt-1", result=None)
    task.update(over)
    return task


def _committed_run(task, *, input, name="formula-demo", **over):
    run = dict(origin="inbox", chain=task["loom_run"], hash=PIN_HASH, name=name, version=1,
               attempt=task["run_id"],
               fingerprint=repo.key(name, 1, input, task["id"], ""),
               input=input, managed=False, steps=["x"], outputs=dict(), evidence=dict(),
               receipt="")
    run.update(over)
    return run


def test_committed_delivery_rejects_non_formula_and_undone(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "email", "почтарь")
    assert auto._committed_delivery(env.job, dict(id="t", status="done")) is False
    task = _committed_task(env.job, status="open")
    assert auto._committed_delivery(env.job, task) is False


def test_committed_delivery_email_task_skill(tmp_path, monkeypatch):
    env = _task_skill_env(tmp_path, monkeypatch, "email", "почтарь")
    job = dict(env.job, task="task-1")
    task = _committed_task(job)
    run = _committed_run(task, input=dict(event=job["event"]))
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: run)
    assert auto._committed_delivery(job, task) is True
    assert auto._committed_delivery(job, _committed_task(job, skill=SKILL)) is False
    with mock.patch.object(auto.loom, "committed_run",
                           lambda t: dict(run, chain="другой")):
        assert auto._committed_delivery(job, task) is False
    with mock.patch.object(auto.loom, "committed_run",
                           lambda t: dict(run, managed=True)):
        assert auto._committed_delivery(job, task) is False
    with mock.patch.object(auto.loom, "committed_run",
                           lambda t: dict(run, input=dict(event=job["event"], x=1))):
        assert auto._committed_delivery(job, task) is False


def test_committed_delivery_approval_receipt(approve_env, monkeypatch):
    env = approve_env
    job = dict(env.job, task="task-1")
    task = _committed_task(job, skill=SKILL,
                           formula_pin=dict(formula=SKILL, version=1, hash=PIN_HASH))
    inp = dict(event=job["event"], policy=env.policy, observations=initial_observations())
    evidence = dict(repository="oms/qa", iid="7", item_id=job["item_id"], post_id=POST_ID,
                    sha="c" * 40, approval="approved", reaction=True, resolved=True,
                    verified=True)
    run = _committed_run(task, input=inp, name=SKILL, managed=True,
                         steps=["inspect_post", "open_mr", "find_approve", "click_approve",
                                "react_approved", "resolve_inbox"],
                         outputs=dict(request=dict(), confirmed=True, reacted=True, resolved=True),
                         evidence=evidence)
    run["receipt"] = auto.approval_summary(run)
    task["result"] = run["receipt"]
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: run)
    assert auto._committed_delivery(job, task) is True
    with mock.patch.object(auto.loom, "committed_run",
                           lambda t: dict(run, attempt="другой")):
        assert auto._committed_delivery(job, task) is False
    with mock.patch.object(auto.loom, "committed_run",
                           lambda t: dict(run, evidence=dict(evidence, verified=False))):
        assert auto._committed_delivery(job, task) is False


def test_committed_delivery_browser_delegates(approve_env, monkeypatch):
    env = approve_env
    job = dict(env.job, task="task-1")
    task = _committed_task(job, skill=SKILL,
                           formula_pin=dict(formula=SKILL, version=1, hash=PIN_HASH))
    run = _committed_run(task, input=dict(event=job["event"]), name=SKILL, browser=dict())
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: run)
    monkeypatch.setattr(loom_inbox_browser, "committed", lambda j, t, r: True)
    assert auto._committed_delivery(job, task) is True
    monkeypatch.setattr(loom_inbox_browser, "committed", lambda j, t, r: False)
    assert auto._committed_delivery(job, task) is False


def test_committed_delivery_swallows_malformed(approve_env, monkeypatch):
    env = approve_env
    job = dict(env.job, task="task-1")
    task = _committed_task(job, skill=SKILL,
                           formula_pin=dict(formula=SKILL, version=1, hash=PIN_HASH))
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: None)
    assert auto._committed_delivery(job, task) is False
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: dict(origin="inbox"))
    assert auto._committed_delivery(job, task) is False


# --- воркер ----------------------------------------------------------------------------

def test_worker_sleeps_and_logs_failures(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    calls = []
    results = iter([True, RuntimeError("бум"), False, False, False])

    def flaky():
        step = next(results)
        if isinstance(step, Exception):
            raise step
        return step

    monkeypatch.setattr(auto, "process_one", flaky)

    async def fake_sleep(delay):
        calls.append(delay)
        if len(calls) >= 4:
            raise asyncio.CancelledError()

    monkeypatch.setattr(auto.asyncio, "sleep", fake_sleep)
    with pytest.raises(asyncio.CancelledError):
        asyncio.run(auto.worker())
    assert calls == [5, 5, 5, 5]


# --- дополнительные ветки доставки ---------------------------------------------------

def test_apply_legacy_gen1_callback(approve_env, monkeypatch):
    env = approve_env
    _patch_lease_guard(monkeypatch, env)
    def fake_perform(event, owner, raw, guard):
        run["evidence"]["approval"] = "approved"
        run["evidence"]["reaction"] = True

    monkeypatch.setattr(inbox_safari, "perform", fake_perform)
    steps = [s["id"] for s in env.doc["steps"]]
    run = _saved_run(env, steps=steps, input=dict(event=env.event, policy=env.policy))
    run["evidence"].update(approval="approved", reaction=True)
    outputs = dict(actions=list(ACTIONS), channel=True, sender=True, repository=True)
    auto._apply(env.job, env.owner, env.raw, run, outputs)
    saved = repo.get("runs", run["id"])
    assert saved["evidence"]["resolved"] is True
    assert inbox.get(env.item["item_id"])["processing_status"] == "archived"
    with pytest.raises(LoomError):
        auto._apply(env.job, env.owner, env.raw, run, dict(outputs, repository=False))


def test_dispatch_approve_selects_generation_adapter(approve_env, monkeypatch):
    env = approve_env
    captured = dict()
    _patch_simulate(monkeypatch, dict(channel=True, sender=True, repository=True,
                                      actions=list(ACTIONS)))

    def fake_start(name, version, inputs, command, **kw):
        captured.update(kw)
        captured["name"] = name
        return dict(status="running", reason="")

    monkeypatch.setattr(auto.loom, "start", fake_start)
    assert auto._dispatch(env.job) == "running"
    assert captured["name"] == SKILL and captured["origin"] == "inbox"
    assert captured["after_plan"] is not None
    run = _saved_run(env, steps=list(approval_skill.STEPS),
                     input=dict(event=env.event, policy=env.policy))
    with pytest.raises(LoomError):
        captured["after_plan"](run, dict())


def test_process_one_skips_when_locked(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with auto._LOCK:
        assert auto.process_one() is False


def test_process_one_reconciles_interrupted_formula_task(tmp_path, monkeypatch):
    env = _formula_env(tmp_path, monkeypatch)
    monkeypatch.setattr(auto.loom, "start",
                        lambda *a, **k: dict(status="running", reason=""))
    monkeypatch.setattr(LocalEngine, "call",
                        lambda self, action, **fields: dict(hash=fields["expect_plan"], outputs=dict()))
    repo.save("incoming", env.job)
    assert auto.process_one() is True
    task, = [t for t in store.list_tasks() if t.get("schedule_occurrence") == env.job["id"]]
    repo.path("processed", env.job["id"]).unlink()
    job = dict(env.job, status="started")
    job.pop("rev", None)
    repo.save("incoming", job)
    assert auto.process_one() is True
    row = repo.get("processed", job["id"])
    assert row["status"] == "blocked" and row["task"] == task["id"]
    assert store.read_task(task["id"])["status"] == "blocked"


def test_approval_steps_click_existing_skips(approve_env, monkeypatch):
    env = approve_env
    _patch_lease_guard(monkeypatch, env)

    class ExistingBrowser(_Browser2):
        existing = True

        def click_approve(self):
            return "existing"

    run = _saved_run(env, steps=list(approval_skill.STEPS),
                     input=dict(event=env.event, policy=env.policy))
    adapter = auto._ApprovalSteps(env.job, env.owner, env.raw)
    guard = auto._guard_for(env.job, run, env.owner, env.raw)
    assert adapter._perform("click_approve", ExistingBrowser(), run, guard) == "existing"
    assert run["skipped"] == dict(click_approve="existing")
    assert run["evidence"]["approval"] == "existing"


def test_approval_ports_rejects_foreign_url_and_post(approve_env, monkeypatch):
    env = approve_env
    _patch_lease_guard(monkeypatch, env)
    run = _saved_run(env, steps=["channel", "sender", "repository", *approval_skill.PORTS],
                     input=dict(event=env.event, policy=env.policy))
    adapter = auto._ApprovalPorts(env.job, env.owner, env.raw)
    guard = auto._guard_for(env.job, run, env.owner, env.raw)
    gates = dict(channel=True, sender=True, repository=True)
    with pytest.raises(LoomError) as ei:
        adapter._port("inspect_post", dict(url="https://elsewhere.example/"), _Browser3(),
                      run, guard, seen=gates, receipts=dict())
    assert ei.value.code == "invalid_response"
    with pytest.raises(LoomError) as ei:
        adapter._port("react_approved", dict(emoji="approved", post="другой"), _Browser3(),
                      run, guard, seen=dict(), receipts=dict())
    assert ei.value.code == "invalid_response"


def test_committed_delivery_rejects_changed_event(approve_env, monkeypatch):
    env = approve_env
    job = dict(env.job, task="task-1")
    task = _committed_task(job, skill=SKILL,
                           formula_pin=dict(formula=SKILL, version=1, hash=PIN_HASH))
    other_event = dict(job["event"], id="q" * 26)
    other_task = _committed_task(job, skill=SKILL,
                                 formula_pin=dict(formula=SKILL, version=1, hash=PIN_HASH),
                                 inbox_event=other_event)
    assert auto._committed_delivery(job, other_task) is False
    inp = dict(event=other_event, policy=env.policy, observations=initial_observations())
    run = _committed_run(task, input=inp, name=SKILL, managed=True,
                         outputs=dict(request=dict(), confirmed=True, reacted=True, resolved=True),
                         evidence=dict(repository="oms/qa", iid="7", item_id=job["item_id"],
                                       post_id=POST_ID, sha="c" * 40, approval="approved",
                                       reaction=True, resolved=True, verified=True))
    run["receipt"] = auto.approval_summary(run)
    monkeypatch.setattr(auto.loom, "committed_run", lambda t: run)
    assert auto._committed_delivery(job, task) is False


def test_dispatch_approve_gen1_uses_legacy_apply_callback(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(auto, "enabled", lambda: True)
    monkeypatch.setattr(loom_runtime, "_managed", lambda: False)
    _skill(SKILL)
    case = approval_skill.template_v1()
    doc = case["document"]
    version = dict(version=1, status="published", document=doc, sample=case["sample"],
                   expected=case["expected"], plan=dict(hash=PIN_HASH, nodes=[]),
                   inputs=doc["inputs"], scope=[],
                   evidence="e", purpose="тест", origin="managed", hybrid=False)
    repo.save("definitions", dict(id=SKILL, active=1, paused=False, rev=0,
                                  history=[], versions=[version]))
    repo.save("skills", dict(id=repo.key(SKILL), name=SKILL, version=1,
                             mapping=dict(zip(doc["inputs"], doc["inputs"])),
                             hash=PIN_HASH, rev=0))
    owner = _patch_cz(monkeypatch)
    item = _ingest_chat()
    legacy = dict(team=TEAM, channels=[], direct=True, repositories=["oms/qa"])
    rule = auto.save_trigger(dict(name="Апрув MR (старый)", source="chatzone", action="skill",
                                  skill=SKILL, enabled=True, authorize="external",
                                  groups=approval_skill.legacy_groups(legacy), rev=0))
    event = auto.envelope(item, SKILL)
    job = _job(item, rule, event)
    captured = dict()
    _patch_simulate(monkeypatch, dict(channel=True, sender=True, repository=True,
                                      actions=list(ACTIONS)))

    def fake_start(name, version_, inputs, command, **kw):
        captured.update(kw)
        return dict(status="running", reason="")

    monkeypatch.setattr(auto.loom, "start", fake_start)
    assert auto._dispatch(job) == "running"
    callback = captured["after_plan"]
    assert callable(callback)
    with pytest.raises(LoomError):
        callback(dict(id="run-1"), dict())
