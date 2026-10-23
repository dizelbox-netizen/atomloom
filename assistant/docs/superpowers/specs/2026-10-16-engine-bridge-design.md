# Автономный движок + хаб инструментов: дизайн (v2 исполнения)

Дата: 2026-10-16. Статус: approved (решение пользователя от 16.10.2026).
Эволюционирует [assistant-design.md](2026-10-16-assistant-design.md): принцип
«сервер запускает внешнего агента» расширяется — сервер сам становится
исполнителем через built-in агентский цикл, а все «руки» (сеть, консоль, модели)
выносятся в API-инструменты, которые агент вызывает по сети.
Ключевые решения пользователя:
1. Целевой режим — **автономный движок** (как OpenClaw): сервер сам порождает
   агентов-исполнителей на внешних LLM, без живой сессии.
2. Модели — все доступные: **Anthropic/OpenAI/OpenRouter**, **GigaChat/Алиса
   (Яндекс)**, **локальная (Ollama)**.
3. `/api/exec` — **полный доступ на localhost** (RCE-поверхность принята
   осознанно; слушает только 127.0.0.1).

## Контекст и проблема

Живой o3-агент (текущая сессия) исполняет задачи интерактивно, но:
- внешняя сеть из его Bash-песочницы закрыта (WebFetch/curl не работают), всё
  решается через хрупкий браузерный MCP;
- запуск программ/`open`/`kill` ограничены песочницей;
- headless-спавн `claude -p` непригоден в o3 (unrecognized_model + сеть), поэтому
  автопилот выключен и «все делать самому» держится на живой сессии;
- нет доступа к внешним LLM (кроме собственной модели сессии).

Сервер ассистента работает **вне** песочницы агента: у него сеть машины и права
запуска процессов, а агент (и из песочницы) может ходить на `127.0.0.1:8700`.
Отсюда архитектура: **сервер — хаб инструментов + автономный исполнитель**.

## Цель

1. Дать агенту (живому и будущим runner-агентам) по API сервера: выполнение
   команд с реальной сетью, HTTP-прокси во внешний мир, доступ к внешним моделям.
2. Построить встроенный агентский цикл (function calling) на любой настраиваемой
   модели, чтобы сервер сам брал открытые задачи и доводил до `done` — реальный
   автопилот, режим «как OpenClaw».
3. Сохранить интерактивный режим: кнопки «Решать»/«Остановить» работают в обоих
   режимах; контур веб-морды не ломается.
4. Лучшие практики безопасности: localhost-only, таймауты на все внешние вызовы,
   секреты только в `.env`, никаких ключей в коде/логах/web-ui.

## Архитектура

```
┌───────────────────────────── 127.0.0.1:8700 ─────────────────────────────┐
│  server/                                                                 │
│   llm.py         провайдеры моделей: anthropic | openai | ollama | yandex │
│   bridge.py      /api/bridge/*: exec, fetch, llm, tools        (REST)    │
│   runner.py      агентский цикл (tool-calling loop) на движке llm.py      │
│   tools/         реестр инструментов: по одному файлу на «скил»           │
│   main.py        подключение роутов; автопилот-цикл на runner             │
└──────────────────────────────────────────────────────────────────────────┘
            ▲                                      │ вызывает
  агент (живой o3│ runner-агент)                   ▼
            │                              tools/ (in-process функции)
            └────── HTTP 127.0.0.1 ────── /api/bridge/*  +  /ws/tasks
```

Сквозной сценарий: у runner-агента нет «своей» файловой системы или MCP — у него
есть системный промпт из `agent/system.md`, контекст задачи из `state/`, и реестр
инструментов. Инструменты — это функции на сервере (общие с мостом: `bash`,
`read_file`, `write_file`, `list_dir`, `fetch_url`, `ask`, `log`, `finish`), либо,
для внешних агентов, те же операции по `/api/bridge/*`. Единый источник правды
для инструментов — реестр `server/tools/`.

## Модели (`server/llm.py`)

Единый интерфейс для всех провайдеров:

```python
# протокол: вернуть текстовый ответ ИЛИ список tool_calls
LLMResponse = TextResponse(text: str) | ToolCallsResponse(calls: list[ToolCall])

def chat(provider, model, messages, *,
         system: str | None = None,
         tools: list[ToolSpec] | None = None) -> LLMResponse

@dataclass
class ToolSpec:  # схема, понятная провайдеру
    name: str; description: str; parameters: dict  # JSON Schema
```

