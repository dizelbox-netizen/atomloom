"""Email-аккаунты (T226): подключение ящиков (mail.ru, Gmail, свой IMAP/SMTP)
для приёма и отправки писем.

Аккаунты хранятся в state/settings.json под ключом `email_accounts` (файл
chmod 600; пароли наружу не отдаются — только флаг has_password). У каждого
аккаунта флаги: `collect` — собирать входящие, `send` — разрешена отправка.
Пароль — «пароль приложения» (mail.ru: Настройки → Безопасность → Пароли для
внешних приложений; Gmail: 2FA + App Password).

Только stdlib (imaplib/smtplib/email) — без новых зависимостей.
"""
from __future__ import annotations

import html
import imaplib
import json
import re
import secrets
import smtplib
import ssl
import time
from email.header import decode_header, make_header
from email.message import EmailMessage
from email.utils import parseaddr, formatdate

from fastapi import APIRouter, HTTPException

from server import config
from server.settings import read_settings, write_settings

router = APIRouter(prefix="/api/email", tags=["email"])

# пресеты провайдеров: (imap_host, imap_port, smtp_host, smtp_port, SSL)
PRESETS = {
    "mailru": {"imap_host": "imap.mail.ru", "imap_port": 993,
               "smtp_host": "smtp.mail.ru", "smtp_port": 465,
               "title": "Mail.ru"},
    "gmail": {"imap_host": "imap.gmail.com", "imap_port": 993,
              "smtp_host": "smtp.gmail.com", "smtp_port": 465,
              "title": "Gmail"},
    "custom": {"imap_host": "", "imap_port": 993,
               "smtp_host": "", "smtp_port": 465,
               "title": "Свой сервер"},
}

_CTX = ssl.create_default_context()


def _accounts() -> list[dict]:
    data = read_settings()
    accs = data.get("email_accounts")
    if not isinstance(accs, list):
        accs = []
    return accs


def _save_accounts(accs: list[dict]) -> None:
    data = read_settings()
    data["email_accounts"] = accs
    write_settings(data)


def _find(accs: list[dict], acc_id: str) -> dict:
    for a in accs:
        if a.get("id") == acc_id:
            return a
    raise HTTPException(404, "аккаунт не найден")


def _view(a: dict) -> dict:
    return {k: a.get(k) for k in
            ("id", "label", "provider", "login", "imap_host", "imap_port",
             "smtp_host", "smtp_port", "collect", "send")}
    # password намеренно не возвращается


def _imap_connect(a: dict) -> imaplib.IMAP4_SSL:
    host = a.get("imap_host") or ""
    port = int(a.get("imap_port") or 993)
    if not host:
        raise ValueError("не задан IMAP-сервер")
    # timeout обязателен: без него зависший сокет блокировал поток поллера
    # навсегда (баг 24.10: poll-state не обновлялся 19 минут, письмо владельца
    # не превращалось в задачу)
    return imaplib.IMAP4_SSL(host, port, ssl_context=_CTX, timeout=30)


def _smtp_send(a: dict, to: str, subject: str, body: str,
               html: str | None = None, reply_mid: str | None = None,
               attach_files: list[str] | None = None) -> None:
    host = a.get("smtp_host") or ""
    port = int(a.get("smtp_port") or 465)
    if not host:
        raise ValueError("не задан SMTP-сервер")
    msg = EmailMessage()
    msg["From"] = a.get("login") or ""
    msg["To"] = to
    msg["Subject"] = subject
    msg["Date"] = formatdate(localtime=False)
    # Служебная метка писем, отправленных самим ассистентом (T240 24.10):
    # поллер опрашивает ТОТ ЖЕ ящик, с которого уходит результат (From =
    # разрешённый отправитель) — без метки каждое письмо-результат
    # возвращалось в задачу «уточнением» и переоткрывало её (петля
    # release → email → уточнение → reopen).
    msg["X-Assistant-Sent"] = "task-result"
    if reply_mid:
        # ответ в тот же тред переписки владельца (квитанции о приёме)
        msg["In-Reply-To"] = reply_mid
        msg["References"] = reply_mid
    msg.set_content(body)
    if html:
        # текстовая часть остаётся фолбэком для клиентов без HTML
        msg.add_alternative(html, subtype="html")
    # бинарные вложения (картинки/PDF): без них владелец получал только
    # текстовый путь к файлу, а сам файл — нет (баг 25.10, T245)
    import mimetypes
    from server import config
    for rel in attach_files or []:
        p = config.STATE / "inbox" / rel
        if not p.is_file() or p.stat().st_size > 20 * 1024 * 1024:
            continue
        mt, _ = mimetypes.guess_type(str(p))
        if not mt or not (mt.startswith("image/") or mt == "application/pdf"):
            continue  # текстовые вложения уже включены в тело как текст
        with open(p, "rb") as f:
            msg.add_attachment(f.read(), maintype=mt.split("/")[0],
                               subtype=mt.split("/", 1)[1], filename=p.name)
    with smtplib.SMTP_SSL(host, port, context=_CTX, timeout=30) as s:
        s.login(a.get("login") or "", a.get("password") or "")
        s.send_message(msg)


