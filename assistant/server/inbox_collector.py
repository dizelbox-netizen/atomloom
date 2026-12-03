"""Коллектор «живых входящих» в универсальный Inbox (T2916, этапы 1–2, 4).

Фоновая петля опрашивает источники и кладёт новые события в универсальный
Inbox (server/inbox.py, T1507):

- почта: Exchange-аккаунты с галочкой «собирать» (collect=true) через
  готовый exchange_mail (EWS, только чтение — FindItem/GetItem);
- чатзон: MCP get_channel_posts по белому списку каналов; канал из
  mention_only_in — только посты с упоминанием @<owner_handle> (апрув
  владельца 03.12: oms-public — только упоминания и участие);
- JIT: MCP jira_search по JQL (дефолт — все нерешённые на владельце;
  JQL и лимит настраиваются: jit_jql/jit_limit в ключе «inbox»);
- календарь: EWS-папка Calendar у тех же аккаунтов.

Дедуп — идемпотентный ingest по source + external_id (у почты
InternetMessageId, у чатзона id поста, у JIT ключ тикета + content_version
= updated, у календаря хэш ItemId+Start);
watermark источника (п. 10 inbox.py) переживает рестарт;
первый запуск без watermark не заливает старьё: только письма за
последние lookback часов и не более max_per_pass за проход;
сбой источника фиксируется как degraded (inbox.set_source_status).

Настройка — ключ «inbox» в state/settings.json, читается на каждом тике
(включение без рестарта): enabled, poll_s (60–900, дефолт 180),
lookback_h (дефолт 24), max_per_pass (дефолт 10), owner_handle (дефолт
edudorov), chatzone {enabled, channels, mention_only_in, poll_s}, jit,
jit_jql, jit_limit, calendar, calendar_days (дефолт 7).

Graph-аккаунты (microsoft365) не опрашиваются: их токен-флоу живёт в
API-ручках email.py; рабочий ящик — EWS.
"""
from __future__ import annotations

import asyncio
import hashlib
import json
import logging
from datetime import datetime, timedelta, timezone

from server import exchange_mail, inbox
from server import email as email_mod
from server.settings import read_settings

_SETTINGS_KEY = "inbox"
_SOURCE = "email"
_SOURCE_CZ = "chatzone"
_SOURCE_JIRA = "jira"
_SOURCE_CAL = "calendar"
_MAX_TEXT = 20_000  # согласовано с лимитом хранения inbox._MAX_TEXT
_EWS_PROVIDERS = (exchange_mail.EWS_PROVIDER,)

_POLL_TASK: dict = {}
_CZ_CHANNELS = ["oms-public", "oms-local", "oms-platform-team",
                "oms-mr-approval", "oms-releases"]
_DEFAULTS = dict(
    enabled=True, poll_s=180, lookback_h=24, max_per_pass=10,
    owner_handle="edudorov",
    chatzone=dict(enabled=True, channels=list(_CZ_CHANNELS),
                  mention_only_in=["oms-public"], poll_s=300),
    jit=True, jit_jql=("assignee = currentUser() AND resolution = Unresolved "
                       "ORDER BY updated DESC"), jit_limit=50,
    calendar=True,
    calendar_days=7,
)


