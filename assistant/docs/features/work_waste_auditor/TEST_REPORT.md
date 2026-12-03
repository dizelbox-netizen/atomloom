# TEST_REPORT: work_waste_auditor (промпт 29/30, T1515)

Дата: 30.11.2026. Окружение: python 3.11.17 (.venv), macOS arm64.
Команды запускались из корня репозитория.

## Unit + API тесты

Команда: `.venv/bin/python -m pytest tests/test_optimization.py -q`
Результат: **10 passed** (0.35–1.6 с).

Обязательные сценарии промпта (раздел 7):

| Сценарий | Тест | Результат |
|---|---|---|
| Похожие Task разных владельцев не объединяются автоматически | test_duplicate_tasks_different_owners_not_merged | pass (review/high, статусы задач не изменены) |
| Исторический скрипт с активным запуском не предлагается к удалению | test_script_with_active_run_kept_with_warning | pass (keep + high + предупреждение, ссылка в dependencies) |
| Отклонённая рекомендация подавляется до revisit | test_dismissed_suppressed_until_revisit | pass (suppressed=1, после revisit снова proposed) |
| Архивирование сохраняет восстановимость | test_archive_preview_dry_run_rollback | pass (affected+rollback, файлы не менялись, store вернёт archived_from) |
| Smoke: регрессия останавливает выпуск | test_analyze_idempotent_and_validation + test_api_* | pass (дубли не создаются, 400/404) |

Дополнительно: same-owner дубли, repeated-failing-check (attempts=5),
redundant-skill (дубль расписания), unused-script (disable + честная
неопределённость динамических ссылок), API-прогон (analyze идемпотентен,
decision валидация/404, preview не меняет файлы).

## Смежные регрессионные проверки

- `.venv/bin/python -m pytest tests/ -k "config or store" -q` → **68 passed**
  (конфиг-пути и store не задеты).
- `python -c "from server import main"` → ок (синтаксис main.py с новыми
  эндпоинтами).
- `from server import optimization` на изолированном state → ок.

## Фронтенд

- `npx tsc --noEmit -p tsconfig.json` (web/) → **0 ошибок** по файлам
  фичи (api.ts, OptimizationPanel.tsx, App.tsx, ContextSidebar.tsx,
  CommandPalette.tsx). Замечание: полная сборка `npm run build` в момент
  прогона падает на ПАРАЛЛЕЛЬНЫХ правках другого агента
  (ContextSidebar/MeetingsPage, задача T1551, type errors в их коде);
  повторить сборку после завершения параллельных задач.
- `npx vitest run` (web/) → **498 passed / 46 файлов**, включая новые
  4 теста OptimizationPanel (empty state, карточка, решение, ошибка).

## E2E на фактическом state (read-only)

Прямой вызов `optimization.analyze()` (без записи в задачи/скиллы):

- Реестр: 1403 задачи (22 активных), 44 скилла (12 плановых), 366→скриптов
  (после фильтра данных и не-исполняемых файлов).
- Результат: **90 proposed**: duplicate-task 5, repeated-failing-check 19,
  redundant-skill 1, unused-script 65 (все в архиве одноразовых задач);
  122 stale (сигнал исчез — помечены автоматически).
- Найдены РЕАЛЬНЫЕ дубли: 2026-11-30-T1556/T1558/T1559 («Независимое
  кросс-агентное ревью» создано трижды) — сходство 0.88–0.96.
- Повторный analyze: created=0, дублей нет (идемпотентен).
- Состояние задач/скиллов/скриптов не менялось (изменено только
  state/optimization/ — собственное хранилище находок).

## Качество классификатора (критическое ревью)

- Первичный прогон давал 111 пар «дублей» — ложные срабатывания на общем
  шаблоне волновых задач (T1510 «Автопланировщик дня» × T1511 «AI-помощник
  на встречах», сходство 0.92 из-за болванки промпта). Исправлено
  вычитанием общих токенов (встречаются >50% активных задач, выборка ≥10):
  111 → 5 пар, верхние — реальные дубли.
- unused-script: исключены данные (.json/.pdf/.txt), скрипты архива
  помечены зоной archive → review (не auto-disable).
- Не продемонстрировано вживую: UI-страница против живого сервера —
  python-эндпоинты требуют рестарта сервера (запрещён правилами задачи);
  UI покрыт тестами (vitest), серверная часть — pytest + E2E analyze.

## Ограничения

- excess-tool-calls, oversized-context — не реализованы (нет телеметрии
  прогона; след. шаг — метрики из results/artifacts).
- Launchd/cron-ссылки вне репо: динамические ссылки помечены
  неопределённостью в evidence каждой находки.
- Автоисполнение решений отсутствует (assistant-013): только preview/dry run.
