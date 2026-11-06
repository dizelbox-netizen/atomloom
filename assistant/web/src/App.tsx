import { useCallback, useEffect, useRef, useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import TaskDetailPanel from "./components/TaskDetailPanel";
import SettingsPanel from "./components/SettingsPanel";
import DiagnosticsPanel from "./components/DiagnosticsPanel";
import KnowledgeWindow from "./components/KnowledgeWindow";
import SkillsPanel from "./components/SkillsPanel";
import SearchPage from "./components/SearchPage";
import DocsPage from "./components/DocsPage";
import { useTaskNotifications } from "./hooks/useTaskNotifications";
import PhotoLightbox from "./components/Lightbox";
import { useLiveTasks } from "./hooks/useLiveTasks";

/** Разделы, открываемые ПОЛНЫМИ СТРАНИЦАМИ (T407v4, уточнение владельца
 *  16:38: «настройки — не всплывающее окно, а полностью страница на всю
 *  площадь браузера», «поиск — как в Google»). Раньше это были модальные
 *  окна-оверлеи поверх списка задач. */
export type PageId =
  | "settings"
  | "diagnostics"
  | "knowledge"
  | "skills"
  | "search"
  | "docs";

/** Ключи localStorage для ширины/свёрнутости колонки «список задач» (T036). */
const BOARD_W_KEY = "assistant.boardWidth";
const BOARD_COLLAPSED_KEY = "assistant.boardCollapsed";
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
  // Начальный запрос страницы поиска (?q=; сам поиск открывается пунктом меню)
  const [searchSeed, setSearchSeed] = useState("");
  useTaskNotifications(tasks);

  const closePage = useCallback(() => setPage(null), []);
  // Хит-задача на странице поиска: открыть задачу, страницу закрыть
  const openTaskFromSearch = useCallback((id: string) => {
    setSelected(id);
    setPage(null);
  }, []);

  // Глубокие ссылки (T407): ?page=… и старый ?window=… открывают раздел
  // сразу после загрузки; ?q=<запрос> — страницу поиска с префильтром.
  useEffect(() => {
    const sp = new URLSearchParams(window.location.search);
    const w = sp.get("page") ?? sp.get("window");
    if (
      w === "settings" ||
      w === "diagnostics" ||
      w === "knowledge" ||
      w === "skills" ||
      w === "search" ||
      w === "docs"
    ) {
      setPage(w);
    }
    const q = sp.get("q");
    if (q) {
      setSearchSeed(q);
      setPage("search");
    }
  }, []);

  // Cmd/Ctrl+K — открыть поиск (keyboard-first, T407 §18)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchSeed("");
        setPage("search");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // ?task=<id> открывает задачу, как только она подгружена
  const [pendingTask] = useState(
    () => new URLSearchParams(window.location.search).get("task"),
  );
  useEffect(() => {
    if (pendingTask && tasks.some((t) => t.id === pendingTask)) {
      setSelected(pendingTask);
    }
  }, [pendingTask, tasks]);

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

  // при постановке новой задачи она автоматически открывается как выбранная
  const onCreated = useCallback((id: string) => setSelected(id), []);

  return (
    <>
      <PhotoLightbox />

      <div className="h-screen flex items-stretch overflow-hidden">
        {/* Мобильная версия (T038 + T030): сайдбар с поиском виден и на телефоне —
            по умолчанию свёрнут в полоску 44px (это состояние уже умеет
            ContextSidebar), разворачивается для поиска по задачам. Ресайз-граница
            по-прежнему только на широких экранах. */}
        <div className="flex items-stretch">
          <ContextSidebar
            tasks={tasks}
            onOpenTask={setSelected}
            onOpenWindow={(w) => setPage(w)}
          />
        </div>
        {page ? (
          /* Страница-раздел занимает ВСЁ поле справа от сайдбара (T407v4):
             настройки/скилы/знания/диагностика/поиск — не попапы, а страницы */
          <main className="min-w-0 flex-1 overflow-hidden">
            {page === "settings" && <SettingsPanel onClose={closePage} />}
            {page === "diagnostics" && <DiagnosticsPanel onClose={closePage} />}
            {page === "knowledge" && <KnowledgeWindow onClose={closePage} />}
            {page === "skills" && <SkillsPanel onClose={closePage} tasks={tasks} />}
            {page === "docs" && <DocsPage onClose={closePage} />}
            {page === "search" && (
              <SearchPage
                seed={searchSeed}
                onOpenTask={openTaskFromSearch}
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
          <TaskBoard tasks={tasks} selected={selected} onSelect={setSelected} />
          {!selected && <Composer onCreated={onCreated} />}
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
                className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 h-6 rounded-full bg-panel-2 border border-edge text-[10px] leading-none text-muted hover:text-fg hover:border-accent/60 z-10 flex items-center justify-center"
                style={{ width: 18, padding: 0 }}
              >
                {boardCollapsed ? "»" : "«"}
              </button>
            </div>
            <div className="flex flex-col overflow-hidden min-w-0 flex-1">
              <TaskDetailPanel
                taskId={selected}
                tasks={tasks}
                onSelect={setSelected}
                onClose={() => setSelected(null)}
              />
              <Composer
                onCreated={onCreated}
                taskId={selected}
                taskStatus={tasks.find((t) => t.id === selected)?.status}
              />
            </div>
          </>
        )}
          </>
        )}
      </div>
    </>
  );
}
