# TEST_REPORT — Фича 23/30: Живая карта проектов (T1519)

Дата: 2026-11-30. Исполнитель: opencode#2 (run 9cfd987a0376).
Ревизия 30.11 23:15 МСК (claude#1, rework F001–F003 из ревью T1603): добавлен тест дедупа производных рёбер, docstring neighbors согласован с фактическим поведением, отчёт дополнен полной разбивкой рёбер.

## Команды и результаты

| Проверка | Команда | Результат |
|---|---|---|
| Unit + API-тесты фичи | `.venv/bin/pytest tests/test_graph_map.py -q` | **18 passed** (17 + test_duplicate_frontmatter_value_one_edge, rework F002) |
| Полный регресс | `.venv/bin/pytest -q` | **1677 passed** (3:45) |
| Типизация фронта | `npx tsc --noEmit` (web/) | **exit 0** |
| Сборка фронта | `npx vite build` (под service.lock) | **ok** (14.7 с) |
| Smoke на живом state (read-only) | python3-скрипт | 703 производных ребра; impact сервиса oms → 18 узлов |

## Покрытие обязательных кейсов промпта

- Нет прав на закрытый документ → даже название/id не появляются:
  test_personal_knowledge_hidden_from_agent, test_acl_entry_hidden_from_actor_not_in_list.
- Один источник дважды → одно ребро: test_propose_dedup_same_fact_one_edge,
  test_duplicate_frontmatter_value_one_edge (производные рёбра, rework F002).
- Удалённая сущность не роняет граф: test_deleted_entity_does_not_crash.
- Огромный граф не грузит тысячи узлов: test_impact_limits (max_nodes/depth/truncated).
- Неподтверждённая связь отличается от факта: propose → proposed,
  approve → confirmed (test_propose_then_approve, test_api_propose_approve_flow).
- E2E-сценарий «изменился сервис»: test_api_e2e_service_change_scenario
  (TestClient: задача с тегом сервиса + решение + знание → impact показывает
  задачи, решения и знания; переходы task → neighbors).

## Риски и ограничения

- Живой сервер не перезапускался (запрещено правилами задачи): новые роуты
  заработают после рестарта; до него UI-панель на живой морде получит 404 и
  скроется (состояние error обработано). Проверено через TestClient и прямые
  вызовы модуля на живом state/.
- Контактные сущности (state/contacts/) в извлечение не включены — каталог
  пуст; добавление — механическое расширение _derive_edges.
- Связи из текстов задач (упоминания сервисов в теле) не извлекаются —
  только структурные поля и теги, равные известному сервису (status=inferred,
  confidence 0.5); LLM-связи — только вручную через propose с подтверждением.
