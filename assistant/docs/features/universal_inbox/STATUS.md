# STATUS.md — Универсальный Inbox (Universal Inbox)

Задача 2026-11-30-T1507 (промпт 08/30, волна P1). Статус: **готово**.

## Реализовано

- **Хранилище** `state/inbox_items/*.md` — markdown + frontmatter по
  паттерну contacts/commitments (state/ — источник истины, schema_version=1).
- **Идемпотентный ingest** `POST /api/inbox/ingest`: item_id =
  `inb-<sha256(source|external_id|content_version)[:10]>` — повтор того же
  события возвращает существующую запись (дедуп), source_refs не дублируются.
- **Детерминированный классификатор**: лексические маркеры 5 классов,
  победитель по числу совпадений, ноль/ничья → `uncertain`
  (classification=unclassified, confidence=low, никаких автодействий).
  Rationale + evidence сохраняются в записи.
- **Scope-изоляция**: personal/work; чтение чужого скоупа — отказ (404:
  без утечки факта существования).
- **Решения владельца**: classify, link/unlink (подсказки — пересечение
  токенов с открытыми задачами), create-task (через `store.create_task` +
  note с трассировкой первоисточника), archive, undo — 403 агенту
  (`require_owner_decision`).
- **Bulk triage**: archive/classify до 100 id, по-элементный результат,
  undo, события в history каждой записи.
- **Источники и degraded**: `state/inbox_items/_sources.json` (ok, error,
  at, watermark), переживает рестарт; `POST /api/inbox/sources/status`.
- **Контролируемый отказ на oversized**: text > 200 000 знаков — 400 с
  подсказкой (вложение в state/inbox/ + content_ref), ничего не пишется.
- **UI**: страница `web/src/components/InboxPage.tsx` (фильтры статуса и
  scope, бейдж класса, rationale, первоисточник, связи, история, undo,
  массовые действия, uncertain-карточка без автокнопок), бейдж 📥 в шапке
  (новые + неясные, опрос раз в 60 с), раздел в сайдбаре и Command Palette.
- **Feature flag**: `INBOX_ENABLED` (`ASSISTANT_INBOX_ENABLED=0` — API
  отдаёт 404, данные не удаляются).

## Маршруты

14 роутов в `server/main.py` (блок «Универсальный Inbox», зарегистрирован
ДО catch-all `GET /api/inbox/{file:path}`): items, count, sources,
sources/status, ingest, item, links, classify, link, unlink, create-task,
archive, undo, bulk.

## Ограничения (MVP)

- Автоподтягивание из поллеров (server/email.py, telegram, exchange) не
  сделано — ingest явный (адаптер-вызов); подключение источников —
  следующий шаг.
- Классификатор эвристический (без LLM): переформулировки маркеров может
  не поймать → uncertain (безопасно: ждёт решения).
- Дедуп только по (source, external_id, content_version).
- Telegram-кнопки — вне MVP (как в T1506).
- На живом сервере 8700 страница появится после штатного рестарта
  (сервер по ограничению задачи не рестартировался; сборка фронта
  `web/dist` уже актуальна).
