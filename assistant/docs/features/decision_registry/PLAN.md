# Реестр решений (Decision Registry) — план MVP

Промпт 20/30 (пакет «30 промтов», волна P0 «Качество/объективность»), задача T1496.

## Цель
Управляемое хранилище существенных решений с аргументами, альтернативами,
областью действия и условиями пересмотра. Сценарий: «отказались от Redis →
через месяц другой агент снова предлагает → реестр находит решение, объясняет
отказ, проверяет условия; при изменении условий — предложение пересмотра,
старое решение не отменяется».

## Микро-штурм: варианты
| Вариант | Плюсы | Минусы | Решение |
|---|---|---|---|
| A. Параллельный ADR Store (state/decisions/*.md + свой store) | изоляция | дублирует knowledge engine, два источника правды, нарушение предусловия промпта | отклонён |
| B. Расширить Knowledge Engine (записи kind=decision/rejected + фасад decisions.py) | переиспользует статусы/версии/историю/revisit_if/поиск; единый источник правды; явно требуется промптом | новые поля в _FIELDS (обратно совместимы) | **выбран** |
| C. Таблица в Postgres (bridge/db) | SQL/FTS5 из коробки | новая зависимость состояния, без нужды | отклонён |

## MVP
- **Модель**: DecisionRecord поверх записи знаний: decision_type
  (accepted/proposed/rejected/exception), topic + topic_norm (similarity key),
  problem, alternatives, rejected_options, choice, reason, revisit_if,
  related_tasks, revisits (связь предложения пересмотра со старым решением),
  acl (ACL по проекту), normative. Плюс штатные scope/status/version/history.
- **Разделение**: accepted — решение владельца (validated); proposed — не
  подтверждено владельцем; rejected — память отклонённых (kind=rejected);
  exception — временное (valid_until/constraints обязательны). Запись агента
  никогда не сохраняется как accepted/exception — понижается до proposed.
- **Поиск**: гибрид service/code_ref/topic_norm/текст (по образцу
  knowledge.search_rejected); попадание помечается already_decided.
- **API**: GET /api/decisions, POST /api/decisions,
  POST /api/decisions/{id}/propose-revisit, GET /api/decisions/{id}/history.
- **UI**: вкладка «Решения» в окне «Знания обо мне»: список с фильтрами,
  карточка (Решение/Почему/Альтернативы/Когда пересмотреть/Затрагивает),
  форма создания, «предложить пересмотр», история.
- **Тесты**: 4 обязательных сценария промпта + негативные валидации +
  HTTP-интеграция (сквозной Redis-сценарий).

## Затрагиваемые файлы
- server/decisions.py (новый — фасад, не параллельный store)
- server/knowledge.py (_FIELDS + валидация списков + annotate())
- server/main.py (4 эндпоинта)
- web/src/api.ts, web/src/components/KnowledgeWindow.tsx
- tests/test_decisions.py (новый)
- docs/features/decision_registry/{PLAN,STATUS,TEST_REPORT}.md

## Feature flag / откат
Движок наследует флаг ASSISTANT_KNOWLEDGE_ENABLED (записи не создаются и
эндпоинты отдают 403 при выключенном). Откат — удаление нового кода; записи
лежат в state/knowledge/entries/ как обычные знания (kind=decision), старый
код их игнорирует без поломок (поля необязательные).

## Вне рамок (следующие шаги)
Embedding-поиск (FTS5-baseline достаточно), интеграция «предложение “уже
рассматривалось” рядом с рекомендацией» в выдаче аудитов, ACL-редактор в UI.
