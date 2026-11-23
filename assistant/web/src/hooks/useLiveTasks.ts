import { useEffect, useState } from "react";
import { getTask, listTasks, tasksWebSocketUrl } from "../api";
import type { Task, WsEvent } from "../types";
import { byNewest } from "../taskSort";

// Свежесть события: сравниваем по ревизии задачи — она растёт при каждой
// правке, тогда как updated (секундное разрешение) не различает два события
// одной секунды и позднее WS-событие могло «откатывать» карточку
// (assistant-014, аудит 12.11). rev нет (старые источники) — updated.
export function isNewer(cur: Task, next: Task): boolean {
  if (typeof cur.rev === "number" && typeof next.rev === "number")
    return next.rev > cur.rev;
  return (next.updated ?? "") > (cur.updated ?? "");
}

// upsert экспортирован для тестов (vitest, 23.10): merge-логика live-списка —
// самое хрупкое место UI (защита от устаревших событий, без пересортировки)
export function upsert(list: Task[], next: Task): Task[] {
  // защита от устаревших событий: не откатываем более свежее состояние
  // (иначе статус в списке может «откатиться» из-за позднего WS-события)
  const cur = list.find((t) => t.id === next.id);
  if (cur && !isNewer(cur, next)) return list;
  // Смена статуса (взята в работу, готова, в архиве) — значимое событие:
  // карточка переезжает по свежести (T661, просьба владельца — порядок
  // меняется без перезагрузки страницы). Обновление БЕЗ смены статуса
  // (шаги агента в лог, heartbeat — bump updated) остаётся НА МЕСТЕ:
  // иначе карточка «уезжает» по byNewest под курсором при каждом шаге
  // агента и клик попадает в другую задачу (прежняя жалоба владельца).
  if (cur) {
    if (cur.status === next.status)
      return list.map((t) => (t.id === next.id ? next : t));
    return list.map((t) => (t.id === next.id ? next : t)).sort(byNewest);
  }
  // новая задача — по свежести (созданные недавно — сверху)
  return [...list, next].sort(byNewest);
}

// События, пришедшие во время загрузки, важнее снимка списка.
export function mergeHeal(prev: Task[], srvList: Task[], changed = new Set<string>()): Task[] {
  const byId = new Map(srvList.map((s) => [s.id, s]));
  let orderChanged = false;
  const out: Task[] = [];
  for (const p of prev) {
    if (changed.has(p.id)) {
      out.push(p);
      continue;
    }
    const s = byId.get(p.id);
    if (!s) {
      orderChanged = true;
      continue;
    }
    if (isNewer(p, s)) {
      if (s.status !== p.status) orderChanged = true;
      out.push(s);
    } else {
      out.push(p);
    }
  }
  const have = new Set(out.map((t) => t.id));
  for (const s of srvList) {
    if (!have.has(s.id) && !changed.has(s.id)) {
      out.push(s);
      have.add(s.id);
      orderChanged = true;
    }
  }
  return orderChanged ? out.sort(byNewest) : out;
}

export function useLiveTasks(): Task[] {
  const [tasks, setTasks] = useState<Task[]>([]);

  useEffect(() => {
    let closed = false;
    let attempts = 0;
    let ws: WebSocket | null = null;
    let loading = false;
    const changed = new Set<string>();
    const taskRequests = new Map<string, symbol>();
    // Битые записи сервера (файл задачи без frontmatter — нет id/tags) не
    // должны попадать в UI: одна такая карточка роняла весь борд (T300).
    const sanitize = (list: Task[]): Task[] => list.filter((t) => t && t.id);
    const markChanged = (id: string) => {
      if (loading) changed.add(id);
      taskRequests.delete(id);
    };
    const refreshTask = (id: string) => {
      const request = Symbol();
      taskRequests.set(id, request);
      getTask(id).then((t) => {
        if (closed || taskRequests.get(id) !== request) return;
        if (t?.id) {
          markChanged(id);
          setTasks((prev) => upsert(prev, t));
        }
      }).catch(() => {}).finally(() => {
        if (taskRequests.get(id) === request) taskRequests.delete(id);
      });
    };
    const heal = () => {
      if (closed || loading) return;
      loading = true;
      changed.clear();
      listTasks().then((srv) => {
        if (closed || !Array.isArray(srv)) return;
        const protectedIds = new Set(changed);
        setTasks((prev) => mergeHeal(prev, sanitize(srv), protectedIds));
      }).catch(() => {}).finally(() => { loading = false; });
    };
    heal();

    // таймер переподключения держим: при размонтировании гасим, иначе
    // отложенный connect() создавал новый сокет после unmount
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    const scheduleReconnect = () => {
      if (closed) return;
      reconnectTimer = setTimeout(connect, Math.min(1000 * 2 ** attempts++, 10_000));
    };
    const connect = () => {
      if (closed) return;
      reconnectTimer = null;
      let socket: WebSocket;
      try {
        socket = new WebSocket(tasksWebSocketUrl());
      } catch {
        scheduleReconnect();
        return;
      }
      ws = socket;
      socket.onmessage = (ev) => {
        if (closed) return;
        let e: WsEvent;
        try { e = JSON.parse(ev.data) as WsEvent; } catch { return; }
        if (!e || typeof e !== "object") return;
        if (e.type === "task:created" || e.type === "task:updated") {
          if (!e.task?.id) return;
          markChanged(e.task.id);
          setTasks((prev) => upsert(prev, e.task));
        } else if (e.type === "task:deleted") {
          markChanged(e.task_id);
          setTasks((prev) => prev.filter((t) => t.id !== e.task_id));
        } else if (
          (e.type === "agent:done" || e.type === "task:status") &&
          e.task_id !== "harvest"
        ) {
          // сервер шлёт полную карточку в самом событии — без лишнего GET
          const t = e.task;
          if (t?.id) {
            markChanged(t.id);
            setTasks((prev) => upsert(prev, t));
          }
          else refreshTask(e.task_id);
        }
      };
      socket.onopen = () => {
        if (closed) return;
        attempts = 0;
        heal();
      };
      socket.onclose = () => {
        if (closed || ws !== socket) return;
        ws = null;
        scheduleReconnect();
      };
    };
    connect();

    // периодическая сверка с сервером: лечит пропущенные WS-события
    // (фон-вкладка, тихий разрыв сокета) — иначе список мог навсегда
    // показывать устаревший статус, отличный от статуса в открытой задаче
    const iv = setInterval(heal, 20_000);
    const onVis = () => {
      if (document.visibilityState === "visible") heal();
    };
    document.addEventListener("visibilitychange", onVis);
    const onOnline = () => {
      heal();
      if (!ws) {
        if (reconnectTimer !== null) clearTimeout(reconnectTimer);
        connect();
      }
    };
    window.addEventListener("online", onOnline);

    return () => {
      closed = true;
      if (reconnectTimer !== null) clearTimeout(reconnectTimer);
      // снимаем обработчики до close(): onclose мёртвого сокета не должен
      // запланировать новый connect после размонтирования
      if (ws) {
        ws.onclose = null;
        ws.onmessage = null;
        ws.onopen = null;
        ws.close();
      }
      clearInterval(iv);
      document.removeEventListener("visibilitychange", onVis);
      window.removeEventListener("online", onOnline);
    };
  }, []);

  return tasks;
}
