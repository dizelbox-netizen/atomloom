"""Безопасность моста: bearer-token, SSRF-контроль и audit-лог.

Мост остаётся локальным, но поддерживает опциональный токен. Если задана
переменная `ASSISTANT_BRIDGE_TOKEN`, все /api/bridge/* вызовы требуют
`Authorization: Bearer <token>`. Audit содержит метаданные вызова, но не
тело команды/ответа, чтобы не попадали секреты и пользовательские данные.
"""
from __future__ import annotations

import ipaddress
import json
import os
import socket
import threading
from datetime import datetime, timezone
from urllib.parse import urlsplit

import httpx
from fastapi import HTTPException, Request

from server import config

_AUDIT_LOCK = threading.Lock()


def _audit_path():
    return config.META / "bridge-audit.jsonl"


def bridge_expected_token() -> str:
    return os.environ.get("ASSISTANT_BRIDGE_TOKEN", "") or getattr(
        config, "BRIDGE_API_TOKEN", "")


def bridge_token(request: Request) -> str:
    auth = request.headers.get("authorization", "")
    if auth.lower().startswith("bearer "):
        return auth[7:].strip()
    return request.headers.get("x-assistant-token", "")


def _is_local_client(client: str) -> bool:
    """Локальный = loopback или не-IP-хост (uvicorn в проде всегда даёт IP;
    не-IP встречается только у тестовых клиентов вроде httpx «testclient»)."""
    if not client or client == "localhost":
        return True
    try:
        return ipaddress.ip_address(client).is_loopback
    except ValueError:
        return True


def require_bridge_access(request: Request, tool: str) -> None:
    client = (request.client.host if request.client else "") or ""
    expected = bridge_expected_token()
    supplied = bridge_token(request)
    if _is_local_client(client):
        if expected and supplied and supplied != expected:
            audit(tool, ok=False, status_code=401, error="invalid token")
            raise HTTPException(401, "invalid bridge token")
        audit(tool, ok=True)
        return
    # Не-loopback (мобильная версия в локальной сети, T038): мост — только
    # с токеном; без настроенного токена — закрыт совсем (fail-closed).
    if not expected or supplied != expected:
        audit(tool, ok=False, status_code=403, error="bridge from LAN without token")
        raise HTTPException(403, "мост доступен локально или с токеном (ASSISTANT_BRIDGE_TOKEN)")
    audit(tool, ok=True)


def audit(tool: str, *, ok: bool = True, status_code: int | None = None,
          error: str | None = None) -> None:
    row = {
        "at": datetime.now(timezone.utc).isoformat(),
        "tool": tool,
        "ok": ok,
        "client": "local",
    }
    if status_code is not None:
        row["status_code"] = status_code
    if error:
        row["error"] = error[:300]
    try:
        config.META.mkdir(parents=True, exist_ok=True)
        with _AUDIT_LOCK, _audit_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def audit_rows(limit: int = 200) -> list[dict]:
    audit_path = _audit_path()
    if not audit_path.exists():
        return []
    try:
        lines = audit_path.read_text(encoding="utf-8").splitlines()
        out = []
        for line in lines[-limit:]:
            try:
                out.append(json.loads(line))
            except json.JSONDecodeError:
                continue
        return out
    except OSError:
        return []


def _resolved_ips(host: str) -> set[ipaddress.IPv4Address | ipaddress.IPv6Address]:
    """Resolve every address. A hostname with one public and one private
    answer is private for policy purposes; checking only the first answer lets
    DNS answer ordering hide a private destination."""
    try:
        infos = socket.getaddrinfo(host, None, proto=socket.IPPROTO_TCP)
        return {ipaddress.ip_address(info[4][0]) for info in infos}
    except (socket.gaierror, OSError, ValueError) as e:
        raise ValueError("hostname could not be resolved safely") from e


def _is_public_ip(ip: ipaddress.IPv4Address | ipaddress.IPv6Address) -> bool:
    return ip.is_global and not (
        ip.is_private or ip.is_loopback or ip.is_link_local or ip.is_reserved
        or ip.is_multicast or ip.is_unspecified)


def assert_fetch_allowed(url: str) -> None:
    """Reject local or non-public destinations before every HTTP request."""
    u = urlsplit(url)
    if u.scheme not in ("http", "https"):
        raise ValueError("only http/https is allowed")
    host = (u.hostname or "").lower()
    if not host:
        raise ValueError("URL has no host")
    if u.username is not None or u.password is not None:
        raise ValueError("URL credentials are not allowed")
    try:
        _ = u.port
    except ValueError as e:
        raise ValueError("invalid URL port") from e
    if host == "metadata.google.internal" or host.endswith(".internal"):
        raise ValueError("internal metadata host is blocked")
    if getattr(config, "BRIDGE_FETCH_ALLOW_PRIVATE", False):
        return
    try:
        ip = ipaddress.ip_address(host)
    except ValueError:
        ip = None
    addresses = {ip} if ip is not None else None
    if addresses is None:
        if not getattr(config, "BRIDGE_FETCH_DNS_PRIVATE_CHECK", True):
            return
        addresses = _resolved_ips(host)
    if not addresses or any(not _is_public_ip(address) for address in addresses):
        raise ValueError("private or non-public network access is blocked")


def safe_request(method: str, url: str, **kwargs) -> httpx.Response:
    assert_fetch_allowed(url)
    return httpx.request(method, url, **kwargs)


def is_command_allowed(cmd: str) -> tuple[bool, str]:
    """Грубая защита от катастроф; полный sandbox остаётся флагом exec."""
    low = " " + " ".join((cmd or "").split()).lower() + " "
    blocked_patterns = (
        " sudo ", " shutdown ", " reboot ", " rm -rf / ", " rm -rf /* ",
        " mkfs ", " dd if=/dev/zero of=/dev/", " launchctl remove ",
    )
    for pattern in blocked_patterns:
        if pattern in low:
            return False, f"blocked command pattern: {pattern.strip()}"
    return True, ""
