# PLAN: Проактивный радар событий (промпт 03/30, T1502)

## MVP
Rule/event-driven механизм: идемпотентный приём событий из разрешённых
источников → дедупликация → детекторы → карточки-сигналы → действия
(создать задачу / отложить / ложная тревога). Внешних отправок нет.

## Затрагиваемые файлы
- `server/radar.py` — новый модуль: EventSignal/SignalDecision/DetectorConfig,
  ingestion, watermark, 3 детектора, маршрутизация, шумоподавление.
- `server/config.py` — каталог `state/radar/` (RADAR) + STATE_DIRS.
- `server/main.py` — 10 эндпоинтов `/api/radar/*`.
- `web/src/api.ts`, `web/src/components/RadarPanel.tsx` (+тест), `App.tsx`,
  `ContextSidebar.tsx` — страница «Радар».
- `tests/test_radar.py` — 16 тестов, включая 5 обязательных сценариев промпта.
- `docs/features/proactive_radar/{PLAN,STATUS,TEST_REPORT}.md`.

## Схема данных
- EventSignal{signal_id, schema_version, source, source_event_id, event_type,
  category, subject_ref, severity, observed_at, detected_at, evidence_refs,
  confidence, permission_scope, dedupe_key, fingerprint, group_key, status,
  task_id, snooze_until, count, decisions[], created_at, updated_at, actor}.
- SignalDecision{decision_id, signal_id, action, policy, task_id, actor,
  reason, at}.
- DetectorConfig{source, scope, threshold, cooldown_s, enabled}.
Хранилище: `state/radar/{signals,watermarks,metrics,detectors,status_cache,
waits_since}.json`. Задачи остаются в store — параллельного источника истины
нет.

## Маршруты
- GET /api/radar/signals — фильтры status/severity/source + пагинация
- POST /api/radar/ingest — идемпотентный приём (dedup по (source,event_id)
  и fingerprint; шторм группируется; scope=external без разрешения → 403)
- POST /api/radar/metrics — точка метрики + детектор аномалии (baseline)
- POST /api/radar/detect — прогон детекторов overdue_wait/status_change
- POST /api/radar/correlate — ответ чата ↔ WaitingFor (обновление дела)
- POST /api/radar/signals/{id}/dismiss|snooze|create-task
- GET /api/radar/detectors/status — без секретов
- POST /api/radar/detectors — чувствительность/включённость

## Тесты
См. TEST_REPORT.md: дедуп, шторм 100, degraded-источник, dismiss-suppression,
403 на внешний источник, детекторы, snooze-wake, create-task 409, API.

## Откат
Правка локальна и аддитивна: удалить `server/radar.py`, блок `/api/radar/*`
в `server/main.py`, RADAR из `config.py`, страницу «Радар» из web — состояние
живёт только в `state/radar/`, существующие подсистемы не затронуты.
