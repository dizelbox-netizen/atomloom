# Целевая архитектура платформы (проектное решение)

Дата: 2026-11-04. Статус: **проект** — эволюция текущего кода, без замены работающих механизмов.

## 0. Принцип

Не строить второй Task Manager / Skill Registry / Dispatcher. Расширять
существующие подсистемы точечно. Целевое состояние — надстройка над
store.py/leases.py/plan.py/orchestrator.py, а не параллельные сущности.

## 1. Соответствие: существующее → целевое

| Целевая подсистема (master prompt) | Носитель сегодня | Стратегия |
|---|---|---|
| Skill Management | store.py skills v3 + SkillsPanel | расширить: версии, статусы, clone/export, workflow в шаблоне |
| Task Management | store.py + queue_service | расширить: составные задачи уже есть (parent/children); добавить зависимости этапов |
| Workflow Engine | plan.py (зачаток) | НОВЫЙ модуль server/workflow.py, работающий ПОВЕРХ parent/children |
| Agent Orchestration | orchestrator.py + leases.py | расширить: профили агентов, выбор по качеству уже есть (learning) |
| Harness Gateway | agent-loop.sh адаптеры + runner.py | НОВЫЙ server/harness.py: единый контракт запуска/событий/результата |
| Knowledge Engine | state/knowledge + experience.md | НОВЫЙ server/knowledge.py: структурированные записи знаний |
| Quality Engine | success_criteria (текст) | НОВЫЙ server/quality.py: типизированные проверки |
| Context Engine | context.py retrieval | расширить сборкой контекста этапа |
| Observability | observability/audit/JSONL | добавить event log этапов |
| Security & Governance | security.py | расширить политики подтверждений |

## 2. Сущности и хранение (эволюция файловой модели)

Сохраняем файлы как источник правды (SQLite — индексы). Новое:

- **Skill version** — `state/skills/<slug>/versions/v<N>-skill.md`: при
  publish снапшот фиксируется с монотонным номером; задача-экземпляр при
  запуске записывает `skill_version: v<N>` в frontmatter. Редактирование
  всегда черновика (текущий skill.md); «публикация» = фиксация версии.
  Обратная совместимость: отсутствие skill_version = «latest» (старые навыки
  работают как одноэтапные).
- **Workflow definition** — `state/skills/<slug>/workflow.json` (или поле
  `workflow` в frontmatter): узлы (этапы) + рёбра (зависимости). Этап = подзадача
  (переиспользует parent/children!). Новых таблиц не создаём.
- **WorkflowRun** — сам факт исполнения уже выражается деревом задач
  (родитель + дети); дополнительные атрибуты этапа (status машины состояний,
  попытки, качество) — расширение frontmatter подзадач: `stage_status,
  stage_deps, stage_join, stage_retry, stage_review`.
- **Knowledge entry** — `state/knowledge/*.md` получают расширенный
  frontmatter: `scope (global|skill|project|service|func|task), kind
  (rule|decision|rejected|practice|pitfall), status (proposed|validated|
  rejected|superseded|stale|archived), refs, applies_to, expires`. Файлы без
  этих полей = validated/global (совместимость).
- **DecisionRecord (отклонённые рекомендации)** — знание kind=rejected с
  полями `service, area, code_ref, reason, decided_by, decided_at, revisit_if`.
- **Артефакты** — `state/artifacts/<task_id>/` + manifest.jsonl; файлы
  skills/задач ссылаются по имени (уже есть GET /api/inbox и GET
  /api/context/{file} с allowlist).

## 3. Workflow Engine (server/workflow.py)

- Граф: этапы = дочерние задачи родителя; зависимости — поле `stage_deps`
  (список part_index/имён этапов). Ready-этап = все deps done (join-политики:
  all по умолчанию, any|quorum при stage_join).