def config() -> dict:
    """Настройки коллектора из ключа «inbox» settings.json; сбой чтения
    настроек не должен убить цикл — отдаём дефолты."""
    cfg = dict(_DEFAULTS)
    try:
        raw = read_settings().get(_SETTINGS_KEY)
    except Exception:
        return cfg
    if isinstance(raw, dict):
        if isinstance(raw.get("enabled"), bool):
            cfg["enabled"] = raw["enabled"]
        try:
            cfg["poll_s"] = max(60, min(900, int(raw.get("poll_s") or cfg["poll_s"])))
        except (TypeError, ValueError):
            pass
        try:
            cfg["lookback_h"] = max(1, min(168, int(raw.get("lookback_h") or cfg["lookback_h"])))
        except (TypeError, ValueError):
            pass
        try:
            cfg["max_per_pass"] = max(1, min(50, int(raw.get("max_per_pass") or cfg["max_per_pass"])))
        except (TypeError, ValueError):
            pass
        if isinstance(raw.get("owner_handle"), str) and raw["owner_handle"].strip():
            cfg["owner_handle"] = raw["owner_handle"].strip().lstrip("@")
        cfg["jit"] = raw.get("jit", True) is not False
        # JIT-выборка настраивается (уточнение владельца 03.12: «почему
        # только 6 задач»): по умолчанию все нерешённые на владельце,
        # не только обновлённые за окно.
        if isinstance(raw.get("jit_jql"), str) and raw["jit_jql"].strip():
            cfg["jit_jql"] = raw["jit_jql"].strip()[:500]
        try:
            cfg["jit_limit"] = max(1, min(200, int(raw.get("jit_limit")
                                                   or cfg["jit_limit"])))
        except (TypeError, ValueError):
            pass
        cfg["calendar"] = raw.get("calendar", True) is not False
        try:
            cfg["calendar_days"] = max(
                1, min(30, int(raw.get("calendar_days") or cfg["calendar_days"])))
        except (TypeError, ValueError):
            pass
        cz = raw.get("chatzone")
        if isinstance(cz, dict):
            merged = dict(cfg["chatzone"])
            if isinstance(cz.get("enabled"), bool):
                merged["enabled"] = cz["enabled"]
            if isinstance(cz.get("channels"), list):
                channels = [str(c).strip().lstrip("~") for c in cz["channels"] if str(c).strip()]
                if channels:
                    merged["channels"] = channels
            if isinstance(cz.get("mention_only_in"), list):
                merged["mention_only_in"] = [
                    str(c).strip().lstrip("~") for c in cz["mention_only_in"]
                    if str(c).strip()]
            try:
                merged["poll_s"] = max(60, min(900, int(cz.get("poll_s") or merged["poll_s"])))
            except (TypeError, ValueError):
                pass
            cfg["chatzone"] = merged
    return cfg


def _parse_date(value: str) -> datetime | None:
    raw = str(value or "").strip()
    if raw.endswith(" UTC"):  # формат JIT: «2026-12-03 13:23:41 UTC»
        raw = raw[:-4] + "+00:00"
    try:
        dt = datetime.fromisoformat(raw.replace("Z", "+00:00"))
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


def _accounts() -> list[dict]:
    """Exchange-аккаунты-источники: галочка «собирать» + пароль приложения."""
    return [a for a in email_mod._accounts()
            if a.get("collect") and a.get("provider") in _EWS_PROVIDERS
            and a.get("password") and a.get("ews_url")]


def _watermark() -> datetime | None:
    for rec in inbox.get_sources():
        if rec.get("source") == _SOURCE and rec.get("watermark"):
            return _parse_date(rec["watermark"])
    return None


def _external_id(row: dict) -> str:
    mid = (row.get("message_id") or "").strip()
    if mid:
        return mid
    return "ews-" + hashlib.sha256(str(row.get("uid") or "").encode()).hexdigest()[:24]


def _ingest_row(row: dict, account: str = "") -> bool:
    """Одно письмо в Inbox; возвращает True, если создан новый элемент.
    Письмо без даты не берём — не с чем сверять watermark."""
    received = _parse_date(row.get("date") or "")
    if received is None:
        return False
    payload = dict(
        source=_SOURCE,
        external_id=_external_id(row),
        title=(row.get("subject") or "").strip()[:250] or "(без темы)",
        text=(row.get("body") or "")[:_MAX_TEXT],
        sender=row.get("from_addr") or row.get("from_name") or "",
        received_at=received.isoformat(),
        scope="work",
        thread_ref=(row.get("thread_id") or "")[:300],
        account=account,
    )
    result = inbox.ingest(payload, actor="collector")
    return bool(result.get("created"))


