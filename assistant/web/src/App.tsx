import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import SearchPage, { type SearchSnapshot } from "./components/SearchPage";
import SectionsPage from "./components/SectionsPage";
import { sections, ids, pageFor, loadPins, pinsKey, titles as PAGE_TITLES, type PageId, type SectionId } from "./sections";
import "./sections.css";
export type { PageId } from "./sections";
export { PAGE_TITLES };
import { useTaskNotifications } from "./hooks/useTaskNotifications";
import { useChiefAttention } from "./hooks/useChiefAttention";
import { useRadarAttention } from "./hooks/useRadarAttention";
import PhotoLightbox from "./components/Lightbox";
import MarkdownFullscreen from "./components/MarkdownFullscreen";
import DeckFullscreen from "./components/DeckFullscreen";
import TextViewer from "./components/TextViewer";
import StaleBundleBanner from "./components/StaleBundleBanner";
import { Icon } from "./ui/Icon";
import { useVisiblePoll } from "./hooks/useVisiblePoll";
import { useLiveTasks, type SyncState } from "./hooks/useLiveTasks";
import { getAttentionCount, getCommitmentsCount, getInboxCount } from "./api";
import type { InboxSnapshot } from "./components/InboxPage";
import { OPEN_TASK_EVENT } from "./components/Markdown";
import CommandPalette from "./components/CommandPalette";
import HomePage, { type HomeSnapshot } from "./components/HomePage";
import { beginDirectTaskOpen, beginTaskOpen, cancelTaskOpen, installTaskOpenMetrics,
  type TaskOpenSource } from "./taskOpenMetrics";

const DutyPage = lazy(() => import("./components/DutyPage"));
const TaskDetailPanel = lazy(() => import("./components/TaskDetailPanel"));
const SettingsPanel = lazy(() => import("./components/SettingsPanel"));
const DiagnosticsPanel = lazy(() => import("./components/DiagnosticsPanel"));
const KnowledgeWindow = lazy(() => import("./components/KnowledgeWindow"));
const DocsPage = lazy(() => import("./components/DocsPage"));
const AgentsPanel = lazy(() => import("./components/AgentsPanel"));
const ComputePanel = lazy(() => import("./components/ComputePanel"));
const SkillsPanel = lazy(() => import("./components/SkillsPanel"));
const ConnectorsPage = lazy(() => import("./components/ConnectorsPage"));
const DigestsPanel = lazy(() => import("./components/DigestsPanel"));
const RadarPanel = lazy(() => import("./components/RadarPanel"));
const AttentionCenter = lazy(() => import("./components/AttentionCenter"));
const CommitmentsPage = lazy(() => import("./components/CommitmentsPage"));
const InboxPage = lazy(() => import("./components/InboxPage"));
const OptimizationPanel = lazy(() => import("./components/OptimizationPanel"));
const ChiefOfStaffPage = lazy(() => import("./components/ChiefOfStaffPage"));
const MeetingsPage = lazy(() => import("./components/MeetingsPage"));
const DayPlanPage = lazy(() => import("./components/DayPlanPage"));
const LearningWindow = lazy(() => import("./components/LearningWindow"));
const ContactsPanel = lazy(() => import("./components/ContactsPanel"));
const ExternalAgentsPage = lazy(() => import("./components/ExternalAgentsPage"));
const GoalsPage = lazy(() => import("./components/GoalsPage"));

/** Ключи localStorage для ширины/свёрнутости колонки «список задач» (T036). */
const BOARD_W_KEY = "assistant.boardWidth";
const BOARD_COLLAPSED_KEY = "assistant.boardCollapsed";
/** Недавно открытые задачи (фаза B4): id сверху вниз, максимум 8. */
const RECENT_KEY = "assistant.recentTasks";

/** Запомнить задачу в «Недавних» (наверх, без дублей, максимум 8). */
function pushRecent(id: string) {
  try {
    const prev: string[] = JSON.parse(localStorage.getItem(RECENT_KEY) || "[]");
    const next = [id, ...prev.filter((x) => x !== id)].slice(0, 8);
    localStorage.setItem(RECENT_KEY, JSON.stringify(next));
  } catch {
    /* localStorage недоступен — список недавних не запомнится */
  }
}
/** Колонка списка в свёрнутом виде — узкая полоска с кнопкой разворота. */
const COLLAPSED_W = 56;
const MIN_W = 320;
const MAX_W = 720;