def _dec_hdr(raw) -> str:
    if raw is None:
        return ""
    try:
        return str(make_header(decode_header(raw)))
    except Exception:
        return str(raw)


@router.get("/accounts")
async def list_accounts() -> dict:
    return {"accounts": [_view(a) for a in _accounts()]}


@router.post("/accounts")
async def add_account(payload: dict) -> dict:
    label = str(payload.get("label") or "").strip() or "ящик"
    provider = str(payload.get("provider") or "custom").strip().lower()
    if provider not in PRESETS:
        raise HTTPException(400, "provider: mailru|gmail|custom")
    login = str(payload.get("login") or "").strip()
    if not login or "@" not in login:
        raise HTTPException(400, "логин — полный email-адрес")
    password = str(payload.get("password") or "")
    preset = PRESETS[provider]
    acc = {
        "id": secrets.token_hex(4),
        "label": label,
        "provider": provider,
        "login": login,
        "imap_host": str(payload.get("imap_host") or preset["imap_host"]).strip(),
        "imap_port": int(payload.get("imap_port") or preset["imap_port"]),
        "smtp_host": str(payload.get("smtp_host") or preset["smtp_host"]).strip(),
        "smtp_port": int(payload.get("smtp_port") or preset["smtp_port"]),
        "collect": bool(payload.get("collect", True)),
        "send": bool(payload.get("send", False)),
    }
    if provider == "custom":
        if not acc["imap_host"] or not acc["smtp_host"]:
            raise HTTPException(400, "для своего сервера нужны imap_host и smtp_host")
    if not password:
        raise HTTPException(400, "нужен пароль приложения")
    acc["password"] = password
    accs = _accounts()
    if any(a.get("login") == login for a in accs):
        raise HTTPException(409, "такой логин уже подключён")
    accs.append(acc)
    _save_accounts(accs)
    return {"ok": True, "account": _view(acc)}


@router.patch("/accounts/{acc_id}")
async def patch_account(acc_id: str, payload: dict) -> dict:
    accs = _accounts()
    acc = _find(accs, acc_id)
    if "label" in payload:
        acc["label"] = str(payload["label"] or "").strip() or acc["label"]
    if "collect" in payload:
        acc["collect"] = bool(payload["collect"])
    if "send" in payload:
        acc["send"] = bool(payload["send"])
    if str(payload.get("password") or "").strip():
        acc["password"] = str(payload["password"]).strip()
    _save_accounts(accs)
    return {"ok": True, "account": _view(acc)}


@router.delete("/accounts/{acc_id}")
async def delete_account(acc_id: str) -> dict:
    accs = _accounts()
    _find(accs, acc_id)
    _save_accounts([a for a in accs if a.get("id") != acc_id])
    return {"ok": True}


@router.post("/accounts/{acc_id}/check")
async def check_account(acc_id: str) -> dict:
    """Проверка подключения: IMAP-вход + SMTP-рукопожатие с логином."""
    acc = _find(_accounts(), acc_id)
    errors = []
    imap_ok = smtp_ok = False
    try:
        m = _imap_connect(acc)
        m.login(acc.get("login") or "", acc.get("password") or "")
        m.logout()
        imap_ok = True
    except Exception as e:
        errors.append("IMAP: " + str(e)[:200])
    try:
        with smtplib.SMTP_SSL(acc.get("smtp_host") or "",
                              int(acc.get("smtp_port") or 465),
                              context=_CTX, timeout=20) as s:
            s.login(acc.get("login") or "", acc.get("password") or "")
        smtp_ok = True
    except Exception as e:
        errors.append("SMTP: " + str(e)[:200])
    return {"ok": imap_ok and smtp_ok, "imap": imap_ok, "smtp": smtp_ok,
            "errors": errors}


@router.get("/accounts/{acc_id}/messages")
async def fetch_messages(acc_id: str, limit: int = 15, folder: str = "INBOX") -> dict:
    """Последние письма ящика (только заголовки — от, тема, дата, прочитано)."""
    acc = _find(_accounts(), acc_id)
    limit = max(1, min(int(limit or 15), 50))
    m = _imap_connect(acc)
    msgs: list[dict] = []
    try:
        m.login(acc.get("login") or "", acc.get("password") or "")
        m.select(folder, readonly=True)
        typ, data = m.search(None, "ALL")
        if typ != "OK":
            raise ValueError(f"IMAP search: {typ}")
        ids = (data[0] or b"").split()
        for uid in reversed(ids[-limit:]):
            typ, md = m.fetch(uid, "(BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE)] FLAGS)")
            if typ != "OK":
                continue
            raw = b"".join(p[1] for p in md if isinstance(p, tuple))
            flags = b" ".join(p[0] for p in md if isinstance(p, tuple))
            msg = _parse_header_bytes(raw)
            msg["uid"] = uid.decode("ascii", "ignore")
            msg["seen"] = b"\\Seen" in (flags or b"")
            msgs.append(msg)
        m.logout()
    except HTTPException:
        raise
    except Exception as e:
        raise HTTPException(502, f"IMAP: {str(e)[:250]}")
    return {"account": _view(acc), "messages": msgs}


