# Модель данных (проектное расширение)

Дата: 2026-11-04. База — существующая файловая модель (см. CURRENT_ARCHITECTURE.md §3). Нормализация: одна сущность Task с типами, артефакты каталогом, знания md-файлами с расширенным frontmatter.

## Сущности и носители

| Сущность | Носитель | Новые поля (optional) |
|---|---|---|
| Task | state/tasks/**/<id>.md (frontmatter) | workflow_id, stage_name, stage_deps[], stage_join, stage_retry, rework_of, skill_version, quality[], artifacts[] |
| Skill | state/skills/<slug>/skill.md | status (draft/published/deprecated/archived), published_version, workflow (inline или файл) |
| SkillVersion | versions/v<N>-skill.md + versions/index.json | номер версии, ts, комментарий, автор, sha256 |
| WorkflowDefinition | state/skills/<slug>/workflow.json | nodes (id, type, agent_role, instructions, tools, inputs, outputs), edges, policies (retry, timeout, quality) |
| WorkflowRun | родительская задача + дети (существующие) | финальный результат — result родителя |
| StepRun | дочерняя задача (существующая) | stage-поля выше |
| KnowledgeEntry | state/knowledge/*.md | scope, kind, status, applies_to, refs, decided_by/at, revisit_if, version, history |
| DecisionRecord | KnowledgeEntry kind=rejected | service, area, code_ref, reason, revisit_if |
| Artifact | state/artifacts/<task_id>/ + manifest.jsonl | id, type, path, sha256, created_by_step, attempt |
| AgentProfile | state/meta/agent-profiles.json | role, caps, tools, preferred harness/model, safety |
| ExecutionEvent | state/meta/events.jsonl | event_id, ts, task_id, stage, attempt, actor, type, payload |

## Ключи и целостность

- Первичный ключ задачи — id (глобальный счётчик уже есть). Ссылки
  parent/children/part_index — существующие; stage_deps ссылается на
  stage_name детей (валидация при старте workflow: ацикличность, все deps
  существуют, обязательные узлы достижимы).
- Атомарность переходов — mkdir-аренды (не меняем). Конкурентный доступ —
  RLock store (не меняем). Повторные события — release идемпотентен по
  владельцу аренды (409 зомби уже реализовано, main.py:944-952).

## Индексы

- SQLite FTS5 (search_index.py) — добавить таблицу knowledge
  (текст+scope+kind+status) в фазе Knowledge Engine.
- Артефакты: manifest.jsonl на задачу; глобальный поиск не нужен на первой фазе.

## Правила удаления/архивации

- Задачи: существующий archive (archived_from).
- Навыки: archived = enabled=false + статус archived (каталог с опытом не удалять).
- Знания: только статусы (archived/superseded), физическое удаление — вручную.

## Политики доступа

Локальный доверенный loopback (существующая модель); мост — bearer-токен.
Разделение прав пользователей не требуется (один владелец); гранулярность
«агент имеет права запуска, а не владельца» — через tool-allowlist профиля
агента (фаза Agent Profiles).
