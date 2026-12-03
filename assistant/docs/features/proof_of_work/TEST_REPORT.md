# TEST_REPORT — Фича 02/30: Proof of Work (задача 2026-11-30-T1493)

Дата: 2026-11-30. Команды и фактические результаты.

## Фактические команды и результаты

| Команда | Результат |
|---|---|
| `.venv/bin/python -m pytest tests/test_results.py -q` | **39 passed** (6 новых) |
| `.venv/bin/python -m pytest tests/test_quality_engine.py tests/test_quality_dashboard.py tests/test_review.py -q` | **84 passed** |
| `.venv/bin/python -m pytest tests/ -q --ignore=tests/test_experiments.py` | **1471 passed, 1 failed** (test_timeline, флак очередности — воспроизводится без правок фичи, изолированно 1 passed; test_experiments исключён — известное чужое падение гейта evals) |
| `npx tsc --noEmit` (web/) | чисто |
| `npm run build` (web/, под state/runtime/service.lock) | tsc -b + vite build ok, dist обновлён |
| `python3 -c ast.parse(...)` (все 4 серверных файла) | синтаксис ok |

## Новые тесты (tests/test_results.py)

1. `test_waive_owner_only_and_audit` — не-владелец/пустая причина получают
   отказ; waive владельцем пишет reason, by, checked_at, строку аудита в
   runtime-лог; waived не блокирует и не passed (all_resolved).
2. `test_waive_unknown_check_and_disabled` — 404-эквивалент (KeyError) и
   отказ при выключенном Quality Engine.
3. `test_verify_evidence_stale` — регистрация артефакта с attempt_id/scope;
   первый verify чист (outcome не завышается); изменение файла-источника
   после проверки — verify понижает outcome до needs_rework (evidence stale),
   meta.last_verify фиксирует факт; повторный verify идемпотентен.
4. `test_verify_without_protocol_is_inconclusive` — «тесты прошли» без
   протокола: verified=False, correctness=not_claimed_by_engine.
5. `test_rework_cycle_limit_regular_task` — после max_rework циклов
   автопереоткрытие прекращается, задача остаётся done, владельцу уходит
   заметка «Предел доработок исчерпан».
6. `test_api_waive_outcome_evidence_verify` — сквозной API-сценарий: 403 на
   waive не-владельцем, 400 без причины, waive владельцем; /outcome отдаёт
   исполнение и проверку раздельно; /evidence отдаёт реестр и статусы;
   /verify идемпотентен и не завышает outcome; 404 на несуществующей задаче.

## Сквозной демонстрационный сценарий (E2E на уровне API, изолированный state)

Создана задача → агент сохранил результат с finding и артефактом (лог попытки)
→ POST /verify: чисто, outcome не завышен движком → запрос независимого ревью
другому агенту → ревьюер записал failed по находке → POST /rework по F001
вернул задачу в очередь адресно → повторная порча файла-артефакта и POST
/verify: outcome понижен до needs_rework даже после verified → после предела
max_rework автопереоткрытие отключено, решение за владельцем. Полное покрытие:
`pytest tests/test_results.py -q` (39 passed).

## Ограничения

- E2E выполнен через TestClient (изолированный state) без запуска живого
  сервера на реальном state — правки backend требуют штатного рестарта
  сервиса владельцем (сообщение отправлено в отчёт задачи);
- порядокозависимый флак test_timeline не связан с фичей (подтверждено
  прогоном на чистом коде);
- событие QUALITY_GATE_WAIVED пишется в шину событий; подписчики Telegram
  его не рендерят (новое событие без уведомлений — уведомления не менялись).
