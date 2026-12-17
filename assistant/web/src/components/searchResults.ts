import type { ContextHit, SearchResults } from "../api";
import type { Task } from "../types";

export const sources = [
  ["all", "Все"], ["task", "Задачи"], ["knowledge", "Знания"], ["skill", "Скилы"],
  ["context", "Дайджесты"], ["inbox", "Файлы"],
] as const;
export type Source = (typeof sources)[number][0];
export type Sort = "relevance" | "newest";
export const pageSize = 50;
export type Results = SearchResults & { limited?: boolean };

// Только уже загруженные превью. Их число не подменяет счётчики полного поиска.
export function quickTaskHits(tasks: Task[], query: string, order: Sort, limit = 4): ContextHit[] {
  const needle = query.trim().toLowerCase();
  if (needle.length < 2) return [];
  const direct = /^(?:\d{4}-\d\d-\d\d-)?t\d+$/.test(needle);
  const found = new Map<string, ContextHit>();
  const compare = (a: ContextHit, b: ContextHit) =>
    (order === "relevance" ? b.score - a.score : 0) || (b.updated ?? "").localeCompare(a.updated ?? "");
  for (const task of tasks) {
    const id = task.id.toLowerCase();
    const exact = id === needle || id.endsWith("-" + needle);
    if (direct && !exact) continue;
    const title = (task.title || task.text || task.id).split("\n", 1)[0].trim();
    const label = title.toLowerCase();
    const excerpt = label.includes(needle) || exact ? "" :
      [task.result, task.text].find(s => s?.toLowerCase().includes(needle));
    if (excerpt === undefined) continue;
    const hit = { kind: "task", path: "task:" + task.id, task_id: task.id, title,
      snippet: excerpt, matched: [], updated: task.updated,
      score: exact ? 4 : label === needle ? 3 : label.startsWith(needle) ? 2 : excerpt ? 0 : 1 };
    const prev = found.get(label);
    if (!prev || compare(hit, prev) < 0) found.set(label, hit);
  }
  return [...found.values()].sort(compare).slice(0, limit);
}

export function hitTitle(hit: ContextHit) {
  const prefix = hit.task_id && hit.task_id + " · ";
  return (prefix && hit.title.startsWith(prefix) ? hit.title.slice(prefix.length) : hit.title).trim() || hit.path;
}

export function terms(hit: ContextHit, query: string) {
  return [...new Set([...query.split(/[^\p{L}\p{N}_]+/u), ...(hit.matched ?? [])]
    .filter(token => token.length >= 2).map(token => token.toLowerCase()))].sort((a, b) => b.length - a.length);
}

export function excerpt(text: string, hit: ContextHit, tokens: string[]) {
  const input = text.replace(/^\d{4}-\d\d-\d\d-T\d+\s*[·—-]?\s*/, "").trim();
  if (!input || input === hitTitle(hit)) return "";
  const lower = input.toLowerCase();
  const positions = tokens.map(token => lower.indexOf(token)).filter(pos => pos >= 0);
  const start = positions.length ? Math.max(0, Math.min(...positions) - 46) : 0;
  const boundary = input.indexOf(" ", start);
  const left = start && boundary >= start && boundary < start + 38 ? boundary + 1 : start;
  return (left ? "…" : "") + input.slice(left);
}

// Пока старый процесс ещё обслуживает /api/context/search, он отдаёт массив.
// В этой версии сервера сортируем и фильтруем только полученную выборку.
export function legacyResults(items: ContextHit[], query: string, kind: Source, order: Sort): Results {
  const needle = query.toLowerCase();
  function rank(hit: ContextHit) {
    const label = hitTitle(hit).toLowerCase(), id = hit.task_id?.toLowerCase();
    if (id === needle || id?.endsWith("-" + needle) || label === needle) return 4;
    if (label.startsWith(needle)) return 3;
    if (label.includes(needle)) return 2;
    return 1;
  }
  const counts: Record<string, number> = {};
  for (const item of items) counts[item.kind] = (counts[item.kind] ?? 0) + 1;
  const visible = items.filter(item => kind === "all" || item.kind === kind);
  visible.sort((a, b) => {
    const byDate = (b.updated ?? "").localeCompare(a.updated ?? "");
    return order === "newest" ? byDate : rank(b) - rank(a) || b.score - a.score || byDate;
  });
  return { items: visible, counts, next_offset: null, limited: items.length >= pageSize };
}

export function groupHits(hits: ContextHit[], query: string) {
  const groups = new Map<string, ContextHit[]>();
  for (const hit of hits) {
    const key = hit.kind === "task" ? "task:" + hitTitle(hit).replace(/\s+/g, " ") : hit.path;
    const group = groups.get(key);
    if (group) group.push(hit);
    else groups.set(key, [hit]);
  }
  for (const group of groups.values()) {
    if (group.length < 2) continue;
    const direct = (hit: ContextHit) => hit.task_id?.split("-").at(-1)?.toLowerCase() === query.toLowerCase()
      || hit.task_id?.toLowerCase() === query.toLowerCase();
    group.sort((a, b) => Number(direct(b)) - Number(direct(a)) || (b.updated ?? "").localeCompare(a.updated ?? ""));
  }
  return [...groups.entries()];
}
