"""Почтовые аккаунты IMAP/SMTP, Exchange Server и Microsoft 365.

Аккаунты хранятся в state/settings.json под ключом `email_accounts` (файл
chmod 600; пароли наружу не отдаются — только флаг has_password). У каждого
аккаунта флаги: `collect` — собирать входящие, `send` — разрешена отправка.
Пароль — «пароль приложения» (mail.ru: Настройки → Безопасность → Пароли для
внешних приложений; Gmail: 2FA + App Password).

Только stdlib (imaplib/smtplib/email) — без новых зависимостей.
"""
from __future__ import annotations

import hashlib
import html
import imaplib
import json
import re
import secrets
import smtplib
import ssl
import time
from email import policy as email_policy
from email.header import decode_header, make_header
from email.message import EmailMessage
from email.parser import BytesParser
from email.utils import parseaddr, formatdate

from fastapi import APIRouter, HTTPException
from starlette.concurrency import run_in_threadpool

from server import config, exchange_mail
from server.settings import read_settings, write_settings
from server.smtp_pool import (SMTPOutcomeUnknown, SMTPPool, SMTPRecipientRejected,
                              SMTPUnavailable, connection_key)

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
_SMTP_POOL = SMTPPool()
_DEVICE_LOGINS: dict[str, dict] = {}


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
    _SMTP_POOL.retain(accs)


def _find(accs: list[dict], acc_id: str) -> dict:
    for a in accs:
        if a.get("id") == acc_id:
            return a
    raise HTTPException(404, "аккаунт не найден")


def _view(a: dict) -> dict:
    result = {k: a.get(k) for k in
              ("id", "label", "provider", "login", "imap_host", "imap_port",
               "smtp_host", "smtp_port", "collect", "send")}
    if a.get("provider") == exchange_mail.EWS_PROVIDER:
        result["ews_url"] = a.get("ews_url")
    return result


def _account_login(payload: dict) -> str:
    login = str(payload.get("login") or "").strip()
    if login.count("@") != 1 or not all(login.split("@")) or re.search(r"[\s:\x00-\x1f]", login):
        raise HTTPException(400, "логин — полный email-адрес")
    return login


def _tls_port(value: object, protocol: str) -> int:
    if not re.fullmatch(r"[0-9]{1,5}", str(value)) or not 1 <= int(value) <= 65535:
        raise HTTPException(400, f"Порт {protocol} должен быть целым числом от 1 до 65535.")
    return int(value)


def _mail_host(value: str, protocol: str) -> str:
    host = value.strip()
    if host and (len(host) > 253 or re.search(r"[\s/@?#\\\x00-\x1f]", host)):
        raise HTTPException(400, f"Укажите имя сервера {protocol} без протокола и данных для входа.")
    return host


def _replacement(accounts: list[dict], login: str, replace_id: str) -> dict | None:
    matches = [a for a in accounts if (a.get("login") or "").lower() == login.lower()]
    if replace_id and len(matches) == 1 and matches[0]["id"] == replace_id:
        return matches[0]
    if matches or replace_id:
        raise HTTPException(409, "Проверьте, какой существующий ящик нужно заменить.")
    return None


def _read_only_account(payload: dict, provider: str) -> dict:
    return {
        "id": secrets.token_hex(4), "provider": provider, "login": _account_login(payload),
        "label": str(payload.get("label") or "").strip() or "ящик",
        "imap_host": "", "imap_port": 0, "smtp_host": "", "smtp_port": 0,
        "collect": False, "send": False,
    }


def _save_read_only_account(account: dict, replace_id: str, previous: dict | None) -> dict:
    accounts = _accounts()
    current = _replacement(accounts, account["login"], replace_id)
    if current != previous:
        raise HTTPException(409, "Настройки ящика изменились во время проверки. Повторите подключение.")
    if current:
        account["id"] = current["id"]
        # Renewing EWS credentials must not stop inbox and calendar collection.
        if current.get("provider") == account["provider"] == exchange_mail.EWS_PROVIDER:
            account["collect"] = current.get("collect") is True
        accounts[accounts.index(current)] = account
    else:
        accounts.append(account)
    _save_accounts(accounts)
    return _view(account)


