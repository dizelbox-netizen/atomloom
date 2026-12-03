# STATUS — Фича 28/30 «Фабрика тестов»

Задача: T1518. Прогон: opencode#1, 01.12.2026 (МСК), попытка 17 (первые 16 —
возврат в очередь по СТОП-условию зависимостей T1499, работы не было).

## Чек-лист этапов A–G

- [x] A — разведка: server/quality.py (checks/статусы/рework), server/actions.py
      и actions_api.py (паттерн append-only JSONL + _actor), server/leases.py
      (claim/stale/LeaseHeld), server/store.py (expected_rev/RevisionConflict),
      tests/ (~90 файлов, conftest-изоляция), scripts/check.sh, UI-паттерн
      ActionPlansPanel в DiagnosticsPanel.
- [x] B — мини-план: PLAN.md (этот каталог). MVP = детерминированный каталог
      сценариев без LLM, хранилище append-only JSONL в META, изолированный
      прогон через ASSISTANT_STATE_DIR.
- [x] C — контракты: TestPlan/TestArtifact/TestRun, schema_version=1,
      diff_ref (sha256), TestFactoryError с кодами, лимиты (дифф 200 КБ,
      8 артефактов, 6 сценариев, таймаут 180 с), флаг enabled().
- [x] D — backend: server/test_factory.py (движок) + server/test_factory_api.py
      (роутер), подключены в main.py; флаг в config.py.
- [x] E — интеграция: suggest идемпотентен по diff_ref; run — подпроцесс pytest
      в изолированном state; accept — только владелец (require_owner_decision);
      gate — human-проверка через quality.add_check; report — сводка + flaky +
      quality-блок; audit.record на каждое событие.
- [x] F — UI: web/src/components/TestFactoryPanel.tsx в Диагностике (api.ts:
      listTestPlans/acceptTestArtifact), статусы пройдено/провалено/не
      запускалось, сценарии с дублями, empty/error состояния.
- [x] G — проверки: tests/test_test_factory.py (16), регрессия test_api +
      test_actions + test_quality_engine (139), npm build + vitest App (3).

## Изменённые файлы

- server/test_factory.py (новый, ~700 строк)
- server/test_factory_api.py (новый, ~110 строк)
- server/main.py (2 строки: импорт + include_router)
- server/config.py (флаг TEST_FACTORY_ENABLED)
- web/src/api.ts (типы TestPlan/TestArtifact/TestReport + 2 функции)
- web/src/components/TestFactoryPanel.tsx (новый)
- web/src/components/DiagnosticsPanel.tsx (импорт + монтаж панели)
- tests/test_test_factory.py (новый, 16 тестов)
- docs/features/test_factory/PLAN.md, STATUS.md, TEST_REPORT.md

## Контракты

- POST /api/tasks/{id}/tests/suggest — план по диффу (403 unattributed;
  400 unknown_task/diff_too_large/secret_in_diff/bad_risk_class; идемпотентен
  по diff_ref).
- POST /api/tasks/{id}/tests/run — прогон артефакта (404 план/артефакт;
  environment=isolated-state, attempt растёт).
- POST /api/tasks/{id}/tests/accept — только владелец (агенту 403;
  повторное решение — 400 already_reviewed).
- POST /api/tasks/{id}/tests/gate — human-проверка Quality Engine.
- GET /api/tasks/{id}/tests/report, GET /api/test-factory.

## Тесты (факт)

- tests/test_test_factory.py: 16 passed.
- Регрессия: tests/test_api.py + test_actions.py + test_quality_engine.py —
  139 passed.
- web: npm run build — ok; vitest src/App.test.tsx — 3 passed.
- ruff (E4/E7/E9/F) на новых файлах — чисто; mypy на server/test_factory*.py —
  0 ошибок по этим файлам. Полный check.sh (ruff/mypy на всём репо) не гнал:
  в песочнице нет ruff/mypy, uvx-версия даёт ~300 исторических замечаний в
  существующих файлах (см. TEST_REPORT, блок «Ограничения»).

## Блокеры

- Нужен рестарт боевого сервера (штатно, владельцем: ! bash scripts/fix-net.sh),
  до него новые эндпоинты на живом 8700 вернут 404; UI-панель — после рестарта.

## Один следующий конкретный шаг

После рестарта сервера прогнать фабрику на реальной код-задаче (suggest по
диффу MR leases) и принять первый сгенерированный тест в tests/generated/.
