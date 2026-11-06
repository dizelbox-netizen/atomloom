"""Каналы уведомлений и управления: Telegram-бот + Email (T040).

Настройки — state/settings.json → секция "notify" (см. POST /api/settings/notify):
  notify.telegram: {enabled, bot_token, chat_id}
  notify.email: {enabled, imap_host, imap_port, imap_user, imap_pass, imap_folder,
                 smtp_host, smtp_port, smtp_user, smtp_pass, from_addr, allow_from}
Исходящие: уведомления о событиях задач (создание, done/blocked) — подписка на
_post_event (main.py). Входящие: команды управления ассистентом.
Формат команд (одинаков для Telegram и email):
  /list · /task <id> · /new <текст> · /note <id> <текст> ·
  /done <id> · /open <id> · /ping · "<ID>: <текст>" = note.
Команды выполняются через локальный HTTP API с агентом "telegram"/"email" —
аренды/статусы только через официальный цикл claim/release (правила AGENTS.md).
Секреты не логируются и не возвращаются веб-клиенту (см. settings._notify_view).
"""
from __future__ import annotations

import asyncio
import email as email_lib
import email.utils
import html
import imaplib
import json
import logging
import re
import smtplib
from email.header import decode_header, make_header
from email.mime.text import MIMEText

import httpx

from server import config, settings as settings_mod

log = logging.getLogger("notify")

AGENT_TG = "telegram"
AGENT_EMAIL = "email"
API = "http://127.0.0.1:8700"

_tasks: dict[str, asyncio.Task] = {}
_tg_offset = 0
_seen_mail: set[str] = set()


# --- конфиг -----------------------------------------------------------------

def _cfg() -> dict:
    try:
        data = settings_mod.read_settings()
    except Exception:
        return {}
    n = data.get("notify") or {}
    return {"telegram": n.get("telegram") or {}, "email": n.get("email") or {}}


def _tg_cfg() -> dict:
    c = _cfg().get("telegram") or {}
    return c if (c.get("enabled") and c.get("bot_token") and c.get("chat_id")) else {}


def _em_cfg() -> dict:
    c = _cfg().get("email") or {}
    # Автовывод хостов из домена логина (T002 24.10: владелец заполнил юзера и
    # пароль, но оставил hosts пустыми — не обязываем его знать imap.gmail.com)
    login = (c.get("imap_user") or "").strip().lower()
    dom = login.split("@")[-1] if "@" in login else ""
    if not c.get("imap_host"):
        if dom == "gmail.com" or dom == "googlemail.com":
            c["imap_host"], c["smtp_host"] = "imap.gmail.com", "smtp.gmail.com"
        elif dom in ("mail.ru", "inbox.ru", "bk.ru", "list.ru", "internet.ru"):
            c["imap_host"], c["smtp_host"] = "imap.mail.ru", "smtp.mail.ru"
        elif dom in ("yandex.ru", "ya.ru"):
            c["imap_host"], c["smtp_host"] = "imap.yandex.ru", "smtp.yandex.ru"
    if not c.get("smtp_user") and c.get("imap_user"):
        c["smtp_user"] = c["imap_user"]
    if c.get("enabled") and c.get("imap_host") and c.get("smtp_host") \
            and c.get("imap_user") and c.get("smtp_user"):
        return c
    # Фолбэк (T002 24.10): старая форма Notify может быть пустой, а аккаунт
    # заведён в новом разделе «Email» (email_accounts) — используем первый
    # аккаунт с правом отправки, чтобы «тест» и email_send работали без
    # дублирования настроек в двух местах.
    try:
        from server.email import _accounts
        for a in _accounts():
            if a.get("send") and a.get("imap_host") and a.get("smtp_host"):
                return {
                    "enabled": True,
                    "imap_host": a["imap_host"], "imap_port": a.get("imap_port") or 993,
                    "imap_user": a.get("login") or "", "imap_pass": a.get("password") or "",
                    "smtp_host": a["smtp_host"], "smtp_port": a.get("smtp_port") or 465,
                    "smtp_user": a.get("login") or "", "smtp_pass": a.get("password") or "",
                    "from_addr": a.get("login") or "",
                    "allow_from": c.get("allow_from") or "",
                    "poll_s": c.get("poll_s") or 60,
                    "recipients": c.get("recipients")
                                  or c.get("task_result_recipients") or "",
                }
    except Exception:
        pass
    return {}


# --- исходящие: telegram ------------------------------------------------------

