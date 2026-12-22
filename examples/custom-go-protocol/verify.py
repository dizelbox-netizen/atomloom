"""Verify a separately installed SDK against custom and stock pure binaries."""

import asyncio
import importlib.metadata
import json
from pathlib import Path
import subprocess
import sys

import atomloom
from atomloom import AsyncEngine, EngineError


MIN_INT64 = -(1 << 63)
MAX_INT64 = (1 << 63) - 1
V1 = "custom.mirror@1.0.0"
V2 = "custom.mirror@2.0.0"
MISSING = "custom.mirror@3.0.0"
READ = "custom.read_fixture@1.0.0"


def formula(key):
    return {
        "schema": 1,
        "name": "custom_protocol_fixture",
        "inputs": {"n": "int64"},
        "steps": [{"id": "observed", "use": key, "with": {"n": {"ref": "inputs.n"}}}],
        "outputs": {"result": {"ref": "steps.observed"}},
    }


def exact_atom_keys(capabilities):
    return [f"{atom['name']}@{atom['version']}" for atom in capabilities["atoms"]]


async def expect_code(coro, code):
    try:
        await coro
    except EngineError as exc:
        if exc.code != code:
            raise AssertionError(f"wanted {code}; got {exc.code}") from exc
    else:
        raise AssertionError(f"expected rejection {code}")


async def main(custom, stock):
    pkg = Path(atomloom.__file__).resolve()
    if not pkg.is_relative_to(Path(sys.prefix).resolve()) or "site-packages" not in pkg.parts:
        raise AssertionError("fixture must use the installed SDK, not a source checkout")
    wrong_entry = subprocess.run([custom, "atoms"], capture_output=True, timeout=5, check=False)
    if wrong_entry.returncode != 2 or wrong_entry.stdout:
        raise AssertionError("custom binary accepted a non-invoke entrypoint")

    engine = AsyncEngine(custom)
    capabilities = await engine.capabilities()
    assert capabilities["build"] == "custom-example"
    assert capabilities["protocols"] == [1] and capabilities["formula_schemas"] == [1]
    assert set(capabilities["operations"]) == {"capabilities", "validate", "explain", "run", "contract", "compile_text", "render_text", "atom_search", "measure"}
    assert capabilities["effects"] == ["pure"]
    assert exact_atom_keys(capabilities) == [V1, V2]
    for atom in capabilities["atoms"]:
        assert atom["inputs"] == {"n": "int64"} and atom["output"] == "int64"
        assert atom["effect"] == "pure" and not atom.get("capabilities")

    page = await engine.search_atoms(text="custom.", inputs={"n":"int64"}, output="int64", limit=1)
    assert page["total"] == 2 and page["next"] == V1
    assert page["atoms"][0]["version"] == "1.0.0"
    next_page = await engine.search_atoms(text="custom.", inputs={"n":"int64"}, output="int64", limit=1, after=page["next"])
    assert next_page["next"] is None and next_page["atoms"][0]["version"] == "2.0.0"

    hashes = []
    results = {}
    for key in (V1, V2):
        source = (
            "loom 1;\nformula custom_protocol_fixture;\ninput n: int64;\n"
            f"let observed = {key}(n = $inputs.n);\noutput result = $steps.observed;\n"
        )
        compiled = await engine.compile_text(source)
        assert compiled["formula"] == formula(key)
        recovered = await engine.render_text(compiled["formula"])
        assert recovered["plan_hash"] == compiled["plan_hash"] and key in recovered["source"]
        assert await engine.compile_text(recovered["source"]) == compiled
        validation = await engine.validate(formula(key), {"n": MAX_INT64})
        assert compiled["plan_hash"] == validation["plan_hash"]
        assert validation["valid"] and validation["inputs_checked"]
        hashes.append(validation["plan_hash"])
        got = []
        for n in (MAX_INT64, MIN_INT64):
            value = (await engine.run(formula(key), {"n": n}))["result"]
            assert type(value) is int and value == (n if key == V1 else -1 - n)
            got.append(value)
        results[key] = got
    assert all(len(value) == 64 for value in hashes) and hashes[0] != hashes[1]

    await expect_code(engine.run(formula(MISSING), {"n": 0}), "invalid_version")
    await expect_code(engine.run(formula(READ), {"n": 0}), "policy_denied")
    stats = await engine.measure(formula(V1), {"n": MAX_INT64})
    assert stats["native_calls"] == 1 and stats["step_budget_used"] == 1
    await expect_code(engine.measure(formula(READ), {"n": 0}), "policy_denied")
    stock_engine = AsyncEngine(stock)
    assert not any(key.startswith("custom.") for key in exact_atom_keys(await stock_engine.capabilities()))
    await expect_code(stock_engine.run(formula(V1), {"n": 0}), "invalid_version")
    await expect_code(stock_engine.render_text(formula(V1)), "invalid_version")

    print(json.dumps({
        "status": "passed",
        "protocol": 1,
        "installed_sdk": importlib.metadata.version("atomloom"),
        "versions": results,
        "distinct_plan_hashes": True,
        "unavailable_version": "invalid_version",
        "read_atom": "policy_denied",
        "stock_isolation": True,
    }))


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: verify.py CUSTOM_BINARY STOCK_BINARY")
    asyncio.run(main(sys.argv[1], sys.argv[2]))
