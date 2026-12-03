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
import pathlib
import logging
import re
import smtplib
import time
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
    # socks5-прокси (T893 13.11): опционально, формат socks5://host:port —
    # нужен пакет socksio в venv сервера (без него httpx поднимет исключение)
    c["proxy"] = (c.get("proxy") or "").strip() or None
    return c if (c.get("enabled") and c.get("bot_token") and c.get("chat_id")) else {}


def _tg_poll_cfg() -> dict:
    """Конфиг для poll-цикла: chat_id может быть пуст — выучим его из первого
    сообщения владельца (T893 13.11, автообучение). Отправка (_tg_cfg) требует
    chat_id полностью."""
    c = _cfg().get("telegram") or {}
    c["proxy"] = (c.get("proxy") or "").strip() or None
    return c if (c.get("enabled") and c.get("bot_token")) else {}


def _em_cfg() -> dict:
    c = _cfg().get("email") or {}
    # T504: пароли в settings.json не хранятся — фолбэк на .env/environment
    # (ASSISTANT_IMAP_PASS / ASSISTANT_SMTP_PASS).
    c["imap_pass"] = c.get("imap_pass") or settings_mod.email_secret("imap_pass")
    c["smtp_pass"] = c.get("smtp_pass") or settings_mod.email_secret("smtp_pass")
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


async def tg_send(text: str, kb: dict | None = None) -> None:
    """Отправка в Telegram. kb — inline-клавиатура (T893 13.11: кнопки —
    основной интерфейс бота, команды остаются для совместимости)."""
    c = _tg_cfg()
    if not c:
        return
    try:
        from server.telegram.client import bot_post
        # Общий keep-alive клиент TgClient (rework F002, T981): соединение
        # переиспользуется с поллером; короткий connect-таймаут (T981).
        tmo = httpx.Timeout(15, connect=10)
        url = f"https://api.telegram.org/bot{c['bot_token']}/sendMessage"
        payload = dict(chat_id=c["chat_id"], text=text[:4000],
                       parse_mode="HTML", disable_web_page_preview=True)
        if kb:
            payload["reply_markup"] = kb
        r = await bot_post(url, payload, tmo,
                           token=c["bot_token"], proxy=c.get("proxy"))
        if r.status_code == 400 and "can't parse entities" in r.text:
            # T893 13.11 (ревью T894 F001): сырой текст (HELP с <id> и т.п.)
            # ломает HTML-парсер Telegram — повтор без parse_mode:
            # доставка важнее разметки.
            payload.pop("parse_mode", None)
            r = await bot_post(url, payload, tmo,
                               token=c["bot_token"], proxy=c.get("proxy"))
        if r.status_code >= 400:
            log.warning("telegram send: HTTP %s %s", r.status_code, r.text[:200])
        else:
            _bind_task_message(c, r)
    except Exception as e:
        # тип исключения в сообщении: str(TimeoutError) пуст (T953)
        log.warning("telegram send failed: %s: %s", type(e).__name__, str(e)[:160])


def _bind_task_message(c: dict, r: "httpx.Response") -> None:
    """Запомнить message_id -> задача для исходящих уведомлений: reply
    владельца на уведомление станет уточнением этой задачи (T953, ТЗ п.11).
    Id берётся из текста уведомления (<code>2026-11-14-T953</code>)."""
    resp = r.json() if r.status_code == 200 else dict()
    try:
        res = resp.get("result") or dict()
        mid = int(res.get("message_id") or 0)
        m = re.search(r"\d{4}-\d{2}-\d{2}-T\d+", str(resp.get("result", "")))
        chat = str(c.get("chat_id") or "")
        if not (mid and m and chat):
            return
        from server.telegram import state as tg_state
        tg_state.bind_message(chat, mid, m.group(0))
    except Exception as e:  # привязка не должна ломать отправку
        log.warning("telegram bind: %s: %s", type(e).__name__, str(e)[:120])


# --- исходящие: email ---------------------------------------------------------

# Подпись автоматических писем (T243: владелец не должен гадать, «фейк» ли это).
_EMAIL_FOOTER = """

--
Письмо отправлено автоматически личным ассистентом (этот ящик). Ответ на него
с номером задачи в теме станет уточнением к задаче."""


