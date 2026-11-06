import json

import pytest
from fastapi.testclient import TestClient

from server import config, llm, main, store


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "SETTINGS_JSON", tmp_path / "settings.json")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "_role_idx", {})
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        yield c


def test_get_settings_hides_secrets(client):
    r = client.post("/api/settings/llm",
                    json={"provider": "openai", "api_key": "sk-SUPER-SECRET",
                          "base_url": "https://api.openai.com/v1"})
    assert r.status_code == 200
    body = json.dumps(r.json(), ensure_ascii=False)
    assert "sk-SUPER-SECRET" not in body
    assert r.json()["providers"]["openai"]["has_key"] is True


def test_save_llm_persists_and_applies(client, tmp_path):
    r = client.post("/api/settings/llm",
                    json={"provider": "groq", "api_key": "k1",
                          "base_url": "https://api.groq.com/openai/v1", "model": "m1"})
    assert r.status_code == 200
    d = json.loads((tmp_path / "settings.json").read_text(encoding="utf-8"))
    assert d["llm"]["groq"]["api_key"] == "k1"
    assert config.LLM_GROQ_API_KEY == "k1"


def test_save_roles_applies(client):
    r = client.post("/api/settings/roles",
                    json={"role": "exec", "provider": "openai", "model": "auto"})
    assert r.status_code == 200
    assert r.json()["roles"]["exec"]["provider"] == "openai"


def test_save_exec_toggles_bridge(client):
    r = client.post("/api/settings/exec", json={"enabled": False,
                                                "max_timeout_s": 30,
                                                "max_bytes": 123})
    assert r.status_code == 200
    assert r.json()["exec"]["enabled"] is False
    assert config.BRIDGE_EXEC_ENABLED is False
    assert config.BRIDGE_EXEC_MAX_TIMEOUT_S == 30


def test_save_roles_multiple_providers(client):
    """Несколько исполнителей: roles.exec.providers сохраняется и применяется."""
    r = client.post("/api/settings/roles", json={"role": "exec", "providers": [
        {"provider": "anthropic", "model": "m1"},
        {"provider": "groq", "model": "m2"}]})
    assert r.status_code == 200
    role = r.json()["roles"]["exec"]
    assert len(role["providers"]) == 2
    assert role["providers"][1] == {"provider": "groq", "model": "m2"}
    assert len(config.llm_roles("exec")) == 2  # применилось в процесс


def test_save_roles_single_provider_keeps_shape(client):
    r = client.post("/api/settings/roles",
                    json={"role": "adviser", "provider": "ollama", "model": "q3"})
    assert r.status_code == 200
    role = r.json()["roles"]["adviser"]
    assert role["provider"] == "ollama"  # совместимость со старым клиентом
    assert role["providers"] == [{"provider": "ollama", "model": "q3"}]


def test_save_roles_clears_with_empty_list(client):
    """Пустой providers очищает роль: «исполнители не выбраны — решает ИИ-агент»."""
    r = client.post("/api/settings/roles", json={"role": "exec", "providers": []})
    assert r.status_code == 200
    role = r.json()["roles"]["exec"]
    assert role["providers"] == []
    assert config.llm_roles("exec") == []  # пусто — это явная настройка, не fallback


def test_llm_test_ok_and_error(client):
    @llm.register_provider("fake-test")
    def fake(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ок")

    @llm.register_provider("fake-broken")
    def broken(model, messages, *, system=None, tools=None, temperature=None):
        raise ValueError("нет ключа")

    r = client.post("/api/settings/llm/test", json={"provider": "fake-test"})
    assert r.status_code == 200 and r.json()["ok"] is True
    r2 = client.post("/api/settings/llm/test", json={"provider": "fake-broken"})
    assert r2.status_code == 200 and r2.json()["ok"] is False
    assert "нет ключа" in r2.json()["error"]


def test_retired_provider_omniroute_purged(client, tmp_path):
    """omniroute удалён (T350): остатки в settings.json вычищаются сами,
    провайдера нет в ответе /api/settings."""
    (tmp_path / "settings.json").write_text(json.dumps(
        {"llm": {"omniroute": {"api_key": "k1", "model": "auto"}}},
        ensure_ascii=False), encoding="utf-8")
    r = client.get("/api/settings")
    assert r.status_code == 200
    assert "omniroute" not in r.json()["providers"]
    d = json.loads((tmp_path / "settings.json").read_text(encoding="utf-8"))
    assert "omniroute" not in (d.get("llm") or {})


def test_unknown_provider_400(client):
    r = client.post("/api/settings/llm", json={"provider": "nope"})
    assert r.status_code == 400


def test_voice_settings_roundtrip(client):
    """Голосовые уведомления (T415): дефолт Светлана, правка, границы rate."""
    r = client.get("/api/settings")
    assert r.status_code == 200
    v = r.json()["voice"]
    assert v["enabled"] is True and v["name"] == "Светлана"
    # пустое имя -> откат к дефолту; rate зажимается в 80..400
    r = client.post("/api/settings/voice",
                    json={"name": "", "rate": 9999, "enabled": False})
    v = r.json()["voice"]
    assert v == {"enabled": False, "name": "Светлана", "rate": 400}
    r = client.post("/api/settings/voice",
                    json={"enabled": True, "name": "Юрий", "rate": 150})
    assert r.json()["voice"] == {"enabled": True, "name": "Юрий", "rate": 150}
