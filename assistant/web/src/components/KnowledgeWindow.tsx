import { useCallback, useEffect, useState } from "react";
import Page from "./ui/Page";
import {
  decideKnowledgeEntry,
  getKnowledge,
  listKnowledgeEntries,
  searchRejectedKnowledge,
  type KnowledgeEntry,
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

  const load = useCallback(() => {
    listKnowledgeEntries({ scope, kind, status })
      .then((v) => {
        setEntries(v.entries ?? []);
        setDicts({ scopes: v.scopes ?? [], kinds: v.kinds ?? [], statuses: v.statuses ?? [] });
        setSel((cur) => cur ?? v.entries?.[0] ?? null);
      })
      .catch(() => setEntries([]));
  }, [scope, kind, status]);
  useEffect(load, [load]);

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
    <div className="grid grid-cols-[240px_1fr] gap-3 min-h-0 flex-1">
      <div className="space-y-1 overflow-auto min-h-0 pr-1">
        <div className="flex flex-wrap gap-1 pb-1">
          <select value={scope} onChange={(e) => setScope(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Скоуп">
            <option value="">scope: все</option>
            {dicts.scopes.map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <select value={kind} onChange={(e) => setKind(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Тип">
            <option value="">kind: все</option>
            {dicts.kinds.map((k) => <option key={k} value={k}>{KIND_LABEL[k] ?? k}</option>)}
          </select>
          <select value={status} onChange={(e) => setStatus(e.target.value)}
            className="rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs" title="Статус">
            <option value="">status: все</option>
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
              {k.title || k.id}
              {k.legacy ? <span className="text-[0.6875rem] text-muted ml-1">легаси</span> : null}
            </span>
            <span className="text-[0.75rem] text-muted truncate block">
              {k.scope} · {KIND_LABEL[k.kind] ?? k.kind} · {k.status}
            </span>
          </button>
        ))}
        {entries.length === 0 && (
          <div className="text-xs text-muted px-2">
            Записей нет — создаются агентами через /api/knowledge/entries
          </div>
        )}
        <div className="pt-2 space-y-1">
          <div className="text-[0.75rem] text-muted">Память отклонённых:</div>
          <div className="flex gap-1">
            <input
              value={rejectedQ}
              onChange={(e) => setRejectedQ(e.target.value)}
              placeholder="поиск..."
              className="flex-1 min-w-0 rounded-md border border-edge bg-panel px-1.5 py-0.5 text-xs"
            />
            <button onClick={runRejected}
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

/** Отдельное окно «Знания обо мне» (T036/T033): открывается по кнопке внизу
 *  слева (как «Подключения»/«Диагностика»). С Фазы 7 (T384) — две вкладки:
 *  файлы state/knowledge/ и структурированные записи Knowledge Engine. */
export default function KnowledgeWindow({ onClose }: { onClose: () => void }) {
  const [tab, setTab] = useState<"files" | "entries">("files");
  const [knowledge, setKnowledge] = useState<KnowledgeDoc[]>([]);
  const [sel, setSel] = useState<KnowledgeDoc | null>(null);

  useEffect(() => {
    let closed = false;
    getKnowledge()
      .then((k) => {
        if (closed) return;
        setKnowledge(k);
        if (k[0]) setSel(k[0]);
      })
      .catch(() => {});
    return () => {
      closed = true;
    };
  }, []);


  return (
    <Page
      icon="🧠"
      title="Знания обо мне"
      subtitle="Файлы state/knowledge/ и структурированные записи Knowledge Engine"
      onClose={onClose}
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
        </div>
      }
      bodyClass="flex min-h-0 flex-1 flex-col p-4"
    >
      {tab === "entries" ? (
        <div className="flex min-h-0 flex-1 flex-col">
          <EntriesTab />
        </div>
      ) : (
        <div className="grid min-h-0 flex-1 grid-cols-[220px_1fr] gap-3">
            <div className="space-y-1 overflow-auto min-h-0 pr-1">
              {knowledge.map((k) => (
                <button
                  key={k.file}
                  onClick={() => setSel(k)}
                  className={`w-full text-left px-2.5 py-1.5 rounded-lg border text-sm transition-colors ${
                    sel?.file === k.file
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
              {knowledge.length === 0 && (
                <div className="text-xs text-muted px-2">
                  Знания появятся после первого harvest
                </div>
              )}
            </div>
            <div className="rounded-lg border border-edge bg-surface p-3 text-xs whitespace-pre-wrap break-words [overflow-wrap:anywhere] overflow-auto min-h-0">
              {sel ? sel.body || "«нет содержимого»" : "Выберите файл слева"}
            </div>
          </div>
      )}
    </Page>
  );
}
