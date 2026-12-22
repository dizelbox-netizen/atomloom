import { taskPause } from "../taskPause";
import { approvalRun, legacyPlan, previewTitle, previewText } from "../approval";
import LoomRun from "./LoomRun";
import FormulaView from "./FormulaView";
import ResultReview from "./ResultReview";
import { memo, type ReactNode, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { addNote, confirmBeta, createTask, editNote, getTask, getTaskArtifacts, getTaskCost, getTaskLog, getTaskNotes, getTaskResult, inboxUrl, patchTask, runTask, sendTaskFeedback, stopTask, togglePlan, uploadFiles } from "../api";
import { subscribeTasksEvents } from "../tasksEvents";
import ProjectDraftPanel from "./ProjectDraftPanel";
import type { TaskArtifact, TaskCost, TaskResultFull } from "../api";
import RoutingExplain from "./RoutingExplain";
import type { PlanItem, Task, WsEvent } from "../types";
import { STATUS_LABEL } from "../types";
import Markdown, { InlineLog } from "./Markdown";
import AgentActivity from "./AgentActivity";
import { openMarkdownFullscreen } from "./MdFullscreen";
import { openLightbox } from "./Lightbox";
import ClarifyCard, {
  AnswerNotesContext,
  noteInfo,
  ClarifyRoundContext,
  findPendingClarifyState,
  parseClarifyPayload,
} from "./ClarifyCard";
import StagesPanel from "./StagesPanel";
import { agentAvatarCls, statusDotCls, statusText } from "../ui/status";
import { hasExtraTab, isExtraTabText } from "../ui/extraTabs";
import { taskCapabilities } from "../capabilities";
import TaskResultSpeech from "./TaskResultSpeech";
import { Icon } from "../ui/Icon";
import ExecutionSummary from "./ExecutionSummary";
import TaskBlockerNotice from "./TaskBlockerNotice";
import TaskRelations from "./TaskRelations";
import TaskArtifacts from "./TaskArtifacts";
import PresentationLink, { isPresentationFile } from "./PresentationLink";
import { openTextViewer } from "./textViewerEvent";
import ResultEvidence from "./ResultEvidence";
import EvidenceMap from "./EvidenceMap";
import GraphLinks from "./GraphLinks";
import UncertaintyList from "./UncertaintyList";
import CouncilPanel from "./CouncilPanel";
import ResearchPanel from "./ResearchPanel";
import ThreadRegistry from "./ThreadRegistry";
import ExecutionTimeline from "./ExecutionTimeline";
import { shortTaskNo } from "./TaskCard";
import { useFavorites } from "../favorites";
import { capFirst, fmtMskHMS, fmtMskShort, nowMskHMS, parseTs, prettyResult, taskDescription } from "../utils";
import { getTaskOpenRecorder } from "../taskOpenMetrics";
import { useTaskOpenPaint } from "../hooks/useTaskOpenPaint";

/** Человекопонятный формат токенов (T620, уточнение владельца 08.11:
 *  «17.4M in · 89k out» непонятно): 89 тыс. / 17,4 млн / 1,2 млрд. */
function fmtToks(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(2).replace(".", ",") + " млрд";
  if (n >= 1e6) return (n / 1e6).toFixed(1).replace(".", ",") + " млн";
  if (n >= 1e3) return Math.round(n / 1e3).toLocaleString("ru-RU") + " тыс.";
  return String(n);
}

/** Длительность по-человечески (T740): 5 мин / 1 ч 12 мин / 2,4 с. */
function fmtDur(sec: number): string {
  if (sec >= 3600) {
    const h = Math.floor(sec / 3600);
    const m = Math.round((sec - h * 3600) / 60);
    return `${h} ч ${m} мин`;
  }
  if (sec >= 60) return `${Math.round(sec / 60)} мин`;
  return `${(Math.round(sec * 10) / 10).toFixed(1).replace(".", ",")} с`;
}

/** Фото-вложение? (миниатюра вместо текстовой ссылки, T1246).
 *  Набор расширений — как в Markdown.tsx (IMG_EXT_RE). */
const IMG_ATT_RE = /\.(?:png|jpe?g|webp|gif|avif|svg)(?:[?#]|$)/i;
/** Текстовые вложения — просмотр в TextViewer (уточнение владельца 22.12). */
const TEXT_ATT_RE = /\.(?:txt|log|json|md|csv|tsv|ya?ml|py|ts|tsx|js|jsx|go|sh|toml|ini|cfg|html|css|sql)(?:[?#]|$)/i;

/** Уточнение владельца (T967, 14.11 17:10): «для меня результат — это ответ
 *  по задаче с темой Резюме». Извлечь из чата задачи финальный ответ агента:
 *  заметка с маркером [registry:final-answer] (сервер помечает ею итоговое
 *  сообщение), иначе последняя заметка агента с темой «Резюме». Возвращает
 *  чистый markdown ответа (без метки времени и служебной обвязки) или null. */
export function extractFinalAnswer(notes: string[]): string | null {
  const clean = (raw: string): string | null => {
    const m = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}):\s*(.*)$/s.exec(raw.trim());
    let text = (m ? m[2] : raw).replace(/\s*⏎\s*/g, "\n");
    // служебная обвязка реестра/ревью до первого заголовка ответа не нужна
    const h = text.search(/^#{1,3}\s/m);
    if (h > 0) text = text.slice(h);
    text = text.replace(/\s*\[registry:final-answer\]\s*$/, "").trim();
    return text || null;
  };
  for (let i = notes.length - 1; i >= 0; i--) {
    const raw = notes[i] ?? "";
    if (raw.includes("[registry:final-answer]")) return clean(raw);
  }
  for (let i = notes.length - 1; i >= 0; i--) {
    const raw = notes[i] ?? "";
    if (!/^.{10,40}:\s*\[агент\]/.test(raw.slice(0, 48))) continue;
    if (!raw.includes("## Резюме")) continue;
    return clean(raw);
  }
  return null;
}

/** A1 (T967, Фаза A): вкладки панели задачи (мастер-промпт §11.2) —
 *  состав зависит от задачи, пустые не показываются. */
type DetailTab = "result" | "dialog" | "registry" | "description" | "plan" | "stages" | "files" | "log" | "timeline";

const TAB_LABEL: Record<DetailTab, string> = {
  result: "Результат",
  dialog: "Диалог",
  registry: "🧵 Реестр",
  description: "📄 Описание",
  plan: "План",
  stages: "Этапы",
  files: "Файлы",
  log: "Журнал",
  timeline: "⏱ Хроника",
};

/** План задачи (вложенный чек-лист): агент составляет его сразу после взятия
 *  задачи и отмечает пункты по ходу; клик по чекбоксу переключает пункт
 *  (POST /api/tasks/<id>/plan/toggle, path — путь индексов в дереве). */
function planTotals(items: PlanItem[]): { done: number; total: number } {
  let done = 0, total = 0;
  for (const it of items) {
    total += 1;
    if (it.done) done += 1;
    const sub = planTotals(it.children ?? []);
    done += sub.done; total += sub.total;
  }
  return { done, total };
}

/** Текущий шаг исполнения (assistant-012): первый невыполненный пункт
 *  плана в глубину дерева — показывается в шапке плана, чтобы владелец
 *  видел, где агент сейчас, не вычитывая весь список. */
function firstOpen(items: PlanItem[]): string | null {
  for (const it of items) {
    if (!it.done) return it.text;
    const sub = firstOpen(it.children ?? []);
    if (sub) return sub;
  }
  return null;
}

function PlanRow({ taskId, item, path, onToggle }: {
  taskId: string;
  item: PlanItem;
  path: number[];
  onToggle: (path: number[]) => void;
}) {
  return (
    <div>
      <label className="flex items-start gap-1.5 cursor-pointer select-none py-0.5">
        <input
          type="checkbox"
          checked={item.done}
          onChange={() => onToggle(path)}
          className="mt-0.5 accent-emerald-500"
        />
        <span className="font-mono text-[0.6875rem] text-muted/80 pt-0.5 tabular-nums shrink-0">
          {path.map((i) => i + 1).join(".")}
        </span>
        <span className={item.done ? "text-muted" : "text-text"}>
          {humanizeIso(item.text)}
        </span>
      </label>
      {(item.children?.length ?? 0) > 0 && (
        <div className="ml-4 border-l border-edge pl-2">
          {item.children!.map((ch, i) => (
            <PlanRow key={i} taskId={taskId} item={ch} path={[...path, i]} onToggle={onToggle} />
          ))}
        </div>
      )}
    </div>
  );
}

/** Цвет шага агента: ✔ — выполненный пункт (зелёная галочка), ▶ — текущее
 *  действие, 💭 — «мысль» агента (стрим его рассуждений, приглушённый курсив),
 *  🔧 — вызов инструмента, ⏱/✖/⚠ — ожидание/ошибка/предупреждение. Так в теле
 *  задачи сразу видно, что уже готово, а что происходит сейчас. */
function stepClass(line: string): string {
  if (line.startsWith("✔")) return "text-ok";
  if (line.startsWith("💭")) return "text-muted italic";
  if (line.startsWith("🔧")) return "text-accent-2/90";
  if (line.startsWith("▶") || line.startsWith("→")) return "text-accent-2";
  if (line.startsWith("⏱") || line.startsWith("✖") || line.startsWith("⚠")) return "text-bad";
  return "text-text";
}

/** Ключевые поля инструментов, чьё значение — суть вызова (T423): в строке
 *  шага показываем его вместо сырого JSON аргументов. */
const TOOL_MAIN_KEYS = [
  "command", "file_path", "notebook_path", "url", "sql", "query",
  "pattern", "text", "prompt", "path", "conn",
];

/** Чип шага-вызова инструмента (🔧 …): компактная строка «🔧 имя · суть»
 *  вместо сырого JSON (T423: «🔧 Bash: <JSON команды>» в чате нечитаем).
 *  description — приглушённой подсказкой; если аргументы распознаны как
 *  JSON, клик раскрывает полный вызов в блоке под строкой. Не-JSON хвост
 *  (старые строки, усечённый JSON) показывается как есть, моноширинно. */
const ToolStep = memo(function ToolStep({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const m = /^🔧\s*([^:\n]+):\s*([\s\S]*)$/.exec(text);
  if (!m) return <InlineLog text={text} />;
  const tool = m[1].trim();
  const raw = m[2].trim();
  let args: Record<string, unknown> | null = null;
  if (raw.charCodeAt(0) === 123) {
    try {
      const parsed: unknown = JSON.parse(raw);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        args = parsed as Record<string, unknown>;
      }
    } catch {
      // усечённый/нестрогий JSON — показываем как плоский текст
    }
  }
  // Усечённый JSON (строка обрезана лимитом лога) достраиваем и парсим:
  // владелец видит «"command": "curl -s …» — шелуха ключа не нужна (T423).
  if (!args && raw.charCodeAt(0) === 123) {
    const trimmed = raw.replace(/…\s*$/, "");
    for (const suffix of ['"}', '"}}', '"}]}', '"},"}']) {
      try {
        const p: unknown = JSON.parse(trimmed + suffix);
        if (p && typeof p === "object" && !Array.isArray(p)) {
          args = p as Record<string, unknown>;
          break;
        }
      } catch {
        // пробуем следующую достройку
      }
    }
  }
  let main = raw.length > 200 ? raw.slice(0, 199) + "…" : raw;
  if (!args) {
    // Сырой/нестрогий JSON: показываем только значение ключевого поля,
    // без префикса «"command": "» (уточнение владельца 04.11)
    const mm = new RegExp(
      '"(' + TOOL_MAIN_KEYS.join("|") + ')"\\s*:\\s*"([\\s\\S]*)$',
    ).exec(raw);
    if (mm) {
      main = mm[2]
        .replace(/\\n/g, "\n").replace(/\\t/g, "\t")
        .replace(/\\"/g, '"').replace(/\\\\/g, "\\");
    }
  }
  let hint = "";
  if (args) {
    main = "?";
    for (const key of TOOL_MAIN_KEYS) {
      const val = args[key];
      if (typeof val === "string" && val.trim()) {
        main = val.trim();
        break;
      }
      if (Array.isArray(val) && val.length) {
        main = val.map(String).join(" ");
        break;
      }
    }
    for (const key of ["description", "summary"]) {
      const val = args[key];
      if (typeof val === "string" && val.trim() && val.trim() !== main) {
        hint = val.trim();
        break;
      }
    }
  }
  return (
    <span className="inline-flex flex-col min-w-0">
      <span
        className={args ? "min-w-0 cursor-pointer" : "min-w-0"}
        onClick={args ? () => setOpen((v) => !v) : undefined}
        title={args ? "Полный вызов инструмента — раскрыть/свернуть" : undefined}
      >
        <span aria-hidden>🔧</span>
        <span className="font-medium text-accent-2">{tool}</span>
        {args ? <span className="text-muted/60 select-none"> · </span> : ": "}
        <code className="font-mono text-[0.75rem] text-text/90 break-all">{main}</code>
        {args && (
          <span className="text-muted/50 select-none"> {open ? "▲" : "▼"}</span>
        )}
        {hint && <span className="text-muted italic"> — {hint}</span>}
      </span>
      {open && args && (
        <pre className="mt-1 max-h-64 overflow-auto rounded-md bg-panel border border-edge p-2 text-[0.75rem] leading-snug font-mono whitespace-pre-wrap break-words">
          {JSON.stringify(args, null, 2)}
        </pre>
      )}
    </span>
  );
});

/** Строка лога: t — время для показа (МСК «HH:MM:SS», пусто если неизвестно),
 *  ms — абсолютный epoch-ms момента строки (0 для исторических строк без
 *  времени). ms нужен для сортировки в единой шкале с уточнениями. */
interface LogLine {
  t: string;
  ms: number;
  line: string;
}

function nowTime(): string {
  return nowMskHMS();
}

/** Machine ISO («2026-10-17T18:02:04») внутри текста → человекочитаемое
 *  «ДД.ММ ЧЧ:ММ» МСК. Задачные id («2026-10-17-T015») не затрагиваются. */
const ISO_IN_TEXT = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?/g;
function humanizeIso(text: string): string {
  if (!text.includes("T")) return text;
  return text.replace(ISO_IN_TEXT, (iso) => fmtMskShort(iso));
}


// Серверная пагинация чата (T657): NOTES_WINDOW — сколько последних заметок
// грузим сразу при открытии задачи, NOTES_PAGE — порция кнопки «Загрузить
// предыдущие». Ранние сообщения добираются с сервера по требованию, поэтому
// открытый чат не тянет мегабайты истории (карточки бывали >1 МБ, T376).
const NOTES_WINDOW = 40;
const NOTES_PAGE = 40;
const TASK_LOAD_TIMEOUT_MS = 8000;
const FOLLOW_BOTTOM_PX = 24;
// T4041: буфер живого лога на клиенте. Сырые строки в чат не выводятся —
// панель AgentActivity считает по ним счётчики, текущий шаг и матрицу.
const LOG_BUFFER = 200;

function mergeNotes(head: string[], tail: string[]): string[] {
  const tags = new Set(tail.map((n) => /\[registry:([^\]]+)\]/.exec(n)?.[1]).filter(Boolean));
  const kept = head.filter((n) => !tags.has(/\[registry:([^\]]+)\]/.exec(n)?.[1]));
  const have = new Set(kept);
  return [...kept, ...tail.filter((n) => !have.has(n))];
}

export default function TaskDetailPanel({
  taskId,
  tasks,
  onSelect,
  onClose,
  renderComposer,
}: {
  taskId: string;
  /** Список задач для резолва детей/родителя (подзадач) и навигации. */
  tasks: Task[];
  onSelect: (id: string) => void;
  /** Закрыть выбранную задачу (снять выделение, вернуться к списку). */
  onClose: () => void;
  renderComposer?: (status: Task["status"]) => ReactNode;
}) {
  const [task, setTask] = useState<Task | null>(null);
  const [loadFailed, setLoadFailed] = useState<"timeout" | "missing" | "denied" | "error" | null>(null);
  const [slow, setSlow] = useState(false);
  const stopPolling = useRef(false);
  const taskReads = useRef(new Set<AbortController>());
  const [log, setLog] = useState<LogLine[]>([]);

  // Уточнение владельца (T967, 14.11 17:10): «результат — это ответ по
  // задаче с темой Резюме». На вкладке «Результат» главным содержимым
  // показываем финальный ответ из чата задачи; краткая выжимка release
  // (task.result) остаётся свернутым вторичным блоком.
  const finalAnswer = useMemo(
    () => (task ? extractFinalAnswer(task.notes ?? []) : null),
    [task],
  );

  const [runningAll, setRunningAll] = useState(false);
  const [attaching, setAttaching] = useState(false);
  const [feedbackSending, setFeedbackSending] = useState(false);
  // Избранное (T3530): звезда в шапке — быстрый доступ из любой вкладки панели
  const { favorites, toggle: toggleFavorite } = useFavorites();
  // Действия кнопок статуса (решать/остановить/архив): busy + видимая ошибка.
  // (бага 04.11: run/stop уходили fire-and-forget — при молчащем WS клик
  // «проглатывался», состояние на экране не менялось и выглядело как баг)
  const [actionBusy, setActionBusy] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string | null>(null);
  const [moreActions, setMoreActions] = useState(false);
  // Полное описание задачи (T906) — вкладкой «Описание» (уточнение владельца
  // 14.11 17:25: «вместо кнопки вынести тоже в отдельную вкладку»); в шапке
  // всегда короткое название.
  // Полная стоимость и скорость (assistant-013, T740): фазы времени и
  // unknown-часть затрат; опрос 30 с. Включает разрез по токенам — блок
  // «Потребление ИИ» (T620) удалён как дублирующий (T753, уточнение
  // владельца 12.11).
  const [cost, setCost] = useState<TaskCost | null>(null);
  // Актуальный результат из реестра (assistant-012, шаг 3): структурированный
  // контракт + зарегистрированные артефакты попытки. Грузим для завершённых
  // задач (release сохраняет контракт в момент перехода в done/blocked);
  // перечитываем при каждом изменении карточки — версия результата растёт
  // при исправлениях, и владелец видит актуальную, а не предыдущую.
  const [contract, setContract] = useState<TaskResultFull | null>(null);
  const [arts, setArts] = useState<TaskArtifact[]>([]);
  const [artsError, setArtsError] = useState<string | null>(null);
  const [artsRetry, setArtsRetry] = useState(0);
  useEffect(() => {
    let closed = false;
    setContract(null);
    setArts([]);
    setArtsError(null);
    if (!task) return;
    // Files can be registered before completion, and legacy tasks may have
    // artifacts without a structured result. Their links stay reachable.
    getTaskArtifacts(taskId)
      .then((a) => { if (!closed) setArts(a.artifacts ?? []); })
      .catch(() => { if (!closed) setArtsError("Не удалось загрузить артефакты."); });
    if ((task.loom_run ? ["done"] : ["done", "blocked", "waits_owner", "dropped", "archived"]).includes(task.status))
      getTaskResult(taskId).then((r) => { if (!closed) setContract(r ?? null); });
    return () => { closed = true; };
  }, [taskId, task?.status, task?.updated, artsRetry]);
  const attachRef = useRef<HTMLInputElement>(null);
  const outerRef = useRef<HTMLDivElement>(null);
  const logRef = useRef<LogLine[]>([]);
  // Следуем за стримом только у низа; позицию запоминаем до роста контента.
  const pinnedRef = useRef(false);
  // T442: шаги агента (WS agent:step) могут приходить пачкой — при пробуждении
  // вкладки браузер доставляет накопленные сообщения разом, при активном
  // стриме — каждые 1-2 с. Каждый setLog = пересчёт timeline (сотни событий)
  // и ререндер чата: сотня шагов залпом давала серию тяжёлых рендеров и
  // «подвисание» открытой решаемой задачи. Буферизуем шаги и льём в состояние
  // раз в кадр (rAF) — максимум один ререндер на кадр независимо от пачки.
  const stepBufRef = useRef<LogLine[]>([]);
  const stepFlushRef = useRef<number | null>(null);
  // последняя применённая версия задачи (для защиты от устаревших WS-событий)
  const taskRef = useRef<Task | null>(null);
  // счётчик реальных изменений задачи: StagesPanel перечитывает этапы по нему
  // (бага 04.11: approval решён движком, а панель показывала устаревшее
  // «ждёт подтверждения» — этапы грузились только при монтировании)
  const [stagesTick, setStagesTick] = useState(0);
  // T630 (навигация в длинных чатах): блок «Итог / результат» + плавающие
  // кнопки. При открытии решённой задачи (done/blocked с результатом) панель
  // сама прыгает к итогу — не надо мотать сотни событий чата; кнопка
  // «⬇ К ответу» дублирует прыжок вручную, когда итог вне экрана (в т.ч.
  // во время чтения середины чата), «↑ В начало» возвращает обратно.
  const resultRef = useRef<HTMLDivElement>(null);
  // id задачи, для которой автопрыжок уже сделан (один раз на открытие)
  const jumpedRef = useRef<string | null>(null);
  // T630 (уточнение владельца 09.11): окно автодокрутки итога (epoch-ms, до
  // какого момента догоняем растущий чат) и флаг ручного скролла читателя.
  const jumpWindowRef = useRef(0);
  const userScrolledRef = useRef(false);
  const [showJumpBtn, setShowJumpBtn] = useState(false);
  const [showTopBtn, setShowTopBtn] = useState(false);
  // 2026-11-18-T1163: «⬇ Вниз» — быстрый путь к последним сообщениям очень
  // длинного чата (есть «↑ В начало», не было обратного хода к низу).
  const [showBottomBtn, setShowBottomBtn] = useState(false);
  // План свёрнут по умолчанию (T967, п.11.4): длинный чек-лист не должен
  // захватывать панель; сводка и текущий шаг видны всегда, список — по кнопке.
  // A1/A3 (T967, Фаза A): вкладки панели задачи; по умолчанию «Результат» у
  // завершённой задачи и «Диалог» у активной (мастер-промпт §11.1: набор и
  // фокус меняются по статусу). Пустые вкладки не показываются — см. tabs.
  const [tab, setTab] = useState<DetailTab>("dialog");
  const linkedThread = useMemo(() => {
    const params = new URLSearchParams(location.search);
    return params.get("task") === taskId ? params.get("thread") || undefined : undefined;
  }, [taskId]);
  const tabInitRef = useRef<string | null>(null);
  const prevStatusRef = useRef<string | null>(null);
  // Умное обновление (уточнение владельца 19.11, T1188 — «не знаешь как на
  // кнопку нажать»): владелец сам выбрал вкладку — авто-переключение на
  // «Результат» при дорешивании задачи её больше не перекрывает.
  const userTabRef = useRef(false);
  useEffect(() => setCost(null), [taskId]);
  // Расходы нужны только на вкладке журнала: холодная сборка снимка
  // занимает секунду и не должна конкурировать с открытием самой задачи.
  useEffect(() => {
    if (tab !== "log" || task?.id !== taskId || tabInitRef.current !== taskId) return;
    let closed = false;
    const load = () => {
      getTaskCost(taskId).then((c) => { if (!closed) setCost(c); }).catch(() => {});
    };
    load();
    const timer = window.setInterval(load, 30000);
    return () => { closed = true; window.clearInterval(timer); };
  }, [taskId, task?.id, tab]);
  // Отложенный прыжок к итогу: вкладка «Результат» монтируется на следующем
  // рендере, скролл делает layout-эффект после монтирования (jumpToResult).
  const pendingResultJumpRef = useRef(false);
  // Актуальная вкладка для колбэков/эффектов (без устаревшего замыкания).
  const tabRef = useRef<DetailTab>("dialog");
  // A5 (T967, Фаза A): фильтр чата — значимые события (уточнения/решения)
  // и технический ход работы разделяются, а не смешиваются в одной ленте.
  const [chatFilter, setChatFilter] = useState<"all" | "notes" | "owner" | "steps">("all");

  /** Пересчитать видимость плавающих кнопок по текущей геометрии скролла:
   *  «⬇ К ответу» — когда блок итога вне видимой зоны (запас 40px),
   *  «↑ В начало» — когда отмотали больше 600px от верха,
   *  «⬇ Вниз» — когда до последних сообщений больше 400px (T1163). */
  const updateNav = useCallback(() => {
    const outer = outerRef.current;
    if (!outer) return;
    setShowTopBtn(outer.scrollTop > 600);
    setShowBottomBtn(
      outer.scrollHeight - outer.scrollTop - outer.clientHeight > 400,
    );
    const res = resultRef.current;
    if (!res) {
      setShowJumpBtn(false);
      return;
    }
    const o = outer.getBoundingClientRect();
    const r = res.getBoundingClientRect();
    const visible = r.top < o.bottom - 40 && r.bottom > o.top + 40;
    setShowJumpBtn(!visible);
  }, []);

  /** Прыжок скролла к блоку «Итог / результат» (автопрыжок и кнопка).
   *  A1: итог живёт на вкладке «Результат» — если активна другая вкладка,
   *  сначала переключаемся; скролл выполнит layout-эффект ниже. */
  const jumpToResult = useCallback(() => {
    if (tabRef.current !== "result") {
      pendingResultJumpRef.current = true;
      setTab("result");
      return;
    }
    const el = resultRef.current;
    const outer = outerRef.current;
    if (!el || !outer) return;
    const top =
      el.getBoundingClientRect().top - outer.getBoundingClientRect().top + outer.scrollTop - 8;
    outer.scrollTop = Math.max(0, top);
  }, []);

  // A1: отложенный прыжок — вкладка «Результат» смонтировалась, скроллим.
  useLayoutEffect(() => {
    if (!pendingResultJumpRef.current) return;
    const el = resultRef.current;
    const outer = outerRef.current;
    if (!el || !outer) return; // блок ещё не в DOM — ждём следующий рендер
    pendingResultJumpRef.current = false;
    const top =
      el.getBoundingClientRect().top - outer.getBoundingClientRect().top + outer.scrollTop - 8;
    outer.scrollTop = Math.max(0, top);
  });

  // A3 (T967, Фаза A): вкладка по умолчанию при открытии задачи —
  // «Результат» у завершённой с итогом, «Диалог» у остальных.
  useEffect(() => {
    if (!task || tabInitRef.current === task.id) return;
    tabInitRef.current = task.id;
    const finished =
      task.status === "done" ||
      task.status === "blocked" ||
      task.status === "waits_owner" ||
      task.status === "dropped";
    const hasRes =
      Boolean(task.result || finalAnswer) ||
      (task.children ?? []).some((id) => tasks.find((t) => t.id === id)?.result);
    if (linkedThread && hasExtraTab(task, "registry")) {
      userTabRef.current = true;
      setTab("registry");
    } else setTab(finished && hasRes ? "result" : "dialog");
  }, [task, tasks, finalAnswer, linkedThread]);

  // A3: задача дорешалась при открытой панели — вкладка сама переключается
  // на «Результат», чтобы итог был перед глазами (мастер-промпт §11.1:
  // для завершённой задачи главный фокус — итоговый ответ).
  useEffect(() => {
    if (!task) return;
    const prev = prevStatusRef.current;
    prevStatusRef.current = task.status;
    if (!prev || prev === task.status) return;
    if (
      task.status !== "done" &&
      task.status !== "blocked" &&
      task.status !== "waits_owner" &&
      task.status !== "dropped"
    )
      return;
    const hasRes =
      Boolean(task.result || finalAnswer) ||
      (task.children ?? []).some((id) => tasks.find((t) => t.id === id)?.result);
    // userTabRef: ручной выбор вкладки важнее авто-переключения (T1188)
    if (hasRes && !userTabRef.current) setTab("result");
  }, [task, tasks, finalAnswer]);

  /** Переключение вкладки кликом: каждая вкладка открывается сверху. */
  const switchTab = useCallback((t: DetailTab) => {
    // A click can arrive before the initial passive default-tab effect.
    // The user's choice for this task already completes initialization.
    tabInitRef.current = taskId;
    userTabRef.current = true; // ручной выбор — авто-переключения не нужны
    setTab(t);
    if (outerRef.current) outerRef.current.scrollTop = 0;
  }, [taskId]);

  /** Читатель прокрутил панель — запоминаем, у низа ли он. Вызывается и на
   *  программном скролле (после него дистанция ~0 → снова «прилип»). */
  const onOuterScroll = useCallback(() => {
    const el = outerRef.current;
    if (!el) return;
    pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight <= FOLLOW_BOTTOM_PX;
    updateNav();
  }, [updateNav]);


  // Заметки равны поэлементно (строки сравниваются по содержанию):
  // сервер возвращает новый массив на каждый запрос — по ссылке всегда
  // «изменилось».
  const taskNotesEqual = (a?: string[], b?: string[]) =>
    a === b || (a != null && b != null && a.length === b.length &&
      a.every((n, i) => n === b[i]));
  const applyTask = useCallback((incoming: Task | null) => {
    if (!incoming || incoming.id !== taskId) return;
    let t = incoming;
    // Ревизия различает изменения в одну секунду. Для старых карточек
    // без ревизии сравниваем время обновления той же задачи.
    const cur = taskRef.current;
    if (cur && cur.id === t.id) {
      const older = cur.rev != null && t.rev != null
        ? t.rev < cur.rev
        : (cur.updated ?? "") > (t.updated ?? "");
      if (older) return;
    }
    // Лёгкая карточка из WS (T442): сервер шлёт только хвост заметок
    // (+notes_count) — мержим его с уже загруженными, иначе открытый чат
    // терял бы историю уточнений при каждом событии.
    if (t.brief && cur && cur.id === t.id) {
      const prev = cur.notes ?? [];
      const tail = t.notes_tail ?? [];
      if (tail.length) {
        t = { ...t, notes: mergeNotes(prev, tail) };
      } else if ((t.notes_count ?? 0) >= prev.length) {
        t = { ...t, notes: prev };
      }
      // WS-хвост не вытесняет подгруженные кнопкой старые сообщения (T657)
      t = { ...t, notes_offset: cur.notes_offset ?? 0 };
    } else if (!t.brief && cur && cur.id === t.id && (t.notes_offset ?? 0) > 0) {
      // Серверная пагинация (T657): усечённая карточка (последние N заметок)
      // не должна вытеснять уже подгруженные старые — подклеиваем их обратно.
      const prev = cur.notes ?? [];
      const prevOff = cur.notes_offset ?? 0;
      const inOff = t.notes_offset ?? 0;
      if (prevOff < inOff && prev.length >= inOff - prevOff) {
        t = {
          ...t,
          notes: mergeNotes(prev.slice(0, inOff - prevOff), t.notes ?? []),
          notes_offset: prevOff,
        };
      }
    }
    const changed = !cur || cur.id !== t.id || cur.rev !== t.rev || cur.updated !== t.updated;
    taskRef.current = t;
    // Умное обновление (уточнение владельца 19.11, T1188 — «всё дёргается»):
    // фоновый опрос приносит карточку с теми же rev/updated — без изменений
    // перерисовывать панель не нужно: лишний ре-рендер пересобирал ленту чата
    // и дёргал прокрутку под читателем.
    if (changed || !taskNotesEqual(cur?.notes, t.notes)) setTask(t);
    // сервер подтвердил часть оптимистичных уточнений (их текст уже в notes)
    const notesLow = (t.notes ?? []).map((n) => n.toLowerCase().replace(/\s+/g, " "));
    if (notesLow.length) {
      setPendingNotes((prev) =>
        prev.filter((p) => {
          const pn = p.text.toLowerCase().replace(/\s+/g, " ");
          return !notesLow.some((n) => n.includes(pn));
        }),
      );
    }
    if (changed) setStagesTick((n) => n + 1);
    const existing = (t.log ?? "").trim();
    if (existing) {
      // историческая часть лога — без известного времени, показываем «…»
      // T4041: буфер лога — для панели активности, не для чата
      const list = existing.split("\n").map((l) => ({ t: "", ms: 0, line: l })).slice(-LOG_BUFFER);
      logRef.current = list;
      setLog(list);
    } else if (logRef.current.length === 0) {
      setLog([]);
    }
  }, [taskId]);

  const refreshTask = useCallback(async () => {
    // Never queue several identical reads while opening a slow card.
    if (!taskRef.current && taskReads.current.size) return;
    const opening = getTaskOpenRecorder().token(taskId);
    const controller = new AbortController();
    const reads = taskReads.current;
    reads.add(controller);
    const hint = window.setTimeout(() => {
      if (!taskRef.current && reads.has(controller)) setSlow(true);
    }, 1500);
    const timer = window.setTimeout(() => controller.abort(), TASK_LOAD_TIMEOUT_MS);
    try {
      const loaded = await getTask(taskId, { notesLimit: NOTES_WINDOW, signal: controller.signal });
      if (!reads.has(controller)) return;
      if (!loaded || loaded.id !== taskId) throw new Error("Карточка недоступна");
      stopPolling.current = false;
      applyTask(loaded);
    } catch (error) {
      if (!reads.has(controller)) return;
      getTaskOpenRecorder().failure(opening);
      const code = (error as { status?: number } | null)?.status;
      const denied = code === 401 || code === 403;
      if (code === 404 || denied) {
        stopPolling.current = true;
        taskRef.current = null;
        setTask(null);
        setLoadFailed(denied ? "denied" : "missing");
      } else if (!taskRef.current) {
        setLoadFailed(controller.signal.aborted ? "timeout" : "error");
      }
    } finally {
      window.clearTimeout(hint);
      window.clearTimeout(timer);
      reads.delete(controller);
    }
  }, [taskId, applyTask]);

  // Оптимистичные уточнения (T442, третий раунд): тексты, отправленные
  // Composer-ом, но ещё не подтверждённые сервером. Видны в чате сразу
  // с пометкой «отправляется…»; серверное подтверждение (applyTask принёс
  // карточку с этим текстом в notes) убирает пометку-дубль.
  const [pendingNotes, setPendingNotes] = useState<{ key: string; text: string }[]>([]);

  // Редактирование отправленного уточнения (T961, уточнение владельца
  // 14.11: «я писал уточнение — и там нет кнопки редактирования»).
  // Кнопка «✎» у заметок владельца в чате; правка уходит PATCH-ем на сервер,
  // который помечает заметку «(изменено …)» и возвращает задачу в работу.
  const [editingNote, setEditingNote] = useState<{ index: number; text: string } | null>(null);
  const [editBusy, setEditBusy] = useState(false);
  const noteFullIndex = useCallback(
    (order: number) => (task?.notes_offset ?? 0) + order,
    [task?.notes_offset],
  );
  const canEditNote = useCallback((text: string, pending?: boolean) =>
    !pending && !text.startsWith("[агент]") && !text.includes("[registry:"),
    []);
  const saveNoteEdit = useCallback(async () => {
    if (!task || !editingNote) return;
    setEditBusy(true);
    try {
      const updated = await editNote(task.id, editingNote.index, editingNote.text);
      applyTask(updated);
      setEditingNote(null);
    } catch (e) {
      setActionMsg("✖ Уточнение не изменено: " + String((e as Error)?.message || e).slice(0, 160));
    } finally {
      setEditBusy(false);
    }
  }, [task, editingNote, applyTask]);

  useEffect(() => {
    const onOptimistic = (e: Event) => {
      const d = (e as CustomEvent<{ id?: string; text?: string }>).detail;
      const dtext = d?.text;
      if (!d || d.id !== taskId || !dtext) return;
      setPendingNotes((prev) =>
        prev.some((p) => p.text === dtext)
          ? prev
          : [...prev, { key: `p${Date.now()}-${prev.length}`, text: dtext }],
      );
    };
    const onFailed = (e: Event) => {
      const d = (e as CustomEvent<{ id?: string; text?: string }>).detail;
      if (!d || d.id !== taskId) return;
      setPendingNotes((prev) => prev.filter((p) => p.text !== d.text));
    };
    window.addEventListener("task:note-optimistic", onOptimistic);
    window.addEventListener("task:note-optimistic-failed", onFailed);
    return () => {
      window.removeEventListener("task:note-optimistic", onOptimistic);
      window.removeEventListener("task:note-optimistic-failed", onFailed);
    };
  }, [taskId]);

  // Интерактивные уточнения (T568): ClarifyCard в чате собрал ответы
  // владельца — отправляем их обычной заметкой задачи (уточнением). Для
  // завершённой задачи resume=true вернёт её в работу; для решающейся —
  // зеркало в живой лог сервер ставит сам. Оптимистичное появление в чате —
  // те же события, что и у Composer.
  useEffect(() => {
    const onClarify = (e: Event) => {
      const d = (e as CustomEvent<{ cardKey?: string; text?: string }>).detail;
      if (!d?.cardKey || !d.text || !taskId) return;
      const text = d.text;
      const resume =
        task?.status === "done" ||
        task?.status === "blocked" ||
        task?.status === "dropped" ||
        task?.status === "waits_owner" ||
        task?.status === "review";
      window.dispatchEvent(
        new CustomEvent("task:note-optimistic", { detail: { id: taskId, text } }),
      );
      addNote(taskId, text, resume)
        .then(() => {
          window.dispatchEvent(
            new CustomEvent("task:note-sent", { detail: { id: taskId } }),
          );
          window.dispatchEvent(
            new CustomEvent("task:clarify-answered", { detail: { cardKey: d.cardKey, text } }),
          );
        })
        .catch(() => {
          window.dispatchEvent(
            new CustomEvent("task:note-optimistic-failed", { detail: { id: taskId, text } }),
          );
          window.dispatchEvent(
            new CustomEvent("task:clarify-answer-failed", { detail: { cardKey: d.cardKey } }),
          );
        });
    };
    window.addEventListener("task:clarify-answer", onClarify);
    return () => window.removeEventListener("task:clarify-answer", onClarify);
  }, [taskId, task?.status]);

  /** Переключить чекбокс пункта плана (и владельцем в UI). */
  const togglePlanItem = useCallback(async (path: number[]) => {
    if (!task) return;
    try {
      const updated = await togglePlan(task.id, path);
      applyTask(updated);
    } catch (e) {
      setActionMsg("✖ Пункт плана не отмечен: " + String((e as Error)?.message || e).slice(0, 160));
    }
  }, [task, applyTask]);

  const attachFiles = async (files: FileList | File[]) => {
    const list = Array.from(files);
    if (!list.length || !task) return;
    setAttaching(true);
    try {
      const rels = await uploadFiles(list);
      const merged = Array.from(new Set([...(task.attachments ?? []), ...rels]));
      const updated = await patchTask(task.id, { attachments: merged });
      applyTask(updated);
    } catch (e) {
      setActionMsg("✖ Файл не приложен: " + String((e as Error)?.message || e).slice(0, 160));
    } finally {
      setAttaching(false);
    }
  };

  const submitFeedback = async (score: number) => {
    if (!task || feedbackSending) return;
    setFeedbackSending(true);
    try {
      const updated = await sendTaskFeedback(task.id, score, "", "owner");
      applyTask(updated);
    } catch (e) {
      setActionMsg("✖ Оценка не записана: " + String((e as Error)?.message || e).slice(0, 160));
    } finally {
      setFeedbackSending(false);
    }
  };

  /** Обёртка действий над задачей: busy + перечитывание задачи после успеха
   *  (WS остаётся быстрым каналом, перечитывание — гарантией, что панель
   *  обновится даже при притихшем WS) + ошибка видна рядом с кнопками. */
  const runAction = async (name: string, fn: () => Promise<unknown>) => {
    if (actionBusy) return;
    setActionBusy(name);
    setActionMsg(null);
    try {
      await fn();
      void refreshTask();
    } catch (e) {
      setActionMsg("✖ " + String((e as Error)?.message || e).slice(0, 160));
    } finally {
      setActionBusy(null);
    }
  };
  const doRun = () => {
    if (task) runAction("run", () => runTask(task.id));
  };
  const doResume = () => {
    if (task) runAction("resume", () => addNote(task.id,
      "Продолжить выполнение после устранения причины остановки.", true, [], "clarify"));
  };
  const doExplainBlocker = () => {
    if (task) runAction("explain", () => addNote(task.id,
      "Уточните, что уже сделано, почему задача остановлена и какое конкретно действие требуется от меня. Если моего решения не требуется, продолжите самостоятельно в рамках исходного поручения.",
      true, [], "clarify"));
  };
  const doStop = () => {
    if (task) runAction("stop", () => stopTask(task.id));
  };
  /** T618 (мера 4): подтверждение беты — все этапы собраны, владелец
   *  проверил результат; beta -> done. */
  const doConfirmBeta = () => {
    if (task) runAction("confirm", () => confirmBeta(task.id));
  };
  const doArchive = () => {
    if (task)
      runAction("archive", () =>
        patchTask(task.id, {
          status: task.status === "archived" ? "open" : "archived",
        }),
      );
  };
  /** Отмена задачи (T564-инцидент 07.11): у любой живой задачи в очереди
   *  должна быть кнопка отмены. open/blocked/scheduled — сразу dropped;
   *  in_progress — сначала гасим исполнителя (stop), затем dropped. */
  const doCancel = () => {
    if (!task) return;
    runAction("cancel", async () => {
      if (task.status === "in_progress") {
        try {
          await stopTask(task.id);
        } catch {
          // исполнитель мог уже отработать — отмена статуса всё равно нужна
        }
      }
      await patchTask(task.id, { status: "dropped" });
    });
  };

  /** A4 (T967, Фаза A): скопировать результат в буфер обмена. */
  const copyResult = async () => {
    const text = legacyPlan(task) ? previewText : finalAnswer ?? (task?.result ? prettyResult(task.result) : contract?.result.summary ?? "");
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      setActionMsg("✓ Результат скопирован в буфер обмена");
    } catch {
      setActionMsg("✖ Не удалось скопировать — буфер обмена недоступен");
    }
  };
  /** A4: связанная задача — создаётся с parent = эта задача (create_task),
   *  сервер линкует подзадачу; связь видна в блоке связей. */
  const createRelated = () => {
    if (!task) return;
    const text = window.prompt(
      "Опишите связанную задачу — она будет привязана к этой как подзадача:",
      "",
    );
    if (!text || !text.trim()) return;
    void runAction("related", async () => {
      const created = await createTask({ text: text.trim(), source: "web", parent: task.id });
      onSelect(created.id);
    });
  };

  // баг 23.10: заметка владельца появлялась в чате с запозданием (ждали
  // WS task:status). Composer после успешной отправки шлёт task:note-sent —
  // перечитываем задачу сразу, WS остаётся фолбэком для чужих изменений.
  useEffect(() => {
    const onNoteSent = (e: Event) => {
      const id = (e as CustomEvent<{ id?: string }>).detail?.id;
      if (id === taskId) void refreshTask();
    };
    window.addEventListener("task:note-sent", onNoteSent);
    return () => window.removeEventListener("task:note-sent", onNoteSent);
  }, [taskId, refreshTask]);

  useEffect(() => {
    let closed = false;
    const reads = taskReads.current;
    // Каждая выбранная задача открывается сверху, не наследуя позицию
    // прокрутки предыдущей задачи.
    if (outerRef.current) outerRef.current.scrollTop = 0;
    // при смене задачи сбрасываем состояние панели: иначе старая задача
    // висит, пока (и если) грузится новая — и guard ниже мог её оставить
    taskRef.current = null;
    stepBufRef.current = [];
    if (stepFlushRef.current != null) {
      window.cancelAnimationFrame(stepFlushRef.current);
      stepFlushRef.current = null;
    }
    logRef.current = [];
    pinnedRef.current = false;
    jumpedRef.current = null; // T630: на новой задаче автопрыжок снова доступен
    jumpWindowRef.current = 0; // T630: окно докрутки на новой задаче закрыто
    userScrolledRef.current = false;
    setTask(null);
    setLoadFailed(null);
    setSlow(false);
    stopPolling.current = false;
    setChatFilter("all");
    setLog([]);
    setPendingNotes([]);
    void refreshTask();
    // история шагов задачи грузится отдельным запросом: карточка задачи больше
    // не содержит лог (read_task не читает логи — см. фикс 23.10)
    getTaskLog(taskId)
      .then(({ log }) => {
        if (closed) return;
        const text = (log ?? "").trim();
        if (!text || logRef.current.length > 0) return; // живые шаги уже пришли
        // T4041: буфер лога — для панели активности, не для чата
        const list = text.split("\n").map((l) => ({ t: "", ms: 0, line: l })).slice(-LOG_BUFFER);
        logRef.current = list;
        setLog(list);
      })
      .catch(() => {});
    // баг T228 24.10: открытая задача «не обновляется как будто старая».
    // Причины: 1) WS умирал (рестарт сервера/сон ноутбука) и не
    // переподключался — панель молчала до переключения задач; 2) не было
    // страховочного опроса. Теперь: общий менеджер /ws/tasks с авто-реконнектом
    // и бэкоффом (R002, ревью T1502) + перечитывание задачи при обрыве +
    // мягкий опрос раз в 10 с.
    const onMsg = (raw: unknown) => {
      if (closed) return;
      const e = raw as WsEvent;
      if (e.type === "agent:step" && e.task_id === taskId) {
        const buf = stepBufRef.current;
        const prev = buf.length ? buf[buf.length - 1] : logRef.current[logRef.current.length - 1];
        if (prev && prev.line === e.line) return; // дедуп повторных записей
        buf.push({ t: nowTime(), ms: Date.now(), line: e.line });
        if (stepFlushRef.current == null) {
          stepFlushRef.current = window.requestAnimationFrame(() => {
            stepFlushRef.current = null;
            const pending = stepBufRef.current;
            if (!pending.length) return;
            stepBufRef.current = [];
            // T676 (11.11): при выводе при решении задачи лог в чате
            // буфер лога — для панели активности (T4041), не для чата.
            const list = [...logRef.current, ...pending].slice(-LOG_BUFFER);
            logRef.current = list;
            setLog(list);
          });
        }
      } else if (e.type === "agent:steps-clear" && e.task_id === taskId) {
        // Уточнение владельца 30.10 (T331): после публикации готового ответа
        // промежуточные шаги/мысли удаляются из чата — сервер архивирует
        // лог и шлёт это событие. Уточнения и заметки остаются.
        stepBufRef.current = [];
        logRef.current = [];
        setLog([]);
      } else if (e.type === "task:updated" && e.task.id === taskId) {
        applyTask(e.task);
      } else if (e.type === "artifact:created" && e.task_id === taskId) {
        setArtsRetry((n) => n + 1);
      } else if (
        (e.type === "agent:done" || e.type === "task:status") &&
        e.task_id === taskId
      ) {
        if (e.task) applyTask(e.task);
        else void refreshTask();
      }
    };
    // при обрыве сразу перечитываем — могли пропустить события;
    // переподключение делает общий менеджер
    const unsubscribe = subscribeTasksEvents(onMsg, undefined, () => {
      if (closed) return;
      void refreshTask();
    });
    const pollTimer = window.setInterval(() => {
      if (!stopPolling.current && !reads.size && document.visibilityState !== "hidden") {
        void refreshTask();
      }
    }, 10000);
    return () => {
      closed = true;
      unsubscribe();
      for (const controller of reads) controller.abort();
      reads.clear();
      window.clearInterval(pollTimer);
      if (stepFlushRef.current != null) {
        window.cancelAnimationFrame(stepFlushRef.current);
        stepFlushRef.current = null;
        stepBufRef.current = [];
      }
    };
  }, [taskId, applyTask, refreshTask]);

  // После загрузки длинная задача открыта сверху, короткая — уже у низа.
  useLayoutEffect(() => {
    const el = outerRef.current;
    if (el && task?.id === taskId) {
      pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight <= FOLLOW_BOTTOM_PX;
    }
  }, [task?.id, taskId]);

  /** Липкая автопрокрутка живого стрима (уточнение владельца 01.11, T354):
   *  пока задача решается и ход выполнения приходит в реальном времени
   *  (WS agent:step — строки с ms), панель следует за новыми строками вниз.
   *  «Прилипание» решает onOuterScroll (позиция читателя ДО роста контента):
   *  отмотал вверх перечитывать — не дёргаем (исходная бага T354), вернулся
   *  к низу — снова следует. Дистанцию здесь НЕ пересчитываем: в момент
   *  эффекта новая строка уже отрендерена, и высокий шаг (>80px) занижал бы
   *  «у низа» — прежняя версия из-за этого отваливалась на первом же
   *  длинном шаге. Историческая загрузка лога/заметок/итога (строки без
   *  ms) по-прежнему не скроллит. */
  useLayoutEffect(() => {
    const el = outerRef.current;
    const last = log[log.length - 1];
    if (!el || !last || !last.ms) return; // следим только за живым стримом
    if (pinnedRef.current) el.scrollTop = el.scrollHeight;
  }, [log]);
  // Умное обновление (уточнение владельца 19.11, T1188 — «читаешь ответ,
  // а оно туда-сюда дёргается»): контент панели растёт и усаживается под
  // читателем (живые шаги стрима, новое уточнение, архивация лога
  // steps-clear, вставка исторических строк между уточнениями). Если
  // читатель ушёл с низа (не «прилип»), докручиваем панель на дельту
  // высоты — текст под курсором остаётся на месте. Ручная подгрузка старых
  // сообщений (loadOlder) компенсирует позицию сама — её не дублируем;
  // у низа работает липкая автопрокрутка (T354), её тоже не трогаем.
  const contentHeightRef = useRef<{ id: string; tab: DetailTab; h: number } | null>(null);
  useLayoutEffect(() => {
    const el = outerRef.current;
    if (!el || task?.id !== taskId) return;
    const h = el.scrollHeight;
    const prev = contentHeightRef.current;
    if (
      prev && prev.id === taskId && prev.tab === tab && !loadingOlderRef.current &&
      userScrolledRef.current && !pinnedRef.current
    ) {
      const d = h - prev.h;
      if (d !== 0) el.scrollTop += d;
    }
    contentHeightRef.current = { id: taskId, tab, h };
  });

  /** Чат исполнения: уточнения пользователя и шаги агента вперемешку,
   *  отсортированные в ОДНОЙ временной шкале (абсолютный epoch-ms ключ):
   *  · уточнение с серверной меткой — её момент (наивный UTC → parseTs);
   *  · уточнение без метки — сразу после предыдущего (порядок секции
   *    «Уточнения» — хронологический, это порядок добавления);
   *  · шаг из WS — момент получения (Date.now(), показ HH:MM:SS МСК);
   *  · исторические строки лога без времени — связными кусками в порядке
   *    файла после каждого уточнения (порядок строк НЕ переставляется).
   *  Раньше у уточнений ключ был Date.getTime() (~1.7e12), а у шагов —
   *  мс внутри суток (<8e7): все шаги вставали выше уточнений, а шаги без
   *  времени разбрасывались по уточнениям round-robin и перепутывались.
   *  Дубли (строка лога = уточнение или другой строке) и служебный мусор
   *  отфильтровываются.
   *  ВАЖНО: все хуки должны вызываться до условного return «Загрузка…»,
   *  иначе React упадёт на «Rendered fewer/more hooks» → чёрный экран. */
  const timeline = useMemo(() => {
    if (!task) return [];
    type Ev = {
      key: string;
      ts: string;
      sort: number;
      order: number;
      kind: "note" | "step";
      owner: boolean;
      instruction: boolean;
      text: string;
      /** оптимистичное уточнение: ещё не подтверждено сервером (T442) */
      pending?: boolean;
    };
    // Шумные строки лога, которые не показываем в чате: эхо «Возобновлено
    // пользователем…» и «Уточнение N: …» — сами уточнения уже отображены
    const noiseStep = (s: string) =>
      s.startsWith("▶ Возобновлено пользователем") ||
      s.includes("счётчик попыток сброшен") ||
      /^Уточнение\s*[0-9A-Za-zа-яА-Я]?\s*:/.test(s.trim());
    /** Одиночная строка-время («18:34:01») — артефакт вставки, не сообщение. */
    const bareTime = /^\d{1,2}:\d{2}(:\d{2})?$/;
    const notes = task.notes ?? [];
    const seenNotes = new Set<string>();
    const noteEvents: Ev[] = [];
    let lastNoteSort = 0;
    notes.forEach((n, i) => {
      const m = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}):\s*(.*)$/s.exec(n.trim());
      // «⏎» — артефакт старой свёртки переносов на сервере; разворачиваем,
      // иначе старые многострочные отчёты (таблицы) — одна строка-каша.
      const text = humanizeIso((m ? m[2] : n).trim()).replace(/\s*⏎\s*/g, "\n");
      if (!text || bareTime.test(text)) return;
      if (!m && noiseStep(text)) return; // служебные строки без метки — мусор
      if (seenNotes.has(n)) return; // повтор той же записи из транспорта
      seenNotes.add(n); // одинаковый текст в другом раунде — отдельная реплика
      let sort = 0;
      if (m) {
        const d = parseTs(m[1]);
        if (d) sort = d.getTime();
      }
      if (!sort) sort = lastNoteSort; // без метки — после предыдущего уточнения
      else lastNoteSort = sort;
      const registryTag = /\[registry:([^\]]+)\]/.exec(text)?.[1];
      const {owner, kind} = noteInfo(text);
      noteEvents.push({
        owner,
        instruction: owner && (!kind || kind === "объём" || kind === "решение"),
        key: registryTag ? `registry:${registryTag}` : `n:${n}`,
        ts: m ? fmtMskHMS(m[1]) : "",
        sort,
        order: i,
        // системные строки (▶/✔/⚠…) в секции уточнений — это шаги, а не
        // реплики пользователя: показываем их слева как ход выполнения
        kind: /^[✔▶⏱✖⚠→]/.test(text) ? "step" : "note",
        text,
      });
    });
    // T4041: сырые строки живого лога больше не льются в чат — их показывает
    // компактная панель активности (AgentActivity) под лентой; полный лог —
    // на вкладках «Хроника»/«Журнал». Чат — переписка и системные заметки.
    let timelineOut: Ev[] = noteEvents;
    // оптимистичные уточнения — всегда в конце ленты (самые свежие)
    if (pendingNotes.length) {
      timelineOut = [
        ...timelineOut,
        ...pendingNotes.map((p, i) => ({
          key: p.key,
          ts: "",
          sort: Date.now() + i,
          order: notes.length + i,
          kind: "note" as const,
          owner: true, instruction: true,
          text: p.text,
          pending: true,
        })),
      ];
    }
    return timelineOut;
  }, [task, pendingNotes]);

  // Серверная истина для clarify-карточек (T961, уточнение владельца 14.11):
  // тексты заметок чата — карточка в любом браузере видит, что ответ
  // отправлен, и восстанавливает выборы при правке (ответ T957 уходит
  // заметкой, а localStorage другого origin её не знает).
  const answerNotes = useMemo(
    () => timeline.filter((e) => e.kind === "note").map((e) => e.text),
    [timeline],
  );

  // R2 (T1046, владелец 16.11): задача с неотвеченной clarify-формой при
  // открытии показывает ДИАЛОГ с вопросами, а не итоговый результат —
  // владелец сразу видит, что от него ждут ответа. Форма — та же
  // ClarifyCard (ответ уходит заметкой и возвращает задачу в работу).
  // Диалог закрывается крестом/кликом мимо и снова открывается кнопкой.
  // T1092 (владелец 17.11): «форма всегда, когда требуется ответ».
  // Ищем последнюю неотвеченную карточку С КОНЦА: заметки агента поверх
  // карточки («Итоговый ответ», статус ревью) её не прячут — снимает
  // признак только ответ владельца (инцидент T788 16.11: карточка 14:40
  // перекрыта «Итоговым ответом» 14:41). Статусы: waits_owner, blocked,
  // review — везде, где вопрос владельца ещё не отвечен.
  const [clarifyDialogOff, setClarifyDialogOff] = useState<string | null>(null);
  useEffect(() => setClarifyDialogOff(null), [taskId]);
  const pendingClarify = useMemo(() => {
    if (!task) return null;
    // Выполненная задача не требует новых действий; карточки в чате — история.
    if (!["waits_owner", "blocked", "review"].includes(task.status)) return null;
    if (task.pending_clarify !== undefined) {
      const card = task.pending_clarify;
      return card && typeof card.key === "string" && card.key
        && Number.isInteger(card.note_index) && card.note_index >= 0
        && typeof card.json === "string" && parseClarifyPayload(card.json) ? card : null;
    }
    return findPendingClarifyState(answerNotes);
  }, [task, answerNotes]);
  const pendingClarifyJson = pendingClarify?.json ?? null;
  const pendingClarifyKey = pendingClarify ? `${taskId}:${pendingClarify.key}` : null;
  const showClarifyDialog =
    Boolean(pendingClarifyJson) && clarifyDialogOff !== pendingClarifyKey;

  // Окно чата (T442): длинная переписка (сотни событий, отчёты по 50-100 КБ
  // маркдауном) рендерилась вся сразу — открытие задачи подвисало на секунды.
  // Показываем последние CHAT_WINDOW событий; ранние — по кнопке «показать ещё».
  const [chatLimit, setChatLimit] = useState(120);
  useEffect(() => setChatLimit(120), [taskId]);
  const timelineSizeRef = useRef<{ id: string; size: number } | null>(null);
  const previousSize = timelineSizeRef.current;
  const timelineGrowth = previousSize?.id === taskId ? Math.max(0, timeline.length - previousSize.size) : 0;
  // Новые события не вытесняют сообщения, которые читатель уже открыл.
  useLayoutEffect(() => {
    if (!task || task.id !== taskId) return;
    const prev = timelineSizeRef.current;
    if (prev?.id === taskId && timeline.length > prev.size) {
      setChatLimit((n) => n + timeline.length - prev.size);
    }
    timelineSizeRef.current = { id: taskId, size: timeline.length };
  }, [task, taskId, timeline.length]);
  const timelineFiltered = useMemo(
    () =>
      chatFilter === "all"
        ? timeline
        : timeline.filter((e) => chatFilter === "owner" ? e.kind === "note" && e.instruction
          : e.kind === (chatFilter === "notes" ? "note" : "step")),
    [timeline, chatFilter],
  );
  const executionSpeechText = useMemo(
    () => tab === "dialog" ? timelineFiltered.map((event) => {
      const speaker = event.kind === "step" ? "Ход выполнения" : event.owner ? "Вы" : "Ассистент";
      return speaker + ". " + event.text.replace(/^\[агент\]\s*/, "");
    }).join("\n") : "",
    [timelineFiltered, tab],
  );
  const timelineHidden = Math.max(0, timelineFiltered.length - chatLimit - timelineGrowth);
  const timelineShown = timelineHidden > 0 ? timelineFiltered.slice(timelineHidden) : timelineFiltered;
  const registryEvent = useMemo(() => {
    for (let i = timeline.length - 1; i >= 0; i--) {
      if (/(?:^|\n)\s*```threads(?:\s|$)|\[registry:[^\]]+\]/.test(timeline[i].text)) return timeline[i];
    }
    return null;
  }, [timeline]);
  // Уточнение владельца 14.11 17:23: реестр тредов дежурства — отдельной
  // вкладкой (полноразмерным), а не внутри чата. Встроенный ```threads-снимок
  // заметки-реестра — источник данных по умолчанию; живое чтение threads.json
  // ThreadRegistry делает сам (опрос раз в 20 с).
  const registryJson = useMemo(() => {
    if (!registryEvent) return "";
    const m = /```threads[^\n]*\n([\s\S]*?)(?:\n```|$)/.exec(registryEvent.text);
    return m ? m[1] : "";
  }, [registryEvent]);
  // Уточнение владельца 14.11 17:54: вкладка «Реестр» — только у задач со
  // скилом Дежурство (конфигурация доп. вкладок — web/src/ui/extraTabs.ts).
  const registryTabAvail = useMemo(() => hasExtraTab(task, "registry"), [task?.id, task?.skill]);
  // Уточнение владельца 14.11 17:23: реестр больше не рендерится внутри чата
  // (дублировал вкладку и «съедал» переписку) — заметки-реестры в диалоге
  // заменяет компактный переход на вкладку «Реестр». Без вкладки (задача не
  // из дежурства) блок остаётся в чате как обычная заметка.
  const isRegistryText = useCallback(
    (text: string) => registryTabAvail && isExtraTabText(task, text),
    [registryTabAvail, task?.id, task?.skill],
  );

  // Серверная подгрузка старых сообщений (T657): кнопка над чатом добирает
  // предыдущий чанк уточнений; клиентское окно рендера расширяем на размер
  // чанка, чтобы подгруженное сразу было видно. Позицию скролла сохраняем:
  // вставка сверху по умолчанию уезжает вместе с читателем.
  const [loadingOlder, setLoadingOlder] = useState(false);
  const loadingOlderRef = useRef(false);
  const loadOlder = useCallback(async () => {
    const cur = taskRef.current;
    if (!cur || cur.id !== taskId || loadingOlderRef.current) return;
    const off = cur.notes_offset ?? 0;
    if (off <= 0) return;
    loadingOlderRef.current = true;
    setLoadingOlder(true);
    const outer = outerRef.current;
    const keep = outer ? { st: outer.scrollTop, sh: outer.scrollHeight } : null;
    try {
      const chunk = await getTaskNotes(taskId, off, NOTES_PAGE);
      let t = taskRef.current;
      if (!t || t.id !== taskId || (t.notes_offset ?? 0) !== off) return;
      const added = chunk.notes?.length ?? 0;
      if (!added) {
        t = { ...t, notes_offset: 0 }; // старых сообщений больше нет
        taskRef.current = t;
        setTask(t);
        return;
      }
      t = { ...t, notes: [...chunk.notes, ...(t.notes ?? [])], notes_offset: chunk.offset };
      taskRef.current = t;
      setTask(t);
      setChatLimit((n) => n + added);
      if (outer && keep) {
        requestAnimationFrame(() => {
          const d = outer.scrollHeight - keep.sh;
          if (d > 0) outer.scrollTop = keep.st + d;
        });
      }
    } catch {
      /* ошибка сети — кнопка остаётся, можно нажать ещё раз */
    } finally {
      loadingOlderRef.current = false;
      setLoadingOlder(false);
    }
  }, [taskId]);

  // T630: автопрыжок к итогу при открытии решённой задачи с результатом
  // (один раз на открытие; в уже открытой панели — при переходе в
  // done/blocked). Решающейся задаче и задачам без результата не мешаем:
  // там работает липкая автопрокрутка живого стрима (T354).
  useEffect(() => {
    if (!task || jumpedRef.current === task.id) return;
    const finished =
      task.status === "done" ||
      task.status === "blocked" ||
      task.status === "waits_owner";
    if (!finished || !task.result) return;
    jumpedRef.current = task.id;
    if (userScrolledRef.current && !pinnedRef.current) return;
    // Уточнение владельца 09.11: задача дорешалась, пока панель открыта
    // (владелец «сидит над задачей»), — чат сам должен оказаться у ответа.
    // Финальный отчёт прилетает заметкой ПОСЛЕ agent:done и сдвигает блок
    // «Итог» вниз из-под глаз, поэтому прыжок повторяется на каждое
    // изменение контента, пока открыто окно докрутки, и прекращается,
    // если читатель скроллит сам.
    userScrolledRef.current = false;
    jumpWindowRef.current = Date.now() + 2000;
    jumpToResult();
  }, [task, jumpToResult]);

  // T630: пока окно докрутки открыто — догоняющий контент (финальный отчёт,
  // steps-clear, «показать ещё») снова ведёт панель к блоку «Итог».
  useEffect(() => {
    if (!task || Date.now() > jumpWindowRef.current) return;
    if (userScrolledRef.current || !resultRef.current) return;
    jumpToResult();
  }, [task, log, chatLimit, jumpToResult]);

  // T630: ручной скролл читателя (колесо/тач/клавиши) закрывает автодокрутку;
  // программный прыжок эти события не поднимает. Скролл-контейнер появляется
  // после загрузки задачи — вешаем слушатели по факту рендера панели.
  const taskLoaded = task != null;
  useTaskOpenPaint(taskId, task?.id === taskId, outerRef);
  useEffect(() => {
    const el = outerRef.current;
    if (!el) return;
    const mark = () => {
      userScrolledRef.current = true;
      jumpWindowRef.current = 0;
      pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight <= FOLLOW_BOTTOM_PX;
    };
    el.addEventListener("wheel", mark, { passive: true });
    el.addEventListener("touchmove", mark, { passive: true });
    el.addEventListener("keydown", mark);
    el.addEventListener("pointerdown", mark);
    return () => {
      el.removeEventListener("wheel", mark);
      el.removeEventListener("touchmove", mark);
      el.removeEventListener("keydown", mark);
      el.removeEventListener("pointerdown", mark);
    };
  }, [taskLoaded]);

  // T630: контент панели изменился (задача загрузилась, чат вырос,
  // раскрыли ранние события) — пересчитать видимость плавающих кнопок.
  useEffect(() => {
    updateNav();
  }, [task, log, chatLimit, tab, updateNav]);

  const unavailable = loadFailed === "missing" || loadFailed === "denied";
  const summary = task?.id === taskId ? task : unavailable ? undefined : tasks.find((t) => t.id === taskId);
  const status = summary?.status;
  const composer = useMemo(() => status && renderComposer?.(status), [status, renderComposer]);

  if (!task || task.id !== taskId) {
    return (<>
      <aside className="flex-1 min-w-0 border-l border-edge bg-panel text-muted text-sm">
        <div className="p-3 pb-2 border-b border-edge">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <div className="text-xs">{taskId}</div>
              {summary && (
                <h2 className="text-xs font-medium leading-tight text-text">
                  {summary.title || capFirst(taskDescription(summary.text || "")).slice(0, 120)}
                </h2>
              )}
            </div>
            <div>
              <button type="button" aria-label="Закрыть карточку" onClick={onClose}
                className="shrink-0 rounded-md px-2 hover:bg-panel-2">✕</button>
            </div>
          </div>
        </div>
        <div className="p-3">
          {summary && (slow || loadFailed) && (
            <div className="mb-4 rounded-lg border border-edge bg-panel-2 p-3 text-xs">
              <p>По данным списка · {STATUS_LABEL[summary.status]}</p>
              <p className="mt-1 whitespace-pre-wrap break-words text-text">
                {taskPause(summary) || summary.result?.slice(0, 360) || taskDescription(summary.text || "").slice(0, 360)}
              </p>
            </div>
          )}
          {loadFailed ? (
            <div className="space-y-2">
              <p role="alert">{loadFailed === "timeout" ? "Сервер не ответил за 8 секунд. Повторим загрузку автоматически."
                : loadFailed === "missing" ? "Задача не найдена. Проверьте ссылку."
                : loadFailed === "denied" ? "Нет доступа к этой задаче. Проверьте авторизацию."
                : "Не удалось загрузить задачу. Повторим загрузку автоматически."}</p>
              <button type="button" className="rounded-md border border-edge px-2.5 py-1.5 hover:bg-panel-2"
                onClick={() => { getTaskOpenRecorder().retry(taskId); setLoadFailed(null); setSlow(false); stopPolling.current = false; void refreshTask(); }}>
                Повторить загрузку
              </button>
            </div>
          ) : <p role="status">{slow ? "Сервер отвечает медленно. Загружаем историю…" : "Загружаем задачу…"}</p>}
        </div>
      </aside>
      {composer}
    </>);
  }

  // Короткое название в шапке (T906): серверный title (≤120 симв., автогене-
  // рация из описания); у старых задач без title — клип текста. Полное
  // описание — вкладкой «Описание» (уточнение владельца 14.11 17:25).
  const TITLE_LIMIT = 120;
  // Уточнение владельца 14.11 17:55: во вкладке «Описание» — только описание
  // задачи, без служебных секций («## Уточнения», «## Журнал», …).
  const descText = capFirst(taskDescription(task.text || ""));
  const shortTitle = legacyPlan(task) ? previewTitle : task.title
    ? task.title
    : descText.slice(0, TITLE_LIMIT) + (descText.length > TITLE_LIMIT ? "…" : "");

  const children: Task[] = (task.children ?? [])
    .map((id) => tasks.find((t) => t.id === id))
    .filter((t): t is Task => Boolean(t));
  const isParent = (task.children ?? []).length > 0;
  /** Задача завершена (решена/заблокирована/отложена) — тогда показываем итог. */
  const isFinished =
    task.status === "done" ||
    task.status === "blocked" ||
    task.status === "waits_owner" ||
    task.status === "dropped";

  /** Статус задачи — коротко, для чипа в строке кнопок (T016). */
  const doneChildren = children.filter((c) => c.status === "done").length;
  // Единая палитра статусов (Этап 10, T522): цвет и подпись — из ui/status.ts
  // и types.ts STATUS_LABEL. Раньше локальные копии расходились с карточками
  // (in_progress зелёным вместо янтарного, «Заблокировано» вместо
  // «Ждёт владельца»).
  const statusDot = statusDotCls(task.status);
  const statusLabel = legacyPlan(task) ? "Только проверка" : pendingClarifyJson ? statusText("waits_owner") : isParent && task.status === "open"
    ? `Собирается ${doneChildren}/${children.length}`
    : statusText(task.status);
  const caps = taskCapabilities(task);
  /** Подсказка на чипе статуса — полная формулировка. */
  const statusHint =
    task.status === "in_progress"
      ? task.assignee
        ? `Решается прямо сейчас — агент «${task.assignee}»`
        : "Решается прямо сейчас"
      : task.status === "review"
        ? "Идёт кросс-агентное ревью результата — итог после цикла ревью"
        : task.status === "waits_owner"
          ? "Требует действия владельца — ответьте в чате задачи"
          : task.status === "done"
            ? "Решено"
            : task.status === "blocked"
              ? pendingClarifyJson ? "Нужен ваш ответ на вопросы исполнителя"
                : "Выполнение приостановлено — причина и следующие действия ниже"
              : isParent
                ? `Собирается из подзадач: ${doneChildren}/${children.length} готово`
                : "В очереди — ждёт решения";

  /** Фаза 2: deps этапа выполнены (все/any по join) — по карточкам детей. */
  const stageReady = (c: Task): boolean => {
    const deps = c.stage_deps ?? [];
    if (!deps.length) return true;
    const byName = new Map<string, Task>();
    for (const ch of children) if (ch.stage_name) byName.set(ch.stage_name, ch);
    const ok = deps.map((d) => byName.get(d)?.status === "done");
    return (c.stage_join || "all") === "any" ? ok.some(Boolean) : ok.every(Boolean);
  };

  const runAll = async () => {
    if (!children.length) return;
    setRunningAll(true);
    try {
      await Promise.all(children.map((c) => runTask(c.id)));
    } catch (e) {
      console.error("run all failed", e);
    } finally {
      setRunningAll(false);
    }
  };

  // A1/A3 (T967, Фаза A): доступность вкладок по содержимому задачи —
  // пустые не показываются; активная вкладка — выбранная или «Диалог».
  // Уточнение владельца (T967): ответ из чата тоже делает вкладку «Результат»
  // доступной, даже если release-выжимка пуста.
  const hasResult =
    Boolean(task.result || finalAnswer || contract?.result.summary || arts.length) || children.some((c) => c.result);
  const resultTabAvail = isFinished && hasResult;
  const stagesTabAvail = isParent || children.length > 0 || Boolean(task.parent);
  const logTabAvail = Boolean(
    task.history?.length ||
      task.next_claim_after ||
      task.dead_lettered ||
      task.executor?.provider ||
      (cost?.ok ?? false),
  );
  const tabs: DetailTab[] = [
    ...(resultTabAvail ? (["result"] as DetailTab[]) : []),
    "dialog",
    ...(registryTabAvail && registryEvent ? (["registry"] as DetailTab[]) : []),
    // Уточнение владельца 14.11 17:25: описание — отдельной вкладкой
    // вместо кнопки в строке действий.
    ...(descText ? (["description"] as DetailTab[]) : []),
    ...(((task.plan?.length ?? 0) > 0 ? ["plan"] : []) as DetailTab[]),
    ...(stagesTabAvail ? (["stages"] as DetailTab[]) : []),
    // Машина времени выполнения (T1498): хроника попыток и их сравнение
    ...(logTabAvail ? (["timeline"] as DetailTab[]) : []),
    "files",
    ...(logTabAvail ? (["log"] as DetailTab[]) : []),
  ];
  const activeTab: DetailTab = tabs.includes(tab) ? tab : "dialog";
  const showApproval = activeTab === "result" && approvalRun(task);
  // синхронизация для колбэков/эффектов (jumpToResult читает без замыкания)
  tabRef.current = activeTab;

  return (<>
    <aside className="task-detail border-l border-edge bg-panel flex flex-1 min-h-0 flex-col overflow-hidden min-w-0 relative">
      {/* Заголовок и описание */}
      <div className="detail-header p-3 pb-2 border-b border-edge shrink-0" data-expanded={moreActions}>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="text-[0.75rem] text-muted flex items-center gap-2 flex-wrap">
              {task.id}
            </div>
            {/* Короткое название (T906) — мелкое (12px), шапка не «отъедает»
                место под переписку (T016); полное описание — вкладкой
                «Описание». */}
            <h2 className="text-xs font-semibold leading-snug text-text" title={shortTitle}>
              {shortTitle}
            </h2>
            <TaskRelations task={task} tasks={tasks} onSelect={onSelect} />
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            {task.status === "in_progress" && task.assignee && (
              <span
                className="px-2 py-0.5 rounded-md text-xs font-medium bg-amber-500/15 text-amber-300"
                title={`Задачу решает агент «${task.assignee}»`}
              >
                ⚡ {task.assignee}
              </span>
            )}
            {/* Полная стоимость и скорость (assistant-013, T740): фазы времени
                (очередь / решение / модель / инструменты / владелец) + unknown.
                Блок «Потребление ИИ» (T620) удалён — дублировал токены здесь
                (уточнение владельца, T753, 12.11). */}
            {/* Избранное (T3530): звезда рядом с кнопкой закрытия */}
            <button
              onClick={() => toggleFavorite(task.id)}
              title={favorites.includes(task.id) ? "Убрать из избранного" : "В избранное"}
              aria-label={favorites.includes(task.id) ? `Убрать ${task.id} из избранного` : `Добавить ${task.id} в избранное`}
              aria-pressed={favorites.includes(task.id)}
              className={
                "w-6 h-6 rounded-md flex items-center justify-center text-sm " +
                (favorites.includes(task.id)
                  ? "text-amber-300 hover:bg-edge"
                  : "text-muted hover:text-accent-2 hover:bg-edge")
              }
            >
              {favorites.includes(task.id) ? "★" : "☆"}
            </button>
            <button
              onClick={onClose}
              title="Закрыть задачу (вернуться к списку)"
              aria-label="Закрыть задачу (вернуться к списку)"
              className="w-6 h-6 rounded-md flex items-center justify-center
                text-muted hover:text-text hover:bg-edge text-sm"
            >
              ✕
            </button>
          </div>
        </div>
        {isParent && (
          <div className="mt-1 text-xs text-muted">
            Разбита на {children.length} подзадач — результаты собираются в эту
            задачу автоматически.
          </div>
        )}
        {/* Статус задачи — в одной строке с кнопками управления (T016).
            Раньше отдельный блок «Живой статус» занимал 3-4 строки над
            кнопками; теперь метка статуса стоит слева в той же строке,
            а детали (кто решает, аренда, исполнитель) — тонкой строкой ниже. */}
        <div className="detail-actions mt-2 flex flex-wrap items-stretch gap-1.5">
          <span
            className="shrink-0 flex items-center gap-1.5 rounded-lg border border-edge
              bg-panel-2 px-2.5 text-xs font-medium text-text whitespace-nowrap"
            title={statusHint}
          >
            <span className={"h-2 w-2 rounded-full shrink-0 " + statusDot} />
            {statusLabel}
          </span>
          {task.status === "in_progress" ? (
            <button
              onClick={doStop}
              disabled={actionBusy !== null}
              className="flex-1 py-1.5 rounded-lg bg-rose-500/15 text-rose-300 text-sm
                hover:bg-rose-500/25 disabled:opacity-40"
            >
              {actionBusy === "stop" ? "Останавливаю…" : "⏹ Остановить"}
            </button>
          ) : task.status === "scheduled" ? (
            <span className="flex-1 min-w-0 text-xs text-muted rounded-lg bg-panel-2 border border-edge flex items-center justify-center px-2 truncate">
              Шаблон по расписанию — экземпляры создаются автоматически
            </span>
          ) : task.status === "beta" ? (
            <button
              onClick={doConfirmBeta}
              disabled={actionBusy !== null}
              title="Все этапы собраны — подтвердить результат (beta → done). Замечания — ответом в чат"
              className="flex-1 py-1.5 rounded-lg bg-emerald-500/20 text-emerald-300 text-sm font-medium
                hover:bg-emerald-500/30 disabled:opacity-40"
            >
              {actionBusy === "confirm" ? "Подтверждаю…" : "✅ Подтвердить бета"}
            </button>
          ) : task.status === "done" || task.status === "dropped" ? null : (
            <button
              onClick={pendingClarifyJson ? () => setClarifyDialogOff(null)
                : task.status === "blocked" || task.status === "waits_owner" ? doResume
                : doRun}
              disabled={actionBusy !== null}
              title={caps.runBlockReason}
              className="flex-1 min-w-[9rem] py-1.5 rounded-lg bg-accent text-white text-sm font-medium
                hover:bg-accent-2 disabled:opacity-40"
            >
              {actionBusy === "run" || actionBusy === "resume" ? "Запускаю…"
                : pendingClarifyJson ? "Ответить на вопросы"
                  : task.status === "blocked" || task.status === "waits_owner" ? "Вернуть в очередь"
                  : isParent ? "▸ Решать все" : "▶ Решать"}
            </button>
          )}
          <button type="button" aria-expanded={moreActions} aria-label="Дополнительные действия с задачей"
            className="detail-more items-center justify-center rounded-lg border border-edge text-muted"
            onClick={() => setMoreActions((open) => !open)}>
            <Icon name="more" />
          </button>
          {/* Отмена — у любой живой задачи очереди (open/blocked/scheduled/
              in_progress); у решённых (done/dropped/archived) не нужна. */}
          {task.status !== "done" && task.status !== "dropped" && task.status !== "archived" && (
            <button
              onClick={doCancel}
              disabled={actionBusy !== null}
              aria-label="Отменить задачу"
              title={
                task.status === "scheduled"
                  ? "Отменить шаблон: экземпляры по расписанию больше не создаются"
                  : "Отменить задачу (статус «отменена»)"
              }
              className="detail-secondary shrink-0 px-3 rounded-lg border border-rose-500/30 text-rose-300 text-sm
                hover:bg-rose-500/15 disabled:opacity-40"
            >
              {actionBusy === "cancel" ? "…" : "✕"}
            </button>
          )}
          {/* Архив и оценка — прижаты вправо (ml-auto), когда основной кнопки
              нет (задача уже решена — статус показывает чип слева). */}
          <div className="detail-secondary ml-auto flex flex-wrap items-stretch gap-1.5">
            {task.status !== "in_progress" && (
              <button
                onClick={doArchive}
                disabled={actionBusy !== null}
                aria-label={task.status === "archived" ? "Вернуть из архива" : "Убрать в архив"}
                title={
                  task.status === "archived"
                    ? "Вернуть из архива"
                    : "Убрать в архив"
                }
                className="shrink-0 px-3 rounded-lg border border-edge text-muted text-sm
                  hover:border-accent-2/40 hover:text-text"
              >
                {task.status === "archived" ? "↩" : "🗄"}
              </button>
            )}
            <div
              className="flex shrink-0 rounded-lg border border-edge overflow-hidden"
              title={
                "Оценить результат" +
                (typeof task.feedback_score === "number"
                  ? ` · текущая: ${task.feedback_score > 0 ? "+" : ""}${task.feedback_score}`
                  : "")
              }
            >
              {[-1, 0, 1].map((score, i) => (
                <button
                  key={score}
                  onClick={() => submitFeedback(score)}
                  disabled={feedbackSending}
                  title={
                    score < 0
                      ? "Плохо"
                      : score === 0
                        ? "Нейтрально"
                        : "Хорошо"
                  }
                  className={`px-2.5 py-1.5 text-sm text-muted hover:text-text hover:bg-panel-2 disabled:opacity-40 ${
                    i > 0 ? "border-l border-edge" : ""
                  }`}
                >
                  {score < 0 ? "👎" : score === 0 ? "🙂" : "👍"}
                </button>
              ))}
            </div>
          </div>
        </div>
        {actionMsg && (
          <div
            className={
              "mt-1 text-xs " + (actionMsg.startsWith("✖") ? "text-bad" : "text-emerald-400")
            }
          >
            {actionMsg}
          </div>
        )}

        {task.kind !== "skill" && <div className="detail-secondary mt-1 flex items-center gap-2 text-[0.75rem] text-muted">
          <label className="flex flex-wrap items-center gap-1.5">
            <span>Кто может взять:</span>
            <select
              value={(["any", "claude", "codex", "opencode"].includes(task.runner ?? "")
                ? task.runner
                : "any")}
              disabled={!caps.canEditRunner}
              onChange={async (e) => {
                try {
                  const updated = await patchTask(task.id, { runner: e.target.value });
                  applyTask(updated);
                } catch (error) {
                  console.error("runner update failed", error);
                }
              }}
              className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs text-text outline-none focus:border-accent disabled:opacity-50"
              title={caps.runnerEditReason ?? "Кто может взять задачу из очереди"}
            >
              <option value="any">Любой</option>
              <option value="claude">Claude</option>
              <option value="codex">Codex</option>
              <option value="opencode">OpenCode</option>
            </select>
          </label>
        </div>}

        {/* Детали статуса — одной тонкой строкой под кнопками: кто решает,
            до какого времени аренда, кто исполнитель (T016). */}
        {(task.status === "in_progress" && task.assignee) ||
        task.executor?.provider ? (
          <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[0.75rem] text-muted">
            {task.executor?.provider && (
              <span className="truncate">
                исполнитель: {task.executor.provider}/{task.executor.model}
              </span>
            )}
          </div>
        ) : null}
        {/* Ожидает решения (assistant-012): заблокированная задача и текущий
            шаг плана видны в шапке — не надо искать их по чату. */}
        <TaskBlockerNotice task={task} hasQuestions={Boolean(pendingClarifyJson)}
          busy={actionBusy !== null} onAnswer={() => setClarifyDialogOff(null)}
          onExplain={doExplainBlocker} onResume={doResume} />
        {task.status === "review" && (
          <div className="mt-1 text-xs text-cyan-300">
            Другой агент проверяет результат. Ответ появится после проверки.
          </div>
        )}
      </div>

      {!showApproval && (task.inbox_event || task.loom_run || task.formula_pin?.formula) &&
        <div className="shrink-0 max-h-[42dvh] overflow-auto p-2 space-y-2 text-xs">
          {task.inbox_event && <details>
            <summary className="cursor-pointer">Контекст входящего · {task.inbox_event.data.item_id}</summary>
            <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-all">{JSON.stringify(task.inbox_event,null,2)}</pre>
          </details>}
          {task.loom_run ? <LoomRun key={task.loom_run} id={task.loom_run} compact pin={task.formula_pin}/> :
            task.formula_pin?.formula && <FormulaView key={task.id} pin={task.formula_pin} required/>}
        </div>}
      {/* A1 (T967, Фаза A): вкладки панели задачи — состав зависит от задачи
          (пустые не показываются); активная вкладка подсвечивается рамкой. */}
      <div
        role="tablist"
        aria-label="Разделы задачи"
        className="detail-tabs shrink-0 border-b border-edge px-3 flex gap-x-1 overflow-x-auto"
      >
        {tabs.map((t) => (
          <button
            key={t}
            role="tab"
            aria-selected={activeTab === t}
            onClick={(event) => {
              switchTab(t);
              event.currentTarget.scrollIntoView?.({ block: "nearest", inline: "nearest" });
            }}
            className={
              "shrink-0 px-2.5 py-2 text-xs border-b-2 transition-colors " +
              (activeTab === t
                ? "border-accent text-text font-medium"
                : "border-transparent text-muted hover:text-text")
            }
          >
            {TAB_LABEL[t]}
          </button>
        ))}
      </div>

      <div
        ref={outerRef}
        data-task-content-id={task.id}
        onScroll={onOuterScroll}
        className="flex-1 min-h-0 overflow-auto p-4 space-y-4"
      >
        {/* A1/A3 (T967, Фаза A): контент панели по вкладкам — состав вкладок
            зависит от задачи (пустые не показываются), фокус по статусу:
            завершённая открывается на "Результате", активная — на "Диалоге".
            Технические блоки (стоимость, история, расписание) ушли на вкладку
            "Журнал" и не отодвигают итог (мастер-промпт §11.3). */}
        {activeTab === "result" && (
          <>
            {showApproval && <div ref={resultRef}>
              <LoomRun key={task.loom_run} id={task.loom_run!} compact pin={task.formula_pin}/>
              {task.inbox_event && <details className="mt-2 text-xs">
                <summary>Контекст входящего · {task.inbox_event.data.item_id}</summary>
                <pre className="whitespace-pre-wrap break-all">{JSON.stringify(task.inbox_event,null,2)}</pre>
              </details>}
            </div>}
            {/* A2: итог — ПЕРВЫЙ блок завершённой задачи, виден сразу после
                заголовка. Действия результата (A4) — рядом с заголовком:
                копировать, создать связанную задачу, озвучить. */}
            {!showApproval && (finalAnswer || task.result || contract?.result.summary || children.length > 0) && (
              <div ref={resultRef} className="rounded-lg border border-accent/40 bg-accent/5 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
                  <div className="text-xs text-muted">
                    {finalAnswer ? "📌 Ответ по задаче" : "📌 Итог / результат"}
                  </div>
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    {(finalAnswer || task.result || contract?.result.summary) && (
                      <>
                      <button
                        onClick={copyResult}
                        title="Скопировать результат в буфер обмена"
                        className="px-2 py-0.5 rounded-md text-xs font-medium border border-edge bg-panel-2 text-muted hover:text-accent hover:border-accent/60 whitespace-nowrap"
                      >
                        Копировать
                      </button>
                      <button
                        onClick={() =>
                          openMarkdownFullscreen({
                            text: finalAnswer
                              ?? (task.result ? prettyResult(task.result) : contract?.result.summary ?? ""),
                            title: finalAnswer ? "Ответ по задаче" : "Итог / результат",
                          })
                        }
                        title="На весь экран"
                        className="px-2 py-0.5 rounded-md text-xs font-medium border border-edge bg-panel-2 text-muted hover:text-accent hover:border-accent/60 whitespace-nowrap"
                      >
                        ⛶
                      </button>
                      </>
                    )}
                    <button
                      onClick={createRelated}
                      disabled={actionBusy !== null}
                      title="Создать связанную задачу — она привяжется к этой как подзадача"
                      className="px-2 py-0.5 rounded-md text-xs font-medium border border-edge bg-panel-2 text-muted hover:text-accent hover:border-accent/60 whitespace-nowrap disabled:opacity-40"
                    >
                      {actionBusy === "related" ? "…" : "Связанная задача"}
                    </button>
                  </div>
                </div>
                {(finalAnswer || task.result || contract?.result.summary) && (
                  <div className="mb-3">
                    <TaskResultSpeech
                      text={finalAnswer ?? (task.result ? prettyResult(task.result) : contract?.result.summary ?? "")}
                      label="Прослушать итог" hideCopy
                    />
                  </div>
                )}
                {children.length > 0 && (
                  <div className="space-y-2 mb-3">
                    <div className="text-[0.75rem] text-muted">
                      Результаты по этапам ({children.filter((c) => c.status === "done").length}/
                      {children.length} готово)
                    </div>
                    {children.map((c) => (
                      <div
                        key={c.id}
                        className="rounded-lg bg-panel-2 border border-edge p-2"
                      >
                        <div className="speech-line speech-stage mb-1">
                          <div className="text-[0.75rem] text-muted min-w-0 truncate">
                            {c.id} · {STATUS_LABEL[c.status]} ·{" "}
                            {c.executor?.provider || "исполнитель"}/
                            {c.executor?.model || "—"}
                          </div>
                          {c.result && (
                            <TaskResultSpeech text={prettyResult(c.result)} label="Прослушать этап" compact />
                          )}
                        </div>
                        <div className="min-w-0 flex-1 text-sm text-text">
                          {c.result ? (
                            <Markdown text={prettyResult(c.result)} />
                          ) : (
                            <span className="text-muted">— результата нет —</span>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
                {finalAnswer ? (
                  <>
                    <Markdown text={finalAnswer} />
                    {task.result && (
                      <details className="mt-3">
                        <summary className="cursor-pointer select-none text-xs text-muted hover:text-accent">
                          Краткая выжимка исполнителя (release)
                        </summary>
                        <div className="mt-1.5 text-sm text-muted">
                          <Markdown text={prettyResult(task.result)} />
                        </div>
                      </details>
                    )}
                  </>
                ) : task.result ? (
                  <Markdown text={prettyResult(task.result)} />
                ) : contract?.result.summary ? (
                  <Markdown text={contract.result.summary} />
                ) : (
                  children.length === 0 && (
                    <div className="text-sm text-muted">(результат ещё не записан)</div>
                  )
                )}
              </div>
            )}
            {showApproval && <details className="text-xs text-muted">
              <summary>Исходная запись задачи</summary>
              {legacyPlan(task) && <p>{previewText}</p>}
              <pre className="whitespace-pre-wrap break-all">{task.result}</pre>
              <button onClick={copyResult} className="text-accent-2">Копировать итог</button>
            </details>}
            {contract?.assessment && <ResultReview contract={contract} />}
            {/* Реестр контракта — рядом с итогом на той же вкладке (проверки,
                ограничения и артефакты попытки видны рядом с текстом итога). */}
            {contract && (
              <div className="rounded-lg border border-edge bg-panel-2 p-3 text-xs space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <div className="text-muted">🧾 Актуальный результат — реестр</div>
                  <span className="text-[0.75rem] text-muted whitespace-nowrap">
                    версия {contract.meta?.version ?? 1}
                    {contract.meta?.supersedes ? ` · обновляет попытку ${contract.meta.supersedes}` : ""}
                    {contract.meta?.saved_at ? ` · ${fmtMskShort(contract.meta.saved_at)} МСК` : ""}
                  </span>
                </div>
                {contract.result.outcome && (
                  <p data-testid="result-verification-state" className="text-muted">
                    {({
                      verified: "Независимое ревью текущей версии завершено",
                      completed_unverified: "Завершено без подтверждённой независимой проверки",
                      verification_pending: "Проверка результата не завершена",
                      needs_rework: "Результат требует доработки",
                      rejected: "Результат отклонён",
                    } as Record<string, string>)[contract.result.outcome] ?? "Состояние проверки неизвестно"}
                    {contract.meta?.finalized_reason ? `: ${contract.meta.finalized_reason}` : ""}
                  </p>
                )}
                {contract.meta?.verification_warning && (
                  <p className="text-amber-300/90">{contract.meta.verification_warning}</p>
                )}
                <ResultEvidence contract={contract} artifacts={arts} />
                <EvidenceMap taskId={taskId} />
                {/* Живая карта проектов (промпт 23/30, T1519): связи задачи
                    с знаниями, решениями, сервисами, навыками и документами;
                    радиус влияния — по запросу. */}
                <GraphLinks taskId={taskId} onSelect={onSelect} />
                <UncertaintyList taskId={taskId} />
                {/* Автоматический исследователь (промпт 22/30, T1504):
                    гипотезы -> проверки -> выводы, бюджет и остановка. */}
                <ResearchPanel taskId={taskId} />
                {/* Совет экспертов (промпт 05/30, T1503):
                    варианты, сравнение reviewer, решение. */}
                <CouncilPanel taskId={taskId} />
                {/* Проект из результата (промпт 30/30, T1516): черновик
                    конвертации — подтверждённые рекомендации этапами,
                    неподтверждённые только решением владельца. */}
                <ProjectDraftPanel taskId={taskId} done={task.status === "done"} />
                {(contract.result.limitations?.length ?? 0) > 0 && (
                  <div className="text-amber-300/90">
                    <span className="text-muted">⚠ Ограничения: </span>
                    {contract.result.limitations!.join('; ')}
                  </div>
                )}
                {contract.verification && (
                  <div className="text-muted">
                    <span>Формальные гейты: требуется {contract.verification.required || "-"} и достигнута </span>
                    <span>{contract.verification.achieved || "-"}</span>
                    {contract.verification.achieved && !contract.verification.verified
                      ? " - гейты требуемого уровня не пройдены"
                      : ""}
                  </div>
                )}
              </div>
            )}
            <TaskArtifacts taskId={taskId} artifacts={arts} error={artsError}
              onRetry={() => setArtsRetry((n) => n + 1)} />
          </>
        )}

        {/* Уточнение владельца 14.11 17:23: реестр тредов дежурства —
            отдельной вкладкой, полноразмерным (вся ширина панели, без рамки
            чат-колонки); данные — снимок заметки-реестра + живой threads.json. */}
        {activeTab === "registry" && registryEvent && (
          <ThreadRegistry json={registryJson} linkedThread={linkedThread} />
        )}

        {/* Уточнение владельца 14.11 17:25: полное описание задачи — вкладкой
            «Описание» (вместо кнопки и модального окна T906); читаемая ширина
            текста, рендер Markdown. */}
        {activeTab === "description" && (
          <div className="max-w-[80ch]">
            <Markdown text={descText} />
          </div>
        )}

        {activeTab === "dialog" && (
          <>
            {/* Цель и рамка (assistant-012, шаг 1): intent-карточка цели —
                ожидаемый результат, обязательные требования и ограничения
                видны до чтения чата. */}
            {task.intent &&
              ((task.intent.goal ?? "").trim() ||
                (task.intent.requirements?.length ?? 0) > 0 ||
                (task.intent.constraints?.length ?? 0) > 0) && (
              <div className="rounded-lg border border-accent-2/30 bg-accent-2/5 p-3 text-xs space-y-1.5">
                <div className="text-muted">🎯 Цель и рамка</div>
                {task.intent.goal && (
                  <div className="text-text leading-snug">{task.intent.goal}</div>
                )}
                {(task.intent.requirements?.length ?? 0) > 0 && (
                  <div>
                    <span className="text-muted">Требования: </span>
                    <ul className="list-disc ml-4 space-y-0.5 text-text/90">
                      {task.intent.requirements!.map((r, i) => (
                        <li key={i}>{r}</li>
                      ))}
                    </ul>
                  </div>
                )}
                {(task.intent.constraints?.length ?? 0) > 0 && (
                  <div className="text-amber-300/90">
                    <span className="text-muted">Ограничения: </span>
                    {task.intent.constraints!.join('; ')}
                  </div>
                )}
              </div>
            )}

            {/* Чат исполнения — уточнения пользователя и шаги агента. A5:
                фильтр «Все / Сообщения / Ход работы» отделяет переписку от
                технических шагов (мастер-промпт §11.4). */}
            <div className="execution-chat rounded-lg border border-edge bg-surface/60 p-3">
              <div className="flex items-center justify-between mb-3 gap-2 flex-wrap">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="text-sm font-medium">Чат исполнения</h3>
                  <span className="text-xs text-muted">Событий — {timelineFiltered.length}</span>
                </div>
                <div className="flex w-full flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-1" role="group" aria-label="Фильтр чата">
                    {(
                      [
                        ["all", "Все"],
                        ["notes", "Сообщения"],
                        ["owner", "Мои уточнения"],
                        ["steps", "Ход работы"],
                      ] as const
                    ).map(([val, label]) => (
                      <button
                        key={val}
                        onClick={() => setChatFilter(val)}
                        aria-pressed={chatFilter === val}
                        className={
                          "px-1.5 py-0.5 rounded-md text-[0.75rem] border " +
                          (chatFilter === val
                            ? "border-accent/60 bg-accent/10 text-accent-2"
                            : "border-edge text-muted hover:text-text")
                        }
                      >
                        {label}
                      </button>
                    ))}
                  </div>
                  {executionSpeechText && (
                    <TaskResultSpeech text={executionSpeechText} label="Прослушать ход" />
                  )}
                </div>
              </div>
              {/* Единый скролл: без внутреннего max-h/overflow — прокручивается
                  весь блок панели задачи целиком (шапка остаётся неподвижной). */}
              <div className="text-sm space-y-1.5">
                {(task.notes_offset ?? 0) > 0 && (
                  <button
                    onClick={loadOlder}
                    disabled={loadingOlder}
                    className="w-full text-center text-xs text-muted hover:text-accent
                      border border-edge rounded-lg py-1.5 hover:border-accent/40
                      disabled:opacity-50 disabled:hover:text-muted"
                  >
                    {loadingOlder
                      ? "Загружаем…"
                      : `Загрузить предыдущие ${Math.min(NOTES_PAGE, task.notes_offset ?? 0)} из ${task.notes_offset} старых сообщений`}
                  </button>
                )}
                {timelineHidden > 0 && (
                  <button
                    onClick={() => setChatLimit((n) => n + 200)}
                    className="w-full text-center text-xs text-muted hover:text-accent
                      border border-edge rounded-lg py-1.5 hover:border-accent/40"
                  >
                    Показать ещё {Math.min(200, timelineHidden)} из {timelineHidden} ранних событий
                  </button>
                )}
                <AnswerNotesContext.Provider value={answerNotes}>
                {timelineShown.map((e) =>
                  e.kind === "step" ? (
                    <div key={e.key} className="flex items-start gap-2">
                      <span className="shrink-0 font-mono text-[0.6875rem] text-muted/50 w-[52px] pt-0.5 text-right tabular-nums select-none">
                        {e.ts || ""}
                      </span>
                      <span
                        className={
                          "flex-1 min-w-0 leading-snug break-words whitespace-pre-wrap " +
                          (e.text.startsWith("✔") ? "text-ok" : stepClass(e.text))
                        }
                      >
                        {e.text.startsWith("🔧") ? (
                          <ToolStep text={e.text} />
                        ) : (
                          <InlineLog text={e.text} />
                        )}
                      </span>
                    </div>
                  ) : isRegistryText(e.text) ? (
                    // Реестр — только на вкладке «Реестр» (уточнение 17:23):
                    // в чате остаётся компактный переход, а не полный виджет.
                    <div key={e.key} className="flex items-start gap-2">
                      <span className="shrink-0 font-mono text-[0.6875rem] text-muted/50 w-[52px] pt-0.5 text-right tabular-nums select-none">
                        {e.ts || ""}
                      </span>
                      <button
                        onClick={() => switchTab("registry")}
                        title="Открыть реестр тредов на вкладке «Реестр»"
                        className="flex-1 min-w-0 text-left text-xs rounded-lg border border-edge bg-panel-2
                          px-2.5 py-1.5 text-muted hover:text-text hover:border-accent-2/40"
                      >
                        🧵 Реестр тредов — смотреть на вкладке «Реестр»
                      </button>
                    </div>
                  ) : (
                    <div key={e.key} className={"speech-message flex flex-col gap-0.5 min-w-0 " + (e.owner ? "items-end sm:pl-10" : "items-start sm:pr-10")}>
                      {/* Унифицированное размещение (T348): кнопка озвучивания у каждого
                          блока чата — справа вверху, рядом с временем. */}
                      <div className="speech-line speech-message-head">
                        <span className="text-[0.6875rem] text-muted/70 tabular-nums select-none">
                          <b className="font-medium text-muted">{e.owner ? "Вы" : "Ассистент"}</b> · {e.ts || (e.pending ? "отправляется…" : "…")}
                        </span>
                        <TaskResultSpeech text={e.text} label="Прослушать блок" compact />
                        {e.text.includes("\n") && (
                          <button
                            className="text-[0.6875rem] text-muted/70 hover:text-text"
                            title="Сообщение на весь экран"
                            onClick={() => openMarkdownFullscreen({ text: e.text, title: "Сообщение" })}
                          >
                            ⛶
                          </button>
                        )}
                        {e.owner && canEditNote(e.text, e.pending) && (
                          <button
                            className="text-[0.6875rem] text-muted/70 hover:text-text disabled:opacity-50"
                            title="Редактировать уточнение"
                            disabled={editBusy && editingNote?.index === noteFullIndex(e.order)}
                            onClick={() => setEditingNote({ index: noteFullIndex(e.order), text: e.text })}
                          >
                            ✎
                          </button>
                        )}
                      </div>
                      <div
                        className={
                          "min-w-0 overflow-hidden rounded-xl border px-3 py-2 " +
                          (e.text.includes("```clarify") ? "w-full " : "max-w-[96%] ") +
                          (e.owner ? "rounded-br-sm bg-accent/15 border-accent/30" : "rounded-bl-sm bg-panel-2 border-edge") +
                          (e.pending ? " opacity-70 animate-pulse" : "")
                        }
                      >
                        <div className="text-text leading-snug break-words whitespace-pre-wrap">
                          {e.text.includes("\n") ? (
                            <ClarifyRoundContext.Provider value={pendingClarify && pendingClarifyKey
                              && noteFullIndex(e.order) === pendingClarify.note_index
                              ? { json: pendingClarify.json, id: pendingClarifyKey } : null}>
                              <Markdown text={e.text.replace(/^\[агент\]\s*/, "")} />
                            </ClarifyRoundContext.Provider>
                          ) : (
                            <>{e.owner ? "💬 " : ""}{e.text.replace(/^\[агент\]\s*/, "")}</>
                          )}
                        </div>
                      </div>
                      {editingNote && editingNote.index === noteFullIndex(e.order) && (
                        <div className="w-[92%] flex flex-col gap-1">
                          <textarea
                            className="w-full resize-y rounded-md bg-panel-2 border border-edge text-xs text-text outline-none focus:border-accent px-2 py-1.5 leading-snug"
                            rows={Math.min(10, Math.max(3, editingNote.text.split("\n").length + 1))}
                            value={editingNote.text}
                            autoFocus
                            onChange={(ev) =>
                              setEditingNote({ index: editingNote.index, text: ev.target.value })
                            }
                          />
                          <div className="flex justify-end gap-2">
                            <button
                              className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs text-text hover:border-accent disabled:opacity-50"
                              disabled={editBusy || !editingNote.text.trim()}
                              onClick={saveNoteEdit}
                            >
                              {editBusy ? "Сохраняю…" : "Сохранить"}
                            </button>
                            <button
                              className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs text-muted hover:text-text"
                              onClick={() => setEditingNote(null)}
                            >
                              Отмена
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  ),
                )}
                </AnswerNotesContext.Provider>
                {timelineFiltered.length === 0 && (
                  <div className="text-muted text-xs">
                    {chatFilter === "owner" ? "В загруженной части чата нет ваших уточнений."
                      : chatFilter === "notes" ? "В загруженной части чата нет сообщений."
                      : chatFilter === "steps" ? (!log.length && "Шагов пока нет.")
                      : task.status === "in_progress" ? null : "В чате пока нет сообщений."}
                  </div>
                )}
                {/* Панель активности агента (T4041): вместо сырых строк лога —
                    вычисляемый блок: счётчики прогона, текущий шаг, матрица шагов.
                    T331: виден, даже если агент ещё не написал ни одной строки. */}
                {(chatFilter === "all" || chatFilter === "steps") && task.status !== "done" && task.status !== "dropped" && (
                  <AgentActivity
                    lines={log}
                    status={task.status}
                    renderStep={(text) =>
                      text.startsWith("🔧") ? <ToolStep text={text} /> : <InlineLog text={text} />
                    }
                  />
                )}
              </div>
            </div>
          </>
        )}

        {activeTab === "plan" && (
          /* План выполнения: агент составляет его сразу после взятия задачи
              и отмечает пункты по ходу (чекбоксы кликабельны и для владельца).
              Уточнение владельца (T967, 14.11 17:14): план — отдельная вкладка,
              поэтому раскрыт всегда, сворачивания нет. */
          <div className="text-xs bg-panel-2 rounded-lg p-2 border border-edge space-y-1">
            <div className="flex items-center justify-between gap-2">
              <div className="text-muted">📋 План</div>
              <span className="text-[0.75rem] text-muted tabular-nums">
                выполнено {planTotals(task.plan!).done}/{planTotals(task.plan!).total}
              </span>
            </div>
            {firstOpen(task.plan!) && (
              <div className="text-accent-2 break-words" title={firstOpen(task.plan!) ?? ""}>
                ▶ текущий шаг: {firstOpen(task.plan!)}
              </div>
            )}
            <div>
              {task.plan!.map((it, i) => (
                <PlanRow key={i} taskId={task.id} item={it} path={[i]}
                         onToggle={togglePlanItem} />
              ))}
            </div>
          </div>
        )}

        {activeTab === "stages" && (
          <>
            {/* Фаза 7 (T384) + T413: DAG-монитор этапов workflow + карточка
                качества. У родителя — свой граф; у дочерней (этапа) — граф
                родительского процесса. StagesPanel сам скрывается без этапов. */}
            <StagesPanel
              taskId={isParent || !task.parent ? task.id : task.parent}
              onSelect={onSelect}
              refreshKey={stagesTick}
              highlightId={task.id}
            />
            {/* Подзадачи (Jira-стиль, T823): компактные однострочные строки —
                кружок статуса, короткий ключ, текст, справа аватар исполнителя */}
            {children.length > 0 && (
              <div className="rounded-lg border border-edge bg-panel-2 p-3">
                <div className="flex items-center justify-between mb-2">
                  <span className="text-xs text-muted">
                    Подзадачи ({children.filter((c) => c.status === "done").length}
                    /{children.length} готово)
                  </span>
                  <button
                    onClick={runAll}
                    disabled={runningAll}
                    className="px-2 py-0.5 rounded-md bg-accent text-white text-xs
                      hover:bg-accent-2 disabled:opacity-40"
                  >
                    {runningAll ? "…" : "▶ Решать все"}
                  </button>
                </div>
                <ul className="divide-y divide-edge/40">
                  {children.map((c) => {
                    const who = c.assignee || c.executor?.provider;
                    return (
                      <li key={c.id}>
                        <button
                          onClick={() => onSelect(c.id)}
                          // T823: одна строка; полный текст подзадачи — в подсказке
                          title={`${c.id} · ${STATUS_LABEL[c.status]}${who ? ` · исполнитель: ${who}${c.executor?.model ? "/" + c.executor.model : ""}` : ""} · ${c.text}`}
                          className="flex w-full items-center gap-2 rounded-md px-1.5 py-1.5 text-left text-sm hover:bg-edge/30"
                        >
                          <span className={`h-3.5 w-3.5 shrink-0 rounded-full ${statusDotCls(c.status)}`} />
                          <span className="shrink-0 text-xs font-medium text-muted tabular-nums">{shortTaskNo(c.id)}</span>
                          {c.stage_name && (
                            <span
                              title={`этап «${c.stage_name}»`}
                              className="shrink-0 rounded bg-panel border border-edge px-1 py-0.5 text-[0.6875rem] text-muted"
                            >
                              {c.stage_type && c.stage_type !== "agent" ? c.stage_type : "этап"} · {c.stage_name}
                            </span>
                          )}
                          {c.stage_skipped && (
                            <span title="этап пропущен" className="shrink-0 text-[0.75rem] text-muted">⏭</span>
                          )}
                          {c.approval_required && (
                            <span
                              title="ожидает подтверждения владельца"
                              className="shrink-0 rounded border border-amber-500/40 bg-amber-500/10 px-1 py-0.5 text-[0.6875rem] text-amber-400"
                            >
                              ⏸ подтверждение
                            </span>
                          )}
                          <span className="min-w-0 flex-1 truncate text-text">{capFirst(c.text)}</span>
                          {c.stage_deps && c.stage_deps.length > 0 && !stageReady(c) && (
                            <span title={`ждёт: ${c.stage_deps.join(', ')}`} className="shrink-0 text-[0.6875rem] text-amber-400/90">⏳</span>
                          )}
                          {who ? (
                            <span
                              title={`исполнитель: ${who}${c.executor?.model ? "/" + c.executor.model : ""}`}
                              className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[0.6875rem] font-semibold ${agentAvatarCls(who)}`}
                            >
                              {who.charAt(0).toUpperCase()}
                            </span>
                          ) : (
                            <span
                              title="исполнитель не назначен"
                              className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full border border-edge text-[0.6875rem] text-muted"
                            >
                              —
                            </span>
                          )}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </div>
            )}
            {/* Промежуточные данные: готовые результаты подзадач, пока идёт
                сборка (после завершения их показывает вкладка «Результат»). */}
            {isParent && !isFinished && children.filter((c) => c.status === "done").length > 0 && (
              <div className="rounded-lg border border-accent/30 bg-accent/5 p-3">
                <div className="text-xs text-muted mb-2">
                  Промежуточные данные (готовые части)
                </div>
                <div className="space-y-2">
                  {children
                    .filter((c) => c.status === "done" && c.result)
                    .map((c) => (
                      <div key={c.id} className="rounded-lg bg-panel-2 border border-edge p-2">
                        <div className="text-[0.75rem] text-muted mb-1">
                          {c.id} — {c.executor?.provider || "исполнитель"}/
                          {c.executor?.model || "—"}
                        </div>
                        <div className="text-sm text-text line-clamp-4">
                          <Markdown text={prettyResult(c.result || "")} />
                        </div>
                      </div>
                    ))}
                </div>
              </div>
            )}
          </>
        )}

        {activeTab === "files" && (
          /* Вложения — файлы задачи и кнопка прикрепления. */
          <div className="text-xs space-y-3">
            <TaskArtifacts taskId={taskId} artifacts={arts} error={artsError}
              onRetry={() => setArtsRetry((n) => n + 1)} />
            <div className="flex items-center justify-between mb-1">
              <span className="text-muted">Вложения</span>
              <button
                onClick={() => attachRef.current?.click()}
                disabled={attaching}
                className="text-accent-2 hover:underline disabled:opacity-40"
              >
                {attaching ? "…" : "+ прикрепить"}
              </button>
            </div>
            <input
              ref={attachRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                if (e.target.files) attachFiles(e.target.files);
                e.target.value = "";
              }}
            />
            {task.attachments && task.attachments.length > 0 ? (
              /* Фото (T1246) — маленькие кликабельные миниатюры (лайтбокс),
                 файлы — прежние текстовые ссылки. */
              <ul className="flex flex-wrap items-start gap-2">
                {task.attachments.map((a) => {
                  const img = IMG_ATT_RE.test(a);
                  if (isPresentationFile(a))
                    /* Презентация — карточка с кнопкой «Просмотр»: единый
                       вьюер слайдов (уточнение владельца 22.12, блок файлы). */
                    return (
                      <li key={a} className="w-full">
                        <PresentationLink href={inboxUrl(a)} label={a} />
                      </li>
                    );
                  if (!img)
                    return (
                      <li key={a} className="w-full">
                        <a
                          href={inboxUrl(a)}
                          target="_blank"
                          rel="noreferrer"
                          className="text-accent-2 hover:underline break-all"
                          title="Открыть вложение"
                        >
                          📎 {a}
                        </a>
                        {/* Текстовые вложения — просмотр в текстовом вьюере
                           (Sublime-стиль), как у артефактов (уточнение 22.12). */}
                        {TEXT_ATT_RE.test(a) && (
                          <button
                            onClick={() => openTextViewer({ url: inboxUrl(a), title: a })}
                            title="Просмотр как текста"
                            className="ml-2 rounded border border-accent/40 bg-accent/10 px-1.5 py-0.5 hover:bg-accent/20"
                          >
                            Просмотр
                          </button>
                        )}
                      </li>
                    );
                  return (
                    <li key={a} className="flex flex-col items-center gap-0.5">
                      <img
                        src={inboxUrl(a)}
                        alt={a}
                        loading="lazy"
                        title={`Открыть: ${a}`}
                        onClick={() => {
                          const srcs = (task.attachments ?? [])
                            .filter((x) => IMG_ATT_RE.test(x))
                            .map(inboxUrl);
                          openLightbox(srcs, Math.max(0, srcs.indexOf(inboxUrl(a))));
                        }}
                        className="h-16 w-16 object-cover rounded border border-edge cursor-zoom-in hover:opacity-80"
                      />
                      <a
                        href={inboxUrl(a)}
                        target="_blank"
                        rel="noreferrer"
                        className="text-muted hover:underline max-w-[6rem] truncate"
                        title={`Скачать: ${a}`}
                      >
                        {a}
                      </a>
                    </li>
                  );
                })}
              </ul>
            ) : (
              <div className="text-muted">— файлы не прикреплены —</div>
            )}
          </div>
        )}

        {activeTab === "timeline" && (
          <ExecutionTimeline taskId={task.id} />
        )}
        {activeTab === "log" && (
          <>
            <RoutingExplain taskId={task.id} />
            {/* Полная стоимость и скорость (assistant-013, T740): фазы времени
                (очередь / решение / модель / инструменты / владелец) + unknown.
                A1: технический блок переехал из шапки на вкладку «Журнал» —
                не отодвигает итог и чат (мастер-промпт §11.3). */}
            {cost && cost.ok && (
              <div
                className="rounded-md border border-edge bg-panel-2 px-2.5 py-1.5 text-[0.75rem] leading-relaxed"
                title="Время по истории задачи, обращения к моделям по доступным источникам. Неполные и неизвестные затраты показаны отдельно."
              >
                <div className="font-medium text-text break-words">
                  ⏱ Стоимость и скорость: решение {fmtDur(cost.time.work_s)} (модель {fmtDur(cost.time.model_s)}) · очередь {fmtDur(cost.time.queue_s)} · владелец {fmtDur(cost.time.owner_wait_s)}
                </div>
                <div className="mt-0.5 flex flex-col gap-0.5">
                  {(!cost.coverage || cost.coverage.proxy_requests > 0) && <div className="flex items-baseline justify-between gap-3">
                    <span className="text-muted">Запросы к моделям</span>
                    <span className="tabular-nums whitespace-nowrap text-muted">
                      {cost.tokens.requests} запр. · вход {fmtToks(cost.tokens.input)} · выход {fmtToks(cost.tokens.output)}{cost.tokens.cache_read > 0 ? ` · кэш ${fmtToks(cost.tokens.cache_read)}` : ""}{cost.tokens.cache_absent > 0 ? ` · кэш не сообщается для ${cost.tokens.cache_absent}` : ""}
                    </span>
                  </div>}
                  <div className="flex items-baseline justify-between gap-3">
                    <span className="text-muted">Повторы / ошибки / вызовы инструментов</span>
                    <span className="tabular-nums whitespace-nowrap text-muted">
                      {cost.tokens.retries} / {cost.tokens.errors} / {cost.tokens.tool_calls}
                    </span>
                  </div>
                  {cost.unknown.requests > 0 && (
                    <div className="flex items-baseline justify-between gap-3">
                      <span className="text-amber-300/80">{cost.unknown.agents?.length ? cost.unknown.agents.join(", ") + " — вне атрибуции сессии" : "unknown — вне атрибуции сессии"}</span>
                      <span className="tabular-nums whitespace-nowrap text-amber-300/80">
                        {cost.unknown.requests} запр. · вход {fmtToks(cost.unknown.input)} · выход {fmtToks(cost.unknown.output)}
                      </span>
                    </div>
                  )}
                </div>
                <ExecutionSummary key={cost.task_id} cost={cost} />
              </div>
            )}
            {/* Расписание */}
            {task.status === "scheduled" && (task.schedule || task.interval_s) && (
              <div className="text-xs bg-panel-2 rounded-lg p-2 border border-edge space-y-0.5">
                <div className="text-muted">Расписание</div>
                {task.schedule && <div className="font-mono">cron: {task.schedule}</div>}
                {task.interval_s && (
                  <div>каждые {Math.round(task.interval_s / 60)} мин</div>
                )}
                {task.schedule_next && (
                  <div className="text-accent-2">
                    следующий запуск: {fmtMskShort(task.schedule_next)} МСК
                  </div>
                )}
              </div>
            )}
            {/* Жизненный цикл: кто брал, когда отпустил, почему вернулся в очередь. */}
            {(task.history?.length || task.next_claim_after || task.dead_lettered) && (
              <div className="text-xs bg-panel-2 rounded-lg p-2 border border-edge space-y-1">
                <div className="text-muted">История исполнения</div>
                {(task.history ?? []).slice(-8).reverse().map((h, idx) => (
                  <div key={`${h.at}-${idx}`} className="flex gap-2">
                    <span className="font-mono text-[0.6875rem] text-muted/70 pt-0.5">
                      {fmtMskShort(h.at)}
                    </span>
                    <span className="min-w-0">
                      <b>{h.actor || "system"}</b>: {h.from || "?"} → {h.to}
                      {h.reason ? ` · ${h.reason}` : ""}
                    </span>
                  </div>
                ))}
                {task.next_claim_after && (
                  <div className="text-amber-300">
                    backoff до {fmtMskShort(task.next_claim_after)} МСК
                  </div>
                )}
                {task.dead_lettered && (
                  <div className="text-rose-300">dead-letter: автоповтор остановлен</div>
                )}
              </div>
            )}
          </>
        )}

        {/* T630: плавающая навигация по длинному чату — «⬇ К ответу» к блоку
            итога, когда он вне экрана, и «↑ В начало» для обратного пути. */}
        {(showJumpBtn || showTopBtn) && (
          <div className="absolute bottom-3 right-4 z-10 flex flex-col items-end gap-1.5">
            {showTopBtn && (
              <button
                onClick={() => {
                  pinnedRef.current = false;
                  userScrolledRef.current = true;
                  jumpWindowRef.current = 0;
                  if (outerRef.current) outerRef.current.scrollTop = 0;
                }}
                title="В начало задачи"
                className="px-3 py-1.5 rounded-full border border-edge bg-panel-2/95 shadow-lg
                  text-xs text-muted hover:text-text"
              >
                ↑ В начало
              </button>
            )}
            {showBottomBtn && (
              <button
                onClick={() => {
                  pinnedRef.current = true;
                  userScrolledRef.current = false;
                  jumpWindowRef.current = 0;
                  const el = outerRef.current;
                  if (el) el.scrollTop = el.scrollHeight;
                }}
                title="К последним сообщениям чата"
                className="px-3 py-1.5 rounded-full border border-edge bg-panel-2/95 shadow-lg
                  text-xs text-muted hover:text-text"
              >
                ⬇ Вниз
              </button>
            )}
            {showJumpBtn && (
              <button
                onClick={jumpToResult}
                title="Перейти к итогу / результату задачи"
                className="px-3 py-1.5 rounded-full bg-accent text-white text-xs font-medium
                  shadow-lg hover:bg-accent-2"
              >
                ⬇ К ответу
              </button>
            )}
          </div>
        )}

      </div>

      {/* R2 (T1046): диалог «Требуется действие владельца» — форма вопросов
          поверх панели; итоговый результат не показываем, пока нет ответов. */}
      {showClarifyDialog && pendingClarifyJson && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
          onClick={() => setClarifyDialogOff(pendingClarifyKey)}
        >
          <div
            role="dialog" aria-label="Вопросы исполнителя" aria-modal="true"
            className="w-full max-w-3xl max-h-[85vh] overflow-y-auto rounded-2xl border
              border-orange-500/40 bg-surface p-4 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-2 mb-2">
              <div className="min-w-0">
                <div className="text-base font-semibold text-orange-300">
                  ✋ Требуется действие владельца
                </div>
                <div className="text-xs text-muted mt-0.5 truncate">
                  Агент ждёт ваших ответов — {shortTitle}
                </div>
              </div>
              <button
                onClick={() => setClarifyDialogOff(pendingClarifyKey)}
                title="Закрыть — форма останется доступной в чате"
                className="shrink-0 px-2 py-1 rounded-lg text-muted border border-edge
                  hover:bg-panel-2 text-sm"
              >
                ✕
              </button>
            </div>
            <AnswerNotesContext.Provider value={[]}>
              <ClarifyCard key={pendingClarifyKey} json={pendingClarifyJson} cardId={pendingClarifyKey ?? undefined} />
            </AnswerNotesContext.Provider>
            <div className="mt-2 text-[0.75rem] text-muted">
              Ответ вернёт задачу в работу — агент продолжит с учётом ваших
              ответов.
            </div>
          </div>
        </div>
      )}
    </aside>
    {composer}
  </>);
}
