# Страница «Подключения» + провайдер OmniRoute — спецификация

## Контекст и цель

Локальный личный ассистент: FastAPI-сервер (`127.0.0.1:8700`) + веб-морда + автономный
движок на внешних LLM. Сейчас модели настраиваются только через `state/.env` вручную,
и пользователь не видит ни списка провайдеров, ни их статуса, ни флагов моста.

Цель: страница **«Подключения»** в веб-морде, где пользователь:
- видит и управляет LLM-провайдерами (ключи, адреса, модели, роли «исполнитель/советник»);
- включает/выключает консоль/субпроцессы (мост `exec`) и видит его инструменты;
- видит индикацию внешних о3-интеграций (read-only);
- получает статус **OmniRoute** — локального OpenAI-совместимого LLM-шлюза на `127.0.0.1:20128/v1`.

## Термины

- **Провайдер** — именованный способ вызова моделей в `server/llm.py`: `omniroute`,
  `openai`, `anthropic`, `yandex` (GigaChat), `ollama`.
- **`state/settings.json`** — локальное хранилище настроек и секретов, накладывается
  поверх `os.environ` в `server/config.py`. Файл не в git (добавить в `.gitignore`).
- **Роль** — способ использования провайдера: `exec` (исполнитель движка) или
  `adviser` (советник). Каждая роль = {provider, model}.

## OmniRoute (развёртывание — шаг пользователя)

- Self-hosted MIT-шлюз: `npm install -g omniroute`, запуск `omniroute` → `localhost:20128`.
- OpenAI-совместимый API: `http://127.0.0.1:20128/v1` (`/chat/completions`, `/models`).
- Ключ эндпоинта не обязателен для базовой работы; модель `auto` — шлюз сам выбирает
  провайдера (в т.ч. бесплатные без ключа). Дашборд: `http://localhost:20128` (Dashboard).
- Интеграция в ассистента — обычный OpenAI-совместимый провайдер, ключ опционален.

## Модель данных (`state/settings.json`)

```json
{
  "llm": {
    "omniroute": {"base_url": "http://127.0.0.1:20128/v1", "api_key": "", "model": "auto"},
    "openai":   {"api_key": "", "base_url": "https://api.openai.com/v1"},
    "anthropic":{"api_key": "", "base_url": ""},
    "yandex":   {"api_key": "", "base_url": "https://gigachat.devices.sberbank.ru/api/v1"},
    "ollama":   {"base_url": "http://127.0.0.1:11434/v1", "model": ""}
  },
  "roles": {
    "exec":    {"provider": "omniroute", "model": "auto"},
    "adviser": {"provider": "ollama",    "model": "qwen3:14b"}
  },
  "exec": {"enabled": true, "max_timeout_s": 600, "max_bytes": 200000}
}
```

- Секреты (`api_key`) живут только в этом файле и в памяти процесса. Никогда не
  возвращаются в веб-ответах, не логируются, не пишутся в задачи.
- При отсутствии файла — конфиг работает как сегодня (env + дефолты).
- `server/config.py` читает `state/settings.json` ПОСЛЕ `_load_dotenv()` (настройки
  перекрывают env), и эндпоинты применяют изменения в рантайме (правка полей модуля).

## Server

### config.py (изменение)
- `_load_settings()`: разбор `state/settings.json`; для каждого провайдера поля
  `base_url`/`api_key`/`model` — в `config.LLM_<PROVIDER>_*`; роли — в
  `config.LLM_EXEC_PROVIDER/MODEL`, `LLM_ADVISER_PROVIDER/MODEL`; блок `exec` — в
  `config.BRIDGE_EXEC_ENABLED/MAX_TIMEOUT_S/MAX_BYTES`.
- Новые дефолты: `LLM_OMNIROUTE_BASE_URL=http://127.0.0.1:20128/v1`,
  `LLM_OMNIROUTE_API_KEY=""`, `LLM_OMNIROUTE_MODEL="auto"`, `BRIDGE_EXEC_ENABLED=True`.

### llm.py (изменение)
- `@register_provider("omniroute")` → `_openai_style(config.LLM_OMNIROUTE_BASE_URL,
  config.LLM_OMNIROUTE_API_KEY or None, model, ...)` — как openai/ollama.

### Эндпоинты `/api/settings` (server/settings.py — новый APIRouter)
- `GET /api/settings` → срез БЕЗ секретов:
  - `providers`: `{name: {configured, has_key, base_url, model, exec, adviser}}`;
  - `roles`; `exec` (флаги моста); `bridge_tools` (из `registry.list_tools()`);
  - `omniroute` `{alive: bool}` (проверка `GET /v1/models` c таймаутом 3с, при сбое — false);
  - `integrations` — фиксированный read-only список о3-систем со статусом «plugin»;
    управления на этой странице нет.
