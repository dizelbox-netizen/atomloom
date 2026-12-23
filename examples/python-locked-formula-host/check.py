"""Offline integration for two authored methods; never expose this host externally."""
import hashlib
import http.client
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
import sys
import tempfile
from http.server import BaseHTTPRequestHandler, HTTPServer

CSV = "/api/v1/csv_review"
INV = "/api/v1/inventory"
METHODS = (
    (CSV, "reconcile-three-csv", "review", "4a69388c1f26e658151a37fb9e1a2f340f6df8b64c84c98122ccf9a9b126c99a"),
    (INV, "full-inventory-reconcile", "comparison", "0ad6be2001292c4cb2aaee6c74103eba62650a0ae709de2219f6dede86d47268"),
)
PLANS = {path: plan for path, _, _, plan in METHODS}


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def unique(items):
    data = dict(items)
    if len(data) != len(items):
        raise ValueError("duplicate JSON key")
    return data


def serve(target, pins):
    root = Path.cwd()
    if any(digest(root / name) != pin for name, pin in pins.items()):
        raise SystemExit(8)
    sys.path.insert(0, str(target))
    import atomloom
    assert Path(atomloom.__file__).resolve().is_relative_to(target)
    native = root / "atomloom"
    calls = []

    def audit(event, args):
        if event == "subprocess.Popen":
            if args[0] != str(native):
                raise RuntimeError("unexpected executable")
            calls.append(args[1][1])

    sys.addaudithook(audit)
    engine = atomloom.Engine(native, timeout=8)
    app, lock = root / "app.json", root / "lock.json"
    routes = engine.app_contract(app, lock=lock)["routes"]
    assert {r["path"]: r["plan_hash"] for r in routes} == PLANS
    assert len(routes) == 2 and all(r["method"] == "POST" for r in routes)
    assert calls == ["app-contract"]

    class Handler(BaseHTTPRequestHandler):
        def setup(self):
            super().setup()
            self.connection.settimeout(2)

        def log_message(self, *_):
            pass

        def reply(self, status, value=None):
            body = json.dumps([value, calls.count("app-check-request"), calls.count("app-invoke")],
                              ensure_ascii=False).encode()
            self.send_response(status)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            if self.path not in PLANS:
                return self.reply(404)
            try:
                sizes = self.headers.get_all("Content-Length") or []
                if (len(sizes) != 1 or len(sizes[0]) > 5 or not sizes[0].isascii()
                        or not sizes[0].isdecimal() or self.headers.get("Transfer-Encoding")
                        or self.headers.get_content_type() != "application/json"):
                    raise ValueError()
                n = int(sizes[0])
                if not 0 < n <= 16000:
                    raise ValueError()
                raw = self.rfile.read(n)
                if len(raw) != n:
                    raise ValueError()
                x = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
                if not isinstance(x, dict):
                    raise ValueError()
            except (ValueError, TimeoutError, RecursionError):
                return self.reply(400)
            kw = dict(lock=lock, lock_sha256=pins["lock.json"], expect_plan=PLANS[self.path])
            try:
                engine.app_check_request(app, "POST", self.path, x, **kw)
            except atomloom.EngineError as exc:
                return self.reply(400, exc.code)
            try:
                y = engine.app_invoke(app, "POST", self.path, x, **kw)
            except atomloom.EngineError as exc:
                return self.reply(422, exc.code)
            self.reply(200, y)

    with HTTPServer(("127.0.0.1", 0), Handler) as server:
        print(server.server_port, flush=True)
        server.serve_forever()


