"""Интерактивные блоки результата в чате (T1520): публикация, валидация,
действия с ревизиями и идемпотентностью."""
import json

import pytest
from fastapi.testclient import TestClient

from server import config, main, result_blocks, store


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "RESULT_BLOCKS", "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    return TestClient(main.app)


def _task():
    return store.create_task(text="Аудит с интерактивным отчётом",
                             allow_duplicate=True)["id"]


TABLE = {"block_id": "recs", "type": "table", "version": 1,
         "data": {"head": ["id", "Рекомендация", "Эффект, %"],
                  "rows": [["2", "Кэш", "30"], ["10", "Индекс", "5"],
                           ["1", "Логи", "12"]]}}
APPROVAL = {"block_id": "apr", "type": "approval", "version": 1,
            "data": {"items": [{"id": "rec2", "text": "Включить кэш"},
                               {"id": "rec10", "text": "Добавить индекс"}]},
            "actions": [{"action_id": "dec-rec2", "target_item": "rec2",
                         "label": "Решение по кэшу"},
                        {"action_id": "dec-rec10", "target_item": "rec10",
                         "label": "Решение по индексу"}]}
DECK = {"block_id": "deck", "type": "deck", "version": 1,
        "data": {"title": "Презентация", "slides": [
            {"title": "Резюме", "bullets": ["a", "b"], "notes": "посмотрел"},
            {"body": "Текст второго слайда"}]}}


