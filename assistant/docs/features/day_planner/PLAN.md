# PLAN.md — Автопланировщик дня (промпт 14/30, задача T1510)

Первоисточник: state/inbox/2026/11/30/t1491-prompts/14_day_planner.md.
Дата: 30.11.2026. Схема данных и MVP по шагу B алгоритма промпта.

## MVP

Детерминированный (без LLM) сборщик дневного плана из активных задач очереди
и ручной доступности. Календарь не подключён — свободные слоты не выдумываются,
встречи вводятся вручную как блоки kind=meeting. План — черновик до accept;
внешние встречи и календарь не меняются никогда.

## Схема данных

DailyPlan — state/day-plans/ГГГГ-ММ-ДД.json, schema_version 1.0:

- day, timezone (Europe/Moscow, правило T674), revision, status
  (draft | accepted | done), created_at/updated_at/actor, scope: day
- availability[] — DayBlock: block_id, start/end ЧЧ:ММ, kind
  (meeting | focus | break), label
- top_outcomes[] — 3 главных результата (title, item_id, reason)
- items[] — PlanItem: item_id, title, linked_task_id, kind, owner
  (agent | owner), earliest/latest, est_lo/est_hi/est_basis, priority,
  deadline_kind (hard | desirable | none), blocking, status
  (planned | accepted | done | skipped | moved), slot, note
- buffer_min — резерв под непредвиденное (по умолчанию 30)
- load: required_min, available_min, accepted_min, buffer_min, overloaded
- conflicts[], assumptions[], history[] (история ревизий)

Источники пунктов: store.list_tasks() со статусами open/in_progress
(время агентов) и waits_owner либо теги «владелец/owner/ручная/вручную»
(время владельца, блок «Нужен ты»). Дедлайны — из urgency due:ГГГГ-ММ-ДД
(жёсткий) и soon (желательный). Оценки — duration_min задачи, иначе
диапазон 30–60 мин с пояснением (без вымышленных точных цифр). Приоритет —
scoring.compute_score.

## Маршруты (server/main.py)

- GET /api/day-plan?date= — план на дату (без date — сегодня по МСК);
  плана может не быть (empty state)
- POST /api/day-plan/generate (date?, reason?, by?) — сборка/пересборка;
  детерминирована, ревизия растёт, статусы done/skipped/accepted сохраняются
- PATCH /api/day-plan/{day} (revision, availability | item) — правка
  доступности или действия над пунктом (move/skip/complete/reopen) с ревизией
- POST /api/day-plan/{day}/accept (revision) — подтверждение владельцем;
  пункты planned -> accepted
- POST /api/day-plan/{day}/replan (revision, reason?) — инкрементальная
  перестройка только оставшихся пунктов

Ошибки: 400 (валидация), 404 (нет плана/пункта), 409 (расхождение ревизии).
Событие dayplan:changed в WebSocket-поток.

## Интерфейс

web/src/components/DayPlanPage.tsx — «Ещё» -> «План дня»: дата, ревизия и
статус, «Главное сегодня», «Нужен ты» (задачи владельца + перегрузка +
конфликты), пункты с кнопками Готово/Отложить, редактор доступности,
предположения и история ревизий. Кнопки: Сформировать / Перестроить /
Принять план. Telegram: /dayplan с кнопками «Перестроить» и «Принять план».

## Тесты

tests/test_day_planner.py — обязательные кейсы промпта: перегрузка
показывается, а не замалчивается; replan после accept затрагивает только
оставшееся; без календаря нет ложных слотов; accept не трогает встречи.
Плюс ревизии (409), негативные сценарии API, детерминированность повторного
расчёта, часовой пояс.

## Feature flag и откат

Фича изолирована: новые модуль, маршруты, страница и раздел меню. Откат —
удалить server/day_planner.py, блок /api/day-plan/* в main.py, команду
/dayplan в telegram/router.py, DayPlanPage.tsx + ссылки в App.tsx и
ContextSidebar.tsx, каталог state/day-plans/. Живые данные и задачи очереди
не затрагиваются.
