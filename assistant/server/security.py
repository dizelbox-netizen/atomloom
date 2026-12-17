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
    return config.AUDIT / "bridge-audit.jsonl"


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


def _ip_is_local(ip: str) -> bool:
    """IP принадлежит собственному интерфейсу машины (LAN-IP в т.ч. —
    мобильная версия T038 ходит по LAN-адресу ассистента). UDP-connect не
    шлёт пакетов: у собственного адреса getsockname() вернёт его же."""
    try:
        addr = ipaddress.ip_address(ip)
    except ValueError:
        return False
    if addr.is_loopback:
        return True
    fam = socket.AF_INET6 if addr.version == 6 else socket.AF_INET
    try:
        with socket.socket(fam, socket.SOCK_DGRAM) as s:
            s.connect((ip, 9))
            return s.getsockname()[0] == ip
    except OSError:
        return False


def host_allowed(host_header: str) -> bool:
    """Host-allowlist против DNS rebinding (P0-находка T503): чужой домен
    в Host (attacker.com, резолвящийся в 127.0.0.1) отклоняем.

    Разрешены: пустой Host, literal IP — loopback или собственный интерфейс,
    localhost, локальное имя машины (и его *.local mDNS-форма), а также
    single-label имена без точки (attacker-домен обязан содержать точку —
    публичный DNS single-label не разрезолвит; сюда попадает testserver
    тестового клиента)."""
    if not host_header:
        return True
    host = (urlsplit("//" + host_header).hostname or "").lower()
    if not host:
        return True
    try:
        ipaddress.ip_address(host)
        return _ip_is_local(host)
    except ValueError:
        pass
    if host == "localhost":
        return True
    local = socket.gethostname().lower()
    if host == local or host.endswith("." + local):
        return True
    if host.endswith(".local") and local.split(".")[0] and \
            host == local.split(".")[0] + ".local":
        return True
    return "." not in host


def api_access(request: Request) -> tuple[bool, int, str]:
    """Контроль доступа ко всему /api/* кроме /api/health (T503): не-loopback
    клиент без валидного токена → 403, чужой Host → 403. Логика повторяет
    require_bridge_access (fail-closed), но для всех API-ручек."""
    if not host_allowed(request.headers.get("host", "")):
        audit("api", ok=False, status_code=403, error="foreign host header")
        return False, 403, "доступ только с локального интерфейса (Host allowlist)"
    # CSRF: браузер присылает Origin на мутирующих запросах; чужой сайт не
    # должен дёргать локальный API из страницы жертвы (T513, этап 01.5)
    origin = request.headers.get("origin", "")
    if origin:
        try:
            origin_host = urlsplit(origin).netloc
        except ValueError:
            origin_host = "bad"
        if origin_host and not host_allowed(origin_host):
            audit("api", ok=False, status_code=403, error="foreign origin")
            return False, 403, "чужой Origin (CSRF)"
    client = (request.client.host if request.client else "") or ""
    if _is_local_client(client):
        return True, 0, ""
    expected = bridge_expected_token()
    supplied = bridge_token(request)
    if not expected or supplied != expected:
        audit("api", ok=False, status_code=403, error="api from LAN without token")
        return False, 403, "API доступен локально или с токеном (ASSISTANT_BRIDGE_TOKEN)"
    return True, 0, ""


def require_owner_decision(request: Request, what: str) -> None:
    """Решение владельца (approval-этапы, гранты — assistant-007/T742).
    Агент (атрибуция X-Assistant-Agent) не может одобрить собственный
    approval: его заголовки — заявление, а не согласие. Не-loopback —
    только с валидным owner-токеном (страховка поверх api_access).
    Локальный режим: не-агентный loopback = владелец (web-UI без ?bt=,
    ADR-0002) — иначе кнопка подтверждения в UI ломалась бы."""
    if (request.headers.get("x-assistant-agent") or "").strip():
        audit(what, ok=False, status_code=403,
              error="agent cannot decide for owner")
        raise HTTPException(403, "решение владельца не может быть принято агентом")
    client = (request.client.host if request.client else "") or ""
    if _is_local_client(client):
        # loopback не-агент = владелец (web-UI без ?bt=, ADR-0002) — решение
        # разрешено и попадает в audit-журнал; токен здесь отличить владельца
        # от агента не может (агент на той же машине).
        audit(what, ok=True)
        return
    expected = bridge_expected_token()
    if expected and bridge_token(request) != expected:
        audit(what, ok=False, status_code=403, error="owner token required")
        raise HTTPException(403, "требуется owner-токен (ASSISTANT_BRIDGE_TOKEN)")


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
        config.AUDIT.mkdir(parents=True, exist_ok=True)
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
