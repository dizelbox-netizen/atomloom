"""Коллектор «живых входящих» в универсальный Inbox (T2916, этапы 1–2, 4).

Фоновая петля опрашивает источники и кладёт новые события в универсальный
Inbox (server/inbox.py, T1507):

- почта: Exchange-аккаунты с галочкой «собирать» (collect=true) через
  готовый exchange_mail (EWS, только чтение — FindItem/GetItem);
- чатзон: личные диалоги, точные упоминания во всех доступных тредах
  и get_channel_posts по выбранным каналам. Для каналов из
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
edudorov), chatzone {enabled, channels, mention_only_in, direct_messages, mentions, poll_s (20–900)}, jit,
jit_jql, jit_limit, calendar, calendar_days (дефолт 7).

Graph-аккаунты (microsoft365) не опрашиваются: их токен-флоу живёт в
API-ручках email.py; рабочий ящик — EWS.
"""
from __future__ import annotations

import asyncio
import hashlib
import json
import logging
import re
import time
from datetime import datetime, timedelta, timezone

from server import exchange_mail, inbox, inbox_chatzone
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
_cz_wakeup = None
_CZ_CHANNELS = ["oms-public", "oms-local", "oms-platform-team",
                "oms-mr-approval", "oms-releases"]
_DEFAULTS = dict(
    enabled=True, poll_s=180, lookback_h=24, max_per_pass=10,
    owner_handle="edudorov",
    chatzone=dict(enabled=True, channels=list(_CZ_CHANNELS),
                  mention_only_in=["oms-public"], direct_messages=True, mentions=True, poll_s=300),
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
            for key in ("enabled", "direct_messages", "mentions"):
                if isinstance(cz.get(key), bool):
                    merged[key] = cz[key]
            if isinstance(cz.get("channels"), list):
                channels = [str(c).strip().lstrip("~") for c in cz["channels"] if str(c).strip()]
                merged["channels"] = channels
            if isinstance(cz.get("mention_only_in"), list):
                merged["mention_only_in"] = [
                    str(c).strip().lstrip("~") for c in cz["mention_only_in"]
                    if str(c).strip()]
            try:
                merged["poll_s"] = max(20, min(900, int(cz.get("poll_s") or merged["poll_s"])))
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
        # Правила проверяют текст до обрезки для хранения в карточке.
        text=_email_clean_text(row.get("body") or "")[:inbox._MAX_INGEST_TEXT],
        sender=row.get("from_addr") or row.get("from_name") or "",
        received_at=received.isoformat(),
        scope="work",
        thread_ref=(row.get("thread_id") or "")[:300],
        account=account,
    )
    return _deliver(payload)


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


# --- Чатзон: каналы, директ и упоминания ---------------------------------------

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


def _cz_read(tool: str, arguments: dict) -> dict | list:
    from server import mcp as mcp_mod
    # Иногда Чатзон снова отвечает 429 через указанную им секунду.
    # Повторяем только чтение, с растущим интервалом и общим лимитом
    # ожидания. Длинную паузу обработает следующий проход коллектора.
    remaining = 60
    for attempt in range(3):
        try:
            result = mcp_mod.call("chatzone", tool, arguments, timeout_s=30)
            break
        except mcp_mod.MCPError as ex:
            if attempt == 2 or not re.search(r"HTTP (?:Error )?429\b", str(ex)):
                raise
            retry = re.search(r"Retry-After:\s*(\d+)", str(ex), re.IGNORECASE)
            delay = max(4 ** attempt, int(retry.group(1)) if retry else 60)
            if delay > remaining:
                raise
            time.sleep(delay)
            remaining -= delay
    if not result.get("ok"):
        raise RuntimeError("chatzone " + tool + ": not ok")
    return _mcp_json(result)


def _cz_posts(channel: str) -> list[dict]:
    data = _cz_read("get_channel_posts", {"channel": channel, "limit": 30})
    posts = data.get("posts") if isinstance(data, dict) else data
    if not isinstance(posts, list):
        return []
    if isinstance(data, dict) and data.get("channel_id"):
        return [dict(p, channel_id=data["channel_id"], channel_type="open")
                for p in posts if isinstance(p, dict)]
    return [p for p in posts if isinstance(p, dict)]


