"""Real AtomLoom runs, persisted callbacks and a Telegram transport with no network."""
import asyncio
import json
import os
import subprocess
import sys
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock

import pytest

from server import attention, config, loom, loom_repo as repo, security, store
from server.telegram import auth, loom as bot, router, views
from tests.test_atomloom import fixture, inbox_flow as inbox_flow, local_host as local_host, publish


@pytest.fixture
def client(monkeypatch):
    cfg = dict(owner_user="10", chat_id="10", allowed_users=["10", "20"])
    monkeypatch.setattr(auth, "_tg_section", lambda: cfg)
    cl = AsyncMock()
    cl.send_message.return_value = {"message_id": 42}
    cl.edit_message.return_value = True
    return cl


def command(client, argument=""):
    msg = {"from": {"id": 10}, "chat": {"id": 10, "type": "private"},
           "message_id": 17, "text": "/loom " + argument}
    asyncio.run(router.handle_message(msg, client))
    return client.send_message.await_args.args[1:]


def callback(token, *, user=10, chat=10, message=42, mode="private"):
    return {"id": "query", "from": {"id": user}, "data": token,
            "message": {"message_id": message, "chat": {"id": chat, "type": mode}}}


def click(client, token, **kwargs):
    asyncio.run(router.handle_callback(callback(token, **kwargs), client))


def buttons(markup):
    return {b["text"]: b["callback_data"] for row in markup["inline_keyboard"] for b in row}


def review(client):
    publish("owner-review")
    r = loom.start("owner-review", 1, {"text": "private request"}, "review")
    body, markup = command(client, r["task"])
    assert "private request" not in body and "1/3" in body and "review" in body
    assert body.endswith(views.API + "/?page=attention")
    row = buttons(markup)
    assert list(row) == ["Подробнее", "Приостановить", "Остановить"]
    assert all(len(data.encode()) <= 64 for data in row.values())
    return r, row


def test_list_opens_one_current_result_and_no_raw_output(local_host, client):
    assert command(client) == ("Запусков пока нет.", None)
    publish()
    r = loom.start("new-open-items", 1, fixture("input"), "example")
    text, markup = command(client)
    assert "C, B" in text and "4/4" in text
    detail, = buttons(markup).values()
    assert len(repo.items("callbacks")) == 1
    click(client, detail)
    chat, message, body, keyboard = client.edit_message.await_args.args
    assert (chat, message, keyboard) == ("10", 42, None)
    assert body.count("C, B") == 1 and "эталоном" in body and "Только новые" in body
    click(client, detail)
    assert client.edit_message.await_count == 1
    assert len(repo.items("callbacks")) == 1
    # A later attempt superseded the displayed task. An old callback must
    # not continue presenting that result as the current one.
    store.update_task(r["task"], loom_run=repo.key("later"))
    click(client, detail)
    body = client.edit_message.await_args.args[2]
    assert "Нет актуального результата" in body and "C, B" not in body
    assert client.edit_message.await_count == 2
    assert client.send_message.await_count == 2


def test_button_requires_same_owner_chat_message_and_unexpired_token(local_host, client, monkeypatch):
    r, row = review(client)
    token = row["Остановить"]
    cb = repo.get("callbacks", token[5:])
    assert cb["message"] == 42 and cb["run"] == r["id"] and cb["revision"] == r["rev"]
    for changes in (dict(user=20), dict(chat=20), dict(mode="group"), dict(message=17)):
        click(client, token, **changes)
    click(client, "loom:../../bad")
    auth._tg_section().update(owner_user="20", chat_id="20")
    click(client, token, user=20, chat=20)
    auth._tg_section().update(owner_user="10", chat_id="10")
    assert not client.edit_message.await_count
    assert repo.get("callbacks", token[5:]) == cb
    monkeypatch.setattr(bot, "time", SimpleNamespace(time=lambda: cb["expires"]))
    click(client, token)
    assert "истёк" in client.edit_message.await_args.args[2]
    assert client.edit_message.await_args.args[3] is None
    click(client, token)
    assert client.edit_message.await_count == 1
    assert repo.get("runs", r["id"]) == r
    audit = security.audit_rows()
    assert any(a.get("error") == "expired" for a in audit)
    assert token[5:] not in json.dumps(audit)


