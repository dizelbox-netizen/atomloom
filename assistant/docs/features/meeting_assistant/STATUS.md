# STATUS.md — AI-помощник на встречах (промпт 10/30, задача T1511)

Первоисточник: `state/inbox/2026/11/30/t1491-prompts/10_meeting_assistant.md`.
Дата обновления: 30.11.2026. Этапы A–G — по алгоритму промпта.

## Чек-лист этапов

- [x] **A — разведка.** Найдено: FastAPI `server/main.py` (эндпоинты добавляются
  в конец, паттерн `HTTPException` + `from server import <модуль>` внутри хендлера),
  `server/store.py` (`create_task`, `append_log`, `atomic_write_text`, `now_iso`),
  UI — React-страницы в `web/src/components/` с навигацией через `App.tsx` +
  `ContextSidebar.tsx` (`MORE_NAV`), время — `fmtMskShort` из `web/src/utils.ts`.
  Существующей реализации встреч не было — дубликата нет.
- [x] **B — мини-план.** `PLAN.md` (MVP, схема данных, маршруты, парсер, тесты,
  flag/откат). Feature flag: фича изолирована, откат — удаление маршрутов и
  ссылки в App.tsx.
- [x] **C — контракты и тесты.** `server/meetings.py` (MeetingRecord/
  MeetingFinding/MeetingMinutes, schema_version "1.0"), `tests/test_meetings.py`.
- [x] **D — backend.** Парсер, импорт, правки/ревизии, approve, create_actions.
- [x] **E — интеграция.** Задачи создаются через `store.create_task` (единый
  Task Store), события `meetings:changed` в WebSocket-поток.
- [x] **F — интерфейс.** `web/src/components/MeetingsPage.tsx` (импорт, список,
  стенограмма рядом с протоколом, правка/подтверждение пунктов, approve,
  создание задач, экспорт MD, статусы loading/empty/error); навигация —
  «Ещё» → «Встречи».
- [x] **G — проверки.** См. `TEST_REPORT.md`.

## Найденные и изменённые файлы

**Новые:** `server/meetings.py`, `tests/test_meetings.py`,
`web/src/components/MeetingsPage.tsx`, `docs/features/meeting_assistant/`
(PLAN.md, STATUS.md, TEST_REPORT.md).

**Изменённые:** `server/main.py` (эндпоинты /api/meetings/*),
`server/config.py` (MEETINGS dir), `web/src/api.ts` (типы + функции),
`web/src/App.tsx` (страница), `web/src/components/ContextSidebar.tsx`
(MORE_NAV, тип `meetings`).

## Контракты

- `schema_version: "1.0"` на записи; хранилище `state/meetings/<meeting_id>.json`.
- API перечислены в PLAN.md («Маршруты»); ошибки — 400/403/404/409/422
  с человекопонятным `detail`.

## Тесты

9 тестов `tests/test_meetings.py` — все проходят (см. TEST_REPORT.md).

## Блокеры и ограничения

- Нужен рестарт сервера, чтобы backend-эндпоинты и пересобранный фронт
  заработали на живом сервисе (`/api/meetings` сейчас 404 на старом процессе).
  Рестарт — вне задачи (правило ассистента): `! bash scripts/fix-net.sh`.
- STT (аудио → текст) не подключён по постановке; аудио отклоняется 422 явно.

## Один следующий конкретный шаг

Рестарт сервиса владельцем, затем сквозная проверка на живом сервере:
импорт реальной стенограммы → правка → approve → «Создать задачи».
