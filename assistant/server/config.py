import json
import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent  # assistant/


EVAL_REPLAY = os.environ.get("ASSISTANT_EVAL_REPLAY", "0") == "1"
# Only the disposable demo process sets this after checking its private
# state directory. Normal replay cannot opt in through environment settings.
DEMO_FORMULA_SKILLS: frozenset[str] = frozenset()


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


if not EVAL_REPLAY and os.environ.get("ASSISTANT_NO_DOTENV", "0") != "1":
    _load_dotenv()

# Корень состояния: ASSISTANT_STATE_DIR позволяет поднять изолированный
# инстанс (E2E-тесты, эксперименты) без конфликта с рабочим state/.
# Все пути ниже вычисляются от STATE, поэтому переменная действует на весь
# каталог (задачи, аренды, skills, knowledge, settings.json, кэши).
_state_dir = os.environ.get("ASSISTANT_STATE_DIR", "")
STATE = Path(_state_dir).expanduser().absolute() if _state_dir else ROOT / "state"
TASKS = STATE / "tasks"
INBOX = STATE / "inbox"
KNOWLEDGE = STATE / "knowledge"
CONTEXT = STATE / "context"
META = STATE / "meta"
RUNTIME = STATE / "runtime"
LOGS = STATE / "logs"
AUDIT = LOGS / "audit"
DATABASES = STATE / "databases"
ASSISTANT_DB_DIR = DATABASES / "assistant"
MODELS = STATE / "models"
LEASES = STATE / "leases"  # аренды задач (мультиагентная координация)
SKILLS = STATE / "skills"  # типизированные задачи (навыки): skill.md + experience.md
RESULTS = STATE / "results"  # структурированные результаты задач (этап 03, T515)
ARTIFACTS = STATE / "artifacts"  # реестр артефактов с sha256 (этап 03, T515)
RESULT_BLOCKS = STATE / "result_blocks"  # интерактивные блоки чата (T1520)
CLAIMS = STATE / "claims"  # карта доказательств: claims задач (промпт 17/30, T1494)
COUNCILS = STATE / "councils"  # совет экспертов: прогоны AI Council (промпт 05/30, T1503)
UNCERTAINTY = STATE / "uncertainty"  # детектор неопределённости: элементы задач (промпт 18/30, T1495)
RESEARCH = STATE / "research"  # автоматический исследователь: ResearchRun (промпт 22/30, T1504)
RADAR = STATE / "radar"  # проактивный радар событий: сигналы/водяные знаки/метрики (промпт 03/30, T1502)
WORKSPACES = STATE / "workspaces"  # изолированные рабочие пространства задач с кодом (T516)
VOICE = STATE / "voice"  # голосовой конвейер: запросы VoiceRequest (промпт 13/30, T1512)
DIGESTS = STATE / "digests"  # умные дайджесты: settings/runs/watermark (промпт 12/30, T1508)
OPTIMIZATION = STATE / "optimization"  # ревизор ненужной работы: WasteFinding/decisions (промпт 29/30, T1515)
MEETINGS = STATE / "meetings"  # протоколы встреч: MeetingRecord/Minutes (промпт 10/30, T1511)
ATTENTION = STATE / "attention"  # центр «Нужен ты»: решения и snooze пунктов (промпт 09/30, T1505)
DAY_PLANS = STATE / "day-plans"  # автопланировщик дня: DailyPlan (промпт 14/30, T1510)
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

# Решение владельца (17.11, T1058): если цикл агента стоит в probe-простое
# (пинг CLI падает, agent-loop.sh бэкоффится) дольше этого порога, его
# runner-задачи может снять другой работоспособный агент — иначе ночные
# сбои o3-шлюза держали задачи runner: claude в ожидании до утра.
PROBE_STALL_TAKEOVER_S = int(os.environ.get(
    "ASSISTANT_PROBE_STALL_TAKEOVER_S", str(2 * 3600)))

# Разовый алерт о probe-шторме (2026-11-25-T1418): простой очереди из-за
# probe-бэкоффа невидим в health (loop_alive=True, задачи не берутся часами).
# Шторм = непрерывный probe-простой любого агента дольше ALERT_AFTER_S;
# уведомление владельцу — не чаще раза в ALERT_COOLDOWN_S (маркер в runtime),
# проверка супервизором раз в CHECK_INTERVAL_S (0 отключает цикл — гейт
# старта в main.py, как у BACKUP_INTERVAL_S и LLM_PROBE_INTERVAL_S).
PROBE_STORM_ALERT_AFTER_S = int(os.environ.get(
    "ASSISTANT_PROBE_STORM_ALERT_AFTER_S", str(30 * 60)))
