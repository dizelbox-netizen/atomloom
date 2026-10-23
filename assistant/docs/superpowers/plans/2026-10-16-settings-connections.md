# «Подключения»: страница настроек + провайдер OmniRoute — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Использовать superpowers:executing-plans для
> реализации этого плана по задачам (Native/inline, как предыдущий план). Шаги — чекбоксы.

**Goal:** Страница «Подключения» в веб-морде: управление LLM-провайдерами (включая локальный
шлюз **OmniRoute**), флаги консоли/моста, индикация внешних интеграций; настройки хранятся в
`state/settings.json` (секреты — только там и в памяти, не в git, не в вебе).

**Architecture:** `config.py` учится читать `state/settings.json` поверх env (публичный
`apply_settings(data)` для рантайма); `server/llm.py` получает провайдера `omniroute`
(openai-совместимый через существующий `_openai_style`); новый `server/settings.py` — REST
`/api/settings/*`; `bridge.py` уважает `BRIDGE_EXEC_ENABLED`; веб — компонент
`SettingsPanel.tsx` + функции в `web/src/api.ts`, кнопка в `App.tsx`.

**Tech Stack:** Python 3.11, FastAPI, httpx, pytest, React 18 + Vite + Tailwind.

**Spec:** [docs/superpowers/specs/2026-10-16-settings-connections-design.md](../specs/2026-10-16-settings-connections-design.md)

## Global Constraints

- Работать только внутри `assistant/` (монорепо — не трогать соседние каталоги).
- **Коммиты ОТКЛЮЧЕНЫ** (решение пользователя): шаги `git commit` не выполняются;
  фиксация = запись файлов; в ledger (`.superpowers/sdd/<this-plan>/progress.md`)
  пишутся строки `Task N: complete` и `Ruling:`.
- Секреты (API-ключи) — только в `state/settings.json` (chmod 600) и env процесса;
  **не логировать**, не возвращать в веб-ответах (только `has_key`), не писать в
  `state/tasks/*.md` и web-UI.
- Все исходящие HTTP-запросы — с таймаутом (правило o3).
- Не ломать существующее: клиентское `interactive`-поведение, существующие провайдеры,
  все текущие тесты (режим `BRIDGE_EXEC_ENABLED` по умолчанию включён).
- Прогон тестов: `.venv/bin/python -m pytest tests/ -q`; сборка фронта: `cd web && npm run build`.

## Review Focus

Не покрыто обычными шагами — проверить осознанно:
- Секреты не утекают: `GET /api/settings` (и ответы всех POST) не содержат значения ключей
  ни в одном поле (движок ответа перебирается построчно).
- Битый `state/settings.json` (не JSON) → сервер стартует с дефолтами, не падает.
- Выключение `exec`: роут `/api/bridge/exec` → 403, инструмент `bash` → `ok:false` с
  «exec disabled»; старые тесты не ломаются (дефолт включён).
- `omniroute.alive`: демон не запущен/нет сети → `false`, не исключение, `/api/settings` жив.
- Роль `exec` для `yandex` (нет tools) → 400; роли реально применяются к конфигу
  (исполнитель/советник меняются в рантайме).
- `POST /api/settings/llm/test`: ошибка провайдера → `{ok:false, error}` (не 500).

---

## Task 1: Конфиг читает `state/settings.json` + поля OmniRoute

**Files:**
- Modify: `server/config.py` (импорты json/sys, `SETTINGS_JSON`, `apply_settings`,
  `_load_settings`, новые дефолты)
- Modify: `tests/test_config.py`

**Interfaces:**
- Produces: `config.apply_settings(data: dict) -> None` (переприменяет настройки в рантайме),
  `config.SETTINGS_JSON: Path`, переменные `LLM_OMNIROUTE_BASE_URL/API_KEY/MODEL`,
  `BRIDGE_EXEC_ENABLED`. Потребляется Task 3 (`settings.py`) и Task 4 (`bridge.py`).

- [ ] **Step 1: тест — settings.json накладывается на конфиг**

Добавить в `tests/test_config.py`:

