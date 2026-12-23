"""Однократный пасс опроса почты (server/email_poll_once.py): __main__
печатает JSON-счётчики poll_accounts_once последней строкой stdout.
"""
import json
import runpy

from server import email as email_mod


def test_main_prints_poll_counters(monkeypatch, capsys):
    stats = dict(accounts=2, fetched=5, errors=0)
    monkeypatch.setattr(email_mod, "poll_accounts_once", lambda: stats)
    runpy.run_path("server/email_poll_once.py", run_name="__main__")
    out = capsys.readouterr().out
    assert json.loads(out.strip().splitlines()[-1]) == stats
