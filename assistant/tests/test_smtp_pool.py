"""No external sockets, mailboxes, workers or persisted credentials."""
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
from email import policy
from email.parser import BytesParser
import hashlib
import json
import re
import smtplib
import socket
import threading

import pytest
from fastapi import FastAPI, HTTPException
from fastapi.testclient import TestClient

from server import email, settings, store
from server.smtp_pool import SMTPPool


PATH = "/api/email/accounts"
LETTER = dict(to="reader@example.test", subject="Первое", body="Текст")


@pytest.fixture
def sender(monkeypatch):
    data = {"email_accounts": [
        dict(id=key, login=f"{key}@example.test", provider="custom", password="private-value",
             smtp_host="smtp.example.test", smtp_port=465, send=True, collect=False)
        for key in ("one", "two", "three")
    ]}
    monkeypatch.setattr(email, "read_settings", lambda: deepcopy(data))
    monkeypatch.setattr(settings, "read_settings", lambda: deepcopy(data))
    monkeypatch.setattr(email, "write_settings", lambda changed: data.update(deepcopy(changed)))
    monkeypatch.setattr(socket, "create_connection", lambda *_a, **_kw: pytest.fail("external connection"))
    monkeypatch.setattr(socket, "getfqdn", lambda: "localhost.test")
    pool = SMTPPool()
    monkeypatch.setattr(email, "_SMTP_POOL", pool)
    app = FastAPI()
    app.include_router(email.router)
    yield TestClient(app), data, pool
    pool.close()


def test_distinct_messages_share_one_authenticated_session(sender, monkeypatch):
    """Exercise actual smtplib framing over a local socketpair, replacing the TLS socket."""
    client, _, pool = sender
    commands, letters, workers = [], [], []

    def server(sock):
        with sock, sock.makefile("rb") as stream:
            sock.sendall(b"220 hello\r\n")
            while line := stream.readline():
                verb = line.split()[0].upper()
                commands.append(verb)
                if verb == b"EHLO":
                    sock.sendall(b"250-test\r\n250 AUTH PLAIN\r\n")
                elif verb == b"AUTH":
                    sock.sendall(b"235 authenticated\r\n")
                else:
                    if verb == b"DATA":
                        sock.sendall(b"354 continue\r\n")
                        body = bytearray()
                        while (row := stream.readline()) and row != b".\r\n":
                            body.extend(row)
                        letters.append(BytesParser(policy=policy.default).parsebytes(bytes(body)))
                    sock.sendall(b"250 ok\r\n")

    def open_socket(smtp, host, port, timeout):
        assert smtp.context is email._CTX and (host, port) == ("smtp.example.test", 465)
        local, remote = socket.socketpair()
        local.settimeout(2)
        workers.append(threading.Thread(target=server, args=(remote,), daemon=True))
        workers[-1].start()
        return local

    monkeypatch.setattr(smtplib.SMTP_SSL, "_get_socket", open_socket)
    profile = email.smtp_profile("one")
    assert email.send_via_account("one", **LETTER, expected_profile=profile) == {"ok": True}
    other = dict(to="next@example.test", subject="Второе", body="Другой текст")
    assert client.post(PATH + "/one/send", json=other).json()["ok"]
    pool.close()
    for worker in workers:
        worker.join(2)
        assert not worker.is_alive()
    assert len(workers) == 1 and commands.count(b"AUTH") == 1
    assert commands.count(b"NOOP") == 1 and commands.count(b"DATA") == 2
    assert [(m["To"], m["Subject"], m.get_content().strip()) for m in letters] == [
        (letter["to"], letter["subject"], letter["body"]) for letter in (LETTER, other)]


@pytest.fixture
def sessions(sender, monkeypatch):
    opened = []

    class FakeSMTP:
        def __init__(self, host, port, **kwargs):
            opened.append(self)
            self.messages = []
            self.closed = threading.Event()
            self.alive = True

        def login(self, login, password):
            self.user, self.password = login, password

        def noop(self):
            assert not self.closed.is_set()
            if not self.alive:
                raise smtplib.SMTPServerDisconnected("private-value")
            return 250, b"ok"

        def send_message(self, msg):
            assert not self.closed.is_set()
            self.messages.append(msg)
            return {}

        def close(self):
            self.closed.set()

    monkeypatch.setattr(smtplib, "SMTP_SSL", FakeSMTP)
    return opened


