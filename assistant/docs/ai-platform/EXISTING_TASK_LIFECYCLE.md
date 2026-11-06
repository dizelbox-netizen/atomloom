# Жизненный цикл задачи (найденная реализация)

Дата: 2026-11-04. Всё — проверенные факты по коду.

## 1. Создание

- `POST /api/tasks` (main.py): валидация, дедуп по sha256 текста (store.py:85-113),
  оценка priority (scoring.py), при `decompose=true` и тексте >1200 симв. —
  разбиение на <=4 подзадач (`plan.decompose_text`, plan.py:15-50): дети получают
  `parent`, `part_index`, `subtask=true`, executor round-robin по ролям exec.
- Создание из навыка: `POST /api/skills/<имя>/run` -> `store.run_skill`
  (store.py:1021-1125): валидация inputs (`_validated_skill_inputs`),
  лимит `max_concurrent` (скан активных экземпляров) + `misfire_policy`
  (skip|queue), задача-экземпляр `kind=normal, source=skill, skill=<имя>`,
  текст = шаблон + подставленные inputs.
- По расписанию: `scheduler.tick` каждые 15 с -> `store.due_skills`
  (кэш 30 с) -> тот же `run_skill`; supersede устаревших суточных дубликатов
  (scheduler.py:127-181); `bump_skill_schedule` ставит `schedule_next`.

## 2. Ожидание исполнителя

Статус `open` (или `scheduled` до момента расписания). Очередь отдаёт
`GET /api/tasks/next` (long-poll до 50 с, peek без захвата):
- фильтры queue_service.next_for (queue_service.py:150-171):
  `runner`-совместимость и needs subset caps через `leases.eligible`
  (leases.py:351-369); родители исключены; исключены задачи cooldown
  конкретного агента (`agent_fail_at`), backoff `next_claim_after`,
  dead-lettered и отключённые агенты (403);
- порядок: `orchestrator.select_task` = максимум `rank_task`
  (orchestrator.py:124-147): приоритет + 0.55·learning.predict_success
  + skill_bonus 0.12 + feedback·0.1 - attempts·0.05.

## 3. Захват (claim) — атомарный

- `POST /api/tasks/<id>/claim` -> `leases.claim` (leases.py:156-205):
  атомарный `mkdir state/leases/<id>/` + запись `owner.json` с полями
  agent, pid, host, started, lease_until; затем обновление файла задачи
  (status=in_progress, attempts+1) — при неудаче аренда откатывается.
- Ограничения: claim запрещён для done/blocked/dropped/archived и для
  in_progress с живой арендой (leases.py:117-126); `attempts>=5`
  (LEASE_MAX_ATTEMPTS) -> blocked + dead_lettered (leases.py:144-154);
  max_concurrent навыка проверяется и здесь (leases.py:127-143).

## 4. Работа

- Агент пишет прогресс в `state/runtime/<id>.log` (стримится в UI по WS
  `agent:step` через file-watcher watch.py + дедуп двух источников).
- Heartbeat: `POST /heartbeat` продлевает `lease_until` (TTL 1800 c),
  опционально обновляет pid (leases.py:209-234).
- Sweep каждые 30 с (main.py:255-278): протухшая аренда снимается, НО если
  runtime-лог обновлялся свежее 120 с (LEASE_ACTIVITY_S) — аренда продлевается
  («живая работа»). Возврат в очередь = `open`, после 5 попыток — dead-letter.
- Зомби-очистка: `_reap_orphan_heartbeats` (main.py:213-252) убивает
  heartbeat-циклы задач без аренды.
- Встроенный движок (runner.py): на каждом шаге function-calling цикла —
  heartbeat аренды `engine`, потеря аренды -> `_LeaseLost`, release в finally.
- Fastpath (solve_script): навык с `solve_script` решается bash без LLM
  (scheduler._autosolve, scheduler.py:29-105), завершение
  `queue_service.finish_fastpath` (queue_service.py:93-131).

## 5. Обмен сообщениями

- Уточнения владельца: `POST /note` -> секция «## Уточнения» (store.py:571-700);
  живой лог помечает новые («⚠ Уточнение владельца (задача в работе)»);
  уточнение сбрасывает счётчик неудач и может перезапустить агента (цикл).
- Заметки агента: note с `actor=agent` (не возобновляют задачу).
- Цикл agent-loop.sh сам рестартует CLI-агента при новых уточнениях.

## 6. Завершение (release)

`POST /api/tasks/<id>/release` (main.py:923-1025):
- проверка владельца аренды (409 чужому; done/blocked без аренды запрещены —
  защита от зомби, main.py:944-952);
- `done`: result <=2000 симв. в карточку; экземпляр навыка ->
  `store.append_experience` -> дописывается в `experience.md` (main.py:978-982);
  `learning.record_outcome` (прогноз успеха для scoring); runtime-лог
  архивируется в `state/runtime/archive/<id>.log` + «## Журнал»
  (store.archive_log, store.py:1597-1613), живой лог удаляется; WS
  `task:status`/`agent:done`; побочно — email результата, очистка
  playwright-вкладок.
- `blocked`: лог сохраняется, статус + причина.
- `open`: возврат в очередь, `released_open_at` (120 с грейс — попытка не
  считается), персональный fail-backoff 300 с.
- `dropped`: отмена (владелец).
- Родители: после release done последнего ребёнка — `plan.maybe_aggregate_parent`
  -> `plan.aggregate` (plan.py:114-181): сводка советником (роль adviser,
  fallback — конкатенация «### Часть N»), родитель done/blocked.

## 7. Обработка ошибок (сводно)

| Ситуация | Механизм |
|---|---|
| Агент умер без release | sweep: аренда снимается -> open (attempts+1) |
| 5 брошенных попыток | blocked + dead_lettered |
| Фейл агента на задаче | cooldown 60 с для пары (agent, task) + backoff 300 с |
| Не залогинен CLI | экспоненциальный бэкофф цикла 1800·N до 86400 (agent-loop.sh) |
| Рестарт сервера | состояние в файлах; leases-каталоги пересчитываются sweep-ом |
| Двойное подтверждение | release чужой аренды -> 409; done без аренды -> отказ |

## 8. Точки расширения (для Workflow Engine)

- Машина состояний этапов = супермножество текущих статусов задач; аренды
  и атомарный claim переиспользуются как есть (уровень этапа = уровень задачи).
- Зависимости этапов: сейчас неявно «все дети done -> aggregate» (plan.py);
  место для DAG-шедулера — расчёт ready-этапов при release любого ребёнка.
- Retry/rework: сейчас attempts + backoff на уровне задачи; переиспользуется
  для RETRY_SCHEDULED / REWORK_REQUIRED.
- История переходов: frontmatter history (100 записей) + JSONL-журналы —
  база для ExecutionEvent.