def poll_once(cfg: dict | None = None) -> dict:
    """Один проход по всем collect-Exchange-аккаунтам. Возвращает счётчики
    (для тестов и лога)."""
    cfg = cfg or config()
    stats = {"accounts": 0, "fetched": 0, "ingested": 0, "duplicates": 0,
             "skipped_old": 0, "rejected": 0, "errors": 0}
    if not cfg.get("enabled", True):
        return stats
    accounts = _accounts()
    watermark = _watermark()
    if watermark is None:
        watermark = datetime.now(timezone.utc) - timedelta(hours=cfg["lookback_h"])
    for acc in accounts:
        stats["accounts"] += 1
        name = str(acc.get("name") or acc.get("login") or "")
        try:
            rows, _missed = exchange_mail.messages(acc, "INBOX", 20, include_body=True)
        except Exception as ex:
            stats["errors"] += 1
            try:
                inbox.set_source_status(_SOURCE, ok=False,
                                        error="%s: %s" % (type(ex).__name__, str(ex)[:200]))
            except ValueError:
                pass
            continue
        stats["fetched"] += len(rows)
        # старые сначала: watermark двигаем к последнему ingest-нутому —
        # остаток сверх max_per_pass доберётся следующим проходом
        fresh = sorted((r for r in rows
                        if (d := _parse_date(r["date"] or "")) and d > watermark),
                       key=lambda r: _parse_date(r["date"]))
        stats["skipped_old"] += len(rows) - len(fresh)
        ingested = 0
        last = watermark
        for row in fresh[:cfg["max_per_pass"]]:
            try:
                if _ingest_row(row, name):
                    stats["ingested"] += 1
                else:
                    stats["duplicates"] += 1
            except ValueError:
                # контролируемый отказ ingest (валидация/лимит) — не валим пасс
                stats["rejected"] += 1
                continue
            ingested += 1
            last = _parse_date(row["date"])
        if ingested:
            try:
                inbox.set_source_status(_SOURCE, ok=True, watermark=last.isoformat())
            except ValueError:
                pass
        elif not stats["errors"]:
            try:
                inbox.set_source_status(_SOURCE, ok=True)
            except ValueError:
                pass
    return stats


# --- чатзон (этап 2): MCP get_channel_posts по белому списку ---------------------

def _source_watermark(source: str) -> datetime | None:
    for rec in inbox.get_sources():
        if rec.get("source") == source and rec.get("watermark"):
            return _parse_date(rec["watermark"])
    return None


def _mcp_json(result: dict) -> dict | list:
    """Результат mcp.call → структура: bridge кладёт JSON в text
    (chatzone/jit отдают JSON-строку); иначе structuredContent из raw."""
    if not isinstance(result, dict):
        return {}
    for candidate in (result.get("text"), (result.get("raw") or {}).get("structuredContent")):
        if isinstance(candidate, (dict, list)):
            return candidate
        if isinstance(candidate, str) and candidate.strip():
            try:
                parsed = json.loads(candidate)
                if isinstance(parsed, (dict, list)):
                    return parsed
            except ValueError:
                pass
    return {}


def _cz_posts(channel: str) -> list[dict]:
    from server import mcp as mcp_mod
    result = mcp_mod.call("chatzone", "get_channel_posts",
                          {"channel": channel}, timeout_s=30)
    if not result.get("ok"):
        raise RuntimeError("chatzone get_channel_posts: not ok")
    data = _mcp_json(result)
    posts = data.get("posts") if isinstance(data, dict) else data
    return [p for p in posts if isinstance(p, dict)] if isinstance(posts, list) else []


def _cz_identity() -> dict:
    """Кто владелец в чатзоне: id и username из whoami (для фильтра
    «треды с моим участием» и упоминаний). Сбой — пустая карта: фильтр
    тогда работает только по username из настроек."""
    from server import mcp as mcp_mod
    result = mcp_mod.call("chatzone", "whoami", {}, timeout_s=15)
    if not result.get("ok"):
        raise RuntimeError("chatzone whoami: not ok")
    user = (_mcp_json(result) or {}).get("user") or {}
    return dict(user_id=str(user.get("id") or ""),
                username=str(user.get("username") or ""))


