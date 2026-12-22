"""Check the locked photo API directly and, optionally, over owned loopback."""
import base64
from hashlib import sha256
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PLAN = "e8c7ba5eae24b16d018017328eccc307f3e4b9162cda22bd2081692778099a3c"
PINS = {
    "flow.loom": "59abe65dc17f74efa8f1bd7b0d3dd9399a2234b05f898fc683df98d1df39339f",
    "workspace.json": "40357f4a0cafcc6f460a6194854d35496cb4467c2cffc59c1b741ca0450be989",
    "app.json": "844882126af951c9379d0958ccf0939ddc78851d4ba10007202583b845dae46e",
    "app.lock.json": "326a8db2df3832b893c9ff58ca46f385edd66a5292126c5e9273a79f3bc614a9",
    "contract.json": "f2e97e5a68fc896394fb5d13e9e0c2c0b6337de45574b6fead3b1b0eb9c9e123",
    "openapi.json": "dc57ac649f105fa2b4dd246ffa5ab34e100845f8b6c1abb033761bdee99460d9",
}



def expected_report():
    return {"listing_and_prices": [
        {"listing_id": "mirkvartir:00000000000000000061", "source": "mirkvartir",
         "before_price_rub": 2890001, "after_price_rub": 2810002}],
        "price_changed": True, "same_prepared_png_bytes": True, "same_supplied_jpeg_bytes": False}


def alternate_photo(fixture, examples):
    photo = examples / "kirov-current-photo-pair" / "synthetic-gray.jpg"
    return dict(fixture, after_jpeg=base64.b64encode(photo.read_bytes()).decode())


def check_installed_sdk(binary, examples):
    import asyncio
    import inspect
    from importlib.metadata import distribution

    import atomloom
    from atomloom import AsyncEngine, Engine, EngineError

    installed = distribution("atomloom").locate_file("atomloom/__init__.py")
    assert Path(atomloom.__file__).resolve() == installed.resolve()
    assert Path(sys.prefix).resolve() != Path(sys.base_prefix).resolve()

    bundle = examples / "kirov-same-listing-photo-api"
    app, lock = bundle / "app.json", bundle / "app.lock.json"
    for name in ("app.json", "app.lock.json", "contract.json"):
        assert sha256((bundle / name).read_bytes()).hexdigest() == PINS[name]
    contract = json.loads((bundle / "contract.json").read_bytes())
    route, = contract["routes"]
    method, path = "POST", "/api/run"
    assert (route["method"], route["path"], route["plan_hash"]) == (method, path, PLAN)
    fixture = json.loads((examples / "kirov-same-listing-photo-review" / "input.json").read_bytes())
    expected = expected_report()
    alternative = alternate_photo(fixture, examples)
    duplicate = dict(fixture, before_cards=fixture["before_cards"] * 2)
    empty = dict(fixture, after_cards=[])
    pins = {"lock": lock, "lock_sha256": PINS["app.lock.json"], "expect_plan": PLAN}

    async def exercise(engine):
        # The same assertions run against both concrete installed clients.
        async def call(operation, *args, **options):
            value = operation(*args, **options)
            return await value if inspect.isawaitable(value) else value

        async def refused(code, operation, *args, **options):
            try:
                await call(operation, *args, **options)
            except EngineError as exc:
                assert exc.code == code, (exc.code, code)
            else:
                raise AssertionError("expected refusal")

        checked = await call(engine.app_contract, app, lock=lock)
        assert checked == contract
        reviewed, = checked["routes"]

        async def admit(body):
            receipt = await call(engine.app_check_request, app, method, path, body, **pins)
            assert (receipt.status, receipt.method, receipt.path, receipt.plan_sha256) == (
                "admitted", method, path, PLAN,
            )

        await admit(fixture)
        await admit(empty)  # A maximum of one is not a domain guarantee of exactly one.
        for body, result in (
            (fixture, expected),
            (alternative, dict(expected, same_prepared_png_bytes=False)),
        ):
            got = await call(engine.app_invoke, app, method, path, body, reviewed_route=reviewed, **pins)
            assert got == {"report": result}
            row, = got["report"]["listing_and_prices"]
            assert type(row["before_price_rub"]) is type(row["after_price_rub"]) is int
            for field in ("price_changed", "same_prepared_png_bytes", "same_supplied_jpeg_bytes"):
                assert type(got["report"][field]) is bool

        await refused("limit", engine.app_check_request, app, method, path, duplicate, **pins)
        await refused("limit", engine.app_invoke, app, method, path, duplicate, reviewed_route=reviewed, **pins)
        await refused("invalid_input", engine.app_invoke, app, method, path, empty, reviewed_route=reviewed, **pins)
        # Omit the reviewed result guard here to exercise the native stale-plan refusal,
        # rather than the SDK's local check that a reviewed route agrees with the pin.
        stale = dict(pins, expect_plan="0" * 64)
        await refused("conflict", engine.app_check_request, app, method, path, fixture, **stale)
        await refused("conflict", engine.app_invoke, app, method, path, fixture, **stale)

    async def main():
        await exercise(Engine(binary))
        await exercise(AsyncEngine(binary))

    asyncio.run(main())
    print("Installed sync/async SDK: exact locked photo/price report and typed refusals.")


