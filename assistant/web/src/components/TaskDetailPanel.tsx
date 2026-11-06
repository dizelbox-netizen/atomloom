import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { getHealth, getTask, getTaskLog, inboxUrl, patchTask, runTask, sendTaskFeedback, setPlan, stopTask, suggestStages, taskToSkill, togglePlan, uploadFiles } from "../api";
import type { StageSuggestion } from "../api";
import type { PlanItem, Task, WsEvent } from "../types";
import { STATUS_LABEL } from "../types";
import Markdown, { InlineLog } from "./Markdown";
import StagesPanel from "./StagesPanel";
import TaskResultSpeech from "./TaskResultSpeech";
import { capFirst, fmtMskHM, fmtMskHMS, fmtMskShort, nowMskHMS, parseTs, prettyResult } from "../utils";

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
        <span className="font-mono text-[10px] text-muted/80 pt-0.5 tabular-nums shrink-0">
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
        <code className="font-mono text-[12px] text-text/90 break-all">{main}</code>
        {args && (
          <span className="text-muted/50 select-none"> {open ? "▲" : "▼"}</span>
        )}
        {hint && <span className="text-muted italic"> — {hint}</span>}
      </span>
      {open && args && (
        <pre className="mt-1 max-h-64 overflow-auto rounded-md bg-panel border border-edge p-2 text-[11px] leading-snug font-mono whitespace-pre-wrap break-words">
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

/** Метка времени в начале строки лога («2026-10-17T18:02:04 …»): наивную
 *  строку считаем UTC (как на сервере), но агенты пишут и локальное московское
 *  время — если по UTC метка выходит «в будущем», а со сдвигом −3ч (МСК) нет —
 *  считаем её московской. Возвращает epoch-ms или 0. */
function logTsMs(iso: string): number {
  const d = parseTs(iso);
  if (!d) return 0;
  let ms = d.getTime();
  const now = Date.now();
  if (ms > now + 60_000) {
    const msk = ms - 3 * 3600_000;
    if (msk <= now + 60_000) ms = msk;
  }
  return ms;
}

export default function TaskDetailPanel({
  taskId,
  tasks,
  onSelect,
  onClose,
}: {
  taskId: string;
  /** Список задач для резолва детей/родителя (подзадач) и навигации. */
  tasks: Task[];
  onSelect: (id: string) => void;
  /** Закрыть выбранную задачу (снять выделение, вернуться к списку). */
  onClose: () => void;
}) {
  const [task, setTask] = useState<Task | null>(null);
  const [log, setLog] = useState<LogLine[]>([]);

  const [runningAll, setRunningAll] = useState(false);
  const [attaching, setAttaching] = useState(false);
  const [feedbackSending, setFeedbackSending] = useState(false);
  // Действия кнопок статуса (решать/остановить/архив): busy + видимая ошибка.
  // (бага 04.11: run/stop уходили fire-and-forget — при молчащем WS клик
  // «проглатывался», состояние на экране не менялось и выглядело как баг)
  const [actionBusy, setActionBusy] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string | null>(null);
  // описание задачи в шапке свёрнуто до 200 символов (раскрытие по кнопке);
  // при переключении задачи — снова свёрнуто
  const [descExpanded, setDescExpanded] = useState(false);
  useEffect(() => setDescExpanded(false), [taskId]);
  const attachRef = useRef<HTMLInputElement>(null);
  const outerRef = useRef<HTMLDivElement>(null);
  const logRef = useRef<LogLine[]>([]);
  // «Прилипание» к низу панели: TRUE, пока читатель у низа (в т.ч. сразу
  // после открытия — следует по умолчанию), FALSE — отмотал вверх
  // перечитывать. Обновляется ТОЛЬКО событием onScroll, поэтому отражает
  // позицию читателя ДО роста контента, а не после (бага T354: прежняя
  // проверка дистанции в эффекте мерила уже выросший контент — любой шаг
  // выше 80px срывал прилипание навсегда, а открытая сверху панель не
  // следовала за стримом вовсе).
  const pinnedRef = useRef(true);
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
  // S26.3: предложение советника по разбиению на этапы (применяет владелец)
  const [stageSuggest, setStageSuggest] = useState<StageSuggestion[] | null>(null);
  const [suggestBusy, setSuggestBusy] = useState(false);
  // Советник настроен? — пока нет, AI-кнопку не показываем вовсе (раньше она
  // падала 502 «нет доступных LLM ... None» — нерабочих кнопок быть не должно)
  const [adviserReady, setAdviserReady] = useState(false);
  useEffect(() => {
    getHealth().then((h) => setAdviserReady(!!h.adviser_ready))
      .catch(() => setAdviserReady(false));
  }, []);

  /** Читатель прокрутил панель — запоминаем, у низа ли он. Вызывается и на
   *  программном скролле (после него дистанция ~0 → снова «прилип»). */
  const onOuterScroll = useCallback(() => {
    const el = outerRef.current;
    if (!el) return;
    pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
  }, []);

  const applyTask = useCallback((incoming: Task | null) => {
    // null = 304 (ETag, T442): данных нет — оставляем как есть.
    if (!incoming) return;
    let t = incoming;
    // как в списке задач (useLiveTasks.upsert): позднее старое WS-событие не
    // откатывает более свежее состояние — иначе панель может показывать
    // «решается», пока список уже давно показывает «решено» (разные WS-каналы).
    // Сравниваем updated ТОЛЬКО внутри одной задачи (cur.id === t.id):
    // иначе при переключении на другую задачу guard видел устаревший taskRef
    // со СВЕЖИМ updated и отвергал getTask новой задачи — панель оставалась
    // показывать старую (баг 18:40 «другая не открывается»).
    const cur = taskRef.current;
    if (cur && cur.id === t.id && (cur.updated ?? "") > (t.updated ?? "")) return;
    // Лёгкая карточка из WS (T442): сервер шлёт только хвост заметок
    // (+notes_count) — мержим его с уже загруженными, иначе открытый чат
    // терял бы историю уточнений при каждом событии.
    if (t.brief && cur && cur.id === t.id) {
      const prev = cur.notes ?? [];
      const tail = t.notes_tail ?? [];
      if (tail.length) {
        const have = new Set(prev);
        t = { ...t, notes: [...prev, ...tail.filter((n) => !have.has(n))] };
      } else if ((t.notes_count ?? 0) >= prev.length) {
        t = { ...t, notes: prev };
      }
    }
    const changed = !cur || cur.id !== t.id || (cur.updated ?? "") !== (t.updated ?? "");
    taskRef.current = t;
    setTask(t);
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
      const list = existing.split("\n").map((l) => ({ t: "", ms: 0, line: l }));
      logRef.current = list;
      setLog(list);
    } else if (logRef.current.length === 0) {
      setLog([]);
    }
  }, []);

  // Оптимистичные уточнения (T442, третий раунд): тексты, отправленные
  // Composer-ом, но ещё не подтверждённые сервером. Видны в чате сразу
  // с пометкой «отправляется…»; серверное подтверждение (applyTask принёс
  // карточку с этим текстом в notes) убирает пометку-дубль.
  const [pendingNotes, setPendingNotes] = useState<{ key: string; text: string }[]>([]);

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
      getTask(taskId).then(applyTask).catch(() => {});
    } catch (e) {
      setActionMsg("✖ " + String((e as Error)?.message || e).slice(0, 160));
    } finally {
      setActionBusy(null);
    }
  };
  const doRun = () => {
    if (task) runAction("run", () => runTask(task.id));
  };
  const doStop = () => {
    if (task) runAction("stop", () => stopTask(task.id));
  };
  const doArchive = () => {
    if (task)
      runAction("archive", () =>
        patchTask(task.id, {
          status: task.status === "archived" ? "open" : "archived",
        }),
      );
  };

  // баг 23.10: заметка владельца появлялась в чате с запозданием (ждали
  // WS task:status). Composer после успешной отправки шлёт task:note-sent —
  // перечитываем задачу сразу, WS остаётся фолбэком для чужих изменений.
  useEffect(() => {
    const onNoteSent = (e: Event) => {
      const id = (e as CustomEvent<{ id?: string }>).detail?.id;
      if (id && id === taskId) getTask(taskId).then(applyTask).catch(() => {});
    };
    window.addEventListener("task:note-sent", onNoteSent);
    return () => window.removeEventListener("task:note-sent", onNoteSent);
  }, [taskId, applyTask]);

  useEffect(() => {
    let closed = false;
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
    pinnedRef.current = true; // новая задача: следуем за живым стримом
    setTask(null);
    setLog([]);
    setPendingNotes([]);
    getTask(taskId).then(applyTask).catch(() => {});
    // история шагов задачи грузится отдельным запросом: карточка задачи больше
    // не содержит лог (read_task не читает логи — см. фикс 23.10)
    getTaskLog(taskId)
      .then(({ log }) => {
        if (closed) return;
        const text = (log ?? "").trim();
        if (!text || logRef.current.length > 0) return; // живые шаги уже пришли
        const list = text.split("\n").map((l) => ({ t: "", ms: 0, line: l }));
        logRef.current = list;
        setLog(list);
      })
      .catch(() => {});
    // баг T228 24.10: открытая задача «не обновляется как будто старая».
    // Причины: 1) WS умирал (рестарт сервера/сон ноутбука) и не
    // переподключался — панель молчала до переключения задач; 2) не было
    // страховочного опроса. Теперь: авто-реконнект с бэкоффом + перечитывание
    // задачи при обрыве + мягкий опрос раз в 10 с.
    let ws: WebSocket | null = null;
    let retry = 0;
    let reconnectTimer: number | undefined;
    const onMsg = (ev: MessageEvent) => {
      if (closed) return;
      const e = JSON.parse(ev.data) as WsEvent;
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
            const list = [...logRef.current, ...pending].slice(-1000);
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
      } else if (
        (e.type === "agent:done" || e.type === "task:status") &&
        e.task_id === taskId
      ) {
        if (e.task) applyTask(e.task);
        else getTask(taskId).then(applyTask).catch(() => {});
      }
    };
    const connect = () => {
      if (closed) return;
      try {
        ws = new WebSocket(`ws://${location.host}/ws/tasks`);
        ws.onmessage = onMsg;
        ws.onclose = () => {
          if (closed) return;
          retry += 1;
          // при обрыве сразу перечитываем — могли пропустить события
          getTask(taskId).then(applyTask).catch(() => {});
          reconnectTimer = window.setTimeout(connect, Math.min(15000, 1000 * retry));
        };
      } catch {
        reconnectTimer = window.setTimeout(connect, 3000);
      }
    };
    connect();
    const pollTimer = window.setInterval(() => {
      if (document.visibilityState !== "hidden") {
        getTask(taskId).then(applyTask).catch(() => {});
      }
    }, 10000);
    return () => {
      closed = true;
      window.clearTimeout(reconnectTimer);
      window.clearInterval(pollTimer);
      if (stepFlushRef.current != null) {
        window.cancelAnimationFrame(stepFlushRef.current);
        stepFlushRef.current = null;
        stepBufRef.current = [];
      }
      ws?.close();
    };
  }, [taskId, applyTask]);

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
  useEffect(() => {
    const el = outerRef.current;
    const last = log[log.length - 1];
    if (!el || !last || !last.ms) return; // следим только за живым стримом
    if (pinnedRef.current) el.scrollTop = el.scrollHeight;
  }, [log]);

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
    /** Нормализация текста для дедупа: без метки времени, ведущих эмодзи
     *  и лишних пробелов (строка лога и уточнение об одном и том же). */
    const norm = (s: string) =>
      s
        .trim()
        .replace(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:\s*/, "")
        .replace(/^[^\wа-яА-ЯёЁ()«"'\d]+/u, "")
        .replace(/\s+/g, " ")
        .trim()
        .toLowerCase();
    /** Одиночная строка-время («18:34:01») — артефакт вставки, не сообщение. */
    const bareTime = /^\d{1,2}:\d{2}(:\d{2})?$/;
    const notes = task.notes ?? [];
    const seen = new Set<string>();
    const noteEvents: Ev[] = [];
    let lastNoteSort = 0;
    notes.forEach((n, i) => {
      const m = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}):\s*(.*)$/s.exec(n.trim());
      // «⏎» — артефакт старой свёртки переносов на сервере; разворачиваем,
      // иначе старые многострочные отчёты (таблицы) — одна строка-каша.
      const text = humanizeIso((m ? m[2] : n).trim()).replace(/\s*⏎\s*/g, "\n");
      if (!text || bareTime.test(text)) return;
      if (!m && noiseStep(text)) return; // служебные строки без метки — мусор
      const k = norm(text);
      if (k && seen.has(k)) return; // дубль уже показанного
      seen.add(k);
      let sort = 0;
      if (m) {
        const d = parseTs(m[1]);
        if (d) sort = d.getTime();
      }
      if (!sort) sort = lastNoteSort; // без метки — после предыдущего уточнения
      else lastNoteSort = sort;
      noteEvents.push({
        key: `n${i}`,
        ts: m ? fmtMskHMS(m[1]) : "",
        sort,
        order: i,
        // системные строки (▶/✔/⚠…) в секции уточнений — это шаги, а не
        // реплики пользователя: показываем их слева как ход выполнения
        kind: /^[✔▶⏱✖⚠→]/.test(text) ? "step" : "note",
        text,
      });
    });
    const timed: Ev[] = [];
    const untimed: Ev[] = [];
    log.forEach((l, i) => {
      let line = l.line;
      let ts = l.t;
      let ms = l.ms;
      // Ведущая машинная метка «2026-10-17T18:02:04 …» в строке лога:
      // выносим её в колонку времени (МСК) и в ключ сортировки, текст чистим —
      // раньше метка оставалась в тексте, сливалась с ним и выглядела как мусор.
      const lead = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?)(?:\s+|$)/.exec(line);
      if (lead && lead.index === 0) {
        const parsed = logTsMs(lead[1]);
        if (parsed) {
          ms = parsed;
          // показываем скорректированное время (МСК), а не исходную строку
          ts = fmtMskHM(new Date(ms).toISOString());
          line = line.slice(lead[0].length).trimStart();
        }
      }
      if (!line) return;
      if (noiseStep(line)) return; // служебные строки не показываем
      line = humanizeIso(line); // оставшиеся ISO внутри текста — по-человечески
      const k = norm(line);
      if (k && seen.has(k)) return; // дубль уточнения/ранее показанной строки
      seen.add(k);
      const ev: Ev = {
        key: `l${i}`,
        ts,
        sort: ms || 0,
        order: i,
        kind: "step",
        text: line,
      };
      (ms ? timed : untimed).push(ev);
    });
    // единая хронология: уточнения и шаги с известным временем — по нему
    const base: Ev[] = [...noteEvents, ...timed];
    base.sort((a, b) => a.sort - b.sort || a.order - b.order);
    // Исторические строки лога без времени (прошлые запуски, «ответы ИИ») —
    // НЕ сваливаем единым префиксом (жалоба: «все ответы вверху скопом») и не
    // вставляем хвостом ПОСЛЕ последнего уточнения (жалоба: «новое сообщение
    // не последним»). Вместо этого распределяем их равными порциями ПЕРЕД
    // каждым уточнением, сохраняя порядок файла: переписка и ход агента
    // чередуются по всей ленте, а новое уточнение всегда остаётся последним.
    let timelineOut: Ev[];
    if (untimed.length && noteEvents.length) {
      const seg = Math.max(1, Math.ceil(untimed.length / noteEvents.length));
      timelineOut = [];
      let u = 0;
      const spill = (n: number) => {
        const end = Math.min(untimed.length, u + n);
        while (u < end) timelineOut.push(untimed[u++]);
      };
      for (const ev of base) {
        if (ev.kind === "note") spill(seg);
        timelineOut.push(ev);
      }
      spill(untimed.length); // остаток (если уточнений больше порций)
    } else {
      timelineOut = [...untimed, ...base];
    }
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
          text: p.text,
          pending: true,
        })),
      ];
    }
    return timelineOut;
  }, [task, log, pendingNotes]);

  const executionSpeechText = useMemo(
    () => timeline
      .map((event) => `${event.kind === "step" ? "Ход выполнения" : "Уточнение владельца"}. ${event.text}`)
      .join("\n"),
    [timeline],
  );

  // Окно чата (T442): длинная переписка (сотни событий, отчёты по 50-100 КБ
  // маркдауном) рендерилась вся сразу — открытие задачи подвисало на секунды.
  // Показываем последние CHAT_WINDOW событий; ранние — по кнопке «показать ещё».
  const [chatLimit, setChatLimit] = useState(120);
  useEffect(() => setChatLimit(120), [taskId]);
  const timelineHidden = Math.max(0, timeline.length - chatLimit);
  const timelineShown = timelineHidden > 0 ? timeline.slice(timelineHidden) : timeline;

  if (!task) {
    return <aside className="p-4 text-muted text-sm">Загрузка…</aside>;
  }

  // Описание в шапке — не более 200 символов, длинное раскрывается («показать всё»)
  const DESC_LIMIT = 200;
  const descText = capFirst(task.text || "");
  const descClipped = !descExpanded && descText.length > DESC_LIMIT;

  const children: Task[] = (task.children ?? [])
    .map((id) => tasks.find((t) => t.id === id))
    .filter((t): t is Task => Boolean(t));
  const isParent = (task.children ?? []).length > 0;
  /** Задача завершена (решена/заблокирована/отложена) — тогда показываем итог. */
  const isFinished =
    task.status === "done" ||
    task.status === "blocked" ||
    task.status === "dropped";

  /** Статус задачи — коротко, для чипа в строке кнопок (T016). */
  const doneChildren = children.filter((c) => c.status === "done").length;
  const statusDot =
    task.status === "in_progress"
      ? "bg-emerald-400 animate-pulse"
      : task.status === "done"
        ? "bg-emerald-500"
        : task.status === "blocked"
          ? "bg-rose-400"
          : task.status === "dropped"
            ? "bg-slate-400"
            : "bg-amber-400";
  const statusLabel =
    task.status === "in_progress"
      ? "Решается"
      : task.status === "done"
        ? "Решено"
        : task.status === "blocked"
          ? "Заблокировано"
          : task.status === "dropped"
            ? "Отложено"
            : task.status === "scheduled"
              ? "По расписанию"
              : task.status === "archived"
                ? "В архиве"
                : isParent
                  ? `Собирается ${doneChildren}/${children.length}`
                  : "В очереди";
  /** Подсказка на чипе статуса — полная формулировка. */
  const statusHint =
    task.status === "in_progress"
      ? task.assignee
        ? `Решается прямо сейчас — агент «${task.assignee}»`
        : "Решается прямо сейчас"
      : task.status === "done"
        ? "Решено"
        : task.status === "blocked"
          ? "Заблокировано — ждёт владельца"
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

  return (
    <aside className="border-l border-edge bg-panel flex flex-1 min-h-0 flex-col overflow-hidden min-w-0">
      {/* Заголовок и описание */}
      <div className="p-3 pb-2 border-b border-edge shrink-0">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="text-[11px] text-muted">{task.id}</div>
            {/* Текст задачи вверху — мелкий (12px): шапка не должна «отъедать»
                место под переписку в чате (T016). */}
            <h2 className="text-xs font-medium leading-tight text-text">
              {descClipped ? descText.slice(0, DESC_LIMIT).trimEnd() + "…" : descText}
            </h2>
            {descText.length > DESC_LIMIT && (
              <button
                onClick={() => setDescExpanded((v) => !v)}
                className="mt-0.5 text-[11px] text-accent-2 hover:underline"
              >
                {descExpanded ? "свернуть" : "показать всё"}
              </button>
            )}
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
            <button
              onClick={onClose}
              title="Закрыть задачу (вернуться к списку)"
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
        <div className="mt-2 flex items-stretch gap-1.5">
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
          ) : task.status === "done" || task.status === "dropped" ? null : (
            <button
              onClick={doRun}
              disabled={isParent || actionBusy !== null}
              className="flex-1 py-1.5 rounded-lg bg-accent text-white text-sm font-medium
                hover:bg-accent-2 disabled:opacity-40"
            >
              {actionBusy === "run" ? "Запускаю…" : isParent ? "▸ Решать все" : "▶ Решать"}
            </button>
          )}
          {/* Архив и оценка — прижаты вправо (ml-auto), когда основной кнопки
              нет (задача уже решена — статус показывает чип слева). */}
          <div className="ml-auto flex items-stretch gap-1.5">
            {task.status !== "in_progress" && (
              <button
                onClick={doArchive}
                disabled={actionBusy !== null}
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

        {task.kind !== "skill" && <div className="mt-1 flex items-center gap-2 text-[11px] text-muted">
          <label className="flex items-center gap-1.5">
            <span>Кто может взять:</span>
            <select
              value={(["any", "claude", "codex", "opencode"].includes(task.runner ?? "")
                ? task.runner
                : "any")}
              disabled={task.status === "in_progress"}
              onChange={async (e) => {
                try {
                  const updated = await patchTask(task.id, { runner: e.target.value });
                  applyTask(updated);
                } catch (error) {
                  console.error("runner update failed", error);
                }
              }}
              className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs text-text outline-none focus:border-accent disabled:opacity-50"
              title={task.status === "in_progress"
                ? "Назначение нельзя менять, пока задача решается"
                : "Кто может взять задачу из очереди"}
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
        task.executor?.provider ||
        isParent ? (
          <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-muted">
            {task.executor?.provider && (
              <span className="truncate">
                исполнитель: {task.executor.provider}/{task.executor.model}
              </span>
            )}
            {isParent && <span>сборка результатов автоматическая</span>}
          </div>
        ) : null}
      </div>

      <div
        ref={outerRef}
        onScroll={onOuterScroll}
        className="flex-1 min-h-0 overflow-auto p-4 space-y-4"
      >
        {/* Фаза 7 (T384) + T413: DAG-монитор этапов workflow + карточка
            качества. У родителя — свой граф; у дочерней (этапа) — граф
            родительского процесса: этапы-подзадачи живут у родителя, поэтому
            listStages(child) пуст. StagesPanel сам скрывается без этапов.
            highlightId — открытая задача: её узел в графе выделяется цветом. */}
        <StagesPanel
          taskId={isParent || !task.parent ? task.id : task.parent}
          onSelect={onSelect}
          refreshKey={stagesTick}
          highlightId={task.id}
        />

        {/* Подзадачи */}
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
            <ul className="space-y-1.5">
              {children.map((c) => (
                <li key={c.id}>
                  <button
                    onClick={() => onSelect(c.id)}
                    className="w-full text-left text-sm rounded-lg p-2
                      bg-surface border border-edge hover:border-accent/50 group"
                  >
                    <div className="flex items-center gap-2">
                      <span className="text-xs text-muted shrink-0">{c.id}</span>
                      <span
                        className={"text-xs shrink-0 font-medium " +
                          (c.status === "done"
                            ? "text-emerald-400"
                            : c.status === "blocked"
                              ? "text-bad"
                              : c.status === "in_progress"
                                ? "text-accent-2"
                                : "text-muted")}
                      >
                        {STATUS_LABEL[c.status]}
                      </span>
                      {c.stage_name && (
                        <span className="text-[11px] shrink-0 rounded-md bg-panel border border-edge px-1.5 py-0.5 text-muted">
                          этап «{c.stage_name}»{c.stage_type && c.stage_type !== "agent" ? ` · ${c.stage_type === "tool" ? "tool" : c.stage_type === "gate" ? "gate" : "approval"}` : ""}
                        </span>
                      )}
                      {c.stage_skipped && (
                        <span className="text-[11px] shrink-0 rounded-md bg-panel border border-edge px-1.5 py-0.5 text-muted">
                          ⏭ пропущен
                        </span>
                      )}
                      {c.approval_required && (
                        <span className="text-[11px] shrink-0 rounded-md bg-amber-500/10 border border-amber-500/40 px-1.5 py-0.5 text-amber-400">
                          ⏸ ожидает подтверждения
                        </span>
                      )}
                    </div>
                    {c.stage_name && c.stage_deps && c.stage_deps.length > 0 && !stageReady(c) && (
                      <div className="text-[11px] text-amber-400/90 mt-0.5">
                        ⏳ ждёт: {c.stage_deps.join(", ")}
                      </div>
                    )}
                    <div className="text-text line-clamp-2 group-hover:text-accent-2">
                      {c.text}
                    </div>
                    {c.executor && c.executor.provider && (
                      <div className="text-[11px] text-muted mt-0.5">
                        🤖 {c.executor.provider}/{c.executor.model}
                      </div>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}

        {/* Промежуточные данные: готовые результаты подзадач, пока идёт сборка
            (после завершения их показывает структурированный блок «Итог») */}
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
                    <div className="text-[11px] text-muted mb-1">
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

        {/* Вложения */}
        <div className="text-xs">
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
            <ul className="space-y-1">
              {task.attachments.map((a) => (
                <li key={a}>
                  <a
                    href={inboxUrl(a)}
                    target="_blank"
                    rel="noreferrer"
                    className="text-accent-2 hover:underline break-all"
                    title="Открыть вложение"
                  >
                    📎 {a}
                  </a>
                </li>
              ))}
            </ul>
          ) : (
            <div className="text-muted">— файлы не прикреплены —</div>
          )}
        </div>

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

        {/* План выполнения: агент составляет его сразу после взятия задачи
            и отмечает пункты по ходу (чекбоксы кликабельны и для владельца). */}
        {(task.plan?.length ?? 0) > 0 && (
          <div className="text-xs bg-panel-2 rounded-lg p-2 border border-edge space-y-1">
            <div className="flex items-center justify-between">
              <div className="text-muted">📋 План выполнения</div>
              <span className="text-[11px] text-muted">
                выполнено {planTotals(task.plan!).done}/{planTotals(task.plan!).total}
              </span>
            </div>
            <div>
              {task.plan!.map((it, i) => (
                <PlanRow key={i} taskId={task.id} item={it} path={[i]}
                         onToggle={togglePlanItem} />
              ))}
            </div>
          </div>
        )}

        {/* AI-помощь (S8.3 + S26.3): скил из задачи и предложение этапов */}
        {!task.skill && (
          <div className="text-xs bg-panel-2 rounded-lg p-2 border border-edge space-y-2">
            <div className="text-muted">✨ AI-помощь</div>
            <div className="flex items-center gap-2 flex-wrap">
              {task.status === "done" && (
                <button
                  disabled={suggestBusy}
                  onClick={async () => {
                    setSuggestBusy(true);
                    setActionMsg(null);
                    try {
                      const r = await taskToSkill(task.id);
                      setActionMsg(
                        r.existed
                          ? "Скил «" + r.skill.name + "» уже существует"
                          : "✓ Черновик скила «" + r.skill.name + "» создан — настройте его в окне «Скилы»",
                      );
                    } catch (e) {
                      setActionMsg("✖ " + String((e as Error)?.message || e).slice(0, 160));
                    } finally {
                      setSuggestBusy(false);
                    }
                  }}
                  className="px-2 py-0.5 rounded border border-edge text-muted hover:text-text hover:border-accent-2/40 disabled:opacity-40"
                  title="Создать черновик скила из этой задачи: шаблон предзаполнится текстом (S8.3)"
                >
                  🧩 Создать скил
                </button>
              )}
              {adviserReady && (
              <button
                disabled={suggestBusy}
                onClick={async () => {
                  setSuggestBusy(true);
                  setActionMsg(null);
                  try {
                    const r = await suggestStages(task.id);
                    if (!r.stages?.length) {
                      setActionMsg("Советник не предложил этапов — попробуйте позже");
                    } else {
                      setStageSuggest(r.stages);
                    }
                  } catch (e) {
                    setActionMsg("✖ " + String((e as Error)?.message || e).slice(0, 160));
                  } finally {
                    setSuggestBusy(false);
                  }
                }}
                className="px-2 py-0.5 rounded border border-edge text-muted hover:text-text hover:border-accent-2/40 disabled:opacity-40"
                title="Советник предложит разбиение на этапы; применить — решаете вы (S26.3)"
              >
                ✨ Предложить этапы
              </button>
              )}
              {suggestBusy && <span className="text-muted">…думает</span>}
            </div>
            {stageSuggest && stageSuggest.length > 0 && (
              <div className="space-y-1">
                {stageSuggest.map((s, i) => (
                  <div key={i} className="rounded-md bg-surface border border-edge p-1.5">
                    <b>{s.name}</b> — {s.text}
                    {s.deps && s.deps.length > 0 && (
                      <span className="text-muted"> ← зависит: {s.deps.join(", ")}</span>
                    )}
                  </div>
                ))}
                <div className="flex items-center gap-2">
                  <button
                    disabled={suggestBusy}
                    onClick={async () => {
                      if (!task) return;
                      setSuggestBusy(true);
                      try {
                        const updated = await setPlan(
                          task.id,
                          stageSuggest.map((s) => ({
                            text: s.name ? s.name + ": " + (s.text || "") : (s.text || ""),
                            done: false,
                          })),
                        );
                        applyTask(updated);
                        setStageSuggest(null);
                        setActionMsg("✓ План этапов применён");
                      } catch (e) {
                        setActionMsg("✖ " + String((e as Error)?.message || e).slice(0, 160));
                      } finally {
                        setSuggestBusy(false);
                      }
                    }}
                    className="px-2 py-0.5 rounded bg-accent text-white text-xs font-medium hover:bg-accent-2 disabled:opacity-40"
                  >
                    ✓ Применить как план
                  </button>
                  <button
                    onClick={() => setStageSuggest(null)}
                    className="text-muted hover:text-text"
                  >
                    отклонить
                  </button>
                </div>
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
                <span className="font-mono text-[10px] text-muted/70 pt-0.5">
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

        {/* Чат исполнения — уточнения пользователя и шаги агента вперемешку.
            «Ход выполнения» встроен в тело задачи: после каждого уточнения
            виден ход действий агента, что происходит прямо сейчас. */}
        <div className="rounded-lg border border-edge bg-surface/60 p-3">
          <div className="flex items-center justify-between mb-2">
            <div className="text-xs text-muted">
              💬 Чат исполнения (уточнения + шаги агента)
            </div>
            <div className="flex items-center gap-2">
              <span className="text-[11px] text-muted">
                событий: {timeline.length}
              </span>
              {executionSpeechText && (
                <TaskResultSpeech text={executionSpeechText} label="Прослушать ход" />
              )}
            </div>
          </div>
          {/* Единый скролл: без внутреннего max-h/overflow — прокручивается
              весь блок панели задачи целиком (шапка остаётся неподвижной). */}
          <div className="text-sm space-y-1.5">
            {timelineHidden > 0 && (
              <button
                onClick={() => setChatLimit((n) => n + 200)}
                className="w-full text-center text-xs text-muted hover:text-accent
                  border border-edge rounded-lg py-1.5 hover:border-accent/40"
              >
                Показать ещё {Math.min(200, timelineHidden)} из {timelineHidden} ранних событий
              </button>
            )}
            {timelineShown.map((e) =>
              e.kind === "step" ? (
                <div key={e.key} className="flex items-start gap-2">
                  <span className="shrink-0 font-mono text-[10px] text-muted/50 w-[52px] pt-0.5 text-right tabular-nums select-none">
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
              ) : (
                <div key={e.key} className="flex flex-col items-end gap-0.5 pl-10 min-w-0">
                  {/* Унифицированное размещение (T348): кнопка озвучивания у каждого
                      блока чата — справа вверху, рядом с временем. */}
                  <div className="flex items-center gap-1.5">
                    <span className="text-[10px] text-muted/70 tabular-nums select-none">
                      {e.ts || (e.pending ? "отправляется…" : "…")}
                    </span>
                    <TaskResultSpeech text={e.text} label="Прослушать блок" compact />
                  </div>
                  <div
                    className={
                      "max-w-[92%] min-w-0 overflow-hidden rounded-xl rounded-br-sm bg-accent/15 border border-accent/30 px-3 py-1.5" +
                      (e.pending ? " opacity-70 animate-pulse" : "")
                    }
                  >
                    <div className="text-text leading-snug break-words whitespace-pre-wrap">
                      {e.text.includes("\n") ? (
                        <Markdown text={e.text} />
                      ) : (
                        <>💬 {e.text}</>
                      )}
                    </div>
                  </div>
                </div>
              ),
            )}
            {timeline.length === 0 && (
              <div className="text-muted">
                Задача создана — ход решения появится здесь.
              </div>
            )}
            {/* Живой индикатор: задача решается — видно, что агент «в процессе»,
                даже если он ещё не написал ни одной строки (T331). */}
            {task.status === "in_progress" && (
              <div className="flex items-center gap-1.5 text-[11px] text-muted/80 italic">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-400 animate-pulse" />
                агент работает — мысли и шаги появляются здесь в реальном времени
              </div>
            )}
          </div>
        </div>

        {/* Итог показываем после завершения; озвучивание — по блокам чата
            и кнопкой у каждого этапа ниже. */}
        {isFinished &&
          (task.result || children.length > 0) && (
            <div className="rounded-lg border border-accent/40 bg-accent/5 p-3">
              <div className="flex items-center justify-between gap-2 mb-2">
                <div className="text-xs text-muted">📌 Итог / результат</div>
                {task.result && (
                  <TaskResultSpeech text={prettyResult(task.result)} label="Прослушать итог" compact />
                )}
              </div>
              {children.length > 0 && (
                <div className="space-y-2 mb-3">
                  <div className="text-[11px] text-muted">
                    Результаты по этапам ({children.filter((c) => c.status === "done").length}/
                    {children.length} готово)
                  </div>
                  {children.map((c) => (
                    <div
                      key={c.id}
                      className="rounded-lg bg-panel-2 border border-edge p-2"
                    >
                      <div className="flex items-center justify-between gap-2 mb-1">
                        <div className="text-[11px] text-muted min-w-0 truncate">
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
              {task.result ? (
                <Markdown text={prettyResult(task.result)} />
              ) : (
                children.length === 0 && (
                  <div className="text-sm text-muted">(результат ещё не записан)</div>
                )
              )}
            </div>
          )}
      </div>
    </aside>
  );
}
