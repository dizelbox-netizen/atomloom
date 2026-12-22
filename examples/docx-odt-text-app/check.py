"""Review and exercise one local typed route for opaque document bytes."""
from base64 import b64encode
from hashlib import sha256
import http.client
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SOURCE = HERE.parent / "docx-odt-text-parity"
PREFIX = "local.document_text_parity@1.0.0"
OP = "local.compare_documents@1.0.0"
TARGET = "/compare-documents"
LOCK = HERE / "app.lock.json"
LOCK_SHA = "2eb39c5df34a6576f52f8c849ab589b66fcafedb2f95369af4812f0040701111"
PLAN = "e711b7f2ed5ca5658ae122d3282c7c507aaf2a10948c2eac47d758d514318abd"


def require(ok, diagnostic):
    if not ok:
        raise SystemExit(diagnostic)


def encode(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")


def native(cli, work, *args, request=None, error=None):
    r = subprocess.run([cli, *args], input=encode(request) if request is not None else None,
                       cwd=work, capture_output=True, timeout=10)
    if error is not None:
        require(r.returncode == 1 and not r.stdout and json.loads(r.stderr)["code"] == error,
                "Expected bounded stock refusal")
        return None
    require(r.returncode == 0 and not r.stderr, "Native typed document route failed")
    return r.stdout


def manifest(cli, work):
    def compile(source):
        return json.loads(native(cli, work, "compile-text", source))
    compiled = {"schema": 1, "name": "docx-odt-text-app",
                "operations": {PREFIX: compile(SOURCE / "flow.loom"), OP: json.loads((HERE / "route.json").read_bytes())},
                "routes": [{"method": "POST", "path": TARGET, "use": OP, "format": "json", "output": "report"}]}
    path = work / "app.json"
    path.write_bytes(encode(compiled))
    return path


def verify_lock(cli, work, app):
    frozen = LOCK.read_bytes()
    require(sha256(frozen).hexdigest() == LOCK_SHA
            and native(cli, work, "app-lock", app) == frozen, "Reviewed route lock differs")


def fixtures():
    fixtures = runpy.run_path(str(SOURCE / "check.py"))
    zip_data = fixtures["package"]
    def to64(member, text):
        return b64encode(zip_data(member, text)).decode("ascii")
    docx = to64("word/document.xml", fixtures["DOCX"])
    odt = fixtures["ODT"]
    good = {"docx_base64": docx, "odt_base64": to64("content.xml", odt)}
    changed = {**good, "odt_base64": to64("content.xml", odt.replace("Second plain paragraph", "Changed plain paragraph"))}
    expected = {"exact": True, "differing_ordinals": [], "docx_count": 3, "odt_count": 3}
    difference = {**expected, "exact": False, "differing_ordinals": [{
        "id": 2, "before": {"index": 2, "text": "Second plain paragraph"},
        "after": {"index": 2, "text": "Changed plain paragraph"},
    }]}
    bad = [
        {"docx_base64": docx}, {**good, "path": "ignored"}, {**good, "odt_base64": 123},
        {**good, "odt_base64": "not base64"},
        {**good, "odt_base64": to64("content.xml", odt.replace("</o:text>", "<t:sequence/></o:text>"))},
    ]
    return good, changed, expected, difference, bad


def check(cli, work, app):
    pins = ("--lock", LOCK, "--lock-sha256", LOCK_SHA)
    def invoke(body, error=None, plan=PLAN):
        return native(cli, work, "app-invoke", app, "POST", TARGET,
                      *pins, "--expect-plan", plan, request=body, error=error)
    exported = json.loads(native(cli, work, "app-openapi", app, *pins))
    route = exported["paths"][TARGET]["post"]
    request_body = route["requestBody"]["content"]["application/json"]["schema"]
    response = route["responses"]["200"]["content"]["application/json"]["schema"]
    require(route["x-atomloom-plan-sha256"] == PLAN and request_body == {
        "type": "object", "additionalProperties": False, "required": ["docx_base64", "odt_base64"],
        "properties": {"docx_base64": {"type": "string"}, "odt_base64": {"type": "string"}},
    } and response == {"type": "object"}, "Locked route contract differs")
    good, changed, expected, difference, bad = fixtures()
    require(json.loads(invoke(good)) == {"report": expected}
            and json.loads(invoke(changed)) == {"report": difference}, "Direct result differs")
    invoke(None, error="conflict", plan="0" * 64)
    for body in bad:
        invoke(body, error="invalid_input")
    replay = work / "replay.json"
    replay.write_bytes(encode({"schema": 1, "cases": [
        {"method": "POST", "target": TARGET, "input": body, "status": status,
         "format": "json", "expected": result}
        for body, status, result in [(good, 200, expected), (changed, 200, difference)]
        + [(body, 422, {"error": "invalid_input"}) for body in bad]
    ]}))
    require(json.loads(native(cli, work, "replay-app", app, replay, "--lock", LOCK))
            == {"passed": True, "cases": 7, "mismatches": []}, "Actual HTTP handler differs")


def loopback(cli, work, app):
    read_port = runpy.run_path(str(HERE.parent / "bea-vintages-app" / "check.py"))["announced_port"]
    good, changed, expected, difference, _ = fixtures()
    args = [cli, "serve", app, "--lock", LOCK, "--addr", "127.0.0.1:0", "--announce-address"]
    with subprocess.Popen(args, cwd=work, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL) as child:
        try:
            client = http.client.HTTPConnection("127.0.0.1", read_port(child.stdout), timeout=3)
            try:
                def post(raw, status):
                    client.request("POST", TARGET, raw, {"Content-Type": "application/json"})
                    with client.getresponse() as response:
                        body = response.read(8193)
                        require(response.status == status and len(body) <= 8192, "Unexpected loopback response")
                        return json.loads(body)
                require(post(encode(good), 200) == expected and post(encode(changed), 200) == difference,
                        "Exact loopback paragraph parity differs")
                require(post(b'{"docx_base64":', 400) == {"error": "invalid_input"},
                        "Malformed loopback request was not refused")
            finally:
                client.close()
            child.terminate()
            require(child.wait(timeout=5) == 0 and not child.stdout.read(1),
                    "Server did not stop cleanly after its only announcement")
        finally:
            if child.poll() is None:
                child.kill()
                child.wait(timeout=5)


if __name__ == "__main__":
    require(len(sys.argv) == 2 or len(sys.argv) == 3 and sys.argv[2] in ("--manifest", "--loopback"),
            "usage: check.py /absolute/path/to/atomloom [--manifest | --loopback]")
    with TemporaryDirectory(prefix="atomloom-document-app-") as tmp:
        work = Path(tmp)
        tool = Path(sys.argv[1]).resolve(strict=True)
        app = manifest(tool, work)
        verify_lock(tool, work, app)
        if len(sys.argv) == 3 and sys.argv[2] == "--manifest":
            sys.stdout.buffer.write(app.read_bytes())
        elif len(sys.argv) == 3:
            loopback(tool, work, app)
            print("Typed document TCP: exact results, malformed request refused, clean shutdown.")
        else:
            check(tool, work, app)
            print("Typed document app: native and HTTP parity with exact changed paragraph and clean refusals.")
