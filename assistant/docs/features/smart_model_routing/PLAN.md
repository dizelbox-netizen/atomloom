# PLAN — Умная экономия моделей (фича 26/30, T1500)

Волна P2 «Интеллектуальная автономность» (письмо владельца 30.11, T1491).
Обновлено: 30.11.2026, задача 2026-11-30-T1500.

## Цель

Выбирать модель и harness по требуемому качеству, реальным возможностям,
стоимости, задержке, доступности и политике передачи данных — с проверяемым
объяснением каждого выбора и без изменения боевого пути по умолчанию.

## Разведка (шаг A): что уже есть и переиспользуется

- server/model_router.py (T517, T704, assistant-008): классификация задач
  (classify: категория, sensitive, needs_tools, multi_step), скоринг
  кандидатов (_candidate_score), ранжирование (rank), shadow-режим
  (shadow_enabled, shadow_record, _shadow_path), боевой флаг enabled()
  (ASSISTANT_MODEL_ROUTER).
- server/model_registry.py: паспорта пар provider/model — cost_tier,
  tools, speed_tier, data_classes, context, проверенные наблюдения
  (verified.observed), readiness.
- server/llm.py: chat_with_fallback (порядок ролей, circuit breaker),
  register_provider, LLMResponse.
- server/learning.py: predict_success — проверенная успешность
  провайдера на классе задач.
- API/настройки: /api/llm/registry, settings providers, роли exec/adviser.

Вывод: второй источник истины не нужен — новый модуль расширяет эти три.

## MVP (шаг B)

1. Контракт RouteDecision (server/routing.py, НОВЫЙ): task_class
   (code/research/simple_extract/external_action/review/multimodal/
   reasoning/general), hard-фильтры ДО ранжирования, кандидаты со score и
   reason, selected, итоговый набор фильтров (filters), mode (off/shadow/canary/router), schema_version=1,
   policy_version=routing-policy-1. Хранение последнего решения по задаче:
   state/meta/routing-decisions/<task_id>.json (текст задачи и секреты
   не хранятся).
2. Hard-фильтры (порядок контракта): политика данных (sensitive →
   только local), capabilities (needs_tools → tools), health (UNAVAILABLE
   отсекается, DEGRADED — с флагом), достаточность контекста (эвристика
   ~3 символа/токен против лимита паспорта), бюджет (явный max_cost_tier
   задачи; без лимита стоимость — мягкий фактор ранжирования).
3. Ranking: скоринг model_router + бонус learning.predict_success;
   при нехватке данных — консервативный скор без выдуманных баллов.
4. Fallback с причинами (server/llm.py): каждый переход к следующему
   кандидату пишется в shadow-запись (provider + ошибка, без секретов);
   молчаливый fallback на fake/test/mock провайдера в бою запрещён
   (ASSISTANT_ALLOW_TEST_PROVIDERS=1 — явное включение, в тестах не
   применяется).
5. Canary (server/routing.py + server/llm.py): детерминированный бакет
   crc32(task_id) % 100 меньше canary_percent (максимум 20%), перестановка
   порядка кандидатов роутером только для канареечной доли; конфиг
   state/meta/routing-config.json; rollback при регрессии ok-rate canary
   против базы (margin 0.15 при 10+ вызовах) — actor=auto-rollback.
6. API (server/main.py): GET /api/models/capabilities,
   POST /api/routing/simulate (без записи),
   GET /api/routing/decisions/{task_id}, GET /api/routing/config,
   POST /api/routing/config/canary (только владелец —
   require_owner_decision).
7. UI (web/src/components/RoutingExplain.tsx, НОВЫЙ): блок «Почему выбрана
   модель» на вкладке «Журнал» TaskDetailPanel — selected, reason, режим,
   отсеянные кандидаты (раскрытие), loading/empty (404 — блок не
   рисуется)/error состояния.

## Затрагиваемые файлы

- НОВЫЕ: server/routing.py, tests/test_routing.py,
  web/src/components/RoutingExplain.tsx,
  web/src/components/RoutingExplain.test.tsx, эта документация.
- ИЗМЕНЯЕМЫЕ: server/model_router.py (mode+fallbacks в shadow-записи),
  server/llm.py (canary-перестановка, guard, fallback-журнал),
  server/main.py (5 эндпоинтов), web/src/api.ts (типы + getTaskRouting),
  web/src/components/TaskDetailPanel.tsx (блок на вкладке «Журнал»).

## Флаги и откат

- Боевой путь по умолчанию не меняется: mode=shadow (совет без
  исполнения), перестановка только при ASSISTANT_MODEL_ROUTER или
  включённой canary владельцем.
- Откат кода: изменения не коммитились; откат = git checkout затронутых
  файлов + удаление новых. Canary откатывается сама (auto-rollback) и
  выключается владельцем через POST /api/routing/config/canary.
