import { useEffect, useMemo, useState } from "react";
import type { Task } from "../types";
import { parseTs } from "../utils";
import FilterBar, { type Filter } from "./FilterBar";
import TaskCard from "./TaskCard";

/** Просмотренные задачи: taskId -> updated на момент просмотра (localStorage). */
function loadViewed(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem("assistant.viewed") || "{}") || {};
  } catch {
    return {};
  }
}

export default function TaskBoard({
  tasks,
  selected,
  onSelect,
}: {
  tasks: Task[];
  selected: string | null;
  onSelect: (id: string) => void;
}) {
  // по умолчанию — вкладка «Актуальные» (просьба владельца)
  const [filter, setFilter] = useState<Filter>("fresh");
  const [visibleCount, setVisibleCount] = useState(100);
  // отметки «просмотрено» для готовых задач: бейдж «не просмотрено», пока не открыли
  const [viewed, setViewed] = useState<Record<string, string>>(loadViewed);
  useEffect(() => {
    localStorage.setItem("assistant.viewed", JSON.stringify(viewed));
  }, [viewed]);
  /** Ключ версии просмотра: сбрасывается при новом результате по задаче. */
  const viewKey = (t: Task) => t.updated || "1";
  /** Задача готова (done), но пользователь её ещё не открывал после готовности.
   *  Архив (archived) в «новые/не просмотрено» не попадает — он не про это. */
  const isUnread = (t: Task) =>
    t.status === "done" && viewed[t.id] !== viewKey(t);
  const markViewed = (t: Task) =>
    setViewed((v) => ({ ...v, [t.id]: viewKey(t) }));
  const byId = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);
  /** «Актуальное» окно: обновлено не старше одних суток. Архив не актуален. */
  const FRESH_MS = 24 * 60 * 60 * 1000;
  const isFresh = (t: Task) => {
    if (t.status === "archived") return false;
    // T347: метки сервера — наивный UTC; голый Date.parse принял бы их за
    // локальную зону и на МСК «старил» задачи на 3 ч.
    const ts = parseTs(t.updated || t.created || "")?.getTime() ?? Number.NaN;
    return Number.isFinite(ts) && Date.now() - ts <= FRESH_MS;
  };
  const visibleAll = useMemo(() => {
    if (filter === "all") return tasks;
    if (filter === "fresh") return tasks.filter(isFresh);
    // архивированные скилы во вкладке «Скилы» не показываем (T028):
    // вернуть их можно в боковой панели «Типизированные (скилы)» → «↩ Из архива»
    // (T030: экземпляры скилов — kind=normal с полем skill; legacy — kind=skill)
    if (filter === "skills")
      return tasks.filter(
        (t) => (t.kind === "skill" || Boolean(t.skill)) && t.status !== "archived",
      );
    if (filter === "unread") return tasks.filter(isUnread);
    return tasks.filter((t) => t.status === filter);
  }, [tasks, filter, viewed]);
  const visible = useMemo(() => visibleAll.slice(0, visibleCount), [visibleAll, visibleCount]);
  useEffect(() => setVisibleCount(100), [filter]);
  /** Счётчики задач по статусам и группам для легенды-фильтра. */
  const counts = useMemo(() => {
    const c: Partial<Record<Filter, number>> = {
      all: tasks.length,
      fresh: 0,
      skills: 0,
      unread: 0,
    };
    for (const t of tasks) {
      c[t.status] = (c[t.status] ?? 0) + 1;
      if (isFresh(t)) c.fresh = (c.fresh ?? 0) + 1;
      if ((t.kind === "skill" || Boolean(t.skill)) && t.status !== "archived")
        c.skills = (c.skills ?? 0) + 1;
      if (isUnread(t)) c.unread = (c.unread ?? 0) + 1;
    }
    return c;
  }, [tasks, viewed]);
  /** Сколько подзадач готово у родителя (resolves детей из общего списка). */
  const subsDone = (t: Task) =>
    (t.children ?? []).filter((cid) => byId.get(cid)?.status === "done").length;

  const openCount = tasks.filter(
    (t) => t.status === "open" || t.status === "in_progress",
  ).length;

  /** Скилы в архиве — во вкладке «Скилы» скрыты; подсказываем, где они. */
  const archivedSkills = tasks.filter(
    (t) => (t.kind === "skill" || Boolean(t.skill)) && t.status === "archived",
  ).length;


  return (
    <div className="p-4 overflow-auto flex-1">
      <div className="flex items-center justify-between gap-2 mb-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold">
            Задачи
            {(counts.unread ?? 0) > 0 && (
              <button
                onClick={() => setFilter("unread")}
                className="ml-2 inline-flex items-center gap-1 px-1.5 py-0.5 rounded-md text-[11px] font-medium bg-emerald-500/15 text-emerald-300 align-middle hover:bg-emerald-500/25"
                title="Показать задачи, готовые и ещё не просмотренные"
              >
                ✨ {counts.unread} готово, не просмотрено
              </button>
            )}
          </h2>
          <div className="text-xs text-muted">
            {openCount} в работе ·{" "}
            <span className="text-fuchsia-300/80">{(counts.fresh ?? 0)} актуальных</span>
          </div>
        </div>
        <FilterBar value={filter} onChange={setFilter} counts={counts} />
      </div>
      {/* Адаптивная сетка карточек: min 210px, чтобы при любой ширине
          панели (даже относительно узкой средней колонки) было ≥2 колонки */}
      <div
        className="grid gap-2"
        style={{ gridTemplateColumns: "repeat(auto-fill, minmax(210px, 1fr))" }}
      >
        {visible.map((t) => (
          <TaskCard
            key={t.id}
            task={t}
            selected={selected === t.id}
            subsDone={subsDone(t)}
            unread={isUnread(t)}
            onSelect={(id) => {
              markViewed(t);
              onSelect(id);
            }}
          />
        ))}
        {visible.length === 0 && (
          <div className="col-span-full flex flex-col items-center justify-center gap-2 py-12 text-center">
            <div
              className="w-12 h-12 rounded-xl border border-edge bg-panel-2/60 flex items-center justify-center text-2xl select-none"
              aria-hidden="true"
            >
              {filter === "fresh"
                ? "🌤"
                : filter === "unread"
                  ? "✨"
                  : filter === "skills"
                    ? "🧩"
                    : "🗒"}
            </div>
            <div className="text-sm font-medium text-text">
              {filter === "fresh"
                ? "Актуальных задач нет"
                : filter === "unread"
                  ? "Все готовые задачи просмотрены"
                  : filter === "skills"
                    ? "Активных скилов нет"
                    : "Задач пока нет"}
            </div>
            <div className="text-xs text-muted max-w-md">
              {filter === "fresh"
                ? "Не старше суток ничего не обновлялось — посмотрите «Все» или другой фильтр."
                : filter === "unread"
                  ? "Новых готовых результатов нет — отметка «не просмотрено» снимается открытием задачи."
                  : filter === "skills"
                    ? archivedSkills > 0
                      ? `${archivedSkills} скилов в архиве — вернуть можно в боковой панели «Скилы» → «↩ Из архива».`
                      : "Шаблоны скилов видны в разделе «Скилы» (сайдбар слева) — запустите оттуда (▶)."
                    : "Напишите новую задачу в поле внизу экрана или надиктуйте её микрофоном."}
            </div>
          </div>
        )}
      </div>
      {visibleAll.length > visible.length && (
        <div className="mt-4 flex justify-center">
          <button
            onClick={() => setVisibleCount((n) => Math.min(visibleAll.length, n + 100))}
            className="px-4 py-2 rounded-xl bg-panel-2 border border-edge text-sm hover:bg-panel-2/80"
          >
            Показать ещё {Math.min(100, visibleAll.length - visible.length)} из {visibleAll.length - visible.length}
          </button>
        </div>
      )}
    </div>
  );
}
