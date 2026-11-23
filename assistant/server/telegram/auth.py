"""Авторизация Telegram-пользователей (T953, п.24).

Личный бот по умолчанию: доступ имеет только доверенный чат владельца
(notify.telegram.chat_id, выученный с первого сообщения). Дополнительно —
allowlist по устойчивому Telegram user_id (notify.telegram.allowed_users):
им/user_name/chat_id как идентификация не используются.
Групповые чаты (chat_id < 0) отклоняются, если не разрешены явно
(notify.telegram.allow_groups). Отказы логируются с user_id.
"""
from __future__ import annotations

import logging

from server import settings as settings_mod

log = logging.getLogger("telegram")


def _tg_section() -> dict:
    try:
        data = settings_mod.read_settings()
    except Exception:
        return dict()
    return (data.get("notify") or {}).get("telegram") or {}


def allowed_users() -> list[str]:
    """Список разрешённых Telegram user_id (строки)."""
    raw = _tg_section().get("allowed_users") or []
    if isinstance(raw, str):
        raw = [s.strip() for s in raw.split(",") if s.strip()]
    return [str(u) for u in raw]


def allow_groups() -> bool:
    return bool(_tg_section().get("allow_groups"))


def learn_chat(chat_id: str, user_id: str = "") -> None:
    """Автообучение владельца (T893 + T953): Telegram запрещает ботам
    начинать диалог, поэтому первый написавший принимается за владельца.
    Закрепляются оба идентификатора: chat_id и user_id (устойчивый,
    не username). chat_id дополняется только если пуст; user_id — если
    ещё не закреплён (первое сообщение из доверенного чата)."""
    try:
        data = settings_mod.read_settings()
        tg = data.setdefault("notify", {}).setdefault("telegram", {})
        changed = False
        if not tg.get("chat_id") and chat_id:
            tg["chat_id"] = str(chat_id)
            changed = True
        if not tg.get("owner_user") and user_id:
            tg["owner_user"] = str(user_id)
            changed = True
        if changed:
            settings_mod.write_settings(data)
            log.info("telegram: владелец закреплён (chat=%s user=%s)",
                     chat_id, user_id)
    except Exception as e:
        log.warning("telegram: владелец не сохранён: %s", e)


def is_allowed(user_id: str, chat_id: str, cfg: dict | None = None) -> bool:
    """Проверка прав на действие в этом чате.

    Порядок: группы запрещены по умолчанию; allowlist user_id имеет
    приоритет; без него — только доверенный чат владельца (личный бот).
    """
    cfg = cfg if cfg is not None else _tg_section()
    chat = str(chat_id or "")
    if chat.startswith("-") and not allow_groups():
        log.info("telegram auth: групповой чат %s отклонён", chat)
        return False
    users = cfg.get("allowed_users") or []
    if isinstance(users, str):
        users = [s.strip() for s in users.split(",") if s.strip()]
    users = [str(u) for u in users]
    if users:
        ok = str(user_id or "") in users
    else:
        # личный бот без allowlist: доверенный чат + закреплённый user_id
        owner_chat = str(cfg.get("chat_id") or "")
        owner_user = str(cfg.get("owner_user") or "")
        ok = bool(owner_chat) and chat == owner_chat and (
            not owner_user or str(user_id or "") == owner_user)
    if not ok:
        log.info("telegram auth: отказ user=%s chat=%s", user_id, chat)
    return ok


def is_owner(user_id: str, chat_id: str, cfg: dict) -> bool:
    owner_user = str(cfg.get("owner_user") or "")
    if owner_user:
        return str(user_id) == owner_user
    owner_chat = str(cfg.get("chat_id") or "")
    return bool(owner_chat) and str(chat_id) == owner_chat