def _strip_html(text: str) -> str:
    """Снять HTML-разметку уведомлений для текстового канала (<b>x</b> → x)."""
    # T893 13.11: + html.unescape — HELP теперь с &lt;id&gt; (Telegram HTML),
    # в письме владелец должен видеть <id>, а не &lt;id&gt;
    import re as _re
    return html.unescape(_re.sub(r"</?[a-zA-Z][^>]*>", "", text or ""))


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


# --- полный контент решения в боте (T981, 14.11) -------------------------------
# Отчёт задачи (state/runtime/<id>-report.md) может быть кратно длиннее лимита
# сообщения Telegram (4096) — шлём кусками (нарезка split_chunks из
# server.telegram.views, общий хелпер с кнопкой «Результат»); разметка —
# экранированный сырой маркдаун (конвертация в Telegram-HTML хрупка, а доставка
# и полнота важнее — урок T893).

async def tg_send_long(tid: str) -> int:
    """Полный контент решения задачи в боте (T981): в чате задачи внутренние
    ссылки из бота не открываются — владелец читает отчёт прямо в Telegram.
    Источник: review._report_text (файл отчёта, фолбэк result). Короткий
    отчёт не дублируется — он уже виден в уведомлении (result[:400]).
    Возвращает число отправленных сообщений."""
    if not _tg_cfg():
        return 0
    try:
        from server.review import _report_text
        full = (_report_text(tid) or "").strip()
    except Exception as e:  # noqa: BLE001 — отчёт не ломает уведомление
        log.warning("tg_send_long: %s", e)
        return 0
    if not full or full == "(текст итогового ответа не сохранён)" \
            or len(full) <= 400:
        return 0
    from server.telegram.views import esc, split_chunks
    # F001 rework T981: экранирование ДО нарезки — esc раздувает &,<,> до 4x,
    # нарезка сырого текста давала куски >4000 после esc в tg_send (Telegram
    # 400 can't parse entities и потеря разметки). Паттерн кнопки «Результат».
    chunks = split_chunks(esc(full))
    total = len(chunks)
    sent = 0
    for i, ch in enumerate(chunks, 1):
        head = f"(часть {i}/{total})\n" if total > 1 else ""
        await _safe(tg_send(head + ch))
        sent += 1
    return sent


# --- события задач ------------------------------------------------------------