def _cz_identity() -> dict:
    """Кто владелец в чатзоне: id и username из whoami (для фильтра
    «треды с моим участием» и упоминаний). Сбой — пустая карта: фильтр
    тогда работает только по username из настроек."""
    from server import mcp as mcp_mod
    result = mcp_mod.call("chatzone", "whoami", {}, timeout_s=15)
    if not result.get("ok"):
        raise RuntimeError("chatzone whoami: not ok")
    data = _mcp_json(result)
    user = data.get("user") or {}
    return dict(user_id=str(user.get("id") or ""),
                username=str(user.get("username") or ""),
                self_dm_channel_id=str(data.get("self_dm_channel_id") or ""))


# Посты ботов (MR-approval и др.) несут markdown-экранирование (\\[тег\\])
# и автолинки <https://...>; в карточке это выглядит «псевдоэкранированным»
# (уточнение владельца 03.12, T2916) — чистим при сборе.
_CZ_ESCAPE_RE = re.compile(r"\\([\\`*_{}\[\]()#+\-.!<>])")
_CZ_AUTOLINK_RE = re.compile(r"<(https?://[^>\s]+)>")


def _cz_clean_text(message: str) -> str:
    """Снятие markdown-экранирования и распаковка автолинков <url>."""
    cleaned = _CZ_AUTOLINK_RE.sub(r"\1", message)
    return _CZ_ESCAPE_RE.sub(r"\1", cleaned)


def _cz_title(message: str) -> str:
    """Кандидат в заголовок: первая содержательная строка поста без URL
    (строка-ссылка пропускается, URL внутри строки отрезается)."""
    for raw in message.splitlines():
        line = raw.strip()
        if not line:
            continue
        if re.fullmatch(r"<https?://\S+>|https?://\S+", line):
            continue
        line = re.sub(r"<?https?://\S*>?", "", line).strip()
        if line:
            return _CZ_ESCAPE_RE.sub(r"\1", line)[:120]
    return inbox_chatzone.link_title(message) or "(без текста)"


# --- чистка текста письма (уточнение владельца 03.12 19:33, T2916) ---------------
# Exchange отдаёт Text-версию HTML-письма: картинки-логотипы превращаются
# в `[logo]<url>`, ссылки — в `[текст]<url>`, UTM-трекинг остаётся в URL.
# Чистим при сборе; те же правила в рендере фронта (cleanEmailText) —
# для уже собранных писем.

_E_MD_LINK_RE = re.compile(r"\[([^\[\]\n]*)\][ \t]*<((?:https?://)[^>\s]+)>")
_E_AUTOLINK_RE = re.compile(r"<((?:https?://)[^>\s]+)>")
# иконко-подобный токен/метка письма: логотипы, icon-*, *.png, [hand-*],
# одиночные значки [✓]/[✖] — мусор HTML-письма, а не текст; текстовые
# скобки ([GitLab], [MSSQL], [core]) сохраняются
_E_ICON_INNER = (
    r"[^\]\n]*(?:logo|icon|avatar)[^\]\n]*"
    r"|hand-[^\]\n]*"
    r"|[^\]\n]*\.(?:png|jpe?g|gif)"
    r"|[\u2713\u2716\u2714\u2715]+"
    r"|image[^\]\n]*|img[^\]\n]*")
_E_IMG_TOKEN_RE = re.compile(r"\[(?:%s)\]" % _E_ICON_INNER, re.IGNORECASE)
_UTM_RE = re.compile(r"^(?:utm_[a-z_]+|mc_[a-z]+)=", re.IGNORECASE)
_ALT_IMAGE_RE = re.compile(r"^(?:%s)$" % _E_ICON_INNER, re.IGNORECASE)


