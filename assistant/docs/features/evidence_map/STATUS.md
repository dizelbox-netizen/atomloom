# STATUS — Фича 17/30: Карта доказательств (задача 2026-11-30-T1494)

Дата обновления: 2026-11-30 (агент opencode#2, run 6e96b49315f8).

## Чек-лист этапов A-G

- [x] A — разведка: server/results.py (Result Registry, validate_evidence,
      verify_result), server/store.py (Artifact Registry: add/list/read_artifact,
      sha256, access agents|owner), server/main.py (роуты artifacts/result/
      outcome/evidence/verify, паттерн owner-only waive), web/src/types.ts и
      api.ts (TaskResultContract), docs/features/proof_of_work/STATUS.md.
      Существующая реализация найдена: EvidenceRegistry-атрибуты артефактов
      (attempt_id, scope) уже есть (T1493) — не дублируем, реестр claims
      опирается на артефакты.
- [x] B — мини-план: PLAN.md (MVP, схема, альтернативы, flag/откат, тесты).
- [x] C — server/evidence_map.py: модель Claim/Evidence/ClaimEvidence,
      валидация, хранилище state/claims/, статусы + unit-тесты
      (tests/test_evidence_map.py).
- [x] D — роуты main.py + интеграционные тесты (GET/POST claims,
      GET evidence, POST verify, GET preview; +6 роутов, строки 3523–3718).
- [x] E — генерация карты из находок результата, gaps при отсутствии
      доказательств, staleness при чтении.
- [x] F — UI: web/src/components/EvidenceMap.tsx (значки статусов, превью
      evidence, пробелы, loading/empty/error), хелперы web/src/api.ts
      (getTaskClaims, evidencePreview, типы), подключение в
      TaskDetailPanel.tsx; tsc чисто, vite build ок под service.lock.
- [x] G — полный pytest 1509 passed, tsc --noEmit exit 0, TEST_REPORT.md
      написан; E2E-демо на живом сервере (claim → evidence → verify →
      preview) выполнено.

## Найденные файлы (Шаг A)

server/results.py, server/quality.py, server/store.py, server/main.py,
server/config.py, server/schemas/task_result.schema.json,
tests/test_results.py, web/src/api.ts, web/src/types.ts,
web/src/components/TaskDetailPanel.tsx.

## Изменённые файлы

- docs/features/evidence_map/PLAN.md, STATUS.md (этот файл), TEST_REPORT.md;

## Версии контрактов

- task_result.schema.json — не меняется (1.0);
- новые контракты: state/claims/<task_id>.json schema_version 1.0
  (Claim/Evidence/ClaimEvidence — см. PLAN.md).

## Блокеры

Нет.

## Один следующий конкретный шаг

Фича реализована и проверена (MVP). Следующий шаг (follow-up, вне задачи): подключить генерацию claims к отчётам ревью автоматически.
