# PLAN: Контекст по контактам (промпт 11/30, волна P1, T1509)

Первоисточник: `state/inbox/2026/11/30/t1491-prompts/11_contact_context.md`.

## Зачем

Перед ответом коллеге — безопасная карточка контакта: что обсуждали,
что обещано, что в работе, какие сроки и какие факты подтверждены.
Без профилирования личности: только факты с источниками, без выводов
о личности.

## Разведка (А) — факты

- `server/knowledge.py` — хранилище записей markdown+frontmatter в
  `state/knowledge/entries/`, паттерн `_write/_read_file/validate/history`.
- `server/decisions.py` (T1496) — фасад над knowledge: реестр с ACL
  (personal — только владелец), API-паттерн `/api/decisions*`.
- `server/store.py` — `list_tasks()` (frontmatter задач: text, notes,
  tags, contacts-поле из chief_of_staff), `atomic_write_text`.
- `server/context.py` — retrieval (не контакты): переиспользуем токены
  для поиска, не трогаем.
- `server/email.py` — почтовые аккаунты/отправка; для MVP контакты
  хранят identifiers (email/handle) без чтения почтовых ящиков.
- UI: `web/src/App.tsx` (страницы), `KnowledgeWindow.tsx` — образец окна,
  `web/src/api.ts` — API-клиент.
- Существующей реализации контактов НЕТ (rg: только `contacts`-поле задач).

## Мини-план (B)

**Вариант A (выбран):** самостоятельный модуль `server/contacts.py` с
хранением в `state/contacts/` (markdown+frontmatter, второй источник
правды НЕ создаётся — контакты это новая сущность, а не задача/знание;
store-паттерн хранилища копируется из knowledge). Агрегатор контекста
ленивый: при запросе контекста сканирует задачи `store.list_tasks()`
по identifiers/имени/полю `contacts` и сводит факты. Цена: скан задач
на запрос (ограничен лимитом и кэшем парсера задач `_parse_task_cached`);
риск: эвристика обязательств по ключевым словам — осознанное ограничение
MVP.

- **Вариант B (отклонён):** фacts в knowledge-записях (kind=contact) —
  замусоривает реестр знаний и ломает модель ContactFact (свой ACL/merge).
- **Вариант C (отклонён):** агрегация через LLM — недетерминированно,
  дороже, нарушает «только факты с источниками».

## Схема данных (C)

- ContactRef: `contact_id (c-<hex8>)`, `scope (personal|project|global)`,
  `identifiers[] ("email:x"|"handle:x")`, `display_name`, `merge_history[]`,
  `acl[]`, `created/updated/version/history[]/actor`, `schema_version=1`.
- ContactFact: `fact_id (f-<hex8>)`, `contact_id`, `kind (commitment|topic|
  question|fact)`, `text`, `source_ref (task:<id>)`, `observed_at`,
  `status (active|stale|removed)`, `related_entity_ids[]`, actor.
- Факт без `source_ref` отклоняется валидацией: карточка показывает только
  факты с источниками.

## API (D)

- `GET /api/contacts?q=&scope=&actor=` — список/поиск (ACL-фильтр).
- `POST /api/contacts` — создать контакт.
- `POST /api/contacts/{id}/facts` — добавить факт (с source_ref).
- `GET /api/contacts/{id}/context` — агрегат: обязательства (открытые
  задачи с обязательственной лексикой), последние темы (done-задачи),
  открытые вопросы (открытые задачи с «?»), факты; свежесть: факт старше
  `CONTACTS_FACT_TTL_DAYS` (90) — пометка `stale`, источник-задача удалена —
  факт не попадает в активный контекст (`unavailable`).
- `POST /api/contacts/{id}/merge` `{other_id, confirm: true}` — объединение
  с аудитом в merge_history обеих записей; повторный merge — ошибка 409
  (idempotency: merged-контакт не существует как активный).
- `POST /api/contacts/{id}/split` `{identifiers[], confirm: true}` —
  разделение ошибочного объединения: новые идентификаторы+факты уходят
  в новый контакт, история merge/split сохраняется у обоих.

## ACL / scope

- `personal` — только владелец (actor=owner); агенту — 403.
- `project:<имя>` с `acl[]` — только перечисленные акторы и владелец.
- Контекст по contact_id не отдаёт данные вне scope запрашивающего.

## UI (F)

Страница «Контакты» (`ContactsPanel.tsx`): поиск + список, карточка
контакта — секции «Обязательства», «Последние темы», «Открытые вопросы»,
«Подтверждённые факты» со ссылками на задачи-источники; кнопка «Этот
контакт объединён ошибочно» (split); empty/loading/error состояния.
Feature flag `ASSISTANT_CONTACTS_ENABLED` (default on); откат — выключение
флага (маршруты 403, страница скрывается).

## Тесты (C/G)

`tests/test_contacts.py`: одноимённые контакты не объединяются; personal
не виден агенту; устаревший факт помечен stale; удалённый источник не
используется; карточка — только факты с источниками; merge/split с аудитом
и без confirm; негативная валидация. E2E-сценарий — TestClient: создать
контакты → задача с обязательством → context → merge → split.
