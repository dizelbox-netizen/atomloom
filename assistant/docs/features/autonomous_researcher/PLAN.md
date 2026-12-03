# План: Автоматический исследователь (фича 22/30, T1504)

## Зачем

Дать агенту безопасный цикл постановки гипотез, поиска подтверждений,
запуска ограниченных проверок и формирования доказательного отчёта.
Рабочий сценарий: «почему выросло время ответа сервиса» — агент строит
3 проверяемые гипотезы, запрашивает логи/метрики, отбрасывает
неподтверждённые и предлагает следующий эксперимент.

## Разведка (Шаг A, факты по коду)

- `server/evidence_map.py` (T1494): claims со статусами
  unverified/supported/contradicted/stale; evidence привязан к Artifact
  Registry (`store.read_artifact`, sha256, access); «ссылка есть, но
  ничего не доказывает» уже решено на уровне verify.
- `server/uncertainty.py` (T1495): сигналы неопределённости, policy
  disclose/verify/block, идемпотентность по `source_key`.
- `server/results.py`: Result Registry — findings с evidence_refs;
  research-отчёт должен попадать туда, а не в параллельное хранилище.
- `server/llm.py`: `chat_with_fallback(model, messages, role=...)` —
  вызов LLM с circuit breaker и fallback по ролям; тестовые провайдеры
  в бою запрещены (T1500).
- Хранилище подсистем — JSON в `state/<dir>/<task_id>.json` через
  `store.atomic_write_text` + threading.RLock (образец: `evidence_map`).
- Каталоги state регистрируются в `server/config.py` (`STATE_DIRS`).
- Эндпоинты — декораторы `@app.get/post("/api/...")` в `server/main.py`
  с локальным импортом модуля.
- Тесты: pytest + `fastapi.testclient.TestClient(main.app)`, изолированный
  state через monkeypatch `config.*` на tmp_path (образец:
  `tests/test_evidence_map.py::_prep`).

## MVP

- Новая подсистема `server/research.py`: `ResearchRun` и `Hypothesis`,
  хранилище `state/research/<run_id>.json`.
- Цикл исследования шаг за шагом, без удержания HTTP-запроса:
  1. `POST /api/research/runs` создаёт run по ResearchBrief
     (question, scope, prohibited_sources, hypothesis_limit,
     experiment_budget, deadline, expected_evidence).
  2. `POST /api/research/runs/{id}/continue` выполняет ОДИН шаг цикла
     (генерация гипотез -> сбор evidence -> reconciliation ->
     эксперименты), инкрементально расходуя бюджет.
  3. `POST /api/research/runs/{id}/stop` останавливает run с честным
     частичным итогом.
- Генерация гипотез — через `llm.chat_with_fallback` (role=exec);
  JSON-контракт ответа валидируется, невалидный ответ LLM гипотез не
  создаёт (негативный тест). LLM недоступна -> run наполняется
  вручную через API.
- Сбор evidence — только через существующие разрешённые каналы:
  артефакты задачи (Artifact Registry). Research не вызывает
  shell/внешнюю сеть сам: фактический сбор (логи/метрики через bridge)
  выполняет агент-исполнитель и прикладывает артефакты. Недоверенный
  текст источника — данные: попадает только в observation, не в
  инструкции.
- Evidence reconciliation после каждого этапа: наблюдения с
  источниками, противоречия, пробелы. Статусы гипотез меняет только
  reconcile: supported требует целого (intact) supporting наблюдения;
  противоречие -> rejected (contradicted-наблюдение); недоступные
  источники -> stale-наблюдение; численно выдуманная уверенность
  запрещена (поля probability нет).
- Остановка по критериям: вопрос раскрыт (нет гипотез untested/inconclusive
  с открытыми вопросами), бюджет исчерпан, нет разрешённых источников,
  повтор одних и тех же выводов, требуется решение человека. Причина —
  в `run.stop_reason`.
- Финальный отчёт: факты, гипотезы с доказательствами, опровергнутое,
  неопределённость, рекомендуемая проверка; сохраняется в Result
  Registry (`results.save_result`), не выдавая hypothesis за root cause.
- UI: `ResearchPanel.tsx` — лента «Гипотезы -> проверки -> выводы»,
  ссылки на источники, видимый бюджет и причина остановки; состояния
  loading/empty/error; подключение в `TaskDetailPanel.tsx`.

## Затрагиваемые файлы

| Файл | Изменение |
|---|---|
| `server/research.py` | новый модуль (модель, цикл, reconcile, отчёт) |
| `server/config.py` | каталог `RESEARCH` + STATE_DIRS |
| `server/main.py` | 7 эндпоинтов research |
| `web/src/api.ts` | типы + клиентские функции |
| `web/src/components/ResearchPanel.tsx` | новый компонент |
| `web/src/components/TaskDetailPanel.tsx` | подключение секции |
| `tests/test_research.py` | тесты фичи |
| `docs/features/autonomous_researcher/*` | план/статус/отчёт тестов |

## Схема данных

`ResearchRun{run_id, schema_version, task_id, question, scope,
prohibited_sources[], hypothesis_limit, experiment_budget, deadline,
expected_evidence, status: active|completed|stopped, stop_reason,
hypotheses[], observations[], report, budget{steps_used,
experiments_used}, actor, created_at, updated_at}`;
`Hypothesis{hypothesis_id, claim, prediction, evidence_needed,
status: untested|supported|rejected|inconclusive, observation_ids[],
created_at, updated_at}`;
`Observation{observation_id, source_type, artifact_id, text,
relation: supports|contradicts|neutral, created_at, created_by}`.

Идемпотентность: повторный `continue` после завершённого шага не
дублирует шаг; повторный эксперимент по той же гипотезе без нового
наблюдения отклоняется. Стабильные ID R###/H###/O###.
`schema_version: 1.0`. Связь с Task обязательна (`task_id`), access
артефактов проверяется по Artifact Registry.

## Тесты (обязательные сценарии промпта, раздел 7)

1. Источник не поддерживает вывод — hypothesis не accepted
   (детерминированное наблюдение без суждения не даёт supported).
2. Бюджет исчерпан -> частичный честный итог (stop_reason=budget,
   гипотезы остаются untested/inconclusive, не «проблемы нет»).
3. Два независимых исследования сохраняют отдельные артефакты
   (разные run_id и файлы, отсутствие пересечений).
4. Недоверенная страница не инициирует команды (текст источника с
   приказами попадает только в observation; исполнения нет).
5. Повторное исследование не запускает тот же эксперимент без нового
   основания (дубликат наблюдения отклоняется).
Плюс: негативные API-коды (404/400), идемпотентность continue/stop,
валидация JSON LLM, отчёт в Result Registry, восстановление цикла
после перезапуска (состояние в файле).

## Feature flag и откат

Фича добавочная: без записей в `state/research/` и вызовов
`/api/research/*` поведение системы не меняется; существующие
эндпоинты не модифицируются. Откат — удалить эндпоинты, компонент и
модуль; данных-миграций нет. Коммит/пуш/ветка — только по явному
апруву владельца (assistant-013).

## Ограничения MVP (честно)

- Автономный сбор логов/метрик из внешних систем research не выполняет
  сам: без грантов и Policy внешние мутации/публикации запрещены
  (assistant-013); MVP потребляет артефакты, приложенные агентом или
  владельцем, и помечает недостающие источники пробелами (gap), а не
  имитирует данные.
- LLM-генерация гипотез требует настроенной роли exec; при её
  отсутствии run создаётся и наполняется вручную через API.