async def _exchange_messages(account: dict, folder: str, limit: int, *,
                             include_body: bool = False) -> tuple[list[dict], int]:
    token = ""
    if account["provider"] == exchange_mail.GRAPH_PROVIDER:
        auth = await run_in_threadpool(exchange_mail.refresh, account)
        token = auth["access_token"]
        if updated := auth.get("refresh_token"):
            accounts = _accounts()
            current = next((a for a in accounts if a["id"] == account["id"]), None)
            if current == account and updated != current.get("token"):
                current["token"] = updated
                _save_accounts(accounts)
    return await run_in_threadpool(exchange_mail.messages, account, folder, limit,
                                   include_body=include_body, access_token=token)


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
    if not a.get("smtp_host"):
        raise SMTPUnavailable()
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
    expected = connection_key(a)

    def current():
        # The legacy notification account has no stable ID. Its session is
        # always closed after one send and never enters the idle pool.
        if not a.get("id"):
            return True
        return any(other.get("id") == a["id"] and other.get("send") is True
                   and connection_key(other) == expected for other in _accounts())

    _SMTP_POOL.send(a, msg, context=_CTX, current=current)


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
    if provider == exchange_mail.EWS_PROVIDER:
        account = _read_only_account(payload, provider)
        replace_id = str(payload.get("replace_id") or "")
        previous = _replacement(_accounts(), account["login"], replace_id)
        password = str(payload.get("password") or "").strip()
        if not password:
            raise HTTPException(400, "Введите пароль приложения Exchange.")
        default = exchange_mail.OZON_EWS if account["login"].lower().endswith("@ozon.ru") else ""
        try:
            account["ews_url"] = exchange_mail.ews_url(str(payload.get("ews_url") or default).strip())
            if account["ews_url"].lower() == exchange_mail.OZON_EWS.lower():
                code, separator, domain_password = password.partition(":")
                if not (code and separator and domain_password):
                    raise exchange_mail.MailError("Для Ozon введите код приложения и доменный пароль через двоеточие.")
            account["password"] = password
            await _exchange_messages(account, "INBOX", 1)
        except exchange_mail.MailError:
            raise HTTPException(400, "Проверьте HTTPS-адрес Exchange и данные для входа.") from None
        return {"ok": True, "account": _save_read_only_account(account, replace_id, previous)}
    if provider not in PRESETS:
        raise HTTPException(400, "Недоступный тип ящика. Для Microsoft 365 используйте вход OAuth.")
    login = _account_login(payload)
    password = str(payload.get("password") or "")
    preset = PRESETS[provider]
    acc = {
        "id": secrets.token_hex(4),
        "label": label,
        "provider": provider,
        "login": login,
        "imap_host": _mail_host(str(payload.get("imap_host") or preset["imap_host"]), "IMAP"),
        "imap_port": _tls_port(payload.get("imap_port", preset["imap_port"]), "IMAP"),
        "smtp_host": _mail_host(str(payload.get("smtp_host") or preset["smtp_host"]), "SMTP"),
        "smtp_port": _tls_port(payload.get("smtp_port", preset["smtp_port"]), "SMTP"),
        "collect": bool(payload.get("collect", True)),
        "send": bool(payload.get("send", False)),
    }
    if provider == "custom" and not acc["imap_host"]:
        raise HTTPException(400, "Укажите сервер входящей почты IMAP.")
    if acc["send"] and not acc["smtp_host"]:
        raise HTTPException(400, "Для отправки укажите сервер исходящей почты SMTP.")
    if not password:
        raise HTTPException(400, "нужен пароль приложения")
    acc["password"] = password
    acc["smtp_revision"] = secrets.token_hex(16)
    accs = _accounts()
    if any(str(a.get("login") or "").casefold() == login.casefold() for a in accs):
        raise HTTPException(409, "такой логин уже подключён")
    accs.append(acc)
    _save_accounts(accs)
    return {"ok": True, "account": _view(acc)}


