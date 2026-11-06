# Исполнение агентами: найденная реализация

Дата: 2026-11-04. Проверено по коду scripts/agent-loop.sh, server/(bridge, llm, mcp, orchestrator, runner, agent, agents).

## 1. Кто исполняет задачи

| Исполнитель | Запуск | caps | Примечания |
|---|---|---|---|
| claude#N | agent-loop.sh -> o3-обёртка `o3 agent claude -p ... --output-format stream-json` | bash,web,files,mcp | MCP o3 нативно; light-профиль (headless без тяжёлых плагинов) |
| codex | `o3 agent codex exec --json` | bash,web,files | MCP через мост |
| opencode | `o3 agent opencode run --auto` | bash,web,files | MCP через мост |
| engine | server/runner.py, треды, до 4 параллельно | bash,web,files,mcp | решает ТОЛЬКО подзадачи |
| fastpath | scheduler._autosolve | — | bash-скрипт без LLM |

Список циклов: `ASSISTANT_AGENT_LOOP_AGENTS`; супервизор сервера (orchestrator)
держит слоты, autoscale добавляет слот при очереди (max 2 реплики).

## 2. Цикл agent-loop.sh (846 строк)

- Long-poll `GET /api/tasks/next?agent=&caps=&peek=1&wait_s=50` → атомарный
  `POST /claim` с lease_s/pid. 403 = агент выключен (спать 300 с), 404 = нет
  задач (2 с).
- Readiness probe ДО claim: дешёвый пинг CLI (таймаут 150 с, кэш успеха 600 с,
  окно бэкоффа 600 с при провале; 21600 с при исчерпании квоты). Pre-claim
  auth-guard, алерт владельцу не чаще раза в 30 мин.
- Heartbeat 3 слоя: файл-heartbeat 30 с; companion-heartbeat аренды 60 с
  (5 подряд сбоев = сброс); touch agent.heartbeat.
- Задача: таймаут 60 мин, no-progress-детект 12 мин без строк агента в логе →
  kill_tree + release open (exclude задачи на 300 с).
- Retry/backoff: timeout/crash → release open + персональный exclude 300 с;
  auth-фейл → экспоненциальный бэкофф 1800·N, max 86400.
- Поток «мыслей» (T331): фильтр парсит JSONL-события claude (stream-json) и
  codex (--json), нормализует в общий формат (💭/🔧), шьёт в
  `state/runtime/<id>.log` (лимит 3000 строк) — watcher стримит в чат задачи.
- Stop-кран: `state/runtime/agent-loop.suppress` (только владелец);
  self-check inode (изменение скрипта → чистый выход); вкл/выкл агента читается
  из state/meta/agents.json каждый тик.

## 3. Dispatcher (выбор исполнителя)

- `leases.eligible(task, agent, caps)` (leases.py:351-369): `runner` — точное
  назначение; `needs` покрываются caps; engine при runner=any пропускается.
- `orchestrator.select_task` (orchestrator.py:141-147): максимум rank_task =
  priority + 0.55·learning.predict_success + 0.12·skill_bonus + 0.1·feedback
  − 0.05·attempts.
- `queue_service.next_for` (queue_service.py:150-171): peek/claim поверх;
  персональный cooldown агента на задачу (60 с), backoff (300 с),
  dead-letter (5 попыток).
- Подзадачи движка: `plan._assign_executor` round-robin по ролям exec;
  явный `runner` в UI уводит ребёнка к CLI-агенту.

## 4. Harness-адаптеры (фактическая спецификация провайдеров)

- agent-loop.sh:64-86 — per-agent массив CLI: команда, caps, light-флаги.
- agent-loop.sh:577-617 (`cli_json_events`) — нормализация событий
  claude stream-json (assistant/tool_use) и codex --json (reasoning/
  command_execution) в общий формат.
- Свой агент: `AGENT_CMD` с `%%PROMPT%%` (строки 684-691).
- server/agent.py (legacy-путь): голый `claude -p ... --permission-mode
  bypassPermissions` + mcp-config; run_harvest тем же способом.

## 5. Мост инструментов (server/bridge.py) — toolplane

`/api/bridge/exec` (shell вне песочницы, allowlist, 6 параллельных, killpg),
`/fetch` (SSRF-guard на каждом hop, кэш), `/db` (pgdb, read-only default,
динамические шарды oms-shard-N@stg|prod), `/llm`, `/mcp` (для агентов без
нативного MCP), `/tts`. Безопасность: loopback — доступ, LAN — только с
bearer-токеном (fail-closed), audit JSONL.

## 6. MCP-мост (server/mcp.py)

Конфиг — формат claude (`.mcp.json` или ASSISTANT_MCP_CONFIG). Транспорты:
stdio (процесс на каждый вызов, JSON-RPC handshake) и http. Выключенные в UI
сервера фильтруются. Сервер живёт вне песочницы и проксирует инструменты o3
(чатзон, jit/jira, gitlab, confluence, monitoring/logging/tracing, playwright…).

## 7. LLM-слой (server/llm.py)

Провайдеры: anthropic, openai, ollama, groq, cerebras, gemini, openrouter —
openai-совместимые через общий адаптер; конверсия истории в Anthropic-формат.
Роли исполнитель/советник (`settings.json` → `roles.<role>.providers`), выбор
по кругу с circuit breaker (2 фейла → cooldown 300 c; 401/403 → сразу).
Streaming — нет (синхронные вызовы). Метрики — llm-metrics.jsonl.
Важно (память владельца): очередь решается ЛОКАЛЬНЫМИ моделями Ozon; внешние
платные не советовать.

## 8. Встроенный движок (runner.py + tools/)

Function-calling цикл на llm.chat_with_fallback; инструменты: bash (реюз
_run_exec из bridge), fetch_url, read_file, write_file, list_dir, db_query,
ask, log, finish (tools/registry.py). Аренда/heartbeat/release — тот же
leases. Распараллеливание: каждый Runner в daemon-thread, лимит 4,
asyncio.to_thread-обёртка (main.py:97-131). Декомпозиция больших задач —
эвристическая (plan.py), не LLM-планирование.

## 9. Сдача результата

release done (main.py:923-1010): проверка владельца аренды (409 зомби),
result ≤2000 симв., опыт навыка (append_experience), learning.record_outcome,
архив лога + «Журнал», WS task:status/agent:done, email_result, очистка
браузерных вкладок.

## 10. Готовность к Harness Gateway

Переиспользуемое: массив CLI-адаптеров (agent-loop.sh), нормализация событий
мыслей, caps-реестр (_AGENT_CAPS), engine как четвёртый исполнитель,
MCP-мост как универсальный tool-провайдер, bridge _run_exec/_run_fetch как
общие ручки (tools/bash.py и fetch_url.py уже реюзают). Пробел: единого
контракта «запуск/события/результат/отмена/артефакты» для всех адаптеров нет —
каждый провайдер обрабатывается частными ветками цикла.
