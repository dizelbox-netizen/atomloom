# Дизайн Knowledge Engine (проект)

Дата: 2026-11-04. Эволюция state/knowledge + experience.md.

## 1. Области (scope)

global | skill:<имя> | project:<имя> | service:<имя> | func:<сервис>:<область> | task:<id>.
Наследование при сборке контекста: task → func → service → project → skill →
global (от частного к общему); конфликт — приоритет частного. Знания одного
проекта не попадают в другой (scope-фильтр обязательный).

## 2. Запись знаний (md + frontmatter)

id, scope, kind (rule|practice|decision|rejected|pitfall|reference), title,
тело, applies_to, refs (ссылки/коммиты), source (task/skill), status
(proposed|validated|rejected|superseded|stale|archived), decided_by/at
(для решений), revisit_if (условие пересмотра), created/reviewed, version,
history.

Совместимость: существующие файлы без frontmatter = validated/global.

## 3. Память отклонённых рекомендаций (мастер-промпт §10)

- kind=rejected: id рекомендации, сервис, область, code_ref (путь+символ),
  описание проблемы, отклонённое предложение, причина отказа, кто/когда
  решил, revisit_if, ссылка на исходную задачу.
- При новом аудите агент обязан запросить
  GET /api/knowledge/search?kind=rejected&service=... — гибрид: структурные
  поля (code_ref, service, kind) + текстовый поиск (context.py).
- Совпадение и актуально → не предлагать как новое (можно предложить
  пересмотр, если выполнено revisit_if). Отклонённое не удаляется: владелец
  видит, что исключено и почему (фильтр kind=rejected в KnowledgeWindow).

## 4. Пополнение (контролируемое)

- Автопредложение при release: записи в статусе proposed (KNOWLEDGE_PROPOSED).
- Валидация владельцем: POST /api/knowledge/<id>/validate | reject | supersede.
- Опыт навыков остаётся (experience.md); важные правила «повышаются» до
  KnowledgeEntry scope=skill.
- Все изменения — в audit-журнале (actions-audit.jsonl).

## 5. Поиск

- Фаза 1: context.py (TF-IDF in-memory) + фильтры scope/kind/status.
- Фаза 2: FTS5-индекс знаний по образцу search_index.py, инкрементальное
  обновление.

## 6. API

GET /api/knowledge (список+фильтры), POST /api/knowledge (создать →
proposed), GET/PATCH /api/knowledge/<id>, POST .../validate|reject|supersede,
GET /api/knowledge/search.

## 7. Достоверность

Проверка актуальности — структурная (даты, refs, revisit_if, статус), а не
субъективная оценка LLM. Неподтверждённые (proposed) знания помечаются при
подстановке в контекст.
