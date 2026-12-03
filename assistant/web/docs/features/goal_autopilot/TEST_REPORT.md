# TEST_REPORT — Фича 01/30 «Автопилот целей (Goal Autopilot)»

Задача: T1501. Дата: 2026-12-01 (МСК).

## Команды и результаты

| Проверка | Команда | Результат |
|---|---|---|
| Целевые тесты цели | `.venv/bin/python -m pytest tests/test_goals.py -q` | **9 passed** (0.63 s) |
| Типизация фронта | `cd web && npx tsc --noEmit` | **exit 0**, ошибок нет |
| Полный регресс бэкенда | `.venv/bin/python -m pytest tests/ -q --timeout=600` | см. ниже |

## Полный регресс

Результат — в конце файла (добавляется по факту завершения прогона).

## Покрытие обязательных сценариев промпта (раздел 7)

1. Цель достигается по внешне проверенной метрике → achieved + evidence_refs — `test_goal_achieved_with_evidence` (+ increase-вариант).
2. Этап выполнен, метрика не улучшилась → цель не закрывается, итерация продолжается — `test_stage_done_but_metric_not_improved`.
3. Три неудачи при max_iterations=3 → needs_owner, без бесконечного цикла (повторная evaluate отклоняется) — `test_three_failures_needs_owner_no_infinite_loop`.
4. Рестарт: состояние читается с диска, повторный старт невозможен, дублей задач нет — `test_restart_survives`.
5. Старое Task API работает без изменений (create/read/update/list) — `test_old_task_api_unchanged`.
6. Незаявленное внешнее действие блокируется (action_not_allowed, состояние цели не меняется) — `test_unregistered_action_blocked`.
7. Валидация и жизненный цикл (bad_target, пустой title, пауза/продолжить/отмена, идемпотентная отмена) — `test_validation_and_lifecycle`.
8. Сквозной сценарий через API на изолированном state (create → start → 2 неудачи → needs_owner → timeline → список; негативы: недостижимый target 400, неизвестная цель 404) — `test_e2e_via_api`.

## Ограничения

- Рестарт живого сервера не выполнялся (ограничение задачи): проверки через TestClient с изолированным state (tmp_path); «рестарт» проверен как перечитывание состояния с диска новым вызовом.
- Метрики evaluate в тестах — фиксированные значения с evidence_refs-ссылками; реальное измерение (графана/дашборд) — за рамками MVP.