def _strip_utm(url: str) -> str:
    base, marker, fragment = url.partition("#")
    path, _, query = base.partition("?")
    kept = [pair for pair in query.split("&") if pair and not _UTM_RE.match(pair)]
    return path + ("?" + "&".join(kept) if kept else "") + marker + fragment


def _email_clean_text(text: str) -> str:
    """Текст письма без трекинга: `[текст]<url>` превращается в `[текст](url)`
    (кликабельная ссылка во фронте), ссылки-картинки (`[logo]<url>`, `[logo]`)
    отбрасываются, UTM-параметры вырезаются, пустые строки схлопываются."""
    if not text:
        return ""

    def repl(match: re.Match) -> str:
        label = match.group(1).strip()
        url = _strip_utm(match.group(2))
        if _ALT_IMAGE_RE.match(label):
            return ""
        return "[%s](%s)" % (label, url)

    cleaned = _E_MD_LINK_RE.sub(repl, text)
    # Удаляем аватары до обрамления строки в Markdown. Иначе удаление
    # «[[Avatar]» захватывает открывающую скобку ссылки с именем автора.
    cleaned = _E_IMG_TOKEN_RE.sub("", cleaned)

    # строка вида «Текст ссылки<url>» (теги перед ссылкой, как в рассылках
    # Ozon) — текст до URL становится меткой кликабельной ссылки
    cleaned = re.sub(
        r"^(.+?)[ \t]*<((?:https?://)[^>\s]+)>[ \t]*$",
        lambda m: "[%s](%s)" % (m.group(1).strip(), _strip_utm(m.group(2)))
        if "http" not in m.group(1) else m.group(0),
        cleaned, flags=re.MULTILINE)

    # Ссылки посередине строки не должны склеиваться с именем или номером.
    cleaned = _E_AUTOLINK_RE.sub(
        lambda m: (" " if m.start() and m.string[m.start() - 1].isalnum() else "")
        + _strip_utm(m.group(1)), cleaned)
    cleaned = re.sub(r"\n{3,}", "\n\n", cleaned)
    return cleaned.strip()


def post_payload(post: dict, channel: str) -> dict | None:
    """Нормализация одинакова при сборе и проверке ссылки. Ничего не записывает."""
    created = _parse_date(post.get("create_at") or "")
    if created is None:
        return None
    message = str(post.get("message") or "").strip()
    kind = post.get("channel_type") or "open"
    personal = kind in ("direct", "group")
    title = "Вложение" if not message and post.get("files") else _cz_title(message)
    return dict(
        source=_SOURCE_CZ,
        external_id=str(post.get("id") or "").strip(),
        title=title if personal else title + " · ~" + channel,
        text=_cz_clean_text(message)[:_MAX_TEXT],
        sender=str(post.get("author_id") or "")[:300],
        received_at=created.isoformat(),
        scope="personal" if personal else "work",
        thread_ref=str(post.get("root_id") or post.get("id") or "")[:300],
        channel=channel,
        channel_id=str(post.get("channel_id") or ""),
        channel_type=kind,
        is_mention=bool(post.get("is_mention")),
        author_name=str(post.get("author_name") or "")[:120],
    )


def _ingest_post(post: dict, channel: str) -> bool:
    """Сохраняем пост и корень для ответа. Директ группируем при чтении очереди."""
    payload = post_payload(post, channel)
    return _deliver(payload) if payload else False


def _deliver(payload):
    result = inbox.ingest(payload, actor="collector")
    entry = result["item"]
    if (result.get("created") or (entry.get("history") and entry["history"][0].get("by") == "collector"
            and entry.get("sender") == payload["sender"] and entry.get("channel_id") == payload.get("channel_id")
            and entry.get("body") == payload["text"][:inbox._MAX_TEXT].strip() and entry.get("received_at") == payload["received_at"])):
        from server import inbox_automation
        inbox_automation.capture(entry)
    return bool(result.get("created"))


