"""Провайдеры LLM (Anthropic, OpenAI-совместимые, Ollama, Yandex GigaChat).

Единый интерфейс chat(); конкретные провайдеры регистрируются в PROVIDERS.
Секреты берутся из config (env/.env), в лог/UI не попадают.
HTTP-вызовы всегда с timeout (правило o3).
"""
from __future__ import annotations

import base64
import json
import re
import threading
import time as _time
import uuid
from dataclasses import dataclass, field
from typing import Callable

import httpx

from server import config


@dataclass
class ToolCall:
    name: str
    arguments: dict
    id: str = ""  # id вызова от провайдера (для связки tool_use -> tool_result)


@dataclass
class LLMResponse:
    text: str = ""
    calls: list[ToolCall] = field(default_factory=list)
    usage: dict | None = None


ProviderFn = Callable[..., LLMResponse]
PROVIDERS: dict[str, ProviderFn] = {}

_CB_LOCK = threading.RLock()
_CB_FAILURES = 2
_CB_COOLDOWN_S = 300
_CB_STATE: dict[str, dict] = {}
_METRICS_LOCK = threading.Lock()


def _metrics_path():
    return config.META / "llm-metrics.jsonl"


def _key(provider: str, model: str) -> str:
    return f"{provider}/{model}"


def _circuit_open(provider: str, model: str, now: float | None = None) -> bool:
    now = now or _time.time()
    with _CB_LOCK:
        item = _CB_STATE.get(_key(provider, model))
        return bool(item and item.get("until", 0) > now)


def _record_success(provider: str, model: str) -> None:
    with _CB_LOCK:
        _CB_STATE.pop(_key(provider, model), None)


_AUTH_ERROR_RE = re.compile(r"HTTP (401|403)\b|not logged in|unauthorized|"
                            r"token has expired|invalid api key|bad key", re.I)


def _record_failure(provider: str, model: str, error: str = "") -> None:
    with _CB_LOCK:
        item = _CB_STATE.setdefault(_key(provider, model), {"failures": 0, "until": 0.0})
        item["failures"] = int(item.get("failures") or 0) + 1
        # 401/403/протухший токен — провайдер недоступен ЦЕЛИКОМ: второй
        # звонок в него в том же цикле fallback бессмыслен, открываем сразу
        if _AUTH_ERROR_RE.search(error):
            item["failures"] = max(item["failures"], _CB_FAILURES)
            item["until"] = _time.time() + _CB_COOLDOWN_S
        elif item["failures"] >= _CB_FAILURES:
            item["until"] = _time.time() + _CB_COOLDOWN_S


def reset_circuit_breakers() -> None:
    """Тестовая/админская операция: забыть открытые circuit breakers."""
    with _CB_LOCK:
        _CB_STATE.clear()


def _metric(provider: str, model: str, *, ok: bool, duration_ms: int,
            error: str = "", usage: dict | None = None) -> None:
    row = {"at": _time.time(), "provider": provider, "model": model,
           "ok": bool(ok), "duration_ms": int(duration_ms), "error": error[:300]}
    if usage:
        row["usage"] = usage
    try:
        config.META.mkdir(parents=True, exist_ok=True)
        with _METRICS_LOCK, _metrics_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def llm_metrics(limit: int = 100) -> dict:
    rows: list[dict] = []
    if _metrics_path().exists():
        try:
            # читаем только хвост файла (metrics.jsonl растёт бесконечно;
            # целое чтение на каждый /api/health — лишний IO, фикс 23.10)
            with _metrics_path().open("rb") as f:
                f.seek(0, 2)
                size = f.tell()
                window = min(size, 512 * 1024)
                f.seek(size - window)
                tail = f.read().decode("utf-8", errors="replace").splitlines()
            for line in tail[-limit:]:
                try:
                    rows.append(json.loads(line))
                except json.JSONDecodeError:
                    continue
        except OSError:
            pass
    by_provider: dict[str, dict] = {}
    for row in rows:
        item = by_provider.setdefault(row["provider"], {"ok": 0, "fail": 0, "avg_ms": 0})
        item["ok" if row.get("ok") else "fail"] += 1
    for provider, item in by_provider.items():
        vals = [r.get("duration_ms", 0) for r in rows if r.get("provider") == provider]
        item["avg_ms"] = round(sum(vals) / len(vals)) if vals else 0
    with _CB_LOCK:
        breakers = {k: {"failures": v.get("failures"),
                        "until": v.get("until"),
                        "open": _circuit_open(*k.split("/", 1))}
                    for k, v in _CB_STATE.items()}
    return {"recent": rows, "by_provider": by_provider, "circuit_breakers": breakers}