```python
def test_apply_settings_overrides_config(monkeypatch):
    from server import config as cfg
    old = {k: getattr(cfg, k) for k in (
        "LLM_OMNIROUTE_BASE_URL", "LLM_OMNIROUTE_API_KEY", "LLM_EXEC_PROVIDER",
        "LLM_EXEC_MODEL", "LLM_ADVISER_MODEL", "BRIDGE_EXEC_ENABLED",
        "BRIDGE_EXEC_MAX_TIMEOUT_S", "BRIDGE_EXEC_MAX_BYTES")}
    try:
        cfg.apply_settings({
            "llm": {"omniroute": {"base_url": "http://x/v1", "api_key": "k1",
                                  "model": "auto"}},
            "roles": {"exec": {"provider": "omniroute", "model": "auto"},
                      "adviser": {"provider": "ollama", "model": "q3"}},
            "exec": {"enabled": False, "max_timeout_s": 30, "max_bytes": 123},
        })
        assert cfg.LLM_OMNIROUTE_BASE_URL == "http://x/v1"
        assert cfg.LLM_OMNIROUTE_API_KEY == "k1"
        assert cfg.LLM_EXEC_PROVIDER == "omniroute"
        assert cfg.LLM_EXEC_MODEL == "auto"
        assert cfg.LLM_ADVISER_MODEL == "q3"
        assert cfg.BRIDGE_EXEC_ENABLED is False
        assert cfg.BRIDGE_EXEC_MAX_TIMEOUT_S == 30
    finally:
        for k, v in old.items():
            setattr(cfg, k, v)


def test_load_settings_skips_broken_file(tmp_path, monkeypatch):
    from server import config as cfg
    p = tmp_path / "settings.json"
    monkeypatch.setattr(cfg, "SETTINGS_JSON", p)
    monkeypatch.setattr(cfg, "LLM_OPENAI_API_KEY", "")
    p.write_text("{ не json", encoding="utf-8")
    cfg._load_settings()  # переприменяет из битого файла — молча пропускает
    assert cfg.LLM_OPENAI_API_KEY == ""
```

- [ ] **Step 2: прогнать — RED** (нет `apply_settings`/`_load_settings`)

Run: `.venv/bin/python -m pytest tests/test_config.py -q`
Expected: FAIL (`AttributeError: module 'server.config' has no attribute 'apply_settings'`)

- [ ] **Step 3: реализовать в `server/config.py`**

Добавить в шапку импортов после `from pathlib import Path`:

```python
import json
import sys
```

Добавить поле настроек и новые дефолты (после `BRIDGE_EXEC_MAX_BYTES`):

```python
_settings_env = os.environ.get("ASSISTANT_SETTINGS")
SETTINGS_JSON = Path(_settings_env) if _settings_env else STATE / "settings.json"

# OmniRoute — локальный self-hosted LLM-шлюз (openai-совместимый /v1)
LLM_OMNIROUTE_BASE_URL = os.environ.get("LLM_OMNIROUTE_BASE_URL",
                                        "http://127.0.0.1:20128/v1")
LLM_OMNIROUTE_API_KEY = os.environ.get("LLM_OMNIROUTE_API_KEY", "")
LLM_OMNIROUTE_MODEL = os.environ.get("LLM_OMNIROUTE_MODEL", "auto")

# Мост exec можно выключить целиком (страница «Подключения»)
BRIDGE_EXEC_ENABLED = os.environ.get("BRIDGE_EXEC_ENABLED", "1").strip().lower() \
    in ("1", "true", "yes", "on")
```

В конец модуля (после `ensure_layout`) добавить:

```python
def apply_settings(data: dict) -> None:
    """Накладывает state/settings.json на конфиг. Вызывается при старте (после
    .env) и каждой записью настроек; секреты остаются в памяти процесса."""
    llm_cfg = data.get("llm") or {}
    for prov, cfg in llm_cfg.items():
        up = prov.upper()
        if cfg.get("base_url"):
            setattr(sys.modules[__name__], f"LLM_{up}_BASE_URL", cfg["base_url"])
        if "api_key" in cfg:
            setattr(sys.modules[__name__], f"LLM_{up}_API_KEY", cfg["api_key"] or "")
        if cfg.get("model"):
            setattr(sys.modules[__name__], f"LLM_{up}_MODEL", cfg["model"])
    for role in ("exec", "adviser"):
        rc = (data.get("roles") or {}).get(role)
        if not rc:
            continue
        if rc.get("provider"):
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_PROVIDER",
                    rc["provider"])
        if rc.get("model"):
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_MODEL", rc["model"])
    ecfg = data.get("exec") or {}
    if "enabled" in ecfg:
        setattr(sys.modules[__name__], "BRIDGE_EXEC_ENABLED", bool(ecfg["enabled"]))
    if ecfg.get("max_timeout_s"):
        setattr(sys.modules[__name__], "BRIDGE_EXEC_MAX_TIMEOUT_S",
                int(ecfg["max_timeout_s"]))
    if ecfg.get("max_bytes"):
        setattr(sys.modules[__name__], "BRIDGE_EXEC_MAX_BYTES",
                int(ecfg["max_bytes"]))


def _load_settings() -> None:
    """Читает state/settings.json (секреты в памяти); битый файл — пропустить."""
    if not SETTINGS_JSON.exists():
        return
    try:
        data = json.loads(SETTINGS_JSON.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError, ValueError):
        return
    apply_settings(data)


_load_settings()
```

