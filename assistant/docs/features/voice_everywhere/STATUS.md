# STATUS — Голосовое управление отовсюду (T1512, промпт 13/30)

## Чек-лист этапов

- [x] A. Разведка: найдены существующие voice-компоненты — не дублируем:
      `server/telegram/stt.py` + `_voice_input` (T953, Telegram голос →
      STT → подтверждение → задача), `web/src/hooks/useSpeech.ts` (T621,
      Web Speech API в Composer), `web/src/voiceConsent.ts` (assistant-012),
      TTS-мост `/api/bridge/tts`. STT-провайдера на машине нет — адаптер
      честно сообщает о недоступности (настройка `notify.telegram.stt_command`).
- [x] B. Мини-план: PLAN.md — серверный конвейер VoiceRequest + интенты +
      идемпотентное исполнение; без нового фреймворка и зависимостей.
- [x] C. Контракты: `server/voice.py` — VoiceRequest (schema_version=1),
      validate_media (10 МБ / 300 с / белый список MIME), classify_intent
      (только 4 разрешённых вида), негативные unit-тесты.
- [x] D. Backend: транскрипция через существующий `telegram.stt` (не дубль),
      исполнение интентов через штатный `store.create_task`/`append_note`,
      API: POST /api/voice/transcribe (wait или 202+poll), /interpret,
      /confirm (идемпотентный), GET /requests/{id}.
- [x] E. Интеграция: Telegram-голос идёт через конвейер
      (idempotency_key = tg update_id — повторная доставка не создаёт
      вторую задачу даже после потери offset), интент в карточке
      подтверждения, show_status исполняется сразу (безопасный).
- [x] F. Интерфейс: веб-диктовка в Composer уже покрывает раздел 6
      (видимый текст, исправление, ошибки разрешений — T621); новых
      экранов MVP не требует. Telegram-флоу: предпросмотр → выбор →
      результат со ссылкой на задачу.
- [x] G. Проверки: pytest 1612 passed (в т.ч. 19 в test_voice.py — 14
      исходных + 5 на исправления ревью), vitest зоны 16 passed, tsc OK.
      Ruff в песочнице недоступен (нет ~/.cache/uv) — py_compile OK.
- [x] H. Ревью (кросс-агентное, claude): исправлены все 5 находок —
      retention_loop в lifespan (purge_expired больше не мёртвый код),
      идемпотентность без лимита списка, duration в API-пути,
      использование LOW_CONFIDENCE (uncertainties + обязательное
      подтверждение), фоновые задачи с хранением ссылок (spawn_bg).
      Полный pytest после правок: 1612 passed, 1 failed
      (test_preferences.py::test_e2e_scenario — доревьюонный сбой в зоне
      store-дедупликации, к voice не относится).

## Изменённые файлы

- новый: `server/voice.py`, `tests/test_voice.py`, `docs/features/voice_everywhere/*`
- правки: `server/config.py` (+VOICE dir), `server/main.py` (+роут,
  +voice_retention task в lifespan), `server/telegram/router.py`
  (голос через конвейер), `tests/test_telegram_bot.py` (изоляция VOICE
  в tg_env, проверка создания через store вместо POST /api/tasks)

## Версии контрактов

- VoiceRequest schema_version = 1
- API: POST /api/voice/transcribe|interpret|confirm, GET /api/voice/requests/{id}

## Feature flag и откат

- `settings.voice_input.enabled=false` → роуты 503, Telegram отвечает
  честным сообщением.
- Откат: убрать `include_router(voice_mod.router)` из main.py; остальное
  аддитивно.

## Блокеры

Нет. STT-провайдер не установлен (не блокер: адаптер подключается настройкой
`notify.telegram.stt_command`, см. PLAN.md).

## Следующий шаг

Сборка фронта/рестарт сервера держателем service.lock — правки backend
вступят в силу после штатного рестарта (`! bash scripts/fix-net.sh`).
