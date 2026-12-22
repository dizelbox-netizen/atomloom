"""Select a trusted native formula for review without executing it."""

from __future__ import annotations

from copy import deepcopy
from dataclasses import dataclass
from hashlib import sha256
import json
from pathlib import Path
import re
from tempfile import TemporaryDirectory
from typing import Any, Literal, Mapping, Sequence

from . import (
    EngineError, _CONTRACT_KINDS, _contract_exact, _contract_report, _exact_json_int,
    _reject_json_number, _unique_json_object,
)
from .async_engine import AsyncEngine

__all__ = [
    "TypedGoal", "ReviewedFormula", "CandidateRejection", "ReviewedSelection",
    "ReviewedCandidate", "ReviewedShortlist", "ReviewedWorkspace",
    "inspect_reviewed_candidates", "select_reviewed", "prepare_reviewed_workspace",
]

_MAX_FORMULA_BYTES = 256 << 10
_MAX_INPUT_BYTES = 256 << 10
_MAX_CATALOG_BYTES = 1 << 20
_MAX_CATALOG = 16
_MAX_MATCHING = 4
_MAX_WORKSPACE_BYTES = 1 << 20
_MAX_PORTS = 128
_PORT = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_LABEL = re.compile(r"[A-Za-z][A-Za-z0-9_.-]{0,63}")
_PIN = re.compile(r"[a-f0-9]{64}")
_CURRENCY = re.compile(r"[A-Z]{3}")
_KINDS = frozenset(("bool", "string", "int64", "object", "array", "records", "money", "null"))
_CANDIDATE_ERRORS = frozenset(("invalid_input", "invalid_version", "policy_denied", "conflict", "limit"))
_INFRASTRUCTURE_ERRORS = frozenset((
    "deadline", "queue_deadline", "engine_unavailable", "transport_failed",
    "invalid_engine_response", "invalid_protocol", "request_mismatch",
    "output_limit", "canceled", "source_unavailable", "temporary",
))


@dataclass(frozen=True)
class TypedGoal:
    intent: str
    inputs: Mapping[str, str]
    outputs: Mapping[str, str]


@dataclass(frozen=True)
class ReviewedFormula:
    id: str
    intent: str
    inputs: Mapping[str, str]
    outputs: Mapping[str, str]
    formula_json: bytes
    source_sha256: str
    plan_sha256: str


@dataclass(frozen=True)
class CandidateRejection:
    formula_id: str
    reason: str


@dataclass(frozen=True)
class ReviewedSelection:
    status: Literal["review_candidate", "no_match", "ambiguous"]
    formula_id: str | None
    plan_sha256: str | None
    rejections: tuple[CandidateRejection, ...]


@dataclass(frozen=True)
class ReviewedCandidate:
    formula_id: str
    plan_sha256: str


@dataclass(frozen=True)
class ReviewedShortlist:
    candidates: tuple[ReviewedCandidate, ...]
    rejections: tuple[CandidateRejection, ...]


@dataclass(frozen=True)
class ReviewedWorkspace:
    formula_id: str
    plan_sha256: str
    workspace_sha256: str
    workspace_json: bytes


@dataclass(frozen=True)
class _Candidate:
    formula_id: str
    intent: str
    inputs: dict[str, str]
    outputs: dict[str, str]
    formula: dict[str, Any]
    source: bytes
    plan_sha256: str


def _matches_regex(value: Any, pattern: re.Pattern[str]) -> bool:
    return isinstance(value, str) and pattern.fullmatch(value) is not None


def _ports(value: Any, *, allow_empty: bool, code: str) -> dict[str, str]:
    if not isinstance(value, Mapping) or len(value) > _MAX_PORTS:
        raise EngineError(code)
    copied: dict[str, str] = {}
    for name, kind in value.items():
        if (len(copied) >= _MAX_PORTS or not _matches_regex(name, _PORT)
                or name in copied or not isinstance(kind, str) or kind not in _KINDS):
            raise EngineError(code)
        copied[name] = kind
    if not copied and not allow_empty:
        raise EngineError(code)
    return copied


