"""Use an installed AtomLoom SDK and stock CLI with the pinned BEA v2 app."""
import asyncio
from pathlib import Path
import runpy
import sys
from tempfile import TemporaryDirectory

from atomloom import (
    AppGuardedRecordPort, AsyncEngine, Engine, EngineError, LockedAppRevision, app_guarded_record_ports,
)

HERE = Path(__file__).resolve().parent
V2 = runpy.run_path(str(HERE / "check-v2.py"))
BASE = V2["BASE"]
require = V2["require"]
BOUNDARY = 1766496600


def verify(binary, work):
    v1, lock1, _, _, v2, lock2 = V2["prepare"](binary, work)
    old = LockedAppRevision(v1, lock1, BASE["LOCK_PIN"])
    new = LockedAppRevision(v2, lock2, V2["V2_PIN"])
    sdk = Engine(binary)
    old_route, = sdk.app_contract(old.manifest, lock=old.lock)["routes"]
    new_route, = sdk.app_contract(new.manifest, lock=new.lock)["routes"]
    require(old_route["plan_hash"] == new_route["plan_hash"] == BASE["PLAN"], "Route plan changed")
    require(app_guarded_record_ports(old_route) == (), "Legacy route unexpectedly guarded")
    require(app_guarded_record_ports(new_route) == (
        AppGuardedRecordPort("decisions", 16, (("decision_unix", "int64"), ("quarter", "string"))),
    ), "Wrong enforced record projection")
    expected_compare = {
        "schema": 1, "status": "changed", "baseline_lock_sha256": old.lock_sha256,
        "candidate_lock_sha256": new.lock_sha256, "structural_changed": True,
        "shared_route_plan_changed": False,
        "routes": [{"method": "POST", "path": "/vintages", "reasons": ["request_schema_changed"]}],
    }
    require(sdk.compare_app_contracts(old, new) == expected_compare, "Wrong reviewed contract comparison")

    rows = [{"quarter":"2025-Q3", "decision_unix": moment} for moment in (BOUNDARY - 1, BOUNDARY)]
    vintage = runpy.run_path(str(BASE["DATA"] / "check.py"))["vintage"]
    exact = {"known": [{"left": rows[0], "right": None},
                       {"left": rows[1], "right": vintage("BEA25-48")}]}
    options = {"lock": new.lock, "lock_sha256": new.lock_sha256, "expect_plan": BASE["PLAN"]}

    def invoke(body, **pins):
        return sdk.app_invoke(new.manifest, "POST", "/vintages", body, **(options | pins))

    def refuse(code, body, **pins):
        try:
            invoke(body, **pins)
        except EngineError as err:
            require(err.code == code, "Unexpected SDK refusal code")
        else:
            require(False, "SDK accepted a rejected call")

    request = {"decisions": rows}
    require(invoke(request) == exact, "Wrong archived publication boundary")
    refuse("invalid_input", {"decisions":[{**rows[1], "extra": 0}]})
    refuse("limit", {"decisions":[rows[1]] * 17})
    refuse("conflict", request, lock=old.lock, lock_sha256=old.lock_sha256)

    async def async_verify():
        sdk = AsyncEngine(binary)
        report = await sdk.app_contract(new.manifest, lock=new.lock)
        require(report["routes"] == [new_route], "Async contract differs")
        actual = await sdk.app_invoke(new.manifest, "POST", "/vintages", request, **options)
        require(actual == exact, "Async archival result differs")

    asyncio.run(async_verify())


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check-sdk-v2.py /absolute/path/to/trusted/atomloom")
    binary = Path(sys.argv[1])
    require(binary.is_absolute(), "An explicit absolute stock CLI path is required")
    binary = binary.resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-bea-sdk-v2-") as directory:
        verify(binary, Path(directory))
    print("Installed SDK: guarded BEA contract, schema-only comparison, exact archival results and three refusals.")
