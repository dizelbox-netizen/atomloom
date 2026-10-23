# Личный ИИ-ассистент — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Рабочий локальный личный ассистент: веб-морда (текст/голос/файлы) + очередь задач в текстовых файлах + решение задач ИИ-агентом (headless Claude Code) с живым стримом прогресса + фоновый сбор нового из Чатзона/jit.

**Architecture:** Python-бэкенд (FastAPI) — тонкая обвязка поверх текстового хранилища `state/` (markdown). Мозг — агент: на каждую операцию бэкенд запускает `claude -p` в cwd проекта, стримит его лог в UI через WebSocket. Фронт — Vite + React + TS + Tailwind, отдаётся бэкендом как статика.

**Tech Stack:** Python 3.11+ (uv), FastAPI, uvicorn, pytest (+ httpx для TestClient); Node 24, Vite, React 18, TypeScript, Tailwind 4; headless-инструмент `claude` (CLI Claude Code из PATH пользователя).

**Spec:** `assistant/docs/superpowers/specs/2026-10-16-assistant-design.md`

## Global Constraints

- **git-коммиты не выполнять нигде в этом плане** — пользователь явно запретил («пока не коммитим ничего»). Каждый шаг «Commit» заменён на «Checkpoint»: убедиться, что тесты зелёные / сборка проходит, и зафиксировать состояние. `git add`/`git commit`/`git push` — не вызывать.
- Всё создаётся только внутри `/Users/edudorov/go/src/gitlab.ozon.ru/oms/go/soft/assistant/`. За пределами этой папки — ничего не менять.
- Хранилище — текстовые `.md`-файлы с подкаталогами в `state/`; никаких БД.
- Мозг — headless `claude` из PATH; его настройки и MCP наследуются из профиля. Секреты в код не класть.
- Внешние действия агента (отправка в Чатзон, коммиты, запись в чужие системы) — только если задача прямо это поручает.
- Язык интерфейса и ответов ассистента — русский (кроме имён, кода и идентификаторов).
- Таймаут агента по умолчанию — 900 с; параллельно одну задачу выполняет только один агент (runtime-лок).

## Review Focus

Сценарии, которые спека не оговорила явно, но с которыми столкнётся реальный пользователь (проверяются в тестах соответствующей задачи):

- **Дубль ввода**: та же формулировка (или текст + те же файлы) отправлена дважды подряд — не должна создавать вторую копию задачи, должен вернуться `duplicate_of` на первую (Task 2, `test_duplicate_detection`).
- **Повторный запуск занятой задачи**: кнопка «решать» при живом агенте — отказ с внятным текстом, а не дубль процесса (Task 4, `test_run_agent_is_idempotent`).
- **Зависший агент**: процесс не завершился за таймаут — задача не помечается `done`, появляется отметка «таймаут», повторный запуск возможен (Task 4, `test_run_agent_timeout`).
- **Баланс скобок/кавычек в промпте**: тело задачи пользователя содержит произвольный текст — никогда не ломает запуск агента (промпт передаётся аргументом через Popen-list, без шелла; Task 4, `test_prompt_embedded`).
- **Пустая/мусорная семантика**: text из одного пробела, папки с приоритетом из non-frontmatter-файла — обрабатываются без сбоя (Task 2 `test_create_task_blank_text`, Task 3 `test_score_unknown`).

---

### Task 1: Каркас проекта + конфиг + тест-инфраструктура

**Files:**
- Create: `assistant/pyproject.toml`
- Create: `assistant/server/__init__.py`
- Create: `assistant/server/config.py`
- Create: `assistant/tests/__init__.py`
- Create: `assistant/tests/test_config.py`
- Create: `.gitignore` (в `assistant/`)
- Create: каталоги `state/{tasks,inbox,knowledge,context,meta,runtime}` с `.gitkeep` (runtime без `.gitkeep` — gitignore)

**Interfaces:**
- Consumes: — (первая задача)
- Produces: `config.ROOT`, `config.STATE`, `config.TASKS`, `config.INBOX`, `config.KNOWLEDGE`, `config.CONTEXT`, `config.META`, `config.RUNTIME`, `config.AGENT_DIR`, `config.WEB_DIST`, `config.HOST`, `config.PORT`, `config.CLAUDE_BIN`, `config.AGENT_TIMEOUT_S` — все типа `Path` (кроме скалярных). Все модули ниже берут пути из `config` **динамически** (`config.TASKS` на месте вызова), чтобы тесты могли `monkeypatch.setattr(config, "TASKS", tmp)`. Также `config.ensure_layout()` — создаёт state-каталоги, не бросая при существовании.

- [ ] **Step 1: pyproject.toml**

```toml
[project]
name = "assistant"
version = "0.1.0"
description = "Личный ИИ-ассистент: задачи, знания, веб-морда"
requires-python = ">=3.11"
dependencies = [
  "fastapi>=0.115",
  "uvicorn[standard]>=0.30",
]

[dependency-groups]
dev = ["pytest>=8", "httpx>=0.27"]

[tool.pytest.ini_options]
testpaths = ["tests"]
```

- [ ] **Step 2: server/config.py**

```python
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent  # assistant/
STATE = ROOT / "state"
TASKS = STATE / "tasks"
INBOX = STATE / "inbox"
KNOWLEDGE = STATE / "knowledge"
CONTEXT = STATE / "context"
META = STATE / "meta"
RUNTIME = STATE / "runtime"
AGENT_DIR = ROOT / "agent"
AGENT_SYSTEM = AGENT_DIR / "system.md"
AGENT_SOLVE = AGENT_DIR / "solve.md"
AGENT_HARVEST = AGENT_DIR / "harvest.md"
WEB_DIST = ROOT / "web" / "dist"

HOST = "127.0.0.1"
PORT = 8700
CLAUDE_BIN = "claude"          # исполняемый CLI Claude Code, из PATH
AGENT_TIMEOUT_S = 900          # таймаут агента по умолчанию, сек
STATE_DIRS = [STATE, TASKS, INBOX, KNOWLEDGE, CONTEXT, META, RUNTIME, AGENT_DIR]


def ensure_layout() -> None:
    for d in STATE_DIRS:
        d.mkdir(parents=True, exist_ok=True)
```

- [ ] **Step 3: server/__init__.py и tests/__init__.py** — пустые файлы (маркеры пакетов).

- [ ] **Step 4: .gitignore (assistant/)**

```
__pycache__/
*.pyc
.venv/
node_modules/
web/dist/
state/runtime/
state/meta/*.json
.DS_Store
```

- [ ] **Step 5: Написать падающий тест config**

`tests/test_config.py`:

```python
from pathlib import Path
import pytest
import config


def test_ensure_layout_creates_state_dirs(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "TASKS", tmp_path / "state" / "tasks")
    config.STATE_DIRS = [config.STATE, config.TASKS]
    config.ensure_layout()
    assert (tmp_path / "state" / "tasks").is_dir()


def test_ensure_layout_idempotent(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    config.STATE_DIRS = [config.STATE]
    config.ensure_layout()
    config.ensure_layout()  # не должно падать
    assert (tmp_path / "state").is_dir()
```

- [ ] **Step 6: Прогнать тест — убедиться, что падает** (модуль `config` не существует)

Run: `uv run pytest tests/test_config.py -v` (из `assistant/`)
Expected: кол-лекция ошибок `ModuleNotFoundError: No module named 'config'`

- [ ] **Step 7: Связать пакеты и прогнать**

Так как тесты импортируют `server.config` как `config`, проще объявить пакет-псевдоним: в `pyproject.toml` добавить в `[tool.pytest.ini_options]` `pythonpath = ["server"]`, а внутри тестов импортировать `from server import config` — но по коду ниже используется именно `import config`. Чтобы не плодить путаницу, фиксируем: во всех будущих модулях и импортах используется **`from server import config`**, а в тестах — `from server import config`. Приведём тест выше к этому виду: заменим `import config` на `from server import config`, а `monkeypatch.setattr(config, ...)` остаётся тем же (атрибуты модуля `config`).

Итоговая правка в `tests/test_config.py` (заголовок файла):

```python
from server import config
```

и все `config.` обращения без изменений.

- [ ] **Step 8: Прогнать тесты — зелёные**

Run: `uv sync --dev && uv run pytest -v`
Expected: 2 passed. Создать каталоги state через `uv run python -c "from server import config; config.ensure_layout()"`.

- [ ] **Checkpoint:** тесты зелёные, структура `assistant/{server,tests,state/*}` на месте. Коммит НЕ выполняется (запрет пользователя).

---

### Task 2: Хранилище задач (server/store.py)

**Files:**
- Create: `server/store.py`
- Create: `tests/test_store.py`

**Interfaces:**
- Consumes: `config.TASKS`, `config.INBOX`, `config.META`, `config.RUNTIME` (динамически).
- Produces:
  - `store.now_iso() -> str` (UTC ISO, секунды)
  - `store.next_task_id() -> str` (`YYYY-MM-DD-T###`, счётчик в `meta/task_counter.json`; отсчёт на дату)
  - `store.content_hash(text: str, attachments: list[str] | None) -> str` (sha256 по нормализованному тексту + отсортированным путям файлов)
  - `store.find_duplicate(text, attachments) -> str | None` (по `meta/dupes.json`)
  - `store.create_task(*, text, attachments=None, source="web", importance="normal", tags=None, context_links=None, priority=None) -> dict` — возвращает карточку `{"id","status","priority","importance","tags","source","created","updated","text","body","attachments","duplicate_of":optional}`. При дубле возвращает `duplicate_of` и НЕ создаёт файл.
  - `store.read_task(task_id) -> dict | None` — карточка + `body` (секции «Что нужно сделать») + `log` (runtime-лог, если есть).
  - `store.list_tasks(status=None, tag=None, q=None) -> list[dict]` — сортировка по `priority` desc, затем created asc.
  - `store.update_task(task_id, **fields) -> dict` — обновляет скалярные поля frontmatter и writes.
  - `store.append_log(task_id, line: str) -> None`
  - `store.read_log(task_id) -> str`
  - `store.merge_log(task_id) -> None` — переносит runtime-лог в секцию «Журнал» файла задачи, удаляет runtime-лог.
  - `store.save_inbox_attachment(filename: str, data: bytes) -> str` — относительный путь `inbox/<date>-<slug>-<filename>`, пишет в `config.INBOX`.
  - `store.read_knowledge() -> list[dict]`, `store.read_context() -> list[dict]`, `store.read_context_file(rel: str) -> str` — для Task 5/9 UI.
  - `store.harvest_state() -> dict`, `store.set_harvest_state(data: dict) -> None` — `meta/harvest-state.json`.

**Frontmatter-формат задачи (файл `state/tasks/YYYY-MM-DD-T###.md`):**

```markdown
---
id: 2026-10-16-T001
status: open
priority: 3.4
importance: normal
tags: []
context_links: []
attachments: []
source: web
owner: agent
created: 2026-10-16T10:00:00
updated: 2026-10-16T10:00:00
---
## Что нужно сделать

<текст задачи>

## Журнал

<дописяные строки агента>
```

Парсинг frontmatter реализуем функций `_parse_frontmatter(text) -> tuple[dict, str]` (тело без первых `---`), `_dump_task(meta: dict, body: str) -> str`. Списки записываются JSON-стилем `["a","b"]`, числа/булевы — как есть, строки — `значение` без кавычек кроме случаев со спецсимволами (экранируем простой заменой; загрузка — `ast.literal_eval` по типу поля, в fallback — raw string).

- [ ] **Step 1: Падающий тест — создание и чтение задачи**

