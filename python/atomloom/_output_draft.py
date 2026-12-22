"""Strict detached receipt for compile-only extraction of one Loom output."""

from dataclasses import dataclass
import os
import re
from typing import Literal

from . import EngineError, _PORT_NAME, _SHA256, _local_path

_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "limit", "conflict",
    "source_unavailable", "failed", "canceled", "engine_failed", "invalid_engine_response",
    "engine_unavailable", "deadline", "queue_deadline", "output_limit", "transport_failed",
})
_KEYS = frozenset({
    "schema", "status", "formula", "source_sha256", "source_plan_sha256", "draft_plan_sha256",
    "output", "retained_steps", "removed_steps", "retained_inputs", "removed_inputs",
})
_FINAL_OUTPUT = re.compile(r"output ([A-Za-z][A-Za-z0-9_-]{0,63}) = \$steps\.[A-Za-z][A-Za-z0-9_-]{0,63};")


@dataclass(frozen=True)
class OutputDraft:
    schema: Literal[1]
    status: Literal["draft"]
    formula: str
    source_sha256: str
    source_plan_sha256: str
    draft_plan_sha256: str
    output: str
    retained_steps: int
    removed_steps: int
    retained_inputs: int
    removed_inputs: int


def output_draft_args(source, source_sha256, plan_sha256, output, name) -> list[str]:
    if (any(type(v) is not str or not _SHA256.fullmatch(v) for v in (source_sha256, plan_sha256))
            or any(type(v) is not str or not _PORT_NAME.fullmatch(v) for v in (output, name))):
        raise EngineError("invalid_input")
    try:
        local = os.fspath(source)
        # Reject an unqualified option-like operand and the conventional stdin
        # sentinel before making it absolute. Explicit ./- is a local file.
        if type(local) is not str or not local or local.startswith("-"):
            raise ValueError
        absolute = _local_path(local)
        if len(os.fsencode(absolute)) > 4096:
            raise ValueError
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return ["output-draft", "--profile", "v1", "--source", absolute, source_sha256,
            "--plan", plan_sha256, "--output", output, "--name", name]


def output_draft_error(exc: EngineError) -> EngineError:
    return EngineError(exc.code if type(exc.code) is str and exc.code in _CODES else "engine_failed")


def output_draft_report(raw: object, source_sha256: str, plan_sha256: str, output: str, name: str) -> OutputDraft:
    bad = EngineError("invalid_engine_response")
    if (type(raw) is not dict or raw.keys() != _KEYS or type(raw["schema"]) is not int
            or raw["schema"] != 1 or raw["status"] != "draft"
            or raw["source_sha256"] != source_sha256 or raw["source_plan_sha256"] != plan_sha256
            or raw["output"] != output or type(raw["draft_plan_sha256"]) is not str
            or not _SHA256.fullmatch(raw["draft_plan_sha256"]) or raw["draft_plan_sha256"] == plan_sha256):
        raise bad
    for kept, removed, minimum, limit in (("retained_steps", "removed_steps", 1, 1024),
                                          ("retained_inputs", "removed_inputs", 0, 128)):
        if (type(raw[kept]) is not int or type(raw[removed]) is not int or raw[kept] < minimum
                or raw[removed] < 0 or raw[kept] + raw[removed] > limit):
            raise bad
    formula = raw["formula"]
    if (type(formula) is not str or len(formula) > 1 << 20 or "\x00" in formula
            or not formula.startswith(f"loom 1;\nformula {name};\n") or not formula.endswith("\n")):
        raise bad
    try:
        if len(formula.encode("utf-8")) > 1 << 20:
            raise bad
    except UnicodeError:
        raise bad from None
    line = formula[:-1].rsplit("\n", 1)[-1]
    tail = _FINAL_OUTPUT.fullmatch(line)
    if not tail or tail[1] != output:
        raise bad
    return OutputDraft(**raw)
