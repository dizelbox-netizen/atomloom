"""Telegram AI Command Center (задача 2026-11-14-T953): модульный бот.

Разделение ответственности (MASTER PROMPT, п.26):
  client.py  - безопасное обращение к Bot API (таймауты, 429/retry_after)
  auth.py    - авторизация по user_id (allowlist) и доверенному чату
  state.py   - персистентное состояние диалогов (переживает перезапуск)
  views.py   - экраны и клавиатуры (меню, задачи, навыки, агенты, система)
  router.py  - маршрутизация команд и callback-кнопок
  poll.py    - long-poll цикл getUpdates + setMyCommands

Обратная совместимость: текстовые команды и старые callback-префиксы «a:»
работают; notify.handle_command / handle_callback не сломаны (email-канал).
"""
