import { useMemo, useState, useEffect, useLayoutEffect, useRef, type MutableRefObject } from "react";
import { Icon } from "../ui/Icon";
import { listResultAuthors } from "../api";
import type { Task } from "../types";
import { STATUS_STYLE } from "../ui/status";
import DayOverview, { asMoscow, timeOf, groupResults } from "./DayOverview";
import { fmtMskShort, parseTs } from "../utils";
import { loadViewed, unreadResult, viewKey } from "../viewedTasks";
import type { PageId } from "../sections";
import type { SyncState } from "../hooks/useLiveTasks";
import Composer from "./Composer";
import { taskListTitle } from "./TaskListRow";
import { shortTaskNo } from "./TaskCard";

const stages = {
  decision: "Требуют решения", running: "В работе", open: "В очереди", review: "На проверке",
  waits_owner: "Ждут вас", blocked: "На паузе",
};
type Stage = keyof typeof stages;
const noTasks = {
  decision: "Решения пока не требуются.", running: "Нет задач в работе.", open: "Очередь пуста.", review: "Сейчас нет задач на проверке.",
  waits_owner: "Сейчас от вас ничего не требуется.", blocked: "Приостановленных задач нет.",
};

const agentLabels: Record<string, string> = {
  claude: "Claude", codex: "Codex", opencode: "OpenCode", "gpt-oss": "GPT-OSS", fastpath: "Быстрые ответы",
};
const reviewsKey = "assistant.home.includeReviews";
function agentName(task: Task, authors: ReadonlyMap<string, string>) {
  const name = task.status === "in_progress" ? task.assignee
    : task.status === "open" ? task.assignee || task.runner
    : task.result_agent || (task.status === "done" && authors.get(task.id)) || task.assignee;
  return name && name !== "any" ? name.split("#")[0] : "";
}

export type HomeSnapshot = {
  agent: string; stage: Stage; unread: boolean; showResults: boolean;
  runningLimit: number; limit: number; top: number; todayOnly?: boolean; changesOnly?: boolean; lastVisit?: number;
};

