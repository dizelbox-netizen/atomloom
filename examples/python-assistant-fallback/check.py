"""Exercise native and actual legacy continuation using an installed SDK."""
import asyncio
from dataclasses import replace
import hashlib
import os
from pathlib import Path
import shutil
import sys
import tempfile
from unittest import mock

# Import the trusted sibling reference only; the SDK is installed off-tree.
sys.path.insert(0,str(Path(__file__).resolve().parent))
import route as demo
import atomloom
from atomloom import AsyncEngine, EngineError

FIXTURE = {
    "before":[{"id":"persist","status":"open","revision":2},
              {"id":"reopen","status":"closed","revision":3}],
    "now":[{"id":"fresh","status":"open","revision":9223372036854775807},
           {"id":"persist","status":"open","revision":4},
           {"id":"reopen","status":"open","revision":9007199254740993},
           {"id":"closed","status":"closed","revision":0}],
}
ORACLE = {"count":2,"items":[{"id":"fresh","status":"open","revision":9223372036854775807},
                            {"id":"reopen","status":"open","revision":9007199254740993}]}


def require(ok,message):
    if not ok:
        raise SystemExit(message)


async def expect(code,awaitable):
    try:
        await awaitable
    except EngineError as exc:
        require(exc.code==code and exc.stage=="" and exc.node=="" and
                exc.__context__ is None and exc.__cause__ is None and "private-sentinel" not in str(exc),
                "Reference refused without a fixed redacted diagnostic")
    else:
        raise SystemExit("Reference failed to refuse unsafe branch")


class NoSpawn:
    def __init__(self, *_):
        raise SystemExit("A pre-dispatch decision tried to construct a native engine")


async def exercise(stock,formula,root):
    checkout_pin=hashlib.sha256(stock.read_bytes()).hexdigest()
    selected=root/"atomloom"
    configure=demo.Policy(root,checkout_pin,enabled=True,allow_legacy=True)
    choose=lambda policy=configure, engine=NoSpawn:demo.route(demo.TASK,FIXTURE,policy,formula,engine_cls=engine)
    off=await choose(replace(configure,enabled=False))
    missing=await choose()
    require(off=={"engine":"legacy","reason":"feature_disabled","result":ORACLE} and
            missing=={"engine":"legacy","reason":"engine_missing","result":ORACLE},
            "Legacy continuation returned the wrong exact result or reason")
    await expect("engine_missing",choose(replace(configure,allow_legacy=False)))
    await expect("feature_disabled",choose(replace(configure,enabled=False,allow_legacy=False)))
    await expect("unknown_task",demo.route("../other",FIXTURE,configure,formula,engine_cls=NoSpawn))
    invalid={**FIXTURE,"now":[{"id":"bad","status":"open","revision":True}]}
    await expect("invalid_input",demo.route(demo.TASK,invalid,configure,formula,engine_cls=NoSpawn))
    await expect("invalid_input",demo.route(demo.TASK,invalid,replace(configure,enabled=False),formula,engine_cls=NoSpawn))
    await expect("invalid_version",demo.route(demo.TASK,FIXTURE,configure,formula+b"\n",engine_cls=NoSpawn))
    await expect("invalid_runtime",choose(replace(configure,private_runtime=root/"missing-parent")))
    await expect("invalid_runtime",choose(replace(configure,private_runtime=Path("relative"))))
    await expect("invalid_runtime",choose(replace(configure,private_runtime=root/"nested"/"..")))
    alias=root/"nested"
    alias.symlink_to(root,target_is_directory=True)
    await expect("invalid_runtime",choose(replace(configure,private_runtime=alias)))
    alias.unlink()
    selected.symlink_to(root/"absent-target")
    await expect("invalid_runtime",choose())
    selected.unlink()
    selected.mkdir(mode=0o700)
    await expect("invalid_runtime",choose())
    selected.rmdir()
    shutil.copyfile(stock,selected)
    selected.chmod(0o600)
    await expect("invalid_runtime",choose())
    selected.chmod(0o100)
    await expect("invalid_runtime",choose())
    selected.chmod(0o700)
    await expect("runtime_changed",choose(replace(configure,binary_sha256="0"*64)))
    with mock.patch.object(demo, "legacy", side_effect=AssertionError("fallback must not run")), mock.patch.object(
            demo.os, "access", side_effect=PermissionError("private-sentinel-path")):
        await expect("invalid_runtime",choose())
    chosen=await choose(configure,AsyncEngine)
    require(chosen=={"engine":"native","result":ORACLE},"Native exact result deviated from independent oracle")

    # Failure after the SDK call starts never invokes legacy. Exercise the
    # real native plan pin and injected deterministic late boundaries.
    orig=demo.PLAN
    try:
        demo.PLAN="0"*64
        await expect("invalid_version",choose(configure,AsyncEngine))
    finally:
        demo.PLAN=orig

    class LateError:
        def __init__(self,_):pass
        async def run_pinned(self,*_,**__):
            raise EngineError(self.code,stage="private-sentinel-stage",node="private-sentinel-node") from OSError("private-sentinel-path")
    with mock.patch.object(demo,"legacy",side_effect=AssertionError("fallback must not run")):
        for code in ("engine_unavailable","deadline","policy_denied","transport_failed","private-sentinel-code"):
            LateError.code=code
            await expect(code if not code.startswith("private") else "engine_failed",choose(configure,LateError))
        class LatePath:
            def __init__(self,_):pass
            async def run_pinned(self,*_,**__):
                raise OSError("private-sentinel-path")
        await expect("engine_failed",choose(configure,LatePath))
    try:
        raise RuntimeError("private-sentinel-host-context")
    except RuntimeError:
        await expect("invalid_runtime",choose(replace(configure,private_runtime=Path("relative"))))
    class Canceled:
        def __init__(self,_):pass
        async def run_pinned(self,*_,**__):
            raise asyncio.CancelledError()
    try:
        await choose(configure,Canceled)
    except asyncio.CancelledError:
        pass
    else:
        raise SystemExit("Canceled native execution was incorrectly converted to fallback")
    class Wrong:
        def __init__(self,_):pass
        async def run_pinned(self,*_,**__):
            return {"items":[],"count":2}
    await expect("invalid_engine_response",choose(configure,Wrong))


def main():
    require(os.name=="posix" and len(sys.argv) in (2,3),"usage: check.py NATIVE_BINARY [REVIEWED_FORMULA]")
    stock=Path(sys.argv[1]).resolve(strict=True)
    here=Path(__file__).resolve().parent
    fixture=Path(sys.argv[2]) if len(sys.argv)==3 else here.parent/"new-open-items/flow.loom.json"
    require(Path(atomloom.__file__).resolve().is_relative_to(Path(sys.prefix).resolve()) and sys.prefix!=sys.base_prefix,
            "Use a clean venv with an installed SDK wheel")
    with tempfile.TemporaryDirectory(prefix="atomloom-legacy-continuation-") as d:
        asyncio.run(exercise(stock,fixture.read_bytes(),Path(d).resolve()))
    print("Installed SDK native and explicit pre-dispatch legacy continuation matched the exact independent oracle.")


if __name__=="__main__":
    main()
