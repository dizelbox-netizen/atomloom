"""Browser sign-in for the assistant's installed O3 gateway adapter."""
from __future__ import annotations

import os
import select
import subprocess
import sys
import threading
import time
from urllib.parse import parse_qs, urlsplit

from server import config, mcp

_LOCK = threading.Lock()
_state = "idle"
_last_attempt = 0.0
_AUTO_COOLDOWN = 30 * 60


def available():
    if config.EVAL_REPLAY or config.STATE != config.ROOT / "state" or sys.platform != "darwin":
        return False
    root = config.STATE / "mcp"
    try:
        args = mcp.load_servers().get("chatzone", {}).get("args", [])
        return (len(args) == 2 and args[1] == "chatzone"
                and (config.ROOT / args[0]).resolve() == root / "o3-mcp-proxy.py"
                and (root / "o3-oauth-agent.py").is_file())
    except (OSError, ValueError, mcp.MCPError):
        return False


def status():
    with _LOCK:
        return _state


def _trusted_login_url(line: str) -> bool:
    if not line.isascii() or any(ord(c) <= 32 or ord(c) == 127 for c in line):
        return False
    try:
        url = urlsplit(line)
        params = parse_qs(url.query, keep_blank_values=True)
    except ValueError:
        return False
    return (url.scheme == "https" and url.netloc == "sso.o3.ru" and not url.fragment
            and url.path == "/auth/realms/prod/protocol/openid-connect/auth"
            and params.get("redirect_uri") == ["http://127.0.0.1:10230/callback"]
            and params.get("client_id") == ["k8s.mcp-gateway"]
            and params.get("code_challenge_method") == ["S256"]
            and params.get("response_type") == ["code"]
            and all(len(params.get(k, [])) == 1 and params[k][0] for k in ("state", "code_challenge")))


def _read_url(pipe) -> str:
    deadline = time.monotonic() + 15
    data = bytearray()
    while len(data) < 8192:
        remaining = deadline - time.monotonic()
        if remaining <= 0 or not select.select([pipe], [], [], remaining)[0]:
            break
        block = os.read(pipe.fileno(), 8192 - len(data))
        if not block:
            break
        data.extend(block)
        if b"\n" in data:
            return data.split(b"\n", 1)[0].decode("ascii")
    return ""


def _login():
    # The installed helper owns the PKCE verifier, loopback listener and exchange.
    # Neither the URL nor callback parameters are returned to the web client.
    helper = config.STATE / "mcp" / "o3-oauth-agent.py"
    with subprocess.Popen([sys.executable, str(helper), "--browser"], stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True) as proc:
        try:
            line = _read_url(proc.stdout)
            if not _trusted_login_url(line):
                return "failed"
            subprocess.run(["/usr/bin/open", line], check=True, timeout=10,
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            code = proc.wait(timeout=460)
            return "authorized" if code == 0 else "expired" if code == 2 else "failed"
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    proc.kill()


def _run():
    global _state
    result = "failed"
    try:
        result = _login()
        if result == "authorized":
            from server import inbox_collector
            mcp.reset_session("chatzone")
            result = "unverified"
            if inbox_collector._cz_identity().get("user_id"):
                result = "verified"
                inbox_collector.wake_chatzone()
    except Exception:
        # Do not leak HTTP errors, OAuth parameters or browser command arguments.
        pass
    finally:
        with _LOCK:
            _state = result


def start(*, automatic=False):
    global _state, _last_attempt
    if not available() or (automatic and os.getenv("ASSISTANT_AUTO_LOGIN", "1") == "0"):
        return "unavailable"
    with _LOCK:
        now = time.monotonic()
        if _state == "waiting" or (_last_attempt and now - _last_attempt < (_AUTO_COOLDOWN if automatic else 10)):
            return _state
        _last_attempt = now
        _state = "waiting"
        threading.Thread(target=_run, daemon=True, name="chatzone-login").start()
        return _state


if __name__ == "__main__":
    if not available():
        sys.exit("Нет локального подключения к шлюзу ChatZone.")
    _run()
    print(status())
    sys.exit(0 if status() == "verified" else 1)
