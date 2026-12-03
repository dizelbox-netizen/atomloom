# STATUS — Фича 23/30: Живая карта проектов (задача 2026-11-30-T1519)

Дата обновления: 2026-11-30 (агент opencode#2, run 9cfd987a0376).

## Чек-лист этапов A–G

- [x] A — разведка: server/store.py (list_tasks/read_task, frontmatter задач:
      attachments, context_links, skill, schedule_parent, duplicate_of, tags),
      server/knowledge.py (записи: source_task, related_tasks, service,
      code_ref, dependency_refs, supersedes, refs, scope/acl, is_personal_scope),
      server/decisions.py (решения поверх knowledge kind=decision/rejected),
      server/main.py (паттерн роутов + HTTPException, viewer-параметр),
      server/evidence_map.py и docs/features/evidence_map (образец фичи 17/30),
      web/src/api.ts (api-хелперы), web/src/components/TaskDetailPanel.tsx,
      web/src/components/TaskRelations.tsx (флоу parent/children — другой
      вид связей, не дублируем), tests/conftest.py, tests/test_evidence_map.py.
- [x] B — мини-план: PLAN.md (MVP, схема, 2 альтернативы, flag/откат, тесты).
- [x] C — server/graph_map.py: EntityRef/RelationEdge, извлечение прямых
      связей из frontmatter, дедуп, TTL-кэш производных рёбер, ACL-фильтр
      до выборок, ручные рёбра state/graph/edges.json (schema_version 1.0),
      neighbors/impact с лимитами глубины/узлов и защитой от циклов.
- [x] D — роуты main.py: GET /api/graph/neighbors, GET /api/graph/impact,
      POST /api/graph/edges/propose, POST /api/graph/edges/{id}/approve;
      config.GRAPH + GRAPH_ENABLED.
- [x] E — интеграция: карта читает живые state/ через store/knowledge;
      сквозной сценарий покрыт API-тестом (test_api_e2e_service_change_scenario).
- [x] F — UI: web/src/components/GraphLinks.tsx (панель «Связано с этой
      задачей», радиус влияния по кнопке, переходы к задачам, состояния
      loading/empty/error, пометки proposed/удалена), хелперы web/src/api.ts
      (graphNeighbors, graphImpact, типы), подключение в TaskDetailPanel;
      tsc --noEmit чисто, vite build ок под service.lock.
- [x] G — pytest полный 1677 passed (включая новые), tsc 0, TEST_REPORT.md;
       ревизия 30.11 23:15 МСК (rework F001–F003 ревью T1603): дедуп
       производных рёбер + тест (18 passed), docstring neighbors, разбивка
       рёбер в отчёте (703 = 9 типов).
      E2E — через TestClient (живой сервер не перезапускался: рестарт
      запрещён правилами задачи; для включения на живом сервере нужен
      рестарт — см. ограничения).

## Найденные файлы (Шаг A)

server/store.py, server/knowledge.py, server/decisions.py, server/main.py,
server/config.py, server/evidence_map.py, web/src/api.ts,
web/src/components/TaskDetailPanel.tsx, web/src/components/TaskRelations.tsx,
tests/conftest.py, tests/test_evidence_map.py, tests/test_decisions.py.

## Изменённые файлы

- docs/features/living_project_map/PLAN.md, STATUS.md (этот файл), TEST_REPORT.md;
- server/graph_map.py (новый), server/config.py (+GRAPH, +GRAPH_ENABLED),
  server/main.py (4 роута);
- web/src/components/GraphLinks.tsx (новый),
  web/src/components/TaskDetailPanel.tsx (панель), web/src/api.ts (типы+хелперы);
- tests/test_graph_map.py (новый).

## Версии контрактов

- новый контракт: state/graph/edges.json schema_version 1.0 (RelationEdge);
- существующие контракты (store, knowledge, task_result) не менялись.

## Блокеры

Нет. Рестарт сервера для включения живого API — по правилам задачи не
выполнялся (см. TEST_REPORT, «Риски и ограничения»).

## Один следующий конкретный шаг

Follow-up (вне задачи): после рестарта сервера проверить панель на живой
морде и рассмотреть страницу-обзор карты по сервисам (сейчас карта —
панель задачи + impact по запросу).
