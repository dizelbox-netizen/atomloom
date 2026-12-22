"""Exercise the editor's exact MR example in stock AtomLoom with a loopback-only fixture.

python3.14 -IB scripts/check-browser-review.py /absolute/path/to/atomloom [workspace.json]
The checkout containing the stock Playwright driver is ATOMLOOM_LIB.
"""
from contextlib import ExitStack
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import threading

APP = Path(__file__).resolve().parents[1]
SAMPLE = APP / "server/browser_examples/review-merge-request.json"
PAGE = "/team/project/-/merge_requests/42"
ACCOUNT = "/api/v4/user"
MR = "/api/v4/projects/123/merge_requests/42"
APPROVALS = MR + "/approvals"
SUBMIT = MR + "/approve"
SHA = "a" * 40
BODY = json.dumps({"sha": SHA}).encode()
HTML = b"""<!doctype html><button data-testid="approve-button" %s>Approve</button>
<output>Pending</output><script>
document.querySelector("button").onclick = async () => {
  const status = document.querySelector("output");
  status.textContent = "Clicked";
  status.dataset.code = await window.submitFixture();
};
</script>"""


def driver(port, path):
    """Keep Chrome offline. Only the known fixture may submit a fixed local request."""
    if type(port) is not int or not 0 < port < 65536:
        raise ValueError
    module = runpy.run_path(path)
    url = f"http://127.0.0.1:{port}{PAGE}"
    with ExitStack() as stack:
        session = module["Session"](stack)
        sent = False

        def submit(source):
            nonlocal sent
            if (sent or not session.clicked or session.changed or source["page"] != session.page
                    or source["frame"] != session.page.main_frame or session.page.url != url):
                raise ValueError
            sent = True
            conn = HTTPConnection("127.0.0.1", port, timeout=3)
            try:
                conn.request("POST", SUBMIT, BODY, {"Content-Type": "application/json"})
                code = conn.getresponse().status
                if code not in (204, 409):
                    raise ValueError
                return code
            finally:
                conn.close()

        for op in ("open", "button", "click"):
            raw = sys.stdin.buffer.readline(65537)
            if not raw:
                return
            try:
                expected = dict(op=op, url=url)
                if op != "open":
                    expected.update(selector="button[data-testid='approve-button']", text="Approve")
                if (len(raw) > 65536 or not raw.endswith(b"\n")
                        or json.loads(raw, object_pairs_hook=module["unique"]) != expected):
                    raise ValueError
                if op == "click":
                    session.page.expose_binding("submitFixture", submit)
                value = session.command(expected)
                if op == "click":
                    session.page.wait_for_function("() => !!document.querySelector('output').dataset.code")
                    if not sent or not value or session.page.locator("output").inner_text() != "Clicked":
                        raise ValueError
                print(json.dumps({"ok": True, "value": value}), flush=True)
            except Exception:
                print('{"ok":false}', flush=True)
                return


