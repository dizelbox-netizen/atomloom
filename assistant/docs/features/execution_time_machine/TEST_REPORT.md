# TEST_REPORT — Машина времени выполнения (T1498)

Дата: 30.11.2026 · Агент: opencode · Попытка: 529b47d8860f

## Команды и результаты

| Команда | Результат |
|---|---|
| `.venv/bin/pytest tests/test_timeline.py -q` | **12 passed** |
| `npx tsc --noEmit` (web/) | ошибок в изменённых файлах нет (1 пре-существующая ошибка в KnowledgeWindow.tsx — правка параллельной задачи T1492, не затрагивалась) |
| `npx vitest run src/api.test.ts src/components/TaskDetailPanel.test.tsx` | **100 passed** |
| `import server.timeline, server.execution_api` | ok |

## Обязательные тесты из постановки

| Требование | Тест | Статус |
|---|---|---|
| Повторный event id не дублируется | test_timeline_does_not_expose... → test_timeline_repeated_event_id_not_duplicated; test_api_timeline_endpoints (повторный GET) | ✅ |
| Разные попытки одного Task отделены | test_attempts_of_same_task_are_separated | ✅ |
| API не раскрывает env/keys | test_timeline_does_not_expose_secrets (payload маскирует api_key/Authorization) | ✅ |
| Пропущенный event виден как gap | test_missing_release_visible_as_gap (маркер GAP, финал не выдуман) | ✅ |
| Тысячи событий открываются постранично | test_thousands_of_events_paged_by_cursor (1200 событий, страницы без пересечений) | ✅ |

## Что НЕ запускалось / ограничения

- E2E на живом сервере не выполнялся: живой сервис перезапускать запрещено
  (правила задачи/AGENTS.md). Сквозной сценарий проверен через TestClient
  (test_api_timeline_endpoints) и юнит-уровне данных реальных источников.
- UI-вкладка проверена компиляцией и существующими тестами панели; ручной
  клик по вкладке — после рестарта сервера и пересборки фронта.
- Тесты отмены/повторного выполнения и конкуренции lease для timeline не
  писались (хроника append-only, читает уже записанные источники).

## Полный сюит

`.venv/bin/pytest tests/test_timeline.py tests/test_execution_budget.py tests/test_checkpoints.py tests/test_execution_recovery.py -q` — см. вывод в живом логе задачи.
