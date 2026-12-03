# STATUS — Фича 21/30 «Предпросмотр последствий (Dry Run)»

Задача: T1499. Прогон: claude#1, 01.12.2026 (МСК), попытка 6 (первые 5 —
возврат в очередь по СТОП-условию зависимостей, работы не было).

## Чек-лист этапов A–G

- [x] A — разведка: policy.py (гранты, JSONL), security.py
      (require_owner_decision), store.py (update_task/expected_rev,
      RevisionConflict), tools/registry.py (tool_class), шаблон роутера
      execution_api.py, UI-паттерн DiagnosticsPanel (гранты).
- [x] B — мини-план: PLAN.md (этот каталог), MVP = task.update/task.create +
      честный unsupported, хранилище append-only JSONL в META.
- [x] C — контракты: ActionPlan/ApplyRun в server/actions.py, ActionError с
      кодами, hash плана, лимит MAX_TARGETS=100, TTL 24 ч.
- [x] D — backend: server/actions.py (движок) + server/actions_api.py
      (роутер /api/actions/*), подключён в server/main.py.
- [x] E — интеграция: approve только владелец (require_owner_decision),
      apply повторно проверяет hash/approve/ревизии (expected_rev), ACL,
      лимиты; audit — append-only журнал + GET /audit.
- [x] F — UI: web/src/components/ActionPlansPanel.tsx в Диагностике
      (api.ts: previewActions/list/approve/cancel/apply), diff «было →
      стало», warnings, честные состояния empty/error/partial/stale.
- [x] G — проверки: tests/test_actions.py (13 тестов), test_api.py
      (регрессия, 110), сквозной сценарий на изолированном state.

## Изменённые файлы

- server/actions.py (новый, ~460 строк)
- server/actions_api.py (новый, ~120 строк)
- server/main.py (2 строки: импорт + include_router)
- web/src/api.ts (типы ActionPlan/ApplyOutcome + 5 функций)
- web/src/components/ActionPlansPanel.tsx (новый)
- web/src/components/DiagnosticsPanel.tsx (импорт + монтаж панели)
- tests/test_actions.py (новый, 13 тестов)
- docs/features/safe_dry_run/PLAN.md, STATUS.md, TEST_REPORT.md

## Контракты

- POST /api/actions/preview — план без изменения состояния (403
  unattributed; 400 unknown_tool/unknown_target/too_many_targets).
- POST /api/actions/{plan_id}/approve|cancel — только владелец (агенту 403);
  повторный approve — 409.
- POST /api/actions/{plan_id}/apply — idempotency_key обязателен; тот же
  ключ — прежний результат без исполнения; исполненный план одноразовый
  (409); stale-ревизии — 409 + план в статусе stale/partial.
- GET /api/actions, GET /api/actions/{plan_id}, GET /api/actions/{plan_id}/audit.

## Тесты

- tests/test_actions.py: 13 passed (детали — TEST_REPORT.md).
- tests/test_api.py: 110 passed (регрессия main.py).

## Блокеры

- Нужен рестарт боевого сервера (штатно, владельцем: ! bash scripts/fix-net.sh),
  до него новые эндпоинты на живом 8700 вернут 404; UI-панель после рестарта.

## Один следующий конкретный шаг

Штатный рестарт сервиса владельцем + живой smoke панели «Диагностика →
Предпросмотр изменений»; затем executor для писем (текст и получатель —
через гранты assistant-007) и автоматические компенсации (откат
применённого plan-ом task.update по сохранённым was-значениям).
