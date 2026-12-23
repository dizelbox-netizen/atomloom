"""Closed, compile-only Lab literal candidate evidence from a trusted stock CLI."""
from __future__ import annotations

from dataclasses import dataclass
from hashlib import sha256
import os
import stat
from typing import Literal

from . import EngineError, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS
from ._int_literal_grid import _int, _object, _pin

LITERAL_REPLY_LIMIT = 64 << 10
_GOAL_LIMIT = 16 << 10


@dataclass(frozen=True, slots=True)
class LiteralCandidate:
    id: str
    formula_sha256: str
    plan_sha256: str
    formula_json: bytes
    operations: tuple[str, ...]


@dataclass(frozen=True, slots=True)
class LiteralCandidateReport:
    schema: Literal[1]
    goal_sha256: str
    catalog_sha256: str
    search_states: int
    candidates: tuple[LiteralCandidate, ...]


def _text(value, limit=256):
    if type(value) is not str:
        return False
    try:
        return 0 < len(value.encode("utf-8")) <= limit
    except UnicodeError:
        return False


def _scalar(value):
    return (type(value) is bool or _int(value, -(1 << 63), (1 << 63) - 1)
            or type(value) is str and (value == "" or _text(value)))


def _equal(a, b):
    return type(a) is type(b) and a == b


