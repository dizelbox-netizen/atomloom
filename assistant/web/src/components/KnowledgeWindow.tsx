import Markdown from "./Markdown";
import { useCallback, useEffect, useState } from "react";
import Page from "./ui/Page";
import {
  decideKnowledgeEntry,
  getDecisionHistory,
  getKnowledge,
  getStaleKnowledge,
  listKnowledgeEntries,
  proposeDecisionRevisit,
  createDecision,
  revalidateKnowledgeEntry,
  searchDecisions,
  searchRejectedKnowledge,
  type DecisionHistory,
  type DecisionRecord,
  type KnowledgeEntry,
  type StaleKnowledgeView,
} from "../api";
import type { KnowledgeDoc } from "../types";

const STATUS_BADGE: Record<string, { label: string; cls: string }> = {
  proposed: { label: "предложено", cls: "text-amber-400 border-amber-500/40" },
  validated: { label: "валидировано", cls: "text-emerald-400 border-emerald-500/40" },
  rejected: { label: "отклонено", cls: "text-bad border-rose-500/40" },
  superseded: { label: "заменено", cls: "text-muted border-edge" },
  stale: { label: "устарело", cls: "text-muted border-edge" },
  archived: { label: "архив", cls: "text-muted border-edge" },
};

const KIND_LABEL: Record<string, string> = {
  rule: "правило",
  practice: "практика",
  decision: "решение",
  rejected: "отклонённая рекомендация",
  pitfall: "подводный камень",
  reference: "справка",
};

/** Вкладка «Записи» (Фаза 5/7, T384): структурированные знания с фильтрами
 *  scope/kind/status, решениями владельца и памятью отклонённых. */
