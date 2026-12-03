# PLAN — Фича 27/30 «Автоматический воспроизводитель ошибок» (T1517)

## MVP

Детерминированный (без LLM) конвейер: BugCase (описание бага + артефакт-тест)
→ ReproductionPlan (worktree на base_ref + опциональный патч фикса) →
прогон теста до фикса (ожидаем падение, фиксируем сигнатуру) → прогон после
фикса (base_ref + fix-патч, ожидаем проход) → регрессионный прогон
(заданная выборка) → FixVerification.verified только при подтверждённом
падении до фикса и проходе после.

Рабочий пользовательский сценарий (раздел 1 промпта): приходит инцидент —
агент создаёт BugCase с тестом-артефактом; воспроизводитель поднимает
изолированный git-worktree на базовом коммите, копирует тест, запускает
pytest, фиксирует failure signature; после исправления (патч) тот же тест —
проходит, регрессии — зелёные.

## Варианты (микро-штурм)

1. LLM-генерация теста из логов — отклонено: недетерминизм, риск фиктивных
   тестов; MVP должен быть проверяемым.
2. Прогон в общем рабочем каталоге — отклонено: ломает чужие незакоммиченные
   правки (в дереве сейчас правки соседних задач).
3. ВЫБРАНО: артефакт-тест + git-worktree на base_ref, фикс — unified-diff
   патчем (`git apply`). Изоляция полная, чей-джоб не трогаем.

## Затрагиваемые файлы

- server/bug_reproducer.py (новый) — движок: хранилище событий, worktree-прогоны, сигнатуры, верификация фикса.
- server/bug_reproducer_api.py (новый) — роутер /api/bugs/*.
- server/main.py — импорт + include_router (2 строки).
- server/config.py — флаг ASSISTANT_BUG_REPRODUCER_ENABLED.
- web/src/api.ts, web/src/components/BugReproPanel.tsx (новый),
  web/src/components/DiagnosticsPanel.tsx — панель в Диагностике.
- tests/test_bug_reproducer.py (новый).

## Схема данных

- BugCase {case_id, schema_version, task_id, title, observed_behavior,
  expected_behavior, repro_environment (isolated|local; prod запрещён),
  affected_version, code_refs, safety_constraints, test_file (артефакт),
  regression_glob, base_ref (sha), created_at, actor, status}.
- ReproRun {run_id, case_id, phase: repro|verify|regression, ref,
  worktree, status: reproduced|passed|failed|error|timeout, signature,
  attempt, actor, at}.
- FixVerification {case_id, before_run, after_run, regression_checks,
  verified, reason}.

Хранилище — append-only JSONL `state/meta/bug-reproducer.jsonl` (образец:
гранты policy.py, планы test_factory/actions.py); состояние — свёртка
событий по case_id. Артефакт-тест — `state/meta/bug-reproducer/<case_id>/`.

## Маршруты

- POST /api/bugs {task_id, title, observed_behavior, expected_behavior,
  test, regression_glob?, environment?, affected_version?, code_refs?}
  → BugCase (тест пишется в артефакты; гигиена: синтаксис/секреты/опасные вызовы).
- POST /api/bugs/reproduce {case_id} → ReproRun в worktree base_ref;
  тест обязан упасть (reproduced), иначе inconclusive.
- GET  /api/bugs/{case_id}/repro → кейс + прогоны + верификация.
- POST /api/bugs/{case_id}/verify-fix {fix_diff} → прогон с патчем + регрессии;
  verified только при reproduced-до + passed-после; повтор с другим diff_ref.
- GET  /api/bug-reproducer → список кейсов.

## Безопасность

- environment=prod*/production → 400 (production на реальном окружении запрещён).
- Прогон: cwd=worktree, ASSISTANT_STATE_DIR=tmp, PYTEST_ADDOPTS=-p no:cacheprovider;
  таймаут 180 с; worktree удаляется после прогона; чей-джоб не изменяется.
- Патч: только пути внутри репозитория, без секретов, лимит размера.
- Права: create/reproduce/verify — владелец или агент с живой арендой
  (_actor, Policy Engine); секреты в логи не пишутся (output_tail режется).

## Тесты

- E2E на искусственном баге: tmp git-репозиторий, баг в модуле, тест падает
  до фикса (reproduced), патч фикса → passed, verified=true.
- Тест проходит до фикса → inconclusive, verify-fix отклоняется.
- environment=production → 400.
- flaky-тест (падает через раз) → verified=false, пометка flaky.
- Чужая рабочая директория не изменяется: маркер-файл в основном дереве
  нетронут после прогонов; worktree удалён.
