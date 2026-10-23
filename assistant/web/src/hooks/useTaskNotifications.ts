import { useEffect, useRef } from "react";
import type { Task } from "../types";

function notify(task: Task) {
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
  const title = task.status === "done" ? "✅ Задача готова" : "⚠️ Задача заблокирована";
  const body = (task.text || task.id).slice(0, 180);
  const n = new Notification(title, { body, tag: task.id });
  n.onclick = () => window.focus();
}

/** Уведомляет, когда задача меняет статус на done/blocked. */
export function useTaskNotifications(tasks: Task[]) {
  const seen = useRef(new Map<string, string>());
  useEffect(() => {
    if (typeof Notification !== "undefined" && Notification.permission === "default") {
      Notification.requestPermission().catch(() => {});
    }
    for (const task of tasks) {
      const prev = seen.current.get(task.id);
      seen.current.set(task.id, task.status);
      if (prev && prev !== task.status && (task.status === "done" || task.status === "blocked")) {
        notify(task);
      }
    }
  }, [tasks]);
}