def on_task_event(ev: dict) -> None:
    """Хук из main._post_event: уведомления о создании/завершении задач.
    Fire-and-forget: сбой канала не должен ломать API.

    Уточнение владельца (T893, 13.11): Telegram — НЕ дубликат очереди «по
    каждому чиху»: в телеграм уходят только события задач, инициированных
    из телеграма (source=telegram).
    Поручение владельца (T911, 13.11): письма на почту — только по задачам,
    созданным через email (source=email); по задачам из веба/агентов/
    телеграма почта не пишется. Петли нет: исходящие письма ассистента
    помечены X-Assistant-Sent и поллером пропускаются (email.py, T240).
    Ответы на команды и так идут только в канал команды."""
    kind = ev.get("type") or ""
    tid = str(ev.get("task_id") or (ev.get("task") or {}).get("id") or "")
    try:
        loop = asyncio.get_running_loop()
    except RuntimeError:
        return
    task = ev.get("task") or {}
    from_email = str(task.get("source") or "") == AGENT_EMAIL
    if kind == "task:created":
        if not from_email:
            return  # T911: письма о новых задачах — только для email-задач
        # T243 24.10: «фейковые письма» с пустым ID («Задача <b></b>») и пустым
        # телом — события, в которых карточка ещё не дочитана (планировщик:
        # read_task между create и flush) или id потерян. Пустое уведомление
        # бессмысленно и пугает владельца — молча пропускаем.
        if not tid:
            return
        body_txt = task.get("body") or task.get("text") or ""
        if not body_txt.strip():
            return
        text = f"🆕 <b>Новая задача</b> <code>{_esc(tid)}</code>\n{_esc(body_txt[:180])}"
        loop.create_task(_safe(
            email_send(f"Новая задача: {tid}", text)))
    elif kind == "task:status":
        st = str(ev.get("status") or "")
        from_telegram = str(task.get("source") or "") == AGENT_TG
        if st == "done":
            # T960 (владелец, 14.11, инцидент T957): промежуточных
            # уведомлений быть не должно. done до завершения цикла ревью —
            # не «выполнено»: единственное уведомление о задаче шлёт
            # notify_final_answer после всех ревью и доработок
            # (review.on_review_done), а не на каждом release done.
            from server import review as review_mod
            if review_mod.requires_review(task):
                return
            res = str(ev.get("result") or "")[:400]
            text = f"✅ <b>Задача решена</b> <code>{_esc(tid)}</code>\n{_esc(res)}"
            if from_telegram:
                loop.create_task(_safe(tg_send(text)))
            # Поручение владельца (T898, 13.11): письма о завершении — только
            # для задач, созданных через почту, или с галкой «результат на
            # email». Полное письмо для email_result шлёт send_task_result
            # (T227, main.py), поэтому короткое остаётся лишь фолбэком для
            # email-задач, у которых галки по какой-то причине нет.
            if (str(task.get("source") or "") == AGENT_EMAIL
                    and not task.get("email_result")):
                loop.create_task(_safe(email_send(f"Задача {tid} решена", text)))
        elif st in ("blocked", "waits_owner"):
            res = _esc(str(ev.get("result") or "")[:400])
            needs_answer = st == "waits_owner" or bool(task.get("pending_clarify"))
            title = "Нужен ваш ответ" if needs_answer else "Работа приостановлена"
            action = ("Откройте вопрос в чате задачи." if needs_answer else
                      "Причина остановки указана в карточке задачи.")
            body = f"<b>{title}</b> <code>{_esc(tid)}</code>\n\n{res}\n\n<i>{action}</i>"
            if from_telegram:
                loop.create_task(_safe(tg_send(body)))
            # T911: письмо о блокировке — тоже только для email-задач
            if from_email:
                loop.create_task(_safe(email_send(f"{title} · {tid}", body)))


async def _safe(coro) -> None:
    try:
        await coro
    except Exception as e:
        log.warning("notify: %s", e)


# --- итоговое уведомление (T960, 14.11) ---------------------------------------

def notify_final_answer(task: dict) -> None:
    """Единственное уведомление о задаче — после завершения цикла ревью и
    доработок (вызывает review.on_review_done). Итоговый ответ к этому
    моменту финален: опубликован одним сообщением в чате задачи, статус —
    done. Правила каналов — как в on_task_event (T893/T911): Telegram —
    только для задач из телеграма; письмо — для email-задач (полное письмо
    email_result шлёт send_task_result отдельно, здесь — фолбэк-короткое).
    Вызывается из фонового потока без живого event-loop — крутит свой."""
    task = task or {}

    async def _send() -> None:
        tid = str(task.get("id") or "")
        if not tid:
            return
        source = str(task.get("source") or "")
        res = str(task.get("result") or "")[:400]
        text = (f"✅ <b>Итоговый ответ готов</b> <code>{_esc(tid)}</code>\n"
                f"{_esc(res)}")
        if source == AGENT_TG:
            await _safe(tg_send(text))
            # T981: полный контент решения — кусками следом за уведомлением
            await _safe(tg_send_long(tid))
        if source == AGENT_EMAIL and not task.get("email_result"):
            await _safe(email_send(f"Задача {tid} решена (итоговый ответ)",
                                   text))

    try:
        asyncio.run(_send())
    except Exception as e:  # noqa: BLE001 — уведомление не ломает финализацию
        log.warning("notify_final_answer: %s", e)


# --- уведомление о blocked-ревью (T960, F001 кросс-ревью) ---------------------

