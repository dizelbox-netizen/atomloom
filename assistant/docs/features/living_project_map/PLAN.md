# PLAN — Фича 23/30: Живая карта проектов (задача 2026-11-30-T1519)

Дата: 2026-11-30, агент opencode#2 (run 9cfd987a0376).

## Цель

Навигационная карта зависимостей между Task, Skill, знаниями/решениями,
сервисами, code_ref и документами: при изменении сервиса ассистент показывает
затронутые задачи, решения, документацию и скилы, ничего не меняя сам.

## MVP (выбранный вариант)

Пересобираемый индекс прямых связей поверх markdown-состояния `state/` +
ручные рёбра в `state/graph/edges.json`. Никакого графового сервера/SQLite.

Альтернативы:
1. **Постоянный граф в SQLite** — отвергнуто: дублирует источник истины
   (markdown), миграции, а связи полностью выводимы из frontmatter.
2. **LLM-извлечение связей из текстов** — отвергнуто в MVP: недетерминированно,
   промпт требует только проверенные прямые связи; LLM-связи оставлены как
   proposed-ручные рёбра (человек подтверждает).

## Схема данных

- EntityRef: `{kind, id, scope?}`; kinds: task | skill | knowledge | decision | service | code_ref | doc.
- RelationEdge: `{edge_id, from, to, relation, source_ref, status, confidence, created_at, created_by, note?}`;
  status: `confirmed` (из frontmatter, факт) | `inferred` (известный сервис в тексте/тегах — пониженная уверенность) | `proposed` (ручное, не подтверждено) | `rejected`.
- Хранилище ручных рёбер: `state/graph/edges.json` (`schema_version`, `edges[]`).
- Производные рёбра не хранятся: пересборка из state/ при запросе (TTL-кэш 60 с, lock).

## Извлекаемые связи (только прямые, из frontmatter/структурных полей)

| from | to | relation | источник |
|---|---|---|---|
| task | doc | attachment | tasks frontmatter `attachments` |
| task | task | relates | frontmatter `context_links` (task id) |
| task | task | duplicate_of | `duplicate_of` |
| task | task | schedule_of | `schedule_parent` |
| task | skill | runs_skill | frontmatter `skill` |
| task | service | mentions_service | тег = имя известного сервиса (inferred, conf 0.5) |
| decision | task | decides | knowledge `related_tasks` |
| knowledge | task | sourced_from | knowledge `source_task` |
| knowledge | service | about_service | knowledge `service` |
| knowledge | code_ref | touches_code | knowledge `code_ref` |
| knowledge | knowledge | depends_on | `dependency_refs` |
| knowledge | knowledge | supersedes | `supersedes` |
| knowledge | doc | refs | knowledge `refs` |

Ручные рёбра: propose (любые kinds) → approve/reject владельцем.

## API

- `GET /api/graph/neighbors?kind=&id=&viewer=` — рёбра сущности (обе стороны).
- `GET /api/graph/impact?kind=&id=&depth=&max_nodes=&viewer=` — радиус влияния
  (обратная достижимость: что затронет изменение сущности).
- `POST /api/graph/edges/propose` — ручное ребро (status=proposed).
- `POST /api/graph/edges/{edge_id}/approve|reject` — подтверждение (владелец).

ACL: personal-скоуп знаний и acl[]-записи скрыты для viewer=agent ДО выборок
графа (рёбра, ведущие к скрытой сущности, не возвращаются — даже id).

## Feature flag / откат

- Флаг: `ASSISTANT_GRAPH_ENABLED=1` (config), выключение скрывает роуты и UI-панель (панель пустая).
- Откат: модуль изолирован, роуты и панель удаляются без затрагивания хранилищ.

## Тесты

Unit: извлечение каждого типа связи, дедуп (один источник дважды → одно ребро),
удалённая сущность (нет падения, ребро помечено), TTL-кэш, лимиты impact.
API: propose/approve/reject, proposed ≠ confirmed, ACL (personal не виден
агенту, даже id), 404/400. Интеграционный E2E: TestClient — создать задачу,
знание, связь, neighbors, impact.
