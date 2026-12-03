# STATUS — фича 24 «Распределённая вычислительная сеть» (MVP)

Задача: 2026-11-30-T1521 · Агент: opencode, доработка ревью: claude · Обновлено: 01.12.2026, 05:40 МСК

## Чек-лист этапов A–G

| Этап | Состояние | Результат |
|---|---|---|
| A — разведка | done | Найдена реализация этапа 09 (T521): `server/compute.py` (826 строк), `server/compute_api.py`, `worker/compute_worker.py`; очередь заданий файловая (`state/compute/`), lease/heartbeat воркеров есть |
| B — мини-план | done | `docs/features/distributed_compute/PLAN.md` |
| C — контракты и тесты | done | Реестр `OPERATIONS` (3 операции, версии), ComputeJob c `schema_version/idempotency_key/workflow_ref/policy/attempt_token`; unit-тесты негативных сценариев |
| D — backend | done | Submit идемпотентен; progress/cancel API; fencing в complete; `X-Worker-Token` на worker-ручках |
| E — сквозная интеграция | done | E2E statistics.summary на TestClient (`test_api_operation_flow_with_token_and_progress`): enroll → submit → claim → progress → result |
| F — интерфейс | done | Страница «Компьютеры» (`web/src/components/ComputePanel.tsx`): узлы, слоты, операции, очередь, ошибки; empty/loading/error-состояния |
| G — проверки и выпуск | done | 31 тест `tests/test_compute.py` зелёные (прогон 01.12, 05:35 МСК, 0:00:42 после F001); vitest-тесты панели зелёные (3); `tsc --noEmit` чистый; отчёт `TEST_REPORT.md` |

## Найденные файлы (этап A)

`server/compute.py`, `server/compute_api.py`, `server/main.py` (роутер),
`worker/compute_worker.py`, `tests/test_compute.py`, `web/src/App.tsx`,
`web/src/api.ts`, `web/src/components/ContextSidebar.tsx`.

## Изменённые файлы (этапы C–F)

| Файл | Изменение |
|---|---|
| `server/compute.py` | реестр `OPERATIONS` (v1: math.calculate, statistics.summary, files.process), `_validate_operation`, AST-guard `_unsafe_math_expr` (+ деление на ноль), `attempt_token`, idempotency_key, progress/cancel, `WORKER_TOKEN` |
| `server/compute_api.py` | `require_worker_token` (Depends), ручки `/progress`, `/cancel`, `/operations`, `/jobs/{id}` |
| `worker/compute_worker.py` | обработчики трёх whitelisted-операций, `attempt_token` в отчётах |
| `tests/test_compute.py` | +12 тестов: 6 сценариев раздела 7, идемпотентность, fencing, токен, E2E API-флоу |
| `web/src/api.ts` | типы `ComputeWorker/ComputeJob/ComputeOperation/ComputeStatus`, фетчеры |
| `web/src/components/ComputePanel.tsx` | новая страница «Компьютеры» (+ тесты) |
| `web/src/App.tsx`, `web/src/components/ContextSidebar.tsx` | пункт меню «Ещё» → 💻 Компьютеры |

## Контракты

- `POST /api/compute/jobs {operation, payload, idempotency_key?, workflow_ref?, policy?}` → 200 | 400 (unknown_operation/unsafe params)
- `POST /api/compute/jobs/{id}/progress {worker_id, attempt_token, progress?, message?}` → 200 | 409
- `POST /api/compute/jobs/{id}/cancel {actor?}` → 200 | 409
- `POST /api/compute/jobs/{id}/result {worker_id, ok, result?, attempt_token}` → 200 | 409 (stale_attempt/job_not_yours)
- Worker-ручки: 403 `worker_token_required` без заголовка (если секрет задан)
- `GET /api/compute/operations` → реестр с версиями и обязательными параметрами

## Доработка ревью (01.12, 05:40 МСК)

| Находка | Исправление |
|---|---|
| F001 (medium) | `_pow_overflows` — переполнение степени проверяется до возведения, в `server/compute.py` и `worker/compute_worker.py`; `9**9**9` отсекается за мс |
| F002/F003 (low) | `POST /jobs/{id}/progress` теперь под `require_worker_token`; E2E проверяет 403/200 |
| F004 (low) | колонка «Узел» читает поле `worker` (как отдаёт сервер) |

## Блокеры

- Внешний worker не развёрнут: владелец выбрал вариант 2, но не указал
  машину (ОС/расположение). Код воркера готов к подключению.

## Следующий конкретный шаг

Получить от владельца описание worker-машины → поднять
`worker/compute_worker.py` (или собрать worker.exe на Go) с
`ASSISTANT_COMPUTE_WORKER_TOKEN` и адресом сервера.