def notify_review_blocked(task: dict, review_id: str, reason: str = "") -> None:
    """Задача-ревью завершилась blocked: ревьюер не смог проверить результат,
    цикл ревью исходной задачи завис — владелец должен узнать об этом
    (task.source=review не покрыт каналом blocked в on_task_event). Каналы —
    по ИСХОДНОЙ задаче, как в notify_final_answer (T893/T911): Telegram —
    только для задач из телеграма, письмо — для email-задач.
    Вызывается из фонового потока без живого event-loop — крутит свой."""
    task = task or {}

    async def _send() -> None:
        tid = str(task.get("id") or "")
        if not tid:
            return
        source = str(task.get("source") or "")
        why = str(reason or "").strip()[:400]
        text = (f"⚠ <b>Ревью не завершено</b> <code>{_esc(tid)}</code>\n"
                f"Задача-ревью <code>{_esc(str(review_id or ''))}</code> "
                f"завершена блокировкой.\n{_esc(why)}\n\n"
                f"<i>Устраните причину и верните задачу-ревью в очередь, "
                f"либо завершите исходную задачу явно в веб-интерфейсе.</i>")
        if source == AGENT_TG:
            await _safe(tg_send(text))
        if source == AGENT_EMAIL:
            await _safe(email_send(f"Ассистент ждёт вас: ревью {tid} не завершено",
                                   text))

    try:
        asyncio.run(_send())
    except Exception as e:  # noqa: BLE001 — уведомление не ломает хук
        log.warning("notify_review_blocked: %s", e)


# --- уведомления автопилота целей (фаза 7 задания T2594) ----------------------

# Значимые переходы цели (§7.3): работа началась, препятствие, план
# изменён, требуется решение, цель достигнута, лимит исчерпан. На каждый
# внутренний тик сообщение НЕ отправляется: GOAL_STAGE_CHANGED между
# рабочими стадиями и повторные однотипные события одной цели гасятся.
_GOAL_NOTIFIED: dict[str, set[str]] = {}

_GOAL_STAGE_TEXT = dict(
    achieved="✅ <b>Цель достигнута</b>",
    not_achieved="🏁 <b>Цель закрыта как не достигнутая</b>")


def _goal_event_text(kind: str, payload: dict) -> str | None:
    """Человекопонятный текст значимого перехода или None (не значимое)."""
    goal_id = str(payload.get("goal_id") or "")
    seen = _GOAL_NOTIFIED.setdefault(goal_id, set())
    if kind == "GOAL_PLANNED":
        if "planned" in seen:
            return None  # работа уже анонсирована — тики не дублируем
        seen.add("planned")
        return (f"▶ <b>Работа над целью началась</b>\n"
                f"<code>{_esc(goal_id)}</code>")
    if kind in ("GOAL_NEEDS_OWNER", "GOAL_ITERATION_BLOCKED"):
        reason = str(payload.get("reason") or "")[:300]
        sig = f"needs_owner:{reason[:80]}"
        if sig in seen:
            return None  # та же причина уже отправлена
        seen.add(sig)
        return (f"⚠ <b>Цель требует вашего решения</b>\n"
                f"<code>{_esc(goal_id)}</code>\n{_esc(reason)}")
    if kind == "GOAL_PLAN_CHANGED":
        reason = str(payload.get("reason") or "")[:300]
        return (f"🔄 <b>План цели изменён</b> "
                f"(версия {payload.get('plan_version')})\n"
                f"<code>{_esc(goal_id)}</code>\n{_esc(reason)}")
    if kind == "GOAL_STAGE_CHANGED":
        to = str(payload.get("to") or "")
        frm = str(payload.get("from") or "")
        if to == frm:
            return None
        if to in _GOAL_STAGE_TEXT:
            return (f"{_GOAL_STAGE_TEXT[to]}\n"
                    f"<code>{_esc(goal_id)}</code>")
        if to == "needs_owner":
            return (f"⏸ <b>Цель ждёт решения</b> (лимит/бюджет)\n"
                    f"<code>{_esc(goal_id)}</code>")
        return None  # рабочие переходы (executing/verifying) — не спамим
    return None


