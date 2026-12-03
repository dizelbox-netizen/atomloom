import { useCallback, useEffect, useState } from "react";
import { acceptTestArtifact, listTestPlans, TestPlan } from "../api";
import { fmtMskHMS } from "../utils";

// Фабрика тестов (фича 28/30, T1518): список планов, сгенерированные тесты
// со статусами пройдено/провалено/не запускалось; приёмка в постоянный
// набор — только руками владельца, агент свой тест не принимает.
const RUN_BADGE: Record<string, string> = {
  passed: "border-ok bg-ok/10 text-ok",
  failed: "border-bad bg-bad/10 text-bad",
  timeout: "border-warn bg-warn/10 text-warn",
  error: "border-warn bg-warn/10 text-warn",
  not_run: "border-edge text-muted",
};

function runStatus(a: TestPlan["artifacts"][number]): string {
  return a.after_result || a.baseline_result || "not_run";
}

export default function TestFactoryPanel() {
  const [plans, setPlans] = useState<TestPlan[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async (closed: boolean) => {
    try {
      const out = await listTestPlans();
      if (!closed) setPlans((out.plans ?? []).slice(0, 20));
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

  const decide = async (p: TestPlan, artifactId: string, decision: "accepted" | "rejected") => {
    try {
      await acceptTestArtifact(p.task_id, p.plan_id, artifactId, decision);
      setMsg(null);
      await load(false);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
  };

  if (plans.length === 0 && !error) {
    return (
      <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-test-factory">
        <h3 className="text-sm font-semibold mb-2">Фабрика тестов</h3>
        <p className="text-xs text-muted">
          Планов тестов пока нет: агент строит их по диффу задачи — сценарии
          по затронутым контрактам, прогон в изолированном state, приёмка вами.
        </p>
      </section>
    );
  }

  return (
    <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-test-factory">
      <h3 className="text-sm font-semibold mb-2">
        Фабрика тестов — {plans.length} планов ·{" "}
        {plans.reduce((n, p) => n + p.artifacts.length, 0)} тестов
      </h3>
      <p className="text-xs text-muted mb-2">
        По диффу задачи фабрика находит затронутые контракты, генерирует
        тесты (concurrency/regression/smoke), запускает их в изолированном
        state. Принять тест в постоянный набор (tests/generated/) — ваше
        решение; дубли существующих тестов не создаются.
      </p>
      {error && <div className="text-[0.75rem] text-bad mb-2">{error}</div>}
      <div className="space-y-1.5">
        {plans.map((p) => {
          const isOpen = open === p.plan_id;
          const passed = p.artifacts.filter((a) => runStatus(a) === "passed").length;
          const failed = p.artifacts.filter((a) =>
            ["failed", "timeout", "error"].includes(runStatus(a)),
          ).length;
          const notRun = p.artifacts.filter((a) => runStatus(a) === "not_run").length;
          return (
            <div key={p.plan_id} className="rounded-lg bg-surface/70 border border-edge p-2 text-sm">
              <div className="flex items-center justify-between gap-2">
                <button
                  className="min-w-0 truncate text-xs font-medium hover:text-accent text-left"
                  onClick={() => setOpen(isOpen ? null : p.plan_id)}
                  title={isOpen ? "Свернуть" : "Развернуть план"}>
                  {p.task_id} · риск: {p.risk_class} · тестов: {p.artifacts.length}
                </button>
                <span className="text-[0.75rem] whitespace-nowrap">
                  <span className="text-ok">✔ {passed}</span>{" "}
                  <span className="text-bad">✘ {failed}</span>{" "}
                  <span className="text-muted">— {notRun}</span>
                </span>
              </div>
              {isOpen && (
                <div className="mt-1.5 space-y-1.5">
                  {p.requirements.length > 0 && (
                    <div className="text-[0.75rem] text-muted">
                      Требования: {p.requirements.join("; ")}
                    </div>
                  )}
                  <ul className="ml-4 list-disc space-y-0.5" aria-label="Сценарии плана">
                    {p.scenarios.map((s, i) => (
                      <li key={i} className="text-[0.75rem]">
                        <span className="font-mono">{s.kind}</span> — {s.title}
                        {s.duplicates.length > 0 && (
                          <span className="text-warn"> · дубль: {s.duplicates.slice(0, 3).join(", ")} — не генерируется</span>
                        )}
                        {!s.generatable && s.duplicates.length === 0 && (
                          <span className="text-muted"> · требует ручной доработки</span>
                        )}
                      </li>
                    ))}
                  </ul>
                  {p.artifacts.map((a) => {
                    const st = runStatus(a);
                    return (
                      <div key={a.artifact_id} className="rounded-md border border-edge p-1.5 text-[0.75rem]">
                        <div className="flex items-center gap-2">
                          <span className={"rounded-md px-1.5 py-0.5 border " + (RUN_BADGE[st] ?? "border-edge text-muted")}>
                            {st === "not_run" ? "не запускалось" : st}
                          </span>
                          <span className="font-mono">{a.kind}</span>
                          <span className="text-muted truncate">{a.scenario}</span>
                        </div>
                        <div className="text-muted mt-0.5">
                          Требование: {a.requirement_ref}
                          {a.accepted_path && <> · принят в {a.accepted_path}</>}
                        </div>
                        {a.review_status === "pending" && (
                          <div className="mt-1 flex gap-1">
                            <button
                              onClick={() => decide(p, a.artifact_id, "accepted")}
                              className="rounded-md border border-ok px-1.5 py-0.5 hover:bg-ok/10"
                              title="Добавить тест в постоянный набор tests/generated/">
                              Принять
                            </button>
                            <button
                              onClick={() => decide(p, a.artifact_id, "rejected")}
                              className="rounded-md border border-edge px-1.5 py-0.5 hover:text-bad"
                              title="Отклонить тест">
                              Отклонить
                            </button>
                          </div>
                        )}
                        {a.review_status !== "pending" && (
                          <div className="text-muted mt-0.5">
                            Решение: {a.review_status} ({a.reviewed_by})
                          </div>
                        )}
                      </div>
                    );
                  })}
                  <div className="text-[0.75rem] text-muted">
                    Создан: {fmtMskHMS(p.created_at)} · diff: {p.diff_ref} · файлов затронуто:{" "}
                    {p.affected_files.length}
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
