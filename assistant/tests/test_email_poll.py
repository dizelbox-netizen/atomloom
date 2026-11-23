"""Тесты почтового поллера (email.py, механика «письмо → задача»):
моментальная квитанция владельцу, видимость игнорируемых отправителей."""
import email as em
import imaplib

from server import config
from email.message import EmailMessage
from email.utils import formatdate

import pytest

from server import email as email_mod


@pytest.fixture()
def poll_env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    for d in (config.TASKS, config.META):
        d.mkdir(parents=True, exist_ok=True)
    email_mod._SEEN_MAIL.clear()
    monkeypatch.setattr(email_mod, "_POLL_SEEN_PATH",
                        config.META / "email-poll-state.json")
    monkeypatch.setattr(email_mod, "_IMAP_BACKOFF_PATH",
                        config.META / "email-imap-backoff.json")
    yield tmp_path


def _letter(frm, subj, body, mid="<test-mid@example.com>",
            attachments: dict[str, bytes] | None = None):
    msg = EmailMessage()
    msg["From"] = frm
    msg["To"] = "dudorov.assistant@gmail.com"
    msg["Subject"] = subj
    msg["Date"] = formatdate(localtime=False)
    msg["Message-ID"] = mid
    msg.set_content(body)
    for name, data in (attachments or {}).items():
        maintype, _, subtype = (
            "application", "", "octet-stream")
        if name.lower().endswith((".png", ".jpg", ".jpeg")):
            maintype, subtype = "image", "png" if name.endswith(".png") else "jpeg"
        msg.add_attachment(data, maintype=maintype, subtype=subtype, filename=name)
    return msg.as_bytes()


class _FakeImap:
    """Минимальный IMAP-клиент: список UNSEEN-писем, store ничего не делает."""

    def __init__(self, raws):
        self._raws = [raws] if isinstance(raws, bytes) else list(raws)

    def login(self, *a):
        pass

    def select(self, *a):
        return "OK", [str(len(self._raws)).encode()]

    def search(self, *a):
        return "OK", [b" ".join(str(i + 1).encode()
                                for i in range(len(self._raws)))]

    def fetch(self, num, what):
        raw = self._raws[int(num) - 1]
        return "OK", [(b"%s (RFC822 {%d}" % (num, len(raw)), raw), b")"]

    def store(self, *a):
        return "OK", [b""]

    def logout(self):
        pass


@pytest.fixture()
def acks(monkeypatch):
    calls = []
    monkeypatch.setattr(email_mod, "_send_ack",
                        lambda to, subj, body, reply_mid=None: calls.append(
                            {"to": to, "subj": subj, "mid": reply_mid}))
    return calls


def test_new_letter_creates_task_and_ack(poll_env, monkeypatch, acks):
    from server import store
    raw = _letter("dizelbox@gmail.com", "купи хлеб",
                  "текст задачи из письма",
                  mid="<CALrYuefS-test@mail.gmail.com>")
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "dudorov.assistant@gmail.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: _FakeImap(raw))

    st = email_mod.poll_accounts_once()

    assert st["new_tasks"] == 1
    tasks = [t for t in store.list_tasks() if t.get("source") == "email"]
    assert tasks, "задача из письма не создана"
    assert acks, "нет моментальной квитанции"
    assert acks[0]["to"] == "dizelbox@gmail.com"
    assert tasks[0]["id"] in acks[0]["subj"]
    assert acks[0]["mid"] == "<CALrYuefS-test@mail.gmail.com>"


def test_note_letter_appends_note_and_ack(poll_env, monkeypatch, acks):
    from server import store
    t = store.create_task(text="исходная задача", source="web")
    raw = _letter("dizelbox@gmail.com", f"Re: [Ассистент] {t['id']}: результат",
                  "уточнение по задаче")
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: _FakeImap(raw))

    st = email_mod.poll_accounts_once()

    assert st["notes"] == 1
    t2 = store.read_task(t["id"])
    assert any("уточнение по задаче" in n for n in t2.get("notes") or [])
    assert acks and t["id"] in acks[0]["subj"]