def chat_with_fallback(model: str, messages: list[dict], *, role: str = "exec",
                       preferred: dict | None = None, system: str | None = None,
                       tools: list[dict] | None = None,
                       temperature: float | None = None) -> LLMResponse:
    """Вызов по списку ролей с circuit breaker; падающий провайдер пропускаем."""
    roles = list(config.llm_roles(role))
    if preferred and preferred.get("provider"):
        first = {"provider": preferred.get("provider"),
                 "model": preferred.get("model") or model}
        roles = [first] + [r for r in roles
                           if f"{r.get('provider')}/{r.get('model')}" !=
                              f"{first.get('provider')}/{first.get('model')}"]
    last_error: Exception | None = None
    for candidate in roles:
        provider = str(candidate.get("provider") or "")
        cand_model = str(candidate.get("model") or model)
        if not provider or _circuit_open(provider, cand_model):
            continue
        started = _time.monotonic()
        try:
            resp = chat(cand_model, messages, provider=provider, system=system,
                        tools=tools, temperature=temperature)
            return resp
        except Exception as e:
            last_error = e
    raise ValueError(f"нет доступных LLM для роли {role!r}: {last_error}")


def register_provider(name: str):
    def deco(fn: ProviderFn) -> ProviderFn:
        if name in PROVIDERS:
            raise ValueError(f"duplicate provider: {name}")
        PROVIDERS[name] = fn
        return fn
    return deco


def chat(model: str, messages: list[dict], *,
         provider: str | None = None,
         system: str | None = None,
         tools: list[dict] | None = None,
         temperature: float | None = None) -> LLMResponse:
    provider = provider or config.LLM_EXEC_PROVIDER
    fn = PROVIDERS.get(provider)
    if fn is None:
        raise ValueError(f"unknown provider: {provider!r}")
    model_key = model or getattr(config, config.llm_attr(provider, "model"), "")
    if _circuit_open(provider, model_key):
        raise ValueError(f"circuit breaker открыт: {provider}/{model_key}")
    started = _time.monotonic()
    try:
        resp = fn(model, messages, system=system, tools=tools, temperature=temperature)
        _record_success(provider, model_key)
        _metric(provider, model_key, ok=True,
                duration_ms=int((_time.monotonic() - started) * 1000),
                usage=resp.usage)
        return resp
    except Exception as e:
        _record_failure(provider, model_key, error=str(e))
        _metric(provider, model_key, ok=False,
                duration_ms=int((_time.monotonic() - started) * 1000), error=str(e))
        raise


def tool_schema(name: str, description: str, parameters: dict,
                required: list[str]) -> dict:
    """Нормализованная схема инструмента для передачи провайдерам."""
    return {
        "name": name,
        "description": description,
        "parameters": {"type": "object", "properties": parameters,
                       "required": required},
    }


def _http_json(method: str, url: str, *, headers: dict, json_body: dict,
               timeout: float, verify: bool = True) -> dict:
    """POST к API провайдера; HTTP-ошибка -> ValueError с понятным текстом
    (иначе 401/403 маскируются как «модель ответила пустотой»)."""
    r = httpx.request(method, url, headers=headers, json=json_body, timeout=timeout,
                      verify=verify)
    try:
        data = r.json()
    except Exception:
        data = {}
    if r.status_code >= 400:
        msg = (data.get("error") or {}).get("message") or r.text[:500]
        raise ValueError(f"HTTP {r.status_code} от {url}: {msg}")
    return data if isinstance(data, dict) else {}


