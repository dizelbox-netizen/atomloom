"""Trace the real private JS in a VM. Inject pages, responses and a clock, never Safari or the network."""
from contextlib import contextmanager
import json
from pathlib import Path
import shutil
import subprocess
from urllib.parse import quote

import pytest

from server import approval_skill, inbox_automation as auto, inbox_safari as safari
from server.loom_client import LoomError


_POST = "p" * 26
_PROJECT = "example/team/service"
_URL = f"https://gitlab.ozon.ru/{_PROJECT}/-/merge_requests/42"
_SHA = "a" * 40

# The VM receives only this offline fetch, one synthetic button and a timer
# that records delays without sleeping. Every fetch and query goes into the trace.
_VM = r"""
const vm = require("node:vm");
const {webcrypto} = require("node:crypto");
const {source, a, mode, sha, reacted, raw} = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const location = new URL(a.url);
const calls = [], waits = [], bodies = [];
const window = {gon: {current_username: a.owner}};
let clicked = false, polls = 0;
const button = {
  textContent: "Approve", closest: () => null, matches: () => false, getClientRects: () => [1],
  click() {
    calls.push(["CLICK", this.textContent]);
    if (mode === "click_failed") throw Error("private failure");
    clicked = true;
  }
};
const document = {querySelectorAll(selector) {
  calls.push(["DOM", selector]);
  return mode === "missing" ? [] : mode === "ambiguous" ? [button, button] : [button];
}};
async function fetch(path, options) {
  calls.push([options.method || "GET", new URL(path, location.origin).href]);
  if (options.credentials !== "same-origin" || options.redirect !== "error" || options.cache !== "no-store")
    throw Error("unexpected transport");
  if (mode === "unavailable") return {ok:false, status:403};
  if (mode === "no_response" || (mode === "lost_after_click" && clicked)) throw Error("private failure");
  let value;
  if (options.method === "POST") {
    bodies.push(JSON.parse(options.body));
    if (mode === "lost") throw Error("reply lost");
    value = {};
  } else if (path === "/api/v4/users/me") value = {id: a.owner};
  else if (path.endsWith("/reactions")) value = reacted ?
    [{post_id:a.post, user_id:a.owner, emoji_name:"approved"}] : [];
  else if (path.startsWith("/api/v4/posts/"))
    value = {id:a.post, channel_id:a.channel, user_id:a.sender, message:raw};
  else if (path === "/api/v4/user") value = {id:17, username:a.owner};
  else if (path.endsWith("/approvals")) {
    const approved = mode === "existing" || a.action === "read_mr" ||
      (clicked && ++polls >= (mode === "timeout" ? 9 : mode === "late" ? 8 : 1));
    value = {approved_by: approved ? [{user:{id:17}}] : []};
  } else value = {web_url:a.url, iid:42, sha, state:"opened", draft:false};
  return {ok:true, status:options.method === "POST" ? 201 : 200, json:async () => value};
}
Object.defineProperty(window, a.slot, {set(answer) {
  if (answer.status !== "waiting") process.stdout.write(JSON.stringify({answer,calls,waits,bodies}));
}});
vm.runInNewContext("(" + source + ")(a)", {
  window,a,fetch,location,document,AbortSignal,TextEncoder,crypto:webcrypto,
  getComputedStyle:() => ({visibility:"visible"}),
  setTimeout(fn, ms) { waits.push(ms); queueMicrotask(fn); },
}, {timeout:1000});
"""


def _calls(action):
    # Independent expectations for the VM, never supplied to the editor.
    post = f"https://chatzone.o3t.ru/api/v4/posts/{_POST}"
    mr = f"https://gitlab.ozon.ru/api/v4/projects/{quote(_PROJECT, safe='')}/merge_requests/42"
    chat = [("GET", path) for path in ("https://chatzone.o3t.ru/api/v4/users/me", post, post + "/reactions")]
    git = [("GET", path) for path in ("https://gitlab.ozon.ru/api/v4/user", mr, mr + "/approvals", mr)]
    selector = next(s["with"]["selector"]["value"] for s in approval_skill.template_v3()["document"]["steps"]
                    if s["id"] == "find_approve")
    button = ("DOM", selector)
    return {
        "open_mr": [("OPEN", _URL)],
        "find_approve": [*git, button],
        "click_approve": [*git, button, git[1], button, ("CLICK", "Approve"), git[2], git[1]],
        "read_mr": git,
        "inspect_post": [("OPEN", "https://chatzone.o3t.ru/ozon/pl/" + _POST), *chat],
        "list_reactions": chat,
        "verify_reaction": chat,
        "react_approved": [*chat, ("POST", "https://chatzone.o3t.ru/api/v4/reactions")],
        "resolve_inbox": [("ARCHIVE", "item7")],
    }[action]


