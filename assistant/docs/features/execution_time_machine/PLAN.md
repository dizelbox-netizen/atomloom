# Машина времени выполнения (промпт 16/30, задача T1498)

## Цель

Воспроизводимая история выполнения: от Task до попытки (Run/Attempt) —
с версиями входов, результатов и причинами изменений. Пользователь открывает
неудачный запуск, видит timeline «захват → события → ошибка → повтор →
проверка», сравнивает две попытки и понимает, почему результат изменился.

## MVP (реализовано)

Append-only timeline, собираемая из СУЩЕСТВУЮЩИХ источников (без параллельного
источника истины):

| Источник | Что даёт | Событие |
|---|---|---|
| `history` задачи (frontmatter) | claim/release переходы с run_id | `TASK_STATUS_CHANGED` |
| `state/meta/events.outbox.jsonl` | типизированные события сервера (§30) | типы реестра (AGENT_STEP, RESULT_SAVED, …) |
| `state/meta/checkpoints/<id>.jsonl` | контрольные точки попыток | `CHECKPOINT_BEFORE/AFTER/VERIFY` |
| `state/results/<id>.json` | итог попытки (статус/исход/сводка) | `RESULT_SAVED` |
| `state/meta/execution/<id>/*.json` | прогоны движка: вызовы модели/инструментов, ошибки | `ENGINE_RUN` |

## API

- `GET /api/tasks/{id}/timeline?cursor=&limit=&kind=` — хроника, курсорная
  пагинация (limit ≤ 200), kind: all | errors | checkpoints | attempts.
- `GET /api/tasks/{id}/attempts` — попытки: агент, старт, финал, статус,
  usage движка, сводка результата.
- `GET /api/tasks/{id}/attempts/compare?left=&right=` — различия попыток
  (агент, статус, usage, число контрольных точек, сводка результата).

## Контракт данных

ExecutionEvent: `event_id` (стабильный, дедуп по нему), `parent_event_id`,
`type`, `at`, `actor`, `task_id`, `attempt_id` (run_id), `summary`,
`source`, `payload` (санитизирован). `schema_version: "1.0"`.

## Свойства

- Дедуп: повторный event_id не создаёт дубль.
- GAP: попытка с захватом без записи о завершении → маркер `GAP`,
  выдуманные события не создаются.
- Секреты: ключи `token/secret/password/key/authorization` в payload → `***`.
- Пагинация: тысячи событий отдаются страницами по курсору.

## Не входит в MVP (следующие шаги)

- RunSnapshot с версиями Task/Skill/ModelConfig/ToolContract (сравнение
  параметров запусков) — нужны versioned конфиги, которых в репозитории нет.
- Export обезличенной трассы (`GET /{id}/trace/export`).
- Retention policy для журнала событий.
- Tool-call события на уровне отдельных вызовов инструментов (в outbox есть
  только агрегаты движка).
