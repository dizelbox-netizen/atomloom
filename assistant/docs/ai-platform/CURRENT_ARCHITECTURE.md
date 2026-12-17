# Текущая архитектура ассистента (Architecture Baseline)

Дата аудита: 2026-11-04 (задача 2026-11-03-T384, агент claude#1).
Статус: **найденная реализация** (не гипотезы) — всё проверено по коду.

## 1. Общий контур

Личный AI-ассистент: FastAPI-бэкенд + React-SPA + файловое состояние + фоновые
агентские циклы. Всё живёт в одном репозитории `assistant/`, состояние — в
`state/` (не в БД).

```
Владелец ──> web/ (React SPA, :8700 static) ──> server/ (FastAPI /api/*, /ws/tasks)
                     │                                    │
                     │ WS live-стрим                      ├─ state/ (tasks, skills, knowledge, leases, runtime)
                     └──────────────────────────────>     ├─ bridge: exec/fetch/db/llm/mcp/tts (вне песочницы)
                                                          ├─ orchestrator: слоты claude#N, scoring, autoscale
                                                          └─ runner: встроенный движок (function-calling цикл)

agent-loop.sh (claude#1, codex, opencode) ──> GET /api/tasks/next (lease) ──> CLI-агент ──> release
```

## 2. Стек

| Слой | Технологии |
|---|---|
| Backend | Python 3, FastAPI (server/main.py ~1664 строк + 4 роутера), threading (не asyncio-приложение), uvicorn |
| Frontend | React 18.3 + TypeScript 5.6, Vite 6, Tailwind 4, без роутера (SPA с модалками), mermaid/katex лениво, vitest |
| Хранение | Файловая система: `state/tasks/**.md` (frontmatter), `state/skills/<имя>/`, `state/knowledge/*.md`, `state/leases/<id>/`, `state/logs/*.log`, `state/meta/*.json(l)` |
| Индекс | SQLite/WAL + FTS5 только для задач (`state/databases/assistant/tasks.index.db`); поиск по знаниям — in-memory TF-IDF-подобный (context.py) |
| Внешняя БД | pgdb.py — SQL-клиент к внешним PostgreSQL (oms-шарды через warden), read-only по умолчанию |
| Интеграции | MCP o3 (чатзон, jira, gitlab, confluence, monitoring...), bridge HTTP/exec, email, TTS |
| Тесты | pytest 17 файлов (~4800 строк), scripts/check.sh = pytest+build+ruff+mypy, scripts/smoke.sh E2E |

## 3. Модель данных

- **Задача** — файл `state/tasks/<ГГГГ>/<ММ>/<ДД>/<id>.md`. Правды — файл;
  SQLite — только поисковый индекс. Запись сериализована `RLock` +
  атомарный `tmp + os.replace`. Поля frontmatter: `id, status (open|in_progress|
  done|blocked|dropped|scheduled|archived), priority, importance, tags, needs,
  runner, parent, children, part_index, subtask, executor, attempts, assignee,
  lease_until, result, history[], skill, skill_inputs, run_mode, schedule_*, …`.
  Секции тела: «Что нужно сделать», «План» (дерево чекбоксов), «Уточнения»,
  «Вложения», «Журнал».
- **Навык** — каталог `state/skills/<slug>/`: `skill.md` (шаблон задачи с
  frontmatter: inputs, success_criteria, max_concurrent, misfire_policy,
  run_mode, schedule_text, runner, needs, solve_script…), `experience.md`
  (накапливаемый опыт), `scripts/`, `runs.jsonl`, `versions/<ts>-skill.md`
  (снапшоты перед правками).
- **Знания** — `state/knowledge/*.md` + `state/context/*.md` (дайджесты) +
  `state/inbox/<дата>/` (вложения).
- **Аренда** — каталог `state/leases/<task_id>/owner.json`
  `{agent, pid, host, started, lease_until}`; захват = атомарный `mkdir`.

## 4. Ключевые подсистемы (server/)

| Модуль | Ответственность |
|---|---|
| store.py (1706) | CRUD задач/навыков, frontmatter, план, уточнения, опыт навыков, вложения, выдача файлов |
| main.py (1664) | API: tasks (next/claim/heartbeat/release/run/stop/note/plan), skills v3, knowledge/context/inbox, WS /ws/tasks, sweep-циклы, зомби-reaper |
| leases.py | Атомарные аренды (mkdir), heartbeat, release, sweep протухших, LEASE_MAX_ATTEMPTS=5 → dead-letter |
| queue_service.py | Правила очереди: фильтры (родители/отключённые агенты/needs), anti-thrash (cooldown, backoff, released_open_at), история |
| plan.py | Декомпозиция текста на ≤4 подзадачи (parent/children, part_index), агрегация результатов советником (LLM) |
| scheduler.py + schedule.py | Расписание навыков: cron/интервал/свободный текст, tick 15 с, misfire (skip|queue), supersede дубликатов |
| orchestrator.py | Слоты claude#N, caps-роутинг, scoring (priority + learning.predict_success − штраф attempts), autoscale |
| runner.py | Встроенный движок: function-calling цикл до tool finish, heartbeat аренды, решает ТОЛЬКО подзадачи |
| bridge.py | /api/bridge/{exec,fetch,db,llm,mcp,tts} — реальные сеть/БД/MCP вне песочницы агента |
| llm.py | Провайдеры (openai-совместимые внутренние o3 + внешние), роли исполнитель/советник, circuit breakers, метрики |
| context.py / search_index.py | Retrieval по tasks/knowledge/context/inbox/skills (в памяти) и FTS5 по задачам |
| security.py | Bearer-токен для /api/bridge/* (loopback — без), SSRF-guard, CSWSH/Origin middleware, audit JSONL |
| observability.py / audit.py / learning.py | Журналы циклов (JSONL), аудит действий, онлайн-logreg успеха для scoring |

## 5. Жизненный цикл задачи (кратко, детали в EXISTING_TASK_LIFECYCLE.md)

`open` → claim (атомарный mkdir + status=in_progress, attempts+1) → работа +
heartbeat (TTL 1800 c, sweep каждые 30 c; «живая работа» = свежий runtime-лог
продлевает аренду) → release(done|blocked|open|dropped). 5 неудач →
blocked+dead_lettered. Родители (parent/children) не берутся из очереди;
автопилот решает только подзадачи; после всех детей — агрегация советником.

## 6. Frontend (web/src, ~9.7k строк)

Один SPA (`App.tsx`): TaskBoard (фильтры) | TaskDetailPanel (план-дерево,
чат-таймлайн, подзадачи, история) + Composer (задача/навык/декомпозиция) +
модалки: SkillsPanel (список/карточка/форма/preview/run/архив), SettingsPanel
(LLM/роли/MCP/notify/email), DiagnosticsPanel (агенты, вкл/выкл T365, метрики),
KnowledgeWindow (read-only знания), ThreadRegistry. WS-события:
`agent:step`, `task:*`, `skill:updated`, `knowledge:changed`, `harvest:done`.
Собственный markdown-рендерер (896 строк): callouts, details, чек-листы,
таблицы, mermaid, katex, спарклайны, лайтбокс.

## 7. Чего НЕТ (пробелы относительно целевой платформы)

1. Версионирование навыков: снапшоты есть, но нет API списка/rollback/публикации; «опубликованная версия» не фиксируется задачей при запуске.
2. Workflow Engine: зависимости этапов, DAG, параллельные ветви с join-политиками, quality gates, rework-циклы — всего нет; есть только плоский parent/children + «решать все» + агрегация.
3. Типы узлов (TOOL_ACTION, HUMAN_APPROVAL, QUALITY_GATE, CONDITIONAL_BRANCH) — отсутствуют.
4. Knowledge Engine: знания — плоские md-файлы без метаданных (scope, статус подтверждения, версия, условия устаревания); память отклонённых рекомендаций отсутствует.
5. Agent Profiles: есть только caps + runner; профилей ролей (Architect/Reviewer/...) и подбора по историческому качеству нет.
6. Артефакты: результат ≤2000 симв. в frontmatter + inbox-файлы; отдельной сущности артефактов (тип, версия, связь с попыткой) нет.
7. Event log: разрозненные JSONL + history в frontmatter; единого типизированного событийного журнала нет.
8. Авторизация/роли: доверенный loopback; RBAC нет.
9. Evaluation Engine (эталонные задачи, сравнение версий навыков) — нет.
10. Визуальный редактор workflow / монитор многоагентной задачи в UI — нет (графовой библиотеки в зависимостях нет).