def assistant_message(text: str, calls: list[ToolCall]) -> dict:
    """Каноническое assistant-сообщение (openai-стиль) с tool_calls.
    id вызовов подставляются (дефолт — uuid) и прописываются в ToolCall."""
    tcs = []
    for c in calls:
        if not c.id:
            c.id = uuid.uuid4().hex
        tcs.append({"id": c.id, "type": "function",
                    "function": {"name": c.name,
                                 "arguments": json.dumps(c.arguments,
                                                         ensure_ascii=False)}})
    return {"role": "assistant", "content": text or "", "tool_calls": tcs}


def tool_result_message(call: ToolCall, content: str) -> dict:
    """Каноническое tool-сообщение, привязанное к assistant-вызову."""
    return {"role": "tool", "tool_call_id": call.id, "content": content}


def anthropic_messages(messages: list[dict]) -> list[dict]:
    """Конвертация канонической (openai-стиль) истории в формат Anthropic:
    чередование user/assistant и связки assistant(tool_use) -> user(tool_result).
    Anthropic отклоняет лишний {user},{user} и требует tool_use_id в ответе."""
    out: list[dict] = []
    for m in messages:
        role = m.get("role")
        if role == "assistant":
            blocks = []
            if m.get("content"):
                blocks.append({"type": "text", "text": m["content"]})
            for tc in m.get("tool_calls") or []:
                fn = tc.get("function") or {}
                try:
                    args = json.loads(fn.get("arguments") or "{}")
                except (TypeError, json.JSONDecodeError):
                    args = {}
                blocks.append({"type": "tool_use", "id": tc.get("id") or "",
                               "name": fn.get("name", "") or "", "input": args})
            out.append({"role": "assistant", "content": blocks})
        elif role == "tool":
            out.append({"role": "user", "content": [{
                "type": "tool_result",
                "tool_use_id": m.get("tool_call_id") or "",
                "content": m.get("content", "")}]})
        else:
            out.append({"role": "user", "content": m.get("content", "")})
    return out


def _openai_style(base_url: str, api_key: str | None, model: str,
                  messages: list[dict], *, system=None, tools=None,
                  temperature=None, verify: bool | None = None,
                  native_functions: bool = False,
                  auth_scheme: str = "Bearer",
                  headers_extra: dict | None = None) -> LLMResponse:
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = f"{auth_scheme} {api_key}"
    if headers_extra:
        headers.update(headers_extra)
    msgs = ([{"role": "system", "content": system}] + messages) if system else messages
    payload: dict = {"model": model, "messages": msgs}
    if tools and native_functions:
        # нативный формат GigaChat: functions вместо OpenAI-tools (иначе
        # провайдер молча игнорирует инструменты и отвечает текстом)
        payload["functions"] = [
            {"name": t["name"], "description": t["description"],
             "parameters": t["parameters"]} for t in tools]
    elif tools:
        payload["tools"] = [
            {"type": "function",
             "function": {"name": t["name"], "description": t["description"],
                          "parameters": t["parameters"]}} for t in tools]
        payload["tool_choice"] = "auto"
    if temperature is not None:
        payload["temperature"] = temperature
    data = _http_json("POST", base_url.rstrip("/") + "/chat/completions",
                      headers=headers, json_body=payload,
                      timeout=config.LLM_HTTP_TIMEOUT_S,
                      verify=True if verify is None else verify)
    msg = ((data.get("choices") or [{}])[0].get("message") or {})
    resp = LLMResponse(text=msg.get("content") or "", usage=data.get("usage"))
    for tc in msg.get("tool_calls") or []:
        fn = tc.get("function") or {}
        resp.calls.append(ToolCall(fn.get("name", ""),
                                   _json_args(fn.get("arguments")),
                                   id=tc.get("id") or ""))
    # legacy-формат (GigaChat и др.): один function_call вместо tool_calls
    fc = msg.get("function_call")
    if isinstance(fc, dict) and fc.get("name"):
        resp.calls.append(ToolCall(fc["name"], _json_args(fc.get("arguments")),
                                   id=""))
    return resp


def _json_args(raw) -> dict:
    """Аргументы функции: JSON-строка или уже словарь — приводим к dict."""
    if isinstance(raw, dict):
        return raw
    try:
        return json.loads(raw or "{}")
    except (TypeError, json.JSONDecodeError):
        return {}