@router.post("/accounts/microsoft365/device")
async def start_microsoft_login(payload: dict) -> dict:
    account = _read_only_account(payload, exchange_mail.GRAPH_PROVIDER)
    replace_id = str(payload.get("replace_id") or "")
    previous = _replacement(_accounts(), account["login"], replace_id)
    now = time.monotonic()
    for key in list(_DEVICE_LOGINS):
        if _DEVICE_LOGINS[key]["expires"] <= now:
            _DEVICE_LOGINS.pop(key)
    if len(_DEVICE_LOGINS) >= 16:
        raise HTTPException(429, "Слишком много незавершённых входов. Повторите позже.")
    try:
        tenant, client_id = exchange_mail.application(str(payload.get("tenant") or "").strip(),
                                                      str(payload.get("client_id") or "").strip())
        flow = await run_in_threadpool(exchange_mail.begin_login, tenant, client_id)
    except exchange_mail.MailError:
        raise HTTPException(400, "Проверьте идентификатор приложения и организацию Microsoft Entra.") from None
    if not flow.get("device_code") or not flow.get("user_code"):
        raise HTTPException(502, "Microsoft не выдал код входа.")
    interval = max(5, int(flow.get("interval", 5)))
    login_id = secrets.token_urlsafe(24)
    account.update(tenant=tenant, client_id=client_id)
    now = time.monotonic()
    _DEVICE_LOGINS[login_id] = {
        "account": account, "device_code": flow["device_code"], "replace_id": replace_id,
        "previous": previous, "expires": now + min(int(flow.get("expires_in", 900)), 900),
        "next_poll": now + interval, "interval": interval, "checking": False,
    }
    return {"login_id": login_id, "user_code": flow["user_code"], "retry_after": interval}


@router.delete("/accounts/microsoft365/device/{login_id}")
async def cancel_microsoft_login(login_id: str) -> dict:
    _DEVICE_LOGINS.pop(login_id, None)
    return {"ok": True}


@router.post("/accounts/microsoft365/device/complete")
async def finish_microsoft_login(payload: dict) -> dict:
    login_id = str(payload.get("login_id") or "")
    flow = _DEVICE_LOGINS.get(login_id)
    now = time.monotonic()
    if not flow or flow["expires"] <= now:
        _DEVICE_LOGINS.pop(login_id, None)
        raise HTTPException(400, "Код Microsoft истёк. Начните вход заново.")
    if flow["checking"] or flow["next_poll"] > now:
        return {"pending": True, "retry_after": flow["interval"]}
    flow["checking"] = True
    account = flow["account"]
    try:
        auth = await run_in_threadpool(exchange_mail.complete_login, account, flow["device_code"])
        await run_in_threadpool(exchange_mail.messages, account, "INBOX", 1,
                                access_token=auth["access_token"])
    except exchange_mail.OAuthError as exc:
        if exc.code in ("authorization_pending", "slow_down"):
            if exc.code == "slow_down":
                flow["interval"] += 5
            flow["next_poll"] = time.monotonic() + flow["interval"]
            return {"pending": True, "retry_after": flow["interval"]}
        _DEVICE_LOGINS.pop(login_id, None)
        raise HTTPException(400, "Microsoft отклонил вход. Начните вход заново.") from None
    except exchange_mail.MailError:
        _DEVICE_LOGINS.pop(login_id, None)
        raise HTTPException(400, "Проверьте адрес ящика и разрешение Mail.Read.") from None
    finally:
        flow["checking"] = False
    if _DEVICE_LOGINS.pop(login_id, None) is None:
        raise HTTPException(409, "Вход Microsoft отменён. Начните его заново.")
    account["token"] = auth["refresh_token"]
    return {"pending": False, "account": _save_read_only_account(
        account, flow["replace_id"], flow["previous"])}


