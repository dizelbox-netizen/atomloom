"""Connection settings use only a disposable profile and in-memory protocol fakes."""
from copy import deepcopy

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

from server import email


@pytest.fixture
def mailbox(monkeypatch):
    settings = {}
    monkeypatch.setattr(email, "read_settings", lambda: deepcopy(settings))
    monkeypatch.setattr(email, "write_settings", lambda data: settings.update(deepcopy(data)))
    app = FastAPI()
    app.include_router(email.router)
    payload = dict(provider="custom", login="owner@example.test", password="test-value", label="Home",
                   imap_host="imap.example.test", smtp_host="smtp.example.test", send=False, collect=False)
    return TestClient(app), settings, payload


PATH = "/api/email/accounts"


@pytest.mark.parametrize("collect", [True, False])
def test_exchange_reconnect_keeps_collection_setting(mailbox, monkeypatch, collect):
    client, settings, _ = mailbox
    monkeypatch.setattr(email.exchange_mail, "messages", lambda *args, **kwargs: ([], 0))
    payload = dict(provider="exchange", login="pilot@ozon.ru", password="app:old",
                   collect=True, send=True)
    original = client.post(PATH, json=payload).json()["account"]
    assert original["collect"] is original["send"] is False
    assert client.patch(PATH + "/" + original["id"], json={"collect": collect}).is_success

    response = client.post(PATH, json=dict(payload, replace_id=original["id"],
                                          password="app:new", collect=not collect))
    assert response.is_success, response.text
    updated = response.json()["account"]
    assert updated == dict(original, collect=collect)
    assert client.get(PATH).json() == {"accounts": [updated]}
    assert settings["email_accounts"][0]["password"] == "app:new"


@pytest.mark.parametrize("field", ["imap_port", "smtp_port"])
@pytest.mark.parametrize("invalid", [-1, 0, 65536, True, "NaN", 993.5, None])
def test_invalid_tls_port_never_creates_an_account(mailbox, field, invalid):
    client, settings, payload = mailbox
    response = client.post(PATH, json={**payload, field: invalid})
    assert response.status_code == 400 and "65535" in response.text
    assert "test-value" not in response.text and not settings


def test_only_the_selected_account_is_checked_without_read_or_send(mailbox, monkeypatch):
    client, settings, payload = mailbox
    first = client.post(PATH, json=payload).json()["account"]
    second = client.post(PATH, json=dict(payload, login="work@example.test", imap_port=1993,
                                         smtp_port="1465", label="Work")).json()["account"]
    assert first["imap_port"] == 993 and first["smtp_port"] == 465
    assert second["imap_port"] == 1993 and second["smtp_port"] == 1465
    path = PATH + "/" + second["id"]
    assert client.patch(path, json={"password": "rotated"}).json()["account"] == second
    assert client.get(PATH).json() == {"accounts": [first, second]}
    assert not {"password", "token"}.intersection(second)
    assert settings["email_accounts"][0]["password"] == "test-value"
    calls = []

    class Session:
        def __init__(self, host, port, **kwargs):
            assert kwargs.get("ssl_context", kwargs.get("context")) is email._CTX
            calls.append((host, port))

        def login(self, login, password):
            assert login == second["login"] and password == "rotated"

        def __enter__(self):
            return self

        def __exit__(self, *args):
            pass

        def logout(self):
            calls.append("logout")

    monkeypatch.setattr(email.imaplib, "IMAP4_SSL", Session)
    monkeypatch.setattr(email.smtplib, "SMTP_SSL", Session)
    assert client.post(path + "/check").json() == dict(ok=True, imap=True, smtp=True, errors=[])
    assert calls == [("imap.example.test", 1993), "logout", ("smtp.example.test", 1465)]


def test_protocol_failures_cannot_reflect_passwords_or_tokens(mailbox, monkeypatch, caplog):
    client, settings, payload = mailbox
    account = client.post(PATH, json=payload).json()["account"]
    path = PATH + "/" + account["id"] + "/check"

    def unsafe_error(*args, **kwargs):
        raise email.exchange_mail.MailError("test-value / private-token")

    monkeypatch.setattr(email, "_imap_connect", unsafe_error)
    monkeypatch.setattr(email.smtplib, "SMTP_SSL", unsafe_error)
    failure = client.post(path)
    assert not failure.json()["ok"] and len(failure.json()["errors"]) == 2
    assert "test-value" not in failure.text and "private-token" not in failure.text
    settings["email_accounts"][0].update(provider="microsoft365", token="private-token")
    monkeypatch.setattr(email.exchange_mail, "refresh", unsafe_error)
    failure = client.post(path)
    assert not failure.json()["ok"]
    for visible in (failure.text, client.get(PATH).text, caplog.text):
        assert "test-value" not in visible and "private-token" not in visible
