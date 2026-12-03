# TEST_REPORT — Фича 27/30 «Автоматический воспроизводитель ошибок» (T1517)

Прогон: opencode#1, 01.12.2026 (МСК). Все команды выполнены фактически,
вывод ниже — фактические результаты.

## Команды и результаты

| Проверка | Команда | Результат |
|---|---|---|
| Тесты фичи | `.venv/bin/pytest tests/test_bug_reproducer.py -q` | **13 passed** |
| Регрессия смежных | `.venv/bin/pytest tests/test_bug_reproducer.py tests/test_test_factory.py tests/test_actions.py -q` | **43 passed** |
| API-регрессия | `.venv/bin/pytest tests/test_api.py -q` | **110 passed** |
| Сборка фронта | `npm run build --prefix web` | **ok** (23 с, только варнинг о размере чанка — был и до правок) |
| Vitest | `npx vitest run src/App.test.tsx` | **3 passed** |
| Ruff | `ruff check …` | не выполнено: ruff не установлен в системе и `.venv` (скрипт check.sh сам это пропускает) |

## Покрытие обязательных тестов промпта (раздел 7)

- **Тест падает до фикса и проходит после — verified**: `test_reproduce_and_verify_fix` (reproduced → verified=true, сигнатура `test_addition` зафиксирована).
- **Тест сразу проходит до фикса — inconclusive**: `test_passing_before_fix_is_inconclusive` (+ verify-fix отклоняется `repro_unconfirmed`).
- **Попытка запустить production test блокируется**: `test_production_environment_denied` (400 `production_denied` при создании И при подмене окружения в журнале).
- **Flaky failure не объявляется исправленным**: `test_flaky_repro_blocks_verification` (смешанные прогоны до фикса → inconclusive → verify запрещён).
- **Рабочая директория другого агента не изменяется**: `test_owner_workdir_untouched_and_worktree_cleaned` (sentinel-файл нетронут, `git worktree list` — только основной).
- Дополнительно: гигиена теста/патча (секреты, синтаксис, пути вне репозитория), лимиты, идемпотентность verify по diff_ref, флаг disabled, unknown case/task, 403 без атрибуции, сквозной E2E через API (`test_end_to_end_via_api`).

## Сквозной демонстрационный сценарий

Искусственный баг с известным симптомом (`calc.add` возвращает разность):
инцидент → POST /api/bugs (BugCase + тест-артефакт, base_ref=HEAD) →
POST /api/bugs/reproduce → в изолированном git-worktree на base_ref тест
падает: `status=reproduced`, сигнатура с именем теста →
POST /api/bugs/{id}/verify-fix с diff-патчем → тест и регрессии в worktree
с патчем проходят: `verified=true`. Всё покрыто автотестом и повторено
через TestClient (`test_end_to_end_via_api`).

## Ограничения

- Ruff не установлен — статическая проверка линтером не выполнялась (pytest и сборка — да).
- Regression-выборка задаётся glob'ом по файлам внутри worktree; выборка по всему набору тестов репозитория не запускалась (вне MVP).
- Прогон в worktree ассистента требует установленного окружения (.venv) в worktree — для сценариев OMS/Go это отдельная работа (см. «Что делать дальше»).
