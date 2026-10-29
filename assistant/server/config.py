import json
import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent  # assistant/


def _load_dotenv() -> None:
    """Читает `.env` в корне проекта в os.environ, НЕ перезаписывая уже
    заданные переменные. Секреты остаются в памяти процесса.
    Недоступный .env (песочница агента даёт EPERM на stat/read) не валит
    импорт модуля — иначе в песочнице падают даже тесты (см. conftest.py)."""
    env_path = ROOT / ".env"
    try:
        if not env_path.exists():
            return
        raw = env_path.read_text(encoding="utf-8")
    except OSError:
        return
    for line in raw.splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, _, val = line.partition("=")
        key = key.strip()
        if key:
            os.environ.setdefault(key, val.strip().strip('"'))


_load_dotenv()

STATE = ROOT / "state"
TASKS = STATE / "tasks"
INBOX = STATE / "inbox"
KNOWLEDGE = STATE / "knowledge"
CONTEXT = STATE / "context"
META = STATE / "meta"
RUNTIME = STATE / "runtime"
LEASES = STATE / "leases"  # аренды задач (мультиагентная координация)
SKILLS = STATE / "skills"  # типизированные задачи (навыки): skill.md + experience.md
AGENT_DIR = ROOT / "agent"
AGENT_SYSTEM = AGENT_DIR / "system.md"
AGENT_SOLVE = AGENT_DIR / "solve.md"
AGENT_HARVEST = AGENT_DIR / "harvest.md"
WEB_DIST = ROOT / "web" / "dist"

HOST = "127.0.0.1"
PORT = 8700
CLAUDE_BIN = "claude"       # исполняемый CLI Claude Code, из PATH
AGENT_TIMEOUT_S = 900       # таймаут агента по умолчанию, сек

# Исполнитель задач. По умолчанию engine: сервер сам решает задачи встроенным
# runner'ом (прямые LLM-вызовы через роли исполнителя — работает и в o3).
# interactive — задачи берут живые агенты (claude/opencode/codex) по AGENTS.md.
# headless — сервер спавнит подпроцесс `claude -p` (в o3 непригоден).
EXECUTOR = os.environ.get("ASSISTANT_EXECUTOR", "engine")

# Автопилот: сервер сам берёт открытые задачи и исполняет их engine'ом, сек.
# По умолчанию ВКЛЮЧЁН (5 с). 0 — выключить.
AUTOPILOT_POLL_S = int(os.environ.get("ASSISTANT_AUTOPILOT_POLL_S", "5"))

# Период проверки повторяющихся задач (скрипт планировщика), сек.
SCHEDULER_POLL_S = int(os.environ.get("ASSISTANT_SCHEDULER_POLL_S", "15"))

# Супервизор headless-циклов (scripts/agent-loop.sh): сервер следит, что
# циклы живы, и перезапускает их при падении. 0 — выключить.
AGENT_LOOP_SUPERVISE_S = int(os.environ.get("ASSISTANT_AGENT_LOOP_SUPERVISE_S", "60"))

# Какие headless-циклы держит живым супервизор (через запятую). opencode —
# базовый исполнитель очереди; claude обязателен для задач с runner: claude —
# без него такие задачи навсегда «открыты, но никто их не берёт».
# Циклы поддерживаются для claude/codex/opencode (все три учтены); задача
# берётся ТОЛЬКО если агент фактически работоспособен — это проверяет
# probe-пинг в agent-loop.sh (25.10, владелец: «задачи должны обрабатываться
# только фактически запущенными ИИ-агентами», у opencode исчерпывалась
# бесплатная квота и прогоны зависали с задачей). Количество живых агентов —
# любое, в т.ч. ноль; CLI не установлен → цикл просто не стартует.
AGENT_LOOP_AGENTS = [a.strip() for a in os.environ.get(
    "ASSISTANT_AGENT_LOOP_AGENTS", "opencode,claude,codex").split(",") if a.strip()]

