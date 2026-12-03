# PLAN — Обучение на действиях владельца (P1-04, T1513)

Перввоисточник: `state/inbox/2026/11/30/t1491-prompts/04_learning_by_demonstration.md`
(промпт 04/30, письмо владельца 30.11, задача 2026-11-30-T1491).

## Цель

Извлекать из исправлений владельца конкретные проверяемые предпочтения
(«для этой команды отвечай кратко») и применять их в аналогичных задачах —
только после явного подтверждения владельцем.

## MVP (минимальный вертикальный сценарий)

1. Захват: уточнение владельца с предпочтением (классификатор
   `server/feedback.py`, категория `preference`) -> FeedbackExample
   (пример «до/после», event_id для idempotency) + proposed-правило.
2. Подтверждение: владелец видит карточку «до/после/где применять»,
   правит текст и scope, решает: принять / отклонить / не учиться на этом.
3. Применение: approved-правила матчатся по scope (теги задачи);
   более специфичная область приоритетнее; конфликт правил одного уровня
   специфичности НЕ решается молча — возвращается с пометкой conflict.
4. UI «Чему я научился»: предложения, действующие правила, история
   применений, «Это правило тут неуместно» (отключение).
5. Тесты: 6 обязательных сценариев + сквозной через TestClient.

## Схема данных (schema_version=1, state/meta/preferences.json)

- `examples[]`: FeedbackExample {event_id (idempotency-ключ), task_id, actor,
  original_ref, edited_ref, user_instruction, context_scope, created_at, rule_id}
- `rules[]`: PreferenceRule {rule_id, text, condition, scope{tags, project},
  examples[], priority, status(proposed|approved|rejected|disabled), version,
  approved_by, revisit_if, created_at, updated_at}
- `usage[]`: RuleApplication {rule_id, task_id, run_id, reason, applied_at}

Лимиты: 500 примеров, 200 правил, 2000 применений (обрезка хвоста).
Секреты в примеры не пишутся (фильтр `_secretish` на capture).

## Затрагиваемые файлы

- `server/preferences.py` (новый) — модель, хранилище, логика
- `server/config.py` — PREFERENCES_DB, PREFERENCES_ENABLED (флаг
  ASSISTANT_PREFERENCES=1 по умолчанию; откат — выставить 0)
- `server/main.py` — API `/api/learning/*`, хук автозахвата в
  `_append_task_note`
- `server/feedback.py` — 2 preference-паттерна классификатора
- `web/src/api.ts`, `web/src/components/LearningWindow.tsx` (новый),
  `App.tsx`, `ContextSidebar.tsx`, `CommandPalette.tsx` — UI
- `tests/test_preferences.py` (новый)

## Откат

Флаг `ASSISTANT_PREFERENCES=0` выключает захват и применение без удаления
данных; файл хранилища `state/meta/preferences.json` удаляется независимо.

## За рамками MVP (следующие шаги)

- Генерация черновиков с учётом правил в реальном цикле ответа (сейчас
  правила доступны через `GET /api/learning/rules/for-task/<id>`)
- Регрессионные пары «до/после» на выборке черновиков
- revisit_if / протухание правил, ACL по проектам
