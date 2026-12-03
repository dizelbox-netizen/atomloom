# STATUS — Умная экономия моделей (фича 26/30, T1500)

Обновлено: 01.12.2026 (агент claude#1, попытка f83c2eaf5f02; код —
прогон opencode#2 08fe355ecd5c от 30.11, доведены UI и документация).

## Этапы A–G

- [x] A — разведка: model_router.py (classify/_candidate_score/rank/shadow),
      model_registry.py (паспорта: data_classes, tools, cost_tier, context,
      readiness, verified.observed), llm.py (chat_with_fallback, circuit
      breaker), learning.py (predict_success), main.py (существующие
      ручки llm/registry), web TaskDetailPanel (вкладки), api.ts.
      Факты — PLAN.md.
- [x] B — мини-план: MVP = RouteDecision поверх существующего роутера;
      файлы и схема — PLAN.md; флаги: ASSISTANT_MODEL_ROUTER (боевой),
      canary-конфиг владельца (по умолчанию выключен),
      ASSISTANT_ALLOW_TEST_PROVIDERS (guard fake/test в бою). Откат —
      git checkout + удаление новых файлов (не коммитилось).
- [x] C — контракты и тесты: RouteDecision schema_version=1,
      policy_version=routing-policy-1; тесты test_routing.py (12),
      включая негативные.
- [x] D — backend: server/routing.py (task_class, hard_filters, decide,
      persist, canary-конфиг, maybe_rollback); llm.py — canary-перестановка,
      guard fake/test, причины fallback; model_router.py — mode/fallbacks
      в shadow_record; main.py — 5 эндпоинтов (canary-конфиг —
      require_owner_decision).
- [x] E — сквозная интеграция: решение пишется при каждом живом вызове
      модели (best-effort), читается через GET /api/routing/decisions;
      canary-статистика считается из тех же shadow-записей, что и боевые
      наблюдения; rollback фиксируется в конфиге.
- [x] F — интерфейс: RoutingExplain.tsx на вкладке «Журнал» — selected,
      reason, режим, отсеянные кандидаты с причинами; loading/empty/error;
      api.ts — типы + getTaskRouting. tsc -b чистый; eslint чистый.
- [x] G — проверки: pytest tests/test_routing.py (12 passed),
      tests/test_model_router.py + tests/test_llm.py (23 passed),
      vitest RoutingExplain (3) + TaskDetailPanel (98) — см. TEST_REPORT.md.

## Версии контрактов

- RouteDecision: schema_version=1, policy_version=routing-policy-1.
- Canari-конфиг: schema_version=1 (DEFAULT_CONFIG в server/routing.py).
- Хранилище: state/meta/routing-decisions/ (последнее решение по задаче),
  state/meta/routing-config.json. Обратно совместимы (merge с дефолтами).

## Изменённые файлы

- server/routing.py — НОВЫЙ (модуль маршрутизации фичи 26)
- server/model_router.py — +mode/+fallbacks в shadow_record
- server/llm.py — canary-перестановка, guard fake/test, fallback-журнал
- server/main.py — +5 эндпоинтов (capabilities, simulate, decisions,
  config, config/canary)
- tests/test_routing.py — НОВЫЙ (12 тестов)
- web/src/api.ts — типы RoutingCandidate/TaskRoutingDecision + getTaskRouting
- web/src/components/RoutingExplain.tsx — НОВЫЙ
- web/src/components/RoutingExplain.test.tsx — НОВЫЙ (3 теста)
- web/src/components/TaskDetailPanel.tsx — блок «Почему выбрана модель»
  на вкладке «Журнал»
- web/src/components/TaskDetailPanel.test.tsx — мок getTaskRouting

## Блокеры

Нет. Ограничения — в TEST_REPORT.md («Риски и ограничения»).

## Один следующий конкретный шаг

После апрува владельца — коммит ветки и TestClient-тесты API-эндпоинтов
(сейчас модуль routing прикрыт юнит-тестами, эндпоинты — нет).