```python
def test_create_and_read_task(tmp_path, monkeypatch):
    from server import config, store
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    t = store.create_task(text="Ответить Оле в чатзоне", source="voice", importance="high", tags=["чатзон"])
    assert t["status"] == "open"
    assert t["id"].endswith("-T001") or "-T1" in t["id"]
    r = store.read_task(t["id"])
    assert r["body"] == "Ответить Оле в чатзоне"
    assert r["importance"] == "high"
    assert (tmp_path / "tasks" / f"{t['id']}.md").exists()
```

- [ ] **Step 2: Прогнать — убедиться, что падает** (`No module named 'server.store'`).

- [ ] **Step 3: Реализовать store.py**

```python
import ast
import hashlib
import json
import re
import shutil
from datetime import datetime, timezone
from pathlib import Path

from server import config


def now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def _today_str() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%d")


def next_task_id() -> str:
    config.META.mkdir(parents=True, exist_ok=True)
    cpath = config.META / "task_counter.json"
    day = _today_str()
    data = {"date": day, "count": 0}
    if cpath.exists():
        try:
            data = json.loads(cpath.read_text())
        except (json.JSONDecodeError, OSError):
            data = {"date": day, "count": 0}
    if data.get("date") != day:
        data = {"date": day, "count": 0}
    data["count"] += 1
    cpath.write_text(json.dumps(data, ensure_ascii=False))
    return f"{day}-T{data['count']:03d}"


def content_hash(text: str, attachments: list[str] | None = None) -> str:
    norm = " ".join(text.split()).lower()
    parts = [norm] + sorted(attachments or [])
    return hashlib.sha256("\n".join(parts).encode("utf-8")).hexdigest()


def _dupes_path() -> Path:
    config.META.mkdir(parents=True, exist_ok=True)
    return config.META / "dupes.json"


def find_duplicate(text: str, attachments: list[str] | None) -> str | None:
    try:
        data = json.loads(_dupes_path().read_text())
    except (OSError, json.JSONDecodeError):
        return None
    return data.get(content_hash(text, attachments))


def _record_dupe(text: str, attachments: list[str] | None, task_id: str) -> None:
    data = {}
    p = _dupes_path()
    if p.exists():
        try:
            data = json.loads(p.read_text())
        except (json.JSONDecodeError, OSError):
            data = {}
    data[content_hash(text, attachments)] = task_id
    p.write_text(json.dumps(data, ensure_ascii=False, indent=2))
```

(продолжение — парсер, create/read/list/update, логи, вложения — в шаге ниже)

- [ ] **Step 4: Парсер и сериализация frontmatter + create/read**

```python
def _parse_frontmatter(text: str) -> tuple[dict, str]:
    meta: dict = {}
    if not text.startswith("---"):
        return meta, text
    end = text.find("---", 3)
    if end == -1:
        return meta, text
    for line in text[3:end].strip().splitlines():
        if ":" not in line:
            continue
        key, _, value = line.partition(":")
        key = key.strip()
        value = value.strip()
        if value.startswith("[") and value.endswith("]"):
            try:
                meta[key] = json.loads(value)
            except json.JSONDecodeError:
                meta[key] = [v.strip() for v in value[1:-1].split(",") if v.strip()]
        else:
            try:
                meta[key] = ast.literal_eval(value)
            except (ValueError, SyntaxError):
                meta[key] = value
    body = text[end + 3 :].strip()
    return meta, body


def _dump_frontmatter(meta: dict) -> str:
    lines = ["---"]
    for key, value in meta.items():
        if isinstance(value, list):
            lines.append(f"{key}: {json.dumps(value, ensure_ascii=False)}")
        elif isinstance(value, bool) or isinstance(value, (int, float)):
            lines.append(f"{key}: {value}")
        else:
            lines.append(f"{key}: {value}")
    lines.append("---")
    return "\n".join(lines)


def _task_path(task_id: str) -> Path:
    return config.TASKS / f"{task_id}.md"


def create_task(*, text: str, attachments: list[str] | None = None,
                source: str = "web", importance: str = "normal",
                tags: list[str] | None = None, context_links: list[str] | None = None,
                priority: float | None = None) -> dict:
    text = (text or "").strip()
    if not text:
        raise ValueError("text must not be empty")
    if not text and not attachments:
        raise ValueError("empty task")
    dup = find_duplicate(text, attachments)
    if dup:
        existing = read_task(dup) or {}
        existing["duplicate_of"] = dup
        return existing
    task_id = next_task_id()
    config.TASKS.mkdir(parents=True, exist_ok=True)
    created = now_iso()
    meta = {
        "id": task_id,
        "status": "open",
        "priority": float(priority) if priority is not None else 0.0,
        "importance": importance,
        "tags": list(tags or []),
        "context_links": list(context_links or []),
        "attachments": list(attachments or []),
        "source": source,
        "owner": "agent",
        "created": created,
        "updated": created,
    }
    body = f"## Что нужно сделать\n\n{text}\n"
    if attachments:
        body += "\n## Вложения\n" + "\n".join(f"- {a}" for a in attachments) + "\n"
    body += "\n## Журнал\n\n"
    _task_path(task_id).write_text(_dump_frontmatter(meta) + "\n" + body)
    _record_dupe(text, attachments, task_id)
    return read_task(task_id)


def read_task(task_id: str) -> dict | None:
    p = _task_path(task_id)
    if not p.exists():
        return None
    meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
    body = body.replace("## Что нужно сделать", "", 1).strip()
    journal = ""
    if "## Журнал" in body:
        body, journal = body.split("## Журнал", 1)
    meta["body"] = body.strip()
    meta["log"] = read_log(task_id)
    meta["text"] = body.strip()
    return meta
```

- [ ] **Step 5: Тест: список, сортировка, фильтры, дедупликация, апдейт**

```python
def test_list_sorted_by_priority_and_filters(tmp_path, monkeypatch):
    from server import config, store
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    store.create_task(text="низкий", priority=1)
    store.create_task(text="высокий", priority=5, tags=["срочно"])
    store.create_task(text="средний", priority=3)
    tasks = store.list_tasks()
    assert [t["text"] for t in tasks] == ["высокий", "средний", "низкий"]
    only_srochno = store.list_tasks(tag="срочно")
    assert [t["text"] for t in only_srochno] == ["высокий"]


def test_duplicate_detection(tmp_path, monkeypatch):
    from server import config, store
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    t1 = store.create_task(text="срочно   написать  ответ", source="voice")
    t2 = store.create_task(text="срочно написать ответ", source="web")
    assert t2["duplicate_of"] == t1["id"]
    assert (tmp_path / "tasks").glob("*.md") and len(list((tmp_path / "tasks").glob("*.md"))) == 1


def test_next_task_id_increments_and_rolls(tmp_path, monkeypatch):
    from server import config, store
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    (tmp_path / "meta").mkdir(parents=True)
    first = store.next_task_id()
    second = store.next_task_id()
    assert second != first


def test_update_task_and_merge_log(tmp_path, monkeypatch):
    from server import config, store
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    t = store.create_task(text="задача")
    store.append_log(t["id"], "шаг 1")
    store.append_log(t["id"], "шаг 2")
    assert store.read_log(t["id"]) == "шаг 1\nшаг 2"
    store.merge_log(t["id"])
    assert store.read_log(t["id"]) == ""
    merged = (tmp_path / "tasks" / f"{t['id']}.md").read_text()
    assert "шаг 1" in merged


def test_create_task_blank_text(tmp_path, monkeypatch):
    from server import config, store
    import pytest
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with pytest.raises(ValueError):
        store.create_task(text="   ")
```

- [ ] **Step 6: Реализовать list/update/log/inbox/harvest_state (продолжение store.py)**

```python
def list_tasks(status: str | None = None, tag: str | None = None,
               q: str | None = None) -> list[dict]:
    if not config.TASKS.exists():
        return []
    result = []
    for p in sorted(config.TASKS.glob("*.md")):
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["text"] = body.replace("## Что нужно сделать", "", 1).strip()
        if status and meta.get("status") != status:
            continue
        tags = meta.get("tags") or []
        if tag and tag not in tags:
            continue
        if q:
            hay = (meta.get("text") or "").lower() + " " + " ".join(tags).lower()
            if q.lower() not in hay:
                continue
        result.append(meta)
    result.sort(key=lambda t: (float(t.get("priority") or 0.0), t.get("created", "")), reverse=True)
    return result


def update_task(task_id: str, **fields) -> dict:
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    text = p.read_text(encoding="utf-8")
    meta, body = _parse_frontmatter(text)
    for key, value in fields.items():
        if key in ("id", "created"):
            continue
        meta[key] = value
    meta["updated"] = now_iso()
    p.write_text(_dump_frontmatter(meta) + "\n" + body)
    return read_task(task_id)


def append_log(task_id: str, line: str) -> None:
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    p = config.RUNTIME / f"{task_id}.log"
    with p.open("a", encoding="utf-8") as f:
        f.write(line.rstrip("\n") + "\n")


def read_log(task_id: str) -> str:
    p = config.RUNTIME / f"{task_id}.log"
    if not p.exists():
        return ""
    return p.read_text(encoding="utf-8").rstrip("\n")


def merge_log(task_id: str) -> None:
    p = config.RUNTIME / f"{task_id}.log"
    if not p.exists():
        return
    content = p.read_text(encoding="utf-8").rstrip("\n")
    if content:
        tpath = _task_path(task_id)
        text = tpath.read_text(encoding="utf-8")
        journal_marker = "\n## Журнал\n\n"
        if journal_marker in text:
            text += content + "\n"
        else:
            text += journal_marker + content + "\n"
        tpath.write_text(text)
    p.unlink(missing_ok=True)


def save_inbox_attachment(filename: str, data: bytes) -> str:
    config.INBOX.mkdir(parents=True, exist_ok=True)
    safe = re.sub(r"[^\w.\-]+", "_", Path(filename).name)
    rel = f"{_today_str()}-{safe}"
    p = config.INBOX / rel
    n = 1
    while p.exists():
        rel2 = f"{_today_str()}-{safe[:-4] if safe.endswith(('.md','.txt')) else safe}-{n}{Path(safe).suffix}"
        p = config.INBOX / rel2
        rel = rel2
        n += 1
    p.write_bytes(data)
    return str(rel)
```

Внимание: `save_inbox_attachment` выше содержит запутанный суффикс-обработчик — упростим до детерминированного:

```python
def save_inbox_attachment(filename: str, data: bytes) -> str:
    config.INBOX.mkdir(parents=True, exist_ok=True)
    safe = re.sub(r"[^\w.\-]+", "_", Path(filename).name)
    base, ext = Path(safe).stem, Path(safe).suffix
    rel = f"{_today_str()}-{base}{ext}"
    p = config.INBOX / rel
    n = 1
    while p.exists():
        rel = f"{_today_str()}-{base}-{n}{ext}"
        p = config.INBOX / rel
        n += 1
    p.write_bytes(data)
    return rel
```

```python
def read_knowledge() -> list[dict]:
    if not config.KNOWLEDGE.exists():
        return []
    out = []
    for p in sorted(config.KNOWLEDGE.glob("*.md")):
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["file"] = p.name
        meta["body"] = body
        out.append(meta)
    return out


def read_context() -> list[dict]:
    if not config.CONTEXT.exists():
        return []
    out = []
    for p in sorted(config.CONTEXT.glob("*.md"), reverse=True)[:30]:
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["file"] = p.name
        meta["body"] = body[:2000]
        out.append(meta)
    return out


def read_context_file(rel: str) -> str:
    p = (config.CONTEXT / rel).resolve()
    if config.CONTEXT not in p.parents:
        raise ValueError("wrong path")
    return p.read_text(encoding="utf-8")


def harvest_state() -> dict:
    p = config.META / "harvest-state.json"
    try:
        return json.loads(p.read_text())
    except (OSError, json.JSONDecodeError):
        return {}


def set_harvest_state(data: dict) -> None:
    config.META.mkdir(parents=True, exist_ok=True)
    (config.META / "harvest-state.json").write_text(
        json.dumps(data, ensure_ascii=False, indent=2))
```