def _decode(source: bytes, code: str) -> Any:
    try:
        return json.loads(
            source.decode("utf-8"), object_pairs_hook=_unique_json_object,
            parse_int=_exact_json_int, parse_float=_reject_json_number,
            parse_constant=_reject_json_number,
        )
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError(code) from None


def _input_fits(kind: str, value: Any) -> bool:
    if kind == "null":
        return value is None
    if kind == "int64":
        return type(value) is int
    if kind == "bool":
        return type(value) is bool
    if kind == "string":
        return type(value) is str
    if kind == "object":
        return type(value) is dict
    if kind == "array":
        return type(value) is list
    if kind == "records":
        return type(value) is list and all(type(row) is dict for row in value)
    if kind == "money":
        return (type(value) is dict and value.keys() == {"currency", "minor"}
                and _matches_regex(value["currency"], _CURRENCY) and type(value["minor"]) is int)
    return False


def _check_input_tree(value: Any) -> None:
    # Walk before encoding so a large caller object, an invalid nested key,
    # or a cycle cannot cause an unbounded intermediate serialization.
    pending = [(value, 0)]
    work = 1
    minimum_bytes = 0
    while pending:
        node, depth = pending.pop()
        if depth > 48:
            raise EngineError("limit")
        if type(node) is dict:
            work += 2 * len(node)
            if work > _MAX_INPUT_BYTES:
                raise EngineError("limit")
            minimum_bytes += 2 + max(0, len(node) - 1)
            for key, item in node.items():
                if type(key) is not str:
                    raise EngineError("invalid_input")
                minimum_bytes += len(key) + 3
                if minimum_bytes > _MAX_INPUT_BYTES:
                    raise EngineError("limit")
                pending.append((item, depth + 1))
        elif type(node) is list:
            work += len(node)
            if work > _MAX_INPUT_BYTES:
                raise EngineError("limit")
            minimum_bytes += 2 + max(0, len(node) - 1)
            pending.extend((item, depth + 1) for item in node)
        elif type(node) is str:
            minimum_bytes += len(node) + 2
        elif type(node) is int:
            if not -(1 << 63) <= node < (1 << 63):
                raise EngineError("invalid_input")
            minimum_bytes += len(str(node))
        elif type(node) is bool:
            minimum_bytes += 4
        elif node is None:
            minimum_bytes += 4
        else:
            raise EngineError("invalid_input")
        if minimum_bytes > _MAX_INPUT_BYTES:
            raise EngineError("limit")


def _input_bytes(value: Mapping[str, Any], ports: dict[str, str]) -> bytes:
    if not isinstance(value, Mapping) or len(value) != len(ports):
        raise EngineError("invalid_input")
    try:
        native = dict(value)
        _check_input_tree(native)
        chunks = json.JSONEncoder(
            ensure_ascii=False, allow_nan=False, separators=(",", ":"),
        ).iterencode(native)
        encoded = bytearray()
        for chunk in chunks:
            part = chunk.encode("utf-8")
            if len(part) > _MAX_INPUT_BYTES - len(encoded):
                raise EngineError("limit")
            encoded.extend(part)
        raw = bytes(encoded)
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    snapshot = _decode(raw, "invalid_input")
    if (type(snapshot) is not dict or snapshot.keys() != ports.keys()
            or any(not _input_fits(kind, snapshot[name]) for name, kind in ports.items())):
        raise EngineError("invalid_input")
    return raw


