"""Декларативный plugin API: HTTP-инструменты без правки кода.

Плагины хранятся в state/plugins/*.json. Поддерживается тип `http`:
любой внешний/локальный REST-инструмент становится tool'ом runner'а
(`plugin_<name>`). Скриптовые плагины добавляются позже без изменения API.
"""
from __future__ import annotations

import json
import re
import time
from pathlib import Path
from typing import Any

import httpx

from server import config, security
from server.tools import registry


def _plugin_path(name: str) -> Path:
    safe = re.sub(r"[^\w.-]+", "-", name.strip().lower())[:60]
    if not safe:
        raise ValueError("plugin name required")
    return config.PLUGINS_DIR / f"{safe}.json"


def list_plugins() -> list[dict]:
    if not config.PLUGINS_DIR.exists():
        return []
    out = []
    for p in sorted(config.PLUGINS_DIR.glob("*.json")):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
            data["name"] = p.stem
            out.append(data)
        except (OSError, json.JSONDecodeError):
            continue
    return out


def read_plugin(name: str) -> dict | None:
    p = _plugin_path(name)
    if not p.exists():
        return None
    data = json.loads(p.read_text(encoding="utf-8"))
    data["name"] = p.stem
    return data


def create_plugin(name: str, spec: dict) -> dict:
    if str(spec.get("type") or "").lower() != "http":
        raise ValueError("plugin.type currently supports http only")
    url = str(spec.get("url") or "").strip()
    if not url.startswith(("http://", "https://")):
        raise ValueError("plugin.url must be http(s)")
    p = _plugin_path(name)
    config.PLUGINS_DIR.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(spec, ensure_ascii=False, indent=2), encoding="utf-8")
    register_plugin(read_plugin(name))
    return read_plugin(name)


def delete_plugin(name: str) -> bool:
    p = _plugin_path(name)
    if not p.exists():
        return False
    p.unlink()
    return True


def _http_tool(spec: dict, name: str):
    url = spec["url"]
    method = str(spec.get("method") or "GET").upper()
    headers = dict(spec.get("headers") or {})
    timeout = float(spec.get("timeout_s") or 20)

    def handler(args: dict, ctx: dict) -> Any:
        security.assert_fetch_allowed(url)
        kwargs: dict[str, Any] = {"headers": headers, "timeout": timeout}
        if method in ("POST", "PUT", "PATCH"):
            kwargs["json"] = args
        elif args:
            kwargs["params"] = args
        r = httpx.request(method, url, **kwargs)
        if r.status_code >= 400:
            raise RuntimeError(f"HTTP {r.status_code}: {r.text[:300]}")
        try:
            return r.json()
        except json.JSONDecodeError:
            return {"content": r.text[:5000], "status_code": r.status_code}

    return handler


def register_plugin(data: dict | None) -> bool:
    if not data:
        return False
    name = str(data.get("name") or "").strip()
    tool_name = "plugin_" + re.sub(r"[^\w-]+", "-", name.lower())
    if tool_name in registry.TOOLS:
        return False
    if str(data.get("type") or "").lower() != "http":
        return False
    registry.register(
        tool_name,
        str(data.get("description") or f"HTTP plugin {name}"),
        dict(data.get("parameters") or {}),
        list(data.get("required") or []),
    )(_http_tool(data, name))
    return True


def load_plugins() -> int:
    count = 0
    for item in list_plugins():
        if register_plugin(item):
            count += 1
    return count
