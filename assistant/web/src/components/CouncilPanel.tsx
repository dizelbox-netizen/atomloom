import { useCallback, useEffect, useState } from "react";
import { getCouncil, runCouncil, councilDecision, type CouncilRun } from "../api";

const decMeta: Record<string, string> = {
  decided: "Решение принято",
  partial: "Частичное решение (есть упавшие ветки)",
  inconclusive: "Не определено — нужен недостающий эксперимент или ваше решение",
  failed: "Совет не состоялся",
};

const expMeta: Record<string, string> = {
  ok: "готово", failed: "ошибка", timeout: "таймаут", skipped: "пропущен",
  pending: "ждёт", running: "исполняется",
};

function OpinionDetails({ run }: { run: CouncilRun }) {
  return (
    <div className="space-y-2">
      {run.opinions.map((o) => (
        <details key={o.candidate_id} className="rounded border border-line p-2">
          <summary className="cursor-pointer text-sm">
            {o.candidate_id} · {o.provider}/{o.model} · уверенность: {o.confidence_description || "—"}
          </summary>
          <div className="mt-1 whitespace-pre-wrap text-sm">{o.proposal}</div>
          {o.assumptions.length > 0 && (
            <div className="mt-1 text-[0.8rem] text-muted">Допущения: {o.assumptions.join("; ")}</div>
          )}
          {o.tests.length > 0 && (
            <div className="mt-1 text-[0.8rem] text-muted">Как проверить: {o.tests.join("; ")}</div>
          )}
          {o.failure_modes.length > 0 && (
            <div className="mt-1 text-[0.8rem] text-amber-300/90">Риски: {o.failure_modes.join("; ")}</div>
          )}
        </details>
      ))}
    </div>
  );
}

export default function CouncilPanel({ taskId }: { taskId: string }) {
  const [run, setRun] = useState<CouncilRun | null | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = useCallback(() => {
    getCouncil(taskId)
      .then((r) => { setRun(r); setErr(""); })
      .catch(() => setErr("не удалось загрузить совет"));
  }, [taskId]);

  useEffect(() => {
    setRun(undefined);
    load();
  }, [load]);

  useEffect(() => {
    if (run?.status !== "running") return undefined;
    const t = setInterval(load, 2000);
    return () => clearInterval(t);
  }, [run?.status, load]);

  const start = () => {
    setBusy(true);
    runCouncil(taskId, { idempotency_key: "ui-" + Date.now() })
      .then((r) => { setRun(r); setErr(""); })
      .catch((e) => setErr(e.message || "не удалось запустить совет"))
      .finally(() => setBusy(false));
  };

  const decide = (candidateId: string) => {
    setBusy(true);
    councilDecision(taskId, { selected: candidateId })
      .then((r) => setRun(r))
      .catch((e) => setErr(e.message || "не удалось сохранить решение"))
      .finally(() => setBusy(false));
  };

  if (run === undefined) return <p className="text-muted">Совет экспертов загружается…</p>;
  if (run === null) return null; // совет не запускался — не шумим на каждой задаче
  const cmp = run.comparison;
  const dec = run.decision;
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h4 className="font-medium">Совет экспертов</h4>
        {run.status === "running" ? (
          <span className="text-[0.75rem] text-muted">исполняется…</span>
        ) : (
          <button onClick={() => start()} disabled={busy} className="text-accent-2 text-[0.8rem] underline disabled:opacity-50">
            Перезапустить совет
          </button>
        )}
      </div>
      {err && <p className="text-amber-300">{err}</p>}
      {!run.experts_independent && (
        <p className="text-amber-300/90">
          ⚠ Независимость неполная: доступных различных исполнителей меньше
          запрошенного числа экспертов — сравнение справочное.
        </p>
      )}
      <table className="w-full text-[0.8rem]">
        <thead>
          <tr className="text-muted text-left">
            <th className="pr-2">Вариант</th><th className="pr-2">Исполнитель</th>
            <th className="pr-2">Статус</th><th>Решение</th>
          </tr>
        </thead>
        <tbody>
          {run.experts.map((e) => (
            <tr key={e.candidate_id} className="border-t border-line">
              <td className="pr-2 font-medium">{e.candidate_id}</td>
              <td className="pr-2 text-muted">{e.provider}/{e.model}</td>
              <td className="pr-2">{expMeta[e.status] || e.status}{e.error ? ": " + e.error : ""}</td>
              <td>
                {run.opinions.some((o) => o.candidate_id === e.candidate_id) && (
                  <button onClick={() => decide(e.candidate_id)} disabled={busy}
                    className="text-accent-2 underline disabled:opacity-50">
                    Выбрать
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <OpinionDetails run={run} />
      {cmp && (
        <div className="rounded border border-line p-2 text-sm space-y-1">
          <div>
            Reviewer ({cmp.reviewer?.provider}/{cmp.reviewer?.model}
            {!cmp.reviewer_independent ? ", НЕ независим от экспертов" : ""}):
            выбран {cmp.selected} — {cmp.selected_status === "verified" ? "проверено тестом" : "предпочтение reviewer (не проверка)"}
          </div>
          {cmp.summary && <div className="text-muted">{cmp.summary}</div>}
          {Object.keys(cmp.scores || {}).length > 0 && (
            <ul className="ml-4 list-disc">
              {Object.entries(cmp.scores || {}).map((critEntry) => (
                <li key={critEntry[0]}>
                  <span className="font-medium">{critEntry[0]}</span>:
                  {Object.entries(critEntry[1]).map((kv) => kv[0] + " — " + kv[1]).join("; ")}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {dec && (
        <div className="space-y-1 text-sm">
          <div>
            {decMeta[dec.status] || dec.status}
            {dec.selected && dec.selected !== "не определено" ? ": " + dec.selected : ""}
          </div>
          {dec.selected_by && (
            <div className="text-muted">
              Выбор: {dec.selected_by === "owner" ? "владелец" : "reviewer"}
              {dec.verified ? " · подтверждено проверками" : " · предпочтение, фактических проверок нет"}
            </div>
          )}
          {dec.comment && <div className="text-muted">Комментарий: {dec.comment}</div>}
          {dec.verified_by.length > 0 && (
            <div className="text-emerald-300/90">
              Проверки: {dec.verified_by.map((v) => (v.kind || "") + " " + (v.ref || "")).join("; ")}
            </div>
          )}
        </div>
      )}
      {dec?.unresolved?.length ? (
        <div className="text-amber-300/90">
          <div>⚠ Нерешённые разногласия ({dec.unresolved.length}):</div>
          <ul className="ml-4 list-disc">
            {dec.unresolved.map((u, i) => <li key={i}>{u}</li>)}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