def _freeze_catalog(catalog: Sequence[ReviewedFormula]) -> list[_Candidate]:
    if isinstance(catalog, (str, bytes)) or not isinstance(catalog, Sequence):
        raise EngineError("invalid_catalog")
    if len(catalog) > _MAX_CATALOG:
        raise EngineError("limit")
    total = 0
    ids: set[str] = set()
    frozen: list[_Candidate] = []
    for entry in catalog:
        if len(frozen) >= _MAX_CATALOG:
            raise EngineError("limit")
        if (not isinstance(entry, ReviewedFormula) or not _matches_regex(entry.id, _LABEL)
                or entry.id in ids or not _matches_regex(entry.intent, _LABEL)
                or not _matches_regex(entry.source_sha256, _PIN)
                or not _matches_regex(entry.plan_sha256, _PIN)
                or type(entry.formula_json) is not bytes):
            raise EngineError("invalid_catalog")
        raw = entry.formula_json
        total += len(raw)
        if len(raw) > _MAX_FORMULA_BYTES or total > _MAX_CATALOG_BYTES:
            raise EngineError("limit")
        if sha256(raw).hexdigest() != entry.source_sha256:
            raise EngineError("invalid_catalog")
        inputs = _ports(entry.inputs, allow_empty=True, code="invalid_catalog")
        outputs = _ports(entry.outputs, allow_empty=False, code="invalid_catalog")
        formula = _decode(raw, "invalid_catalog")
        if (type(formula) is not dict or type(formula.get("inputs")) is not dict
                or formula["inputs"] != inputs):
            raise EngineError("invalid_catalog")
        ids.add(entry.id)
        frozen.append(_Candidate(entry.id, entry.intent, inputs, outputs, formula, raw, entry.plan_sha256))
    return frozen


def _engine_rejection(error: EngineError) -> str:
    if error.code in _CANDIDATE_ERRORS:
        return error.code
    # Engine diagnostic text is not part of a reviewed selection.
    code = error.code if error.code in _INFRASTRUCTURE_ERRORS else "engine_failed"
    raise EngineError(code) from None


async def inspect_reviewed_candidates(
    engine: AsyncEngine, catalog: Sequence[ReviewedFormula], goal: TypedGoal,
    inputs: Mapping[str, Any],
) -> ReviewedShortlist:
    """Inspect exact reviewed candidates and return metadata only, never execute.

    All entries must be from the trusted host's catalog. The same matching,
    request bounds and native compile-only preflight as select_reviewed apply.
    """
    if not isinstance(goal, TypedGoal) or not _matches_regex(goal.intent, _LABEL):
        raise EngineError("invalid_input")
    goal_inputs = _ports(goal.inputs, allow_empty=True, code="invalid_input")
    goal_outputs = _ports(goal.outputs, allow_empty=False, code="invalid_input")
    snapshot = _input_bytes(inputs, goal_inputs)
    matched = sorted(
        (entry for entry in _freeze_catalog(catalog)
         if entry.intent == goal.intent and entry.inputs == goal_inputs and entry.outputs == goal_outputs),
        key=lambda entry: entry.formula_id,
    )
    if len(matched) > _MAX_MATCHING:
        raise EngineError("limit")

    accepted: list[_Candidate] = []
    rejected: list[CandidateRejection] = []
    for entry in matched:
        try:
            validation = await engine.validate(deepcopy(entry.formula), _decode(snapshot, "invalid_input"))
            if (not isinstance(validation, dict) or validation.get("valid") is not True
                    or validation.get("inputs_checked") is not True
                    or not _matches_regex(validation.get("plan_hash"), _PIN)):
                raise EngineError("invalid_engine_response")
            if validation["plan_hash"] != entry.plan_sha256:
                rejected.append(CandidateRejection(entry.formula_id, "plan_drift"))
                continue
            plan = await engine.explain(deepcopy(entry.formula))
        except EngineError as exc:
            rejected.append(CandidateRejection(entry.formula_id, _engine_rejection(exc)))
            continue
        if not isinstance(plan, dict) or plan.get("hash") != validation["plan_hash"]:
            raise EngineError("invalid_engine_response")
        outputs = _ports(plan.get("outputs"), allow_empty=False, code="invalid_engine_response")
        if outputs != entry.outputs:
            rejected.append(CandidateRejection(entry.formula_id, "output_contract_mismatch"))
            continue
        accepted.append(entry)

    return ReviewedShortlist(
        tuple(ReviewedCandidate(entry.formula_id, entry.plan_sha256) for entry in accepted),
        tuple(rejected),
    )


