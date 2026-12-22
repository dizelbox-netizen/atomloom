import React from "react";
import CodeBlock from "./CodeBlock";
import DeckBlock from "./DeckBlock";

/**
 * Интерактивные блоки результата в чате задачи (T1520, промпт 15/30).
 *
 * Рендерится вместо ```result-blocks-фенса в заметке. Агент вкладывает:
 *
 *   ```result-blocks
 *   {"schema_version": 1, "blocks": [
 *     {"block_id": "recs", "type": "table", "version": 1,
 *      "data": {"head": ["id", "Рекомендация"], "rows": [["1", "..."]]},
 *      "actions": []},
 *     {"block_id": "apr", "type": "approval", "version": 1,
 *      "data": {"items": [{"id": "rec1", "text": "Включить кэш"}]},
 *      "actions": [{"action_id": "dec-rec1", "target_item": "rec1",
 *                   "label": "Решение", "decisions": ["approve", "reject"]}]}
 *   ]}
 *   ```
 *
 * Серверная истина: заметка регистрирует блоки на сервере
 * (state/result_blocks/<task_id>.json), фронт подгружает актуальные
 * ревизии и решения через GET /api/tasks/{id}/results/structured.
 * Решения владельца (approval) применяются только через
 * POST .../blocks/{block_id}/actions/{action_id} — сервер проверяет
 * ревизию (устаревшая кнопка → 409, авто-обновление) и допустимость
 * решения; повторный вызов идемпотентен.
 *
 * Безопасность: белый список типов блоков; данные — только строки/числа,
 * рендер через React-текст (никакого dangerouslySetInnerHTML и eval);
 * неизвестный тип/версия, ошибка сети или разбора — безопасный фолбэк
 * (код-блок/сворачиваемый JSON), ошибка одного блока не ломает чат
 * (локальный error boundary).
 */

export const RESULT_TASK_CONTEXT_ERROR = "result-blocks: нет task_id";

export type ResultAction = {
  action_id: string;
  label?: string;
  target_item?: string | null;
  decisions: string[];
};

export type ResultBlock = {
  block_id: string;
  type: "table" | "diff" | "chart" | "approval" | "deck";
  version: number;
  rev?: number;
  data: Record<string, unknown>;
  actions?: ResultAction[];
  decisions?: { action_id: string; decision: string; actor: string; at: string; revision: number }[];
  /** фолбэк: блок из заметки не зарегистрирован на сервере */
  unregistered?: boolean;
};

export type ResultBlocksPayload = {
  schema_version: number;
  task_id?: string;
  blocks: ResultBlock[];
};

const DECISION_LABELS: Record<string, string> = {
  approve: "Утвердить",
  reject: "Отклонить",
};

/** Валидация payload (зеркало server/result_blocks.parse_payload). */
export function parseResultBlocksPayload(
  json: string,
): ResultBlocksPayload | null {
  try {
    const p = JSON.parse(json) as ResultBlocksPayload;
    if (!p || typeof p !== "object" || Array.isArray(p)) return null;
    if (p.schema_version !== 1) return null;
    if (!Array.isArray(p.blocks) || !p.blocks.length) return null;
    const ok = p.blocks.every((b) => {
      if (!b || typeof b !== "object" || Array.isArray(b)) return false;
      if (typeof b.block_id !== "string" || !/^[A-Za-z0-9_.-]{1,128}$/.test(b.block_id)) return false;
      if (!["table", "diff", "chart", "approval", "deck"].includes(b.type)) return false;
      if (typeof b.version !== "number") return false;
      if (!b.data || typeof b.data !== "object" || Array.isArray(b.data)) return false;
      if (b.actions !== undefined && !Array.isArray(b.actions)) return false;
      return true;
    });
    return ok ? p : null;
  } catch {
    return null;
  }
}

