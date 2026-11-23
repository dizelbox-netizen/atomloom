import type { Task } from "./types";

/**
 * Сортировка задач в списке: сверху — с самым ПОСЛЕДНИМ изменением
 * (обратный хронологический порядок по `updated`; просьба владельца).
 * Если `updated` нет — берём `created`; при равенстве времени выше задача
 * с бо́льшим id; без дат — в самый низ.
 */
export function byNewest(a: Task, b: Task): number {
  const ka = a.updated || a.created || "";
  const kb = b.updated || b.created || "";
  if (ka === kb) return (b.id || "").localeCompare(a.id || "");
  return kb.localeCompare(ka);
}
