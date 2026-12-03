# PLAN: Ревизор ненужной работы (промпт 29/30, T1515)

Задача: 2026-11-30-T1515 (волна P1 — Обучение и повторное использование).
Первоисточник: `state/inbox/2026/11/30/t1491-prompts/29_work_waste_auditor.md`.

## Зачем

Находить дубли задач, устаревшие процессы, бесполезные повторные проверки и
лишние шаги, предлагая безопасную оптимизацию **без автоматического удаления
данных**: каждый кандидат — WasteFinding со статусом proposed, решение
всегда за владельцем.

## Разведка (шаг A — факты)

- Реестр задач: `store.list_tasks()` (server/store.py:564) — статусы,
  attempts, agent_fail_at, updated, tags, skill, runner.
- Реестр скиллов: `store.list_skills()` (server/store.py:2676) — name,
  title, tags, run_mode, schedule_text, runs, enabled.
- Плановые скиллы: run_mode=schedule + schedule/schedule_next
  (store.due_skills, server/scheduler.py).
- Скрипты: state/skills/<имя>/scripts/ и репозиторный scripts/
- Близкий аналог по форме (предложения+решения): server/improve.py
  (proposals/decisions в jsonl, _add_or_bump с дедупом по key).
- Предыдущей реализации нет: /api/optimization/* отсутствует, WasteFinding
  не моделировался. Новый модуль; хранилище решений повторяет приёмы improve.py.

## MVP (мини-план, вариант A — выбран)

Детерминированный read-only анализатор поверх существующих индексов store,
без LLM и без фоновых задач: анализ по запросу POST /api/optimization/analyze.

- Вариант A (выбран): эвристические классификаторы (сходство текстов,
  возраст, счётчик попыток, ссылочный анализ имён скриптов) + хранилище
  findings/decisions в state/optimization/. Цена: минимальный дифф, нет
  внешних вызовов. Риск: ложные срабатывания — гасится механизмом
  исключений (dismiss + revisit_if) и полем risk.
- Вариант B (отклонён): LLM-обоснования через bridge/llm —
  недетерминированность и стоимость; экономию без метрик выдумывать нельзя.
- Вариант C (отклонён): автоисполнение merge/archive — запрещено промптом
  ("без автоматического удаления данных"); только preview (dry run).

## Классификаторы waste (kinds)

| kind | сигнал | proposed_action |
|---|---|---|
| duplicate-task | похожие открытые задачи (нормализованный заголовок + слова текста, Jaccard >= 0.6) | review (merge только в preview) |
| stale-task | открытая задача без updated дольше 30 дней | archive |
| redundant-skill | скиллы с совпадающим тегом и похожим title; либо два scheduled-скилла с одинаковым расписанием | merge |
| repeated-failing-check | attempts >= 5 или agent_fail_at при status не waits_owner | review |
| unused-script | файл state/skills/*/scripts/ или scripts/, имя не встречается в задачах, скиллах, docs, tests, server, web | disable/review (активный запуск — keep + предупреждение) |
| excess-tool-calls, oversized-context | вне MVP — требуют данных прогона (execution telemetry); зафиксировано в STATUS как ограничение | — |

Оценки "экономии" — только expected_gain_basis (основание: возраст, число
попыток, число дублей), без выдуманных цифр.

## Схема данных

state/optimization/findings.json — список WasteFinding:

WasteFinding{schema_version, id("wf-..."), key(дедуп), kind, object_refs[],
evidence[], similar_refs[], usage{}, last_execution, dependencies[],
risk(low|medium|high), proposed_action(keep|merge|archive|disable|review),
status(proposed|dismissed|approved), reason, expected_gain_basis,
revisit_if(iso|null), created_at, updated_at, actor}

state/optimization/decisions.jsonl — история OptimizationDecision:

OptimizationDecision{finding_id, actor, reason, approved_action, at, decision}

Дедуп анализа — по key (kind + отсортированные refs), как _add_or_bump в
improve.py. Подавление исключений: status=dismissed и now < revisit_if —
findings не пересоздаётся; после revisit_if — снова предлагается.

## API (main.py)

- GET /api/optimization/findings?kind=&status= — список
- POST /api/optimization/analyze — read-only прогон, upsert по key,
  возвращает сводку {findings, suppressed, by_kind}
- POST /api/optimization/findings/{id}/decision — {decision:
  keep|merge_later|dismiss, reason?, revisit_if?} — статус + запись в историю
- POST /api/optimization/findings/{id}/preview — dry run: affected
  resources + план отката; файлы НЕ меняет

Валидация входов, 404/400 с кодом ошибки, идемпотентность analyze
(повторный вызов не создаёт дублей), лимиты на объём выдачи.

## UI (шаг F)

Страница "Оптимизация" (web/src/components/OptimizationPanel.tsx):
карточки с доказательствами, сортировка по риску и основе экономии; кнопки
"Сохранить", "Объединить позже", "Отклонить" (+ revisit_if); история решений
по раскрытию; empty/loading/error states; переход к задаче по object_refs.
Вход: сайдбар, командная палитра.

## Тесты (обязательные сценарии промпта, раздел 7)

tests/test_optimization.py:
1. Два похожих Task с разными владельцами не объединяются автоматически
   (proposed_action=review, auto-merge отсутствует)
2. Исторический скрипт с активным запуском (упомянут в in_progress-задаче)
   не предлагается к удалению — keep + предупреждение
3. Отклонённая рекомендация подавляется до revisit_if и возвращается после
4. Архивирование: preview отдаёт affected + rollback и не меняет файлы
   (восстановимость)
5. Smoke: analyze идемпотентен (без дублей), decision валидируется,
   API 404/400

Плюс негативные кейсы валидации и API через TestClient (изолированный
state через monkeypatch config, как в tests/test_uncertainty.py).

## Feature flag и откат

Модуль автономен: чтение store, запись только в state/optimization/.
Откат — удаление модуля, endpoints и панели; данные изолированы в одном
каталоге и другие подсистемы не влияют. Прочие подсистемы не задеваются
(read-only по задачам/скиллам).

## Ограничения MVP

- excess-tool-calls/oversized-context не реализованы (нет данных прогона
  в стационаре) — follow-up, требует телеметрии execution
- Launchd-плелисты машины владельца вне репо и недоступны изолированным
  тестам — ссылочный анализ ведёт по задачам/скиллам/docs/tests/server/web;
  динамические ссылки помечаются неопределённостью
