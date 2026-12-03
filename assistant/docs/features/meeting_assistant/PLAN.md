# PLAN.md — AI-помощник на встречах (промпт 10/30, задача T1511)

Первоисточник: `state/inbox/2026/11/30/t1491-prompts/10_meeting_assistant.md`
(письмо владельца 30.11, T1491). Дата: 30.11.2026.

## MVP (самый маленький вертикальный сценарий)

Загрузка текстовой стенограммы → детерминированный разбор (повестка, решения,
поручения-кандидаты, вопросы — каждое утверждение со ссылкой на фрагмент и
тайм-код, если он есть) → подтверждение протокола владельцем с правкой
пунктов → после approve создание связанных задач только из подтверждённых
поручений. Повторный импорт той же стенограммы не создаёт дублей.

## Схема данных (state/meetings/<meeting_id>.json)

- `MeetingRecord`: meeting_id, title, source_ref, transcript_ref, transcript_sha256,
  occurred_at, timezone, participants, permissions (consent/заметки), status
  (draft/approved), transcript (текст, ≤ 200 000 знаков), schema_version,
  created_at/updated_at/created_by.
- `MeetingFinding`: finding_id, kind (decision/action/open_question/agenda),
  text, speaker, source_span (строки стенограммы), timestamp, owner (или
  "unknown"), due_at, verification (pending/confirmed/edited/rejected),
  action_task_id, edited_text.
- `MeetingMinutes`: version, status, approved_by, approved_at, agenda,
  decisions, actions, open_questions. Правка после approve → новая версия
  (status=draft), старая сохраняется в `revisions`.

## Маршруты (в server/main.py, паттерн evidence_map)

- `POST /api/meetings/import` — JSON {title?, transcript_text, occurred_at?,
  participants?, source_ref?, by?}; идемпотентность по sha256 стенограммы;
  аудио/неподдерживаемый тип → 422 «STT недоступен» (явно, без молчаливой
  конвертации).
- `GET /api/meetings` — список сводок.
- `GET /api/meetings/{id}` — запись + протокол; `viewer` не в participants и
  не владелец → 403 без содержимого.
- `POST /api/meetings/{id}/minutes` — правка пунктов ({findings}); после
  approve создаёт новую ревизию.
- `POST /api/meetings/{id}/minutes/approve` — {approved_by}; только из draft.
- `POST /api/meetings/{id}/create-actions` — задачи из подтверждённых
  поручений через `store.create_task`; idempotent (action_task_id на finding).
- `GET /api/meetings/{id}/minutes.md` — экспорт протокола в Markdown.

## Парсер (детерминированный, без LLM)

Нормализация строк, спикеры по префиксу «Имя:», тайм-коды `[ММ:СС]`/`[ЧЧ:ММ:СС]`
/`ММ:СС` в начале строки. Маркеры: решения («решено», «решили», «договорились»,
«итог»), поручения («подготовит», «сделает», «отправит», «возьмёт на себя»,
«обязуюсь», «нужно сделать»), вопросы («?»). Хедж-фразы («может быть»,
«возможно», «давайте подумаем», «обсудим», «наверное») → утверждение не
становится обязательством (open_question/followup или пропускается).
Исполнитель/срок не определены → owner/due_at = "unknown"/None и
verification=pending (запрос подтверждения). Дедлайны: «до/к ДД.ММ», «к
пятнице» и т.п. — если день недели без даты, срок = ближайший будущий.

## Feature flag и откат

Фича изолирована: новый модуль + новые маршруты + новая страница UI; рабочие
потоки не затрагиваются. Откат — удаление маршрутов из main.py и ссылки на
страницу в App.tsx (данные state/meetings/ не мешают остальным). Рестарт
сервера требуется для активации backend-части (выполнение — вне задачи,
по правилам ассистента).

## Тесты (tests/test_meetings.py, изолированный state через tmp_path)

1. «может быть сделаем» не становится обязательством;
2. повторный import не создаёт новые встречи/действия;
3. недоступное STT объясняется явно (422 с внятной причиной);
4. незнакомый участник не получает доступ к записи (403);
5. модификация после approve создаёт новую ревизию;
6. негативные: пустая стенограмма, approve из approved, create-actions из
   draft, повторный create-actions без дублей, несуществующая встреча (404).

## STATUS.md / TEST_REPORT.md

Ведутся в этом каталоге, обновляются после каждого этапа A–G.
