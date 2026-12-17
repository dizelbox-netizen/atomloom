"""Провайдеры LLM (Anthropic, OpenAI-совместимые и Ollama).

Единый интерфейс chat(); конкретные провайдеры регистрируются в PROVIDERS.
Секреты берутся из config (env/.env), в лог/UI не попадают.
HTTP-вызовы всегда с timeout (правило o3).
"""
from __future__ import annotations

import json
import math
import os
import re
import threading
import time as _time
import uuid
from dataclasses import dataclass, field
from functools import lru_cache
from typing import Callable

import httpx

from server import config, observability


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
# Хвост metrics.jsonl старше суток — мёртвые данные (провайдер выключен /
# проб больше нет), а health и анализаторы читали его как «текущие» сбои
# (16.11: ollama fail=20 при последней записи 13.11). Свежесть = 24 ч.
# Источник: 2026-11-16-T1058.
_METRICS_FRESH_S = 24 * 3600


def _metrics_path():
    return config.AUDIT / "llm-metrics.jsonl"


def _key(provider: str, model: str) -> str:
    return f"{provider}/{model}"


def _circuit_open(provider: str, model: str, now: float | None = None) -> bool:
    now = now or _time.time()
    with _CB_LOCK:
        item = _CB_STATE.get(_key(provider, model))
        if not item:
            return False
        # исключённая health-зондом пара (T699) закрыта до успешного
        # обратного проба — cooldown здесь исключение не снимает
        if item.get("excluded"):
            return True
        return bool(item.get("until", 0) > now)


def excluded_pairs() -> list[dict]:
    """Пары provider/model, исключённые health-зондом из роутинга (T699)."""
    with _CB_LOCK:
        out = []
        for k, v in _CB_STATE.items():
            if not v.get("excluded"):
                continue
            prov, _, model = k.partition("/")
            out.append(dict(provider=prov, model=model,
                            failures=int(v.get("failures") or 0),
                            reason=str(v.get("reason") or ""),
                            excluded_at=v.get("excluded_at")))
    return out


def _record_success(provider: str, model: str) -> None:
    with _CB_LOCK:
        _CB_STATE.pop(_key(provider, model), None)


_AUTH_ERROR_RE = re.compile(r"HTTP (401|403)\b|not logged in|unauthorized|"
                            r"token has expired|invalid api key|bad key", re.I)


def _record_failure(provider: str, model: str, error: str = "") -> None:
    newly_excluded = False
    with _CB_LOCK:
        item = _CB_STATE.setdefault(_key(provider, model), {"failures": 0, "until": 0.0})
        item["failures"] = int(item.get("failures") or 0) + 1
        auth_error = bool(_AUTH_ERROR_RE.search(error))
        # 401/403/протухший токен — провайдер недоступен ЦЕЛИКОМ: второй
        # звонок в него в том же цикле fallback бессмыслен, открываем сразу
        if auth_error:
            item["failures"] = max(item["failures"], _CB_FAILURES)
        if item["failures"] >= _CB_FAILURES:
            item["until"] = _time.time() + _CB_COOLDOWN_S
            # health-зонд (T699): повторный сбой (404/403, таймаут) исключает
            # модель из роутинга до успешного обратного проба; хук — один раз,
            # на переходе (дедуп задачи делает llm_health)
            if not item.get("excluded"):
                item["excluded"] = True
                item["reason"] = str(error)[:300]
                item["excluded_at"] = _time.time()
                newly_excluded = True
    if newly_excluded:
        _notify_excluded(provider, model, error)


def _notify_excluded(provider: str, model: str, error: str) -> None:
    """Хук исключения из роутинга (T699): задача в очереди с причиной.
    Best-effort: сбой записи не должен ломать сам вызов модели."""
    try:
        from server import llm_health  # локальный импорт: без цикла зависимостей
        llm_health.on_model_excluded(provider, model, error)
    except Exception:
        pass


# --- Готовность моделей (Этап 05, T517) -------------------------------------
# Честные состояния READY / DEGRADED / UNAVAILABLE для каждой пары
# provider/model: не «сервер отвечает», а «модель реально можно позвать».
# Паспортная настроенность отделяется от результата реальных вызовов (метрики).

