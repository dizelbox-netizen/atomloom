# STATUS — интерактивные блоки результата (T1520)

## Чек-лист этапов

- [x] A. Разведка: Markdown.tsx (фенсы clarify/threads/mermaid — точка
      интеграции), ClarifyCard (паттерн интерактивной карточки),
      server/results.py (Result Registry — не дублируем, блоки отдельная
      подсистема с серверной ревизией), store.append_note, note_task,
      tests/conftest.py (изоляция state)
- [x] B. Мини-план: PLAN.md — MVP table/diff/chart/approval, хранение
      state/result_blocks, фолбэк-политика
- [x] C. Контракты: ResultBlock/ActionBinding, validate_block (белый
      список, лимиты), негативные unit-тесты
- [x] D. Backend: publish/list/apply_action, 3 API-эндпоинта, хук
      register_from_note в note_task (ошибки не ломают заметку)
- [x] E. Сквозной сценарий (интеграционный, изолированный state):
      заметка с блоками → GET structured → approve → повтор → 409
      stale-ревизии → сохранение «после перезапуска»
- [x] F. Интерфейс: ResultBlocks.tsx — таблица (sort/filter/copy/
      пагинация), diff, chart, approval с 409-перечтением, error boundary,
      fallback; интеграция в Markdown.tsx
- [x] G. Проверки: pytest 12 (новые) + 153 (зона), vitest 15 (новые) +
      486 (весь фронт), tsc, eslint; сборка web/ под service.lock

## Изменённые файлы

server/result_blocks.py (новый), server/main.py, server/config.py,
web/src/components/ResultBlocks.tsx (новый),
web/src/components/ResultBlocks.test.tsx (новый),
web/src/components/Markdown.tsx, tests/test_result_blocks.py (новый),
docs/features/interactive_results/*.

## Ограничения и следующий шаг

- Рестарт сервера НЕ выполнялся (запрещён из задачи): новые эндпоинты
  заработают после `! bash scripts/fix-net.sh` — до этого фенс
  рендерится фронтендом, но GET/POST вернут 404 → фолбэк без кнопок.
- Живой E2E на работающем сервисе — после рестарта (следующий шаг).
- file-preview и MCP Apps — вне MVP, отдельно после проверки безопасности.