function summary(result: string) {
  return result.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/^[#>\s*-]+/gm, "").replace(/[*`]/g, "").replace(/\s+/g, " ").trim();
}

export default function HomePage({ tasks, onOpenTask, onOpenTasks, onCreated,
  sync = "ready", compose = false, onCompose, onOpenPage, snapshot }: {
  tasks: Task[];
  onOpenTask: (id: string) => void;
  onOpenTasks: () => void;
  onCreated: (id: string) => void;
  sync?: SyncState;
  snapshot?: MutableRefObject<HomeSnapshot | null>;
  compose?: boolean;
  onCompose?: (open: boolean) => void;
  onOpenPage?: (page: PageId) => void;
}) {
  const [saved] = useState(() => snapshot?.current);
  const [viewed, setViewed] = useState(loadViewed);
  const [now, setNow] = useState(Date.now);
  const [undo, setUndo] = useState<{before: Record<string,string>; changed: Record<string,string>}>();
  const [todayOnly, setTodayOnly] = useState(saved?.todayOnly ?? false);
  const [changesOnly, setChangesOnly] = useState(saved?.changesOnly ?? false);
  const [lastVisit] = useState(() => {
    if (saved?.changesOnly && saved.lastVisit != null) return saved.lastVisit;
    try { return Number(localStorage.getItem("assistant.lastOverview")) || 0; } catch { return 0; }
  });
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(timer);
  }, []);
  useEffect(() => {
    if (sync === "ready" && tasks.length && !document.hidden) {
      try { localStorage.setItem("assistant.lastOverview", String(Date.now())); } catch { /* session only */ }
    }
  }, [sync, tasks]);
  function persist(next: Record<string,string>) {
    setViewed(next);
    try { localStorage.setItem("assistant.viewed", JSON.stringify(next)); } catch { /* session only */ }
  }
  const [chosenStage, setStage] = useState<Stage | undefined>(saved?.stage);
  const [unread, setUnread] = useState(saved?.unread ?? false);
  const [includeReviews, setIncludeReviews] = useState(() => {
    try { return localStorage.getItem(reviewsKey) === "1"; } catch { return false; }
  });
  const [showResults, setShowResults] = useState(saved?.showResults ?? false);
  const [runningLimit, setRunningLimit] = useState(saved?.runningLimit ?? 8);
  const [limit, setLimit] = useState(saved?.limit ?? 8);
  const [agent, setAgent] = useState(saved?.agent ?? "");
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (saved && root.current) root.current.scrollTop = saved.top;
  }, [saved]);
  function open(id: string) {
    if (snapshot) snapshot.current = { stage, unread, showResults, agent, limit, runningLimit, todayOnly, changesOnly, lastVisit, top: root.current?.scrollTop ?? 0 };
    onOpenTask(id);
  }
  const editor = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (compose) {
      editor.current?.scrollIntoView?.({ block: "nearest" });
      editor.current?.querySelector("textarea")?.focus();
    }
  }, [compose]);
  useEffect(() => {
    const refresh = () => setViewed(loadViewed());
    window.addEventListener("storage", refresh);
    return () => window.removeEventListener("storage", refresh);
  }, []);

  const byId = useMemo(() => new Map(tasks.map(t => [t.id, t])), [tasks]);
  const [authors, setAuthors] = useState(() => new Map<string, string>());
  const legacyResult = useMemo(() => {
    if (tasks.some(t => t.result_agent)) return;
    return tasks.find(t => t.brief && t.status === "done")?.id;
  }, [tasks]);
  useEffect(() => {
    if (!legacyResult) return;
    let cancelled = false;
    listResultAuthors().then(({ results }) => {
      if (!cancelled) setAuthors(new Map(results.map(r => [r.task_id, r.saved_by])));
    }).catch(() => { /* Результаты без автора остаются в общем списке. */ });
    return () => { cancelled = true; };
  }, [legacyResult]);
  const { lists, done, agents, hasReviews } = useMemo(() => {
    const lists: Record<Stage, Task[]> = { decision: [], running: [], open: [], review: [], waits_owner: [], blocked: [] };
    const done: Task[] = [];
    let hasReviews = false;
    const names = new Set<string>();
    for (const t of tasks) {
      if (!["done", "in_progress", "review", "open", "waits_owner", "blocked"].includes(t.status)) continue;
      const name = agentName(t, authors);
      if (name) names.add(name);
      if (agent && name !== agent) continue;
      if (t.status === "done") {
        if (t.review_of) hasReviews = true;
        if (includeReviews || !t.review_of) done.push(t);
      } else if (t.status === "in_progress") lists.running.push(t);
      else if (t.status === "open" || t.status === "review" || t.status === "waits_owner" || t.status === "blocked") lists[t.status].push(t);
    }
    lists.decision = [...lists.waits_owner, ...lists.blocked];
    if (agent) names.add(agent);
    done.sort((a, b) => (b.updated || b.created || "").localeCompare(a.updated || a.created || ""));
    return { lists, done, agents: Array.from(names).sort(), hasReviews };
  }, [tasks, agent, authors, includeReviews]);
  const stage = chosenStage ?? (lists.running.length ? "running" : lists.decision.length ? "decision" :
    lists.open.length ? "open" : lists.review.length ? "review" : "running");
  const fresh = useMemo(() => done.filter(t => unreadResult(t, viewed)), [done, viewed]);
  const date = asMoscow(now).slice(0,10);
  const today = useMemo(() => done.filter(t => asMoscow(timeOf(t)).startsWith(date)), [date, done]);
  const changed = useMemo(() => done.filter(t => timeOf(t) > lastVisit), [lastVisit, done]);
  const results = todayOnly ? today : changesOnly ? changed : unread ? fresh : done;
  const grouped = useMemo(() => groupResults(results), [results]);
  function resultFilter(filter: "all"|"fresh"|"today"|"changes") {
    setTodayOnly(filter === "today"); setChangesOnly(filter === "changes");
    setUnread(filter === "fresh"); setShowResults(true); setLimit(8);
  }
  function markAll() {
    const before = {...loadViewed(), ...viewed};
    const changed = Object.fromEntries(results.filter(t => unreadResult(t,before)).map(t => [t.id, viewKey(t)]));
    setUndo({before, changed});
    persist({...before, ...changed});
  }
  function revert() {
    if (!undo) return;
    const next = {...viewed, ...loadViewed()};
    for (const [id, at] of Object.entries(undo.changed)) {
      if (next[id] !== at) continue;
      if (undo.before[id]) next[id] = undo.before[id]; else delete next[id];
    }
    persist(next); setUndo(undefined);
  }
  const loading = !tasks.length && sync === "loading";
  const rows = (items: Task[], result = false) => items.map(task => {
    const title = task.skill === "дежурство-oms-duty" ? "Дежурство OMS · разбор тредов" : taskListTitle(task, task.review_of ? byId.get(task.review_of)?.title : undefined);
    const isNew = unreadResult(task, viewed);
    const name = agentName(task, authors);
    return <button className="work-item" key={task.id} onClick={() => open(task.id)}>
      <span className="work-meta">
        <span className={"work-dot " + (STATUS_STYLE[task.status] ?? STATUS_STYLE.open).dot} />
        <span className="work-number">{shortTaskNo(task.id)}</span>
        {name && <span className="work-agent">{agentLabels[name] ?? name}</span>}
        {isNew && <span className="work-new">Новое</span>}
        <time>{fmtMskShort(task.updated || task.created)}</time>
      </span>
      <span className="work-title" title={title}>{title.replace(/\\([[\]()])/g, "$1")}</span>
      {!result && task.status === "in_progress" && <span className="work-summary">
        {task.stage_name || "Выполнение"} · {Math.max(0, Math.floor((now - (parseTs(task.progress_at || task.updated || task.created)?.getTime() ?? now))/60000))} мин без новых записей
      </span>}
      {result && task.result && <span className="work-summary">{summary(task.result)}</span>}
    </button>;
  });
  return <div ref={root} className="home-view h-full overflow-y-auto">
    <div className="work-overview">
      <div className="work-head">
        <h1>Работа агентов</h1>
        <div>
          <select value={agent} aria-label="Исполнитель" onChange={e => {
            setAgent(e.target.value); setLimit(8); setRunningLimit(8);
          }}>
            <option value="">Все агенты</option>
            {agents.map(name => <option key={name} value={name}>{agentLabels[name] ?? name}</option>)}
          </select>
          <button onClick={onOpenTasks}>Все задачи <Icon name="go" size={15}/></button>
        </div>
      </div>
      {onOpenPage && !loading && <>
        <div className="work-stats">
          <button onClick={() => { setStage("decision"); setShowResults(false); }}>
            <b>{lists.waits_owner.length + lists.blocked.length}</b> Требуют решения</button>
          <button onClick={() => { setStage("running"); setShowResults(false); }}><b>{lists.running.length}</b> В работе</button>
          <button aria-pressed={todayOnly} onClick={() => resultFilter("today")}><b>{today.length}</b> Готово сегодня</button>
          <button aria-pressed={changesOnly} onClick={() => resultFilter(lastVisit ? "changes" : "fresh")}><b>{lastVisit ? changed.length : fresh.length}</b>
            {lastVisit ? "С прошлого визита" : "Новых результатов"}</button>
        </div>
        <DayOverview tasks={tasks} today={today} onOpen={open} navigate={onOpenPage} now={now}/>
      </>}
      {compose && <div ref={editor} className="work-composer">
        <div><h2>Чем займёмся?</h2><button onClick={() => onCompose?.(false)} aria-label="Свернуть форму"><Icon name="close"/></button></div>
        <Composer onCreated={onCreated} />
      </div>}
      {sync === "error" && <div role="alert" className="work-error">Не удалось обновить задачи.
        <button onClick={() => window.dispatchEvent(new Event("assistant:refresh-tasks"))}>Повторить</button>
      </div>}
      {loading ? <p role="status">Загружаю задачи и результаты…</p> : (tasks.length > 0 || sync === "ready") &&
      <div className="work-grid" data-show={showResults ? "results" : "current"}>
        <div className="work-switch" role="group" aria-label="На главной">
          <button aria-pressed={!showResults} onClick={() => setShowResults(false)}>Задачи</button>
          <button aria-pressed={showResults} onClick={() => setShowResults(true)}>Результаты</button>
        </div>
        <section className="work-panel" aria-label="Текущие задачи">
          <div className="work-panel-head"><h2><Icon name="tasks" size={19}/> Текущие задачи</h2>
            {onOpenPage && <button onClick={() => onOpenPage("agents")}>Агенты <Icon name="go" size={14}/></button>}
          </div>
          <div className="work-tabs" role="group" aria-label="Состояние задач">
            {(Object.keys(stages) as Stage[]).filter(key =>
              key === "running" || key === "open" || key === "review" || stage === key || (key !== "decision" && lists[key].length > 0)).map(key =>
              <button key={key} aria-pressed={stage === key} onClick={() => { setStage(key); setRunningLimit(8); }}>
                <span>{stages[key]}</span>{" "}<b>{lists[key].length}</b>
              </button>)}
          </div>
          {rows(lists[stage].slice(0, runningLimit))}
          {lists[stage].length === 0 && <div className="work-empty">{agent ? "У этого исполнителя здесь нет задач." : noTasks[stage]}
            {stage === "running" && !!lists.open.length && <button onClick={() => setStage("open")}>Посмотреть очередь</button>}
          </div>}
          {lists[stage].length > runningLimit && <button className="work-more" onClick={() => setRunningLimit(n => n + 8)}>Показать ещё</button>}
        </section>
        <section className="work-panel" aria-label="Недавние результаты">
          <div className="work-panel-head"><h2><Icon name="check" size={20}/> Недавние результаты</h2>
            {hasReviews && <label className="work-reviews">
              <input type="checkbox" checked={includeReviews} onChange={e => {
                const enabled = e.target.checked;
                setIncludeReviews(enabled);
                setLimit(8);
                try { localStorage.setItem(reviewsKey, enabled ? "1" : "0"); } catch { /* Только для этой вкладки. */ }
              }} />
              Показывать проверки
            </label>}
          </div>
          <div className="work-tabs" role="group" aria-label="Показывать результаты">
            <button aria-pressed={!unread && !todayOnly && !changesOnly} onClick={() => resultFilter("all")}>Все <b>{done.length}</b></button>
            <button aria-pressed={unread} onClick={() => resultFilter("fresh")}>Не просмотрены <b>{fresh.length}</b></button>
          </div>
          <div className="result-tools">
            <span>{todayOnly ? "Сегодня" : changesOnly ? "С прошлого визита" : "Групп"} · {grouped.length}</span>
            {undo ? <button onClick={revert}>Отменить отметку · {Object.keys(undo.changed).length}</button> :
              results.some(t => unreadResult(t,viewed)) && <button onClick={markAll}>Отметить все просмотренными</button>}
          </div>
          {grouped.slice(0, limit).map(([head, ...others]) => <div key={head.id}>
            {rows([head],true)}
            {!!others.length && <details className="work-history">
              <summary>Ещё {others.length} по этой теме</summary>{rows(others.slice(0,20),true)}
              {others.length > 20 && <details><summary>Показать остальные · {others.length-20}</summary>{rows(others.slice(20),true)}</details>}
            </details>}
          </div>)}
          {!results.length && <div className="work-empty">{!done.length && hasReviews && !includeReviews
            ? "Пока есть только проверки. Включите их показ выше."
            : todayOnly || changesOnly ? "За этот период нет результатов." : unread ? "Вы просмотрели все результаты." : agent ? "У этого исполнителя пока нет результатов." : "Здесь появятся результаты выполненных задач."}</div>}
          {grouped.length > limit && <button className="work-more" onClick={() => setLimit(n => n + 8)}>Ещё результаты</button>}
        </section>
      </div>}
    </div>
  </div>;
}