# провайдеры, которым нужен ключ (без него — UNAVAILABLE, звонить бессмысленно)
_KEYED_PROVIDERS = {"anthropic", "openai", "groq", "cerebras", "gemini",
                    "openrouter"}

_DEGRADE_WINDOW_S = 1800  # окно наблюдения для свежести метрик


def _metrics_tail() -> list[dict]:
    """Хвост metrics.jsonl (одно чтение на вызов readiness/llm_metrics)."""
    path = _metrics_path()
    try:
        st = path.stat()
        rows = _parse_metrics_tail(path, st.st_ino, st.st_mtime_ns, st.st_ctime_ns, st.st_size)
    except OSError:
        return []
    cutoff = _time.time() - _METRICS_FRESH_S
    return [row for row in rows if row["at"] >= cutoff]


@lru_cache(maxsize=1)
def _parse_metrics_tail(path, inode, mtime_ns, ctime_ns, size):
    """Повторно используем разбор той же версии, срок свежести проверяется при чтении."""
    rows: list[dict] = []
    with path.open("rb") as f:
        f.seek(0, 2)
        f.seek(max(0, f.tell() - 512 * 1024))
        tail = f.read().decode("utf-8", errors="replace").splitlines()
    for line in tail[-200:]:
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        if (not isinstance(row, dict)
                or not isinstance(row.get("at"), (int, float))
                or not math.isfinite(row["at"])
                or not isinstance(row.get("provider"), str)
                or not isinstance(row.get("model"), str)
                or not isinstance(row.get("duration_ms", 0), (int, float))
                or not math.isfinite(row.get("duration_ms", 0))):
            continue  # устаревшая строка — не доказательство живости пары
        rows.append(row)
    return rows


def _recent_metrics(provider: str, model: str, limit: int = 20,
                    rows: list[dict] | None = None) -> list[dict]:
    """Последние метрики конкретной пары provider/model (из хвоста jsonl)."""
    if rows is None:
        rows = _metrics_tail()
    return [r for r in rows
            if r.get("provider") == provider and r.get("model") == model][-limit:]


def _pair_readiness(provider: str, model: str,
                    rows: list[dict] | None = None) -> dict:
    """Состояние одной пары provider/model и человекочитаемая причина."""
    prov = (provider or "").strip()
    model_key = model or getattr(config, config.llm_attr(prov, "model"), "") \
        if prov else ""
    disabled = getattr(config, "LLM_DISABLED", set()) or set()
    if not prov:
        return dict(state="UNAVAILABLE", reason="провайдер не настроен")
    if prov.lower() in disabled:
        return dict(state="UNAVAILABLE",
                    reason="провайдер выключен владельцем (llm.disabled)")
    if prov not in PROVIDERS:
        return dict(state="UNAVAILABLE",
                    reason=f"неизвестный провайдер: {prov!r}")
    key_attr = getattr(config, f"LLM_{prov.upper()}_API_KEY", None)
    if prov in _KEYED_PROVIDERS and not key_attr:
        return dict(state="UNAVAILABLE",
                    reason=f"{prov.upper()}_API_KEY не задан")
    # реальная работоспособность: circuit breaker + свежие метрики
    with _CB_LOCK:
        cb = dict(_CB_STATE.get(_key(prov, model_key)) or {})
    if cb.get("excluded"):
        # health-зонд (T699): исключение из роутинга, а не просто DEGRADED —
        # model_router такие пары отбрасывает (score -100)
        return dict(state="UNAVAILABLE",
                    reason="исключена из роутинга health-зондом: "
                           f"{cb.get('reason') or 'повторные сбои'}")
    if _circuit_open(prov, model_key):
        return dict(state="DEGRADED",
                    reason="circuit breaker открыт (повторные сбои)")
    recent = [r for r in _recent_metrics(prov, model_key, rows=rows)
              if _time.time() - float(r.get("at") or 0) < _DEGRADE_WINDOW_S]
    if not recent:
        return dict(state="DEGRADED",
                    reason="нет свежих подтверждённых вызовов (проба не делалась)")
    oks = sum(1 for r in recent if r.get("ok"))
    if oks == 0:
        last_err = str(recent[-1].get("error") or "")[:200]
        return dict(state="UNAVAILABLE",
                    reason=f"последние вызовы падают: {last_err}")
    if oks < len(recent):
        return dict(state="DEGRADED",
                    reason=f"часть вызовов падает ({oks}/{len(recent)} ok)")
    return dict(state="READY", reason="свежие вызовы успешны")


