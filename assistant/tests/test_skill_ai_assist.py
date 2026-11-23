"""Тесты AI-помощи при создании навыков (S8.2/S8.3/S26.3, T409)."""
import pytest

from server import config, store

B = chr(123)  # открывающая фигурная скобка JSON


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS):
        d.mkdir(parents=True)


@pytest.fixture()
def client(prep):
    from fastapi.testclient import TestClient
    from server import main
    return TestClient(main.app)


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # T499: советник настраивается явно — раньше эти тесты полагались на
    # утечку LLM_ADVISER_PROVIDER из чужих тестов (fallback-пара ollama)
    monkeypatch.setattr(config, "_ROLE_SET",
                        dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        dict(exec=[], adviser=[
                            dict(provider="ollama", model="q3")]))


def test_task_to_skill_creates_draft(prep, client):
    t = store.create_task(text="Проверить дежурство OMS по регламенту")
    r = client.post(f"/api/tasks/{t['id']}/to-skill")
    assert r.status_code == 200
    data = r.json()
    assert data["existed"] is False
    name = data["skill"]["name"]
    assert name == "проверить-дежурство-oms-по-регламенту"[:48]
    sk = store.read_skill(name)
    assert sk["text"] == "Проверить дежурство OMS по регламенту"
    # повторный вызов не перезаписывает, а возвращает существующий
    store.update_skill(name, text="правка владельца")
    r2 = client.post(f"/api/tasks/{t['id']}/to-skill")
    assert r2.json()["existed"] is True
    assert store.read_skill(name)["text"] == "правка владельца"


def test_task_to_skill_unknown_task(prep, client):
    assert client.post("/api/tasks/nope/to-skill").status_code == 404


def test_ai_draft_parses_json(prep, client, monkeypatch):
    from server import llm
    payload = ("```json\n" + B + '"name": "Контроль Очереди!", "text": "шаги", '
               '"inputs": [' + B + '"name": "q", "type": "string"}], '
               '"success_criteria": "очередь пуста"}\n```')
    monkeypatch.setattr(llm, "chat_with_fallback",
                        lambda *a, **k: llm.LLMResponse(text=payload))
    r = client.post("/api/skills/ai-draft", json=dict(prompt="контроль очереди"))
    assert r.status_code == 200
    d = r.json()
    assert d["name"] == "контроль-очереди"  # слаг из «сырого» имени
    assert d["text"] == "шаги"
    assert d["success_criteria"] == ["очередь пуста"]
    assert isinstance(d["inputs"], list)
    # навык НЕ создан — черновик только для подтверждения владельцем
    assert store.read_skill("контроль-очереди") is None


def test_ai_draft_non_json_fallback(prep, client, monkeypatch):
    from server import llm
    monkeypatch.setattr(llm, "chat_with_fallback",
                        lambda *a, **k: llm.LLMResponse(
                            text="Просто текст без JSON"))
    r = client.post("/api/skills/ai-draft", json=dict(prompt="что-то"))
    assert r.status_code == 200
    d = r.json()
    assert "Просто текст" in d["text"]
    assert d["name"]  # слаг из промпта


def test_ai_draft_requires_prompt(prep, client):
    assert client.post("/api/skills/ai-draft", json=dict()).status_code == 400


def test_suggest_stages_returns_proposal(prep, client, monkeypatch):
    from server import llm
    t = store.create_task(text="Сложная задача: аудит и миграция")
    payload = (B + '"summary": "3 этапа", "stages": [' + B +
               '"name": "аудит", "text": "собрать факты", "deps": []}, ' +
               B + '"name": "миграция", "text": "перенести", "deps": ["аудит"]}]}')
    monkeypatch.setattr(llm, "chat_with_fallback",
                        lambda *a, **k: llm.LLMResponse(text=payload))
    r = client.post(f"/api/tasks/{t['id']}/suggest-stages")
    assert r.status_code == 200
    d = r.json()
    assert d["summary"] == "3 этапа"
    assert len(d["stages"]) == 2
    assert d["stages"][1]["deps"] == ["аудит"]
    # предложение НЕ меняет задачу (применяет владелец)
    assert not store.read_task(t["id"]).get("plan")


def test_suggest_stages_adviser_down(prep, client, monkeypatch):
    from server import llm
    t = store.create_task(text="задача")
    def boom(*a, **k):
        raise RuntimeError("provider down")
    monkeypatch.setattr(llm, "chat_with_fallback", boom)
    r = client.post(f"/api/tasks/{t['id']}/suggest-stages")
    assert r.status_code == 502
