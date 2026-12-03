# TEST_REPORT — Внешние AI-команды (промпт 25/30, T1522)

Дата: 2026-11-30/12-01. Окружение: macOS, python 3.11 (.venv), node/web —
vitest + tsc + vite. Реальные внешние вызовы не выполнялись (запрещены
постановкой); mock-провайдер — единственный исполнительный.

## Команды и результаты

| Проверка | Команда | Результат |
|---|---|---|
| Тесты фичи (13) | `.venv/bin/python -m pytest tests/test_external_agents.py -q` | **13 passed** |
| Смежные тесты | `.venv/bin/python -m pytest tests/test_commitments.py tests/test_decisions.py -q` | **24 passed** |
| Полный регресс pytest | `.venv/bin/python -m pytest tests/ -q` | **1862 passed, 4 warnings** (01.12, 54 мин) |
| Фронтенд-тесты | `cd web && npm test` (vitest) | **537 passed (54 файла)** — перепроверено 01.12 |
| Типизация + сборка | `cd web && npm run build` (tsc -b + vite build) | **ok, built in ~21s** |

## Обязательные сценарии промпта (раздел 7) — покрытие
1. **Без разрешения нельзя уйти во внешний endpoint** —
   test_no_permission_no_external_call: агент не одобрен → 403, флаг
   выключен → 404; исполняется только mock (executable_providers=["mock"]).
2. **Невалидный result отвергается** — test_invalid_result_rejected:
   mock-сценарий invalid_result → status=failed, error=schema_violation,
   result.rejected=true, ошибочные поля перечислены.
3. **Повторный submit не создаёт две внешние задачи** —
   test_duplicate_submit_creates_single_delegation: тот же idempotency_key
   → repeated=true, тот же delegation_id, один файл в хранилище.
4. **Потеря связи не уничтожает внутренний Task** —
   test_network_lost_keeps_internal_task: mock network_lost → делегация
   blocked, файл внутренней задачи не изменён.
5. **Внешний агент не расширяет права через ответ** —
   test_escalation_ignored_rights_not_extended: поля привилегий из
   результата игнорируются (событие escalation_ignored), capabilities
   реестра не изменились, suggested_actions сохранены но не исполнены
   (actions_executed=false).

## Дополнительные проверки
- Сквозной сценарий через HTTP (TestClient): регистрация → апрув →
  делегация → исполнение → артефакты + provider_identity (e2e_ok).
- Перезапуск: состояние читается из файлов state/external-agents/
  (test_state_survives_restart).
- http-провайдер: исполнение → blocked «реальные внешние вызовы
  отключены в MVP» (test_http_provider_execution_blocked).
- Регистрация агента от имени агента → 403 (require_owner_decision).
- Выключение агента блокирует новые делегации (403).
- Отмена: pending → cancelled; исполнение/повторная отмена → 400.
- Негативные валидации: пустой objective, нет context_refs, неизвестная
  классификация, плохой mock_scenario/time_budget_s/output_schema,
  неизвестный provider, секрет в auth_ref — все 400.

## Ограничения
- Реальная доставка внешним агентам НЕ реализована (по решению владельца):
  любой provider=http блокируется исполнением; это честное ограничение MVP,
  не скрытая заглушка — статус и ошибки показываются явно.
- Минимальный валидатор output_schema покрывает type/required/properties
  на один уровень; вложенные схемы (oneOf и т.п.) не поддерживаются.
- E2E в живом UI не прогонялся (python-правки требуют рестарта сервера
  владельцем); проверка UI — витоха tsc/vitest + честный disabled-баннер.
- Статусы failed (schema_violation) и blocked (network_lost) — терминальные:
  `execute_delegation` принимает только `pending` (server/external_agents.py),
  повторное исполнение не предусмотрено, единственный путь — cancel
  (из pending/running/blocked → cancelled). Retry из blocked — кандидат
  на отдельную доработку, существенен для network_lost (модели реальной
  потери связи).
- История рестартов и health-проб нет: mock-провайдер мгновенный, поллинг
  статусов появится вместе с реальным outbound-клиентом.
