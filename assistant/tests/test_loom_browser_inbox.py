"""Trusted delivery → skill → pinned browser grant → local Chrome → committed task."""
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import hashlib
import json

import pytest

from scripts import loom_http_grant as grants
from server import inbox_automation as auto, inbox_collector as collector, leases, loom, loom_client
from server import loom_inbox_browser as links, loom_repo as repo, loom_runtime, store
from tests.test_loom_browser_live import browser as browser, post

SKILL = "linked-change"
SENDER = "a" * 26
CHANNEL = "c" * 26
RULE = dict(name="Тест ссылки", source="chatzone", skill=SKILL, enabled=True, rev=0, action="skill",
            groups=[[dict(field="channel", op="equals", value="team-channel"),
                     dict(field="sender", op="equals", value=SENDER)]])


def publish(api, http, fixture):
    item = json.loads(fixture["SAMPLE"].read_bytes())
    doc, sample, replay = item["document"], item["sample"], item["replay"]
    doc["name"] = "portable-check"
    # Deliberately authorize example 43 and exercise page 42. No branch can use the example URL.
    sample["number"] = 43
    for field, path in (("page_url", "PAGE"), ("account_url", "ACCOUNT"), ("mr_url", "MR"),
                        ("approvals_url", "APPROVALS")):
        sample[field] = http.origin + fixture[path].replace("/42", "/43")
    for name in ("before", "after"):
        replay[name] = json.dumps(dict(json.loads(replay[name]), web_url=sample["page_url"], iid=43))
    post(api, "skills", name=SKILL, create_only=True, text="Проверить входящую ссылку")
    definition = post(api, "atomloom/draft", rev=0, document=doc, sample=sample,
                      browser={"replay": replay}, expected=item["expected"])
    for action in ("test", "approve", "publish"):
        definition = post(api, "atomloom/version", name=doc["name"], version=1, action=action, rev=definition["rev"])
    link = dict(page="page_url", number="number", templates={k: sample[k].replace("/43", "/{id}")
                for k in ("page_url", "mr_url", "approvals_url")})
    return dict(skill=SKILL, name=doc["name"], version=1, rev=0, mapping={}, inbox_link=link,
                defaults={k: v for k, v in sample.items() if k not in link["templates"] and k != "number"})


def attach(api, http, fixture):
    body = publish(api, http, fixture)
    binding = post(api, "atomloom/bind", **body)
    assert binding["inbox_link"] == body["inbox_link"]
    options = api.get("/api/atomloom/binding-options/" + SKILL).json()
    assert options["run_mode"] == "manual" and options["binding"]["inbox_link"] == body["inbox_link"]
    assert api.get("/api/atomloom/saved/skills/" + SKILL).json()["inbox_link"] == body["inbox_link"]
    assert api.get("/api/atomloom").json()["bindings"][0]["inbox_link"] is True
    target = next(s for s in api.get("/api/inbox/triggers?view=routes").json()["skills"] if s["name"] == SKILL)
    assert target["external"] and target["browser"] and target["source"] == "chatzone" and target["consent"]
    assert api.post("/api/inbox/triggers", json=dict(RULE, authorize="enable")).status_code == 403
    rule = post(api, "inbox/triggers", command="route", authorize="external", **RULE)
    params = dict(skill=SKILL, rev=binding["rev"], inputs={"url": http.origin + fixture["PAGE"]})
    return rule, params


def prepare(root, rule):
    draft = root / "rule.json"
    expiry = (datetime.now(timezone.utc) + timedelta(minutes=10)).isoformat()
    assert grants.main(["prepare", SKILL, "--rule", rule["id"], "--out", str(draft),
                        "--expires", expiry, "--operation", "check-change"]) == 0
    data = draft.read_bytes()
    grant = json.loads(data)["grant"]
    assert grant["scope"]["input"]["number"] == grant["scope"]["inbox"]["example_id"] == 43
    assert grant["scope"]["inbox"]["rule_rev"] == rule["rev"]
    return grant, ["install", str(draft), "--sha256", hashlib.sha256(data).hexdigest()]