- [ ] **Step 7: Прогнать все тесты store — зелёные**

Run: `cd assistant && uv run pytest tests/test_store.py -v`
Expected: все 6 тестов passed.

**Review Focus-пин:** `test_duplicate_detection` (дубль ввода) и `test_create_task_blank_text` (пустой ввод) закрывают первые пункты Review Focus, связанные с хранилищем.

- [ ] **Checkpoint:** тесты зелёные. Коммит НЕ выполняется.

Note (правка Task 1): для гарантии импорта пакета `server` в pytest добавь в `pyproject.toml` в `[tool.pytest.ini_options]` строку `pythonpath = ["."]` и перепрогони `uv run pytest -v` — тесты Task 1 и Task 2 должны оставаться зелёными.

---

### Task 3: Приоритизация (server/scoring.py)

**Files:**
- Create: `server/scoring.py`
- Create: `tests/test_scoring.py`

**Interfaces:**
- Consumes: карточка задачи из `store` (поля `urgency`, `importance`, `tags`, `created`, `status`, `blocked_by`, `blocks`).
- Produces: `scoring.compute_score(task: dict) -> tuple[float, str]` — `(priority 0.0–5.0, reason: str)`. Поля считаются из `task` (отсутствующие толкуются как пустые/нейтральные).

**Формула** (из спеки; каждый признак в 0..1, итог нормируется на 0..5):

```
deadline_score  — 0 (нет срока); "soon" → 0.5; due: date:
                  ≤0 дней до → 1.0, ≤1 → 0.9, ≤3 → 0.7, ≤7 → 0.5, иначе 0.3
importance      — low 0.2, normal 0.5, high 1.0, unknown → 0.35
age_score       — min(1, (today - created).days / 14); created отсутствует → 0
push_score      — базово 0.15; +0.25 если тег ∈ {чатзон, ответ, срочно, верх, важное, жду, email, jit};
                  −0.3 если есть blocked_by; +0.2 если blocks непусто
priority = round((0.4*deadline + 0.25*importance + 0.15*age + 0.2*push) * 5, 2)
```

Причина — фраза на русском: перечисляет сработавшие признаки, например
`"дедлайн завтра; важно; чатзон; ждёт другие задачи"`.

- [ ] **Step 1: Падающий тест**

```python
from datetime import date, timedelta
from server import scoring


def _mk(**kw):
    base = {"urgency": "", "importance": "normal", "tags": [], "created": None,
            "status": "open", "blocked_by": [], "blocks": []}
    base.update(kw)
    return base


def test_due_soon_high_importance_scores_high():
    tomorrow = (date.today() + timedelta(days=1)).isoformat()
    score, reason = scoring.compute_score(
        _mk(urgency=f"due:{tomorrow}", importance="high", tags=["чатзон"]))
    assert score >= 3.5
    assert "дедлайн" in reason


def test_no_urgency_low_importance_scores_low():
    score, reason = scoring.compute_score(_mk(importance="low"))
    assert score < 2.0


def test_blocked_by_reduces():
    a = scoring.compute_score(_mk(importance="high"))[0]
    b = scoring.compute_score(_mk(importance="high", blocked_by=["X"]))[0]
    assert b < a


def test_score_unknown_fields_do_not_crash():
    score, reason = scoring.compute_score({"urgency": "", "importance": "weird",
                                           "tags": None})
    assert isinstance(score, float) and isinstance(reason, str)
```

- [ ] **Step 2: Прогнать — убедиться, что падает** (`No module named 'server.scoring'`).

- [ ] **Step 3: Реализовать scoring.py**

```python
from datetime import date, datetime, timedelta, timezone
from server import config

_IMPORTANCE = {"low": 0.2, "normal": 0.5, "high": 1.0, "unknown": 0.35}
_PUSH_TAGS = {"чатзон", "ответ", "срочно", "верх", "важное", "жду", "email", "jit"}


def _deadline(task: dict) -> tuple[float, list[str]]:
    urgency = task.get("urgency") or ""
    if urgency == "soon":
        return 0.5, ["скоро"]
    if urgency.startswith("due:"):
        raw = urgency.split(":", 1)[1].strip()
        try:
            due = date.fromisoformat(raw[:10])
        except ValueError:
            return 0.3, ["дедлайн"]
        days = (due - date.today()).days
        if days <= 0:
            return 1.0, ["дедлайн прошёл" if days < 0 else "дедлайн сегодня"]
        if days <= 1:
            return 0.9, ["дедлайн завтра"]
        if days <= 3:
            return 0.7, [f"дедлайн через {days} дн"]
        if days <= 7:
            return 0.5, [f"дедлайн через {days} дн"]
        return 0.3, ["дедлайн"]
    return 0.0, []


def _importance(task: dict) -> tuple[float, list[str]]:
    key = (task.get("importance") or "unknown").lower()
    if key in _IMPORTANCE and key != "unknown":
        return _IMPORTANCE[key], ["важно" if key == "high" else ("средне" if key == "normal" else "")]
    return _IMPORTANCE["unknown"], []


def _age(task: dict) -> float:
    raw = task.get("created")
    if not raw:
        return 0.0
    try:
        created = datetime.fromisoformat(str(raw))
    except ValueError:
        return 0.0
    if created.tzinfo is None:
        created = created.replace(tzinfo=timezone.utc)
    days = (datetime.now(timezone.utc) - created).total_seconds() / 86400
    return min(1.0, days / 14)


def _push(task: dict) -> tuple[float, list[str]]:
    tags = set(task.get("tags") or [])
    matched = tags & _PUSH_TAGS
    score = 0.15 + 0.25 * (1 if matched else 0)
    notes = list(matched)
    if task.get("blocked_by"):
        score -= 0.3
        notes.append("ждёт другие задачи")
    if task.get("blocks"):
        score += 0.2
        notes.append("блокирует другие")
    return max(0.0, score), notes


def compute_score(task: dict) -> tuple[float, str]:
    d, d_notes = _deadline(task)
    i, i_notes = _importance(task)
    a = _age(task)
    p, p_notes = _push(task)
    priority = round((0.4 * d + 0.25 * i + 0.15 * a + 0.2 * p) * 5, 2)
    parts = [n for n in (*d_notes, *i_notes, *p_notes) if n]
    reason = "; ".join(parts) if parts else "обычная задача"
    return priority, reason
```

- [ ] **Step 4: Прогнать — зелёные**

Run: `cd assistant && uv run pytest tests/test_scoring.py -v`
Expected: 4 passed.

**Review Focus-пин:** `test_score_unknown_fields_do_not_crash` — «мусорные» значения полей не роняют единицу.

- [ ] **Checkpoint:** тесты зелёные. Коммит НЕ выполняется.

---

### Task 6: Фронтенд — каркас (Vite + React + TS + Tailwind 4)

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/src/main.tsx`, `web/src/index.css`, `web/src/App.tsx`, `web/.gitignore`
- Types and API helpers: `web/src/types.ts`, `web/src/api.ts`

**Interfaces:**
- Consumes: REST эндпоинты Task 5 (`/api/tasks`, `/api/tasks/{id}`, `/api/upload`, WS `/ws/tasks`).
- Produces: собираемое Vite-приложение в `web/dist` (бэкенд отдаёт его как статику), модули `types.ts` (`Task`, `TaskStatus`, `WsEvent`), `api.ts` (все http-хелперы), хуки `useLiveTasks()`, компоненты из Task 7–9.

- [ ] **Step 1: package.json + конфиги**

`web/package.json`:

```json
{
  "name": "assistant-web",
  "private": true,
  "version": "0.1.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "tsc -b && vite build",
    "preview": "vite preview"
  },
  "dependencies": {
    "react": "^18.3.1",
    "react-dom": "^18.3.1"
  },
  "devDependencies": {
    "@types/react": "^18.3.12",
    "@types/react-dom": "^18.3.1",
    "@vitejs/plugin-react": "^4.3.4",
    "@tailwindcss/vite": "^4.0.0",
    "tailwindcss": "^4.0.0",
    "typescript": "^5.6.3",
    "vite": "^6.0.0"
  }
}
```

- [ ] **Step 2: vite.config.ts, tsconfig.json, index.html**

`web/vite.config.ts`:

```ts
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: {
      "/api": "http://127.0.0.1:8700",
      "/ws": { target: "ws://127.0.0.1:8700", ws: true },
    },
  },
  build: { outDir: "dist" },
});
```

`web/tsconfig.json` (простой, работает для `tsc -b` с `noEmit`):

```json
{
  "compilerOptions": {
    "target": "ES2022",
    "lib": ["ES2022", "DOM", "DOM.Iterable"],
    "module": "ESNext",
    "moduleResolution": "bundler",
    "jsx": "react-jsx",
    "strict": true,
    "noEmit": true,
    "skipLibCheck": true,
    "isolatedModules": true,
    "types": ["vite/client"]
  },
  "include": ["src"]
}
```

`web/index.html`:

```html
<!doctype html>
<html lang="ru" class="dark">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>Личный ассистент</title>
  </head>
  <body>
    <div id="root"></div>
    <script type="module" src="/src/main.tsx"></script>
  </body>
</html>
```

- [ ] **Step 3: main.tsx + index.css (тёмная тема, дизайн-токены)**

`web/src/main.tsx`:

```tsx
import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import "./index.css";

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
```

`web/src/index.css` (Tailwind 4 CSS-first; тёмная тема + аккуратная типографика):

```css
@import "tailwindcss";

@theme {
  --color-surface: #0f1115;
  --color-panel: #161a21;
  --color-panel-2: #1d232c;
  --color-edge: #2a3240;
  --color-text: #e7ebf0;
  --color-muted: #9aa5b1;
  --color-accent: #4f8cff;
  --color-accent-2: #7aa8ff;
  --color-ok: #37c06d;
  --color-warn: #e0a83c;
  --color-bad: #ef6363;
  --font-sans: "Inter", system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
}

html.dark {
  color-scheme: dark;
}

body {
  margin: 0;
  background: var(--color-surface);
  color: var(--color-text);
  font-family: var(--font-sans);
  -webkit-font-smoothing: antialiased;
}

* { box-sizing: border-box; }

/* Тонкие скроллбары */
::-webkit-scrollbar { width: 8px; height: 8px; }
::-webkit-scrollbar-thumb { background: var(--color-edge); border-radius: 4px; }
```

- [ ] **Step 4: types.ts + api.ts**

`web/src/types.ts`:

```ts
export type TaskStatus = "open" | "in_progress" | "blocked" | "done" | "dropped";

export interface Task {
  id: string;
  status: TaskStatus;
  priority: number;
  score_reason?: string;
  urgency?: string;
  importance?: string;
  tags: string[];
  source?: string;
  created?: string;
  updated?: string;
  text: string;
  attachments?: string[];
  context_links?: string[];
  duplicate_of?: string;
  result?: string;
  log?: string;
}

export interface KnowledgeDoc { file: string; title?: string; tags?: string[]; body: string; }
export interface ContextDoc { file: string; source?: string; date?: string; body: string; }

export type WsEvent =
  | { type: "hello" }
  | { type: "agent:step"; task_id: string; line: string }
  | { type: "agent:done"; task_id: string; ok: boolean; status?: string; error?: string }
  | { type: "task:created"; task: Task }
  | { type: "task:status"; task_id: string; status: TaskStatus }
  | { type: "harvest:done"; ok?: boolean };

export const STATUS_LABEL: Record<TaskStatus, string> = {
  open: "Ждёт решения",
  in_progress: "Решается",
  blocked: "Ждёт владельца",
  done: "Готово",
  dropped: "Отложено",
};
```

`web/src/api.ts`:

```ts
import type { ContextDoc, KnowledgeDoc, Task } from "./types";

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init);
  if (!res.ok) throw new Error((await res.text()) || res.statusText);
  return res.json() as Promise<T>;
}