def _observed(calls, *, dom="ok", post="201"):
    """Redact the independent VM observations, without reading the JS trace."""
    expected = []
    for method, target in calls:
        if method == "DOM":
            target = "Approve"
        if method in ("GET", "POST"):
            target = target.removeprefix("https://gitlab.ozon.ru").removeprefix("https://chatzone.o3t.ru")
        target = target.replace(_POST, "{post_id}").replace(_PROJECT, "{project}")
        target = target.replace(quote(_PROJECT, safe=""), "{encoded_project}").replace("/42", "/{iid}")
        status = {"DOM": dom, "GET": "200", "POST": post}.get(method, "ok")
        expected.append(dict(method=method, target=target, status=status))
    return expected


@pytest.fixture
def offline():
    node = shutil.which("node")
    if not node:
        pytest.skip("Node.js is needed to run the shipped browser script offline")
    trace = dict(mode="normal", calls=[], waits=[], bodies=[], reacted=False)
    raw = "Проверьте " + _URL
    owner = dict(user_id="owner", username="reviewer")
    event = dict(id=_POST, data=dict(channel_type="private", sender="author", channel_id="channel",
                                    **approval_skill.review(raw)))

    @contextmanager
    def page(url):
        trace["calls"].append(("OPEN", url))

        def execute(action, **fields):
            args = dict(source=safari.SCRIPT.read_text(encoding="utf-8"), raw=raw, sha=_SHA,
                        mode=trace["mode"], reacted=trace["reacted"],
                        a=dict(fields, action=action, url=url, slot="result", trace=True))
            proc = subprocess.run([node, "-e", _VM], input=json.dumps(args), text=True, capture_output=True,
                                  timeout=8, check=True, env={"PATH": "/usr/bin:/bin"})
            result = json.loads(proc.stdout)
            trace["calls"].extend(map(tuple, result["calls"]))
            trace["waits"].extend(result["waits"])
            trace["bodies"].extend(result["bodies"])
            if result["bodies"]:
                trace["reacted"] = True
            return result["answer"]
        yield execute

    query = next(s["with"] for s in approval_skill.template_v3()["document"]["steps"] if s["id"] == "find_approve")
    with safari.ApprovalBrowser(event, owner, raw, open_window=page) as browser:
        yield browser, trace, {k: query[k]["value"] for k in ("selector", "labels")}


@pytest.mark.parametrize("mode", ["normal", "existing", "missing", "ambiguous"])
def test_open_and_find_button_in_real_script(offline, mode):
    browser, trace, query = offline
    trace["mode"] = mode
    assert browser.open_mr() == "opened"
    assert trace["calls"] == _calls("open_mr")
    trace["calls"].clear()
    calls = _calls("find_approve")
    if mode in ("missing", "ambiguous"):
        with pytest.raises(LoomError, match="no_button"):
            browser.find_approve(**query)
        retries = 5 if mode == "missing" else 0
        assert trace["calls"] == calls[:3] + calls[4:] * (1 + retries)
        assert trace["waits"] == [450] * retries
    else:
        assert browser.find_approve(**query) == ("existing" if mode == "existing" else "ready")
        assert browser.sha == _SHA
        assert trace["calls"] == (calls[:4] if mode == "existing" else calls[:3] + calls[4:])
    assert browser.trace == _observed(_calls("open_mr") + trace["calls"], dom="ok" if mode == "normal" else mode)
    if mode == "existing":
        assert browser.click_approve() == "existing"
        assert browser.trace[-1] == dict(method="SKIP", target="Approve", status="existing")


