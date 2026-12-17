import { useEffect, useRef, useState } from "react";
import { getTask, listTasks } from "../api";
import { subscribeTasksEvents } from "../tasksEvents";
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
  let dataChanged = false;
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
    // Правки Markdown и независимая проверка могут не менять rev.
    // При равной версии принимаем исправления из авторитетного снимка.
    if (isNewer(p, s) || (!isNewer(s, p) && (
      p.title !== s.title || p.status !== s.status || p.verification !== s.verification ||
      p.notes_count !== s.notes_count || p.text !== s.text || p.updated !== s.updated ||
      p.result_agent !== s.result_agent || p.assignee !== s.assignee || p.runner !== s.runner ||
      p.result !== s.result || p.review_of !== s.review_of
    ))) {
      dataChanged = true;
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
  if (orderChanged) return out.sort(byNewest);
  return dataChanged ? out : prev;
}

export type SyncState = "loading" | "ready" | "error";

export function useLiveTasks(onSync?: (state: SyncState) => void): Task[] {
  const notify = useRef(onSync);
  notify.current = onSync;
  const [tasks, setTasks] = useState<Task[]>([]);

  useEffect(() => {
    let closed = false;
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
      if (closed || loading || document.hidden) return;
      loading = true;
      changed.clear();
      listTasks().then((srv) => {
        if (closed) return;
        if (!Array.isArray(srv)) throw new Error("Некорректный список задач");
        notify.current?.("ready");
        const protectedIds = new Set(changed);
        setTasks((prev) => mergeHeal(prev, sanitize(srv), protectedIds));
      }).catch(() => {
        if (!closed) notify.current?.("error");
      }).finally(() => { loading = false; });
    };
    heal();

    const handleEvent = (raw: unknown) => {
      if (closed) return;
      let e: WsEvent;
      try { e = raw as WsEvent; } catch { return; }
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
    // onOpen: (пере)соединение общего менеджера — немедленная сверка списка
    let connected = false;
    let lastCheck = 0;
    const unsubscribe = subscribeTasksEvents(handleEvent, () => {
      connected = true;
      lastCheck = Date.now();
      if (closed) return;
      heal();
    }, () => { connected = false; });

    // периодическая сверка с сервером: лечит пропущенные WS-события
    // (фон-вкладка, тихий разрыв сокета) — иначе список мог навсегда
    // показывать устаревший статус, отличный от статуса в открытой задаче
    const iv = setInterval(() => {
      if (!connected || Date.now() - lastCheck >= 120_000) {
        lastCheck = Date.now();
        heal();
      }
    }, 20_000);
    const onVis = () => {
      if (document.visibilityState === "visible") heal();
    };
    document.addEventListener("visibilitychange", onVis);
    // переподключение при возврате сети делает общий менеджер;
    // здесь только немедленная сверка списка
    const onOnline = () => heal();
    window.addEventListener("online", onOnline);
    window.addEventListener("assistant:refresh-tasks", heal);

    return () => {
      closed = true;
      unsubscribe();
      clearInterval(iv);
      document.removeEventListener("visibilitychange", onVis);
      window.removeEventListener("online", onOnline);
      window.removeEventListener("assistant:refresh-tasks", heal);
    };
  }, []);

  return tasks;
}
