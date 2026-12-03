# TEST_REPORT — Фича 21/30 «Предпросмотр последствий (Dry Run)»

Прогон: 01.12.2026 (МСК), интерпретатор .venv Python 3.11.17.

## Команды и результаты (фактические)

| Команда | Результат |
|---|---|
| `.venv/bin/python -m pytest tests/test_actions.py -q` | **13 passed** |
| `.venv/bin/python -m pytest tests/test_api.py -q` | **110 passed** (регрессия main.py) |
| `.venv/bin/python -m pytest tests/test_actions.py tests/test_api.py -q` | **123 passed** |
| `npx tsc --noEmit` (web/) | чисто, ошибок нет |
| `npm run build` (web, под service.lock) | ✓ built in 17.67s |
| сквозной сценарий (изолированный state, скрипт) | целей=3, apply=applied, задачи обновлены, повтор apply — already_applied |

Линтер ruff/mypy в окружении недоступны (нет ни в venv, ни в PATH) — вместо
них: проверка длины строк ≤100 (символы), py-синтаксис всех файлов.

## Обязательные тесты промпта (раздел 7) — все написаны и зелёные

| Требование | Тест | Статус |
|---|---|---|
| Preview не создаёт побочных эффектов | test_preview_has_no_side_effects | passed |
| Объект изменился после preview → apply отклонён | test_stale_plan_rejected_after_target_change | passed |
| Повторный apply не дублирует исполнение | test_repeated_apply_is_idempotent (+ другой ключ → отказ) | passed |
| Неизвестный target не допускает approval | test_unknown_target_rejected | passed |
| Без rollback UI честно предупреждает | test_no_rollback_warns | passed |
| Агент не одобряет собственный план | test_agent_cannot_approve_own_plan (403) | passed |
| Apply без approve — отказ | test_apply_requires_owner_approval | passed |
| Неподдерживаемый инструмент — честно | test_unsupported_tool_is_honest | passed |
| Изменённый план требует нового approve | test_modified_plan_invalidates_approve | passed |
| Отменённый план не исполняется | test_cancelled_plan_not_applied | passed |
| Частичное исполнение — честный отчёт | test_partial_execution_reports_honestly | passed |
| Состояние переживает перезапуск | test_state_survives_restart (журнал перечитывается) | passed |

## E2E

- tests/test_actions.py::test_e2e_bulk_update_scenario (TestClient):
  preview 3 целей → approve владельцем → apply → все 3 задачи обновлены →
  журнал [created, approved, applied]. **passed**.
- Ручной сквозной прогон на изолированном tmp-state (вне TestClient):
  «превью: целей = 3, риск = medium, откат: True; apply: applied, применено
  3; повтор с тем же ключом: already_applied = True».

## Границы проверок (честно)

- E2E на живом сервере 8700 не гонялся: нужен штатный рестарт (владелец,
  ! bash scripts/fix-net.sh) — до него новые эндпоинты вернут 404.
- Панель UI проверена сборкой и типами (tsc/vite build), интерактивный
  клик-сценарий в браузере не прогонялся.
- test_api.py содержит обращения к api.telegram.org (шум существующих
  тестов, denied песочницей) — к фиче не относится, тесты зелёные.
