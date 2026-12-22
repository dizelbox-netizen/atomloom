"""Typed decoding for the compile-only local Arazzo CLI."""
from __future__ import annotations

import re
from typing import Any, Literal, TypedDict, cast

from . import EngineError, _SHA256, _decode_strict_json, _local_path

_ID = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_ALIAS = re.compile(r"\./[A-Za-z][A-Za-z0-9_-]{0,63}\.json")
_VERSION = re.compile(r"(?:0|[1-9][0-9]{0,8})(?:\.(?:0|[1-9][0-9]{0,8})){2}")


def _operation(value):
    if not isinstance(value, str):
        return False
    name, _, version = value.partition("@")
    return len(name) <= 128 and all(_ID.fullmatch(part) for part in name.split(".")) and bool(_VERSION.fullmatch(version))
_KINDS = {"bool", "string", "int64"}


class ArazzoImport(TypedDict):
    status: Literal["import_review_only"]
    workflow_id: str
    plan_hash: str
    arazzo_sha256: str
    source_sha256: str
    mapping_sha256: str
    document: dict[str, Any]


class ArazzoWorkspace(TypedDict):
    format: Literal["atomloom.studio.workspace"]
    version: Literal[1]
    formula: str
    inputs: str


def import_args(workflow, openapi, mapping, source_alias, workflow_id):
    if (not isinstance(source_alias, str) or not _ALIAS.fullmatch(source_alias)
            or not isinstance(workflow_id, str) or not _ID.fullmatch(workflow_id)):
        raise EngineError("invalid_input")
    return ["import-arazzo", *map(_local_path, (workflow, openapi, mapping)),
            "--source-alias", source_alias, "--workflow", workflow_id]


def workspace_args(workflow, openapi, mapping, source_alias, workflow_id, expect_plan, sample):
    if not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
        raise EngineError("invalid_input")
    return import_args(workflow, openapi, mapping, source_alias, workflow_id) + [
        "--expect-plan", expect_plan, "--workspace-inputs", _local_path(sample)]


def _literal_kind(value):
    if type(value) is bool:
        return "bool"
    if type(value) is int and -(1 << 63) <= value < (1 << 63):
        return "int64"
    if isinstance(value, str):
        return "string"
    return None


def _formula(value, workflow_id):
    if (not isinstance(value, dict) or value.keys() != {"schema", "name", "inputs", "steps", "outputs"}
            or type(value["schema"]) is not int or value["schema"] != 1 or value["name"] != workflow_id):
        return False
    ports, steps, out = (value[key] for key in ("inputs", "steps", "outputs"))
    if (not isinstance(ports, dict) or len(ports) > 16 or not isinstance(steps, list)
            or not 1 <= len(steps) <= 32 or not isinstance(out, dict) or not 1 <= len(out) <= 16
            or any(not _ID.fullmatch(k) or not isinstance(v, str) or v not in _KINDS for k, v in ports.items())):
        return False
    seen = set()
    prior = None
    for st in steps:
        fields = {"id", "use", "with"} | ({"depends_on"} if prior else set())
        if not isinstance(st, dict) or st.keys() != fields:
            return False
        id_, use, args = st["id"], st["use"], st["with"]
        if (not isinstance(id_, str) or not _ID.fullmatch(id_) or id_ in seen
                or not _operation(use)
                or not isinstance(args, dict) or len(args) > 16
                or prior and st["depends_on"] != [prior]):
            return False
        for k, binding in args.items():
            if not _ID.fullmatch(k) or not isinstance(binding, dict) or len(binding) != 1:
                return False
            if "ref" in binding:
                ref = binding["ref"]
                if not isinstance(ref, str) or not (
                    ref.startswith("inputs.") and ref[7:] in ports
                    or ref.startswith("steps.") and ref[6:] in seen
                ):
                    return False
            elif "value" not in binding or _literal_kind(binding["value"]) is None:
                return False
        seen.add(id_)
        prior = id_
    return all(_ID.fullmatch(k) and isinstance(v, dict) and v.keys() == {"ref"}
               and isinstance(v["ref"], str) and v["ref"].startswith("steps.")
               and v["ref"][6:] in seen for k, v in out.items())


def import_report(data, workflow_id) -> ArazzoImport:
    if (not isinstance(data, dict) or data.keys() != {
        "status", "workflow_id", "plan_hash", "arazzo_sha256", "source_sha256", "mapping_sha256", "document"}
            or data["status"] != "import_review_only" or data["workflow_id"] != workflow_id
            or any(not isinstance(data[k], str) or not _SHA256.fullmatch(data[k])
                   for k in ("plan_hash", "arazzo_sha256", "source_sha256", "mapping_sha256"))
            or not _formula(data["document"], workflow_id)):
        raise EngineError("invalid_engine_response")
    return cast(ArazzoImport, data)


def workspace_report(data, workflow_id) -> ArazzoWorkspace:
    if (not isinstance(data, dict) or data.keys() != {"format", "version", "formula", "inputs"}
            or data["format"] != "atomloom.studio.workspace"
            or type(data["version"]) is not int or data["version"] != 1
            or any(not isinstance(data[k], str) for k in ("formula", "inputs"))):
        raise EngineError("invalid_engine_response")
    try:
        form, sample = (v.encode("utf-8") for v in (data["formula"], data["inputs"]))
        if len(form) > 256 << 10 or len(sample) > 256 << 10:
            raise ValueError("size")
        document, bindings = _decode_strict_json(form), _decode_strict_json(sample)
        if (not _formula(document, workflow_id) or not isinstance(bindings, dict)
                or bindings.keys() != document["inputs"].keys()
                or any(_literal_kind(v) != document["inputs"][k] for k, v in bindings.items())):
            raise ValueError("types")
    except (ValueError, UnicodeError, RecursionError) as exc:
        raise EngineError("invalid_engine_response") from exc
    return cast(ArazzoWorkspace, data)