- [ ] **Step 4: прогнать — GREEN**

Run: `.venv/bin/python -m pytest tests/test_config.py -q`
Expected: PASS

- [ ] **Step 5: полный набор не сломан**

Run: `.venv/bin/python -m pytest tests/ -q`
Expected: PASS (текущие + новые)

---

## Task 2: провайдер `omniroute` в `llm.py`

**Files:**
- Modify: `server/llm.py`
- Modify: `tests/test_llm.py`

**Interfaces:**
- Produces: `llm.PROVIDERS["omniroute"]` (openai-совместимый). Потребляется Task 3
  (`/api/settings/llm/test`), `bridge.py` (бесплатно через `/api/bridge/llm`).

- [ ] **Step 1: тест — провайдер отображается и ходит в base_url**

Добавить в `tests/test_llm.py`:

```python
def test_omniroute_provider_registered_and_used(monkeypatch):
    import httpx

    def fake_request(method, url, *, headers=None, json=None, timeout=None):
        assert "/chat/completions" in url
        req = httpx.Request(method, url)
        return httpx.Response(200, json={
            "choices": [{"message": {"content": "привет", "tool_calls": []}}]},
            request=req)

    monkeypatch.setattr(llm.httpx, "request", fake_request)
    assert "omniroute" in llm.PROVIDERS
    r = llm.chat("auto", [{"role": "user", "content": "hi"}], provider="omniroute")
    assert r.text == "привет"
```

- [ ] **Step 2: прогнать — RED**

Run: `.venv/bin/python -m pytest tests/test_llm.py -q`
Expected: FAIL (`KeyError: 'omniroute'`)

- [ ] **Step 3: реализовать в `server/llm.py`**

После блока `_ollama`:

```python
@register_provider("omniroute")
def _omniroute(model: str, messages: list[dict], *, system=None, tools=None,
               temperature=None) -> LLMResponse:
    # локальный шлюз: ключ эндпоинта опционален (модель auto сама роутит)
    return _openai_style(config.LLM_OMNIROUTE_BASE_URL,
                         config.LLM_OMNIROUTE_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)
```

- [ ] **Step 4: прогнать — GREEN**

Run: `.venv/bin/python -m pytest tests/test_llm.py -q`
Expected: PASS

---

## Task 3: REST `/api/settings/*` (`server/settings.py`)

**Files:**
- Create: `server/settings.py`
- Modify: `server/main.py` (импорт `settings`, `include_router(settings.router)`)
- Create: `tests/test_settings.py`

**Interfaces:**
- Consumes: `config.apply_settings/SETTINGS_JSON/LLM_*`, `llm.chat`, `registry.list_tools`,
  `httpx` (для `omniroute.alive`).
- Produces: `router: APIRouter` (`GET /api/settings`, `POST /api/settings/llm|roles|exec|llm/test`),
  сериализация БЕЗ секретов.

- [ ] **Step 1: тесты в `tests/test_settings.py`**

```python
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


def test_save_roles_applies_and_rejects_yandex_exec(client):
    r = client.post("/api/settings/roles",
                    json={"role": "exec", "provider": "omniroute", "model": "auto"})
    assert r.status_code == 200
    assert r.json()["roles"]["exec"]["provider"] == "omniroute"
    r2 = client.post("/api/settings/roles",
                     json={"role": "exec", "provider": "yandex"})
    assert r2.status_code == 400  # GigaChat без tools — только советник


def test_save_exec_toggles_bridge(client):
    r = client.post("/api/settings/exec", json={"enabled": False,
                                                "max_timeout_s": 30,
                                                "max_bytes": 123})
    assert r.status_code == 200
    assert r.json()["exec"]["enabled"] is False
    assert config.BRIDGE_EXEC_ENABLED is False
    assert config.BRIDGE_EXEC_MAX_TIMEOUT_S == 30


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


def test_unknown_provider_400(client):
    r = client.post("/api/settings/llm", json={"provider": "nope"})
    assert r.status_code == 400
```

- [ ] **Step 2: прогнать — RED**