def test_public_profile_is_offline_and_pinned_to_credential_revision(sender, sessions):
    client, data, _ = sender
    original = email.smtp_profile("one")
    assert original == email.smtp_profile("one") and not sessions
    assert set(original) == {"kind", "profile", "revision"} and original["kind"] == "smtp"
    assert original["profile"] == hashlib.sha256(b"one").hexdigest()
    assert re.fullmatch("[a-f0-9]{64}", original["revision"])
    assert not any(s in json.dumps(original) for s in ("one@", "private-value", "smtp.example.test"))
    assert client.patch(PATH + "/one", json={"label": "Новое название"}).is_success
    assert email.smtp_profile("one") == original
    email.send_via_account("one", **LETTER, expected_profile=original)
    assert sessions[0].user is sessions[0].password is None
    assert client.patch(PATH + "/one", json={"password": "rotated"}).is_success
    assert sessions[0].closed.is_set()
    rotated = email.smtp_profile("one")
    assert rotated["profile"] == original["profile"] and rotated["revision"] != original["revision"]
    with pytest.raises(HTTPException) as exc:
        email.send_via_account("one", **LETTER, expected_profile=original)
    assert exc.value.status_code == 409 and len(sessions) == 1
    email.send_via_account("one", **LETTER, expected_profile=rotated)
    # An out-of-band legacy edit must never allow reuse of an old authenticated socket.
    data["email_accounts"][0]["password"] = "legacy-change"
    email.send_via_account("one", **LETTER)
    assert len(sessions) == 3 and sessions[1].closed.is_set()
    assert client.patch(PATH + "/one", json={"send": False}).is_success
    assert sessions[2].closed.is_set()
    with pytest.raises(HTTPException) as exc:
        email.smtp_profile("one")
    assert exc.value.status_code == 403
    assert client.patch(PATH + "/one", json={"send": True}).is_success
    assert email.smtp_profile("one") != rotated
    email.send_via_account("one", **LETTER)
    assert client.delete(PATH + "/one").is_success and sessions[-1].closed.is_set()
    with pytest.raises(HTTPException) as exc:
        email.smtp_profile("one")
    assert exc.value.status_code == 404


@pytest.mark.parametrize("invalid", [
    {"smtp_host": "  "}, {"smtp_host": "https://host.test"}, {"smtp_port": 0},
    {"login": "bad"}, {"password": ""}, {"provider": "exchange"}, {"send": False},
])
def test_invalid_stored_profile_never_opens_a_connection(sender, sessions, invalid):
    _, data, _ = sender
    data["email_accounts"][0].update(invalid)
    with pytest.raises(HTTPException):
        email.smtp_profile("one")
    with pytest.raises(HTTPException):
        email.send_via_account("one", **LETTER)
    assert not sessions


def test_isolation_stale_preflight_and_idle_eviction(sender, sessions):
    _, _, pool = sender
    pool.limit = 2
    email.send_via_account("one", **LETTER)
    sessions[0].alive = False
    email.send_via_account("one", **LETTER)
    assert sessions[0].closed.is_set()
    email.send_via_account("two", **LETTER)
    email.send_via_account("three", **LETTER)
    assert len(sessions) == 4 and sessions[1].closed.is_set()
    assert [s.messages[0]["From"] for s in sessions] == [
        "one@example.test", "one@example.test", "two@example.test", "three@example.test"]
    assert all(len(s.messages) == 1 for s in sessions)
    email.stop_poller()
    assert all(s.closed.is_set() for s in sessions)


def test_ttl_closes_without_another_request(sender, sessions):
    _, _, pool = sender
    pool.ttl = 0.05
    email.send_via_account("one", **LETTER)
    assert sessions[0].closed.wait(timeout=2)
    email.send_via_account("one", **LETTER)
    assert len(sessions) == 2


def test_rotation_during_auth_prevents_submission(sender, sessions, monkeypatch):
    client, _, _ = sender

    def login(*_):
        assert client.patch(PATH + "/one", json={"password": "changed"}).is_success

    monkeypatch.setattr(smtplib.SMTP_SSL, "login", login)
    with pytest.raises(email.SMTPUnavailable):
        email.send_via_account("one", **LETTER)
    assert len(sessions) == 1 and sessions[0].closed.is_set() and not sessions[0].messages