def _ingest_post(post: dict, channel: str) -> bool:
    """Один пост/тред в Inbox. Дедуп по id поста; content_version «1» —
    тред не переingest'ится на каждый новый ответ (ограничение v1)."""
    created = _parse_date(post.get("create_at") or "")
    if created is None:
        return False
    message = str(post.get("message") or "").strip()
    payload = dict(
        source=_SOURCE_CZ,
        external_id=str(post.get("id") or "").strip(),
        title=(message[:120] or "(без текста)") + " · ~" + channel,
        text=message[:_MAX_TEXT],
        sender=str(post.get("author_id") or "")[:300],
        received_at=created.isoformat(),
        scope="work",
        thread_ref=str(post.get("id") or "")[:300],
        channel=channel,
    )
    result = inbox.ingest(payload, actor="collector")
    return bool(result.get("created"))


def poll_chatzone(cfg: dict | None = None) -> dict:
    """Один проход по белому списку каналов. Правила (апрув владельца
    03.12 15:47): канал из mention_only_in — только посты с упоминанием
    @<username> и треды с участием владельца (автор = whoami id)."""
    cfg = cfg or config()
    stats = {"channels": 0, "fetched": 0, "ingested": 0, "duplicates": 0,
             "filtered": 0, "errors": 0}
    cz = cfg.get("chatzone") or {}
    channels = [c for c in (cz.get("channels") or []) if c]
    if not cz.get("enabled", True) or not channels:
        return stats
    mention_only = set(cz.get("mention_only_in") or [])
    handle = str(cfg.get("owner_handle") or "").strip()
    identity = dict(user_id="", username=handle)
    if mention_only:
        try:
            identity = _cz_identity() or identity
        except Exception:
            pass
    own_id, username = identity.get("user_id", ""), identity.get("username", "")
    watermark = _source_watermark(_SOURCE_CZ)
    if watermark is None:
        watermark = datetime.now(timezone.utc) - timedelta(hours=cfg["lookback_h"])
    for channel in channels:
        stats["channels"] += 1
        try:
            posts = _cz_posts(channel)
        except Exception as ex:
            stats["errors"] += 1
            try:
                inbox.set_source_status(_SOURCE_CZ, ok=False,
                                        error="%s: %s" % (type(ex).__name__, str(ex)[:200]))
            except ValueError:
                pass
            continue
        stats["fetched"] += len(posts)
        # старые сначала: watermark двигаем к последнему успешно
        # обработанному посту — упавший (ValueError) не потеряется
        posts = sorted((p for p in posts
                        if (d := _parse_date(p.get("create_at") or ""))
                        and d > watermark),
                       key=lambda p: _parse_date(p.get("create_at") or ""))
        ingested = 0
        last = watermark
        for post in posts:
            created = _parse_date(post.get("create_at") or "")
            if channel in mention_only:
                author = str(post.get("author_id") or "")
                message = str(post.get("message") or "")
                mentioned = bool(username) and \
                    ("@" + username.lower() in message.lower())
                own_thread = bool(own_id) and author == own_id
                if not (mentioned or own_thread):
                    stats["filtered"] += 1
                    continue
            try:
                if _ingest_post(post, channel):
                    stats["ingested"] += 1
                else:
                    stats["duplicates"] += 1
            except ValueError:
                stats["errors"] += 1
                continue
            ingested += 1
            last = created
        if ingested:
            try:
                inbox.set_source_status(_SOURCE_CZ, ok=True,
                                        watermark=last.isoformat())
            except ValueError:
                pass
        elif not stats["errors"]:
            try:
                inbox.set_source_status(_SOURCE_CZ, ok=True)
            except ValueError:
                pass
    return stats


# --- JIT (этап 2б): задачи OMS на владельце ---------------------------------------

# Уточнение владельца 03.12 («почему только 6 задач?»): прежний JQL
# «updated >= -7d» показывал только тронутые за неделю. Дефолт — все
# нерешённые задачи на владельце; JQL и лимит настраиваются в settings
# (ключ inbox: jit_jql, jit_limit) через UI «Входящие → Настройки».
_JIRA_JQL = ("assignee = currentUser() AND resolution = Unresolved "
             "ORDER BY updated DESC")
_JIRA_LIMIT = 50