async function callApi(url: string, body?: unknown): Promise<Response> {
  return fetch(url, {
    method: body === undefined ? "GET" : "POST",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

/** Таблица: сортировка кликом по заголовку, фильтр, копирование TSV,
 *  пагинация по 50 строк. */
export function ResultTable({ block }: { block: ResultBlock }): JSX.Element {
  const head = (block.data.head as string[]) || [];
  const rows = (block.data.rows as string[][]) || [];
  const [sortCol, setSortCol] = React.useState<number | null>(null);
  const [sortAsc, setSortAsc] = React.useState(true);
  const [filter, setFilter] = React.useState("");
  const [page, setPage] = React.useState(0);
  const [copied, setCopied] = React.useState(false);
  const PAGE = 50;

  const filtered = React.useMemo(() => {
    const f = filter.trim().toLowerCase();
    if (!f) return rows;
    return rows.filter((r) => r.some((c) => (c || "").toLowerCase().includes(f)));
  }, [rows, filter]);

  const sorted = React.useMemo(() => {
    if (sortCol === null) return filtered;
    const arr = [...filtered];
    arr.sort((a, b) => {
      const va = a[sortCol] ?? "";
      const vb = b[sortCol] ?? "";
      const na = Number(va);
      const nb = Number(vb);
      const numeric = va !== "" && vb !== "" && !Number.isNaN(na) && !Number.isNaN(nb);
      const cmp = numeric ? na - nb : va.localeCompare(vb, "ru");
      return sortAsc ? cmp : -cmp;
    });
    return arr;
  }, [filtered, sortCol, sortAsc]);

  const pages = Math.max(1, Math.ceil(sorted.length / PAGE));
  const cur = Math.min(page, pages - 1);
  const visible = sorted.slice(cur * PAGE, cur * PAGE + PAGE);

  const copy = async () => {
    const tsv = [head.join("\t"), ...sorted.map((r) => r.join("\t"))].join("\n");
    try {
      await navigator.clipboard.writeText(tsv);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard недоступен — молча */
    }
  };

  if (!head.length) return <ResultFallback block={block} reason="table: нет head" />;

  return (
    <div className="my-1 rounded-lg border border-edge overflow-hidden" data-testid="result-table">
      <div className="flex items-center gap-2 bg-panel-2 px-2 py-1 text-[0.75rem] text-muted">
        <span>Таблица · {sorted.length}{filter && ` из ${rows.length}`}</span>
        <input
          value={filter}
          onChange={(e) => { setFilter(e.target.value); setPage(0); }}
          placeholder="фильтр…"
          aria-label="Фильтр по таблице"
          className="ml-auto w-32 rounded border border-edge bg-surface px-1.5 py-0.5 text-[0.75rem] text-text"
        />
        <button onClick={copy} className="rounded border border-edge px-1.5 py-0.5
          hover:text-text" title="Скопировать таблицу (TSV)">
          {copied ? "✓" : "⧉"}
        </button>
      </div>
      <div className="overflow-x-auto max-w-full">
        <table className="w-full text-[0.8125rem] border-collapse">
          <thead>
            <tr className="bg-panel-2/60">
              {head.map((h, j) => (
                <th key={j} aria-sort={sortCol === j ? (sortAsc ? "ascending" : "descending") : "none"}>
                  <button
                    className="px-2 py-1 text-left font-medium w-full hover:text-accent"
                    onClick={() => {
                      if (sortCol === j) setSortAsc(!sortAsc);
                      else { setSortCol(j); setSortAsc(true); }
                    }}
                    title="Сортировать"
                  >
                    {h}{sortCol === j ? (sortAsc ? " ▲" : " ▼") : ""}
                  </button>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {visible.map((r, j) => (
              <tr key={cur * PAGE + j} className={(cur * PAGE + j) % 2 ? "bg-panel" : ""}>
                {head.map((_, m) => (
                  <td key={m} className="px-2 py-1 border-b border-edge align-top break-words">
                    {r[m] ?? ""}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {pages > 1 && (
        <div className="flex items-center gap-2 bg-panel-2 px-2 py-1 text-[0.75rem] text-muted">
          <button disabled={cur === 0} onClick={() => setPage(cur - 1)}
            className="rounded border border-edge px-1.5 disabled:opacity-40">‹</button>
          <span>{cur + 1} / {pages}</span>
          <button disabled={cur >= pages - 1} onClick={() => setPage(cur + 1)}
            className="rounded border border-edge px-1.5 disabled:opacity-40">›</button>
        </div>
      )}
    </div>
  );
}

/** Diff: read-only просмотр unified diff, окраска +/-/@@, без исполнения. */
export function ResultDiff({ block }: { block: ResultBlock }): JSX.Element {
  const text = String(block.data.text ?? "");
  if (!text) return <ResultFallback block={block} reason="diff: пусто" />;
  return (
    <div className="my-1 rounded-lg border border-edge overflow-hidden" data-testid="result-diff">
      <div className="bg-panel-2 px-2 py-1 text-[0.75rem] text-muted">Diff · без исполнения</div>
      <pre className="overflow-x-auto max-h-96 overflow-y-auto p-2 text-[0.75rem] leading-snug">
        {text.split("\n").map((ln, i) => (
          <div key={i} className={
            ln.startsWith("+") && !ln.startsWith("+++") ? "text-ok bg-ok/5"
              : ln.startsWith("-") && !ln.startsWith("---") ? "text-bad bg-bad/5"
                : ln.startsWith("@@") ? "text-accent-2" : ""
          }>
            {ln || "\u00A0"}
          </div>
        ))}
      </pre>
    </div>
  );
}

/** Chart: SVG-бары (без внешних библиотек). */
export function ResultChart({ block }: { block: ResultBlock }): JSX.Element {
  const labels = (block.data.labels as string[]) || [];
  const values = (block.data.values as number[]) || [];
  if (!labels.length || labels.length !== values.length)
    return <ResultFallback block={block} reason="chart: labels/values" />;
  const max = Math.max(...values.map((v) => Math.abs(v))) || 1;
  const unit = String(block.data.unit || "");
  return (
    <div className="my-1 rounded-lg border border-edge p-2" data-testid="result-chart">
      {labels.map((lb, i) => (
        <div key={i} className="flex items-center gap-2 text-[0.75rem] mb-1">
          <span className="w-24 shrink-0 truncate text-muted text-right" title={lb}>{lb}</span>
          <div className="flex-1 h-3.5 rounded bg-panel-2 overflow-hidden">
            <div className="h-full rounded bg-accent"
              style={{ width: `${(Math.abs(values[i]) / max) * 100}%` }} />
          </div>
          <span className="tabular-nums w-16 shrink-0">
            {values[i]}{unit && ` ${unit}`}
          </span>
        </div>
      ))}
    </div>
  );
}

/** Approval: кнопки решений по каждому пункту; POST на сервер, ревизия
 *  проверяется backend, 409 → авто-перечтение актуальной версии. */
export function ResultApproval({ block, taskId, onBlockUpdated }: {
  block: ResultBlock; taskId: string; onBlockUpdated: (b: ResultBlock) => void;
}): JSX.Element {
  const items = (block.data.items as { id: string; text: string }[]) || [];
  const [pending, setPending] = React.useState<string | null>(null);
  const [error, setError] = React.useState<string | null>(null);

  const byAction = new Map<string, string>();
  for (const d of block.decisions || []) byAction.set(d.action_id, d.decision);

  const decide = async (action: ResultAction, decision: string) => {
    setPending(action.action_id);
    setError(null);
    try {
      const res = await callApi(
        `/api/tasks/${encodeURIComponent(taskId)}/results/blocks/${encodeURIComponent(block.block_id)}/actions/${encodeURIComponent(action.action_id)}`,
        { decision, actor: "owner", expected_revision: block.rev ?? 1 },
      );
      if (res.status === 409) {
        // устаревшая ревизия: перечитать актуальную версию блока
        const list = await callApi(
          `/api/tasks/${encodeURIComponent(taskId)}/results/structured`);
        if (list.ok) {
          const doc = await list.json() as { blocks?: ResultBlock[] };
          const fresh = (doc.blocks || []).find((b) => b.block_id === block.block_id);
          if (fresh) { onBlockUpdated(fresh); return; }
        }
        setError("блок изменился — обновите страницу");
        return;
      }
      if (!res.ok) {
        setError(`ошибка ${res.status}`);
        return;
      }
      const data = await res.json() as { block?: ResultBlock };
      if (data.block) onBlockUpdated(data.block);
    } catch (e) {
      setError("нет связи с сервером: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setPending(null);
    }
  };

  if (!items.length) return <ResultFallback block={block} reason="approval: нет items" />;

  return (
    <div className="my-1 rounded-lg border border-edge p-2 space-y-1.5" data-testid="result-approval">
      <div className="text-[0.8125rem] font-medium">
        {String(block.data.title || "Требуется утверждение")}
      </div>
      {items.map((it) => {
        const action = (block.actions || []).find((a) => a.target_item === it.id)
          || (block.actions || [])[0];
        if (!action) return (
          <div key={it.id} className="text-[0.8125rem] text-muted border-b border-edge pb-1">
            {it.text} <span className="text-[0.7rem]">— действий не задано</span>
          </div>
        );
        const cur = byAction.get(action.action_id);
        return (
          <div key={it.id} className="flex items-center gap-2 text-[0.8125rem] border-b border-edge pb-1.5">
            <span className="min-w-0 flex-1 break-words">{it.text}</span>
            {(action.decisions || []).map((dec) => (
              <button
                key={dec}
                disabled={pending === action.action_id}
                onClick={() => decide(action, dec)}
                className={
                  "rounded border px-2 py-0.5 text-[0.75rem] whitespace-nowrap " +
                  (cur === dec
                    ? dec === "approve" ? "border-ok bg-ok/15 text-ok"
                      : "border-bad bg-bad/15 text-bad"
                    : "border-edge hover:border-accent hover:text-accent")
                }
                aria-pressed={cur === dec}
                title={`Решение: ${DECISION_LABELS[dec] || dec}`}
              >
                {DECISION_LABELS[dec] || dec}
              </button>
            ))}
          </div>
        );
      })}
      {pending && <div className="text-[0.75rem] text-muted">сохраняем…</div>}
      {error && <div className="text-[0.75rem] text-bad" role="alert">{error}</div>}
    </div>
  );
}

/** Фолбэк для неизвестного типа/версии/данных: свернуто, без исполнения. */
export function ResultFallback({ block, reason }: { block: ResultBlock; reason?: string }): JSX.Element {
  return (
    <details className="my-1 rounded-lg border border-warn/40 bg-panel-2/50 p-2 text-[0.8125rem]">
      <summary className="cursor-pointer text-muted">
        ⚠️ Блок «{block.block_id}» — {block.type || "неизвестный тип"}{reason ? `: ${reason}` : " неизвестной версии"} (показать данные)
      </summary>
      <pre className="mt-1 overflow-x-auto text-[0.75rem]">
        <code>{JSON.stringify(block, null, 2)}</code>
      </pre>
    </details>
  );
}

/** Error boundary: ошибка одного блока не ломает весь диалог. */
class BlockBoundary extends React.Component<
  { children: React.ReactNode; blockId: string },
  { failed: boolean }
> {
  constructor(props: { children: React.ReactNode; blockId: string }) {
    super(props);
    this.state = { failed: false };
  }
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    if (this.state.failed) {
      return (
        <div className="my-1 rounded-lg border border-bad/40 bg-panel-2/50 p-2 text-[0.8125rem] text-muted">
          ⚠️ Блок «{this.props.blockId}» не отрисовался — данные не потеряны, чат продолжается.
        </div>
      );
    }
    return this.props.children;
  }
}

/** Кнопки approval не действуют без task_id (компонент вне панели задачи). */
function hasTaskId(p: ResultBlocksPayload): p is ResultBlocksPayload & { task_id: string } {
  return typeof p.task_id === "string" && !!p.task_id.trim();
}

export default function ResultBlocks({ json }: { json: string }): JSX.Element {
  const [serverBlocks, setServerBlocks] = React.useState<Record<string, ResultBlock> | null>(null);
  const payload = React.useMemo(() => parseResultBlocksPayload(json), [json]);

  React.useEffect(() => {
    let alive = true;
    if (!payload || !hasTaskId(payload)) return;
    callApi(`/api/tasks/${encodeURIComponent(payload.task_id)}/results/structured`)
      .then((r) => (r.ok ? r.json() : null))
      .then((doc: { blocks?: ResultBlock[] } | null) => {
        if (!alive || !doc?.blocks) return;
        const map: Record<string, ResultBlock> = {};
        for (const b of doc.blocks) map[b.block_id] = b;
        setServerBlocks(map);
      })
      .catch(() => { /* фолбэк на inline-данные */ });
    return () => { alive = false; };
  }, [payload]);

  if (!payload) {
    return <CodeBlock lang="json" code={json} />;
  }

  const updateBlock = (b: ResultBlock) =>
    setServerBlocks((prev) => ({ ...(prev || {}), [b.block_id]: b }));

  return (
    <div className="space-y-2">
      {payload.blocks.map((b) => {
        const server = serverBlocks?.[b.block_id];
        const block: ResultBlock = server || { ...b, unregistered: !serverBlocks };
        const taskId = payload.task_id || "";
        return (
          <BlockBoundary key={b.block_id} blockId={b.block_id}>
            {block.type === "table" ? <ResultTable block={block} />
              : block.type === "diff" ? <ResultDiff block={block} />
                : block.type === "chart" ? <ResultChart block={block} />
                  : block.type === "deck" ? <DeckBlock block={block} />
                    : block.type === "approval" && taskId ? (
                    <ResultApproval block={block} taskId={taskId} onBlockUpdated={updateBlock} />
                  ) : (
                    <ResultFallback block={block} />
                  )}
          </BlockBoundary>
        );
      })}
      {serverBlocks === null && payload.task_id && (
        <div className="text-[0.7rem] text-muted">синхронизация с сервером…</div>
      )}
    </div>
  );
}
