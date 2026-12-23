"""IDLE-наблюдатель ящика (server/email_idle_watch.py): push-событие,
тишина по таймауту, IMAP без IDLE, поведение __main__-блока подпроцесса.

__main__ переисполняется через runpy, поэтому стабится только server.email
(_imap_connect и бэкофф) — реальный код наблюдателя выполняется целиком.
"""
import runpy
import socket

import pytest

from server import email as email_mod

ACC = dict(label="test", login="u", password="p", imap_host="h", imap_port=993)


class _FakeSock:
    def __init__(self):
        self.timeouts = []

    def settimeout(self, value):
        self.timeouts.append(value)


class _FakeImap:
    """Минимальный мок IMAP4_SSL: ответы задаёт список lines."""

    def __init__(self, lines, *, raise_on_readline=None):
        self._lines = list(lines)
        self._raise = raise_on_readline
        self.sent = []
        self.sock = _FakeSock()
        self.logged_out = False

    def login(self, user, password):
        assert user and password

    def select(self, mailbox):
        assert mailbox == "INBOX"

    def send(self, data):
        self.sent.append(data)

    def readline(self):
        if self._lines:
            return self._lines.pop(0)
        if self._raise is not None:
            raise self._raise
        return b""

    def logout(self):
        self.logged_out = True


@pytest.fixture()
def install_conn(monkeypatch):
    holder = dict()

    def install(connection):
        holder["conn"] = connection
        monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: connection)
        return connection

    return install


def test_watch_push_exists(install_conn):
    conn = install_conn(_FakeImap([b"+ idling\r\n", b"* 5 EXISTS\r\n"]))
    from server import email_idle_watch
    assert email_idle_watch._watch(ACC) is True
    assert b"WIDLE1 IDLE\r\n" in conn.sent
    assert b"DONE\r\n" in conn.sent
    assert conn.logged_out is True
    # после пуша таймаут чтения возвращают к короткому для DONE
    assert conn.sock.timeouts == [email_idle_watch._IDLE_WAIT_S, 15]


def test_watch_recent_counts_as_event(install_conn):
    install_conn(_FakeImap([b"+ idling\r\n", b"* 1 RECENT\r\n"]))
    from server import email_idle_watch
    assert email_idle_watch._watch(ACC) is True


def test_watch_timeout_is_silence(install_conn):
    """Тишина в IDLE — норма: второе чтение упирается в таймаут."""
    conn = _FakeImap([b"+ idling\r\n"], raise_on_readline=socket.timeout())
    install_conn(conn)
    from server import email_idle_watch
    assert email_idle_watch._watch(ACC) is False
    assert conn.sock.timeouts == [email_idle_watch._IDLE_WAIT_S, 15]


def test_watch_idle_unsupported(install_conn):
    conn = install_conn(_FakeImap([b"WIDLE1 BAD unsupported\r\n"]))
    from server import email_idle_watch
    assert email_idle_watch._watch(ACC) is False
    assert conn.logged_out is True


def _run_main(monkeypatch, accounts, connection, *, backoff=None):
    """Готовит server.email к запуску __main__-блока наблюдателя."""
    monkeypatch.setattr(email_mod, "_poll_accounts", lambda: accounts)
    monkeypatch.setattr(email_mod, "_imap_backoff_active", lambda acc: False)
    monkeypatch.setattr(email_mod, "_imap_connect", lambda acc: connection)
    recorded = dict()
    if backoff is not None:
        monkeypatch.setattr(email_mod, "_imap_backoff_set", backoff)
    return recorded


def test_main_push_raises_exit_42(tmp_path, monkeypatch):
    conn = _FakeImap([b"+ idling\r\n", b"* 5 EXISTS\r\n"])
    _run_main(monkeypatch, [dict(ACC)], conn)
    with pytest.raises(SystemExit) as ei:
        runpy.run_path("server/email_idle_watch.py", run_name="__main__")
    assert ei.value.code == 42
    assert conn.logged_out is True


def test_main_quiet_exits_zero(tmp_path, monkeypatch):
    conn = _FakeImap([b"+ idling\r\n"], raise_on_readline=socket.timeout())
    _run_main(monkeypatch, [dict(ACC)], conn)
    with pytest.raises(SystemExit) as ei:
        runpy.run_path("server/email_idle_watch.py", run_name="__main__")
    assert ei.value.code == 0


def test_main_error_exits_125(tmp_path, monkeypatch, capsys):
    class _Broken:
        def login(self, user, password):
            raise RuntimeError("boom")

    _run_main(monkeypatch, [dict(ACC)], _Broken())
    with pytest.raises(SystemExit) as ei:
        runpy.run_path("server/email_idle_watch.py", run_name="__main__")
    assert ei.value.code == 125
    assert "RuntimeError" in capsys.readouterr().err


def test_main_imap_limit_sets_backoff(tmp_path, monkeypatch):
    class _Limited:
        def login(self, user, password):
            raise RuntimeError("Too many simultaneous connections")

    recorded = dict()
    _run_main(monkeypatch, [dict(ACC)], _Limited(),
              backoff=lambda acc: recorded.setdefault("backoff", acc))
    with pytest.raises(SystemExit) as ei:
        runpy.run_path("server/email_idle_watch.py", run_name="__main__")
    assert ei.value.code == 125
    assert recorded["backoff"]["label"] == "test"


def test_main_backoff_account_skipped(tmp_path, monkeypatch):
    monkeypatch.setattr(email_mod, "_poll_accounts", lambda: [dict(ACC)])
    monkeypatch.setattr(email_mod, "_imap_backoff_active", lambda acc: True)

    def fail_connect(acc):
        raise AssertionError("соединение для бэкофф-аккаунта не открываем")

    monkeypatch.setattr(email_mod, "_imap_connect", fail_connect)
    with pytest.raises(SystemExit) as ei:
        runpy.run_path("server/email_idle_watch.py", run_name="__main__")
    assert ei.value.code == 0