def _jira_issues() -> list[dict]:
    from server import mcp as mcp_mod
    cfg = config()
    jql = str(cfg.get("jit_jql") or _JIRA_JQL)
    try:
        limit = int(cfg.get("jit_limit") or _JIRA_LIMIT)
    except (TypeError, ValueError):
        limit = _JIRA_LIMIT
    result = mcp_mod.call("jit", "jira_search",
                          {"jql": jql, "limit": limit}, timeout_s=45)
    if not result.get("ok"):
        raise RuntimeError("jit jira_search: not ok")
    data = _mcp_json(result)
    issues = data.get("issues") if isinstance(data, dict) else data
    return [i for i in issues if isinstance(i, dict)] if isinstance(issues, list) else []


def _jira_field(issue: dict, *names: str):
    """Поле тикета: у jit jira_search ответ плоский (key, summary…),
    у «классического» Jira REST — вложенный fields."""
    for name in names:
        if issue.get(name) is not None:
            return issue[name]
    fields = issue.get("fields") or {}
    for name in names:
        if isinstance(fields, dict) and fields.get(name) is not None:
            return fields.get(name)
    return None


def _ingest_issue(issue: dict) -> bool:
    key = str(issue.get("key") or "").strip()
    if not key:
        return False
    updated = _jira_field(issue, "updated")
    when = _parse_date(str(updated or ""))
    summary = str(_jira_field(issue, "summary") or "").strip() or "(без темы)"
    status = ""
    status_field = _jira_field(issue, "status")
    if isinstance(status_field, dict):
        status = str(status_field.get("name") or "")
    reporter = _jira_field(issue, "reporter")
    sender = ""
    if isinstance(reporter, dict):
        sender = str(reporter.get("name") or reporter.get("displayName") or "")
    elif reporter:
        sender = str(reporter)
    payload = dict(
        source=_SOURCE_JIRA,
        external_id=key,
        content_version=str(updated or "1"),
        title="%s: %s" % (key, summary[:200]),
        text=("%s\n\nСтатус: %s\n%s" % (
            summary, status or "-",
            str(_jira_field(issue, "description") or "")))[:_MAX_TEXT],
        sender=sender[:300],
        received_at=(when or datetime.now(timezone.utc)).isoformat(),
        scope="work",
    )
    result = inbox.ingest(payload, actor="collector")
    return bool(result.get("created"))


def poll_jira(cfg: dict | None = None) -> dict:
    cfg = cfg or config()
    stats = {"fetched": 0, "ingested": 0, "duplicates": 0, "errors": 0}
    if not cfg.get("jit", True):
        return stats
    try:
        issues = _jira_issues()
    except Exception as ex:
        stats["errors"] += 1
        try:
            inbox.set_source_status(_SOURCE_JIRA, ok=False,
                                    error="%s: %s" % (type(ex).__name__, str(ex)[:200]))
        except ValueError:
            pass
        return stats
    stats["fetched"] = len(issues)
    ingested = 0
    for issue in issues:
        try:
            if _ingest_issue(issue):
                stats["ingested"] += 1
            else:
                stats["duplicates"] += 1
        except ValueError:
            stats["errors"] += 1
            continue
        ingested += 1
    try:
        if ingested:
            inbox.set_source_status(_SOURCE_JIRA, ok=True,
                                    watermark=datetime.now(timezone.utc).isoformat())
        else:
            inbox.set_source_status(_SOURCE_JIRA, ok=True)
    except ValueError:
        pass
    return stats


# --- календарь (этап 4): EWS CalendarFolder у collect-аккаунтов -------------------

def _cal_external_id(event: dict) -> str:
    raw = "%s|%s" % (event.get("uid") or "", event.get("start") or "")
    return "cal-" + hashlib.sha256(raw.encode()).hexdigest()[:24]


def _ingest_event(event: dict, account_name: str) -> bool:
    start = _parse_date(event.get("start") or "")
    if start is None:
        return False
    end = _parse_date(event.get("end") or "")
    subject = str(event.get("subject") or "").strip() or "(без названия)"
    lines = ["Начало: %s" % start.isoformat()]
    if end:
        lines.append("Окончание: %s" % end.isoformat())
    if event.get("location"):
        lines.append("Место: %s" % event["location"])
    if event.get("organizer"):
        lines.append("Организатор: %s" % event["organizer"])
    payload = dict(
        source=_SOURCE_CAL,
        external_id=_cal_external_id(event),
        title=subject[:250],
        text="\n".join(lines)[:_MAX_TEXT],
        sender=str(event.get("organizer") or "")[:300],
        received_at=start.isoformat(),
        scope="work",
        account=account_name,
    )
    result = inbox.ingest(payload, actor="collector")
    return bool(result.get("created"))


