"""Private Safari adapter. Never run browser code supplied by an event or formula."""
from __future__ import annotations

from contextlib import contextmanager, ExitStack
import hashlib
import json
from pathlib import Path
import re
import secrets
import subprocess
import tempfile
import time

from server import config
from server.loom_client import LoomError

SCRIPT = Path(__file__).with_name("skills") / "oms-mr-approve" / "browser.js"
ROOT = Path(__file__).resolve().parents[1]
RESULTS = {"ready", "approved", "reacted", "no_button", "wrong_account", "snapshot", "submitted",
           "page_changed", "not_open", "unknown_outcome", "reaction_failed",
           "review_changed", "unavailable", "waiting", "message_changed"}

# The page can return only short operation codes. Build labels from trusted
# templates here, never from browser URLs, selectors, messages or exceptions.
CHAT_LINK = "https://chatzone.o3t.ru/ozon/pl/{post_id}"
MR_LINK = "https://gitlab.ozon.ru/{project}/-/merge_requests/{iid}"
POST_PATH = "/api/v4/posts/{post_id}"
MR_PATH = "/api/v4/projects/{encoded_project}/merge_requests/{iid}"
_TRACE_LIMIT = 64
_TRACE_OPS = {
    "chat_user": ("GET", "/api/v4/users/me"),
    "post": ("GET", POST_PATH),
    "reactions": ("GET", POST_PATH + "/reactions"),
    "add_reaction": ("POST", "/api/v4/reactions"),
    "git_user": ("GET", "/api/v4/user"),
    "mr": ("GET", MR_PATH),
    "approvals": ("GET", MR_PATH + "/approvals"),
    "dom": ("DOM", "Approve"),
    "click": ("CLICK", "Approve"),
    "skip_click": ("SKIP", "Approve"),
    "skip_reaction": ("SKIP", "/api/v4/reactions"),
}
_CHAT_OPS = {"chat_user", "post", "reactions"}
_GIT_OPS = {"git_user", "mr", "approvals"}
_ACTION_OPS = {
    "inspect_post": _CHAT_OPS, "list_reactions": _CHAT_OPS,
    "react": _CHAT_OPS | {"add_reaction", "skip_reaction"},
    "submit_reaction": _CHAT_OPS | {"add_reaction", "skip_reaction"},
    "read_mr": _GIT_OPS, "verify_approval": _GIT_OPS,
    "inspect_mr": _GIT_OPS | {"dom"},
    "approve": _GIT_OPS | {"dom", "click", "skip_click"},
}
_TRACE_STATUSES = {
    "GET": {"no_response", "invalid_response"}, "POST": {"no_response", "invalid_response"},
    "DOM": {"ok", "missing", "ambiguous", "failed"}, "CLICK": {"ok", "failed"},
    "SKIP": {"existing"},
}


def _tab(action, key, value):
    try:
        out = subprocess.run(["bash", "scripts/safari-tab.sh", action, key, value, key],
                             cwd=ROOT, stdin=subprocess.DEVNULL, capture_output=True,
                             timeout=35, check=True, text=True)
        return out.stdout.strip()
    except (OSError, subprocess.SubprocessError) as exc:
        raise LoomError("safari_unavailable") from exc


@contextmanager
def window(url):
    key = "inbox-" + secrets.token_hex(16)
    def js(code):
        with tempfile.NamedTemporaryFile(mode="w", suffix=".js", encoding="utf-8") as script:
            script.write(code)
            script.flush()
            return _tab("js", key, script.name)
    try:
        if not _tab("nav", key, url).startswith("NAV "):
            raise LoomError("safari_unavailable")
        def call(action, **fields):
            # Apple Events cannot await a Promise. Start exactly once, then
            # read the result from this window without replaying the action.
            slot = "__inbox" + secrets.token_hex(16)
            args = json.dumps(dict(fields, url=url, action=action, slot=slot, trace=True), ensure_ascii=True)
            script = SCRIPT.read_text()
            if js("(" + script + ")(" + args + ")") != "waiting":
                raise LoomError("unknown_outcome")
            # The JS action has a 30 s total budget, including up to eight
            # approval checks. Only poll its slot; never submit the action again.
            deadline = time.monotonic() + 35
            while time.monotonic() < deadline:
                value = js(f'JSON.stringify(window["{slot}"] || null)')
                try:
                    data = json.loads(value)
                except ValueError as exc:
                    raise LoomError("unknown_outcome") from exc
                if (not isinstance(data, dict) or not isinstance(data.get("status"), str)
                        or data["status"] not in RESULTS):
                    raise LoomError("unknown_outcome")
                if data["status"] != "waiting":
                    return data
                time.sleep(.25)
            raise LoomError("unknown_outcome")
        yield call
    finally:
        _tab("close", key, "")


