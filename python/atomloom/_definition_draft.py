"""Exact detached editable definition returned by the stock CLI."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal

from . import EngineError, _SHA256, _decode_strict_json, _local_path, _operation_key
from ._bounded_cli import _NATIVE_ERRORS
from ._formula_replay import replay_formula_error

DEFINITION_REPLY_LIMIT = 2 << 20
_FORMULA_LIMIT = 256 << 10
_FIELDS = {"schema", "status", "formula", "operation", "source_sha256",
           "entry_plan_sha256", "definition_plan_sha256"}


@dataclass(frozen=True)
class DefinitionDraft:
    schema: Literal[1]
    status: Literal["draft"]
    formula: str
    operation: str
    source_sha256: str
    entry_plan_sha256: str
    definition_plan_sha256: str


def definition_draft_args(source, expect_source, expect_entry_plan, operation, expect_definition_plan) -> list[str]:
    if (any(type(pin) is not str or not _SHA256.fullmatch(pin)
            for pin in (expect_source, expect_entry_plan, expect_definition_plan))
            or type(operation) is not str or not _operation_key(operation)):
        raise EngineError("invalid_input")
    try:
        path = os.fspath(source)
        if type(path) is not str or path == "-" or path.startswith("--"):
            raise ValueError
        absolute = _local_path(path)
        if len(os.fsencode(absolute)) > 4096:
            raise ValueError
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return ["definition-draft", "--profile", "v1", "--source", absolute, expect_source,
            "--entry-plan", expect_entry_plan, "--operation", operation,
            "--definition-plan", expect_definition_plan]


def definition_draft_report(raw: bytes, source: str, entry: str, operation: str, selected: str) -> DefinitionDraft:
    bad = EngineError("invalid_engine_response")
    obj = None
    try:
        if (type(raw) is bytes and len(raw) <= DEFINITION_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            obj = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    if (type(obj) is not dict or obj.keys() != _FIELDS or type(obj["schema"]) is not int
            or obj["schema"] != 1 or obj["status"] != "draft" or obj["operation"] != operation
            or obj["source_sha256"] != source or obj["entry_plan_sha256"] != entry
            or obj["definition_plan_sha256"] != selected):
        raise bad
    formula = obj["formula"]
    if (type(formula) is not str or not formula.startswith(("loom 1;\n", "loom bundle 1;\n"))
            or not formula.endswith("\n") or "\x00" in formula or len(formula) > _FORMULA_LIMIT):
        raise bad
    try:
        if len(formula.encode("utf-8")) > _FORMULA_LIMIT:
            raise bad
    except UnicodeError:
        raise bad from None
    return DefinitionDraft(**obj)


def definition_draft_response(code: int, stdout: bytes, stderr: bytes, *binding: str) -> DefinitionDraft:
    if code:
        obj = None
        try:
            obj = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = obj.get("code") if type(obj) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return definition_draft_report(stdout, *binding)


def recheck_definition_plan(draft: DefinitionDraft, plan: object) -> DefinitionDraft:
    if type(plan) is not str or plan != draft.definition_plan_sha256:
        raise EngineError("invalid_engine_response")
    return draft


def definition_recheck_error(exc: EngineError) -> EngineError:
    # A syntax/admission refusal here concerns engine-produced source, not
    # the caller's separately pinned input. Keep transient transport codes.
    if exc.code in {"invalid_input", "invalid_version", "policy_denied", "conflict"}:
        return EngineError("invalid_engine_response")
    return replay_formula_error(exc)
