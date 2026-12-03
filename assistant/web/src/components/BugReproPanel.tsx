import { useCallback, useEffect, useState } from "react";
import { BugCase, listBugCases } from "../api";
import { fmtMskHMS } from "../utils";

// Воспроизводитель ошибок (фича 27/30, T1517): кейсы багов, статусы
// воспроизведения и верификации фикса; прогоны — в изолированном
// git-worktree, чужая рабочая директория не затрагивается.
const RUN_BADGE: Record<string, string> = {
  reproduced: "border-ok bg-ok/10 text-ok",
  passed: "border-ok bg-ok/10 text-ok",
  inconclusive: "border-warn bg-warn/10 text-warn",
  failed: "border-bad bg-bad/10 text-bad",
  timeout: "border-warn bg-warn/10 text-warn",
  error: "border-warn bg-warn/10 text-warn",
};

function reproLabel(c: BugCase): { text: string; cls: string } {
  const repro = c.runs.filter((r) => r.phase === "repro");
  if (repro.some((r) => r.status === "reproduced"))
    return { text: "Воспроизведено", cls: "text-ok" };
  if (repro.some((r) => r.status === "inconclusive"))
    return { text: "Невозможно проверить", cls: "text-warn" };
  return { text: "Не воспроизведено", cls: "text-muted" };
}

export default function BugReproPanel() {
  const [cases, setCases] = useState<BugCase[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async (closed: boolean) => {
    try {
      const out = await listBugCases();
      if (!closed) setCases((out.cases ?? []).slice(0, 20));
      setError(null);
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

  if (cases.length === 0 && !error) {
    return (
      <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-bug-reproducer">
        <h3 className="text-sm font-semibold mb-2">Воспроизводитель ошибок</h3>
        <p className="text-xs text-muted">
          Кейсов пока нет: по инциденту агент создаёт BugCase с
          тестом-артефактом, воспроизводитель гоняет его в изолированном
          worktree — падение до фикса, проход после, регрессии.
        </p>
      </section>
    );
  }

  return (
    <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-bug-reproducer">
      <h3 className="text-sm font-semibold mb-2">
        Воспроизводитель ошибок — {cases.length} кейсов
      </h3>
      <p className="text-xs text-muted mb-2">
        Статус воспроизведения: падение теста на базовом коммите в
        изолированном worktree. «Исправление подтверждено» — только если
        падение до фикса было зафиксировано, а после фикса тест и
        регрессии прошли.
      </p>
      {error && <div className="text-[0.75rem] text-bad mb-2">{error}</div>}
      <div className="space-y-1.5">
        {cases.map((c) => {
          const isOpen = open === c.case_id;
          const label = reproLabel(c);
          const verified = c.verifications.some((v) => v.verified);
          const runs = c.runs.filter((r) => r.phase === "repro");
          return (
            <div key={c.case_id} className="rounded-lg bg-surface/70 border border-edge p-2 text-sm">
              <div className="flex items-center justify-between gap-2">
                <button
                  className="min-w-0 truncate text-xs font-medium hover:text-accent text-left"
                  onClick={() => setOpen(isOpen ? null : c.case_id)}
                  title={isOpen ? "Свернуть" : "Развернуть кейс"}>
                  {c.case_id} · {c.title}
                </button>
                <span className={"text-[0.75rem] whitespace-nowrap " + label.cls}>
                  {label.text}
                  {verified && <span className="text-ok"> · исправление подтверждено</span>}
                </span>
              </div>
              {isOpen && (
                <div className="mt-1.5 space-y-1.5">
                  <div className="text-[0.75rem]">
                    <div className="text-muted">Симптом: {c.observed_behavior}</div>
                    <div className="text-muted">Ожидание: {c.expected_behavior}</div>
                  </div>
                  <div className="text-[0.75rem] text-muted">
                    Задача: {c.task_id} · окружение: {c.repro_environment} · base: {c.base_ref.slice(0, 10)}
                    {c.regression_glob ? <> · регрессии: <span className="font-mono">{c.regression_glob}</span></> : null}
                  </div>
                  {runs.map((r) => (
                    <div key={r.run_id} className="rounded-md border border-edge p-1.5 text-[0.75rem]">
                      <div className="flex items-center gap-2">
                        <span className={"rounded-md px-1.5 py-0.5 border " + (RUN_BADGE[r.status] ?? "border-edge text-muted")}>
                          {r.status === "reproduced" ? "воспроизведено" : r.status === "inconclusive" ? "невозможно проверить" : r.status}
                        </span>
                        <span className="text-muted">попытка {r.attempt ?? 1} · {r.actor}</span>
                      </div>
                      {r.signature && (
                        <div className="font-mono text-muted mt-0.5 break-all">{r.signature.slice(0, 200)}</div>
                      )}
                    </div>
                  ))}
                  {c.verifications.map((v) => (
                    <div key={v.diff_ref} className="rounded-md border border-edge p-1.5 text-[0.75rem]">
                      <span className={v.verified ? "text-ok" : "text-warn"}>
                        {v.verified ? "исправление подтверждено" : "исправление не подтверждено"}
                      </span>
                      <span className="text-muted"> · до: {v.before_status} · после: {v.after_status}
                        {v.regression_status ? <> · регрессии: {v.regression_status}</> : null}
                        {v.flaky ? " · flaky" : ""}
                      </span>
                    </div>
                  ))}
                  <div className="text-[0.75rem] text-muted">Создан: {fmtMskHMS(c.created_at)} · актор: {c.actor}</div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
