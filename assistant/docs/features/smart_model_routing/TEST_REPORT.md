# TEST_REPORT — Умная экономия моделей (фича 26/30, T1500)

Обновлено: 01.12.2026 (попытка f83c2eaf5f02). Все команды — из корня
assistant/.

## Backend

- .venv/bin/pytest tests/test_routing.py -q → **12 passed** (0.12s).
  Покрывают обязательные сценарии фичи:
  - политика данных: чувствительные задачи — внешний провайдер
    отфильтрован, запрещённый не выбирается ради экономии
    (test_sensitive_external_blocked_by_data_policy,
    test_decide_never_selects_policy_violation);
  - провайдер с 401 → readiness UNAVAILABLE, fallback на следующего,
    причина в shadow-записи (test_auth_401_excluded_and_fallback_records_reason);
  - отсутствующая tool-capability исключает модель
    (test_missing_tool_capability_excluded);
  - shadow mode не меняет поведение (порядок прежний, mode=shadow)
    (test_shadow_mode_does_not_change_behavior);
  - canary: перестановка только в канареечной доле, валидация 0..20,
    регрессия ok-rate → auto-rollback, здоровая canary не откатывается
    (test_canary_reorders_for_bucket, test_canary_percent_validation,
    test_canary_rollback_on_regression, test_no_rollback_without_regression);
  - контекст/бюджет — hard-фильтры (test_context_and_budget_filters);
  - классы задач детерминированы (test_task_class_mapping);
  - решение переживает roundtrip, текст задачи и секреты не хранятся
    (test_decision_roundtrip_and_no_task_text).
- .venv/bin/pytest tests/test_model_router.py tests/test_llm.py -q →
  **23 passed** (0.14s) — смежные подсистемы не сломаны.

## Frontend

- cd web && npx tsc -b → чисто (0 ошибок).
- npx vitest run src/components/RoutingExplain.test.tsx → **3 passed**:
  выбор+reason+скрытие отсеянных, 404 → блок не рисуется, ошибка →
  понятное состояние.
- npx vitest run src/components/TaskDetailPanel.test.tsx → **98 passed**
  (было 97 passed + 1 fail из-за отсутствия getTaskRouting в моке —
  добавлен, теперь 98).
- npx eslint на RoutingExplain.tsx, RoutingExplain.test.tsx,
  TaskDetailPanel.tsx, api.ts → чисто.

## Сквозной сценарий

Полный E2E на живом сервере не прогонялся (рестарт сервера задачей
запрещён). Сквозной путь прикрыт на уровне модуля: тест 401 прогоняет
живой chat_with_fallback с двумя зарегистрированными провайдерами
(fallback → shadow-запись → RouteDecision), canary-тесты — живой порядок
кандидатов и rollback. На работающем сервисе (после пересборки фронта)
блок «Почему выбрана модель» появится на вкладке «Журнал» открытой задачи.

## Риски и ограничения

- API-эндпоинты (capabilities/simulate/decisions/config/canary) прикрыты
  юнит-тестами модуля routing, отдельных TestClient-тестов ручек нет —
  следующий шаг после апрува.
- UI не собирался в dist (vite build — пересборка под service.lock вне
  рамок задачи); корректность подтверждена tsc/vitest/eslint.
- canary_percent ограничен 20% осознанно (расширение доли — решение
  владельца, save_config отклоняет большее).
- Оценка контекста — эвристика ~3 символа/токен, не токенизатор;
  паспорта без распознанного лимита контекста фильтр не применяют.
