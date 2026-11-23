import { useEffect, useState } from "react";
import Page from "./ui/Page";
import { getHealth, type Health, type OrchestratorAgent } from "../api";
import { Badge, Button } from "../ui/primitives";
import { fmtMskShort } from "../utils";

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
  onOpenDiagnostics,
}: {
  name: string;
  info: OrchestratorAgent;
  onOpenDiagnostics: () => void;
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
      <dl className="mt-3 grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs sm:grid-cols-4">
        <div>
          <dt className="text-muted">Слотов запущено</dt>
          <dd className="font-semibold tabular-nums">{alive}</dd>
        </div>
        <div>
          <dt className="text-muted">Занято задачами</dt>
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
      <p className="mt-3 text-[0.6875rem] leading-relaxed text-muted">
        «Включён» — агент берёт новые задачи из очереди (переключается
        владельцем в Диагностике). «Запущен» — живой цикл опроса очереди.
        «Занят» — сейчас решает задачу.
      </p>
      <div className="mt-2">
        <Button size="sm" variant="ghost" onClick={onOpenDiagnostics}>
          Управление включением → Диагностика
        </Button>
      </div>
    </div>
  );
}

export default function AgentsPanel({
  onClose,
  onOpenDiagnostics,
}: {
  onClose: () => void;
  onOpenDiagnostics: () => void;
}) {
  const [health, setHealth] = useState<Health | null>(null);
  useEffect(() => {
    let closed = false;
    const load = () =>
      getHealth()
        .then((h) => {
          if (!closed) setHealth(h);
        })
        .catch(() => {});
    load();
    const t = window.setInterval(load, 15_000);
    return () => {
      closed = true;
      clearInterval(t);
    };
  }, []);

  const agents = Object.entries(health?.orchestrator?.agents ?? {});
  const activeTotal = agents.reduce((s, [, a]) => s + (a.active ?? 0), 0);
  const aliveTotal = agents.reduce((s, [, a]) => s + (a.alive_slots?.length ?? 0), 0);
  const leases = Object.entries(health?.leases ?? {}).filter(
    ([, l]) => l.agent && !l.stale,
  );

  return (
    <Page
      icon="🤖"
      title="Агенты"
      subtitle={
        health
          ? `${activeTotal} решают · ${aliveTotal} слотов запущено · ${
              health.orchestrator?.autoscale ? "автомасштабирование включено" : "автомасштабирование выключено"
            }`
          : "Статус недоступен"
      }
      onClose={onClose}
      bodyClass="flex-1 min-h-0 overflow-y-auto"
    >
      <div className="mx-auto max-w-4xl space-y-4 p-4 sm:p-6">
        <div className="grid gap-3 sm:grid-cols-2">
          {agents.map(([name, info]) => (
            <AgentCard
              key={name}
              name={name}
              info={info}
              onOpenDiagnostics={onOpenDiagnostics}
            />
          ))}
          {agents.length === 0 && (
            <div className="text-sm text-muted">
              Не удалось загрузить статусы агентов (GET /api/health).
            </div>
          )}
        </div>

        <section aria-label="Текущие задачи агентов">
          <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-muted">
            Сейчас в работе · {leases.length}
          </h3>
          {leases.length ? (
            <ul className="space-y-1.5">
              {leases.map(([tid, lease]) => (
                <li
                  key={tid}
                  className="flex flex-wrap items-center gap-2 rounded-lg border border-amber-400/20 bg-amber-400/5 px-3 py-2 text-xs"
                >
                  <Badge tone="warn">{AGENT_LABELS[lease.agent ?? ""] ?? lease.agent}</Badge>
                  <span className="font-mono text-muted">{tid}</span>
                  <span className="text-muted">
                    взял {fmtMskShort(lease.started)}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <div className="text-sm text-muted">Никто не решает задачу.</div>
          )}
        </section>
      </div>
    </Page>
  );
}
