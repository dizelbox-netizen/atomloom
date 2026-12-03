# TEST_REPORT: Проактивный радар (промпт 03/30, T1502)

Дата: 30.11.2026. Окружение: локальный venv ассистента (.venv, pytest),
tmp_path-изоляция state (конвенция conftest).

## Команды и результаты
- `.venv/bin/pytest tests/test_radar.py -q` → **16 passed**
- `cd web && npx vitest run src/components/RadarPanel.test.tsx` → **5 passed**
- `cd web && npx tsc -b` → **0 ошибок**
- `cd web && npx eslint src/components/RadarPanel.tsx src/App.tsx src/api.ts …` → **0 замечаний**

## Обязательные сценарии промпта (раздел 7)
- Один входной event трижды → одна карточка (count 1→2→3) — test_same_event_thrice_is_one_signal ✅
- Шторм из 100 сигналов → группировка в ≤10 карточек, все 100 событий
  учтены суммарным count — test_storm_of_100_groups_bounded_by_group_max ✅
- Истёкший источник → degraded виден в /api/radar/detectors/status и в UI,
  не «всё в порядке» — test_expired_source_visible_as_degraded ✅
- Ложная тревога после dismiss не повторяется до изменения сигнала
  (fingerprint) — test_dismiss_suppresses_until_content_changes ✅
- Недостаточные права на внешний источник → 403, ничего не просочилось
  (API и модуль) — test_external_source_requires_permission ✅

## Дополнительно
- Детекторы: overdue_wait (waits_since), status_change (watermark),
  metric_anomaly (mean+2std, окно 120 точек, минимум 8) ✅
- create-task: повтор по сигналу → 409 (одно событие — одна задача) ✅
- snooze: скрытие до snooze_until, авто-возврат в open ✅
- correlate: ответ чата → лог дела + закрытие overdue-сигнала ✅
- API: фильтры/пагинация, обновление детектора ✅

## Ограничения
- E2E на живом сервере не запускался (правки фронтенда требуют пересборки
  web/ под service.lock — по регламенту отдельно); проверка API выполнена
  через TestClient на изолированном state.
- Детекторы не встроены в фоновый тик сервера — запуск детерминированный
  (кнопка/UI/API/приём метрик), внешних отправок нет по умолчанию.

## Rework после кросс-ревью (F001–F004, claude, 01.12.2026)

- `.venv/bin/pytest tests/test_radar.py -q` → **19 passed** (+3: backfill
  идемпотентность, валидация партии, API backfill)
- `cd web && npx vitest run src/hooks/useRadarAttention.test.ts
  src/components/RadarPanel.test.tsx` → **10 passed**
- `cd web && npx vitest run` → **51 файл, 525 passed**
- `cd web && npx tsc -b` → **0 ошибок**; `npx eslint` по изменённой зоне →
  **0 замечаний**
- Полный backend-сюит и пересборка web/ под service.lock — см. отчёт задачи.

Покрытие rework: WS radar:signal → тост urgent (useRadarAttention, 5 кейсов);
backfill — повтор приёма окна идемпотентен, битая партия не принимается
частично, API 200/400/403; шторм — фактическое поведение (GROUP_MAX=50 →
2 карточки из 100, count=100).

## Rework после второго ревью (R001–R003, T1932, 02.12.2026)

- `.venv/bin/pytest tests/test_radar.py -q` → **22 passed** (+3:
  self-grant через payload → 403 у ingest и backfill, владелец проходит;
  счётчик dismissed-сигнала заморожен; include_hidden = dismissed + snooze,
  алиас include_dismissed)
- `cd web && npx vitest run` → **55 файлов, 543 passed**
- `cd web && npx tsc -b` → **0 ошибок**; eslint по изменённой зоне →
  **0 замечаний** (25 pre-existing ошибок в чужих файлах волны —
  CommitmentsPage, SkillsPanel и др., не зона задачи)
- Полный backend-сюит и пересборка web/ под service.lock — см. отчёт задачи.

Покрытие rework: внешний источник не выдаёт себе право полем payload;
одно WS-соединение на страницу (дубли ContextSidebar/TaskDetailPanel
переведены на tasksEvents); счётчик повторов только у открытых карточек;
include_hidden по смыслу имени.
