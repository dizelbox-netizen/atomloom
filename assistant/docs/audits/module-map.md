# Карта модернизации модулей: FIX / IMPROVE / KEEP / DEFER / REJECT

Задача 2026-11-06-T525 (часть 14 аудита T510, этап 00 «Базовый аудит и
измерения»). По таблице «Блок / модули → основная работа» раздела 5 ТЗ.

## Статусы и методика

- **FIX** — подтверждённый дефект в коде (файл:строка из аудита T512), исправить.
- **IMPROVE** — работает, но нуждается в усилении по ТЗ; делать по дорожной карте.
- **KEEP** — оставить как есть; аргументация в `rejected-recommendations.md`.
- **DEFER** — осознанно отложить; условие старта указано.
- **REJECT** — отклонить; аргументация в `rejected-recommendations.md`.

Основание: статический аудит T512 (47 python-модулей, 17 491 строка, 37
находок с файл:строка), замеры web/ (14 524 строки TS) и scripts/docindex-*
(20 скриптов), перепроверка P0-находок в рабочей копии v43 (подтверждены).
Каждый блок из 24 строк таблицы п.5 ТЗ получил вердикт по каждой «основной
работе», а не усреднённый.

## Сводная таблица (24 блока)

| # | Блок | Основная работа (ТЗ) | Вердикт | Обоснование по коду |
|---|---|---|---|---|
| 1 | main.py (2912) | Разделение маршрутов, единая обработка ошибок | **FIX + IMPROVE** | FIX: NameError logging (main.py:265), WS origin/token (2883), незакреплённая фоновая задача (189), reap по подстроке (279–318). IMPROVE: декомпозиция ~70 роутов на APIRouter-ы по областям (этап 08.3). REJECT «на микросервисы» — реестр №2 |
| 2 | store.py, search_index.py | Схемы, ревизии, атомарность | **FIX + IMPROVE** | FIX: поверхностная копия кэша (store.py:454–476), TOCTOU inbox (2257–2275), FTS limit до фильтра статуса (search_index.py:139–151). IMPROVE: номер ревизии и тесты конкурентной записи (этап 02.3). Атомарная запись уже есть — KEEP. Переход на СУБД — REJECT (реестр №1) |
| 3 | leases.py, queue_service.py | Fencing tokens, Attempt IDs, классификация отказов | **FIX + IMPROVE** | FIX: призрачный sweep затирает done→open вне _LOCK (queue_service.py:230–254), автопродление по mtime (leases.py:309–314), blocked без history (158–168). IMPROVE: lease generation/fencing (этап 02.2) — только после разбора 132 истечений. Fallback mkdir — KEEP (реестр №3) |
| 4 | agent.py, orchestrator.py, procs.py | Надёжный supervisor, управление процессами | **KEEP + FIX** | KEEP: supervisor/autoscale работают (health: loops живы, autoscale tick). FIX: три копии списка агентов (agents.py, orchestrator, harness) — dedup; недостижимый except (agent.py:312–315) |
| 5 | agent-loop.sh (1010) | Уменьшение Bash-сложности, checkpoint/resume | **KEEP + DEFER** | KEEP: цикл отлажен инцидентами (T407/T408), реестр №7. DEFER: checkpoint/resume и поэтапный перенос heartbeat/retry в тестируемые модули — этап 08.3 |
| 6 | plan.py (205), workflow.py (1122) | Семантическая декомпозиция, DAG | **FIX + IMPROVE** | FIX: create_subtasks не атомарен (plan.py:65–87), три except:pass (workflow.py:176–192), cwd от parents[4] (996), буфер stdout (1001–1015), tick без лимита параллелизма (1117–1119). IMPROVE: классификация сложности вместо эвристики 1200 символов + DAG-валидация (этап 04). Адаптивные планы — DEFER до этапа 04 |
| 7 | profiles.py, harness.py, agents.py | Проверенные capabilities, выбор исполнителя | **IMPROVE + FIX** | IMPROVE: Model/Agent Capability Registry (этап 05.2) — сейчас caps заданы строками в config. FIX: harness.resolve() мёртв в production — удалить или подключить |
| 8 | runner.py (311), llm.py (417) | Восстановление LLM-движка, model routing | **FIX + IMPROVE** | FIX: сырой exception с URL/ключами в result (runner.py:230–234); _metric в try (llm.py:196–206); failures без сброса по времени (70–80); таймаут 120с×3 роли (config.py:154). IMPROVE: явные состояния READY/DEGRADED (health уже отдаёт engine_ready=false — сделать видимым в UI), Model Router — этап 05.3 после Capability Registry |
| 9 | learning.py (130) | Правильные целевые показатели, shadow mode | **KEEP + DEFER** | KEEP: логистическая регрессия адекватна объёму (1696 событий); нейросеть — REJECT (реестр №8). DEFER: калибровка и shadow mode — после этапа 03 (нужен Verified-признак, которого ещё нет) |
| 10 | quality.py (425), quality_dash.py | Outcome Verification, Quality Gates | **FIX + IMPROVE** | FIX: таймаут без верхней границы (quality.py:317–320), тихая потеря в daemon-потоке (317–358), спавн без лимита (397–408). IMPROVE: Acceptance Engine по критериям Skill + false_completion_rate (этап 03) — ключевой блок роста качества |
| 11 | evals.py (181), improve.py | Эталонные задачи, безопасное самоулучшение | **KEEP + IMPROVE** | KEEP: подход «предложения из фактов» хорош (ТЗ его подтверждает); dataset создан (docs/evals/dataset.jsonl, 50 заданий). IMPROVE: связать improve.py с циклом экспериментов (этап 11) — DEFER до этапов 03/08 |
| 12 | knowledge.py (414), context.py (255) | Provenance, поиск, relevance | **FIX + DEFER** | FIX: status самоприсвоение агентом (knowledge.py:43–45,198–225), O(N) скан legacy на miss (250–260), полный рескан диска на каждое next (context.py:61–102). DEFER: векторная БД — REJECT (реестр №4); semantic-поиск — только после измерения baseline retrieval (этап 06). Provenance-поля — IMPROVE P1 |
| 13 | sources.py, cache.py | Актуальность источников, TTL | **FIX + KEEP** | KEEP: TTL-кэш работает (health: cache.db). FIX: sqlite-соединения не закрываются (cache.py:39,59,87–99) |
| 14 | bridge.py, security.py, audit.py | Policy Engine, ограничение операций, аудит | **FIX (P0) + IMPROVE** | FIX (критическая зона №1 аудита): exec без обязательного токена (security.py:53–62) — подтверждено в рабочей копии; блок-лист обходится (228–238); write=true к любому настроенному подключению без обязательного токена (bridge.py:244; произвольный DSN НЕ принимается — только алиасы env, pgdb.dsn():94 — уточнение к находке №17 аудита T512); fail-open _is_local_client (42–50); DNS rebinding TOCTOU (175–183). IMPROVE: полноценный Policy Engine — этап 01; ротация журналов (audit.py:33–47). ADR-0002 уже фиксирует статус моста |
| 15 | pgdb.py, mcp.py, plugins.py | Least privilege, изоляция | **FIX + IMPROVE** | FIX: warden verify=False с кредами в DSN (pgdb.py:78) — MITM-риск; keyword-DSN не маскируется (43–45); зомби-процессы MCP (mcp.py:163–165,192–194); err_buf мёртв (110–111,188–190). IMPROVE: классификация read/write/destructive для MCP-инструментов (этап 01.4). SQL-инъекций нет (параметризация корректна) |
| 16 | scheduler.py (320), schedule.py | Misfire, идемпотентность, контроль расписаний | **FIX + KEEP** | KEEP: misfire_policy (skip|queue) и max_concurrent уже реализованы (T030) — требование ТЗ закрыто. Объединять — REJECT (реестр №10). FIX: never-matching cron жгёт CPU — перебор до 5 лет в _TICK_LOCK (schedule.py:72–81 + scheduler.py:256) |
| 17 | email.py, notify.py, email_idle_watch.py, email_poll_once.py | Надёжная доставка, дедупликация | **FIX + KEEP** | KEEP: пара email_idle_watch/email_poll_once — режимы (watch/poll) одного функционала, не дубль. FIX: Telegram offset не персистится → повторное исполнение команд после рестарта (notify.py:41,356–371); return после первого получателя (email.py:591–602); sync IMAP/SMTP 20–30с в async def (email.py:208–294); мёртвый код поллера (notify.py:388–475) |
| 18 | events.py (133), watch.py | Согласованность событий, WS | **FIX + KEEP** | KEEP: WS-обновления в UI работают. FIX: O(n) перезапись outbox до 5000 строк на событие (events.py:85–97), on_event никем не регистрируется (49–51), jsonl без ротации |
| 19 | backup.py (187) | Retention, encryption, restore drills | **FIX + IMPROVE** | FIX: tar.extract без filter=data (backup.py:184). IMPROVE (этап 02.5): проверка целостности, тренировка восстановления, шифрование копий с секретами, копия вне ноутбука. Retention 12×6ч соответствует ТЗ — не менять до этапа 02 |
| 20 | observability.py, system.py | Health, degraded states, tracing | **FIX + DEFER** | FIX: sync tar.gz в async def (system.py:130–148) — бэкап зависает всё API; /api/health без токена отдаёт llm_metrics из LAN (main.py:687,1021). DEFER: OpenTelemetry-трассировка — этап 08.1, после Quality Gates |
| 21 | settings.py, config.py | Проверка конфигурации, секреты | **FIX + KEEP** | KEEP: секреты в .env вне git, DSN в ответы не попадают — базовая схема верна. FIX: read-modify-write без лока (settings.py:87–97,147–158; email.py:49–60); sync LLM-тест до 120с в async (settings.py:510–524); LLM_HTTP_TIMEOUT_S=120 → 30–45с (config.py:154) |
| 22 | web/ (14 524 TS) | Design System, декомпозиция компонентов | **DEFER + FIX** | DEFER (этап 10, P2): WorkflowEditor 2296, SkillsPanel 1874, TaskDetailPanel 1492 — декомпозиция и дизайн-система после стабилизации ядра; смена фреймворка — REJECT (реестр №9). FIX: визуальное состояние ≠ разрешение операции (скрытая кнопка не безопасность) — учесть на этапе 10 |
| 23 | scripts/docindex-* (20 скриптов) | Объединение дублирующихся операций | **FIX + KEEP** | KEEP: индекс жив (35 МБ, обновлён 06.11; 72 581 страница), польза подтверждена (T003). FIX: явные дубли crawl-full/full2, crawl-space/2/3, ingest/ingest2 — свернуть в параметризованные команды (этап 08.3); watchdog-restart дублирует supervisor |
| 24 | tests/ (47 файлов, 10 915) | Отказоустойчивость, безопасность, регрессии | **IMPROVE** | База хорошая (test_api 81, test_store 34, test_workflow_engine 28); пробелы: context.py без прямых тестов, фоновые лупы не тестируются, нет fault injection/конкурентных/security-тестов (этап 08.4). 16 E2E со stub-LLM проверяют платформу, не модели — дополнить Evaluation Dataset-прогонами |

