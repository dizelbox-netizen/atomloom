# Центр «Нужен ты» (фича 09, волна P1)

Задача: 2026-11-30-T1505 (пакет «30 промтов», письмо владельца 30.11).
Стоп-условие: T1493–T1498 из той же волны в `done`.

## Зачем

Решения владельца размазаны по четырём механикам — уточнения (waits_owner),
blocked-задачи, гейты качества, гранты policy — и тонут в общем потоке задач
и уведомлений. Центр собирает их в один приоритизированный список, показывает
«почему такой приоритет» прозрачным скорингом и позволяет решить одним кликом
(действие применяется к источнику), без переходов по экранам.

## Требования-сценарии

- WHEN одно решение видно в двух источниках THEN в центре одна карточка
  (каждый источник даёт свой origin_type; id детерминирован
  sha256(origin_type:origin_id), дублей нет).
- WHEN владелец повторно одобряет то же решение THEN действие не повторяется
  (журнал решений в state/attention/decisions.jsonl, `repeated: true`).
- WHEN карточка устарела (ревизия изменилась) и владелец шлёт старую
  expected_revision THEN 409, действие не применяется.
- WHEN действие пытается агент (by != owner) THEN 403 — решения только за
  владельцем.
- WHEN причина решения снята (задача ушла из waits_owner/blocked, чек пройден,
  грант решён) THEN пункт исчезает из pending сам (источники читаются живьём).
- WHEN пунктов 20, а реально нужно два решения THEN pending показывает
  только два (шум уведомлений не попадает).

## API

- GET /api/attention?filter=urgent|pending|all&group_by=origin_type —
  карточки с transparent-ранкингом (score/base/blocking/risk/wait/explanation).
- GET /api/attention/count — pending/urgent/by_origin (для бейджа в шапке).
- GET /api/attention/digest?limit=N — компактный текст для Telegram.
- POST /api/attention/{id}/act {choice, by, note?, expected_revision?} —
  применить решение (answer/resume/drop/waive/approve/reject).
- POST /api/attention/{id}/snooze {until_s: 60..604800} — спрятать пункт.

## Подход

- server/attention.py — агрегатор: read-only адаптеры к store (waits_owner,
  blocked), quality (blocking-чеки) и policy (requested-гранты). Своего
  состояния минимум: журнал решений (jsonl, append) и snooze-периоды (json,
  atomic_write). Источники не модифицируются — эффекты действий идут через
  существующие API (store.update_task, quality.waive_check,
  policy.decide_grant, clarify-ответ заметкой).
- Скоринг: база по severity + бонус блокирующего + бонус риска + 2/час
  ожидания (макс 30); explanation — человеческим текстом.
- UI: web/src/components/AttentionCenter.tsx (страница «Нужен ты», бейдж
  в шапке, палитра команд), api.ts — типы и 5 функций.

## Ограничения

- chief_of_staff (реестр дел) не затронут; гейты quality/policy работают
  как прежде — центр только агрегирует и не дублирует их логику.
- Действие «answer» формирует clarify-ответ в формате clarify.is_answer
  (заголовок карточки + «1. вопрос — ответ»), иначе карточка не снимется.
