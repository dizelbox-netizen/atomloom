/**
 * Конфигурация дополнительных вкладок Task Detail (T967, уточнение
 * владельца 14.11 17:54): «Вкладка Реестр должен быть только у задач
 * со скилом Дежурство. Но можно будет добавить конфигурации к задачам
 * и скилам, чтобы какие-то блоки были выделены в отдельные вкладки».
 *
 * Вынос блока заметки в отдельную вкладку — декларативный: скил (или
 * конкретная задача) связывается с определением вкладки. Новая вкладка
 * = запись в EXTRA_TABS + ветка рендера в TaskDetailPanel по её id.
 * Runtime-конфигурация через frontmatter скилов/задач — follow-up
 * (требует exposed-поля в API задач).
 */
import type { Task } from '../types';

export interface ExtraTabDef {
  /** Идентификатор вкладки (ветка рендера в TaskDetailPanel). */
  id: string;
  /** Принадлежность текста заметки этой вкладке (блок ```threads, [registry:*]). */
  matches: (noteText: string) => boolean;
}

/** Блок реестра тредов: встроенный ```threads-снимок или пометка [registry:...]. */
const THREADS_BLOCK = /(?:^|\n)\s*```threads(?:\s|$)|\[registry:[^\]]+\]/;

const REGISTRY_TAB: ExtraTabDef = {
  id: 'registry',
  matches: (t) => THREADS_BLOCK.test(t),
};

/** Вкладки по имени скила задачи (frontmatter `skill:`). */
const SKILL_EXTRA_TABS: Record<string, ExtraTabDef[]> = {
  'дежурство-oms-duty': [REGISTRY_TAB],
};

/** Вкладки для конкретной задачи (приоритетнее скиловых). */
const TASK_EXTRA_TABS: Record<string, ExtraTabDef[]> = {};

/** Доп. вкладки задачи: сначала задачные, затем скиловые (без дублей). */
export function extraTabsForTask(task: Pick<Task, 'id' | 'skill'> | null | undefined): ExtraTabDef[] {
  if (!task) return [];
  const own = TASK_EXTRA_TABS[task.id] ?? [];
  const bySkill = task.skill ? SKILL_EXTRA_TABS[task.skill] ?? [] : [];
  const seen = new Set(own.map((t) => t.id));
  return [...own, ...bySkill.filter((t) => !seen.has(t.id))];
}

/** Есть ли у задачи доп. вкладка с таким id. */
export function hasExtraTab(
  task: Pick<Task, 'id' | 'skill'> | null | undefined,
  id: string,
): boolean {
  return extraTabsForTask(task).some((t) => t.id === id);
}

/** Текст заметки относится к одной из доп. вкладок задачи. */
export function isExtraTabText(
  task: Pick<Task, 'id' | 'skill'> | null | undefined,
  text: string,
): boolean {
  return extraTabsForTask(task).some((t) => t.matches(text));
}
