# План: Детектор неопределённости (фича 18/30, T1495)

## Зачем

Определять критические пробелы информации и противоречия ДО выдачи
уверенного ответа; выбирать уточнение, целевую проверку или честное
оговорённое ограничение. Рабочий сценарий: агент видит два разных
значения параметра в Confluence и коде — вместо уверенного неправильного
ответа фиксирует конфликт, оценивает актуальность и проверяет фактическое
состояние.

## MVP

- Новая таксономия неопределённостей и элементы `UncertaintyItem`
  в `server/uncertainty.py` (хранилище `state/uncertainty/<task_id>.json`).
- Дешёвый детерминированный валидатор `detect()`: собирает сигналы из
  существующих подсистем (без дублей и параллельного источника истины):
  - карта доказательств `evidence_map` (claims: contradicted → conflict,
    stale → stale_source, unverified+evidence → weak_evidence,
    unverified без evidence и gaps → missing_source);
  - структурированный результат `results` (findings без evidence_refs,
    limitations);
  - контрольные точки `checkpoints` (применённые действия без
    подтверждённого постусловия → uncertain_tool_outcome);
  - открытые уточнения (pending_clarify → ambiguous_intent).
- Risk-policy по impact: low → disclose (оговорка), medium → verify
  (целевая проверка), high → block (автодействие блокируется до фактов
  или решения владельца). Verdict — `summary.allow_auto`.
- API: `GET/POST /api/tasks/{id}/uncertainties`,
  `POST .../uncertainties/detect`, `POST .../uncertainties/{uid}/resolve`;
  сводка в `/outcome` и прогон детектора в `/verify`.
- UI: секция «Что не удалось подтвердить» (`UncertaintyList.tsx`) рядом
  с картой доказательств: компактный список, кнопка «Проверить
  дополнительно», закрытие элемента владельцем, технические детали
  по раскрытию.

## Затрагиваемые файлы

| Файл | Изменение |
|---|---|
| `server/uncertainty.py` | новый модуль |
| `server/config.py` | `UNCERTAINTY`-каталог + STATE_DIRS |
| `server/main.py` | 4 эндпоинта + сводка в outcome/verify |
| `web/src/api.ts` | типы и 3 клиентские функции |
| `web/src/components/UncertaintyList.tsx` | новый компонент |
| `web/src/components/TaskDetailPanel.tsx` | подключение секции |
| `tests/test_uncertainty.py` | 14 тестов |
| `docs/features/uncertainty_detector/*` | план/статус/отчёт тестов |

## Схема данных

`UncertaintyItem{uncertainty_id, task_id, statement, type, impact,
policy, claim_ref?, evidence_refs[], verification_action, unresolved,
resolution{outcome, note, by, at}|None, source: manual|detector,
source_key, attempt_id?, created_by, created_at, updated_at}`,
`schema_version: 1.0`. Идемпотентность детектора — по `source_key`.

## Тесты (обязательные сценарии промпта)

1. Противоречивые источники → conflict (high), allow_auto=false.
2. Нет источника → missing_source, утверждение unverified.
3. Низкорисковая задача → weak_evidence (low, disclose), завершается
   с оговоркой.
4. Сбой инструмента → uncertain_tool_outcome, исход inconclusive,
   не «проблемы нет».

## Feature flag и откат

Фича добавочная: без записей в `state/uncertainty/` и без вызовов
эндпоинтов поведение системы не меняется (существующие ответы получили
только информативное поле `uncertainties`). Откат — удалить секцию UI и
эндпоинты; данных-миграций нет. Коммит/пуш — только по апруву владельца
(assistant-013).
