# STATUS: Проактивный радар (промпт 03/30, T1502)

Дата: 30.11.2026. Исполнитель: opencode#2 (задача 2026-11-30-T1502).

## Чек-лист этапов A–G
- [x] A — разведка: events.py (outbox, WS), notify.py, scheduler.py, store.py
      (create_task/update_task/append_log/list_tasks/atomic_write_text),
      observability.py, конвенции недавних фич (uncertainty T1495, digests T1508).
- [x] B — мини-план: MVP = хранилище state/radar/ + 3 детектора + 10 API +
      страница «Радар»; см. PLAN.md.
- [x] C — контракты и тесты: radar.py (валидация source/event_type/severity/
      scope, schema_version "1"), tests/test_radar.py — модель и негативные
      сценарии.
- [x] D — backend: идемпотентный ingest, watermark, группировка шторма,
      dismiss-suppression, детекторы, маршрутизация severity.
- [x] E — сквозная интеграция: correlate_reply связывает ответ чата с задачей
      в waits_owner (лог дела + закрытие overdue-сигнала); create_task через
      store.create_task (tags=["radar"]).
- [x] F — интерфейс: страница «Радар» (📡 в «Ещё»): фильтры, degraded
      источники, действия, таблица детекторов; loading/empty/error состояния.
- [x] G — проверки: pytest 16/16 (test_radar.py), tsc -b 0 ошибок, eslint 0
      замечаний; см. TEST_REPORT.md.

## Изменённые файлы
server/radar.py (новый), server/config.py, server/main.py,
web/src/api.ts, web/src/components/RadarPanel.tsx (новый),
web/src/components/RadarPanel.test.tsx (новый), web/src/App.tsx,
web/src/components/ContextSidebar.tsx, tests/test_radar.py (новый).

## Контракты
EventSignal / SignalDecision / DetectorConfig, schema_version "1" — см. PLAN.md.

## Блокеры
Нет. Прогон детекторов — по кнопке «Проверить сейчас» (POST /api/radar/detect)
и на приёме метрик; в cron-циклы сервера сознательно не встраивался.

## Один следующий шаг
По решению владельца: привязать запуск детекторов к фоновому тику сервера
(например, рядом с email_idle_watch) и настроить ingest реальных источников
(чатзон-поллинг, метрики мониторинга через bridge).

## Rework после кросс-ревью (F001–F004, claude, 01.12.2026)

- **F001** — WS radar:signal теперь обрабатывается фронтом: новый хук
  `web/src/hooks/useRadarAttention.ts` (+ тест, 5 кейсов), тост «🚨 Радар:
  срочный сигнал» в App.tsx для urgent-сигналов; кнопка открывает страницу
  «Радар». informational/needs_investigation не пушатся.
- **F002** — формулировки честные: route для informational — метка для
  будущей дайджест-интеграции (не реализована); docstring radar.py уточнён,
  отчёт задачи исправлен.
- **F003** — реализован минимальный backfill: `radar.backfill(source,
  events)` — идемпотентный повторный приём пропущенного окна (валидация всей
  партии ДО приёма, дедуп по (source, event_id)/fingerprint); API
  `POST /api/radar/backfill`; 3 теста.
- **F004** — тест шторма переименован в
  `test_storm_of_100_groups_bounded_by_group_max` и проверяет фактическое
  поведение: GROUP_MAX=50 → 100 событий дают ровно 2 карточки, count 100.

Изменённые файлы rework: server/radar.py, server/main.py,
tests/test_radar.py, web/src/hooks/useRadarAttention.ts (новый),
web/src/hooks/useRadarAttention.test.ts (новый), web/src/App.tsx,
web/dist (пересобран под service.lock).

## Rework после второго ревью (R001–R003, T1932, 02.12.2026)

- **R001 (medium)** — право внешнего источника больше не берётся из payload:
  `POST /api/radar/ingest` и `/api/radar/backfill` читают разрешение из
  атрибуции запроса — external пропускается только для не-агентного loopback
  (владелец); `X-Assistant-Agent` права не даёт, поле `allow_external` в
  теле игнорируется (main.py). Тест
  `test_external_permission_not_self_granted_via_payload`.
- **R002 (low)** — одно WS-соединение `/ws/tasks` на страницу: общий менеджер
  `web/src/tasksEvents.ts`; на него переведены useLiveTasks, useRadarAttention,
  useChiefAttention, а также последние дубли — ContextSidebar и
  TaskDetailPanel (менеджер умеет onOpen/onClose).
- **R003 (low)** — (а) `list_signals`: параметр переименован в
  `include_hidden` (показывает dismissed и активный snooze),
  `include_dismissed` остался алиасом; (б) удалена недостижимая ветка
  `dismissed_fingerprint` в шторм-группировке (dismissed-карточка всегда
  вне open-ветки); (в) счётчик `count` растёт только у открытой карточки.

Изменённые файлы: server/radar.py, server/main.py, tests/test_radar.py,
web/src/tasksEvents.ts, web/src/components/ContextSidebar.tsx,
web/src/components/TaskDetailPanel.tsx (+его тест), web/dist (пересобран
под service.lock).
