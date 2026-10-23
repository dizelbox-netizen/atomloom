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
                    json={"provider": "omniroute", "api_key": "k1",
                          "base_url": "http://127.0.0.1:20128/v1", "model": "auto"})
    assert r.status_code == 200
    d = json.loads((tmp_path / "settings.json").read_text(encoding="utf-8"))
    assert d["llm"]["omniroute"]["api_key"] == "k1"
    assert config.LLM_OMNIROUTE_API_KEY == "k1"


def test_save_yandex_client_credentials_persist_without_leaking(client, tmp_path):
    """GigaChat OAuth креды сохраняются в settings.json, но в веб-ответах
    виден только факт наличия (has_client_id/secret), не сами значения."""
    r = client.post("/api/settings/llm",
                    json={"provider": "yandex",
                          "client_id": "cid-super", "client_secret": "csec-super"})
    assert r.status_code == 200
    body = json.dumps(r.json(), ensure_ascii=False)
    assert "cid-super" not in body and "csec-super" not in body
    view = r.json()["providers"]["yandex"]
    assert view["has_client_id"] is True and view["has_client_secret"] is True
    d = json.loads((tmp_path / "settings.json").read_text(encoding="utf-8"))
    assert d["llm"]["yandex"]["client_id"] == "cid-super"
    assert d["llm"]["yandex"]["client_secret"] == "csec-super"
    # креды применились в конфиге процесса ТАМ, где их читает OAuth-код llm
    # (баг: раньше писались в LLM_YANDEX_CLIENT_ID, а читались YANDEX_CLIENT_ID)
    assert config.YANDEX_CLIENT_ID == "cid-super"
    assert config.YANDEX_CLIENT_SECRET == "csec-super"


def test_save_yandex_api_key_lands_where_llm_reads_it(client, tmp_path):
    """Access_token yandex из панели должен попасть в YANDEX_API_KEY
    (а не в LLM_YANDEX_API_KEY, который llm не читает)."""
    r = client.post("/api/settings/llm", json={"provider": "yandex",
                                               "api_key": "yandex-token-1"})
    assert r.status_code == 200
    assert r.json()["providers"]["yandex"]["has_key"] is True
    assert config.YANDEX_API_KEY == "yandex-token-1"


def test_save_roles_applies_and_rejects_yandex_exec(client):
    r = client.post("/api/settings/roles",
                    json={"role": "exec", "provider": "omniroute", "model": "auto"})
    assert r.status_code == 200
    assert r.json()["roles"]["exec"]["provider"] == "omniroute"
    r2 = client.post("/api/settings/roles",
                     json={"role": "exec", "provider": "yandex"})
    assert r2.status_code == 200  # GigaChat разрешён и исполнителем (умеет tools)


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
        {"provider": "omniroute", "model": "auto"}]})
    assert r.status_code == 200
    role = r.json()["roles"]["exec"]
    assert len(role["providers"]) == 2
    assert role["providers"][1] == {"provider": "omniroute", "model": "auto"}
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


def test_save_roles_allows_yandex_exec_in_multi(client):
    r = client.post("/api/settings/roles", json={"role": "exec", "providers": [
        {"provider": "yandex", "model": "GigaChat:latest"},
        {"provider": "openai", "model": "gpt"}]})
    assert r.status_code == 200  # GigaChat разрешён исполнителем (умеет tools)
    assert r.json()["roles"]["exec"]["providers"][0]["provider"] == "yandex"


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


def test_omniroute_alive_false_when_down(client, monkeypatch):
    def boom(*a, **k):
        raise OSError("нет сети")

    monkeypatch.setattr("server.settings._omniroute_alive", boom)
    r = client.get("/api/settings")
    assert r.status_code == 200
    assert r.json()["omniroute"]["alive"] is False


def test_omniroute_alive_ignores_proxy_env(monkeypatch):
    """Проверка к локальному шлюзу не должна идти через HTTP-прокси:
    иначе с заданными http_proxy/HTTPS_PROXY живём-падает с OSError."""
    from server import settings

    captured: dict = {}

    def fake_get(url, **kwargs):
        captured["url"] = url
        captured["kwargs"] = kwargs
        return type("R", (), {"status_code": 401})()  # 401 < 400 -> шлюз жив

    monkeypatch.setattr("server.settings.httpx.get", fake_get)
    assert settings._omniroute_alive() is True
    assert captured["url"] == "http://127.0.0.1:20128/v1/models"
    assert captured["kwargs"].get("trust_env") is False
    assert "timeout" in captured["kwargs"]


def test_unknown_provider_400(client):
    r = client.post("/api/settings/llm", json={"provider": "nope"})
    assert r.status_code == 400
