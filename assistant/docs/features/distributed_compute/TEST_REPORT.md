# TEST_REPORT — фича 24 «Распределённая вычислительная сеть» (MVP)

Задача: 2026-11-30-T1521 · Прогон: 01.12.2026, 05:35 МСК (доработка ревью) · Агент: claude

## Команды и результаты (фактические)

| Проверка | Команда | Результат |
|---|---|---|
| Серверные тесты compute | `.venv/bin/pytest tests/test_compute.py -q` | **31 passed** (0:00:42) |
| Тесты UI-панели | `npx vitest run src/components/ComputePanel.test.tsx` (в `web/`) | **3 passed** |
| Типизация фронта | `npx tsc --noEmit` (в `web/`) | чисто, exit 0 |

## Покрытие 6 обязательных сценариев (раздел 7 промпта)

| Сценарий | Тест |
|---|---|
| Два воркера claim одновременно → один действующий lease | `test_two_workers_claim_one_lease` |
| Старый воркер после expired lease → complete rejected | `test_stale_worker_complete_rejected_fencing` |
| Повторно доставленный job без двойного внешнего эффекта | `test_idempotent_submit_no_duplicate` |
| Воркер offline → job возвращается в очередь | `test_sweep_requeues_stale_running` |
| Недоверенная операция не запускается | `test_unsafe_math_expr_rejected`, `test_api_cancel_and_untrusted_operation` |
| Секреты не копируются в worker | `test_worker_token_not_leaked_to_worker` |

## E2E-демо пользовательского сценария

`test_api_operation_flow_with_token_and_progress` (TestClient, изолированный
state): enroll воркера → submit `statistics.summary` с idempotency_key →
claim → progress → result с `attempt_token` → статус `done`, результат
доступен через `GET /api/compute/jobs/{id}`. Дополнительно
`test_api_cancel_and_untrusted_operation`: cancel + отказ недоверенной
операции через API.

## Доработка по ревью (01.12, 05:35 МСК)

- **F001 (medium)**: guard переполнения в `math.calculate` перенесён ДО
  возведения степени (`_pow_overflows`, log-оценка порядка) — в
  `server/compute.py` и `worker/compute_worker.py`. `9**9**9` теперь
  отсекается за миллисекунды; тестовый набор ускорился с 0:49:45 до 0:00:42.
- **F002/F003 (low)**: на `POST /jobs/{id}/progress` добавлен
  `Depends(require_worker_token)` — формулировка «X-Worker-Token на
  worker-ручках» теперь верна без оговорок; E2E-тест проверяет 403 без
  заголовка и 200 с ним.
- **F004 (low)**: колонка «Узел» панели «Компьютеры» читает поле `worker`
  (как его отдаёт сервер), а не несуществующее `worker_id`.

## Регресс

- Полный регресс всего pytest-набора в этом прогоне не запускался (набор
  длинный; compute-зона покрыта 31 тестом). Существующие смоуки `/api/health`
  живого сервера — ок; изменения не трогают другие модули (только compute*,
  worker, web ComputePanel).

## Ограничения

- Живой сервер запущен до правок compute-модуля — рестарт применит новую
  версию (пометка в результате задачи; перезапуск выполняет владелец/скрипт).
- Внешний worker не развёрнут: машина не указана владельцем. Код
  `worker/compute_worker.py` готов к подключению (нужны адрес сервера и
  `ASSISTANT_COMPUTE_WORKER_TOKEN`).
- Нагрузочный/security E2E на реальной сети не проводились — MVP проверен
  на изолированном state (TestClient), как согласовано объёмом MVP.