def test_busy_connections_are_exclusive_and_bounded(sender, sessions, monkeypatch):
    client, _, pool = sender
    pool.limit, pool.per_account, pool.wait = 2, 1, 0.04
    entered, release = threading.Event(), threading.Event()

    def blocked(smtp, msg):
        smtp.messages.append(msg)
        entered.set()
        assert release.wait(3)
        assert not smtp.closed.is_set()
        return {}

    monkeypatch.setattr(smtplib.SMTP_SSL, "send_message", blocked)
    with ThreadPoolExecutor(max_workers=2) as executor:
        first = executor.submit(email.send_via_account, "one", **LETTER)
        try:
            assert entered.wait(2)
            with pytest.raises(email.SMTPUnavailable):
                email.send_via_account("one", **LETTER)
            entered.clear()
            second = executor.submit(email.send_via_account, "two", **LETTER)
            assert entered.wait(2)
            with pytest.raises(email.SMTPUnavailable):
                email.send_via_account("three", **LETTER)
            assert client.patch(PATH + "/one", json={"send": False}).is_success
            assert len(sessions) == 2 and not sessions[0].closed.is_set()
        finally:
            release.set()
        assert first.result()["ok"] and second.result()["ok"]
    assert sessions[0].closed.is_set() and not sessions[1].closed.is_set()


@pytest.mark.parametrize("failure", ["login", "lost_reply", "partial"])
def test_errors_are_redacted_and_discard_connections(sender, sessions, monkeypatch, caplog, failure):
    client, _, _ = sender

    def fail(smtp, *args):
        if failure != "login":
            smtp.messages.append(args[0])
        if failure == "partial":
            return {"one@example.test": (550, b"private-value")}
        raise TimeoutError("one@example.test / private-value")

    method = "login" if failure == "login" else "send_message"
    monkeypatch.setattr(smtplib.SMTP_SSL, method, fail)
    response = client.post(PATH + "/one/send", json=LETTER)
    assert response.status_code == 502
    assert ("не подтвердил" in response.text) == (failure != "login")
    assert len(sessions) == 1 and sessions[0].closed.is_set()
    assert len(sessions[0].messages) == (failure != "login")
    assert not any(s in response.text + caplog.text for s in ("one@example.test", "private-value"))


@pytest.mark.parametrize("explicit_to", [True, False])
def test_no_second_account_or_recipient_after_lost_reply(sender, sessions, monkeypatch, explicit_to):
    _, data, _ = sender
    if explicit_to:
        data["email"] = {"recipients": "first@example.test, second@example.test"}
    logs = []
    monkeypatch.setattr(store, "read_task", lambda _: {"result": "OK"})
    monkeypatch.setattr(store, "append_log", lambda _, line: logs.append(line))

    def submit(smtp, msg):
        smtp.messages.append(msg)
        raise TimeoutError("private-value / one@example.test")

    monkeypatch.setattr(smtplib.SMTP_SSL, "send_message", submit)
    result = email.send_task_result("test")
    assert not result["ok"] and result["unknown_outcome"]
    assert len(sessions) == len(sessions[0].messages) == 1 and sessions[0].closed.is_set()
    assert not any(s in str(logs) + str(result) for s in ("one@example.test", "private-value"))


def test_next_recipient_only_after_explicit_refusal_before_data(sender, sessions, monkeypatch):
    _, data, _ = sender
    data["email"] = {"recipients": "first@example.test, second@example.test"}
    monkeypatch.setattr(store, "read_task", lambda _: {"result": "OK"})
    monkeypatch.setattr(store, "append_log", lambda *_: None)

    def submit(smtp, msg):
        if msg["To"] == "first@example.test":
            raise smtplib.SMTPRecipientsRefused({"first@example.test": (550, b"private-value")})
        smtp.messages.append(msg)
        return {}

    monkeypatch.setattr(smtplib.SMTP_SSL, "send_message", submit)
    assert email.send_task_result("test")["to"] == "second@example.test"
    assert sessions[0].closed.is_set() and not sessions[0].messages
    assert len(sessions) == 2 and len(sessions[1].messages) == 1


def test_ack_stops_after_uncertain_result(monkeypatch, caplog):
    attempts = []

    def uncertain(*args, **kwargs):
        attempts.append(True)
        raise TimeoutError("private-value")

    monkeypatch.setattr(email, "_send_accounts", lambda: [{"id": "one"}, {"id": "two"}])
    monkeypatch.setattr(email, "_smtp_send", uncertain)
    monkeypatch.setattr(threading.Thread, "start", lambda self: self.run())
    email._send_ack("reply@example.test", "subject", "body")
    assert attempts == [True] and "private-value" not in caplog.text