def _parse_header_bytes(raw: bytes) -> dict:
    import email
    msg = email.message_from_bytes(raw)
    frm = _dec_hdr(msg.get("From"))
    addr = parseaddr(frm)[1]
    return {"from_name": _dec_hdr(parseaddr(frm)[0]), "from_addr": addr,
            "subject": _dec_hdr(msg.get("Subject")),
            "date": _dec_hdr(msg.get("Date"))}


@router.post("/accounts/{acc_id}/send")
async def send_message(acc_id: str, payload: dict) -> dict:
    """Отправка письма. Разрешена только при флаге send=True у аккаунта."""
    acc = _find(_accounts(), acc_id)
    if not acc.get("send"):
        raise HTTPException(403, "у аккаунта не включена отправка (галочка «отправлять»)")
    to = str(payload.get("to") or "").strip()
    subject = str(payload.get("subject") or "").strip()
    body = str(payload.get("body") or "")
    if not to or "@" not in to:
        raise HTTPException(400, "нужен корректный адрес получателя")
    if not subject:
        raise HTTPException(400, "тема пуста")
    t0 = time.time()
    try:
        _smtp_send(acc, to, subject, body)
    except Exception as e:
        raise HTTPException(502, f"SMTP: {str(e)[:250]}")
    return {"ok": True, "to": to, "subject": subject[:100],
            "duration_s": round(time.time() - t0, 2)}


# --- T227: отправка результата задачи на email -------------------------------

def _attachment_text(rel: str, limit: int = 4000) -> str:
    """Содержимое вложения для письма: текстовые файлы — inline (с обрезкой),
    бинарные — только название и размер. rel — путь внутри state/inbox/."""
    from server import config
    p = config.STATE / "inbox" / rel
    if not p.is_file():
        return f"    [файл недоступен: {rel}]"
    size = p.stat().st_size
    if size > 2_000_000:
        return f"    [большой файл {size/1e6:.1f} МБ — см. вложение в ассистенте: {rel}]"
    try:
        data = p.read_bytes()
        body = data.decode("utf-8")
    except (UnicodeDecodeError, OSError):
        return f"    [бинарный файл {size} байт: {rel}]"
    if len(body) > limit:
        body = body[:limit] + f"\n    … (обрезано, всего {len(body)} знаков)"
    return body


def _parse_recipients(raw: str) -> list[str]:
    if not raw:
        return []
    # разделители: пробел, запятая, точка с запятой, перевод строки, таб
    import re as _re
    parts = _re.split(r'[\s,;]+', str(raw))
    out = []
    for p in parts:
        p = p.strip()
        if p and '@' in p and p not in out:
            out.append(p)
    return out


# --- HTML-шаблон письма-результата (уточнение владельца 24.10) ----------------

def _esc(s: str) -> str:
    return html.escape(str(s or ""), quote=False)


def _inline_md(s: str) -> str:
    """Инлайн-разметка: **жирный** (без HTML-инъекций — текст уже экранирован)."""
    return re.sub(r"\*\*(.+?)\*\*", r"<b>\1</b>", s)


def _plan_html(plan: list, depth: int = 0) -> str:
    """План решения — чеклист с ✓/○ и зачёркиванием выполненных (T230 24.10:
    в письме план выглядел сырым текстом). Возвращает строки таблицы (или
    таблицу целиком на верхнем уровне)."""
    rows: list[str] = []
    for node in plan or []:
        if not isinstance(node, dict):
            continue
        text = _inline_md(_esc(node.get("text") or ""))
        if node.get("done"):
            cell = (f'<span style="color:#059669;font-weight:700;">✓</span> '
                    f'<span style="color:#6b7280;text-decoration:line-through;">{text}</span>')
        else:
            cell = (f'<span style="color:#9ca3af;">○</span> '
                    f'<span style="color:#1f2937;">{text}</span>')
        pad = 14 + 18 * depth
        rows.append(f'<tr><td style="padding:4px 0 4px {pad}px;'
                    f'font-size:13px;line-height:1.5;">{cell}</td></tr>')
        rows.append(_plan_html(node.get("children") or [], depth + 1))
    if depth == 0 and rows:
        return ('<table role="presentation" width="100%" cellpadding="0" cellspacing="0">'
                + "".join(rows) + "</table>")
    return "".join(rows)