export const listTasks = (params?: { status?: string; tag?: string; q?: string }) => {
  const qs = new URLSearchParams();
  if (params?.status) qs.set("status", params.status);
  if (params?.tag) qs.set("tag", params.tag);
  if (params?.q) qs.set("q", params.q);
  const s = qs.toString();
  return api<Task[]>("/api/tasks" + (s ? `?${s}` : ""));
};

export const getTask = (id: string) => api<Task>(`/api/tasks/${id}`);
export const createTask = (payload: { text: string; attachments?: string[]; source?: string }) =>
  api<Task>("/api/tasks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const patchTask = (id: string, patch: Record<string, unknown>) =>
  api<Task>(`/api/tasks/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
export const runTask = (id: string) => api<{ ok: boolean }>(`/api/tasks/${id}/run`, { method: "POST" });
export const stopTask = (id: string) => api<{ ok: boolean }>(`/api/tasks/${id}/stop`, { method: "POST" });

export const uploadFiles = async (files: File[]): Promise<string[]> => {
  const fd = new FormData();
  files.forEach((f) => fd.append("files", f));
  const res = await fetch("/api/upload", { method: "POST", body: fd });
  if (!res.ok) throw new Error(await res.text());
  const data = (await res.json()) as { files: string[] };
  return data.files;
};

export const getKnowledge = () => api<KnowledgeDoc[]>("/api/knowledge");
export const getContext = () => api<ContextDoc[]>("/api/context");
export const readContext = (file: string) =>
  api<{ content: string }>(`/api/context/${encodeURIComponent(file)}`);
export const runHarvest = () => api<{ ok: boolean }>("/api/harvest", { method: "POST" });
```

- [ ] **Step 5: App.tsx — каркас-раскладка**

`web/src/App.tsx` (взаимозаменяемые панели; наполнение из Task 7–9):

```tsx
import { useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import { useLiveTasks } from "./hooks/useLiveTasks";

export default function App() {
  const tasks = useLiveTasks();
  const [selected, setSelected] = useState<string | null>(null);
  return (
    <div className="h-screen grid grid-cols-[300px_1fr_340px] gap-0 overflow-hidden">
      <ContextSidebar tasks={tasks} />
      <div className="flex flex-col overflow-hidden">
        <TaskBoard tasks={tasks} selected={selected} onSelect={setSelected} />
        <Composer />
      </div>
      {selected && <TaskDetailPanel taskId={selected} />}
    </div>
  );
}
```

(импорт `TaskDetailPanel` — из Task 7; подготовь файл-заглушку `web/src/components/TaskDetailPanel.tsx` в Task 6, чтобы сборка прошла.)

- [ ] **Step 6: Установить зависимости и собрать**

Run: `cd web && npm install && npm run build`
Expected: сборка завершается без ошибок, появляется `web/dist/`.

- [ ] **Checkpoint:** сборка зелёная. Коммит НЕ выполняется.

---

### Task 7: Фронтенд — хуки, список задач, детали с живым стримом

**Files:**
- Create: `web/src/hooks/useLiveTasks.ts`
- Create: `web/src/components/TaskBoard.tsx`, `web/src/components/TaskCard.tsx`, `web/src/components/TaskDetailPanel.tsx`, `web/src/components/FilterBar.tsx`

**Interfaces:**
- Consumes: `api.ts`, `types.ts`.
- Produces: `useLiveTasks()` → `Task[]` (автообновление по WS и fetch), `TaskBoard` (список с фильтрами и выбором), `TaskDetailPanel` (детали + лог в реальном времени), переиспользуемые `TaskCard` и `FilterBar`.

- [ ] **Step 1: useLiveTasks**

`web/src/hooks/useLiveTasks.ts`:

```ts
import { useCallback, useEffect, useState } from "react";
import { getTask, listTasks } from "../api";
import type { Task, WsEvent } from "../types";

function upsert(list: Task[], next: Task): Task[] {
  const rest = list.filter((t) => t.id !== next.id);
  return [...rest, next].sort((a, b) => b.priority - a.priority);
}

export function useLiveTasks(): Task[] {
  const [tasks, setTasks] = useState<Task[]>([]);

  const refreshTask = useCallback((id: string) => {
    getTask(id).then((t) => setTasks((prev) => upsert(prev, t))).catch(() => {});
  }, []);

  useEffect(() => {
    let closed = false;
    let attempts = 0;
    listTasks().then((t) => { if (!closed) setTasks(t); }).catch(console.error);

    const connect = () => {
      const ws = new WebSocket(`ws://${location.host}/ws/tasks`);
      ws.onmessage = (ev) => {
        const e = JSON.parse(ev.data) as WsEvent;
        if (e.type === "task:created") setTasks((prev) => upsert(prev, e.task));
        else if (e.type === "agent:step" || e.type === "agent:done" || e.type === "task:status") {
          if (e.type !== "agent:step") refreshTask(e.task_id);
        }
      };
      ws.onopen = () => { attempts = 0; };
      ws.onclose = () => {
        if (closed) return;
        setTimeout(connect, Math.min(1000 * 2 ** attempts++, 10_000));
      };
      return ws;
    };
    const ws = connect();
    return () => { closed = true; ws.close(); };
  }, [refreshTask]);

  return tasks;
}
```

(Замечание: во время активного стрима `agent:step` не перечитывает всю карточку — только поток лога в TaskDetailPanel; карточка освежается по `agent:done`.)

- [ ] **Step 2: TaskCard + FilterBar**

`web/src/components/TaskCard.tsx`:

```tsx
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";

const statusColor: Record<string, string> = {
  open: "bg-sky-500/15 text-sky-300",
  in_progress: "bg-amber-500/15 text-amber-300",
  blocked: "bg-rose-500/15 text-rose-300",
  done: "bg-emerald-500/15 text-emerald-300",
  dropped: "bg-slate-500/15 text-slate-400",
};

export default function TaskCard({ task, selected, onSelect }: {
  task: Task; selected: boolean; onSelect: (id: string) => void;
}) {
  return (
    <button
      onClick={() => onSelect(task.id)}
      className={`w-full text-left p-3 rounded-xl border transition-colors ${
        selected ? "border-accent bg-panel-2" : "border-edge bg-panel hover:border-accent-2/50"
      }`}
    >
      <div className="flex items-center gap-2 mb-1">
        <span className={`px-2 py-0.5 rounded-md text-xs font-medium ${statusColor[task.status] ?? "bg-slate-500/15 text-slate-300"}`}>
          {STATUS_LABEL[task.status]}
        </span>
        <span className="ml-auto text-sm font-semibold tabular-nums text-accent-2">
          {task.priority.toFixed(1)}
        </span>
      </div>
      <div className="text-[15px] leading-snug line-clamp-3">{task.text}</div>
      {task.score_reason && (
        <div className="mt-1 text-xs text-muted line-clamp-1">{task.score_reason}</div>
      )}
      {task.tags.length > 0 && (
        <div className="mt-2 flex flex-wrap gap-1">
          {task.tags.map((t) => (
            <span key={t} className="px-1.5 py-0.5 rounded bg-edge text-xs text-muted">{t}</span>
          ))}
        </div>
      )}
    </button>
  );
}
```

`web/src/components/FilterBar.tsx`:

```tsx
import { useState } from "react";
import type { TaskStatus } from "../types";
import { STATUS_LABEL } from "../types";

const ALL: TaskStatus[] = ["open", "in_progress", "blocked", "done", "dropped"];
const STATUS_COLORS: Record<TaskStatus, string> = {
  open: "bg-sky-500/15 text-sky-300", in_progress: "bg-amber-500/15 text-amber-300",
  blocked: "bg-rose-500/15 text-rose-300", done: "bg-emerald-500/15 text-emerald-300",
  dropped: "bg-slate-500/15 text-slate-400",
};

export default function FilterBar({ value, onChange }: {
  value: TaskStatus | "all"; onChange: (v: TaskStatus | "all") => void;
}) {
  return (
    <div className="flex gap-1.5 flex-wrap">
      {(["all", ...ALL] as const).map((s) => (
        <button
          key={s}
          onClick={() => onChange(s)}
          className={`px-2.5 py-1 rounded-lg text-xs border transition-colors ${
            value === s
              ? "border-accent bg-accent/15 text-accent-2"
              : "border-edge bg-panel text-muted hover:text-text"
          }`}
        >
          {s === "all" ? "Все" : STATUS_LABEL[s]}
        </button>
      ))}
    </div>
  );
}
```

- [ ] **Step 3: TaskBoard**

`web/src/components/TaskBoard.tsx`:

```tsx
import { useMemo, useState } from "react";
import type { Task, TaskStatus } from "../types";
import FilterBar from "./FilterBar";
import TaskCard from "./TaskCard";

export default function TaskBoard({ tasks, selected, onSelect }: {
  tasks: Task[]; selected: string | null; onSelect: (id: string) => void;
}) {
  const [filter, setFilter] = useState<TaskStatus | "all">("all");
  const visible = useMemo(
    () => (filter === "all" ? tasks : tasks.filter((t) => t.status === filter)),
    [tasks, filter],
  );
  return (
    <div className="p-4 overflow-auto flex-1">
      <div className="flex items-center justify-between mb-3">
        <h2 className="text-lg font-semibold">Задачи</h2>
        <FilterBar value={filter} onChange={setFilter} />
      </div>
      <div className="space-y-2">
        {visible.map((t) => (
          <TaskCard key={t.id} task={t} selected={selected === t.id} onSelect={onSelect} />
        ))}
        {visible.length === 0 && (
          <div className="text-muted text-sm py-10 text-center">Задач нет — напишите или надиктуйте новую</div>
        )}
      </div>
    </div>
  );
}
```

- [ ] **Step 4: TaskDetailPanel — детали + живой стрим лога**

`web/src/components/TaskDetailPanel.tsx` — читает задачу, подписывается на WS, автоскроллит лог:

```tsx
import { useCallback, useEffect, useRef, useState } from "react";
import { getTask, runTask, stopTask } from "../api";
import type { Task, WsEvent } from "../types";
import { STATUS_LABEL } from "../types";