def _login_required(exc: Exception, stats: dict) -> bool:
    if not re.search(r"HTTP (?:Error )?401\b|\bno oauth token\b", str(exc), re.I):
        return False
    # The same gateway identity serves all feeds. Preserve every cursor.
    from server import gateway_auth
    stats["errors"] += 1
    inbox.set_source_status(_SOURCE_CZ, ok=False, error="ChatZone HTTP 401. Войдите в ChatZone заново.")
    gateway_auth.start(automatic=True)
    return True


def poll_chatzone(cfg: dict | None = None) -> dict:
    """Collect incoming DMs, mentions and configured channels with independent cursors."""
    cfg = cfg or config()
    stats = {"channels": 0, "fetched": 0, "ingested": 0, "duplicates": 0,
             "filtered": 0, "errors": 0, "direct": 0, "mentions": 0}
    cz = cfg.get("chatzone") or {}
    channels = [c for c in (cz.get("channels") or []) if c]
    feeds = [feed for feed, key in (("mentions", "mentions"), ("direct", "direct_messages"))
             if cz.get(key)]
    if not cfg.get("enabled", True) or not cz.get("enabled", True):
        return stats
    from server import inbox_automation
    watched = inbox_automation.active_channels()
    watched_ids = inbox_automation.watched_channel_ids()
    channels = list(dict.fromkeys([*channels, *sorted(watched)]))
    if not (channels or feeds or watched_ids):
        return stats
    mention_only = set(cz.get("mention_only_in") or [])
    handle = str(cfg.get("owner_handle") or "").strip().lstrip("@")
    identity = dict(user_id="", username=handle)
    feed_errors = []
    limited = False
    if mention_only or feeds or watched or watched_ids:
        try:
            identity = _cz_identity() or identity
        except Exception as ex:
            if _login_required(ex, stats):
                return stats
            limited = bool(re.search(r"HTTP (?:Error )?429\b", str(ex)))
        if feeds and not identity.get("user_id"):
            stats["errors"] += 1
            feed_errors.append("ChatZone HTTP 429" if limited else "ChatZone whoami")
    own_id, username = identity.get("user_id", ""), identity.get("username") or handle
    if own_id:
        for feed in feeds:
            try:
                inbox_chatzone.poll(
                    feed, identity=dict(identity, username=username),
                    now=datetime.now(timezone.utc), lookback_h=cfg["lookback_h"],
                    read=_cz_read, parse_date=_parse_date, ingest=_ingest_post, stats=stats)
            except Exception as ex:
                if _login_required(ex, stats):
                    return stats
                stats["errors"] += 1
                limited = bool(re.search(r"HTTP (?:Error )?429\b", str(ex)))
                label = "Упоминания" if feed == "mentions" else "Директ"
                feed_errors.append(label + " " + ("HTTP 429" if limited else type(ex).__name__))
                if limited:
                    break
    watermark = _source_watermark(_SOURCE_CZ)
    if watermark is None:
        watermark = datetime.now(timezone.utc) - timedelta(hours=cfg["lookback_h"])
    # У каналов общая граница выборки. Если один из них недоступен,
    # следующий проход должен охватить пропущенные сообщения в нём.
    source_error = ""
    last = watermark
    # Resolve IDs in batches, then poll by the same ID. A renamed channel
    # must not accidentally subscribe the owner to its namesake.
    for start in range(0, len(watched_ids), 30):
        if limited:
            break
        ids = watched_ids[start:start+30]
        try:
            found = _cz_read("find_channels", {"channel_ids": ids}).get("channels") or []
            if len(found) != len(ids) or {row["id"] for row in found} != set(ids):
                raise ValueError("ChatZone channel unavailable")
            for row in found:
                if row.get("type") in ("direct", "group"):
                    continue
                if row.get("is_archived") or row.get("type") not in ("open", "private") or not row.get("name"):
                    raise ValueError("ChatZone channel changed")
                if row["name"] not in watched:
                    channels.append(row)
        except Exception as ex:
            if _login_required(ex, stats):
                return stats
            stats["errors"] += 1
            source_error = "Каналы по ID " + type(ex).__name__
            limited = bool(re.search(r"HTTP (?:Error )?429\b", str(ex)))
    for channel in channels:
        if limited:
            break
        stats["channels"] += 1
        try:
            if isinstance(channel, dict) or channel in watched:
                info = channel if isinstance(channel, dict) else inbox_automation.channel(channel)
                def accept(post, name=info["name"]):
                    stats["fetched"] += 1
                    text = inbox_chatzone.message_text(post)
                    own = post.get("author_id") == own_id
                    match = inbox_chatzone.mentioned(text, username)
                    # An enabled rule explicitly watches this channel, including unmentioned posts.
                    created = _ingest_post(dict(post, message=text, is_mention=match and not own), name)
                    stats["ingested" if created else "duplicates"] += 1
                inbox_chatzone.poll_channel(
                    info, now=datetime.now(timezone.utc),
                    lookback_h=cfg["lookback_h"], read=_cz_read, parse_date=_parse_date, accept=accept)
                continue
            posts = _cz_posts(channel)
        except Exception as ex:
            if _login_required(ex, stats):
                return stats
            stats["errors"] += 1
            source_error = "Каналы " + type(ex).__name__
            if re.search(r"HTTP (?:Error )?429\b", str(ex)):
                source_error += " HTTP 429"
                # Лимит действует на клиента. Не повторяем ту же серию
                # запросов для каждого из оставшихся каналов.
                break
            continue
        stats["fetched"] += len(posts)
        # старые сначала: watermark двигаем к последнему успешно
        # обработанному посту — упавший (ValueError) не потеряется
        posts = sorted((p for p in posts
                        if (d := _parse_date(p.get("create_at") or ""))
                        and d > watermark),
                       key=lambda p: _parse_date(p.get("create_at") or ""))
        for post in posts:
            created = _parse_date(post.get("create_at") or "")
            author = str(post.get("author_id") or "")
            own_thread = bool(own_id) and author == own_id
            text = inbox_chatzone.message_text(post)
            mentioned = inbox_chatzone.mentioned(text, username)
            if channel in mention_only and not (mentioned or own_thread):
                stats["filtered"] += 1
                continue
            try:
                if _ingest_post(dict(post, message=text, is_mention=mentioned and not own_thread), channel):
                    stats["ingested"] += 1
                else:
                    stats["duplicates"] += 1
            except ValueError:
                stats["errors"] += 1
                continue
            last = max(last, created)
    error = ", ".join(filter(None, [source_error, *feed_errors]))
    inbox.set_source_status(
        _SOURCE_CZ, ok=not error, error=error, ingested=stats["ingested"],
        watermark=last.isoformat() if last > watermark and not source_error else "")
    return stats