@register_provider("anthropic")
def _anthropic(model: str, messages: list[dict], *, system=None, tools=None,
               temperature=None) -> LLMResponse:
    if not config.LLM_ANTHROPIC_API_KEY:
        raise ValueError("ANTHROPIC_API_KEY не задан (провайдер anthropic)")
    headers = {"x-api-key": config.LLM_ANTHROPIC_API_KEY,
               "anthropic-version": "2023-06-01",
               "Content-Type": "application/json"}
    payload: dict = {"model": model, "max_tokens": 4096,
                     "messages": anthropic_messages(messages)}
    if system:
        payload["system"] = system
    if tools:
        payload["tools"] = [
            {"name": t["name"], "description": t["description"],
             "input_schema": t["parameters"]} for t in tools]
    if temperature is not None:
        payload["temperature"] = temperature
    data = _http_json("POST", config.LLM_ANTHROPIC_BASE_URL.rstrip("/") + "/messages",
                      headers=headers, json_body=payload,
                      timeout=config.LLM_HTTP_TIMEOUT_S)
    resp = LLMResponse(usage=data.get("usage"))
    for block in data.get("content") or []:
        if block.get("type") == "text":
            resp.text += block.get("text", "")
        elif block.get("type") == "tool_use":
            resp.calls.append(ToolCall(block.get("name", ""),
                                       dict(block.get("input") or {}),
                                       id=block.get("id") or ""))
    return resp


@register_provider("openai")
def _openai(model: str, messages: list[dict], *, system=None, tools=None,
            temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_OPENAI_BASE_URL, config.LLM_OPENAI_API_KEY,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)


@register_provider("ollama")
def _ollama(model: str, messages: list[dict], *, system=None, tools=None,
            temperature=None) -> LLMResponse:
    # у Ollama нет ключа — анонимный OpenAI-эндпоинт локальной машины
    return _openai_style(config.OLLAMA_BASE_URL, None, model, messages,
                         system=system, tools=tools, temperature=temperature)


@register_provider("omniroute")
def _omniroute(model: str, messages: list[dict], *, system=None, tools=None,
               temperature=None) -> LLMResponse:
    # локальный шлюз: ключ эндпоинта опционален (модель auto сама роутит)
    return _openai_style(config.LLM_OMNIROUTE_BASE_URL,
                         config.LLM_OMNIROUTE_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)

# --- Прямые бесплатные подключения (без шлюза OmniRoute) -------------------
# Все OpenAI-совместимые; pollinations — keyless anonymous tier (tools ✓),
# остальные ждут API-ключ владельца на странице «Подключения».

@register_provider("pollinations")
def _pollinations(model: str, messages: list[dict], *, system=None, tools=None,
                  temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_POLLINATIONS_BASE_URL,
                         config.LLM_POLLINATIONS_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)

@register_provider("groq")
def _groq(model: str, messages: list[dict], *, system=None, tools=None,
          temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_GROQ_BASE_URL,
                         config.LLM_GROQ_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)

@register_provider("cerebras")
def _cerebras(model: str, messages: list[dict], *, system=None, tools=None,
              temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_CEREBRAS_BASE_URL,
                         config.LLM_CEREBRAS_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)

@register_provider("gemini")
def _gemini(model: str, messages: list[dict], *, system=None, tools=None,
            temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_GEMINI_BASE_URL,
                         config.LLM_GEMINI_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)

@register_provider("openrouter")
def _openrouter(model: str, messages: list[dict], *, system=None, tools=None,
                temperature=None) -> LLMResponse:
    return _openai_style(config.LLM_OPENROUTER_BASE_URL,
                         config.LLM_OPENROUTER_API_KEY or None,
                         model, messages, system=system, tools=tools,
                         temperature=temperature)


# --- GigaChat: авто-токен по OAuth client_credentials ----------------------
# access_token живёт ~30 мин; при заданных client_id/client_secret добываем его
# на каждый запрос (с кешем до истечения минус запас). Cекреты в памяти.

