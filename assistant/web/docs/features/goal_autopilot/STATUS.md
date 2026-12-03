# STATUS — Фича 01/30 «Автопилот целей (Goal Autopilot)»

Задача: T1501. Обновлено: 2026-12-01 03:50 МСК. Исполнители: opencode#1 (этапы A–F), claude#2 (проверки, G).

## Чек-лист этапов A–G

- [x] A. Разведка: store.py (TaskStore, _WRITE_LOCK), actions_api.py как шаблон модуля, main.py (include_router), policy.context_for, конвенции docs/features/. Факты — в PLAN.md.
- [x] B. docs/features/goal_autopilot/PLAN.md: MVP, схема данных, API, откат, тесты.
- [x] C. server/goals.py: GoalDefinition/GoalRun/GoalEvaluation, schema_version 1, валидация, хранилище state/meta/goals/.
- [x] D. server/goals_api.py: роуты /api/goals (create/list/get/timeline/start/pause/resume/cancel/evaluate/next-iteration) + main.py:848 include_router, ACL через policy.context_for.
- [x] E. Интеграция: цикл создаёт обычные Task через store.create_task (source=goal, теги goal-autopilot), evidence_refs обязательны в evaluate, needs_owner при исчерпании лимита, незаявленное действие — action_not_allowed.
- [x] F. UI: web/src/components/GoalsPanel.tsx (список, создание, пауза/продолжить/отмена, карточка с timeline и оценкой), хелперы web/src/api.ts, монтаж в DiagnosticsPanel.tsx:504. tsc --noEmit — чисто.
- [x] G. Тесты: tests/test_goals.py — 9 passed (см. TEST_REPORT.md); полный pytest-регресс и tsc — пройдены (TEST_REPORT.md).
- [x] Самопроверка: verify-фаза по каждому требованию промпта, критическое ревью цифр, отчёт в чат задачи.

## Найденные файлы (разведка)

server/store.py, server/actions.py/actions_api.py (шаблон T1499), server/policy.py, server/main.py, server/success_metrics.py (не связан с Goal — не дублируем), tests/conftest.py (изоляция state в tmp_path).

## Изменённые файлы

- server/goals.py (новый, ~390 строк)
- server/goals_api.py (новый, ~130 строк)
- server/main.py (импорт + include_router)
- web/src/components/GoalsPanel.tsx (новый, 371 строка)
- web/src/api.ts (типы Goal/GoalRun/GoalTimelineEntry + 7 хелперов)
- web/src/components/DiagnosticsPanel.tsx (монтаж панели)
- tests/test_goals.py (новый, 9 тестов)
- docs/features/goal_autopilot/PLAN.md, STATUS.md, TEST_REPORT.md

## Контракты

- API v1: /api/goals (POST — создать; GET — список), /api/goals/<id> (GET), /api/goals/<id>/timeline (GET), /api/goals/<id>/start|pause|resume|cancel|evaluate|next-iteration (POST). Ошибки: код + человекопонятное сообщение — 400/404/409/403.
- Схема данных: state/meta/goals/<goal_id>.json, schema_version 1; статусы цели draft/active/paused/achieved/not_achieved/cancelled; стадии прогона planned/executing/verifying/needs_owner/achieved/not_achieved.

## Блокеры

Нет. Рестарт живого сервера не выполнялся (ограничение задачи): новые python-модули подхватятся при следующем штатном рестарте (в /api/health уже видно restart_needed=true с файлом goals.py — до рестарта /api/goals на живом сервере недоступен, проверки выполнены на TestClient с изолированным state).

## Один следующий конкретный шаг

После решения владельца о выкатке — штатный рестарт сервиса (scripts/start.sh под service.lock) и smoke живого API: создать тестовую цель в изолированном state.
