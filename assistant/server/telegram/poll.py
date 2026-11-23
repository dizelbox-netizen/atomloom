"""Long-poll цикл getUpdates (T953) + регистрация команд меню.

Единственный poller на бота: цикл запускается из notify.start() (lifespan),
конфиг перечитывается на каждом тике. Offset хранится персистентно
(state.py) — после перезапуска повторная доставка обновлений отбрасывается.
Входящие не смешиваются с выполнением задач: handler только создаёт/меняет
задачи через локальный API и мгновенно отвечает.
"""
from __future__ import annotations

import asyncio
import json
import logging

import httpx

from server.telegram import auth, router, state
from server.telegram.client import TgClient, cfg_ready, tg_cfg

log = logging.getLogger("telegram")


async def register_commands(cl: TgClient) -> None:
    """setMyCommands: меню команд в клиенте Telegram (scopes: default)."""
    try:
        await cl.set_commands()
    except Exception as e:
        log.warning("telegram setMyCommands: %s", e)


async def tg_poll() -> None:
    """Цикл long-poll: getUpdates с offset из персистентного состояния."""
    log.info("telegram poll: старт (router v2)")
    registered = False
    while True:
        c = tg_cfg()
        if not cfg_ready(c):
            await asyncio.sleep(30)
            continue
        cl = TgClient(token=c.get("bot_token") or "", proxy=c.get("proxy"))
        if not registered:
            await register_commands(cl)
            registered = True
        try:
            offset = state.get_offset() + 1
            st, data = await _get_updates(cl, offset)
            if st != 200:
                await asyncio.sleep(10)
                continue
            for upd in data.get("result") or []:
                uid = int(upd.get("update_id") or 0)
                # автообучение chat_id (до auth: доверенный чат мог быть пуст)
                msg = upd.get("message") or (upd.get("callback_query")
                                             or dict()).get("message") or dict()
                chat = str((msg.get("chat") or {}).get("id") or "")
                sender = str(((upd.get("message") or upd.get("callback_query")
                               or dict()).get("from") or {}).get("id") or "")
                if chat and (not tg_cfg().get("chat_id")
                             or not tg_cfg().get("owner_user")):
                    auth.learn_chat(chat, sender)
                await router.handle_update(upd, cl)
        except Exception as e:
            # str(TimeoutError) пуст — имя типа обязательно (T953, 14.11)
            log.warning("telegram poll: %s: %s", type(e).__name__, str(e)[:160])
            if isinstance(e, httpx.TransportError):
                # T981: сетевой сбой (умерший прокси) — retry через 3 c, а не
                # 10; keep-alive клиент сбрасывается, следующая попытка ставит
                # свежее соединение
                from server.telegram.client import drop_shared_client
                await drop_shared_client()
                await asyncio.sleep(3)
            else:
                await asyncio.sleep(10)


async def _get_updates(cl: TgClient, offset: int) -> tuple[int, dict]:
    st, data = await cl.call(
        "getUpdates",
        dict(offset=offset, timeout=30,
             allowed_updates=json.dumps(["message", "callback_query"])),
        timeout=40)
    if st >= 400:
        log.warning("telegram getUpdates: HTTP %s %s",
                    st, str((data or {}).get("description", ""))[:160])
        return st, dict()
    return st, data
