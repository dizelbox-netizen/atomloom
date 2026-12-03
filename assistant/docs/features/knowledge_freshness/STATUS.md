# STATUS: Память с контролем актуальности (промпт 19/30, T1497)

Чек-лист этапов A–G (обновляется после каждого этапа).

## A — Разведка (без правок)

- [x] `server/knowledge.py` — Knowledge Engine: статусы (включая stale,
  superseded), `context_view` (effective_status, valid_until, provenance),
  `collect/recall/search_rejected`; `_FIELDS`, история в frontmatter.
- [x] `server/main.py` — `/api/knowledge/entries*` (+ item/decision),
  реестр решений T1496 (`/api/decisions*`, `decisions.py`).
- [x] `server/watch.py` — watcher state/ (задевать не стали — вариант B).
- [x] `server/events.py`, `server/sources.py`, `server/scheduler.py` —
  события/источники/планировщик; для MVP не требуются.
- [x] UI: `web/src/components/KnowledgeWindow.tsx` (EntriesTab/DecisionsTab),
  `web/src/api.ts` (`KnowledgeEntry`, knowledge-функции).
- [x] Тесты: `tests/test_knowledge_lifecycle.py` (stale не факт),
  `test_knowledge_engine.py`, `test_decisions.py`.

## B — Мини-план

- [x] MVP, файлы, схема данных, маршруты, тесты, откат — `PLAN.md`.

## C — Контракты и тесты

- [x] Поля записи + валидация (даты ISO, строки/списки) в `knowledge.py`.
- [x] Негативные тесты (пропавший источник, неизвестный kid → 404).

## D — Backend

- [x] `freshness()`, `mark_stale()`, `scan_freshness()`, `revalidate()`,
  `supersede()`, `stale_report()` в `server/knowledge.py`.
- [x] Возраст сам по себе знание не помечает (тест).

## E — Сквозная интеграция

- [x] Retrieval: `collect()` — stale в конец; `recall()` — понижение;
  `context_view()` — причины в warning, `stale_by_source`.
- [x] rejected: решение владельца не переворачивается, по факту изменения
  исходника — пометка `needs_revisit` в истории (условие revisit_if читает
  человек/агент при пересмотре).

## F — Интерфейс

- [x] Раздел «Нуждаются в проверке» в KnowledgeWindow (причины + метрики).
- [x] Индикатор ● в списке записей; кнопка «⟳ Проверить актуальность».
- [x] loading/empty/error: stale=null → блок не рисуется; ошибки кнопки — в msg.

## G — Проверки и выпуск

- [x] `pytest` targeted: 35 passed (см. TEST_REPORT.md).
- [x] `tsc --noEmit` в web/: 0 ошибок; vitest SearchPage: 3 passed.
- [ ] Пересборка `web/` dist и рестарт сервера — вне задачи (нужен
  рестарт: `! bash scripts/fix-net.sh`); E2E на живом сервере после выката.

## Следующий конкретный шаг

Пересборка фронтенда под service.lock + рестарт сервера, затем ручной
сценарий: изменить файл-исходник записи → «Проверить актуальность» →
предложение обновления через supersede.
