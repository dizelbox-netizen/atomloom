"""Умные дайджесты (промпт 12/30, задача T1508): персональные обзоры изменений.

Собирает содержательные события окна (durable outbox server/events.py) +
снимок задач (store), группирует по последствиям в четыре раздела
(«Главное», «Сделано», «Нужен ты», «Далее») и доставляет в Telegram.
Технические события (AGENT_STEP и пр.) исключаются.

Ключевые свойства:
- стабильный digest_id = sha256(scope, окно)[:16] — один период не
  отправляется дважды (run-файл state/digests/runs/<digest_id>.json);
- production-рассылка выключена по умолчанию (settings.send_enabled);
- test-send только в разрешённый тестовый чат (settings.test_chat_id);
- тихие часы (settings.quiet_start/quiet_end) — отправка откладывается;
- пустой день не отправляется (empty run, skipped_empty);
- источник недоступен / разрыв окна — confidence=partial + предупреждение;
- watermark обработки (state/digests/watermark.json).
"""
from __future__ import annotations

import asyncio
import hashlib
import html
import json
import re
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path
from zoneinfo import ZoneInfo

from server import config, events, observability, store

SCHEMA_VERSION = "1.0"

# Технические типы событий — в дайджест не попадают (аудит outbox 30.11:
# 1669 из 1712 событий — AGENT_STEP).
TECHNICAL_PREFIXES = ("AGENT_STEP", "AGENT_STEPS", "STEP_TOOL_EXECUTED",
                      "STEP_RETRIED")

DEFAULT_SETTINGS = dict(
    schema_version=SCHEMA_VERSION,
    user_id="owner",
    scope="assistant",
    frequency="daily",
    timezone="Europe/Moscow",
    send_hour=9,
    quiet_start=23,
    quiet_end=8,
    max_items=12,
    send_enabled=False,
    test_chat_id="",
)

_LOCK = threading.RLock()


def _dir() -> Path:
    return Path(config.DIGESTS)


# --- настройки (DigestDefinition) -------------------------------------------

