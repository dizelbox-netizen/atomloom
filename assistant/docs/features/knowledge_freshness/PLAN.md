# PLAN: Память с контролем актуальности (промпт 19/30, T1497)

Задача: 2026-11-30-T1497 (волна P0 — Качество/объективность).
Первоисточник: `state/inbox/2026/11/30/t1491-prompts/19_knowledge_freshness.md`.

## Зачем

Обеспечить жизненный цикл знаний: пометка stale по **факту изменения
источника** (не по возрасту), проверка и предложение обновления с сохранением
истории решений.

## MVP (выбранный вариант)

Ленивый scan по хэшу исходника + API, без хука в watcher и без автосоздания
задач очереди:

- **Вариант A (выбран):** `freshness()` вычисляет состояние исходника
  (`tracked/changed/missing/unverified/untracked`) сравнением sha256 файла
  `provenance_ref` с записанным `source_hash`; `scan_freshness()` помечает
  stale с историей; `revalidate()` фиксирует проверку; `supersede()` создаёт
  новую запись со связью `supersedes/superseded_by`. Цена: минимальный дифф
  только в knowledge-зоне; риск: обнаружение изменения — по запросу, не
  в реальном времени (осознанное ограничение MVP).
- **Вариант B (отклонён):** хук в `server/watch.py` — реальное время, но
  задевает чужую подсистему watcher.
- **Вариант C (отклонён):** revalidation через создание задач очереди —
  follow-up задачи требуют явного апрува владельца (assistant-013).

## Схема данных (расширение KnowledgeEntry, второй store не создаётся)

Новые поля frontmatter: `provenance_ref`, `observed_at`, `last_checked_at`,
`source_hash` (sha256), `valid_from`, `validity_conditions`,
`dependency_refs` (список), `current_state`, `supersedes`.

## API

- `GET /api/knowledge/stale` — записи с основаниями stale + метрики
  (`stale_share`, `time_to_revalidate_s`); статусы файлов не меняет.
- `POST /api/knowledge/scan-freshness` — скан всех записей, пометка stale
  (rejected — только `needs_revisit` в истории).
- `POST /api/knowledge/entries/item/revalidate?kid=` — сверить исходник,
  зафиксировать `last_checked_at`; статус не меняет (решение за владельцем);
  идемпотентен.
- `POST /api/knowledge/entries/item/supersede?kid=` — новая запись
  (`supersedes`), старая — `superseded` + `superseded_by`; история сохраняется.

## Retrieval

- `collect()`: stale-записи уходят в конец выдачи, не удаляются.
- `recall()`: stale опускается ниже равных по релевантности.
- `context_view()`: причины свежести попадают в `warning`, поле
  `stale_by_source`, `requires_verification=True` — устаревшее знание не
  читается как подтверждённый факт.

## Тесты

`tests/test_knowledge_freshness.py`: 5 обязательных сценариев из промпта +
идемпотентность revalidate + rejected needs_revisit + API.

## Откат

Изменения аддитивны: старые записи без новых полей работают как раньше
(`freshness` отдаёт `untracked`, меток не ставит). Откат — отключение новых
эндпоинтов/полей не требуется: флаг `ASSISTANT_KNOWLEDGE_ENABLED` остаётся
единственным выключателем движка.
