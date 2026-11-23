"""Персистентное состояние диалогов бота (T953, п.21).

Хранится в state/meta/telegram-state.json: последний обработанный update_id
(идемпотентность доставки) и режимы ввода по чатам (новая задача, уточнение,
параметры навыка). Переживает перезапуск сервера. Запись атомарная
(tmp + rename). Неактивные режимы (>TTL) сбрасываются при загрузке.
"""
from __future__ import annotations

import json
import logging
import os
import time

from server import config

log = logging.getLogger("telegram")

TTL_S = 3600  # неактивный ввод (не меню) сбрасывается через час


def _path():
    # вычисляется на каждом вызове: ASSISTANT_STATE_DIR в тестах подменяет META
    return config.META / "telegram-state.json"

_LOCK: str = ""  # asyncio-однопоточно; защита не требуется

_MEM: dict | None = None


def _empty() -> dict:
    return dict(offset=0, chats=dict())


def load() -> dict:
    global _MEM
    if _MEM is not None:
        return _MEM
    try:
        data = json.loads(_path().read_text())
        if not isinstance(data, dict):
            raise ValueError("bad state")
    except Exception:
        data = _empty()
    now = time.time()
    chats = data.get("chats") or dict()
    for cid in list(chats):
        ch = chats[cid] or dict()
        mode = ch.get("mode") or ""
        if mode != "menu" and now - float(ch.get("updated") or 0) > TTL_S:
            chats.pop(cid, None)  # TTL неактивного диалога
    data["chats"] = chats
    _MEM = data
    return _MEM


def save() -> None:
    global _MEM
    if _MEM is None:
        return
    path = _path()
    tmp = path.with_suffix(".tmp")
    try:
        tmp.write_text(json.dumps(_MEM, ensure_ascii=False, indent=1))
        os.replace(tmp, path)
    except Exception as e:
        log.warning("telegram state: не сохранено: %s", e)


def get_offset() -> int:
    return int(load().get("offset") or 0)


def set_offset(update_id: int) -> None:
    d = load()
    if update_id > int(d.get("offset") or 0):
        d["offset"] = int(update_id)
        save()


def get(chat_id: str) -> dict:
    chat = load()["chats"].get(str(chat_id)) or dict()
    if chat and chat.get("mode") != "menu" and time.time() - float(chat.get("updated") or 0) > TTL_S:
        clear(chat_id)
        return {}
    return chat.copy()


def set(chat_id: str, **fields) -> dict:
    d = load()
    ch = d["chats"].setdefault(str(chat_id), dict())
    ch.update(fields)
    ch["updated"] = time.time()
    save()
    return ch.copy()


def clear(chat_id: str) -> None:
    d = load()
    d["chats"].pop(str(chat_id), None)
    save()


MSGMAP_MAX = 100  # привязок "message_id -> задача" на чат (уведомления -> reply)


def bind_message(chat_id: str, message_id: int | str, task_id: str) -> None:
    """Запомнить, что сообщение бота message_id относится к задаче:
    reply владельца на уведомление станет уточнением этой задачи (ТЗ п.11)."""
    d = load()
    mm = d.setdefault("msgmap", dict()).setdefault(str(chat_id), dict())
    mm[str(message_id)] = str(task_id)
    while len(mm) > MSGMAP_MAX:
        mm.pop(next(iter(mm)))
    save()


def unbind_message(chat_id: str, message_id: int) -> None:
    mm = (load().get("msgmap") or {}).get(str(chat_id)) or {}
    if mm.pop(str(message_id), None):
        save()


def task_for_reply(chat_id: str, message_id: int | str) -> str:
    """Задача, к которой относится сообщение, на которое ответил владелец."""
    mm = (load().get("msgmap") or dict()).get(str(chat_id)) or dict()
    return str(mm.get(str(message_id)) or "")


def reset_for_tests() -> None:
    """Сброс кэша состояния (тесты и смена ASSISTANT_STATE_DIR)."""
    global _MEM
    _MEM = None