def readiness() -> dict:
    """Готовность всех настроенных ролей (exec/adviser) по парам provider/model.

    Возвращает {role: {state, pairs: [...]}}: READY — есть хотя бы одна
    готовая пара; DEGRADED — настроена, но ни одна пара не подтверждена;
    UNAVAILABLE — звонить некому (все выключены/без ключей/падают).
    """
    out: dict[str, dict] = {}
    tail = _metrics_tail()  # одно чтение хвоста на все пары (health поллит часто)
    for role in ("exec", "adviser"):
        roles = config.llm_roles(role)
        pairs = []
        for r in roles:
            prov = str(r.get("provider") or "")
            model = str(r.get("model") or "")
            st = _pair_readiness(prov, model, rows=tail)
            model_key = model or getattr(config, config.llm_attr(prov, "model"), "")
            available = st["state"] != "UNAVAILABLE" and not _circuit_open(prov, model_key)
            pairs.append(dict(provider=prov, model=model, available=available, **st))
        states = [p["state"] for p in pairs]
        if any(s == "READY" for s in states):
            agg = "READY"
        elif pairs and any(s == "DEGRADED" for s in states):
            agg = "DEGRADED"
        else:
            agg = "UNAVAILABLE"
        reason = ""
        if not pairs:
            reason = ("роль не настроена (providers пуст) — осознанная "
                      "конфигурация «движок не исполняет»" if role == "exec"
                      else "советник не настроен (providers пуст)")
        else:
            selected = [p for p in pairs if p["state"] == agg]
            reason = "; ".join(f"{p['provider']}/{p['model']}: {p['reason']}"
                               for p in selected[:3])
        out[role] = dict(state=agg, reason=reason, pairs=pairs,
                         configured=bool(pairs), available=any(p["available"] for p in pairs))
    return out


def probe(provider: str, model: str) -> dict:
    """Реальная проба модели: минимальный вызов chat() с коротким таймаутом.

    Результат записывается в метрики как обычный вызов — readiness и registry
    видят его как свежее подтверждение работоспособности."""
    prov = (provider or "").strip().lower()
    if prov in getattr(config, "LLM_DISABLED", set()) or set():
        return dict(ok=False, error="провайдер выключен владельцем")
    prev_timeout = config.LLM_HTTP_TIMEOUT_S
    try:
        config.LLM_HTTP_TIMEOUT_S = 15
        resp = chat(model, [{"role": "user", "content": "ping: ответь словом pong"}],
                    provider=prov, force=True)
        ok = bool(resp.text.strip()) or bool(resp.calls)
        return dict(ok=ok, text=(resp.text or "")[:100],
                    error="" if ok else "пустой ответ модели")
    except Exception as e:
        return dict(ok=False, error=str(e)[:300])
    finally:
        config.LLM_HTTP_TIMEOUT_S = prev_timeout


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
        config.AUDIT.mkdir(parents=True, exist_ok=True)
        with _METRICS_LOCK, _metrics_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def llm_metrics(limit: int = 100) -> dict:
    rows = _metrics_tail()[-max(1, min(limit, 200)):]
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
                        "open": _circuit_open(*k.split("/", 1)),
                        "excluded": bool(v.get("excluded")),
                        "reason": str(v.get("reason") or "")}
                    for k, v in _CB_STATE.items()}
    return {"recent": rows, "by_provider": by_provider, "circuit_breakers": breakers}