@pytest.fixture
def incoming(browser, monkeypatch):
    api, http, fixture, root = browser
    assert grants.main(["init"]) == 0
    message = {}

    def read(tool, args):
        if tool == "get_thread":
            return dict(root_post=dict(message))
        if tool == "find_channels":
            return dict(channels=[dict(id=CHANNEL, type="private", name="team-channel")])
        pytest.fail(tool)

    monkeypatch.setattr(collector, "_cz_identity", lambda: dict(user_id="o"*26, username="owner"))
    monkeypatch.setattr(collector, "_cz_read", read)
    monkeypatch.setattr(collector, "config", lambda: collector._DEFAULTS)

    def send(letter, text=None, **extra):
        message.clear()
        message.update(id=letter * 26, author_id=SENDER, channel_id=CHANNEL, channel_type="private",
                       create_at=datetime.now(timezone.utc).isoformat(),
                       message=text or "Пожалуйста, проверьте <" + http.origin + fixture["PAGE"] + ">")
        message.update(extra)
        assert collector._ingest_post(message, "team-channel")
        return message
    return api, http, fixture, root, send


def test_authorize_rule_and_commit_browser_result_without_a_model(incoming, monkeypatch):
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
        preview = post(api, "atomloom/try-binding", **params)
        assert preview["preview_only"] and preview["execution"]["mode"] == "preview"
        assert preview["inputs"]["number"] == 42 and preview["actions"][0]["url"] == params["inputs"]["url"]
        assert post(api, "atomloom/select-execution", **params)["reason"] == "inbox_rule_required"
        assert post(api, "atomloom/select-execution", **params, rule_id=rule["id"])["reason"] == "browser_grant_required"
        send("p")
        assert auto.process_one() and repo.items("processed")[0]["status"] == "blocked"
        assert not store.list_tasks() and not http.calls
    grant, command = prepare(root, rule)
    assert grant["browser_scope"] != preview["scope_sha256"] and grants.main(command) == 0
    with loom_runtime.local_host():
        check = post(api, "atomloom/select-execution", **params, rule_id=rule["id"])
        assert check["mode"] == "formula" and check["browser_expires"] == grant["expires"]
        assert not http.calls and not store.list_tasks()
        send("q")
        job, = repo.items("incoming")
        assert "Пожалуйста" not in json.dumps(job, ensure_ascii=False)
        # Lose the worker's response after the local task commit. Recovery must not redispatch.
        class Crash(BaseException):
            pass

        save = repo.save
        def interrupt(kind, item):
            if kind == "processed":
                raise Crash
            return save(kind, item)
        with monkeypatch.context() as patch:
            patch.setattr(repo, "save", interrupt)
            with pytest.raises(Crash):
                auto.process_one()
        task, = store.list_tasks()
        run, = repo.items("runs")
        assert task["status"] == "done", (task.get("result"), run.get("reason"))
        assert run == loom.committed_run(task) and run["origin"] == "inbox" and run["models"] == 0
        assert run["input"] == preview["inputs"] and run["outputs"]["verified"] is True
        assert loom.public(run)["browser_confirmed"] and not leases.info(task["id"])
        assert run["browser_result"]["scope_sha256"] == preview["scope_sha256"]
        assert run["transfer"]["inputs"]["number"]["source"] == "inbox.url.id"
        assert "browser" not in loom.public(run, detail=True)
        job, = repo.items("incoming")
        assert auto._committed_delivery(job, task)
        assert not auto._committed_delivery(dict(job, browser_proof=""), task)
        assert not auto._committed_delivery(dict(job, rule_rev=rule["rev"] + 1), task)
    calls = list(http.calls)
    assert calls == ["GET " + fixture[k] for k in ("PAGE", "ACCOUNT", "APPROVALS", "MR")] + [
        "POST " + fixture["SUBMIT"], "GET " + fixture["APPROVALS"], "GET " + fixture["MR"]]
    assert auto.process_one() and repo.get("processed", job["id"])["status"] == "succeeded"
    assert http.calls == calls
    with loom_runtime.local_host():
        send("r")
        assert auto.process_one()
        assert len(store.list_tasks()) == 2 and all(t["status"] == "done" for t in store.list_tasks())
        assert sum(r["browser_result"]["recheck"] for r in repo.items("runs")) == 1
    assert http.calls.count("POST " + fixture["SUBMIT"]) == 1