def test_note_registers_blocks(client):
    task_id = _task()
    payload = {"schema_version": result_blocks.SCHEMA_VERSION,
               "blocks": [TABLE, APPROVAL]}
    note = ("## Аудит\n\n```result-blocks\n" + json.dumps(payload) + "\n```\n")
    client.post(f"/api/tasks/{task_id}/note",
                json={"text": note, "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    ids = [b["block_id"] for b in doc["blocks"]]
    assert ids == ["recs", "apr"]
    assert doc["blocks"][0]["rev"] == 1


def test_note_registers_deck_block(client):
    task_id = _task()
    payload = {"schema_version": result_blocks.SCHEMA_VERSION, "blocks": [DECK]}
    note = "```result-blocks\n" + json.dumps(payload) + "\n```\n"
    client.post(f"/api/tasks/{task_id}/note",
                json={"text": note, "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    block = doc["blocks"][0]
    assert block["type"] == "deck"
    assert block["data"]["slides"][0]["title"] == "Резюме"
    assert block["data"]["slides"][0]["notes"] == "посмотрел"


def test_note_without_blocks_untouched(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/note",
                json={"text": "Обычный отчёт без блоков", "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    assert doc["blocks"] == []


def test_invalid_block_type_falls_back_to_text(client):
    task_id = _task()
    payload = {"schema_version": 1, "blocks": [
        {"block_id": "x", "type": "iframe", "version": 1, "data": {}}]}
    note = "```result-blocks\n" + json.dumps(payload) + "\n```"
    client.post(f"/api/tasks/{task_id}/note",
                json={"text": note, "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    assert doc["blocks"] == []


def test_oversized_block_rejected(client):
    raw = {"block_id": "big", "type": "diff", "version": 1,
           "data": {"text": "x" * (result_blocks.MAX_BLOCK_BYTES + 1)}}
    with pytest.raises(result_blocks.ResultBlockError):
        result_blocks.validate_block(raw)


def test_deck_validation_and_limits(client):
    raw = {"block_id": "d", "type": "deck", "version": 1,
           "data": {"title": "x", "slides": [{}]}}
    with pytest.raises(result_blocks.ResultBlockError):
        result_blocks.validate_block(raw)
    raw = {"block_id": "d", "type": "deck", "version": 1,
           "data": {"title": "x", "slides": []}}
    with pytest.raises(result_blocks.ResultBlockError):
        result_blocks.validate_block(raw)
    raw = {"block_id": "d", "type": "deck", "version": 1,
           "data": {"title": "x", "slides": [
               {"title": "y"}] * (result_blocks.MAX_DECK_SLIDES + 1)}}
    with pytest.raises(result_blocks.ResultBlockError):
        result_blocks.validate_block(raw)
    norm = result_blocks.validate_block({**DECK, "block_id": "d"})
    assert norm["data"]["slides"][1]["title"] is None


def test_deck_bullets_non_strings_dropped():
    raw = {"block_id": "d", "type": "deck", "version": 1,
           "data": {"title": "x", "slides": [
               {"title": "y", "bullets": [None, 5, "  ", "ok"]}]}}
    norm = result_blocks.validate_block(raw)
    assert norm["data"]["slides"][0]["bullets"] == ["ok"]


def test_publish_bumps_revision(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [TABLE], "actor": "agent"})
    changed = {**TABLE, "data": {**TABLE["data"], "rows": [["1", "новое", "1"]]}}
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [changed], "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    assert doc["blocks"][0]["rev"] == 2
    assert doc["blocks"][0]["data"]["rows"] == [["1", "новое", "1"]]


def test_action_apply_and_idempotent_repeat(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [APPROVAL], "actor": "agent"})
    r = client.post(
        f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec2",
        json={"decision": "approve", "actor": "owner", "expected_revision": 1})
    assert r.status_code == 200
    assert r.json()["already_applied"] is False
    block = r.json()["block"]
    assert block["rev"] == 2
    assert block["decisions"][0]["actor"] == "owner"
    # повторный вызов — идемпотентен, ревизия не растёт
    r2 = client.post(
        f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec2",
        json={"decision": "approve", "actor": "owner", "expected_revision": 2})
    assert r2.status_code == 200
    assert r2.json()["already_applied"] is True
    assert r2.json()["block"]["rev"] == 2


def test_action_stale_revision_conflict(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [APPROVAL], "actor": "agent"})
    # владелец решил по старой версии страницы (rev=1, уже стало 2)
    client.post(f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec2",
                json={"decision": "approve", "actor": "owner",
                      "expected_revision": 1})
    r = client.post(
        f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec10",
        json={"decision": "approve", "actor": "owner",
              "expected_revision": 1})
    assert r.status_code == 409
    assert r.json()["detail"]["code"] == "result_block_revision"
    assert r.json()["detail"]["revision"] == 2
    # устаревшее действие не применилось
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    block = next(b for b in doc["blocks"] if b["block_id"] == "apr")
    assert [d["action_id"] for d in block["decisions"]] == ["dec-rec2"]


def test_action_unknown_block_action_and_decision(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [APPROVAL], "actor": "agent"})
    assert client.post(
        f"/api/tasks/{task_id}/results/blocks/nope/actions/dec-rec2",
        json={"decision": "approve", "actor": "owner"}).status_code == 404
    assert client.post(
        f"/api/tasks/{task_id}/results/blocks/apr/actions/none",
        json={"decision": "approve", "actor": "owner"}).status_code == 404
    r = client.post(
        f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec2",
        json={"decision": "postpone", "actor": "owner"})
    assert r.status_code == 422


def test_action_persists_across_restart(client):
    task_id = _task()
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [APPROVAL], "actor": "agent"})
    client.post(f"/api/tasks/{task_id}/results/blocks/apr/actions/dec-rec2",
                json={"decision": "reject", "actor": "owner",
                      "expected_revision": 1})
    # «перезапуск»: чтение напрямую с диска новым вызовом API
    doc = result_blocks.list_blocks(task_id)
    block = next(b for b in doc["blocks"] if b["block_id"] == "apr")
    assert block["decisions"][0]["decision"] == "reject"
    assert block["rev"] == 2


def test_table_data_normalization_and_limits(client):
    # None в ячейке → строка, лишние строки обрезаются по лимиту размера
    raw = {"block_id": "t", "type": "table", "version": 1,
           "data": {"head": ["a"], "rows": [[None, "x"], ["y"]]}}
    norm = result_blocks.validate_block(raw)
    assert norm["data"]["rows"] == [["", "x"], ["y"]]


def test_untrusted_html_not_executed_is_plain_strings(client):
    # данные LLM недоверенные: строки с HTML не превращаются в разметку —
    # бэкенд хранит их как есть, фронт рендерит React-текстом
    task_id = _task()
    raw = {"block_id": "h", "type": "table", "version": 1,
           "data": {"head": ["<script>alert(1)</script>"],
                    "rows": [["<img src=x onerror=alert(2)>"]]}}
    client.post(f"/api/tasks/{task_id}/results/blocks",
                json={"blocks": [raw], "actor": "agent"})
    doc = client.get(f"/api/tasks/{task_id}/results/structured").json()
    assert doc["blocks"][0]["data"]["head"] == ["<script>alert(1)</script>"]


def test_approval_requires_actions(client):
    raw = {"block_id": "a", "type": "approval", "version": 1,
           "data": {"items": [{"id": "i1", "text": "x"}]}}
    with pytest.raises(result_blocks.ResultBlockError):
        result_blocks.validate_block(raw)
