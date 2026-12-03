# План фичи 24 «Распределённая вычислительная сеть» (MVP)

Задача: 2026-11-30-T1521. Первоисточник постановки:
`state/inbox/2026/11/30/t1491-prompts/24_distributed_compute.md`.
Решение владельца (30.11, 23:18 МСК, уточнение в задаче): **вариант 2 —
MVP + внешний worker, сетевые действия разрешены**. Машина worker не указана —
внешний worker подключается после её уточнения.

## Цель MVP

Extend существующего compute-кластера (этап 09, T521: `server/compute.py`,
`server/compute_api.py`, `worker/compute_worker.py`) до контракта фичи 24:

- реестр whitelisted операций с версиями (`math.calculate`,
  `statistics.summary`, `files.process`) — произвольный код от LLM запрещён;
- схема ComputeJob: `schema_version`, `idempotency_key`, `workflow_ref`,
  `policy`, `attempt_token` (fencing);
- идемпотентный submit (повтор с тем же ключом не создаёт дубль);
- API progress/cancel, fencing-проверка в complete, опциональный
  auth-токен воркера (`ASSISTANT_COMPUTE_WORKER_TOKEN` → заголовок
  `X-Worker-Token`);
- воркер исполняет только предустановленные обработчики и шлёт
  `attempt_token` в отчётах;
- UI «Компьютеры»: узлы, слоты, операции, очередь, ошибки.

## Подход

- Доработка существующего `server/compute.py` (не новый сервис, не второй
  Task Store). Очередь заданий — файлы `state/compute/jobs/`, воркеры —
  `state/compute/workers.json` (источник истины остаётся в state/).
- Валидация параметров операций — сервером по схеме реестра
  (`_validate_operation`), AST-проверка math-выражений (`_unsafe_math_expr`).
- Секреты не попадают в задания и реестр воркеров (тест
  `test_worker_token_not_leaked_to_worker`).
- UI — новая страница `web/src/components/ComputePanel.tsx` по конвенциям
  дизайн-системы (Page, Badge, EmptyState), время — хелперы fmtMsk*.
- Внешний worker: код воркера универсален (`worker/compute_worker.py`,
  исходящие соединения, long-poll); подключение конкретной Windows-машины —
  после ответа владельца (worker.exe на Go — follow-up).

## Откат

Фича аддитивна: существующие ручки `/api/compute/*` сохранены, новые поля
опциональны. Откат — git revert правок; отключение — не задавать
`ASSISTANT_COMPUTE_WORKER_TOKEN` и не запускать воркеров.

## Чек-лист

- [x] Реестр операций + серверная валидация payload
- [x] ComputeJob: schema_version, idempotency_key, workflow_ref, policy, attempt_token
- [x] API progress/cancel, fencing complete, worker token
- [x] Воркер: обработчики трёх операций + attempt_token
- [x] UI «Компьютеры» (Compute Nodes)
- [x] Тесты: 6 сценариев из раздела 7 промпта + регресс
- [x] E2E statistics.summary на TestClient (изолированный state)
- [ ] Внешний worker на машине владельца (ждёт описания машины)