function loadBoardWidth(): number {
  try {
    const v = Number(localStorage.getItem(BOARD_W_KEY));
    return Number.isFinite(v) && v >= MIN_W && v <= MAX_W ? v : 420;
  } catch {
    return 420;
  }
}

function readRoute() {
  const params = new URLSearchParams(location.search);
  const requested = params.get("page") ?? params.get("window");
  // Keep bookmarks to the message checker from earlier skill cards working.
  const name = requested==="skills" && params.has("skill") && params.has("post") ? "inbox" : requested;
  const query = params.get("q") ?? "";
  const page: PageId | null = query ? "search" :
    name && name !== "tasks" && Object.hasOwn(PAGE_TITLES, name) ? name as PageId :
    !name && !params.get("task") ? "home" : null;
  return { page, query, task: params.get("task") };
}

export default function App() {
  const [route] = useState(readRoute);
  const [sync, setSync] = useState<SyncState>("loading");
  const tasks = useLiveTasks(setSync);
  const [pendingTask, setPendingTask] = useState(route.task);
  const [selected, setSelected] = useState<string | null>(null);
  // Активная страница-раздел (null = обычный вид: список задач + чат задачи)
  const [page, setPage] = useState<PageId | null>(route.page);
  const view = useRef({ selected, page });
  view.current = { selected, page };
  useLayoutEffect(() => installTaskOpenMetrics(), []);
  // Начальный запрос страницы поиска (?q=; сам поиск открывается пунктом меню)
  const [searchSeed, setSearchSeed] = useState(route.query);
  const homeSnapshot = useRef<HomeSnapshot | null>(null);
  const searchSnapshot = useRef<SearchSnapshot | null>(null);
  const [pins, setPins] = useState(loadPins);
  const [compose, setCompose] = useState(false);
  const changePins = (next: SectionId[]) => {
    setPins(next);
    try { localStorage.setItem(pinsKey, JSON.stringify(next)); } catch { /* доступно в этой вкладке */ }
  };
  const [origin, setOrigin] = useState<PageId | null>(() => history.state?.origin ?? null);
  const newTask = () => { closeTask(); openPage("home"); setCompose(true); };
  useTaskNotifications(tasks);
  // Редизайн реестра (апрув 20.11): живой счётчик дел, ждущих решения,
  // WS-события реестра + звук/тост при новом деле.
  const chief = useChiefAttention();
  // Радар (ревью T1502, F001): немедленный тост urgent-сигнала по WS.
  const radarAlert = useRadarAttention();

  const [attentionCount, setAttentionCount] = useState(0);
  const [overdueCount, setOverdueCount] = useState(0);
  const [inboxCount, setInboxCount] = useState(0);
  const inboxSnapshot = useRef<InboxSnapshot | null>(null);
  useVisiblePoll(getAttentionCount, c => setAttentionCount(c.pending), 60_000);
  useVisiblePoll(getCommitmentsCount, c => setOverdueCount(c.overdue), 60_000);
  useVisiblePoll(getInboxCount, c => {
    // Открытая очередь считает строки по своему снимку, включая локальное
    // отложение. Ответ более раннего фонового запроса не должен его затереть.
    if (view.current.page !== "inbox" || !inboxSnapshot.current) setInboxCount(c.new);
  }, 60_000);

  // Command Palette (Этап 10, T522): Cmd/Ctrl+K открывает палитру команд;
  // раньше это сочетание вело сразу на страницу поиска — поиск остался
  // первым пунктом палитры, плюс добавились все разделы и действия.
  const [paletteOpen, setPaletteOpen] = useState(false);
  const closeTask = useCallback(() => {
    setPendingTask(null);
    cancelTaskOpen();
    view.current = { ...view.current, selected: null };
    setSelected(null);
  }, []);
  const openPage = useCallback((next: PageId | null) => {
    cancelTaskOpen();
    view.current = { ...view.current, page: next };
    setPage(next);
    if (next !== "home") setCompose(false);
  }, []);
  const closePage = useCallback(() => {
    if (view.current.selected && view.current.page !== null) beginTaskOpen(view.current.selected, "navigation");
    view.current = { ...view.current, page: null };
    setPage(null);
  }, []);
  const openTask = useCallback((id: string, source: TaskOpenSource = "navigation") => {
    if (view.current.selected === id && view.current.page === null) return;
    beginTaskOpen(id, source);
    setPendingTask(null);
    view.current = { selected: id, page: null };
    pushRecent(id);
    setCompose(false);
    setSelected(id);
    setPage(null);
  }, []);
  const openFromList = useCallback((id: string) => openTask(id, "list"), [openTask]);
  const openFromSearch = useCallback((id: string) => openTask(id, "search"), [openTask]);
  const openCreated = useCallback((id: string) => openTask(id, "created"), [openTask]);

  // Ссылка остаётся пригодной после перехода в другой раздел и перезагрузки.
  // Состояние задачи за страницей восстанавливаем при возврате браузером.
  useEffect(() => {
    const restore = () => {
      const next = readRoute();
      cancelTaskOpen();
      const task = next.task || null;
      if (task && !next.page) beginTaskOpen(task, "navigation");
      setPendingTask(null);
      setOrigin(history.state?.origin ?? null);
      setCompose(false);
      setPage(next.page);
      setSelected(task);
      setSearchSeed(next.query);
      setPaletteOpen(false);
    };
    window.addEventListener("popstate", restore);
    return () => window.removeEventListener("popstate", restore);
  }, []);

  // Cmd/Ctrl+K — палитра команд (Этап 10, T522; ранее — сразу поиск T407 §18).
  // Esc вне полей ввода закрывает открытую задачу (возврат к списку).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      if ((e.metaKey || e.ctrlKey) && (e.code === "KeyK" || e.key.toLowerCase() === "k")) {
        e.preventDefault();
        setPaletteOpen(true);
        return;
      }
      if (e.key === "Escape" && !paletteOpen) {
        const t = e.target as HTMLElement | null;
        const typing =
          t &&
          (t.tagName === "INPUT" ||
            t.tagName === "TEXTAREA" ||
            t.tagName === "SELECT" ||
            t.isContentEditable);
        if (!typing && !document.querySelector('[role="dialog"][aria-modal="true"]')) {
          if (view.current.page) closePage();
          else if (view.current.selected) closeTask();
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [paletteOpen, closeTask, closePage]);

  // Датированную задачу можно запросить напрямую. Старые произвольные
  // идентификаторы сначала сверяем со списком.
  useEffect(() => {
    const current = readRoute();
    const query = page === "search" ? searchSeed : "";
    const task = selected || pendingTask;
    if (page === current.page && task === current.task && query === current.query) return;
    const url = new URL(location.href);
    if (task !== current.task || page) url.searchParams.delete("thread");
    if (page !== "inbox") {
      url.searchParams.delete("item");
      if (current.page === "inbox") {
        url.searchParams.delete("scope");
        url.searchParams.delete("settings");
      }
    }
    if (current.page === "connectors" && page !== "connectors") {
      for (const name of ["block", "blockVersion", "view", "example", "workspace", "browserExample"]) url.searchParams.delete(name);
    }
    if (current.page === "skills" && page !== "skills") {
      for (const name of ["block", "blockVersion"]) url.searchParams.delete(name);
    }
    for (const name of ["page", "window", "q", "task", "bt"]) url.searchParams.delete(name);
    if (page) url.searchParams.set("page", page);
    else if (!task) url.searchParams.set("page", "tasks");
    if (query) url.searchParams.set("q", query);
    if (task) url.searchParams.set("task", task);
    if (page === "search" && current.page === "search" && task === current.task) {
      window.history.replaceState(history.state, "", url);
      return;
    }
    const from = current.page === "sections" || (!page && task &&
      (current.page === "search" || current.page === "home" || current.page === "agents" || current.page === "duty")) ? current.page : null;
    setOrigin(from);
    window.history.pushState({ origin: from }, "", url);
  }, [page, selected, pendingTask, searchSeed]);
  const directTracked = useRef(false);
  useEffect(() => {
    if (pendingTask && !page && !directTracked.current) {
      directTracked.current = true;
      beginDirectTaskOpen(pendingTask);
    }
  }, [pendingTask, page]);
  useEffect(() => {
    if (!pendingTask) return;
    const standardId = /^\d{4}-\d{2}-\d{2}-T\d+$/.test(pendingTask);
    if (standardId || tasks.some((t) => t.id === pendingTask)) {
      pushRecent(pendingTask);
      view.current = { ...view.current, selected: pendingTask };
      setSelected(pendingTask);
      setPendingTask(null);
    }
  }, [pendingTask, tasks]);

  // Перекрёстные ссылки на задачи в маркдауне (T826): клик по id
  // (2026-11-12-T720) в заметках/результате открывает задачу без
  // перезагрузки страницы; страницу-раздел закрываем (как из поиска).
  useEffect(() => {
    const onOpenTask = (e: Event) => {
      const id = (e as CustomEvent).detail?.id;
      if (typeof id !== "string" || !id) return;
      openTask(id);
    };
    window.addEventListener(OPEN_TASK_EVENT, onOpenTask);
    return () => window.removeEventListener(OPEN_TASK_EVENT, onOpenTask);
  }, [openTask]);

  // --- колонка «список задач»: ширина и свёрнутость (запоминаются, T036) ---
  const [boardW, setBoardW] = useState(loadBoardWidth);
  const [boardCollapsed, setBoardCollapsed] = useState(
    () => localStorage.getItem(BOARD_COLLAPSED_KEY) === "1",
  );
  useEffect(() => {
    try {
      localStorage.setItem(BOARD_W_KEY, String(boardW));
    } catch {
      /* localStorage недоступен — настройка не запомнится, не мешаем работе */
    }
  }, [boardW]);
  useEffect(() => {
    try {
      localStorage.setItem(BOARD_COLLAPSED_KEY, boardCollapsed ? "1" : "0");
    } catch {
      /* см. выше */
    }
  }, [boardCollapsed]);

  /** Активный драг-хендл: стартовая ширина и X мыши при захвате границы. */
  const drag = useRef<{ startX: number; startW: number } | null>(null);
  const onDividerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 || (e.target as HTMLElement).closest("button")) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    // при захвате из свёрнутого состояния стартуем с удобной ширины
    drag.current = { startX: e.clientX, startW: boardCollapsed ? MIN_W : boardW };
    setBoardCollapsed(false);
  };
  const onDividerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    if (!d) return;
    const w = Math.min(MAX_W, Math.max(MIN_W, d.startW + (e.clientX - d.startX)));
    setBoardW(w);
  };
  const onDividerUp = () => {
    drag.current = null;
  };

  const backTitle = origin === "duty" ? "К дежурству" : origin === "agents" ? "К агентам" : origin === "search" ? "К поиску" : origin === "sections" ? "Все разделы"
    : origin === "home" ? "На главную" : page && selected ? "К задаче" : "К задачам";
  const selectedTask = selected ? tasks.find(t => t.id === selected) : null;
  const title = page ? PAGE_TITLES[page] : selectedTask?.title || "Задачи";
  useEffect(() => { document.title = title + " · Ассистент"; }, [title]);

  return (
    <>
      <PhotoLightbox />
      <MarkdownFullscreen />
      <DeckFullscreen />
      <TextViewer />
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        onOpenPage={(p: PageId | null) => {
          if (p === null) closeTask();
          if (p === "search") setSearchSeed("");
          openPage(p);
        }}
        onSearchQuery={(q: string) => {
          setSearchSeed(q);
          openPage("search");
        }}
        hasSelectedTask={selected !== null}
        onNewTask={newTask}
        onCloseTask={closeTask}
      />

      <div className="flex h-dvh flex-col overflow-hidden">
        <header className="app-header flex shrink-0 items-center gap-3 border-b border-edge bg-panel">
          <button onClick={() => openPage("home")} aria-label="Главная" title="Главная"
            className="app-brand flex shrink-0 items-center gap-2.5 font-semibold tracking-tight">
            <img alt="" src="/assistant-mark.svg" width="30" height="30" />
            <span className="hidden md:inline">Личный ассистент</span>
          </button>
          {(page || selected) && (page !== "home" || selected || origin) && (
            <button className="app-back flex min-w-0 items-center gap-2 text-sm text-muted hover:text-text"
              onClick={origin ? () => history.back() : page ? closePage : closeTask}
              title={backTitle} aria-label={backTitle}>
              <Icon name="back" size={17} />
              <span className="hidden truncate lg:inline">{backTitle}</span>
            </button>
          )}
          <button onClick={() => setPaletteOpen(true)} className="app-search" aria-label="Поиск и команды" title="Поиск и команды (⌘K или Ctrl+K)">
            <Icon name="search" size={17} />
            <span className="truncate">Поиск и команды</span>
            <kbd className="ml-auto rounded border border-edge bg-panel px-1.5 text-xs">{/Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K"}</kbd>
          </button>
          <div className="ml-auto flex shrink-0 items-center gap-1.5">
            {attentionCount > 0 && (
              <button onClick={() => openPage("attention")} className="app-counter text-warn"
                title="Ждут решения" aria-label={`Ждут решения · ${attentionCount}`}>
                <Icon name="attention" /> {attentionCount}
              </button>
            )}
            {overdueCount > 0 && (
              <button onClick={() => openPage("commitments")} className="app-counter text-bad"
                title="Просроченные обязательства" aria-label={`Просроченные обязательства · ${overdueCount}`}>
                <Icon name="commitments" /> {overdueCount}
              </button>
            )}
            <button onClick={() => openPage("inbox")} className="app-counter text-accent-2"
              title={`Входящие · новых записей ${inboxCount}`} aria-label={`Входящие · новых записей ${inboxCount}`}>
              <Icon name="inbox" size={19} /> {inboxCount > 0 && inboxCount}
            </button>
            {(page !== "home" || !compose) && (
              <button onClick={newTask}
                className="app-primary ml-1 flex h-9 items-center gap-1.5 rounded-lg px-3 text-sm font-medium"
                title="Новая задача" aria-label="Новая задача">
                <Icon name="plus" size={17} /><span className="hidden sm:inline">Новая задача</span>
              </button>
            )}
          </div>
        </header>

        <div className="flex min-h-0 flex-1 items-stretch overflow-hidden">
        <div className="flex shrink-0 items-stretch">
          <ContextSidebar
            pins={pins}
            attentionCount={attentionCount}
            overdueCount={overdueCount}
            page={page}
            inboxCount={inboxCount}
            tasks={tasks}
            selected={selected}
            chiefAttention={chief.pending}
            onOpenTask={openTask}
            onOpenPage={(w) => {
              if (w === null) {
                closeTask();
                openPage(null);
              } else {
                openPage(w);
              }
            }}
          />
        </div>
        {page ? (
          /* Страница-раздел занимает ВСЁ поле справа от сайдбара (T407v4):
              настройки/скилы/знания/диагностика/поиск — не попапы, а страницы */
          <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
            {page !== "sections" && page !== "duty" && <nav className="section-tabs" aria-label="Смежные разделы">
              {ids.filter(id => sections[id].group === sections[page].group).map(id =>
                <button key={id} aria-current={id === page ? "page" : undefined} onClick={() => {
                  if (id === "tasks") closeTask();
                  openPage(pageFor(id));
                }}>{sections[id].label}</button>)}
            </nav>}
            <div className="min-h-0 flex-1 overflow-hidden">
            <Suspense fallback={<div role="status" className="p-5 text-sm text-muted">Загружаю раздел…</div>}>
            {page === "sections" && <SectionsPage pins={pins} onPins={changePins} navigate={next => {
              if (!next) closeTask();
              openPage(next);
            }} />}
            {page === "home" && (
              <HomePage
                snapshot={homeSnapshot}
                sync={sync}
                compose={compose}
                onCompose={setCompose}
                onOpenPage={openPage}
                tasks={tasks}
                onOpenTask={openTask}
                onOpenTasks={() => { closeTask(); openPage(null); }}
                onCreated={openCreated}
              />
            )}
            {page === "duty" && <DutyPage tasks={tasks} onOpenTask={openTask} />}
            {page === "agents" && (
              <AgentsPanel tasks={tasks} onOpenTask={openTask} onClose={closePage} onOpenDiagnostics={() => openPage("diagnostics")} />
            )}
            {page === "settings" && <SettingsPanel onClose={closePage} />}
            {page === "diagnostics" && <DiagnosticsPanel onClose={closePage} onOpenTask={openTask} onOpenGoals={() => openPage("goals")} />}
            {page === "goals" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю цели…</div>}>
                <GoalsPage onOpenTask={openTask} />
              </Suspense>
            )}
            {page === "clone" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю дела…</div>}>
                <ChiefOfStaffPage onClose={closePage} onOpenTask={openTask} onOpenGoals={() => openPage("goals")} chiefSignal={chief.signal} />
              </Suspense>
            )}
            {page === "digests" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю дайджесты…</div>}>
                <DigestsPanel onClose={closePage} />
              </Suspense>
            )}
            {page === "attention" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю центр…</div>}>
                <AttentionCenter onClose={closePage} onOpenTask={openTask} />
              </Suspense>
            )}
            {page === "radar" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю радар…</div>}>
                <RadarPanel onClose={closePage} />
              </Suspense>
            )}
            {page === "optimization" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю оптимизацию…</div>}>
                <OptimizationPanel onClose={closePage} onOpenTask={openTask} />
              </Suspense>
            )}
            {page === "knowledge" && <KnowledgeWindow onClose={closePage} />}
            {page === "skills" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю скилы…</div>}>
                <SkillsPanel onClose={closePage} tasks={tasks} />
              </Suspense>
            )}
            {page === "connectors" && <ConnectorsPage onClose={closePage} />}
            {page === "docs" && <DocsPage onClose={closePage} />}
            {page === "learning" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю правила…</div>}>
                <LearningWindow onClose={closePage} />
              </Suspense>
            )}
            {page === "dayplan" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю план дня…</div>}>
                <DayPlanPage onClose={closePage} />
              </Suspense>
            )}
            {page === "contacts" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю контакты…</div>}>
                <ContactsPanel onClose={closePage} />
              </Suspense>
            )}
            {page === "commitments" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю обязательства…</div>}>
                <CommitmentsPage onClose={closePage} />
              </Suspense>
            )}
            {page === "inbox" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю входящие…</div>}>
                <InboxPage onClose={closePage} onCount={setInboxCount} snapshot={inboxSnapshot} />
              </Suspense>
            )}
            {page === "external" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю внешних исполнителей…</div>}>
                <ExternalAgentsPage onClose={closePage} />
              </Suspense>
            )}
            {page === "compute" && <ComputePanel onClose={closePage} />}
            {page === "meetings" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю встречи…</div>}>
                <MeetingsPage onClose={closePage} />
              </Suspense>
            )}
            {page === "search" && (
              <SearchPage
                seed={searchSeed}
                onQuery={setSearchSeed}
                snapshot={searchSnapshot}
                tasks={tasks}
                onOpenTask={openFromSearch}
                onClose={closePage}
              />
            )}
            </Suspense>
            </div>
          </main>
        ) : (
          <>
        <div
          className={
            "board-pane flex min-w-0 flex-col overflow-hidden " +
            (selected ? "shrink-0 max-md:hidden" : "flex-1")
          }
          data-collapsed={!!selected && boardCollapsed}
          style={selected ? { width: boardCollapsed ? COLLAPSED_W : boardW, maxWidth: "min(48%, calc(100% - 360px))" } : undefined}
        >
          {selected && boardCollapsed && (
            <button onClick={() => setBoardCollapsed(false)} className="mx-auto my-3 flex h-9 w-9 items-center justify-center rounded-lg text-muted hover:bg-panel-2"
              title="Показать список задач" aria-label="Показать список задач"><Icon name="tasks" /></button>
          )}
          {sync === "error" && (
            <div role="alert" className="flex flex-wrap items-center justify-between gap-2 bg-warn/10 px-4 py-2 text-sm text-warn">
              {tasks.length ? "Не удалось обновить задачи. Показаны последние данные." : "Не удалось загрузить задачи."}
              <button className="underline" onClick={() => window.dispatchEvent(new Event("assistant:refresh-tasks"))}>Повторить</button>
            </div>
          )}
          <TaskBoard tasks={tasks} selected={selected} onSelect={openFromList} sync={sync} />
          {!selected && <Composer onCreated={openCreated} />}
        </div>
        {selected && (
          <>
            <div
              role="separator"
              aria-orientation="vertical"
              aria-label="Изменить ширину списка задач"
              title="Перетащите, чтобы менять ширину; клик — свернуть/развернуть"
              className="relative shrink-0 w-3 cursor-col-resize group touch-none hidden md:block"
              onPointerDown={onDividerDown}
              onPointerMove={onDividerMove}
              onPointerUp={onDividerUp}
              onPointerCancel={onDividerUp}
            >
              <div className="absolute inset-y-0 left-1/2 -translate-x-1/2 w-px bg-edge transition-colors group-hover:bg-accent/60" />
              <button
                onClick={() => setBoardCollapsed((c) => !c)}
                title={boardCollapsed ? "Развернуть список задач" : "Свернуть список задач в узкую полоску"}
                className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 h-6 rounded-full bg-panel-2 border border-edge text-[0.6875rem] leading-none text-muted hover:text-fg hover:border-accent/60 z-10 flex items-center justify-center"
                style={{ width: 18, padding: 0 }}
              >
                {boardCollapsed ? "»" : "«"}
              </button>
            </div>
            <div key={selected} className="flex flex-col overflow-hidden min-w-0 flex-1">
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Открываю задачу…</div>}>
              <TaskDetailPanel
                taskId={selected}
                tasks={tasks}
                onSelect={openTask}
                onClose={closeTask}
                renderComposer={(status) => (
                  <Composer onCreated={openCreated} taskId={selected} taskStatus={status} />
                )}
              />
              </Suspense>
            </div>
          </>
        )}
           </>
        )}
        {/* Редизайн реестра (апрув 20.11): всплывающая карточка о деле,
            готовом к решению владельца. Клик открывает «Мои дела». */}
        {/* T2879: плашка устаревшего бандла — открытая вкладка рисует новые
           заметки старым кодом после пересборки фронта. */}
        <StaleBundleBanner />
        {chief.notice && page !== "clone" && (
          <div
            role="alert"
            className="fixed bottom-4 right-4 z-50 w-80 rounded-xl border border-edge bg-panel p-4 shadow-lg"
          >
            <div className="flex items-start justify-between gap-2">
              <p className="text-sm font-semibold">⏳ Дело готово к вашему решению</p>
              <button
                onClick={chief.dismissNotice}
                aria-label="Скрыть"
                className="shrink-0 text-xs text-muted hover:text-text"
              >
                ✕
              </button>
            </div>
            <p className="mt-1 truncate text-sm">{chief.notice.title}</p>
            <button
              className="mt-3 rounded-lg border border-edge px-3 py-2 text-sm hover:bg-panel-2"
              onClick={() => {
                chief.dismissNotice();
                openPage("clone");
              }}
            >
              Открыть «Мои дела»
            </button>
          </div>
        )}
        {/* Радар (ревью T1502, F001): немедленный тост срочного сигнала —
            WS radar:signal, только urgent; остальные ждут на странице «Радар». */}
        {radarAlert.notice && page !== "clone" && (
          <div
            role="alert"
            className="fixed bottom-4 left-4 z-50 w-80 rounded-xl border border-edge bg-panel p-4 shadow-lg"
          >
            <div className="flex items-start justify-between gap-2">
              <p className="text-sm font-semibold">🚨 Радар: срочный сигнал</p>
              <button
                onClick={radarAlert.dismissNotice}
                aria-label="Скрыть"
                className="shrink-0 text-xs text-muted hover:text-text"
              >
                ✕
              </button>
            </div>
            <p className="mt-1 truncate text-sm">{radarAlert.notice.title}</p>
            {radarAlert.notice.evidence && (
              <p className="mt-1 truncate text-xs text-muted">{radarAlert.notice.evidence}</p>
            )}
            <button
              className="mt-3 rounded-lg border border-edge px-3 py-2 text-sm hover:bg-panel-2"
              onClick={() => {
                radarAlert.dismissNotice();
                openPage("radar");
              }}
            >
              Открыть «Радар»
            </button>
          </div>
        )}
        </div>
      </div>
    </>
  );
}