async def select_reviewed(
    engine: AsyncEngine, catalog: Sequence[ReviewedFormula], goal: TypedGoal,
    inputs: Mapping[str, Any],
) -> ReviewedSelection:
    """Check exact reviewed candidates without running or approving one.

    One verified candidate yields review metadata, none yields no_match, and
    multiple verified candidates remain ambiguous.
    """
    report = await inspect_reviewed_candidates(engine, catalog, goal, inputs)
    if not report.candidates:
        return ReviewedSelection("no_match", None, None, report.rejections)
    if len(report.candidates) != 1:
        return ReviewedSelection("ambiguous", None, None, report.rejections)
    chosen = report.candidates[0]
    return ReviewedSelection("review_candidate", chosen.formula_id, chosen.plan_sha256, report.rejections)


async def prepare_reviewed_workspace(
    engine: AsyncEngine, catalog: Sequence[ReviewedFormula], goal: TypedGoal,
    inputs: Mapping[str, Any], *, choice: ReviewedCandidate,
) -> ReviewedWorkspace:
    """Check one explicit ID and plan pin, then return editable v1 workspace bytes.

    The caller supplies a trusted catalog, native CLI and typed sample. No formula
    is run, approved, promoted or saved to a destination. The workspace contains
    the source and sample, unlike the metadata-only shortlist.
    """
    if (not isinstance(goal, TypedGoal) or not _matches_regex(goal.intent, _LABEL)
            or not isinstance(choice, ReviewedCandidate)
            or not _matches_regex(choice.formula_id, _LABEL)
            or not _matches_regex(choice.plan_sha256, _PIN)):
        raise EngineError("invalid_input")
    goal_inputs = _ports(goal.inputs, allow_empty=True, code="invalid_input")
    goal_outputs = _ports(goal.outputs, allow_empty=False, code="invalid_input")
    snapshot = _input_bytes(inputs, goal_inputs)
    candidate = next((entry for entry in _freeze_catalog(catalog)
                      if entry.formula_id == choice.formula_id and entry.intent == goal.intent
                      and entry.inputs == goal_inputs and entry.outputs == goal_outputs), None)
    if candidate is None:
        raise EngineError("invalid_input")
    if candidate.plan_sha256 != choice.plan_sha256:
        raise EngineError("conflict")

    workspace = json.dumps({
        "format": "atomloom.studio.workspace", "version": 1,
        "formula": candidate.source.decode("utf-8"), "inputs": snapshot.decode("utf-8"),
    }, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if len(workspace) > _MAX_WORKSPACE_BYTES:
        raise EngineError("limit")
    digest = sha256(workspace).hexdigest()
    try:
        with TemporaryDirectory(prefix="atomloom-review-") as tmp:
            path = Path(tmp) / "workspace.json"
            path.write_bytes(workspace)
            report = _contract_report(await engine.check_workspace(path, expect_workspace=digest))
    except EngineError as exc:
        raise EngineError(_engine_rejection(exc)) from None
    except OSError:
        raise EngineError("temporary") from None

    if report["plan_hash"] != candidate.plan_sha256:
        raise EngineError("conflict")
    schemas = dict(zip(("bool", "string", "null", "array", "object", "int64", "records", "money"),
                       _CONTRACT_KINDS, strict=True))
    for key, ports in (("input_schema", goal_inputs), ("output_schema", goal_outputs)):
        if not _contract_exact(report[key]["properties"], {name: schemas[kind] for name, kind in ports.items()}):
            raise EngineError("conflict")
    return ReviewedWorkspace(candidate.formula_id, candidate.plan_sha256, digest, workspace)
