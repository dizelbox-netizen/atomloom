import { useEffect, useState } from "react";
import {
  continueResearchRun,
  getResearchRun,
  listResearchRuns,
  stopResearchRun,
  type ResearchHypothesis,
  type ResearchRun,
} from "../api";

const statusMeta: Record<string, { icon: string; cls: string }> = {
  supported: { icon: "✅", cls: "text-emerald-300" },
  rejected: { icon: "❌", cls: "text-red-400" },
  inconclusive: { icon: "❔", cls: "text-amber-300" },
  untested: { icon: "⏳", cls: "text-muted" },
};

const statusLabels: Record<string, string> = {
  supported: "подтверждена",
  rejected: "опровергнута",
  inconclusive: "неопределённая",
  untested: "не проверена",
};

const stopReasonLabels: Record<string, string> = {
  question_answered: "вопрос раскрыт",
  budget_exhausted: "бюджет экспериментов исчерпан",
  no_new_evidence: "нет новых данных (повтор одних выводов)",
  deadline: "достигнут дедлайн",
  human_decision: "требуется решение владельца",
};

/** Автоматический исследователь (промпт 22/30, T1504): лента
 * «Гипотезы → проверки → выводы», ссылки на источники у каждого вывода,
 * видимый бюджет и причина остановки. Источники-артефакты открываются
 * по клику (task detail уже умеет), технические детали по раскрытию. */
export default function ResearchPanel({ taskId }: { taskId: string }) {
  const [runs, setRuns] = useState<ResearchRun[] | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  const [busy, setBusy] = useState(false);
  const [actionErr, setActionErr] = useState("");

  const load = () => {
    setState("loading");
    setActionErr("");
    listResearchRuns(taskId)
      .then(async (r) => {
        const full = await Promise.all(
          r.runs.map((s) => getResearchRun(s.run_id)));
        setRuns(full);
        setState("ok");
      })
      .catch(() => setState("error"));
  };
  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [taskId]);

  const step = (runId: string) => {
    setBusy(true);
    setActionErr("");
    continueResearchRun(runId)
      .then((out) => {
        setRuns((rs) => (rs ?? []).map((r) => (r.run_id === runId ? out.run : r)));
        if (out.action) setActionErr("");
      })
      .catch((e) => setActionErr(e.message || "шаг не выполнен"))
      .finally(() => setBusy(false));
  };
  const stop = (runId: string) => {
    setBusy(true);
    setActionErr("");
    stopResearchRun(runId)
      .then((out) => {
        setRuns((rs) => (rs ?? []).map((r) => (r.run_id === runId ? out.run : r)));
      })
      .catch((e) => setActionErr(e.message || "не удалось остановить"))
      .finally(() => setBusy(false));
  };

  if (state === "loading") return <p className="text-muted">Загружаю исследования…</p>;
  if (state === "error") return <p className="text-amber-300">Секция «Исследования» недоступна.</p>;

  const active = (runs ?? []).filter((r) => r.status === "active");
  const closed = (runs ?? []).filter((r) => r.status !== "active");
  return <div className="space-y-2">
    <h4 className="font-medium">Исследования</h4>
    {actionErr && <p className="text-amber-300">{actionErr}</p>}
    {(runs ?? []).length === 0 && (
      <p className="text-muted">
        Исследований нет: агент создаёт их через API (POST /api/research/runs),
        когда поручению нужен доказательный разбор.
      </p>
    )}
    {[...active, ...closed].map((run) => <RunCard key={run.run_id} run={run}
      busy={busy} onStep={() => step(run.run_id)} onStop={() => stop(run.run_id)} />)}
  </div>;
}

