import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import TaskDetailPanel from "./components/TaskDetailPanel";
import SettingsPanel from "./components/SettingsPanel";
import DiagnosticsPanel from "./components/DiagnosticsPanel";
import KnowledgeWindow from "./components/KnowledgeWindow";
import SearchPage from "./components/SearchPage";
import DocsPage from "./components/DocsPage";
import { useTaskNotifications } from "./hooks/useTaskNotifications";
import { useChiefAttention } from "./hooks/useChiefAttention";
import { useRadarAttention } from "./hooks/useRadarAttention";
import PhotoLightbox from "./components/Lightbox";
import StaleBundleBanner from "./components/StaleBundleBanner";
import { useLiveTasks } from "./hooks/useLiveTasks";
import { getAttentionCount, getCommitmentsCount, getInboxCount } from "./api";
import { OPEN_TASK_EVENT } from "./components/Markdown";
import CommandPalette from "./components/CommandPalette";
import HomePage from "./components/HomePage";
import AgentsPanel from "./components/AgentsPanel";
import ComputePanel from "./components/ComputePanel";
import { shortTaskNo } from "./components/TaskCard";
import { beginDirectTaskOpen, beginTaskOpen, cancelTaskOpen, installTaskOpenMetrics,
  type TaskOpenSource } from "./taskOpenMetrics";

const SkillsPanel = lazy(() => import("./components/SkillsPanel"));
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

/** Разделы, открываемые ПОЛНЫМИ СТРАНИЦАМИ (T407v4, уточнение владельца
 *  16:38: «настройки — не всплывающее окно, а полностью страница на всю
 *  площадь браузера», «поиск — как в Google»). Раньше это были модальные
 *  окна-оверлеи поверх списка задач. «home»/«agents» (T967, фазы B/C):
 *  главная «Чем займёмся?» и раздел агентов. */
export type PageId =
  | "home"
  | "agents"
  | "settings"
  | "clone"
  | "diagnostics"
  | "knowledge"
  | "skills"
  | "digests"
  | "radar"
  | "attention"
  | "optimization"
  | "search"
  | "docs"
  | "meetings"
  | "learning"
  | "dayplan"
  | "contacts"
  | "commitments"
  | "goals"
  | "inbox"
  | "external"
  | "compute";

/** Заголовки страниц для хлебных крошках шапки (фаза B1). */
export const PAGE_TITLES: Record<PageId, string> = {
  home: "Главная",
  agents: "Агенты",
  settings: "Подключения",
  clone: "Мои дела",
  diagnostics: "Диагностика",
  knowledge: "Знания",
  skills: "Скилы",
  digests: "Дайджесты",
  radar: "Радар",
  attention: "Нужен ты",
  optimization: "Оптимизация",
  search: "Поиск",
  docs: "Документация",
  meetings: "Встречи",
  learning: "Чему я научился",
  dayplan: "План дня",
  contacts: "Контакты",
  commitments: "Обязательства",
  goals: "Цели",
  inbox: "Inbox",
  external: "Внешние исполнители",
  compute: "Компьютеры",
};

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

