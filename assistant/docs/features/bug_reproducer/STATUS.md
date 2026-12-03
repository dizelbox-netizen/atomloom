# STATUS — Фича 27/30 «Автоматический воспроизводитель ошибок»

Задача: T1517. Прогон: opencode#1, 01.12.2026 (МСК). Стоп-условие T1499
выполнено (done) — первые попытки были возвратами в очередь по стоп-условию.

## Чек-лист этапов A–G

- [x] A — разведка: server/test_factory.py+test_factory_api.py (шаблон фичи
      28, T1518), server/actions_api.py (_actor/Policy), server/security.py
      (require_owner_decision), server/workspace.py (worktree), server/store.py
      (append_log), server/config.py (флаги), tests/conftest.py (изоляция).
- [x] B — мини-план: PLAN.md этого каталога; MVP = детерминированный прогон
      артефакт-теста в git-worktree (base_ref + fix-патч), без LLM.
- [x] C — контракты: BugCase/ReproRun/FixVerification, schema_version=1,
      append-only JSONL state/meta/bug-reproducer.jsonl, BugReproducerError
      с кодами, лимиты (тест 100 КБ, дифф 200 КБ, таймаут 180 с), флаг enabled().
- [x] D — backend: server/bug_reproducer.py (движок: worktree-прогоны,
      сигнатура падения, flaky-повторы, production-защита, гигиена кода).
- [x] E — интеграция: API-роутер в main.py; запись в журнал задачи
      (store.append_log); audit.record на каждое событие; идемпотентность
      verify-fix по diff_ref.
- [x] F — UI: web/src/components/BugReproPanel.tsx в Диагностике
      (api.ts: createBugCase, reproduceBug, verifyBugFix, listBugCases),
      статусы Воспроизведено/Не воспроизведено/Невозможно проверить,
      empty/error состояния, ссылки на логи (output_tail по раскрытию).
- [x] G — проверки: tests/test_bug_reproducer.py (E2E + негативные),
      регрессия смежных наборов, npm build; TEST_REPORT.md.

## Изменённые файлы

- server/bug_reproducer.py (новый)
- server/bug_reproducer_api.py (новый)
- server/main.py (импорт + include_router)
- server/config.py (флаг ASSISTANT_BUG_REPRODUCER_ENABLED)
- web/src/api.ts (типы + 4 функции)
- web/src/components/BugReproPanel.tsx (новый)
- web/src/components/DiagnosticsPanel.tsx (импорт + монтаж)
- tests/test_bug_reproducer.py (новый)
- docs/features/bug_reproducer/PLAN.md, STATUS.md, TEST_REPORT.md

## Проверки (факт, 01.12)

- tests/test_bug_reproducer.py — 13 passed (обязательные тесты раздела 7 промпта покрыты).
- Регрессия: + test_test_factory + test_actions — 43 passed; test_api — 110 passed.
- npm run build (web) — ok; vitest App — 3 passed.
- Ruff не установлен — пропущено (как в scripts/check.sh).

## Один следующий конкретный шаг

Отчёт владельцу в чат задачи и release done; follow-up (не создавать без
апрува): адаптер worktree-прогона для Go/OMS-сценариев и интеграция
воспроизводителя в навык oms-incident-investigation.
