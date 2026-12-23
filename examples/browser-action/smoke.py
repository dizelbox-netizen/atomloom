"""Check CLI, real Chrome, a fresh process, and the original guarded operation."""
import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import threading

ROOT = Path(__file__).resolve().parent
DRIVER = ROOT.parent / "browser_driver" / "driver.py"


class Page(BaseHTTPRequestHandler):
    gets = 0

    def do_GET(self):
        assert self.path == "/item"
        Page.gets += 1
        body = b"""<!doctype html><button id="finish">Finish</button><output id="state">Pending</output>
        <script>
          let count = 0;
          document.querySelector('#finish').onclick = () => {
            count++;
            setTimeout(() => document.querySelector('#state').textContent = 'Done ' + count, 75);
          };
        </script>"""
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


def run(binary, tmp, port):
    inputs = tmp / "input.json"
    address = f"http://127.0.0.1:{port}/item"
    inputs.write_text(json.dumps(dict(url=address, label="Finish", expected="Done 1")))
    base = [str(ROOT / "formula.json"), "--input", str(inputs)]

    def cli(command, *args, denied=False):
        p = subprocess.run([binary, command, *base, *args], capture_output=True, timeout=60)
        if denied:
            assert p.returncode and not p.stdout, p
            return
        assert p.returncode == 0 and not p.stderr, (p.stdout, p.stderr)
        return json.loads(p.stdout)

    plan = cli("browser-plan")
    result = cli("run-browser", "--replay", str(ROOT / "replay.json"))
    assert result["mode"] == "replay" and result["delivery"] == "simulated" and Page.gets == 0
    assert [a["op"] for a in plan["actions"]] == ["open", "button", "click", "matches"]
    assert result["scope_sha256"] == plan["scope_sha256"]
    live = ["--operation", "finish-1", "--store", str(tmp / "store"),
            "--python", sys.executable, "--driver", str(DRIVER), "--allow-scope"]
    cli("run-browser", *live, "0" * 64, denied=True)
    assert not (tmp / "store").exists() and Page.gets == 0
    for attempt, verified in enumerate([True, False], 1):
        result = cli("run-browser", *live, plan["scope_sha256"])
        print(json.dumps(dict(attempt=attempt, requests=Page.gets, **result), sort_keys=True), flush=True)
        assert result["mode"] == "live" and result["delivery"] == "attempted"
        assert result["outputs"]["verified"] is verified and Page.gets == attempt
        assert result.get("recheck", False) is (attempt == 2)
    # Reusing the operation with a newly reviewed input is still forbidden.
    inputs.write_text(json.dumps(dict(url=address, label="Other", expected="Done 1")))
    cli("run-browser", *live, cli("browser-plan")["scope_sha256"], denied=True)
    assert Page.gets == 2


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("atomloom", type=Path)
    parser.add_argument("--isolated-runner", action="store_true",
                        help="Confirm an owned egress-isolated runner; this flag does not establish isolation.")
    args = parser.parse_args()
    if not __debug__:
        parser.error("Do not disable the smoke checks with -O.")
    if not args.isolated_runner:
        parser.error("Use an independently verified owned runner with network and process isolation.")
    if not args.atomloom.is_absolute() or not args.atomloom.is_file():
        parser.error("Provide the absolute path to a trusted AtomLoom executable.")
    with tempfile.TemporaryDirectory() as folder, ThreadingHTTPServer(("127.0.0.1", 0), Page) as http:
        thread = threading.Thread(target=http.serve_forever, daemon=True)
        thread.start()
        try:
            run(str(args.atomloom.resolve()), Path(folder), http.server_port)
        finally:
            http.shutdown()
            thread.join(timeout=2)
            if thread.is_alive():
                raise RuntimeError("Fixture listener did not stop.")


if __name__ == "__main__":
    main()