def test_skipped_sender_no_task_no_ack(poll_env, monkeypatch, acks):
    from server import store
    raw = _letter("stranger@example.com", "спам", "купите виагру")
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: _FakeImap(raw))

    st = email_mod.poll_accounts_once()

    assert st["skipped_sender"] == 1
    assert st["new_tasks"] == 0 and st["notes"] == 0
    assert not acks
    assert not [t for t in store.list_tasks() if t.get("source") == "email"]


def test_own_mail_x_assistant_sent_skipped(poll_env, monkeypatch, acks):
    """Свои письма с X-Assistant-Sent не превращаются в задачи и не аккуются."""
    from server import store
    msg = em.message_from_bytes(
        _letter("dudorov.assistant@gmail.com", "результат", "текст"))
    msg["X-Assistant-Sent"] = "task-result"
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect",
                        lambda acc: _FakeImap(msg.as_bytes()))

    st = email_mod.poll_accounts_once()

    assert st["skipped_sender"] == 1
    assert st["new_tasks"] == 0
    assert not acks


def test_letter_attachment_saved_into_task(poll_env, monkeypatch, acks):
    """25.10: вложение из письма владельца не подгружалось в задачу —
    поллер брал только текст. Теперь файлы падают в state/inbox и
    линкуются в attachments."""
    from server import store
    raw = _letter("dizelbox@gmail.com", "план комнаты", "смотри чертёж",
                  mid="<attach-1@mail.gmail.com>",
                  attachments={"room.png": b"\x89PNG-fake-bytes"})
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: _FakeImap(raw))

    st = email_mod.poll_accounts_once()

    assert st["new_tasks"] == 1
    t = [t for t in store.list_tasks() if t.get("source") == "email"][0]
    assert t["attachments"], "вложение не попало в задачу"
    rel = t["attachments"][0]
    assert "room.png" in rel
    p = config.INBOX / rel
    assert p.exists() and p.read_bytes() == b"\x89PNG-fake-bytes"


def test_note_letter_attachment_appended_to_task(poll_env, monkeypatch, acks):
    """Вложение из письма-уточнения линкуется к существующей задаче."""
    from server import store
    t = store.create_task(text="исходная", source="web",
                          attachments=["2026/10/25/old.png"])
    raw = _letter("dizelbox@gmail.com", f"Re: [Ассистент] {t['id']}: результат",
                  "новый чертёж", mid="<attach-2@mail.gmail.com>",
                  attachments={"new.png": b"PNG2"})
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: _FakeImap(raw))

    st = email_mod.poll_accounts_once()

    assert st["notes"] == 1
    t2 = store.read_task(t["id"])
    assert "2026/10/25/old.png" in t2["attachments"], "старое вложение потеряно"
    rels = [a for a in t2["attachments"] if a.endswith("new.png")]
    assert rels, "новое вложение не добавлено"
    assert (config.INBOX / rels[0]).read_bytes() == b"PNG2"


def test_own_mail_before_owner_letter_does_not_abort_pass(poll_env, monkeypatch, acks):
    """Регрессия 25.10: UnboundLocalError на X-Assistant-Sent прерывал весь
    пасс аккаунта — письмо владельца после своего письма не обрабатывалось
    вовсе («отправил письмо — никакой реакции»)."""
    from server import store
    own = em.message_from_bytes(
        _letter("dudorov.assistant@gmail.com", "результат T999", "текст",
                mid="<own-1@mail.gmail.com>"))
    own["X-Assistant-Sent"] = "task-result"
    owner = _letter("dizelbox@gmail.com", "задача после своего письма",
                    "текст", mid="<owner-1@mail.gmail.com>")
    monkeypatch.setattr(email_mod, "_poll_accounts",
                        lambda: [{"label": "t", "login": "x@example.com",
                                  "imap_host": "x"}])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect",
                        lambda acc: _FakeImap([own.as_bytes(), owner]))

    st = email_mod.poll_accounts_once()

    assert st["errors"] == 0
    assert st["skipped_sender"] == 1
    assert st["new_tasks"] == 1
    assert acks, "квитанция на письмо владельца не отправлена"