function RunCard({ run, busy, onStep, onStop }: {
  run: ResearchRun; busy: boolean; onStep: () => void; onStop: () => void;
}) {
  const b = run.budget ?? { steps_used: 0, experiments_used: 0 };
  return <div className="rounded border border-white/10 p-2 space-y-1.5">
    <div className="flex flex-wrap items-center gap-2">
      <span className="font-mono text-[0.75rem] text-muted">{run.run_id}</span>
      <span className={run.status === "active" ? "text-sky-300" : "text-muted"}>
        {run.status === "active" ? "идёт" : run.status === "completed"
          ? "завершено" : "остановлено"}
        {run.status !== "active" && run.stop_reason
          ? `: ${stopReasonLabels[run.stop_reason] || run.stop_reason}` : ""}
      </span>
      <span className="text-[0.75rem] text-muted">
        бюджет: {b.experiments_used}/{run.experiment_budget} экспериментов
      </span>
      {run.status === "active" && <>
        <button onClick={onStep} disabled={busy}
          className="text-[0.8rem] text-accent-2 underline disabled:opacity-50">
          {busy ? "…" : "Шаг цикла"}
        </button>
        <button onClick={onStop} disabled={busy}
          className="text-[0.8rem] text-muted underline disabled:opacity-50">
          Остановить
        </button>
      </>}
    </div>
    <p className="text-sm">{run.question}</p>
    {run.hypotheses.length === 0 && (
      <p className="text-muted text-[0.8rem]">
        Гипотез пока нет — сделайте шаг цикла (LLM предложит) или добавьте
        через API.
      </p>
    )}
    <ul className="space-y-1">
      {run.hypotheses.map((h) => <HypothesisRow key={h.hypothesis_id} h={h}
        run={run} />)}
    </ul>
    {run.status !== "active" && run.report && (
      <details className="text-[0.8rem]">
        <summary className="text-muted cursor-pointer">Отчёт исследования</summary>
        {run.report.supported?.length ? <p className="text-emerald-300">
          Подтверждено: {run.report.supported.join("; ")}</p> : null}
        {run.report.rejected?.length ? <p className="text-red-400">
          Опровергнуто: {run.report.rejected.join("; ")}</p> : null}
        {run.report.uncertain?.length ? <p className="text-amber-300">
          Не определено: {run.report.uncertain.join("; ")}</p> : null}
        {run.report.gaps?.length ? <p className="text-muted">
          Пробелы: {run.report.gaps.map((g) => g.claim).join("; ")}</p> : null}
        {run.report.next_experiment?.length ? <p>
          Рекомендуемая проверка: {run.report.next_experiment.join("; ")}</p> : null}
        {run.report.disclaimer && <p className="text-muted">{run.report.disclaimer}</p>}
      </details>
    )}
  </div>;
}

function HypothesisRow({ h, run }: { h: ResearchHypothesis; run: ResearchRun }) {
  const meta = statusMeta[h.status] || statusMeta.untested;
  const obs = (run.observations ?? []).filter(
    (o) => o.hypothesis_id === h.hypothesis_id);
  return <li className={meta.cls}>
    <div>
      <span title={h.status} aria-label={h.status}>{meta.icon}</span>{" "}
      <span>{h.claim}</span>
    </div>
    <div className="text-muted text-[0.75rem]">
      {statusLabels[h.status] || h.status}
      {h.prediction ? ` · ожидание: ${h.prediction}` : ""}
      {h.evidence_needed ? ` · нужно: ${h.evidence_needed}` : ""}
      {h.problems?.length ? ` · проблемы: ${h.problems.join("; ")}` : ""}
    </div>
    {obs.length > 0 && <ul className="ml-4 text-[0.75rem] list-disc">
      {obs.map((o) => <li key={o.observation_id} className="text-muted">
        <a href="#" onClick={(e) => e.preventDefault()}
          title={`артефакт ${o.artifact_id}`}
          className="underline">{o.source_type}</a>
        {" · "}{o.relation}{o.judge ? ` · суждение: ${o.judge}` : " · без суждения"}
        {o.text ? ` · ${o.text.slice(0, 120)}` : ""}
      </li>)}
    </ul>}
  </li>;
}
