import { useEffect, useState } from "react";
import { graphNeighbors, graphImpact, type GraphNeighbors, type GraphImpact, type GraphEdgeView } from "../api";

const relationLabels: Record<string, string> = {
  attachment: "вложение", relates: "связана с", duplicate_of: "дубль",
  schedule_of: "повтор по расписанию", runs_skill: "запускает навык",
  mentions_service: "упоминает сервис", decides: "решение по задаче",
  sourced_from: "источник — задача", about_service: "про сервис",
  touches_code: "касается кода", depends_on: "зависит от",
  supersedes: "заменяет", refs: "ссылается на", linked: "связано",
};

const kindLabels: Record<string, string> = {
  task: "задача", skill: "навык", knowledge: "знание", decision: "решение",
  service: "сервис", code_ref: "код", doc: "документ",
};

const statusStyle: Record<string, string> = {
  confirmed: "text-emerald-300",
  proposed: "text-amber-300",
  inferred: "text-amber-300/80",
  rejected: "text-muted line-through",
};

function EntityLink({ kind, id, label, onSelect }: {
  kind: string; id: string; label?: string; onSelect?: (id: string) => void;
}) {
  const text = label || id;
  if (kind === "task" && onSelect) {
    return <button onClick={() => onSelect(id)} className="text-accent-2 underline text-left">{text}</button>;
  }
  return <span>{text}</span>;
}

export default function GraphLinks({ taskId, onSelect }: {
  taskId: string; onSelect?: (id: string) => void;
}) {
  const [nb, setNb] = useState<GraphNeighbors | null>(null);
  const [impact, setImpact] = useState<GraphImpact | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  const [impactState, setImpactState] = useState<"idle" | "loading" | "ok" | "error">("idle");

  useEffect(() => {
    let closed = false;
    setState("loading");
    setImpact(null);
    setImpactState("idle");
    graphNeighbors("task", taskId)
      .then((r) => { if (!closed) { setNb(r); setState("ok"); } })
      .catch(() => { if (!closed) setState("error"); });
    return () => { closed = true; };
  }, [taskId]);

  const loadImpact = () => {
    setImpactState("loading");
    graphImpact("task", taskId, 3, 200)
      .then((r) => { setImpact(r); setImpactState("ok"); })
      .catch(() => setImpactState("error"));
  };

  if (state === "loading") return <p className="text-muted">Связи задачи загружаются…</p>;
  if (state === "error") return <p className="text-amber-300">Карта связей недоступна.</p>;
  const edges = nb?.edges ?? [];
  const missing = !nb?.exists;
  if (!edges.length && !missing) return null;

  return <div className="space-y-2">
    <h4 className="font-medium">Связано с этой задачей</h4>
    {missing && <p className="text-amber-300">Задачи нет в графе — возможно, она удалена.</p>}
    {edges.length > 0 && <ul className="space-y-1 text-[0.85rem]">
      {edges.map((e) => {
        const other = e.direction === "out" ? e.to : e.from_;
        const otherLabel = e.direction === "out" ? e.to_label : e.from_label;
        const otherMissing = e.direction === "out" ? e.target_missing : e.source_missing;
        return <li key={e.edge_id} className="flex flex-wrap items-center gap-1.5">
          <span className="text-muted">{e.direction === "out" ? "→" : "←"}</span>
          <span>{relationLabels[e.relation] || e.relation}</span>
          <span className="text-muted">· {kindLabels[other.kind] || other.kind}</span>
          <EntityLink kind={other.kind} id={other.id} label={otherLabel} onSelect={onSelect} />
          {otherMissing && <span className="text-amber-300">удалена</span>}
          <span className={statusStyle[e.status] || ""}>
            {e.status === "proposed" ? "· предложено, не подтверждено"
              : e.status === "inferred" ? "· по косвенным данным"
              : e.status === "rejected" ? "· отклонено" : ""}
          </span>
        </li>;
      })}
    </ul>}
    {impactState === "idle" && <button onClick={loadImpact} className="text-accent-2 underline text-left text-[0.85rem]">
      Показать влияние (что затронет изменение задачи)
    </button>}
    {impactState === "loading" && <p className="text-muted">Считаю радиус влияния…</p>}
    {impactState === "error" && <p className="text-amber-300">Не удалось посчитать влияние.</p>}
    {impactState === "ok" && impact && <div className="rounded border border-line p-2 text-[0.85rem]">
      <div className="text-muted">
        Затронутых сущностей: <b>{impact.counts?.nodes ?? impact.affected.length}</b>
        {impact.truncated && <> (показаны первые {impact.counts?.max_nodes})</>}
        {impact.exists === false && <> · исходная задача удалена</>}
      </div>
      {impact.affected.length === 0
        ? <p className="text-muted mt-1">Связей нет — изменение задачи ни на что больше не влияет.</p>
        : <ul className="mt-1 space-y-0.5">
            {impact.affected.map((a) => (
              <li key={a.edge_id || `${a.kind}:${a.id}`}>
                <span className="text-muted">{"·".repeat(Math.min(a.depth, 6))} </span>
                <span className="text-muted">{kindLabels[a.kind] || a.kind}</span>{" "}
                <EntityLink kind={a.kind} id={a.id} label={a.label} onSelect={onSelect} />
                {!a.exists && <span className="text-amber-300"> (удалена)</span>}
                <span className="text-muted"> — через «{relationLabels[a.relation] || a.relation}»{a.via ? ` от ${a.via}` : ""}</span>
              </li>
            ))}
          </ul>}
    </div>}
  </div>;
}
