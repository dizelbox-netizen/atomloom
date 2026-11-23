import { useMemo } from "react";
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";
import { taskGroups, taskLinks } from "../taskGroups";
import { statusDotCls } from "../ui/status";
import { shortTaskNo } from "./TaskCard";

/** Узел флоу зависимостей (T846): реальная задача группы или отсутствующая
 *  в списке (ghost — ссылка «↗», карточки нет). Дети — задачи, чья связь
 *  (review_of/parent) указывает на узел, плюс ghost-ссылки на недогруженные
 *  карточки: раскрытый блок читается как дерево этапов, а не плоский список. */
interface FlowNode {
  id: string;
  task?: Task;
  role: string;
  children: FlowNode[];
}

export default function TaskRelations({ task, tasks, onSelect }: {
  task: Task;
  tasks: Task[];
  onSelect: (id: string) => void;
}) {
  const { group, links } = useMemo(() => {
    const all = tasks.filter((t) => t.id !== task.id).concat(task);
    return { group: taskGroups(all).byTask.get(task.id), links: taskLinks(all) };
  }, [task, tasks]);
  if (!group?.related) return null;
  const currentLink = links.get(task.id);
  const byId = new Map(group.tasks.map((t) => [t.id, t]));

  // Отсутствующие в списке задачи: чья ссылка на них, чтобы повесить
  // ghost-узел под ссылающегося (иначе цепочка зависимостей обрывается).
  const missingOf = new Map<string, string[]>();
  const addMissing = (referrer: string, id: string) => {
    if (byId.has(id) || id === group.id) return;
    const list = missingOf.get(referrer);
    if (list) {
      if (!list.includes(id)) list.push(id);
    } else missingOf.set(referrer, [id]);
  };
  for (const member of group.tasks) {
    const link = links.get(member.id);
    if (link && link.id !== member.id) addMissing(member.id, link.id);
    for (const id of member.children ?? [])
      if (links.get(id)?.id === member.id) addMissing(member.id, id);
  }

  const roleOf = (id: string): string => {
    if (byId.has(id)) {
      const link = links.get(id);
      return link
        ? `${link.kind === "review" ? "Ревью" : "Подзадача"} ${shortTaskNo(link.id)}`
        : "Исходная задача";
    }
    // ghost: родитель/цель ревью текущей задачи — по типу связи, остальные — связь
    return currentLink?.id === id
      ? currentLink.kind === "review" ? "Проверяемая задача" : "Родительская задача"
      : "Связанная задача";
  };

  const buildNode = (id: string, stack: Set<string>): FlowNode => {
    const children: FlowNode[] = [];
    for (const member of group.tasks) {
      const link = links.get(member.id);
      if (member.id === id || (link ? link.id : group.id) !== id) continue;
      if (stack.has(member.id)) continue; // страховка от цикла связей
      stack.add(member.id);
      children.push(buildNode(member.id, stack));
      stack.delete(member.id);
    }
    for (const gid of missingOf.get(id) ?? [])
      children.push({ id: gid, role: roleOf(gid), children: [] });
    return { id, task: byId.get(id), role: roleOf(id), children };
  };
  const root = buildNode(group.id, new Set([group.id]));

  const flowRow = (node: FlowNode, depth: number) => (
    <div key={node.id}>
      {node.task ? (
        <button onClick={() => onSelect(node.id)}
          aria-current={node.id === task.id ? "page" : undefined}
          aria-label={`${shortTaskNo(node.id)} ${node.role} ${STATUS_LABEL[node.task.status]} ${node.id === task.id ? "Текущая задача" : node.task.text}`}
          title={`${node.id} · ${node.role} · ${STATUS_LABEL[node.task.status]} · ${node.task.text}`}
          className={`w-full flex items-center gap-1.5 rounded px-1.5 py-1 text-left hover:bg-panel-2 ${node.id === task.id ? "bg-panel-2 text-text" : "text-muted"}`}>
          {depth > 0 && <span aria-hidden className="shrink-0 text-edge">↳</span>}
          <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${statusDotCls(node.task.status)}`} />
          <span className="shrink-0 font-medium">{shortTaskNo(node.id)}</span>
          <span className="shrink-0 text-accent-2">{node.role}</span>
          <span className="truncate">{node.id === task.id ? "Текущая задача" : node.task.text}</span>
        </button>
      ) : (
        <button onClick={() => onSelect(node.id)}
          title={`${node.id} · ${node.role}`}
          className="block w-full rounded px-1.5 py-1 text-left text-accent-2 hover:bg-panel-2">
          {shortTaskNo(node.id)} · {node.role} ↗
        </button>
      )}
      {node.children.length > 0 && (
        <div className="ml-2.5 space-y-0.5 border-l border-edge/70 pl-2">
          {node.children.map((c) => flowRow(c, depth + 1))}
        </div>
      )}
    </div>
  );

  const ghosts = new Set([...missingOf.values()].flat());
  if (!byId.has(group.id)) ghosts.add(group.id);
  const total = group.tasks.length + ghosts.size;

  return (
    <details key={task.id} className="mt-2 rounded-lg border border-accent-2/25 bg-accent-2/5 text-[0.75rem]">
      <summary className="cursor-pointer px-2 py-1 font-medium text-accent-2">
        Группа {shortTaskNo(group.id)} · Связанные задачи ({total})
      </summary>
      <nav aria-label="Связанные задачи" className="max-h-48 overflow-auto border-t border-edge/50 p-1">
        {flowRow(root, 0)}
      </nav>
    </details>
  );
}
