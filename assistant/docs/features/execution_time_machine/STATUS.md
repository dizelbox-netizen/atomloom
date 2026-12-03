# STATUS — Машина времени выполнения (T1498)

Обновлено: 30.11.2026 (агент opencode, попытка 529b47d8860f)

## Этапы A–G

- [x] A — разведка: events.py (outbox, типизированные конверты), checkpoints.py
      (JSONL по run_id), results.py (Result Registry, attempt_id), store.py
      (history в frontmatter), execution.py (usage прогонов движка),
      leases.py (claim/release), execution_api.py (роутер /api/tasks),
      web TaskDetailPanel (вкладки), api.ts (ETag-кэш GET).
- [x] B — мини-план: MVP = timeline из существующих источников + attempts +
      compare; затронутые файлы: server/timeline.py (новый),
      server/execution_api.py, tests/test_timeline.py (новый),
      web/src/api.ts, web/src/components/ExecutionTimeline.tsx (новый),
      web/src/components/TaskDetailPanel.tsx. Откат — не коммитилось,
      откат = git checkout затронутых файлов + удаление новых.
- [x] C — контракты и тесты: ExecutionEvent со schema_version, тесты
      дедупа/gap/секретов/пагинации/негативные (test_timeline.py).
- [x] D — backend: server/timeline.py + 3 GET-эндпоинта в execution_api.py
      (404/400, идемпотентный GET).
- [x] E — сквозная интеграция: данные берутся из живых источников
      (outbox/checkpoints/results/execution/history) по их реальным
      контрактам; TestClient-тест на эндпоинты.
- [x] F — интерфейс: вкладка «⏱ Хроника» в TaskDetailPanel: фильтр
      (все/ошибки/контрольные точки/попытки), подгрузка страниц,
      раскрытие технических данных, сравнение двух попыток,
      loading/empty/error состояния. `tsc --noEmit` чистый по моим файлам;
      vitest api.test.ts + TaskDetailPanel.test.tsx — 100 passed.
- [x] G — проверки: pytest tests/test_timeline.py (12 passed); смежные
      тесты execution — см. TEST_REPORT.md.

## Изменённые файлы

- server/timeline.py — НОВЫЙ (модуль хроники)
- server/execution_api.py — +3 эндпоинта
- tests/test_timeline.py — НОВЫЙ (12 тестов)
- web/src/api.ts — типы + getTaskTimeline/getTaskAttempts/compareTaskAttempts
- web/src/components/ExecutionTimeline.tsx — НОВЫЙ
- web/src/components/TaskDetailPanel.tsx — вкладка timeline
- docs/features/execution_time_machine/{PLAN,STATUS,TEST_REPORT}.md

## Версии контрактов

- timeline schema_version: "1.0"

## Блокеры

Нет. Нужен рестарт сервера для активации python-правок (в задачу пометка
добавлена в отчёт).

## Следующий конкретный шаг

Ревью владельца; затем RunSnapshot версий конфигов (см. PLAN.md «не входит
в MVP»).
