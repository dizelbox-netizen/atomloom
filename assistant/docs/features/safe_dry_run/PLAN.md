# Фича 21/30 — Предпросмотр последствий (Dry Run)

Постановка: `state/inbox/2026/11/30/t1491-prompts/21_safe_dry_run.md` (письмо
владельца 30.11, задача T1499).

## Цель

Показывать пользователю проверяемый план изменений, затрагиваемые объекты,
риски и откат перед ответственными действиями, не выполняя их на этапе
предпросмотра. Сценарий: перед массовым изменением задач ассистент показывает
«Будут затронуты N задач» и конкретный diff «было → стало»; после approve
владельца исполняет разрешённое.

## Подход

Новый модуль поверх существующих подсистем (без второго Task Store и второго
Policy Engine):

- `server/actions.py` — движок: typed ActionPlan, хранилище append-only
  JSONL в `state/meta/action-plans.jsonl` (по образцу грантов
  `server/policy.py`), hash плана (sha256 канонического JSON), preview без
  побочных эффектов, approve (только владелец), apply с повторной проверкой.
- Executor `task.update` — массовое обновление задач через
  `store.update_task` с `expected_rev` (оптимистическая блокировка уже есть
  в store): stale-ревизия → apply отклонён, план помечен устаревшим.
- Реестр инструментов: поддерживаемые (task.update) и неподдерживаемые —
  честное «не поддерживается dry-run», без ложной симуляции.
- Idempotency key на apply: повторный вызов возвращает прежний результат.
- `server/actions_api.py` — роутер: POST /api/actions/preview,
  POST /api/actions/{plan_id}/approve, POST /api/actions/{plan_id}/apply,
  GET /api/actions/{plan_id}, GET /api/actions/{plan_id}/audit.
- UI: панель «Предпросмотр изменений» в Диагностике (рядом с грантами).

## Схема данных

ActionPlan: plan_id, schema_version, hash, requester, task_id, tool_id,
title, actions (steps с target_refs и полями), targets (с rev на момент
preview), risk, rollback, expires_at, status, created_at.
ApplyRun: plan_id, idempotency_key, approved_by, result, status, at.

## Ограничения MVP

- Исполняющий executor — task.update (сценарий «массовое изменение задач»);
  письма/внешние публикации — только честная пометка «не поддерживается».
- Компенсации (откат применённого) — фиксируются в плане как rollback-строка,
  автоматический откат не исполняется (следующий шаг).
- Серверный рестарт не выполняется в рамках задачи (только владелец).
