from urllib.parse import urlencode

import pytest
from fastapi.testclient import TestClient

from server import gateway_auth as auth, inbox_collector, main


@pytest.fixture
def login(monkeypatch):
    monkeypatch.setattr(auth, "_state", "idle")
    monkeypatch.setattr(auth, "_last_attempt", 0.0)
    monkeypatch.setattr(auth, "available", lambda: True)
    monkeypatch.delenv("ASSISTANT_AUTO_LOGIN", raising=False)


def test_open_only_gateway_authorization_with_local_callback():
    query = dict(client_id="k8s.mcp-gateway", response_type="code", code_challenge="challenge",
                 code_challenge_method="S256", state="abc", redirect_uri="http://127.0.0.1:10230/callback")
    url = "https://sso.o3.ru/auth/realms/prod/protocol/openid-connect/auth?" + urlencode(query)
    assert auth._trusted_login_url(url)
    for unsafe in (url.replace("sso.o3.ru", "sso.o3.ru@evil.example"), url.replace("https:", "http:"),
                   url.replace("127.0.0.1", "evil.example"), url + "&client_id=other", url + "#abc",
                   url.replace("S256", "plain"), url.replace("/prod/", "/other/"), url + "\nopen"):
        assert not auth._trusted_login_url(unsafe)


def test_login_only_one_window_and_bounded_manual_retry(login, monkeypatch):
    threads = []
    monkeypatch.setattr(auth.threading.Thread, "start", lambda self: threads.append(self))
    monkeypatch.setenv("ASSISTANT_AUTO_LOGIN", "0")
    assert auth.start(automatic=True) == "unavailable"
    assert auth.start() == "waiting"
    monkeypatch.delenv("ASSISTANT_AUTO_LOGIN")
    assert auth.start() == auth.start(automatic=True) == "waiting"
    assert len(threads) == 1
    auth._state = "failed"
    auth._last_attempt -= 20
    assert auth.start(automatic=True) == "failed"
    assert auth.start() == "waiting"
    assert len(threads) == 2


@pytest.mark.parametrize("outcome,user,expected", [
    ("authorized", "owner", "verified"), ("authorized", "", "unverified"),
    ("expired", "", "expired"), ("failed", "", "failed"),
])
def test_only_verified_login_wakes_collector(login, monkeypatch, outcome, user, expected):
    calls = []
    monkeypatch.setattr(auth, "_login", lambda: outcome)
    monkeypatch.setattr(auth.mcp, "reset_session", calls.append)
    monkeypatch.setattr(inbox_collector, "_cz_identity", lambda: {"user_id": user})
    monkeypatch.setattr(inbox_collector, "wake_chatzone", lambda: calls.append("wake"))
    auth._run()
    assert auth.status() == expected
    assert calls == (["chatzone", "wake"] if user else ["chatzone"] if outcome == "authorized" else [])


def test_manual_login_owner_only_no_url(login, monkeypatch):
    calls = []
    monkeypatch.setattr(auth, "start", lambda: calls.append(1) or "waiting")
    client = TestClient(main.app, base_url="http://127.0.0.1")
    url = "/api/inbox/chatzone/login"
    for headers in ({"x-assistant-agent": "codex"}, {"origin": "https://bad.invalid"}):
        assert client.post(url, json={}, headers=headers).status_code == 403
    assert client.post(url, json={"url": "https://other.invalid"}).status_code == 422
    assert client.get(url).json() == {"status": "idle"}
    assert not calls
    assert client.post(url, json={}).json() == {"status": "waiting"}
    assert calls == [1]
