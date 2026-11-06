import { useCallback, useEffect, useState } from "react";
import { getTask, listTasks } from "../api";
import type { Task, WsEvent } from "../types";
import { byNewest } from "../taskSort";

// upsert экспортирован для тестов (vitest, 23.10): merge-логика live-списка —
// самое хрупкое место UI (защита от устаревших событий, без пересортировки)
export function upsert(list: Task[], next: Task): Task[] {
  // защита от устаревших событий: не откатываем более свежее состояние
  // (иначе статус в списке может «откатиться» из-за позднего WS-события)
  const cur = list.find((t) => t.id === next.id);
  if (cur && (cur.updated ?? "") > (next.updated ?? "")) return list;
  // Существующую задачу меняем НА МЕСТЕ, не пересортировывая весь список:
  // при live-обновлениях (агент пишет шаг, обновляется updated) карточка
  // иначе «уезжает» по byNewest под курсором, и клик попадает в другую
  // задачу или не открывает эту (жалоба владельца).
  if (cur) return list.map((t) => (t.id === next.id ? next : t));
  // новая задача — по свежести (созданные недавно — сверху)
  return [...list, next].sort(byNewest);
}

export function useLiveTasks(): Task[] {
  const [tasks, setTasks] = useState<Task[]>([]);

  const refreshTask = useCallback((id: string) => {
    getTask(id)
      .then((t) => {
        if (t) setTasks((prev) => upsert(prev, t));
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    let closed = false;
    let attempts = 0;
    // Битые записи сервера (файл задачи без frontmatter — нет id/tags) не
    // должны попадать в UI: одна такая карточка роняла весь борд (T300).
    const sanitize = (list: Task[]): Task[] => list.filter((t) => t && t.id);
    listTasks()
      .then((t) => {
        if (closed || !t) return;
        setTasks(sanitize(t).sort(byNewest));
      })
      .catch(console.error);

    const connect = (): WebSocket => {
      const ws = new WebSocket(`ws://${location.host}/ws/tasks`);
      ws.onmessage = (ev) => {
        const e = JSON.parse(ev.data) as WsEvent;
        if (e.type === "task:created" || e.type === "task:updated") {
          setTasks((prev) => upsert(prev, e.task));
        } else if (e.type === "task:deleted") {
          setTasks((prev) => prev.filter((t) => t.id !== e.task_id));
        } else if (
          (e.type === "agent:done" || e.type === "task:status") &&
          e.task_id !== "harvest"
        ) {
          // сервер шлёт полную карточку в самом событии — без лишнего GET
          const t = e.task;
          if (t) setTasks((prev) => upsert(prev, t));
          else refreshTask(e.task_id);
        }
      };
      ws.onopen = () => {
        attempts = 0;
      };
      ws.onclose = () => {
        if (closed) return;
        setTimeout(connect, Math.min(1000 * 2 ** attempts++, 10_000));
      };
      return ws;
    };
    const ws = connect();

    // периодическая сверка с сервером: лечит пропущенные WS-события
    // (фон-вкладка, тихий разрыв сокета) — иначе список мог навсегда
    // показывать устаревший статус, отличный от статуса в открытой задаче
    const heal = () => {
      listTasks()
        .then((srv) => {
          if (closed || !srv) return;
          setTasks((prev) => {
            const list = sanitize(srv);
            // сохраняем позиции текущего списка, обновляя поля на месте —
            // иначе периодическая сверка тоже «двигает» карточки и ломает клик
            const byId = new Map(list.map((s) => [s.id, s]));
            const out = prev.map((p) => {
              const s = byId.get(p.id);
              return s && (s.updated ?? "") > (p.updated ?? "") ? s : p;
            });
            const have = new Set(out.map((t) => t.id));
            for (const s of list) {
              if (!have.has(s.id)) {
                out.push(s);
                have.add(s.id);
              }
            }
            return out;
          });
        })
        .catch(() => {});
    };
    const iv = setInterval(heal, 20_000);
    const onVis = () => {
      if (document.visibilityState === "visible") heal();
    };
    document.addEventListener("visibilitychange", onVis);

    return () => {
      closed = true;
      ws.close();
      clearInterval(iv);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [refreshTask]);

  return tasks;
}
