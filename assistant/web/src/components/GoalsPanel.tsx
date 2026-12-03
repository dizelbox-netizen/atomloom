import { useCallback, useEffect, useState } from "react";
import {
  Goal,
  GoalTimelineEntry,
  GoalView,
  createGoal,
  goalAction,
  goalEvaluate,
  goalNextIteration,
  goalTimeline,
  goalView,
  listGoals,
} from "../api";
import { fmtMskHMS } from "../utils";

// Автопилот целей (фича 01/30, T1501): владелец заводит цель с измеримым
// критерием, система ведёт ограниченные итерации через обычные задачи,
// показывает прогресс по внешне проверенным оценкам. Недоступное измерение —
// «не подтверждено», никаких фиктивных процентов.
const STATUS_BADGE: Record<string, string> = {
  draft: "border-edge text-muted",
  active: "border-accent bg-accent/10 text-accent",
  paused: "border-warn bg-warn/10 text-warn",
  achieved: "border-ok bg-ok/10 text-ok",
  not_achieved: "border-bad bg-bad/10 text-bad",
  cancelled: "border-edge text-muted",
};

function pct(g: Goal): string {
  if (g.progress == null) return "не подтверждено";
  return `${Math.round(g.progress * 100)}%`;
}

export default function GoalsPanel() {
  const [goals, setGoals] = useState<Goal[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [timeline, setTimeline] = useState<GoalTimelineEntry[]>([]);
  const [view, setView] = useState<GoalView | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [title, setTitle] = useState("");
  const [baseline, setBaseline] = useState("");
  const [target, setTarget] = useState("");
  const [unit, setUnit] = useState("");
  const [direction, setDirection] = useState("decrease");
  const [maxIterations, setMaxIterations] = useState(3);

  const load = useCallback(async (closed: boolean) => {
    try {
      const out = await listGoals();
      if (!closed) {
        setGoals(out.goals ?? []);
        setError(null);
      }
    } catch (e) {
      if (!closed) setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    let closed = false;
    load(closed);
    const iv = setInterval(() => load(closed), 15000);
    return () => {
      closed = true;
      clearInterval(iv);
    };
  }, [load]);

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      setMsg(ok);
      await load(false);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const toggle = async (id: string) => {
    if (open === id) {
      setOpen(null);
      return;
    }
    setOpen(id);
    setTimeline([]);
    setView(null);
    try {
      const out = await goalTimeline(id);
      setTimeline(out.timeline ?? []);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
    try {
      setView(await goalView(id));
    } catch {
      // вид прогона недоступен — карточка цели остаётся рабочей
    }
  };

  const submit = async () => {
    try {
      await createGoal({
        title,
        direction,
        baseline: Number(baseline),
        target: Number(target),
        unit,
        max_iterations: maxIterations,
      });
      setCreating(false);
      setTitle("");
      setBaseline("");
      setTarget("");
      setUnit("");
      setMsg("цель создана — запустите её");
      await load(false);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <section
      className="rounded-xl border border-edge bg-panel-2/30 p-3"
      data-testid="diag-goals"
    >
      <div className="flex items-center justify-between mb-2">
        <h3 className="text-sm font-semibold">
          Цели (автопилот) — {goals.filter((g) => g.status === "active").length} в работе
        </h3>
        <button
          className="text-xs px-2 py-1 rounded-lg border border-edge hover:border-accent"
          onClick={() => setCreating(!creating)}
        >
          {creating ? "Отмена" : "Новая цель"}
        </button>
      </div>
      <p className="text-xs text-muted mb-2">
        Долгоживущая цель над задачами: измеримый критерий, ограниченные
        итерации, оценка метрики по внешним доказательствам. При исчерпании
        лимита итераций — ожидает вашего решения.
      </p>
      {error && <div className="text-[0.75rem] text-bad mb-2">{error}</div>}
      {msg && <div className="text-[0.75rem] text-accent mb-2">{msg}</div>}

      {creating && (
        <div className="rounded-lg border border-edge p-2 mb-2 space-y-1.5 text-xs">
          <input
            className="w-full bg-surface border border-edge rounded-md px-2 py-1"
            placeholder="Цель: снизить p95 latency на 25% в stg"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
          />
          <div className="flex flex-wrap gap-1.5">
            <select
              className="bg-surface border border-edge rounded-md px-1 py-1"
              value={direction}
              onChange={(e) => setDirection(e.target.value)}
            >
              <option value="decrease">уменьшить до</option>
              <option value="increase">увеличить до</option>
            </select>
            <input
              className="w-24 bg-surface border border-edge rounded-md px-2 py-1"
              placeholder="baseline"
              value={baseline}
              onChange={(e) => setBaseline(e.target.value)}
            />
            <input
              className="w-24 bg-surface border border-edge rounded-md px-2 py-1"
              placeholder="target"
              value={target}
              onChange={(e) => setTarget(e.target.value)}
            />
            <input
              className="w-20 bg-surface border border-edge rounded-md px-2 py-1"
              placeholder="ед. (мс)"
              value={unit}
              onChange={(e) => setUnit(e.target.value)}
            />
            <label className="flex items-center gap-1 text-muted">
              итераций
              <input
                type="number"
                min={1}
                max={20}
                className="w-14 bg-surface border border-edge rounded-md px-1 py-1"
                value={maxIterations}
                onChange={(e) => setMaxIterations(Number(e.target.value) || 3)}
              />
            </label>
            <button
              className="px-2 py-1 rounded-lg border border-accent text-accent disabled:opacity-50"
              disabled={!title || !baseline || !target}
              onClick={submit}
            >
              Создать
            </button>
          </div>
        </div>
      )}

      {goals.length === 0 && !error && (
        <p className="text-xs text-muted">
          Целей пока нет. Заведите цель с измеримым критерием — система
          зафиксирует baseline и будет вести итерации до подтверждённого
          результата.
        </p>
      )}

      <div className="space-y-1.5">
        {goals.map((g) => {
          const isOpen = open === g.goal_id;
          return (
            <div
              key={g.goal_id}
              className="rounded-lg bg-surface/70 border border-edge p-2 text-sm"
            >
              <div className="flex items-center justify-between gap-2">
                <button
                  className="min-w-0 truncate text-xs font-medium hover:text-accent text-left"
                  onClick={() => toggle(g.goal_id)}
                  title={isOpen ? "Свернуть" : "Развернуть цель"}
                >
                  {g.title}
                </button>
                <span
                  className={`shrink-0 text-[0.65rem] px-1.5 py-0.5 rounded-full border ${STATUS_BADGE[g.status] ?? "border-edge text-muted"}`}
                >
                  {g.status}
                </span>
              </div>
              <div className="text-[0.7rem] text-muted mt-1">
                метрика: {g.baseline} → {g.target}{" "}
                {g.success_metric.unit || ""} · прогресс: {pct(g)} · итерация{" "}
                {g.run?.iteration ?? 0}/{g.max_iterations}
                {g.run?.stage === "needs_owner" && (
                  <span className="text-warn"> · ждёт вашего решения</span>
                )}
              </div>
              {isOpen && (
                <div className="mt-2 space-y-1.5">
                  <div className="text-[0.7rem]">
                    следующий шаг: {g.run?.next_action || "старт цели"}
                  </div>
                  {view && view.strategy && (view.strategy.mode_label || view.strategy.skills?.length) && (
                    <div className="text-[0.7rem] text-muted">
                      стратегия: {view.strategy.mode_label || view.strategy.mode}
                      {view.strategy.skills?.length
                        ? ` · навыки: ${view.strategy.skills.join(", ")}`
                        : ""}
                      {view.strategy.agents?.length
                        ? ` · агенты: ${view.strategy.agents.join(", ")}`
                        : ""}
                      {view.strategy.plan_version
                        ? ` · план v${view.strategy.plan_version}`
                        : ""}
                    </div>
                  )}
                  {view?.budget && (
                    <div className="text-[0.7rem] text-muted">
                      бюджет: итераций {view.budget.iterations_used}/
                      {view.budget.max_iterations}
                      {view.budget.max_tasks
                        ? ` · задач ${view.budget.iterations_used}/${view.budget.max_tasks}`
                        : ""}{" "}
                      · время {Math.round(view.budget.elapsed_s / 60)} мин
                      {view.budget.wallclock_limit_s
                        ? ` / ${Math.round(view.budget.wallclock_limit_s / 60)} мин`
                        : ""}
                    </div>
                  )}
                  {view?.decisions_needed?.length ? (
                    <div className="text-[0.7rem] text-warn">
                      от вас требуется: {view.decisions_needed[0]}
                    </div>
                  ) : null}
                  {view?.confirmed_results?.length ? (
                    <details className="text-[0.7rem]">
                      <summary className="cursor-pointer text-ok">
                        Подтверждённые результаты ({view.confirmed_results.length})
                      </summary>
                      <ul className="list-disc ml-4 mt-1">
                        {view.confirmed_results.map((c) => (
                          <li key={c.task_id}>
                            <code>{c.task_id}</code> — {c.summary}
                          </li>
                        ))}
                      </ul>
                    </details>
                  ) : null}
                  {view?.failed_attempts?.length ? (
                    <details className="text-[0.7rem]">
                      <summary className="cursor-pointer text-bad">
                        Неудачные гипотезы ({view.failed_attempts.length})
                      </summary>
                      <ul className="list-disc ml-4 mt-1">
                        {view.failed_attempts.map((f, i) => (
                          <li key={i}>
                            {String(f.observed)} {g.success_metric.unit} против
                            цели {String(f.target)}
                            {f.note ? ` — ${f.note}` : ""}
                          </li>
                        ))}
                      </ul>
                    </details>
                  ) : null}
                  {view?.replan_reasons?.length ? (
                    <details className="text-[0.7rem]">
                      <summary className="cursor-pointer text-muted">
                        Причины перепланирования ({view.replan_reasons.length})
                      </summary>
                      <ul className="list-disc ml-4 mt-1">
                        {view.replan_reasons.map((r, i) => (
                          <li key={i}>
                            {r.kind}: {r.reason} (план v{r.from_version} → v
                            {r.to_version})
                          </li>
                        ))}
                      </ul>
                    </details>
                  ) : null}
                  {g.last_evaluation && (
                    <div className="text-[0.7rem] text-muted">
                      последняя оценка: {String(g.last_evaluation.observed_value)}{" "}
                      {g.success_metric.unit} —{" "}
                      {g.last_evaluation.passed ? "критерий выполнен" : "не выполнен"}{" "}
                      ({fmtMskHMS(g.last_evaluation.checked_at)})
                    </div>
                  )}
                  {g.run?.evidence_refs?.length ? (
                    <details className="text-[0.7rem]">
                      <summary className="cursor-pointer text-accent">
                        Показать доказательства ({g.run.evidence_refs.length})
                      </summary>
                      <ul className="list-disc ml-4 mt-1">
                        {g.run.evidence_refs.map((ref) => (
                          <li key={ref} className="font-mono break-all">
                            {ref}
                          </li>
                        ))}
                      </ul>
                    </details>
                  ) : null}
                  {timeline.length > 0 && open === g.goal_id && (
                    <details className="text-[0.7rem]" open>
                      <summary className="cursor-pointer text-muted">
                        История ({timeline.length})
                      </summary>
                      <ul className="mt-1 space-y-0.5">
                        {timeline
                          .slice()
                          .reverse()
                          .map((t, i) => (
                            <li key={i}>
                              <span className="text-muted">
                                {fmtMskHMS(t.ts)}
                              </span>{" "}
                              {t.event}
                              {t.detail ? ` — ${t.detail}` : ""}
                            </li>
                          ))}
                      </ul>
                    </details>
                  )}
                  <div className="flex flex-wrap gap-1.5 pt-1">
                    {g.status === "draft" && (
                      <button
                        className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-accent text-accent"
                        onClick={() =>
                          run(() => goalAction(g.goal_id, "start"), "цель запущена")
                        }
                      >
                        Запустить
                      </button>
                    )}
                    {g.status === "active" && (
                      <button
                        className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-edge"
                        onClick={() =>
                          run(() => goalAction(g.goal_id, "pause"), "приостановлена")
                        }
                      >
                        Пауза
                      </button>
                    )}
                    {g.status === "paused" && (
                      <button
                        className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-ok text-ok"
                        onClick={() =>
                          run(() => goalAction(g.goal_id, "resume"), "продолжена")
                        }
                      >
                        Продолжить
                      </button>
                    )}
                    {g.run?.stage === "planned" && g.status === "active" && (
                      <button
                        className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-accent text-accent"
                        onClick={() =>
                          run(
                            () => goalNextIteration(g.goal_id),
                            "следующая итерация запущена",
                          )
                        }
                      >
                        Следующая итерация
                      </button>
                    )}
                    {g.run?.stage === "needs_owner" && (
                      <>
                        <button
                          className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-accent text-accent"
                          onClick={() =>
                            run(
                              () => goalNextIteration(g.goal_id),
                              "следующая итерация запущена",
                            )
                          }
                        >
                          Ещё попытка
                        </button>
                        <button
                          className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-bad text-bad"
                          onClick={() =>
                            run(
                              () => goalAction(g.goal_id, "cancel"),
                              "цель отменена",
                            )
                          }
                        >
                          Закрыть как не достигнутую
                        </button>
                      </>
                    )}
                    {["active", "paused"].includes(g.status) && (
                      <button
                        className="text-[0.7rem] px-2 py-0.5 rounded-lg border border-edge"
                        onClick={() =>
                          run(() => goalAction(g.goal_id, "cancel"), "цель отменена")
                        }
                      >
                        Отменить
                      </button>
                    )}
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
