# STATUS — Внешние AI-команды (промпт 25/30, T1522)

Ветка: локальные правки в рабочем каталоге (коммит/пуш — только по апруву
владельца, assistant-013). Дата: 2026-11-30/12-01.

## Режим реализации
Вариант 1 (решение владельца 30.11 20:18 МСК): локальный MVP с
mock-провайдером — реестр, контракт делегирования, API и UI; всё локально,
без единого запроса наружу, флаг EXTERNAL_AGENTS_ENABLED по умолчанию
выключен. Спецификация A2A не читалась (внешняя сеть запрещена).

## Чек-лист этапов A–G
- [x] A. Разведка: паттерны commitments.py/decisions.py (frontmatter-
      хранилище, require_owner_decision, флаги в config.py, страница в
      web/src + CommandPalette). Вывод: существующей реализации внешних
      агентов нет (grep по server/), строим новый модуль по конвенциям.
- [x] B. Мини-план: PLAN.md (угроза-модель, микро-штурм A/B/C, MVP,
      схема, флаг, откат).
- [x] C. Контракты и тесты: RemoteAgent/Delegation (schema_version=1,
      contract_version=1), минимальный валидатор output_schema, 13 тестов
      (5 обязательных сценариев + негативы).
- [x] D. Backend: server/external_agents.py + 9 эндпоинтов в main.py.
- [x] E. Сквозная интеграция: HTTP e2e через TestClient — регистрация
      агента владельцем, апрув, делегация, исполнение mock-провайдером,
      артефакты и provider_identity; повторное исполнение идемпотентно;
      перезапуск — состояние в файлах state/external-agents/.
- [x] F. Интерфейс: страница «Внешние исполнители» (реестр + делегации +
      честный disabled-баннер при выключенном флаге, loading/empty/error),
      открытие из палитры команд. Сборка web/ под state/runtime/service.lock.
- [x] G. Проверки: см. TEST_REPORT.md (pytest/vitest/tsc).

## Изменённые файлы
- server/external_agents.py (новый, 652 строки): реестр, делегации,
  ACL-классификация, идемпотентность, mock-провайдер, валидация результата,
  защита от расширения прав через ответ.
- server/config.py: флаг EXTERNAL_AGENTS_ENABLED (по умолчанию выключен).
- server/main.py: GET/POST /api/external-agents, PATCH
  /api/external-agents/{id}, GET /api/external-agents/status, GET/POST
  /api/delegations, GET /api/delegations/{id}, POST
  /api/delegations/{id}/cancel, POST /api/delegations/{id}/execute.
- tests/test_external_agents.py (новый, 13 тестов).
- web/src/api.ts: RemoteAgent/Delegation/ExternalAgentsStatus + 7 функций.
- web/src/components/ExternalAgentsPage.tsx (новый).
- web/src/App.tsx (+страница «external»), web/src/components/CommandPalette.tsx
  (+команда «Внешние исполнители»).
- docs/features/external_ai_teams/{PLAN,STATUS,TEST_REPORT}.md.

## Контракты (v1, contract_version=1)
- RemoteAgent: {agent_id, schema_version, contract_version, name, provider
  ∈ {mock, http}, endpoint, capabilities, supported_contract_version=1,
  allowed_scopes, trust_policy.data_classification, auth_ref (имя env-
  переменной, без секретов), approved, enabled, health, history}.
  Хранение — state/external-agents/agents/<agent_id>.md.
- Delegation: {delegation_id, agent_id, idempotency_key, task_ref,
  objective, context_refs[{ref, classification}], output_schema,
  time_budget_s, allowed_tools, trace_id, mock_scenario, status ∈
  {pending, running, completed, failed, blocked, cancelled}, result,
  error, history}. Хранение — state/external-agents/delegations/.
- Ошибки API: 400 (валидация), 403 (агент не одобрен/выключен,
  классификация не допущена, решение владельца), 404 (не найдено/флаг
  выключен), исполнение не из pending — 400.
- Повторный POST /api/delegations с тем же (agent_id, idempotency_key)
  → 200 {repeated: true} без дубля.
- Гарантии безопасности MVP: исполняется только provider=mock (http →
  blocked «реальные внешние вызовы отключены в MVP»); привилегии из
  результата (requested_privileges/capabilities, granted_scopes,
  new_permissions) игнорируются с событием escalation_ignored;
  suggested_actions сохраняются, но не исполняются (actions_executed=false).

## Блокеры
Нет. Python-правки требуют рестарта сервера для входа в живой сервис —
выполняется штатно владельцем (рестарт агентом запрещён правилами).

## Один следующий шаг
Рестарт сервера владельцем (! bash scripts/fix-net.sh), включение флага
(если нужно посмотреть UI: ASSISTANT_EXTERNAL_AGENTS_ENABLED=1) и проверка
страницы «Внешние исполнители»; далее — решение владельца о чтении
спецификации A2A и реальном outbound-клиенте (отдельная задача).