@router.patch("/accounts/{acc_id}")
async def patch_account(acc_id: str, payload: dict) -> dict:
    accs = _accounts()
    acc = _find(accs, acc_id)
    if acc.get("provider") in exchange_mail.PROVIDERS:
        # collect разрешён: EWS-сбор только для чтения (FindItem/GetItem),
        # его ждёт inbox_collector. send/password для exchange по-прежнему
        # только через повторное подключение.
        if payload.get("send") or payload.get("password"):
            raise HTTPException(400, "Этот ящик доступен для ручного чтения. Для смены входа подключите его заново.")
    if payload.get("send") and not acc.get("smtp_host"):
        raise HTTPException(400, "для отправки нужен smtp_host")
    if "label" in payload:
        acc["label"] = str(payload["label"] or "").strip() or acc["label"]
    if "collect" in payload:
        acc["collect"] = bool(payload["collect"])
    if "send" in payload:
        if bool(payload["send"]) != acc.get("send"):
            acc["smtp_revision"] = secrets.token_hex(16)
        acc["send"] = bool(payload["send"])
    if str(payload.get("password") or "").strip():
        acc["password"] = str(payload["password"])
        acc["smtp_revision"] = secrets.token_hex(16)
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
    """Проверка входа по IMAP и, если настроен сервер, по SMTP."""
    acc = _find(_accounts(), acc_id)
    if acc.get("provider") in exchange_mail.PROVIDERS:
        try:
            await _exchange_messages(acc, "INBOX", 1)
        except exchange_mail.MailError:
            return {"ok": False, "imap": False, "smtp": False,
                    "errors": ["Не удалось войти. Подключите ящик заново."]}
        return {"ok": True, "imap": False, "smtp": False, "errors": []}
    return await run_in_threadpool(_check_mail_servers, acc)


def _check_mail_servers(acc: dict) -> dict:
    """Authenticate only. Never expose the mail server's raw error text."""
    errors = []
    imap_ok = smtp_ok = False
    try:
        m = _imap_connect(acc)
        try:
            m.login(acc.get("login") or "", acc.get("password") or "")
        finally:
            m.logout()
        imap_ok = True
    except Exception:
        errors.append("Проверьте сервер IMAP, порт и данные для входа.")
    smtp_host = acc.get("smtp_host")
    if smtp_host:
        try:
            with smtplib.SMTP_SSL(smtp_host, int(acc.get("smtp_port") or 465),
                                  context=_CTX, timeout=20) as s:
                s.login(acc.get("login") or "", acc.get("password") or "")
            smtp_ok = True
        except Exception:
            errors.append("Проверьте сервер SMTP, порт и данные для входа.")
    return {"ok": imap_ok and (smtp_ok or not smtp_host), "imap": imap_ok, "smtp": smtp_ok,
            "errors": errors}


@router.get("/accounts/{acc_id}/messages")
async def fetch_messages(acc_id: str, limit: int = 15, folder: str = "INBOX") -> dict:
    """Последние письма ящика (только заголовки — от, тема, дата, прочитано)."""
    acc = _find(_accounts(), acc_id)
    limit = max(1, min(int(limit or 15), 50))
    if acc.get("provider") in exchange_mail.PROVIDERS:
        try:
            rows, _ = await _exchange_messages(acc, folder, limit)
        except exchange_mail.MailError as exc:
            raise HTTPException(502, str(exc)) from exc
        fields = ("uid", "from_name", "from_addr", "subject", "date", "seen")
        return {"account": _view(acc), "messages": [{k: row[k] for k in fields} for row in rows]}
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
    return _message_headers(email.message_from_bytes(raw))


def _message_headers(msg) -> dict:
    frm = _dec_hdr(msg.get("From"))
    addr = parseaddr(frm)[1]
    return {"from_name": _dec_hdr(parseaddr(frm)[0]), "from_addr": addr,
            "subject": _dec_hdr(msg.get("Subject")),
            "date": _dec_hdr(msg.get("Date"))}


_CLONE_MAIL_BYTES = 256 * 1024
_CLONE_MAIL_CHARS = 4000
_CLONE_MAIL_LIMIT = 5


def _mail_html_to_text(body: str) -> str:
    body = re.sub(r"<(script|style)\b[^>]*>.*?</\1\s*>", " ", body,
                  flags=re.IGNORECASE | re.DOTALL)
    return html.unescape(re.sub(r"<[^>]+>", " ", body))