Run: `.venv/bin/python -m pytest tests/test_settings.py -q`
Expected: FAIL (`No module named 'server.settings'`)

- [ ] **Step 3: реализовать `server/settings.py`**

```python
"""Настройки «Подключения»: чтение/запись state/settings.json и REST /api/settings/*.

Провайдеры LLM, роли исполнитель/советник, флаги моста exec. Секреты живут в
settings.json (chmod 600) и памяти; в веб-ответы НЕ попадают (только has_key).
"""
from __future__ import annotations

import json
import os

import httpx
from fastapi import APIRouter, HTTPException

from server import config, llm
from server.tools import registry

router = APIRouter(prefix="/api/settings", tags=["settings"])

PROVIDERS = ("omniroute", "openai", "anthropic", "yandex", "ollama")
ROLES = ("exec", "adviser")
INTEGRATIONS = ["chatzone", "jira/jit", "itm", "gitlab", "confluence",
                "itc", "monitoring", "texter", "alerts", "overload"]
TOOLS_FREE = {"yandex"}  # провайдеры без инструментов (только советник)


def read_settings() -> dict:
    p = config.SETTINGS_JSON
    if not p.exists():
        return {}
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError, ValueError):
        return {}


def write_settings(data: dict) -> None:
    p = config.SETTINGS_JSON
    p.parent.mkdir(parents=True, exist_ok=True)
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.chmod(tmp, 0o600)
    tmp.replace(p)
    os.chmod(p, 0o600)
    config.apply_settings(data)


def _provider_view() -> dict:
    out = {}
    for prov in PROVIDERS:
        up = prov.upper()
        out[prov] = {
            "has_key": bool(getattr(config, f"LLM_{up}_API_KEY", "")),
            "base_url": getattr(config, f"LLM_{up}_BASE_URL", "") or "",
            "model": getattr(config, f"LLM_{up}_MODEL", "") or "",
        }
    return out


def _omniroute_alive() -> bool:
    try:
        r = httpx.get(config.LLM_OMNIROUTE_BASE_URL.rstrip("/") + "/models",
                      timeout=3)
        return r.status_code < 400
    except Exception:
        return False


def _settings_view() -> dict:
    return {
        "providers": _provider_view(),
        "roles": {
            "exec": {"provider": config.LLM_EXEC_PROVIDER,
                     "model": config.LLM_EXEC_MODEL},
            "adviser": {"provider": config.LLM_ADVISER_PROVIDER,
                        "model": config.LLM_ADVISER_MODEL},
        },
        "exec": {
            "enabled": bool(config.BRIDGE_EXEC_ENABLED),
            "max_timeout_s": config.BRIDGE_EXEC_MAX_TIMEOUT_S,
            "max_bytes": config.BRIDGE_EXEC_MAX_BYTES,
        },
        "bridge_tools": [t["name"] for t in registry.list_tools()],
        "omniroute": {"alive": _omniroute_alive()},
        "integrations": [{"name": n, "status": "plugin"} for n in INTEGRATIONS],
    }


@router.get("")
async def get_settings() -> dict:
    return _settings_view()


@router.post("/llm")
async def set_llm(payload: dict) -> dict:
    prov = str(payload.get("provider") or "").strip()
    if prov not in PROVIDERS:
        raise HTTPException(400, f"неизвестный провайдер: {prov!r}")
    data = read_settings()
    llm_cfg = data.setdefault("llm", {}).setdefault(prov, {})
    if "api_key" in payload:
        llm_cfg["api_key"] = str(payload["api_key"] or "").strip()
    if "base_url" in payload and payload["base_url"] is not None:
        v = str(payload["base_url"] or "").strip()
        if v:
            llm_cfg["base_url"] = v
        else:
            llm_cfg.pop("base_url", None)
    if "model" in payload and payload["model"] is not None:
        v = str(payload["model"] or "").strip()
        if v:
            llm_cfg["model"] = v
        else:
            llm_cfg.pop("model", None)
    write_settings(data)
    return _settings_view()


@router.post("/roles")
async def set_role(payload: dict) -> dict:
    role = str(payload.get("role") or "")
    prov = str(payload.get("provider") or "")
    if role not in ROLES:
        raise HTTPException(400, "role: exec|adviser")
    if prov not in PROVIDERS:
        raise HTTPException(400, "неизвестный провайдер")
    if role == "exec" and prov in TOOLS_FREE:
        raise HTTPException(400, "этот провайдер не поддерживает инструменты "
                                 "(только советник)")
    data = read_settings()
    rc = data.setdefault("roles", {}).setdefault(role, {})
    rc["provider"] = prov
    if payload.get("model"):
        rc["model"] = str(payload["model"]).strip()
    else:
        rc.pop("model", None)
    write_settings(data)
    return _settings_view()


@router.post("/exec")
async def set_exec(payload: dict) -> dict:
    data = read_settings()
    ecfg = data.setdefault("exec", {})
    if "enabled" in payload:
        ecfg["enabled"] = bool(payload["enabled"])
    if payload.get("max_timeout_s"):
        ecfg["max_timeout_s"] = int(payload["max_timeout_s"])
    if payload.get("max_bytes"):
        ecfg["max_bytes"] = int(payload["max_bytes"])
    write_settings(data)
    return _settings_view()


@router.post("/llm/test")
async def test_llm(payload: dict) -> dict:
    prov = str(payload.get("provider") or "")
    if prov not in PROVIDERS:
        raise HTTPException(400, "неизвестный провайдер")
    model = str(payload.get("model") or "").strip() \
        or getattr(config, f"LLM_{prov.upper()}_MODEL", "") or "auto"
    try:
        resp = llm.chat(model, [{"role": "user", "content": "Проверка подключения. "
                                                             "Ответь одним словом: ок."}],
                        provider=prov, temperature=0.0)
        return {"ok": True, "text": (resp.text or "")[:120]}
    except Exception as e:
        return {"ok": False, "error": str(e)[:300]}
```

