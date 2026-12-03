# TEST_REPORT: Детектор неопределённости (18/30, T1495)

Дата: 30.11.2026. Прогоны: opencode#1 (run 922de68f7cd2) + claude#1 (run 33192350ba0f).

## Команды и результаты

| Проверка | Команда | Результат |
|---|---|---|
| Unit/API фичи | `.venv/bin/pytest tests/test_uncertainty.py -q` | **16 passed** (0.5s) |
| Регрессия смежных | `.venv/bin/pytest tests/test_results.py tests/test_evidence_map.py tests/test_store.py tests/test_api.py tests/test_quality_dashboard.py tests/test_checkpoints.py -q` | **234 passed** (20s) |
| Типы фронтенда | `cd web && npx tsc --noEmit` | **чисто** |
| Тесты фронтенда | `cd web && npx vitest run` | **471 passed** (42 файла) |

## Обязательные сценарии промпта (раздел 7) — все 4

1. **Противоречивые источники не дают уверенный conclusion** —
   `test_conflicting_sources_block_confident_answer`: два artifact с
   разными значениями, evidence relation=contradicts -> claim
   contradicted; детектор фиксирует conflict (impact=high,
   policy=block), `summary.allow_auto = False`.
2. **Источник изменился после регистрации** —
   `test_changed_source_is_stale_signal`: verify -> правка файла источника
   (sha256) -> stale -> stale_source (medium, policy=verify).
3. **Нет источника — явно unverified** —
   `test_no_source_is_missing_source_not_confident`: claim без evidence ->
   missing_source, claim_ref указывает на утверждение.
4. **Низкорисковая задача завершается с корректной оговоркой** —
   `test_low_impact_finishes_with_disclosed_caveat`: weak_evidence
   (impact=low, policy=disclose), `allow_auto=True`,
   `policy_action=disclose`.
5. **Сбой инструмента не приравнивается к отсутствию проблемы** —
   `test_tool_failure_is_not_missing_problem`: чекпоинт без
   подтверждённого постусловия -> uncertain_tool_outcome; закрытие
   исходом inconclusive («проверить нечем»), а не «проблемы нет».

6. **Неоднозначный запрос** — `test_api_ambiguous_intent_from_pending_clarify`:
   pending_clarify -> ambiguous_intent (high, block), allow_auto=False.

Негативные и служебные: валидация type/impact/outcome/statement,
чужая задача (KeyError), идемпотентность detect/resolve, авто-закрытие
исчезнувших сигналов, ручные элементы детектор не трогает, уровни
риск-политики (disclose/verify/block), API 400/404, ambiguous_intent из
pending_clarify, сводка uncertainties в outcome.

## Сквозная демонстрация (изолированный state)

Скрипт `state/runtime/t1495-demo.py` (state в `state/runtime/t1495-demo-state/`,
данные не тронуты). Сценарий «Confluence против кода»:

1. claim «таймаут oms-gateway 30s» + артефакт Confluence -> unverified;
2. добавлен артефакт кода с другим значением (contradicts) -> дешёвая
   проверка даёт **contradicted**;
3. `detect`: **U001 conflict, impact=high, policy=block**,
   `allow_auto=False` — уверенный вывод заблокирован, предложено действие
   «сверить источники по факту и выбрать первоисточник»;
4. решение владельца (resolved) по U001;
5. повторный detect: решение **не затирается**, дублей нет,
   `unresolved=0` — задачи не превращаются в бесконечные запросы (п.10);
6. карта доказательств остаётся contradicted — первопричина закрывается
   перерегистрацией evidence по контракту P0-17 (вне объёма фичи).

## Исправления по ходу прогона

- **Регрессия фронта** (найдена полным vitest-прогоном, 5 падений):
  мок `../api` в `TaskDetailPanel.test.tsx` не знал `getTaskClaims`
  (T1494) и `getTaskUncertainties` (T1495) -> после интеграции компонентов
  в панель тесты падали с ошибкой мока. Добавлены пустые mock-значения.
- **Пересоздание решённых сигналов** (вскрыто демо): `detect()`
  пересоздавал элемент, закрытый человеком, при каждом прогоне. Исправлено:
  решение владельца/агента (resolved/waived, by != detector) устойчиво к
  повторному detect; авто-закрытые детектором элементы при возврате
  сигнала пересоздаются. Тест `test_owner_resolution_survives_redetect`.

## Ограничения и риски

- Метрики precision/recall (п.9 промпта) — на накопленном датасете
  реальных задач; в MVP не собираются, точек сбора фидбека на ложные
  срабатывания нет (кроме resolve с исходом waived/inconclusive).
- Противоречие в карте доказательств закрывается только перерегистрацией
  evidence (API удаления evidence-записи в P0-17 нет) — конфликт
  фактически остаётся в claim до правки карты.
- E2E на живом сервере не прогонялся: фича проверена TestClient-ом и
  скриптом на изолированном state; UI-секция покрыта vitest (471 passed).
- Коммит/пуш/MR не выполнялись — ждут апрува владельца (assistant-013).