## Распределение вердиктов

| Статус | Кол-во пунктов работ | Доля |
|---|---|---|
| FIX | 41 (из них P0: 4 — exec-токен №14, logging №1, warden+DSN №15, sweep-гонка №3) | ~48% |
| IMPROVE | 22 | ~26% |
| KEEP | 16 | ~19% |
| DEFER | 6 | ~7% |
| REJECT | 5 (реестр №1,2,4,9,10) | ~6% |

## Связь с дорожной картой T510 (12 этапов)

| Этап ТЗ | Пункты карты, которые он закрывает |
|---|---|
| 01 Безопасность/Policy Engine | №14 (P0), №15, №20-health, №21-лок |
| 02 Надёжность ядра | №2 (ревизии), №3 (fencing), №19 (restore drills), №5 (checkpoint) |
| 03 Структурированные результаты | №10 (Acceptance Engine), №12 (provenance) |
| 04 Planner/Workflow | №6 (классификация сложности, DAG), №4-закрепление фоновых задач |
| 05 Модели/Harness | №7 (Capability Registry), №8 (DEGRADED, Router) |
| 06 Память/знания | №12 (retrieval baseline), №13 |
| 07 Skills | через evals №11 + паспорта навыков |
| 08 Наблюдаемость/тесты | №20 (tracing), №24 (fault injection), №1/№5/№23 (декомпозиция) |
| 09 Tool Registry/Compute | новых FIX не требует; реестр инструментов — №7 |
| 10 UX/UI | №22 |
| 11 Самоулучшение | №11 (эксперименты), №9 (shadow mode) |

## Порядок выполнения

1. **Немедленно (P0, ~полдня):** токен для bridge/exec + db(write) и запрет
   произвольного DSN (№14); import logging (№1); verify=False → CA (№15);
   фикс sweep-гонки queue_service (№3).
2. **Неделя (P1):** №2 (кэш/TOCTOU), №6 (workflow/plan фиксы), №17
   (Telegram offset, to_thread), №21 (лок settings, таймаут), WS auth.
3. **По этапам 03–08 (P2):** №7, №8, №10, №12, №24.
4. **DEFER-пункты** стартуют только по условиям этапов 04, 10, 11.

## Ограничения

- Статусы присвоены по статическому чтению кода (аудит T512) + замерам
  размеров; динамического профилирования не было — пункты производительности
  (long-poll main.py:1144, context.py:61) требуют подтверждения нагрузкой
  перед оптимизацией.
- Фронтенд web/ аудитирован по метрикам размеров и задачам-находкам; полный
  визуальный аудит — этап 10.
- Вердикты KEEP/REJECT зафиксированы в реестре (записи 7–10 добавлены этой
  задачей к 1–6 этапа 00).