def _esc(s: str) -> str:
    return html.escape(str(s or ""), quote=False)


async def tg_send(text: str) -> None:
    c = _tg_cfg()
    if not c:
        return
    try:
        async with httpx.AsyncClient(timeout=15) as cl:
            r = await cl.post(
                f"https://api.telegram.org/bot{c['bot_token']}/sendMessage",
                json={"chat_id": c["chat_id"], "text": text[:4000],
                      "parse_mode": "HTML", "disable_web_page_preview": True})
        if r.status_code >= 400:
            log.warning("telegram send: HTTP %s %s", r.status_code, r.text[:200])
    except Exception as e:
        log.warning("telegram send failed: %s", e)


# --- исходящие: email ---------------------------------------------------------

# Подпись автоматических писем (T243: владелец не должен гадать, «фейк» ли это).
_EMAIL_FOOTER = """

--
Письмо отправлено автоматически личным ассистентом (этот ящик). Ответ на него
с номером задачи в теме станет уточнением к задаче."""


def _strip_html(text: str) -> str:
    """Снять HTML-разметку уведомлений для текстового канала (<b>x</b> → x)."""
    import re as _re
    return _re.sub(r"</?[a-zA-Z][^>]*>", "", text or "")


def _em_send_sync(c: dict, subject: str, body: str) -> None:
    # T243 24.10: «фейковые письма». Две причины:
    #   (1) в plain-text письме уходил HTML-код уведомлений (<b>…</b>) —
    #       владелец видел сырую разметку и принимал письма за подделку;
    #   (2) письмо без явной подписи источника не отличимо от спама с чужого
    #       адреса. Фикс: теги снимаем, добавляем подпись-подписанта.
    body = _strip_html(body)
    msg = MIMEText(body + (_EMAIL_FOOTER if not body.endswith(_EMAIL_FOOTER.strip()) else ""),
                   "plain", "utf-8")
    msg["Subject"] = subject
    msg["From"] = c.get("smtp_user") or c.get("from") or ""
    msg["X-Assistant-Sent"] = "task-result"
    # тест/уведомления уходят владельцу: получатели из настроек («Куда слать
    # результат задачи»), а не себе обратно (баг 24.10: тест приходил на ящик
    # ассистента, владелец его не видел)
    msg["To"] = (c.get("to") or c.get("recipients")
                 or c.get("task_result_recipients")
                 or c.get("from") or c.get("smtp_user") or "")
    port = int(c.get("smtp_port") or 587)
    # 465 — implicit TLS (SMTP_SSL); обычный SMTP на 465 падает с
    # «Connection unexpectedly closed» (баг 24.10: письмо-результат не уходило)
    if port == 465:
        s = smtplib.SMTP_SSL(c["smtp_host"], port, timeout=20)
    else:
        s = smtplib.SMTP(c["smtp_host"], port, timeout=20)
    with s:
        if port != 465:
            s.starttls()
        if c.get("smtp_pass"):
            s.login(c["smtp_user"], c["smtp_pass"])
        s.send_message(msg)


async def email_send(subject: str, body: str) -> None:
    c = _em_cfg()
    if not c:
        return
    try:
        await asyncio.to_thread(_em_send_sync, c, subject, body)
    except Exception as e:
        log.warning("email send failed: %s", e)


async def notify_all(text: str, subject: str = "Ассистент") -> None:
    await asyncio.gather(tg_send(text), email_send(subject, text))


# --- события задач ------------------------------------------------------------

