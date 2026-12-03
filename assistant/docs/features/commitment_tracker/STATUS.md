# STATUS.md — Диспетчер обязательств (Commitment Tracker)

Задача 2026-11-30-T1506 (промпт 07/30, волна P1). Обновляется после каждого этапа.

| Этап | Статус |
|---|---|
| A. Разведка без правок | сделано (см. PLAN.md, факты разведки) |
| B. Мини-план MVP | сделано (PLAN.md, вариант 2: markdown+frontmatter) |
| C. Контракты и тесты | сделано — server/commitments.py + tests/test_commitments.py (14 passed) |
| D. Backend API | сделано — 14 роутов /api/commitments* в server/main.py |
| E. Сквозная интеграция | сделано — pytest + TestClient, связка related_task_ids, match-reply |
| F. Интерфейс | сделано — CommitmentsPage.tsx, api.ts, App.tsx, сайдбар, палитра; tsc чисто; vitest 6 passed |
| G. Проверки и выпуск | сделано — pytest 14 passed, tsc чисто, vitest 6 passed, прод-сборка, E2E-смоук SMOKE OK (порт 8702, изолированный state); TEST_REPORT.md |

## Найденные файлы (шаг A)

- Эталон волны: `server/attention.py`, `tests/test_attention.py`,
  `web/src/components/AttentionCenter.tsx`, роуты `server/main.py:4495+`
- Паттерн хранилища markdown+frontmatter: `server/contacts.py`
  (`_dump/_read/_bump`, `store.atomic_write_text`)
- Лексика обязательств: `COMMITMENT_WORDS` (`server/contacts.py:39`)
- Права владельца: `security.require_owner_decision` (`server/security.py:149`)
- Существующей реализации commitment-трекера нет (grep по server/web/tests)

## Изменённые файлы

- `server/commitments.py` — новый: модель, дедуп, merge, extract, sweep, match-reply
- `server/config.py` — флаг COMMITMENTS_ENABLED
- `server/main.py` — 14 роутов /api/commitments*
- `tests/test_commitments.py` — 14 тестов
- `web/src/api.ts` — типы и функции commitments
- `web/src/components/CommitmentsPage.tsx` (+.test.tsx) — страница
- `web/src/App.tsx` — PageId, бейдж просрочки, ленивая страница
- `web/src/components/ContextSidebar.tsx`, `CommandPalette.tsx` — навигация

## Версии контрактов

- Commitment: schema_version = 1 (см. PLAN.md «Схема данных»)

## Блокеры

- нет

## Один следующий конкретный шаг

MVP готов (A–G сделаны, E2E-смоук прошёл). Дальше — вне этой задачи:
штатный рестарт живого сервера 8700, чтобы страница «Обязательства» появилась
в проде морды; затем Telegram-кнопки (п.9 промпта) и event-driven matcher
ответов на реальных источниках (п.5) — по отдельному решению владельца.