Подключить в `server/main.py`:
- В импорт `from server import ...` добавить `settings`.
- После `app.include_router(bridge.router)` добавить `app.include_router(settings.router)`.

- [ ] **Step 4: прогнать — GREEN**

Run: `.venv/bin/python -m pytest tests/test_settings.py -q`
Expected: PASS

- [ ] **Step 5: полный набор**

Run: `.venv/bin/python -m pytest tests/ -q`
Expected: PASS

---

## Task 4: выключатель моста `BRIDGE_EXEC_ENABLED`

**Files:**
- Modify: `server/bridge.py` (guard в `_run_exec`, 403 в `bridge_exec`)
- Modify: `tests/test_api.py` (роут) и `tests/test_tools.py` (инструмент bash)

**Interfaces:**
- Consumes: `config.BRIDGE_EXEC_ENABLED` (Task 1).
- Produces: выключенный мост → роут 403, инструмент `ok:false` «exec disabled».

- [ ] **Step 1: тесты — RED**

В `tests/test_api.py`:

```python
def test_bridge_exec_disabled_returns_403(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "BRIDGE_EXEC_ENABLED", False)
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        r = c.post("/api/bridge/exec",
                   json={"cmd": "echo hi", "timeout_s": 5})
    assert r.status_code == 403
```

В `tests/test_tools.py`:

```python
def test_bash_tool_respects_exec_disabled(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)  # задаёт ROOT/TASKS/META/RUNTIME на tmp
    monkeypatch.setattr(config, "BRIDGE_EXEC_ENABLED", False)
    res = registry.dispatch("bash", {"cmd": "echo hi"}, ctx={})
    assert res["ok"] is False and "disabled" in res["error"]
```

- [ ] **Step 2: прогнать — RED**

Run: `.venv/bin/python -m pytest tests/test_api.py::test_bridge_exec_disabled_returns_403 tests/test_tools.py::test_bash_tool_respects_exec_disabled -q`
Expected: FAIL (exec ещё включается)

- [ ] **Step 3: реализовать в `server/bridge.py`**

В `_run_exec` — первым делом:

```python
def _run_exec(req: ExecReq) -> dict:
    if not config.BRIDGE_EXEC_ENABLED:
        return {"ok": False, "error": "exec disabled", "exit_code": -1,
                "stdout": "", "stderr": "", "timed_out": False}
    limit = config.BRIDGE_EXEC_MAX_BYTES
    ...  # прежнее тело без изменений
```

В роуте — импорт `HTTPException` из `fastapi` и:

```python
@router.post("/exec")
def bridge_exec(req: ExecReq) -> dict:
    res = _run_exec(req)
    if res.get("error") == "exec disabled":
        raise HTTPException(403, "exec disabled")
    return res
```

- [ ] **Step 4: прогнать — GREEN**

Run: оба теста из Step 2.
Expected: PASS

- [ ] **Step 5: полный набор**

Run: `.venv/bin/python -m pytest tests/ -q`
Expected: PASS

---

## Task 5: веб — страница «Подключения»

