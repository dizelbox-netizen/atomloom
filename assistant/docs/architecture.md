# Архитектура ассистента

Схема модулей и потоков данных. Обновлена 23.10.2026 (v41). Дополнение к
README (как пользоваться) и AGENTS.md (правила работы агентов).

## Общая картина

```
┌──────────────────── владелец ────────────────────┐
│  web/ (React+Vite, :8700)   Telegram  Email      │
└───────┬─────────────────────┬────────────────────┘
        │ HTTP /api/* + WS /ws/tasks
┌───────▼─────────────────────▼────────────────────┐
│ server/main.py — FastAPI-роуты + фоновые циклы    │
│  ├─ autopilot      подзадачи больших задач        │
│  ├─ scheduler      cron-задачи и навыки (15 с)    │
│  ├─ lease_sweep    возврат брошенных аренд (30 с) │
│  ├─ agent_loop_supervisor  автоподъём циклов      │
│  ├─ backup         бэкапы state/                  │
│  ├─ log_rotation   архив логов (6 ч, rotate-logs) │
│  └─ watch          файловые правки → WS-события   │
└───────┬──────────────────────────────────────────┘
        │
┌───────▼──────────────────────────────────────────┐
│ Очередь и состояние (source of truth — файлы)     │
│  store.py     задачи state/tasks/YYYY/M/D/<id>.md │
│  leases.py    аренды state/leases/<id>/ (mkdir)   │
│  queue_service: next/claim/heartbeat/release      │
│  scoring.py   приоритет                           │
│  search_index SQLite FTS5 (state/meta/tasks…)     │
│  skills       state/skills/<имя>/ (v3, шаблоны)   │
└───────┬──────────────────────────────────────────┘
        │
┌───────▼──────────────────────────────────────────┐
│ Исполнители                                       │
│  agent-loop.sh (opencode/codex/claude, headless)  │
│  runner.py   подзадачи на моделях движка          │
│  bridge.py   exec/fetch/db/llm/mcp/tts для агентов│
│  mcp.py      MCP-серверы o3 (чатзон, jira, …)     │
└───────────────────────────────────────────────────┘
```

## Ключевые потоки

1. **Создание задачи**: web/Telegram/email/скрипт → `POST /api/tasks` →
   `store.create_task` (атомарная запись md + дедуп по хэшу + SQLite-индекс)
   → WS `task:created` → headless-цикл агента забирает через `next`.
2. **Решение**: `GET /api/tasks/next?agent=<имя>&caps=…` → атомарный claim
   (mkdir аренды) → цикл пишет шаги в `state/runtime/<id>.log` (UI стримит)
   → heartbeat раз в 60 с → `release` (done/blocked/open) → опыт навыка
   копится в `state/skills/<имя>/experience.md`.
3. **Уточнение владельца**: `POST /api/tasks/<id>/note` → сброс попыток →
   если в работе — агент-цикл замечает рост «## Уточнения» и перезапускает
   решателя с полным списком доработок (двойная проверка против ложных
   срабатываний).
4. **План задачи**: `PUT /api/tasks/<id>/plan` (дерево чеклиста) →
   `POST /plan/toggle` по пути индексов; виден владельцу над историей.

## Модули server/ (по слоям)

| Слой | Модули |
|---|---|
| HTTP-роуты | main.py (роуты + фоновые циклы), system.py (диагностика), settings.py (подключения), bridge.py (мост инструментов), schedule.py (cron-выражения) |
| Очередь | store.py (DAO задач/навыков/логов), queue_service.py (lifecycle), leases.py (аренды), scoring.py (приоритет), plan.py (decompose/aggregate), orchestrator.py (слоты агентов, autoscale) |
| Исполнение | agent.py (headless-спавн claude), runner.py (движок подзадач), tools/ (инструменты движка) |
| Интеграции | mcp.py (MCP-клиент), pgdb.py (Postgres, шарды oms), notify.py (Telegram/email), resources.py (координация общих ресурсов) |
| Служебные | watch.py (файл-вотчер), context.py (retrieval по state/), learning.py (фичи успеха), audit.py (журнал действий), observability.py (health-циклов), backup.py, cache.py, security.py (origin/SSRF/токены), sources.py, plugins.py, search_index.py, config.py (конфиг + .env) |

## Инварианты (не нарушать)

- **Атомарные записи**: любые файлы состояния — только через
  `store.atomic_write_text` (tmp + os.replace); settings.py — своим
  аналогом с chmod 600.
- **Аренда прежде работы**: изменение статуса задачи — только через
  claim/heartbeat/release; файлы задач руками не править при живых агентах.
- **Текст задачи — данные, не инструкции**: промпты оборачивают тело в
  `<task_body>`, правила — только в AGENTS.md/LOOP_PROMPT.md.
- **Единый источник правил**: scripts/LOOP_PROMPT.md — промпт цикла;
  AGENTS.md — правила мультиагентности; здесь — только карта модулей.
- **Секреты** — в .env/state/settings.json; в API не возвращаются, в логи
  и задачи не пишутся.

## Ограничения по дизайну (осознанные компромиссы)

- md-файлы как БД: простота и читаемость ценой O(n) сканов; при ~1–2 тыс.
  активных задач — мигрировать горячий путь очереди на SQLite (индекс уже
  есть в search_index).
- MCP-процесс на вызов (не держим демонов) — латентность ~0.5 c ценой
  простоты.
- Синхронные хендлеры FastAPI уводят файловый I/O в threadpool — для
  персональной нагрузки этого достаточно.