Провайдеры (регистрируются по имени, выбирается в config):
- `anthropic` — Messages API, нативные tool calls.
- `openai` — OpenAI-compatible (OpenRouter, любой другой, локальные шлюзы).
- `ollama` — локальный OpenAI-эндпоинт (`OLLAMA_BASE_URL`, по умолч.
  `http://127.0.0.1:11434/v1`).
- `yandex` — GigaChat (Яндекс Cloud): OAuth на токен по ключу, свой формат
  запроса; «Алиса»/GigaChat используется как советник. Примечание: у
  GigaChat известная особенность TLS (корневой сертификат Яндекс) — нужна
  настройка CA/`verify`, зафиксировать в плане.

Ключи — из `.env`, префикс `LLM_*` (пример в `.env.example`), **не логируются**,
не попадают в web-UI и runtime-лог задач. Загрузка: `server/config.py` читает
`.env` (или переменные окружения), секреты остаются в памяти process.

### Роли моделей

- **Исполнитель** (`LLM_EXEC_PROVIDER`/`LLM_EXEC_MODEL`) — для runner. Нужна
  сильная модель с надёжным function calling (Anthropic/OpenRouter top-модели).
- **Советник** (`LLM_ADVISER_PROVIDER`/`LLM_ADVISER_MODEL`) — вторая модель
  (GigaChat/Алиса, локальная, дешёвая): консультирует исполнителя через
  инструмент `ask`. Рекомендация: для сложных поручений исполнитель — сильная
  модель; GigaChat/локальные — советник и простые задачи.

## Хаб инструментов (`server/bridge.py`) — режимы доступа

Роуты `/api/bridge/*` — доступ по сети. Все — только `127.0.0.1` (host уже
зафиксирован в config `HOST=127.0.0.1`), `Content-Type: application/json`,
ответы с машинным `code` и человеческим `message` при ошибке.

- `POST /api/bridge/exec` — тело `{cmd: str, cwd?: str, timeout_s?: int (<=600)}`.
  Выполняет команду от имени сервера (вне песочницы, с сетью машины) через
  `subprocess`, возвращает `{exit_code, stdout, stderr, timed_out}`.
  Безопасность: `exec` — полный доступ на localhost (осознанное решение
  пользователя); лог/шаги маскируют потенциальные секреты (вывод не пишется в
  runtime-лог задачи автоматически — только то, что агент сам решил залогировать).
- `POST /api/bridge/fetch` — тело `{method?: "GET"|"POST", url, headers?: dict,
  body?: str, timeout_s?: int}`. HTTP-прокси: таймаут по умолчанию 20 с,
  лимит тела ответа (по умолчанию 2 МБ, `FETCH_MAX_BYTES`), редиректы
  ограничены, схемы — `http/https` только. Заголовки запроса (потенциальные
  секреты) не логируются и не попадают в web-UI.
- `POST /api/bridge/llm` — тело `{provider?, model?, system?, messages: [...],
  tools?: [...], temperature?}` → `{text? | tool_calls?}`. Прокси к `llm.chat`.
  Провайдер/модель по умолчанию — из config; при обработке системного промпта
  runner не использует этот роут (вызывает `llm.chat` напрямую), роут — для
  внешних клиентов/живого агента и тестов.
- `GET /api/bridge/tools` — реестр: `[{name, description, parameters}]` из
  `server/tools/`. Прозрачность, будущий UI.

## Реестр инструментов (`server/tools/`)

Каждый инструмент — один файл, экспортирующий зарегистрированный `@tool`:

```python
# server/tools/bash.py
@registrar.register(
    name="bash",
    description="Выполнить shell-команду (есть сеть, вне песочницы)",
    parameters={"type": "object", "properties": {
        "cmd": {"type": "string"},
        "cwd": {"type": "string", "default": ""},
        "timeout_s": {"type": "integer", "default": 60}}},
    required=["cmd"],
)
def bash(cmd: str, cwd: str = "", timeout_s: int = 60) -> dict:
    return bridge.exec(cmd=cmd, cwd=cwd or None, timeout_s=timeout_s)
```

Инструменты первого уровня (для runner):
- `bash` — обёртка моста exec.
- `read_file(path)` — читает файл (в пределах `ROOT`; в `state/`, `agent/`, и
  путь `../` за пределы ROOT запрещён) — жёсткая граница файловой системы.