def _clone_mail_message(raw: bytes, uid: bytes, metadata: bytes) -> dict:
    partial = len(raw) > _CLONE_MAIL_BYTES
    message = BytesParser(policy=email_policy.default).parsebytes(raw, headersonly=partial)
    body = ""
    files_omitted = False
    if not partial:
        files_omitted = any(part.is_attachment() or part.get_filename()
                            for part in message.walk())
        part = message.get_body(preferencelist=("plain", "html"))
        if part is not None:
            try:
                body = part.get_content(errors="replace")
            except (LookupError, KeyError, ValueError):
                partial = True
            if part.get_content_type() == "text/html":
                body = _mail_html_to_text(body)
    body = body.strip()
    row = {
        **_message_headers(message),
        "uid": uid.decode("ascii"),
        "message_id": str(message.get("Message-ID", ""))[:500],
        "in_reply_to": str(message.get("In-Reply-To", ""))[:500],
        "seen": b"\\seen" in [flag.lower() for flag in imaplib.ParseFlags(metadata)],
        "body": body[:_CLONE_MAIL_CHARS],
        "body_partial": partial or len(body) > _CLONE_MAIL_CHARS,
        "files_omitted": files_omitted,
    }
    references = re.findall(r"<[^<>\s]+>", str(message.get("References", "")))
    if references or row["in_reply_to"]:
        row["thread_id"] = (references[0] if references else row["in_reply_to"])[:300]
    return row


def _clone_mail_snapshot(account: dict, folder: str) -> dict:
    messages = []
    missed = 0
    with _imap_connect(account) as client:
        client.login(account.get("login") or "", account.get("password") or "")
        status, _ = client.select(folder, readonly=True)
        if status != "OK":
            raise ValueError("IMAP folder unavailable")
        status, rows = client.uid("SEARCH", None, "ALL")
        if status != "OK":
            raise ValueError("IMAP search failed")
        for uid in reversed((rows[0] or b"").split()[-_CLONE_MAIL_LIMIT:]):
            status, parts = client.uid("FETCH", uid,
                                       f"(FLAGS BODY.PEEK[]<0.{_CLONE_MAIL_BYTES + 1}>)")
            literals = [part for part in (parts or []) if isinstance(part, tuple)]
            if status != "OK" or not literals:
                missed += 1
                continue
            metadata = b" ".join(part[0] if isinstance(part, tuple) else part
                                 for part in parts if part is not None)
            messages.append(_clone_mail_message(literals[0][1], uid, metadata))
    return {"source": "Почта", "status": "partial" if missed else "ok", "folder": folder,
            "messages": messages, "missed_count": missed}


@router.post("/pilot/{task_id}/snapshot")
async def fetch_clone_mail(task_id: str, payload: dict) -> dict:
    """Чтение выбранного ящика с действующей арендой пилотного запуска."""
    from server.chief_of_staff import LEGACY_SKILL, SKILL, get_policy
    from server import leases, note_kind, store

    lease = leases.info(task_id) if re.fullmatch(r"[a-zA-Z0-9-]+", task_id) else None
    if (not lease or lease.get("stale") or not lease.get("run_id")
            or lease["run_id"] != payload.get("run_id") or lease.get("agent") != payload.get("agent")):
        raise HTTPException(409, "Нужна актуальная аренда запуска")
    task = store.read_task(task_id) or {}
    inputs = task.get("skill_inputs") or {}
    if (task.get("skill") not in {SKILL, LEGACY_SKILL} or task.get("status") != "in_progress"
            or inputs.get("area", "work") != "work"
            or inputs.get("use_pilot_sources") is not True or inputs.get("allow_review") is not True):
        raise HTTPException(403, "Чтение рабочих источников выключено для этого запуска")
    if task.get("schedule_parent") == f"skill:{SKILL}" and get_policy()["paused"]:
        raise HTTPException(403, "Периодический разбор приостановлен")
    if inputs.get("ask_review"):
        titles = ("Чтение источников пилота", "Чтение источников пилота (исправлено):")
        updates = (update["text"].strip().splitlines()
                   for update in reversed(note_kind.owner_updates(task)))
        answer = next((lines[1:] for lines in updates if lines and lines[0] in titles), None)
        if answer != ["1. Читать рабочие источники для этого запуска? — Одобрить чтение"]:
            raise HTTPException(403, "Для чтения нужно согласие владельца в чате запуска")
    pilot = json.loads((config.SKILLS / task["skill"] / "pilot.json").read_text(encoding="utf-8"))
    matches = [a for a in _accounts() if (a.get("login") or "").strip().lower() == pilot["account"]]
    if len(matches) != 1:
        reason = ("Найдено несколько подключений почтового ящика" if matches
                  else "Почтовый ящик не подключён")
        return {"source": "Почта", "status": "unavailable", "reason": reason}
    account, folder = matches[0], pilot["mail_folder"]
    if account.get("provider") in exchange_mail.PROVIDERS:
        try:
            rows, missed = await _exchange_messages(account, folder, _CLONE_MAIL_LIMIT,
                                                    include_body=True)
        except exchange_mail.MailError as exc:
            return {"source": "Почта", "status": "unavailable", "reason": str(exc)}
        for row in rows:
            body = row["body"]
            if row.pop("body_html"):
                body = _mail_html_to_text(body)
            body = body.strip()
            row.update(body=body[:_CLONE_MAIL_CHARS], in_reply_to="",
                       message_id=row["message_id"][:500],
                       body_partial=row.get("body_partial", False) or len(body) > _CLONE_MAIL_CHARS)
        return {"source": "Почта", "status": "partial" if missed else "ok", "folder": folder,
                "messages": rows, "missed_count": missed}
    try:
        return await run_in_threadpool(_clone_mail_snapshot, account, folder)
    except (OSError, ValueError, imaplib.IMAP4.error):
        return {"source": "Почта", "status": "unavailable",
                "reason": "Входящие недоступны. Проверьте подключение IMAP в настройках."}


