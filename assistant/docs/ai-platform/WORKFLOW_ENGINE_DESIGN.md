# Дизайн Workflow Engine (проект)

Дата: 2026-11-04.

## 1. Ключевое решение

Этап workflow = **дочерняя задача** (существующая сущность). Граф = parent +
children + stage_deps. Никаких параллельных реестров: UI, чаты, аренды,
агенты, scoring — всё уже работает для подзадач.

## 2. Модуль server/workflow.py

- validate(nodes, edges) — до запуска: ацикличность, существующие deps,
  обязательные узлы достижимы, роли/инструменты известны.
- launch(parent_task) — по workflow.json навыка создаёт детей-этапов с
  stage_name, stage_deps, инструкциями (текст этапа = инструкции узла +
  агрегированный контекст).
- on_step_done(step_task) — вызывается из release-пути (там уже есть
  maybe_aggregate_parent): пересчёт ready-этапов, создание следующих задач,
  обработка gate-ов.
- Join-политики: all (по умолчанию), any, quorum(k/n).

## 3. Типы узлов → исполнители

| Узел | Механизм (существующий) |
|---|---|
| AGENT_TASK | обычная подзадача (CLI-агенты или engine) |
| TOOL_ACTION | solve_script (fastpath уже существует) |
| HUMAN_APPROVAL | blocked + маркер approval; владелец подтверждает POST note; воркер открывает следующий этап |
| QUALITY_GATE | fastpath-скрипт проверки, exit 0 = pass |
| CONDITIONAL_BRANCH | ограниченный предикат над skill_inputs/результатами — собственный безопасный парсер, НЕ eval |
| PARALLEL_FORK / JOIN | parent/children + stage_deps |
| RESULT_AGGREGATION | существующая plan.aggregate (adviser LLM) |
| KNOWLEDGE_UPDATE, SUBWORKFLOW | фаза 2 |

## 4. Статусы этапов

Производные от существующих статусов задач (новых состояний минимум):
PENDING=open (с deps), READY=open (deps done), CLAIMED/RUNNING=in_progress,
WAITING_APPROVAL=blocked+approval, REWORK_REQUIRED=open+rework_of,
COMPLETED=done, FAILED=blocked, CANCELLED=dropped, SKIPPED=new
stage_skipped. Все переходы — через существующие API, без правок файлов.

## 5. Retry, rework, отмена

- Retry: attempts + next_claim_after (уже есть) + stage_retry (лимит).
- Rework: quality FAIL → release open с замечаниями в «Уточнениях» +
  rework_of=<task_id>; downstream-этапы перезапускаются только если их вход
  изменился; предел циклов доработки — stage_retry родителя.
- Pause/Resume/Cancel: флаг paused на родителе (next не отдаёт детей);
  cancel = dropped каскадом с сохранением журналов.

## 6. Устойчивость

- Всё состояние в файлах: перезапуск backend безопасен.
- Sweep уже возвращает зависшие этапы в open.
- Повторные доставки: release чужой аренды 409, done без аренды запрещён
  (main.py:944-952) — уже реализовано.

## 7. Feature flag

WORKFLOW_ENABLED в config.py. Выключен → текущее поведение plan.py.

## 8. Тесты (мастер-промпт §39.2-39.3)

Последовательность, параллельность, join all/any/quorum, условный переход,
ошибка агента, timeout, retry, rework, cancel, pause/resume, рестарт между
шагами, двойной claim, протухший lease, зомби-результат.
