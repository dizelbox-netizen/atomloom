# TEST_REPORT — Фабрика навыков (P1-06, T1514)

Обновлён: 2026-11-30. Окружение: macOS, Python 3.11 (.venv), Node 24.

## Обязательные сценарии задания

| # | Сценарий | Тест | Результат |
|---|---|---|---|
| 1 | Один повтор без подтверждения качества — нет автопубликации | test_single_repeat_without_quality_no_opportunity, test_one_repeat_no_confirmed_quality_no_opportunity | PASS |
| 2 | Три похожие задачи → единый черновик без вшитых дат | test_three_similar_tasks_single_cluster, test_draft_template_has_no_hardcoded_dates | PASS |
| 3 | Существующий Skill с той же функцией → улучшение, не дубль | test_existing_skill_same_function_improvement_not_duplicate | PASS |
| 4 | Параметр с секретом не попадает в шаблон | test_secret_param_not_in_template | PASS |
| 5 | Схема черновика проходит валидацию (preview-структура) | test_draft_idempotency_and_validation, test_api_end_to_end | PASS |

## Прогон команд

- `.venv/bin/python -m pytest tests/test_skill_factory.py -q`
  → **11 passed** (unit + API-сквозной с изолированным state/).
- Смежные наборы: tests/test_skill_ai_assist.py test_skill_clone.py
  test_api.py test_improvements.py test_preferences.py test_leases.py
  → **195 passed**.
- E2E: tests/test_e2e_functional.py test_t427.py → **25 passed**.
- Фронт: `npx tsc --noEmit` → чисто; `npm run build` → ✓ built.
- Реальная история state/ (этап E, временная БД предложений):
  11 предложений, повторов 3–8, kind: 2 new / 9 improvement,
  даты/числа → плейсхолдеры, мега-кластеры (>10 задач) отсечены.

## Замечания

- Живой сервер не рестартовал: сквозной сценарий на живом UI проверяется
  после штатного рестарта (см. STATUS.md «Блокеры»).
- Тесты TestClient шумят сетевыми WARNING (telegram/email) — известное
  окружение, к фиче не относится.
