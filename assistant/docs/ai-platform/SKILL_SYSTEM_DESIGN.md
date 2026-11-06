# Дизайн системы Skills v4 (проект)

Дата: 2026-11-04. Эволюция Skills v3 (store.py), без дублирования.

## 1. Версионирование

- Снапшоты versions/ уже пишутся — расширяем: v<N>-skill.md с монотонным N
  + versions/index.json (v, ts, comment, author, sha256).
- API: GET /api/skills/<имя>/versions, GET .../versions/<v>,
  POST .../versions/<v>/publish, POST .../rollback/<v> (копия в черновик;
  опубликованная версия не перезаписывается).
- Черновик = текущий skill.md; опубликованная версия неизменяема.
- Задача при запуске (run_skill) записывает skill_version: v<N> в
  frontmatter экземпляра; отсутствие = latest (совместимость).
- Миграция старых: навык без index.json → v1 публикуется лениво при первом
  запуске после апгрейда (адаптер «одноэтапный навык»).

## 2. Статусы навыка

draft (editable) / published / deprecated / archived. Текущее
enabled=false сохраняем как «archived» (обратная совместимость списка).

## 3. Расширенный шаблон (мастер-промпт §6)

- Идентификация: name, title, description (новое), category (новое), tags,
  owner, created/updated, status.
- Instructions: тело шаблона (есть) + success_criteria → структурированные
  проверки (Quality Engine).
- Parameters: inputs уже есть (typed, required, default) — добавить enum/
  описание для UI.
- Исполнение: workflow (граф этапов) + runner/needs (есть) + timeout/limits.
- Знания: experience.md (есть) + ссылки на KnowledgeEntry scope=skill:<имя>.
- Качество: success_criteria → список проверок с типами.
- Безопасность: tool allowlist, requires_approval (новое).

## 4. Операции

create / edit / validate / publish / clone / archive / restore / export /
import / history / compare / rollback. Clone и export/import — zip каталога
(фаза 2); history/rollback — фаза 1.

## 5. Создание AI-агентом (мастер-промпт §8.2)

Пользователь описывает → ассистент формирует проект (status=draft) →
валидация (workflow.validate) → владелец просматривает в SkillsPanel →
publish. AI не публикует сам и не повышает права.

## 6. «Навык из задачи» (мастер-промпт §8.3)

POST /api/skills/from-task {task_id}: извлечь тип, инструкции, этапы (если
parent), success_criteria, подтверждённые находки; вычистить секреты
(regex + ручной просмотр) и временные параметры; создать черновик
переиспользуемого шаблона, а не копию задачи.