export default function TaskDetailPanel({ taskId }: { taskId: string }) {
  const [task, setTask] = useState<Task | null>(null);
  const [log, setLog] = useState<string[]>([]);
  const bottomRef = useRef<HTMLDivElement>(null);
  const logRef = useRef<string[]>([]);

  const applyTask = useCallback((t: Task) => {
    setTask(t);
    const existing = (t.log ?? "").trim();
    const list = existing ? existing.split("\n") : [...logRef.current];
    logRef.current = list;
    setLog(list);
  }, []);

  useEffect(() => {
    let closed = false;
    getTask(taskId).then(applyTask).catch(() => {});
    const ws = new WebSocket(`ws://${location.host}/ws/tasks`);
    ws.onmessage = (ev) => {
      const e = JSON.parse(ev.data) as WsEvent;
      if (e.type === "agent:step" && e.task_id === taskId) {
        const list = [...logRef.current, e.line].slice(-500);
        logRef.current = list;
        setLog(list);
      } else if ((e.type === "agent:done" || e.type === "task:status") && e.task_id === taskId) {
        getTask(taskId).then(applyTask).catch(() => {});
      }
    };
    return () => { closed = true; ws.close(); };
  }, [taskId, applyTask]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [log]);

  if (!task) return <aside className="p-4 text-muted text-sm">Загрузка…</aside>;

  return (
    <aside className="border-l border-edge bg-panel overflow-auto p-4 space-y-3">
      <div className="flex items-start justify-between gap-2">
        <div>
          <div className="text-xs text-muted">{task.id}</div>
          <h3 className="text-base font-semibold leading-snug">{task.text}</h3>
        </div>
        <span className="px-2 py-0.5 rounded-md text-xs font-medium bg-edge text-text">
          {STATUS_LABEL[task.status]}
        </span>
      </div>

      {task.attachments && task.attachments.length > 0 && (
        <div className="text-xs">
          <div className="text-muted mb-1">Вложения</div>
          {task.attachments.map((a) => (
            <div key={a} className="font-mono truncate">{a}</div>
          ))}
        </div>
      )}

      {task.status === "in_progress" ? (
        <button onClick={() => stopTask(task.id)} className="w-full py-2 rounded-lg bg-rose-500/15 text-rose-300 text-sm hover:bg-rose-500/25">
          ⏹ Остановить
        </button>
      ) : (
        <button
          onClick={() => runTask(task.id)}
          disabled={task.status === "done"}
          className="w-full py-2 rounded-lg bg-accent text-white text-sm font-medium hover:bg-accent-2 disabled:opacity-40"
        >
          {task.status === "done" ? "Решено ✓" : "▶ Решать"}
        </button>
      )}

      {task.result && (
        <div className="text-sm bg-panel-2 rounded-lg p-3 border border-edge whitespace-pre-wrap">
          <div className="text-xs text-muted mb-1">Итог</div>
          {task.result}
        </div>
      )}

      <div className="rounded-lg border border-edge bg-surface/60 p-3">
        <div className="text-xs text-muted mb-2">Ход выполнения (в реальном времени)</div>
        <div className="font-mono text-xs space-y-1 max-h-72 overflow-auto">
          {log.map((line, i) => (
            <div key={i} className={line.startsWith("▶") ? "text-accent-2" : line.startsWith("⏱") || line.startsWith("✖") ? "text-bad" : "text-text"}>
              {line}
            </div>
          ))}
          {log.length === 0 && <div className="text-muted">— агент ещё не запускался —</div>}
          <div ref={bottomRef} />
        </div>
      </div>
    </aside>
  );
}
```

- [ ] **Step 5: Собрать и проверить**

Run: `cd web && npm run build`
Expected: без ошибок. Ручная проверка (после запуска бэкенда, см. Task 11): создание задачи, выбор карточки, панель деталей открывается, кнопки «Решать/Остановить» живы.

- [ ] **Checkpoint:** сборка зелёная. Коммит НЕ выполняется.

---

### Task 8: Фронтенд — композер (текст + голос + файлы)

**Files:**
- Create: `web/src/hooks/useSpeech.ts`
- Create: `web/src/components/Composer.tsx`

**Interfaces:**
- Consumes: `createTask`, `uploadFiles`, `runTask` из `api.ts`.
- Produces: `useSpeech(onFinal)` → `{ listening: boolean, toggle(): void }`; `Composer` — нижняя плашка ввода.

- [ ] **Step 1: useSpeech (Web Speech API, русский)**

`web/src/hooks/useSpeech.ts`:

```ts
import { useRef, useState } from "react";

type SR = {
  lang: string;
  interimResults: boolean;
  onresult: ((e: { results: ArrayLike<{ 0: { transcript: string } }> }) => void) | null;
  onend: (() => void) | null;
  start(): void;
  stop(): void;
};

export function useSpeech(onFinal: (text: string) => void) {
  const [listening, setListening] = useState(false);
  const recRef = useRef<SR | null>(null);

  const supported = () =>
    Boolean((window as unknown as { SpeechRecognition?: new () => SR }).SpeechRecognition ||
            (window as unknown as { webkitSpeechRecognition?: new () => SR }).webkitSpeechRecognition);

  const toggle = () => {
    if (!supported()) {
      alert("Голосовой ввод поддерживается в Chrome (Web Speech API).");
      return;
    }
    if (listening) {
      recRef.current?.stop();
      setListening(false);
      return;
    }
    const Ctor = (window as unknown as { SpeechRecognition?: new () => SR }).SpeechRecognition
      || (window as unknown as { webkitSpeechRecognition?: new () => SR }).webkitSpeechRecognition!;
    const rec = new Ctor();
    rec.lang = "ru-RU";
    rec.interimResults = false;
    rec.onresult = (e) => {
      const text = Array.from(e.results).map((r) => r[0].transcript).join(" ");
      if (text.trim()) onFinal(text);
    };
    rec.onend = () => setListening(false);
    recRef.current = rec;
    rec.start();
    setListening(true);
  };

  return { listening, toggle, supported: supported() };
}
```

- [ ] **Step 2: Composer**

`web/src/components/Composer.tsx`:

```tsx
import { useRef, useState } from "react";
import { createTask, runTask, uploadFiles } from "../api";
import { useSpeech } from "../hooks/useSpeech";

export default function Composer() {
  const [text, setText] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const dropRef = useRef<HTMLDivElement>(null);

  const onSpeak = (t: string) => setText((prev) => (prev ? prev + " " + t : t));
  const { listening, toggle } = useSpeech(onSpeak);

  const addFiles = (list: FileList | File[]) => {
    setFiles((prev) => [...prev, ...Array.from(list)].slice(0, 8));
  };

  const submit = async () => {
    if (busy) return;
    if (!text.trim() && files.length === 0) return;
    setBusy(true);
    setError(null);
    try {
      const rels = files.length ? await uploadFiles(files) : [];
      const task = await createTask({ text: text.trim(), attachments: rels, source: "web" });
      if (task.duplicate_of) {
        setError(`Это уже есть в задаче ${task.duplicate_of} — не дублирую.`);
      } else if (task.status !== "done") {
        await runTask(task.id);
      }
      setText("");
      setFiles([]);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Ошибка при создании");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      ref={dropRef}
      className="border-t border-edge bg-panel p-3"
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => { e.preventDefault(); addFiles(e.dataTransfer.files); }}
    >
      {files.length > 0 && (
        <div className="flex flex-wrap gap-2 mb-2">
          {files.map((f, i) => (
            <span key={i} className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs">
              📎 {f.name} <span className="text-muted">({(f.size / 1024).toFixed(0)} КБ)</span>
              <button className="ml-2 text-bad" onClick={() => setFiles(files.filter((_, j) => j !== i))}>×</button>
            </span>
          ))}
        </div>
      )}
      <div className="flex items-end gap-2">
        <div className="flex-1 flex items-end gap-2 rounded-xl bg-surface border border-edge focus-within:border-accent px-3 py-2">
          <textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); submit(); } }}
            rows={2}
            placeholder="О чём напоминать или что решить? (можно голосом и с файлами)"
            className="flex-1 bg-transparent resize-none outline-none text-[15px] leading-snug placeholder:text-muted"
          />
          <button
            onClick={toggle}
            title="Голосовой ввод (Chrome)"
            className={`shrink-0 w-9 h-9 rounded-full flex items-center justify-center text-lg transition-colors ${
              listening ? "bg-bad/20 text-bad animate-pulse" : "bg-panel-2 text-muted hover:text-accent-2"
            }`}
          >
            🎤
          </button>
        </div>
        <button
          onClick={submit}
          disabled={busy || (!text.trim() && files.length === 0)}
          className="shrink-0 px-4 h-[52px] rounded-xl bg-accent text-white font-medium hover:bg-accent-2 disabled:opacity-40 disabled:cursor-not-allowed"
        >
          {busy ? "…" : "Отправить"}
        </button>
      </div>
      {error && <div className="mt-2 text-sm text-warn">{error}</div>}
      <div className="mt-1 text-xs text-muted">Перетащите файлы сюда — отправляю любые (pdf, xlsx, изображения…)</div>
    </div>
  );
}
```

- [ ] **Step 3: Собрать**

Run: `cd web && npm run build`
Expected: без ошибок.

- [ ] **Checkpoint:** сборка зелёная. Коммит НЕ выполняется.

---

### Task 9: Фронтенд — колонка «В курсе» (дайджесты + знания + harvest)

**Files:**
- Create: `web/src/components/ContextSidebar.tsx`

**Interfaces:**
- Consumes: `getContext`, `getKnowledge`, `readContext`, `runHarvest`, `listTasks`.
- Produces: панель слева: сводка по задачам, дайджесты контекста (клик — открыть содержимое), знания, кнопка «Обновить всё» (harvest).

- [ ] **Step 1: ContextSidebar**

`web/src/components/ContextSidebar.tsx`:

```tsx
import { useEffect, useState } from "react";
import { getContext, getKnowledge, readContext, runHarvest } from "../api";
import type { ContextDoc, KnowledgeDoc, Task } from "../types";

export default function ContextSidebar({ tasks }: { tasks: Task[] }) {
  const [context, setContext] = useState<ContextDoc[]>([]);
  const [knowledge, setKnowledge] = useState<KnowledgeDoc[]>([]);
  const [open, setOpen] = useState<ContextDoc | null>(null);
  const [content, setContent] = useState("");
  const [harvesting, setHarvesting] = useState(false);
  const [harvestNote, setHarvestNote] = useState<string | null>(null);

  useEffect(() => {
    getContext().then(setContext).catch(() => {});
    getKnowledge().then(setKnowledge).catch(() => {});
    const ws = new WebSocket(`ws://${location.host}/ws/tasks`);
    ws.onmessage = (ev) => {
      const e = JSON.parse(ev.data);
      if (e.type === "harvest:done") { setHarvesting(false); setHarvestNote("Обновлено"); }
    };
    return () => ws.close();
  }, []);

  const openDoc = (doc: ContextDoc) => {
    setOpen(doc);
    readContext(doc.file).then((r) => setContent(r.content)).catch(() => setContent(""));
  };

  const openCount = tasks.filter((t) => t.status === "open" || t.status === "in_progress").length;

  return (
    <aside className="border-r border-edge bg-panel overflow-auto p-4 space-y-4 flex flex-col min-h-0">
      <div className="flex items-center justify-between">
        <h1 className="text-lg font-semibold">Личный ассистент</h1>
        <button
          onClick={async () => { setHarvesting(true); setHarvestNote(null); await runHarvest().catch(() => setHarvestNote("нет соединения")); }}
          disabled={harvesting}
          className={`px-2.5 py-1 rounded-lg text-xs border transition-colors ${harvesting ? "opacity-50" : ""} border-edge hover:border-accent-2/50`}
        >
          {harvesting ? "Собираю…" : "🔄 Обновить всё"}
        </button>
      </div>
      {harvestNote && <div className="text-xs text-muted">{harvestNote}</div>}

      <div className="text-xs text-muted">Открытых дел: <span className="text-accent-2 font-semibold">{openCount}</span></div>

      <section>
        <h2 className="text-xs uppercase tracking-wider text-muted mb-2">В курсе (дайджесты)</h2>
        <div className="space-y-1">
          {context.map((c) => (
            <button
              key={c.file}
              onClick={() => openDoc(c)}
              className={`w-full text-left px-2.5 py-2 rounded-lg border text-sm transition-colors ${
                open?.file === c.file ? "border-accent bg-panel-2" : "border-edge bg-surface/50 hover:border-accent-2/40"
              }`}
            >
              <div className="truncate">{c.file.replace(/\.md$/, "").replace(/-/g, " ")}</div>
              <div className="text-xs text-muted line-clamp-2">{c.body}</div>
            </button>
          ))}
          {context.length === 0 && <div className="text-xs text-muted px-2">Пока пусто — нажмите «Обновить всё»</div>}
        </div>
        {open && (
          <div className="mt-2 rounded-lg border border-edge bg-surface p-2 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
            {content || "…"}
          </div>
        )}
      </section>

      <section>
        <h2 className="text-xs uppercase tracking-wider text-muted mb-2">Знания обо мне</h2>
        <div className="space-y-1">
          {knowledge.map((k) => (
            <div key={k.file} className="px-2.5 py-1.5 rounded-lg border border-edge bg-surface/50 text-sm">
              {k.title || k.file}
            </div>
          ))}
          {knowledge.length === 0 && <div className="text-xs text-muted px-2">Знания появятся после первого harvest</div>}
        </div>
      </section>
    </aside>
  );
}
```

- [ ] **Step 2: Заменить результирующий App.tsx (уточнённый импорт) и собрать**

В `App.tsx` после Task 7–9 реальный импорт: `import TaskDetailPanel from "./components/TaskDetailPanel";` и правая колонка:

```tsx
<div className="flex flex-col overflow-hidden">
  <TaskBoard tasks={tasks} selected={selected} onSelect={setSelected} />
  <Composer />
