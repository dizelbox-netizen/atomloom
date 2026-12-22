"""Read only ordinal metadata from the pinned, pure stock blind-relation audit."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

DRAFT_RELATIONS_REPLY_LIMIT = 16 << 10
_Status = Literal["pass", "mismatch", "incomplete"]


@dataclass(frozen=True)
class DraftRelationPair:
    pair: int
    status: _Status


@dataclass(frozen=True)
class DraftRelationCandidate:
    candidate: int
    passed: int
    mismatch: int
    incomplete: int
    results: tuple[DraftRelationPair, ...]
    native_calls: int | None


@dataclass(frozen=True)
class DraftRelationReport:
    schema: Literal[1]
    status: Literal["blind_relations"]
    pairs: int
    comparable: bool
    candidates: tuple[DraftRelationCandidate, ...]


def draft_relation_args(contract, policy, roster, blind, policy_pin, roster_pin, blind_pin) -> list[str]:
    if any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in (policy_pin,roster_pin,blind_pin)):
        raise EngineError("invalid_input")
    try:
        local = []
        for value in (contract,policy,roster,blind):
            name = os.fspath(value)
            if type(name) is not str or name == "-" or name.startswith("--"):
                raise ValueError
            path = _local_path(name)
            if len(os.fsencode(path)) > 4096:
                raise ValueError
            local.append(path)
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return ["audit-draft-relations",local[0],local[1],policy_pin,local[2],roster_pin,local[3],blind_pin]


def _count(v, lower: int, upper: int) -> bool:
    return type(v) is int and lower <= v <= upper


def draft_relation_report(raw: bytes) -> DraftRelationReport:
    value = None
    try:
        if (type(raw) is bytes and len(raw) <= DRAFT_RELATIONS_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            value = _decode_strict_json(raw[:-1])
    except (UnicodeError, ValueError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    if (type(value) is not dict or value.keys() != {"schema","status","pairs","comparable","candidates"}
            or type(value["schema"]) is not int or value["schema"] != 1 or value["status"] != "blind_relations"
            or not _count(pairs := value["pairs"],1,12) or type(comparable := value["comparable"]) is not bool
            or type(rows := value["candidates"]) is not list or not 2 <= len(rows) <= 4):
        raise bad
    candidates = []
    fields = {"candidate","passed","mismatch","incomplete","results"}
    if comparable:
        fields.add("native_calls")
    for ordinal,row in enumerate(rows,1):
        if (type(row) is not dict or row.keys() != fields or not _count(row["candidate"],ordinal,ordinal)
                or type(results := row["results"]) is not list or len(results) != pairs):
            raise bad
        tally = {"pass":0,"mismatch":0,"incomplete":0}
        outcomes = []
        for index,result in enumerate(results,1):
            if (type(result) is not dict or result.keys() != {"pair","status"}
                    or not _count(result["pair"],index,index)
                    or type(label := result["status"]) is not str or label not in tally):
                raise bad
            tally[label] += 1
            outcomes.append(DraftRelationPair(index,label))
        counts = (tally["pass"],tally["mismatch"],tally["incomplete"])
        if any(not _count(row[k],n,n) for k,n in zip(("passed","mismatch","incomplete"),counts)):
            raise bad
        native_calls = row.get("native_calls")
        if comparable and not _count(native_calls,0,pairs*2*128):
            raise bad
        candidates.append(DraftRelationCandidate(ordinal,*counts,tuple(outcomes),native_calls))
    if comparable != all(row.incomplete == 0 for row in candidates):
        raise bad
    return DraftRelationReport(1,"blind_relations",pairs,comparable,tuple(candidates))


def draft_relation_response(code: int, stdout: bytes, stderr: bytes) -> DraftRelationReport:
    if code:
        error = None
        try:
            error = _decode_strict_json(stderr)
        except (UnicodeError, ValueError, RecursionError):
            pass
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return draft_relation_report(stdout)
