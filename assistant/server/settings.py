"""Настройки «Подключения»: чтение/запись state/settings.json и REST /api/settings/*.

Провайдеры LLM, роли исполнитель/советник, флаги моста exec. Секреты живут в
settings.json (chmod 600) и памяти; в веб-ответы НЕ попадают (только has_key).

Пароли email (T504) в settings.json не хранятся: источник — .env в корне
(права 600, вне бэкапов state/); при сохранении настроек пароль уходит в .env,
а из JSON вычищается.
"""
from __future__ import annotations

import json
import os
import re

from fastapi import APIRouter, HTTPException

from server import config, llm, mcp
from server.tools import registry

router = APIRouter(prefix="/api/settings", tags=["settings"])

# Пароли email: ключ настройки -> переменная окружения (T504).
ENV_SECRETS = dict(imap_pass="ASSISTANT_IMAP_PASS",
                   smtp_pass="ASSISTANT_SMTP_PASS")
ENV_FILE = config.ROOT / ".env"  # monkeypatch-цель для тестов


def _env_secret_set(name: str, value: str) -> None:
    """Сохраняет секрет в .env (chmod 600) и в os.environ текущего процесса.
    Значение в ответ API и логи не попадает."""
    lines: list[str] = []
    try:
        if ENV_FILE.exists():
            lines = ENV_FILE.read_text(encoding="utf-8").splitlines()
    except OSError:
        lines = []
    prefix = name + "="
    lines = [ln for ln in lines if not ln.strip().startswith(prefix)]
    lines.append(name + "=" + value)
    try:
        tmp = ENV_FILE.with_suffix(".tmp")
        tmp.write_text(chr(10).join(lines) + chr(10), encoding="utf-8")
        os.chmod(tmp, 0o600)
        tmp.replace(ENV_FILE)
        os.chmod(ENV_FILE, 0o600)
    except OSError:
        pass  # нет записи $HOME (песочница): секрет остаётся в os.environ
    os.environ[name] = value


def _env_secret_clear(name: str) -> None:
    """Удаляет секрет из .env (пустое значение в форме = очистка)."""
    try:
        if ENV_FILE.exists():
            prefix = name + "="
            lines = [ln for ln in ENV_FILE.read_text(encoding="utf-8").splitlines()
                     if not ln.strip().startswith(prefix)]
            tmp = ENV_FILE.with_suffix(".tmp")
            body = chr(10).join(lines)
            tmp.write_text(body + chr(10) if lines else body, encoding="utf-8")
            os.chmod(tmp, 0o600)
            tmp.replace(ENV_FILE)
            os.chmod(ENV_FILE, 0o600)
    except OSError:
        pass
    os.environ.pop(name, None)


def email_secret(name: str) -> str:
    """Пароль email-канала: из настроек файла, иначе из env (T504)."""
    em = (read_settings().get("notify") or dict()).get("email") or dict()
    v = str(em.get(name) or "").strip()
    if v:
        return v
    env_name = ENV_SECRETS.get(name)
    return str(os.environ.get(env_name, "")) if env_name else ""

PROVIDERS = ("openai", "anthropic", "ollama", "groq",
             "cerebras", "gemini", "openrouter")
REMOVED_PROVIDERS = frozenset({"yandex", "yandexgpt", "pollinations",
                               "omniroute"})
ROLES = ("exec", "adviser")
INTEGRATIONS = ["chatzone", "jira/jit", "itm", "gitlab", "confluence",
                "itc", "monitoring", "texter", "alerts", "overload"]


def read_settings() -> dict:
    p = config.SETTINGS_JSON
    if not p.exists():
        return {}
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError, ValueError):
        return {}
    if _remove_retired_providers(data):
        write_settings(data)
    return data


