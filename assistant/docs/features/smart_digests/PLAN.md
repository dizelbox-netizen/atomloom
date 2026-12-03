# PLAN — Фича 12/30 «Умные дайджесты» (задача 2026-11-30-T1508)

Дата: 2026-11-30. Агент: claude#2 (run 8aee13a4928b).

## MVP (минимальный вертикальный сценарий)

Утренний дайджест в Telegram: что произошло за окно (по умолчанию
последние 24 ч), почему важно, что сделал ассистент, что нужно от
владельца — с переходами в задачи-источники. Production-рассылка
выключена по умолчанию (feature flag), сначала preview + test-send.

## Найденная существующая реализация (Шаг A, проверено кодом)

- `server/events.py` — durable outbox `state/meta/events.outbox.jsonl`
  (конверты: id/type/ts/task_id/correlation_id/payload). РЕЕСТР: 1712
  событий, из них 1669 — технические AGENT_STEP (исключать).
- `server/store.py:activity_digest()` (L2877) — готовая агрегация по
  задачам (done за 48ч / in_progress / blocked / scheduled).
- `server/notify.py:tg_send()` — отправка владельцу (HTML, settings
  notify.telegram). Дедупа уведомлений НЕТ — делаем свой (digest_id).
- `server/telegram/client.py:TgClient.send_message(chat_id,...)` —
  любой chat_id (для тестового чата).
- Фоновые циклы: паттерн `_schedule_loop` + `asyncio.create_task` в
  `_lifespan` (server/main.py ~L648).
- Флаги: `ASSISTANT_*_ENABLED` env-паттерн (server/config.py L158–182).
- Модули-образцы: `server/evidence_map.py` (SCHEMA_VERSION, RLock,
  json в state/<dir>/), `server/decisions.py` (actor повсеместно).
- Существующих модулей дайджестов НЕТ (дубликат не создаём — расширяем
  outbox + activity_digest, не второй Task Store).

## Схема данных

- `state/digests/settings.json` — DigestDefinition: schema_version,
  user_id="owner", scope="assistant", frequency (daily), timezone
  (Europe/Moscow), send_hour (9), quiet_start/quiet_end (23/8),
  max_items (12), send_enabled (False — prod-рассылка по умолчанию
  выключена), test_chat_id ("" — test-send только в него).
- `state/digests/runs/<digest_id>.json` — DigestRun: digest_id (стабильный
  sha256(scope,window)[:16] — анти-повтор), window {start,end}, sections
  {main,done,attention,next}, source_event_ids, confidence
  (full|partial), empty (bool), delivery_status
  (pending|sent|skipped_send_disabled|skipped_empty|postponed),
  delivered_at, created_at, actor.
- `state/digests/watermark.json` — {last_ts, last_event_id}: watermark
  обработки outbox (out-of-order и пропуски).

## Правила сборки

1. Окно = [start,end) по событиям outbox; технические типы исключаются
   (AGENT_STEP*, STEP_TOOL_EXECUTED, AGENT_STEPS*).
2. Группировка по последствиям/сущностям, события связываются с задачами
   (store.list_tasks / read_task: заголовок, результат, статус).
   Разделы: «Главное» (сводка с цифрами), «Сделано» (done за окно),
   «Нужен ты» (blocked/waits_owner), «Далее» (in_progress/scheduled).
3. Пустой день → run с empty=true, «skipped_empty» (не шлём пустышку).
4. Источник недоступен/водяной знак с разрывом → confidence=partial и
   предупреждающий текст в дайджесте (неполнота видна).
5. digest_id стабилен → повторная сборка/отправка того же окна
   невозможна (проверка run-файла).
6. Тихие часы: отправка, попавшая в окно [quiet_start, quiet_end),
   откладывается (postponed) до quiet_end.
7. События чужого scope (payload.scope != settings.scope) не попадают.

## API (все с валидацией и понятными ошибками)

- GET /api/digests/preview?hours=24 — dry-run сборка, run не пишется.
- GET /api/digests/settings, PATCH /api/digests/settings — чтение/
  изменение DigestDefinition (валидация полей, schema_version).
- GET /api/digests/history?limit=20 — DigestRun'ы (новые сверху).
- POST /api/digests/test-send {hours?} — тестовая отправка ТОЛЬКО в
  разрешённый тестовый чат (settings.test_chat_id); не настроен → 400.
- Фоновый `_digest_loop` (main.py, DIGESTS_ENABLED + DIGEST_POLL_S):
  тик digests.tick() — сборка+доставка утреннего окна.

## Telegram

- Команда /digest — присылает свежий preview дайджеста в текущий чат
  (это чат владельца, новое внешнее действие не создаётся).
- Команда добавлена в set_commands меню.

## UI (web)

- Панель «Дайджесты» (DigestsPanel.tsx): карточка свежего дайджеста
  (разделы + предупреждение о неполноте), история, форма настроек
  (частота/час/тихие часы/максимум пунктов/флаг рассылки/тестовый чат),
  кнопки «Обновить» и «Тестовая отправка». api.ts + types.ts + App.tsx.

## Тесты (tests/test_digests.py)

1. Один период не отправляется дважды (digest_id + run-файл).
2. Источник недоступен — confidence=partial, предупреждающий текст.
3. Пустой день — нет длинного дайджеста (skipped_empty).
4. Событие чужого scope не появляется.
5. Тихие часы соблюдаются (postponed, отправка после quiet_end).
6. Технические события исключаются.
7. Переживает рестарт: run-файлы и watermark читаются заново.
8. API: preview/settings PATCH/history/test-send (400 без тест-чата).

## Feature flag и откат

- `ASSISTANT_DIGESTS_ENABLED` (по умолчанию 1), `ASSISTANT_DIGEST_POLL_S`
  (60). Откат: env=0 — цикл не стартует; новый каталог state/digests/
  ни с чем не конфликтует; живой backend/Telegram не затрагиваются
  (новые эндпоинты и команда — аддитивно).

## За рамками MVP (честно)

- LLM-пересказ («почему важно» на естественном языке) — MVP собирает
  детерминированно из событий и задач.
- Weekly-частота и настройка тем — контракт заложен, реализация daily.
- Счётчики метрик (open rate) — не в MVP.