</div>
{selected && <TaskDetailPanel taskId={selected} />}
```

Run: `cd web && npm run build`
Expected: без ошибок, `web/dist` актуален.

- [ ] **Checkpoint:** сборка зелёная, весь UI на месте. Коммит НЕ выполняется.

---

### Task 10: Harvest-цикл (server/agent.py + POST /api/harvest)

**Files:**
- Modify: `server/agent.py` (добавить `harvest_prompt`, `run_harvest`)
- Modify: `server/main.py` (добавить `POST /api/harvest`)
- Modify: `tests/test_agent.py`, `tests/test_api.py`

**Interfaces:**
- Consumes: `agent/harvest.md` (создан в Task 4), `store.harvest_state()/set_harvest_state()`, `store._read`-хелперы.
- Produces:
  - `agent.harvest_prompt() -> str` — роль + сценарий harvest + текущее состояние `harvest-state.json`.
  - `agent.run_harvest(*, on_line=None, timeout=None, _make_proc=None) -> dict` — как `run_agent`, но без привязки к задаче: процесс пишет шаги в `state/runtime/harvest.log`; результат — stdout агента.
  - `main._run_harvest()` — background-задача, рассылает `harvest:done`.
  - `POST /api/harvest` → `{"ok": true}` (запускает фоновый сбор).

- [ ] **Step 1: Падающий тест — промпт harvest**

```python
def test_harvest_prompt_contains_role_and_scenario(tmp_path, monkeypatch):
    from server import agent, config, store
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    (tmp_path / "meta").mkdir(parents=True)
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    store.set_harvest_state({"last_run": "2026-10-16T08:00:00"})
    p = agent.harvest_prompt()
    assert "собрать новое" in p or "harvest" in p
    assert "последний" in p.lower() or "last_run" in p
```

- [ ] **Step 2: Прогнать — убедиться, что падает** (`AttributeError: agent.harvest_prompt`).

- [ ] **Step 3: Реализовать harvest в agent.py**

```python
import json


def harvest_prompt() -> str:
    role = _read_scenario("AGENT_SYSTEM")
    sc = _read_scenario("AGENT_HARVEST")
    state = store.harvest_state()
    return (
        "# Роль\n" + role +
        "\n\n# Сценарий «собрать новое»\n" + sc +
        "\n\n# Текущее состояние harvest (JSON)\n" + json.dumps(state, ensure_ascii=False) +
        "\n\n# Указания для этого запуска\n"
        "1. Каждый значимый шаг дописывай в файл лога: state/runtime/harvest.log "
        "командой Bash: printf '%s\\n' '<шаг>' >> 'state/runtime/harvest.log'\n"
        "2. Читай только; ничего не отправляй без явного поручения из задачи.\n"
        "3. Финальный вывод (краткий отчёт) напиши в stdout.\n"
    )


def run_harvest(*, on_line=None, timeout: int | None = None, _make_proc=None) -> dict:
    timeout = timeout or config.AGENT_TIMEOUT_S
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    lock = config.RUNTIME / "harvest.lock"
    if lock.exists():
        return {"ok": False, "error": "already_running", "task_id": "harvest"}
    try:
        prompt = harvest_prompt()
        (config.RUNTIME / "harvest.prompt").write_text(prompt, encoding="utf-8")
        make_proc = _make_proc or _default_make_proc
        lock.write_text("1")
        proc = make_proc("harvest", prompt)
        lines: list[str] = []
        stop_flag = threading.Event()

        def reader() -> None:
            offset = 0
            path = config.RUNTIME / "harvest.log"
            while not stop_flag.is_set():
                if path.exists():
                    for line in path.read_text(encoding="utf-8").split("\n")[offset:]:
                        if line.rstrip():
                            lines.append(line.rstrip())
                            if on_line:
                                on_line(line.rstrip())
                        offset += 1
                time.sleep(0.35)

        th = threading.Thread(target=reader, daemon=True)
        th.start()
        try:
            out, _ = proc.communicate(timeout=timeout)
            exit_code = proc.returncode
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.communicate()
            return {"ok": False, "error": "timeout", "task_id": "harvest", "lines": lines}
        finally:
            stop_flag.set()
            th.join(timeout=2)
        if exit_code == 0:
            return {"ok": True, "task_id": "harvest", "result": (out or "").strip()[:2000],
                    "lines": lines}
        return {"ok": False, "error": "agent_failed", "exit_code": exit_code,
                "task_id": "harvest", "output": (out or "")[:2000], "lines": lines}
    finally:
        lock.unlink(missing_ok=True)
```

(Импорт `json` добавить в начало `agent.py`.)

- [ ] **Step 4: Endpoint /api/harvest в main.py**

```python
async def _run_harvest() -> None:
    loop = asyncio.get_running_loop()

    def on_line(line: str) -> None:
        _post_event(loop, {"type": "agent:step", "task_id": "harvest", "line": line})

    res = await asyncio.to_thread(agent.run_harvest, on_line=on_line)
    _post_event(loop, {"type": "harvest:done",
                       "ok": res.get("ok"), "error": res.get("error")})


@app.post("/api/harvest")
async def harvest():
    asyncio.create_task(_run_harvest())
    return {"ok": True}
```

- [ ] **Step 5: Тест API — harvest запускается (мок)**

```python
def test_harvest_runs_mocked(client, monkeypatch):
    from server import agent as agent_mod

    def fake_harvest(*, on_line=None, timeout=None, _make_proc=None):
        if on_line:
            on_line("прочитал чатзон")
        return {"ok": True, "task_id": "harvest", "result": "готово", "lines": []}

    monkeypatch.setattr(agent_mod, "run_harvest", fake_harvest)
    r = client.post("/api/harvest")
    assert r.status_code == 200 and r.json()["ok"] is True
    import time
    time.sleep(0.2)
```

- [ ] **Step 6: Прогнать все серверные тесты**

Run: `cd assistant && uv run pytest -v`
Expected: все зелёные (Task 1–5 + новые).

- [ ] **Checkpoint:** тесты зелёные. Коммит НЕ выполняется.

---

### Task 11: Скрипты, README, полный smoke (реальный агент + MCP)

**Files:**
- Create: `scripts/install.sh`, `scripts/run.sh`, `scripts/dev.sh`, `scripts/smoke.sh`
- Create: `README.md`

**Interfaces:**
- Consumes: всё выше.
- Produces: воспроизводимые команды запуска и проверки полного цикла с реальным `claude` (проверка наследования MCP).

- [ ] **Step 1: scripts/install.sh**

```bash
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
uv sync --dev
(cd web && npm install && npm run build)
echo "Установлено. Запуск: ./scripts/run.sh"
```

- [ ] **Step 2: scripts/run.sh и scripts/dev.sh**

```bash
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
exec uv run uvicorn server.main:app --host 127.0.0.1 --port 8700
```

```bash
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
uv run uvicorn server.main:app --host 127.0.0.1 --port 8700 &
UVPID=$!
trap 'kill $UVPID 2>/dev/null || true' EXIT
cd web
npm run dev
```

- [ ] **Step 3: scripts/smoke.sh**

```bash
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
BASE="http://127.0.0.1:${PORT:-8700}"

echo "=== Smoke: создание задачи ==="
TASK=$(curl -sf -X POST "$BASE/api/tasks" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Проверка ассистента: ответь одной строкой в stdout «Smoke OK». И кратко укажи, доступны ли у тебя MCP-серверы (например, chatzone) — да/нет.","importance":"normal","tags":["smoke"]}')
ID=$(echo "$TASK" | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])")
echo "Задача: $ID"

echo "=== Smoke: запуск агента ==="
curl -sf -X POST "$BASE/api/tasks/$ID/run" >/dev/null

echo "=== Smoke: ожидание done (до 180 с) ==="
for i in $(seq 1 90); do
  STATUS=$(curl -sf "$BASE/api/tasks/$ID" | python3 -c "import sys,json; print(json.load(sys.stdin)['status'])")
  if [ "$STATUS" = "done" ]; then break; fi
  sleep 2
done
if [ "$STATUS" != "done" ]; then
  echo "FAIL: задача не решена ($STATUS)" >&2
  exit 1
fi
echo "=== Smoke: результат ==="
curl -sf "$BASE/api/tasks/$ID" | python3 -c "
import sys, json
t = json.load(sys.stdin)
print('STATUS:', t['status'])
print('RESULT:', (t.get('result') or '')[:600])
print('OK')
"
```

Замечание: `python3 -c` здесь — системный интерпретатор, не связанный с проектом; читает только stdin (безопасно).

- [ ] **Step 4: README.md**

```markdown
# Личный ИИ-ассистент

Локальный помощник: веб-морда + очередь задач в текстовых файлах. Мозг —
headless-агент (Claude Code), который сам читает знания, решает задачи,
стримит прогресс и по нажатию «Обновить всё» собирает новое из Чатзона/
jit/почты (harvest).

## Быстрый старт

    ./scripts/install.sh   # uv sync + сборка фронта
    ./scripts/run.sh       # запуск бэкенда на http://127.0.0.1:8700
    ./scripts/dev.sh       # режим разработки (vite dev + прокси)
    ./scripts/smoke.sh     # проверка полного цикла агентом (требует запущенный run.sh)

## Что где лежит

- `state/tasks/` — задачи (markdown, frontmatter: status/priority/importance/…)
- `state/knowledge/` — знания о владельце (систематизирует harvest)
- `state/context/` — дайджесты переписки по дням и источникам
- `state/inbox/` — загруженные файлы (drag&drop на морде)
- `agent/` — сценарии и правила агента

## Как пользоваться

- Создавайте задачу текстом, голосом (кнопка 🎤, Chrome) или файлом —
  ассистент возьмёт её в работу и покажет прогресс в реальном времени.
- «Обновить всё» — собрать недочитанное из Чатзона/jit/почты и завести задачи.
- Любой файл в `state/` можно открыть и поправить вручную — это источник правды.

## Примечания по безопасности

- Внешние действия (отправка сообщений) — только по явному поручению в задаче.
- Секреты в `state/` не хранить; токены не записывать.
```

- [ ] **Step 5: Прогнать все тесты и полный smoke**

Run: `cd assistant && uv run pytest -v` — все тесты зелёные.
Затем, при работающем `run.sh`: `./scripts/smoke.sh` — задача решается реальным агентом, в `result` видно «Smoke OK» и флаг доступности MCP (chatzone и др.).

Это ключевая проверка системного допущения: headless `claude -p` видит те же MCP, что и интерактивная сессия. Если MCP недоступны — в `result` агент напишет «нет доступа», и следующей итерацией подключаем `--mcp-config`/профильный конфиг для headless-запусков (зафиксировано в спеке как fallback).

- [ ] **Checkpoint:** все тесты и smoke зелёные. Коммит НЕ выполняется.

---

## Пост-релизные замечания (вне скоупа v1)

- Почта в harvest (по мере доступности MCP/конфигов).
- Расписание harvest внутри бэкенда (пока — кнопка «Обновить всё» и/или внешний cron: `*/30 * * * * cd assistant && curl -sf -X POST http://127.0.0.1:8700/api/harvest`).
- Автотесты UI (Playwright) — при желании вынести отдельным планом.