def on_goal_event(ev: dict) -> None:
    """Подписка events.on_event (main): Telegram-уведомления о значимых
    переходах целей. Fire-and-forget; вне живого event-loop уходит в
    общий цикл сервера (run_coroutine_threadsafe), как notify_final_answer
    из фоновых потоков."""
    kind = str(ev.get("type") or "")
    if not kind.startswith("GOAL_"):
        return
    text = _goal_event_text(kind, ev.get("payload") or {})
    if not text:
        return
    coro = _safe(tg_send(text))
    try:
        loop = asyncio.get_running_loop()
        loop.create_task(coro)
    except RuntimeError:
        try:
            from server import main as server_main
            loop = getattr(server_main, "_MAIN_LOOP", None)
            if loop is not None and loop.is_running():
                asyncio.run_coroutine_threadsafe(coro, loop)
        except Exception as e:  # noqa: BLE001
            log.warning("notify_goal: %s", e)


# --- команды ------------------------------------------------------------------

async def _api(method: str, path: str, payload: dict | None = None) -> tuple[int, dict]:
    async with httpx.AsyncClient(timeout=20) as cl:
        r = await cl.request(method, API + path, json=payload)
        try:
            return r.status_code, r.json()
        except Exception:
            return r.status_code, {}


HELP = (
    "ℹ️ <b>Команды ассистента</b>\n"
    "/list — открытые задачи\n"
    "/task &lt;id&gt; — статус задачи\n"
    "/new &lt;текст&gt; — создать задачу\n"
    "/note &lt;id&gt; &lt;текст&gt; — уточнение к задаче (вернёт её в работу)\n"
    "/done &lt;id&gt; — закрыть задачу\n"
    "/open &lt;id&gt; — вернуть в очередь\n"
    "<code>id: текст</code> — то же, что /note\n\n"
    "<i>Кнопки — основной интерфейс: /menu открывает меню.</i>"
)


# --- inline-кнопки (T893, уточнение владельца 19:33 13.11) -----------------------
# Кнопки — основной интерфейс бота: меню, список задач с действиями,
# создание задачи без команд. Текстовые команды остаются рабочим дублем.

def _kb(rows: list[list[tuple[str, str]]]) -> dict:
    return {"inline_keyboard": [[{"text": t, "callback_data": d} for t, d in row]
                                for row in rows]}


MENU_KB = _kb([
    [("📋 Задачи", "a:list")],
    [("➕ Новая задача", "a:new"), ("ℹ️ Справка", "a:help")],
])


def _short_id(tid: str) -> str:
    """2026-11-13-T893 → T893 (для кнопок: полный id не влезает визуально)."""
    tid = str(tid or "")
    return "T" + tid.rsplit("-T", 1)[-1] if "-T" in tid else tid


def _greeting_text() -> str:
    return ("👋 <b>Ассистент</b>\n"
            "Очередь — на кнопках: список задач, закрытие, возврат, "
            "создание. Сюда приходят итоги задач, созданных из Telegram. "
            "Текстовые команды тоже работают (/menu — это меню).")


def _task_kb(tid: str) -> dict:
    return _kb([
        [("✅ Закрыть", f"a:done:{tid}"), ("↩️ В очередь", f"a:open:{tid}")],
        [("⬅️ К списку", "a:list"), ("🏠 Меню", "a:menu")],
    ])


# Флоу «➕ Новая задача»: следующее сообщение владельца = текст задачи
# (без команды /new). TTL — защита от «залипшего» режима.
_tg_pending_new: dict[str, float] = {}
_PENDING_TTL_S = 600


def _tg_pending_add(chat: str) -> None:
    _tg_pending_new[str(chat)] = time.time()


def _tg_pending_take(chat: str, text: str) -> bool:
    """True — текст является задачей из флоу «➕» (pending снят). Слэш-команда
    отменяет ожидание; протухший pending (>10 мин) молча сбрасывается."""
    chat = str(chat)
    ts = _tg_pending_new.get(chat)
    if ts is None:
        return False
    _tg_pending_new.pop(chat, None)
    if time.time() - ts > _PENDING_TTL_S or text.lstrip().startswith("/"):
        return False
    return True