- `POST /api/settings/llm` `{provider, api_key?, base_url?, model?}` → сохранить в
  `settings.json`, применить в `config` (рантайм), вернуть срез GET без секретов.
  Пустая строка `api_key` = очистить. `provider` не из списка → 400.
- `POST /api/settings/roles` `{role: "exec"|"adviser", provider, model}` → то же.
- `POST /api/settings/exec` `{enabled, max_timeout_s?, max_bytes?}` → флаги моста.
- `POST /api/settings/llm/test` `{provider, model?}` → пробный `llm.chat` с коротким
  промптом через указанного провайдера: `{ok: true}` либо `{ok: false, error}`.
  Ключ берётся из конфига (env/settings), ничего не логируется.
- Роутер подключается в `server/main.py` (`include_router(settings.router)`).

### bridge.py (изменение — малая)
- `_run_exec` уважает `config.BRIDGE_EXEC_ENABLED`: выключено → `{ok: false, error:
  "exec disabled"}` на уровне роута (status 403) и инструментов.

## Web

- Новая точка входа: кнопка «Настройки» в шапке `TaskBoard` → открывает
  `SettingsPanel` (полноэкранный оверлей либо вкладка через локальный state; роутер
  не добавляем — приложение одностраничное, hash не обязателен).
- `SettingsPanel.tsx` — три раздела:
  1. **LLM-провайдеры**: карточка на провайдера (OmniRoute, OpenAI, Anthropic,
     GigaChat/Yandex, Ollama). Поля: ключ (password с кнопкой «показать»), базовый
     URL, модель. Кнопки «Сохранить» (→ `POST /api/settings/llm`) и «Проверить
     подключение» (→ `POST /api/settings/llm/test`, индикатор ok/error). Под списком —
     выбор ролей: «Исполнитель» и «Советник» (select провайдер + модель) →
     `POST /api/settings/roles`. Признак «ключ задан» (без значения).
  2. **Консоль и файлы**: переключатель «Разрешить /api/bridge/exec», поля таймаут
     и лимит вывода → `POST /api/settings/exec`; под ним — чип-список инструментов
     моста из `bridge_tools`.
  3. **Внешние интеграции**: read-only список о3-систем (chatzone, jira/jit, itm,
     gitlab, confluence, itc, monitoring, texter и др.) со статусом «через o3-плагины —
     управление на стороне плагинов»; для OmniRoute — «жив/недоступен» + ссылка-кнопка
     на `http://localhost:20128`.
- `web/src/api.ts`: `fetchSettings()`, `saveLlm()`, `saveRoles()`, `saveExec()`,
  `testLlm()`.

## Регистрация аккаунтов (шаг пользователя, вне кода)

- **OmniRoute** — регистрация НЕ нужна (сам агрегирует провайдеров; модель `auto`).
- **GigaChat** — аккаунт Сбера/Яндекс-профиль + проект в кабинете GigaChat
  (ключа-токен через полученные client-id/secret; в карточке принимается готовый токен).
- **Алиса/Яндекс** — аккаунт Яндекса + OAuth-ключ площадки (советник через YandexGPT).
  Для Алисы-навыка API отдельный — вне скоупа страницы v1.

## Тестирование

- `tests/test_settings.py` (новый):
  - GET не содержит секретов (не содержит значений api_key), отдаёт `has_key` после сохранения;
  - POST llm сохраняет в settings.json и применяет в config (провайдер/ключ/модель);
  - POST roles меняет роль и модель;
  - POST llm/test с фейковым зарегистрированным провайдером → ok; с провайдером,
    бросающим ошибку → ok:false+error;
  - omniroute alive: мок `settings.httpx.request` — alive/не alive;
  - exec disabled → `/api/bridge/exec` отдаёт 403, инструмент bash возвращает ошибку.
- Существующие тесты провайдеров не ломаются (ollama без ключа и т.д.).
- Web: `npm run build` в `web/` — сборка без ошибок.

## Масштаб и границы

- Не трогаем: планировщик, harvest, store/tasks, о3-плагины/MCP, самOmniRoute-репозиторий.
- «Алиса» появляется только как советник через YandexGPT-ключ; API навыка Алисы не
  подключаем (отдельный протокол) — помечаем на странице как «вне v1», если заведём.
- Провайдер yandex не поддерживает tools — на странице у GigaChat нет роли «исполнитель»
  (только советник), как в `llm.py`.
