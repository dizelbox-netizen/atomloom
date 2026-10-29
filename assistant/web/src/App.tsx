import { useCallback, useEffect, useRef, useState } from "react";
import TaskBoard from "./components/TaskBoard";
import Composer from "./components/Composer";
import ContextSidebar from "./components/ContextSidebar";
import TaskDetailPanel from "./components/TaskDetailPanel";
import SettingsPanel from "./components/SettingsPanel";
import DiagnosticsPanel from "./components/DiagnosticsPanel";
import KnowledgeWindow from "./components/KnowledgeWindow";
import SkillsPanel from "./components/SkillsPanel";
import { useTaskNotifications } from "./hooks/useTaskNotifications";
import PhotoLightbox from "./components/Lightbox";
import { useLiveTasks } from "./hooks/useLiveTasks";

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
  const [showSettings, setShowSettings] = useState(false);
  const [showDiagnostics, setShowDiagnostics] = useState(false);
  // Окно «Знания обо мне» открывается отдельной кнопкой (T036), как
  // «Подключения»/«Диагностика» — блок из сайдбара убран.
  const [showKnowledge, setShowKnowledge] = useState(false);
  // Окно «Типизированные задачи (навыки)» — отдельная вложенная страница,
  // по аналогии с «Знания»/«Диагностика»/«Подключения».
  const [showSkills, setShowSkills] = useState(false);
  useTaskNotifications(tasks);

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

  // Свёрнут ли левый сайдбар контекста (состояние хранит ContextSidebar).
  // Когда свёрнут — скрываем кнопки «Подключения/Диагностика» (уточнение T033),
  // чтобы они не торчали поверх узкой полоски. Реагируем на localStorage
  // небольшим опросом — изменение происходит в том же табе (а не storage-событием).
  const [sidebarCollapsed, setSidebarCollapsed] = useState(
    () => localStorage.getItem("assistant.sidebarCollapsed") === "1",
  );
  useEffect(() => {
    const t = window.setInterval(() => {
      setSidebarCollapsed(
        localStorage.getItem("assistant.sidebarCollapsed") === "1",
      );
    }, 500);
    return () => window.clearInterval(t);
  }, []);
  return (
    <>
      <PhotoLightbox />
      {!sidebarCollapsed && (
        <>
          <button
            onClick={() => setShowSettings(true)}
            className="fixed bottom-3 left-3 z-40 px-3 py-1.5 rounded-lg bg-panel-2/70 border border-edge text-sm hover:bg-panel-2"
          >
            ⚙ Подключения
          </button>
          <button
            onClick={() => setShowDiagnostics(true)}
            className="fixed bottom-12 left-3 z-40 px-3 py-1.5 rounded-lg bg-panel-2/70 border border-edge text-sm hover:bg-panel-2"
          >
            🩺 Диагностика
          </button>
          <button
            onClick={() => setShowKnowledge(true)}
            className="fixed bottom-[84px] left-3 z-40 px-3 py-1.5 rounded-lg bg-panel-2/70 border border-edge text-sm hover:bg-panel-2"
          >
            🧠 Знания
          </button>
          <button
            onClick={() => setShowSkills(true)}
            className="fixed bottom-[120px] left-3 z-40 px-3 py-1.5 rounded-lg bg-panel-2/70 border border-edge text-sm hover:bg-panel-2"
          >
            🧩 Навыки
          </button>
        </>
      )}
      {showSettings && <SettingsPanel onClose={() => setShowSettings(false)} />}
      {showDiagnostics && <DiagnosticsPanel onClose={() => setShowDiagnostics(false)} />}
      {showKnowledge && <KnowledgeWindow onClose={() => setShowKnowledge(false)} />}
      {showSkills && <SkillsPanel onClose={() => setShowSkills(false)} tasks={tasks} />}
      {/* Открытая задача занимает основную (правую) зону >60% экрана;
          без выделенной задачи центральный список расширяется во всю ширину.
          Колонка «список задач» ресайзится границей (перетаскивание) и
          сворачивается в узкую полоску — ширина/состояние запоминаются (T036). */}
      <div className="h-screen flex items-stretch overflow-hidden">
        {/* Мобильная версия (T038 + T030): сайдбар с поиском виден и на телефоне —
            по умолчанию свёрнут в полоску 44px (это состояние уже умеет
            ContextSidebar), разворачивается для поиска по задачам. Ресайз-граница
            по-прежнему только на широких экранах. */}
        <div className="flex items-stretch">
          <ContextSidebar tasks={tasks} onOpenTask={setSelected} />
        </div>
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
            {/* Перетаскиваемая граница между списком задач и чатом задачи */}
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
              {/* видимая линия границы */}
              <div className="absolute inset-y-0 left-1/2 -translate-x-1/2 w-px bg-edge transition-colors group-hover:bg-accent/60" />
              {/* узелок-кнопка: «« свернуть список / «» развернуть */}
              <button
                onClick={() => setBoardCollapsed((c) => !c)}
                title={boardCollapsed ? "Развернуть список задач" : "Свернуть список задач в узкую полоску"}
                className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 h-6 rounded-full bg-panel-2 border border-edge text-[10px] leading-none text-muted hover:text-fg hover:border-accent/60 z-10 flex items-center justify-center"
                style={{ width: 18, padding: 0 }}
              >
                {boardCollapsed ? "»" : "«"}
              </button>
            </div>
            {/* Правая зона: блок решения задачи + текстовый блок ПОД ним —
               ввод идёт как уточнение/комментарий к текущей задаче. */}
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
      </div>
    </>
  );
}