def literal_candidate_args(profile, goal, expect_goal, expect_catalog):
    """Pin and bound the precise request independently before invoking CLI."""
    if not _pin(expect_goal) or expect_catalog is not None and not _pin(expect_catalog):
        raise EngineError("invalid_input")
    try:
        name = os.fspath(goal)
        if type(name) is not str or name == "-" or name.startswith("--"):
            raise ValueError
        path = _local_path(name)
        if len(os.fsencode(path)) > 4096:
            raise ValueError
        fd = os.open(path, os.O_RDONLY | getattr(os, "O_NONBLOCK", 0))
        with os.fdopen(fd, "rb") as stream:
            if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
                raise ValueError
            raw = stream.read(_GOAL_LIMIT + 1)
        if len(raw) > _GOAL_LIMIT:
            raise EngineError("limit")
        if sha256(raw).hexdigest() != expect_goal:
            raise EngineError("conflict")
        g = _decode_strict_json(raw)
        is_chain = profile == "chain"
        depth = "max_depth" if is_chain else "max_calls"
        port = "input" if is_chain else "inputs"
        if not _object(g, {"schema", port, "output", "allow", "literals", depth,
                           "max_states", "max_candidates"}) or not _int(g["schema"], 1, 1):
            raise ValueError
        for field, cap in ((depth, 3), ("max_states", 4096), ("max_candidates", 8)):
            if type(g[field]) is int and g[field] > cap:
                raise EngineError("limit")
            if not _int(g[field], 1, cap):
                raise ValueError
        for field, cap in (("allow", 12), ("literals", 8 if is_chain else 4)):
            if type(g[field]) is not list or not g[field]:
                raise ValueError
            if len(g[field]) > cap:
                raise EngineError("limit")
        if not all(_text(x) for x in g["allow"]) or len(set(g["allow"])) != len(g["allow"]):
            raise ValueError
        inputs = {"value": g[port]} if is_chain else g[port]
        if type(inputs) is not dict or len(inputs) != (1 if is_chain else 2):
            raise ValueError
        # The stock Go compiler validates the complete kind/identifier grammar.
        if not all(_text(k) and _text(v) for k, v in inputs.items()) or not _text(g["output"]):
            raise ValueError
        for l in g["literals"]:
            if not _object(l, {"kind", "value"}) or not _scalar(l["value"]):
                raise ValueError
            if l["kind"] != {str: "string", int: "int64", bool: "bool"}[type(l["value"])]:
                raise ValueError
    except EngineError:
        raise
    except (OSError, ValueError, TypeError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    return [f"literal-{profile}-candidates", path, "--expect-goal", expect_goal], g


def literal_candidate_report(raw, profile, goal, expect_goal, expect_catalog):
    bad = EngineError("invalid_engine_response")
    try:
        if (type(raw) is not bytes or len(raw) > LITERAL_REPLY_LIMIT or not raw.startswith(b"{")
                or not raw.endswith(b"}\n") or b"\n" in raw[:-1] or b"\r" in raw):
            raise bad
        data = _decode_strict_json(raw)
        if not _object(data, {"schema", "goal_sha256", "report"}) or not _int(data["schema"], 1, 1) or data["goal_sha256"] != expect_goal:
            raise bad
        r = data["report"]
        if (not _object(r, {"schema", "catalog_sha256", "search_states", "candidates"})
                or not _int(r["schema"], 1, 1) or not _pin(r["catalog_sha256"])
                or expect_catalog is not None and r["catalog_sha256"] != expect_catalog
                or not _int(r["search_states"], 1 if profile == "chain" else 0, goal["max_states"])
                or type(r["candidates"]) is not list or len(r["candidates"]) > goal["max_candidates"]):
            raise bad
        candidates = []
        plans = set()
        formulas = set()
        inputs = {"value": goal["input"]} if profile == "chain" else goal["inputs"]
        depth = goal["max_depth" if profile == "chain" else "max_calls"]
        pool = [x["value"] for x in goal["literals"]]
        for i, c in enumerate(r["candidates"], 1):
            if (not _object(c, {"id", "formula_sha256", "plan_sha256", "formula_json", "operations"})
                    or c["id"] != f"candidate{i}" or not _pin(c["formula_sha256"]) or not _pin(c["plan_sha256"])
                    or c["plan_sha256"] in plans or c["formula_sha256"] in formulas
                    or type(c["formula_json"]) is not str or type(c["operations"]) is not list
                    or not 1 <= len(c["operations"]) <= depth
                    or not all(type(op) is str and op in goal["allow"] for op in c["operations"])):
                raise bad
            exact = c["formula_json"].encode("utf-8")
            if not exact.startswith(b"{") or not exact.endswith(b"}") or sha256(exact).hexdigest() != c["formula_sha256"]:
                raise bad
            f = _decode_strict_json(exact)
            if (not _object(f, {"schema", "name", "inputs", "steps", "outputs"}) or not _int(f["schema"], 1, 1)
                    or f["name"] != f"literal_{profile}" or f["inputs"] != inputs
                    or type(f["steps"]) is not list or len(f["steps"]) != len(c["operations"])
                    or not _object(f["outputs"], {"result"})):
                raise bad
            refs = {"inputs." + k for k in inputs}
            literal_seen = []
            used_inputs = set()
            for j, (step, op) in enumerate(zip(f["steps"], c["operations"]), 1):
                if (not _object(step, {"id", "use", "with"}) or step["id"] != f"step{j}"
                        or step["use"] != op or type(step["with"]) is not dict or not 1 <= len(step["with"]) <= 2):
                    raise bad
                dynamic = []
                for port, expr in step["with"].items():
                    if not _text(port):
                        raise bad
                    if _object(expr, {"ref"}) and type(expr["ref"]) is str and expr["ref"] in refs:
                        dynamic.append(expr["ref"])
                        if expr["ref"].startswith("inputs."):
                            used_inputs.add(expr["ref"][7:])
                    elif _object(expr, {"value"}) and _scalar(expr["value"]) and any(_equal(expr["value"], x) for x in pool):
                        literal_seen.append(expr["value"])
                    else:
                        raise bad
                if profile == "chain" and dynamic != ["inputs.value" if j == 1 else f"steps.step{j-1}"]:
                    raise bad
                refs.add(f"steps.step{j}")
            if f["outputs"]["result"] != {"ref": f"steps.step{len(f['steps'])}"}:
                raise bad
            if profile == "expression" and (used_inputs != set(inputs) or not literal_seen
                    or not all(_equal(x, literal_seen[0]) for x in literal_seen)):
                raise bad
            plans.add(c["plan_sha256"])
            formulas.add(c["formula_sha256"])
            candidates.append(LiteralCandidate(c["id"], c["formula_sha256"], c["plan_sha256"], exact, tuple(c["operations"])))
        return LiteralCandidateReport(1, expect_goal, r["catalog_sha256"], r["search_states"], tuple(candidates))
    except (ValueError, TypeError, UnicodeError, RecursionError):
        raise bad from None


def literal_candidate_response(code, stdout, stderr, *args):
    if code:
        native = None
        try:
            data = _decode_strict_json(stderr)
            native = data.get("code") if type(data) is dict else None
        except (ValueError, UnicodeError, RecursionError):
            pass
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return literal_candidate_report(stdout, *args)
