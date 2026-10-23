"""Авто-токен GigaChat: client_id/client_secret -> OAuth access_token с кешем.

Провайдер yandex принимает access_token в Authorization: Bearer. Ключ живёт
~30 мин, поэтому при заданных client_id/client_secret токен добывается по
OAuth client_credentials (scope GIGACHAT_API_PERS) и кешируется до истечения
(минус запас). Статический api_key и дальше работает как раньше.
"""
import json
import time

import pytest

from server import config, llm


class FakeResp:
    def __init__(self, payload, status_code=200, text=""):
        self._payload = payload
        self.status_code = status_code
        self.text = text or json.dumps(payload, ensure_ascii=False)

    def json(self):
        return self._payload


@pytest.fixture(autouse=True)
def _reset_token_cache():
    llm._gigachat_token_cache.update(token=None, expires_at=0.0)
    yield


@pytest.fixture()
def fake_http(monkeypatch):
    """Мок httpx.request: /oauth выдаёт access_token, /chat/completions отвечает."""
    calls = {"oauth": 0, "oauth_verify": None, "rquid": None, "chat": []}

    def fake(method, url, **kw):
        if "/oauth" in url:
            calls["oauth"] += 1
            calls["oauth_verify"] = kw.get("verify")
            calls["rquid"] = (kw.get("headers") or {}).get("RqUID")
            return FakeResp({"access_token": "auto-token-123",
                             "expires_at": time.time() + 1800})
        auth = (kw.get("headers") or {}).get("Authorization")
        body = kw.get("json")
        calls["chat"].append({"auth": auth, "json": body,
                              "verify": kw.get("verify")})
        return FakeResp({"choices": [{"message": {"content": "привет"}}]})

    monkeypatch.setattr(llm.httpx, "request", fake)
    return calls


def _enable_client_creds(monkeypatch):
    monkeypatch.setattr(config, "YANDEX_CLIENT_ID", "client-id-1")
    monkeypatch.setattr(config, "YANDEX_CLIENT_SECRET", "client-secret-1")
    monkeypatch.setattr(config, "YANDEX_API_KEY", "sk-static-не-используем")


def test_uses_oauth_token_when_client_credentials_present(monkeypatch, fake_http):
    """Client id+secret заданы -> на запрос уходит свежий OAuth-токен, не статик."""
    _enable_client_creds(monkeypatch)
    resp = llm.chat("GigaChat:latest",
                    [{"role": "user", "content": "hi"}], provider="yandex")
    assert resp.text == "привет"
    assert fake_http["oauth"] == 1
    assert fake_http["chat"][0]["auth"] == "Bearer auto-token-123"


def test_falls_back_to_static_key(monkeypatch, fake_http):
    """Без client_id/client_secret — прежний путь: готовый access_token в ключе."""
    monkeypatch.setattr(config, "YANDEX_CLIENT_ID", "")
    monkeypatch.setattr(config, "YANDEX_CLIENT_SECRET", "")
    monkeypatch.setattr(config, "YANDEX_API_KEY", "sk-static")
    llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
             provider="yandex")
    assert fake_http["oauth"] == 0
    assert fake_http["chat"][0]["auth"] == "Bearer sk-static"


def test_oauth_token_cached_until_expiry(monkeypatch, fake_http):
    """Два запроса в пределах TTL — один OAuth-запрос, тот же токен."""
    _enable_client_creds(monkeypatch)
    llm.chat("GigaChat:latest", [{"role": "user", "content": "a"}], provider="yandex")
    llm.chat("GigaChat:latest", [{"role": "user", "content": "b"}], provider="yandex")
    assert fake_http["oauth"] == 1
    assert all(c["auth"] == "Bearer auto-token-123" for c in fake_http["chat"])


def test_oauth_token_refreshed_near_expiry(monkeypatch):
    """Истекающий токен (< запас 60 c) не переиспользуется — берётся новый."""
    monkeypatch.setattr(config, "YANDEX_CLIENT_ID", "cid")
    monkeypatch.setattr(config, "YANDEX_CLIENT_SECRET", "csec")
    calls = {"n": 0}

    def fake(method, url, **kw):
        if "/oauth" in url:
            calls["n"] += 1
            # токен доживает всего 30 c — уже внутри защитного окна 60 c
            return FakeResp({"access_token": f"tok-{calls['n']}",
                             "expires_at": time.time() + 30})
        return FakeResp({"choices": [{"message": {"content": "ок"}}]})

    monkeypatch.setattr(llm.httpx, "request", fake)
    llm.chat("GigaChat:latest", [{"role": "user", "content": "a"}], provider="yandex")
    llm.chat("GigaChat:latest", [{"role": "user", "content": "b"}], provider="yandex")
    assert calls["n"] == 2  # второй вызов заново добыл токен


