"""Принудительный прогон правил инбокса: capture(ignore_since).

Кейс 21.12 (MR !200 oms/qa/order-manager): правило поправили после сбора —
пост навсегда остался необработанным. capture должен уметь обходить since
только по явному запросу (кнопка «Обработать по правилам»).
"""
import pytest

from server import config, inbox_automation


def _prep_state(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    (tmp_path / "state").mkdir(parents=True, exist_ok=True)


def _skill_rule(since: str) -> dict:
    return {"id": "trigger-test", "rev": 1, "enabled": True, "name": "t",
            "source": "chatzone", "action": "skill", "skill": "oms-mr-approve",
            "since": since,
            "groups": [[{"field": "channel_type", "op": "equals", "value": "direct"}]]}


def _cz_item(received: str) -> dict:
    return {"item_id": "inb-0000000001", "source": "chatzone",
            "external_id": "v-post-0001", "processing_status": "new",
            "received_at": received, "channel_type": "direct",
            "channel": "x", "channel_id": "c1",
            "title": "MR", "body": "https://gitlab.ozon.ru/g/p/-/merge_requests/1"}


def test_capture_respects_since_by_default(tmp_path, monkeypatch):
    _prep_state(tmp_path, monkeypatch)
    rule = _skill_rule("2099-01-01T00:00:00+00:00")
    monkeypatch.setattr(inbox_automation, "_active", lambda: [rule])
    item = _cz_item("2026-12-21T18:00:00+00:00")
    inbox_automation.capture(item)
    # тот же ключ, что строит capture из envelope: без него assert
    # проверял несуществующий файл и не ловил регресс since
    assert inbox_automation.repo.get(
        "incoming",
        inbox_automation.repo.key("urn:assistant:chatzone",
                                  item["external_id"], rule["id"]),
        optional=True) is None


def test_capture_ignore_since_queues_old_item(tmp_path, monkeypatch):
    _prep_state(tmp_path, monkeypatch)
    rule = _skill_rule("2099-01-01T00:00:00+00:00")
    monkeypatch.setattr(inbox_automation, "_active", lambda: [rule])
    item = _cz_item("2026-12-21T18:00:00+00:00")
    inbox_automation.capture(item, ignore_since=True)
    # ключ события: source urn из envelope + external_id поста + id правила
    saved = inbox_automation.repo.get(
        "incoming",
        inbox_automation.repo.key("urn:assistant:chatzone", item["external_id"], rule["id"]),
        optional=True)
    assert saved and saved["status"] == "queued"
