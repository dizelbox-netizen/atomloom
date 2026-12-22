"""Exact-pinned, compile-only local App Lock artefacts."""
from __future__ import annotations

import os
import re
from typing import cast

from . import AppLockVerification, Engine, EngineError, _APP_LOCK_CATEGORIES, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

APP_LOCK_LIMIT = 256 << 10
_COMPARISON_LIMIT = 1024
_PORT = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_VERSION = re.compile(r"(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2}")
_ROUTE = re.compile(r"/[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*")
_KINDS = frozenset({"bool", "string", "int64", "object", "array", "records", "money", "null"})


def _pin(value):
    return type(value) is str and _SHA256.fullmatch(value) is not None


def _path(value):
    try:
        name = os.fspath(value)
        if type(name) is not str or name == "-" or name.startswith("--"):
            raise ValueError
        path = _local_path(name)
        if len(os.fsencode(path)) > 4096:
            raise ValueError
        return path
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None


def _pack_args(packs):
    args = Engine._pack_args(packs, flag="--pinned-pack")
    pins = args[2::3]
    if len(pins) != len(set(pins)):
        raise EngineError("invalid_input")
    return args, pins


def build_app_lock_args(manifest, manifest_pin, packs):
    if not _pin(manifest_pin):
        raise EngineError("invalid_input")
    pack_args, pins = _pack_args(packs)
    return ["app-lock", _path(manifest), "--expect-manifest", manifest_pin, *pack_args], pins


def verify_app_lock_args(manifest, lock, manifest_pin, lock_pin, packs):
    if not _pin(manifest_pin) or not _pin(lock_pin):
        raise EngineError("invalid_input")
    pack_args, _ = _pack_args(packs)
    return [
        "verify-app-lock", _path(manifest), "--lock", _path(lock),
        "--expect-manifest", manifest_pin, "--expect-lock", lock_pin, *pack_args,
    ]


def _decoded(raw, limit):
    try:
        if (type(raw) is bytes and len(raw) <= limit and raw.startswith(b"{") and raw.endswith(b"}\n")
                and b"\n" not in raw[:-1] and b"\r" not in raw):
            return _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    raise EngineError("invalid_engine_response")


def _port(value):
    return type(value) is str and _PORT.fullmatch(value) is not None


def _operation(value):
    name, _, version = value.partition("@")
    return len(name) <= 128 and all(_port(part) for part in name.split(".")) and _VERSION.fullmatch(version)


def app_lock_artifact(raw: bytes, manifest_pin: str, pack_pins: list[str]) -> bytes:
    data = _decoded(raw, APP_LOCK_LIMIT)
    bad = EngineError("invalid_engine_response")
    if (type(data) is not dict or data.keys() != {"schema", "profile", "manifest_sha256", "pack_sha256", "operations", "routes"}
            or type(data["schema"]) is not int or data["schema"] != 1 or data["profile"] != "local-app-v1"
            or data["manifest_sha256"] != manifest_pin or data["pack_sha256"] != pack_pins
            or type(operations := data["operations"]) is not dict or not 1 <= len(operations) <= 160
            or not all(_operation(name) and _pin(pin) for name, pin in operations.items())
            or type(routes := data["routes"]) is not list or not 1 <= len(routes) <= 64):
        raise bad
    plans = set(operations.values())
    prior = ("", "")
    for route in routes:
        if (type(route) is not dict or route.keys() != {"method", "path", "format", "output", "inputs", "plan_sha256"}
                or (method := route["method"]) not in ("GET", "POST")
                or type(path := route["path"]) is not str or len(path) > 200
                or (path != "/" and not _ROUTE.fullmatch(path))
                or (method, path) <= prior or route["format"] not in ("json", "text", "html")
                or not _port(route["output"]) or not _pin(route["plan_sha256"]) or route["plan_sha256"] not in plans
                or type(inputs := route["inputs"]) is not dict or len(inputs) > 128):
            raise bad
        allowed = {"string", "int64", "bool"} if method == "GET" else _KINDS
        if not all(_port(name) and type(kind) is str and kind in allowed for name, kind in inputs.items()):
            raise bad
        prior = (method, path)
    return raw


def app_lock_comparison(raw: bytes) -> AppLockVerification:
    value = _decoded(raw, _COMPARISON_LIMIT)
    if (type(value) is not dict or value.keys() != {"status", "changed"}
            or type(changed := value["changed"]) is not list or len(changed) > len(_APP_LOCK_CATEGORIES)
            or changed != [name for name in _APP_LOCK_CATEGORIES if name in changed]
            or value["status"] != ("changed" if changed else "unchanged")):
        raise EngineError("invalid_engine_response")
    return cast(AppLockVerification, value)


def app_lock_stdout(code: int, stdout: bytes, stderr: bytes) -> bytes:
    if code:
        error = None
        try:
            error = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return stdout