def chatzone_thread(item_id: str, cursor: str = "", limit: int = 30) -> dict:
    """Полный тред чатзона для карточки (уточнение владельца 03.12 19:33:
    «отображать полный тред сообщений с функцией подгрузить ещё»).
    MCP get_thread: корневой пост + ответы; имена авторов берём из
    participants (сырые id не показываем); next_cursor — следующая
    (более старая) страница ответов для «Подгрузить ещё»."""
    entry = inbox.get(item_id)
    if entry is None:
        raise LookupError(item_id)
    if entry.get("source") != _SOURCE_CZ:
        raise ValueError("элемент не из чатзона: source=%s" % entry.get("source"))
    thread_id = str(entry.get("thread_ref") or "").strip()
    if not thread_id:
        raise ValueError("у элемента нет треда")
    from server import mcp as mcp_mod
    arguments = dict(thread_id=thread_id, limit=max(1, min(30, int(limit))))
    if cursor:
        arguments["next"] = cursor.strip()
    result = mcp_mod.call("chatzone", "get_thread", arguments, timeout_s=30)
    if not result.get("ok"):
        raise RuntimeError("chatzone get_thread: not ok")
    data = _mcp_json(result)
    names = {}
    for person in (data.get("participants") or [] if isinstance(data, dict) else []):
        if isinstance(person, dict) and person.get("id"):
            names[str(person["id"])] = str(person.get("full_name")
                                            or person.get("username") or "")

    def _msg(post: dict) -> dict:
        when = _parse_date(str(post.get("create_at") or ""))
        author_id = str(post.get("author_id") or "")
        return dict(
            id=str(post.get("id") or ""),
            author=names.get(author_id, ""),
            at=when.isoformat() if when else "",
            text=_cz_clean_text(inbox_chatzone.message_text(post))[:_MAX_TEXT]
                 or ("Вложение" if post.get("files") else ""),
        )

    root = data.get("root_post") if isinstance(data, dict) else None
    replies = [ _msg(p) for p in (data.get("posts") or [])
                if isinstance(p, dict) ]
    try:
        reply_count = int(root.get("reply_count") or len(replies)) \
            if isinstance(root, dict) else len(replies)
    except (TypeError, ValueError):
        reply_count = len(replies)
    return dict(
        item_id=item_id,
        thread_id=thread_id,
        channel=str(entry.get("channel") or ""),
        reply_count=reply_count,
        root=_msg(root) if isinstance(root, dict) and root.get("id") else None,
        replies=replies,
        next_cursor=str((data or {}).get("next_cursor") or ""),
    )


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
    return _deliver(payload)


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
    return _deliver(payload)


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


