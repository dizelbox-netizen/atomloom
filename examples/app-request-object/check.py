"""Check the pinned synthetic nested-request contract using a built local CLI."""

import copy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile


FIXTURE = Path(__file__).resolve().parent
APP = FIXTURE / "app.json"
LOCK = FIXTURE / "app.lock.json"
PLAN = "f8dcade942f6219d1ee4aef4e08a640e0031f5b37734ae98db531b9fa6ec2bb6"
LOCK_SHA = "89fc239d44d81cddb357b0515e08bb4d67618d9dac7809158b585d11a7503c84"
MAX = 9223372036854775807


def check(cli):
    def run(*args, body=b"", failure=None):
        result = subprocess.run(
            [cli, *args], input=body, capture_output=True, timeout=10, check=False,
        )
        if failure is not None:
            assert result.returncode and not result.stdout, args[0]
            assert json.loads(result.stderr)["code"] == failure, args[0]
            return None
        assert result.returncode == 0 and not result.stderr, args[0]
        return json.loads(result.stdout)

    def closed(properties):
        return {
            "type": "object", "additionalProperties": False,
            "required": sorted(properties), "properties": properties,
        }

    def schemas(openapi=False):
        string = {"type": "string"}
        integer = {"type": "integer", "minimum": -9223372036854775808, "maximum": MAX}
        if openapi:
            integer["format"] = "int64"
        rows = {
            "type": "array", "maxItems": 2,
            "items": closed({"id": integer, "tag": string}),
        }
        return closed({"request": closed({
            "warehouse": string, "note": {"type": ["string", "null"]}, "items": rows,
        })}), rows

    assert hashlib.sha256(LOCK.read_bytes()).hexdigest() == LOCK_SHA
    contract = run("app-contract", APP, "--lock", LOCK)
    request_schema, response_schema = schemas()
    request_schema["$schema"] = "https://json-schema.org/draft/2020-12/schema"
    assert contract == {
        "contract_version": 1, "name": "warehouse-request-review", "routes": [{
            "method": "POST", "path": "/review", "request_encoding": "json_body",
            "response_media_type": "application/json", "plan_hash": PLAN,
            "input_schema": request_schema, "output_schema": response_schema,
        }],
    }
    document = run("app-openapi", APP, "--lock", LOCK, "--lock-sha256", LOCK_SHA)
    assert document["openapi"] == "3.1.0" and set(document["paths"]) == {"/review"}
    operation = document["paths"]["/review"]["post"]
    request_schema, response_schema = schemas(openapi=True)
    assert operation["x-atomloom-plan-sha256"] == PLAN
    assert operation["requestBody"] == {
        "required": True, "content": {"application/json": {"schema": request_schema}},
    }
    assert operation["responses"]["200"]["content"] == {
        "application/json": {"schema": response_schema},
    }

    args = APP, "POST", "/review", "--lock", LOCK, "--lock-sha256", LOCK_SHA, "--expect-plan", PLAN
    body = (FIXTURE / "input.json").read_bytes()
    valid = json.loads(body)
    assert valid["request"]["note"] is None
    assert run("app-check-request", *args, body=body) == {
        "status": "admitted", "method": "POST", "path": "/review", "plan_sha256": PLAN,
    }

    # Call only the compile/preflight command for these cases. Counted Go
    # tests separately prove that neither HTTP nor direct admission dispatches.
    for case in ("missing_note", "extra_field", "too_many", "overflow"):
        bad = copy.deepcopy(valid)
        request = bad["request"]
        if case == "missing_note":
            del request["note"]
        elif case == "extra_field":
            request["extra"] = True
        elif case == "too_many":
            request["items"] *= 3
        else:
            request["items"][0]["id"] = MAX + 1
        run("app-check-request", *args, body=json.dumps(bad).encode(), failure="limit" if case == "too_many" else "invalid_input")

    with tempfile.TemporaryDirectory(prefix="atomloom-request-object-") as tmp:
        changed = Path(tmp) / "app.json"
        manifest = json.loads(APP.read_bytes())
        manifest["routes"][0]["request_object"]["request"]["fields"]["items"]["max_items"] = 3
        changed.write_text(json.dumps(manifest), encoding="utf-8")
        run("app-contract", changed, "--lock", LOCK, failure="conflict")

    # This is the only execution. The trusted formula just projects records.
    assert run("app-invoke", *args, body=body) == {
        "accepted_items": [{"id": MAX, "tag": "synthetic"}],
    }


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py BUILT_ATOMLOOM")
    check(Path(sys.argv[1]).resolve(strict=True))
    print("Locked nested request: exact contract, preflight, stale lock and pure result")