def check_loopback(binary, root, app, lock, valid, expected, invalid_domain, invalid_shape):
    before = set(root.iterdir())
    with subprocess.Popen(
        [binary, "serve", app, "--lock", lock, "--addr", "127.0.0.1:0", "--announce-address"],
        cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    ) as server:
        try:
            with selectors.DefaultSelector() as ready:
                ready.register(server.stdout, selectors.EVENT_READ)
                assert ready.select(8), "owned photo listener did not announce"
                address = json.loads(server.stdout.readline(512))["address"]
            assert re.fullmatch(r"127[.]0[.]0[.]1:[1-9][0-9]{0,4}", address)
            port = int(address.rsplit(":", 1)[1])
            assert 0 < port <= 65535

            def send(method, path, body):
                connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
                try:
                    connection.request(method, path, body, {"Content-Type": "application/json"})
                    response = connection.getresponse()
                    payload = response.read(8193)
                    assert len(payload) <= 8192
                    return response.status, response.getheader("Content-Type"), payload
                finally:
                    connection.close()

            code, media_type, payload = send("POST", "/api/run", valid)
            assert code == 200 and media_type.split(";")[0] == "application/json"
            assert json.loads(payload) == expected
            for method, path, request, status in (
                ("POST", "/api/other", valid, 404),
                ("GET", "/api/run", b"", 405),
                ("POST", "/api/run", invalid_shape, 422),
                ("POST", "/api/run", invalid_domain, 422),
            ):
                code, _, payload = send(method, path, request)
                assert code == status, (method, path, code)
                assert all(marker not in payload for marker in (
                    b"capture-private-marker", b"listing_and_prices", b"999980061", b"2890001",
                    b"00000000000000000061",
                ))
        finally:
            if server.poll() is None:
                server.terminate()
            try:
                stdout, stderr = server.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                server.kill()
                server.communicate()
                raise
        assert server.returncode == 0 and not stdout and not stderr
    assert set(root.iterdir()) == before