def test_untrusted_messages_manual_paths_and_revised_rule_cannot_dispatch(incoming, monkeypatch):
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
    grant, command = prepare(root, rule)
    assert grants.main(command) == 0
    url = params["inputs"]["url"]
    with loom_runtime.local_host():
        assert api.post("/api/skills/" + SKILL + "/run", json={"force": True}).status_code == 400
        for trigger in ("manual", "schedule", "agent"):
            with pytest.raises(ValueError):
                store.run_skill(SKILL, trigger=trigger)
        for action in ("run", "event"):
            assert api.post("/api/atomloom/" + action, json=dict(
                command="attempt", inputs=grant["scope"]["input"], name="portable-check", version=1)).status_code >= 400
        send("a", author_id="x" * 26)
        assert not auto.process_one()
        for i, text in enumerate((url+"?a", url+"#ok", url+"\n"+url, url.replace("team", "other"), url + "/")):
            send(chr(98 + i), text)
            assert auto.process_one()
        assert all(r["status"] == "ignored" for r in repo.items("processed"))
        incoming_post = send("g")
        incoming_post["message"] = url.replace("/42", "/43")
        assert auto.process_one()
        assert any(j["reason"] == "message_changed" for j in repo.items("processed") if j.get("reason"))
        with monkeypatch.context() as patch:
            patch.setattr(collector, "_cz_identity", lambda: dict(user_id=SENDER, username="owner"))
            send("h")
            assert auto.process_one()
        send("i")
        rule = post(api, "inbox/triggers", **dict(rule, name="Другая редакция", authorize="external"))
        assert auto.process_one()
        assert post(api, "atomloom/select-execution", **params, rule_id=rule["id"])["reason"] == "browser_grant_required"
        send("j")
        assert auto.process_one()
    assert not http.calls and not store.list_tasks() and not repo.items("runs")


def test_binding_and_rule_reject_wider_access(incoming):
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        body = publish(api, http, fixture)
        for field, value in (("number", "reviewer"), ("page", "mr_url"), ("number", "allowed"), ("extra", "x")):
            bad = deepcopy(body)
            bad["inbox_link"][field] = value
            assert api.post("/api/atomloom/bind", json=bad).status_code == 422
        for field in ("selector", "revision", "label", "project"):
            bad = deepcopy(body)
            bad["inbox_link"]["templates"][field] = bad["inbox_link"]["templates"]["page_url"]
            del bad["defaults"][field]
            assert api.post("/api/atomloom/bind", json=bad).status_code == 422
        binding = post(api, "atomloom/bind", **body)
        for invalid in (dict(source="any"), dict(groups=[RULE["groups"][0][:1]]),
                        dict(groups=[*RULE["groups"], RULE["groups"][0][1:]]),
                        dict(groups=[[RULE["groups"][0][0], dict(field="sender", op="contains", value="a")]])):
            assert api.post("/api/inbox/triggers", json=dict(RULE, authorize="external", **invalid)).status_code == 422
        rule = post(api, "inbox/triggers", authorize="external", **RULE)
        params = dict(skill=SKILL, rev=binding["rev"], inputs=dict(url=http.origin+fixture["PAGE"], selector="#wrong"))
        assert api.post("/api/atomloom/try-binding", json=params).status_code == 422
    grant, command = prepare(root, rule)
    with loom_runtime.local_host():
        send("a")
        new = post(api, "atomloom/bind", **dict(body, rev=binding["rev"]))
        assert auto.process_one() and repo.items("processed")[0]["reason"] == "binding_changed"
        body.pop("inbox_link")
        new = post(api, "atomloom/bind", **dict(body, defaults=grant["scope"]["input"], rev=new["rev"]))
        assert "inbox_link" not in new
        assert api.post("/api/atomloom/select-execution", json=dict(
            skill=SKILL, rev=new["rev"], rule_id=rule["id"], inputs={})).status_code == 422
    assert grants.main(command) == 1 and not http.calls and not store.list_tasks()


@pytest.mark.parametrize("path", ["{id}/../x", "{id}/{id}", "{id}x", "x/{id}/", "{id}/.", "{id}/%2F",
                                   "{id}//x", "{id}?x", "{id}#x", "{id}/x y", "{id}/я", "{id}/x\\y"])
def test_reject_ambiguous_path(path):
    with pytest.raises(loom_client.LoomError):
        links._template("https://example.invalid/" + path)


@pytest.mark.parametrize("id", ["0", "07", "-1", "9223372036854775808", "%34", "+4", "12.", "４２"])
def test_reject_noncanonical_id(id):
    link = dict(page="target", templates=dict(target="https://example.invalid/{id}/page"))
    assert links.message_number(link, "https://example.invalid/" + id + "/page") is None


@pytest.mark.parametrize("operation", ["pause", "delete", "save"])
def test_rule_change_fences_browser_before_registration(incoming, monkeypatch, operation):
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
    grant, install = prepare(root, rule)
    assert grants.main(install) == 0
    original = loom_client.LocalEngine.call
    commands = []

    def change(self, action, **fields):
        if action == "browser_execute":
            commands.append(action)
            post(api, "inbox/triggers", **dict(rule, authorize="external", operation=operation))
        elif action == "cancel":
            commands.append(action)
        return original(self, action, **fields)
    monkeypatch.setattr(loom_client.LocalEngine, "call", change)
    with loom_runtime.local_host():
        send("p")
        assert auto.process_one()
    assert commands == ["browser_execute", "cancel"]
    task, = store.list_tasks()
    assert task["status"] == "blocked" and not http.calls and not leases.info(task["id"])
    assert repo.items("runs")[0]["reason"] == "unknown_outcome"


