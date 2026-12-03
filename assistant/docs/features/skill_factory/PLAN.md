# PLAN — Фабрика навыков (P1-06, промпт 06/30, задача T1514)

Обновлён: 2026-11-30, этапы A–B.

## A. Разведка — факты о текущем коде

- **Навыки уже существуют** (server/store.py, раздел Skills): ensure_skill
  создаёт каркас state/skills/<имя>/ (skill.md с frontmatter + тело,
  experience.md, scripts/); update_skill принимает inputs,
  success_criteria, runner, needs, applies_to, limitations; версии —
  _version_skill/skill_versions/publish_skill_version; параллельного
  Skills Store создавать не нужно.
- **Существующие пути «задача → навык»**: POST /api/tasks/{id}/to-skill
  (одна задача → навык-шаблон, main.py:2763) и POST /api/skills/ai-draft
  (описание → черновик через модель-советника, main.py:2781, навык НЕ
  сохраняется — владелец подтверждает сохранением). Оба не ищут
  повторяемость — работают с одной задачей/описанием.
- **Улучшение существующих навыков** — server/improve.py (сигналы
  retries/rework/checker/slow/blocked_rate из фактов, предложения в
  improvements.jsonl, публикация ручная). Это зона существующих навыков;
  поиск новых кандидатов — наша фича, модуль отдельный.
- **Evals** — server/evals.py: эталоны state/skills/<имя>/evals.jsonl,
  метрики из runs.jsonl + карточек задач; POST /api/skills/{name}/evals/run
  существует — переиспользуем.
- **Задачи** — store.list_tasks(status=...) возвращает meta-словари
  (id, status, tags, text, result, skill, created, runner, needs);
  экземпляры навыков несут skill=<имя> — их исключаем из кандидатов.
- **UI** — web/src/components/SkillsPanel.tsx (~2000 строк): список навыков,
  вкладки карточки, AI-черновик в тулбаре; web/src/api.ts — хелпер
  api<T>(), типы рядом с SkillDoc.
- **Конвенция фич пакета 30 промтов** (образец — T1513, preferences):
  новый модуль server/<имя>.py + хранилище state/meta/*.json
  (schema_version=1, атомарная запись tmp+replace, RLock, idempotency) +
  эндпоинты в main.py + флаг ASSISTANT_<ИМЯ> в config.py + изолированные
  тесты с TestClient.

## B. Мини-план

**MVP (вертикальный сценарий):** «три похожие выполненные задачи за месяц →
одно предложение навыка с параметрами → владелец видит карточку
(почему/источники/параметры/риски/тесты) → «Создать черновик» открывает
редактор навыка, предзаполненный черновиком → публикация остаётся ручной».

### Микро-штурм (выбранный вариант)

1. **Детерминированная кластеризация** (выбрано): нормализация текста →
   ключевые слова → Jaccard-похожесть + совпадение тегов; done-задачи
   без skill. Дёшево, тестопригодно, соответствует стилю проекта
   (improve.py/evals.py: решения из фактов, никаких LLM-оценок).
2. LLM-кластеризация всех задач через советника — отклонено: дорого,
   недетерминированно, тесты флейкуют.
3. Встроить в improve.py — отклонено: там зона улучшения существующих
   навыков, смешивать ответственности.

### Файлы

- server/config.py — SKILL_FACTORY_DB (state/meta/skill_opportunities.json),
  SKILL_FACTORY_ENABLED (ASSISTANT_SKILL_FACTORY, 1 по умолчанию),
  SKILL_FACTORY_MIN_CLUSTER (ASSISTANT_SKILL_FACTORY_MIN, 3).
- server/skill_factory.py — новый модуль: кластеризация, критерий
  повторяемости, извлечение параметров, SkillOpportunity + GeneratedSkillDraft
  (schema_version=1), idempotency, хранилище (tmp+replace, RLock), фильтр
  секретов, детект дубликатов существующих навыков (similarity имён/текстов).
- server/main.py — GET /api/skills/opportunities,
  POST /api/skills/opportunities/{id}/draft,
  POST /api/skills/opportunities/{id}/dismiss (регистрируются ДО
  /api/skills/{name}, чтобы не перехватывались).
- web/src/api.ts — типы SkillOpportunity/GeneratedSkillDraft + 3 функции.
- web/src/components/SkillsPanel.tsx — раздел «Предложения навыков»
  (кнопка в тулбаре рядом с AI-черновиком): список карточек с блоками
  «Почему предлагается», «Источники», «Параметры», «Риски», «Тесты»,
  кнопка «Создать черновик» → существующий редактор навыка предзаполняется
  (публикация — ручная, как у AI-черновика).
- tests/test_skill_factory.py — обязательные сценарии раздела 7.
- docs/features/skill_factory/ — PLAN.md, STATUS.md, TEST_REPORT.md.

### Схема данных

- SkillOpportunity: cluster_id (стабильный hash по task_ids), task_ids,
  common_keywords, common_tags, evidence (примеры текстов, статусы),
  score, verified_quality (есть ли подтверждение качества: непустой
  result / нет blocked; без него — гипотеза), similar_existing_skills,
  suggested_name, suggested_title, common_steps, inputs,
  status (proposed|drafted|dismissed), created_at, updated_at, actor.
- GeneratedSkillDraft: schema_version, template (текст skill.md),
  inputs, success_criteria, source_tasks, security_scope
  (tools/runner из исходных задач), idempotency_key.

### Маршруты/события

- GET /api/skills/opportunities — пересчёт (детерминированный) + merge
  с сохранёнными решениями владельца (dismissed не теряются).
- POST .../{id}/draft — создаёт GeneratedSkillDraft (idempotency по
  cluster_id; повтор возвращает существующий draft), навык НЕ создаётся.
- POST .../{id}/dismiss — скрыть предложение.
- Публикация/запуск — только существующими ручными путями (create_skill,
  evals/run). Автопубликации нет: при verified_quality=false или пустых
  success_criteria карточка помечается «требует уточнения».

### Тесты (обязательные из задания)

1. один повтор без подтверждения качества → предложения нет;
2. три похожие done-задачи → один черновик без вшитых дат (плейсхолдеры);
3. существующий навык с той же функцией → kind=improvement, не дубль;
4. секретоподобный параметр не попадает в шаблон/inputs;
5. схема черновика валидна (структурная проверка как preview) + idempotency;
6. сквозной API-сценарий (TestClient, изолированный state).

### Feature flag и откат

- Флаг ASSISTANT_SKILL_FACTORY (1 по умолчанию); при 0 эндпоинты отвечают
  400 с «фабрика навыков выключена» (как learning).
- Откат: удалить модуль/эндпоинты; хранилище — отдельный файл
  state/meta/skill_opportunities.json, чужие данные не затрагиваются.
