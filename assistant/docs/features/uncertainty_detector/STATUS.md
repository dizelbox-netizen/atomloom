# STATUS: Детектор неопределённости (18/30, T1495)

Дата: 30.11.2026. Исполнители: opencode#1 (run 922de68f7cd2, этапы A–F)
и claude#1 (run 33192350ba0f, дорешало после обрыва по rate limit: тесты,
демо, TEST_REPORT, два исправления).

## Чек-лист этапов A–G

- [x] A. Разведка (без правок): `evidence_map.py`, `results.py`,
      `quality.py`, `checkpoints.py`, `main.py` (эндпоинты claims/evidence),
      `web/src/components/EvidenceMap.tsx`, `tests/test_evidence_map.py`.
      Факты: у P0-17 уже есть claim-статусы (unverified/supported/
      contradicted/stale), у Result Registry — findings и limitations,
      у чекпоинтов — verified/outcome. Дублей не создано: детектор читает
      эти данные, а не хранит свои копии фактов.
- [x] B. Мини-план — `PLAN.md` (MVP, файлы, схема, тесты, откат).
- [x] C. Контракты и тесты: `server/uncertainty.py` (SCHEMA_VERSION 1.0,
      стабильные ID U###, actor, created_at/updated_at, source_key для
      идемпотентности) + `tests/test_uncertainty.py` (16 тестов, включая
      негативные: пустой statement, неизвестный type/impact/outcome,
      чужая задача; + test_owner_resolution_survives_redetect — решение
      владельца переживает повторный detect, п.10 промпта).
- [x] D. Backend: модуль + 4 эндпоинта в `main.py` + сводка в
      `GET /outcome` и детект в `POST /verify` (интеграция с quality
      — через verdict `allow_auto`/`policy_action`; существующие гейты
      не изменялись).
- [x] E. Сквозная интеграция: сценарий «конфликт двух источников»
      прогнан на изолированном state (тест
      `test_conflicting_sources_block_confident_answer` + ручной прогон
      API-флоу на TestClient: claims → verify → detect → resolve).
- [x] F. Интерфейс: `UncertaintyList.tsx` — loading/empty/error states,
      кнопка «Проверить дополнительно», закрытие элемента владельцем
      (resolved/inconclusive/waived), технические детали в
      `<details>`, секция без красной тревоги на каждом ответе.
- [x] G. Проверки: `pytest tests/test_uncertainty.py` (16 passed),
      регрессия смежных (`test_results`, `test_evidence_map`,
      `test_store`, `test_api`, `test_quality_dashboard`,
      `test_checkpoints` — 234 passed), `tsc --noEmit` чисто,
      `vitest run` 471 passed (42 файла). Сквозное демо на изолированном
      state: `state/runtime/t1495-demo.py` (лог:
      `state/runtime/2026-11-30-T1495-demo.log`). Полный отчёт —
      `TEST_REPORT.md`.

      Исправления claude#1: (1) мок `../api` в `TaskDetailPanel.test.tsx`
      не знал `getTaskClaims`/`getTaskUncertainties` — 5 падений vitest
      после интеграции компонентов в панель; (2) `detect()` пересоздавал
      элемент, закрытый человеком (resolved/waived), — теперь решение
      владельца переживает повторный detect, авто-закрытые детектором
      пересоздаются при возврате сигнала.

## Контракты

- Новый: UncertaintyItem/UncertaintySummary (schema_version 1.0).
- Расширены информативно: `GET /outcome` (+`uncertainties`),
  `POST /verify` (+`uncertainties`). Обратно совместимы.

## Изменённые файлы

server/uncertainty.py (новый), server/config.py, server/main.py,
web/src/api.ts, web/src/components/UncertaintyList.tsx (новый),
web/src/components/TaskDetailPanel.tsx, tests/test_uncertainty.py (новый),
docs/features/uncertainty_detector/{PLAN,STATUS,TEST_REPORT}.md.

## Блокеры

Нет. Коммит/пуш/MR — ждут явного апрува владельца (assistant-013),
изменения локальные.

## Следующий конкретный шаг

Отчёт владельцу и release done. После апрува владельца — коммит,
независимое ревью, пересборка фронта под `service.lock` (UI-секция
«Не подтверждено» появится в морде). Метрики precision/recall — на
накопленном датасете (см. TEST_REPORT, ограничения).
