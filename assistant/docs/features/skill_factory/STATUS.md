# STATUS — Фабрика навыков (P1-06, T1514)

Обновлён: 2026-11-30, этап G (проверки).

## Чек-лист этапов

- [x] A. Разведка: skills-подсистема store.py (ensure_skill/update_skill/
      версии), пути to-skill и ai-draft (main.py), improve.py (улучшение
      существующих навыков), evals.py (эталоны и метрики), list_tasks,
      SkillsPanel.tsx + api.ts. Факты — PLAN.md.
- [x] B. Мини-план: PLAN.md (MVP, детерминированная кластеризация,
      файлы, схема, тесты, флаг, откат).
- [x] C. Контракты и unit-тесты: server/skill_factory.py
      (schema_version=1, кластеризация Jaccard+теги, критерий повторяемости,
      плейсхолдеры параметров, фильтр секретов, детект дубликатов,
      idempotency, tmp+replace, RLock) + tests/test_skill_factory.py.
- [x] D. Backend: GET /api/skills/opportunities,
      POST /api/skills/opportunities/{id}/draft,
      POST /api/skills/opportunities/{id}/dismiss (main.py, до
      /api/skills/{name}); флаг ASSISTANT_SKILL_FACTORY,
      порог ASSISTANT_SKILL_FACTORY_MIN (config.py); audit-записи.
- [x] E. Интеграция: черновик НЕ публикует навык — владелец подтверждает
      сохранением в существующем редакторе (create_skill); запуск/evals —
      существующие endpoints; пересчёт на реальной истории state/
      (11 предложений, мега-кластеры отсечены, временные даты →
      плейсхолдеры).
- [x] F. Интерфейс: кнопка «💡 Предложения» в SkillsPanel, оверлей с
      карточками («Почему предлагается», «Источники», «Параметры»,
      «Риски», «Тесты», «Создать черновик», «Скрыть»); loading/empty/error
      состояния; tsc --noEmit и npm run build — без ошибок.
- [x] G. Проверки: TEST_REPORT.md.

## Изменённые файлы

- server/skill_factory.py (новый), server/config.py, server/main.py
- web/src/api.ts, web/src/components/SkillsPanel.tsx
- tests/test_skill_factory.py (новый)
- docs/features/skill_factory/PLAN.md, STATUS.md, TEST_REPORT.md (новые)

## Версии контрактов

- Хранилище state/meta/skill_opportunities.json: schema_version=1
- API: GET /api/skills/opportunities;
  POST /api/skills/opportunities/{cluster_id}/draft (idempotency по
  cluster_id); POST /api/skills/opportunities/{cluster_id}/dismiss
- SkillOpportunity: cluster_id, task_ids, size, common_keywords/tags,
  evidence, score, verified_quality, kind (new|improvement),
  similar_existing_skills, suggested_name/title, template, inputs,
  success_criteria, needs_review, status
- GeneratedSkillDraft: schema_version, draft_id, template, inputs,
  success_criteria, source_tasks, security_scope, idempotency_key
- Флаги: ASSISTANT_SKILL_FACTORY (1), ASSISTANT_SKILL_FACTORY_MIN (3)

## Блокеры

Нет. Живой сервер не рестартовал (ограничение задачи): новые эндпоинты и
раздел UI появятся после штатного рестарта владельцем
(! bash scripts/fix-net.sh).

## Один следующий шаг

После рестарта: открыть «Скилы» → «💡 Предложения», проверить карточки на
реальной истории и разобрать первое предложение (создать черновик или
скрыть).