def check(binary, examples, root, loopback):
    def cli(*args, body=None, denied=None):
        p = subprocess.run([binary, *args], cwd=root, input=body,
                           stdin=subprocess.DEVNULL if body is None else None,
                           capture_output=True, timeout=15, check=False)
        if denied is None:
            assert p.returncode == 0 and not p.stderr, args[0]
            return p.stdout
        assert p.returncode == 1 and not p.stdout, args[0]
        code = json.loads(p.stderr)["code"]
        assert code == denied, (args[0], code, denied)
        assert b"capture-private-marker" not in p.stderr

    for name, digest in PINS.items():
        assert sha256((HERE / name).read_bytes()).hexdigest() == digest
    source = examples / "kirov-same-listing-photo-review" / "flow.loom"
    raw = source.read_bytes()
    assert sha256(raw).hexdigest() == "7db1c41a9d3338736f534d26534b7941292def810fcb2f4248f8a684d4d14dc4"
    unchanged = raw.split(b"  output listing_and_prices=")[0]
    flow = (HERE / "flow.loom").read_bytes()
    assert flow.startswith(unchanged) and b"output report=$steps.report_png;" in flow
    workspace = HERE / "workspace.json"
    assert json.loads(workspace.read_bytes()) == {
        "format": "atomloom.studio.workspace", "version": 1, "formula": flow.decode(), "inputs": "{}",
    }
    exported = json.loads(cli("workspace-app", workspace, "--expect-workspace", PINS["workspace.json"],
                              "--expect-plan", PLAN, "--output", "report", "--bundle"))
    app, lock = HERE / "app.json", HERE / "app.lock.json"
    reviewed = json.loads(app.read_bytes())
    assert exported["schema"] == 1 and reviewed["schema"] == 4
    assert reviewed["operations"] == exported["operations"]
    assert len(reviewed["routes"]) == 1
    exact = {"format": "json", "method": "POST", "output": "report",
             "path": "/api/run", "use": "local.workspace_entry@1.0.0"}
    assert exported["routes"] == [exact]
    route, = reviewed["routes"]
    assert {k: v for k, v in route.items() if k not in {"request_records", "response_object"}} == exact
    assert cli("app-lock", app) == lock.read_bytes()
    assert json.loads(cli("verify-app-lock", app, "--lock", lock))["status"] == "unchanged"
    contract = cli("app-contract", app, "--lock", lock)
    assert contract == (HERE / "contract.json").read_bytes()
    openapi = cli("app-openapi", app, "--lock", lock, "--lock-sha256", PINS["app.lock.json"])
    assert openapi == (HERE / "openapi.json").read_bytes()
    detail, = json.loads(contract)["routes"]
    assert detail["plan_hash"] == PLAN
    inputs = detail["input_schema"]
    assert inputs["additionalProperties"] is False and set(inputs["required"]) == {
        "before_cards", "after_cards", "before_jpeg", "after_jpeg", "listing_id", "polygon",
    }
    for port in ("before_cards", "after_cards"):
        a = inputs["properties"][port]
        assert a["maxItems"] == 1 and a["items"]["additionalProperties"] is False
        assert set(a["items"]["required"]) == {"html", "id", "source", "url"}
    output = detail["output_schema"]
    assert output["additionalProperties"] is False
    assert set(output["required"]) == {"listing_and_prices", "price_changed",
                                       "same_supplied_jpeg_bytes", "same_prepared_png_bytes"}
    row = output["properties"]["listing_and_prices"]
    assert row["maxItems"] == 1 and row["items"]["additionalProperties"] is False
    for key in ("before_price_rub", "after_price_rub"):
        assert row["items"]["properties"][key] == {
            "type": "integer", "minimum": -(1 << 63), "maximum": (1 << 63) - 1,
        }
    for key in ("price_changed", "same_supplied_jpeg_bytes", "same_prepared_png_bytes"):
        assert output["properties"][key] == {"type": "boolean"}
    assert set(json.loads(openapi)["paths"]) == {"/api/run"}

    raw_sample = (examples / "kirov-same-listing-photo-review" / "input.json").read_bytes()
    fixture = json.loads(raw_sample)
    capture = examples / "kirov-current-photo-pair"
    for name in ("app.json", "app.lock.json", "contract.json", "openapi.json", "workspace.json"):
        raw_file = (HERE / name).read_bytes()
        assert b"ffd8" not in raw_file and b"999980061" not in raw_file
        assert b"00000000000000000061" not in raw_file
        assert fixture["before_jpeg"].encode() not in raw_file
    wrapper = (app, "POST", "/api/run", "--lock", lock, "--lock-sha256",
               PINS["app.lock.json"], "--expect-plan", PLAN)
    admitted = {"method": "POST", "path": "/api/run", "plan_sha256": PLAN, "status": "admitted"}

    def send(action, value, denied=None):
        return cli(action, *wrapper, body=json.dumps(value, ensure_ascii=False).encode(), denied=denied)

    assert json.loads(send("app-check-request", fixture)) == admitted
    expected = expected_report()
    assert json.loads(send("app-invoke", fixture)) == {"report": expected}
    other = alternate_photo(fixture, examples)
    assert json.loads(send("app-invoke", other)) == {"report": dict(expected, same_prepared_png_bytes=False)}

    wrong_source = dict(fixture, after_cards=[json.loads((capture / "capture.json").read_bytes())["cards"][0]])
    for wrong_domain in (wrong_source, dict(fixture, after_cards=[]), dict(fixture, after_jpeg="capture-private-marker")):
        assert json.loads(send("app-check-request", wrong_domain)) == admitted
        send("app-invoke", wrong_domain, "invalid_input")
    bad_shape = [
        {k: v for k, v in fixture.items() if k != "before_jpeg"},
        dict(fixture, before_cards=fixture["before_cards"] * 2),
        dict(fixture, before_cards=[dict(fixture["before_cards"][0], secret="capture-private-marker")]),
        dict(fixture, unexpected="capture-private-marker"),
    ]
    for index, bad in enumerate(bad_shape):
        for action in ("app-check-request", "app-invoke"):
            send(action, bad, "limit" if index == 1 else "invalid_input")
    body_limit = 256 << 10
    valid_body = json.dumps(fixture, ensure_ascii=False).encode()
    assert len(valid_body) < body_limit
    limit_body = valid_body.ljust(body_limit, b" ")
    assert len(limit_body) == 262144
    assert json.loads(cli("app-check-request", *wrapper, body=limit_body)) == admitted
    assert json.loads(cli("app-invoke", *wrapper, body=limit_body)) == {"report": expected}
    over_limit_body = limit_body + b" "
    assert len(over_limit_body) == 262145
    for action in ("app-check-request", "app-invoke"):
        cli(action, *wrapper, body=over_limit_body, denied="limit")
    if loopback:
        check_loopback(binary, root, app, lock, raw_sample, expected,
                       json.dumps(dict(fixture, after_jpeg="capture-private-marker")).encode(),
                       json.dumps(bad_shape[2]).encode())
    stale = (*wrapper[:-1], "0" * 64)
    cli("app-invoke", *stale, body=raw_sample, denied="conflict")
    altered = root / "altered.json"
    modified = json.loads(app.read_bytes())
    modified["routes"][0]["response_object"]["fields"]["price_changed"]["nullable"] = True
    altered.write_text(json.dumps(modified), encoding="utf-8")
    cli("app-openapi", altered, "--lock", lock, "--lock-sha256", PINS["app.lock.json"], denied="conflict")


if __name__ == "__main__":
    args = sys.argv[1:]
    if len(args) != 2 and (len(args) != 3 or args[-1] not in ("--loopback", "--installed-sdk")):
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM EXAMPLES_DIRECTORY [--loopback | --installed-sdk]")
    binary, examples = (Path(arg).resolve(strict=True) for arg in args[:2])
    if len(args) == 3 and args[-1] == "--installed-sdk":
        check_installed_sdk(binary, examples)
        raise SystemExit(0)
    loopback = len(args) == 3
    with TemporaryDirectory(prefix="atomloom-photo-api-") as tmp:
        check(binary, examples, Path(tmp), loopback)
    transport = "CLI and isolated HTTP" if loopback else "CLI"
    print(f"Locked photo/price method via {transport}: exact report and bounded refusals.")