def test_one_control_after_network_failure_concurrent_retry_and_restart(local_host, client, monkeypatch):
    r, row = review(client)
    pause = row["Приостановить"]
    control = Mock(wraps=loom.control)
    monkeypatch.setattr(loom, "control", control)
    client.edit_message.side_effect = [False, True, True]
    click(client, pause)
    paused = repo.get("runs", r["id"])
    assert paused["status"] == "paused"
    assert not repo.get("callbacks", pause[5:]).get("delivered")

    async def retry():
        await asyncio.gather(*(router.handle_callback(callback(pause), client) for _ in range(3)))

    asyncio.run(retry())
    control.assert_called_once_with(r["id"], r["rev"], "pause")
    assert client.edit_message.await_count == 2
    assert "На паузе" in client.edit_message.await_args.args[2]
    assert repo.get("callbacks", pause[5:]).get("delivered")
    # A clean interpreter must use the on-disk receipt, with no in-memory locks
    # or Telegram offset available from the process that applied the command.
    env = dict(os.environ, ASSISTANT_NO_DOTENV="1", ASSISTANT_STATE_DIR=str(config.STATE),
               ASSISTANT_ATOMLOOM="1", PYTHONDONTWRITEBYTECODE="1")
    subprocess.run([sys.executable, "-c", """
import asyncio, json, sys
from unittest.mock import AsyncMock
from server.telegram import auth, router
auth._tg_section = lambda: {"owner_user":"10", "chat_id":"10"}
client = AsyncMock()
asyncio.run(router.handle_callback(json.load(sys.stdin), client))
client.answer_callback.assert_awaited_once()
client.edit_message.assert_not_awaited()
client.send_message.assert_not_awaited()
"""], input=json.dumps(callback(pause)), text=True, check=True, timeout=20, env=env)
    assert repo.get("runs", r["id"]) == paused
    click(client, row["Остановить"])
    body, markup = client.edit_message.await_args.args[2:]
    assert "устарела" in body and "На паузе" in body
    assert "Приостановить" not in buttons(markup)
    assert repo.get("runs", r["id"]) == paused
    assert len([a for a in security.audit_rows() if a["tool"] == "atomloom.telegram.pause"]) == 1
    assert client.send_message.await_count == 1


def test_owner_decision_only_in_attention_and_old_stop_shows_current_state(local_host, client):
    r, row = review(client)
    item, = attention._items_from_tasks([store.read_task(r["task"])])
    for repeat in (False, True):
        response = attention.act(item["attention_id"], "answer", note="private decision",
                                 expected_revision=r["task_rev"])
        assert response["repeated"] is repeat
    done = repo.get("runs", r["id"])
    assert done["status"] == "succeeded"
    for _ in range(2):
        click(client, row["Остановить"])
    chat, mid, text, keyboard = client.edit_message.await_args.args
    assert (chat, mid, keyboard) == ("10", 42, None)
    assert "устарела" in text and "Выполнено" in text and "3/3" in text
    assert "private" not in text and "attention" not in text
    assert client.send_message.await_count == client.edit_message.await_count == 1
    assert repo.get("runs", r["id"]) == done
    assert len([e for e in done["history"] if e["status"] == "answer"]) == 1


def test_stop_and_late_repeat_cannot_reapply_or_erase_final_card(local_host, client, monkeypatch):
    r, row = review(client)
    token = row["Остановить"]
    click(client, token)
    stopped = repo.get("runs", r["id"])
    assert stopped["status"] == "canceled" and store.read_task(r["task"])["status"] == "dropped"
    assert "Остановлено" in client.edit_message.await_args.args[2]
    assert client.edit_message.await_args.args[3] is None
    click(client, token)
    expires = max(cb["expires"] for cb in repo.items("callbacks"))
    monkeypatch.setattr(bot, "time", SimpleNamespace(time=lambda: expires + 1))
    click(client, token)
    click(client, row["Приостановить"])
    assert client.edit_message.await_count == client.send_message.await_count == 1
    assert repo.get("runs", r["id"]) == stopped


def test_failed_send_never_enables_a_button_or_edits_another_card(local_host, client, monkeypatch):
    publish("owner-review")
    r = loom.start("owner-review", 1, {"text": "test"}, "unbound")
    client.send_message.return_value = None
    _, markup = command(client, r["id"])
    token = buttons(markup)["Остановить"]
    click(client, token)
    monkeypatch.setattr(bot, "enabled", lambda: False)
    click(client, token)
    assert not client.edit_message.await_count
    assert repo.get("runs", r["id"]) == r


def test_legacy_plan_and_replaced_result_are_not_success_receipts(local_host, client):
    publish()
    r = loom.start("new-open-items", 1, fixture("input"), "superseded")
    r["attempt"] = "different-attempt"
    repo.save("runs", r)
    body, _ = command(client, r["id"])
    assert "Нет актуального результата" in body and "C, B" not in body
    r["name"] = "oms-mr-approve"
    repo.save("runs", r)
    body, _ = command(client, r["id"])
    assert "Только проверка плана" in body and "Одобрение MR не выполнялось" in body


@pytest.mark.parametrize("button,reaction,expected", [
    ("ready", "reacted", "GitLab подтвердил одобрение MR"),
    ("approved", "reacted", "MR уже был одобрен"),
    ("no_button", "reacted", "Нет доступной кнопки Approve"),
    ("ready", "reaction_failed", "ChatZone не подтвердил реакцию"),
])
def test_approval_requires_confirmations_and_no_secret_payload(inbox_flow, client, button, reaction, expected):
    auto, _, post, state, push = inbox_flow
    state.update(button=button, reaction=reaction)
    assert push() and auto.process_one()
    run, = repo.items("runs")
    body, markup = command(client, run["id"])
    assert expected in body and markup is None
    assert "sample/project" not in body and post["id"] not in body and "a"*40 not in body
    assert ("Входящее закрыто" in body) is (run["status"] == "succeeded")
    if run["status"] == "succeeded":
        for key in ("sha", "reaction", "resolved", "approval"):
            missing = run["evidence"].pop(key)
            repo.save("runs", run)
            body, _ = command(client, run["id"])
            assert "Нет подтверждения" in body and "Входящее закрыто" not in body
            run["evidence"][key] = missing
    elif reaction == "reaction_failed":
        assert "GitLab подтвердил одобрение MR" in body
