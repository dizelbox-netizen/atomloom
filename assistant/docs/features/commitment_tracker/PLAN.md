# PLAN.md — Диспетчер обязательств (Commitment Tracker)

Промпт 07/30 (задача 2026-11-30-T1506, волна P1). Реализуется минимальный
вертикальный сценарий: коллега обещал прислать спецификацию до четверга →
ассистент сохраняет предложение обязательства → владелец подтверждает →
запись ждёт входящего ответа → черновик напоминания готовится, но не
отправляется без разрешения.

## Шаг A. Разведка (факты, без правок)

- Существующей реализации реестра обязательств **нет** (grep `commitment`
  по `server/`, `web/src/`, `tests/`): слово встречается только как
  `kind` факта контакта (`server/contacts.py`) и в списке KINDS шефа.
  Дубликат не создаём — строим свой реестр, лексику переиспользуем.
- Эталон волны — `server/attention.py` (T1505): модуль + роуты в
  `server/main.py` + `tests/test_*.py` + компонент в `web/src/components/`
  + `api.ts` + страница в `web/src/App.tsx` + docs/features/<slug>/.
- Хранилище: по правилам пакета state/ — источник истины в
  markdown+frontmatter. Паттерн — `server/contacts.py` (`_dump/_read/
  _bump`, атомарная запись `store.atomic_write_text`).
- Готовая лексика обязательств: `COMMITMENT_WORDS` в `server/contacts.py:39`.
- Права: решение владельца проверяется `security.require_owner_decision`
  (агент не может подтверждать/закрывать чужие обязательства — 403).
- Планировщик `server/scheduler.py` — тик по созревшим шаблонам задач/
  навыков; прямого крюка для периодических проверок вне шаблонов нет.
- Конкурентная запись задач не затрагивается: свой каталог
  `state/commitments/`, задачи только читаются (`store.read_task`).

## Шаг B. Мини-план MVP

**Варианты хранилища:** (1) JSON-файлы как attention — быстро, но ломает
правило markdown+frontmatter; (2) markdown+frontmatter как contacts —
соответствует правилам пакета; (3) SQL — новая зависимость, запрещена
пунктом 7 промпта. **Выбран вариант 2** (цена: чуть больше кода парсинга —
паттерн уже есть в contacts.py; выгода: state/ остаётся источником истины).

**Схема данных** (state/commitments/<commitment_id>.md, frontmatter):

- `commitment_id` — `cm-<хэш(subject+other_party)[:10]>`, стабильный:
  повторное предложение того же обязательства не создаёт дубль (дедуп).
- `schema_version` = 1
- `subject`, `owner` (владелец/ответственный), `other_party` (кто обещал)
- `source_refs` — JSON-список `[{kind, ref, at}]` (первоисточники,
  минимум один; карточка ссылается на источник)
- `due_at` (ISO 8601 с зоной), `time_zone`
- `scope` (global|project:<имя>|personal), `status`
- `next_check`, `snooze_until` (плановый контроль сроков)
- `related_task_ids` (JSON-список task:<id>)
- `confidence` (high|medium|low), `reviewed` (bool)
- `reminder_draft` — JSON {to, text, reason, created_at} | отсутствует
- `created`, `updated`, `version` (ревизия для expected_revision),
  `history` — JSON-список событий CommitmentEvent {at, action, by, extra}

Статусы: `proposed` → (confirm владельца) → `waiting` → (resolve/cancel
владельца) → `resolved|cancelled`. `match-reply` ставит `reply_detected`
(не resolved: подтверждение за владельцем).

**Маршруты** (server/main.py):

- `GET /api/commitments?filter=all|proposed|waiting|overdue`
- `POST /api/commitments` — предложение (extract на клиенте вызова;
  дедуп по commitment_id → merge)
- `GET /api/commitments/waiting`, `GET /api/commitments/count`
- `GET /api/commitments/{id}`
- `PATCH /api/commitments/{id}` — expected_revision, иначе 409
- `POST /api/commitments/{id}/confirm|resolve|cancel|snooze` — только
  владелец (403 агенту)
- `POST /api/commitments/{id}/propose-reminder` — черновик, отправки нет
- `POST /api/commitments/{id}/match-reply` — сопоставление ответа

**Извлечение (extract)**: `extract_proposal(text, ...)` — детерминированная
эвристика: лексика обязательств + распознавание срока («до четверга»,
«завтра», «до 05.12», «до 2026-12-05», «к 18:00»). Неоднозначные фразы
(«когда-нибудь посмотрю») → `confidence: low`, без `due_at`, статус
`proposed`, `reviewed: false` — не факт. LLM-извлечение — не в MVP
(недетерминировано в тестах), фиксируется как следующий шаг.

**Feature flag / откат:** `COMMITMENTS_ENABLED` в config (по умолчанию
true, как у contacts); откат — отключение роутов, файлы state/commitments/
не трогаются. Миграции не нужны (новое хранилище, schema_version задан).

**Тесты** (tests/test_commitments.py): 5 обязательных кейсов промпта
(расплывчатый срок, дедуп двух harvest, релевантный ответ, таймзоны
через полночь, запрет отправки) + 409 по ревизии, 403 агенту, snooze,
перезапуск (переживание состояния в файлах), пустые/битые входы.

## Шаги C–G

- C: `server/commitments.py` + `tests/test_commitments.py`
- D: роуты в `server/main.py` (валидация, 400/403/404/409)
- E: сквозной прогон pytest, связь с задачами (related_task_ids читается
  из store), match-reply сценарий
- F: `web/src/components/CommitmentsPage.tsx` + `api.ts` + `App.tsx`
  (+ палитра команд), loading/empty/error, fmtMsk для дат
- G: tsc, vitest, vite build (под service.lock), pytest-регресс,
  E2E-смоук на изолированном state (порт 8702), STATUS.md, TEST_REPORT.md