### Task 4: Запуск агента (server/agent.py) + сценарии в `agent/`

**Files:**
- Create: `server/agent.py`
- Create: `tests/test_agent.py`
- Create: `agent/system.md`
- Create: `agent/solve.md`
- Create: `agent/harvest.md`

**Interfaces:**
- Consumes: `config.ROOT`, `config.RUNTIME`, `config.AGENT_SYSTEM/SOLVE/HARVEST`, `store.{read_task, append_log, read_log, merge_log, update_task}`.
- Produces:
  - `agent.agent_running(task_id: str) -> bool`
  - `agent.task_prompt(task_id: str) -> str`
  - `agent.run_agent(task_id: str, *, on_line: Callable[[str], None] | None = None, timeout: int | None = None, _make_proc=None) -> dict`
    - результат: `{"ok": bool, "task_id", ...}`; `ok=True` → `status="done"`, `result` = хвост stdout; `ok=False` при занятости (`error="already_running"`), таймауте (`error="timeout"`) или падении агента (`error="agent_failed", exit_code`).
  - `agent.stop_agent(task_id: str) -> bool` (убить по pid из lock-файла).
  - `_default_make_proc(task_id, prompt) -> subprocess.Popen` — реальный запуск `claude`:

```python
["claude", "-p", prompt, "--output-format", "text",
 "--permission-mode", "bypassPermissions"]
```

  cwd=`config.ROOT`, `stdout=PIPE`, `stderr=STDOUT`, `text=True`, `encoding="utf-8"`. Аргумент `_make_proc` инжектится тестами для фейкового процесса. Лок-файл: `config.RUNTIME / f"{task_id}.lock"`, содержит pid; устаревший лок (pid не жив) автоматически счищается при старте.

**Промпт агента (task_prompt):**

```text
# Роль
<содержимое agent/system.md>

# Сценарий «решить задачу»
<содержимое agent/solve.md>

# Текущая задача
<frontmatter + тело задачи из store.read_task>

# Указания для этого запуска
1. Каждый значимый шаг дописывай в файл лога: state/runtime/<task_id>.log
   командой Bash: printf '%s\n' '<строка>' >> 'state/runtime/<task_id>.log'
   (только по одной строке за вызов, без кавычек-конфликтов внутри строки).
2. Файл задачи: state/tasks/<task_id>.md. При завершении работы обнови в его
   frontmatter поля status (done|blocked) и result (краткий вывод), и допиши
   итог в секцию «Журнал».
3. Не выходи за пределы папки assistant/ и не пиши в чужие файлы.
```

- [ ] **Step 1: Падающий тест — запуск успешного фейкового процесса**

```python
import subprocess
import sys
import time
from server import config, store, agent


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    t = store.create_task(text="напиши отчёт")
    return t["id"]
```

Фейковый процесс — обычный `Popen(["python3", "-c", "..."])`, который через мгновение выходит 0; лог-строку пишем ДО запуска (имитация работы агента):

```python
def test_run_agent_success_streams_and_done(tmp_path, monkeypatch):
    task_id = _prep(tmp_path, monkeypatch)
    store.append_log(task_id, "шаг тест")
    received: list[str] = []
    res = agent.run_agent(
        task_id, timeout=10, on_line=received.append,
        _make_proc=lambda tid, prompt: subprocess.Popen(
            [sys.executable, "-c", "import time; time.sleep(0.2)"],
            cwd=str(config.ROOT), stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT, text=True))
    assert res["ok"] is True and res["status"] == "done"
    assert any("шаг тест" in line for line in received)
    final = store.read_task(task_id)
    assert final["status"] == "done"
    assert not agent.agent_running(task_id)
    assert not (config.RUNTIME / f"{task_id}.lock").exists()
```

- [ ] **Step 2: Падающий тест — идемпотентность и таймаут**

```python
def test_run_agent_rejects_when_busy(tmp_path, monkeypatch):
    from server import agent as a
    task_id = _prep(tmp_path, monkeypatch)
    (config.RUNTIME / f"{task_id}.lock").write_text("999999")
    def must_not_start(*args, **kwargs):
        raise AssertionError("процесс не должен запускаться")
    res = a.run_agent(task_id, timeout=5, _make_proc=must_not_start)
    assert res["ok"] is False and res["error"] == "already_running"


def test_run_agent_timeout_marks_log(tmp_path, monkeypatch):
    task_id = _prep(tmp_path, monkeypatch)
    res = agent.run_agent(
        task_id, timeout=0.5,
        _make_proc=lambda tid, prompt: subprocess.Popen(
            [sys.executable, "-c", "import time; time.sleep(30)"],
            cwd=str(config.ROOT), stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT, text=True))
    assert res["ok"] is False and res["error"] == "timeout"
    assert "Таймаут" in store.read_log(task_id)
    assert not (config.RUNTIME / f"{task_id}.lock").exists()
```

- [ ] **Step 3: Падающий тест — промпт не ломается на спецсимволах текста задачи + stop**

```python
def test_task_prompt_embeds_arbitrary_text(tmp_path, monkeypatch):
    task_id = _prep(tmp_path, monkeypatch)
    store.update_task(task_id, tags=["a; b", "c:d"], urgency="due:2026-10-20")
    # task_prompt должен вернуть строку, содержащую текст задачи
    p = agent.task_prompt(task_id)
    assert isinstance(p, str) and "напиши отчёт" in p
    assert "due:2026-10-20" in p


def test_stop_returns_false_when_idle(tmp_path, monkeypatch):
    task_id = _prep(tmp_path, monkeypatch)
    assert agent.stop_agent(task_id) is False
```

(Примечание: `store.update_task` не меняет текст — просто проверяем, что сборка промпта не зависит от спецсимволов тегов.)

- [ ] **Step 4: Прогнать — убедиться, что падают** (`No module named 'server.agent'`, ошибки в сигнатурах).

- [ ] **Step 5: Реализовать agent.py**

```python
import os
import signal
import subprocess
import threading
import time
from pathlib import Path

from server import config, store


def _lock_path(task_id: str) -> Path:
    return config.RUNTIME / f"{task_id}.lock"


def _pid_alive(pid: int) -> bool:
    if pid <= 0:
        return False
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def agent_running(task_id: str) -> bool:
    lock = _lock_path(task_id)
    if not lock.exists():
        return False
    try:
        pid = int(lock.read_text().strip())
    except (OSError, ValueError):
        return False
    return _pid_alive(pid)


def _read_scenario(name: str) -> str:
    p = getattr(config, name)
    if Path(p).exists():
        return Path(p).read_text(encoding="utf-8")
    return ""


def task_prompt(task_id: str) -> str:
    task = store.read_task(task_id) or {}
    role = _read_scenario("AGENT_SYSTEM")
    solve = _read_scenario("AGENT_SOLVE")
    meta_lines = "\n".join(f"{k}: {v}" for k, v in task.items()
                           if k not in ("body", "text", "log"))
    body = task.get("body") or ""
    log_rel = f"state/runtime/{task_id}.log"
    return (
        "# Роль\n" + role +
        "\n\n# Сценарий «решить задачу»\n" + solve +
        "\n\n# Текущая задача\n" + meta_lines + "\n\n" + body +
        "\n\n# Указания для этого запуска\n"
        "1. Каждый значимый шаг дописывай в файл лога: " + log_rel +
        " командой Bash: printf '%s\\n' '<шаг>' >> '" + log_rel + "'\n"
        "2. Файл задачи: state/tasks/" + task_id + ".md. При завершении обнови в "
        "его frontmatter поля status (done|blocked) и result (краткий вывод); "
        "допиши итог в секцию «Журнал».\n"
        "3. Не выходи за пределы папки assistant/ и не пиши в чужие файлы.\n"
    )


def _default_make_proc(task_id: str, prompt: str) -> subprocess.Popen:
    return subprocess.Popen(
        ["claude", "-p", prompt, "--output-format", "text",
         "--permission-mode", "bypassPermissions"],
        cwd=str(config.ROOT), stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT, text=True, encoding="utf-8")


def run_agent(task_id: str, *, on_line=None, timeout: int | None = None,
              _make_proc=None) -> dict:
    timeout = timeout or config.AGENT_TIMEOUT_S
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    lock = _lock_path(task_id)
    # лок с живым pid — занято; лок с мёртвым pid — устарел, счищаем и продолжаем
    if lock.exists():
        try:
            pid = int(lock.read_text().strip())
        except (OSError, ValueError):
            pid = 0
        if _pid_alive(pid):
            return {"ok": False, "error": "already_running", "task_id": task_id}
        lock.unlink(missing_ok=True)
    try:
        prompt = task_prompt(task_id)
        (config.RUNTIME / f"{task_id}.prompt").write_text(prompt, encoding="utf-8")
        store.append_log(task_id, "▶ Агент запущен")
        make_proc = _make_proc or _default_make_proc
        proc = make_proc(task_id, prompt)
        lock.write_text(str(proc.pid))
        lines: list[str] = []
        stop_flag = threading.Event()

        def reader() -> None:
            offset = 0
            while not stop_flag.is_set():
                new = store.read_log(task_id).split("\n")
                while offset < len(new):
                    line = new[offset].rstrip()
                    if line:
                        lines.append(line)
                        if on_line:
                            on_line(line)
                    offset += 1
                time.sleep(0.35)

        th = threading.Thread(target=reader, daemon=True)
        th.start()
        try:
            out, _ = proc.communicate(timeout=timeout)
            exit_code = proc.returncode
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.communicate()
            store.append_log(task_id, "⏱ Таймаут: агент не уложился, выполнение прервано")
            return {"ok": False, "error": "timeout", "task_id": task_id, "lines": lines}
        finally:
            stop_flag.set()
            th.join(timeout=2)
        for line in store.read_log(task_id).split("\n"):
            if line.rstrip():
                lines.append(line.rstrip())
                if on_line:
                    on_line(line.rstrip())
        if exit_code == 0:
            store.merge_log(task_id)
            store.update_task(task_id, status="done", result=(out or "").strip()[-2000:])
            return {"ok": True, "status": "done", "task_id": task_id,
                    "result": (out or "")[:2000], "lines": lines}
        store.append_log(task_id, f"✖ Ошибка агента (exit {exit_code})")
        store.update_task(task_id, status="in_progress")
        return {"ok": False, "error": "agent_failed", "exit_code": exit_code,
                "task_id": task_id, "output": (out or "")[:2000], "lines": lines}
    finally:
        lock.unlink(missing_ok=True)


def stop_agent(task_id: str) -> bool:
    lock = _lock_path(task_id)
    if lock.exists():
        try:
            pid = int(lock.read_text().strip())
        except (OSError, ValueError):
            return False
        if _pid_alive(pid):
            try:
                os.kill(pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            lock.unlink(missing_ok=True)
            return True
        lock.unlink(missing_ok=True)
    return False
```

- [ ] **Step 6: Прогнать тесты — зелёные**

Run: `cd assistant && uv run pytest tests/test_agent.py -v`
Expected: 5 passed.

- [ ] **Step 7: Создать сценарии агента**

`agent/system.md`:

