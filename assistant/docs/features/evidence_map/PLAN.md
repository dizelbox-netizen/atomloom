# PLAN — Фича 17/30: Карта доказательств (Evidence Map)

Задача: 2026-11-30-T1494. Предусловие: Proof of Work (T1493, docs/features/proof_of_work) — выполнено.

## Цель

Связать важные выводы ассистента (claims) с конкретными подтверждениями
(артефакты, тесты, логи, метрики) и их актуальностью. Сценарий: в отчёте
нажимаешь утверждение — видишь источник, тест, статус проверки;
неподтверждённые утверждения помечены явно.

## Альтернативы (микро-штурм)

1. Расширить task_result.schema.json полем claims — ломает контракт
   v1.0 (additionalProperties:false), старые клиенты и rework-логика;
   откат дороже. Отклонено.
2. Отдельная БД/сервис реестра — новая зависимость без необходимости,
   нарушает правило «не создавать параллельный источник истины». Отклонено.
3. Выбрано: отдельный файловый реестр state/claims/<task_id>.json +
   модуль server/evidence_map.py, Evidence опирается на существующий
   Artifact Registry (sha256, origin, access) — не дублирует Proof of Work
   (evidence_refs/result остаются как есть), откат = удаление модуля и
   роутов (API аддитивен).

## MVP

- Claim: claim_id, task_id, attempt_id, text, kind, status, evidence,
  checked_at, created_by, created_at, updated_at, verification; статусы:
  unverified | supported | contradicted | stale.
- Evidence: evidence_id, task_id, source_type из test_result|code_diff|
  log_excerpt|metric|source_document|calculation|human_decision,
  artifact_id, relation из supports|contradicts, hash, created_at,
  verified_at, visibility, origin, note. Хранение — ссылка на артефакт
  Artifact Registry (проверка существования, происхождения и sha256);
  секреты не хранятся.
- Верификация claim→evidence (детерминированная): источники существуют,
  целостность sha256, не устарели (файл изменён после checked_at → stale);
  supported присваивается ТОЛЬКО по факту прогона verify (наличие
  произвольной ссылки не делает утверждение поддержанным); LLM-оценка
  маркируется отдельно (verification.method=llm, не равняется
  детерминированному тесту). Два противоречащих источника → contradicted.
- Обновление статуса при изменении/удалении первоисточника — при каждом
  verify и чтении карты (staleness recompute).
- Генерация карты из структурированного результата: находки (findings)
  → claims; отсутствие доказательств — явный пробел (gap), не пустота.
- API: GET/POST /api/tasks/(id)/claims; GET /api/claims/(id)/evidence;
  POST /api/claims/(id)/verify; GET /api/evidence/(id)/preview.
  Валидация, коды ошибок, права (owner-only артефакты скрыты от агентов,
  отказ без утечки содержимого), идемпотентный verify, аудит в журнал
  задачи.
- UI: панель карты доказательств в карточке задачи — значки статусов у
  находок, список доказательств с переходом к исходным артефактам,
  состояния loading/empty/error.

## Схема данных

Файл state/claims/<task_id>.json:

    "task_id": "...", "schema_version": "1.0", "updated_at": "...",
    "claims": [Claim]

Claim.evidence — список связей ClaimEvidence: evidence_id, relation
(supports|contradicts), added_by, added_at. Записи Evidence хранятся в
claim.evidence_records (встроенно, MVP): evidence_id, source_type,
artifact_id, task_id, hash, created_at, verified_at, visibility, origin,
note.

## Feature flag и откат

API и хранилище аддитивны: существующие эндпоинты и контракт не меняются.
Откат — удаление server/evidence_map.py, блока роутов, UI-панели и
тестов; данные state/claims/ изолированы и существующему функционалу не
вредят. Отдельный feature flag не требуется (риск регрессии низкий:
новые маршруты, 0 правок старых).

## Тесты

- ссылка есть, но verify не прогонялся → unverified;
- источник изменён/удалён после проверки → stale;
- owner-only evidence у агента → отказ без утечки содержимого;
- supports + intact contradicts → contradicted;
- задача без claims: markdown-ответ и старые эндпоинты работают как раньше;
- идемпотентность verify, негативные: неизвестный claim/evidence, пустой
  текст, несуществующий артефакт.

## Шаги

A. Разведка (results.py, store.py, main.py, schema, web) — см. STATUS.md.
B. Настоящий план + STATUS.md.
C. server/evidence_map.py: модель, валидация, хранилище + unit-тесты.
D. Роуты main.py + интеграционные тесты.
E. Генерация карты из находок результата, staleness при чтении.
F. UI: EvidenceMapPanel, api.ts, types.ts, значки в находках; сборка фронта.
G. Полный pytest, tsc, TEST_REPORT.md, отчёт в чат.