def _text_to_html(text: str) -> str:
    """Текст → HTML: markdown-таблицы (строки с «|») → настоящие таблицы,
    остальное — абзацы. Грубая, но аккуратная конвертация для письма."""
    lines = text.splitlines()
    out: list[str] = []
    i = 0
    while i < len(lines):
        ln = lines[i]
        if ln.strip().startswith("|") and i + 1 < len(lines) \
                and not set(lines[i + 1].strip()) - set("|-: "):
            # разделитель «|---|---|» — ранее проверяли только ':', из-за чего
            # таблица рендерилась как текст (баг 24.10, T230)
            rows: list[list[str]] = []
            while i < len(lines) and lines[i].strip().startswith("|"):
                cells = [c.strip() for c in lines[i].strip().strip("|").split("|")]
                rows.append(cells)
                i += 1
            if rows:
                # инлайн-стили: почтовые клиенты (Gmail) вырезают <style> и классы
                out.append('<table cellpadding="6" cellspacing="0" '
                           'style="border-collapse:collapse;width:100%;margin:8px 0;'
                           'font-size:13px;border:1px solid #d1d5db;border-radius:8px;">')
                out.append("<tr>" + "".join(
                    f'<th style="background:#eef2ff;color:#3730a3;text-align:left;'
                    f'border:1px solid #d1d5db;padding:8px 10px;">'
                    f"{_inline_md(_esc(c))}</th>" for c in rows[0]) + "</tr>")
                for ri, r in enumerate(rows[1:]):
                    if all(not set(c) - set(":- ") for c in r if c):
                        continue  # разделитель
                    bg = "#ffffff" if ri % 2 else "#f9fafb"
                    out.append("<tr>" + "".join(
                        f'<td style="border:1px solid #d1d5db;padding:8px 10px;'
                        f'background:{bg};">{_inline_md(_esc(c))}</td>' for c in r)
                        + "</tr>")
                out.append("</table>")
            continue
        m_img = re.match(r"^!\[([^\]]*)\]\((https?://[^)\s]+)\)\s*$", ln.strip())
        if m_img:
            # картинка-строка (T233 24.10: план путешествия с картинками)
            alt, src = m_img.group(1), m_img.group(2)
            out.append(
                f'<div style="margin:10px 0;">'
                f'<img src="{html.escape(src, quote=True)}" '
                f'alt="{html.escape(alt, quote=True)}" '
                f'style="max-width:100%;width:100%;border-radius:10px;display:block;" /></div>')
            i += 1
            continue
        # markdown-заголовки → настоящие HTML-заголовки (T233 24.10: в письме
        # строки «## …» выглядели псевдоколками; владелец просил полноценный HTML)
        m_h = re.match(r"^(#{1,3})\s+(.*)$", ln.strip())
        if m_h:
            lvl = len(m_h.group(1))
            sizes = {1: ("22px", "26px"), 2: ("18px", "22px"), 3: ("15px", "19px")}
            fs, lh = sizes[lvl]
            out.append(
                f'<div style="font-size:{fs};line-height:{lh};font-weight:700;'
                f'color:#111827;margin:16px 0 6px 0;">'
                f"{_inline_md(_esc(m_h.group(2)))}</div>")
            i += 1
            continue
        if ln.strip() in ("---", "***", "___"):
            out.append('<div style="border-top:2px solid #e5e7eb;margin:14px 0;"></div>')
            i += 1
            continue
        # маркированные списки «- элемент»
        if re.match(r"^[-*]\s+", ln.strip()):
            items: list[str] = []
            while i < len(lines) and re.match(r"^[-*]\s+", lines[i].strip()):
                items.append(re.sub(r"^[-*]\s+", "", lines[i].strip()))
                i += 1
            out.append(
                '<ul style="margin:6px 0;padding-left:20px;">'
                + "".join(
                    f'<li style="margin:3px 0;font-size:14px;line-height:1.6;'
                    f'color:#1f2937;">{_inline_md(_esc(it))}</li>' for it in items)
                + "</ul>")
            continue
        if ln.strip():
            out.append(f"<p>{_inline_md(_esc(ln))}</p>")
        i += 1
    return "\n".join(out)


def _result_email_html(task_id: str, status: str, sections: list[tuple[str, str]]) -> str:
    """Современное адаптивное письмо: карточки-секции, инлайн-CSS (почтовые
    клиенты вырезают <style>), таблицы результатов рендерятся из markdown."""
    secs = "".join(
        f'<tr><td style="padding:0 0 16px 0;">'
        f'<div style="background:#ffffff;border:1px solid #e5e7eb;border-radius:12px;'
        f'padding:18px 20px;">'
        f'<div style="font-size:11px;font-weight:600;letter-spacing:.08em;'
        f'text-transform:uppercase;color:#9ca3af;margin-bottom:8px;">{_esc(title)}</div>'
        f'<div style="font-size:14px;line-height:1.6;color:#1f2937;">{content}</div>'
        f"</div></td></tr>"
        for title, content in sections)
    return f"""\
<!DOCTYPE html>
<html lang="ru"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="margin:0;padding:0;background:#f3f4f6;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;">
<div style="display:none;max-height:0;overflow:hidden;">Задача {task_id} — результат</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f3f4f6;padding:24px 12px;">
<tr><td align="center">
<table role="presentation" width="600" cellpadding="0" cellspacing="0" style="max-width:600px;width:100%;">
  <tr><td style="background:linear-gradient(135deg,#4f46e5,#7c3aed);border-radius:16px 16px 0 0;padding:24px 24px 20px;">
    <div style="font-size:12px;font-weight:600;letter-spacing:.12em;text-transform:uppercase;color:#c7d2fe;">Личный ассистент</div>
    <div style="font-size:20px;font-weight:700;color:#ffffff;margin-top:6px;">{_esc(task_id)}</div>
    <div style="margin-top:10px;"><span style="display:inline-block;padding:3px 12px;border-radius:999px;background:rgba(255,255,255,.18);color:#ffffff;font-size:12px;font-weight:600;">{_esc(status)}</span></div>
  </td></tr>
  <tr><td style="background:#f9fafb;border:1px solid #e5e7eb;border-top:0;border-radius:0 0 16px 16px;padding:20px;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0">{secs}</table>
    <div style="text-align:center;color:#9ca3af;font-size:11px;padding-top:4px;">
      Ответьте на это письмо — оно станет уточнением к задаче
    </div>
  </td></tr>
</table>
</td></tr></table>
</body></html>"""


