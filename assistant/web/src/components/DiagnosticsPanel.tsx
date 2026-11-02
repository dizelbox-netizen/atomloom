import { useEffect, useState } from "react";
import { getHealth, getLlmMetrics, getSystemStatus, setAgentEnabled, type Health, type LlmMetrics, type SystemStatus } from "../api";

type LoopStatus = {
  ok?: boolean;
  at?: string;
  age_s?: number;
  error?: string;
};

function fmtSec(v?: number | null): string {
  if (v == null) return "—";
  if (v < 60) return `${Math.round(v)} c`;
  if (v < 3600) return `${Math.round(v / 60)} мин`;
  return `${(v / 3600).toFixed(1)} ч`;
}

export default function DiagnosticsPanel({ onClose }: { onClose: () => void }) {
  const [health, setHealth] = useState<Health | null>(null);
  const [metrics, setMetrics] = useState<LlmMetrics | null>(null);
  const [system, setSystem] = useState<SystemStatus | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let closed = false;
    const load = async () => {
      try {
        const [h, m, s] = await Promise.all([getHealth(), getLlmMetrics(), getSystemStatus()]);
        if (closed) return;
        setHealth(h);
        setMetrics(m);
        setSystem(s);
        setError("");
      } catch (e) {
        if (!closed) setError(e instanceof Error ? e.message : String(e));
      }
    };
    load();
    const iv = setInterval(load, 10000);
    return () => {
      closed = true;
      clearInterval(iv);
    };
  }, []);

  const loops = (health?.loops ?? {}) as Record<string, LoopStatus>;

  // Вкл/выкл агента (T365): выключенный не берёт новые задачи; после клика
  // перечитываем статус, чтобы кнопка отразила новое состояние
  const toggleAgent = async (agent: string, enabled: boolean) => {
    try {
      await setAgentEnabled(agent, enabled);
      setSystem(await getSystemStatus());
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div className="modal-root w-full max-w-4xl max-h-[90vh] overflow-auto overflow-x-hidden rounded-2xl bg-surface border border-edge shadow-2xl">
        <div className="sticky top-0 bg-surface/95 backdrop-blur border-b border-edge p-4 flex items-center justify-between">
          <h2 className="text-lg font-semibold">🩺 Диагностика</h2>
          <button onClick={onClose} className="px-3 py-1 rounded-lg bg-panel-2 border border-edge text-sm hover:bg-panel-2/80">
            Закрыть
          </button>
        </div>

        {error && (
          <div className="m-4 rounded-lg bg-rose-500/15 border border-rose-400/30 p-3 text-sm text-rose-200">
            {error}
          </div>
        )}

        <div className="p-4 space-y-4">
          <section className="grid grid-cols-2 md:grid-cols-4 gap-2">
            {[
              ["Открыто", health?.open_tasks],
              ["В работе", health?.in_progress],
              ["Runner", health?.running],
              ["Агент", health?.agent_alive ? "жив" : "нет"],
            ].map(([label, value]) => (
              <div key={String(label)} className="rounded-xl border border-edge bg-panel-2/50 p-3">
                <div className="text-xs text-muted">{label}</div>
                <div className="text-lg font-semibold">{String(value ?? "—")}</div>
              </div>
            ))}
          </section>

          <section className="grid grid-cols-2 md:grid-cols-4 gap-2">
            {[
              ["Старейшая открытая", health?.queue_metrics?.oldest_open
                ? `${fmtSec(health.queue_metrics.oldest_open.age_s)} · ${health.queue_metrics.oldest_open.id}`
                : "—"],
              ["Старейшая в работе", health?.queue_metrics?.oldest_in_progress
                ? `${fmtSec(health.queue_metrics.oldest_in_progress.age_s)} · ${health.queue_metrics.oldest_in_progress.id}`
                : "—"],
              ["Среднее до claim", fmtSec(health?.queue_metrics?.avg_claim_latency_s)],
              ["Последний итог", health?.queue_metrics?.last_terminal
                ? `${health.queue_metrics.last_terminal.status} · ${health.queue_metrics.last_terminal.id}`
                : "—"],
            ].map(([label, value]) => (
              <div key={label} className="rounded-xl border border-edge bg-panel-2/50 p-3 min-w-0">
                <div className="text-xs text-muted">{label}</div>
                <div className="text-sm font-medium truncate" title={value}>{value}</div>
              </div>
            ))}
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Оркестратор</h3>
            <div className="grid grid-cols-2 md:grid-cols-4 gap-2 mb-2">
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[11px] text-muted">режим</div>
                <div>{system?.orchestrator.enabled ? "динамический" : "статический"}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[11px] text-muted">автоскейл</div>
                <div>{system?.orchestrator.autoscale ? "включён" : "выключен"}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[11px] text-muted">кэш</div>
                <div>{system?.cache.entries ?? 0}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[11px] text-muted">ML событий</div>
                <div>{system?.learning.events ?? 0}</div>
              </div>
            </div>
            <div className="space-y-2">
              {Object.entries(system?.orchestrator.agents ?? {}).map(([agent, info]) => (
                <div key={agent} className={`rounded-lg bg-surface/70 border border-edge p-2 ${info.enabled === false ? "opacity-70" : ""}`}>
                  <div className="flex items-center justify-between text-sm">
                    <span className="font-mono">{agent}</span>
                    <span className="flex items-center gap-2">
                      <span className="text-muted">активно {info.active} / слотов {info.alive_slots.length}/{info.desired_slots.length}</span>
                      <button
                        onClick={() => toggleAgent(agent, info.enabled === false)}
                        title={info.enabled !== false ? "выключить: агент не будет брать новые задачи" : "включить агента"}
                        className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs hover:bg-panel-2/80"
                      >
                        {info.enabled !== false ? "⏸ выкл" : "▶ вкл"}
                      </button>
                    </span>
                  </div>
                  {info.enabled === false && (
                    <div className="mt-1 text-[11px] text-amber-300/90">выключен — новые задачи не берёт (текущая дорешается)</div>
                  )}
                  <div className="mt-1 h-1.5 rounded-full bg-panel overflow-hidden">
                    <div className="h-full bg-accent" style={{ width: `${Math.min(100, info.load * 100)}%` }} />
                  </div>
                  <div className="mt-1 text-[11px] text-muted">{info.caps.join(", ")}</div>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Фоновые циклы</h3>
            <div className="space-y-2 text-sm">
              {Object.entries(loops).length === 0 && (
                <div className="text-muted">Циклы ещё не отчитывались.</div>
              )}
              {Object.entries(loops).map(([name, loop]) => (
                <div key={name} className="flex items-center justify-between gap-3 rounded-lg bg-surface/70 border border-edge p-2">
                  <div className="font-mono text-xs">{name}</div>
                  <div className={loop.ok ? "text-emerald-300" : "text-rose-300"}>
                    {loop.ok ? "ok" : "ошибка"} · {fmtSec(loop.age_s)}
                  </div>
                </div>
              ))}
              {Object.values(loops).some((l) => l.error) && (
                <pre className="mt-2 text-[11px] whitespace-pre-wrap text-rose-200/90 bg-rose-500/10 p-2 rounded-lg">
                  {Object.values(loops).map((l) => l.error).filter(Boolean).join("\n")}
                </pre>
              )}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">LLM</h3>
            <div className="text-xs text-muted mb-2">
              circuit breaker: открыт {Object.values(metrics?.circuit_breakers ?? {}).filter((b) => b.open).length}
            </div>
            <div className="space-y-2">
              {Object.entries(metrics?.by_provider ?? {}).length === 0 && (
                <div className="text-sm text-muted">Вызовов ещё не было.</div>
              )}
              {Object.entries(metrics?.by_provider ?? {}).map(([provider, stat]) => (
                <div key={provider} className="flex items-center justify-between text-sm rounded-lg bg-surface/70 border border-edge p-2">
                  <span className="font-mono text-xs">{provider}</span>
                  <span className="text-muted tabular-nums">
                    ok {stat.ok} · fail {stat.fail} · {stat.avg_ms} ms
                  </span>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Индекс поиска</h3>
            <div className="text-sm text-muted">
              {health?.search_index?.error
                ? `Ошибка: ${health.search_index.error}`
                : `${health?.search_index?.tasks ?? 0} задач в SQLite/WAL-индексе`}
            </div>
          </section>
        </div>
      </div>
    </div>
  );
}