def _remove_retired_providers(data: dict) -> bool:
    """Удаляет настройки отключённых провайдеров и их ссылки в ролях."""
    changed = False
    llm_cfg = data.get("llm")
    if isinstance(llm_cfg, dict):
        for provider in list(llm_cfg):
            if str(provider).strip().lower() in REMOVED_PROVIDERS:
                llm_cfg.pop(provider)
                changed = True
        dis = llm_cfg.get("disabled")
        if isinstance(dis, list):
            kept = [x for x in dis
                    if str(x).strip().lower() not in REMOVED_PROVIDERS]
            if kept != dis:
                llm_cfg["disabled"] = kept
                changed = True

    roles = data.get("roles")
    if isinstance(roles, dict):
        for role_cfg in roles.values():
            if not isinstance(role_cfg, dict):
                continue
            providers = role_cfg.get("providers")
            if isinstance(providers, list):
                kept = [item for item in providers
                        if str((item or {}).get("provider") or "").strip().lower()
                        not in REMOVED_PROVIDERS]
                if len(kept) != len(providers):
                    role_cfg["providers"] = kept
                    changed = True
            if str(role_cfg.get("provider") or "").strip().lower() in REMOVED_PROVIDERS:
                role_cfg.pop("provider", None)
                role_cfg.pop("model", None)
                role_cfg.setdefault("providers", [])
                changed = True
    return changed


def _strip_secrets(data: dict) -> None:
    """Секреты email в settings.json не хранятся (T504): вычищаются при
    каждом сохранении; источник паролей — .env (см. email_secret)."""
    em = (data.get("notify") or dict()).get("email")
    if isinstance(em, dict):
        for k in ENV_SECRETS:
            em.pop(k, None)


def write_settings(data: dict) -> None:
    _remove_retired_providers(data)
    _strip_secrets(data)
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
        out[prov] = {
            "has_key": bool(getattr(config, config.llm_attr(prov, "api_key"), "")),
            "base_url": getattr(config, config.llm_attr(prov, "base_url"), "")
            or "",
            "model": getattr(config, config.llm_attr(prov, "model"), "") or "",
        }
    return out


def _role_view(role: str) -> dict:
    """Роль: список пар {provider, model} (множественный выбор) + одиночный
    «первый исполнитель» для обратной совместимости со старым веб-клиентом."""
    roles = config.llm_roles(role)
    if role == "exec":
        fallback_prov, fallback_model = config.LLM_EXEC_PROVIDER, config.LLM_EXEC_MODEL
    else:
        fallback_prov, fallback_model = config.LLM_ADVISER_PROVIDER, config.LLM_ADVISER_MODEL
    first = roles[0] if roles else {}
    return {
        "provider": first.get("provider") or fallback_prov,
        "model": first.get("model") or fallback_model,
        "providers": roles,
    }


def _mcp_view() -> dict:
    """MCP-серверы из .mcp.json с галочками вкл/выкл (по умолчанию — все вкл)."""
    base = {"configured": bool(config.MCP_CONFIG),
            "config_path": str(config.MCP_CONFIG) if config.MCP_CONFIG else None,
            "servers": []}
    try:
        servers = mcp.load_servers(only_enabled=False)
    except mcp.MCPError as e:
        base["error"] = str(e)[:300]
        return base
    disabled = config.MCP_DISABLED
    base["servers"] = [{"name": name, "transport": cfg.get("transport", "stdio"),
                        "enabled": name not in disabled}
                       for name, cfg in sorted(servers.items())]
    return base


def _notify_view() -> dict:
    """Каналы уведомлений/управления (T040): секреты не отдаём, только has_*."""
    data = read_settings()
    n = data.get("notify") or {}
    em_cfg = data.get("email") or {}
    tg = n.get("telegram") or {}
    em = n.get("email") or {}
    return {
        "telegram": {
            "enabled": bool(tg.get("enabled")),
            "has_token": bool(tg.get("bot_token")),
            "chat_id": tg.get("chat_id") or "",
            "proxy": tg.get("proxy") or "",
            "allowed_users": [str(u) for u in (tg.get("allowed_users") or [])],
            "allow_groups": bool(tg.get("allow_groups")),
        },
        "email": {
            "enabled": bool(em.get("enabled")),
            "imap_host": em.get("imap_host") or "",
            "imap_port": em.get("imap_port") or "",
            "imap_user": em.get("imap_user") or "",
            "has_pass": bool(em.get("imap_pass") or email_secret("imap_pass")),
            "smtp_host": em.get("smtp_host") or "",
            "smtp_port": em.get("smtp_port") or "",
            "smtp_user": em.get("smtp_user") or "",
            "has_smtp_pass": bool(em.get("smtp_pass") or email_secret("smtp_pass")),
            "allow_from": em.get("allow_from") or "",
            "poll_s": em.get("poll_s") or 120,
            "task_result_recipients": em_cfg.get("task_result_recipients") or em.get("task_result_recipients") or "",
            "recipients": em_cfg.get("recipients") or em.get("recipients") or "",
        },
    }