def _send_accounts() -> list[dict]:
    """Аккаунты с галочкой «отправлять»; фолбэк — ящик из старой формы
    «Уведомления → Email» (как в поллере), чтобы отправка работала без
    дублирования настроек (T002 24.10)."""
    accs = [a for a in _accounts() if a.get("send")]
    if not accs:
        try:
            from server import notify
            c = notify._em_cfg()
            if c:
                accs = [{"label": "notify-email", "send": True,
                         "login": c.get("smtp_user") or c.get("imap_user") or "",
                         "password": c.get("smtp_pass") or c.get("imap_pass") or "",
                         "smtp_host": c.get("smtp_host") or "",
                         "smtp_port": c.get("smtp_port") or 465}]
        except Exception:
            accs = []
    return accs


def _send_ack(to_addr: str, subject: str, body: str,
              reply_mid: str | None = None) -> None:
    """Моментальная квитанция владельцу на его письмо (25.10: «должно
    моментальное реагирование»): короткий ответ «задача создана / уточнение
    принято» сразу после обработки письма, не дожидаясь результата. В фоне,
    в первом потоке; сбой отправки не влияет на обработку письма."""
    import logging
    import threading

    def _run() -> None:
        for a in _send_accounts():
            try:
                _smtp_send(a, to_addr, subject, body, reply_mid=reply_mid)
                return
            except Exception as e:
                logging.getLogger("uvicorn").warning(
                    "email ack: %s -> %s: %s", a.get("label") or "?",
                    to_addr, str(e)[:160])

    threading.Thread(target=_run, daemon=True).start()


def send_task_result(task_id: str) -> dict:
    """Отправить результат задачи письмом (T227): перебор аккаунтов с флагом
    send=True в порядке списка; первая успешная отправка — остальные
    пропускаются. Можно указать получателей в настройках."""
    from server import store
    from server import settings as settings_mod
    t = store.read_task(task_id) or {}
    accs = _send_accounts()
    if not accs:
        store.append_log(task_id, "✉ email_result: нет аккаунтов с галочкой «отправлять» — письмо не ушло")
        return {"ok": False, "error": "нет send-аккаунтов"}
    # получатели из настроек
    data = settings_mod.read_settings() or {}
    email_cfg = data.get("email") or {}
    notify_cfg = data.get("notify") or {}
    notify_email = notify_cfg.get("email") or {}
    recipients_raw = (email_cfg.get("task_result_recipients") or
                      email_cfg.get("result_recipients") or
                      email_cfg.get("recipients") or
                      notify_email.get("task_result_recipients") or
                      notify_email.get("recipients") or "")
    recipients = _parse_recipients(recipients_raw)
    # полный текст результата: release хранит result урезанным до 2000 символов
    # (баг 24.10, T233: в письмо уходил обрезок плана). По правилу T020 полный
    # отчёт публикуется заметкой — если самая длинная заметка заметно полнее
    # result, берём её как основу письма (без дублирования переписки).
    result_txt = (t.get("result") or "").strip()
    _notes_all = [n for n in (t.get("notes") or []) if n.strip()]
    longest_note = max(_notes_all, key=len) if _notes_all else ""
    main_text = result_txt
    if len(longest_note) > len(result_txt) * 1.5:
        main_text = longest_note
    # только актуальный ответ, без дублирования (уточнение владельца 24.10,
    # T230): тело задачи и переписка чата в письмо не попадают — там уже
    # прочитанное; в письме результат (+ план прогресса, если есть)
    parts = [f"Задача {task_id} — результат",
             "=" * 40,
             main_text or "(result пуст)"]
    for att in t.get("attachments") or []:
        parts.append(f"\n--- Файл {att} ---\n" + _attachment_text(att))
    text = "\n".join(parts)
    # HTML-версия (современный шаблон): результат и план — карточками
    _sec: list[tuple[str, str]] = [("Результат", _text_to_html(
        main_text or "(result пуст)"))]
    _plan = t.get("plan") or []
    if _plan:
        _sec.append(("План решения", _plan_html(_plan)))
    try:
        email_html = _result_email_html(
            task_id, str(t.get("status") or "done"), _sec)
    except Exception:
        email_html = None  # сбой вёрстки не должен отменять текстовое письмо
    last_err = ""
    # бинарные вложения задачи (картинки/PDF ≤ 20 МБ) — в письмо (T245 25.10)
    _bin_atts = [r for r in (t.get("attachments") or [])
                 if (lambda p: p.is_file() and p.stat().st_size <= 20 * 1024 * 1024
                     and ((p.suffix or "").lower()
                          in (".jpg", ".jpeg", ".png", ".gif", ".webp", ".pdf")))(
                     config.STATE / "inbox" / r)]
    # если получатели указаны — отправляем на них (по первому рабочему отправителю)
    if recipients:
        for a in accs:
            for to_addr in recipients:
                try:
                    _smtp_send(a, to_addr, f"[Ассистент] {task_id}: результат",
                              text, html=email_html, attach_files=_bin_atts)
                    store.append_log(task_id,
                                     f"✉ email_result: результат отправлен на {to_addr} "
                                     f"({a.get('label')}); остальные получатели пропущены")
                    return {"ok": True, "account": a.get("label"), "to": to_addr}
                except Exception as e:
                    last_err = str(e)[:200]
                    store.append_log(task_id, f"✉ email_result: {a.get('label')} -> {to_addr} — ошибка: {last_err}")
        store.append_log(task_id, "✉ email_result: ни один аккаунт не смог отправить — письмо не ушло")
        return {"ok": False, "error": last_err}
    # обратная совместимость: отправляем на логин отправителя
    for a in accs:
        to_addr = a.get("login") or ""
        try:
            _smtp_send(a, to_addr, f"[Ассистент] {task_id}: результат",
                              text, html=email_html, attach_files=_bin_atts)
            store.append_log(task_id,
                             f"✉ email_result: результат отправлен на {to_addr} "
                             f"({a.get('label')}); остальные аккаунты пропущены")
            return {"ok": True, "account": a.get("label"), "to": to_addr}
        except Exception as e:
            last_err = str(e)[:200]
            store.append_log(task_id, f"✉ email_result: {a.get('label')} — ошибка: {last_err}")
    store.append_log(task_id, "✉ email_result: ни один аккаунт не смог отправить — письмо не ушло")
    return {"ok": False, "error": last_err}


