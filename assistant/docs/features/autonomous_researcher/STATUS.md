# STATUS: Автоматический исследователь (22/30, T1504)

Дата: 01.12.2026. Исполнитель: claude (run 66c342b4291c).

## Чек-лист этапов A–G

- [x] A. Разведка (без правок): `evidence_map.py` (claims, verify,
      Artifact Registry), `uncertainty.py` (соседняя фича 18/30),
      `results.py` (Result Registry, save_result, findings),
      `llm.py` (chat_with_fallback, роли, circuit breaker),
      `config.py` (STATE_DIRS, роли LLM), `main.py` (регистрация
      эндпоинтов), `web/src` (api.ts, UncertaintyList, TaskDetailPanel),
      `tests/test_evidence_map.py` (паттерн изоляции state). Факты —
      в `PLAN.md`. graphify CLI в окружении недоступен — разведка
      прямым чтением.
- [x] B. Мини-план — `PLAN.md` (MVP, файлы, схема данных, тесты,
      feature flag/откат, ограничения).
- [x] C. Контракты и тесты: `server/research.py` (SCHEMA_VERSION 1.0,
      стабильные ID R###/H###/O###, thread-lock, atomic_write_text,
      schema_version-валидация при чтении) + `tests/test_research.py`
      (20 тестов, включая негативные: пустой вопрос, лимиты вне
      диапазона, дубликат наблюдения, запрещённый источник,
      завершённый run, owner-only артефакт).
- [x] D. Backend: цикл continue (генерация гипотез -> LLM-оценка
      supporting-наблюдений с лимитом 3 вызова/шаг -> reconcile ->
      стоп-критерии), бюджеты, финализация в Result Registry;
      7 эндпоинтов в `main.py` (`/api/research/runs`, GET/POST,
      `/{id}`, `/{id}/hypotheses`, `/{id}/observations`,
      `/{id}/continue`, `/{id}/stop`); каталог `state/research/`
      в config.STATE_DIRS.
- [x] E. Сквозная интеграция: демо-сценарий «почему выросло время
      ответа» на изолированном state (`state/runtime/t1504-demo.py`,
      лог `state/runtime/2026-11-30-T1504-demo.log`): brief -> 3
      гипотезы (LLM) -> 3 наблюдения -> reconcile (2 supported,
      1 rejected) -> question_answered -> отчёт + Result Registry
      (category=research) + артефакт.
- [x] F. Интерфейс: `ResearchPanel.tsx` — лента «Гипотезы → проверки →
      выводы», статусы гипотез, ссылки-источники у наблюдений,
      видимый бюджет и причина остановки (словарь причин), кнопки
      «Шаг цикла»/«Остановить», loading/empty/error states,
      технические детали в `<details>`; подключён в
      `TaskDetailPanel.tsx` после карты доказательств.
- [x] G. Проверки: pytest фичи (20 passed), регрессия смежных
      (235 passed), `tsc --noEmit` чисто, vitest 537 passed (54
      файла; мок `../api` в TaskDetailPanel.test.tsx дополнен
      research-функциями — известная грабля T1495). Полный отчёт —
      `TEST_REPORT.md`.

## Изменённые файлы

| Файл | Изменение |
|---|---|
| `server/research.py` | новый модуль (668 строк) |
| `server/config.py` | RESEARCH-каталог + STATE_DIRS |
| `server/main.py` | 7 эндпоинтов research |
| `web/src/api.ts` | типы ResearchRun/Hypothesis + 5 функций |
| `web/src/components/ResearchPanel.tsx` | новый компонент |
| `web/src/components/TaskDetailPanel.tsx` | импорт + секция |
| `web/src/components/TaskDetailPanel.test.tsx` | мок api |
| `tests/test_research.py` | 20 тестов |
| `docs/features/autonomous_researcher/*` | план/статус/отчёт |

## Контракты (версии)

- `ResearchRun` schema_version 1.0: file `state/research/<run_id>.json`
  (новое хранилище, обратной совместимости не требует).
- API: POST/GET `/api/research/runs`, GET `/api/research/runs/{id}`,
  POST `/{id}/hypotheses`, `/{id}/observations`, `/{id}/continue`,
  `/{id}/stop` (ошибки: 400/403/404; коды ошибок — текст detail).
- Интеграция: артефакты через `store.add_artifact/read_artifact`
  (sha256, access), результат через `results.save_result`
  (category=research), статусы гипотез — только reconcile
  (аналог verify evidence_map).

## Блокеры

Нет. Коммит/пуш — по явному апруву владельца (assistant-013).

## Следующий конкретный шаг

Публикация итогового отчёта в чат задачи и release done; follow-up
(создаётся только по решению владельца): автоматический запуск
continue из циклов исполнителей (сейчас — пошагово через API).