function EntriesTab() {
  const [entries, setEntries] = useState<KnowledgeEntry[]>([]);
  const [dicts, setDicts] = useState<{ scopes: string[]; kinds: string[]; statuses: string[] }>({ scopes: [], kinds: [], statuses: [] });
  const [scope, setScope] = useState("");
  const [kind, setKind] = useState("");
  const [status, setStatus] = useState("");
  const [sel, setSel] = useState<KnowledgeEntry | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [rejectedQ, setRejectedQ] = useState("");
  const [rejected, setRejected] = useState<KnowledgeEntry[] | null>(null);
  const [stale, setStale] = useState<StaleKnowledgeView | null>(null);

  const loadStale = useCallback(() => {
    getStaleKnowledge()
      .then(setStale)
      .catch(() => setStale(null));
  }, []);

  const load = useCallback(() => {
    listKnowledgeEntries({ scope, kind, status })
      .then((v) => {
        setEntries(v.entries ?? []);
        setDicts({ scopes: v.scopes ?? [], kinds: v.kinds ?? [], statuses: v.statuses ?? [] });
        setSel((cur) => cur ?? v.entries?.[0] ?? null);
      })
      .catch(() => setEntries([]));
    loadStale();
  }, [scope, kind, status, loadStale]);
  useEffect(load, [load]);

  const revalidate = async (kid: string) => {
    setMsg(null);
    try {
      const r = await revalidateKnowledgeEntry(kid);
      setMsg("✓ Проверено: " + r.recommendation);
      load();
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  const decide = async (kid: string, decision: string) => {
    setMsg(null);
    try {
      const r = await decideKnowledgeEntry(kid, decision);
      setSel(r.entry);
      setMsg("✓ Решение записано: " + decision);
      load();
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  const runRejected = () => {
    searchRejectedKnowledge({ q: rejectedQ || undefined })
      .then((r) => setRejected(r.entries ?? []))
      .catch(() => setRejected(null));
  };

  return (
    <div className="knowledge-entries grid grid-cols-[240px_1fr] gap-3 min-h-0 flex-1">
      <div className="space-y-1 overflow-auto min-h-0 pr-1">
        <div className="flex flex-wrap gap-1 pb-1">
          <select value={scope} onChange={(e) => setScope(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" aria-label="Область знаний">
            <option value="">Все области</option>
            {dicts.scopes.map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <select value={kind} onChange={(e) => setKind(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Тип">
            <option value="">Все типы</option>
            {dicts.kinds.map((k) => <option key={k} value={k}>{KIND_LABEL[k] ?? k}</option>)}
          </select>
          <select value={status} onChange={(e) => setStatus(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Статус">
            <option value="">Все статусы</option>
            {dicts.statuses.map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </div>
        {entries.map((k) => (
          <button
            key={k.id}
            onClick={() => setSel(k)}
            className={`w-full text-left px-2.5 py-1.5 rounded-lg border text-sm transition-colors ${
              sel?.id === k.id
                ? "border-accent bg-panel-2"
                : "border-edge bg-surface/50 hover:border-accent-2/40"
            }`}
          >
            <span className="truncate block">
              {stale?.entries?.some((s) => s.id === k.id) && (
                <span className="text-amber-400 mr-1" title="требует проверки актуальности">●</span>
              )}
              {k.title || k.id}
              {k.legacy ? <span className="text-[0.6875rem] text-muted ml-1">из файла</span> : null}
            </span>
            <span className="text-[0.75rem] text-muted truncate block">
              {k.scope} · {KIND_LABEL[k.kind] ?? k.kind} · {k.status}
            </span>
          </button>
        ))}
        {entries.length === 0 && (
          <div className="text-xs text-muted px-2">
            Подходящих записей пока нет. Проверьте фильтры.
          </div>
        )}
        <div className="pt-2 space-y-1">
          <div className="text-[0.75rem] text-muted">Память отклонённых:</div>
          <div className="flex gap-1">
            <input
              value={rejectedQ}
              onChange={(e) => setRejectedQ(e.target.value)}
              aria-label="Поиск отклонённых предложений" placeholder="Найти предложение"
              className="flex-1 min-w-0 rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs"
            />
            <button aria-label="Искать отклонённые предложения" onClick={runRejected}
              className="px-2 py-0.5 rounded-md border border-edge text-xs hover:border-accent-2/40 hover:text-text">
              →
            </button>
          </div>
        </div>
      </div>
      <div className="min-h-0 overflow-auto flex flex-col gap-2">
        <div className="rounded-lg border border-edge bg-surface p-3 text-xs whitespace-pre-wrap break-words [overflow-wrap:anywhere] flex-1">
          {sel ? (
            <>
              <div className="flex items-center gap-2 flex-wrap mb-2">
                <b className="text-sm">{sel.title || sel.id}</b>
                <span className={"text-[0.75rem] rounded border px-1.5 py-0.5 " + (STATUS_BADGE[sel.status]?.cls ?? "border-edge text-muted")}>
                  {STATUS_BADGE[sel.status]?.label ?? sel.status}
                </span>
                <span className="text-muted">{sel.scope} · {KIND_LABEL[sel.kind] ?? sel.kind}</span>
                {sel.service ? <span className="text-muted">service: {sel.service}</span> : null}
                {sel.code_ref ? <span className="font-mono text-muted">{sel.code_ref}</span> : null}
              </div>
              <div className="text-text">{sel.body || "«нет содержимого»"}</div>
              {sel.kind === "rejected" && sel.revisit_if ? (
                <div className="mt-2 text-muted">пересмотреть, если: {sel.revisit_if}</div>
              ) : null}
              {sel.version ? (
                <div className="mt-2 text-muted">версия: {sel.version}{sel.updated ? ` · ${sel.updated}` : ""}</div>
              ) : null}
            </>
          ) : (
            "Выберите запись слева"
          )}
        </div>
        {sel && !sel.legacy && (
          <div className="flex items-center gap-1.5 shrink-0">
            {sel.status !== "validated" && (
              <button onClick={() => decide(sel.id, "validate")}
                className="px-2 py-0.5 rounded border border-emerald-500/40 text-emerald-400 text-xs hover:bg-emerald-500/10">
                ✓ валидировать
              </button>
            )}
            {sel.status !== "rejected" && (
              <button onClick={() => decide(sel.id, "reject")}
                className="px-2 py-0.5 rounded border border-rose-500/40 text-bad text-xs hover:bg-rose-500/10"
                title="Отклонённое остаётся в базе как память (kind=rejected)">
                ✖ отклонить
              </button>
            )}
            <button onClick={() => decide(sel.id, "stale")}
              className="px-2 py-0.5 rounded border border-edge text-muted text-xs hover:text-text">
              устарело
            </button>
            <button onClick={() => decide(sel.id, "archive")}
              className="px-2 py-0.5 rounded border border-edge text-muted text-xs hover:text-text">
              архив
            </button>
            {msg && <span className="text-[0.75rem] text-muted">{msg}</span>}
          </div>
        )}
        {stale && stale.entries.length > 0 && (
          <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-2 text-xs shrink-0">
            <b>Нуждаются в проверке ({stale.entries.length})</b>
            {stale.metrics ? (
              <span className="text-muted ml-1">
                · проверено {stale.metrics.checked_total}/{stale.metrics.scanned}
              </span>
            ) : null}
            {stale.entries.map((s) => (
              <div key={s.id} className="mt-1 border-t border-edge/50 pt-1">
                <b>{s.title || s.id}</b> · {s.scope}{s.kind ? ` · ${KIND_LABEL[s.kind] ?? s.kind}` : ""}
                {s.reasons?.length ? <div className="text-muted">{s.reasons.join("; ")}</div> : null}
                <button
                  onClick={() => revalidate(s.id)}
                  className="mt-0.5 px-2 py-0.5 rounded border border-amber-500/40 text-amber-400 hover:bg-amber-500/10">
                  ⟳ Проверить актуальность
                </button>
              </div>
            ))}
          </div>
        )}
        {rejected !== null && (
          <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-2 text-xs shrink-0">
            <b>Память отклонённых (совпадения: {rejected.length})</b>
            {rejected.map((r) => (
              <div key={r.id} className="mt-1 border-t border-edge/50 pt-1">
                <b>{r.title || r.id}</b> · {r.scope}{r.service ? ` · ${r.service}` : ""}
                {r.code_ref ? <span className="font-mono"> · {r.code_ref}</span> : null}
                {r.revisit_if ? <div className="text-muted">пересмотреть, если: {r.revisit_if}</div> : null}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

/** Вкладка «Решения» (промпт 20/30, T1496): реестр решений поверх Knowledge
 *  Engine. Показывает Решение/Почему/Альтернативы/Когда пересмотреть/какие
 *  задачи затрагивает; предложение пересмотра не отменяет старое решение. */
function DecisionsTab() {
  const [entries, setEntries] = useState<DecisionRecord[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [type, setType] = useState("");
  const [sel, setSel] = useState<DecisionRecord | null>(null);
  const [hist, setHist] = useState<DecisionHistory | null>(null);
  const [revisitCond, setRevisitCond] = useState("");
  const [revisitOpen, setRevisitOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState({ topic: "", scope: "global", type: "proposed", problem: "", choice: "", reason: "", alternatives: "", revisit_if: "", service: "" });
  const [msg, setMsg] = useState<string | null>(null);

  const load = useCallback(() => {
    setError(null);
    searchDecisions({ q: q || undefined, type: type || undefined })
      .then((r) => setEntries(r.entries ?? []))
      .catch((e) => { setEntries([]); setError(String((e as Error)?.message || e).slice(0, 200)); });
  }, [q, type]);
  useEffect(load, [load]);

  const open = useCallback((d: DecisionRecord) => {
    setSel(d);
    setHist(null);
    getDecisionHistory(d.id).then(setHist).catch(() => setHist(null));
  }, []);

  const proposeRevisit = async () => {
    if (!sel || !revisitCond.trim()) return;
    setMsg(null);
    try {
      await proposeDecisionRevisit(sel.id, { conditions: revisitCond.trim() });
      setMsg("✓ Предложение пересмотра создано (старое решение не изменено)");
      setRevisitOpen(false);
      setRevisitCond("");
      load();
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  const create = async () => {
    setMsg(null);
    try {
      await createDecision({
        topic: form.topic, scope: form.scope, decision_type: form.type,
        problem: form.problem || undefined, choice: form.choice || undefined,
        reason: form.reason, revisit_if: form.revisit_if || undefined,
        service: form.service || undefined, actor: "owner",
        alternatives: form.alternatives
          ? form.alternatives.split(",").map((s) => s.trim()).filter(Boolean)
          : undefined,
      });
      setMsg("✓ Решение записано");
      setCreateOpen(false);
      setForm({ topic: "", scope: "global", type: "proposed", problem: "", choice: "", reason: "", alternatives: "", revisit_if: "", service: "" });
      load();
    } catch (e) {
      setMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
    setForm((f) => ({ ...f, [k]: e.target.value }));

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1">
        <input value={q} onChange={(e) => setQ(e.target.value)}
          placeholder="поиск по реестру решений..."
          className="flex-1 min-w-[10rem] rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs"
          onKeyDown={(e) => { if (e.key === "Enter") load(); }} />
        <select value={type} onChange={(e) => setType(e.target.value)}
          className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Тип записи">
          <option value="">тип: все</option>
          <option value="accepted">принятое</option>
          <option value="proposed">предложение</option>
          <option value="rejected">отклонённое</option>
          <option value="exception">исключение</option>
        </select>
        <button onClick={load}
          className="px-2 py-0.5 rounded-md border border-edge text-xs hover:border-accent-2/40 hover:text-text">→</button>
        <button onClick={() => setCreateOpen((v) => !v)}
          className="px-2 py-0.5 rounded border border-accent/40 text-xs hover:bg-panel-2">+ решение</button>
      </div>
      {createOpen && (
        <div className="rounded-lg border border-edge bg-surface p-2 grid grid-cols-2 gap-1.5 text-xs">
          <input value={form.topic} onChange={set("topic")} placeholder="тема (что решали)"
            className="rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.scope} onChange={set("scope")} placeholder="scope (project:oms)"
            className="rounded border border-edge bg-panel px-1.5 py-0.5" />
          <select value={form.type} onChange={set("type")} className="rounded border border-edge bg-panel px-1.5 py-0.5">
            <option value="accepted">принятое решение</option>
            <option value="proposed">предложение</option>
            <option value="rejected">отклонённая идея</option>
            <option value="exception">временное исключение</option>
          </select>
          <input value={form.service} onChange={set("service")} placeholder="service"
            className="rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.choice} onChange={set("choice")} placeholder="что решили (choice)"
            className="rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.revisit_if} onChange={set("revisit_if")} placeholder="когда пересмотреть (revisit_if)"
            className="rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.alternatives} onChange={set("alternatives")} placeholder="альтернативы через запятую"
            className="col-span-2 rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.problem} onChange={set("problem")} placeholder="проблема"
            className="col-span-2 rounded border border-edge bg-panel px-1.5 py-0.5" />
          <input value={form.reason} onChange={set("reason")} placeholder="почему (причина решения)"
            className="col-span-2 rounded border border-edge bg-panel px-1.5 py-0.5" />
          <button onClick={create} className="col-span-2 rounded border border-emerald-500/40 text-emerald-400 py-0.5 hover:bg-emerald-500/10">
            записать в реестр
          </button>
        </div>
      )}
      <div className="min-h-0 overflow-auto flex-1 space-y-1.5">
        {entries === null && !error && <div className="text-xs text-muted px-2 py-4">Загрузка…</div>}
        {error && <div className="text-xs text-bad px-2 py-4">✖ Ошибка загрузки: {error}</div>}
        {entries !== null && entries.length === 0 && !error && (
          <div className="text-xs text-muted px-2 py-4">
            Реестр пуст — решения записываются через «+ решение» или POST /api/decisions
          </div>
        )}
        {(entries ?? []).map((d) => (
          <button key={d.id} onClick={() => open(d)}
            className={`w-full text-left px-2.5 py-1.5 rounded-lg border text-sm transition-colors ${
              sel?.id === d.id ? "border-accent bg-panel-2" : "border-edge bg-surface/50 hover:border-accent-2/40"}`}>
            <span className="flex items-center gap-1.5">
              <span className="truncate">{d.title || d.topic || d.id}</span>
              <span className={"text-[0.6875rem] rounded border px-1 py-0 shrink-0 " + (STATUS_BADGE[d.status]?.cls ?? "border-edge text-muted")}>
                {d.decision_type === "accepted" ? "принято"
                  : d.decision_type === "rejected" ? "отклонено"
                  : d.decision_type === "exception" ? "исключение"
                  : d.decision_type === "proposed" ? "предложение" : d.status}
              </span>
              {d.already_decided ? (
                <span className="text-[0.6875rem] text-amber-400 shrink-0">уже рассматривалось</span>
              ) : null}
            </span>
            <span className="text-[0.75rem] text-muted truncate block">{d.decision_summary || d.scope}</span>
          </button>
        ))}
      </div>
      {sel && (
        <div className="rounded-lg border border-edge bg-surface p-3 text-xs space-y-1.5 shrink-0 max-h-[45%] overflow-auto">
          <div className="flex items-center gap-2 flex-wrap">
            <b className="text-sm">{sel.title || sel.topic || sel.id}</b>
            <span className={"text-[0.75rem] rounded border px-1.5 py-0.5 " + (STATUS_BADGE[sel.status]?.cls ?? "border-edge text-muted")}>
              {STATUS_BADGE[sel.status]?.label ?? sel.status}
            </span>
            <span className="text-muted">{sel.scope}</span>
            {sel.service ? <span className="text-muted">service: {sel.service}</span> : null}
          </div>
          {sel.problem ? <div><span className="text-muted">Проблема:</span> {sel.problem}</div> : null}
          <div><span className="text-muted">Решение:</span> {sel.choice || sel.body || "«нет содержимого»"}</div>
          {sel.reason ? <div><span className="text-muted">Почему:</span> {sel.reason}</div> : null}
          {(sel.alternatives?.length || 0) > 0 && (
            <div><span className="text-muted">Альтернативы:</span> {sel.alternatives!.join(", ")}</div>
          )}
          {sel.revisit_if ? <div><span className="text-muted">Когда пересмотреть:</span> {sel.revisit_if}</div> : null}
          {(sel.related_tasks?.length || 0) > 0 && (
            <div><span className="text-muted">Затрагивает задачи:</span> {sel.related_tasks!.join(", ")}</div>
          )}
          {sel.decided_by ? <div className="text-muted">кто решил: {sel.decided_by}{sel.decided_at ? ` · ${sel.decided_at}` : ""}</div> : null}
          {hist && hist.revisions.length > 0 && (
            <details>
              <summary className="cursor-pointer text-muted">Предложения пересмотра ({hist.revisions.length})</summary>
              {hist.revisions.map((r) => (
                <div key={r.id} className="mt-1 border-t border-edge/50 pt-1">• {r.title || r.id} · {r.status}</div>
              ))}
            </details>
          )}
          {hist && hist.history.length > 0 && (
            <details>
              <summary className="cursor-pointer text-muted">История ({hist.history.length})</summary>
              {hist.history.map((h, i) => (
                <div key={i} className="text-muted">{h.at} · {h.action} · {h.by}{h.comment ? ` — ${h.comment}` : ""}</div>
              ))}
            </details>
          )}
          <div className="flex items-center gap-1.5 flex-wrap pt-1">
            {!revisitOpen && (
              <button onClick={() => setRevisitOpen(true)}
                className="px-2 py-0.5 rounded border border-amber-500/40 text-amber-400 hover:bg-amber-500/10">
                предложить пересмотр
              </button>
            )}
            {revisitOpen && (
              <>
                <input value={revisitCond} onChange={(e) => setRevisitCond(e.target.value)}
                  placeholder="что изменилось (условия)"
                  className="flex-1 min-w-[8rem] rounded border border-edge bg-panel px-1.5 py-0.5" />
                <button onClick={proposeRevisit}
                  className="px-2 py-0.5 rounded border border-amber-500/40 text-amber-400 text-xs hover:bg-amber-500/10">
                  отправить
                </button>
                <button onClick={() => setRevisitOpen(false)}
                  className="px-2 py-0.5 rounded border border-edge text-muted text-xs">отмена</button>
              </>
            )}
            {msg && <span className="text-[0.75rem] text-muted">{msg}</span>}
          </div>
        </div>
      )}
    </div>
  );
}

/** Отдельное окно «Знания обо мне» (T036/T033): открывается по кнопке внизу
 *  слева (как «Подключения»/«Диагностика»). С Фазы 7 (T384) — две вкладки:
 *  файлы state/knowledge/ и структурированные записи Knowledge Engine. */
export default function KnowledgeWindow({ onClose }: { onClose: () => void }) {
  const [tab, setTab] = useState<"files" | "entries" | "decisions">("files");
  const [knowledge, setKnowledge] = useState<KnowledgeDoc[]>([]);
  const [sel, setSel] = useState<KnowledgeDoc | null>(null);
  const [query, setQuery] = useState("");
  const [attempt, retry] = useState(0);
  const [status, setStatus] = useState("loading");
  const needle = query.trim().toLowerCase();
  const files = knowledge.filter(k => !needle || [k.title, k.file, k.body].some(s => s?.toLowerCase().includes(needle)));
  const current = files.find(k => k.file === sel?.file) ?? files[0];

  useEffect(() => {
    let closed = false;
    setStatus("loading");
    getKnowledge().then(k => {
      if (closed) return;
      setKnowledge(k);
      setStatus("ready");
    }).catch(() => { if (!closed) setStatus("error"); });
    return () => { closed = true; };
  }, [attempt]);

  return (
    <Page id="knowledge" onClose={onClose}
      headerExtra={
        <div className="flex items-center gap-1">
          <button
            onClick={() => setTab("files")}
            className={"px-2.5 py-1 rounded-md text-xs border transition-colors " +
              (tab === "files" ? "border-accent bg-panel-2 text-text" : "border-edge text-muted hover:text-text")}
          >
            Файлы ({knowledge.length})
          </button>
          <button
            onClick={() => setTab("entries")}
            className={"px-2.5 py-1 rounded-md text-xs border transition-colors " +
              (tab === "entries" ? "border-accent bg-panel-2 text-text" : "border-edge text-muted hover:text-text")}
          >
            Записи
          </button>
          <button
            onClick={() => setTab("decisions")}
            className={"px-2.5 py-1 rounded-md text-xs border transition-colors " +
              (tab === "decisions" ? "border-accent bg-panel-2 text-text" : "border-edge text-muted hover:text-text")}
          >
            Решения
          </button>
        </div>
      }
      bodyClass="flex min-h-0 flex-1 flex-col p-4"
    >
      {tab === "entries" ? (
        <div className="flex min-h-0 flex-1 flex-col">
          <EntriesTab />
        </div>
      ) : tab === "decisions" ? (
        <div className="flex min-h-0 flex-1 flex-col">
          <DecisionsTab />
        </div>
      ) : (
        <div className="knowledge-files grid min-h-0 flex-1 grid-cols-[minmax(15rem,26%)_minmax(0,1fr)] gap-4">
            <div className="space-y-1 overflow-auto min-h-0 pr-1">
              <input type="search" value={query} onChange={e => setQuery(e.target.value)}
                aria-label="Поиск по файлам знаний" placeholder="Название или текст" className="sticky top-0 mb-2 w-full text-sm" />
              {status === "loading" && <p role="status">Загрузка…</p>}
              {status === "error" && <p role="alert">Не удалось загрузить файлы. <button className="text-accent-2" onClick={() => retry(n => n + 1)}>Повторить</button></p>}
              {files.map((k) => (
                <button
                  key={k.file}
                  onClick={() => setSel(k)}
                  className={`w-full text-left px-2.5 py-1.5 rounded-lg border text-sm transition-colors ${
                    current?.file === k.file
                      ? "border-accent bg-panel-2"
                      : "border-edge bg-surface/50 hover:border-accent-2/40"
                  }`}
                >
                  <span className="truncate block">{k.title || k.file}</span>
                  <span className="text-[0.75rem] text-muted truncate block">
                    {k.file}
                  </span>
                </button>
              ))}
              {status === "ready" && !files.length && <p className="p-2 text-sm text-muted">
                {query ? "Нет совпадений. Попробуйте другое слово." : "Пока нет сохранённых файлов."}
              </p>}
            </div>
            <div key={current?.file} className="min-h-0 overflow-auto rounded-xl border border-edge bg-panel p-4 text-sm [overflow-wrap:anywhere] sm:p-6">
              {current && <Markdown text={current.body || "Файл пуст."} />}
            </div>
          </div>
      )}
    </Page>
  );
}
