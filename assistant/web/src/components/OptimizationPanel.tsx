/** Ревизор ненужной работы (промпт 29/30, T1515): предложения оптимизации
 *  — дубли, устаревшие задачи, избыточные скиллы, мёртвые скрипты. Анализ
 *  read-only, решение всегда за владельцем; автоисполнения нет. */
import { useCallback, useEffect, useState } from "react";
import {
  analyzeOptimization,
  decideOptimizationFinding,
  getOptimizationDecisions,
  getOptimizationFindings,
  previewOptimizationFinding,
  OptimizationAnalyzeSummary,
  OptimizationPreview,
  WasteFinding,
} from "../api";
import { fmtMskShort } from "../utils";

const KIND_LABEL: Record<string, string> = {
  "duplicate-task": "Дубли задач",
  "stale-task": "Устаревшая задача",
  "redundant-skill": "Избыточные скиллы",
  "repeated-failing-check": "Повторные неудачные попытки",
  "unused-script": "Неиспользуемый скрипт",
  "excess-tool-calls": "Избыточные вызовы инструментов",
  "oversized-context": "Перегруженный контекст",
};

const RISK_LABEL: Record<string, string> = {
  high: "риск: высокий",
  medium: "риск: средний",
  low: "риск: низкий",
};

const RISK_DOT: Record<string, string> = {
  high: "text-danger",
  medium: "text-warn",
  low: "text-ok",
};

const ACTION_LABEL: Record<string, string> = {
  keep: "сохранить",
  merge: "объединить",
  archive: "архивировать",
  disable: "выключить",
  review: "разобрать вручную",
};

type DecisionRow = {
  decision: string; actor: string; at: string;
  reason: string; approved_action: string;
};

function shortRef(ref: string): string {
  const parts = ref.split("/");
  return parts[parts.length - 1] || ref;
}