**Files:**
- Modify: `web/src/api.ts` (типы и функции)
- Create: `web/src/components/SettingsPanel.tsx`
- Modify: `web/src/App.tsx` (кнопка + рендер оверлея)
- Modify: `web/src/types.ts` (тип WsEvent не трогаем; добавить Settings в api.ts локально)

**Interfaces:**
- Consumes: `/api/settings*` (Task 3).
- Produces: страница настроек в веб-морде.

- [ ] **Step 1: расширить `web/src/api.ts`**

```ts
export type ProviderSettings = {
  has_key: boolean;
  base_url: string;
  model: string;
};

export type Settings = {
  providers: Record<string, ProviderSettings>;
  roles: {
    exec: { provider: string; model: string };
    adviser: { provider: string; model: string };
  };
  exec: { enabled: boolean; max_timeout_s: number; max_bytes: number };
  bridge_tools: string[];
  omniroute: { alive: boolean };
  integrations: { name: string; status: string }[];
};

export const getSettings = () => api<Settings>("/api/settings");

export const saveLlm = (payload: {
  provider: string;
  api_key?: string;
  base_url?: string;
  model?: string;
}) =>
  api<Settings>("/api/settings/llm", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const saveRoles = (payload: {
  role: "exec" | "adviser";
  provider: string;
  model?: string;
}) =>
  api<Settings>("/api/settings/roles", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const saveExec = (payload: {
  enabled?: boolean;
  max_timeout_s?: number;
  max_bytes?: number;
}) =>
  api<Settings>("/api/settings/exec", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const testLlm = (payload: { provider: string; model?: string }) =>
  api<{ ok: boolean; text?: string; error?: string }>("/api/settings/llm/test", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
```

- [ ] **Step 2: создать `web/src/components/SettingsPanel.tsx`**

