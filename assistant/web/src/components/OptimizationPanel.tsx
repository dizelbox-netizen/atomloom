import { SectionHeader } from "./ui/Page";
/** Ревизор ненужной работы (промпт 29/30, T1515): предложения оптимизации
 *  — дубли, устаревшие задачи, избыточные скиллы, мёртвые скрипты. Анализ
 *  read-only, решение всегда за владельцем; автоисполнения нет. */
import { useCallback, useEffect, useRef, useState } from "react";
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
  "repeated-failing-check": "Повторные запуски",
  "unused-script": "Скрипт без подтверждённых ссылок",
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

  const latest = useRef(0);
  const reload = useCallback(async (silent = false) => {
    const request = ++latest.current;
    if (!silent) setLoading(true);
    setError("");
    try {
      const next = await getOptimizationFindings();
      if (request === latest.current) setFindings(next);
    } catch (e) {
      if (request !== latest.current) return;
      setError("Не удалось загрузить предложения: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      if (request === latest.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
    const timer = window.setInterval(() => {
      if (!document.hidden) void reload(true);
    }, 60000);
    return () => { ++latest.current; window.clearInterval(timer); };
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

  const visible = findings.filter((f) => f.status !== "stale" && (showDismissed || f.status === "proposed"));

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
  const technical = (f: WasteFinding) => ["unused-script", "redundant-skill"].includes(f.kind);
  const queue = p.visible.filter((f) => !technical(f));
  const checks = p.visible.filter(technical);
  const date = checks.map((f) => f.updated_at).sort().at(-1);
  const resolved = p.findings.filter((f) => f.status === "stale").length;
  return (
    <div className="section-view" data-section="optimization">
      <SectionHeader id="optimization" onClose={p.onClose} >
          <button onClick={() => void p.analyze()} disabled={p.busy === "analyze"}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            {p.busy === "analyze" ? "Проверяю…" : "Проверить также навыки и скрипты"}
          </button>
          <button onClick={() => void p.reload()}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
      </SectionHeader>
      <div className="section-feed">
        {p.loading && <p className="text-muted">Загрузка…</p>}
        {p.error && (
          <p role="alert" className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{p.error}</p>
        )}
        {p.notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{p.notice}</p>}
        {!p.loading && !p.error && <div className="rounded-xl border border-edge bg-panel p-4">
          <h3 className="font-semibold">{queue.length ? "В очереди · " + queue.length :
            "Предложений по текущей очереди нет"}</h3>
          <p className="mt-1 text-sm text-muted">
            Каждую минуту проверяю дубли, повторные запуски и задачи без обновлений дольше 30 дней.
            {resolved > 0 && <> Скрыто устаревших предложений — {resolved}.</>}
          </p>
        </div>}
        <label className="mb-3 mt-3 flex items-center gap-2 text-xs text-muted">
          <input type="checkbox" checked={p.showDismissed}
            onChange={(e) => p.setShowDismissed(e.target.checked)} />
          Показывать отклонённые и сохранённые
        </label>
        <ul className="flex flex-col gap-3">
          {queue.map((f) => <FindingCard key={f.id} f={f} p={p} />)}
        </ul>
        {!!checks.length && <details className="mt-4 rounded-xl border border-edge p-4">
          <summary className="cursor-pointer text-sm font-medium">
            Навыки и скрипты · {checks.length} {date && "· данные на " + fmtMskShort(date) + " МСК"}
          </summary>
          <p className="my-3 text-xs text-muted">Отсутствие ссылок в коде не исключает запуск по расписанию. Эти предположения требуют проверки.</p>
          <ul className="space-y-3">{checks.map((f) => <FindingCard key={f.id} f={f} p={p} />)}</ul>
        </details>}
        {p.summary && (
          <p className="mt-4 text-xs text-muted">
            Полная проверка {fmtMskShort(p.summary.at)} МСК ·{" "}
            {Object.entries(p.summary.by_kind).map(([k, v]) => (KIND_LABEL[k] || k) + " — " + v).join(", ") || "предложений нет"}.
          </p>
        )}
      </div>
    </div>
  );
}

function FindingCard({ f, p }: { f: WasteFinding; p: RenderProps }) {
  const pv = p.previews[f.id];
  const hist = p.history[f.id] || [];
  const titles = f.usage.titles as Record<string, string> | undefined;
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
                  className="underline hover:opacity-80">{titles?.[taskId] || "Открыть задачу " + taskId}</button>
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
          {f.status === "dismissed" ? "Отложено" : "Решение принято"}
          {f.revisit_if ? ", вернётся после " + fmtMskShort(f.revisit_if) : ""}
        </p>
      )}
      {f.status === "proposed" && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "keep")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Оставить как есть
          </button>
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "merge_later")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Напомнить через 30 дней
          </button>
          <button disabled={p.busy.startsWith(f.id)}
            onClick={() => void p.decide(f, "dismiss")}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Скрыть на 90 дней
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
          <h4 className="mt-2 font-semibold">Что затронет изменение</h4>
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