export default function OptimizationPanel({
  onClose,
  onOpenTask,
}: {
  onClose: () => void;
  onOpenTask?: (id: string) => void;
}) {
  const [findings, setFindings] = useState<WasteFinding[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [summary, setSummary] = useState<OptimizationAnalyzeSummary | null>(null);
  const [previews, setPreviews] = useState<Record<string, OptimizationPreview | null>>({});
  const [history, setHistory] = useState<Record<string, DecisionRow[]>>({});
  const [showDismissed, setShowDismissed] = useState(false);
  const [expanded, setExpanded] = useState("");

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      setFindings(await getOptimizationFindings());
    } catch (e) {
      setError("Не удалось загрузить предложения: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const analyze = async () => {
    setBusy("analyze");
    setNotice("");
    setError("");
    try {
      const s = await analyzeOptimization();
      setSummary(s);
      setNotice("Анализ: новых " + s.created + ", обновлено " + s.updated +
        (s.suppressed ? ", скрыто отклонённых " + s.suppressed : ""));
      void reload();
    } catch (e) {
      setError("Анализ не удался: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const decide = async (f: WasteFinding, decision: string) => {
    setBusy(f.id + ":" + decision);
    setNotice("");
    setError("");
    try {
      await decideOptimizationFinding(f.id, decision);
      setNotice("Решение записано");
      void reload();
    } catch (e) {
      setError("Решение не записано: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const toggleExpand = async (id: string) => {
    if (expanded === id) {
      setExpanded("");
      return;
    }
    setExpanded(id);
    if (previews[id] === undefined) {
      try {
        const [pv, hist] = await Promise.all([
          previewOptimizationFinding(id),
          getOptimizationDecisions(id),
        ]);
        setPreviews((prev) => ({ ...prev, [id]: pv }));
        setHistory((prev) => ({ ...prev, [id]: hist }));
      } catch {
        setPreviews((prev) => ({ ...prev, [id]: null }));
      }
    }
  };

  const visible = findings.filter((f) => showDismissed || f.status === "proposed");

  return render({
    onClose, onOpenTask, visible, findings, loading, error, notice, busy,
    summary, previews, history, expanded, showDismissed,
    setShowDismissed, analyze, decide, toggleExpand, reload,
  });
}


type RenderProps = {
  onClose: () => void;
  onOpenTask?: (id: string) => void;
  visible: WasteFinding[];
  findings: WasteFinding[];
  loading: boolean;
  error: string;
  notice: string;
  busy: string;
  summary: OptimizationAnalyzeSummary | null;
  previews: Record<string, OptimizationPreview | null>;
  history: Record<string, DecisionRow[]>;
  expanded: string;
  showDismissed: boolean;
  setShowDismissed: (v: boolean) => void;
  analyze: () => Promise<void>;
  decide: (f: WasteFinding, decision: string) => Promise<void>;
  toggleExpand: (id: string) => Promise<void>;
  reload: () => Promise<void>;
};

function render(p: RenderProps) {
  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Предложения оптимизации работы</h2>
          <p className="text-xs text-muted">
            Дубли, устаревшие задачи, избыточные скиллы и мёртвые скрипты.
            Ничего не удаляется автоматически — решение за вами.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void p.analyze()} disabled={p.busy === "analyze"}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            {p.busy === "analyze" ? "Анализирую…" : "Анализировать"}
          </button>
          <button onClick={() => void p.reload()}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
          <button onClick={p.onClose}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {p.loading && <p className="text-muted">Загрузка…</p>}
        {p.error && (
          <p role="alert" className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{p.error}</p>
        )}
        {p.notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{p.notice}</p>}
        {!p.loading && !p.error && p.findings.length === 0 && (
          <p className="text-muted">
            Предложений пока нет. Запустите «Анализировать» — ревизор соберёт
            реестр задач, скиллов и скриптов и предложит кандидатов.
          </p>
        )}
        <label className="mb-3 mt-3 flex items-center gap-2 text-xs text-muted">
          <input type="checkbox" checked={p.showDismissed}
            onChange={(e) => p.setShowDismissed(e.target.checked)} />
          Показывать отклонённые и сохранённые
        </label>
        <ul className="flex flex-col gap-3">
          {p.visible.map((f) => (
            <FindingCard key={f.id} f={f} p={p} />
          ))}
        </ul>
        {p.summary && (
          <p className="mt-4 text-xs text-muted">
            Последний анализ: {fmtMskShort(p.summary.at)}; по типам:{" "}
            {Object.entries(p.summary.by_kind).map(([k, v]) => k + "=" + v).join(", ") || "—"}.
          </p>
        )}
      </div>
    </div>
  );
}

function FindingCard({ f, p }: { f: WasteFinding; p: RenderProps }) {
  const pv = p.previews[f.id];
  const hist = p.history[f.id] || [];
  return (
    <li aria-label={KIND_LABEL[f.kind] || f.kind}
      className="rounded-xl border border-edge bg-panel p-4">
      <div className="flex items-baseline justify-between gap-2">
        <h3 className="font-semibold">
          {KIND_LABEL[f.kind] || f.kind}
          <span className={"ml-2 text-xs " + (RISK_DOT[f.risk] || "text-muted")}>
            ● {RISK_LABEL[f.risk] || f.risk}
          </span>
        </h3>
        <span className="text-xs text-muted">{ACTION_LABEL[f.proposed_action] || f.proposed_action}</span>
      </div>
      <p className="mt-1 text-xs text-muted">{f.reason}</p>
      <ul className="mt-2 list-disc pl-5 text-xs">
        {f.object_refs.map((r) => {
          const taskId = shortRef(r);
          const isTask = /^\d{4}-\d{2}-\d{2}-T\d+$/.test(taskId) || /^T\d+$/.test(taskId);
          return (
            <li key={r}>
              {r.endsWith(".md") && !r.includes("/") ? (
                <span>скилл «{r}»</span>
              ) : isTask && p.onOpenTask ? (
                <button onClick={() => p.onOpenTask!(taskId)}
                  className="underline hover:opacity-80">задача {taskId}</button>
              ) : (
                <code>{taskId}</code>
              )}
            </li>
          );
        })}
      </ul>
      <p className="mt-2 text-xs">
        <span className="text-muted">Выгода: </span>
        {f.expected_gain_basis || "—"}
      </p>
      {f.status !== "proposed" && (
        <p className="mt-1 text-xs text-muted">
          Статус: {f.status}
          {f.revisit_if ? ", вернётся после " + fmtMskShort(f.revisit_if) : ""}
        </p>
      )}
      {f.status === "proposed" && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "keep")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Сохранить
          </button>
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "merge_later")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Объединить позже
          </button>
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "dismiss")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Отклонить
          </button>
          <button onClick={() => void p.toggleExpand(f.id)}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            {p.expanded === f.id ? "Свернуть" : "Подробнее"}
          </button>
        </div>
      )}
      {p.expanded === f.id && (
        <div className="mt-3 rounded-lg bg-panel-2 p-3 text-xs">
          <h4 className="font-semibold">Доказательства</h4>
          <ul className="mt-1 list-disc pl-5 text-muted">
            {(pv ? pv.warnings : f.evidence).map((e, i) => <li key={i}>{e}</li>)}
          </ul>
          <h4 className="mt-2 font-semibold">Dry run — ничего не изменено</h4>
          {pv === undefined && <p className="text-muted">Загрузка…</p>}
          {pv && (
            <ul className="mt-1 list-disc pl-5 text-muted">
              {pv.affected.map((a, i) => (
                <li key={i}>
                  <code>{shortRef(a.ref)}</code> ({a.kind})
                  {pv.rollback[i] ? " — " + pv.rollback[i].step : ""}
                </li>
              ))}
            </ul>
          )}
          <h4 className="mt-2 font-semibold">История решений</h4>
          {hist.length === 0 ? (
            <p className="mt-1 text-muted">решений ещё нет</p>
          ) : (
            <ul className="mt-1 list-disc pl-5 text-muted">
              {hist.map((d, i) => (
                <li key={i}>
                  {d.decision} — {d.actor}, {fmtMskShort(d.at)}
                  {d.reason ? ": " + d.reason : ""}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </li>
  );
}