- `write_file(path, content)` — создаёт/перезаписывает в пределах ROOT.
- `list_dir(path)` — листинг каталога (в пределах ROOT).
- `fetch_url(url)` — обёртка моста fetch (GET).
- `ask(prompt)` — консультация у советника (вторая модель); результат — текст.
- `log(line)` — шаг в `state/runtime/<task_id>.log` и `agent:step` по WS.
- `finish(ok: bool, result: str)` — завершить: `status=done`/`blocked`, `result`,
  «Журнал», `agent:done` по WS.

Безопасность файлового инструментария: все пути резолвятся и проверяются, что
`resolved.is_relative_to(ROOT)`; вне ROOT — ошибка инструмента. Это осознанное
ограничение (в отличие от `exec` — полный доступ), его нарушение дискуссируется
отдельно.

## Автономный исполнитель (`server/runner.py`)

Агентский цикл function-calling:

```
Runner(task_id, config):
  system   ← agent/system.md + правила из agent/solve.md (адаптированные: у
             runner нет live-MCP, инструменты его «руки»)
  context  ← тело задачи + знания + контексты (из state/)
  messages ← [system, user: задача]
  loop (до LLM_MAX_STEPS=20 или таймаута LLM_TIMEOUT_S):
      resp = llm.chat(exec_provider, exec_model, messages, tools=registry)
      if resp.text:  # модель решает завершить; требуем вызвать finish
          messages.append(модель должна вызвать finish)
          continue
      for call in resp.calls:
          result = registry.dispatch(call.name, call.args, task_id=task_id)  # ok/error
          messages.append(tool_result)
  guarded: задача висит in_progress → по таймауту/шагам: block + причина
```

Детали:
- Каждый шаг модели → `log` в runtime-лог и WS (веб-морда показывает живой
  прогресс, как в интерактивном режиме).
- `finish` обязателен для `done`; исчерпание шагов/таймаут → `blocked` с причиной.
- Рантайм-лок `agent_running`/`stop` переиспользуются: кнопка «Остановить»
  отменяет текущий цикл runner (флаг отмены в Runner) и снимает статус.
- Конкурентное выполнение: задачи движка идут в отдельном потоке/фоне (не в
  event loop FastAPI), по одной задаче на runner; блокирует старт второго runner
  на той же задаче (лок).

## Режимы исполнения (`config.EXECUTOR`)

- `interactive` (по умолчанию) — как сейчас: `/run` пишет «решение передано
  живому o3-агенту», задача остаётся open, берёт живой агент. `/stop` снимает
  `in_progress`. Мосты при этом доступны живому агенту через `/api/bridge/*`.
- `engine` — `/run` запускает `Runner` на задачу (фоново), стримит по WS.
- `autopilot` — то же + `_autopilot_loop`: по `AUTOPILOT_POLL_S` сервер сам
  берёт самую приоритетную `open` задачу и гоняет runner, пока очередь не пуста.
  Реально включает «всё делать самому» без живой сессии.

Значения из env: `ASSISTANT_EXECUTOR=interactive|engine|autopilot`,
`ASSISTANT_AUTOPILOT_POLL_S` (сек).

## Конфигурация (`server/config.py` + `.env`)

Добавить (все из env, дефолты в коде):

```
LLM_EXEC_PROVIDER / LLM_EXEC_MODEL
LLM_ADVISER_PROVIDER / LLM_ADVISER_MODEL
LLM_MAX_STEPS        (default 20)
LLM_TIMEOUT_S        (default 600)
LLM_TEMPERATURE      (default 0.2)
LLM_TEMPERATURE_ADVISER (default 0.5)
BRIDGE_FETCH_MAX_BYTES (default 2_000_000)
BRIDGE_FETCH_TIMEOUT_S (default 20)
BRIDGE_EXEC_MAX_TIMEOUT_S (default 600)
OLLAMA_BASE_URL      (default http://127.0.0.1:11434/v1)
YANDEX_*             (GigaChat: client id/secret, scope, CA)
```

Для провайдеров: Anthropic — `ANTHROPIC_API_KEY`; OpenAI/OpenRouter —
`OPENAI_API_KEY`/`OPENROUTER_API_KEY` + `OPENAI_BASE_URL`; Yandex —
`YANDEX_GIGACHAT_CLIENT_ID`/`_SECRET` (или `YANDEX_*/`). Все — только `.env`.

## Поток данных (сквозной пример, engine-режим)

1. Пользователь на веб-морде создаёт задачу → `open`, скоринг.
2. Нажимает «Решать» → `POST /api/tasks/{id}/run` → `EXECUTOR=engine` →
   фоново стартует `Runner`; задача `in_progress`, WS-события пошли.
