# AI Council (совет экспертов) — план (промпт 05/30, T1503)

**Зачем.** Сложные решения не должны зависеть от одного исполнителя: несколько
РАЗНЫХ моделей готовят независимые варианты по общему брифу, reviewer
сравнивает их по заранее заданной рубрике, владелец видит разногласия и
основания. Согласие экспертов само по себе не считается проверкой.

## Требования-сценарии

- WHEN у задачи запускают совет THEN каждому эксперту (различная пара
  provider/model) уходит ОДИН И ТОТ ЖЕ бриф без чужих ответов.
- WHEN доступен только один исполнитель THEN прогон честно помечается
  experts_independent=false и решение понижается до inconclusive (нет
  ложной независимости).
- WHEN эксперт вернул невалидный ответ или упал по таймауту THEN ветка
  failed/timeout, а решение — partial/inconclusive, не decided.
- WHEN reviewer выбирает вариант THEN статус выбора — «предпочтение
  reviewer»; verified появляется ТОЛЬКО после фактических проверок
  (verified_by от владельца, POST /council/decision).
- WHEN бюджет/таймаут исчерпаны THEN оставшиеся эксперты не вызываются,
  причина видна в experts (skipped/timeout).

## Подход

- server/council.py — модель CouncilRun/CouncilPolicy/ExpertOpinion/
  CouncilDecision, хранилище state/councils/<task_id>.json
  (schema_version 1.0, RLock, atomic write — по образцу evidence_map).
- Независимость: кандидаты — различные пары provider/model из включённых
  ролей (сначала exec, потом adviser до max_experts); дубль пары схлопывается.
  Reviewer — adviser-роль, не участвующая в совете; иначе флаг
  reviewer_independent=false.
- Вызов модели — существующий llm.chat с таймаутом (поток-свидетель);
  ответ парсится в схему ExpertOpinion, невалидный — failed-ветка.
- API в server/main.py: GET/POST /api/tasks/{id}/council[/run|/decision].
- UI: web/src/components/CouncilPanel.tsx (таблица экспертов, детали
  мнений, рубрика reviewer, разногласия, решение; кнопки «Выбрать» и
  «Перезапустить совет») в TaskDetailPanel.
- Откат: фича аддитивна (новый модуль/роуты/компонент); отключение —
  не вызывать POST /council/run; удаление трёх точек подключения.

## Шаги (чеклист)

- [x] Разведка: plan/harness/workflow/llm/evidence_map/quality
- [x] server/council.py: модель + хранилище + независимость
- [x] Бриф, независимые вызовы, ExpertOpinion с валидацией
- [x] Reviewer по рубрике + DisagreementReport (unresolved)
- [x] Бюджет, таймаут, уникальные workspace
- [x] API: run / get / decision (валидация, идемпотентность, 400/404)
- [x] UI: CouncilPanel + api.ts + TaskDetailPanel
- [x] tests/test_council.py: 12 тестов (5 обязательных кейсов + негативные)
- [x] Доки PLAN/STATUS/TEST_REPORT
- [ ] Полный регресс: pytest, tsc, vitest, сборка фронта (под service.lock)
- [ ] Демо сквозного сценария
