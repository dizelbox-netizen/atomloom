import type { Task } from "./types";

export function loadViewed(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem("assistant.viewed") || "{}") || {};
  } catch { return {}; }
}

export const viewKey = (task: Task) => task.updated || "1";
export const unreadResult = (task: Task, viewed: Record<string, string>) =>
  task.status === "done" && viewed[task.id] !== viewKey(task);
