"""Compare one synthetic bundle across the real Studio, CLI and protocol."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener


def run(binary):
    studio = subprocess.Popen([binary, "studio", "--addr", "127.0.0.1:0"],
                              stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, text=True)
    try:
        line = studio.stdout.readline().strip()
        prefix = "AtomLoom Studio: http://127.0.0.1:"
        assert line.startswith(prefix), line
        base = line.removeprefix("AtomLoom Studio: ").rstrip("/")
        http = build_opener(ProxyHandler({}))
        with http.open(base + "/", timeout=5) as response:
            gallery = response.read().decode()
        samples = gallery.split('<script id="embedded-example-data" type="application/json">', 1)[1]
        fixture_id = "address-pair-review"
        descriptor = json.loads(samples.split("</script>", 1)[0])[fixture_id]
        assert descriptor == {"lazy": True}, descriptor
        request = Request(base + "/api/authoring",
                          data=json.dumps({"action": "builtin_example", "id": fixture_id}).encode(),
                          headers={"Content-Type": "application/json", "Origin": base})
        with http.open(request, timeout=5) as response:
            served = json.load(response)
        assert set(served) == {"id", "formula", "inputs"} and served["id"] == fixture_id, served
        assert served["formula"].startswith("loom bundle 1;"), "Wrong exact fixture format"
        fixture = {"formula": served["formula"], "inputs": served["inputs"]}

        def post(origin, inputs=None):
            data = dict(fixture)
            if inputs is not None:
                data["inputs"] = inputs
            request = Request(base + "/api/measure", data=json.dumps(data).encode(),
                              headers={"Content-Type": "application/json", "Origin": origin})
            try:
                with http.open(request, timeout=5) as response:
                    return response.status, json.load(response)
            except HTTPError as error:
                return error.code, json.load(error)

        code, actual = post(base)
        assert code == 200, actual
        assert set(actual) == {"schema", "native_calls", "step_budget_used", "cache_hits",
                               "output_byte_budget_used"}, actual
        assert actual["schema"] == 1 and actual["native_calls"] > 1
        assert post("https://example.invalid")[0] == 403
        code, failed = post(base, '{"unexpected":"only-a-fixture"}')
        assert code == 422 and set(failed) == {"error"} and "only-a-fixture" not in str(failed)
        with TemporaryDirectory(prefix="atomloom-measure-") as name:
            source, data = Path(name) / "pair.loom", Path(name) / "input.json"
            source.write_text(fixture["formula"], encoding="utf-8")
            data.write_text(fixture["inputs"], encoding="utf-8")

            def cli(*args, payload=None):
                raw = None if payload is None else json.dumps(payload).encode()
                return json.loads(subprocess.check_output([binary, *map(str, args)], input=raw, timeout=8))

            assert cli("run-stats", source, "--input", data) == actual
            document = cli("compile-text", source)
            result = cli("invoke", payload={"protocol": 1, "request_id": "offline-measure", "op": "measure",
                                            "payload": {"formula": document, "inputs": json.loads(fixture["inputs"])}})
            assert set(result) == {"protocol", "request_id", "state", "stats"}
            assert result["state"] == "completed" and dict(result["stats"], schema=1) == actual
        print(json.dumps(actual, sort_keys=True))
    finally:
        studio.terminate()
        try:
            studio.wait(timeout=5)
        except subprocess.TimeoutExpired:
            studio.kill()
            studio.wait(timeout=5)


if __name__ == "__main__":
    run(str(Path(sys.argv[1]).resolve(strict=True)))
