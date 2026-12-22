"""Strict stock definition-import v1/v2 artifact boundary."""
from __future__ import annotations

from dataclasses import dataclass
from hashlib import sha256
import json
import os
import stat
from typing import Literal

from . import EngineError, _SHA256, _decode_strict_json, _local_path, _operation_key
from ._bounded_cli import _NATIVE_ERRORS
from ._definition_draft import DEFINITION_REPLY_LIMIT

_LIMIT = 256 << 10
_FIELDS = {"schema", "status", "formula", "operation", "bundle_sha256", "source_sha256",
           "entry_plan_sha256", "definition_plan_sha256"}


@dataclass(frozen=True)
class ImportedDefinitionDraft:
    schema: Literal[1]
    status: Literal["draft"]
    formula: str
    operation: str
    bundle_sha256: str
    source_sha256: str
    entry_plan_sha256: str
    definition_plan_sha256: str


def definition_import_args(bundle, definition, profile, bundle_pin, entry_pin, source_pin, child_pin, op):
    if (type(profile) is not str or profile not in ("v1", "v2") or type(op) is not str or not _operation_key(op)
            or any(type(pin) is not str or not _SHA256.fullmatch(pin)
                   for pin in (bundle_pin, entry_pin, source_pin, child_pin))):
        raise EngineError("invalid_input")
    paths = []
    try:
        for path in (bundle, definition):
            name = os.fspath(path)
            if type(name) is not str or name == "-" or name.startswith("--"):
                raise ValueError
            absolute = _local_path(name)
            if len(os.fsencode(absolute)) > 4096:
                raise ValueError
            paths.append(absolute)
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return ["definition-import", "--profile", profile, "--bundle", paths[0], bundle_pin,
            "--entry-plan", entry_pin, "--definition", paths[1], source_pin,
            "--definition-plan", child_pin, "--operation", op]


def _exact_source(path: str, pin: str) -> str:
    if os.name != "posix" or not hasattr(os, "O_NOFOLLOW"):
        raise EngineError("engine_unavailable")
    fd = None
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            raise EngineError("source_unavailable")
        if info.st_size > _LIMIT:
            raise EngineError("limit")
        with os.fdopen(fd, "rb") as reader:
            fd = None
            raw = reader.read(_LIMIT + 1)
    except OSError:
        raise EngineError("source_unavailable") from None
    finally:
        if fd is not None:
            os.close(fd)
    if len(raw) > _LIMIT:
        raise EngineError("limit")
    if sha256(raw).hexdigest() != pin:
        raise EngineError("conflict")
    try:
        return raw.decode("utf-8")
    except UnicodeError:
        raise EngineError("invalid_input") from None


def definition_import_sources(args: list[str]) -> tuple[str, str]:
    # Re-read only caller-owned and already-pinned source paths. Never trust a
    # race through the path or substitute the second read for native admission.
    return _exact_source(args[4], args[5]), _exact_source(args[9], args[10])


def definition_import_report(raw: bytes, bundle_pin, entry_pin, source_pin, child_pin, op) -> ImportedDefinitionDraft:
    value = None
    try:
        if (type(raw) is bytes and len(raw) <= DEFINITION_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            value = _decode_strict_json(raw[:-1])
    except (UnicodeError, ValueError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    if (type(value) is not dict or value.keys() != _FIELDS or type(value["schema"]) is not int or value["schema"] != 1
            or value["status"] != "draft" or value["bundle_sha256"] != bundle_pin
            or value["source_sha256"] != source_pin or value["entry_plan_sha256"] != entry_pin
            or value["definition_plan_sha256"] != child_pin or value["operation"] != op):
        raise bad
    formula = value["formula"]
    if type(formula) is not str or not formula.endswith("\n") or "\x00" in formula or len(formula) > _LIMIT:
        raise bad
    try:
        if len(formula.encode("utf-8")) > _LIMIT:
            raise bad
    except UnicodeError:
        raise bad from None
    return ImportedDefinitionDraft(**value)


def definition_import_response(code: int, stdout: bytes, stderr: bytes, *pins) -> ImportedDefinitionDraft:
    if code:
        obj = None
        try:
            obj = _decode_strict_json(stderr)
        except (UnicodeError, ValueError, RecursionError):
            pass
        status = obj.get("code") if type(obj) is dict else None
        raise EngineError(status if type(status) is str and status in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return definition_import_report(stdout, *pins)


def verify_definition_import_prefix(draft: ImportedDefinitionDraft, profile: str, target: str, source: str) -> None:
    if not draft.formula.startswith(target) or len(draft.formula) <= len(target):
        raise EngineError("invalid_engine_response")
    if profile == "v1" and draft.formula != target + "\ndef " + draft.operation + " {\n" + source + "\n}\n":
        raise EngineError("invalid_engine_response")


def imported_root_document(draft: ImportedDefinitionDraft, profile: str, target, source, result) -> dict:
    bad = EngineError("invalid_engine_response")
    if (target["plan_hash"] != draft.entry_plan_sha256 or source["plan_hash"] != draft.definition_plan_sha256
            or result["plan_hash"] != draft.entry_plan_sha256):
        raise bad
    target_doc, source_doc, new_doc = (item["formula"] for item in (target, source, result))
    bundle_keys = {"schema", "entry", "definitions"}
    if target_doc.keys() != bundle_keys or new_doc.keys() != bundle_keys:
        raise bad
    if profile == "v2":
        if source_doc.keys() != bundle_keys or not source_doc["definitions"]:
            raise bad
        helpers = source_doc["definitions"]
    else:
        if source_doc.keys() == bundle_keys:
            raise bad
        helpers = {}
    before = target_doc["definitions"]
    if before.keys() & helpers.keys() or draft.operation in before or draft.operation in helpers:
        raise bad
    definitions = dict(new_doc["definitions"])
    root = definitions.pop(draft.operation, None)
    if root is None:
        raise bad
    # Compare untouched raw declaration ASTs. The newly installed root is
    # independently recompiled below instead of assuming a raw AST equals a
    # compiler's canonical entry representation in every valid formula.
    expected = {"entry": target_doc["entry"], "definitions": {**before, **helpers}}
    actual = {"entry": new_doc["entry"], "definitions": definitions}
    # JSON comparison distinguishes booleans, integers, and floating-point
    # values despite Python equality considering e.g. False equal to 0.
    def exact(value):
        return json.dumps(value, sort_keys=True, ensure_ascii=True, allow_nan=False, separators=(",", ":"))
    try:
        if exact(actual) != exact(expected):
            raise bad
    except (TypeError, ValueError, RecursionError):
        raise bad from None
    return {"schema": 1, "entry": root, "definitions": definitions}