def poll_calendar(cfg: dict | None = None) -> dict:
    cfg = cfg or config()
    stats = {"accounts": 0, "fetched": 0, "ingested": 0, "duplicates": 0,
             "errors": 0}
    if not cfg.get("calendar", True):
        return stats
    for acc in _accounts():
        stats["accounts"] += 1
        name = str(acc.get("name") or acc.get("login") or "")
        try:
            events = exchange_mail.calendar_events(acc, cfg.get("calendar_days", 7))
        except Exception as ex:
            stats["errors"] += 1
            try:
                inbox.set_source_status(_SOURCE_CAL, ok=False,
                                        error="%s: %s" % (type(ex).__name__, str(ex)[:200]))
            except ValueError:
                pass
            continue
        stats["fetched"] += len(events)
        ingested = 0
        for event in events:
            try:
                if _ingest_event(event, name):
                    stats["ingested"] += 1
                else:
                    stats["duplicates"] += 1
            except ValueError:
                stats["errors"] += 1
                continue
            ingested += 1
        if ingested or not stats["errors"]:
            try:
                inbox.set_source_status(_SOURCE_CAL, ok=True,
                                        watermark=datetime.now(timezone.utc).isoformat())
            except ValueError:
                pass
    return stats


async def _loop() -> None:
    lg = logging.getLogger("uvicorn")
    next_run = {"chatzone": 0.0, "jira": 0.0, "calendar": 0.0}
    while True:
        cfg = dict(_DEFAULTS)
        try:
            cfg = config()
            if cfg["enabled"]:
                now = asyncio.get_event_loop().time()
                st = await asyncio.to_thread(poll_once, cfg)
                if st.get("ingested") or st.get("errors"):
                    lg.info("inbox collector: письма %s, новые %s, ошибок %s",
                            st["fetched"], st["ingested"], st["errors"])
                cz_cfg = cfg.get("chatzone") or {}
                cz_poll_s = max(60, int(cz_cfg.get("poll_s") or 300))
                if cz_cfg.get("enabled", True) and now >= next_run["chatzone"]:
                    next_run["chatzone"] = now + cz_poll_s
                    cz = await asyncio.to_thread(poll_chatzone, cfg)
                    if cz.get("ingested") or cz.get("errors"):
                        lg.info("inbox collector chatzone: постов %s, новых %s, ошибок %s",
                                cz["fetched"], cz["ingested"], cz["errors"])
                if cfg.get("jit", True) and now >= next_run["jira"]:
                    next_run["jira"] = now + cfg["poll_s"]
                    jr = await asyncio.to_thread(poll_jira, cfg)
                    if jr.get("ingested") or jr.get("errors"):
                        lg.info("inbox collector jit: тикетов %s, новых %s, ошибок %s",
                                jr["fetched"], jr["ingested"], jr["errors"])
                if cfg.get("calendar", True) and now >= next_run["calendar"]:
                    next_run["calendar"] = now + 6 * cfg["poll_s"]
                    cal = await asyncio.to_thread(poll_calendar, cfg)
                    if cal.get("ingested") or cal.get("errors"):
                        lg.info("inbox collector calendar: событий %s, новых %s, ошибок %s",
                                cal["fetched"], cal["ingested"], cal["errors"])
        except Exception as ex:
            lg.warning("inbox collector loop: %s: %s",
                       type(ex).__name__, str(ex)[:200])
        await asyncio.sleep(cfg.get("poll_s", 180))


def start() -> None:
    """Вызывается из main._lifespan рядом с email_mod.start_poller()."""
    if "poll" not in _POLL_TASK:
        _POLL_TASK["poll"] = asyncio.create_task(_loop())


def stop() -> None:
    """Отмена петли при остановке сервера (как email.stop_poller)."""
    t = _POLL_TASK.pop("poll", None)
    if t:
        t.cancel()
