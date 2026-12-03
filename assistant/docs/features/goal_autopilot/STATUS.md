# STATUS.md — Автопилот целей (Goal Autopilot)

Задача 2026-11-30-T1501 (промпт 01/30, волна P2). Обновляется после каждого этапа.

| Этап | Статус |
|---|---|
| A. Разведка без правок | сделано (см. PLAN.md «Разведка (факты)») |
| B. Мини-план MVP | сделано (PLAN.md: MVP, схема, API, цикл, тесты) |
| C. Контракты и тесты | сделано — server/goals.py (schema_version 1, валидация, хранилище state/meta/goals/) + tests/test_goals.py |
| D. Backend API | сделано — server/goals_api.py, 11 роутов /api/goals*, ACL через policy.context_for, подключён в server/main.py |
| E. Сквозная интеграция | сделано — цикл создаёт обычные Task через store.create_task, evaluate с evidence, needs_owner при исчерпании лимита |
| F. Интерфейс | сделано — web/src/components/GoalsPanel.tsx (+vitest 4 passed), api.ts хелперы, монтаж в DiagnosticsPanel; tsc чисто |
| G. Проверки и выпуск | сделано — pytest test_goals.py 12 passed, полный pytest 1865 passed (контрольный прогон, находка F008), tsc чисто, E2E-смоук SMOKE OK (порт 8703, изолированный state); TEST_REPORT.md |

## Найденные файлы (шаг A)

- `server/store.py` — TaskStore (create_task, _WRITE_LOCK), источник истины задач
- `server/actions.py`/`actions_api.py` (T1499) — эталон модуля: typed-ошибки с кодами, JSON в config.META, ACL через policy.context_for
- `server/main.py` — подключение роутеров
- `server/success_metrics.py` — количественные цели по категориям задач; отношения к Goal не имеет, не дублируем
- Существующей реализации Goal нет (grep по server/web/tests)

## Изменённые файлы

- `server/goals.py` — новый: GoalDefinition/GoalRun/GoalEvaluation, валидация, хранилище state/meta/goals/, детерминированный цикл
- `server/goals_api.py` — новый: 11 роутов /api/goals*
- `server/main.py` — include_router(goals_api.router)
- `tests/test_goals.py` — новый: 12 тестов (обязательные кейсы промпта + негативы)
- `web/src/api.ts` — типы Goal/GoalTimelineEntry и функции (createGoal, listGoals, getGoal, goalAction, goalNextIteration, goalEvaluate, goalTimeline)
- `web/src/components/GoalsPanel.tsx` — новый: панель целей (создание, пауза/продолжить/отменить, доказательства, история, «не подтверждено» вместо фиктивных процентов)
- `web/src/components/GoalsPanel.test.tsx` — новый: 4 теста UI
- `web/src/components/DiagnosticsPanel.tsx` — монтаж <GoalsPanel />
- `docs/features/goal_autopilot/PLAN.md` — план (шаг B)

## Версии контрактов

- Goal/GoalRun/GoalEvaluation: schema_version = 1 (PLAN.md «Схема данных»)

## Исправленные по ходу дефекты

- max_iterations=0 и allowed_actions=[] молча заменялись дефолтом (`or` в валидации) — найдено тестами, исправлено (server/goals.py)
- schema_version не отдавался в API-виде цели — добавлен в _view
- статус not_achieved был объявлен, но недостижим владельцем — добавлены
  close_not_achieved() и POST /api/goals/{id}/close-not-achieved (идемпотентен)

## Блокеры

- нет

## Один следующий конкретный шаг

MVP готов (A–G, E2E-смоук прошёл). Вне этой задачи: рестарт живого сервера
8700 (панель «Цели» появится в «Диагностике» прод-морды) и — по отдельному
решению владельца — автозапуск evaluate из решённых задач-итераций
(сейчас оценка запускается явно через POST /api/goals/{id}/evaluate).