# --- T002 (24.10): механический поллер почты — письма как задачи -------------
# Независимый от ИИ-агентов серверный цикл: раз в poll_s проверяет ящики с
# галочкой «собирать почту», новые письма от разрешённых отправителей
# (notify.email.allow_from) превращает в задачи:
#   - тема без номера задачи  → НОВАЯ задача (email_result=true, source=email);
#   - в теме есть T<n>        → уточнение к задаче T<n>.
# Тело письма — текст задачи; дедуп по Message-ID (state/meta/email-poll-state).

_POLL_SEEN_PATH = config.META / "email-poll-state.json"
_TASK_RE = re.compile(r"\b(?:\d{4}-\d{1,2}-\d{2}-)?T\d{1,4}\b", re.IGNORECASE)
_SEEN_MAIL: set[str] = set()


def _poll_state_load() -> set[str]:
    try:
        data = json.loads(_POLL_SEEN_PATH.read_text())
        if isinstance(data, list):
            return set(data)
    except (OSError, json.JSONDecodeError):
        pass
    return set()


def _poll_state_save(seen: set[str]) -> None:
    try:
        config.META.mkdir(parents=True, exist_ok=True)
        _POLL_SEEN_PATH.write_text(json.dumps(sorted(seen)[-2000:]))
    except OSError:
        pass


def _letter_attachments(msg) -> list[str]:
    """Сохранить вложения письма в state/inbox (25.10: поллер брал только
    текст — файл владельца не попадал в задачу). Возвращает список rel,
    как в tasks.attachments. Текстовые части (само письмо) не сохраняем."""
    from server import store
    rels: list[str] = []
    for part in (msg.walk() if msg.is_multipart() else []):
        name = part.get_filename()
        if not name:
            continue
        ct = part.get_content_type()
        if ct in ("text/plain", "text/html"):
            continue
        data = part.get_payload(decode=True) or b""
        try:
            rels.append(store.save_inbox_attachment(name, data))
        except OSError:
            continue  # сбой диска не должен отменять обработку письма
    return rels


def _msg_body(msg) -> str:
    """Текст письма: text/plain или text/html (с грубой чисткой тегов)."""
    body = ""
    if msg.is_multipart():
        for part in msg.walk():
            ct = part.get_content_type()
            if ct == "text/plain" and not body:
                body = part.get_payload(decode=True).decode("utf-8", "replace")
            elif ct == "text/html" and not body:
                body = re.sub(r"<[^>]+>", " ", part.get_payload(decode=True)
                              .decode("utf-8", "replace"))
    else:
        payload = msg.get_payload(decode=True) or b""
        body = payload.decode("utf-8", "replace")
        if msg.get_content_type() == "text/html":
            body = re.sub(r"<[^>]+>", " ", body)
    return re.sub(r"[ \t]+", " ", body).strip()


def _allowed_senders() -> set[str]:
    """Разрешённые отправители из настроек «Уведомления и управление» → Email →
    «письма только от» (notify.email.allow_from, через запятую)."""
    em = (read_settings().get("notify") or {}).get("email") or {}
    return {a.strip().lower() for a in (em.get("allow_from") or "").split(",")
            if a.strip()}


def _poll_accounts() -> list[dict]:
    """Ящики-источники для поллера: collect-аккаунты «Email», иначе старая
    форма «Уведомления → Email» (T002 24.10)."""
    accs = [a for a in _accounts() if a.get("collect")]
    if not accs:
        try:
            from server import notify
            c = notify._em_cfg()
            if c:
                accs = [{
                    "label": "notify-email", "provider": "custom",
                    "login": c.get("imap_user") or "",
                    "password": c.get("imap_pass") or "",
                    "imap_host": c.get("imap_host") or "",
                    "imap_port": c.get("imap_port") or 993,
                    "smtp_host": c.get("smtp_host") or "",
                    "smtp_port": c.get("smtp_port") or 465,
                    "collect": True, "send": True,
                }]
        except Exception:
            accs = []
    return accs