3. Runner читает `agent/system.md` + задачу → `llm.chat(exec)`: «используй
   инструменты».
4. Модель вызывает `fetch_url("https://api.open-meteo.com/...")` → регистрируем
   результат → `log` шага в UI → следующая итерация.
5. Модель вызывает `finish(ok=True, result="Погода в Кирове: …")` →
   `status=done`, `result`, WS.
6. Автопилот-режим: то же самое, но запускается `_autopilot_loop` автоматически
   на «худшую» открытую задачу.

## Безопасность и лучшие практики

- Только `127.0.0.1` (уже так). Внешнего экспорта нет.
- Таймауты на все внешние вызовы (правило o3: outgoing requests обязаны иметь
  timeout) — exec/fetch/llm.
- Секреты: только `.env` → память процесса; не в коде, не в логах, не в web-UI,
  не в runtime-логе задач; маскирование вероятных секретов при логировании.
- Файловые инструменты ограничены `ROOT` (жёсткая граница); `exec` — полный
  доступ на localhost (явное решение пользователя).
- Лимиты: шаги runner, таймаут, размер fetch-ответа, длина вывода exec
  (обрезается в памяти runner).
- Рантайм-лок: одна задача — один runner; повторный запуск только для
  `open`/`blocked`.
- Ошибки не бросают event loop: runner в фоне, тело цикла в try/except.

## Тестирование

- `tests/test_llm.py` — интерфейс `chat`: фейковый провайдер (реестр
  провайдеров инжектится), превращение `ToolSpec` в формат провайдера, разбор
  ответов (text / tool_calls / malformed), ошибки провайдеров.
- `tests/test_bridge.py` — exec (exit_code/stdout/stderr/timed_out; таймаут,
  маскирование), fetch (успех/коды/лимит размера/редирект-лимит/ошибка схемы),
  tools (реестр, схема), llm (через фейковый провайдер).
- `tests/test_runner.py` — фейковый LLM (скриптованные ответы):
  цикл с tool-call→result→finish; исчерпание шагов → blocked; model хочет текст
  без finish → требует finish; таймаут → blocked; файловые инструменты
  (в ROOT / вне ROOT → ошибка); лок «одна задача — один runner».
- `tests/test_api.py` — `/run` в engine-режиме стартует runner (фейковый
  autopilot-poll=0), `/stop` отменяет, WS-события; мосты через TestClient.
- Smoke: `scripts/smoke.sh` (расширить) — `fetch` на внутренний эндпоинт или
  подавленный внешний; runner на фиктивную «ping»-задачу с фейком.
- Фронтовые тесты UI — вне скоупа (как в базовой спеке).

## Скоуп

**Входит (план-фазы):**
1. `.env.example`, config + чтение `.env` (без секретов в коде).
2. `llm.py` + провайдеры (anthropic, openai, ollama, yandex) + `test_llm.py`.
3. `bridge.py` + `/api/bridge/*` + `test_bridge.py`.
4. `tools/` (реестр + 8 инструментов первого уровня) + границы ROOT.
5. `runner.py` + `test_runner.py`.
6. `main.py`: подключение роутов, `engine`/`autopilot` режимы, автопилот-цикл.
7. Smoke-прогон.

**Вне скоупа (порядок не связан):** интеграция runner с внутренними MCP
(чатзон/jira) напрямую — минимум через `fetch`/`exec` на внутренние HTTP API с
ключами из `.env` (задел, отдельная задача); UI-панель «инструменты/реестр»;
голосовой «советник» (Алиса/SpeechKit как живой собеседник) — сейчас Алиса/
GigaChat только как текстовая модель-советник.

## Риски и открытые вопросы

- **Качество малых моделей в длинном цикле**: GigaChat/локальные могут плохо
  держать function-calling → цикл деградирует. Митигация: исполнитель — сильная
  модель; малые — советник. Валидируется smoke/живым прогоном.
- **Стоимость**: каждый шаг runner — вызов платного LLM. Лимит шагов, температура
  низкая, дефолт-режим остаётся `interactive` (движок только по явному флагу).
- **TLS GigaChat**: сертификат Яндекса может не пройти стандартную проверку —
  предусмотреть настройку CA, но не `verify=False` по умолчанию.
- **Безопасность exec**: полный доступ на localhost принят пользователем. Если
  машина когда-то будет доступна извне — пересмотреть (reverse-proxy/фаервол).
- **Алиса «живым советником»**: уточнить у пользователя, нужен ли голосовой
  канал Алисы/SpeechKit в отдельном запросе; в этой спеке — только текст.