PROBE_STORM_ALERT_COOLDOWN_S = int(os.environ.get(
    "ASSISTANT_PROBE_STORM_ALERT_COOLDOWN_S", str(4 * 3600)))
PROBE_STORM_CHECK_INTERVAL_S = int(os.environ.get(
    "ASSISTANT_PROBE_STORM_CHECK_INTERVAL_S", "300"))

# Разовый алерт о дисковом давлении (21.11 и 18.12: забитый том ронял sqlite
# и ручки 500-м, окно Errno 28 длилось часами, пока владелец не освободил
# место). Алерт при свободном месте на томе STATE меньше ALERT_FREE_GB;
# уведомление — не чаще раза в ALERT_COOLDOWN_S (маркер в runtime),
# проверка супервизором раз в CHECK_INTERVAL_S (0 отключает цикл).
DISK_ALERT_FREE_GB = float(os.environ.get("ASSISTANT_DISK_ALERT_FREE_GB", "15"))
DISK_ALERT_COOLDOWN_S = int(os.environ.get(
    "ASSISTANT_DISK_ALERT_COOLDOWN_S", str(6 * 3600)))
DISK_ALERT_CHECK_INTERVAL_S = int(os.environ.get(
    "ASSISTANT_DISK_ALERT_CHECK_INTERVAL_S", "300"))

# --- Мультиагентный оркестратор ------------------------------------------
# Динамическое распределение: очередь выбирает не «первую попавшуюся» задачу,
# а задачу с учётом приоритета, прогноза успешности и истории агента.
ORCHESTRATOR_ENABLED = os.environ.get("ASSISTANT_ORCHESTRATOR", "1") \
    .strip().lower() in ("1", "true", "yes", "on")
