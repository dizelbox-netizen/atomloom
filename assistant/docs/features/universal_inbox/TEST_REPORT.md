# TEST_REPORT.md — Универсальный Inbox (Universal Inbox)

Задача 2026-11-30-T1507 (промпт 08/30, волна P1). Все команды выполнены
фактически, вывод не сокращён по смыслу.

## Юнит/интеграционные тесты (backend)

**Команда:** `.venv/bin/pytest tests/test_inbox.py -q`

**Результат:** `13 passed, 1 warning in 0.91s`

Обязательные кейсы промпта (раздел 7):

| Кейс | Тест | Статус |
|---|---|---|
| Одинаковое письмо дважды → один item (дедуп) | `test_same_letter_twice_one_item` | passed |
| Личное письмо недоступно рабочей роли (scope) | `test_personal_item_hidden_in_work_scope` | passed |
| uncertain не создаёт Task | `test_uncertain_creates_no_task` | passed |
| Недоступный источник = degraded (+watermark переживает рестарт) | `test_source_degraded_and_watermark_survives_restart` | passed |
| Большой файл → контролируемая ошибка | `test_oversized_text_controlled_error` | passed |

Дополнительно: классификатор (маркеры/ничья→uncertain), classify/archive/
undo через API (в т.ч. 403 агенту), linking-подсказки, create-task с
трассировкой (raw-файл задачи содержит item_id и content_ref), bulk с undo
и 403 агента, валидация API, выключенный feature flag.

## Регресс backend

**Команда:** `.venv/bin/pytest tests/test_inbox.py tests/test_commitments.py -q`
**Результат:** `27 passed, 1 warning in 0.92s`

## Фронтенд

- **tsc:** `cd web && npx tsc --noEmit` → без ошибок (exit 0).
- **vitest полный:** `npx vitest run` → `Test Files 53 passed (53), Tests 534 passed (534)`; из них новые — `src/components/InboxPage.test.tsx` (6 passed): карточка с классом/источником/обоснованием, empty, error, ручная классификация uncertain, create-task, bulk-архив.
- **Прод-сборка:** `npx vite build` — успешна (✓ built in 16.05s), под `state/runtime/service.lock`, `web/dist` актуален.

## E2E-смоук (живой сервер, изолированный state, порт 8702)

**Команда:** `bash state/runtime/2026-11-30-T1507-e2e-smoke.sh`
(uvicorn-подпроцесс с `ASSISTANT_STATE_DIR` во временном каталоге,
фоновые спавнеры выключены — паттерн `tests/test_e2e_functional.py` и
смоука T1506).

**Результат — SMOKE OK**, сквозной сценарий из промпта (письмо-обещание →
разбор владельцем):

| Шаг | Проверка | Факт |
|---|---|---|
| 1 | health изолированного сервера | ok = True |
| 2 | ingest письма «обещал прислать спецификацию… нужно до среды» | item_id = inb-820b25cad4, classification = task, confidence = high, rationale: «лексика класса „task“: нужно, прислать» |
| 3 | повторный ingest | repeated = True, тот же item_id — дедуп |
| 4 | расплывчатое письмо «привет, как дела» | unclassified, confidence = low, действий нет |
| 5 | личное письмо в scope=work | HTTP 404 (отказ без утечки существования); scope=personal → 200 |
| 6 | classify с X-Assistant-Agent | HTTP 403 |
| 7 | create-task владельцем | task 2026-11-30-T001, created_task_id и linked_task_ids проставлены |
| 8 | archive → undo | archived → triaged |
| 9 | bulk-архив | ok_count = 1 |
| 10 | items?filter=all + count | 3 записи; summary: new=2, unclassified=2, archived=1 |
| 11 | источники | telegram ok = False, err = «poll failed» (degraded) |
| 12 | text 300 000 знаков | HTTP 400: «text превышает 200000 знаков (300000) — контролируемый отказ…» |

## Ограничения проверки

- E2E-смоук — один сценарий на изолированном инстансе; живой сервер 8700
  по ограничению задачи не рестартировался: новая страница появится в UI
  после штатного рестарта (сборка `web/dist` уже обновлена).
- Тест «личное письмо недоступно рабочей роли» проверяет изоляцию scope
  (404/403), а не RBAC-роли: в локальном ассистенте роли владельца/агента
  различаются заголовком X-Assistant-Agent (403 агента покрыт отдельным
  тестом и смоук-шагом 6).
