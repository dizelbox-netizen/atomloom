"""Discover one reviewed OpenAPI operation and call that native pure route locally."""
import asyncio
import hashlib
import json
from pathlib import Path
import subprocess
import sys

from atomloom import AsyncEngine, EngineError

APP = Path(__file__).resolve().parent.parent / "workbench-capacity-app"
MANIFEST, LOCK = APP / "app.json", APP / "app.lock.json"
MANIFEST_SHA = "c819978e4a170adcaa06d99050f1de288ad459837d0a670da3b1c6c042dad294"
LOCK_SHA = "8e99704acf2c12d8447015d440978ea88e648bbf88c06e42d4118838779916b5"
PLAN_SHA = "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15"
APPROVED_ID = "post_api_violations_7885a9d20d3fcaaf8c45b95774181f00"
OTHER_EXPORTED_ID = "post_api_profile_70b34b6ecdbd39e83347804b2b9d2bd1"
METHOD, PATH = "POST", "/api/violations"
MAX = 256 << 10


def require(ok, code="invalid_input"):
    if not ok:
        raise EngineError(code)


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError
        result[key] = value
    return result


def int64(raw):
    if len(raw) > 20:
        raise ValueError
    value = int(raw)
    if not -(1 << 63) <= value < (1 << 63):
        raise ValueError
    return value


def noninteger(_):
    raise ValueError


def decode(raw, code="invalid_input"):
    require(type(raw) is bytes, code)
    require(len(raw) <= MAX, "limit")
    try:
        return json.loads(raw.decode("utf-8"), object_pairs_hook=unique, parse_int=int64,
                          parse_float=noninteger, parse_constant=noninteger)
    except (ValueError, RecursionError):
        raise EngineError(code) from None


def reviewed_file(path, pin):
    with path.open("rb") as stream:
        raw = stream.read(MAX + 1)
    require(len(raw) <= MAX, "limit")
    require(hashlib.sha256(raw).hexdigest() == pin, "conflict")


def openapi_schema(schema):
    # The stock export's documented normalization; not a schema evaluator.
    result = {k: openapi_schema(v) if type(v) is dict else v for k, v in schema.items() if k != "$schema"}
    if result.get("type") == "integer":
        result["format"] = "int64"
    return result


class ReviewedLocalTool:
    def __init__(self, engine):
        self.engine = engine
        self._reviewed = False

    async def discover(self):
        self._reviewed = False
        reviewed_file(MANIFEST, MANIFEST_SHA)
        reviewed_file(LOCK, LOCK_SHA)
        native = await asyncio.to_thread(
            subprocess.run, [self.engine.binary, "app-openapi", MANIFEST, "--lock", LOCK, "--lock-sha256", LOCK_SHA,
                             "--operation-ids"], stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
        )
        require(native.returncode == 0 and not native.stderr, "engine_failed")
        spec = decode(native.stdout, "invalid_engine_response")
        contract = await self.engine.app_contract(MANIFEST, lock=LOCK)
        candidates = [r for r in contract["routes"] if (r["method"], r["path"]) == (METHOD, PATH)]
        require(len(candidates) == 1, "conflict")
        route = candidates[0]
        require((route["plan_hash"], route["request_encoding"], route["response_media_type"])
                == (PLAN_SHA, "json_body", "application/json"), "conflict")
        require(type(spec) is dict and spec.keys() == {"openapi", "info", "paths"}
                and spec["openapi"] == "3.1.0" and type(spec["paths"]) is dict, "invalid_engine_response")
        by_id = {}
        for path, methods in spec["paths"].items():
            require(type(methods) is dict, "invalid_engine_response")
            for method, data in methods.items():
                require(type(data) is dict and isinstance(data.get("operationId"), str)
                        and data["operationId"] not in by_id, "invalid_engine_response")
                by_id[data["operationId"]] = (method, path, data)
        approved = by_id.get(APPROVED_ID)
        require(approved is not None and approved[:2] == (METHOD.lower(), PATH), "conflict")
        expected = {
            "operationId": APPROVED_ID, "x-atomloom-plan-sha256": PLAN_SHA,
            "requestBody": {"required": True, "content": {"application/json": {
                "schema": openapi_schema(route["input_schema"]),
            }}},
            "responses": {"200": {"description": "Successful route result", "content": {"application/json": {
                "schema": openapi_schema(route["output_schema"]),
            }}}},
        }
        # Exact JSON equality also keeps Boolean metadata distinct from 0/1.
        require(json.dumps(approved[2], sort_keys=True) == json.dumps(expected, sort_keys=True), "conflict")
        self._reviewed = True
        return tuple(sorted(by_id))

    async def invoke(self, raw):
        require(self._reviewed, "policy_denied")
        request = decode(raw)
        require(type(request) is dict and request.keys() == {"operation_id", "arguments"}
                and type(request["operation_id"]) is str and type(request["arguments"]) is dict)
        require(request["operation_id"] == APPROVED_ID, "policy_denied")
        # The packet cannot choose a method, route, manifest, lock or plan.
        return await self.engine.app_invoke(MANIFEST, METHOD, PATH, request["arguments"], lock=LOCK,
                                            lock_sha256=LOCK_SHA, expect_plan=PLAN_SHA)