_gigachat_token_cache: dict = {"token": None, "expires_at": 0.0}
_GIGACHAT_TTL_SLACK = 60  # защитный запас: не использовать токен, до которого < 60 c


def _gigachat_auth_header() -> str:
    creds = f"{config.YANDEX_CLIENT_ID}:{config.YANDEX_CLIENT_SECRET}"
    return "Basic " + base64.b64encode(creds.encode("utf-8")).decode("ascii")


def gigachat_access_token(force: bool = False) -> str:
    """Свежий access_token GigaChat (OAuth client_credentials, GIGACHAT_API_PERS).

    Кеширует токен до expires_at - запас; force — добыть заново. Ошибка ->
    ValueError без утечки client_secret.
    """
    cached = _gigachat_token_cache["token"]
    expires = _gigachat_token_cache["expires_at"]
    if not force and cached and expires > _time.time() + _GIGACHAT_TTL_SLACK:
        return cached
    r = httpx.request(
        "POST", config.YANDEX_OAUTH_URL,
        headers={
            "Authorization": _gigachat_auth_header(),
            "Content-Type": "application/x-www-form-urlencoded",
            "Accept": "application/json",
            # Сбер ждёт канонический UUID (со дефисами); hex без дефисов -> 400
            "RqUID": str(uuid.uuid4()),
        },
        data=f"grant_type=client_credentials&scope={config.YANDEX_OAUTH_SCOPE}",
        timeout=30,
        verify=config.YANDEX_SSL_VERIFY,
    )
    try:
        data = r.json()
    except Exception:
        data = {}
    if r.status_code >= 400 or not data.get("access_token"):
        msg = data.get("error_description") or data.get("error") or r.text[:300]
        raise ValueError(f"OAuth GigaChat: HTTP {r.status_code}: {msg}")
    token = data["access_token"]
    # expires_at у Сбера — UNIX-секунды; expires_in — секунды жизни токена
    ttl = float(data.get("expires_at") or data.get("expires_in") or 0)
    expires = ttl if ttl > 1e9 else ttl + _time.time()
    _gigachat_token_cache.update(token=token, expires_at=expires)
    return token


@register_provider("yandex")
def _yandex(model: str, messages: list[dict], *, system=None, tools=None,
            temperature=None) -> LLMResponse:
    if config.YANDEX_CLIENT_ID and config.YANDEX_CLIENT_SECRET:
        api_key = gigachat_access_token()
    else:
        api_key = config.YANDEX_API_KEY
    # GigaChat умеет функции в нативном формате (functions -> function_call);
    # OpenAI-совместимый tools он молча игнорирует. Если конкретная модель
    # функций не умеет — вызов упадёт с ошибкой API, движок возьмёт следующего
    # исполнителя из списка ролей.
    return _openai_style(config.YANDEX_BASE_URL, api_key, model,
                         messages, system=system, tools=tools or None,
                         temperature=temperature,
                         verify=config.YANDEX_SSL_VERIFY,
                         native_functions=True)


@register_provider("yandexgpt")
def _yandexgpt(model: str, messages: list[dict], *, system=None, tools=None,
               temperature=None) -> LLMResponse:
    """Настоящий YandexGPT (отдельное подключение, OpenAI-совместимый /v1).

    Адресация модели: простая строка (yandexgpt/latest, yandexgpt-5-pro…) или
    полный URI gpt://<folder_id>/<model> (x-folder-id подставляется отдельно,
    если задан YANDEXGPT_FOLDER_ID). Ключ — Api-Key AQVN…, берётся из настроек
    провайдера yandexgpt (llm.yandexgpt.api_key).
    """
    api_key = config.YANDEXGPT_API_KEY
    base_url = config.YANDEXGPT_BASE_URL
    model_uri = model or config.YANDEXGPT_MODEL
    folder = config.YANDEXGPT_FOLDER_ID
    # x-folder-id подставляется, если задан; в URI-форме gpt://<folder>/…
    # folder может читаться и из самой модели.
    return _openai_style(base_url, api_key, model_uri,
                         messages, system=system, tools=tools or None,
                         temperature=temperature, auth_scheme="Api-Key",
                         headers_extra=({"x-folder-id": folder} if folder else None))