async def _list_view() -> tuple[str, dict]:
    """Список задач: текст как у /list + кнопка на каждую задачу и ✅ рядом."""
    st, tasks = await _api("GET", "/api/tasks")
    if st != 200:
        return f"ошибка API: {st}", MENU_KB
    open_t = [t for t in tasks if t.get("status") == "open"]
    prog = [t for t in tasks if t.get("status") == "in_progress"]
    lines = [f"📋 <b>Очередь</b> — открытых: {len(open_t)}, "
             f"в работе: {len(prog)}",
             "<i>Нажмите на задачу — детали и действия</i>"]
    rows = []
    for t in (prog + open_t)[:10]:
        mark = "▶️" if t.get("status") == "in_progress" else "•"
        tid = t["id"]
        label = f"{mark} {_short_id(tid)}"
        body_s = (t.get("body") or "").strip()
        if body_s:
            label += f" — {body_s[:40]}"
        rows.append([(label, f"a:view:{tid}"), ("✅", f"a:done:{tid}")])
    if len(open_t) + len(prog) > 10:
        lines.append("<i>…показаны первые 10 — полный список в веб-панели</i>")
    rows.append([("🏠 Меню", "a:menu")])
    return "\n".join(lines), _kb(rows)


async def handle_callback(data: str, agent: str,
                          chat: str = "") -> tuple[str, dict | None]:
    """Роутинг нажатий inline-кнопок (Telegram callback_query). Возвращает
    (текст, клавиатура) — клавиатура может быть None (не показывать)."""
    data = (data or "").strip()
    if data in ("a:menu", "a:start"):
        return _greeting_text(), MENU_KB
    if data == "a:help":
        return HELP, MENU_KB
    if data == "a:list":
        return await _list_view()
    if data == "a:new":
        if chat:
            _tg_pending_add(chat)
        return ("📝 <b>Новая задача</b>\n"
                "Пришлите текст задачи следующим сообщением — создам без "
                "всяких команд."), _kb([[("❌ Отмена", "a:cancel")]])
    if data == "a:cancel":
        _tg_pending_new.pop(str(chat), None)
        return "Ок, отменил.", MENU_KB
    m = re.match(r"^a:(view|done|open):(\S+)$", data)
    if m:
        act, tid = m.group(1), m.group(2)
        if act == "view":
            st, t = await _api("GET", f"/api/tasks/{tid}")
            if st != 200:
                return f"задача {_esc(tid)} не найдена", MENU_KB
            status_s = _esc(t.get("status") or "")
            body_s = _esc((t.get("body") or "")[:400])
            res_s = _esc((t.get("result") or "—")[:400])
            return (f"📌 <code>{_esc(tid)}</code> · {status_s}\n"
                    f"{body_s}\n"
                    f"<b>Итог:</b> {res_s}"), _task_kb(tid)
        out = await handle_command(f"/{act} {tid}", agent)
        return out, MENU_KB
    return "Не понял кнопку 🤔", MENU_KB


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
        lines = [f"📋 <b>Очередь</b> — открытых: {len(open_t)}, "
                 f"в работе: {len(prog)}"]
        for t in (open_t + prog)[:10]:
            mark = "▶️" if t.get("status") == "in_progress" else "•"
            tid_s = _esc(t["id"])
            body_s = _esc((t.get("body") or "")[:80])
            lines.append(f"{mark} <code>{tid_s}</code> — {body_s}")
        if len(open_t) + len(prog) > 10:
            lines.append("<i>…показаны первые 10 — полный список в веб-панели</i>")
        return "\n".join(lines)

    if cmd == "task":
        tid = (arg or "").strip().split()[0] if arg else ""
        st, t = await _api("GET", f"/api/tasks/{tid}")
        if st != 200:
            return f"задача {tid} не найдена"
        tid_s = _esc(t["id"])
        status_s = _esc(t.get("status") or "")
        body_s = _esc((t.get("body") or "")[:400])
        res_s = _esc((t.get("result") or "—")[:400])
        return (f"📌 <code>{tid_s}</code> · {status_s}\n"
                f"{body_s}\n"
                f"<b>Итог:</b> {res_s}")

    if cmd == "new":
        if not arg:
            return "формат: /new <текст задачи>"
        st, t = await _api("POST", "/api/tasks", {"text": arg, "source": agent})
        if st != 200:
            return f"не создано: HTTP {st} {_esc(json.dumps(t)[:200])}"
        return "🆕 <b>Задача создана</b>: <code>" + _esc(t.get("id")) + "</code>"

    if cmd == "note":
        m3 = re.match(r"^(\S+)\s+(.+)$", arg or "", re.S)
        if not m3:
            return "формат: /note <id> <текст>"
        tid, ntext = m3.group(1), m3.group(2)
        st, r = await _api("POST", f"/api/tasks/{tid}/note",
                           {"text": ntext, "resume": True})
        return ("✅ <b>Уточнение добавлено</b> — задача возвращена в работу"
                if st == 200 else f"ошибка: HTTP {st}")

    if cmd == "done":
        tid = (arg or "").strip()
        st, t = await _api("POST", f"/api/tasks/{tid}/claim", {"agent": agent})
        if st != 200:
            return (f"задача {tid} в работе у другого агента — сначала /open {tid}"
                    if "занята" in json.dumps(t) else f"claim: HTTP {st}")
        await _api("POST", f"/api/tasks/{tid}/release",
                   {"agent": agent, "status": "done", "result": "закрыто владельцем из " + agent})
        return f"✅ <code>{_esc(tid)}</code> — закрыта"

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
        return f"↩️ <code>{_esc(tid)}</code> — возвращена в очередь"

    return f"🤔 Не понял команду: {_esc(raw[:60])}\n\n{HELP}"