def chief_smtp_account(acc_id: str) -> dict:
    account = _find(_accounts(), acc_id)
    if (not account.get("send") or not account.get("smtp_host")
            or account.get("provider") in exchange_mail.PROVIDERS):
        raise HTTPException(403, "Для выбранного аккаунта SMTP-отправка недоступна")
    return account


def _smtp_profile(account: dict) -> dict:
    # Rotate the opaque revision on password updates. Neither the credential
    # nor a checkable password digest is included in the public fingerprint.
    if account.get("send") is not True or any(
        not isinstance(account.get(k), str) or not account[k].strip()
        for k in ("id", "login", "password", "smtp_host")
    ):
        raise HTTPException(403, "Для ящика не настроена отправка по SMTP.")
    if (_account_login(account) != account["login"]
            or _mail_host(account["smtp_host"], "SMTP") != account["smtp_host"]):
        raise HTTPException(400, "Проверьте имя ящика и адрес SMTP-сервера.")
    _tls_port(account.get("smtp_port", 465), "SMTP")
    fields = [account.get(k) for k in ("id", "provider", "login", "smtp_host", "smtp_port", "smtp_revision")]
    return {"kind": "smtp", "profile": hashlib.sha256(account["id"].encode()).hexdigest(),
            "revision": hashlib.sha256(json.dumps(fields).encode()).hexdigest()}


def smtp_profile(account_id: str) -> dict:
    """Validate a stored sender without connecting or exposing account details."""
    return _smtp_profile(chief_smtp_account(account_id))


def send_via_account(account_id: str, *, to: str, subject: str, body: str,
                     expected_profile: dict | None = None) -> dict:
    """Send once through the trusted adapter. Only an acceptance is a success."""
    acc = chief_smtp_account(account_id)
    profile = _smtp_profile(acc)
    if expected_profile is not None and expected_profile != profile:
        raise HTTPException(409, "Подключение SMTP изменилось. Проверьте настройки перед отправкой.")
    if not isinstance(to, str) or "@" not in to or "\r" in to or "\n" in to:
        raise HTTPException(400, "нужен корректный адрес получателя")
    if not isinstance(subject, str) or not subject.strip() or "\r" in subject or "\n" in subject:
        raise HTTPException(400, "Укажите тему письма в одну строку.")
    if not isinstance(body, str):
        raise HTTPException(400, "Укажите текст письма.")
    try:
        _smtp_send(acc, to, subject, body)
    except (ValueError, TypeError):
        raise HTTPException(400, "Проверьте адрес, тему и текст письма.") from None
    return {"ok": True}


