import { useState } from "react";
import {
  confirmProjectDraft,
  previewProjectDraft,
  type ProjectDraft,
  type ProjectDraftNode,
} from "../api";

/** Проект из результата одним действием (промпт 30/30, T1516).
 *  Кнопка в карточке завершённой задачи открывает редактируемый
 *  предпросмотр: подтверждённые рекомендации становятся одобренными этапами,
 *  отклонённые исключаются, неподтверждённые включаются только явным
 *  решением владельца. Подтверждение создаёт родительскую задачу-проект
 *  с этапами; источник отчёта доступен из каждой новой задачи. */

type NodeDecision = ProjectDraftNode["decision"];

const statusLabels: Record<string, string> = {
  approved: "включена",
  proposed: "не подтверждена — включить?",
  excluded: "исключена",
};
const statusCls: Record<NodeDecision, string> = {
  approved: "text-emerald-300",
  proposed: "text-amber-300",
  excluded: "text-muted line-through",
};

export default function ProjectDraftPanel({ taskId, done }: {
  taskId: string;
  done?: boolean;
}) {
  const [draft, setDraft] = useState<ProjectDraft | null>(null);
  const [decisions, setDecisions] = useState<Record<string, NodeDecision>>({});
  const [title, setTitle] = useState("");
  const [goal, setGoal] = useState("");
  const [allowDup, setAllowDup] = useState(false);
  const [phase, setPhase] = useState<"idle" | "preview" | "confirming" | "creating" | "error">("idle");
  const [error, setError] = useState("");
  const [created, setCreated] = useState<{ parent?: string; stages?: number } | null>(null);

  if (!done && phase === "idle") return null;

  const openPreview = () => {
    setPhase("preview");
    setError("");
    setCreated(null);
    previewProjectDraft(taskId)
      .then((d) => {
        setDraft(d);
        setDecisions(Object.fromEntries(d.task_nodes.map((n) => [n.key, n.decision])));
        setTitle(d.title);
        setGoal(d.goal);
        setAllowDup(false);
      })
      .catch((e) => {
        setPhase("error");
        setError(String((e as Error)?.message || e).slice(0, 300));
      });
  };

  const decide = (key: string, d: NodeDecision) =>
    setDecisions((prev) => ({ ...prev, [key]: d }));

  const nodeDecision = (n: ProjectDraftNode): NodeDecision =>
    decisions[n.key] ?? n.decision;

  const included = () =>
    draft ? draft.task_nodes.filter((n) => nodeDecision(n) === "approved").length : 0;

  const confirm = () => {
    if (!draft) return;
    setPhase("confirming");
    setError("");
    confirmProjectDraft(taskId, {
      draft_id: draft.draft_id,
      idempotency_key: draft.idempotency_key,
      title,
      goal,
      confirm_duplicate: allowDup,
      nodes: draft.task_nodes.map((n) => ({ key: n.key, decision: nodeDecision(n) })),
    })
      .then((out) => {
        setCreated({ parent: out.parent?.id, stages: out.stages?.length ?? 0 });
        setPhase("creating");
      })
      .catch((e) => {
        setError(String((e as Error)?.message || e).slice(0, 300));
        setPhase("preview");
      });
  };

  const close = () => {
    setPhase("idle");
    setDraft(null);
    setError("");
    setCreated(null);
  };

  const openTask = (id: string) =>
    window.dispatchEvent(new CustomEvent("assistant:open-task", { detail: { id } }));

  if (phase === "idle")
    return (
      <div className="mt-2" data-testid="project-draft-panel">
        <button onClick={openPreview} className="text-[0.8rem] text-accent-2 underline">
          Создать проект из результата
        </button>
      </div>
    );

  if (phase === "error")
    return (
      <div className="mt-2 text-[0.8rem]" data-testid="project-draft-panel">
        <p className="text-amber-300">Не удалось предложить проект: {error}</p>
        <button onClick={close} className="text-muted underline mt-1">закрыть</button>
      </div>
    );

  if (phase === "creating" && created)
    return (
      <div className="mt-2 text-[0.8rem] space-y-1" data-testid="project-draft-panel" data-created={created.parent}>
        <p className="text-emerald-300" data-testid="project-created">
          Проект создан: {created.parent} · этапов {created.stages}
        </p>
        {created.parent && (
          <button onClick={() => openTask(created.parent!)} className="text-accent-2 underline">
            Открыть проект
          </button>
        )}
        <p className="text-muted">Источник отчёта ({taskId}) доступен из каждой задачи-этапа.</p>
      </div>
    );

  return (
    <div className="mt-2" data-testid="project-draft-panel">
      {!draft && <p className="text-muted text-[0.8rem]">Составляем черновик проекта…</p>}
      {draft && (
        <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/60 p-4">
          <div className="max-h-[85vh] w-full max-w-[720px] overflow-auto rounded-lg border border-edge bg-panel p-4 space-y-3">
            <div className="flex items-center justify-between">
              <h3 className="font-medium">Предпросмотр проекта</h3>
              <button onClick={close} className="text-muted underline text-[0.8rem]">закрыть</button>
            </div>
            <p className="text-[0.75rem] text-muted">
              Источник: отчёт задачи {draft.source_task}
              {draft.source_result_version ? `, версия результата ${draft.source_result_version}` : ""}
              . Подтверждённые рекомендации включены автоматически; неподтверждённые — только по вашему решению.
            </p>
            {(draft.duplicates?.length ?? 0) > 0 && (
              <div className="rounded border border-amber-300/40 bg-amber-300/5 p-2 text-[0.8rem] text-amber-300">
                Похожий проект уже существует: {draft.duplicates!.map((d) => d.task_id).join(", ")}.
                Рекомендуем добавить этапы в него.
                <label className="mt-1 flex items-center gap-1.5">
                  <input type="checkbox" checked={allowDup} onChange={(e) => setAllowDup(e.target.checked)} />
                  всё равно создать новый проект
                </label>
              </div>
            )}
            <label className="block text-[0.8rem]">
              <span className="text-muted">Название проекта</span>
              <input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="mt-0.5 w-full rounded border border-edge bg-panel-2 px-2 py-1"
              />
            </label>
            <label className="block text-[0.8rem]">
              <span className="text-muted">Цель</span>
              <textarea
                value={goal}
                onChange={(e) => setGoal(e.target.value)}
                rows={2}
                className="mt-0.5 w-full rounded border border-edge bg-panel-2 px-2 py-1"
              />
            </label>
            {(draft.criteria?.length ?? 0) > 0 && (
              <div className="text-[0.8rem]">
                <span className="text-muted">Критерии приёмки (из задачи-источника):</span>
                <ul className="ml-4 mt-0.5 list-disc">
                  {draft.criteria.map((c, i) => <li key={i}>{c}</li>)}
                </ul>
              </div>
            )}
            <div className="space-y-1.5">
              <span className="text-muted text-[0.8rem]">Этапы-кандидаты ({included()}):</span>
              {draft.task_nodes.map((n) => {
                const d = nodeDecision(n);
                const refuted = n.verification_status === "refuted";
                const unverified = n.verification_status === "unverified"
                  || n.verification_status === "evidence_failed";
                return (
                  <div key={n.key} className="rounded border border-edge bg-panel-2 p-2 text-[0.8rem]">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <div className={statusCls[d]}>{n.title}</div>
                        {n.text && n.text !== n.title && <div className="text-muted mt-0.5">{n.text}</div>}
                        <div className="text-muted mt-0.5 text-[0.7rem]">
                          {statusLabels[d]}
                          {n.provenance?.finding_id ? ` · находка ${n.provenance.finding_id}` : ""}
                          {n.provenance?.source_task ? ` · отчёт ${n.provenance.source_task}` : ""}
                        </div>
                      </div>
                      <div className="flex shrink-0 gap-2">
                        {!refuted && d !== "approved" && (
                          <button onClick={() => decide(n.key, "approved")} className="text-emerald-300 underline">
                            включить
                          </button>
                        )}
                        {d === "approved" && (
                          <button onClick={() => decide(n.key, "excluded")} className="text-muted underline">
                            исключить
                          </button>
                        )}
                        {!refuted && d === "excluded" && (
                          <button onClick={() => decide(n.key, "proposed")} className="text-accent-2 underline">
                            вернуть как предложение
                          </button>
                        )}
                      </div>
                    </div>
                    {unverified && d === "approved" && (
                      <p className="mt-1 text-amber-300 text-[0.7rem]">
                        ⚠ Рекомендация не подтверждена независимой проверкой — включается по вашему решению.
                      </p>
                    )}
                    {refuted && (
                      <p className="mt-1 text-muted text-[0.7rem]">
                        Отклонена проверкой — в проект не включается.
                      </p>
                    )}
                  </div>
                );
              })}
            </div>
            {error && <p className="text-amber-300 text-[0.8rem]">{error}</p>}
            <div className="flex items-center gap-3">
              <button
                onClick={confirm}
                disabled={phase === "confirming" || included() === 0}
                className="rounded bg-accent-2/20 px-3 py-1.5 text-[0.85rem] text-accent-2 disabled:opacity-40"
              >
                {phase === "confirming" ? "Создаём…" : "Создать проект"}
              </button>
              <button onClick={close} className="text-muted text-[0.8rem] underline">отмена</button>
              {included() === 0 && (
                <span className="text-muted text-[0.75rem]">Включите хотя бы один этап.</span>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
