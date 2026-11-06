# Навыки: найденная реализация (Skills v3)

Дата: 2026-11-04. Проверено по коду store.py / main.py / scheduler.py / web.

## 1. Модель «навык — это шаблон задачи»

Каталог `state/skills/<slug>/`:
- `skill.md` — шаблон: frontmatter + тело «что нужно сделать» (текст задачи);
- `experience.md` — накопленный опыт (дописывается при каждом успешном прогоне);
- `scripts/` — рабочий каталог (скрипты, описания, накопленные значения);
- `runs.jsonl` — журнал запусков;
- `versions/<timestamp>-skill.md` — снапшоты перед каждой правкой
  (`store._version_skill`, store.py:875-881).

## 2. Frontmatter skill.md (все поля)

name, title, enabled, run_mode (manual|schedule), schedule_text, schedule,
schedule_next, inputs, success_criteria, max_concurrent (1-20),
misfire_policy (skip|queue), created, importance, priority, tags,
context_links, runner, needs, duration_min, until, update_interval_min,
email_result, solve_script, skill_version (служебное).

## 3. Inputs и валидация

- Определения: до 20 полей `name + type (string|number|integer|boolean) +
  required + default` (`_skill_input_definitions`, store.py:943-962).
- Валидация значений при запуске: `_validated_skill_inputs` (store.py:963-991)
  — обязательность, тип, каст; для scheduled-навыков required-поля обязаны
  иметь default (store.py:1281-1290).
- Preview без запуска: `POST /api/skills/<имя>/preview` (store.py:1000-1018).

## 4. Запуск

- Вручную: `POST /api/skills/<имя>/run` → `run_skill` (store.py:1021-1125):
  1) `enabled` и лимит `max_concurrent` (скан активных экземпляров);
  2) misfire: skip → отказ, queue → отложенный запуск;
  3) создаётся НОВАЯ задача-экземпляр: `kind=normal, source=skill,
     skill=<имя>, skill_inputs`, текст = шаблон + inputs;
  4) решение штатными агентами очереди (или fastpath).
- По расписанию: `scheduler.tick` (15 с) → `due_skills` (кэш 30 с) → run_skill;
  `bump_skill_schedule` планирует следующий запуск; supersede устаревших
  суточных дубликатов (scheduler.py:127-181).
- Fastpath: навык с `solve_script` решается детерминированным bash-скриптом
  без LLM (scheduler._autosolve, scheduler.py:29-105) — executor=fastpath.

## 5. Накопление опыта (знания навыка)

- `release(done)` экземпляра → `store.append_experience(skill, task_id, result)`
  (store.py:929-940) — строка `- <ts> (<task_id>): <result>` в experience.md.
  Тот же путь в fastpath (queue_service.py:122-127) и для уточнений владельца
  (main.py:1396-1402).
- Дополнительно: `POST /api/skills/<имя>/experience` `{task_id?, text}`.
- Потребление: промпт headless-агента (LOOP_PROMPT.md п.3) обязывает решающего
  экземпляр прочитать весь каталог навыка и работать по опыту/скриптам.

## 6. Редактирование и управление

- `PATCH /api/skills/<имя>` → `update_skill` (store.py:1155-1335): title,
  текст, inputs, success_criteria, enabled, run_mode, schedule_text, runner,
  needs, лимиты, email_result... Перед правкой — снапшот версии.
- Rename: `POST /api/skills/<имя>/rename` → перенос каталога (store.py:1338-1392).
- Архив: enabled=false + фильтр в списке, восстановление из архива (T355).
- UI: SkillsPanel — список (прогоны, последний запуск, runner), карточка
  (шаблон + опыт read-only + форма всех параметров), preview, запуск,
  остановка экземпляров, архив. Создание — через Composer (режим «Навык»).

## 7. API навыков (main.py:1085-1217)

GET /api/skills (сводки), GET /api/skills/<имя> (шаблон+опыт+версии),
POST /api/skills (ensure), PATCH, /experience, /preview, /run, /rename.

## 8. Пробелы относительно целевой модели (гипотеза -> в TARGET_ARCHITECTURE)

- Версии: снапшоты пишутся, но нет API списка/сравнения/rollback; задача при
  запуске НЕ фиксирует версию навыка (связь по имени).
- Нет статусов DRAFT/PUBLISHED/DEPRECATED/ARCHIVED (есть только enabled).
- Нет workflow-описания внутри навыка (многоагентные процессы), типов этапов,
  критериев качества как проверяемых правил (success_criteria — свободный текст,
  проверяется агентом «на честном слове»).
- Знания навыка — только experience.md (свободный текст, без структуры записей,
  статусов подтверждения, версий); нет области «знания проекта/сервиса».
- Нет import/export/clone навыков; нет UI-истории прогонов с метриками.
