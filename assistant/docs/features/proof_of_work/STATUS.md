# STATUS — Фича 02/30: Proof of Work (задача 2026-11-30-T1493)

Дата обновления: 2026-11-30 (агент claude, run d8f0afffdcad).

## Чек-лист этапов A-G

- [x] A — разведка: results.py/quality.py/success_metrics/main.py API/UI/тесты
      прочитаны; существующая реализация найдена (этап 03, T515), расширяем её.
- [x] B — мини-план: MVP = waive-гейт, verify/outcome/evidence API,
      EvidenceRegistry-атрибуты, лимит rework-циклов обычной задачи, UI-метка.
- [x] C — контракты и тесты: статус `waived`, `waive_check()` (owner-only,
      reason обязателен, аудит: log + событие QUALITY_GATE_WAIVED).
- [x] D — backend: POST /api/tasks/(id)/quality/(gate)/waive (403 не-владельцу),
      GET /api/tasks/(id)/outcome, GET /api/tasks/(id)/evidence,
      POST /api/tasks/(id)/verify (results.verify_result).
- [x] D2 — store.add_artifact: attempt_id (produced_by_attempt), scope;
      results.request_rework: лимит циклов обычной задачи (max_rework),
      после предела автопереоткрытие отключено.
- [x] E — интеграционный сценарий: test_verify_evidence_stale +
      test_api_waive_outcome_evidence_verify (TestClient, изолированный state).
- [x] F — UI: StagesPanel CHECK_STATUS_STYLE += waived; types.ts QualityCheck
      .status += "waived"; фронт пересобран (tsc -b && vite build, ok) под
      service.lock.
- [x] G — проверки: pytest полный прогон (1472 теста), tsc --noEmit чисто;
      TEST_REPORT.md записан.

## Найденные файлы (Шаг A)

server/results.py, server/quality.py, server/store.py, server/main.py,
server/success_metrics.py, server/quality_dash.py, server/schemas/task_result.schema.json,
tests/test_results.py, tests/test_quality_engine.py, web/src/components/TaskDetailPanel.tsx,
web/src/components/StagesPanel.tsx, web/src/types.ts.

## Изменённые файлы

- server/quality.py — статус waived, blocking/all_resolved, waive_check;
- server/results.py — verify_result, register_artifact(attempt_id, scope),
  лимит rework-циклов обычной задачи;
- server/store.py — add_artifact(attempt_id, scope);
- server/main.py — 4 новых эндпоинта (waive/outcome/evidence/verify);
- tests/test_results.py — 6 новых тестов (39 всего в файле);
- web/src/components/StagesPanel.tsx, web/src/types.ts — метка и тип waived;
- web/dist/ — пересобран.

## Версии контрактов

- task_result.schema.json — без изменений (1.0); outcome-enum не расширялся;
- quality[]: статус-множество расширено на `waived` (обратно совместимо:
  старые клиенты увидят неизвестный статус и не сломаются — чтение);
- артефакт: добавлены опциональные поля (старые записи валидны).

## Блокеры

Нет. Полный прогон pytest: 1 падение вне фичи
(tests/test_timeline.py::test_thousands_of_events_paged_by_cursor) —
порядкозависимый флак, воспроизводится и без правок фичи (проверено stash'ем),
изолированно проходит.

## Один следующий конкретный шаг

Подключить POST /verify к maintenance-тику сервера: периодическая
перевалидация verified-результатов с файловыми артефактами (сейчас verify —
ручной/вызов по API), чтобы «evidence stale» обнаруживался автоматически.
