# PLAN — Фича 01/30 «Автопилот целей (Goal Autopilot)»

Задача: T1501. Дата: 2026-12-01 (МСК). Волна P2 — Интеллектуальная автономность.

## MVP (минимальный вертикальный сценарий)

Владелец заводит Goal с измеримым критерием (baseline → target), стартует
его; система создаёт обычную Task-итерацию через существующий TaskStore,
принимает оценку метрики с доказательствами, детерминированно решает:
достигнуто / нужна ещё итерация / исчерпан лимит → needs_owner. Без LLM
в цикле: решения принимает серверный код, LLM подключается на этапах
обычных задач.

## Разведка (факты)

- `server/store.py` — TaskStore: `create_task`, `update_task`, `read_task`,
  `_WRITE_LOCK`, rev-конкуренция. Источник истины — state/tasks/*.md.
- `server/actions.py` + `server/actions_api.py` (T1499) — образец модуля:
  typed-ошибки с кодами, append-only JSONL/JSON в `config.META`, ACL через
  `policy.context_for` + `security.require_owner_decision`, аудит
  `audit.record`.
- `server/main.py` — подключение роутеров (include_router).
- `server/success_metrics.py` — количественные цели по КАТЕГОРИЯМ задач,
  к сущности Goal отношения не имеет; не дублируем.
- Тесты: `tests/conftest.py` изолирует TASKS/META/LEASES в tmp_path.

## Схема данных

`state/meta/goals/<goal_id>.json`, schema_version 1:

- GoalDefinition: goal_id, revision, title, success_metric {criterion_id,
  direction (decrease|increase), unit}, baseline, target, deadline, owner,
  risk_class, scope, resource_budget, max_iterations, allowed_actions,
  status (draft/active/paused/achieved/not_achieved/cancelled), created_at,
  updated_at, actor, timeline[], evaluations[].
- GoalRun (встроен в Goal): run_id, stage (planned/executing/verifying/
  needs_owner/achieved/not_achieved), iteration, task_ids[], evidence_refs,
  last_evaluation, next_action, started_at.
- GoalEvaluation: criterion_id, observed_value, evidence_refs, passed,
  checked_at, note.

Ссылка на Task — по task_id (не копируем Task). История — timeline
(append-only внутри документа).

## API

- POST /api/goals — создать (валидация: target достижим относительно
  baseline, max_iterations 1..20)
- GET /api/goals, GET /api/goals/{id}, GET /api/goals/{id}/timeline
- POST /api/goals/{id}/start|pause|resume|cancel — идемпотентность:
  повтор в неверном статусе → 409 с кодом
- POST /api/goals/{id}/evaluate — привилегированный серверный вызов
  (владелец или агент с живой арендой)

ACL: мутации — владелец либо агент с живой арендой (Policy Engine);
evaluate — то же; чтение — локальные.

## Управляющий цикл (детерминированный)

1. start: draft → active, run(planned, iteration=0) → создаётся обычная
   Task итерации (allowed_actions должен содержать task.create), run →
   executing, task_id в run.
2. evaluate(observed_value, evidence_refs): stage → verifying; passed →
   achieved (goal closed). Не passed → iteration+1; iteration >=
   max_iterations → needs_owner с вопросом владельцу; иначе run →
   planned и создаётся следующая Task-итерация.
3. pause: активный run приостанавливается (новая Task не создаётся);
   resume: продолжение — создаётся следующая итерация; cancel: goal
   отменяется, состояние созданных задач не переписывается без проверки.
4. Незаявленное действие (не из allowed_actions) — GoalError
   action_not_allowed, состояние не меняется.

## Файлы

- server/goals.py (новый), server/goals_api.py (новый)
- server/main.py (2 строки: импорт + include_router)
- web/src/components/GoalsPanel.tsx (новый) + web/src/api.ts + DiagnosticsPanel
- tests/test_goals.py (новый)
- docs/features/goal_autopilot/PLAN.md, STATUS.md, TEST_REPORT.md

## Флаг и откат

Фичефлаг не требуется: новая сущность не меняет существующих ручек и
очереди (задачи Goal создаёт обычные). Откат — не подключать роутер в
main.py (правка обратима, данные изолированы в state/meta/goals/).

## Тесты (раздел 7 промпта)

1. Цель достигнута по внешне проверенной метрике → achieved + evidence.
2. Этап выполнен, метрика не улучшилась → не закрывается, итерация.
3. Три неудачи при max_iterations=3 → needs_owner, без бесконечного цикла.
4. «Рестарт» (перечитывание с диска) — без потери состояния и дублей.
5. Старое Task API работает без изменений (регрессия).
6. Незаявленное внешнее действие блокируется (action_not_allowed).
Плюс сквозной сценарий через TestClient на изолированном state.