def check(cli, expected_sha, target, examples):
    if len(expected_sha) != 64 or any(c not in "0123456789abcdef" for c in expected_sha):
        raise SystemExit("expected CLI SHA must be lowercase hex")
    if not cli.is_file() or digest(cli) != expected_sha:
        raise SystemExit("CLI SHA mismatch")
    source = Path(__file__).resolve()
    node = shutil.which("node")
    if node is None:
        raise SystemExit("Node.js is required for the raw JSON wire witness")
    with tempfile.TemporaryDirectory(prefix="atomloom-host-") as folder:
        root = Path(folder)
        host = root / "host"
        host.mkdir()
        shutil.copyfile(cli, host / "atomloom")
        (host / "atomloom").chmod(0o700)
        assert digest(host / "atomloom") == expected_sha
        shutil.copyfile(source, host / "check.py")
        env = dict(HOME=folder, TMPDIR=folder, PATH=os.defpath)

        def call(*args):
            return subprocess.check_output([host / "atomloom", *args], cwd=host, env=env, timeout=12)

        args = []
        for path, example, output, plan in METHODS:
            loom = examples / example / "flow.loom"
            assert json.loads(call("contract-text", loom))["plan_hash"] == plan
            workspace = root / (example + ".json")
            workspace.write_bytes(json.dumps(dict(format="atomloom.studio.workspace", version=1,
                                                  formula=loom.read_bytes().decode("utf-8"), inputs="{}"),
                                             ensure_ascii=False).encode())
            args += ["--method", path.split("/")[-1], workspace, digest(workspace), plan, output]
        app, lock = host / "app.json", host / "lock.json"
        app.write_bytes(call("workspace-app-pair", "reviewed", *args))
        lock.write_bytes(call("app-lock", app))
        assert json.loads(call("verify-app-lock", app, "--lock", lock))["status"] == "unchanged"
        pins = {name: digest(host / name) for name in ("atomloom", "app.json", "lock.json")}

        def child(config):
            return subprocess.Popen([sys.executable, "-IB", host / "check.py", "--serve", target,
                                     json.dumps(config)], cwd=host, env=env, stdout=subprocess.PIPE,
                                    stderr=subprocess.PIPE, text=True)

        def reap(proc):
            if proc.poll() is None:
                proc.terminate()
            try:
                proc.communicate(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate(timeout=5)

        q = child(dict(pins, **{"lock.json": "0" * 64}))
        try:
            out, _ = q.communicate(timeout=8)
            assert q.returncode == 8 and not out
        finally:
            reap(q)
        lo, hi = -2**63, 2**63 - 1

        def row(note, flag):
            return f"sku,quantity,note,active\n0007,{hi},{note},{flag}\n"

        x = dict(columns=["sku", "quantity", "note", "active"], key="sku",
                 schema=dict(sku="string", quantity="int64", note="string", active="bool"),
                 base_csv=row("old", "true"), left_csv=row('"Привет, склад"', "true"),
                 right_csv=row("old", "false"))
        a = dict(warehouse="Склад", sku="0007", quantity=hi)
        b = dict(warehouse="ещё", sku="0007", quantity=0)
        c = dict(depot="Склад", product="0007", on_hand=lo)
        y = dict(expected=[a, b], observations=[c])
        oracle = {"review": {"status": "merged", "rows": [
            dict(sku="0007", quantity=hi, note="Привет, склад", active=False)]}}
        for run in (1, 2):
            q = child(pins)
            try:
                assert select.select([q.stdout], [], [], 10)[0]
                line = q.stdout.readline()
                if not line:
                    raise RuntimeError(q.stderr.read())
                port = int(line)

                def post(path, data, *, raw=False):
                    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=12)
                    try:
                        conn.request("POST", path, json.dumps(data, ensure_ascii=False).encode(),
                                     {"Content-Type": "application/json"})
                        reply = conn.getresponse()
                        body = reply.read()
                        return reply.status, body if raw else json.loads(body)
                    finally:
                        conn.close()

                assert post("/api/v2/inventory", y) == (404, [None, 0, 0])
                assert post("/api/v1/unknown", y) == (404, [None, 0, 0])
                assert post(INV, dict(expected="wrong", observations=[])) == (400, ["invalid_input", 1, 0])
                assert post(INV, {}) == (400, ["invalid_input", 2, 0])
                assert post(CSV, x) == (200, [oracle, 3, 1])
                assert post(INV, y) == (200, [{"comparison": [
                    dict(left=a, right=c), dict(left=b, right=None)]}, 4, 2])
                if run == 1:
                    values = [0, 42, 2**53, 2**53 + 1, hi - 1, hi, lo, lo + 1]
                    near = [dict(warehouse="Склад", sku=f"{i:04d}", quantity=v)
                            for i, v in enumerate(values, 7)]
                    status, wire = post(INV, dict(expected=near, observations=[]), raw=True)
                    assert status == 200
                    assert json.loads(wire) == [{"comparison": [
                        dict(left=r, right=None) for r in near]}, 5, 3]
                    subprocess.run([node, source.with_name("check-js.cjs")], input=wire,
                                   cwd=host, env=env, check=True, timeout=8)
                    assert post(CSV, dict(x, base_csv="bad\n")) == (422, ["invalid_input", 6, 4])
                print(f"restart {run}: both methods exact; pre-execution refusals verified")
            finally:
                reap(q)
        assert {k: digest(host / k) for k in pins} == pins
        print(json.dumps({"verified_artifacts": pins, "plans": PLANS}, sort_keys=True))


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("optimized Python is not supported")
    if len(sys.argv) == 4 and sys.argv[1] == "--serve":
        serve(Path(sys.argv[2]).resolve(strict=True), json.loads(sys.argv[3]))
    elif len(sys.argv) == 5:
        check(Path(sys.argv[1]).resolve(strict=True), sys.argv[2],
              Path(sys.argv[3]).resolve(strict=True), Path(sys.argv[4]).resolve(strict=True))
    else:
        raise SystemExit("usage: check.py CLI EXPECTED_SHA256 INSTALLED_SDK EXAMPLES_DIR")
