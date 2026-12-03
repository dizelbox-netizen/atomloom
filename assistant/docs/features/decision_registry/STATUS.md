# STATUS — Реестр решений (промпт 20/30, T1496)

Ветка: локальные правки в рабочем каталоге (коммит/пуш — только по апруву
владельца, assistant-013). Дата: 2026-11-30.

## Чек-лист этапов A–G
- [x] A. Разведка: server/knowledge.py (записи kind=rejected/revisit_if/
      search_rejected/decide/history-версии), server/memory.py (ACL personal
      по скоупу), эндпоинты /api/knowledge/entries* в main.py, UI
      web/src/components/KnowledgeWindow.tsx (вкладки Файлы/Записи),
      тесты tests/test_knowledge_engine.py. Вывод: механизм решений уже
      наполовину есть в Knowledge Engine — расширять его, не дублировать.
- [x] B. Мини-план: см. PLAN.md (вариант B — фасад поверх Knowledge Engine).
- [x] C. Контракты и тесты: поля в knowledge._FIELDS, валидация, 9 unit-тестов.
- [x] D. Backend: server/decisions.py + 4 эндпоинта /api/decisions*.
- [x] E. Сквозная интеграция: HTTP-интеграция Redis-сценария через TestClient
      (test_api_redis_scenario_end_to_end) — создание, поиск, propose-revisit,
      история, ACL, нормативный запрет.
- [x] F. Интерфейс: вкладка «Решения» в KnowledgeWindow (search/фильтр типа,
      форма создания, карточка с Решение/Почему/Альтернативы/Когда
      пересмотреть/Затрагивает, предложение пересмотра, история, loading/
      empty/error-состояния). Сборка web/ выполнена под state/runtime/service.lock.
- [x] G. Проверки: полный pytest (1488 passed), vitest (471 passed), tsc clean.

## Изменённые файлы
- server/decisions.py (новый, ~330 строк): типы, валидация, нормализация темы,
  гибридный search, propose_revisit, history, ACL, view.
- server/knowledge.py: +11 полей в _FIELDS (decision_type, topic, topic_norm,
  problem, alternatives, choice, rejected_options, related_tasks, revisits,
  acl, normative); валидация списков/строк; annotate() — аудиторская пометка
  в истории без смены статуса.
- server/main.py: импорт decisions; GET/POST /api/decisions,
  POST /api/decisions/{id}/propose-revisit, GET /api/decisions/{id}/history.
- web/src/api.ts: DecisionRecord/DecisionHistory + 4 функции.
- web/src/components/KnowledgeWindow.tsx: DecisionsTab + вкладка «Решения».
- tests/test_decisions.py: 10 тестов.
- docs/features/decision_registry/{PLAN,STATUS,TEST_REPORT}.md.

## Контракты (v1)
- DecisionRecord: {id, scope, decision_type ∈ {accepted, proposed, rejected,
  exception}, topic, topic_norm, problem, alternatives[], choice, reason,
  rejected_options[], revisit_if, related_tasks[], revisits?, acl[], normative?,
  status, version, history[], created, updated}. Хранение —
  state/knowledge/entries/<id>.md (единый источник правды с Knowledge Engine).
- POST /api/decisions: запись агента (actor != owner) с decision_type
  accepted/exception принудительно сохраняется proposed (история: type-downgraded).
- POST /api/decisions/{id}/propose-revisit: новая proposed-запись
  (revisits=<id>) + annotate(revisit-proposed) в истории старой; старая не меняется.
- Ошибки: 400 (валидация), 403 (ACL/knowledge выключен), 404 (не найдено).
- Повторяемость: повторный POST создаёт новую запись с новым id (idempotency
  на уровне id-генерации; ключи idempotency — вне MVP, см. TEST_REPORT).

## Блокеры
Нет. Python-правки требуют рестарта сервера для входа в живой сервис —
выполняется штатно владельцем (рестарт агентом запрещён правилами).

## Один следующий шаг
Рестарт сервера владельцем (! bash scripts/fix-net.sh) и проверка вкладки
«Решения» в UI; затем — показ «уже рассматривалось» рядом с рекомендациями
аудита (вызов decisions.search перед выдачей рекомендации).