```tsx
import { useEffect, useState } from "react";
import {
  getSettings, saveExec, saveLlm, saveRoles, testLlm,
} from "../api";
import type { Settings } from "../api";

const PROVIDER_LABEL: Record<string, string> = {
  omniroute: "OmniRoute (локальный шлюз)",
  openai: "OpenAI",
  anthropic: "Anthropic",
  yandex: "GigaChat (Яндекс)",
  ollama: "Ollama (локальная)",
};

export default function SettingsPanel({ onClose }: { onClose: () => void }) {
  const [s, setS] = useState<Settings | null>(null);
  const [error, setError] = useState("");
  const [keys, setKeys] = useState<Record<string, string>>({});
  const [status, setStatus] = useState<Record<string, string>>({});

  const load = () =>
    getSettings()
      .then(setS)
      .catch((e) => setError(String(e)));

  useEffect(() => {
    load();
  }, []);

  const save = (provider: string, extra: Record<string, unknown> = {}) => {
    setStatus((p) => ({ ...p, [provider]: "сохранение…" }));
    // пустой ввод ключа = «не менять» (сервер умеет очищать, но UI его не зовёт вслепую)
    const payload: Record<string, unknown> = { provider, ...extra };
    const key = (keys[provider] ?? "").trim();
    if (key) payload.api_key = key;
    saveLlm(payload as Parameters<typeof saveLlm>[0])
      .then((upd) => {
        setS(upd);
        setStatus((p) => ({ ...p, [provider]: "сохранено ✓" }));
      })
      .catch((e) => setStatus((p) => ({ ...p, [provider]: "ошибка: " + e })));
  };

  const test = (provider: string, model?: string) => {
    setStatus((p) => ({ ...p, [provider]: "проверка…" }));
    testLlm({ provider, model })
      .then((r) => setStatus((p) => ({
        ...p, [provider]: r.ok ? "подключено ✓" + (r.text ? " · " + r.text : "")
                                 : "ошибка: " + (r.error ?? "нет ответа"),
      })))
      .catch((e) => setStatus((p) => ({ ...p, [provider]: "ошибка: " + e })));
  };

  const pickRole = (role: "exec" | "adviser", provider: string) => {
    saveRoles({ role, provider, model: s?.roles[role].model })
      .then(setS)
      .catch((e) => setError(String(e)));
  };

  if (!s) {
    return (
      <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm overflow-auto">
        <div className="max-w-3xl mx-auto my-8 p-6">{error || "Загрузка…"}</div>
      </div>
    );
  }

  return (
    <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm overflow-auto">
      <div className="max-w-3xl mx-auto my-8 bg-surface rounded-2xl border border-edge p-6 space-y-6">
        <div className="flex items-center justify-between">
          <h2 className="text-xl font-semibold">Подключения</h2>
          <button onClick={onClose} className="text-muted hover:text-text">✕ Закрыть</button>
        </div>

        <section className="space-y-3">
          <h3 className="text-sm font-medium text-muted">LLM-провайдеры</h3>
          {Object.keys(s.providers).map((name) => {
            const p = s.providers[name];
            return (
              <div key={name} className="rounded-xl border border-edge bg-panel p-4 space-y-2">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="font-medium">{PROVIDER_LABEL[name] ?? name}</div>
                    <div className="text-xs text-muted">
                      {p.has_key ? "ключ задан" : "ключ не задан"}
                      {p.model ? ` · модель ${p.model}` : ""}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => test(name, p.model)}
                      className="px-2.5 py-1 rounded-lg bg-panel-2 border border-edge text-xs hover:bg-panel"
                    >
                      Проверить
                    </button>
                    <button
                      onClick={() => save(name)}
                      className="px-2.5 py-1 rounded-lg bg-accent text-white text-xs hover:bg-accent-2"
                    >
                      Сохранить
                    </button>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2 text-sm">
                  <input
                    type="text"
                    placeholder="API ключ (пусто — не менять)"
                    value={keys[name] ?? ""}
                    onChange={(e) => setKeys((k) => ({ ...k, [name]: e.target.value }))}
                    className="col-span-2"
                  />
                  <input
                    type="text"
                    placeholder="Базовый URL"
                    defaultValue={p.base_url}
                    onBlur={(e) => {
                      if (e.target.value.trim() && e.target.value.trim() !== p.base_url)
                        save(name, { base_url: e.target.value.trim() });
                    }}
                  />
                  <input
                    type="text"
                    placeholder="Модель"
                    defaultValue={p.model}
                    onBlur={(e) => {
                      if (e.target.value.trim() && e.target.value.trim() !== p.model)
                        save(name, { model: e.target.value.trim() });
                    }}
                  />
                </div>
                {status[name] && (
                  <div className="text-xs text-accent-2">{status[name]}</div>
                )}
              </div>
            );
          })}
        </section>

        <section className="space-y-2">
          <h3 className="text-sm font-medium text-muted">Роли движка</h3>
          <div className="grid grid-cols-2 gap-2">
            {(["exec", "adviser"] as const).map((role) => (
              <div key={role} className="rounded-xl border border-edge bg-panel p-3 space-y-2">
                <div className="text-xs text-muted">
                  {role === "exec" ? "Исполнитель (движок)" : "Советник"}
                </div>
                <select
                  value={s.roles[role].provider}
                  onChange={(e) => pickRole(role, e.target.value)}
                  className="w-full"
                >
                  {(role === "exec"
                    ? Object.keys(s.providers)
                    : Object.keys(s.providers).concat("yandex"))
                    .map((name) => (
                      <option key={name} value={name}>
                        {PROVIDER_LABEL[name] ?? name}
                      </option>
                    ))}
                </select>
                <div className="text-xs text-muted">модель: {s.roles[role].model || "—"}</div>
              </div>
            ))}
          </div>
        </section>

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <h3 className="text-sm font-medium text-muted">Консоль и файлы (мост exec)</h3>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={s.exec.enabled}
              onChange={(e) =>
                saveExec({ enabled: e.target.checked }).then(setS).catch((x) => setError(String(x)))
              }
            />
            Разрешить /api/bridge/exec
          </label>
          <div className="text-xs text-muted">
            Таймаут: {s.exec.max_timeout_s} с · лимит вывода: {s.exec.max_bytes} байт
          </div>
          <div className="flex flex-wrap gap-1">
            {s.bridge_tools.map((t) => (
              <span key={t} className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs">
                {t}
              </span>
            ))}
          </div>
        </section>

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <h3 className="text-sm font-medium text-muted">Внешние интеграции</h3>
          <div className="flex items-center gap-2 text-sm">
            <span className={"h-2 w-2 rounded-full " + (s.omniroute.alive ? "bg-emerald-400" : "bg-rose-400")} />
            OmniRoute: {s.omniroute.alive ? "жив — http://127.0.0.1:20128" : "недоступен"}
            {s.omniroute.alive && (
              <a href="http://127.0.0.1:20128" target="_blank" rel="noreferrer" className="text-accent-2 hover:underline">
                открыть дашборд
              </a>
            )}
          </div>
          <div className="flex flex-wrap gap-1">
            {s.integrations.map((i) => (
              <span key={i.name} className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs">
                {i.name} · {i.status}
              </span>
            ))}
          </div>
          <div className="text-xs text-muted">
            Внешние о3-системы управляются через свои плагины — здесь только индикация.
          </div>
        </section>

        {error && <div className="text-xs text-bad">✖ {error}</div>}
      </div>
    </div>
  );
}
```