def perform(event, owner, raw, guard):
    if config.EVAL_REPLAY:
        raise LoomError("replay_denied")
    _walk(event, owner, raw, guard, window)


def simulate(event, owner, raw):
    """Run the same decision sequence with in-memory pages and no effect callbacks."""
    cases = {}
    for case, mr in (("available", "ready"), ("existing", "approved"), ("missing", "no_button")):
        steps = []
        replies = dict(inspect_post="reacted" if case == "existing" else "ready",
                       inspect_mr=mr, approve="approved", react="reacted")

        @contextmanager
        def page(_url):
            def answer(action, **_fields):
                return {"status": replies[action], "sha": "a" * 40}
            yield answer

        def record(step, **_evidence):
            steps.append(step)

        try:
            _walk(event, owner, raw, record, page)
        except LoomError as exc:
            cases[case] = dict(steps=steps, reason=exc.code)
        else:
            cases[case] = dict(steps=steps)
    return cases


class ApprovalBrowser(ExitStack):
    """Two private windows scoped to one trusted delivery, never to a formula author."""

    def __init__(self, event, owner, raw, *, open_window=None):
        super().__init__()
        if open_window is None and config.EVAL_REPLAY:
            raise LoomError("replay_denied")
        self.open_window = open_window or window
        self.trace: list[dict[str, str]] = []
        self.on_trace = None
        from server.approval_skill import review
        data, post_id = event["data"], event["id"]
        if not re.fullmatch("[a-z0-9]{26}", post_id):
            raise LoomError("invalid_input")
        target = review(raw, data["channel_type"] == "direct")
        if not target or any(target[k] != data[k] for k in target):
            raise LoomError("message_changed")
        self.post = dict(owner=owner["user_id"], sender=data["sender"], channel=data["channel_id"],
                         post=post_id, digest=hashlib.sha256(raw.encode()).hexdigest())
        self.url = target["url"]
        self.args = dict(owner=owner["username"], project=target["repository"], iid=target["iid"])
        self.chat = None

    def _record(self, method, target, status):
        if len(self.trace) >= _TRACE_LIMIT:
            return
        entry = dict(method=method, target=target, status=status)
        self.trace.append(entry)
        if self.on_trace is not None:
            self.on_trace(dict(entry))

    def _page_trace(self, action, rows):
        if not isinstance(rows, list):
            return
        allowed = _ACTION_OPS[action]
        for row in rows[:_TRACE_LIMIT]:
            if not isinstance(row, list) or len(row) != 2 or not all(isinstance(v, str) for v in row):
                continue
            op, status = row
            if len(op) > 20 or op not in allowed or len(status) > 20:
                continue
            method, target = _TRACE_OPS[op]
            if status in _TRACE_STATUSES[method] or (
                    method in ("GET", "POST") and re.fullmatch("[1-5][0-9]{2}", status)):
                self._record(method, target, status)

    def _open(self, stack, url, template):
        try:
            page = stack.enter_context(self.open_window(url))
        except Exception:
            self._record("OPEN", template, "failed")
            raise
        self._record("OPEN", template, "ok")

        def call(action, **fields):
            try:
                result = page(action, **fields)
            except LoomError:
                # A lost Apple Event reveals nothing about which JS calls ran.
                self._record("RESULT", "Safari", "no_response")
                raise
            if not isinstance(result, dict) or not isinstance(result.get("status"), str):
                self._record("RESULT", "Safari", "invalid_response")
                raise LoomError("unknown_outcome")
            self._page_trace(action, result.get("trace"))
            return result
        return call

    def inspect_post(self):
        if self.chat is None:
            url = "https://chatzone.o3t.ru/ozon/pl/" + self.post["post"]
            self.chat = self._open(self, url, CHAT_LINK)
        check = self.chat("inspect_post", **self.post)
        if check["status"] not in ("ready", "reacted"):
            raise LoomError(check["status"])
        return "verified"

    def open_mr(self):
        self.mr = self.enter_context(ExitStack())
        self.git = self._open(self.mr, self.url, MR_LINK)
        return "opened"

    def find_approve(self, *, selector=None, labels=None):
        if selector is not None:
            # Only the server's pinned recipe can supply the selector. Never
            # evaluate JavaScript, URLs or selectors from a user draft or post.
            from server.approval_skill import template_v3
            query = next(s["with"] for s in template_v3()["document"]["steps"] if s["id"] == "find_approve")
            if selector != query["selector"]["value"] or labels != query["labels"]["value"]:
                raise LoomError("policy_denied")
            self.args.update(selector=selector, labels=labels)
        check = self.git("inspect_mr", **self.args)
        if check["status"] not in ("ready", "approved"):
            raise LoomError(check["status"])
        self.sha = check.get("sha", "")
        if not isinstance(self.sha, str) or not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", self.sha):
            raise LoomError("review_changed")
        self.existing = check["status"] == "approved"
        return "existing" if self.existing else "ready"

    def _approved(self, operation):
        check = self.git(operation, **self.args, sha=self.sha)
        if check["status"] != "approved":
            raise LoomError(check["status"])
        if check.get("sha") != self.sha:
            raise LoomError("review_changed")
        return check

    def click_approve(self):
        if self.existing:
            self._record("SKIP", "Approve", "existing")
            return "existing"
        return "existing" if self._approved("approve").get("existing") else "approved"

    def confirm_approval(self):
        self._approved("verify_approval")
        self.mr.close()
        return "confirmed"

    def read_mr(self):
        check = self.git("read_mr", **self.args)
        if check["status"] != "snapshot":
            raise LoomError(check["status"])
        row = check.get("snapshot")
        if (not isinstance(row, dict) or set(row) != {"state", "draft", "sha", "viewer", "approvers"}
                or not all(isinstance(row[k], str) and row[k] for k in ("viewer", "sha", "state"))
                or type(row["draft"]) is not bool or not isinstance(row["approvers"], list)
                or not all(isinstance(v, str) and v for v in row["approvers"])):
            raise LoomError("invalid_response")
        self.mr.close()
        return row

    def react_approved(self):
        result = self.chat("react", **self.post)
        if result["status"] != "reacted":
            raise LoomError(result["status"])
        return "reacted"

    def list_reactions(self):
        check = self.chat("list_reactions", **self.post)
        if check["status"] != "snapshot":
            raise LoomError(check["status"])
        rows = check.get("snapshot")
        if (not isinstance(rows, list) or len(rows) > 512 or
                not all(isinstance(r, dict) and set(r) == {"post_id", "user_id", "emoji_name"}
                        and r["post_id"] == self.post["post"] and r["user_id"] == self.post["owner"]
                        and isinstance(r["emoji_name"], str) and 0 < len(r["emoji_name"]) <= 128
                        for r in rows)):
            raise LoomError("invalid_response")
        return rows

    def submit_reaction(self):
        check = self.chat("submit_reaction", **self.post)
        if check["status"] not in ("submitted", "reacted"):
            raise LoomError(check["status"])


def _walk(event, owner, raw, guard, open_window):
    """Compatibility for the pinned v1 plan and its read-only preview."""
    with ApprovalBrowser(event, owner, raw, open_window=open_window) as browser:
        browser.inspect_post()
        browser.open_mr()
        if browser.find_approve() == "ready":
            guard("safari.approve", intent_sha=browser.sha)
        approval = browser.click_approve()
        guard("safari.confirmed", sha=browser.sha, approval=approval)
        browser.mr.close()
        guard("chatzone.approved")
        browser.react_approved()
        guard("chatzone.confirmed", reaction=True)
