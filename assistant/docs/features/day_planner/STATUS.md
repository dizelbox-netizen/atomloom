# STATUS.md — Автопланировщик дня (промпт 14/30, задача T1510)

Первоисточник: state/inbox/2026/11/30/t1491-prompts/14_day_planner.md.
Дата обновления: 30.11.2026. Этапы A–G — по алгоритму промпта.

## Чек-лист этапов

- [x] A — разведка. Найдено: server/chief_day_plan.py — это текстовые
  планы-этапы управляющего для штатной очереди, НЕ планировщик дня с блоками
  времени — дубликата нет. Календарной интеграции в репозитории нет
  (server/meetings.py — протоколы стенограмм, не календарь). Образец
  реализации соседней фичи — meetings.py (T1511): хранилище
  state/<dir>/*.json, schema_version, threading-лок, ревизии с 409,
  TestClient с изолированным state через monkeypatch config.
- [x] B — мини-план. docs/features/day_planner/PLAN.md: MVP, схема
  DailyPlan/PlanItem, маршруты, тесты, откат.
- [x] C — контракты и тесты. server/day_planner.py (SCHEMA_VERSION 1.0,
  PLAN_STATUSES/ITEM_STATUSES/BLOCK_KINDS, валидация дат и ЧЧ:ММ,
  threading-лок), tests/test_day_planner.py с негативными сценариями.
- [x] D — backend. generate (детерминированная сборка), set_availability,
  accept, replan (инкрементальный), patch_item (move/skip/complete/reopen),
  _allocate (раскладка по фокус-блокам с буфером, перегрузка, конфликты).
- [x] E — интеграция. Эндпоинты /api/day-plan/* в main.py (инлайн
  try/except как в meetings: 400/404/409), события dayplan:changed,
  задачи только через штатный store (чтение list_tasks; update_item
  задач планом не выполняется — связанные задачи обновляются штатным API).
- [x] F — интерфейс. web/src/components/DayPlanPage.tsx (loading/empty/
  error, редактор доступности, кнопки Сформировать/Перестроить/Принять,
  Готово/Отложить у пунктов), nav «Ещё» -> «План дня»
  (ContextSidebar MORE_NAV + App.tsx PageId/PAGE_TITLES), api.ts
  (типы + getDayPlan/generateDayPlan/patchDayPlan/acceptDayPlan/
  replanDayPlan), Telegram /dayplan с кнопками Перестроить/Принять план.
- [x] G — проверки. 15/15 тестов tests/test_day_planner.py; смоуки
  соседних зон test_meetings.py (9 passed; полный набор 1677 passed —
  прогон ревью T1587);
  tsc --noEmit чист; фронт пересобран (vite build) под service.lock.
  Подробности — TEST_REPORT.md.

## Найденные файлы

server/chief_day_plan.py, server/meetings.py, server/store.py,
server/scoring.py, server/config.py, server/main.py (паттерн эндпоинтов),
web/src/api.ts, web/src/App.tsx, web/src/components/ContextSidebar.tsx,
web/src/components/MeetingsPage.tsx (образец UI), tests/test_meetings.py
(образец изоляции state).

## Изменённые файлы

Новые: server/day_planner.py, tests/test_day_planner.py,
web/src/components/DayPlanPage.tsx, docs/features/day_planner/
(PLAN.md, STATUS.md, TEST_REPORT.md).
Изменённые: server/config.py (DAY_PLANS + STATE_DIRS), server/main.py
(эндпоинты /api/day-plan/*), server/telegram/router.py (/dayplan,
callback dayplan_replan/dayplan_accept), server/telegram/views.py
(строка /dayplan в HELP), web/src/api.ts (типы + функции),
web/src/App.tsx (страница), web/src/components/ContextSidebar.tsx
(MORE_NAV + union), web/src/utils.ts (todayMskIso).

## Контракты

schema_version 1.0; маршруты — в PLAN.md; ошибки 400/404/409; событие
dayplan:changed. Ревизии: каждый PATCH/accept/replan/generate увеличивает
revision; устаревшая ревизия — 409.

## Блокеры и ограничения

- [Снято 30.11 ~23:17 МСК] Сервер перезапущен (не в задаче), /api/day-plan/*
  проверены на живом сервисе: generate 200 (19 пунктов, top_outcomes 3,
  Europe/Moscow), GET 200, accept 200; смоук-артефакт удалён, состояние
  восстановлено до plan=null.
- Календарной интеграции нет (её нет и в репозитории): встречи — ручные
  блоки kind=meeting; план внешние встречи не создаёт и не переносит.
- Утренняя проактивная отправка плана владельцу не делается: план строится
  по запросу (кнопка в вебе, /dayplan в Telegram). Автопуш по расписанию —
  следующий шаг.
- Кнопка «Отложить» в Telegram не вынесена (есть в вебе у каждого пункта).

## Один следующий конкретный шаг

Рестарт сервиса владельцем, затем сквозная проверка на живом сервере:
«Ещё» -> «План дня» -> Сформировать -> задать доступность -> Перестроить ->
Принять план; в Telegram — /dayplan.