def test_oauth_failure_raises_clear_error(monkeypatch):
    """Ошибка OAuth -> понятный ValueError без утечки client_secret."""
    monkeypatch.setattr(config, "YANDEX_CLIENT_ID", "cid")
    monkeypatch.setattr(config, "YANDEX_CLIENT_SECRET", "csec")

    def fake(method, url, **kw):
        return FakeResp({"error": "invalid_client",
                         "error_description": "неверные учётные данные"},
                        status_code=401)

    monkeypatch.setattr(llm.httpx, "request", fake)
    with pytest.raises(ValueError) as ei:
        llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
                 provider="yandex")
    msg = str(ei.value)
    assert "OAuth" in msg and "неверные" in msg
    assert "csec" not in msg


def test_yandex_ssl_verify_disabled_by_default(monkeypatch, fake_http):
    """У GigaChat свой самоподписанный CA — по умолчанию yandex ходит с
    verify=False и в OAuth, и в chat (иначе CERTIFICATE_VERIFY_FAILED)."""
    _enable_client_creds(monkeypatch)
    monkeypatch.setattr(config, "YANDEX_SSL_VERIFY", False)
    llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
             provider="yandex")
    assert fake_http["oauth_verify"] is False
    assert all(c["verify"] is False for c in fake_http["chat"])


def test_yandex_ssl_verify_can_be_enabled(monkeypatch, fake_http):
    monkeypatch.setattr(config, "YANDEX_SSL_VERIFY", True)
    monkeypatch.setattr(config, "YANDEX_CLIENT_ID", "cid")
    monkeypatch.setattr(config, "YANDEX_CLIENT_SECRET", "csec")
    monkeypatch.setattr(config, "YANDEX_API_KEY", "")
    llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
             provider="yandex")
    assert fake_http["oauth_verify"] is True
    assert all(c["verify"] is True for c in fake_http["chat"])


def test_oauth_rquid_is_canonical_uuid(monkeypatch, fake_http):
    """Сбер отклоняет RqUID, переданный как hex без дефисов (пустой 400);
    нужен канонический UUID xxxxxxxx-xxxx-...."""
    _enable_client_creds(monkeypatch)
    monkeypatch.setattr(config, "YANDEX_SSL_VERIFY", False)
    llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
             provider="yandex")
    rq = fake_http.get("rquid") or ""
    assert len(rq) == 36 and rq.count("-") == 4, f"RqUID не канон: {rq!r}"


def test_yandex_tools_passed_through_with_client_creds(monkeypatch, fake_http):
    """GigaChat разрешён исполнителем: инструменты уходят в нативном формате
    functions (OpenAI-tools он игнорирует), авторизация — OAuth-токеном."""
    _enable_client_creds(monkeypatch)
    resp = llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
                    provider="yandex",
                    tools=[llm.tool_schema("x", "опис", {"a": {"type": "string"}},
                                           ["a"])])
    assert resp.text == "привет"
    chat_json = fake_http["chat"][0]["json"]
    assert chat_json["functions"][0]["name"] == "x"
    assert "tools" not in chat_json


def test_yandex_legacy_function_call_parsed(monkeypatch, fake_http):
    """Старые модели GigaChat отвечают function_call вместо tool_calls —
    конвертируется в канонический ToolCall."""
    _enable_client_creds(monkeypatch)

    def fake(method, url, **kw):
        if "/oauth" in url:
            return FakeResp({"access_token": "auto-token-123",
                             "expires_at": time.time() + 1800})
        return FakeResp({"choices": [{"message": {
            "content": None,
            "function_call": {"name": "log",
                              "arguments": '{"line": "шаг"}'},
        }}]})

    monkeypatch.setattr(llm.httpx, "request", fake)
    resp = llm.chat("GigaChat:latest", [{"role": "user", "content": "hi"}],
                    provider="yandex",
                    tools=[llm.tool_schema("log", "лог", {"line": {"type": "string"}},
                                           ["line"])])
    assert len(resp.calls) == 1
    assert resp.calls[0].name == "log"
    assert resp.calls[0].arguments == {"line": "шаг"}
