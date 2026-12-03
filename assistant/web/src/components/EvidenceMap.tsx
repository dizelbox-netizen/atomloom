import { useEffect, useState } from "react";
import { getTaskClaims, evidencePreview, type TaskEvidenceMap, type EvidenceMapClaim, type EvidencePreview } from "../api";

const statusMeta: Record<string, { icon: string; label: string; cls: string }> = {
  supported: { icon: "✅", label: "Подтверждено", cls: "text-emerald-300" },
  unverified: { icon: "⚠️", label: "Не проверено", cls: "text-amber-300" },
  contradicted: { icon: "❌", label: "Противоречие", cls: "text-red-400" },
  stale: { icon: "🕰", label: "Устарело", cls: "text-amber-300" },
};

const typeLabels: Record<string, string> = {
  test_result: "тест", code_diff: "дифф кода", log_excerpt: "фрагмент лога",
  metric: "метрика", source_document: "документ-источник",
  calculation: "расчёт", human_decision: "решение человека",
};

function EvidenceLink({ taskId, ev }: { taskId: string; ev: EvidenceMapClaim["evidence"][number] }) {
  const [preview, setPreview] = useState<EvidencePreview | null>(null);
  const [err, setErr] = useState("");
  const load = () => {
    if (preview || err) return;
    evidencePreview(ev.evidence_id)
      .then(setPreview)
      .catch((e) => setErr(e.message || "не удалось загрузить"));
  };
  return <li>
    <button onClick={load} className="text-accent-2 underline text-left">
      {typeLabels[ev.source_type || ""] || "источник"} · {ev.artifact_id}
    </button>
    {preview && <div className="mt-1 rounded border border-line p-1.5 text-[0.8rem]">
      <div className="text-muted">{preview.artifact?.name} · sha256 {preview.artifact?.sha256?.slice(0, 12)}…
        {preview.integrity === "changed" ? " · ЦЕЛОСТНОСТЬ НАРУШЕНА" : ""}</div>
      {preview.excerpt && <pre className="mt-1 whitespace-pre-wrap break-all">{preview.excerpt}</pre>}
      {preview.truncated && <div className="text-muted">…показано первые 2000 знаков, полное содержимое — в артефакте</div>}
    </div>}
    {err && <span className="text-amber-300"> {err}</span>}
  </li>;
}

export default function EvidenceMap({ taskId }: { taskId: string }) {
  const [map, setMap] = useState<TaskEvidenceMap | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  useEffect(() => {
    let closed = false;
    setState("loading");
    getTaskClaims(taskId)
      .then((r) => { if (!closed) { setMap(r); setState("ok"); } })
      .catch(() => { if (!closed) setState("error"); });
    return () => { closed = true; };
  }, [taskId]);
  if (state === "loading") return <p className="text-muted">Карта доказательств загружается…</p>;
  if (state === "error") return <p className="text-amber-300">Карта доказательств недоступна.</p>;
  const claims = map?.claims ?? [];
  const gaps = map?.gaps ?? [];
  if (!claims.length && !gaps.length) return null;
  return <div className="space-y-2">
    <h4 className="font-medium">Карта доказательств</h4>
    <ul className="space-y-1.5">
      {claims.map((c) => {
        const meta = statusMeta[c.effective_status || c.status || "unverified"] || statusMeta.unverified;
        const stale = c.effective_status === "stale" && c.status === "supported";
        return <li key={c.claim_id}>
          <div>
            <span title={meta.label} aria-label={meta.label}>{meta.icon}</span>{" "}
            <span className={stale ? "text-amber-300" : ""}>{c.text}</span>{" "}
            <span className="text-muted text-[0.75rem]">
              {stale ? `источник изменился после проверки (${meta.label.toLowerCase()})` : meta.label.toLowerCase()}
              {c.verification?.method === "llm" ? " · оценка LLM (не детерминированный тест)" : ""}
            </span>
          </div>
          {c.evidence?.length > 0 && <ul className="ml-4 space-y-0.5">
            {c.evidence.map((ev) => <EvidenceLink key={ev.evidence_id} taskId={taskId} ev={ev} />)}
          </ul>}
        </li>;
      })}
    </ul>
    {gaps.length > 0 && <div className="text-amber-300/90">
      <div>⚠ Пробелы в доказательствах ({gaps.length}):</div>
      <ul className="ml-4 list-disc">{gaps.map((g) => <li key={g.claim_id}>{g.text} — {g.reason}</li>)}</ul>
    </div>}
  </div>;
}