export default function App() {
  const tasks = useLiveTasks();
  const [selected, setSelected] = useState<string | null>(null);
  // Активная страница-раздел (null = обычный вид: список задач + чат задачи)
  const [page, setPage] = useState<PageId | null>(null);
  const view = useRef({ selected, page });
  view.current = { selected, page };
  useLayoutEffect(() => installTaskOpenMetrics(), []);
  // Начальный запрос страницы поиска (?q=; сам поиск открывается пунктом меню)
  const [searchSeed, setSearchSeed] = useState("");
  useTaskNotifications(tasks);
  // Редизайн реестра (апрув 20.11): живой счётчик дел, ждущих решения,
  // WS-события реестра + звук/тост при новом деле.
  const chief = useChiefAttention();
  // Радар (ревью T1502, F001): немедленный тост urgent-сигнала по WS.
  const radarAlert = useRadarAttention();

  // Центр «Нужен ты» (промпт 09/30): глобальный счётчик дел, ждущих решения.
  const [attentionCount, setAttentionCount] = useState(0);
  useEffect(() => {
    let closed = false;
    const load = () => {
      getAttentionCount()
        .then((c) => { if (!closed) setAttentionCount(c.pending); })
        .catch(() => {});
    };
    load();
    const iv = window.setInterval(load, 60_000);
    return () => { closed = true; window.clearInterval(iv); };
  }, []);

  // Диспетчер обязательств (промпт 07/30): счётчик просрочки для бейджа.
  const [overdueCount, setOverdueCount] = useState(0);
  useEffect(() => {
    let closed = false;
    const load = () => {
      getCommitmentsCount()
        .then((c) => { if (!closed) setOverdueCount(c.overdue); })
        .catch(() => {});
    };
    load();
    const iv = window.setInterval(load, 60_000);
    return () => { closed = true; window.clearInterval(iv); };
  }, []);

  // Универсальный Inbox (промпт 08/30): счётчик новых/неясных для бейджа.
  const [inboxCount, setInboxCount] = useState(0);
  useEffect(() => {
    let closed = false;
    const load = () => {
      getInboxCount()
        .then((c) => { if (!closed) setInboxCount(c.new + c.unclassified); })
        .catch(() => {});
    };
    load();
    const iv = window.setInterval(load, 60_000);
    return () => { closed = true; window.clearInterval(iv); };
  }, []);

  // Command Palette (Этап 10, T522): Cmd/Ctrl+K открывает палитру команд;
  // раньше это сочетание вело сразу на страницу поиска — поиск остался
  // первым пунктом палитры, плюс добавились все разделы и действия.
  const [paletteOpen, setPaletteOpen] = useState(false);
  const closeTask = useCallback(() => {
    cancelTaskOpen();
    view.current = { ...view.current, selected: null };
    setSelected(null);
  }, []);
  const openPage = useCallback((next: PageId | null) => {
    cancelTaskOpen();
    view.current = { ...view.current, page: next };
    setPage(next);
  }, []);
  const closePage = useCallback(() => {
    if (view.current.selected && view.current.page !== null) beginTaskOpen(view.current.selected, "navigation");
    view.current = { ...view.current, page: null };
    setPage(null);
  }, []);
  const openTask = useCallback((id: string, source: TaskOpenSource = "navigation") => {
    if (view.current.selected === id && view.current.page === null) return;
    beginTaskOpen(id, source);
    view.current = { selected: id, page: null };
    pushRecent(id);
    setSelected(id);
    setPage(null);
  }, []);
  const openFromList = useCallback((id: string) => openTask(id, "list"), [openTask]);
  const openFromSearch = useCallback((id: string) => openTask(id, "search"), [openTask]);
  const openCreated = useCallback((id: string) => openTask(id, "created"), [openTask]);

  // Глубокие ссылки (T407): ?page=… и старый ?window=… открывают раздел
  // сразу после загрузки; ?q=<запрос> — страницу поиска с префильтром.
  useEffect(() => {
    const sp = new URLSearchParams(window.location.search);
    const w = sp.get("page") ?? sp.get("window");
    if (
      w === "home" ||
      w === "agents" ||
      w === "settings" ||
      w === "clone" ||
      w === "diagnostics" ||
      w === "knowledge" ||
      w === "skills" ||
      w === "search" ||
      w === "docs" ||
      w === "learning" ||
      w === "goals" ||
      w === "attention"
    ) {
      setPage(w as PageId);
    }
    const q = sp.get("q");
    if (q) {
      setSearchSeed(q);
      setPage("search");
    }
  }, []);

  // Cmd/Ctrl+K — палитра команд (Этап 10, T522; ранее — сразу поиск T407 §18).
  // Esc вне полей ввода закрывает открытую задачу (возврат к списку).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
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
        if (!typing) {
          closeTask();
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [paletteOpen, closeTask]);

  // Датированную задачу можно запросить напрямую. Старые произвольные
  // идентификаторы сначала сверяем со списком.
  const [pendingTask, setPendingTask] = useState(
    () => new URLSearchParams(window.location.search).get("task"),
  );
  const directTracked = useRef(false);
  useEffect(() => {
    if (pendingTask && !directTracked.current) {
      directTracked.current = true;
      beginDirectTaskOpen(pendingTask);
    }
  }, [pendingTask]);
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
    if (e.button !== 0) return;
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

  const selectedTask = tasks.find((t) => t.id === selected) ?? null;

  return (
    <>
      <PhotoLightbox />
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        onOpenPage={(p: PageId | null) => {
          if (p === "search") setSearchSeed("");
          openPage(p);
        }}
        onSearchQuery={(q: string) => {
          setSearchSeed(q);
          openPage("search");
        }}
        hasSelectedTask={selected !== null}
        onCloseTask={closeTask}
      />

      <div className="h-screen flex flex-col overflow-hidden">
        {/* Шапка приложения (фаза B1): хлебные крошки + главное действие */}
        <header className="flex h-10 shrink-0 items-center gap-3 border-b border-edge bg-panel px-3">
          <nav aria-label="Хлебные крошки" className="flex min-w-0 items-center gap-1.5 text-xs">
            <button
              onClick={() => openPage("home")}
              className={
                "rounded-md px-1.5 py-0.5 transition-colors " +
                (page === "home" && !selected
                  ? "bg-panel-2 font-medium text-text"
                  : "text-muted hover:text-text")
              }
              title="Главная — «Чем займёмся?»"
            >
              🏠
            </button>
            <span className="text-muted/60" aria-hidden="true">/</span>
            {page ? (
              <span className="truncate font-medium text-text">{PAGE_TITLES[page]}</span>
            ) : selectedTask ? (
              <>
                <span className="text-muted">Задачи</span>
                <span className="text-muted/60" aria-hidden="true">/</span>
                <span className="flex min-w-0 items-center gap-1.5 truncate">
                  <span className="font-mono text-muted">{shortTaskNo(selectedTask.id)}</span>
                  <span className="truncate font-medium text-text">
                    {selectedTask.title || "(без названия)"}
                  </span>
                </span>
              </>
            ) : (
              <span className="font-medium text-text">Задачи</span>
            )}
          </nav>
          <div className="ml-auto flex shrink-0 items-center gap-1.5">
            {/* T1087: кнопка есть и на главной — раньше с главной не было
                выхода в список задач, кроме ссылки в самом низу страницы */}
            {page && (
              <button
                onClick={closePage}
                className="rounded-md border border-edge px-2 py-0.5 text-xs text-muted hover:text-text hover:border-accent-2/50"
                title={page === "home" ? "Вернуться к списку задач" : "Закрыть раздел (Esc)"}
              >
                ✕ {page === "home" ? "К списку задач" : "Закрыть"}
              </button>
            )}
            {attentionCount > 0 && (
              <button
                onClick={() => openPage("attention")}
                className="rounded-md border border-amber-500/60 bg-amber-500/10 px-2 py-0.5 text-xs font-medium text-amber-600 hover:bg-amber-500/20"
                title={`Нужен ты: ждут решения — ${attentionCount}. Открыть центр`}
              >
                ⏳ {attentionCount}
              </button>
            )}
            {overdueCount > 0 && (
              <button
                onClick={() => openPage("commitments")}
                className="rounded-md border border-red-500/60 bg-red-500/10 px-2 py-0.5 text-xs font-medium text-red-500 hover:bg-red-500/20"
                title={`Обязательства: просрочено — ${overdueCount}. Открыть диспетчер`}
              >
                ⏰ {overdueCount}
              </button>
            )}
            {inboxCount > 0 && (
              <button
                onClick={() => openPage("inbox")}
                className="rounded-md border border-link/60 bg-link/10 px-2 py-0.5 text-xs font-medium text-link hover:bg-link/20"
                title={`Inbox: новых/неясных — ${inboxCount}. Открыть очередь`}
              >
                📥 {inboxCount}
              </button>
            )}
            {(!page || page !== "home") && (
              <button
                onClick={() => {
                  closeTask();
                  openPage("home");
                }}
                className="rounded-md border border-accent bg-accent/90 px-2 py-0.5 text-xs font-medium text-white hover:bg-accent"
                title="Новая задача — на главной"
              >
                ＋ Задача
              </button>
            )}
          </div>
        </header>

        <div className="flex min-h-0 flex-1 items-stretch overflow-hidden">
        {/* Мобильная версия (T038 + T030): сайдбар с поиском виден и на телефоне —
            по умолчанию свёрнут в полоску 44px (это состояние уже умеет
            ContextSidebar), разворачивается для поиска по задачам. Ресайз-граница
            по-прежнему только на широких экранах. */}
        <div className="flex items-stretch">
          <ContextSidebar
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
          <main className="min-w-0 flex-1 overflow-hidden">
            {page === "home" && (
              <HomePage
                tasks={tasks}
                onOpenTask={openTask}
                onOpenTasks={closePage}
                onCreated={openCreated}
              />
            )}
            {page === "agents" && (
              <AgentsPanel onClose={closePage} onOpenDiagnostics={() => openPage("diagnostics")} />
            )}
            {page === "settings" && <SettingsPanel onClose={closePage} />}
            {page === "diagnostics" && <DiagnosticsPanel onClose={closePage} onOpenTask={openTask} onOpenGoals={() => openPage("goals")} />}
            {page === "goals" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю цели…</div>}>
                <GoalsPage />
              </Suspense>
            )}
            {page === "clone" && (
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю дела…</div>}>
                <ChiefOfStaffPage onClose={closePage} onOpenTask={openTask} chiefSignal={chief.signal} />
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
              <Suspense fallback={<div role="status" className="p-4 text-sm text-muted">Загружаю Inbox…</div>}>
                <InboxPage onClose={closePage} />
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
                onOpenTask={openFromSearch}
                onClose={closePage}
              />
            )}
          </main>
        ) : (
          <>
        <div
          className={
            "flex flex-col overflow-hidden " +
            (selected ? "shrink-0 max-md:hidden" : "flex-1")
          }
          style={selected ? { width: boardCollapsed ? COLLAPSED_W : boardW, maxWidth: "100vw" } : undefined}
        >
          <TaskBoard tasks={tasks} selected={selected} onSelect={openFromList} />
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
              <TaskDetailPanel
                taskId={selected}
                tasks={tasks}
                onSelect={openTask}
                onClose={closeTask}
                renderComposer={(status) => (
                  <Composer onCreated={openCreated} taskId={selected} taskStatus={status} />
                )}
              />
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
