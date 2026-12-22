"""Bounded export of the stock lock-pinned OpenAPI projection."""
from __future__ import annotations

import re

from . import EngineError
from ._pinned_app_lock import _decoded, _pack_args, _path, _pin, _port, _ROUTE

OPENAPI_REPLY_LIMIT = 4 << 20
_MIN, _MAX = -(1 << 63), (1 << 63) - 1
_ID = re.compile(r"(?:get|post)_[A-Za-z0-9_]+_[0-9a-f]{32}")
_MEDIA = ("application/json", "text/html", "text/plain")


def openapi_args(manifest, lock, lock_pin, operation_ids, packs):
    if not _pin(lock_pin) or type(operation_ids) is not bool:
        raise EngineError("invalid_input")
    pack_args, _ = _pack_args(packs)
    args = ["app-openapi", _path(manifest), "--lock", _path(lock), "--lock-sha256", lock_pin]
    if operation_ids:
        args.append("--operation-ids")
    return args + pack_args


def _closed(value, keys):
    return type(value) is dict and value.keys() == keys


def _schema(schema, depth=0):
    if depth > 8 or type(schema) is not dict:
        return False
    kind = schema.get("type")
    fields = set(schema)
    nullable = type(kind) is list
    if nullable:
        if len(kind) != 2 or kind[1] != "null" or kind[0] not in ("string", "boolean", "integer"):
            return False
        kind = kind[0]
    if kind == "integer":
        return (fields == {"type", "format", "minimum", "maximum"} and schema["format"] == "int64"
                and type(schema["minimum"]) is int and schema["minimum"] == _MIN
                and type(schema["maximum"]) is int and schema["maximum"] == _MAX)
    if kind == "string":
        return fields == {"type"} or (
            not nullable and fields == {"type", "minLength", "maxLength", "pattern"}
            and type(schema["minLength"]) is int and schema["minLength"] == 3
            and type(schema["maxLength"]) is int and schema["maxLength"] == 3
            and schema["pattern"] == "^[A-Z]{3}$"
        )
    if kind in ("boolean", "null"):
        return fields == {"type"}
    if kind == "array":
        if fields == {"type"}:
            return True
        if fields == {"type", "items"}:
            return schema["items"] == {"type": "object"}
        return (fields == {"type", "items", "maxItems"}
                and type(schema["maxItems"]) is int and 1 <= schema["maxItems"] <= 1024
                and _closed_object(schema["items"], depth+1))
    if kind == "object":
        return fields == {"type"} or _closed_object(schema, depth)
    return False


def _closed_object(schema, depth=0):
    if (depth > 8 or not _closed(schema, {"type", "required", "properties", "additionalProperties"})
            or schema["type"] != "object" or schema["additionalProperties"] is not False
            or type(properties := schema["properties"]) is not dict or len(properties) > 128
            or not all(_port(key) for key in properties)
            or type(required := schema["required"]) is not list or required != sorted(properties)):
        return False
    return all(_schema(field, depth+1) for field in properties.values())


def _content(content):
    if type(content) is not dict or len(content) != 1:
        return None, None
    media, row = next(iter(content.items()))
    if media not in _MEDIA or not _closed(row, {"schema"}):
        return None, None
    return media, row["schema"]


def openapi_artifact(raw: bytes, operation_ids: bool) -> bytes:
    data = _decoded(raw, OPENAPI_REPLY_LIMIT)
    bad = EngineError("invalid_engine_response")
    if (not _closed(data, {"openapi", "info", "paths"}) or data["openapi"] != "3.1.0"
            or not _closed(info := data["info"], {"title", "version"}) or info["version"] != "1"
            or type(title := info["title"]) is not str or not 1 <= len(title) <= 128
            or type(paths := data["paths"]) is not dict or not 1 <= len(paths) <= 64):
        raise bad
    count, seen_ids = 0, set()
    for path, methods in paths.items():
        if (len(path) > 200 or (path != "/" and not _ROUTE.fullmatch(path))
                or type(methods) is not dict or not methods or not methods.keys() <= {"get", "post"}):
            raise bad
        for method, operation in methods.items():
            count += 1
            if count > 64 or type(operation) is not dict:
                raise bad
            keys = {"x-atomloom-plan-sha256", "responses"}
            if operation_ids:
                keys.add("operationId")
            if method == "post":
                keys.add("requestBody")
            elif "parameters" in operation:
                keys.add("parameters")
            if operation.keys() != keys or not _pin(operation["x-atomloom-plan-sha256"]):
                raise bad
            if operation_ids:
                identifier = operation["operationId"]
                if (type(identifier) is not str or len(identifier) > 64 or not _ID.fullmatch(identifier)
                        or not identifier.startswith(method+"_") or identifier in seen_ids):
                    raise bad
                seen_ids.add(identifier)
            responses = operation["responses"]
            if (not _closed(responses, {"200"}) or not _closed(ok := responses["200"], {"description", "content"})
                    or ok["description"] != "Successful route result"):
                raise bad
            media, shape = _content(ok["content"])
            if media is None or not _schema(shape) or (media != "application/json" and shape != {"type": "string"}):
                raise bad
            if method == "post":
                request = operation["requestBody"]
                if not _closed(request, {"required", "content"}) or request["required"] is not True:
                    raise bad
                media, shape = _content(request["content"])
                if media != "application/json" or not _closed_object(shape):
                    raise bad
            elif "parameters" in operation:
                params = operation["parameters"]
                if type(params) is not list or not 1 <= len(params) <= 128:
                    raise bad
                previous = ""
                for param in params:
                    if (not _closed(param, {"name", "in", "required", "schema"})
                            or not _port(name := param["name"]) or name <= previous
                            or param["in"] != "query" or param["required"] is not True
                            or not _schema(shape := param["schema"])
                            or shape["type"] not in ("string", "integer", "boolean")):
                        raise bad
                    previous = name
    return raw
