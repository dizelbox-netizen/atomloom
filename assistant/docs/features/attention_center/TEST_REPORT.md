# Отчёт о проверках: Центр «Нужен ты»

Задача 2026-11-30-T1505. Окружение: macOS, .venv/bin/python, isolated state
для смоука (attention-smoke-state, uvicorn на 127.0.0.1:8702).

## 1. Unit/интеграционные pytest — tests/test_attention.py

17 тестов, все passed:

- одно решение в двух источниках → одна карточка (дедуп по origin)
- повторный act → repeated=true, действие не выполняется второй раз
- устаревшая expected_revision → 409 RevisionConflict
- act от агента (by != owner) → 403
- снятый блокер исчезает из pending (resume задачи → пункт пропал)
- группировка по origin_type, прозрачный ranking (score/explanation)
- waive с причиной, resume/drop задачи, grant approve/reject
- snooze roundtrip (скрыт из count/list, act снимает)
- digest (текст, лимит, пустой случай)
- API: 404/400/403/409/идемпотентность через TestClient(main.app)

## 2. Обязательные 5 кейсов из постановки

| Кейс | Где проверен | Результат |
|---|---|---|
| одно действие в двух источниках → одна карточка | pytest (dedup) + смоук «только 2 пункта» | ok |
| повторный approve не повторяет действие | pytest + смоук «повторный act идемпотентен» | ok |
| устаревшая ревизия → 409 и обновление по актуальной | pytest + смоук | ok |
| нет прав → 403 | pytest + смоук «действие агента 403» | ok |
| снятый блокер исчезает из pending | pytest + смоук «итог pending == 0» | ok |

## 3. E2E-смоук по HTTP (state/runtime/attention-smoke.py)

Изолированный state (rm -rf + ASSISTANT_STATE_DIR), чистый uvicorn на 8702.
Сценарий постановки: 20 задач шума, реально два решения — 16 проверок,
16 passed / 0 failed: clarify-задача (note → claim → release waits_owner),
blocked-задача, count=2, список без шума, answer (200), идемпотентность,
409 по ревизии, 403 агенту, resume → open, pending=0, digest «пусто»,
snooze (скрыт из count, act снимает и решает).

## 4. Фронт

- tsc --noEmit: чисто (0 ошибок)
- vitest: 508 passed (в т.ч. AttentionCenter.test.tsx — 5: карточка
  с ranking, empty, error, act с ревизией, snooze)
- vite build: успешно (под service.lock)

## 5. Полный регресс

pytest tests/ -q из корня репозитория (30.11, 23:2x МСК):
**1661 passed, 4 warnings in 134.68s** — падений нет, в том числе
test_experiments и stage-флаки на этом прогоне зелёные.

## 6. Ревью-доработки (30.11)

Прогон 1 (по находкам 1-го кросс-ревью, агент opencode): tests/test_attention.py
— **20 passed** (17 + 3 новых: тест на 403 агенту без `by`, на `until_s=0` → 400,
на целостность строк digest). Соседние зоны quality/security — **66 passed**
(test_quality_dashboard 16 + test_quality_engine 15 + test_security_model 6 +
test_security_policy 29; прогон подтверждён агентом claude, 23:5x МСК).

Прогон 2 (по находкам 2-го кросс-ревью T1607, агент claude): tests/test_attention.py
— **21 passed** (20 + 1 новый: `test_digest_clip_single_long_line_not_empty` —
одиночная строка длиннее лимита не оставляет дайджест пустым).
