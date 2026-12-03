import { useCallback, useEffect, useState } from "react";
import {
  ActionPlan,
  applyActionPlan,
  approveActionPlan,
  cancelActionPlan,
  listActionPlans,
} from "../api";
import { fmtMskHMS } from "../utils";

// Предпросмотр последствий (Dry Run, фича 21/30, T1499): владельцу виден
// план изменений — затрагиваемые объекты, diff «было → стало», риск, откат;
// approve/apply — только его руками, агент одобрить сам себя не может.
const STATUS_BADGE: Record<string, string> = {
  preview: "border-warn bg-warn/10 text-warn",
  approved: "border-ok bg-ok/10 text-ok",
  applied: "border-ok bg-ok/10 text-ok",
  partial: "border-warn bg-warn/10 text-warn",
  stale: "border-edge text-muted",
  cancelled: "border-edge text-muted",
  expired: "border-edge text-muted",
};

function DiffRow({ d }: { d: Record<string, unknown> }) {
  if (d.create) {
    return (
      <li className="text-[0.75rem]">
        <span className="text-muted">создать задачу:</span>{" "}
        {String(d.text || "")}
      </li>
    );
  }
  const fields = (d.fields ?? {}) as Record<string, unknown>;
  const was = (d.was ?? {}) as Record<string, unknown>;
  const will = (d.will ?? {}) as Record<string, unknown>;
  return (
    <li className="text-[0.75rem]">
      <span className="font-mono">{String(d.task_id ?? "")}</span>
      {" — "}
      {Object.keys(fields).map((k) => (
        <span key={k} className="mr-2">
          {k}: <span className="text-muted">{JSON.stringify(was[k] ?? null)}</span>
          {" → "}
          <span className="font-medium">{JSON.stringify(will[k] ?? null)}</span>
        </span>
      ))}
    </li>
  );
}

export default function ActionPlansPanel() {
  const [plans, setPlans] = useState<ActionPlan[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async (closed: boolean, setter: (p: ActionPlan[]) => void) => {
    try {
      const out = await listActionPlans();
      if (!closed) setter((out.plans ?? []).slice(0, 20));
      setError(null);
    } catch (e) {
      if (!closed) setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    let closed = false;
    load(closed, setPlans);
    const iv = setInterval(() => load(closed, setPlans), 10000);
    return () => {
      closed = true;
      clearInterval(iv);
    };
  }, [load]);

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      setMsg(ok);
      const out = await listActionPlans();
      setPlans((out.plans ?? []).slice(0, 20));
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
  };

  if (plans.length === 0 && !error) {
    return (
      <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-actions">
        <h3 className="text-sm font-semibold mb-2">Предпросмотр изменений (Dry Run)</h3>
        <p className="text-xs text-muted">
          Планов изменений пока нет: агент строит их перед ответственными
          действиями (массовое изменение задач), после вашего одобрения исполняет.
        </p>
      </section>
    );
  }

  return (
    <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-actions">
      <h3 className="text-sm font-semibold mb-2">
        Предпросмотр изменений (Dry Run) — {plans.filter((p) => p.status === "preview").length} ждут решения
      </h3>
      <p className="text-xs text-muted mb-2">
        Перед ответственным действием агент показывает план: объекты, diff
        «было → стало», риск и откат. Одобрение привязано к содержимому плана;
        если объект изменился после предпросмотра — исполнение отклоняется.
      </p>
      {error && <div className="text-[0.75rem] text-bad mb-2">{error}</div>}
      <div className="space-y-1.5">
        {plans.map((p) => {
          const isOpen = open === p.plan_id;
          return (
            <div key={p.plan_id} className="rounded-lg bg-surface/70 border border-edge p-2 text-sm">
              <div className="flex items-center justify-between gap-2">
                <button
                  className="min-w-0 truncate text-xs font-medium hover:text-accent text-left"
                  onClick={() => setOpen(isOpen ? null : p.plan_id)}
                  title={isOpen ? "Свернуть" : "Развернуть предпросмотр"}>
                  {p.title || p.tool_id} · {p.tool_id} · целей: {p.targets_count}
                </button>
                <span className={"rounded-md px-1.5 py-0.5 text-[0.75rem] border " + (STATUS_BADGE[p.status] ?? "border-edge text-muted")}>
                  {p.status}
                </span>
              </div>
              {isOpen && (
                <div className="mt-1.5 space-y-1.5">
                  {!p.supported && (
                    <div className="text-[0.75rem] text-warn">
                      Этот инструмент не поддерживает безопасный dry-run — исполнение через план невозможно.
                    </div>
                  )}
                  {!p.hash_ok && (
                    <div className="text-[0.75rem] text-bad">
                      Журнал плана повреждён (hash не совпадает) — план неисполним.
                    </div>
                  )}
                  {p.warnings.map((w, i) => (
                    <div key={i} className="text-[0.75rem] text-warn">⚠ {w}</div>
                  ))}
                  <div className="text-[0.75rem] text-muted">
                    Риск: {p.risk} · откат: {p.rollback || "нет"} · создан:{" "}
                    {fmtMskHMS(p.created_at ?? undefined)} · действует до: {fmtMskHMS(p.expires_at ?? undefined)}
                  </div>
                  {p.diff.length > 0 && (
                    <ul className="ml-4 list-disc space-y-0.5" aria-label="Изменения по объектам">
                      {p.diff.map((d, i) => <DiffRow key={i} d={d} />)}
                    </ul>
                  )}
                  {p.result && (
                    <div className="text-[0.75rem]">
                      <span className={p.result.failed_count > 0 ? "text-warn" : "text-ok"}>
                        Применено: {p.result.applied_count} · не применено: {p.result.failed_count}
                      </span>
                      {p.result.conflicts.map((c, i) => (
                        <div key={i} className="text-warn">
                          {c.task_id}: {c.reason}
                        </div>
                      ))}
                      {p.result.failed.map((f, i) => (
                        <div key={i} className="text-bad">
                          {f.task_id ?? "—"}: {f.reason}
                        </div>
                      ))}
                    </div>
                  )}
                  <div className="flex items-center gap-2 text-[0.75rem]">
                    <span className="font-mono text-muted">{p.plan_id}</span>
                    <span className="ml-auto flex gap-1">
                      {p.status === "preview" && p.supported && (
                        <>
                          <button
                            onClick={() => run(() => approveActionPlan(p.plan_id), "")}
                            className="rounded-md border border-ok px-1.5 py-0.5 hover:bg-ok/10"
                            title="Одобрить план (привязано к его содержимому)">
                            Одобрить
                          </button>
                          <button
                            onClick={() => run(() => cancelActionPlan(p.plan_id), "")}
                            className="rounded-md border border-edge px-1.5 py-0.5 hover:text-bad"
                            title="Отменить план без исполнения">
                            Отменить
                          </button>
                        </>
                      )}
                      {p.status === "approved" && p.supported && (
                        <button
                          onClick={() => run(() => applyActionPlan(p.plan_id, p.plan_id + "-" + Math.floor(Date.parse(p.created_at ?? "") / 1000)), "")}
                          className="rounded-md border border-accent px-1.5 py-0.5 hover:bg-accent/10"
                          title="Исполнить утверждённый план (идемпотентно)">
                          Применить
                        </button>
                      )}
                    </span>
                  </div>
                </div>
              )}
            </div>
          );
        })}
        {msg && <div className="text-[0.75rem] text-bad">{msg}</div>}
      </div>
    </section>
  );
}
