import json
from email.message import EmailMessage

import pytest
from fastapi.testclient import TestClient

from server import config, email, leases, store


class ReadOnlyInbox:
    def __init__(self, message):
        self.message = message
        self.fetched = []
        self.flags = b"()"

    def __enter__(self):
        return self

    def __exit__(self, *_):
        pass

    def login(self, login, password):
        assert (login, password) == ("pilot@example.com", "test-password")

    def logout(self):
        pass

    def select(self, folder, *, readonly):
        assert folder == "INBOX" and readonly
        return "OK", [b"6"]

    def uid(self, command, *args):
        if command == "SEARCH":
            assert args == (None, "ALL")
            return "OK", [b"11 12 13 14 15 16"]
        uid, query = args
        assert command == "FETCH"
        assert query == "(FLAGS BODY.PEEK[]<0.262145>)"
        self.fetched.append(uid)
        flags = self.flags if uid == b"16" else b"(\\Seen)"
        return "OK", [(b"1 (FLAGS " + flags + b" BODY[]<0> {42}", self.message), b")"]


@pytest.fixture
def pilot(tmp_path, monkeypatch):
    from server.main import app

    for key in ("SKILLS", "TASKS", "META", "RUNTIME"):
        directory = tmp_path / key.lower()
        directory.mkdir()
        monkeypatch.setattr(config, key, directory)
    source = config.SKILLS / "мой-клон"
    source.mkdir()
    (source / "pilot.json").write_text(json.dumps({
        "account": "pilot@example.com", "mail_folder": "INBOX",
    }), encoding="utf-8")
    task = store.create_task(text="Проверка почты", kind="skill", skill="мой-клон")
    store.update_task(task["id"], skill_inputs={"use_pilot_sources": True, "allow_review": True})
    lease = leases.claim(task["id"], "codex")
    return TestClient(app), task["id"], {"agent": "codex", "run_id": lease["run_id"]}


def test_clone_reads_latest_inbox_letters_without_setting_seen(pilot, monkeypatch):
    client, task_id, lease = pilot
    message = EmailMessage()
    message["From"] = "sender@example.net"
    message["Subject"] = "Вопрос по сводке"
    message["Message-ID"] = "<17@example.net>"
    message.set_content("Можно прислать сводку?")
    message.add_alternative("<p>HTML</p>", subtype="html")
    message.add_attachment(b"hidden attachment", maintype="text", subtype="plain",
                           filename="note.txt")
    mailbox = ReadOnlyInbox(message.as_bytes())
    monkeypatch.setattr(email, "_accounts", lambda: [
        {"login": "other@example.com"},
        {"login": "pilot@example.com", "password": "test-password", "collect": False},
    ])
    monkeypatch.setattr(email, "_imap_connect", lambda _: mailbox)
    response = client.post(f"/api/email/pilot/{task_id}/snapshot", json=lease)
    assert response.status_code == 200, response.text
    result = response.json()
    assert result["status"] == "ok"
    assert mailbox.fetched == [b"16", b"15", b"14", b"13", b"12"]
    assert mailbox.flags == b"()"
    assert result["messages"][0] == {
        "uid": "16", "message_id": "<17@example.net>", "in_reply_to": "",
        "from_name": "", "from_addr": "sender@example.net", "subject": "Вопрос по сводке",
        "date": "", "seen": False, "body": "Можно прислать сводку?",
        "body_partial": False, "files_omitted": True,
    }
    assert result["messages"][1]["seen"] is True


