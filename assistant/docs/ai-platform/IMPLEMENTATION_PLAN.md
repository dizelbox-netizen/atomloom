# План реализации (проект, эволюция)

Дата: 2026-11-04. Порядок фаз скорректирован по факту аудита: многие вещи уже
есть (см. CURRENT_ARCHITECTURE.md §7 — что именно отсутствует).

## Фаза 1 — Skills: версионирование и статусы (первый инкремент)

- versions/index.json + монотонные v<N> (сейчас — снапшоты по timestamp).
- API: GET versions, publish, rollback; skill_version в задаче при запуске.
- Поле status (draft/published/deprecated/archived) + обратная совместимость.
- UI: вкладка «Версии» в SkillsPanel (список + rollback).
- Тесты: pytest store/main + SkillsPanel vitest.

## Фаза 2 — Составные задачи: зависимости этапов

- stage_name/stage_deps/stage_join в подзадачах; workflow.py: on_step_done
  пересчёт ready; launch по структуре.
- Прямо сейчас работает «все дети done → aggregate»; добавить deps-порядок.

## Фаза 3 — Workflow Engine

- workflow.json в навыке, validate, launch, типы узлов (TOOL_ACTION через
  solve_script, HUMAN_APPROVAL, QUALITY_GATE, CONDITIONAL_BRANCH).
- WORKFLOW_ENABLED флаг; план.py-агрегация остаётся для простых случаев.
- Тесты §39.2-39.3.

## Фаза 4 — Agent Profiles + Harness Gateway

- state/meta/agent-profiles.json: роли (Analyst/Architect/Reviewer/...),
  tool allowlist, предпочтения; выбор исполнителя учитывает профиль.
- server/harness.py: единый контракт (launch/events/result/cancel) поверх
  адаптеров agent-loop + engine + fastpath.

## Фаза 5 — Knowledge Engine

- Фронт-маттер знаний (scope/kind/status/revisit_if), API, гибридный поиск.
- Память отклонённых рекомендаций (kind=rejected) + интеграция в промпты
  аудита. FTS5-индекс знаний.

## Фаза 6 — Quality Engine

- Структурированные success_criteria, проверки (schema/script/reviewer/
  human), quality[] в этапах, evidence, rework-циклы с пределом.

## Фаза 7 — UI

- Монитор workflow (mermaid DAG уже в зависимостях — read-only граф),
  редактор списка этапов + зависимостей, экран этапа, approval-список,
  KnowledgeWindow фильтры + валидация, версии навыков.

## Фаза 8 — Демонстрационные навыки

- OMS Feature Development, OMS Service Audit (с памятью отклонённых), OMS
  Incident Investigation — на workflow.json.

## Фаза 9 — Evaluation & Improvement

- Эталонные задачи (evaluation-набор), сравнение версий навыков, метрики
  (уже есть runs.jsonl + learning) — база для управляемого улучшения.

## Правила (мастер-промпт §41)

Миграции данных не нужны (файлы) — все новые поля optional; feature flags
на каждый крупный механизм; тесты вместе с компонентом; секреты не трогаем;
рестарт сервера после python-правок — отдельно (держатель service.lock).