def test_smtp_send_sets_in_reply_to(poll_env, monkeypatch):
    sent = {}

    class _FakeSmtp:
        def __init__(self, *a, **kw):
            pass

        def __enter__(self):
            return self

        def __exit__(self, *a):
            return False

        def login(self, *a):
            pass

        def send_message(self, msg):
            sent["msg"] = msg

    monkeypatch.setattr(email_mod.smtplib, "SMTP_SSL", _FakeSmtp)
    email_mod._smtp_send({"login": "a@b", "smtp_host": "s", "smtp_port": 465,
                          "password": "p"}, "to@x", "subj", "body",
                         reply_mid="<mid@x>")
    m = sent["msg"]
    assert m["X-Assistant-Sent"]
    assert m["In-Reply-To"] == "<mid@x>"
    assert "<mid@x>" in (m["References"] or "")


def test_poll_accounts_fallback_skips_empty_creds(monkeypatch):
    """Фолбэк на старую форму «Уведомления → Email» без логина не даёт
    пустой аккаунт: логин пустым ящиком = Gmail «Empty username or
    password» пачками (T852, 13.11)."""
    from server import notify

    class _Rw:
        def __setattr__(self, k, v):
            object.__setattr__(self, k, v)

    monkeypatch.setattr(notify, "_em_cfg",
                        lambda: {"imap_user": "", "imap_pass": "",
                                 "imap_host": "imap.gmail.com"})
    accs = email_mod._poll_accounts()
    assert accs == [], "пустой аккаунт не должен попадать в поллер"

    monkeypatch.setattr(notify, "_em_cfg",
                        lambda: {"imap_user": "dudorov.assistant@gmail.com",
                                 "imap_pass": "x",
                                 "imap_host": "imap.gmail.com"})
    accs = email_mod._poll_accounts()
    assert len(accs) == 1 and accs[0]["login"] == "dudorov.assistant@gmail.com"

def test_imap_limit_error_sets_backoff_and_skips(poll_env, monkeypatch, acks):
    """«Too many simultaneous connections» ставит файловый бэкофф: следующий
    пасс аккаунт пропускает — пачка ошибок гасится (T852, ночь 13.11: серия
    рестартов 00:09–00:36 дала 34 ошибки подряд)."""

    def _limited(acc):
        raise imaplib.IMAP4.error("Too many simultaneous connections")

    acc = {"label": "t", "login": "x@example.com", "imap_host": "x"}
    monkeypatch.setattr(email_mod, "_poll_accounts", lambda: [acc])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", _limited)

    st = email_mod.poll_accounts_once()
    assert st["errors"] == 1 and st["backoff_skipped"] == 0

    st2 = email_mod.poll_accounts_once()
    assert st2["backoff_skipped"] == 1
    assert st2["checked"] == 0 and st2["errors"] == 0


def test_other_imap_error_no_backoff(poll_env, monkeypatch, acks):
    """Прочие ошибки IMAP бэкофф не ставят — аккаунт продолжает опроситься."""

    def _boom(acc):
        raise ConnectionError("connection reset by peer")

    acc = {"label": "t", "login": "x@example.com", "imap_host": "x"}
    monkeypatch.setattr(email_mod, "_poll_accounts", lambda: [acc])
    monkeypatch.setattr(email_mod, "_allowed_senders",
                        lambda: {"dizelbox@gmail.com"})
    monkeypatch.setattr(email_mod, "_imap_connect", _boom)

    st = email_mod.poll_accounts_once()
    assert st["errors"] == 1 and st["backoff_skipped"] == 0
    assert not email_mod._imap_backoff_active(acc)

    st2 = email_mod.poll_accounts_once()
    assert st2["errors"] == 1 and st2["checked"] == 1