@router.post("/accounts/{acc_id}/send")
async def send_message(acc_id: str, payload: dict) -> dict:
    """Отправка письма. Разрешена только при флаге send=True у аккаунта."""
    to = str(payload.get("to") or "").strip()
    subject = str(payload.get("subject") or "").strip()
    body = str(payload.get("body") or "")
    t0 = time.time()
    try:
        await run_in_threadpool(send_via_account, acc_id, to=to, subject=subject, body=body)
    except (SMTPUnavailable, SMTPOutcomeUnknown) as exc:
        raise HTTPException(502, str(exc)) from None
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
    accs = [a for a in _accounts() if a.get("send") and a.get("provider") not in exchange_mail.PROVIDERS]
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
            except SMTPUnavailable:
                logging.getLogger("uvicorn").warning("email ack: SMTP unavailable before submission")
            except Exception:
                logging.getLogger("uvicorn").warning("email ack: acceptance unknown, no retry")
                return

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
    # Only a definite failure permits another sender. Even a failure to
    # log an accepted message must never cause another delivery.
    for a in accs:
        for to_addr in recipients or [a.get("login") or ""]:
            try:
                _smtp_send(a, to_addr, f"[Ассистент] {task_id}: результат",
                           text, html=email_html, attach_files=_bin_atts)
            except SMTPRecipientRejected as exc:
                last_err = str(exc)
                store.append_log(task_id, f"✉ email_result: {last_err}")
                continue
            except SMTPUnavailable as exc:
                last_err = str(exc)
                store.append_log(task_id, f"✉ email_result: {last_err}")
                break
            except Exception:
                last_err = str(SMTPOutcomeUnknown())
                store.append_log(task_id, f"✉ email_result: {last_err}")
                return {"ok": False, "error": last_err, "unknown_outcome": True}
            store.append_log(task_id, "✉ email_result: SMTP принял результат задачи")
            return {"ok": True, "account": a.get("label"), "to": to_addr}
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


_IMAP_BACKOFF_PATH = config.META / "email-imap-backoff.json"
_IMAP_BACKOFF_S = 300  # пауза после «Too many simultaneous connections»
_IMAP_LIMIT_MARK = "too many simultaneous connections"


def _imap_backoff_load() -> dict:
    try:
        data = json.loads(_IMAP_BACKOFF_PATH.read_text())
        if isinstance(data, dict):
            return data
    except (OSError, json.JSONDecodeError):
        pass
    return {}


def _imap_backoff_key(acc: dict) -> str:
    return str(acc.get("label") or acc.get("login") or "")


def _imap_backoff_active(acc: dict) -> bool:
    until = _imap_backoff_load().get(_imap_backoff_key(acc))
    return bool(until and time.time() < float(until))


def _imap_backoff_set(acc: dict) -> None:
    """Файловый бэкофф: пасс и idle-наблюдатель живут в отдельных
    подпроцессах — in-memory состояние между ними не переживает. Гасит
    пачку «Too many simultaneous connections» при наложении IMAP-сессий
    (серия рестартов 00:09–00:36 13.11 — 34 ошибки подряд, T852)."""
    data = _imap_backoff_load()
    data[_imap_backoff_key(acc)] = time.time() + _IMAP_BACKOFF_S
    try:
        config.META.mkdir(parents=True, exist_ok=True)
        _IMAP_BACKOFF_PATH.write_text(json.dumps(data))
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
    accs = [a for a in _accounts() if a.get("collect") and a.get("provider") not in exchange_mail.PROVIDERS]
    if not accs:
        try:
            from server import notify
            c = notify._em_cfg()
            # фолбэк только с непустым логином: при гонке чтения настроек
            # (файл перезаписывается concurrently) _em_cfg отдаёт пустые
            # user/pass — логин пустым ящиком даёт Gmail «Empty username
            # or password» (13.11: пачка 17:26-17:29, 15 ошибок, T852)
            if c and (c.get("imap_user") or "").strip():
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
             "errors": 0, "backoff_skipped": 0}
    if not allow:
        # безопасный дефолт: список отправителей пуст — письма не превращаем
        # в задачи (иначе любой спам стал бы задачей)
        return stats
    accs = _poll_accounts()
    for acc in accs:
        if _imap_backoff_active(acc):
            stats["backoff_skipped"] += 1
            continue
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
            # Gmail-лимит соединений — не штормить: пауза на аккаунт (T852)
            if _IMAP_LIMIT_MARK in str(ex).lower():
                _imap_backoff_set(acc)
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


def stop_poller() -> None:
    """Отмена поллера при остановке сервера (assistant-014, аудит 12.11:
    lifecycle не отменял запущенные фоновые задачи)."""
    import asyncio
    _SMTP_POOL.close()
    t = _POLL_TASK.pop("poll", None)
    if t:
        t.cancel()