def on_task_event(ev: dict) -> None:
    """Хук из main._post_event: уведомления о создании/завершении задач.
    Fire-and-forget: сбой канала не должен ломать API."""
    kind = ev.get("type") or ""
    tid = str(ev.get("task_id") or (ev.get("task") or {}).get("id") or "")
    try:
        loop = asyncio.get_running_loop()
    except RuntimeError:
        return
    if kind == "task:created":
        task = ev.get("task") or {}
        if task.get("source") in ("telegram", "email"):
            return  # петля: не уведомляем о задачах, созданных самими каналами
        # T243 24.10: «фейковые письма» с пустым ID («Задача <b></b>») и пустым
        # телом — события, в которых карточка ещё не дочитана (планировщик:
        # read_task между create и flush) или id потерян. Пустое уведомление
        # бессмысленно и пугает владельца — молча пропускаем.
        if not tid:
            return
        body_txt = task.get("body") or task.get("text") or ""
        if not body_txt.strip():
            return
        text = f"🆕 Задача <b>{_esc(tid)}</b> · {_esc((body_txt)[:180])}"
        loop.create_task(_safe(notify_all(text)))
    elif kind == "task:status":
        st = str(ev.get("status") or "")
        if st == "done":
            res = _esc(str(ev.get("result") or "")[:400])
            text = f"✅ <b>{_esc(tid)}</b> — задача решена\n{_esc(res)}"
            loop.create_task(_safe_send(text))
        elif st == "blocked":
            # T234 24.10: заблокированная задача = нужно участие владельца —
            # письмо с явной темой, иначе он не узнаёт, что задача ждёт его
            res = _esc(str(ev.get("result") or "")[:400])
            body = (f"⛔ Задача <b>{_esc(tid)}</b> заблокирована и ждёт вашего "
                    f"комментария.\n\nПричина:\n{res}\n\n"
                    f"Открыть задачу: панель «Чат задач» в веб-интерфейсе "
                    f"ассистента (задача {_esc(tid)}) — ответьте в чате задачи "
                    f"или пришлите письмо с её номером в теме.")
            loop.create_task(_safe(
                notify_all(body, subject=f"Ассистент ждёт вас: {tid} заблокирована")))


async def _safe(coro) -> None:
    try:
        await coro
    except Exception as e:
        log.warning("notify: %s", e)


# --- команды ------------------------------------------------------------------

async def _api(method: str, path: str, payload: dict | None = None) -> tuple[int, dict]:
    async with httpx.AsyncClient(timeout=20) as cl:
        r = await cl.request(method, API + path, json=payload)
        try:
            return r.status_code, r.json()
        except Exception:
            return r.status_code, {}


HELP = (
    "Команды ассистента:\n"
    "/list — открытые задачи\n"
    "/task <id> — статус задачи\n"
    "/new <текст> — создать задачу\n"
    "/note <id> <текст> — уточнение к задаче (вернёт её в работу)\n"
    "/done <id> — закрыть задачу\n"
    "/open <id> — вернуть в очередь\n"
    "\"<id>: <текст>\" — то же, что /note"
)


async def handle_command(text: str, agent: str) -> str:
    """Парсер команд (общий для Telegram и email)."""
    raw = (text or "").strip()
    if not raw:
        return HELP
    m = re.match(r"^/(\w+)(?:\s+(.*))?$", raw, re.S)
    cmd, arg = (m.group(1).lower(), (m.group(2) or "").strip()) if m else ("", raw)
    # «T0043: текст» / «2026-10-23-T001: текст» — уточнение к задаче.
    # \S+ вместо \w+: иначе «2026-10-23-T001» рубился до «2026-10-23»
    # (уточнение уходило несуществующей задаче, баг 23.10)
    m2 = re.match(r"^([A-Za-z]?\d{4}-\d{1,2}-\S+|T[\w-]+)\s*[:\-–]\s*(.+)$", raw, re.S)
    if not cmd and m2:
        cmd, arg = "note", f"{m2.group(1)} {m2.group(2)}"

    if cmd in ("start", "help", "ping"):
        return HELP if cmd != "ping" else "pong — ассистент на связи"

    if cmd == "list":
        st, tasks = await _api("GET", "/api/tasks")
        if st != 200:
            return f"ошибка API: {st}"
        open_t = [t for t in tasks if t.get("status") == "open"]
        prog = [t for t in tasks if t.get("status") == "in_progress"]
        lines = [f"Открытых: {len(open_t)} · в работе: {len(prog)}"]
        for t in (open_t + prog)[:10]:
            mark = "▶" if t.get("status") == "in_progress" else "·"
            lines.append(f"{mark} <b>{_esc(t['id'])}</b> [{t.get('priority')}] "
                         f"{_esc((t.get('body') or '')[:80])}")
        return "\n".join(lines)

    if cmd == "task":
        tid = (arg or "").strip().split()[0] if arg else ""
        st, t = await _api("GET", f"/api/tasks/{tid}")
        if st != 200:
            return f"задача {tid} не найдена"
        return (f"<b>{_esc(t['id'])}</b> · {t.get('status')} · "
                f"приоритет {t.get('priority')}\n"
                f"{_esc((t.get('body') or '')[:400])}\n"
                f"Итог: {_esc((t.get('result') or '—')[:400])}")

    if cmd == "new":
        if not arg:
            return "формат: /new <текст задачи>"
        st, t = await _api("POST", "/api/tasks", {"text": arg, "source": agent})
        if st != 200:
            return f"не создано: HTTP {st} {_esc(json.dumps(t)[:200])}"
        return f"🆕 создана задача <b>{_esc(t.get('id'))}</b>"

    if cmd == "note":
        m3 = re.match(r"^(\S+)\s+(.+)$", arg or "", re.S)
        if not m3:
            return "формат: /note <id> <текст>"
        tid, ntext = m3.group(1), m3.group(2)
        st, r = await _api("POST", f"/api/tasks/{tid}/note",
                           {"text": ntext, "resume": True})
        return ("✅ уточнение добавлено, задача возвращена в работу"
                if st == 200 else f"ошибка: HTTP {st}")

    if cmd == "done":
        tid = (arg or "").strip()
        st, t = await _api("POST", f"/api/tasks/{tid}/claim", {"agent": agent})
        if st != 200:
            return (f"задача {tid} в работе у другого агента — сначала /open {tid}"
                    if "занята" in json.dumps(t) else f"claim: HTTP {st}")
        await _api("POST", f"/api/tasks/{tid}/release",
                   {"agent": agent, "status": "done", "result": "закрыто владельцем из " + agent})
        return f"✅ {_esc(tid)} закрыта"

    if cmd == "open":
        tid = (arg or "").strip()
        st, t = await _api("GET", f"/api/tasks/{tid}")
        if st != 200:
            return f"задача {tid} не найдена"
        # чужая активная аренда — снимать нельзя (правила мультиагентности);
        # своя (telegram/email) или протухшая — claim перехватит её
        lease = (t.get("lease") or {})
        if lease and lease.get("agent") not in (AGENT_TG, AGENT_EMAIL):
            return (f"задача в работе у «{lease.get('agent')}» — подождите "
                    f"завершения (аренда до {lease.get('lease_until', '—')})")
        await _api("POST", f"/api/tasks/{tid}/claim", {"agent": agent})
        await _api("POST", f"/api/tasks/{tid}/release", {"agent": agent, "status": "open"})
        return f"↩ {_esc(tid)} возвращена в очередь"

    return f"не понял команду: {raw[:60]}\n{HELP}"


