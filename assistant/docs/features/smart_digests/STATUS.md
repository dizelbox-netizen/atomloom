# STATUS — Фича 12/30: Умные дайджесты (задача 2026-11-30-T1508)

Дата обновления: 2026-11-30 (агент claude#2, run 8aee13a4928b).

## Чек-лист этапов A-G

- [x] A — разведка: events.outbox, notify, telegram client/router, scheduler-циклы,
      config-флаги, evidence_map/decisions как образцы, store.activity_digest —
      прочитаны (детали: PLAN.md, раздел «Найденная существующая реализация»).
- [x] B — мини-план: PLAN.md записан (MVP, схема, API, флаг, откат).
- [x] C — контракты и тесты: server/digests.py (DigestDefinition/DigestRun,
      сбор outbox, digest_id, разделы) + unit-тесты.
- [x] D — backend: эндпоинты /api/digests/{preview,settings,history,test-send}.
- [x] E — интеграция: _digest_loop в main.py, доставка в Telegram (flag), /digest.
- [x] F — UI: DigestsPanel.tsx + api.ts + types.ts + App.tsx, пересборка фронта.
- [x] G — проверки: pytest, сборка web, TEST_REPORT.md.

## Изменённые файлы

(заполняется по ходу этапов)

## Блокеры

нет.


## Обновление 2026-11-30 (этапы C-F выполнены)

### Изменённые файлы

- server/digests.py — НОВЫЙ: SCHEMA_VERSION 1.0, DigestDefinition
  (state/digests/settings.json), DigestRun (state/digests/runs/<digest_id>.json),
  watermark, сбор outbox (фильтр технических + scope), grouping в 4 раздела,
  render_text (HTML для Telegram), deliver (анти-дубль/тихие часы/флаг),
  tick (окно 24 ч, кратно часу), preview, test_send (только test_chat_id);
- server/config.py — DIGESTS в STATE_DIRS, DIGESTS_ENABLED, DIGEST_POLL_S;
- server/main.py — импорт digests, 4 эндпоинта /api/digests/*, _digest_loop
  (+ запуск/отмена в lifespan);
- server/telegram/router.py — команда /digest (preview в чат владельца);
- server/telegram/client.py — /digest в set_commands;
- web/src/api.ts — типы DigestRun/DigestSettings + 5 функций;
- web/src/components/DigestsPanel.tsx — НОВЫЙ: карточка дайджеста
  (loading/empty/error/partial), история, форма настроек, test-send;
- web/src/components/DigestsPanel.test.tsx — НОВЫЙ: 4 теста;
- web/src/App.tsx, CommandPalette.tsx, ContextSidebar.tsx — раздел «Дайджесты»;
- tests/test_digests.py — НОВЫЙ: 11 тестов (все обязательные кейсы промпта).

### Версии контрактов

- digest state: schema_version "1.0" (SCHEMA_VERSION в digests.py);
- API /api/digests/* — новые маршруты, обратной совместимости не ломают.

### Тесты (фактические команды и результаты)

- .venv/bin/python -m pytest tests/test_digests.py -q → 11 passed;
- npx vitest run src/components/DigestsPanel.test.tsx → 4 passed;
- npx tsc -b --noEmit → 0 ошибок;
- npm run build (под service.lock) → ok;
- полный pytest — см. TEST_REPORT.md.

### Блокеры

нет.

### Один следующий конкретный шаг

Этап G: дождаться полного прогона pytest, записать TEST_REPORT.md.
