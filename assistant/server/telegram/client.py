"""Клиент Bot API (T953): таймауты на каждый вызов, обработка 429/retry_after,
редактирование сообщений, answerCallbackQuery, setMyCommands.
Токен не логируется; ответы Telegram не содержат секретов.
Транспорт можно подменить в тестах (transport=httpx.MockTransport).
"""
from __future__ import annotations

import asyncio
import logging

import httpx

from server import settings as settings_mod

log = logging.getLogger("telegram")

API_BASE = "https://api.telegram.org"


def tg_cfg() -> dict:
    """Конфиг бота из settings.json -> notify.telegram (перечитывается на
    каждый вызов: включение/выключение канала в UI работает без рестарта)."""
    try:
        data = settings_mod.read_settings()
    except Exception:
        return dict()
    c = ((data.get("notify") or {}).get("telegram") or {}).copy()
    c["proxy"] = (c.get("proxy") or "").strip() or None
    return c


def cfg_ready(c: dict) -> bool:
    """Бот настроен: enabled + токен. chat_id не обязателен (автообучение)."""
    return bool(c.get("enabled") and c.get("bot_token"))


# --- общий keep-alive клиент (T981, 14.11) ------------------------------------
# Каждый вызов раньше открывал НОВОЕ socks5-соединение + TLS-рукопожатие;
# через прокси владельца оно регулярно падало по ConnectTimeout, после сбоя
# poll спал 10 c — реакция бота доходила до минуты (73 сбоя в server.log за
# прогон). Один постоянный клиент переиспользует соединение между getUpdates
# и sendMessage; после сетевого сбоя клиент сбрасывается (drop_shared_client).

_shared: tuple[str, "httpx.AsyncClient"] | None = None  # (ключ-конфига, клиент)


def _shared_client(c: dict, transport: httpx.AsyncBaseTransport | None,
                   proxy: str | None) -> "httpx.AsyncClient | None":
    """Общий клиент по ключу (токен, прокси). Смена настроек создаёт новый;
    transport (тесты) кэш обходит — вызывающий строит свой клиент."""
    global _shared
    if transport is not None:
        return None
    key = (c.get("bot_token") or "", proxy or "")
    if _shared is not None and _shared[0] == key and not _shared[1].is_closed:
        return _shared[1]
    if _shared is not None and _shared[0] != key:
        _drop(_shared[1])
    _shared = (key, httpx.AsyncClient(proxy=proxy))
    return _shared[1]


def _drop(cl: "httpx.AsyncClient") -> None:
    try:
        asyncio.get_running_loop().create_task(cl.aclose())
    except RuntimeError:
        pass


TRANSIENT = (httpx.ConnectTimeout, httpx.ConnectError, httpx.ReadTimeout,
             httpx.RemoteProtocolError, httpx.PoolTimeout)


async def bot_post(url: str, payload: dict, timeout: "httpx.Timeout",
                   token: str = "", proxy: str | None = None
                   ) -> "httpx.Response":
    """POST к Bot API через общий keep-alive клиент (T981 rework F002):
    единый транспорт поллера, кнопок и уведомлений notify — соединение
    переиспользуется, а не открывается заново на каждый вызов. Ключ клиента —
    (токен, прокси); сетевой сбой сбрасывает клиент (переподключение).
    Транс-сбой — ОДИН повтор на свежем соединении (уточнение владельца
    14.11): прокси владельца intermittently не принимает новое соединение
    (ConnectTimeout с пустым сообщением), без повтора нажатие кнопки
    терялось молча — update уже потреблён, answer не отправлен."""
    shared = _shared_client(dict(bot_token=token), None, proxy)
    try:
        return await shared.post(url, json=payload, timeout=timeout)
    except TRANSIENT:
        await drop_shared_client()
        shared = _shared_client(dict(bot_token=token), None, proxy)
        try:
            return await shared.post(url, json=payload, timeout=timeout)
        except TRANSIENT:
            await drop_shared_client()
            raise


async def drop_shared_client() -> None:
    """Закрыть общий клиент после сетевого сбоя: следующий вызов установит
    свежее соединение вместо переиспользования умершего."""
    global _shared
    if _shared is None:
        return
    _, cl = _shared
    _shared = None
    try:
        await cl.aclose()
    except Exception:  # noqa: BLE001 — сброс не должен ронять вызов
        pass