# --- telegram long-poll ---------------------------------------------------------

async def _tg_poll() -> None:
    global _tg_offset
    log.info("telegram poll: старт")
    while True:
        c = _tg_cfg()
        if not c:
            await asyncio.sleep(30)
            continue
        try:
            async with httpx.AsyncClient(timeout=40) as cl:
                r = await cl.get(f"https://api.telegram.org/bot{c['bot_token']}/getUpdates",
                                 params={"offset": _tg_offset, "timeout": 30,
                                         "allowed_updates": json.dumps(["message"])})
                data = r.json()
            for upd in data.get("result") or []:
                _tg_offset = max(_tg_offset, upd.get("update_id", 0) + 1)
                msg = upd.get("message") or {}
                chat = str((msg.get("chat") or {}).get("id") or "")
                if c.get("chat_id") and chat != str(c["chat_id"]):
                    continue  # только доверенный чат владельца
                text = msg.get("text") or ""
                if not text:
                    continue
                reply = await handle_command(text, AGENT_TG)
                await _safe(tg_send(reply))
        except Exception as e:
            log.warning("telegram poll: %s", str(e)[:160])
            await asyncio.sleep(10)


# --- email poll -----------------------------------------------------------------

def _decode_subj(raw: str) -> str:
    try:
        return str(make_header(decode_header(raw or "")))
    except Exception:
        return raw or ""


