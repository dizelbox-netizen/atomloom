# TEST_REPORT.md — Диспетчер обязательств (Commitment Tracker)

Задача 2026-11-30-T1506 (промпт 07/30, волна P1). Все команды выполнены фактически, вывод не сокращён по смыслу.

## Юнит/интеграционные тесты (backend)

**Команда:** `.venv/bin/pytest tests/test_commitments.py -q`

**Результат:** `14 passed, 1 warning in 0.76s`

Покрытие обязательных сценариев промпта (раздел 7):

| Сценарий из промпта | Тест | Статус |
|---|---|---|
| «когда-нибудь посмотрю» — не обязательство со сроком | `test_vague_phrase_is_not_commitment` | passed |
| Два harvest одного письма → одна запись | `test_two_harvests_of_same_message_one_record` | passed |
| Релевантный ответ обновляет статус (после проверки) | `test_reply_match_updates_status_owner_closes` | passed |
| Временные зоны через полночь | `test_overdue_across_midnight_with_timezone`, `test_naive_due_treated_as_utc` | passed |
| Запрещённая отправка не происходит по кнопке | `test_reminder_is_draft_no_send_route`, `test_owner_actions_require_owner_via_api` | passed |
| Дополнительно: перенос срока с историей | `test_reschedule_keeps_history` | passed |
| Дополнительно: конфликт ревизии | `test_patch_expected_revision_conflict` | passed |
| Дополнительно: snooze и просрочка | `test_snooze_and_due_sweep` | passed |
| Дополнительно: расплывчатый ответ не закрывает | `test_vague_reply_does_not_close` | passed |
| Дополнительно: состояние переживает рестарт | `test_state_survives_restart` | passed |
| Дополнительно: валидация API и фильтры | `test_api_validation_and_filters` | passed |

## Фронтенд

**tsc:** `cd web && npx tsc --noEmit` → без ошибок (exit 0).

**vitest:** `cd web && npx vitest run src/components/CommitmentsPage.test.tsx` → `Test Files 1 passed (1), Tests 6 passed (6)`.

**Прод-сборка:** `vite build` выполнена 01.12 00:44 (после последней правки компонента 30.11 23:55), `web/dist` актуален.

## E2E-смоук (живой сервер, изолированный state, порт 8702)

**Команда:** `bash state/runtime/2026-11-30-T1506-e2e-smoke.sh` (uvicorn-подпроцесс с `ASSISTANT_STATE_DIR` во временном каталоге, фоновые спавнеры выключены, паттерн `tests/test_e2e_functional.py`).

**Результат — SMOKE OK**, сквозной сценарий из раздела 1 промпта (коллега обещал спецификацию до четверга):

| Шаг | Проверка | Факт |
|---|---|---|
| 1 | health изолированного сервера | ok = True |
| 2 | extract «обещал прислать спецификацию до четверга» | due_at = 2026-12-03, confidence = high |
| 3 | «когда-нибудь посмотрю» | due_at = None, факт не создан |
| 4–5 | POST + повторный POST | тот же `cm-3162a28277`, source_refs = [thread-1, thread-2] — дедуп |
| 6 | PATCH с чужой expected_revision | HTTP 409 |
| 7 | confirm владельцем (loopback) | status = waiting, version выросла |
| 8 | GET /waiting | 1 запись, нужный id в списке |
| 9 | propose-reminder | черновик подготовлен, поля `sent` нет — внешней отправки нет |
| 10 | confirm с заголовком X-Assistant-Agent (агент за владельца) | HTTP 403 |
| 11 | resolve | status = resolved |
| 12 | итоговое состояние | schema_version = 1, history = proposed → dedup_merge → confirmed → reminder_drafted → resolved |

## Регресс

- `tests/test_commitments.py` — изолированный state через monkeypatch tmp_path, живой state не затронут.
- Vitest полный прогон компонент и прод-сборка фронта выполнены предыдущим прогоном задачи (01.12 00:44), сборка не старше кода.

## Ограничения

- E2E-смоук — один сценарий на изолированном инстансе; живой сервер 8700 по ограничению задачи не рестартировался, поэтому на живом инстансе новая страница появится после штатного рестарта.
- Telegram-кнопки (п.9 промпта) — вне MVP, отправка напоминаний принципиально не реализована (только черновик, см. PLAN.md).
- Дедупликация — только по точному совпадению subject и other_party (sha256 пары): переформулированное обязательство того же лица создаст вторую запись (нечёткое сопоставление — вне MVP).
- Extract всегда ставит time_zone=UTC (срок дня недели = 18:00 UTC, для МСК +3 ч): консервативно; локальные таймзоны в extract — вне MVP.
