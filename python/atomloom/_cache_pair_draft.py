"""Strict receipt for compile-only CACHE-pair review from bytes sent on stdin."""

from dataclasses import dataclass, field
from hashlib import sha256
from typing import Literal

from . import EngineError, _PORT_NAME, _SHA256, _decode_strict_json

CACHE_PAIR_REPLY_LIMIT = 2 << 20
_SOURCE_LIMIT = 256 << 10
_OPERATIONS = frozenset({"csv.decode_typed@1.0.0", "object.get_int64@1.0.0"})
_FIELDS = frozenset({
    "schema", "status", "source_sha256", "source_plan_sha256", "draft_plan_sha256",
    "draft_sha256", "operation", "first", "second", "formula",
})
_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "limit", "conflict", "source_unavailable",
    "failed", "canceled", "engine_failed", "invalid_engine_response", "engine_unavailable",
    "deadline", "queue_deadline", "output_limit", "transport_failed",
})


@dataclass(frozen=True)
class CachePairDraftReport:
    schema: Literal[1]
    status: Literal["review_only"]
    source_sha256: str
    source_plan_sha256: str
    draft_plan_sha256: str
    draft_sha256: str
    operation: str
    first: str
    second: str
    formula: str = field(repr=False)


def cache_pair_args(source, source_sha256, plan_sha256, first, second):
    if (type(source) is not str or any(type(pin) is not str or not _SHA256.fullmatch(pin)
                                      for pin in (source_sha256, plan_sha256))
            or any(type(key) is not str or not _PORT_NAME.fullmatch(key) for key in (first, second))
            or first == second or not source or "\x00" in source):
        raise EngineError("invalid_input")
    if len(source) > _SOURCE_LIMIT:
        raise EngineError("limit")
    body = None
    try:
        body = source.encode("utf-8")
    except UnicodeError:
        pass
    if body is None:
        raise EngineError("invalid_input")
    if len(body) > _SOURCE_LIMIT:
        raise EngineError("limit")
    if sha256(body).hexdigest() != source_sha256:
        raise EngineError("conflict")
    return ["draft-cache-pair", "--profile", "v1", "--source-stdin", source_sha256,
            "--plan", plan_sha256, "--first", first, "--second", second], body


def cache_pair_error(exc):
    return EngineError(exc.code if type(exc.code) is str and exc.code in _CODES else "engine_failed")


def cache_pair_report(raw, source_sha256, plan_sha256, first, second):
    bad = EngineError("invalid_engine_response")
    if (type(raw) is not dict or raw.keys() != _FIELDS or type(raw["schema"]) is not int
            or raw["schema"] != 1 or raw["status"] != "review_only"
            or raw["source_sha256"] != source_sha256 or raw["source_plan_sha256"] != plan_sha256
            or raw["first"] != first or raw["second"] != second
            or any(type(raw[k]) is not str or not _SHA256.fullmatch(raw[k])
                   for k in ("draft_plan_sha256", "draft_sha256"))
            or raw["draft_plan_sha256"] == plan_sha256 or type(raw["operation"]) is not str
            or raw["operation"] not in _OPERATIONS):
        raise bad
    formula = raw["formula"]
    if type(formula) is not str or not 1 <= len(formula) <= _SOURCE_LIMIT or "\x00" in formula:
        raise bad
    document = None
    try:
        encoded = formula.encode("utf-8")
        if len(encoded) > _SOURCE_LIMIT or sha256(encoded).hexdigest() != raw["draft_sha256"]:
            raise bad
        document = _decode_strict_json(encoded)
    except (ValueError, UnicodeError, RecursionError):
        pass
    if type(document) is not dict or type(steps := document.get("steps")) is not list or not 2 <= len(steps) <= 256:
        raise bad
    controlled = []
    seen = set()
    for step in steps:
        if (type(step) is not dict or type(key := step.get("id")) is not str or not _PORT_NAME.fullmatch(key)
                or key in seen):
            raise bad
        seen.add(key)
        if "control" in step:
            if step["control"] != {"op": "cache"} or step.get("use") != raw["operation"]:
                raise bad
            controlled.append(key)
    if controlled != [first, second]:
        raise bad
    return CachePairDraftReport(**raw)
