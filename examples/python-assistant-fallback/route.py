"""A closed, offline reference for one native/legacy assistant task."""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
from contextlib import contextmanager
from dataclasses import dataclass
from typing import Any

from atomloom import AsyncEngine, EngineError


TASK = "new-open-items"
PLAN = "11f90d463b86ee3e0b69e18cfa31fb762ba0fbae424ea056fbeb946a63550914"
FORMULA = "f0ff778bb5bb06c0820a588aee0652c5ea5deec1c13d8f16f2d34dd9b918df46"
MAX_RUNTIME = 64 << 20
ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9_-]{0,63}\Z")
PIN = re.compile(r"[0-9a-f]{64}\Z")
NATIVE_FAILURES = frozenset({
    "invalid_version", "engine_unavailable", "deadline", "queue_deadline",
    "policy_denied", "transport_failed", "engine_failed",
    "invalid_engine_response", "invalid_input", "limit", "conflict", "canceled",
})



@dataclass(frozen=True)
class Policy:
    private_runtime: Path
    binary_sha256: str
    enabled: bool
    allow_legacy: bool


def raise_clean(error: EngineError):
    # A host can call this route while handling its own error. Clear any
    # ambient exception context as well as intentionally discarded child errors.
    try:
        raise error
    except EngineError as clean:
        clean.__cause__ = None
        clean.__context__ = None
        raise


def reject(code: str):
    raise_clean(EngineError(code))


def rows(value: Any) -> list[dict]:
    if type(value) is not list or len(value) > 128:
        reject("invalid_input")
    out, seen = [], set()
    for row in value:
        if type(row) is not dict or set(row) != {"id", "status", "revision"}:
            reject("invalid_input")
        name, status, rev = row["id"], row["status"], row["revision"]
        if (type(name) is not str or not ID.fullmatch(name) or name in seen
                or type(status) is not str or status not in ("open", "closed")
                or type(rev) is not int or not -(1 << 63) <= rev < (1 << 63)):
            reject("invalid_input")
        seen.add(name)
        out.append({"id":name, "status":status, "revision":rev})
    return out


def snapshot(value: Any) -> dict:
    if type(value) is not dict or set(value) != {"before", "now"}:
        reject("invalid_input")
    return {"before":rows(value["before"]), "now":rows(value["now"])}


def legacy(data: dict) -> dict:
    prior = {row["id"] for row in data["before"] if row["status"] == "open"}
    items = [row for row in data["now"] if row["status"] == "open" and row["id"] not in prior]
    return {"items":items,"count":len(items)}


def stamp(st: os.stat_result) -> tuple:
    return (st.st_dev,st.st_ino,st.st_mode,st.st_uid,st.st_size,st.st_mtime_ns,st.st_ctime_ns)


@contextmanager
def directory_fd(directory: Path, flags: int):
    fd = os.open(directory, flags | os.O_DIRECTORY)
    try:
        yield fd
    finally:
        os.close(fd)


def runtime(policy: Policy) -> Path | None:
    """None means no exact entry in a known, previously checked private directory."""
    directory = policy.private_runtime
    flags = os.O_RDONLY | os.O_NOFOLLOW
    try:
        # Refuse missing/invalid ancestors and symlink aliases. This reference
        # intentionally does not discover a different binary using PATH.
        if directory.resolve(strict=True) != directory:
            reject("invalid_runtime")
        with directory_fd(directory, flags) as fd:
            root = os.fstat(fd)
            if (root.st_uid != os.geteuid() or root.st_mode & 0o077
                    or root.st_mode & 0o500 != 0o500):
                reject("invalid_runtime")
            initial = None
            try:
                initial = os.stat("atomloom", dir_fd=fd, follow_symlinks=False)
            except FileNotFoundError:
                pass
            if initial is None:
                if stamp(os.lstat(directory)) != stamp(root):
                    reject("invalid_runtime")
                return None
            if (not stat.S_ISREG(initial.st_mode) or not initial.st_mode & stat.S_IXUSR
                    or initial.st_uid != os.geteuid() or initial.st_mode & 0o022
                    or not initial.st_mode & stat.S_IRUSR
                    or not 0 < initial.st_size <= MAX_RUNTIME):
                reject("invalid_runtime")
            exe = directory/"atomloom"
            if not os.access(exe,os.X_OK):
                reject("invalid_runtime")
            # An ENOENT at or after open/stat, after existence was observed,
            # is a runtime change, never the pre-dispatch absent classification.
            with os.fdopen(os.open("atomloom", flags | os.O_NONBLOCK, dir_fd=fd),"rb") as handle:
                if stamp(os.fstat(handle.fileno())) != stamp(initial):
                    reject("invalid_runtime")
                h = hashlib.sha256()
                remaining = initial.st_size
                while remaining:
                    block = handle.read(min(remaining,1 << 16))
                    if not block:
                        reject("invalid_runtime")
                    h.update(block)
                    remaining -= len(block)
                if handle.read(1) or stamp(os.fstat(handle.fileno())) != stamp(initial):
                    reject("invalid_runtime")
            if h.hexdigest() != policy.binary_sha256:
                reject("runtime_changed")
            if stamp(os.stat("atomloom",dir_fd=fd,follow_symlinks=False))!=stamp(initial):
                reject("invalid_runtime")
            return exe
    except OSError:
        failure = EngineError("invalid_runtime")
    raise_clean(failure)


async def route(task: Any, inputs: Any, policy: Policy, formula: bytes, *,
                engine_cls=AsyncEngine) -> dict:
    if type(task) is not str or task != TASK:
        reject("unknown_task")
    data = snapshot(inputs)
    if (type(policy) is not Policy or type(policy.enabled) is not bool or type(policy.allow_legacy) is not bool
            or not isinstance(policy.private_runtime,Path) or not policy.private_runtime.is_absolute()
            or ".." in policy.private_runtime.parts or type(policy.binary_sha256) is not str
            or not PIN.fullmatch(policy.binary_sha256)):
        reject("invalid_runtime")
    if type(formula) is not bytes or not 0<len(formula)<=8192 or hashlib.sha256(formula).hexdigest()!=FORMULA:
        reject("invalid_version")
    if not policy.enabled:
        reason="feature_disabled"
    else:
        exe=runtime(policy)
        if exe is not None:
            # From here on no exception or rejected output can enter the legacy
            # route. The native engine checks the independently reviewed plan.
            failure = None
            try:
                result = await engine_cls(exe).run_pinned(json.loads(formula), data, expect_plan=PLAN)
            except EngineError as exc:
                code = exc.code
                failure = EngineError(code if type(code) is str and code in NATIVE_FAILURES else "engine_failed")
            except Exception:
                # Do not surface unexpected transport exceptions, including
                # OSError paths. asyncio.CancelledError is not an Exception.
                failure = EngineError("engine_failed")
            if failure is not None:
                raise_clean(failure)
            if (type(result) is not dict or set(result)!={"items","count"}
                    or type(result["count"]) is not int or result["count"]<0
                    or type(result["items"]) is not list or result["count"]!=len(result["items"])):
                reject("invalid_engine_response")
            failure = None
            try:
                items = rows(result["items"])
            except EngineError:
                failure = EngineError("invalid_engine_response")
            if failure is not None:
                raise_clean(failure)
            return {"engine":"native","result":{"items":items,"count":result["count"]}}
        reason="engine_missing"
    if not policy.allow_legacy:
        reject(reason)
    return {"engine":"legacy","reason":reason,"result":legacy(data)}
