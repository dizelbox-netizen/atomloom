"""Closed metadata for exactly one named definition of a pinned local bundle."""
from __future__ import annotations

from dataclasses import dataclass
import os
from types import MappingProxyType
from typing import Any, Literal, Mapping

from . import EngineError, _PORT_NAME, _SHA256, _contract_report, _decode_strict_json, _local_path, _operation_key
from ._bounded_cli import _NATIVE_ERRORS

DEFINITION_CONTRACT_LIMIT = 256 << 10


@dataclass(frozen=True)
class NamedFormulaContract:
    contract_version: Literal[1]
    formula: str
    plan_hash: str
    input_schema: Mapping[str, Any]
    output_schema: Mapping[str, Any]


@dataclass(frozen=True)
class NamedDefinitionContract:
    schema: Literal[1]
    bundle_sha256: str
    entry_plan_sha256: str
    operation: str
    contract: NamedFormulaContract


def definition_contract_args(bundle, expected_bundle, expected_entry, operation) -> list[str]:
    if (any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in (expected_bundle, expected_entry))
            or type(operation) is not str or not _operation_key(operation)):
        raise EngineError("invalid_input")
    try:
        source = os.fspath(bundle)
        if type(source) is not str or source == "-" or source.startswith("--"):
            raise ValueError
        path = _local_path(source)
        if len(os.fsencode(path)) > 4096:
            raise ValueError
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return ["definition-contract", "--profile", "v1", "--bundle", path, expected_bundle,
            "--entry-plan", expected_entry, "--operation", operation]


def _freeze(value):
    if type(value) is dict:
        return MappingProxyType({key: _freeze(item) for key, item in value.items()})
    if type(value) is list:
        return tuple(_freeze(item) for item in value)
    return value


def definition_contract_report(raw: bytes, bundle: str, entry: str, op: str) -> NamedDefinitionContract:
    report = None
    try:
        if (type(raw) is bytes and len(raw) <= DEFINITION_CONTRACT_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            report = _decode_strict_json(raw[:-1])
    except (UnicodeError, ValueError, RecursionError):
        pass
    if (type(report) is not dict or report.keys() != {
            "schema", "bundle_sha256", "entry_plan_sha256", "operation", "contract",
    } or type(report["schema"]) is not int or report["schema"] != 1 or report["bundle_sha256"] != bundle
            or report["entry_plan_sha256"] != entry or report["operation"] != op):
        raise EngineError("invalid_engine_response")
    contract = _contract_report(report["contract"])
    if not _PORT_NAME.fullmatch(contract["formula"]):
        raise EngineError("invalid_engine_response")
    typed = NamedFormulaContract(
        1, contract["formula"], contract["plan_hash"],
        _freeze(contract["input_schema"]), _freeze(contract["output_schema"]),
    )
    return NamedDefinitionContract(1, bundle, entry, op, typed)


def definition_contract_response(code: int, stdout: bytes, stderr: bytes, *pins: str) -> NamedDefinitionContract:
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
    return definition_contract_report(stdout, *pins)