def read_settings() -> dict:
    try:
        raw = json.loads((_dir() / "settings.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        raw = dict()
    out = dict(DEFAULT_SETTINGS)
    out.update(raw if isinstance(raw, dict) else dict())
    return out


_VALID_FREQUENCY = ("daily", "weekly")


def _validate_settings(patch: dict) -> list:
    errs = []
    if "frequency" in patch and patch["frequency"] not in _VALID_FREQUENCY:
        errs.append("frequency: допустимо daily|weekly")
    if "send_hour" in patch:
        try:
            h = int(patch["send_hour"])
            if not 0 <= h <= 23:
                raise ValueError(h)
        except (TypeError, ValueError):
            errs.append("send_hour: целое 0..23")
    for k in ("quiet_start", "quiet_end"):
        if k in patch:
            try:
                h = int(patch[k])
                if not 0 <= h <= 23:
                    raise ValueError(h)
            except (TypeError, ValueError):
                errs.append(k + ": целое 0..23")
    if "max_items" in patch:
        try:
            n = int(patch["max_items"])
            if not 1 <= n <= 50:
                raise ValueError(n)
        except (TypeError, ValueError):
            errs.append("max_items: целое 1..50")
    if "timezone" in patch:
        try:
            ZoneInfo(str(patch["timezone"]))
        except Exception:
            errs.append("timezone: неизвестная зона")
    if "send_enabled" in patch and not isinstance(patch["send_enabled"], bool):
        errs.append("send_enabled: булево")
    if "test_chat_id" in patch:
        v = str(patch["test_chat_id"] or "").strip()
        if v and not re.fullmatch(r"-?\d+", v):
            errs.append("test_chat_id: числовой chat_id Telegram или пусто")
    return errs


def write_settings(patch: dict, actor: str = "owner") -> dict:
    if not isinstance(patch, dict):
        raise ValueError("patch: ожидается объект")
    errs = _validate_settings(patch)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        cur = read_settings()
        allowed = set(DEFAULT_SETTINGS) - dict([("schema_version", 0)]).keys()
        for k, v in patch.items():
            if k in allowed:
                cur[k] = v
        cur["schema_version"] = SCHEMA_VERSION
        _dir().mkdir(parents=True, exist_ok=True)
        tmp = _dir() / "settings.json.tmp"
        tmp.write_text(json.dumps(cur, ensure_ascii=False, indent=2),
                       encoding="utf-8")
        tmp.replace(_dir() / "settings.json")
    return cur


# --- сбор событий -----------------------------------------------------------

def digest_id(scope: str, start: datetime, end: datetime) -> str:
    key = "\n".join([scope, store.fmt_dt(start), store.fmt_dt(end)])
    return hashlib.sha256(key.encode("utf-8")).hexdigest()[:16]


def _is_technical(etype: str) -> bool:
    return str(etype or "").upper().startswith(TECHNICAL_PREFIXES)


def _read_outbox_lines() -> tuple:
    """Строки outbox + признак доступности источника."""
    try:
        text = events.OUTBOX.read_text(encoding="utf-8", errors="replace")
        return text.splitlines(), True
    except OSError:
        return [], False


def collect_events(start: datetime, end: datetime, scope: str) -> tuple:
    """Конверты окна [start, end), без технических, своего scope."""
    out, source_ok = _read_outbox_lines()
    picked = []
    for line in out:
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        if _is_technical(ev.get("type")):
            continue
        try:
            ts = store.parse_dt(str(ev.get("ts") or ""))
        except (ValueError, TypeError):
            continue
        if not (start <= ts < end):
            continue
        payload = ev.get("payload") if isinstance(ev.get("payload"), dict) else dict()
        if payload.get("scope", "assistant") != scope:
            continue
        picked.append(ev)
    return picked, source_ok


# --- сборка дайджеста -------------------------------------------------------

def _quantize(dt: datetime) -> datetime:
    """Окно кратно часу: повторные тики внутри часа дают один digest_id."""
    return dt.replace(minute=0, second=0, microsecond=0)


def _tz(name: str):
    return ZoneInfo(str(name or DEFAULT_SETTINGS["timezone"]))


def _hour_in_quiet(hour: int, s: dict) -> bool:
    qs, qe = int(s.get("quiet_start", 23)), int(s.get("quiet_end", 8))
    if qs == qe:
        return False
    if qs < qe:
        return qs <= hour < qe
    return hour >= qs or hour < qe


def build_digest(start: datetime, end: datetime, now: datetime | None = None) -> dict:
    """Дайджест окна: разделы + confidence + предупреждения (без доставки)."""
    s = read_settings()
    scope = str(s.get("scope") or "assistant")
    evs, source_ok = collect_events(start, end, scope)
    warnings = []
    if not source_ok:
        warnings.append("источник событий (events.outbox) недоступен — "
                        "дайджест может быть неполным")
    done_items, attention_items, next_items, main_items = [], [], [], []
    created_n = 0
    seen_tasks = dict()
    for ev in evs:
        etype = str(ev.get("type") or "")
        payload = ev.get("payload") if isinstance(ev.get("payload"), dict) else dict()
        t = payload.get("task") if isinstance(payload.get("task"), dict) else dict()
        tid = str(t.get("id") or payload.get("task_id") or "")
        title = str(t.get("title") or t.get("text") or "")[:120]
        status = str(t.get("status") or payload.get("status") or "")
        ref = "task:" + tid if tid else "event:" + str(ev.get("id"))
        if etype == "TASK_CREATED":
            created_n += 1
            next_items.append(dict(text="Новая задача: " + (title or "без названия"),
                                   ref=ref))
        elif etype == "TASK_STATUS_CHANGED":
            if status == "done":
                result = str(t.get("result") or "")[:140]
                line = "Завершена: " + (title or "без названия")
                if result:
                    line += " — " + result
                done_items.append(dict(text=line, ref=ref))
            elif status in ("blocked", "waits_owner"):
                attention_items.append(dict(
                    text=("Ждёт владельца: " if status == "waits_owner"
                          else "Заблокирована: ") + (title or "без названия"),
                    ref=ref))
        elif etype in ("KNOWLEDGE_CREATED", "KNOWLEDGE_UPDATED",
                       "KNOWLEDGE_APPLIED", "RESULT_SAVED", "SKILL_UPDATED",
                       "QUALITY_GATE_FAILED"):
            main_items.append(dict(text=etype.replace("_", " ").lower()
                                   + (" — " + title if title else ""), ref=ref))
        seen_tasks[tid] = status
    # Снимок текущих задач: «Нужен ты»/«Далее» — по актуальному состоянию,
    # а не только по переходам окна.
    try:
        tasks = store.list_tasks()
    except Exception:
        tasks = []
        warnings.append("снимок задач недоступен")
    for t in tasks:
        tid = str(t.get("id") or "")
        if tid in seen_tasks and seen_tasks[tid] in ("done", "dropped",
                                                     "archived"):
            continue
        st = str(t.get("status") or "")
        title = str(t.get("title") or t.get("text") or "")[:120]
        ref = "task:" + tid
        if st == "blocked":
            attention_items.append(dict(text="Заблокирована: " + title, ref=ref))
        elif st == "waits_owner":
            attention_items.append(dict(text="Ждёт владельца: " + title, ref=ref))
        elif st == "in_progress":
            assignee = str(t.get("assignee") or "агент")
            next_items.append(dict(text="В работе (" + assignee + "): " + title,
                                   ref=ref))
        elif st == "scheduled":
            next_items.append(dict(text="Запланирована: " + title, ref=ref))
    # дедуп по ref
    for lst in (done_items, attention_items, next_items, main_items):
        uniq, seen = [], set()
        for it in lst:
            if it["ref"] in seen:
                continue
            seen.add(it["ref"])
            uniq.append(it)
        lst[:] = uniq
    max_items = int(s.get("max_items") or 12)
    for lst in (done_items, attention_items, next_items, main_items):
        del lst[max_items:]
    counts = dict(done=len(done_items), attention=len(attention_items),
                  next=len(next_items), created=created_n)
    main_summary = ("Завершено задач: " + str(counts["done"])
                    + "; требуют внимания: " + str(counts["attention"])
                    + "; новых задач: " + str(counts["created"]))
    main_items = [dict(text=main_summary, ref="digest:main")] + main_items
    empty = not (done_items or attention_items or next_items or created_n)
    dig = dict(
        schema_version=SCHEMA_VERSION,
        digest_id=digest_id(scope, start, end),
        scope=scope,
        window=dict(start=store.fmt_dt(start), end=store.fmt_dt(end)),
        sections=dict(main=main_items, done=done_items,
                      attention=attention_items, next=next_items),
        counts=counts,
        source_event_ids=[str(ev.get("id") or "") for ev in evs],
        confidence="full" if source_ok and not any(
            "снимок" in w for w in warnings) else "partial",
        warnings=warnings,
        empty=empty,
        created_at=store.fmt_dt(now or datetime.now(timezone.utc)),
        actor="agent",
    )
    _touch_watermark(evs)
    return dig


def _touch_watermark(evs: list) -> None:
    if not evs:
        return
    last = max(evs, key=lambda e: str(e.get("ts") or ""))
    rec = dict(last_ts=str(last.get("ts") or ""),
               last_event_id=str(last.get("id") or ""))
    with _LOCK:
        try:
            _dir().mkdir(parents=True, exist_ok=True)
            (_dir() / "watermark.json").write_text(
                json.dumps(rec, ensure_ascii=False), encoding="utf-8")
        except OSError:
            pass


# --- рендер и доставка ------------------------------------------------------

_SECTIONS = (("main", "📌 Главное"), ("done", "✅ Сделано"),
             ("attention", "🟡 Нужен ты"), ("next", "⏭ Далее"))


def render_text(digest: dict) -> str:
    out = ["<b>Умный дайджест</b>",
           "Окно: " + str(digest.get("window", dict()).get("start", "?"))
           + " … " + str(digest.get("window", dict()).get("end", "?"))]
    c = digest.get("counts") or dict()
    out.append("Значимых изменений: " + str(c.get("done", 0))
               + "; решений/внимания: " + str(c.get("attention", 0))
               + "; задач завершено: " + str(c.get("done", 0))
               + "; сроков сегодня: " + str(c.get("next", 0)))
    for key, header in _SECTIONS:
        items = (digest.get("sections") or dict()).get(key) or []
        if not items:
            continue
        out.append("\n<b>" + header + "</b>")
        for it in items:
            out.append("• " + html.escape(str(it.get("text") or "")))
    for w in digest.get("warnings") or []:
        out.append("⚠ " + html.escape(str(w)))
    if digest.get("confidence") == "partial":
        out.append("⚠ Данные могут быть неполными (confidence: partial).")
    return "\n".join(out)


def _runs_dir() -> Path:
    return _dir() / "runs"


def save_run(digest: dict, delivery_status: str,
             delivered_at: str | None = None) -> dict:
    run = dict(digest)
    run["delivery_status"] = delivery_status
    run["delivered_at"] = delivered_at
    with _LOCK:
        _runs_dir().mkdir(parents=True, exist_ok=True)
        p = _runs_dir() / (str(digest.get("digest_id")) + ".json")
        if p.exists():
            return json.loads(p.read_text(encoding="utf-8"))
        tmp = p.with_name(p.name + ".tmp")
        tmp.write_text(json.dumps(run, ensure_ascii=False, indent=2),
                       encoding="utf-8")
        tmp.replace(p)
    return run


def get_run(digest_id_val: str) -> dict | None:
    try:
        return json.loads((_runs_dir() / (digest_id_val + ".json"))
                          .read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def list_runs(limit: int = 20) -> list:
    runs = []
    try:
        files = sorted(_runs_dir().glob("*.json"), reverse=True)
    except OSError:
        files = []
    for p in files[:max(1, min(int(limit or 20), 100))]:
        try:
            runs.append(json.loads(p.read_text(encoding="utf-8")))
        except (OSError, ValueError):
            continue
    return runs


async def _send_async(text: str, chat_id: str | None) -> bool:
    from server.telegram.client import default_client
    if chat_id:
        cl = default_client()
        r = await cl.send_message(chat_id, text)
        return bool(r)
    await _notify_send(text)
    return True


async def _notify_send(text: str) -> None:
    from server import notify
    await notify.tg_send(text)


def send_text(text: str, chat_id: str | None = None) -> bool:
    """Синхронная отправка (из to_thread-тика): свой event loop в потоке."""
    try:
        return asyncio.run(_send_async(text, chat_id))
    except Exception as e:
        observability.record_fail("digests", "отправка не удалась: "
                                  + type(e).__name__)
        return False


# --- доставка/тики ----------------------------------------------------------

def deliver(digest: dict, now: datetime | None = None) -> dict:
    """Доставка дайджеста с анти-дублем, тихими часами и флагом рассылки.

    Повторный вызов того же digest_id не отправляет повторно: возвращается
    существующий run (идемпотентность)."""
    existing = get_run(str(digest.get("digest_id")))
    if existing:
        return existing
    s = read_settings()
    now = now or datetime.now(timezone.utc)
    # порядок проверок: тихие часы раньше empty/send_enabled — попытка
    # отправки в ночное окно откладывается независимо от содержимого
    tz = _tz(s.get("timezone"))
    local_hour = now.astimezone(tz).hour
    if _hour_in_quiet(local_hour, s):
        return save_run(digest, "postponed")
    if digest.get("empty"):
        return save_run(digest, "skipped_empty")
    if not s.get("send_enabled"):
        return save_run(digest, "skipped_send_disabled")
    text = render_text(digest)
    ok = send_text(text)
    return save_run(digest, "sent" if ok else "failed",
                    delivered_at=store.fmt_dt(now) if ok else None)


def send_at_today(now: datetime, s: dict) -> datetime:
    """Момент утренней отправки по локальному часовому поясу."""
    tz = _tz(s.get("timezone"))
    local = now.astimezone(tz).replace(hour=int(s.get("send_hour") or 9),
                                       minute=0, second=0, microsecond=0)
    return local.astimezone(timezone.utc)


def tick(now: datetime | None = None) -> dict | None:
    """Фоновый тик: если утренняя отправка созрела — собрать и доставить."""
    now = now or datetime.now(timezone.utc)
    s = read_settings()
    send_at = send_at_today(now, s)
    if now < send_at:
        return None
    # конец окна = момент запланированной отправки: digest_id стабилен весь
    # день (повторные тики не дублируют) и окно покрывает события до send_at
    end = send_at.replace(microsecond=0)
    start = end - timedelta(hours=24)
    dig = build_digest(start, end, now=now)
    return deliver(dig, now=now)


def preview(hours: int = 24, now: datetime | None = None) -> dict:
    """Dry-run: свежий дайджест без записи run (для UI/Telegram)."""
    now = now or datetime.now(timezone.utc)
    hours = max(1, min(int(hours or 24), 168))
    end = _quantize(now)
    return build_digest(end - timedelta(hours=hours), end, now=now)


def test_send(hours: int = 24, actor: str = "owner") -> dict:
    """Тестовая отправка ТОЛЬКО в разрешённый тестовый чат."""
    s = read_settings()
    chat = str(s.get("test_chat_id") or "").strip()
    if not chat:
        raise ValueError("тестовый чат не настроен (settings.test_chat_id)")
    dig = preview(hours)
    text = render_text(dig)
    ok = send_text(text, chat_id=chat)
    dig["delivery_status"] = "sent" if ok else "failed"
    dig["test_chat"] = chat
    dig["actor"] = actor
    return dig
