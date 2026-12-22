"""Detach one locked portable JSON POST method as a private Studio Workspace."""
from __future__ import annotations

from . import EngineError, _decode_strict_json
from ._draft_workspace import DRAFT_WORKSPACE_LIMIT
from ._pinned_app_lock import _decoded, _operation, _pack_args, _path, _pin, _ROUTE

_SAMPLE_LIMIT = 256 << 10
_FORMULA_LIMIT = 256 << 10


def route_workspace_args(manifest, target, sample, lock, lock_pin, plan_pin, packs):
    if (not _pin(lock_pin) or not _pin(plan_pin)
            or type(target) is not str or len(target) > 200 or (target != "/" and not _ROUTE.fullmatch(target))
            or type(sample) is not bytes or not sample):
        raise EngineError("invalid_input")
    if len(sample) > _SAMPLE_LIMIT:
        raise EngineError("limit")
    try:
        candidate = _decode_strict_json(sample)
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    if type(candidate) is not dict:
        raise EngineError("invalid_input")
    pack_args, _ = _pack_args(packs)
    return [
        "app-route-workspace", _path(manifest), "POST", target, "--lock", _path(lock),
        "--lock-sha256", lock_pin, "--expect-plan", plan_pin, *pack_args,
    ]


def _formula(value):
    return (type(value) is dict and value.keys() == {"schema", "name", "inputs", "steps", "outputs"}
            and type(value["schema"]) is int and value["schema"] == 1
            and type(value["name"]) is str and bool(value["name"])
            and type(value["inputs"]) is dict and type(value["steps"]) is list and type(value["outputs"]) is dict)


def route_workspace_artifact(raw: bytes, sample: bytes) -> bytes:
    result = _decoded(raw, DRAFT_WORKSPACE_LIMIT)
    bad = EngineError("invalid_engine_response")
    if (type(result) is not dict or result.keys() != {"format", "version", "formula", "inputs"}
            or result["format"] != "atomloom.studio.workspace" or type(result["version"]) is not int
            or result["version"] != 1 or type(result["formula"]) is not str or type(result["inputs"]) is not str):
        raise bad
    try:
        formula = result["formula"].encode("utf-8")
        if not 0 < len(formula) <= _FORMULA_LIMIT or result["inputs"].encode("utf-8") != sample:
            raise bad
        doc = _decode_strict_json(formula)
    except (ValueError, UnicodeError, RecursionError):
        raise bad from None
    if _formula(doc) and len(doc["outputs"]) == 1:
        return raw
    if (type(doc) is dict and doc.keys() == {"schema", "entry", "definitions"}
            and type(doc["schema"]) is int and doc["schema"] == 1
            and _formula(doc["entry"]) and len(doc["entry"]["outputs"]) == 1
            and type(definitions := doc["definitions"]) is dict and 1 <= len(definitions) <= 24
            and all(_operation(key) and _formula(definition) for key, definition in definitions.items())):
        return raw
    raise bad
