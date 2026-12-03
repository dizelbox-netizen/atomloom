# PLAN — Фича 02/30: AI-контролёр результата (Proof of Work)

Первоисточник: `state/inbox/2026/11/30/t1491-prompts/02_proof_of_work.md` (задача 2026-11-30-T1493, письмо владельца 30.11, волна P0).
Дата: 2026-11-30. Автор: агент claude (задача T1493).

## Цель

Отделить техническое завершение задачи от проверенного достижения результата:
разделять `execution_status` (факт исполнения) и `verified_outcome` (итог
проверки), вести единый реестр доказательств и типовые валидаторы.

## Шаг A — разведка (факты по коду)

Крупная часть фичи **уже реализована** (этап 03, T515) — расширяем её, не
создаём дубликат:

- `server/results.py` — Result Registry (категории development/audit/research/
  oms_answer/calculation/general, outcome verification_pending|verified|
  completed_unverified|needs_rework|rejected, версии+supersedes), Artifact
  Registry, Evidence Validator (sha256-целостность), Acceptance Engine, уровни
  L1-L5, Independent Reviewer, Rework Controller, `save_cli_result` на release
  done (assistant-004);
- `server/quality.py` — quality-гейты (script/human/agent), статусы
  pending/passed/failed/needs_rework/blocked/inconclusive, rework-цикл с
  `max_rework` (лимит этапов), maintenance_tick;
- `server/success_metrics.py` — метрики `verified_success_rate` и
  `false_completion_rate` (п.10 уже закрыт);
- `server/main.py` — POST/GET `/api/tasks/(id)/result`, `/api/results`,
  `/review`, `/rework`, `/review-findings`, `/artifacts`, `/quality`;
- `web/src/components/TaskDetailPanel.tsx` — реестр результата в карточке
  (outcome, warning, evidence, ограничения, гейты).

Пробелы, найденные разведкой:

1. **Waive-гейт отсутствует** — гейт нельзя явно простить владельцем с
   причиной и аудитом (п.5 контракта).
2. Нет API `GET /outcome`, `GET /evidence`, `POST /verify` (раздел 5).
3. Артефакты не хранят `produced_by_attempt` и `scope` (п.3 EvidenceRegistry).
4. Нет серверной перевалидации: после изменения источника артефакта
   `verified`-результат не понижается (сценарий «evidence stale»).
5. Автопереоткрытие обычной задачи rework-ом не ограничено (у этапов —
   `max_rework`, у обычных задач — нет) (п.7).

## Шаги B-G (MVP)

- B: мини-план, MVP = 5 пробелов выше, без дублирования реестров — PLAN/STATUS/TEST_REPORT;
- C: контракт — статус `waived` в CHECK_STATUSES, `waive_check()` (только owner, reason обязателен, аудит), тесты негативных сценариев (`server/quality.py`, `tests/test_results.py`);
- D: API — `POST /quality/(gate)/waive` (403 не-владельцу), `GET /outcome` (исполнение/проверка раздельно), `GET /evidence`, `POST /verify` (L1+evidence+acceptance; понижение outcome до needs_rework при проблемах, в т.ч. после verified) (`server/main.py`, `server/results.py`);
- D2: EvidenceRegistry-атрибуты `attempt_id`/`scope` в `add_artifact`; лимит rework-циклов обычной задачи (`max_rework`, после предела автопереоткрытие отключено) (`server/store.py`, `server/results.py`);
- E: интеграционный сценарий через TestClient: результат - verify (чисто) - изменение файла-артефакта - verify (stale - needs_rework) - rework (`tests/test_results.py`);
- F: UI — метка `waived (владельцем)` в StagesPanel, тип QualityCheck.status расширен (`web/src/components/StagesPanel.tsx`, `web/src/types.ts`);
- G: регресс — pytest (полный прогон), tsc+vite build, отчёт (TEST_REPORT.md).

## Схема данных (адаптация к проекту, не параллельная истина)

- `quality[].status += "waived"` — гейт прощён владельцем: не блокирует
  завершение (`blocking()`), но не считается пройденным (`all_passed()`,
  уровень проверки не поднимает);
- артефакт: `+ attempt_id` (produced_by_attempt), `+ scope`;
- `meta.last_verify = {at, by, problems[], accepted, lowered}` — журнал
  серверных перевалидаций;
- outcome-машина без изменений: `verification_pending` - (verify: проблемы)
  `needs_rework` - (исправление) - ... - (независимое ревью) `verified`.
  Движок никогда не поднимает outcome до `verified` сам (L4/L5 — ревьюер и
  владелец).

## Откат

Все правки — атомарные python-патчи поверх существующих функций, обратимы
`git checkout -- server/quality.py server/results.py server/store.py
server/main.py web/src/components/StagesPanel.tsx web/src/types.ts
tests/test_results.py` и пересборкой `web/`. Feature flag не требуется:
расширяется поведение существующих гейтов без смены API-контрактов (новые
эндпоинты добавлены, существующие не менялись).

## За рамками задачи

- новые фреймворки/зависимости — не добавлялись;
- чужие подсистемы (leases, bridge, telegram) — не тронуты;
- «running»-статус гейта не вводился: script-проверки исполняются тиком
  обслуживания, промежуточный статус не нужен.
