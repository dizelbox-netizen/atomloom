import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { getContext, getHealth, readContext, runHarvest } from "../api";
import type { Health } from "../api";
import type { ContextDoc, Task } from "../types";
import { parseTs } from "../utils";
import { useTheme, type ThemeMode } from "../hooks/useTheme";
import { isRecord, subscribeTasksEvents } from "../tasksEvents";
import { useTextScale, useDensity } from "../hooks/usePrefs";
import { useFavorites } from "../favorites";

import { defaultPins, menuTitle, pageFor, type PageId, type SectionId } from "../sections";
import { Icon } from "../ui/Icon";
import { stuckReasons } from "../ui/status";
import { useVisiblePoll } from "../hooks/useVisiblePoll";

/** Метки времени с сервера — наивный UTC: парсим только через parseTs,
 *  иначе Date.parse примет строку за локальную зону браузера и на МСК
 *  сдвинет момент на −3 ч (бага T347: «решается 3 ч» вместо минуты). */

/** Сколько времени прошло («12 с назад»). */
function relAge(from: Date, to: Date): string {
  const s = Math.max(0, Math.floor((to.getTime() - from.getTime()) / 1000));
  if (s < 5) return "только что";
  if (s < 60) return `${s} с назад`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} мин назад`;
  return `${Math.floor(m / 60)} ч назад`;
}

function fmtAgoSec(s: number): string {
  if (s < 60) return "только что";
  if (s < 3600) return `${Math.floor(s / 60)} мин назад`;
  return `${Math.floor(s / 3600)} ч назад`;
}

const AGENT_LABELS: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
  "gpt-oss": "GPT-OSS",
};

function fmtClaimDate(raw?: string): string {
  const date = parseTs(raw);
  if (!date) return "время не указано";
  return new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow",
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

function fmtElapsed(raw: string | undefined, now: Date): string {
  const start = parseTs(raw)?.getTime() ?? Number.NaN;
  if (!Number.isFinite(start)) return "длительность неизвестна";
  const elapsedSeconds = Math.max(0, Math.floor((now.getTime() - start) / 1_000));
  if (elapsedSeconds < 60) return "меньше минуты";
  const totalMinutes = Math.floor(elapsedSeconds / 60);
  const days = Math.floor(totalMinutes / 1_440);
  const hours = Math.floor((totalMinutes % 1_440) / 60);
  const minutes = totalMinutes % 60;
  if (days) return `${days} д ${hours} ч`;
  if (hours) return `${hours} ч ${minutes} мин`;
  return `${minutes} мин`;
}

function taskPreview(task?: Task): string {
  const firstLine = (task?.text ?? "").split(/\r?\n/)
    .map((line) => line.trim())
    .find((line) => line && !/^#{1,6}\s/.test(line));
  const preview = cleanMd(firstLine ?? "");
  return preview.length > 105 ? `${preview.slice(0, 102).trimEnd()}…` : preview;
}

function shortTaskId(id: string): string {
  return /T\d+$/.exec(id)?.[0] ?? id;
}

/** Экспортируется для страницы поиска (T407v4). Убрать из сниппета хвосты markdown-разметки («##», «**», «- [ ]»), чтобы
 *  строка-превью поиска читалась как текст, а не как исходник. */
export function cleanMd(s: string): string {
  return s
    .replace(/^#{1,6}\s*/gm, "")
    .replace(/^>\s?/gm, "")
    .replace(/^\[\s*x?\s*\]\s*/gim, "")
    .replace(/(^|\s)[-*+]\s+/g, " ")
    .replace(/\[([^\]]*)]\([^)]*\)/g, "$1")
    .replace(/:::\w+\s*/g, "")
    .replace(/[*_`~$]/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

function _escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/** Подсветка совпавших токенов в заголовке/сниппете: <mark> вокруг слова —
 *  глаз сразу видит, ПОЧЕМУ этот хит найден (раньше сплошной серый текст). */