```markdown
# Роль
Ты — личный ИИ-ассистент пользователя (edudorov). Действуешь автономно, но
осторожно. Работаешь внутри папки assistant/. Язык ответов — русский (кроме
имен, кода и идентификаторов).

# Правила
1. Перед решением любой задачи сначала прочитай релевантные знания из
   state/knowledge/ (если они есть — они описывают дела и контекст владельца).
2. Приоритизация: важное с дедлайном выше; то, что блокирует других — выше;
   рутина — ниже. Причины приоритета записывай кратко.
3. Внешние действия (отправка сообщений, создание записей, коммиты) — только
   если задача прямо это поручает, либо спроси подтверждение и переведи задачу
   в статус blocked с вопросом в result.
4. Не выходи за пределы папки assistant/ и не пиши в чужие файлы.
5. Каждый значимый шаг записывай в лог одной строкой (инструкция в задаче).
6. Не выдумывай данные: то, чего не знаешь, честно отмечаешь как неизвестное.
7. Не оставляй секреты, токены и пароли в файлах задач и знаний.
```

`agent/solve.md`:

```markdown
# Сценарий: решить задачу

1. Прочитай файл задачи state/tasks/<id>.md (задача приведена в этом промпте).
2. Прочитай приложенные файлы из state/inbox/, упомянутые в "## Вложения".
3. Прочитай релевантные знания (state/knowledge/) и контекст (state/context/).
4. Определи, что нужно сделать и что уже готово:
   - если задача уже решена по факту — оформи результат и поставь status=done;
   - если нужно уточнение/решение владельца/доступ — сформулируй вопрос,
     поставь status=blocked и запиши вопрос в result;
   - иначе решай поэтапно, после каждого шага — строка в лог.
5. По завершении обнови frontmatter задачи: status (done|blocked) и result
   (краткий, до ~2000 символов), и допиши развёрнутый итог в секцию «Журнал».
6. Не трогай файлы других задач.
```

`agent/harvest.md`:

```markdown
# Сценарий: собрать новое (harvest)

1. Прочитай agent/system.md и state/meta/harvest-state.json (что уже видели).
2. Пройдись по источникам через свои MCP-инструменты, только ЧИТАЯ:
   - Чатзон: недочитанные каналы/треды (chatzone); ничего не отправляй.
   - jit: мои открытые задачи (jit/jira_read); только чтение.
   - Почта: если доступна в этом окружении; только чтение.
3. Обнови дайджесты: state/context/YYYY-MM-DD-<источник>.md — что нового и
   важного (frontmatter: id, source, date, tags). Один файл на источник на день.
4. Создай/обнови задачи в state/tasks/ с полями: source=harvest:<источник>,
   importance по важности, context_links=[дайджест], тег источника.
   Существующие задачи не дублируй — сверяй по теме и context_links.
5. Обнови state/meta/harvest-state.json: {last_run, seen: {источник: маркер}}.
6. Итог в лог: сколько прочитано, сколько задач создано/обновлено.
```

- [ ] **Step 8: Проверить, что claude доступен и headless-запуск собирается**

Run: `cd assistant && claude --version`
Expected: версия CLI. (Полноценный smoke-запуск на реальный агент — Task 11; здесь только наличие бинаря в PATH.)

**Review Focus-пины:** `test_run_agent_rejects_when_busy` (повторный запуск), `test_run_agent_timeout_marks_log` (зависший агент), `test_task_prompt_embeds_arbitrary_text` (произвольное тело задачи) закрывают три пункта Review Focus.

- [ ] **Checkpoint:** тесты зелёные, `claude` виден в PATH. Коммит НЕ выполняется.

---

### Task 5: REST API + WebSocket (server/main.py)

**Files:**
- Create: `server/main.py`
- Create: `tests/test_api.py`

**Interfaces:**
- Consumes: `store`, `scoring.compute_score`, `agent.run_agent` / `agent.stop_agent`, `config.WEB_DIST/HOST/PORT`.
- Produces: `main.app: FastAPI` (uvicorn запускает его), `main._post_event(loop, event)` — рассылка событий в WS-клиентов (используется из потоков), `main.clients: set[WebSocket]`.

Эндпоинты v1: `GET /api/tasks` (фильтры `status/tag/q`), `POST /api/tasks`, `GET /api/tasks/{id}`, `PATCH /api/tasks/{id}`, `POST /api/tasks/{id}/run`, `POST /api/tasks/{id}/stop`, `POST /api/upload`, `GET /api/knowledge`, `GET /api/context`, `GET /api/context/{file}`, `GET /api/health`, WS `/ws/tasks`.

Правила: `POST /api/tasks` считает `scoring.compute_score` и сохраняет `priority`; `PATCH` пересчитывает `priority` при изменении `importance/urgency/tags/status`; `duplicate_of` возвращается вместо создания; статика из `web/dist` монтируется на `/` только если папка существует.

- [ ] **Step 1: Падающий тест API**

```python
from fastapi.testclient import TestClient
import pytest
from server import main, agent, config, store, scoring


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.KNOWLEDGE, config.CONTEXT):
        d.mkdir(parents=True)
    return TestClient(main.app)


def test_create_and_list(client):
    r = client.post("/api/tasks", json={"text": "высокий приоритет",
                                        "importance": "high"})
    assert r.status_code == 200
    task = r.json()
    assert task["status"] == "open"
    assert task["priority"] > 0
    client.post("/api/tasks", json={"text": "обычное"})
    ids = [t["text"] for t in client.get("/api/tasks").json()]
    assert ids[0] == "высокий приоритет"  # сортировка по приоритету


def test_duplicate_returns_reference(client):
    a = client.post("/api/tasks", json={"text": "одна и та же формулировка"}).json()
    b = client.post("/api/tasks", json={"text": "  одна и та же   формулировка  "}).json()
    assert b.get("duplicate_of") == a["id"]


def test_patch_recomputes_priority(client):
    t = client.post("/api/tasks", json={"text": "задача", "importance": "low"}).json()
    low = t["priority"]
    t2 = client.patch(f"/api/tasks/{t['id']}", json={"importance": "high"}).json()
    assert t2["priority"] > low


def test_upload_saves_to_inbox(client):
    r = client.post("/api/upload", files={"files": ("note.txt", b"hello", "text/plain")})
    assert r.status_code == 200
    rel = r.json()["files"][0]
    assert (config.INBOX / rel).read_text() == "hello"
```

- [ ] **Step 2: Прогнать — убедиться, что падают** (`No module named 'server.main'`).

- [ ] **Step 3: Реализовать main.py**

```python
import asyncio
from pathlib import Path

from fastapi import FastAPI, File, HTTPException, UploadFile, WebSocket, WebSocketDisconnect
from fastapi.staticfiles import StaticFiles

from server import agent, config, scoring, store

app = FastAPI(title="Личный ИИ-ассистент")
clients: set[WebSocket] = set()


def _post_event(loop: asyncio.AbstractEventLoop, event: dict) -> None:
    async def _send() -> None:
        for ws in list(clients):
            try:
                await ws.send_json(event)
            except Exception:
                clients.discard(ws)
    asyncio.run_coroutine_threadsafe(_send(), loop)


def _task_card(task_id: str) -> dict:
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    prio, reason = scoring.compute_score(t)
    return {**t, "priority": prio, "score_reason": reason}


@app.get("/api/health")
async def health():
    return {"ok": True, "running": sum(1 for t in store.list_tasks(status="in_progress"))}


@app.get("/api/tasks")
async def list_tasks(status: str | None = None, tag: str | None = None, q: str | None = None):
    tasks = store.list_tasks(status=status, tag=tag, q=q)
    out = []
    for t in tasks:
        prio, reason = scoring.compute_score(t)
        out.append({**t, "priority": prio, "score_reason": reason})
    return out


@app.post("/api/tasks")
async def create_task(payload: dict):
    text = (payload.get("text") or "").strip()
    attachments = payload.get("attachments") or []
    if not text and not attachments:
        raise HTTPException(400, "text or attachments required")
    if not text:
        text = "Разобрать вложения: " + ", ".join(f"`{a}`" for a in attachments)
    try:
        t = store.create_task(
            text=text,
            attachments=attachments or None,
            source=payload.get("source") or "web",
            importance=payload.get("importance") or "normal",
            tags=payload.get("tags"),
            context_links=payload.get("context_links"),
        )
    except ValueError as e:
        raise HTTPException(400, str(e))
    if t.get("duplicate_of"):
        return t
    prio, reason = scoring.compute_score(t)
    t = store.update_task(t["id"], priority=prio)
    loop = asyncio.get_running_loop()
    _post_event(loop, {"type": "task:created", "task": {**t, "score_reason": reason}})
    return {**t, "score_reason": reason}


@app.get("/api/tasks/{task_id}")
async def get_task(task_id: str):
    return _task_card(task_id)


@app.patch("/api/tasks/{task_id}")
async def patch_task(task_id: str, payload: dict):
    allowed = {"status", "importance", "urgency", "tags",
               "context_links", "attachments", "owner"}
    fields = {k: v for k, v in payload.items() if k in allowed}
    if not fields:
        raise HTTPException(400, "нет допустимых полей")
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    t = store.update_task(task_id, **fields)
    prio, reason = scoring.compute_score(t)
    if "priority" not in fields:
        t = store.update_task(task_id, priority=prio)
    loop = asyncio.get_running_loop()
    _post_event(loop, {"type": "task:status", "task_id": task_id,
                       "status": t.get("status")})
    return {**t, "priority": prio, "score_reason": reason}


async def _run_task(task_id: str) -> None:
    loop = asyncio.get_running_loop()

    def on_line(line: str) -> None:
        _post_event(loop, {"type": "agent:step", "task_id": task_id, "line": line})

    res = await asyncio.to_thread(agent.run_agent, task_id, on_line=on_line)
    _post_event(loop, {"type": "agent:done", "task_id": task_id,
                       "ok": res.get("ok"), "status": res.get("status"),
                       "error": res.get("error")})


@app.post("/api/tasks/{task_id}/run")
async def run_task(task_id: str):
    if not store.read_task(task_id):
        raise HTTPException(404, "task not found")
    if agent.agent_running(task_id):
        raise HTTPException(409, "уже выполняется")
    asyncio.create_task(_run_task(task_id))
    return {"ok": True, "task_id": task_id}


@app.post("/api/tasks/{task_id}/stop")
async def stop_task(task_id: str):
    stopped = agent.stop_agent(task_id)
    return {"ok": stopped, "task_id": task_id}


@app.post("/api/upload")
async def upload(files: list[UploadFile] = File(...)):
    saved = []
    for f in files:
        data = await f.read()
        rel = store.save_inbox_attachment(f.filename or "file", data)
        saved.append(rel)
    return {"files": saved}


@app.get("/api/knowledge")
async def knowledge():
    return store.read_knowledge()


@app.get("/api/context")
async def context():
    return store.read_context()


@app.get("/api/context/{file}")
async def context_file(file: str):
    try:
        return {"content": store.read_context_file(file)}
    except ValueError:
        raise HTTPException(404, "file not found")


@app.websocket("/ws/tasks")
async def ws_tasks(websocket: WebSocket):
    await websocket.accept()
    clients.add(websocket)
    try:
        await websocket.send_json({"type": "hello"})
        while True:
            msg = await websocket.receive_text()
            if msg == "ping":
                await websocket.send_text("pong")
    except WebSocketDisconnect:
        pass
    finally:
        clients.discard(websocket)


if config.WEB_DIST.exists():
    app.mount("/", StaticFiles(directory=str(config.WEB_DIST), html=True),
              name="static")
```

- [ ] **Step 4: Прогнать API-тесты — зелёные**

Run: `cd assistant && uv run pytest tests/test_api.py -v`
Expected: 5 passed.

- [ ] **Step 5: WS-тест (отдельный) — hello + pong**

```python
def test_ws_hello_and_pong(client):
    with client.websocket_connect("/ws/tasks") as ws:
        assert ws.receive_json() == {"type": "hello"}
        ws.send_text("ping")
        assert ws.receive_text() == "pong"
```

Добавить в `tests/test_api.py`. Прогнать: `uv run pytest tests/test_api.py -v` — 6 passed.

- [ ] **Checkpoint:** тесты зелёные. Коммит НЕ выполняется.


