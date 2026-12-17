import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Task } from "../types";
import { parseTs } from "../utils";
import { patchTask } from "../api";
import { Icon } from "../ui/Icon";
import type { SyncState } from "../hooks/useLiveTasks";
import { useDensity } from "../hooks/usePrefs";
import { EmptyState } from "../ui/primitives";
import FilterBar, { type Filter } from "./FilterBar";
import TaskCard, { shortTaskNo } from "./TaskCard";
import TaskListRow from "./TaskListRow";
import { taskGroups, byGroupOrder } from "../taskGroups";
import type { TaskGroup } from "../taskGroups";
import { useFavorites } from "../favorites";

import { loadViewed, viewKey, unreadResult } from "../viewedTasks";

export default function TaskBoard({
  tasks,
  selected,
  onSelect,
  sync = "ready",
}: {
  sync?: SyncState;
  tasks: Task[];
  selected: string | null;
  onSelect: (id: string) => void;
}) {
  // по умолчанию — вкладка «Актуальные» (просьба владельца)
  const [filter, setFilter] = useState<Filter>("fresh");
  const [visibleCount, setVisibleCount] = useState(100);
  // Вид доски (T967, фаза 4): «list» — компактные строки (по умолчанию),
  // «groups» — секции связанных задач (дети всегда раскрыты), «cards» — карточки.
  // Ключ v2 (ревью 2, уточнение владельца): прежнее сохранённое значение
  // («Карточки»/«Группы») не должно глушить новый дефолт «Список».
  const [mode, setMode] = useState<"list" | "groups" | "cards">(() => {
    try {
      const v = localStorage.getItem("assistant.taskGroups.v2");
      return v === "cards" || v === "groups" ? v : "list";
    } catch { return "list"; }
  });
  useEffect(() => {
    try { localStorage.setItem("assistant.taskGroups.v2", mode); } catch { /* режим без хранения */ }
  }, [mode]);
  // Плотность списка (T967, фаза D5): Comfortable/Compact
  const { density, setDensity } = useDensity();
  // Избранное (T3530): папка избранных задач — фильтр + звёзды в строках
  const { favorites, toggle: toggleFavorite } = useFavorites();
  const isFavorite = useCallback(
    (t: Task) => favorites.includes(t.id),
    [favorites],
  );
  // Поиск и сортировка (T967, фаза E) убраны (поручение владельца 16.11):
  // контролы выглядели избыточно; остался только сброс фильтра одной кнопкой.
  // отметки «просмотрено» для готовых задач: бейдж «не просмотрено», пока не открыли
  const [viewed, setViewed] = useState<Record<string, string>>(loadViewed);
  // отмена задачи прямо с карточки (07.11): dropped; обновление доски придёт
  // по WS task:status, здесь перечитывание не нужно
  const cancelling = useRef(false);
  const [cancelError, setCancelError] = useState(false);
  const cancelTask = useCallback(async (id: string) => {
    if (cancelling.current) return;
    cancelling.current = true;
    setCancelError(false);
    try {
      await patchTask(id, { status: "dropped" });
    } catch {
      setCancelError(true);
    } finally {
      cancelling.current = false;
    }
  }, []);
  useEffect(() => {
    try { localStorage.setItem("assistant.viewed", JSON.stringify(viewed)); } catch { /* режим без хранения */ }
  }, [viewed]);
  const isUnread = (t: Task) => unreadResult(t, viewed);
  const byId = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);
  const grouped = mode === "groups" || !!selected;
  const relations = useMemo(() => grouped ? taskGroups(tasks) : null, [grouped, tasks]);
  // Открытие задачи помечает просмотренной всю её группу (T1048): владелец
  // смотрит основную задачу — ревью/подзадачи не должны оставаться
  // «не просмотренными». Эффект на selected покрывает открытие из любого
  // места (доска, поиск, домашняя, недавние).
  useEffect(() => {
    if (!selected) return;
    const group = relations?.byTask.get(selected);
    const members = group?.related ? group.tasks : byId.get(selected) ? [byId.get(selected)!] : [];
    setViewed((v) => {
      const next = { ...v };
      let changed = false;
      for (const m of members) {
        const key = viewKey(m);
        if (next[m.id] !== key) {
          next[m.id] = key;
          changed = true;
        }
      }
      return changed ? next : v;
    });
    // viewKey зависит только от задачи; пересчитываем при смене выбора,
    // групп или данных задач (новый результат → updated меняется)
  }, [selected, relations, byId]);
  /** «Актуальное» окно: обновлено не старше одних суток. Архив не актуален. */
  // При 304 массив сохраняет ссылку. Окно актуальности всё равно сдвигается.
  const [minute, setMinute] = useState(() => Date.now());
  useEffect(() => {
    const tick = () => { if (!document.hidden) setMinute(Date.now()); };
    const timer = window.setInterval(tick, 60_000);
    document.addEventListener("visibilitychange", tick);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    };
  }, []);
  const FRESH_MS = 24 * 60 * 60 * 1000;
  const isFresh = (t: Task) => {
    if (t.status === "archived") return false;
    // T347: метки сервера — наивный UTC; голый Date.parse принял бы их за
    // локальную зону и на МСК «старил» задачи на 3 ч.
    const ts = parseTs(t.updated || t.created || "")?.getTime() ?? Number.NaN;
    return Number.isFinite(ts) && minute - ts <= FRESH_MS;
  };
  const visibleAll = useMemo(() => {
    if (filter === "all") return tasks;
    if (filter === "favorites") return tasks.filter(isFavorite);
    if (filter === "fresh") return tasks.filter(isFresh);
    // архивированные скилы во вкладке «Скилы» не показываем (T028):
    // вернуть их можно в боковой панели «Типизированные (скилы)» → «↩ Из архива»
    // (T030: экземпляры скилов — kind=normal с полем skill; legacy — kind=skill)
    if (filter === "skills")
      return tasks.filter(
        (t) => (t.kind === "skill" || Boolean(t.skill)) && t.status !== "archived",
      );
    if (filter === "unread") return tasks.filter(isUnread);
    if (filter === "active")
      return tasks.filter(
        (t) =>
          t.status === "open" ||
          t.status === "in_progress" ||
          // Под ревью (T1046) — цикл ещё идёт; требует действия владельца —
          // задача не завершена, пока владелец не ответил.
          t.status === "review" ||
          t.status === "waits_owner",
      );
    if (filter === "finished") return tasks.filter((t) => t.status === "done");
    return tasks.filter((t) => t.status === filter);
  }, [tasks, filter, viewed, isFavorite, minute]);
  const visibleFiltered = visibleAll;
  const visible = useMemo(() => visibleFiltered.slice(0, visibleCount), [visibleFiltered, visibleCount]);
  const filtersDirty = filter !== "fresh";
  const resetFilters = () => setFilter("fresh");
  const displayGroups = useMemo(() => {
    if (!relations || mode !== "groups") return [];
    const out = new Map<string, { group: TaskGroup; visible: Task[] }>();
    for (const t of visible) {
      const group = relations.byTask.get(t.id)!;
      const entry = out.get(group.id) ?? { group, visible: [] };
      entry.visible.push(t);
      out.set(group.id, entry);
    }
    // В группе сначала Основная (корень), остальные по приоритету
    // (поручение владельца); при равном приоритете — порядок списка
    for (const entry of out.values())
      entry.visible.sort(byGroupOrder(entry.group.id));
    // Уточнение владельца (T1242, 19.11): при открытом чате задачи группа в
    // узком сайдбаре не должна тонуть в готовых задачах — показываем не более
    // 4 шт., активные вперёд, готовые в конец; текущая задача всегда видна.
    // Чат закрыт — группа разворачивается полностью, как раньше.
    if (selected && mode === "groups") {
      const isActive = (t: Task) => t.status !== "done" && t.status !== "archived";
      for (const entry of out.values()) {
        if (entry.visible.length <= 4) continue;
        const head = [
          ...entry.visible.filter(isActive),
          ...entry.visible.filter((t) => !isActive(t)),
        ].slice(0, 4);
        const sel = entry.visible.find((t) => t.id === selected);
        if (sel && !head.includes(sel)) head[3] = sel;
        entry.visible = head;
      }
    }
    return [...out.values()];
  }, [visible, relations, selected, mode]);
  const scroll = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setVisibleCount(100);
    if (scroll.current) scroll.current.scrollTop = 0;
  }, [filter]);
  /** Счётчики задач по статусам и группам для легенды-фильтра. */
  const counts = useMemo(() => {
    const c: Partial<Record<Filter, number>> = {
      all: tasks.length,
      fresh: 0,
      skills: 0,
      unread: 0,
      favorites: 0,
    };
    for (const t of tasks) {
      c[t.status] = (c[t.status] ?? 0) + 1;
      if (favorites.includes(t.id)) c.favorites = (c.favorites ?? 0) + 1;
      if (
        t.status === "open" ||
        t.status === "in_progress" ||
        t.status === "review" ||
        t.status === "waits_owner"
      )
        c.active = (c.active ?? 0) + 1;
      if (t.status === "done") c.finished = (c.finished ?? 0) + 1;
      if (isFresh(t)) c.fresh = (c.fresh ?? 0) + 1;
      if ((t.kind === "skill" || Boolean(t.skill)) && t.status !== "archived")
        c.skills = (c.skills ?? 0) + 1;
      if (isUnread(t)) c.unread = (c.unread ?? 0) + 1;
    }
    return c;
  }, [tasks, viewed, favorites, minute]);
  /** Сколько подзадач готово у родителя (resolves детей из общего списка). */
  const subsDone = (t: Task) =>
    (t.children ?? []).filter((cid) => byId.get(cid)?.status === "done").length;


  /** Скилы в архиве — во вкладке «Скилы» скрыты; подсказываем, где они. */
  const archivedSkills = tasks.filter(
    (t) => (t.kind === "skill" || Boolean(t.skill)) && t.status === "archived",
  ).length;

  const renderCard = (t: Task) => (
    <TaskCard key={t.id} task={t} selected={selected === t.id}
      subsDone={subsDone(t)} unread={isUnread(t)}
      favorite={favorites.includes(t.id)} onToggleFavorite={toggleFavorite}
      onSelect={onSelect} onCancel={cancelTask} />
  );
  const renderRow = (t: Task) => (
    <TaskListRow key={t.id} task={t} selected={selected === t.id}
      reviewTitle={t.review_of ? byId.get(t.review_of)?.title : undefined}
      subsDone={subsDone(t)} unread={isUnread(t)} dense={density === "compact"}
      favorite={favorites.includes(t.id)} onToggleFavorite={toggleFavorite}
      onSelect={onSelect} onCancel={cancelTask} />
  );
  const modes = { list: "Список", groups: "Группы", cards: "Карточки" } as const;
  const loading = sync === "loading" && tasks.length === 0;

  return (
    <div ref={scroll} className="task-board min-h-0 flex-1 overflow-y-auto">
      <div className="board-tools">
        <div className="board-heading flex flex-wrap items-center gap-2">
          <h2 className="flex items-baseline gap-2 text-xl font-semibold tracking-tight">
            Задачи

          </h2>
          {(counts.unread ?? 0) > 0 && (
            <button onClick={() => setFilter("unread")} className="board-unread text-xs text-muted hover:text-accent-2"
              title="Показать непросмотренные результаты">
              {counts.unread} готово, не просмотрено
            </button>
          )}
          <div className="ml-auto flex items-center gap-2">
            <div role="group" aria-label="Вид задач" className="view-switch">
              {(Object.keys(modes) as (keyof typeof modes)[]).map(key => (
                <button key={key} aria-pressed={mode === key} aria-label={modes[key]} title={modes[key]} onClick={() => setMode(key)}>
                  <Icon name={key} size={16} /><span>{modes[key]}</span>
                </button>
              ))}
            </div>
            <button className="density-toggle" aria-pressed={density === "compact"}
              onClick={() => setDensity(density === "compact" ? "comfortable" : "compact")}
              title={density === "compact" ? "Увеличить интервалы" : "Уплотнить список"}
              aria-label="Компактный список">
              <Icon name={density === "compact" ? "comfortable" : "compact"} size={17} />
            </button>
          </div>
        </div>
        <div className="mt-3 flex items-center gap-2">
          <FilterBar value={filter} onChange={setFilter} counts={counts} />
          {filtersDirty && (
            <button onClick={resetFilters} className="ml-auto shrink-0 text-xs text-accent-2 hover:underline"
              title="Вернуть фильтр «Актуальные»">Сбросить</button>
          )}
        </div>
      </div>
      {cancelError && <div role="alert" className="p-3 text-sm text-bad">Не удалось отменить задачу. Попробуйте ещё раз.</div>}
      {loading && <div role="status" className="board-loading"><span>Загружаю задачи…</span>
        {[1, 2, 3, 4, 5].map(i => <div key={i} aria-hidden="true" />)}
      </div>}
      {/* Адаптивная сетка карточек: min 210px, чтобы при любой ширине
          панели (даже относительно узкой средней колонки) было ≥2 колонки */}
      <div
        className={mode === "list" ? "task-list" : "grid gap-2"}
        style={mode === "list" ? undefined : { gridTemplateColumns: "repeat(auto-fill, minmax(210px, 1fr))" }}
      >
        {mode === "list" ? (
          visible.map(renderRow)
        ) : mode === "cards" ? (
          visible.map(renderCard)
        ) : displayGroups.map(({ group, visible: members }) =>
          group.related ? (
            // Уточнение владельца (ревью 2): группа всегда раскрыта —
            // сворачивание убрано, шапка с навигацией осталась
            <section key={group.id} aria-label={`Группа ${shortTaskNo(group.id)}`}
              className="col-span-full min-w-0 rounded-xl border border-accent-2/30 bg-accent-2/5 p-2">
              {/* flex-wrap (T1038): на узкой панели счётчик «N из N в фильтре»
                  переносится на свою строку — иначе левый спан сжимается ниже
                  shrink-0 контента и «Группа TXXX» рисуется поверх счётчика */}
              <div className="flex flex-wrap items-center justify-between gap-2 px-1.5">
                <span className="flex min-w-0 basis-24 grow items-center gap-2 text-left text-xs text-accent-2">
                  <span className="shrink-0 font-semibold">Группа {shortTaskNo(group.id)}</span>
                  <span className="min-w-0 flex-1 truncate">{group.root?.text.slice(0, 160) || "Открыть исходную задачу ↗"}</span>
                </span>
                <span className="flex shrink-0 items-center gap-2">
                  <span className="text-[0.75rem] tabular-nums text-muted">
                    {members.length} из {group.tasks.length + (group.root ? 0 : 1)} в фильтре
                  </span>
                  <button
                    onClick={() => onSelect(group.id)}
                    title={`Открыть исходную задачу ${group.id}`}
                    className="rounded px-1.5 py-0.5 text-[0.75rem] text-accent-2 hover:bg-accent-2/10">
                    открыть ↗
                  </button>
                </span>
              </div>
              <div
                className="mt-2 grid gap-2"
                style={{ gridTemplateColumns: "repeat(auto-fill, minmax(210px, 1fr))" }}
              >
                {members.map(renderCard)}
              </div>
            </section>
          ) : renderCard(members[0]),
        )}
        {visible.length === 0 && sync === "ready" && (
          <div className="col-span-full">
            <EmptyState
              icon={
                filter === "fresh"
                  ? "🌤"
                  : filter === "unread"
                    ? "✨"
                    : filter === "favorites"
                      ? "⭐"
                      : filter === "skills"
                        ? "🧩"
                        : "🗒"
              }
              title={
                filter === "fresh"
                    ? "Актуальных задач нет"
                    : filter === "unread"
                      ? "Все готовые задачи просмотрены"
                      : filter === "favorites"
                        ? "В избранном пока нет задач"
                        : filter === "skills"
                          ? "Активных скилов нет"
                          : "Задач пока нет"
              }
              hint={
                filter === "fresh"
                    ? "За последние сутки задачи не обновлялись. Выберите «Все», чтобы посмотреть остальные."
                    : filter === "unread"
                      ? "Новых готовых результатов нет — отметка «не просмотрено» снимается открытием задачи."
                      : filter === "favorites"
                        ? "Добавьте задачу в избранное звездой — в строке списка, карточке или шапке задачи."
                        : filter === "skills"
                          ? archivedSkills > 0
                            ? `${archivedSkills} скилов в архиве — вернуть можно в боковой панели «Скилы» → «↩ Из архива».`
                            : "Шаблоны скилов видны в разделе «Скилы» (сайдбар слева) — запустите оттуда (▶)."
                          : "Напишите новую задачу в поле внизу экрана или надиктуйте её микрофоном."
              }
            />
          </div>
        )}
      </div>
      {visibleFiltered.length > visible.length && (
        <div className="mt-4 flex justify-center">
          <button
            onClick={() => setVisibleCount((n) => Math.min(visibleFiltered.length, n + 100))}
            className="px-4 py-2 rounded-xl bg-panel-2 border border-edge text-sm hover:bg-panel-2/80"
          >
            Показать ещё {Math.min(100, visibleFiltered.length - visible.length)} из {visibleFiltered.length - visible.length}
          </button>
        </div>
      )}
    </div>
  );
}
