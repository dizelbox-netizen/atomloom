import { useCallback, useEffect, useState } from "react";
import {
  cancelWorkflow,
  decideStage,
  getQuality,
  listStages,
  pauseWorkflow,
  setQualityResult,
} from "../api";
import type { QualityOverview, StageInfo } from "../types";
import { STATUS_LABEL } from "../types";

/** Цвет статуса этапа — палитра владельца T527, консистентно с карточками
 *  задач (ui/status.ts): решающиеся — оранжевый, ожидающие — голубой,
 *  готовые — зелёный, проблемные (blocked/dropped) — красный,
 *  по расписанию — фиолетовый. text — цвет для SVG currentColor (заливка и
 *  рамка блока на флоу), border — рамка строки в списке этапов. */
function stageColor(s: string): { text: string; dot: string; border: string } {
  if (s === "done")
    return { text: "text-emerald-400", dot: "bg-emerald-500", border: "border-emerald-500/30" };
  if (s === "in_progress")
    return { text: "text-amber-300", dot: "bg-amber-400 animate-pulse", border: "border-amber-400/50" };
  if (s === "blocked" || s === "dropped")
    return { text: "text-rose-400", dot: "bg-rose-400", border: "border-rose-500/40" };
  if (s === "scheduled")
    return { text: "text-violet-300", dot: "bg-violet-400", border: "border-violet-500/40" };
  if (s === "open")
    return { text: "text-sky-300", dot: "bg-sky-400", border: "border-sky-500/30" };
  return { text: "text-muted", dot: "bg-amber-400", border: "border-edge" };
}

const STAGE_TYPE_LABEL: Record<string, string> = {
  agent: "агент",
  tool: "tool",
  gate: "gate",
  approval: "согласование",
};

const CHECK_STATUS_STYLE: Record<string, { label: string; cls: string }> = {
  pending: { label: "не проверено", cls: "text-muted border-edge" },
  passed: { label: "passed", cls: "text-emerald-400 border-emerald-500/40" },
  failed: { label: "failed", cls: "text-bad border-rose-500/40" },
  waived: { label: "waived (владельцем)", cls: "text-muted border-edge" },
  needs_rework: { label: "на доработку", cls: "text-amber-400 border-amber-500/40" },
  blocked: { label: "blocked", cls: "text-bad border-rose-500/40" },
  inconclusive: { label: "неясно", cls: "text-amber-400 border-amber-500/40" },
};

/** DAG-монитор этапов (Фаза 7, T384): слоёная раскладка по зависимостям,
 *  узлы кликабельны (открыть задачу-этап), дуги — зависимости.
 *  highlightId (T413) — id открытой задачи: её узел выделяется цветом. */