AGENT_MAX_REPLICAS = int(os.environ.get("ASSISTANT_AGENT_MAX_REPLICAS", "3"))
AGENT_SCALE_UP_QUEUE = int(os.environ.get("ASSISTANT_AGENT_SCALE_UP_QUEUE", "3"))
# 2-й допслот (третий всего) — только при большом наплыве (предложение
# анализа 07.11: «3-й слот при open>15»; T558: 4 слота при 25 open не хватило)
AGENT_SCALE_UP_QUEUE_2 = int(os.environ.get("ASSISTANT_AGENT_SCALE_UP_QUEUE_2", "15"))
AGENT_SCALE_DOWN_IDLE_S = int(os.environ.get("ASSISTANT_AGENT_SCALE_DOWN_IDLE_S", "300"))
AGENT_AUTOSCALE_ENABLED = os.environ.get("ASSISTANT_AGENT_AUTOSCALE", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Workflow Engine (Фаза 3, T384) --------------------------------------
# Многоагентные workflow (workflow.json в навыке: этапы с типами
# agent/tool/approval/gate, deps, run_if). Выключен -> навык запускается
# как одиночная задача (текущее поведение).
WORKFLOW_ENABLED = os.environ.get("ASSISTANT_WORKFLOW_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# Опциональный MCP-конфиг для headless-запусков агента (изоляция профиля).
# Если не задан — headless наследует глобальный конфиг пользователя.
_AGENT_MCP = os.environ.get("ASSISTANT_MCP_CONFIG")
AGENT_MCP_CONFIG: Path | None = Path(_AGENT_MCP) if _AGENT_MCP else None
KNOWLEDGE_ENGINE_ENABLED = os.environ.get("ASSISTANT_KNOWLEDGE_ENABLED", "1") \
    != "0"

# --- Contacts / Relationship Context (промпт 11/30, T1509) -------------------
# Контекстная карточка контакта. Выключение флага скрывает API и UI-раздел
# (откат без удаления данных state/contacts/).
CONTACTS_ENABLED = os.environ.get("ASSISTANT_CONTACTS_ENABLED", "1") != "0"
COMMITMENTS_ENABLED = os.environ.get("ASSISTANT_COMMITMENTS_ENABLED", "1") != "0"  # диспетчер обязательств (промпт 07/30, T1506)
INBOX_ENABLED = os.environ.get("ASSISTANT_INBOX_ENABLED", "1") != "0"  # универсальный inbox (промпт 08/30, T1507)
# --- Внешние AI-команды (промпт 25/30, T1522) --------------------------------
# Реестр внешних агентных служб и делегирование задач. По решению владельца
# (30.11, вариант 1) — локальный MVP с mock-провайдером: флаг по умолчанию
# ВЫКЛЮЧЕН, реальных внешних запросов нет (исполняется только mock).
EXTERNAL_AGENTS_ENABLED = os.environ.get("ASSISTANT_EXTERNAL_AGENTS_ENABLED", "0") == "1"
# Факт старше этого срока (дней) без подтверждения помечается stale.
CONTACTS_FACT_TTL_DAYS = int(os.environ.get("ASSISTANT_CONTACTS_FACT_TTL_DAYS",
                                            "90"))

# --- Живая карта проектов (промпт 23/30, T1519) ------------------------------
# Навигационная карта связей task/skill/knowledge/decision/service/code_ref.
# Выключение флага скрывает API и UI-панель (откат без удаления данных).
GRAPH = STATE / "indexes" / "graph"  # ручные рёбра карты (edges.json); производные рёбра не хранятся
GRAPH_ENABLED = os.environ.get("ASSISTANT_GRAPH_ENABLED", "1") != "0"

# --- Quality Engine (Фаза 6, T384) ----------------------------------------
# Проверки качества этапов (quality[]: script/human/agent, статусы
# passed|failed|needs_rework|blocked|inconclusive, evidence, rework-циклы
# с пределом max_rework). Выключен -> проверки не добавляются и автоматика
# не запускается, чтение работает.
QUALITY_ENABLED = os.environ.get("ASSISTANT_QUALITY_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Evaluation & Improvement (Фаза 9, T384) ------------------------------
# Метрики навыков (runs.jsonl + задачи) и эталонный набор (evals.jsonl).
# Выключен -> запуск эталонов даёт 403, метрики (чтение) работают.
EVALS_ENABLED = os.environ.get("ASSISTANT_EVALS_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Фабрика тестов (фича 28/30, T1518) ------------------------------------
# Генерация/прогон/приёмка тестов по диффу задачи. Выключен -> suggest/run/
# accept/gate дают 403, чтение отчёта работает.
TEST_FACTORY_ENABLED = os.environ.get("ASSISTANT_TEST_FACTORY_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Воспроизводитель ошибок (фича 27/30, T1517) ----------------------------
# Превращение бага/инцидента в безопасный воспроизводимый тест: worktree-прогон
# до/после фикса. Выключен -> create/reproduce/verify дают 403, чтение работает.
BUG_REPRODUCER_ENABLED = os.environ.get("ASSISTANT_BUG_REPRODUCER_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Self-Improvement Engine (§36, T384, проход 15) ------------------------
# Управляемое улучшение навыков: анализ фактов запусков -> предложения
# улучшений (improvements.jsonl), применение — только по решению владельца.
# Выключен -> анализ/решения дают 403, чтение предложений работает.
IMPROVE_ENABLED = os.environ.get("ASSISTANT_IMPROVE_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# --- Кросс-агентное ревью (T727, решение владельца 12.11) ------------------
# При release done подходящей задачи (research/audit, таблицы/цифры в
# result, importance high+) сервер создаёт задачу независимого ревью
# другому агенту очереди (server/review.py). Выключен -> release не
# порождает задач-ревью.
REVIEW_ENABLED = os.environ.get("ASSISTANT_REVIEW_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")

# Сторож дедлока ревью (инцидент 07.12, T3349): задача-ревью лежит open,
# а проверяемая висит в review (ревьюер пинован на агента, чей слот занят
# родителем, ждущим это же ревью). Через UNPIN снимаем пин runner (ревью
# может взять любой включённый агент), через FINAL финализируем результат
# проверяемой задачи как completed_unverified — цепочка не висит вечно.
REVIEW_STALL_UNPIN_S = int(os.environ.get("ASSISTANT_REVIEW_STALL_UNPIN_S", "900"))
REVIEW_STALL_FINAL_S = int(os.environ.get("ASSISTANT_REVIEW_STALL_FINAL_S", "3600"))

# Умные дайджесты (промпт 12/30, T1508): фоновый цикл утренней сборки+
# доставки; send_enabled в настройках дайджеста управляет prod-рассылкой.
DIGESTS_ENABLED = os.environ.get("ASSISTANT_DIGESTS_ENABLED", "1") \
    .strip().lower() in ("1", "true", "yes", "on")
DIGEST_POLL_S = int(os.environ.get("ASSISTANT_DIGEST_POLL_S", "60"))

STATE_DIRS = [STATE, TASKS, INBOX, KNOWLEDGE, CONTEXT, META, RUNTIME, LEASES, SKILLS, RESULTS, ARTIFACTS, RESULT_BLOCKS, CLAIMS, COUNCILS, RESEARCH, UNCERTAINTY, RADAR, WORKSPACES, VOICE, DIGESTS, OPTIMIZATION, MEETINGS, DAY_PLANS, AGENT_DIR, ATTENTION, GRAPH]

# --- Автономный движок и хаб инструментов (v2) ---------------------------
# Исполнитель и советник — разные модели/провайдеры.
_REMOVED_LLM_PROVIDERS = {"yandex", "yandexgpt", "pollinations", "omniroute"}

LLM_EXEC_PROVIDER = os.environ.get("LLM_EXEC_PROVIDER", "anthropic")
if LLM_EXEC_PROVIDER.strip().lower() in _REMOVED_LLM_PROVIDERS:
    LLM_EXEC_PROVIDER = "anthropic"
LLM_EXEC_MODEL = os.environ.get("LLM_EXEC_MODEL", "claude-sonnet-5-5")
# T499 (уточнение владельца): дефолтного советника больше нет. Пустая роль =
# «советника нет» — тогда «Распараллелить» честно уходит в фолбэк-разбиение,
# а не дёргает выключенного ollama (инцидент 06.11: владелец ничего не выбирал,
# но fallback подставлял ollama/qwen2.5:7b).
LLM_ADVISER_PROVIDER = os.environ.get("LLM_ADVISER_PROVIDER", "")
if LLM_ADVISER_PROVIDER.strip().lower() in _REMOVED_LLM_PROVIDERS:
    LLM_ADVISER_PROVIDER = ""
# T716 (11.11.2026): дефолт только для случая, когда провайдер задан через env,
# а модель — нет; qwen2.5:7b в ollama отсутствовала (HTTP 404) — заменена на
# фактически установленную и проверенную пробой модель.
LLM_ADVISER_MODEL = os.environ.get("LLM_ADVISER_MODEL", "deepseek-r1:7b")
LLM_MAX_STEPS = int(os.environ.get("LLM_MAX_STEPS", "20"))
LLM_TIMEOUT_S = int(os.environ.get("LLM_TIMEOUT_S", "600"))
# HTTP-таймаут запроса к провайдеру (раньше 120 c был захардкожен в llm.py)
LLM_HTTP_TIMEOUT_S = int(os.environ.get("LLM_HTTP_TIMEOUT_S", "120"))
# Обратный зонд исключённых моделей (T699): раз в сколько секунд дешёвый
# llm.probe() по каждой паре, исключённой circuit breaker'ом; 0 — выключить.
LLM_PROBE_INTERVAL_S = int(os.environ.get("LLM_PROBE_INTERVAL_S", "180"))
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
# Глобально отключённые провайдеры (T452): settings.json llm.disabled.
# Проверяется в llm.chat() — закрывает и прямые вызовы через /api/bridge/llm,
# которые раньше обходили настройки ролей и будили локальную ollama.
LLM_DISABLED: set[str] = set()
# --- Прямые подключения LLM (отдельные провайдеры) ---
# groq/cerebras/gemini/openrouter — OpenAI-совместимые; ключи задаются в
# панели «Подключения» или окружении.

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
    "BRIDGE_FETCH_DNS_PRIVATE_CHECK", "1").strip().lower() in (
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
CACHE_DB = ASSISTANT_DB_DIR / "cache.db"
CACHE_DEFAULT_TTL_S = int(os.environ.get("ASSISTANT_CACHE_TTL_S", "900"))
CACHE_MAX_ENTRIES = int(os.environ.get("ASSISTANT_CACHE_MAX_ENTRIES", "5000"))
LEARNING_DB = MODELS / "learning.json"
# Обучение на действиях владельца (P1-04, T1513): правила предпочтений.
# Фича-флаг: 1 = включено (по умолчанию), 0 = захват и применение выключены.
PREFERENCES_DB = STATE / "meta" / "preferences.json"
PREFERENCES_ENABLED = os.environ.get("ASSISTANT_PREFERENCES", "1") == "1"
# Фабрика навыков (P1-06, промпт 06/30, задача T1514): предложения новых
# навыков из повторяемых выполненных задач. Минимум похожих done-задач,
# чтобы считать процесс повторяемым.
SKILL_FACTORY_DB = STATE / "meta" / "skill_opportunities.json"
SKILL_FACTORY_ENABLED = os.environ.get("ASSISTANT_SKILL_FACTORY", "1") == "1"
SKILL_FACTORY_MIN_CLUSTER = int(
    os.environ.get("ASSISTANT_SKILL_FACTORY_MIN", "3"))
BACKUPS_DIR = STATE / "backups"
BACKUP_INTERVAL_S = int(os.environ.get("ASSISTANT_BACKUP_INTERVAL_S", "21600"))
BACKUP_KEEP = int(os.environ.get("ASSISTANT_BACKUP_KEEP", "12"))
# Долгосрочный ярус (T514, этап 02.5): поверх краткосрочных BACKUP_KEEP копий
# храним ещё по одной копии за каждый из последних BACKUP_KEEP_DAILY дней —
# окно восстановления расширяется с ~3 суток до ~2 недель без роста хранилища.
BACKUP_KEEP_DAILY = int(os.environ.get("ASSISTANT_BACKUP_KEEP_DAILY", "14"))
# Жёсткий потолок суммарного размера каталога бэкапов (T619): при превышении
# prune() удаляет самые старые копии вне ярусов KEEP/KEEP_DAILY. 0 — без лимита.
BACKUP_MAX_TOTAL_GB = float(os.environ.get("ASSISTANT_BACKUP_MAX_TOTAL_GB", "3"))
# Минимальный разумный размер архива состояния (T619): «пустой» архив —
# 61-байтовый tar.gz без содержимого. Порог консервативный (128 Б): даже
# крошечный test-state даёт 300+ Б, а пустой tar.gz не дотягивает никогда.
BACKUP_MIN_BYTES = int(os.environ.get("ASSISTANT_BACKUP_MIN_BYTES", "128"))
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
    # T499: пустой fallback-провайдер = советник не настроен (роль без пар)
    if not (LLM_ADVISER_PROVIDER or "").strip():
        return []
    return [{"provider": LLM_ADVISER_PROVIDER, "model": LLM_ADVISER_MODEL}]


def enabled_llm_roles(role: str) -> list[dict]:
    """Роли с учётом llm.disabled (T499): настроенный, но выключенный
    владельцем провайдер готовым не считается — к нему обращаться нельзя
    (T496: если доступных советников в настройках нет, LLM не дёргаем)."""
    disabled = globals().get("LLM_DISABLED") or set()
    return [r for r in llm_roles(role)
            if str(r.get("provider") or "").strip().lower() not in disabled]


def set_llm_roles(role: str, roles: list[dict]) -> None:
    norm = [{"provider": str(r.get("provider") or "").strip(),
             "model": str(r.get("model") or "").strip()}
            for r in roles if (r.get("provider") or "").strip()
            and str(r.get("provider") or "").strip().lower()
            not in _REMOVED_LLM_PROVIDERS]
    _ROLE_PROVIDERS[role] = norm
    _ROLE_SET[role] = True
    _role_idx[role] = 0


def next_llm_role(role: str, avoid: str | None = None) -> dict:
    """Очередная роль из списка (round-robin). `avoid` = "provider/model" —
    пропустить упавший узел, пока в списке есть живые альтернативы."""
    # T499: выключенный владельцем провайдер ролью не считается
    roles = enabled_llm_roles(role)
    if not roles:
        raise ValueError(f"нет доступных ролей для {role!r}")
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

# Мост exec можно выключить целиком (страница «Подключения»)
BRIDGE_EXEC_ENABLED = os.environ.get("BRIDGE_EXEC_ENABLED", "1").strip().lower() \
    in ("1", "true", "yes", "on")

# --- MCP-мост: проксирование вызова MCP-инструментов через сервер ----------
BRIDGE_MCP_ENABLED = os.environ.get("BRIDGE_MCP_ENABLED", "1").strip().lower() \
    in ("1", "true", "yes", "on")
BRIDGE_MCP_TIMEOUT_S = int(os.environ.get("BRIDGE_MCP_TIMEOUT_S", "60"))
# Таймаут handshake (initialize) stdio-MCP: npx-серверы при холодном старте
# (ре-резолюция @latest в registry) живут до ~70 с — 15 с по умолчанию давали
# гарантированный 502 (T451, 490x502 за 05.11).
BRIDGE_MCP_INIT_TIMEOUT_S = int(os.environ.get("BRIDGE_MCP_INIT_TIMEOUT_S", "90"))
BRIDGE_MCP_RETRY_BACKOFF_S = float(os.environ.get("BRIDGE_MCP_RETRY_BACKOFF_S", "2"))
BRIDGE_MCP_RETRY_MAX_BACKOFF_S = float(os.environ.get("BRIDGE_MCP_RETRY_MAX_BACKOFF_S", "60"))

# --- Policy Engine (этап 01, T513): server/policy.py ------------------------
# Режим: enforce (нарушение = 403) | audit (лог + исполнение) | permissive.
# POLICY_UNATTRIBUTED_EXEC=1 — compat-период: exec без атрибуции исполняется,
# но каждое такое исполнение падает в audit как policy.violation; после
# обновления шаблонов агентов владелец ставит 0 — прямой вызов без аренды
# отклоняется. Управление: state/settings.json → policy (mode,
# unattributed_exec, mcp_block) или переменные окружения.
POLICY_MODE = os.environ.get("ASSISTANT_POLICY_MODE", "enforce").strip().lower()
POLICY_UNATTRIBUTED_EXEC = os.environ.get(
    "ASSISTANT_POLICY_UNATTRIBUTED_EXEC", "1").strip().lower()
POLICY_MCP_BLOCK: list = []
# Гранты владельца (assistant-007, T742): destructive/публикации MCP
# требуют заранее данного владельцем разрешения (confirm агента сам по
# себе — не согласие). off — выключено; audit — теневой режим (нарушения
# пишутся в audit-журнал, работа не блокируется); enforce — отказ.
POLICY_GRANTS_MODE = os.environ.get(
    "ASSISTANT_POLICY_GRANTS_MODE", "audit").strip().lower()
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
    from server import data_layout
    data_layout.ensure_directories(STATE)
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

    Значения хранятся в `LLM_<PROV>_<FIELD>`. Одна точка правды для записи
    (apply_settings) и чтения (settings/llm).
    """
    return f"LLM_{provider.upper()}_{field.upper()}"


def apply_settings(data: dict) -> None:
    """Накладывает state/settings.json на конфиг. Вызывается при старте (после
    .env) и каждой записью настроек; секреты остаются в памяти процесса."""
    llm_cfg = data.get("llm") or {}
    disabled = llm_cfg.get("disabled")
    setattr(sys.modules[__name__], "LLM_DISABLED",
            {str(x).strip().lower() for x in disabled}
            if isinstance(disabled, list) else set())
    for prov, cfg in llm_cfg.items():
        if prov == "disabled":
            continue
        if str(prov).strip().lower() in _REMOVED_LLM_PROVIDERS:
            continue
        mod = sys.modules[__name__]
        if cfg.get("base_url"):
            setattr(mod, llm_attr(prov, "base_url"), cfg["base_url"])
        if "api_key" in cfg:
            setattr(mod, llm_attr(prov, "api_key"), cfg["api_key"] or "")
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
            if str(rc["provider"]).strip().lower() in _REMOVED_LLM_PROVIDERS:
                set_llm_roles(role, [])
                continue
            set_llm_roles(role, [{"provider": rc["provider"],
                                  "model": rc.get("model", "")}])
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_PROVIDER",
                    rc["provider"])
        if rc.get("model"):
            setattr(sys.modules[__name__], f"LLM_{role.upper()}_MODEL", rc["model"])
    if "mcp" in data:
        setattr(sys.modules[__name__], "MCP_DISABLED",
                {str(n) for n in ((data.get("mcp") or {}).get("disabled") or [])})
    pcfg = data.get("policy") or {}
    if pcfg.get("mode"):
        setattr(sys.modules[__name__], "POLICY_MODE",
                str(pcfg["mode"]).strip().lower())
    if "unattributed_exec" in pcfg:
        setattr(sys.modules[__name__], "POLICY_UNATTRIBUTED_EXEC",
                "1" if pcfg["unattributed_exec"] else "0")
    if "mcp_block" in pcfg:
        setattr(sys.modules[__name__], "POLICY_MCP_BLOCK",
                [str(x) for x in (pcfg.get("mcp_block") or [])])
    if pcfg.get("grants_mode"):
        setattr(sys.modules[__name__], "POLICY_GRANTS_MODE",
                str(pcfg["grants_mode"]).strip().lower())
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
