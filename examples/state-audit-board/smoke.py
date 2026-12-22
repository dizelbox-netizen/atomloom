"""Exercise the local state-audit board without opening a socket."""
from copy import deepcopy
from hashlib import sha256
from html.parser import HTMLParser
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


def require(condition, message):
    if not condition:
        raise SystemExit(message)


class TableStructure(HTMLParser):
    def __init__(self):
        super().__init__()
        self.tables = 0
        self.captions = 0
        self.column_headers = 0
        self.tags = set()

    def handle_starttag(self, tag, attrs):
        self.tags.add(tag)
        self.tables += tag == "table"
        self.captions += tag == "caption"
        self.column_headers += tag == "th" and dict(attrs).get("scope") == "col"


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: smoke.py BUILT_ATOMLOOM")
    binary = Path(sys.argv[1]).resolve(strict=True)
    fixture = Path(__file__).resolve().parent
    manifest = fixture / "app.json"
    source = fixture.parent / "state-transition-audit" / "flow.loom.json"
    input_file = fixture / "input.json"
    values = json.loads(input_file.read_bytes())
    expected_audit = json.loads((fixture / "expected.json").read_bytes())
    expected_html = (fixture / "expected.html").read_text(encoding="utf-8")
    structure = TableStructure()
    structure.feed(expected_html)
    require((structure.tables, structure.captions, structure.column_headers) == (2, 2, 5),
            "the HTML golden must retain two captioned tables and scoped column headers")
    require("main" in structure.tags and "h1" in structure.tags and
            not ({"manual", "staging", "script", "style"} & structure.tags)
            and "Pause &lt;manual&gt;" in expected_html
            and "Run &#34;A&#34; &amp; verify" in expected_html,
            "synthetic labels must occur as escaped text inside the static report shell")

    with TemporaryDirectory(prefix="atomloom-state-audit-board-") as directory:
        scratch = Path(directory)

        def cli(*args):
            run = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                 capture_output=True, timeout=20)
            require(run.returncode == 0 and not run.stderr,
                    f"{args[0]} failed: {run.stderr.decode('utf-8', 'replace')}")
            return json.loads(run.stdout)

        pack = scratch / "state-audit.pack.json"
        pack_bytes = (b'{"schema":1,"id":"demo.stateaudit@1.0.0","operations":'
                      b'{"demo.stateaudit.inspect@1.0.0":' + source.read_bytes() + b'}}\n')
        pack.write_bytes(pack_bytes)
        pin = sha256(pack_bytes).hexdigest()
        flags = ["--pinned-pack", pack, pin]

        require(cli("run", source, "--input", input_file) == expected_audit,
                "the reusable state formula differs from the independent golden")
        report = cli("check-app", manifest, *flags)
        routes = {row["path"]: row for row in report["routes"]}
        require(set(routes) == {"/audit", "/report"}
                and routes["/audit"]["format"] == "json" and routes["/report"]["format"] == "html"
                and routes["/audit"]["plan"] == routes["/report"]["plan"]
                and all(row["method"] == "POST" for row in routes.values()),
                "the JSON and HTML views no longer share the typed audit operation")
        lock = cli("app-lock", manifest, *flags)
        require(lock["manifest_sha256"] == sha256(manifest.read_bytes()).hexdigest()
                and lock["pack_sha256"] == [pin], "lock does not bind exact app and pack bytes")
        lock_file = scratch / "board.lock.json"
        lock_file.write_text(json.dumps(lock), encoding="utf-8")
        require(cli("verify-app-lock", manifest, "--lock", lock_file, *flags)
                == {"status": "unchanged", "changed": []}, "original board lock did not verify")

        duplicate = deepcopy(values)
        duplicate["events"].append({"time": values["events"][0]["time"], "state": "Ambiguous"})
        cases = {"schema": 1, "cases": [
            {"method": "POST", "target": "/audit", "input": values, "status": 200,
             "format": "json", "expected": expected_audit},
            {"method": "POST", "target": "/report", "input": values, "status": 200,
             "format": "html", "expected": expected_html},
            *[
                {"method": "POST", "target": route, "input": duplicate, "status": 422,
                 "format": "json", "expected": {"error": "conflict"}}
                for route in ("/audit", "/report")
            ],
        ]}

        def replay(name, suite):
            path = scratch / name
            path.write_text(json.dumps(suite), encoding="utf-8")
            return cli("replay-app", manifest, path, "--lock", lock_file, *flags)

        require(replay("replay.json", cases) == {"passed": True, "cases": 4, "mismatches": []},
                "the locked handler replay did not match exact JSON, HTML and ambiguous cases")
        wrong = deepcopy(cases)
        wrong["cases"][1]["expected"] = expected_html.replace("9223372036854775804", "9223372036854775805")
        require(replay("wrong-html.json", wrong) == {"passed": False, "cases": 4, "mismatches": [2]},
                "an altered report timestamp should fail only the HTML case")

    print("State audit board: pinned exact formula, locked JSON/HTML replay 4/4, escaped labels, no socket.")


if __name__ == "__main__":
    main()