function StageDag({
  stages,
  onSelect,
  highlightId,
}: {
  stages: StageInfo[];
  onSelect: (id: string) => void;
  highlightId?: string;
}) {
  const NODE_W = 150;
  const NODE_H = 44;
  const GAP = 46;
  // глубина узла = 1 + max(глубина deps); guard от циклов — набор visit
  const depth = new Map<string, number>();
  const byName = new Map(stages.map((s) => [s.name, s]));
  const calc = (name: string, seen: Set<string>): number => {
    if (depth.has(name)) return depth.get(name)!;
    const st = byName.get(name);
    if (!st || seen.has(name)) return 0;
    seen.add(name);
    const d = st.deps.length
      ? 1 + Math.max(...st.deps.map((dp) => calc(dp, seen)))
      : 0;
    depth.set(name, Math.max(depth.get(name) ?? 0, d));
    return d;
  };
  stages.forEach((s) => calc(s.name, new Set()));
  const maxDepth = Math.max(0, ...depth.values());
  const columns: StageInfo[][] = Array.from({ length: maxDepth + 1 }, () => []);
  stages.forEach((s) => columns[depth.get(s.name) ?? 0].push(s));

  const height = Math.max(...columns.map((c) => c.length)) * (NODE_H + GAP);
  const pos = new Map<string, { x: number; y: number }>();
  columns.forEach((col, ci) =>
    col.forEach((s, ri) =>
      pos.set(s.name, { x: ci * (NODE_W + GAP), y: ri * (NODE_H + GAP) }),
    ),
  );

  return (
    <div className="overflow-auto">
      <svg
        width={columns.length * (NODE_W + GAP)}
        height={Math.max(height, NODE_H)}
        className="min-w-full"
      >
        <defs>
          <marker id="dag-arrow" viewBox="0 0 10 10" refX={9} refY={5}
            markerWidth={6} markerHeight={6} orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="currentColor" className="text-edge" />
          </marker>
        </defs>
        {stages.map((s) =>
          s.deps.map((d) => {
            const from = pos.get(d);
            const to = pos.get(s.name);
            if (!from || !to) return null;
            const x1 = from.x + NODE_W;
            const y1 = from.y + NODE_H / 2;
            const x2 = to.x;
            const y2 = to.y + NODE_H / 2;
            const mx = (x1 + x2) / 2;
            return (
              <path
                key={d + "->" + s.name}
                d={`M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`}
                fill="none"
                stroke="currentColor"
                className="text-edge"
                strokeWidth={1.5}
                markerEnd="url(#dag-arrow)"
              />
            );
          }),
        )}
        {stages.map((s) => {
          const p = pos.get(s.name)!;
          const c = stageColor(s.status);
          // T413: узел открытой задачи — акцентная заливка + толстая рамка
          const selected = s.id === highlightId;
          return (
            <g key={s.id} transform={`translate(${p.x}, ${p.y})`}
               className={"cursor-pointer" +
                 (!selected && s.status === "in_progress"
                   ? " animate-[pulse-soft_3s_ease-in-out_infinite]" : "")}
               onClick={() => onSelect(s.id)}>
              {/* T508: подсказка на узле — что конкретно делает этап */}
              <title>
                {s.name + " — " + (STATUS_LABEL[s.status] || s.status) +
                  (s.text ? "\n\n" + s.text : "")}
              </title>
              {/* T527 (уточнение владельца): блок флоу подсвечивается
                  статусом целиком — заливка + рамка цветом статуса */}
              <rect width={NODE_W} height={NODE_H} rx={8}
                className={selected ? "text-accent" : c.text}
                fill="currentColor"
                fillOpacity={selected ? 0.2 : 0.14} />
              <rect width={NODE_W} height={NODE_H} rx={8} fill="none"
                stroke="currentColor" strokeWidth={selected ? 2 : 1.5}
                className={selected ? "text-accent" : c.text}
                strokeOpacity={selected ? 1 : 0.7} />
              <circle cx={13} cy={NODE_H / 2} r={4} className={c.dot} />
              <text x={25} y={18} className="fill-current text-[0.6875rem] font-medium">
                {s.name.slice(0, 18)}
              </text>
              <text x={25} y={33} className="fill-current text-[9px] opacity-70">
                {(STATUS_LABEL[s.status] || s.status) +
                  (s.type && s.type !== "agent" ? " · " + STAGE_TYPE_LABEL[s.type] : "") +
                  (s.runner && s.runner !== "any" ? " · 👤 " + s.runner : "") +
                  (s.retry_count
                    ? " · ↻" + s.retry_count + "/" + (s.max_retries ?? 0)
                    : "")}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

/** Карточка качества этапа (Фаза 7): проверки, счётчик доработок, действия
 *  владельца (human/agent-проверки). Ничего не показывает, если проверок нет. */
function QualityCard({ taskId }: { taskId: string }) {
  const [q, setQ] = useState<QualityOverview | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);

  const load = useCallback(() => {
    getQuality(taskId)
      .then(setQ)
      .catch(() => setQ(null));
  }, [taskId]);
  useEffect(load, [load]);

  const act = async (checkId: string, status: string) => {
    setBusy(true);
    setMsg(null);
    try {
      await setQualityResult(taskId, checkId, { status });
      load();
      setMsg("✓ Результат записан: " + status);
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e));
    } finally {
      setBusy(false);
    }
  };

  if (!q || q.checks.length === 0) return null;

  return (
    <div className="rounded-lg border border-edge bg-panel-2 p-3 space-y-1.5">
      <div className="flex items-center justify-between">
        <span className="text-xs text-muted">🧪 Качество</span>
        <span className="text-[0.75rem] text-muted" title="Возвраты на доработку / предел">
          доработки: {q.rework_count}/{q.max_rework}
          {q.all_passed && <span className="text-emerald-400 ml-1.5">✓ все пройдены</span>}
        </span>
      </div>
      {q.checks.map((c) => {
        const st = CHECK_STATUS_STYLE[c.status] ?? CHECK_STATUS_STYLE.pending;
        const manual = c.type === "human" || c.type === "agent";
        return (
          <div key={c.id} className="rounded-md bg-surface border border-edge p-2">
            <div className="flex items-center gap-2 flex-wrap">
              <span className={"text-[0.75rem] rounded border px-1.5 py-0.5 " + st.cls}>
                {st.label}
              </span>
              <span className="text-sm min-w-0 truncate" title={c.title}>
                {c.title || c.id}
              </span>
              <span className="text-[0.75rem] text-muted">
                {c.type === "script"
                  ? "script: " + (c.script || "?")
                  : c.type === "human"
                    ? "решение владельца"
                    : "проверка агентом"}
              </span>
              {c.by && (
                <span className="text-[0.6875rem] text-muted/70 ml-auto shrink-0">{c.by}</span>
              )}
            </div>
            {c.result && (
              <div className="text-[0.75rem] text-muted mt-1 line-clamp-3 whitespace-pre-wrap">
                {c.result}
              </div>
            )}
            {c.error && <div className="text-[0.75rem] text-bad mt-1">{c.error}</div>}
            {manual && (
              <div className="flex items-center gap-1.5 mt-1.5">
                <button onClick={() => act(c.id, "passed")} disabled={busy}
                  className="px-2 py-0.5 rounded border border-emerald-500/40 text-emerald-400 text-xs hover:bg-emerald-500/10 disabled:opacity-40">
                  ✓ passed
                </button>
                <button onClick={() => act(c.id, "failed")} disabled={busy}
                  title="Вернуть этап на доработку (rework-цикл, предел max_rework)"
                  className="px-2 py-0.5 rounded border border-rose-500/40 text-bad text-xs hover:bg-rose-500/10 disabled:opacity-40">
                  ✖ failed
                </button>
                <button onClick={() => act(c.id, "inconclusive")} disabled={busy}
                  className="px-2 py-0.5 rounded border border-edge text-muted text-xs hover:text-text disabled:opacity-40">
                  ? неясно
                </button>
              </div>
            )}
          </div>
        );
      })}
      {msg && (
        <div className={"text-xs " + (msg.startsWith("✖") ? "text-bad" : "text-emerald-400")}>
          {msg}
        </div>
      )}
    </div>
  );
}

/** Блок «Этапы workflow» в панели задачи: DAG + approval-действия +
 *  карточка качества. Не рендерится, если у задачи нет этапов. */
export default function StagesPanel({
  taskId,
  onSelect,
  refreshKey = 0,
  highlightId,
}: {
  taskId: string;
  onSelect: (id: string) => void;
  /** id открытой задачи (T413): в DAG выделяется её узел. */
  highlightId?: string;
  /** Меняется при каждом реальном обновлении задачи родителем — панель
   *  перечитывает этапы, иначе устаревший approval-блок висит до F5
   *  (бага 04.11: решение принято движком, «ждёт подтверждения» на экране). */
  refreshKey?: number;
}) {
  const [stages, setStages] = useState<StageInfo[] | null>(null);
  const [paused, setPaused] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);

  const load = useCallback(() => {
    listStages(taskId)
      .then((r) => {
        setStages(r.stages?.length ? r.stages : null);
        setPaused(!!r.paused);
      })
      .catch(() => setStages(null));
  }, [taskId]);
  useEffect(load, [load, refreshKey]);

  if (!stages) return null;

  const decide = async (stage: string, decision: "approve" | "reject") => {
    setBusy(stage);
    setMsg(null);
    try {
      await decideStage(taskId, stage, decision);
      load();
      setMsg(
        decision === "approve"
          ? "✓ Этап подтверждён"
          : "✖ Этап возвращён на доработку",
      );
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e));
    } finally {
      setBusy(null);
    }
  };

  const pending = stages.filter((s) => s.approval_required);

  const togglePause = async () => {
    setBusy("workflow");
    setMsg(null);
    try {
      const r = await pauseWorkflow(taskId, !paused);
      setPaused(!!r.paused);
      setMsg(r.paused ? "⏸ Процесс на паузе — этапы не выдаются" : "▶ Процесс возобновлён");
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e));
    } finally {
      setBusy(null);
    }
  };

  const cancelProcess = async () => {
    // подтверждение обязательно: отмена необратима — незавершённые этапы
    // получат dropped, родитель закроется
    if (!window.confirm("Отменить весь многоагентный процесс? Незавершённые этапы будут остановлены (dropped), отменить нельзя.")) {
      return;
    }
    setBusy("workflow");
    setMsg(null);
    try {
      await cancelWorkflow(taskId);
      setMsg("✖ Процесс отменён");
      load();
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e));
    } finally {
      setBusy(null);
    }
  };

  // процесс жив, пока есть незавершённые этапы: завершённый нечего ставить на паузу
  const processActive = stages.some((s) => !["done", "dropped", "blocked"].includes(s.status));

  return (
    <div className="rounded-lg border border-edge bg-panel-2 p-3 space-y-2">
      <div className="flex items-center justify-between">
        <span className="text-xs text-muted">
          🧪 Этапы workflow ({stages.filter((s) => s.status === "done").length}/{stages.length})
        </span>
        <div className="flex items-center gap-2">
          {paused && <span className="text-[0.75rem] text-amber-400">⏸ на паузе</span>}
          {processActive && (
            <button onClick={togglePause} disabled={busy === "workflow"}
              className="text-[0.75rem] text-accent-2 hover:underline disabled:opacity-40"
              title={paused ? "Возобновить выдачу этапов агентам" : "Поставить процесс на паузу (этапы не выдаются)"}>
              {paused ? "▶ продолжить" : "⏸ пауза"}
            </button>
          )}
          {processActive && (
            <button onClick={cancelProcess} disabled={busy === "workflow"}
              className="text-[0.75rem] text-bad hover:underline disabled:opacity-40"
              title="Остановить весь процесс (незавершённые этапы -> dropped)">
              ✖ отменить
            </button>
          )}
          <button onClick={load} className="text-[0.75rem] text-accent-2 hover:underline"
            title="Обновить граф этапов">
            обновить
          </button>
        </div>
      </div>
      <StageDag stages={stages} onSelect={onSelect} highlightId={highlightId} />
      {/* T508: расшифровка этапов списком — по DAG «4/5 готово» не видно,
          чем занят каждый исполнитель; здесь имя + статус + суть работы */}
      <ul className="space-y-1">
        {stages.map((s) => (
          <li key={s.id}>
            <button onClick={() => onSelect(s.id)}
              className={"w-full text-left text-xs rounded-md px-2 py-1 bg-surface "
                + stageColor(s.status).border + " hover:border-accent/50 flex items-start gap-2"}>
              <span className={"shrink-0 w-2 h-2 rounded-full mt-1.5 " + stageColor(s.status).dot} />
              <span className="min-w-0">
                <span className="font-medium text-text">{s.name}</span>
                <span className="text-muted"> · {STATUS_LABEL[s.status] || s.status}</span>
                {s.deps.length > 0 && (
                  <span className="text-muted/70"> · после: {s.deps.join(", ")}</span>
                )}
                {s.text && (
                  <span className="block text-muted line-clamp-2 whitespace-pre-wrap">{s.text}</span>
                )}
              </span>
            </button>
          </li>
        ))}
      </ul>
      {pending.map((s) => (
        <div key={s.id}
          className="flex items-center gap-2 rounded-md bg-amber-500/10 border border-amber-500/40 p-2">
          <span className="text-xs text-amber-400 flex-1 min-w-0 truncate">
            ⏸ «{s.name}» ждёт подтверждения
          </span>
          <button onClick={() => decide(s.name, "approve")} disabled={busy === s.name}
            className="px-2 py-0.5 rounded border border-emerald-500/40 text-emerald-400 text-xs hover:bg-emerald-500/10 disabled:opacity-40"
            title="Подтвердить этап — флоу продолжится (для узла «решение владельца» — возврат к провалившемуся этапу)">
            ✓ Решено
          </button>
          <button onClick={() => decide(s.name, "reject")} disabled={busy === s.name}
            className="px-2 py-0.5 rounded border border-rose-500/40 text-bad text-xs hover:bg-rose-500/10 disabled:opacity-40">
            ✖ отклонить
          </button>
        </div>
      ))}
      {msg && (
        <div className={"text-xs " + (msg.startsWith("✖") ? "text-bad" : "text-emerald-400")}>
          {msg}
        </div>
      )}
      <QualityCard taskId={taskId} />
    </div>
  );
}