- [ ] **Step 3: подключить в `web/src/App.tsx`**

```tsx
import { useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import TaskDetailPanel from "./components/TaskDetailPanel";
import SettingsPanel from "./components/SettingsPanel";
import { useLiveTasks } from "./hooks/useLiveTasks";

export default function App() {
  const tasks = useLiveTasks();
  const [selected, setSelected] = useState<string | null>(null);
  const [showSettings, setShowSettings] = useState(false);
  return (
    <>
      <button
        onClick={() => setShowSettings(true)}
        className="fixed top-3 right-3 z-40 px-3 py-1.5 rounded-lg bg-panel-2/70 border border-edge text-sm hover:bg-panel-2"
      >
        ⚙ Подключения
      </button>
      {showSettings && <SettingsPanel onClose={() => setShowSettings(false)} />}
      <div className="h-screen grid grid-cols-[300px_1fr_340px] gap-0 overflow-hidden">
        <ContextSidebar tasks={tasks} />
        <div className="flex flex-col overflow-hidden">
          <TaskBoard tasks={tasks} selected={selected} onSelect={setSelected} />
          <Composer />
        </div>
        {selected && <TaskDetailPanel taskId={selected} />}
      </div>
    </>
  );
}
```

- [ ] **Step 4: собрать фронт**

Run: `cd web && npm run build`
Expected: сборка без ошибок TypeScript/Vite

---

## Task 6: финал — документация и живая проверка

**Files:**
- Modify: `.env.example` (добавить OMNIROUTE_*, BRIDGE_EXEC_ENABLED, ASSISTANT_SETTINGS)
- Modify: `README.md` (раздел «Подключения»)
- Modify: `CLAUDE.md` (упомянуть страницу настроек/мост и список провайдеров)

- [ ] **Step 1: `.env.example` — добавить**

```bash
# OmniRoute — локальный LLM-шлюз (npm install -g omniroute; порт 20128)
LLM_OMNIROUTE_BASE_URL=http://127.0.0.1:20128/v1
# LLM_OMNIROUTE_API_KEY=   # опционален, если дашборд требует endpoint-ключ
LLM_OMNIROUTE_MODEL=auto

# Мост exec (консоль/файлы): 1 — включён, 0 — выключен через страницу «Подключения»
BRIDGE_EXEC_ENABLED=1

# Переопределение пути к настройкам (по умолчанию state/settings.json)
# ASSISTANT_SETTINGS=state/settings.json
```

- [ ] **Step 2: README/CLAUDE.md**

В README: краткий раздел про «Подключения» (страница, где хранятся настройки, как включить
OmniRoute). В CLAUDE.md: в разделе «Средства решения» упомянуть, что ключи провайдеров
настраиваются на странице настроек / в `state/settings.json`, и что у движка появился
провайдер `omniroute`.

- [ ] **Step 3: полный прогон + перезапуск сервера**

Run: `.venv/bin/python -m pytest tests/ -q` → зелёные.
Затем `bash scripts/stop.sh && bash scripts/start.sh` и проверка
`curl -sf http://127.0.0.1:8700/api/settings` (нет секретов, есть `omniroute.alive`).

- [ ] **Step 4: живая проверка (с пользователем)**

- OmniRoute: если юзер запустил демон — `alive: true`, страница показывает дашборд-ссылку;
  иначе `alive: false` (не падает).
- Вписать в карточку OmniRoute модель `auto`, нажать «Проверить» — подключение.
- Если юзер завёл GigaChat/Яндекс: вписать токен/ключ в карточки, назначить роли.
- Проверить «Решать» в engine-режиме с OmniRoute: задача решается движком, WS-шаги видны.

- [ ] **Step 5: финальный отчёт + ledger**

Записать в ledger `.superpowers/sdd/<plan>/progress.md`: Task 1-6 complete, Ruling'и
(например, «роль exec недоступна для yandex — 400»), список рисков (GigaChat-авторизация,
качество малых моделей, полный RCE exec по-прежнему местный на 127.0.0.1).

---

## Завершение

- Спека не меняется (она — база).
- Полный прогон тестов и сборка фронта зелёные.
- В отчёте: какие единицы созданы, как включить OmniRoute и провайдеров, какие риски
  остались (доступность ключей, авторизация GigaChat/Яндекс, RCE exec).
- Коммиты не делать (решение пользователя) — упомянуть.
