# STATUS: work_waste_auditor (промпт 29/30, T1515)

Обновляется после каждого этапа. Чек-лист A-G, найденные/изменённые файлы,
версии контрактов, тесты, блокеры, один следующий шаг.

## Этапы

- [x] A — разведка: store.list_tasks/list_skills (store.py), scheduler.py,
      improve.py (образец предложений/решений), config.py (STATE-пути),
      main.py (эндпоинты скиллов), web App.tsx/ContextSidebar/CommandPalette
      (обвязка страниц), tests/test_uncertainty.py (образец изолированных тестов)
- [x] B — мини-план: см. PLAN.md (вариант A — детерминированные эвристики,
      read-only, без автоисполнения)
- [x] C — server/optimization.py: WasteFinding schema 1.0, реестр,
      5 классификаторов, подавление dismiss->revisit_if (смока прошёл)
- [x] D — API /api/optimization/* в server/main.py (4 эндпоинта);
      работает после рестарта сервера (python-правки)
- [x] E — E2E analyze на фактическом state: 1403 задачи/44 скилла,
      90 proposed (5 дублей — в т.ч. реальные T1556/T1558/T1559),
      122 stale; идемпотентен; состояние задач не меняло
- [x] F — OptimizationPanel.tsx + api.ts + App/ContextSidebar/CommandPalette;
      vitest 498 passed (в т.ч. 4 новых), tsc по файлам фичи чист
- [x] G — pytest 10/10 + смежные 68, vitest 498; полная сборка фронта
      (npm run build) падает на ПАРАЛЛЕЛЬНЫХ правках T1551 (meetings) —
      не код фичи; повторить после завершения параллельных задач

## Контракты

- WasteFinding schema_version "1.0" (state/optimization/findings.json)
- OptimizationDecision (state/optimization/decisions.jsonl)
- API: GET /api/optimization/findings, POST /api/optimization/analyze,
  POST /api/optimization/findings/{id}/decision, POST /api/optimization/findings/{id}/preview

## Изменённые файлы

- docs/features/work_waste_auditor/{PLAN,STATUS,TEST_REPORT}.md
- server/config.py (OPTIMIZATION-путь)
- server/optimization.py (новый)
- server/main.py (+4 эндпоинта)
- tests/test_optimization.py (новый)
- web/src/api.ts, web/src/components/OptimizationPanel.tsx (новый),
  web/src/App.tsx, web/src/components/ContextSidebar.tsx,
  web/src/components/CommandPalette.tsx

## Блокеры

- нет (СТОП-условие снято: T1493..T1498 done)

## Ограничения MVP

- excess-tool-calls и oversized-context не классифицируются: требуют
  телеметрии исполнения (execution telemetry), в стационаре данных нет.
  Следующий шаг: собрать метрики tool-вызовов из results/artifacts и
  добавить детектор отдельным шагом.
- Launchd-плелисты машины владельца вне репо: динамические ссылки на скрипты
  помечаются неопределённостью, анализ — только статический.

## Один следующий конкретный шаг

Следующий шаг: пересборка фронта + рестарт сервера (нужен владелец или
держатель service.lock) — до рестарта API /api/optimization/* и панель
неактивны в живом сервисе.
