# PLAN — Фича 28/30 «Фабрика тестов» (T1518)

## MVP

Детерминированный (без LLM) конвейер: дифф задачи → TestPlan со сценариями
по затронутым контрактам → сгенерированные тесты → прогон в изолированном
state (ASSISTANT_STATE_DIR=tmp) → приёмка владельцем в постоянный набор.

Рабочий пользовательский сценарий (раздел 1 промпта): агент изменил
обработчик lease — фабрика анализирует diff, находит затронутые контракты,
создаёт тест на stale heartbeat/claim race, запускает его и предлагает
добавить к постоянному набору (accept — только владелец).

## Затрагиваемые файлы

- server/test_factory.py (новый) — движок: анализ диффа, каталог сценариев,
  генерация, изолированный прогон, приёмка, отчёт, QualityGate-интеграция.
- server/test_factory_api.py (новый) — роутер /api/tasks/{id}/tests/*.
- server/main.py — импорт + include_router (2 строки).
- server/config.py — флаг ASSISTANT_TEST_FACTORY_ENABLED.
- web/src/api.ts, web/src/components/TestFactoryPanel.tsx (новый),
  web/src/components/DiagnosticsPanel.tsx — панель в Диагностике.
- tests/test_test_factory.py (новый).

## Схема данных

- TestPlan {plan_id, schema_version, task_id, diff_ref (sha256-16),
  requirements, risk_class, commands, affected_files, changed_symbols,
  scenarios[], created_at, actor, status}.
- TestArtifact {artifact_id, scenario, kind, requirement_ref, file_ref,
  review_status: pending|accepted|rejected, accepted_path,
  baseline_result, after_result}.
- TestRun {artifact_id, attempt, environment: isolated-state, status:
  passed|failed|timeout|error, output_tail, actor, at}.

Хранилище — append-only JSONL `state/meta/test-factory.jsonl` (по образцу
грантов policy.py и планов Dry Run actions.py); актуальное состояние —
свёртка событий по plan_id. Сгенерированные тесты — `state/meta/
test-factory/<plan_id>/artifact-N.py`; в репозиторий попадают только после
accept (копия в `tests/generated/` с провенансом).

## Маршруты

- POST /api/tasks/{task_id}/tests/suggest {diff, requirements?, risk_class?}
- POST /api/tasks/{task_id}/tests/run {plan_id, artifact_id, timeout_s?}
- POST /api/tasks/{task_id}/tests/accept {plan_id, artifact_id, decision}
  — только владелец (security.require_owner_decision)
- POST /api/tasks/{task_id}/tests/gate {plan_id} — human-проверка качества
- GET /api/tasks/{task_id}/tests/report — сводка + flaky + quality-блок
- GET /api/test-factory — все планы

## Каталог сценариев (детерминированный)

| kind | Триггер (keywords по диффу) | Тест |
|---|---|---|
| concurrency | lease/heartbeat/claim/sweep | stale heartbeat / claim race (реальный прогон) |
| regression | store/update_task/rev | revision conflict (реальный прогон) |
| smoke | всегда | импорт изменённых модулей (реальный прогон) |
| security | auth/token/policy | требует ручной доработки (честно: requires authoring) |

Дубли: существующее покрытие ищется по именам тестовых функций
(test_*<символ из диффа>* + слово области); найден дубль — сценарий не
генерируется, помечается в плане.

## Feature flag и откат

- Включение/выключение: `ASSISTANT_TEST_FACTORY_ENABLED=0` — suggest/run/
  accept/gate дают 403, чтение отчёта работает.
- Откат: не подключать роутер (main.py, 2 строки), данные — отдельный JSONL,
  существующее поведение не меняет. Постоянный набор пополняется только
  файлом tests/generated/ при явном accept — откат удаления файла.

## Тесты

tests/test_test_factory.py: мутационная чувствительность (2 дефекта в
leases), дубли, изоляция state, flaky-пометка, лимиты диффа, негативные
сценарии, сквозной сценарий через TestClient (16 тестов).