export function hl(text: string, matched: string[]): ReactNode {
  const toks = (matched || []).filter((t) => t.length >= 2);
  if (!toks.length || !text) return text;
  let re: RegExp;
  try {
    re = new RegExp("(" + toks.map(_escapeRe).join("|") + ")", "gi");
  } catch {
    return text;
  }
  const parts = text.split(re);
  const lower = new Set(toks.map((t) => t.toLowerCase()));
  return parts.map((p, i) =>
    lower.has(p.toLowerCase()) ? (
      <mark
        key={i}
        className="bg-accent/25 text-text rounded-sm px-0.5"
      >
        {p}
      </mark>
    ) : (
      p
    ),
  );
}

const THEME_LABEL: Record<ThemeMode, string> = {
  dark: "Тёмная тема",
  light: "Светлая тема",
  system: "Системная тема",
};
const THEME_ICON = { dark: "dark", light: "light", system: "compute" } as const;
const THEME_NEXT: Record<ThemeMode, string> = {
  dark: "включить светлую",
  light: "включить системную",
  system: "включить тёмную",
};

export default function ContextSidebar({
  tasks,
  selected,
  onOpenTask: selectTask,
  onOpenPage: navigate,
  page,
  inboxCount = 0,
  chiefAttention = 0,
  attentionCount = 0,
  overdueCount = 0,
  pins = defaultPins,
}: {
  tasks: Task[];
  /** Активная задача — для подсветки в «Недавних/Закреплённых» (фаза B4). */
  selected?: string | null;
  /** T030: хит поиска-задача открывает просмотр задачи (панель деталей). */
  onOpenTask: (id: string) => void;
  onOpenPage: (page: PageId | null) => void;
  page: PageId | null;
  inboxCount?: number;
  pins?: SectionId[];
  attentionCount?: number;
  overdueCount?: number;
  /** Редизайн реестра (апрув 20.11): дел, ждущих решения владельца. */
  chiefAttention?: number;
}) {
  const { mode: themeMode, setMode: setThemeMode } = useTheme();
  // На узком экране открываем панель по запросу. Настройку широкой
  // версии сохраняем отдельно, чтобы она не перекрывала входящие на телефоне.
  const [narrow, setNarrow] = useState(() => window.innerWidth < 1024);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [desktopCollapsed, setDesktopCollapsed] = useState(() => {
    try {
      return localStorage.getItem("assistant.sidebarCollapsed") === "1";
    } catch {
      return false;
    }
  });
  const collapsed = narrow ? !mobileOpen : desktopCollapsed;
  const onOpenTask = (id: string) => {
    setMobileOpen(false);
    selectTask(id);
  };
  const onOpenPage = (page: PageId | null) => {
    setMobileOpen(false);
    navigate(page);
  };
  useEffect(() => {
    const resize = () => {
      setNarrow(window.innerWidth < 1024);
      if (window.innerWidth >= 1024) setMobileOpen(false);
    };
    window.addEventListener("resize", resize);
    return () => window.removeEventListener("resize", resize);
  }, []);
  useEffect(() => {
    try {
      localStorage.setItem("assistant.sidebarCollapsed", desktopCollapsed ? "1" : "0");
    } catch {
      /* localStorage недоступен */
    }
  }, [desktopCollapsed]);
  useEffect(() => {
    if (!mobileOpen || !narrow) return;
    const dismiss = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        setMobileOpen(false);
      }
    };
    window.addEventListener("keydown", dismiss, true);
    return () => window.removeEventListener("keydown", dismiss, true);
  }, [mobileOpen, narrow]);

  const [context, setContext] = useState<ContextDoc[]>([]);
  // Блок «Типизированные (скилы)» перенесён в отдельное окно SkillsPanel
  // (кнопка «🧩 Скилы» внизу слева, как «Знания»/«Диагностика»/«Подключения»).
  const [open, setOpen] = useState<ContextDoc | null>(null);
  const [content, setContent] = useState("");
  const [harvesting, setHarvesting] = useState(false);
  const [harvestNote, setHarvestNote] = useState<string | null>(null);
  const [lastUpdate, setLastUpdate] = useState<Date | null>(null);
  const [wsAlive, setWsAlive] = useState(false);
  const [health, setHealth] = useState<Health | null>(null);
  const [healthFailed, setHealthFailed] = useState(false);
  const [now, setNow] = useState(() => new Date());


  useEffect(() => {
    let closed = false;
    // свежая перекачка дайджестов и знаний + штамп времени последнего обновления
    let pending = false;
    const refresh = () => {
      if (pending || document.hidden) return;
      pending = true;
      getContext()
        .then((c) => {
          if (closed) return;
          setContext(c);
          setLastUpdate(new Date());
        })
        .catch(() => {}).finally(() => { pending = false; });
    };
    refresh();
    document.addEventListener("visibilitychange", refresh);
    // Общий менеджер /ws/tasks (R002, ревью T1502): одно соединение на
    // страницу вместо личного сокета сайдбара; переподключение — общее.
    const unsubscribe = subscribeTasksEvents(
      (raw) => {
        if (!isRecord(raw)) return;
        if (raw.type === "harvest:done") {
          setHarvesting(false);
          setHarvestNote(raw.ok ? "Обновлено ✓" : "Ошибка сбора (см. лог)");
          refresh();
        } else if (raw.type === "context:changed" || raw.type === "knowledge:changed") {
          // watcher заметил правку state/context|knowledge — обновляем мгновенно
          refresh();
        }
      },
      () => setWsAlive(true),
      () => setWsAlive(false),
    );
    // регулярный запасной опрос, если WS-событие потерялось
    const timer = window.setInterval(refresh, 60_000);
    const ticker = window.setInterval(() => { if (!document.hidden) setNow(new Date()); }, 15_000);
    return () => {
      closed = true;
      unsubscribe();
      clearInterval(timer);
      clearInterval(ticker);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, []);

  useVisiblePoll(getHealth, h => {
    setHealth(h);
    setHealthFailed(false);
    setNow(new Date());
  }, 15_000, () => setHealthFailed(true));

  const agentAlive = Boolean(health?.agent_alive);
  const workInProgress = health?.in_progress ?? 0;
  // Подозрения на зависание (T623): протухшая/отсутствующая аренда, backoff
  const stuckTotal = health?.stuck_tasks?.total ?? 0;
  const reasons = stuckReasons(health?.stuck_tasks);
  // Цвет точки «данные/обновление» — по СВЕЖЕСТИ данных, а не по WebSocket
  // (T049): WS временами отваливается, но данные обновляются опросом каждые
  // 15–60 с; красным точка горит только когда реально устарело.
  const updateAgeSec = lastUpdate
    ? Math.max(0, Math.floor((now.getTime() - lastUpdate.getTime()) / 1000))
    : Infinity;
  const contextStale = !!lastUpdate && updateAgeSec > 600; // 10 мин

  const docRequest = useRef(0);
  const openDoc = (doc: ContextDoc) => {
    const request = ++docRequest.current;
    if (doc.file === open?.file) { setOpen(null); return; }
    setOpen(doc);
    setContent("");
    readContext(doc.file)
      .then(r => { if (request === docRequest.current) setContent(r.content || "Дайджест пуст."); })
      .catch(() => { if (request === docRequest.current) setContent("Не удалось открыть дайджест."); });
  };

  const openCount = useMemo(() => tasks.filter(t => t.status === "open").length, [tasks]);
  // Сводка по агентам для свёрнутой секции (T967, п.7): вместо постоянного
  // списка слотов — одна строка «запущено X · занято Y».
  const agentSlots = health
    ? (health.orchestrator?.agents?.claude?.alive_slots?.length ?? 0) +
      (health.orchestrator?.agents?.codex?.alive_slots?.length ?? 0) +
      (health.orchestrator?.agents?.opencode?.alive_slots?.length ?? 0)
    : 0;
  const agentActive = health
    ? (health.orchestrator?.agents?.claude?.active ?? 0) +
      (health.orchestrator?.agents?.codex?.active ?? 0) +
      (health.orchestrator?.agents?.opencode?.active ?? 0)
    : 0;

  // --- Избранные и недавние задачи (T967, фаза B4; T3530) ---
  // Недавние пишет App (pushRecent при выборе); избранное — звёздочкой
  // в списках, карточках и шапке задачи (T3530). Оба списка — id; названия
  // резолвим из tasks, задачу вне загруженного списка показываем по id —
  // клик всё равно откроет карточку.
  const [recentVersion, setRecentVersion] = useState(0);
  const { favorites, toggle: toggleFavorite } = useFavorites();
  useEffect(() => {
    // подписка на изменение «Недавних» (тот же таб): перечитать список
    const onStorage = () => setRecentVersion((v) => v + 1);
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);
  const recentIds = (() => {
    try {
      const ids: string[] = JSON.parse(
        localStorage.getItem("assistant.recentTasks") || "[]",
      );
      // зависимость от recentVersion: событие storage / повторный рендер
      void recentVersion;
      return ids;
    } catch {
      return [];
    }
  })();
  const byId = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);
  const recentTasks = recentIds
    .map((id) => byId.get(id))
    .filter((t): t is Task => Boolean(t))
    .slice(0, 5);
  const favoriteTasks = favorites.map((id) => ({ id, task: byId.get(id) }));

  // --- Настройки представления (T967, фазы D3/D5/G) ---
  const { scale, setScale } = useTextScale();
  const { density, setDensity } = useDensity();

  const renderLink = (key: SectionId | "sections") => {
    const id = key === "sections" ? key : pageFor(key);
    const label = key === "sections" ? "Все разделы" : menuTitle(key);
    const count = id === "clone" ? chiefAttention : id === "inbox" ? inboxCount :
      id === "attention" ? attentionCount : id === "commitments" ? overdueCount : 0;
    return (
      <button key={key} onClick={() => onOpenPage(id)}
        className={"nav-link" + (key === "sections" ? " nav-directory" : "")}
        title={label} aria-label={label} aria-current={page === id ? "page" : undefined}>
        <Icon name={key} />
        {!collapsed && <span className="truncate">{label}</span>}
        {count > 0 && <span className="nav-count">{count}</span>}
      </button>
    );
  };
  const themeButton = (
    <button onClick={() => setThemeMode(themeMode === "dark" ? "light" : themeMode === "light" ? "system" : "dark")}
      title={`Тема · ${THEME_LABEL[themeMode]} (${THEME_NEXT[themeMode]})`}
      aria-label={`Переключить тему (сейчас: ${THEME_LABEL[themeMode]})`} className="nav-tool">
      <Icon name={THEME_ICON[themeMode]} />
    </button>
  );

  return (
    <>
    {narrow && mobileOpen && <button className="fixed inset-0 z-40 bg-black/40"
      aria-label="Закрыть меню" onClick={() => setMobileOpen(false)} />}
    <aside className={`app-sidebar ${collapsed ? "is-collapsed" : ""} ${narrow && mobileOpen ? "is-drawer" : ""}`}>
      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden">
        <nav aria-label="Разделы ассистента" className="nav-sections">
          {pins.map(renderLink)}
          {page && page !== "sections" && !pins.includes(page) && renderLink(page)}
          {renderLink("sections")}
        </nav>
        {!collapsed && <div className="space-y-4 px-3 pb-4">
      {/* Честный статус: кто и реально ли работает */}
      <div className="space-y-1.5 rounded-xl border border-edge bg-surface/60 p-3 text-xs">
        <div className="flex items-center gap-1.5">
          <span
            className={
              "h-2 w-2 rounded-full shrink-0 " +
              (healthFailed ? "bg-bad" : !health ? "bg-muted" : agentAlive ? "bg-emerald-400" : "bg-amber-400")
            }
            title={
              health?.agent_last_seen != null
                ? `последняя активность агента: ${fmtAgoSec(health.agent_last_seen)} (на связи — heartbeat моложе 10 мин)`
                : "агент ещё ни разу не проявлялся"
            }
          />
          <span className={agentAlive ? "text-text font-medium" : "text-warn"}>
            {healthFailed ? "Нет связи с сервером" : !health ? "Проверяю связь…" :
              agentAlive ? "Агенты на связи" : "Нет активных агентов"}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted">
          <span>В очереди <span className="text-accent-2 font-semibold">
            {health?.open_tasks ?? openCount}
          </span></span>
          <span>в работе <span className="font-semibold text-text">{health ? workInProgress : "…"}</span></span>
        </div>
        {stuckTotal > 0 && (
          <button
            onClick={() => onOpenPage("diagnostics")}
            title="Открыть диагностику"
            className="grid w-full min-w-0 gap-1 rounded-lg border border-bad/30 bg-bad/5 px-2.5 py-2 text-left tabular-nums transition-colors hover:bg-bad/10"
          >
            <span className="flex items-center gap-1.5 font-semibold text-bad">
              <Icon name="pause" size={15} />
              Зависло
              <span className="ml-auto">{stuckTotal}</span>
            </span>
            {reasons.map(({ key, label, ids }) => (
              <span key={key} className="flex min-w-0 items-baseline justify-between gap-2 text-muted">
                <span className="min-w-0 [overflow-wrap:anywhere]">{label}</span>
                <span className="shrink-0 font-medium text-text">{ids.length}</span>
              </span>
            ))}
            <span className="sr-only">Открыть диагностику</span>
          </button>
        )}
        {health && !healthFailed && !health.agent_alive && health.open_tasks > 0 && (
          <div className="text-bad">
            ⚠ есть открытые задачи, но никто их сейчас не берёт
          </div>
        )}
        {health && <details className="pt-1">
          <summary
            className="cursor-pointer select-none list-none text-[0.75rem] text-muted hover:text-text"
            title="Запущенные слоты агентов и занятость — раскрыть"
          >
            Слотов {agentSlots} · задач {agentActive} ▾
          </summary>
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {health ? ["claude", "codex", "opencode"].map((name) => {
              const info = health?.orchestrator?.agents?.[name];
              const count = info?.alive_slots?.length ?? 0;
              const active = info?.active ?? 0;
              return (
                <span
                  key={name}
                  className="inline-flex items-center gap-1 rounded-md border border-edge bg-panel px-2 py-1 text-[0.75rem]"
                  title={`${AGENT_LABELS[name]}: запущено ${count}, решает задач ${active}`}
                >
                  <span className={`h-1.5 w-1.5 rounded-full ${count ? "bg-emerald-400" : "bg-muted/50"}`} />
                  <span className={count ? "text-text" : "text-muted"}>{AGENT_LABELS[name]}</span>
                  <span className="font-semibold tabular-nums">×{count}</span>
                  <span className="text-muted">· {active} занято</span>
                </span>
              );
            }) : <span className="text-[0.75rem] text-muted">Статус циклов недоступен</span>}
          </div>
        </details>}

        {/* Активные аренды: агент, задача, время claim и длительность. */}
        {health && (() => {
          const leases = Object.entries(health?.leases ?? {}).filter(
            ([, l]) => l.agent && !l.stale,
          );
          return (
            <details>
              <summary className="cursor-pointer text-muted hover:text-text">
                Активные задачи · {leases.length}
              </summary>
              {leases.length ? (
                <div className="space-y-1.5">
                  {leases.map(([tid, lease]) => {
                    const task = byId.get(tid);
                    const summary = taskPreview(task);
                    const label = AGENT_LABELS[lease.agent ?? ""] ?? lease.agent;
                    return (
                      <div key={tid} className="mt-1.5 border-t border-edge py-1.5">
                        <div className="flex items-start justify-between gap-2">
                          <button
                            className="min-w-0 text-left text-text hover:text-accent-2"
                            onClick={() => onOpenTask(tid)}
                            title={`${tid} · открыть задачу`}
                          >
                            <span className="font-semibold">{label}</span>
                            <span className="text-muted"> · {shortTaskId(tid)}</span>
                            {summary && <span className="mt-0.5 block truncate text-text/90">{summary}</span>}
                          </button>
                        </div>
                        <div className="mt-0.5 text-[0.6875rem] text-muted min-w-0 truncate">
                          взял {fmtClaimDate(lease.started)} · решается {fmtElapsed(lease.started, now)}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="text-[0.75rem] text-muted">Пока никто не взял задачу.</div>
              )}
            </details>
          );
        })()}
      </div>

      {/* Контекстная часть (фаза B4): избранные и недавние задачи (T3530) */}
      {(favoriteTasks.length > 0 || recentTasks.length > 0) && (
        <section aria-label="Избранные и недавние задачи" className="space-y-2">
          {favoriteTasks.length > 0 && (
            <div>
              <h2 className="mb-1 text-xs uppercase tracking-wider text-muted">
                ⭐ Избранное
              </h2>
              {favoriteTasks.map(({ id, task: t }) => (
                <div key={id} className="group flex min-w-0 items-center gap-1">
                  <button
                    onClick={() => onOpenTask(id)}
                    className="min-w-0 flex-1 truncate rounded-md px-2 py-1 text-left text-xs text-text hover:bg-panel-2/70"
                    title={t ? t.title || t.text : id}
                  >
                    ★ {(t ? t.title ?? t.text ?? "" : "").trim().slice(0, 60) || id}
                  </button>
                  <button
                    onClick={() => toggleFavorite(id)}
                    title="Убрать из избранного"
                    aria-label={`Убрать ${id} из избранного`}
                    className="shrink-0 px-1 text-xs text-muted hover:text-bad"
                  >
                    ✕
                  </button>
                </div>
              ))}
            </div>
          )}
          {recentTasks.length > 0 && (
            <div>
              <h2 className="mb-1 text-xs uppercase tracking-wider text-muted">
                Недавние
              </h2>
              {recentTasks.map((t) => (
                <div key={t.id} className="group flex min-w-0 items-center gap-1">
                  <button
                    onClick={() => onOpenTask(t.id)}
                    className={
                      "min-w-0 flex-1 truncate rounded-md px-2 py-1 text-left text-xs hover:bg-panel-2/70 " +
                      (selected === t.id ? "text-accent-2" : "text-text")
                    }
                    title={t.title || t.text}
                  >
                    {(t.title ?? t.text ?? "").trim().slice(0, 60) || t.id}
                  </button>
                  <button
                    onClick={() => toggleFavorite(t.id)}
                    title={favorites.includes(t.id) ? "Убрать из избранного" : "В избранное"}
                    aria-label={`${favorites.includes(t.id) ? "Убрать" : "Добавить"} ${t.id} ${favorites.includes(t.id) ? "из избранного" : "в избранное"}`}
                    className={
                      "shrink-0 px-1 text-xs transition-opacity group-hover:opacity-100 " +
                      (favorites.includes(t.id)
                        ? "text-amber-300 opacity-100"
                        : "text-muted opacity-0 hover:text-accent-2")
                    }
                  >
                    {favorites.includes(t.id) ? "★" : "☆"}
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* Настройки представления (фазы D3/D5/G): масштаб текста и плотность */}
      <details className="space-y-2 border-t border-edge pt-3">
        <summary className="cursor-pointer text-sm text-muted hover:text-text">Внешний вид</summary>
        <label className="flex items-center gap-2 text-xs text-muted">
          <span className="shrink-0">Масштаб</span>
          <select
            value={scale}
            onChange={(e) => setScale(Number(e.target.value) as 90 | 100 | 110 | 125)}
            className="min-w-0 flex-1 text-xs"
            title="Масштаб текста интерфейса"
          >
            <option value={90}>90%</option>
            <option value={100}>100%</option>
            <option value={110}>110%</option>
            <option value={125}>125%</option>
          </select>
        </label>
        <div
          role="group"
          aria-label="Плотность списков"
          className="grid w-full grid-cols-2 overflow-hidden rounded-lg border border-edge bg-surface/50"
        >
          {(["comfortable", "compact"] as const).map((d) => (
            <button
              key={d}
              onClick={() => setDensity(d)}
              aria-pressed={density === d}
              title={d === "comfortable" ? "Свободная компоновка" : "Больше задач на экране"}
              className={
                "flex h-8 items-center justify-center text-xs transition-colors " +
                (density === d ? "bg-panel-2 font-medium text-text" : "text-muted hover:text-text")
              }
            >
              {d === "comfortable" ? "Свободно" : "Компактно"}
            </button>
          ))}
        </div>
        <div
          role="group"
          aria-label="Тема интерфейса"
          className="grid w-full grid-cols-3 overflow-hidden rounded-lg border border-edge bg-surface/50"
        >
          {(["dark", "light", "system"] as const).map((m) => (
            <button
              key={m}
              onClick={() => setThemeMode(m)}
              aria-pressed={themeMode === m}
              title={`Тема: ${THEME_LABEL[m]}`}
              className={
                "flex h-9 min-w-0 items-center justify-center gap-1 px-1 text-xs transition-colors " +
                (themeMode === m
                  ? "bg-panel-2 font-medium text-text"
                  : "text-muted hover:text-text")
              }
            >
              <Icon name={THEME_ICON[m]} size={14} />
              <span className="truncate">{THEME_LABEL[m].replace(" тема", "")}</span>
            </button>
          ))}
        </div>
      </details>

      <section>
        <div className="mb-2 flex items-center justify-between gap-1">
          <h2 className="text-xs font-semibold text-muted">Дайджесты</h2>
          <div className="flex items-center gap-1">
          <span
            title={
              contextStale
                ? "Данные устарели: последнее обновление " +
                  (lastUpdate ? relAge(lastUpdate, now) : "неизвестно") +
                  ". Нажмите ⟳, чтобы собрать заново."
                : wsAlive
                  ? "Данные (дайджесты/знания) свежие, обновление по WebSocket."
                  : "Данные свежие, но WebSocket-соединение временно прервано — обновление идёт опросом."
            }
            className={
              "h-2 w-2 rounded-full shrink-0 cursor-help " +
              (contextStale
                ? "bg-rose-400"
                : wsAlive
                  ? "bg-emerald-400"
                  : "bg-amber-400")
            }
          />
          <span className="text-[0.75rem] text-muted tabular-nums whitespace-nowrap">
            {lastUpdate ? relAge(lastUpdate, now) : "…"}
          </span>
          <button
            onClick={async () => {
              setHarvesting(true);
              setHarvestNote(null);
              try {
                await runHarvest();
              } catch {
                setHarvestNote("нет соединения");
                setHarvesting(false);
              }
            }}
            disabled={harvesting}
            title="Собрать дайджесты и знания заново"
            className="ml-1 text-base hover:text-accent-2 transition-colors disabled:opacity-40"
          >
            {harvesting ? "…" : "⟳"}
          </button>
        </div>
      </div>
      {harvestNote && <div className="text-xs text-muted">{harvestNote}</div>}

        <div className="space-y-1">
          {context.map((c) => (
            <button
              key={c.file}
              onClick={() => openDoc(c)}
              className={`w-full text-left px-2.5 py-2 rounded-lg border text-sm transition-colors ${
                open?.file === c.file
                  ? "border-accent bg-panel-2"
                  : "border-edge bg-surface/50 hover:border-accent-2/40"
              }`}
            >
              <div className="truncate">
                {c.title ?? c.file.replace(/\.md$/, "").replace(/-/g, " ")}
              </div>
              <div className="text-xs text-muted line-clamp-2">{c.body}</div>
            </button>
          ))}
          {context.length === 0 && (
            <div className="text-xs text-muted px-2">
              Пока нет дайджестов. Нажмите ⟳, чтобы собрать их.
            </div>
          )}
        </div>
        {open && (
          <div className="mt-2 rounded-lg border border-edge bg-surface p-2 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
            {content || "…"}
          </div>
        )}
      </section>
      </div>}
      </div>
      <div className="nav-footer">
        {themeButton}
        {!collapsed && !pins.includes("settings") && <button className="nav-tool flex-1 gap-2 text-xs" onClick={() => onOpenPage("settings")}>
          <Icon name="settings" size={16} />Подключения
        </button>}
        <button className="nav-tool" onClick={() => narrow ? setMobileOpen(v => !v) : setDesktopCollapsed(v => !v)}
          title={collapsed ? "Развернуть панель контекста" : "Свернуть панель контекста"}
          aria-label={collapsed ? "Развернуть панель контекста" : "Свернуть панель контекста"}>
          <Icon name={collapsed ? "expand" : "collapse"} />
        </button>
      </div>
    </aside>
    </>
  );
}
