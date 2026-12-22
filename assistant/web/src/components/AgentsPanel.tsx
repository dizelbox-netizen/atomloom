import { useMemo, useState } from "react";
import Page from "./ui/Page";
import { getHealth, type Health, type OrchestratorAgent } from "../api";
import { Badge, Button } from "../ui/primitives";
import { fmtMskShort } from "../utils";
import type { Task } from "../types";
import { useVisiblePoll } from "../hooks/useVisiblePoll";
import { taskListTitle } from "./TaskListRow";
import { shortTaskNo } from "./TaskCard";

/**
 * Раздел «Агенты» (T967, фаза C, п.14 мастер-промпта): подробные состояния
 * агентов очереди — ранее они были разбросаны по боковой панели. В сайдбаре
 * остаётся компактный индикатор «Агенты: X работают · Y доступны», детали —
 * здесь. Раздел разделяет понятия: «включён» (берёт новые задачи),
 * «запущен» (живые слоты цикла), «занят» (решает задачу сейчас).
 */

const AGENT_LABELS: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
  "gpt-oss": "GPT-OSS",
};

const CAP_LABELS: Record<string, string> = {
  mcp: "MCP",
  bash: "bash",
  web: "web",
  files: "files",
};

function AgentCard({
  name,
  info,
}: {
  name: string;
  info: OrchestratorAgent;
}) {
  const enabled = info.enabled !== false;
  const alive = info.alive_slots?.length ?? 0;
  const active = info.active ?? 0;
  const loadPct = Math.round((info.load ?? 0) * 100);
  const state = !enabled
    ? { label: "Выключен", tone: "muted" as const }
    : active > 0
      ? { label: "Решает задачи", tone: "ok" as const }
      : alive > 0
        ? { label: "На связи, свободен", tone: "accent" as const }
        : { label: "Не запущен", tone: "warn" as const };
  return (
    <div className="min-w-0 rounded-xl border border-edge bg-panel-2/40 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-[0.9375rem] font-semibold">
          {AGENT_LABELS[name] ?? name}
        </h3>
        <Badge tone={state.tone}>{state.label}</Badge>
        {!enabled && <Badge tone="bad">Новые задачи не берёт</Badge>}
      </div>
      <dl className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-xs">
        <div>
          <dt className="text-muted">Запущено</dt>
          <dd className="font-semibold tabular-nums">{alive}</dd>
        </div>
        <div>
          <dt className="text-muted">В работе</dt>
          <dd className="font-semibold tabular-nums">{active}</dd>
        </div>
        <div>
          <dt className="text-muted">Нагрузка</dt>
          <dd className="font-semibold tabular-nums">{loadPct}%</dd>
        </div>
        <div>
          <dt className="text-muted">Возможности</dt>
          <dd className="min-w-0">
            {(info.caps ?? []).map((c) => CAP_LABELS[c] ?? c).join(", ") || "—"}
          </dd>
        </div>
      </dl>
    </div>
  );
}

export default function AgentsPanel({
  onClose, onOpenDiagnostics, tasks = [], onOpenTask,
}: {
  onClose: () => void;
  onOpenDiagnostics: () => void;
  tasks?: Task[];
  onOpenTask?: (id: string) => void;
}) {
  const [health, setHealth] = useState<Health | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, retry] = useState(0);
  const load = useMemo(() => () => getHealth(), [attempt]);
  useVisiblePoll(load, data => { setHealth(data); setFailed(false); }, 15_000, () => setFailed(true));
  const byId = useMemo(() => new Map(tasks.map(t => [t.id, t])), [tasks]);
  const agents = Object.entries(health?.orchestrator?.agents ?? {});
  const leases = Object.entries(health?.leases ?? {}).filter(([, lease]) => lease.agent && !lease.stale);

  return <Page id="agents" onClose={onClose}
    subtitle="Откройте задачу, чтобы посмотреть ход работы или дать уточнение."
    headerExtra={<><a className="text-sm text-accent-2 hover:underline" href="?page=settings&tab=agents">Включить или выключить агентов</a>
      <Button size="sm" variant="ghost" onClick={onOpenDiagnostics}>Диагностика</Button></>}>
    <div className="section-feed">
      {failed && <p role="alert" className="work-error">
        {health ? "Не удалось обновить статусы. Показаны последние данные." : "Не удалось загрузить статусы агентов."}
        <button onClick={() => { setFailed(false); retry(n => n + 1); }}>Повторить</button>
      </p>}
      {!health && !failed && <p role="status" className="text-muted">Проверяю, кто сейчас работает…</p>}
      {health && <>
        <section aria-label="Текущие задачи агентов" className="work-panel">
          <div className="work-panel-head"><h2>Сейчас в работе · {leases.length}</h2></div>
          {leases.map(([tid, lease]) => {
            const task = byId.get(tid);
            const name = lease.agent?.split("#")[0] ?? "";
            const title = task && taskListTitle(task, task.review_of ? byId.get(task.review_of)?.title : undefined);
            return <button className="work-item" key={tid} onClick={() => onOpenTask?.(tid)} disabled={!onOpenTask}>
              <span className="work-meta">
                <span className="work-agent">{AGENT_LABELS[name] ?? name}</span>
                <span className="work-number">{shortTaskNo(tid)}</span>
                {lease.started && <time>С {fmtMskShort(lease.started)}</time>}
              </span>
              <span className="work-title">{title || tid}</span>
            </button>;
          })}
          {!leases.length && <div className="work-empty">Сейчас нет задач в работе.</div>}
        </section>
        <h3 className="mb-3 mt-6 font-semibold">Состояние агентов</h3>
        <div className="agent-states">
          {agents.map(([name, info]) => <AgentCard key={name} name={name} info={info} />)}
          {!agents.length && <p className="text-sm text-muted">Нет данных об агентах.</p>}
        </div>
      </>}
    </div>
  </Page>;
}
