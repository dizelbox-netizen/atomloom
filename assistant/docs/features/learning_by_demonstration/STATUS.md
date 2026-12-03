# STATUS — Обучение на действиях владельца (P1-04, T1513)

Обновлён: 2026-11-30, этап G (проверки).

## Чек-лист этапов

- [x] A. Разведка: `server/learning.py` — маршрутизация моделей (не тронут);
      `server/feedback.py` — детерминированная классификация уточнений
      (переиспользован, добавлены 2 preference-паттерна); точка захвата —
      `_append_task_note` в `server/main.py` (хук после `store.append_note`).
- [x] B. Мини-план: `PLAN.md`.
- [x] C. Контракты и unit-тесты: `server/preferences.py`
      (schema_version=1, idempotency по event_id, атомарная запись
      tmp+replace, RLock) + `tests/test_preferences.py`.
- [x] D. Backend: жизненный цикл proposed->approved/rejected/disabled,
      match по scope со специфичностью, конфликт без молчаливого решения,
      usage-лог, удаление без переписывания истории примеров.
- [x] E. Интеграция: API `/api/learning/*` в `main.py`; автозахват из
      уточнений владельца (хук в `_append_task_note`, category=preference);
      правила по задаче — `GET /api/learning/rules/for-task/<id>`.
- [x] F. Интерфейс: страница «Чему я научился» (`LearningWindow.tsx`),
      вход из сайдбара («Ещё») и палитры команд (Cmd+K), глубокая ссылка
      `?page=learning`; loading/empty/error/выключенный флаг.
- [x] G. Проверки: `TEST_REPORT.md`.

## Изменённые файлы

- server/preferences.py (новый), server/config.py, server/main.py,
  server/feedback.py
- web/src/api.ts, web/src/components/LearningWindow.tsx (новый),
  web/src/App.tsx, web/src/components/ContextSidebar.tsx,
  web/src/components/CommandPalette.tsx
- tests/test_preferences.py (новый)

## Версии контрактов

- Хранилище `state/meta/preferences.json`: schema_version=1
- API: `/api/learning/feedback` (POST), `/api/learning/proposals` (GET),
  `/api/learning/rules` (GET), `/api/learning/rules/for-task/<id>` (GET),
  `/api/learning/rules/<id>/approve|reject|disable|enable` (POST),
  `/api/learning/rules/<id>/usage` (GET)
- Флаг: `ASSISTANT_PREFERENCES` (1 по умолчанию)

## Блокеры

Нет. Живой сервер не рестартовал (ограничение задачи): новые эндпоинты и
UI появятся после штатного рестарта владельцем.

## Один следующий шаг

Рестарт сервиса владельцем (`! bash scripts/fix-net.sh`) и демонстрация
сквозного сценария на живом UI: уточнение -> предложение -> approve ->
применение на задаче с тегом.
