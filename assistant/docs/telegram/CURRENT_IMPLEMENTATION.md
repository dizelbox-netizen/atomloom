# Telegram-бот ассистента: текущая реализация

Дата: 14.11.2026 (задача 2026-11-14-T953). Первоисточники: `server/telegram/`,
`server/notify.py`, `server/settings.py`, `tests/test_telegram_bot.py`.

## Архитектура

Long-poll `getUpdates` (webhook не используется). Один poller на бота —
цикл `server/telegram/poll.py`, запускается из `notify.start()` (lifespan).
Конфиг перечитывается на каждом тике: включение/выключение канала в
«Подключениях» работает без рестарта.

| Модуль | Ответственность |
|---|---|
| `server/telegram/client.py` | Bot API: таймауты, 429/retry_after (один ретрай), sendMessage с HTML и fallback без разметки, editMessageText (обработка «message is not modified» и «message to edit not found»), answerCallbackQuery, setMyCommands |
| `server/telegram/auth.py` | allowlist `user_id` + доверенный чат; автообучение chat_id и owner_user с первого сообщения; группы по умолчанию запрещены |
| `server/telegram/state.py` | персистентное состояние диалогов: `state/meta/telegram-state.json` (offset update_id + режимы ввода по чатам, TTL 1 ч) |
| `server/telegram/views.py` | экраны: меню со счётчиками, списки задач с пагинацией, карточка/план/результат задачи, навыки, агенты, система, настройки, справка |
| `server/telegram/router.py` | команды, callback-роутинг `b:*` (новый) и `a:*` (совместимость), флоу ввода, подтверждения, дедуп update_id |
| `server/telegram/poll.py` | long-poll цикл + setMyCommands |

## Сохранено без изменений (обратная совместимость)

- Текстовые команды `/list /task /new /note /done /open`, «ID: текст» —
  через `notify.handle_command` (общие с email-каналом).
- Callback-префикс `a:` (menu/list/new/help/view/done/open/cancel) —
  роутится в `notify.handle_callback`.
- Уведомления о событиях задач (`notify.on_task_event`: done/blocked только
  для задач `source=telegram`, письма — только для `source=email`).
- Голосовые уведомления о ручных действиях (`speak_owner_action`).

## Настройки (`state/settings.json` → `notify.telegram`)

`enabled`, `bot_token` (не возвращается API), `chat_id`, `proxy` (socks5),
`allowed_users` (список user_id), `allow_groups` (по умолчанию false),
`owner_user` (заполняется автоматически при первом сообщении).
