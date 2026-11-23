import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Task } from "../types";
import { parseTs } from "../utils";
import { patchTask } from "../api";
import { useDensity } from "../hooks/usePrefs";
import { EmptyState } from "../ui/primitives";
import FilterBar, { type Filter } from "./FilterBar";
import TaskCard, { shortTaskNo } from "./TaskCard";
import TaskListRow from "./TaskListRow";
import { taskGroups, byGroupOrder } from "../taskGroups";
import type { TaskGroup } from "../taskGroups";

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
    localStorage.setItem("assistant.taskGroups.v2", mode);
  }, [mode]);
  // Плотность списка (T967, фаза D5): Comfortable/Compact
  const { density, setDensity } = useDensity();
  // Поиск и сортировка (T967, фаза E) убраны (поручение владельца 16.11):
  // контролы выглядели избыточно; остался только сброс фильтра одной кнопкой.
  // отметки «просмотрено» для готовых задач: бейдж «не просмотрено», пока не открыли
  const [viewed, setViewed] = useState<Record<string, string>>(loadViewed);
  // отмена задачи прямо с карточки (07.11): dropped; обновление доски придёт
  // по WS task:status, здесь перечитывание не нужно
  const cancelling = useRef(false);
  const cancelTask = useCallback(async (id: string) => {
    if (cancelling.current) return;
    cancelling.current = true;
    try {
      await patchTask(id, { status: "dropped" });
    } finally {
      cancelling.current = false;
    }
  }, []);
  useEffect(() => {
    localStorage.setItem("assistant.viewed", JSON.stringify(viewed));
  }, [viewed]);
  /** Ключ версии просмотра: сбрасывается при новом результате по задаче. */
  const viewKey = (t: Task) => t.updated || "1";
  /** Задача готова (done), но пользователь её ещё не открывал после готовности.
   *  Архив (archived) в «новые/не просмотрено» не попадает — он не про это. */
  const isUnread = (t: Task) =>
    t.status === "done" && viewed[t.id] !== viewKey(t);
  const byId = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);
  const relations = useMemo(() => taskGroups(tasks), [tasks]);
  // Открытие задачи помечает просмотренной всю её группу (T1048): владелец
  // смотрит основную задачу — ревью/подзадачи не должны оставаться
  // «не просмотренными». Эффект на selected покрывает открытие из любого
  // места (доска, поиск, домашняя, недавние).
  useEffect(() => {
    if (!selected) return;
    const group = relations.byTask.get(selected);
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
  }, [tasks, filter, viewed]);
  const visibleFiltered = visibleAll;
  const visible = useMemo(() => visibleFiltered.slice(0, visibleCount), [visibleFiltered, visibleCount]);
  const filtersDirty = filter !== "fresh";
  const resetFilters = () => setFilter("fresh");
  const displayGroups = useMemo(() => {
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

  const renderCard = (t: Task) => (
    <TaskCard key={t.id} task={t} selected={selected === t.id}
      subsDone={subsDone(t)} unread={isUnread(t)}
      onSelect={onSelect} onCancel={cancelTask} />
  );
  const renderRow = (t: Task) => (
    <TaskListRow key={t.id} task={t} selected={selected === t.id}
      subsDone={subsDone(t)} unread={isUnread(t)} dense={density === "compact"}
      onSelect={onSelect} onCancel={cancelTask} />
  );
  const viewBtnCls = (active: boolean) =>
    `rounded-md border px-2 py-1 ${active ? "border-accent-2/40 bg-accent-2/10 text-accent-2" : "border-edge text-muted"}`;

  return (
    <div className="p-4 overflow-auto flex-1">
      <div className="flex items-center justify-between gap-2 mb-3 flex-wrap">
        <div>
          <h2 className="text-lg font-semibold">
            Задачи
            {(counts.unread ?? 0) > 0 && (
              <button
                onClick={() => setFilter("unread")}
                className="ml-2 inline-flex items-center gap-1 px-1.5 py-0.5 rounded-md text-[0.75rem] font-medium bg-emerald-500/15 text-emerald-300 align-middle hover:bg-emerald-500/25"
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
      <div className="flex items-center gap-2 mb-3 text-xs flex-wrap">
        <span className="text-muted">Вид:</span>
        <button aria-pressed={mode === "list"} onClick={() => setMode("list")}
          className={viewBtnCls(mode === "list")}>
          Список
        </button>
        <button aria-pressed={mode === "groups"} onClick={() => setMode("groups")}
          className={viewBtnCls(mode === "groups")}>
          Группы
        </button>
        <button aria-pressed={mode === "cards"} onClick={() => setMode("cards")}
          className={viewBtnCls(mode === "cards")}>
          Карточки
        </button>
        <span className="mx-1 h-4 w-px bg-edge" aria-hidden="true" />
        {/* Плотность (фаза D5): свободная компоновка или больше задач на экране */}
        <button aria-pressed={density === "comfortable"} onClick={() => setDensity("comfortable")}
          className={viewBtnCls(density === "comfortable")}
          title="Свободная компоновка списка">
          Свободно
        </button>
        <button aria-pressed={density === "compact"} onClick={() => setDensity("compact")}
          className={viewBtnCls(density === "compact")}
          title="Компактный список — больше задач на экране">
          Компактно
        </button>
        <span className="flex-1" />
        {filtersDirty && (
          <button
            onClick={resetFilters}
            className="rounded-md border border-edge px-2 py-1 text-muted hover:text-text hover:border-accent-2/50"
            title="Вернуть фильтр «Актуальные»"
          >
            Сбросить
          </button>
        )}
        <span className="text-muted tabular-nums" title="Задач в текущем фильтре">
          {visibleFiltered.length}
        </span>
      </div>
      {/* Адаптивная сетка карточек: min 210px, чтобы при любой ширине
          панели (даже относительно узкой средней колонки) было ≥2 колонки */}
      <div
        className={mode === "list" ? "space-y-0.5" : "grid gap-2"}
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
        {visible.length === 0 && (
          <div className="col-span-full">
            <EmptyState
              icon={
                filter === "fresh"
                  ? "🌤"
                  : filter === "unread"
                    ? "✨"
                    : filter === "skills"
                      ? "🧩"
                      : "🗒"
              }
              title={
                filter === "fresh"
                    ? "Актуальных задач нет"
                    : filter === "unread"
                      ? "Все готовые задачи просмотрены"
                      : filter === "skills"
                        ? "Активных скилов нет"
                        : "Задач пока нет"
              }
              hint={
                filter === "fresh"
                    ? "Не старше суток ничего не обновлялось — посмотрите «Все» или другой фильтр."
                    : filter === "unread"
                      ? "Новых готовых результатов нет — отметка «не просмотрено» снимается открытием задачи."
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