# --- telegram long-poll ---------------------------------------------------------

def _tg_learn_chat(chat_id: str) -> None:
    """T893 13.11: автообучение chat_id владельца — Telegram запрещает ботам
    начинать диалог, поэтому владелец всегда пишет боту первым. Пока chat_id
    в настройках пуст, первый написавший принимается за владельца (личный
    бот) и сохраняется в settings — конфиг не нужно заполнять руками."""
    try:
        data = settings_mod.read_settings()
        data.setdefault("notify", {}).setdefault("telegram", {})["chat_id"] = chat_id
        settings_mod.write_settings(data)
        log.info("telegram poll: chat_id владельца выучен (%s)", chat_id)
    except Exception as e:
        log.warning("telegram poll: chat_id не сохранён: %s", e)


async def _tg_call(c: dict, method: str, payload: dict) -> None:
    """Прочие вызовы Bot API (answerCallbackQuery и т.п.) — через общий
    keep-alive клиент TgClient (rework F002, T981) с тем же прокси.
    Сбой не роняет poll-цикл."""
    try:
        from server.telegram.client import bot_post
        url = f"https://api.telegram.org/bot{c['bot_token']}/{method}"
        tmo = httpx.Timeout(15, connect=10)
        r = await bot_post(url, payload, tmo,
                           token=c["bot_token"], proxy=c.get("proxy"))
        if r.status_code >= 400:
            log.warning("telegram %s: HTTP %s %s",
                        method, r.status_code, r.text[:200])
    except Exception as e:
        log.warning("telegram %s failed: %s", method, e)


async def _tg_poll() -> None:
    """Делегирование модульному боту (T953): server/telegram/poll.py.
    Ручной парсинг обновлений заменён роутером server/telegram/router.py
    (меню, списки, карточки, подтверждения, персистентные диалоги); команды
    и старые callback-префиксы a: продолжают работать (совместимость,
    handle_command используется и email-каналом)."""
    from server.telegram.poll import tg_poll
    await tg_poll()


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
    """Голос уведомлений: settings.json -> voice (enabled, name, rate, neural).
    По умолчанию включено; нейроголос — тот же, что читает чат задачи
    (селектор озвучки чата синхронизируется в voice.neural, T677)."""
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
                name=str(v.get("name") or "Milena"), rate=rate,
                neural=str(v.get("neural") or "ru-RU-SvetlanaNeural"))


_NEURAL_TTS_TIMEOUT_S = 30  # синтез короткой фразы укладывается с запасом
_NEURAL_TTS_ATTEMPTS = 3    # edge-tts отвечает NoAudioReceived при троттлинге