def wake_chatzone():
    """After SSO, wake the existing collector instead of starting a second poll."""
    task = _POLL_TASK.get("chatzone")
    if task and not task.done() and _cz_wakeup is not None:
        task.get_loop().call_soon_threadsafe(_cz_wakeup.set)


def _cz_backoff_cap(interval: int) -> int:
    """Множитель паузы после сбоя: интервалы до 150 с удваивают паузу
    до капа 300 с, при 151–900 с множитель 1 — пауза не короче самого
    интервала."""
    return max(300 // max(int(interval), 1), 1)


async def _chatzone_loop(wakeup: asyncio.Event) -> None:
    lg = logging.getLogger("uvicorn")
    backoff = 1
    while True:
        wakeup.clear()
        interval = 300
        try:
            cfg = config()
            settings = cfg["chatzone"]
            interval = max(20, int(settings.get("poll_s") or 300))
            if cfg["enabled"] and settings.get("enabled", True):
                cz = await asyncio.to_thread(poll_chatzone, cfg)
                if cz.get("ingested") or cz.get("errors"):
                    lg.info("inbox collector chatzone: постов %s, новых %s, ошибок %s",
                            cz["fetched"], cz["ingested"], cz["errors"])
                # Короткий интервал не должен долбить API при сбое: чистый
                # проход сбрасывает бэкофф, ошибочный удваивает паузу до 300 с.
                backoff = (1 if not cz.get("errors")
                           else min(backoff * 2, _cz_backoff_cap(interval)))
        except Exception as ex:
            lg.warning("inbox collector chatzone: %s", type(ex).__name__)
            # Исключение прохода тоже наращивает паузу: устойчивый сбой
            # не должен повторяться каждые interval секунд.
            backoff = min(backoff * 2, _cz_backoff_cap(interval))
        try:
            await asyncio.wait_for(wakeup.wait(), timeout=interval * backoff)
        except asyncio.TimeoutError:
            pass


async def _loop() -> None:
    lg = logging.getLogger("uvicorn")
    next_run = {"jira": 0.0, "calendar": 0.0}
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
    global _cz_wakeup
    if "chatzone" not in _POLL_TASK:
        _cz_wakeup = asyncio.Event()
        _POLL_TASK["chatzone"] = asyncio.create_task(_chatzone_loop(_cz_wakeup))
    if "poll" not in _POLL_TASK:
        _POLL_TASK["poll"] = asyncio.create_task(_loop())
    if "automation" not in _POLL_TASK:
        from server import inbox_automation
        _POLL_TASK["automation"] = asyncio.create_task(inbox_automation.worker())


def stop() -> None:
    """Отмена петли при остановке сервера (как email.stop_poller)."""
    for name in ("poll", "chatzone", "automation"):
        t = _POLL_TASK.pop(name, None)
        if t:
            t.cancel()