def _voice_view() -> dict:
    """Голосовые уведомления о ручных действиях (T415): settings -> voice.
    Голос по умолчанию — Milena (единственный русский say-голос этой машины, T684), say -v <name>."""
    data = read_settings()
    v = data.get("voice") or {}
    try:
        rate = int(v.get("rate") or 200)
    except (TypeError, ValueError):
        rate = 200
    return {
        "enabled": bool(v.get("enabled", True)),
        "name": str(v.get("name") or "Milena"),
        "rate": rate,
        # T677: нейроголос уведомлений — тот же синтезатор, что читает чат
        "neural": str(v.get("neural") or "ru-RU-SvetlanaNeural"),
    }


def _settings_view() -> dict:
    return {
        "providers": _provider_view(),
        "roles": {"exec": _role_view("exec"), "adviser": _role_view("adviser")},
        "exec": {
            "enabled": bool(config.BRIDGE_EXEC_ENABLED),
            "max_timeout_s": config.BRIDGE_EXEC_MAX_TIMEOUT_S,
            "max_bytes": config.BRIDGE_EXEC_MAX_BYTES,
        },
        "llm": {"disabled": sorted(getattr(config, "LLM_DISABLED", set()))},
        "bridge_tools": [t["name"] for t in registry.list_tools()],
        "security": {
            "bridge_token_required": bool(config.BRIDGE_API_TOKEN),
            "fetch_private_allowed": bool(config.BRIDGE_FETCH_ALLOW_PRIVATE),
        },
        "llm_metrics": llm.llm_metrics(limit=20),
        "mcp": _mcp_view(),
        "notify": _notify_view(),
        "voice": _voice_view(),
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


@router.post("/llm/disabled")
async def set_llm_disabled(payload: dict) -> dict:
    """Глобальный вкл/выкл провайдера (T452): {provider, disabled: bool}.
    Отключённый провайдер отклоняется в llm.chat() на ЛЮБОМ пути — роли,
    /api/bridge/llm, /llm/test — и не будит локальные сервисы (ollama)."""
    prov = str(payload.get("provider") or "").strip().lower()
    if prov not in PROVIDERS:
        raise HTTPException(400, f"неизвестный провайдер: {prov!r}")
    disabled = bool(payload.get("disabled"))
    data = read_settings()
    llm_cfg = data.setdefault("llm", {})
    lst = [str(x).strip().lower() for x in llm_cfg.get("disabled") or []]
    if disabled and prov not in lst:
        lst.append(prov)
    if not disabled and prov in lst:
        lst.remove(prov)
    llm_cfg["disabled"] = lst
    write_settings(data)
    return _settings_view()


@router.post("/roles")
async def set_role(payload: dict) -> dict:
    role = str(payload.get("role") or "")
    if role not in ROLES:
        raise HTTPException(400, "role: exec|adviser")
    # формат: providers=[{provider, model}] (множественный выбор), пустой список
    # очищает роль («исполнители не выбраны» — решает ИИ-агент); старая одиночная
    # форма {provider, model} замещает список одной ролью.
    raw = payload.get("providers")
    if raw is None and payload.get("provider"):
        model = str(payload.get("model") or "").strip()
        raw = [{"provider": str(payload["provider"]), "model": model}]
    if not isinstance(raw, list):
        raise HTTPException(400, "providers должен быть списком")
    norm: list[dict] = []
    for item in raw:
        prov = str((item or {}).get("provider") or "").strip()
        model = str((item or {}).get("model") or "").strip()
        if prov not in PROVIDERS:
            raise HTTPException(400, f"неизвестный провайдер: {prov!r}")
        norm.append({"provider": prov, "model": model})
    data = read_settings()
    rc = data.setdefault("roles", {}).setdefault(role, {})
    rc["providers"] = norm  # источник правды — список (одиночные тоже в списке)
    rc.pop("provider", None)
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


@router.post("/mcp")
async def set_mcp(payload: dict) -> dict:
    """Галочки вкл/выкл MCP-серверов: {name, enabled} или {all: true, enabled}.
    Выключенные пишутся в settings.json (mcp.disabled) и сразу фильтруются
    мостом /api/bridge/mcp — без перезапуска сервиса."""
    if "enabled" not in payload:
        raise HTTPException(400, "нужен enabled: true|false")
    enabled = bool(payload["enabled"])
    try:
        known = set(mcp.load_servers(only_enabled=False))
    except mcp.MCPError as e:
        raise HTTPException(500, str(e))
    if payload.get("all"):
        disabled: set[str] = set() if enabled else set(known)
    else:
        name = str(payload.get("name") or "").strip()
        if not name:
            raise HTTPException(400, "нужен name сервера (или all: true)")
        if name not in known:
            raise HTTPException(404, f"неизвестный MCP-сервер: {name!r}")
        disabled = set(config.MCP_DISABLED)
        if enabled:
            disabled.discard(name)
        else:
            disabled.add(name)
    data = read_settings()
    data.setdefault("mcp", {})["disabled"] = sorted(disabled & known)
    write_settings(data)
    return _settings_view()


@router.post("/voice")
async def set_voice(payload: dict) -> dict:
    """Голосовые уведомления (T415, уточнение 20:22): {enabled?, name?,
    rate?, neural?}. name — имя системного голоса macOS (say -v, запасной
    канал), по умолчанию Milena (T684); rate — темп 80..400 слов/мин; neural —
    имя edge-tts голоса, того же, что читает чат (T677)."""
    data = read_settings()
    v = data.setdefault("voice", {})
    if "enabled" in payload:
        v["enabled"] = bool(payload["enabled"])
    if "name" in payload:
        v["name"] = str(payload["name"] or "").strip() or "Milena"
    if "rate" in payload:
        try:
            v["rate"] = max(80, min(400, int(payload["rate"])))
        except (TypeError, ValueError):
            pass
    if "neural" in payload:
        # T677: имя edge-tts (ru-RU-DmitryNeural и т.п.) или пусто -> дефолт
        name = str(payload["neural"] or "").strip()
        v["neural"] = name if re.fullmatch(r"[A-Za-z0-9-]{3,64}", name) else "ru-RU-SvetlanaNeural"
    write_settings(data)
    return _settings_view()


@router.post("/notify")
async def set_notify(payload: dict) -> dict:
    """Каналы уведомлений/управления (T040): telegram {enabled, bot_token,
    chat_id}, email {enabled, imap_*, smtp_*, allow_from, poll_s, to}.
    Секреты пишутся только если переданы непустыми; пустая строка очищает."""
    data = read_settings()
    n = data.setdefault("notify", {})
    em_cfg = data.setdefault("email", {})
    if "telegram" in payload:
        tg = n.setdefault("telegram", {})
        t = payload["telegram"] or {}
        if "enabled" in t:
            tg["enabled"] = bool(t["enabled"])
        if "chat_id" in t:
            tg["chat_id"] = str(t["chat_id"] or "").strip()
        if "proxy" in t:
            # T893 13.11: socks5-прокси для api.telegram.org (socks5://host:port)
            p = str(t["proxy"] or "").strip()
            if p:
                tg["proxy"] = p
            else:
                tg.pop("proxy", None)
        if "bot_token" in t:
            tok = str(t["bot_token"] or "").strip()
            if tok:
                tg["bot_token"] = tok
            else:
                tg.pop("bot_token", None)
        if "allowed_users" in t:
            # T953: allowlist Telegram user_id (авторизация бота) — строка
            # с запятыми или список; пусто = только доверенный чат
            raw = t["allowed_users"]
            if isinstance(raw, str):
                raw = [s.strip() for s in raw.split(",") if s.strip()]
            users = [str(u).strip() for u in (raw or []) if str(u).strip()]
            if users:
                tg["allowed_users"] = users
            else:
                tg.pop("allowed_users", None)
        if "allow_groups" in t:
            tg["allow_groups"] = bool(t["allow_groups"])
    if "email" in payload:
        em = n.setdefault("email", {})
        e = payload["email"] or {}
        for k in ("enabled",):
            if k in e:
                em[k] = bool(e[k])
        for k in ("imap_host", "imap_port", "imap_user", "smtp_host", "smtp_port",
                  "smtp_user", "allow_from", "to", "poll_s",
                  "task_result_recipients", "result_recipients", "recipients"):
            if k in e:
                v = str(e[k] or "")
                # для адресов/списков не тримим жестко — позволяем пробелы как разделители
                if k in ("task_result_recipients", "result_recipients", "recipients", "to"):
                    if v.strip():
                        em[k] = v.strip()
                        em_cfg[k] = v.strip()
                    else:
                        em.pop(k, None)
                        em_cfg.pop(k, None)
                else:
                    v2 = v.strip()
                    if v2:
                        em[k] = v2
                    else:
                        em.pop(k, None)
        for k in ("imap_pass", "smtp_pass"):
            # T504: пароль в settings.json не пишется — уходит в .env
            # (chmod 600, вне бэкапов); пустое значение = очистка.
            if k in e:
                v = str(e[k] or "").strip()
                if v:
                    _env_secret_set(ENV_SECRETS[k], v)
                else:
                    _env_secret_clear(ENV_SECRETS[k])
    write_settings(data)
    return _settings_view()


@router.post("/notify/test")
async def test_notify(payload: dict) -> dict:
    """Проверка канала: telegram|email — шлёт пробное сообщение."""
    from server import notify
    channel = str(payload.get("channel") or "")
    text = "✅ Тест канала уведомлений ассистента (T040)"
    try:
        if channel == "telegram":
            if not notify._tg_cfg():
                raise ValueError("telegram не настроен (нужны bot_token и chat_id)")
            await notify.tg_send(text)
            return {"ok": True}
        if channel == "email":
            if not notify._em_cfg():
                # подсказка вместо криптичной ошибки (T002 24.10): старая форма
                # не нужна — ящик заводится кнопкой «добавить» в разделе «Email»
                raise ValueError(
                    "email не настроен — добавьте ящик в разделе «Email» этой же "
                    "страницы (кнопка «добавить», пароль приложения); тест "
                    "старой формы тут не нужен")
            await notify.email_send("Ассистент: тест уведомлений", text)
            return {"ok": True}
        raise HTTPException(400, "channel: telegram|email")
    except HTTPException:
        raise
    except Exception as e:
        return {"ok": False, "error": str(e)[:300]}


@router.post("/llm/test")
async def test_llm(payload: dict) -> dict:
    prov = str(payload.get("provider") or "")
    # кроме UI-списка — любые зарегистрированные провайдеры (в т.ч. тестовые)
    if prov not in PROVIDERS and prov not in llm.PROVIDERS:
        raise HTTPException(400, "неизвестный провайдер")
    model = str(payload.get("model") or "").strip() \
        or getattr(config, config.llm_attr(prov, "model"), "") or "auto"
    try:
        resp = llm.chat(model, [{"role": "user", "content": "Проверка подключения. "
                                                             "Ответь одним словом: ок."}],
                        provider=prov, temperature=0.0)
        return {"ok": True, "text": (resp.text or "")[:120]}
    except Exception as e:
        return {"ok": False, "error": str(e)[:300]}
