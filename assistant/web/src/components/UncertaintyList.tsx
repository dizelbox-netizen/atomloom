import { useEffect, useState } from "react";
import {
  detectUncertainties,
  getTaskUncertainties,
  resolveUncertainty,
  type TaskUncertainties,
  type UncertaintyItem,
} from "../api";

const typeLabels: Record<string, string> = {
  missing_source: "нет источника",
  stale_source: "устаревший источник",
  conflict: "противоречие источников",
  ambiguous_intent: "неоднозначный запрос",
  weak_evidence: "слабое подтверждение",
  uncertain_tool_outcome: "неподтверждённый исход действия",
};

const impactMeta: Record<string, { icon: string; cls: string }> = {
  high: { icon: "⛔", cls: "text-red-400" },
  medium: { icon: "⚠️", cls: "text-amber-300" },
  low: { icon: "ℹ️", cls: "text-sky-300" },
};

const policyLabels: Record<string, string> = {
  disclose: "оговорка в ответе",
  verify: "целевая проверка",
  block: "блокировка автодействий",
};

/** Детектор неопределённости (промпт 18/30, T1495): компактная секция
 * «Не подтверждено» — без красной тревоги на каждом ответе, технические
 * детали по раскрытию. Кнопка «Проверить дополнительно» запускает дешёвый
 * детерминированный детект; владелец может закрыть элемент с исходом. */
export default function UncertaintyList({ taskId }: { taskId: string }) {
  const [map, setMap] = useState<TaskUncertainties | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  const [busy, setBusy] = useState(false);
  const [actionErr, setActionErr] = useState("");

  const load = () => {
    setState("loading");
    setActionErr("");
    getTaskUncertainties(taskId)
      .then((r) => { setMap(r); setState("ok"); })
      .catch(() => setState("error"));
  };
  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [taskId]);

  const runDetect = () => {
    setBusy(true);
    setActionErr("");
    detectUncertainties(taskId)
      .then(setMap)
      .catch((e) => setActionErr(e.message || "не удалось запустить проверку"))
      .finally(() => setBusy(false));
  };
  const resolve = (uid: string, outcome: string) => {
    setBusy(true);
    setActionErr("");
    resolveUncertainty(taskId, uid, outcome)
      .then((it) => setMap((m) => (m
        ? { ...m, items: m.items.map((i) => (i.uncertainty_id === uid ? it : i)) }
        : m)))
      .catch((e) => setActionErr(e.message || "не удалось закрыть элемент"))
      .finally(() => setBusy(false));
  };

  if (state === "loading") return <p className="text-muted">Проверка неопределённости…</p>;
  if (state === "error") return <p className="text-amber-300">Секция «Не подтверждено» недоступна.</p>;

  const items = map?.items ?? [];
  const open = items.filter((i) => i.unresolved);
  const closed = items.filter((i) => !i.unresolved);
  const summary = map?.summary;
  return <div className="space-y-2">
    <div className="flex items-center gap-2">
      <h4 className="font-medium">Что не удалось подтвердить</h4>
      <button
        onClick={runDetect}
        disabled={busy}
        className="text-[0.8rem] text-accent-2 underline disabled:opacity-50"
      >
        {busy ? "…" : "Проверить дополнительно"}
      </button>
    </div>
    {actionErr && <p className="text-amber-300">{actionErr}</p>}
    {open.length === 0 && closed.length === 0 && (
      <p className="text-muted">Противоречий и неподтверждённых утверждений детектор не нашёл.</p>
    )}
    <ul className="space-y-1.5">
      {open.map((it) => {
        const meta = impactMeta[it.impact] || impactMeta.medium;
        return <li key={it.uncertainty_id} className={meta.cls}>
          <div>
            <span title={it.impact} aria-label={it.impact}>{meta.icon}</span>{" "}
            <span>{it.statement}</span>
          </div>
          <div className="text-muted text-[0.75rem]">
            {typeLabels[it.type] || it.type} · {policyLabels[it.policy] || it.policy}
            {it.verification_action ? ` · что делать: ${it.verification_action}` : ""}
            {it.source === "detector" ? " · найдено автоматически" : ` · добавил ${it.created_by || "—"}`}
          </div>
          <div className="mt-0.5 flex gap-2 text-[0.75rem]">
            <button disabled={busy} onClick={() => resolve(it.uncertainty_id, "resolved")}
              className="text-emerald-300 underline disabled:opacity-50">подтвердил</button>
            <button disabled={busy} onClick={() => resolve(it.uncertainty_id, "inconclusive")}
              className="text-amber-300 underline disabled:opacity-50">проверить не удалось</button>
            <button disabled={busy} onClick={() => resolve(it.uncertainty_id, "waived")}
              className="text-muted underline disabled:opacity-50">принять как есть</button>
          </div>
        </li>;
      })}
    </ul>
    {summary && !summary.allow_auto && (
      <p className="text-red-400 text-[0.8rem]">
        ⛔ Высокий риск: автоматические действия по задаче блокированы до фактов или решения владельца.
      </p>
    )}
    {closed.length > 0 && (
      <details className="text-[0.8rem]">
        <summary className="text-muted cursor-pointer">Закрытые ({closed.length})</summary>
        <ul className="ml-4 mt-1 list-disc space-y-0.5">
          {closed.map((it) => <li key={it.uncertainty_id} className="text-muted">
            {it.statement} — {it.resolution?.outcome === "resolved" ? "подтверждено"
              : it.resolution?.outcome === "inconclusive" ? "проверить не удалось"
              : "принято как есть"}
            {it.resolution?.note ? ` (${it.resolution.note})` : ""}
          </li>)}
        </ul>
      </details>
    )}
  </div>;
}
