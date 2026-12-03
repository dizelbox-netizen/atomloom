# STATUS: Контекст по контактам (промпт 11/30, волна P1, T1509)

Первоисточник: `state/inbox/2026/11/30/t1491-prompts/11_contact_context.md`.
План и решения: `docs/features/contact_context/PLAN.md`.

## Чек-лист этапов A–G

- [x] A. Разведка (без правок): knowledge.py, decisions.py (фасад, ACL,
  API-паттерн), store.py (list_tasks/read_task, atomic_write_text),
  context.py (retrieval, не тронут), email.py (идентификаторы контактов —
  email/handle, без чтения ящиков), security.py, web UI (App.tsx,
  ContextSidebar, DigestsPanel как шаблон). Существующей реализации
  контактов не было — фича создана с нуля, дубликатов нет.
- [x] B. Мини-план: MVP ContactRef/ContactFact/контекстная карточка;
  вариант A (свой модуль + state/contacts/) выбран, B/C отклонены —
  обоснование в PLAN.md.
- [x] C. Контракты и тесты: `server/contacts.py` (модели ContactRef,
  ContactFact; валидация; хранение markdown+frontmatter в
  `state/contacts/{contacts,facts}/`), `tests/test_contacts.py`
  (17 тестов).
- [x] D. Backend: агрегатор контекста (обязательства/темы/вопросы из
  задач по identifiers/contacts-полю, TTL-устаревание, недоступные
  источники); API: GET/POST /api/contacts,
  GET /api/contacts/{id}/context, POST /api/contacts/{id}/facts,
  POST /api/contacts/{id}/merge, POST /api/contacts/{id}/split;
  ACL: personal — только владелец, project:<имя> — по списку acl[].
- [x] E. Сквозная интеграция: карточка агрегирует задачи через
  `store.list_tasks()` — совпадение по contacts-полю задачи и по
  email/handle в тексте/заметках; E2E-тест через TestClient
  (создать → задача → факт → карточка → merge → split).
- [x] F. UI: `web/src/components/ContactsPanel.tsx` — страница
  «Контакты» (в меню «Ещё»): поиск, фильтр scope, создание контакта,
  карточка с секциями «Обязательства», «Последние темы», «Открытые
  вопросы», «Подтверждённые факты» со ссылками на задачи-источники;
  кнопка «Этот контакт объединён ошибочно» (split с подтверждением);
  loading/empty/error/warning-состояния; API-клиент в `web/src/api.ts`.
- [x] G. Проверки: pytest targeted (17/17), vitest (новые 6/6; 6
  предсуществующих провалов TaskDetailPanel.test.tsx — не из этой
  задачи), tsc -b чистый, eslint чистый. Детали в TEST_REPORT.md.

## Найденные файлы (разведка)

`server/knowledge.py`, `server/decisions.py`, `server/store.py`,
`server/context.py`, `server/email.py`, `server/config.py`,
`server/main.py`, `web/src/App.tsx`, `web/src/components/ContextSidebar.tsx`,
`web/src/components/KnowledgeWindow.tsx`, `web/src/components/DigestsPanel.tsx`,
`web/src/api.ts`, `tests/test_decisions.py`.

## Изменённые файлы

- `server/contacts.py` — новый (модуль фичи, 494 строки);
- `server/main.py` — маршруты `/api/contacts*` (feature flag
  `ASSISTANT_CONTACTS_ENABLED`);
- `server/config.py` — `CONTACTS_ENABLED`, `CONTACTS_FACT_TTL_DAYS`;
- `tests/test_contacts.py` — новый (17 тестов);
- `web/src/api.ts` — типы Contact/ContactContextCard + 4 функции клиента;
- `web/src/components/ContactsPanel.tsx` — новый (страница);
- `web/src/components/ContactsPanel.test.tsx` — новый (6 тестов);
- `web/src/App.tsx` — PageId `contacts`, ленивая загрузка, маршрутизация;
- `web/src/components/ContextSidebar.tsx` — пункт меню «Контакты»;
- `docs/features/contact_context/{PLAN,STATUS,TEST_REPORT}.md`.

## Контракты

- ContactRef: `contact_id (c-…)`, `scope (global|project:<имя>|personal)`,
  `identifiers[] (email:/handle:/phone:)`, `display_name` (не ключ!),
  `merge_history[]`, `acl[]`, `merged_into`, `schema_version=1`.
- ContactFact: `fact_id (f-…)`, `contact_id`, `kind (commitment|topic|
  question|fact)`, `text`, `source_ref (task:<id> — обязателен)`,
  `observed_at`, `status (active|stale|removed)`, `history[]`.
- ContactContext: `contact, commitments, topics, questions, facts,
  active_facts, schema_version, generated_at, actor`.

## Исправленные по ходу баги (критическое ревью)

1. `merged_into` отсутствовал в `_CONTACT_FIELDS` — не сохранялся в
   frontmatter, объединённый контакт оставался в списках (найдено
   тестом, исправлено).
2. stale-статус факта не попадал в ответ карточки (entry строился до
   пометки) — исправлено.

## Блокеры

Нет. Все шесть задач-блокеров T1493–T1498 в `done` на момент решения.

## Один следующий конкретный шаг

Пересборка `web/` и рестарт сервера (владельцем) — чтобы исправления
`merged_into`/stale и новая страница «Контакты» заработали на живом
сервисе: `! bash scripts/fix-net.sh`.