def test_pause_during_live_read_prevents_click(incoming, monkeypatch):
    import threading
    from concurrent.futures import ThreadPoolExecutor
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
    grant, install = prepare(root, rule)
    assert grants.main(install) == 0
    reading, proceed = threading.Event(), threading.Event()
    handler = fixture["Fixture"]
    original = handler.do_GET

    def hold(self):
        if self.path == fixture["ACCOUNT"]:
            reading.set()
            proceed.wait(8)
        try:
            original(self)
        except (BrokenPipeError, ConnectionResetError):
            pass  # cancellation closes the client's socket

    monkeypatch.setattr(handler, "do_GET", hold)
    with loom_runtime.local_host(), ThreadPoolExecutor(1) as pool:
        send("c")
        outcome = pool.submit(auto.process_one)
        try:
            assert reading.wait(8)
            post(api, "inbox/triggers", id=rule["id"], rev=rule["rev"], operation="pause")
        finally:
            proceed.set()
        assert outcome.result(timeout=10)
    task, = store.list_tasks()
    assert task["status"] == "blocked" and not http.sent and not leases.info(task["id"])
    assert all(call.startswith("GET ") for call in http.calls)


def test_exact_channel_id_is_collected_and_verified(incoming, monkeypatch):
    api, http, fixture, root, _ = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
        rule["groups"][0][0] = dict(field="channel_id", op="equals", value=CHANNEL)
        rule = post(api, "inbox/triggers", **dict(rule, authorize="external"))
    grant, install = prepare(root, rule)
    assert grants.main(install) == 0
    message = dict(id="m"*26, author_id=SENDER, channel_id=CHANNEL,
                   create_at=datetime.now(timezone.utc).isoformat(), message=params["inputs"]["url"])
    calls = []

    def read(tool, args):
        calls.append(tool)
        if tool == "find_channels":
            assert args == {"channel_ids": [CHANNEL]}
            return dict(channels=[dict(id=CHANNEL, type="private", name="renamed-channel")])
        if tool == "get_channel_posts":
            assert args["channel"] == CHANNEL
            return dict(posts=[message], channel_id=CHANNEL)
        if tool == "get_thread":
            return dict(root_post=message)
        pytest.fail(tool)
    monkeypatch.setattr(collector, "_cz_read", read)
    cfg = dict(enabled=True, lookback_h=1, chatzone=dict(enabled=True, channels=[]))
    with loom_runtime.local_host():
        assert collector.poll_chatzone(cfg)["ingested"] == 1
        assert auto.process_one() and http.approved
        assert calls == ["find_channels", "get_channel_posts", "get_thread", "find_channels"]
        assert collector.poll_chatzone(cfg)["duplicates"] == 1 and not auto.process_one()
        check = post(api, "atomloom/select-execution", **params, rule_id=rule["id"])
        assert check["quality"]["checked"] == check["quality"]["runs"] == 1
        assert store.list_tasks()[0]["status"] == "done"
        binding = repo.get("skills", repo.key(SKILL))
        repo.save("skills", binding)
        assert auto.watched_channel_ids() == []
        assert collector.poll_chatzone(cfg)["channels"] == 0


def test_rule_rechecked_before_install_and_driver_before_delivery(incoming, monkeypatch):
    api, http, fixture, root, send = incoming
    with loom_runtime.local_host():
        rule, params = attach(api, http, fixture)
    grant, install = prepare(root, rule)
    data = json.loads((root / "rule.json").read_bytes())
    data["grant"]["scope"]["inbox"]["mapping"]["templates"]["page_url"] = "https://other.invalid/{id}"
    path = root / "other.json"
    path.write_text(json.dumps(data))
    path.chmod(0o600)
    assert grants.main(["install", str(path), "--sha256", hashlib.sha256(path.read_bytes()).hexdigest()]) == 1
    assert grants.main(install) == 0
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_BROWSER_DRIVER")
    with loom_runtime.local_host():
        assert post(api, "atomloom/select-execution", **params, rule_id=rule["id"])["mode"] == "wait_owner"
        send("n")
        assert auto.process_one()
    assert not http.calls and not store.list_tasks() and not repo.items("runs")
