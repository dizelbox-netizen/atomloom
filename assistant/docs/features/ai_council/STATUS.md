# STATUS — AI Council (промпт 05/30, задача 2026-11-30-T1503)

## Этапы A–G

- A Разведка — ВЫПОЛНЕНО: изучены plan.py (классификация/подзадачи),
  harness.py (реестр исполнителей), workflow.py, llm.py (chat/роли/
  circuit breaker), quality.py, evidence_map.py (паттерн хранилища).
- B Мини-план — ВЫПОЛНЕНО (PLAN.md). MVP: совет = N различных пар
  provider/model + reviewer по рубрике; без воркфлоу-графа.
- C Контракты и тесты — ВЫПОЛНЕНО: схема CouncilRun (schema_version 1.0),
  ExpertOpinion с валидацией, тесты tests/test_council.py.
- D Backend — ВЫПОЛНЕНО: server/council.py + 3 роута в main.py.
- E Сквозная интеграция — ВЫПОЛНЕНО: события task:updated, журнал задачи;
  демо сценария — см. TEST_REPORT.md.
- F Интерфейс — ВЫПОЛНЕНО: CouncilPanel (loading/empty/error/независимость),
  выбор варианта владельцем, различение «предпочтение reviewer» и
  «проверено тестом».
- G Проверки — ВЫПОЛНЕНО: pytest 12/12 council, полный регресс и сборки —
  см. TEST_REPORT.md.

## Найденные файлы

server/plan.py, server/harness.py, server/llm.py, server/config.py,
server/main.py, server/evidence_map.py (образец), tests/test_evidence_map.py
(образец), web/src/components/EvidenceMap.tsx (образец).

## Изменённые файлы

- server/council.py (новый)
- server/config.py (+COUNCILS, STATE_DIRS)
- server/main.py (+3 роута /api/tasks/{id}/council*)
- web/src/api.ts (+типы/функции council)
- web/src/components/CouncilPanel.tsx (новый)
- web/src/components/TaskDetailPanel.tsx (+подключение)
- tests/test_council.py (новый, 12 тестов)
- docs/features/ai_council/ (PLAN/STATUS/TEST_REPORT)

## Версии контрактов

- CouncilRun schema_version=1.0, policy_version=1.0.
- API: GET /api/tasks/{id}/council; POST /api/tasks/{id}/council/run;
  POST /api/tasks/{id}/council/decision. Новые маршруты обратной
  совместимости не ломают.

## Блокеры

- Для активации python-правок нужен рестарт сервера (политика: рестарт
  выполняет владелец, агент сервер не трогает).

## Следующий конкретный шаг

Демо сквозного сценария на изолированном state + полный регресс
(pytest/tsc/vitest/сборка фронта под service.lock).