@pytest.mark.parametrize("mode", ["normal", "existing", "late", "timeout"])
def test_click_and_independent_read_in_real_script(offline, mode):
    browser, trace, query = offline
    browser.open_mr()
    assert browser.find_approve(**query) == "ready"
    begin = len(browser.trace)
    trace.update(mode=mode, calls=[])
    calls = _calls("click_approve")
    if mode == "timeout":
        with pytest.raises(LoomError, match="unknown_outcome"):
            browser.click_approve()
    else:
        assert browser.click_approve() == ("existing" if mode == "existing" else "approved")
    if mode == "existing":
        assert trace["calls"] == calls[:4] and not trace["waits"]
        assert browser.trace[begin:] == _observed(trace["calls"]) + [
            dict(method="SKIP", target="Approve", status="existing")]
        return
    polls = 1 if mode == "normal" else 8
    assert trace["waits"] == [450] * polls
    assert trace["calls"] == calls[:3] + calls[4:8] + [calls[8]] * polls + ([] if mode == "timeout" else calls[9:])
    assert browser.trace[begin:] == _observed(trace["calls"])
    if mode != "timeout":
        trace["calls"].clear()
        begin = len(browser.trace)
        assert browser.read_mr() == dict(state="opened", draft=False, sha=_SHA, viewer="17", approvers=["17"])
        assert trace["calls"] == _calls("read_mr")
        assert browser.trace[begin:] == _observed(trace["calls"])


@pytest.mark.parametrize("mode", ["normal", "existing", "lost"])
def test_reaction_and_independent_verification_in_real_script(offline, mode):
    browser, trace, _ = offline
    assert browser.inspect_post() == "verified"
    assert trace["calls"] == _calls("inspect_post")
    assert browser.trace == _observed(trace["calls"])
    trace["calls"].clear()
    assert browser.list_reactions() == [] and trace["calls"] == _calls("list_reactions")
    trace.update(calls=[], mode=mode, reacted=mode == "existing")
    begin = len(browser.trace)
    browser.submit_reaction()
    reaction = dict(post_id=_POST, user_id="owner", emoji_name="approved")
    assert trace["bodies"] == ([] if mode == "existing" else [reaction])
    calls = _calls("react_approved")
    assert trace["calls"] == (calls[:-1] if mode == "existing" else calls)
    expected = _observed(trace["calls"], post="no_response" if mode == "lost" else "201")
    if mode == "existing":
        expected.append(dict(method="SKIP", target="/api/v4/reactions", status="existing"))
    assert browser.trace[begin:] == expected
    trace["calls"].clear()
    begin = len(browser.trace)
    assert browser.list_reactions() == [reaction]
    assert trace["calls"] == _calls("verify_reaction")
    assert browser.trace[begin:] == _observed(trace["calls"])


@pytest.mark.parametrize("mode, status", [("unavailable", "403"), ("no_response", "no_response")])
def test_failed_first_request_has_no_followup(offline, mode, status):
    browser, trace, query = offline
    trace["mode"] = mode
    browser.open_mr()
    with pytest.raises(LoomError, match="unknown_outcome"):
        browser.find_approve(**query)
    assert trace["calls"] == _calls("open_mr") + _calls("find_approve")[:1]
    assert browser.trace == _observed(_calls("open_mr")) + [
        dict(method="GET", target="/api/v4/user", status=status)]


@pytest.mark.parametrize("mode", ["click_failed", "lost_after_click"])
def test_failed_or_unconfirmed_click_is_never_repeated(offline, mode):
    browser, trace, query = offline
    browser.open_mr()
    browser.find_approve(**query)
    trace["mode"] = mode
    with pytest.raises(LoomError, match="unknown_outcome"):
        browser.click_approve()
    expected = _observed(trace["calls"])
    assert sum(c["method"] == "CLICK" for c in expected) == 1
    if mode == "click_failed":
        assert expected[-1]["method"] == "CLICK"
        expected[-1]["status"] = "failed"
    else:
        assert expected[-2]["method"] == "CLICK" and expected[-1]["target"].endswith("/approvals")
        expected[-1]["status"] = "no_response"
    assert browser.trace == expected


