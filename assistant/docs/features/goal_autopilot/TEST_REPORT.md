# TEST_REPORT.md — Автопилот целей (Goal Autopilot)

Задача 2026-11-30-T1501 (промпт 01/30, волна P2). Все команды выполнены фактически.

## Юнит/интеграционные тесты (backend)

**Команда:** `.venv/bin/pytest tests/test_goals.py -q`

**Результат:** `12 passed, 1 warning in 0.68s`

Покрытие обязательных сценариев промпта (раздел 7):

| Сценарий из промпта | Тест | Статус |
|---|---|---|
| Цель достигается по внешне проверенной метрике — achieved + evidence | `test_goal_achieved_with_evidence` | passed |
| Этап выполнен, но метрика не улучшилась — цель не закрывается | `test_metric_not_improved_goal_not_closed` | passed |
| Три неудачи при max_iterations=3 — needs_owner, без бесконечного цикла | `test_three_failures_needs_owner_no_infinite_loop` | passed |
| Рестарт сервера между этапами — без потери состояния и дубликатов | `test_restart_preserves_state_no_duplicates` | passed |
| Старое Task API работает без изменений | `test_old_task_api_unaffected` | passed |
| Незаявленное действие блокируется | `test_unlisted_action_blocked` | passed |
| Дополнительно: валидация критерия (9 негативных случаев) | `test_validation_rejects_bad_payloads` | passed |
| Дополнительно: пауза/продолжение/отмена, идемпотентность отмены | `test_pause_resume_cancel_and_guards`, `test_cancel_active_goal_keeps_tasks` | passed |
| Дополнительно: API-контракты (evidence_required, bad_number, повторный старт 409) | `test_api_requires_evidence_and_actor` | passed |
| Дополнительно: 404 неизвестной цели | `test_goal_not_found_404` (в `test_api_*`) | passed |
| Дополнительно: закрытие цели как недостигнутой (решение владельца после needs_owner) | `test_close_not_achieved_owner_decision` | passed |

## Полный регресс

**Команда:** `.venv/bin/pytest tests/ -q`

**Результат (перепроверено после ревью, находка F008):** `1865 passed,
4 warnings in 124.66s (0:02:04)` — старое API не сломано. Первоначальная
цифра «1864 passed, 2425.61s (0:40:25)» из артефакта не воспроизводилась
(лог `t1501-pytest-full.log` оборван без итоговой строки), поэтому заменена
результатом контрольного прогона: лог
`state/runtime/2026-11-30-T1501-pytest-full-v2.log`; независимый прогон
ревьюера (T2029) — также **1865 passed** (30:01).

## Фронтенд

**tsc:** `cd web && npx tsc --noEmit` → без ошибок (exit 0).

**vitest:** `cd web && npx vitest run src/components/GoalsPanel.test.tsx` →
`4 passed` (loading/empty/error состояния, «не подтверждено» вместо фиктивных
процентов, пауза через API). Смежный `DiagnosticsPanel.test.tsx` → `4 passed`
(в файле 4 теста; в ранней версии отчёта ошибочно стояло «8 passed» — сумма
двух файлов, исправлено по находке ревью F006).

## E2E-смоук (живой сервер, изолированный state, порт 8703)

**Команда:** `bash state/runtime/2026-11-30-T1501-e2e-smoke.sh` (uvicorn-подпроцесс
с `ASSISTANT_STATE_DIR` во временном каталоге, фоновые спавнеры выключены,
паттерн `tests/test_e2e_functional.py`).

**Результат — SMOKE OK**, сквозной сценарий из раздела 1 промпта («уменьшить
p95 latency oms-сервиса на 25% в тестовой среде»):

1. health ok
2. POST /api/goals: baseline 400 → target 300 ms, goal_id `g-…`, schema_version=1
3. негатив: target ≥ baseline при decrease → HTTP 400
4. старт цели → обычная Task-итерация в TaskStore (`source: goal`, тег goal-autopilot), run.stage=executing
5. повторный старт → HTTP 409 (дубля прогона нет)
6. неудачная оценка (400→420) → цель НЕ закрыта, stage=planned, iteration=2, progress=0.0
7. next-iteration → вторая задача, ID уникальны
8. оценка observed=280 с 2 внешними доказательствами → status=achieved, progress=1.0
9. timeline: created → started → evaluation_failed → iteration_started → achieved
10. негатив: оценка без доказательств → HTTP 400 evidence_required
11. неизвестная цель → HTTP 404
12. старое Task API живо: обычная задача и итерация цели видны в /api/tasks
13. рестарт-безопасность: документ цели в изолированном state, status=achieved, schema_version=1

## Ограничения

- Оценка метрики (evaluate) — явный привилегированный вызов; автозапуск по
  событию закрытия задачи-итерации не делался (следующий шаг — см. STATUS.md).
- Прод-сервер 8700 не рестартовал (запрет задачи): панель «Цели» появится в
  живой морде после штатного рестарта.
- Коммит/пуш/MR не выполнялись — только по апруву владельца (assistant-013).