async def reject(call, code):
    try:
        await call
    except EngineError as exc:
        require(exc.code == code, "wrong_native_rejection")
    else:
        raise AssertionError("reviewed local tool accepted a rejected request")


async def verify(binary):
    class CountNative(AsyncEngine):
        dispatches = 0

        async def app_invoke(self, *args, **kwargs):
            self.dispatches += 1
            return await super().app_invoke(*args, **kwargs)

    engine = CountNative(binary)
    tool = ReviewedLocalTool(engine)
    inputs = {"window": {"start": 0, "end": 8}, "capacity": (1 << 63)-2, "demands": [
        {"start": 0, "end": 4, "units": (1 << 63)-1},
        {"start": 4, "end": 8, "units": (1 << 63)-1},
    ]}

    def request(id=APPROVED_ID, **extra):
        return json.dumps({"operation_id": id, "arguments": inputs, **extra}, separators=(",", ":")).encode()

    await reject(tool.invoke(request()), "policy_denied")
    assert await tool.discover() == (OTHER_EXPORTED_ID, APPROVED_ID)
    for id in ("unknown", OTHER_EXPORTED_ID):
        await reject(tool.invoke(request(id)), "policy_denied")
    for extra in ({"method": "GET"}, {"path": "/api/profile"}, {"manifest": "external"}, {"expect_plan": "0" * 64}):
        await reject(tool.invoke(request(**extra)), "invalid_input")
    await reject(tool.invoke(b'{"operation_id":"duplicate","operation_id":"again","arguments":{}}'), "invalid_input")
    assert engine.dispatches == 0
    result = await tool.invoke(request())
    assert engine.dispatches == 1
    expected = [{"start": 0, "end": 8, "demand": (1 << 63)-1, "capacity": (1 << 63)-2, "excess": 1}]
    assert result == {"rows": expected} and all(type(v) is int for v in result["rows"][0].values())
    # Exercise native fences independently (not through untrusted tool input).
    for method, lockpin, planpin, code in (
        ("GET", LOCK_SHA, PLAN_SHA, "policy_denied"),
        (METHOD, LOCK_SHA, "0"*64, "conflict"),
        (METHOD, "0"*64, PLAN_SHA, "conflict"),
    ):
        await reject(engine.app_invoke(MANIFEST, method, PATH, inputs, lock=LOCK,
                                       lock_sha256=lockpin, expect_plan=planpin), code)


if __name__ == "__main__":
    asyncio.run(verify(Path(sys.argv[1]).resolve(strict=True)))
    print("Reviewed local typed tool: OpenAPI and native contract agree; exact MaxInt64 output; unapproved IDs never dispatched.")