- Типы узлов (мастер-промпт §13) маппятся на исполнителей:
  - AGENT_TASK — обычная подзадача (клики-агенты или engine);
  - TOOL_ACTION — solve_script (fastpath) — уже существует;
  - HUMAN_APPROVAL — задача со статусом blocked + маркер approval (владелец
    подтверждает note-ом; воркер переоткрывает следующий этап);
  - QUALITY_GATE — fastpath-скрипт проверки, выход 0 = pass;
  - CONDITIONAL_BRANCH — предикат над skill_inputs/результатами (ограниченный
    DSL-парсер, НЕ eval произвольного кода);
  - PARALLEL_FORK/JOIN — сами parent/children + deps;
  - RESULT_AGGREGATION — существующая plan.aggregate;
  - KNOWLEDGE_UPDATE / SUBWORKFLOW — фазы 2+.
- Машина состояний этапа: подмножество текущих статусов + производные
  (WAITING_APPROVAL = blocked+approval, REWORK_REQUIRED = open+rework_note).
  Все переходы — через существующие API (claim/release/PATCH), прямых правок
  файлов нет.
- Retry/rework: attempts + next_claim_after переиспользуются; rework =
  release open с заметкой замечаний (уже работает) + поле rework_of (версия
  результата).
- Восстановление: состояние — в файлах; sweep уже возвращает «зависшие»
  этапы в очередь; дополнительного WAL не нужно (локальный инструмент).

## 4. Harness Gateway (server/harness.py)

Единый контракт: `launch(spec) -> handle`, события потока (нормализация уже
есть в agent-loop cli_json_events — переносится на сервер для engine),
`cancel(handle)`, `result(handle)`. Внутри: engine — прямой вызов, CLI —
через существующий механизм слотов/очереди. Не считать harness одинаковыми:
различия (stream-json vs --json vs none) объявлены в реестре адаптеров,
недостающее — «нет», а не заглушка.

## 5. Knowledge Engine (server/knowledge.py)

- Единая точка чтения/поиска знаний: scope-фильтры, статусы, гибридный
  поиск (уже есть context.py TF-IDF + опционально FTS5-индекс, как у задач).
- Память отклонённых рекомендаций: при новом аудите агент обязан запросить
  kind=rejected по service/code_ref; совпадение — нельзя выдавать как новую
  рекомендацию без новых оснований (проверка в промпте навыка + API-подсказка
  `GET /api/knowledge/search?scope=...`).
- Контролируемое пополнение: знания создаются в статусе proposed, валидирует
  владелец (или явное правило навыка); аудит в actions-audit.jsonl.

## 6. Quality Engine (server/quality.py)

- success_criteria навыка → структурированные проверки (список):
  schema (JSON-путь/тип), script (fastpath exit code), reviewer (независимый
  агент — отдельная задача ревью), human (approval).
- Результаты проверки — в frontmatter этапа `quality: [...]` с evidence
  (пути логов/артефактов). FAIL → rework-этап (см. workflow).
- «Нет проверки» ≠ «прошло»: отсутствие quality-записи помечается как
  unchecked.

## 7. UI (эволюция web/src)

- SkillsPanel: вкладка «Версии» (список, diff позже, rollback), статусы.
- TaskDetailPanel: для workflow-задач — DAG-вид этапов. Библиотека — mermaid
  (УЖЕ в зависимостях) для рендера графа; тяжёлые редакторы (reactflow) не
  добавлять на первом шаге — редактор списка этапов + зависимостей (формы).
- Экран этапа = существующая карточка подзадачи + лог + попытки.
- KnowledgeWindow: фильтры scope/status, подтверждение/отклонение знаний.

## 8. Приоритеты реализации (сводно с master prompt §47)

1. Корректность аренд/переходов (уже сильная сторона — не ломать).
2. Безопасность: никакого eval, весь человеческий approval — явно.
3. Совместимость: все новые поля optional; старые навыки/задачи работают.
4. Фича-флаги: `WORKFLOW_ENABLED`, `KNOWLEDGE_V2_ENABLED` в config.py.

## 9. Риски

- Одно-процессная модель (RLock) — достаточна для личного инструмента;
  при переносе аренд в Pg (pgdb уже есть) — позже, по необходимости.
- Mermaid как DAG-вьюер — read-only; полноценный drag-n-drop редактор —
  отдельная фаза, не блокирует бэкенд-логику.
- LLM-агрегация и ревью зависят от локальных моделей Ozon (память владельца:
  внешние платные не использовать по умолчанию).
