# PLAN.md — Универсальный Inbox (Universal Inbox)

Промпт 08/30 (задача 2026-11-30-T1507, волна P1). Минимальный вертикальный
сценарий: письмо, сообщение и вложение попадают в одну входящую очередь;
пользователь классифицирует как Task/Idea/Event/Reference/Ignore, сразу
видит, с чем это связано; «Создать задачу» — через существующий Task API
с сохранением трассировки первоисточника.

## Шаг A. Разведка (факты, без правок)

- Существующей реализации универсального inbox-триажа **нет** (grep `inbox`
  по `server/`, `web/src/`, `tests/`): `state/inbox/` — это каталог
  загруженных файлов владельца (`store.save_inbox_attachment`,
  `GET /api/inbox/{file:path}` в `server/main.py:6353`), а не triage-очередь.
  Дубликат не создаём: элементы храним в **своём** каталоге
  `state/inbox_items/`, а вложения продолжаем складывать в `state/inbox/`
  и ссылаться на них через `content_ref`.
- Конфликт маршрутов: `GET /api/inbox/{file:path}` — catch-all. FastAPI
  матчит в порядке регистрации, поэтому новые роуты `/api/inbox/items`,
  `/api/inbox/ingest` и т.д. обязаны быть зарегистрированы **раньше**
  catch-all (блок commitments — строка ~4767, catch-all — 6353).
- Эталон волны — `server/commitments.py` (T1506): модуль + роуты в
  `server/main.py` + `tests/test_commitments.py` + компонент
  `web/src/components/CommitmentsPage.tsx` + `api.ts` + страница в
  `web/src/App.tsx` + docs/features/<slug>/. Паттерн хранилища —
  markdown+frontmatter (`contacts.py`: _dump/_read/_bump,
  `store.atomic_write_text`).
- Источники для ingest (инвентаризация каналов): почта — `server/email.py`
  (поллер «письмо → задача», вложения уже складывает в `state/inbox/`);
  Telegram — `server/telegram/` (router/poll); Exchange —
  `server/exchange_mail.py`. Прямой перенос их данных в inbox — вне MVP:
  ingest — явный API (адаптер), источники подключаются вызовом.
- Создание задачи: `store.create_task(text=..., source=..., tags=...)`
  (`server/store.py:299`), трассировка — `store.append_note(task_id, text)`
  (`server/store.py:888`). Поиск для linking: `store.list_tasks()`
  (`server/store.py:564`).
- Права: решение владельца — `security.require_owner_decision(request, what)`
  (`server/security.py:149`): агент (заголовок X-Assistant-Agent) — 403,
  loopback не-агент = владелец (web-UI).
- Конкурентная запись задач не затрагивается: свой каталог
  `state/inbox_items/`, задачи только создаются штатным API.

## Шаг B. Мини-план MVP

**Варианты хранилища:** (1) JSON — быстро, но ломает правило markdown+
frontmatter; (2) markdown+frontmatter — паттерн contacts/commitments;
(3) SQL — новая зависимость, запрещена п.7 промпта. **Выбран вариант 2**
(цена: чуть больше кода парсинга — паттерн уже есть в commitments.py;
выгода: state/ остаётся источником истины).

**Схема данных** (state/inbox_items/<item_id>.md, frontmatter):

- `item_id` — `inb-<sha256(source|external_id|content_version)[:10]>`,
  стабильный: повторный ingest того же события не создаёт дубль (дедуп,
  п. 4 промпта).
- `schema_version` = 1
- `source` (email|telegram|chat|document|task|manual), `external_id`,
  `content_version`, `thread_ref`
- `item_type` (message|document|attachment), `sender`
- `received_at` (ISO 8601), `title`, `preview`
- `content_ref` — ссылка на первоисточник/вложение (state/inbox/... или
  inline); тело события — в body (обрезка _MAX_TEXT)
- `permissions` (owner), `scope` (personal|work) — изоляция областей (п. 3)
- `classification` (unclassified|task|idea|event|reference|ignore),
  `confidence` (high|medium|low), `rationale`, `evidence` (JSON-список
  найденных маркеров)
- `processing_status` (new|triaged|archived), `linked_task_ids` (JSON)
- `created`, `updated`, `version`, `history` — события InboxAction
  (at, action, by, extra) — audit + undo

**Классификатор** (детерминированный, п. 5): лексические маркеры по
классам (task: «сделай/нужно/срочно/дедлайн/пришли…»; idea: «идея/
предлагаю/давай/а что если»; event: «встреча/созвон/приглашение + дата»;
reference: «ссылка/документ/статья/спека» или URL; ignore: «реклама/
спам/уведомление»). Победитель — класс с максимумом маркеров; ноль или
ничья → `uncertain` (classification остаётся unclassified, confidence=low).
Rationale + evidence сохраняются. LLM не привлекается — эвристика
проверяемая. `uncertain` никаких действий не создаёт (п. 6) — компактная
карточка в UI ждёт решения владельца.

**Linking** (п. 7): suggest_links — пересечение токенов (≥4 символов)
title+text элемента с текстом открытых задач (`store.list_tasks`);
кандидаты предлагаются в UI, присоединение — явное действие владельца.

**Создание задачи** (п. 8): `store.create_task(text=title+preview,
source="inbox", tags=["inbox"])` + `store.append_note(task_id, «Источник:
<item_id>, <source>, <content_ref>»)`. Вложение не копируется без проверки
прав/лимитов — в MVP остаётся по content_ref.

**Bulk triage** (п. 9): POST /api/inbox/bulk (ids, action: archive|classify,
value) — только безопасные операции, лимит 100 id, результат по-элементный,
undo одним вызовом (восстановление из history), audit — события в history
каждой записи.

**Degraded-источники и watermark** (п. 10): `state/inbox_items/_sources.json`
— реестр источников: ok, error, at, watermark. POST /api/inbox/sources/status
фиксирует недоступность (degraded), watermark восстанавливается из файла
после рестарта.

**Маршруты** (server/main.py, до catch-all):

- `GET /api/inbox/items?filter=new|triaged|archived|all&scope=all|personal|work`
- `GET /api/inbox/count`, `GET /api/inbox/sources`
- `POST /api/inbox/ingest` — идемпотентный ingest + автоклассификация
- `POST /api/inbox/sources/status` — heartbeat/degraded источника
- `GET /api/inbox/{item_id}?scope=`, `GET /api/inbox/{item_id}/links`
- `POST /api/inbox/{item_id}/classify|link|unlink|create-task|archive|undo`
  — решения владельца (403 агенту)
- `POST /api/inbox/bulk` — массовые безопасные действия (403 агенту)

**Feature flag / откат:** `INBOX_ENABLED` (`ASSISTANT_INBOX_ENABLED`,
по умолчанию включён) в `server/config.py`; выключение скрывает API и UI.
Миграции не нужны (новое хранилище, schema_version=1). Данные не удаляются
при откате.

**Тесты** (tests/test_inbox.py): обязательные кейсы промпта (раздел 7) —
одинаковое письмо дважды → один item; личное письмо недоступно рабочей
роли (scope); uncertain не создаёт Task; недоступный источник = degraded;
большой файл → контролируемая ошибка. Плюс: undo bulk, переживание
рестарта, linking-подсказки, создание задачи с трассировкой, пустые/битые
входы.
