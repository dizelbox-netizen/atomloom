# Autonomous Intelligence Core — IMPLEMENTATION_STATUS

Задача: 2026-12-02-T2594 (AUTONOMOUS INTELLIGENCE CORE V2).
Первичная реализация: T2397 (фазы 0–3, начальная ADAPT).
Дата статуса: 2026-12-02. Статус каждой фазы подтверждён тестами
(см. колонку «Проверка»); непроверенное помечено явно.

## Сводка фаз

| Фаза | Что реализовано | Код | Тесты | Статус |
|---|---|---|---|---|
| 0–3 (T2397) | GoalSpecification, ExecutionPlan, OBSERVE→VERIFY→ADAPT, события, авто-итерации | server/goal_spec.py, goal_planner.py, goal_loop.py, goals.py | test_goal_spec_planner, test_goals, test_goal_loop | готово (сверено с репозиторием) |
| 4. Result Understanding | UnifiedResult (13 полей задания), readiness-цепочка received→well_formed→confirmed→sufficient, goal_indicating, адаптер текстовых результатов, Context Builder прогона | server/result_understanding.py; схема schemas/task_result.schema.json (+опц. data/errors); Context Builder в goals._create_iteration_task | test_result_understanding (7) | готово |
| 5. Failure Analysis + Adaptive Replanning | 11 категорий причин + unknown, каждая с наблюдениями; 9 действий; запрет идентичных повторов и эскалация; apply_plan_change (6 видов правок, версии, журнал, инвалидация, защита завершённых этапов); LLM-предложение с валидацией и деградацией; интеграция в goal_loop | server/goal_failure.py, goal_loop._adapt_goal | test_goal_failure (12), вкл. обязательный сценарий §5.6 | готово |
| 6. Knowledge Integration | record_lesson (pitfall/practice, proposed, доказательства в refs), lessons_for, filter_skills; планировщик фильтрует неудачные стратегии; уроки пишутся на неудаче и достижении | server/goal_knowledge.py; интеграции в goal_planner, goal_loop, goals.evaluate_goal | test_goal_knowledge (6), сценарий §6.4 | готово |
| 7. Goal Autopilot UX + Telegram | goal_view: strategy, budget, confirmed_results, failed_attempts, replan_reasons, decisions_needed; фронт GoalsPanel (стратегия, бюджет, подтверждённые результаты, неудачные гипотезы, причины перепланирования); notify.on_goal_event — значимые переходы с дедупликацией | server/goal_loop.goal_view; web/src/components/GoalsPanel.tsx; server/notify.py; server/main.py (подписка events.on_event) | test_goal_ux_notify (5); vitest GoalsPanel 4; tsc 0 | готово (реальная отправка в Telegram не выполнялась — внешние действия вне апрува) |
| 8. Evaluation Engine | 22 эталонных сценария, метрики §8.2, главный эксперимент compare() старое vs новое | server/goal_eval.py, docs/autonomous-core/EVALUATION.md | test_goal_eval (5) | готово |
| 9. Production Readiness | полный pytest backend; vitest/tsc/vite build; совместимость схем (data/errors — опциональные, старые записи валидны) | — | см. журнал задачи | готово (детали в журнале задачи) |

## Что осталось честно непроверенным

- E2E с настоящими исполнителями и реальные Telegram-доставки: не выполнялись
  (внешние действия требуют апрува владельца); сценарии прогонялись
  детерминированной симуляцией на реальных API goals/evaluate/failure.
- LLM-перепланирование проверено на деградации (советник не настроен) и
  валидации белыми списками; живой вызов советника в тестах не выполняется.
- Fault Injection и Security Regression выполнены в объёме, покрытом
  существующим набором тестов (планировщик переживёт сбой цели — try/except
  в tick_goals; policy engine не изменялся); отдельные новые fault-тесты
  не писались.
- Рестарт рабочего сервера не выполнялся: правки требуют
  `! bash scripts/fix-net.sh` после апрува владельца.

## Ключевые гарантии

- Оригинальный результат никогда не заменяется интерпретацией
  (нормализация — только чтение; тест test_normalization_does_not_modify_original).
- Причина неудачи объявляется установленной только при наблюдениях;
  метрика без объясняющих наблюдений честно классифицируется как
  «недостаточность данных» (RESEARCH), а не как придуманная причина.
- Завершённые и подтверждённые этапы плана не перезаписываются молча;
  каждое изменение плана версионируется и журналируется.
- Неподтверждённые выводы не становятся проверенными знаниями
  (уроки — status=proposed).
- evaluate остаётся единственным источником вердикта о достижении цели.
