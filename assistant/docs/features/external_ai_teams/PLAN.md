# Внешние AI-команды (External AI Teams) — план MVP

Промпт 25/30 (пакет «30 промтов», волна P2 «Инструменты и техническая
мощность»), задача 2026-11-30-T1522.

## Цель
Управляемый адаптер делегирования задачи доверенной внешней агентной системе
по структурированному контракту: реестр внешних агентов с ручным апрувом,
DelegateRequest/DelegateResult, проверка полномочий и схемы результата.
Сценарий: внутренний ассистент передаёт разрешённое исследование внешней
службе, получает статус и артефакты; внешний агент не получает ключи и
доступы платформы.

## Режим реализации (решение владельца, 30.11 20:18 МСК, T1522)
**Вариант 1 — локальный MVP с mock-провайдером**: реестр, контракт
делегирования, API и UI — всё локально, без единого запроса наружу, флаг
по умолчанию выключен. Спецификация A2A не читается (внешняя сеть запрещена);
реальный outbound-клиент — следующий этап после решения владельца.

## Микро-штурм: варианты
| Вариант | Плюсы | Минусы | Решение |
|---|---|---|---|
| A. Полный A2A-клиент с реальной сетью | соответствие протоколу | внешняя сеть без апрува, недоступна из песочницы | отклонён (README: только после разрешения) |
| B. Локальный MVP: реестр + контракт + mock-провайдер, флаг off | весь контракт и права проверяются локально; честный disabled-статус; сценарии (ok/invalid/network_lost/escalation) для тестов | реальная доставка не работает — честно фиксируем | **выбран** |
| C. Только дизайн-док без кода | быстро | промпт запрещает подмену реализацией концепцией | отклонён |

## Угроза-модель (сокращённая, MVP)
- Кто: внешняя агентная служба из реестра. Данные: objective + явно
  перечисленные context_refs с классификацией (public/internal/corporate).
- Недоверенное: любой результат провайдера — валидируется схемой, не
  исполняется как команды, не расширяет права (capabilities только из
  реестра; лишние поля результата игнорируются с событием).
- Привилегии: провайдер mock — нет сети; http-провайдер регистрируется,
  но исполнение блокируется до отдельного решения владельца (флаг + апрув).
- Секреты: в объектах не хранятся; auth_ref — только имя переменной окружения.

## MVP
- **Модель**: RemoteAgent(agent_id, name, provider, endpoint, capabilities,
  supported_contract_version, allowed_scopes, trust_policy.data_classification,
  approved, enabled, health, auth_ref); DelegateRequest/Delegation
  (delegation_id, agent_id, idempotency_key, task_ref, objective,
  context_refs[{ref, classification}], output_schema, time_budget_s,
  allowed_tools, trace_id, status, result, error).
- **Хранилище**: state/external-agents/{agents,delegations}/*.md — frontmatter,
  паттерн commitments.py (state/ — источник истины, атомарная запись,
  история событий, version).
- **Флаг**: EXTERNAL_AGENTS_ENABLED (env ASSISTANT_EXTERNAL_AGENTS_ENABLED),
  по умолчанию **выключен** — API отвечает 404, UI показывает честный
  disabled-статус (откат без удаления данных).
- **Права**: создание/апрув/выключение агента — только решение владельца
  (require_owner_decision, 403 агенту); делегирование и исполнение — при
  флаге on, approved+enabled агенте и провайдере mock.
- **ACL-гейт**: classification каждого context_ref должен входить в
  trust_policy.data_classification агента, иначе делегирование не создаётся.
- **Идемпотентность**: повторный submit с тем же (agent_id, idempotency_key)
  возвращает существующую делегацию (repeated=true), дубль не создаётся.
- **Mock-провайдер**: детерминированный, без сети; сценарии ok /
  invalid_result / network_lost / escalation — для демонстрации и тестов.
  Валидация результата по output_schema (типы/required); при network_lost —
  blocked, внутренняя задача не трогается.
- **API**: GET/POST /api/external-agents, PATCH /api/external-agents/{id},
  GET /api/external-agents/status, GET/POST /api/delegations,
  GET /api/delegations/{id}, POST /api/delegations/{id}/cancel,
  POST /api/delegations/{id}/execute.
- **UI**: страница «Внешние исполнители» (по образцу CommitmentsPage):
  реестр агентов (апрув/выключение), делегации (создание, карточка со scope
  и перечнем переданных данных, отмена), честный недоступный статус при
  выключенном флаге; loading/empty/error.
- **Тесты**: 5 обязательных сценариев промпта (раздел 7) + негативные
  валидации + переживание перезапуска (состояние в файлах).

## Затрагиваемые файлы
- server/external_agents.py (новый), server/config.py (+флаг),
  server/main.py (+эндпоинты), tests/test_external_agents.py (новый),
  web/src/api.ts, web/src/components/ExternalAgentsPage.tsx (новый),
  web/src/App.tsx (+страница), docs/features/external_ai_teams/*.

## Откат
Флаг выключить (env), данные state/external-agents/ не удаляются; правки
изолированы в новом модуле/странице, обратной совместимости ничего не ломают.