def _em_poll_once(c: dict) -> None:
    imap = imaplib.IMAP4_SSL(c["imap_host"], int(c.get("imap_port") or 993))
    try:
        imap.login(c["imap_user"], c.get("imap_pass") or "")
        imap.select(c.get("imap_folder") or "INBOX")
        st, data = imap.search(None, "UNSEEN")
        if st != "OK":
            return
        allow = {a.strip().lower() for a in (c.get("allow_from") or "").split(",")
                 if a.strip()}
        for num in (data[0].split() or [])[-10:]:
            st, parts = imap.fetch(num, "(RFC822)")
            if st != "OK":
                continue
            raw = parts[0][1]
            msg = email_lib.message_from_bytes(raw)
            frm = (email_lib.utils.parseaddr(msg.get("From") or "")[1] or "").lower()
            key = msg.get("Message-ID") or f"{frm}:{msg.get('Date')}"
            if key in _seen_mail:
                continue
            _seen_mail.add(key)
            if allow and frm not in allow:
                continue  # управление — только с адресов владельца
            body = ""
            if msg.is_multipart():
                for part in msg.walk():
                    if part.get_content_type() == "text/plain":
                        body = part.get_payload(decode=True).decode("utf-8", "replace")
                        break
            else:
                body = (msg.get_payload(decode=True) or b"").decode("utf-8", "replace")
            text = f"{_decode_subj(msg.get('Subject') or '')}\n{body}".strip()
            if not text:
                continue
            # handle_command — корутина; выполняем в цикле событий сервера
            fut = asyncio.run_coroutine_threadsafe(
                handle_command(text, AGENT_EMAIL), _LOOP)
            reply = fut.result(timeout=30)
            asyncio.run_coroutine_threadsafe(
                _safe(email_send(f"Re: {_decode_subj(msg.get('Subject') or '')[:80]}", reply)),
                _LOOP)
            imap.store(num, "+FLAGS", "\\Seen")
    finally:
        try:
            imap.logout()
        except Exception:
            pass


# _seen_mail объявлен в шапке модуля (строка 42); второй дубль ниже
# затирал дедуп-множество при каждом импорте-реимпорте — удалён 23.10
_LOOP: asyncio.AbstractEventLoop | None = None


async def _email_poll() -> None:
    global _LOOP
    _LOOP = asyncio.get_running_loop()
    log.info("email poll: старт")
    while True:
        c = _em_cfg()
        if not c:
            await asyncio.sleep(30)
            continue
        try:
            await asyncio.to_thread(_em_poll_once, c)
        except Exception as e:
            log.warning("email poll: %s", e)
        await asyncio.sleep(max(30, int(c.get("poll_s") or 120)))


# --- жизненный цикл ---------------------------------------------------------------

def start() -> list[asyncio.Task]:
    """Запускается из main._lifespan; сами циклы читают конфиг на каждом тике —
    включение/выключение каналов в «Подключениях» работает без рестарта."""
    if not _tasks:
        _tasks["tg"] = asyncio.create_task(_tg_poll())
        # письма по email-каналу больше не команды, а задачи (T002 24.10):
        # ящик обрабатывает поллер задач в server/email.py (start_poller),
        # здесь остаётся только Telegram
        pass
    return _tasks


def stop() -> None:
    for t in _tasks.values():
        t.cancel()
    _tasks.clear()


# --- голосовые уведомления о ручных действиях (T415, уточнение 20:22) --------

_voice_last: dict = {}
_VOICE_DEDUP_S = 60  # не чаще раза в минуту на задачу


def _voice_cfg() -> dict:
    """Голос уведомлений: settings.json -> voice (enabled, name, rate).
    По умолчанию включено, голос Светлана (выбор владельца)."""
    try:
        data = settings_mod.read_settings()
    except Exception:
        data = dict()
    v = data.get("voice") or dict()
    try:
        rate = int(v.get("rate") or 200)
    except (TypeError, ValueError):
        rate = 200
    return dict(enabled=bool(v.get("enabled", True)),
                name=str(v.get("name") or "Светлана"), rate=rate)


def speak_owner_action(task_id: str) -> bool:
    """Голосом: «Требуется ручное действие по задаче T номер».

    Вызывается, когда задача требует владельца: approval-этап workflow
    перешёл в ожидание, сработал предел доработок, агент вернул задачу
    как blocked. Озвучка через say (динамик машины владельца) — фоном,
    как мост /api/bridge/tts. Дедуп: одна озвучка на задачу в 60 с."""
    import re
    import time
    cfg = _voice_cfg()
    if not cfg.get("enabled"):
        return False
    now = time.time()
    if now - _voice_last.get(task_id, 0.0) < _VOICE_DEDUP_S:
        return False
    _voice_last[task_id] = now
    m = re.search(r"T(\d+)$", str(task_id))
    spoken = ("Т " + m.group(1)) if m else str(task_id)
    text = "Требуется ручное действие по задаче " + spoken
    try:
        from server import bridge
        bridge._spawn_say(text, cfg.get("name") or "Светлана",
                          int(cfg.get("rate") or 200))
        log.info("voice notify: %s", task_id)
        return True
    except Exception as e:  # say недоступен — не роняем вызывающий поток
        log.warning("voice notify failed: %s", e)
        return False
