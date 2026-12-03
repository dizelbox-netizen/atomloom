# Интерактивные блоки результата в чате (T1520, промпт 15/30)

## MVP

Агент публикует в чат задачи заметку с фенсом ```result-blocks (JSON со
списком блоков). Сервер валидирует и регистрирует блоки как серверную
истину (`state/result_blocks/<task_id>.json`); фронтенд рендерит их
интерактивно. Владелец утверждает рекомендации кнопками — решения
сохраняются на сервере с ревизиями и историей.

## Типы блоков (белый список)

| Тип | Данные | Интерактив |
|---|---|---|
| table | head + rows (≤5000) | сортировка кликом, фильтр, копирование TSV, пагинация по 50 |
| diff | unified diff текст | read-only просмотр с окраской +/-, без исполнения |
| chart | labels + values + unit | SVG-бары |
| approval | items + actions | кнопки Утвердить/Отклонить → POST на сервер |

## Контракты

- `ResultBlock{block_id, type, version, rev, data, actions[], decisions[]}`
- `ActionBinding{action_id, label, target_item, decisions[]}`
- публикация: фенс в заметке или `POST /api/tasks/{id}/results/blocks`
- чтение: `GET /api/tasks/{id}/results/structured`
- действие: `POST /api/tasks/{id}/results/blocks/{block_id}/actions/{action_id}`
  `{decision, actor, expected_revision, comment}` → 409 при устаревшей
  ревизии, идемпотентно при повторе

## Безопасность

- белый список типов, лимиты размера (256 КБ/блок, 1 МБ/документ);
- данные — только строки/числа; рендер React-текстом, без
  dangerouslySetInnerHTML/eval;
- approval применяет только backend: проверка ревизии и допустимого
  решения, аудит актора; кнопка в UI не является правом;
- неизвестный тип/версия, ошибка сети или разбора → безопасный фолбэк.

## Затронутые файлы

- `server/result_blocks.py` (новый), `server/main.py` (3 эндпоинта + хук
  регистрации из заметок), `server/config.py` (RESULT_BLOCKS);
- `web/src/components/ResultBlocks.tsx` (новый), `Markdown.tsx` (фенс),
  `ResultBlocks.test.tsx`;
- `tests/test_result_blocks.py`, `docs/features/interactive_results/`.

## Откат

Изменения аддитивны: удалить вызов `register_from_note` в `note_task`
и эндпоинты, фенс без компонента рендерится как обычный код-блок.