def poll_accounts_once() -> dict:
    """Один проход по всем collect-аккаунтам: UNSEEN → задачи/уточнения.
    Если аккаунтов нет, но заполнена старая форма «Уведомления → Email»
    (notify.email) — используем её как ящик-источник (T002 24.10: владельцу
    удобно настраивать старый блок; поведение то же — письма становятся
    задачами, а не командами).
    Возвращает счётчики (для тестов и лога)."""
    from server import store
    allow = _allowed_senders()
    seen = _poll_state_load() | _SEEN_MAIL
    stats = {"checked": 0, "new_tasks": 0, "notes": 0, "skipped_sender": 0,
             "errors": 0}
    if not allow:
        # безопасный дефолт: список отправителей пуст — письма не превращаем
        # в задачи (иначе любой спам стал бы задачей)
        return stats
    accs = _poll_accounts()
    for acc in accs:
        stats["checked"] += 1
        m = None
        try:
            m = _imap_connect(acc)
            m.login(acc.get("login") or "", acc.get("password") or "")
            m.select("INBOX")
            typ, data = m.search(None, "UNSEEN")
            if typ != "OK":
                continue
            ids = (data[0] or b"").split()
            for num in ids[-10:]:
                typ, parts = m.fetch(num, "(RFC822)")
                if typ != "OK":
                    continue
                raw = b"".join(p[1] for p in parts if isinstance(p, tuple))
                import email as email_mod
                msg = email_mod.message_from_bytes(raw)
                frm = (parseaddr(msg.get("From") or "")[1] or "").lower()
                subj = _dec_hdr(msg.get("Subject") or "")
                mid = (msg.get("Message-ID") or f"{frm}:{subj}:"
                       f"{msg.get('Date') or ''}").strip()
                # Свои письма-результаты (X-Assistant-Sent) — не уточнения,
                # даже если From попал в allow_from (T240 24.10: петля
                # «release → письмо → уточнение → reopen»). mid вычисляется
                # ДО этой ветки (баг 25.10: UnboundLocalError прерывал весь
                # пасс аккаунта, и письма владельца после своего письма
                # не обрабатывались вовсе).
                if (msg.get("X-Assistant-Sent") or "").strip():
                    stats["skipped_sender"] += 1
                    seen.add(mid)
                    try:
                        m.store(num, "+FLAGS", "\\Seen")
                    except Exception:
                        pass
                    continue
                if mid in seen:
                    continue
                seen.add(mid)
                if frm not in allow:
                    stats["skipped_sender"] += 1
                    # письмо от чужого отправителя не должно пропадать без
                    # следа (25.10: владелец не понимал, почему «нет реакции»)
                    import logging
                    logging.getLogger("uvicorn").warning(
                        "email poll: письмо от %s («%s») проигнорировано — "
                        "отправитель не в allow_from", frm, subj[:80])
                    continue
                body = _msg_body(msg)
                atts = _letter_attachments(msg)
                text = (subj + "\n\n" + body).strip() or "(письмо без темы и текста)"
                # у create_task нет параметра email_result (баг 24.10: TypeError
                # молча съедал письмо) — ставим флаг следом через update_task
                mt = _TASK_RE.search(subj or "")
                if mt:
                    # в теме может быть как полный id «2026-10-24-T230», так и
                    # короткое «T230» — резолвим к существующей задаче (баг 24.10:
                    # короткий id давал KeyError и письмо становилось дублем-задачей)
                    tid = mt.group(0).upper()
                    if not store.read_task(tid):
                        full = store.find_task_by_short_id(tid)
                        if full:
                            tid = full
                    try:
                        store.append_note(tid, f"Письмо от {frm} (тема: {subj}):\n\n"
                                          + (body or "(пусто)")[:8000])
                        stats["notes"] += 1
                        if atts:
                            # вложения письма-уточнения линкуются к задаче
                            t0 = store.read_task(tid) or {}
                            store.update_task(tid, attachments=list(
                                t0.get("attachments") or []) + atts)
                        store.append_log(tid, f"✉ уточнение из письма {frm}")
                        # моментальная квитанция: уточнение принято (25.10)
                        _send_ack(frm, f"[Ассистент] {tid}: уточнение принято",
                                  "Уточнение получено и добавлено к задаче "
                                  f"{tid}. Результат придёт отдельным письмом.",
                                  reply_mid=mid)
                    except KeyError:
                        # задачи с таким номером нет — создаём новую
                        nt = store.create_task(text=text[:20000], source="email",
                                               attachments=atts)
                        store.update_task(nt["id"], email_result=True)
                        stats["new_tasks"] += 1
                        _send_ack(frm, f"[Ассистент] задача {nt['id']} создана",
                                  f"Письмо принято: задача {nt['id']} создана и "
                                  "взята в работу. Результат придёт отдельным "
                                  "письмом.", reply_mid=mid)
                else:
                    nt = store.create_task(text=text[:20000], source="email",
                                           attachments=atts)
                    store.update_task(nt["id"], email_result=True)
                    stats["new_tasks"] += 1
                    import logging
                    logging.getLogger("uvicorn").info(
                        "email poll: письмо от %s → задача %s", frm, nt["id"])
                    # моментальная квитанция: письмо принято (25.10)
                    _send_ack(frm, f"[Ассистент] задача {nt['id']} создана",
                              f"Письмо принято: задача {nt['id']} создана и "
                              "взята в работу. Результат придёт отдельным "
                              "письмом.", reply_mid=mid)
                try:
                    m.store(num, "+FLAGS", "\\Seen")
                except Exception:
                    pass
        except Exception as ex:
            # ошибки поллера не молча: без лога письмо «съедалось» без задачи
            import logging, traceback
            logging.getLogger("uvicorn").warning(
                "email poll %s: %s: %s", acc.get("label") or acc.get("login"),
                type(ex).__name__, str(ex)[:200])
            stats["errors"] += 1
        finally:
            try:
                if m is not None:
                    m.logout()
            except Exception:
                pass
    _SEEN_MAIL.clear()
    _SEEN_MAIL.update(seen)
    _poll_state_save(seen)
    return stats


