import type { Task } from "./types";

export interface TaskLink {
  id: string;
  kind: "review" | "subtask";
}

export interface TaskGroup {
  id: string;
  root?: Task;
  tasks: Task[];
  related: boolean;
}

/** Явная связь важнее обратного списка детей у родителя. */
export function taskLinks(tasks: Task[]): Map<string, TaskLink> {
  const links = new Map<string, TaskLink>();
  for (const t of tasks) {
    const id = t.review_of || t.parent;
    if (id && id !== t.id)
      links.set(t.id, { id, kind: t.review_of ? "review" : "subtask" });
  }
  for (const t of tasks) {
    for (const id of t.children ?? []) {
      if (id !== t.id && !links.has(id)) links.set(id, { id: t.id, kind: "subtask" });
    }
  }
  return links;
}

/** Ранг приоритета: важные — раньше; нет поля или неизвестное — как normal. */
const IMPORTANCE_RANK: Record<string, number> = {
  critical: 0,
  high: 0,
  normal: 1,
  low: 2,
};

/** Порядок внутри группы: сначала Основная (корень), остальные по приоритету
 *  (поручение владельца). При равном приоритете — прежний порядок (стабильно). */
export function byGroupOrder(rootId: string) {
  return (a: Task, b: Task): number => {
    if (a.id === rootId) return -1;
    if (b.id === rootId) return 1;
    const pa = IMPORTANCE_RANK[(a.importance ?? "normal").toLowerCase()] ?? 1;
    const pb = IMPORTANCE_RANK[(b.importance ?? "normal").toLowerCase()] ?? 1;
    return pa - pb;
  };
}

/** Группы строятся до фильтрации; цикл связей получает стабильный корень. */
export function taskGroups(tasks: Task[]): { groups: TaskGroup[]; byTask: Map<string, TaskGroup> } {
  const links = taskLinks(tasks);
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const roots = new Map<string, string>();
  const rootOf = (id: string): string => {
    const path: string[] = [];
    const seen = new Map<string, number>();
    let cur = id;
    while (!roots.has(cur) && !seen.has(cur) && links.has(cur)) {
      seen.set(cur, path.length);
      path.push(cur);
      cur = links.get(cur)!.id;
    }
    const cycle = seen.get(cur);
    const root = roots.get(cur) ?? (cycle === undefined ? cur : path.slice(cycle).sort()[0]);
    roots.set(cur, root);
    for (const item of path) roots.set(item, root);
    return root;
  };
  const grouped = new Map<string, TaskGroup>();
  const byTask = new Map<string, TaskGroup>();
  for (const t of tasks) {
    const id = rootOf(t.id);
    let group = grouped.get(id);
    if (!group) {
      group = { id, root: byId.get(id), tasks: [], related: false };
      grouped.set(id, group);
    }
    group.tasks.push(t);
    byTask.set(t.id, group);
  }
  for (const group of grouped.values()) {
    group.related = group.tasks.length > 1 || group.tasks.some((t) => links.has(t.id) || (t.children?.length ?? 0) > 0);
    group.tasks.sort(byGroupOrder(group.id));
  }
  return { groups: [...grouped.values()], byTask };
}