def test_trace_validates_page_events_before_streaming_and_bounds_memory(offline):
    browser, _, query = offline
    sent = []

    def observe(entry):
        sent.append(dict(entry))
        entry["target"] = "edited"

    browser.on_trace = observe
    bad = [None, ["mr"], ["mr", "200", "raw"], {"url": _URL}, [_URL, "200"], ["git_user", "private"],
           [["mr"], "200"], ["mr", {}], ["mr", "600"], ["mr", "10٠"], ["mr", "099"], ["mr", "ok"],
           ["click", "ok"], ["add_reaction", "200"], ["dom", "200"], ["skip_click", "existing"]]

    @contextmanager
    def fake(_):
        yield lambda *args, **kwargs: dict(status="ready", sha=_SHA, trace=bad + [["git_user", "200"]])

    browser.open_window = fake
    browser.open_mr()
    assert browser.find_approve(**query) == "ready"
    assert browser.trace == sent == _observed(_calls("open_mr") + _calls("find_approve")[:1])
    for _ in range(100):
        assert browser.find_approve(**query) == "ready"
    assert len(browser.trace) == len(sent) == 64
    assert all(event == sent[1] for event in browser.trace[1:])


def test_window_failure_lost_result_and_legacy_response(offline):
    browser, _, query = offline

    @contextmanager
    def fake(_):
        if not browser.trace:
            raise LoomError("safari_unavailable")

        def page(action, **fields):
            if action == "approve":
                raise LoomError("unknown_outcome")
            return dict(status="ready", sha=_SHA)
        yield page

    browser.open_window = fake
    with pytest.raises(LoomError, match="safari_unavailable"):
        browser.open_mr()
    browser.open_mr()
    assert browser.find_approve(**query) == "ready"
    with pytest.raises(LoomError, match="unknown_outcome"):
        browser.click_approve()
    assert browser.trace == [dict(method="OPEN", target=safari.MR_LINK, status="failed"),
                             dict(method="OPEN", target=safari.MR_LINK, status="ok"),
                             dict(method="RESULT", target="Safari", status="no_response")]


def test_disappearing_safari_slot_cannot_confirm_a_click_or_trigger_a_retry(offline, monkeypatch):
    browser, _, query = offline
    actions, polls = [], []

    def tab(action, key, arg):
        if action != "js":
            return "NAV ok"
        js = Path(arg).read_text()
        if js.startswith("JSON.stringify("):
            polls.append(js)
            if actions[-1] == "inspect_mr":
                return json.dumps(dict(status="ready", sha=_SHA, trace=[["dom", "ok"]]))
            return "null"  # Safari navigated away and the slot no longer exists.
        args = json.loads(js.rsplit(")(", 1)[1][:-1])
        assert args["trace"] is True
        actions.append(args["action"])
        return "waiting"

    monkeypatch.setattr(safari, "_tab", tab)
    browser.open_window = safari.window
    browser.open_mr()
    assert browser.find_approve(**query) == "ready"
    with pytest.raises(LoomError, match="unknown_outcome"):
        browser.click_approve()
    assert actions == ["inspect_mr", "approve"] and len(polls) == 2
    assert browser.trace == [dict(method="OPEN", target=safari.MR_LINK, status="ok"),
                             dict(method="DOM", target="Approve", status="ok"),
                             dict(method="RESULT", target="Safari", status="no_response")]


def test_local_archive_uses_the_requested_item_and_checks_its_status(monkeypatch):
    calls = []
    status = {"processing_status": "new"}

    def archive(item):
        calls.append(("ARCHIVE", item))
        return {"item": status}

    monkeypatch.setattr(auto.inbox, "archive", archive)
    monkeypatch.setattr(auto.inbox, "notify_source_change", lambda *_: None)
    monkeypatch.setattr(auto.repo, "save", lambda *_: None)
    monkeypatch.setattr(auto, "approval_summary", lambda *_: "ok")
    run = dict(evidence=dict(approval="approved", reaction=True), history=[])
    job = dict(item_id="item7")
    with pytest.raises(LoomError, match="missing_confirmation"):
        auto._resolve(job, run, lambda *_: None)
    assert not run["evidence"].get("resolved")
    calls.clear()
    status.update(processing_status="archived")
    assert auto._resolve(job, run, lambda *_: None) == "resolved"
    assert run["evidence"]["resolved"] and calls == _calls("resolve_inbox")