# --- Мультиагентный оркестратор ------------------------------------------
# Динамическое распределение: очередь выбирает не «первую попавшуюся» задачу,
# а задачу с учётом приоритета, прогноза успешности и истории агента.
ORCHESTRATOR_ENABLED = os.environ.get("ASSISTANT_ORCHESTRATOR", "1") \
    .strip().lower() in ("1", "true", "yes", "on")
AGENT_MAX_REPLICAS = int(os.environ.get("ASSISTANT_AGENT_MAX_REPLICAS", "2"))
AGENT_SCALE_UP_QUEUE = int(os.environ.get("ASSISTANT_AGENT_SCALE_UP_QUEUE", "3"))
AGENT_SCALE_DOWN_IDLE_S = int(os.environ.get("ASSISTANT_AGENT_SCALE_DOWN_IDLE_S", "300"))
AGENT_AUTOSCALE_ENABLED = os.environ.get("ASSISTANT_AGENT_AUTOSCALE", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# Опциональный MCP-конфиг для headless-запусков агента (изоляция профиля).
# Если не задан — headless наследует глобальный конфиг пользователя.
_AGENT_MCP = os.environ.get("ASSISTANT_MCP_CONFIG")
AGENT_MCP_CONFIG: Path | None = Path(_AGENT_MCP) if _AGENT_MCP else None
STATE_DIRS = [STATE, TASKS, INBOX, KNOWLEDGE, CONTEXT, META, RUNTIME, LEASES, SKILLS, AGENT_DIR]

# --- Автономный движок и хаб инструментов (v2) ---------------------------
# Исполнитель и советник — разные модели/провайдеры.
LLM_EXEC_PROVIDER = os.environ.get("LLM_EXEC_PROVIDER", "anthropic")
LLM_EXEC_MODEL = os.environ.get("LLM_EXEC_MODEL", "claude-sonnet-5-5")
LLM_ADVISER_PROVIDER = os.environ.get("LLM_ADVISER_PROVIDER", "ollama")
LLM_ADVISER_MODEL = os.environ.get("LLM_ADVISER_MODEL", "qwen2.5:7b")
LLM_MAX_STEPS = int(os.environ.get("LLM_MAX_STEPS", "20"))
LLM_TIMEOUT_S = int(os.environ.get("LLM_TIMEOUT_S", "600"))
# HTTP-таймаут запроса к провайдеру (раньше 120 c был захардкожен в llm.py)
LLM_HTTP_TIMEOUT_S = int(os.environ.get("LLM_HTTP_TIMEOUT_S", "120"))
LLM_TEMPERATURE = float(os.environ.get("LLM_TEMPERATURE", "0.2"))
LLM_TEMPERATURE_ADVISER = float(os.environ.get("LLM_TEMPERATURE_ADVISER", "0.5"))

# Ключи/эндпоинты провайдеров. СЕКРЕТЫ — только через .env / окружение.
LLM_ANTHROPIC_API_KEY = os.environ.get("ANTHROPIC_API_KEY", "")
LLM_ANTHROPIC_BASE_URL = os.environ.get("ANTHROPIC_BASE_URL",
                                        "https://api.anthropic.com/v1")
LLM_OPENAI_API_KEY = os.environ.get("OPENAI_API_KEY", "")
LLM_OPENAI_BASE_URL = os.environ.get("OPENAI_BASE_URL",
                                     "https://api.openai.com/v1")
OLLAMA_BASE_URL = os.environ.get("OLLAMA_BASE_URL",
                                 "http://127.0.0.1:11434/v1")
# GigaChat: OpenAI-совместимый endpoint. Два способа аутентификации:
#  1) готовый access_token в YANDEX_API_KEY (живёт ~30 мин);
#  2) YANDEX_CLIENT_ID + YANDEX_CLIENT_SECRET — авто-токен по OAuth на запрос
#     (см. gigachat_access_token в llm.py).
YANDEX_BASE_URL = os.environ.get("YANDEX_BASE_URL",
                                 "https://gigachat.devices.sberbank.ru/api/v1")
YANDEX_API_KEY = os.environ.get("YANDEX_API_KEY", "")
YANDEX_CLIENT_ID = os.environ.get("YANDEX_CLIENT_ID", "")
YANDEX_CLIENT_SECRET = os.environ.get("YANDEX_CLIENT_SECRET", "")
YANDEX_OAUTH_URL = os.environ.get(
    "YANDEX_OAUTH_URL", "https://ngw.devices.sberbank.ru:9443/api/v2/oauth")
YANDEX_OAUTH_SCOPE = os.environ.get("YANDEX_OAUTH_SCOPE", "GIGACHAT_API_PERS")
# У GigaChat собственный самоподписанный CA (CERTIFICATE_VERIFY_FAILED на общих
# корнях) — проверку SSL для yandex-провайдера отключаем по умолчанию.
# YANDEX_SSL_VERIFY=1 — включить (если CA добавлен в системные доверенные).
YANDEX_SSL_VERIFY = os.environ.get("YANDEX_SSL_VERIFY", "0").strip().lower() \
    in ("1", "true", "yes", "on")

# --- Настоящий YandexGPT (отдельное подключение, OpenAI-совместимый /v1) ——
# Отдельно от «yandex» (который занят GigaChat): провайдер «yandexgpt» с
# API-ключом Яндекса (Yandex Cloud / Yandex AI Studio, Api-Key AQVN…).
# Модель можно адресовать строкой (например "yandexgpt/latest") или полным
# URI gpt://<folder_id>/<model>, если folder_id задан.
YANDEXGPT_BASE_URL = os.environ.get("YANDEXGPT_BASE_URL",
                                    "https://llm.api.cloud.yandex.net/v1")
YANDEXGPT_API_KEY = os.environ.get("YANDEXGPT_API_KEY", "")
YANDEXGPT_MODEL = os.environ.get("YANDEXGPT_MODEL", "yandexgpt/latest")
# id каталога Яндекса (для gpt://<folder>/<model>) — опционален.
YANDEXGPT_FOLDER_ID = os.environ.get("YANDEXGPT_FOLDER_ID", "")

# --- Прямые подключения бесплатных LLM (отдельные провайдеры, без OmniRoute) ---
# Каждый — своя карточка на странице «Подключения»: свой base_url/ключ/модель.
# pollinations — работает БЕЗ ключа (anonymous tier: 1 ответ/30 c на IP,
# tool-calls подтверждены). groq/cerebras/gemini/openrouter — OpenAI-совместимые
# free-tier'ы: карточка и ротация готовы, нужен API-ключ владельца в «Подключения».
LLM_POLLINATIONS_BASE_URL = os.environ.get(
    "POLLINATIONS_BASE_URL", "https://text.pollinations.ai/openai")
LLM_POLLINATIONS_API_KEY = os.environ.get("POLLINATIONS_API_KEY", "")
LLM_POLLINATIONS_MODEL = os.environ.get("POLLINATIONS_MODEL", "openai-fast")

LLM_GROQ_BASE_URL = os.environ.get("GROQ_BASE_URL",
                                   "https://api.groq.com/openai/v1")
LLM_GROQ_API_KEY = os.environ.get("GROQ_API_KEY", "")
LLM_GROQ_MODEL = os.environ.get("GROQ_MODEL", "llama-3.3-70b-versatile")

LLM_CEREBRAS_BASE_URL = os.environ.get("CEREBRAS_BASE_URL",
                                       "https://api.cerebras.ai/v1")
LLM_CEREBRAS_API_KEY = os.environ.get("CEREBRAS_API_KEY", "")
LLM_CEREBRAS_MODEL = os.environ.get("CEREBRAS_MODEL", "gpt-oss-120b")

LLM_GEMINI_BASE_URL = os.environ.get(
    "GEMINI_BASE_URL",
    "https://generativelanguage.googleapis.com/v1beta/openai")
LLM_GEMINI_API_KEY = os.environ.get("GEMINI_API_KEY", "")
LLM_GEMINI_MODEL = os.environ.get("GEMINI_MODEL", "gemini-2.5-flash")

LLM_OPENROUTER_BASE_URL = os.environ.get("OPENROUTER_BASE_URL",
                                         "https://openrouter.ai/api/v1")
LLM_OPENROUTER_API_KEY = os.environ.get("OPENROUTER_API_KEY", "")
LLM_OPENROUTER_MODEL = os.environ.get("OPENROUTER_MODEL",
                                      "deepseek/deepseek-r1:free")

BRIDGE_FETCH_MAX_BYTES = int(os.environ.get("BRIDGE_FETCH_MAX_BYTES", "2000000"))
BRIDGE_FETCH_TIMEOUT_S = int(os.environ.get("BRIDGE_FETCH_TIMEOUT_S", "20"))
BRIDGE_EXEC_MAX_TIMEOUT_S = int(os.environ.get("BRIDGE_EXEC_MAX_TIMEOUT_S", "600"))
BRIDGE_EXEC_MAX_BYTES = int(os.environ.get("BRIDGE_EXEC_MAX_BYTES", "200000"))
TOOL_READ_MAX_BYTES = int(os.environ.get("TOOL_READ_MAX_BYTES", "200000"))
BRIDGE_API_TOKEN = os.environ.get("ASSISTANT_BRIDGE_TOKEN", "")
BRIDGE_FETCH_ALLOW_PRIVATE = os.environ.get("BRIDGE_FETCH_ALLOW_PRIVATE", "0") \
    .strip().lower() in ("1", "true", "yes", "on")
BRIDGE_FETCH_DNS_PRIVATE_CHECK = os.environ.get(
    "BRIDGE_FETCH_DNS_PRIVATE_CHECK", "0").strip().lower() in (
    "1", "true", "yes", "on")

# Максимум одновременно работающих задач движка (early-exit через активный реестр).
# >1 включает параллельное исполнение подзадач (каждая — свой поток и модель).
RUNNER_MAX_CONCURRENT = int(os.environ.get("RUNNER_MAX_CONCURRENT", "4"))

# --- Мультиагентность: аренды и роутинг задач -----------------------------
# TTL аренды задачи (сек): столько агент владеет задачей без heartbeat.
# 1800 вместо 600: медиана решения 13.6 мин при TTL 600 с давала 132
# lease-expiry за неделю 16-23.10 (sweep возвращал живые задачи в очередь).
LEASE_TTL_S = int(os.environ.get("ASSISTANT_LEASE_TTL_S", "1800"))
# Окно «работа идёт»: если живой лог задачи обновлялся свежее этого порога,
# протухший heartbeat НЕ возвращает задачу в очередь — аренда продлевается
# (поручение владельца 23.10: активная задача блокируется от других процессов)
LEASE_ACTIVITY_S = int(os.environ.get("ASSISTANT_LEASE_ACTIVITY_S", "120"))
# Период sweep'а: снимает протухшие аренды, возвращает задачи в очередь.
LEASE_SWEEP_S = int(os.environ.get("ASSISTANT_LEASE_SWEEP_S", "30"))
# Сколько раз задача может быть взята и брошена (краш агента), прежде чем её
# заблокируют: защита от бесконечного краш-цикла.
LEASE_MAX_ATTEMPTS = int(os.environ.get("ASSISTANT_LEASE_MAX_ATTEMPTS", "5"))
LEASE_BACKOFF_BASE_S = int(os.environ.get("ASSISTANT_LEASE_BACKOFF_BASE_S", "30"))
LEASE_BACKOFF_MAX_S = int(os.environ.get("ASSISTANT_LEASE_BACKOFF_MAX_S", "3600"))
# Анти-дребезг: после неудачи агента (release со status=open) задача недоступна
# ЭТОМУ агенту N секунд — берут другие агенты или истекает пауза (T004 21.10:
# 3 агента по кругу сдавались на одной задаче — 9 попыток за 47 минут).
# 24.10: 300 c оказался слишком долог — открытая задача 5 минут невидима для
# next («Очередь пуста - это не правда», инцидент 23.10 T221/T223); 60 c
# достаточно, чтобы разорвать мгновенный цикл перехвата тем же агентом.
AGENT_FAIL_COOLDOWN_S = int(os.environ.get("ASSISTANT_AGENT_FAIL_COOLDOWN_S", "60"))

# --- Кэш, обучение, бэкапы ------------------------------------------------
CACHE_DB = STATE / "meta" / "cache.db"
CACHE_DEFAULT_TTL_S = int(os.environ.get("ASSISTANT_CACHE_TTL_S", "900"))
CACHE_MAX_ENTRIES = int(os.environ.get("ASSISTANT_CACHE_MAX_ENTRIES", "5000"))
LEARNING_DB = STATE / "meta" / "learning.json"
BACKUPS_DIR = STATE / "backups"
BACKUP_INTERVAL_S = int(os.environ.get("ASSISTANT_BACKUP_INTERVAL_S", "21600"))
BACKUP_KEEP = int(os.environ.get("ASSISTANT_BACKUP_KEEP", "12"))
PLUGINS_DIR = STATE / "plugins"
# Возможности встроенного движка (engine/autopilot) для роутинга needs.
# mcp — через мост /api/bridge/mcp; отключить: ASSISTANT_ENGINE_CAPS=bash,web
ENGINE_CAPS = {c.strip().lower() for c in
               os.environ.get("ASSISTANT_ENGINE_CAPS", "bash,web,files,mcp").split(",")
               if c.strip()}


# --- Роли двигателя: списки пар {provider, model} --------------------------
# Множественный выбор «исполнителя» и «советника» (страница Подключения):
# роли хранят список провайдеров+моделей, из которых движок выбирает по кругу
# (подзадачи большой задачи исполняются разными моделями параллельно).
_ROLE_PROVIDERS: dict[str, list[dict]] = {"exec": [], "adviser": []}
# явно ли задан список ролей (в т.ч. пустой — «исполнители не выбраны»);
# без выставленного флага роль считается «не настраивалась» и берётся fallback.
_ROLE_SET: dict[str, bool] = {"exec": False, "adviser": False}
_role_idx: dict[str, int] = {}


def llm_roles(role: str) -> list[dict]:
    """Список пар {provider, model} для роли (exec/adviser).

    Источник правды — settings.json (roles.<role>.providers). Без указанного
    списка отдаёт одиночную роль из текущих конфигов LLM_EXEC_*/LLM_ADVISER_*.
    Явно заданный ПУСТОЙ список — это осознанный выбор «движок не исполняет».
    """
    if _ROLE_SET.get(role):
        return list(_ROLE_PROVIDERS[role])
    if role == "exec":
        return [{"provider": LLM_EXEC_PROVIDER, "model": LLM_EXEC_MODEL}]
    return [{"provider": LLM_ADVISER_PROVIDER, "model": LLM_ADVISER_MODEL}]


def set_llm_roles(role: str, roles: list[dict]) -> None:
    norm = [{"provider": str(r.get("provider") or "").strip(),
             "model": str(r.get("model") or "").strip()}
            for r in roles if (r.get("provider") or "").strip()]
    _ROLE_PROVIDERS[role] = norm
    _ROLE_SET[role] = True
    _role_idx[role] = 0


def next_llm_role(role: str, avoid: str | None = None) -> dict:
    """Очередная роль из списка (round-robin). `avoid` = "provider/model" —
    пропустить упавший узел, пока в списке есть живые альтернативы."""
    roles = llm_roles(role)
    if not roles:
        raise ValueError(f"нет ролей для {role!r}")
    n = len(roles)
    i = _role_idx.get(role, 0) % n
    _role_idx[role] = i + 1
    for off in range(n):
        cand = roles[(i + off) % n]
        if avoid is None or f"{cand.get('provider')}/{cand.get('model')}" != avoid:
            return cand
    return roles[i]


_settings_env = os.environ.get("ASSISTANT_SETTINGS")
SETTINGS_JSON = Path(_settings_env) if _settings_env else STATE / "settings.json"

# OmniRoute — локальный self-hosted LLM-шлюз (openai-совместимый /v1)
LLM_OMNIROUTE_BASE_URL = os.environ.get("LLM_OMNIROUTE_BASE_URL",
                                        "http://127.0.0.1:20128/v1")
LLM_OMNIROUTE_API_KEY = os.environ.get("LLM_OMNIROUTE_API_KEY", "")
LLM_OMNIROUTE_MODEL = os.environ.get("LLM_OMNIROUTE_MODEL", "auto")

# Мост exec можно выключить целиком (страница «Подключения»)
BRIDGE_EXEC_ENABLED = os.environ.get("BRIDGE_EXEC_ENABLED", "1").strip().lower() \
    in ("1", "true", "yes", "on")

# --- MCP-мост: проксирование вызова MCP-инструментов через сервер ----------
BRIDGE_MCP_ENABLED = os.environ.get("BRIDGE_MCP_ENABLED", "1").strip().lower() \
    in ("1", "true", "yes", "on")
BRIDGE_MCP_TIMEOUT_S = int(os.environ.get("BRIDGE_MCP_TIMEOUT_S", "60"))
# Конфиг MCP-серверов (формат claude: {"mcpServers": {name: {command, args, env}}}
# или {name: {url, headers}}). Порядок: ASSISTANT_MCP_CONFIG -> assistant/.mcp.json
# -> <репозиторий>/.mcp.json. Не найден — мост отвечает "mcp not configured".
def _resolve_mcp_config() -> Path | None:
    env_path = os.environ.get("ASSISTANT_MCP_CONFIG")
    if env_path:
        return Path(env_path)
    for cand in (ROOT / ".mcp.json", ROOT.parent / ".mcp.json"):
        if cand.exists():
            return cand
    return None


MCP_CONFIG = _resolve_mcp_config()
# Выключенные галочками в «Подключениях» MCP-серверы (state/settings.json →
# mcp.disabled). Пусто по умолчанию = включены все; мост /api/bridge/mcp отдаёт
# агентам только включённые. Обновляется apply_settings при каждой записи настроек.
MCP_DISABLED: set[str] = set()


def ensure_layout() -> None:
    for d in STATE_DIRS:
        d.mkdir(parents=True, exist_ok=True)


# --- Песочница --------------------------------------------------------------
# Headless-CLI (opencode/codex) пишут логи и читают конфиги в $HOME; в песочнице
# ИИ-агента это запрещено (EPERM) — дочерние процессы падают на первом же логе.
# Сервер, рождённый в песочнице, «жив», но не может исполнять задачи: цикл
# берёт задачу → мгновенный краш → attempts сгорают до блокировки. Пробу
# записи делаем один раз и честно выставляем в /api/health (sandboxed).
_SANDBOXED: bool | None = None


def is_sandboxed() -> bool:
    """True — запись в $HOME запрещена (процесс в песочнице агента):
    headless-агенты отсюда работать не могут, очередь разбирать нельзя."""
    global _SANDBOXED
    if _SANDBOXED is None:
        probe_dir = Path.home() / ".local" / "share" / "opencode" / "log"
        probe = probe_dir / ".rw-probe"
        try:
            probe_dir.mkdir(parents=True, exist_ok=True)
            with probe.open("a"):
                pass
            probe.unlink(missing_ok=True)
            _SANDBOXED = False
        except OSError:
            _SANDBOXED = True
    return _SANDBOXED


def llm_attr(provider: str, field: str) -> str:
    """Имя атрибута конфига для поля LLM-провайдера.

    Большинство провайдеров лежат в `LLM_<PROV>_<FIELD>`, а yandex (GigaChat) —
    легаси-имена без префикса (YANDEX_API_KEY и т.п.), их и читает llm.py.
    Одна точка правды: и запись (apply_settings), и чтение (settings/llm)
    идут через этот хелпер, чтобы панель сохраняла ТУДА, куда смотрят запросы.
    """
    if provider == "yandex":
        return {"base_url": "YANDEX_BASE_URL", "api_key": "YANDEX_API_KEY",
                "client_id": "YANDEX_CLIENT_ID",
                "client_secret": "YANDEX_CLIENT_SECRET",
                "model": "YANDEX_MODEL"}[field]
    if provider == "yandexgpt":
        # отдельное подключение настоящего Яндекса — свои префиксные имена
        # (YANDEXGPT_*), не путать с GigaChat.
        return "YANDEXGPT_" + field.upper()
    return f"LLM_{provider.upper()}_{field.upper()}"


def apply_settings(data: dict) -> None:
    """Накладывает state/settings.json на конфиг. Вызывается при старте (после
    .env) и каждой записью настроек; секреты остаются в памяти процесса."""
    llm_cfg = data.get("llm") or {}
    for prov, cfg in llm_cfg.items():
        mod = sys.modules[__name__]
        if cfg.get("base_url"):
            setattr(mod, llm_attr(prov, "base_url"), cfg["base_url"])
        if "api_key" in cfg:
            setattr(mod, llm_attr(prov, "api_key"), cfg["api_key"] or "")
        if "client_id" in cfg:
            setattr(mod, llm_attr(prov, "client_id"), cfg["client_id"] or "")
        if "client_secret" in cfg:
            setattr(mod, llm_attr(prov, "client_secret"),
                    cfg["client_secret"] or "")
        if cfg.get("model"):
            setattr(mod, llm_attr(prov, "model"), cfg["model"])
    for role in ("exec", "adviser"):
        rc = (data.get("roles") or {}).get(role)
        if not rc:
            continue
        # множественный выбор: roles.<role>.providers — список пар {provider, model}
        # (пустой список — явная очистка: «исполнители не выбраны»)
        if "providers" in rc:
            set_llm_roles(role, rc["providers"] or [])
        elif rc.get("provider"):
            set_llm_roles(role, [{"provider": rc["provider"],
                                  "model": rc.get("model", "")}])
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_PROVIDER",
                    rc["provider"])
        if rc.get("model"):
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_MODEL", rc["model"])
    if "mcp" in data:
        setattr(sys.modules[__name__], "MCP_DISABLED",
                {str(n) for n in ((data.get("mcp") or {}).get("disabled") or [])})
    ecfg = data.get("exec") or {}
    if "enabled" in ecfg:
        setattr(sys.modules[__name__], "BRIDGE_EXEC_ENABLED", bool(ecfg["enabled"]))
    if ecfg.get("max_timeout_s"):
        setattr(sys.modules[__name__], "BRIDGE_EXEC_MAX_TIMEOUT_S",
                int(ecfg["max_timeout_s"]))
    if ecfg.get("max_bytes"):
        setattr(sys.modules[__name__], "BRIDGE_EXEC_MAX_BYTES",
                int(ecfg["max_bytes"]))


def _load_settings() -> None:
    """Читает state/settings.json (секреты в памяти); битый файл — пропустить."""
    if not SETTINGS_JSON.exists():
        return
    try:
        data = json.loads(SETTINGS_JSON.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError, ValueError):
        return
    apply_settings(data)


_load_settings()