_POLL_TASK: dict = {}

_POLL_SUBPROC_TIMEOUT_S = 300


def _poll_pass_subprocess() -> dict:
    """Один пасс опроса в ОТДЕЛЬНОМ подпроцессе (уточнение владельца 24.10
    «быстрый скрипт, реагирующий на почту»): зависший IMAP/сокет не может
    убить цикл навсегда — таймаут убивает подпроцесс, цикл продолжается."""
    import logging, subprocess, sys
    r = subprocess.run(
        [sys.executable, "-m", "server.email_poll_once"],
        capture_output=True, text=True, timeout=_POLL_SUBPROC_TIMEOUT_S,
        cwd=str(config.ROOT))
    # ошибки внутри подпроцесса (gaierror при DNS-сбое и т.п.) раньше
    # пропадали целиком — письмо «ждало» 20+ минут без единой записи в логе
    err = (r.stderr or "").strip()
    if err:
        logging.getLogger("uvicorn").warning(
            "email poll pass stderr: %s", err[-400:])
    try:
        return json.loads((r.stdout or "").strip().splitlines()[-1])
    except (ValueError, IndexError):
        return {"errors": 1}


_IDLE_WATCH_TIMEOUT_S = 300  # чуть больше _IDLE_WAIT_S наблюдателя


def _idle_watch_subprocess() -> tuple[int, str]:
    """IDLE-наблюдатель в подпроцессе (реальное время, T235 24.10): возвращает
    (42, stderr), если почтовый сервер сообщил о новом письме (обрабатываем
    немедленно), (0, …) — тишина, (125, причина) — сбой наблюдателя."""
    import subprocess, sys
    try:
        r = subprocess.run(
            [sys.executable, "-m", "server.email_idle_watch"],
            capture_output=True, text=True, timeout=_IDLE_WATCH_TIMEOUT_S,
            cwd=str(config.ROOT))
        return r.returncode, (r.stderr or "").strip()
    except subprocess.TimeoutExpired as ex:
        err = ex.stderr or ""
        if isinstance(err, bytes):
            err = err.decode("utf-8", "replace")
        return 0, err.strip()


async def _accounts_poll() -> None:
    import asyncio
    import logging
    lg = logging.getLogger("uvicorn")
    while True:
        interval = 60  # дефолт: сбой чтения настроек не должен убить цикл
        try:
            em = (read_settings().get("notify") or {}).get("email") or {}
            interval = max(30, min(600, int(em.get("poll_s") or 60)))
            if em.get("enabled") is False:
                await asyncio.sleep(interval)
                continue
            # реальное время: IDLE-наблюдатель будит нас в момент прихода
            # письма; если IDLE не поддержан/сбой — обычный опрос по интервалу
            rc, idle_err = await asyncio.to_thread(_idle_watch_subprocess)
            if idle_err:
                lg.warning("email idle: %s", idle_err[-300:])
            try:
                st = await asyncio.to_thread(_poll_pass_subprocess)
            except Exception as ex:
                lg.warning("email poll pass failed: %s: %s",
                           type(ex).__name__, str(ex)[:200])
                st = {}
            if st.get("errors"):
                lg.warning("email poll pass: %s ошибок", st["errors"])
            if st.get("new_tasks") or st.get("notes"):
                lg.info("email poll: задачи %s, уточнения %s",
                        st["new_tasks"], st["notes"])
        except Exception as ex:
            lg.warning("email poll loop: %s: %s", type(ex).__name__, str(ex)[:200])
            await asyncio.sleep(interval)
            continue
        if rc != 42:
            # тихий заход наблюдателя — спим до следующего цикла
            await asyncio.sleep(interval)


def start_poller() -> None:
    """Вызывается из main._lifespan вместе с notify.start()."""
    import asyncio
    if "poll" not in _POLL_TASK:
        _POLL_TASK["poll"] = asyncio.create_task(_accounts_poll())