def _speak_neural(text: str, voice: str) -> None:
    """Озвучивает текст нейроголосом edge-tts через динамики машины (afplay).

    Тот же синтезатор, голос и темп, что при чтении чата задачи (T677):
    voice — имя edge-tts (ru-RU-DmitryNeural/SvetlanaNeural), venv собирается
    веб-клиентом при первой озвучке; --rate не передаём — с ним этот edge-tts
    стабильно получает NoAudioReceived (проверено 11.11), рабочий путь чата
    (api.ts) темп тоже не задаёт. Синтез синхронный — вызывающий поток и так
    фоновый. Ретраи — как в браузерном пути (api.ts synthesizeSpeech):
    NoAudioReceived при троттлинге Microsoft лечится короткой паузой.
    Любая ошибка (нет venv, сеть) уходит наверх: speak_owner_action
    откатится на системный say.
    """
    import subprocess
    import time
    import uuid
    edge = pathlib.Path(config.RUNTIME) / "tts-venv" / "bin" / "edge-tts"
    if not edge.is_file():
        raise FileNotFoundError(f"нет {edge}")
    mp3 = pathlib.Path(config.RUNTIME) / f"tts-notify-{uuid.uuid4().hex[:8]}.mp3"
    try:
        last = ""
        for attempt in range(_NEURAL_TTS_ATTEMPTS):
            if attempt > 0:
                time.sleep(1.5 + attempt)
            try:
                res = subprocess.run(
                    [str(edge), "--voice", voice,
                     "--text", text, "--write-media", str(mp3)],
                    capture_output=True, timeout=_NEURAL_TTS_TIMEOUT_S)
                if res.returncode == 0 and mp3.is_file() and mp3.stat().st_size > 0:
                    break
                last = (res.stderr or b"edge-tts failed").decode(errors="replace")
            except subprocess.TimeoutExpired as e:
                last = f"edge-tts timeout: {e}"
        else:
            # T684: Дмитрий выборочно отклоняется Microsoft (NoAudioReceived
            # на отдельных текстах — «правок», «Да, окончательно»; проверено
            # живыми прогонами 11.11), ретраи того же голоса не помогают —
            # падение зависит от текста, а не от времени. Мужской запасной
            # нейроголос: украинский Остап читает русский текст — уведомление
            # остаётся мужским, пока жив хотя бы один из двух голосов.
            if voice.lower().startswith(("ru-ru-dmitry", "ru-ru-dmytro")):
                mp3.unlink(missing_ok=True)
                for attempt in range(2):
                    if attempt > 0:
                        time.sleep(1.5)
                    try:
                        res = subprocess.run(
                            [str(edge), "--voice", "uk-UA-OstapNeural",
                             "--text", text, "--write-media", str(mp3)],
                            capture_output=True, timeout=_NEURAL_TTS_TIMEOUT_S)
                        if res.returncode == 0 and mp3.is_file() and mp3.stat().st_size > 0:
                            break
                        last = (res.stderr or b"edge-tts failed").decode(errors="replace")
                    except subprocess.TimeoutExpired as e:
                        last = f"edge-tts timeout: {e}"
                else:
                    raise RuntimeError(last[:200])
            else:
                raise RuntimeError(last[:200])
        subprocess.run(["afplay", str(mp3)], capture_output=True, timeout=120)
    finally:
        mp3.unlink(missing_ok=True)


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
    # Голос читает одиночную «Т» как «телефон» (бага владельца 11.11, T675) —
    # пишем фонетически: «Тэ 674»
    m = re.search(r"T(\d+)$", str(task_id))
    spoken = ("Тэ " + m.group(1)) if m else str(task_id)
    text = "Требуется ручное действие по задаче " + spoken
    # T677: сначала тот же нейроголос, что озвучивает чат задачи (edge-tts);
    # недоступен (нет venv, сеть, троттлинг) — системный голос macOS (say).
    try:
        _speak_neural(text, cfg.get("neural") or "ru-RU-SvetlanaNeural")
        log.info("voice notify (neural %s): %s", cfg.get("neural"), task_id)
        return True
    except Exception as e:
        log.info("voice notify neural недоступен (%s) — системный say", e)
    try:
        from server import bridge
        bridge._spawn_say(text, cfg.get("name") or "Milena",
                          int(cfg.get("rate") or 200))
        log.info("voice notify: %s", task_id)
        return True
    except Exception as e:  # say недоступен — не роняем вызывающий поток
        log.warning("voice notify failed: %s", e)
        return False