def chat_with_fallback(model: str, messages: list[dict], *, role: str = "exec",
                       preferred: dict | None = None, system: str | None = None,
                       tools: list[dict] | None = None,
                       temperature: float | None = None,
                       task: dict | None = None) -> LLMResponse:
    """Вызов по списку ролей с circuit breaker; падающий провайдер пропускаем.

    task (опционально): при передаче контекста задачи кандидаты оцениваются
    Model Router'ом по пригодности под задачу; при включённом роутере
    (ASSISTANT_MODEL_ROUTER=1) порядок меняется, иначе — только shadow-запись
    предложения против фактического пути (model_router.shadow_record,
    assistant-008). Явный исполнитель (preferred) приоритетен и не
    пересортировывается.
    """
    from server import model_router  # локальный импорт: без цикла зависимостей

    # T499: выключенные владельцем провайдеры (llm.disabled) не кандидаты —
    # иначе fallback «проваливается» в chat() и падает уже на вызове
    disabled = getattr(config, "LLM_DISABLED", set()) or set()
    roles = [r for r in config.llm_roles(role)
             if str(r.get("provider") or "").strip().lower() not in disabled]
    pinned = False  # явный исполнитель (выбор владельца / фиксированный runner)
    if preferred and preferred.get("provider"):
        pref_prov = str(preferred.get("provider") or "").strip().lower()
        if pref_prov not in disabled:
            pinned = True
            first = {"provider": preferred.get("provider"),
                     "model": preferred.get("model") or model}
            roles = [first] + [r for r in roles
                               if f"{r.get('provider')}/{r.get('model')}" !=
                                  f"{first.get('provider')}/{first.get('model')}"]
    # Model Router (T517, assistant-008): при переданной задаче кандидаты
    # оцениваются роутером всегда (для shadow-журнала), переставляются —
    # только при явном включении (ASSISTANT_MODEL_ROUTER=1). Явный
    # исполнитель (pinned preferred — выбор владельца или фиксированный
    # runner) приоритетен и не пересортировывается. Недоступные
    # (UNAVAILABLE) в конец не прыгают — список ролей не расширяется.
    ranked: list[dict] = []
    canary = False
    if task:
        try:
            ranked = model_router.rank(task, role)
        except Exception:
            ranked = []  # сбой роутера не должен ломать вызов модели
        # фича 26 (T1500): canary — перестановка по скорингу роутера для
        # канареечной доли задач (server/routing.canary_active), независимо
        # от глобального флага ASSISTANT_MODEL_ROUTER; rollback —
        # routing.maybe_rollback при регрессии ok-rate. RouteDecision
        # задачи сохраняется best-effort (GET /api/routing/decisions/<id>).
        try:
            from server import routing  # локальный импорт: без цикла зависимостей
            canary = routing.canary_active(str(task.get("id") or ""))
            if task.get("id"):
                routing.decide(task, role, persist=True)
        except Exception:
            canary = False
    if task and (model_router.enabled() or canary) and len(roles) > 1:
        try:
            score = {f"{c['provider']}/{c['model']}": c["score"]
                     for c in ranked}
            head, tail = (roles[:1], roles[1:]) if pinned else ([], roles)
            tail = sorted(
                tail,
                key=lambda r: -score.get(
                    f"{r.get('provider')}/{r.get('model')}", 0.0))
            roles = head + tail
        except Exception:
            pass  # сбой роутера не должен ломать вызов модели
    # фича 26 (T1500, п.6): запрет молчаливого fallback на fake/test
    # провайдера в production — такой кандидат пропускается с записью
    # причины в fallback-журнал вызова. В тестах (PYTEST) не применяется:
    # тестовые провайдеры — штатный механизм изоляции.
    allow_test = os.environ.get(
        "ASSISTANT_ALLOW_TEST_PROVIDERS", "0").strip().lower() in (
        "1", "true", "yes", "on")
    test_providers = ("fake", "test", "mock")
    fallbacks: list[dict] = []
    started = _time.monotonic()
    last_error: Exception | None = None
    for candidate in roles:
        provider = str(candidate.get("provider") or "")
        cand_model = str(candidate.get("model") or model)
        if not provider or _circuit_open(provider, cand_model):
            continue
        if (provider.strip().lower() in test_providers
                and not allow_test and "PYTEST_CURRENT_TEST" not in os.environ):
            fallbacks.append(dict(
                provider=provider,
                error="fallback на тестового провайдера запрещён в бою"))
            continue
        try:
            resp = chat(cand_model, messages, provider=provider, system=system,
                        tools=tools, temperature=temperature)
            model_router.shadow_record(
                task=task, role=role, order=roles, used=provider,
                model=cand_model, suggested=ranked[0] if ranked else None,
                ok=True,
                duration_ms=int((_time.monotonic() - started) * 1000),
                mode="canary" if canary else "shadow",
                fallbacks=fallbacks or None)
            return resp
        except Exception as e:
            last_error = e
            fallbacks.append(dict(provider=provider, error=str(e)[:200]))
    model_router.shadow_record(
        task=task, role=role, order=roles, used="", model="",
        suggested=ranked[0] if ranked else None, ok=False,
        duration_ms=int((_time.monotonic() - started) * 1000),
        mode="canary" if canary else "shadow",
        fallbacks=fallbacks or None)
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
         temperature: float | None = None,
         force: bool = False) -> LLMResponse:
    # force=True — только для обратного зонда llm.probe (T699): проба
    # исключённой пары должна дойти до провайдера сквозь открытый breaker
    provider = provider or config.LLM_EXEC_PROVIDER
    if provider.strip().lower() in getattr(config, "LLM_DISABLED", set()):
        raise ValueError(f"провайдер отключён в настройках: {provider}")
    fn = PROVIDERS.get(provider)
    if fn is None:
        raise ValueError(f"unknown provider: {provider!r}")
    model_key = model or getattr(config, config.llm_attr(provider, "model"), "")
    if not force and _circuit_open(provider, model_key):
        raise ValueError(f"circuit breaker открыт: {provider}/{model_key}")
    started = _time.monotonic()
    # T520: спан ModelCall (токены/длительность; тексты сообщений не пишем)
    _span = observability.start_span(
        "model_call", level="model_call",
        attrs=dict(provider=provider, model=model_key))
    try:
        resp = fn(model, messages, system=system, tools=tools, temperature=temperature)
        if resp.usage:
            _span["attrs"]["tokens"] = dict(resp.usage)
        _record_success(provider, model_key)
        _metric(provider, model_key, ok=True,
                duration_ms=int((_time.monotonic() - started) * 1000),
                usage=resp.usage)
        observability.finish_span(_span)
        return resp
    except Exception as e:
        _record_failure(provider, model_key, error=str(e))
        _metric(provider, model_key, ok=False,
                duration_ms=int((_time.monotonic() - started) * 1000), error=str(e))
        observability.finish_span(_span, error=str(e))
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
        # тело ошибки может быть словарём, списком или строкой (gemini/openrouter
        # отвечают массивом при бане/лимите) — падать AttributeError нельзя
        err = data.get("error") if isinstance(data, dict) else data
        if isinstance(err, dict):
            msg = err.get("message") or r.text[:500]
        elif err:
            msg = str(err)[:500]
        else:
            msg = r.text[:500]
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
                  temperature=None) -> LLMResponse:
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = f"Bearer {api_key}"
    msgs = ([{"role": "system", "content": system}] + messages) if system else messages
    payload: dict = {"model": model, "messages": msgs}
    if tools:
        payload["tools"] = [
            {"type": "function",
             "function": {"name": t["name"], "description": t["description"],
                          "parameters": t["parameters"]}} for t in tools]
        payload["tool_choice"] = "auto"
    if temperature is not None:
        payload["temperature"] = temperature
    data = _http_json("POST", base_url.rstrip("/") + "/chat/completions",
                      headers=headers, json_body=payload,
                      timeout=config.LLM_HTTP_TIMEOUT_S)
    msg = ((data.get("choices") or [{}])[0].get("message") or {})
    resp = LLMResponse(text=msg.get("content") or "", usage=data.get("usage"))
    for tc in msg.get("tool_calls") or []:
        fn = tc.get("function") or {}
        resp.calls.append(ToolCall(fn.get("name", ""),
                                   _json_args(fn.get("arguments")),
                                   id=tc.get("id") or ""))
    # Некоторые OpenAI-совместимые API возвращают один function_call.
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


# --- Прямые подключения ------------------------------------------------------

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