def test_read_only_account_can_be_added_and_checked_without_smtp(pilot, monkeypatch):
    client, _, _ = pilot
    settings = {}
    monkeypatch.setattr(email, "read_settings", settings.copy)
    monkeypatch.setattr(email, "write_settings", settings.update)
    monkeypatch.setattr(email, "_imap_connect", lambda _: ReadOnlyInbox(b""))

    def unexpected_smtp(*args, **kwargs):
        pytest.fail("Проверка IMAP не должна подключаться к SMTP без адреса сервера")

    monkeypatch.setattr(email.smtplib, "SMTP_SSL", unexpected_smtp)
    path = "/api/email/accounts"
    payload = {
        "provider": "custom", "login": "pilot@example.com", "password": "test-password",
        "imap_host": "imap.example.com", "collect": False, "send": False,
    }
    assert client.post(path, json=dict(payload, send=True)).status_code == 400
    response = client.post(path, json=payload)
    assert response.is_success, response.text
    account = response.json()["account"]
    assert not account["smtp_host"] and not account["collect"] and not account["send"]
    assert "password" not in account
    account_path = f"{path}/{account['id']}"
    assert client.post(f"{account_path}/check").json() == {
        "ok": True, "imap": True, "smtp": False, "errors": [],
    }
    assert client.patch(account_path, json={"send": True}).status_code == 400
    assert client.get(path).json() == {"accounts": [account]}


def test_clone_requires_current_lease_and_owner_consent(pilot, monkeypatch):
    client, task_id, lease = pilot
    path = f"/api/email/pilot/{task_id}/snapshot"
    monkeypatch.setattr(email, "_accounts", lambda: [])
    store.update_task(task_id, skill_inputs={
        "use_pilot_sources": True, "allow_review": True, "ask_review": True,
    })
    assert client.post(path, json=dict(lease, run_id="stale")).status_code == 409
    consent = ("Чтение источников пилота\n"
               "1. Читать рабочие источники для этого запуска? — Одобрить чтение")
    assert client.post(path, json=lease).status_code == 403
    note = f"/api/tasks/{task_id}/note"
    assert client.post(note, json={"actor": "agent", "text": consent}).is_success
    assert client.post(path, json=lease).status_code == 403
    assert client.post(note, json={"text": consent}).is_success
    assert client.post(path, json=lease).json() == {
        "source": "Почта", "status": "unavailable", "reason": "Почтовый ящик не подключён",
    }
    store.update_task(task_id, skill_inputs={"use_pilot_sources": True, "allow_review": False})
    assert client.post(path, json=lease).status_code == 403


def test_clone_reads_exchange_only_for_the_selected_run(pilot, monkeypatch):
    client, task_id, lease = pilot
    path = f"/api/email/pilot/{task_id}/snapshot"
    monkeypatch.setattr(email, "_accounts", lambda: [
        {"login": "pilot@example.com", "provider": "exchange", "collect": False},
    ])

    def messages(account, folder, limit, *, include_body, access_token):
        assert account["login"] == "pilot@example.com"
        assert (folder, limit, include_body, access_token) == ("INBOX", 5, True, "")
        return [{
            "uid": "m1", "from_name": "", "from_addr": "sender@example.com",
            "subject": "Вопрос", "date": "", "seen": False, "message_id": "",
            "body": "<p>Письмо &amp; текст</p><script>hidden</script>", "body_html": True,
            "files_omitted": True,
        }], 0

    monkeypatch.setattr(email.exchange_mail, "messages", messages)
    assert client.post(path, json=dict(lease, run_id="stale")).status_code == 409
    result = client.post(path, json=lease).json()
    assert result["status"] == "ok"
    row = result["messages"][0]
    assert row["body"] == "Письмо & текст"
    assert row["seen"] is False and row["files_omitted"] is True


def test_clone_mail_uses_root_reference_to_match_a_reply():
    message = EmailMessage()
    message["In-Reply-To"] = "<previous@example.test>"
    message["References"] = "<root@example.test> <previous@example.test>"
    message.set_content("Готово")
    row = email._clone_mail_message(message.as_bytes(), b"11", b"FLAGS ()")
    assert row["thread_id"] == "<root@example.test>"


def test_clone_mail_marks_partial_content_and_converts_html():
    message = EmailMessage()
    message["Subject"] = "HTML"
    message.set_content("<p>Входящие &amp; сводка</p><style>hidden</style>", subtype="html")
    row = email._clone_mail_message(message.as_bytes(), b"11", b"FLAGS ()")
    assert row["body"] == "Входящие & сводка"
    raw = message.as_bytes() + b"x" * (256 * 1024)
    partial = email._clone_mail_message(raw, b"11", b"FLAGS ()")
    assert partial["body_partial"]
    assert partial["subject"] == "HTML" and not partial["body"]