class Fixture(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def reply(self, code, value=None):
        html = isinstance(value, bytes)
        data = b"" if value is None else value if html else json.dumps(value).encode()
        self.send_response(code)
        self.send_header("Content-Type", "text/html" if html else "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        if data:
            self.wfile.write(data)

    def do_GET(self):
        server = self.server
        server.calls.append("GET " + self.path)
        if self.path == PAGE:
            return self.reply(200, HTML % (b"disabled" if server.case == "disabled" else b""))
        if self.path == ACCOUNT:
            return self.reply(200, {"id": 18 if server.case == "other-user" else 17})
        if self.path == MR:
            changed = server.case == "new-revision" and server.sent
            return self.reply(200, dict(project_id=123, iid=42, web_url=server.origin + PAGE,
                                        sha="b"*40 if changed else SHA, state="opened",
                                        draft=server.case == "draft", work_in_progress=False))
        if self.path == APPROVALS:
            if server.case == "lost-response" and server.sent and not server.failed:
                server.failed = True
                return self.reply(503, {"detail": "fixture-only-marker"})
            return self.reply(200, {"approved_by": [{"user": {"id": 17}}] if server.approved else []})
        return self.reply(404)

    def do_POST(self):
        server = self.server
        server.calls.append("POST " + self.path)
        if (self.path != SUBMIT or server.sent or self.headers.get("Content-Type") != "application/json"
                or self.headers.get("Content-Length") != str(len(BODY)) or self.rfile.read(len(BODY)) != BODY):
            return self.reply(400)
        server.sent = True
        if server.case == "conflict":
            return self.reply(409)
        server.approved = True
        return self.reply(204)


def exercise(binary, workspace, root, server, driver_path):
    server.origin = f"http://127.0.0.1:{server.server_port}"
    document = root / "formula.json"
    document.write_text(json.dumps(workspace["document"]))
    inputs = root / "inputs.json"
    wrapper = root / "driver.py"
    wrapper.write_text(f"import runpy\nrunpy.run_path({str(Path(__file__).resolve())!r})"
                       f"['driver']({server.server_port}, {str(driver_path)!r})\n")

    def cli(command, *args, incomplete=False):
        run = subprocess.run([binary, command, str(document), "--input", str(inputs), *args],
                             timeout=60, capture_output=True)
        if incomplete:
            assert run.returncode and not run.stdout and b"fixture-only-marker" not in run.stderr
            error = json.loads(run.stderr)
            assert error["delivery"] == "attempted" and error["recheck"] is False
            return error
        assert run.returncode == 0 and not run.stderr, (run.returncode, run.stderr[:200])
        return json.loads(run.stdout)

    for case in ("accepted", "disabled", "other-user", "already", "draft", "denied",
                 "conflict", "new-revision", "lost-response"):
        server.case, server.approved, server.sent, server.failed, server.calls = case, case == "already", False, False, []
        values = {**workspace["sample"], "allowed": case != "denied"}
        for key, path in (("page_url", PAGE), ("account_url", ACCOUNT), ("mr_url", MR), ("approvals_url", APPROVALS)):
            values[key] = server.origin + path
        inputs.write_text(json.dumps(values))
        plan = cli("browser-plan")
        assert not server.calls
        assert [(a["op"], a["url"]) for a in plan["actions"]] == [
            (op, server.origin + path) for op, path in (
                ("open", PAGE), ("get", ACCOUNT), ("get", APPROVALS), ("button", PAGE),
                ("get", MR), ("click", PAGE), ("get", APPROVALS), ("get", MR))]
        assert len(plan["plan"]["nodes"]) == 79
        args = ["--operation", case, "--store", str(root / "ledger"), "--python", sys.executable,
                "--driver", str(wrapper), "--allow-scope", plan["scope_sha256"]]
        lost = case == "lost-response"
        expected_click = case in ("accepted", "conflict", "new-revision", "lost-response")
        expected_verify = case in ("accepted", "already", "lost-response")
        first = cli("run-browser", *args, incomplete=lost)
        assert first["delivery"] == ("attempted" if expected_click else "skipped"), (case, first)
        if not lost:
            assert first["mode"] == "live" and first["scope_sha256"] == plan["scope_sha256"]
            assert first["steps"] == [node["id"] for node in plan["plan"]["nodes"]]
            assert first["outputs"] == dict(eligible=expected_click, already_approved=case == "already",
                                             delivery=first["delivery"], verified=expected_verify)
        start = ["GET " + path for path in (PAGE, ACCOUNT, APPROVALS, MR)]
        end = ["GET " + APPROVALS, "GET " + MR]
        calls = start + (["POST " + SUBMIT] if expected_click else []) + (end[:1] if lost else end)
        assert server.calls == calls and server.sent is expected_click, (case, server.calls)
        again = cli("run-browser", *args)
        assert again["recheck"] is True and again["delivery"] == first["delivery"]
        assert again["outputs"]["verified"] is expected_verify
        assert server.calls == calls + start + end, (case, server.calls)
        print(json.dumps(dict(case=case, delivery=first["delivery"], verified=first.get("outputs", {}).get("verified"),
                              rechecked=again["outputs"]["verified"], posts=server.calls.count("POST " + SUBMIT),
                              calls=server.calls, plan=plan["plan"]["hash"])), flush=True)


if __name__ == "__main__":
    if len(sys.argv) not in (2, 3) or not __debug__:
        raise SystemExit("Run python3.14 -IB scripts/check-browser-review.py /path/to/atomloom [workspace.json]")
    library = Path(os.environ.get("ATOMLOOM_LIB", Path.home() / "go/src/github.com/dizelbox-netizen/atomloom"))
    path = (library / "examples/browser_driver/driver.py").resolve(strict=True)
    data = json.loads(SAMPLE.read_bytes())
    if len(sys.argv) == 3:
        downloaded = json.loads(Path(sys.argv[2]).read_bytes())
        if downloaded != data:
            raise SystemExit("The workspace must match the bundled synthetic example.")
        data = downloaded
    with tempfile.TemporaryDirectory(prefix="review-fixture-") as folder, ThreadingHTTPServer(("127.0.0.1", 0), Fixture) as http:
        thread = threading.Thread(target=http.serve_forever)
        thread.start()
        try:
            exercise(str(Path(sys.argv[1]).resolve()), data, Path(folder), http, path)
        finally:
            http.shutdown()
            thread.join()
