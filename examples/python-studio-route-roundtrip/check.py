"""Offline Python SDK handoff: reviewed Workspace -> locked API -> Studio."""
from argparse import ArgumentParser
from hashlib import sha256
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from atomloom import Engine, EngineError

HERE = Path(__file__).resolve().parent
WORKSPACE = "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json"
WORKSPACE_SHA = "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4"
PLAN = "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d"
SAMPLE_SHA = "891887c6d0afa2c2693591349c789bb50a5ab818e4289da976da364ec1906363"
ROUTE = "/api/run"
PORTS = ("after_columns", "after_indexes", "before_columns", "before_indexes")
ARTIFACT_PINS = {
    "app.json": "c25a14d54e19032b345f263521266f50b02e41ab4aefd7d0dc138ef1efbc4579",
    "app.lock.json": "93dce83025c846ddf6ba66c8f163299a3091cce965e0c25c6f15b0ccedb46bd6",
    "openapi.json": "0581cffc46c897ee318f2aa1cf804e5c38f3cec171f6acb429b66423455385ca",
    "reopen-in-studio.workspace.json": "31812541d111d0d8d21a4e17c81675ed19ad4adb99098cfef84af45b9f2d366a",
}


def digest(raw):
    return sha256(raw).hexdigest()


def expect_refusal(code, thunk):
    try:
        thunk()
    except EngineError as error:
        if error.code == code:
            return
        raise
    raise AssertionError("expected engine refusal: " + code)


def export(binary, fixture, work):
    engine = Engine(binary)
    source = fixture / WORKSPACE
    raw_workspace = source.read_bytes()
    sample = (HERE / "sample.json").read_bytes()
    assert digest(raw_workspace) == WORKSPACE_SHA and digest(sample) == SAMPLE_SHA
    original = json.loads(raw_workspace)
    old = json.loads(original["inputs"])
    new = json.loads(sample)
    assert old != new and set(new) == set(PORTS)
    for part in ("indexes", "columns"):
        assert new["before_"+part] == old["after_"+part]
        assert new["after_"+part] == old["before_"+part]

    local_workspace = work / "reviewed.workspace.json"
    local_workspace.write_bytes(raw_workspace)
    source_contract = engine.check_workspace(local_workspace, expect_workspace=WORKSPACE_SHA)
    assert source_contract["plan_hash"] == PLAN
    build = dict(expect_workspace=WORKSPACE_SHA, expect_plan=PLAN, output="changes")
    manifest = engine.build_workspace_app(local_workspace, **build)
    app = work / "app.json"
    app.write_bytes(manifest)
    root = json.loads(manifest)
    assert set(root) == {"schema", "name", "operations", "routes"}
    route, = root["routes"]
    assert (route["method"], route["path"], route["format"], route["output"]) == ("POST", ROUTE, "json", "changes")
    assert set(root["operations"]) == {route["use"]}
    assert set(root["operations"][route["use"]]["inputs"]) == set(PORTS)

    manifest_pin = digest(manifest)
    lock_raw = engine.build_app_lock(app, expect_manifest=manifest_pin)
    lock = work / "app.lock.json"
    lock.write_bytes(lock_raw)
    lock_pin = digest(lock_raw)
    verified = engine.verify_pinned_app_lock(app, lock, expect_manifest=manifest_pin, expect_lock=lock_pin)
    assert verified == {"status":"unchanged","changed":[]}
    locked_route, = json.loads(lock_raw)["routes"]
    assert locked_route["plan_sha256"] == PLAN and locked_route["output"] == "changes"

    openapi = engine.export_app_openapi(app, lock, expect_lock=lock_pin)
    op = json.loads(openapi)["paths"][ROUTE]["post"]
    assert op["x-atomloom-plan-sha256"] == PLAN
    request = op["requestBody"]["content"]["application/json"]["schema"]
    assert request["additionalProperties"] is False and request["required"] == list(PORTS)
    assert all(shape == {"type":"array","items":{"type":"object"}} for shape in request["properties"].values())
    response = op["responses"]["200"]["content"]["application/json"]["schema"]
    assert response == {"type":"array","items":{"type":"object"}}

    opts = dict(lock=lock,lock_sha256=lock_pin,expect_plan=PLAN)
    reopened = engine.export_app_route_workspace(app, ROUTE, sample, **opts)
    workspace = json.loads(reopened)
    assert set(workspace) == {"format","version","formula","inputs"}
    assert workspace["inputs"].encode("utf-8") == sample
    assert "sql.sqlite_index_projection@1.0.0" in workspace["formula"]
    detached = work / "reopen-in-studio.workspace.json"
    detached.write_bytes(reopened)
    assert engine.check_workspace(detached,expect_workspace=digest(reopened)) == source_contract

    expect_refusal("conflict",lambda:engine.build_app_lock(app,expect_manifest="0"*64))
    expect_refusal("conflict",lambda:engine.export_app_openapi(app,lock,expect_lock="0"*64))
    expect_refusal("conflict",lambda:engine.export_app_route_workspace(app,ROUTE,sample,**(opts | {"expect_plan":"0"*64})))
    expect_refusal("invalid_input",lambda:engine.export_app_route_workspace(app,ROUTE,b"{}",**opts))
    artifacts = {
        "app.json": manifest, "app.lock.json": lock_raw,
        "openapi.json": openapi, "reopen-in-studio.workspace.json": reopened,
    }
    assert {name: digest(raw) for name, raw in artifacts.items()} == ARTIFACT_PINS
    return artifacts


def main():
    parser=ArgumentParser(description=__doc__)
    parser.add_argument("binary",type=Path)
    parser.add_argument("fixture",type=Path,help="existing examples/sqlite-index-audit directory")
    parser.add_argument("--out",type=Path,help="optional new directory for the four reviewed outputs")
    args=parser.parse_args()
    if args.out is not None and (args.out.exists() or args.out.is_symlink()):
        parser.error("--out must name a new directory")
    with TemporaryDirectory(prefix="atomloom-route-tutorial-") as folder:
        artifacts=export(args.binary.resolve(strict=True),args.fixture.resolve(strict=True),Path(folder))
    if args.out is not None:
        args.out.mkdir(mode=0o700)
        for filename, raw in artifacts.items():
            with (args.out/filename).open("xb") as out:
                out.write(raw)
    print("Same reviewed plan throughout: "+PLAN)
    for filename, raw in artifacts.items():
        print(digest(raw)+"  "+filename)
    print("Four safe refusals; no formula execution and no listener.")


if __name__ == "__main__":
    main()