class TgClient:
    """Тонкая обёртка над Bot API. Сбой не поднимается наверх вызовами
    UI-слоя: send/edit возвращают None при ошибке (доставка важнее)."""

    def __init__(self, token: str | None = None, proxy: str | None = None,
                 transport: httpx.AsyncBaseTransport | None = None):
        self._token = token or ""
        self._proxy = proxy
        self._transport = transport

    def _base(self, c: dict) -> str:
        token = self._token or c.get("bot_token") or ""
        return f"{API_BASE}/bot{token}"

    def _timeout(self, timeout: float) -> "httpx.Timeout":
        """Короткий connect-таймаут (T981): умирающий прокси не должен
        съедать весь бюджет вызова; read — с запасом над long-poll (30 c)."""
        return httpx.Timeout(timeout, connect=min(10.0, max(timeout, 1.0)))

    async def _post(self, url: str, payload: dict,
                    timeout: "httpx.Timeout") -> "httpx.Response":
        """POST через общий keep-alive клиент (T981); transport (тесты) —
        отдельный клиент как раньше. Сетевой сбой сбрасывает общий клиент:
        следующий вызов переподключится, а не переиспользует умершее."""
        if self._transport is not None:
            async with httpx.AsyncClient(timeout=timeout, proxy=self._proxy,
                                         transport=self._transport) as cl:
                return await cl.post(url, json=payload)
        c = tg_cfg()
        proxy = self._proxy if self._proxy is not None else c.get("proxy")
        return await bot_post(url, payload, timeout,
                              token=self._token or c.get("bot_token") or "",
                              proxy=proxy)

    async def call(self, method: str, payload: dict | None = None,
                   timeout: float = 15.0) -> tuple[int, dict]:
        """Вызов метода Bot API. 429: ждём retry_after (<=15 c) и повторяем
        один раз. Возвращает (status, json)."""
        c = tg_cfg()
        url = f"{self._base(c)}/{method}"
        payload = payload or dict()
        tmo = self._timeout(timeout)
        r = await self._post(url, payload, tmo)
        if r.status_code == 429:
            try:
                wait = min(int(r.json().get("parameters", dict())
                               .get("retry_after", 3)), 15)
            except Exception:
                wait = 3
            log.warning("telegram %s: 429, retry_after=%s", method, wait)
            await asyncio.sleep(wait)
            r = await self._post(url, payload, tmo)
        try:
            return r.status_code, r.json()
        except Exception:
            return r.status_code, dict()

    async def send_message(self, chat_id: str, text: str,
                           kb: dict | None = None) -> dict | None:
        """sendMessage с HTML-разметкой; сбой parse_mode — повтор сырым
        текстом (доставка важнее разметки, урок T893)."""
        payload = dict(chat_id=str(chat_id), text=text[:4000],
                       parse_mode="HTML", disable_web_page_preview=True)
        if kb:
            payload["reply_markup"] = kb
        st, data = await self.call("sendMessage", payload)
        if st == 400 and "can't parse entities" in str(data.get("description", "")):
            payload.pop("parse_mode", None)
            st, data = await self.call("sendMessage", payload)
        if st >= 400:
            log.warning("telegram sendMessage: HTTP %s %s",
                        st, str(data.get("description", ""))[:160])
            return None
        return data.get("result") or None

    async def edit_message(self, chat_id: str, message_id: int, text: str,
                           kb: dict | None = None) -> bool:
        """editMessageText — навигация редактирует сообщение, а не плодит новые.
        «message is not modified» — не ошибка (повторное нажатие той же кнопки)."""
        payload = dict(chat_id=str(chat_id), message_id=int(message_id),
                       text=text[:4000], parse_mode="HTML",
                       disable_web_page_preview=True)
        if kb:
            payload["reply_markup"] = kb
        st, data = await self.call("editMessageText", payload)
        if st == 400 and "can't parse entities" in str(data.get("description", "")):
            payload.pop("parse_mode", None)
            st, data = await self.call("editMessageText", payload)
        if st >= 400 and "message is not modified" not in \
                str(data.get("description", "")):
            # сообщение могло быть удалено пользователем — тихо шлём новое
            if "message to edit not found" in str(data.get("description", "")):
                await self.send_message(chat_id, text, kb)
                return True
            log.warning("telegram editMessageText: HTTP %s %s",
                        st, str(data.get("description", ""))[:160])
            return False
        return True

    async def answer_callback(self, callback_id: str,
                              text: str | None = None) -> None:
        """Ответ на callback_query обязателен и быстрый (иначе часы-песочные
        на кнопке); основная операция может продолжиться асинхронно."""
        payload = dict(callback_query_id=callback_id)
        if text:
            payload["text"] = text[:200]
        st, _ = await self.call("answerCallbackQuery", payload, timeout=10)
        if st >= 400:
            log.warning("telegram answerCallbackQuery: HTTP %s", st)

    async def get_file(self, file_id: str) -> tuple[str | None, bytes | None]:
        """getFile + скачивание содержимого (голосовые, файлы; лимит Bot API
        20 МБ). Возвращает (имя файла, байты) — (None, None) при сбое."""
        st, data = await self.call("getFile", dict(file_id=file_id))
        res = (data or {}).get("result") or dict()
        path = str(res.get("file_path") or "")
        if st != 200 or not path:
            log.warning("telegram getFile: HTTP %s %s",
                        st, str((data or {}).get("description", ""))[:160])
            return None, None
        c = tg_cfg()
        url = f"{API_BASE}/file/bot{self._token or c.get('bot_token') or ''}/{path}"
        proxy = self._proxy if self._proxy is not None else c.get("proxy")
        try:
            async with httpx.AsyncClient(timeout=60, proxy=proxy,
                                         transport=self._transport) as cl:
                r = await cl.get(url)
        except Exception as e:
            log.warning("telegram get_file: %s: %s",
                        type(e).__name__, str(e)[:160])
            return None, None
        if r.status_code != 200 or not r.content:
            log.warning("telegram get_file: HTTP %s", r.status_code)
            return None, None
        name = path.rsplit("/", 1)[-1]
        return name, r.content

    async def set_commands(self) -> bool:
        """Регистрация команд меню бота (setMyCommands, русский язык)."""
        commands = [
            dict(command="start", description="Открыть ассистента"),
            dict(command="menu", description="Главное меню"),
            dict(command="new", description="Новая задача"),
            dict(command="tasks", description="Список задач"),
            dict(command="active", description="Выполняющиеся задачи"),
            dict(command="skills", description="Навыки"),
            dict(command="agents", description="Агенты"),
            dict(command="status", description="Состояние системы"),
            dict(command="settings", description="Настройки уведомлений"),
            dict(command="help", description="Справка"),
            dict(command="cancel", description="Отменить текущий ввод"),
        ]
        st, _ = await self.call(
            "setMyCommands", dict(commands=commands,
                                  scope=dict(type="default")),
            timeout=10)
        if st >= 400:
            log.warning("telegram setMyCommands: HTTP %s", st)
            return False
        return True


def default_client() -> TgClient:
    c = tg_cfg()
    return TgClient(token=c.get("bot_token") or "", proxy=c.get("proxy"))
