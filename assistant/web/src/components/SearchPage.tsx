import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent, MutableRefObject } from "react";
import { readContext, searchContext, type ContextHit } from "../api";
import { STATUS_LABEL, type Task } from "../types";
import { Icon, type IconName } from "../ui/Icon";
import Markdown from "./Markdown";
import { cleanMd, hl } from "./ContextSidebar";
import { excerpt, groupHits, hitTitle, legacyResults, pageSize, quickTaskHits, sources, terms,
  type Results, type Sort, type Source } from "./searchResults";
import "./search.css";

const labels: Record<string, [IconName, string]> = {
  task: ["tasks", "Задача"], skill: ["skills", "Скил"], knowledge: ["knowledge", "Знания"],
  context: ["digests", "Дайджест"], inbox: ["docs", "Файл"],
};
const date = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" });
const empty: Results = { items: [], counts: {}, next_offset: null };
type Preview = { path: string; text?: string; failed?: boolean };
export type SearchSnapshot = {
  query: string; kind: Source; order: Sort; results: Results;
  expanded: Set<string>; top: number; saved: number; pending?: boolean; localOnly?: boolean;
};

export default function SearchPage({ seed, onOpenTask, onClose, onQuery, tasks, snapshot }: {
  seed: string;
  onOpenTask: (id: string) => void;
  onClose: () => void;
  onQuery?: (query: string) => void;
  tasks?: Task[];
  snapshot?: MutableRefObject<SearchSnapshot | null>;
}) {
  const [saved] = useState(() => {
    const last = snapshot?.current;
    return last && last.query === seed.trim() && Date.now() - last.saved < 60_000 ? last : null;
  });
  const [localOnly, setLocalOnly] = useState(saved?.localOnly ?? false);
  const [query, setQuery] = useState(seed);
  const [kind, setKind] = useState<Source>(saved?.kind ?? "all");
  const [order, setOrder] = useState<Sort>(saved?.order ?? "relevance");
  const [results, setResults] = useState(saved?.results ?? empty);
  const [expanded, setExpanded] = useState(saved?.expanded ?? new Set<string>());
  const [composing, setComposing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const [retry, setRetry] = useState(0);
  const [offset, setOffset] = useState(0);
  const [preview, setPreview] = useState<Preview | null>(null);
  const previewRequest = useRef<AbortController>();
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const flush = useRef<(() => void) | null>(null);
  const legacy = useRef<{ q: string; items: ContextHit[] }>();
  const q = query.trim();
  const restored = useRef(!!saved && !saved.pending);
  const byId = useMemo(() => new Map(tasks?.map(t => [t.id, t])), [tasks]);
  const groups = useMemo(() => groupHits(results.items, q), [results, q]);
  const quick = useMemo(() => tasks && !offset && !composing && (localOnly || busy || error)
    && (kind === "all" || kind === "task") && !groups.length
    ? quickTaskHits(tasks, q, order, localOnly ? 50 : 4) : [],
  [tasks, offset, composing, busy, error, kind, groups, q, order, localOnly]);
  const total = Object.values(results.counts).reduce((sum, n) => sum + n, 0);

  function closePreview() {
    previewRequest.current?.abort();
    setPreview(null);
  }

  function showHit(hit: ContextHit, reload = false) {
    closePreview();
    if (hit.kind === "task" && hit.task_id) {
      if (snapshot) snapshot.current = { query: q, kind, order, results, expanded, localOnly,
        top: list.current?.scrollTop ?? 0, saved: Date.now(), pending: !groups.length };
      onOpenTask(hit.task_id);
      return;
    }
    if (!reload && preview?.path === hit.path) return;
    const controller = new AbortController();
    previewRequest.current = controller;
    setPreview({ path: hit.path });
    readContext(hit.path, controller.signal).then(({ content }) => {
      if (!controller.signal.aborted) setPreview({ path: hit.path, text: content });
    }).catch(() => {
      if (!controller.signal.aborted) setPreview({ path: hit.path, failed: true });
    });
  }

  useLayoutEffect(() => {
    if (saved && list.current) list.current.scrollTop = saved.top;
    if (!saved && !window.matchMedia?.("(pointer: coarse)").matches) input.current?.focus();
  }, [saved]);
  useEffect(() => () => previewRequest.current?.abort(), []);
  useEffect(() => {
    setQuery(seed);
    setOffset(0);
  }, [seed]);

  useEffect(() => {
    if (restored.current && saved?.query === q && saved.kind === kind && saved.order === order && !retry && !offset) return;
    restored.current = false;
    if (composing) return;
    const controller = new AbortController();
    const { signal } = controller;
    setError(false);
    if (!offset) {
      closePreview();
      setExpanded(new Set());
      setResults(empty);
      if (list.current) list.current.scrollTop = 0;
    }
    if (localOnly || q.length < 2) { setBusy(false); return; }
    if (legacy.current?.q === q && !retry) {
      setResults(legacyResults(legacy.current.items, q, kind, order));
      setBusy(false);
      return;
    }
    setBusy(true);
    function run() {
      window.clearTimeout(timer);
      flush.current = null;
      searchContext(q, pageSize, { signal, kind, order, offset }).then(data => {
        if (signal.aborted) return;
        if (Array.isArray(data)) {
          legacy.current = { q, items: data };
          setResults(legacyResults(data, q, kind, order));
        } else {
          legacy.current = undefined;
          setResults(prev => {
            if (!offset) return data;
            const existing = new Set(prev.items.map(hit => hit.path));
            return { ...data, items: [...prev.items, ...data.items.filter(hit => !existing.has(hit.path))] };
          });
        }
      }).catch(() => { if (!signal.aborted) setError(true); })
        .finally(() => { if (!signal.aborted) setBusy(false); });
    }
    const timer = window.setTimeout(run, offset || retry ? 0 : 200);
    flush.current = run;
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      flush.current = null;
    };
  }, [q, kind, order, offset, retry, saved, composing, localOnly]);

  function setSource(next: Source) {
    if (next !== "task") setLocalOnly(false);
    if (next === kind) return;
    setKind(next);
    setOffset(0);
    setRetry(0);
  }

  function change(value: string) {
    setQuery(value);
    setOffset(0);
    setRetry(0);
    onQuery?.(value);
    if (!value && !localOnly) setKind("all");
  }

  function keys(e: KeyboardEvent<HTMLElement>) {
    if (e.nativeEvent.isComposing || composing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (preview) closePreview();
      else if (query) change("");
      else onClose();
      input.current?.focus();
      return;
    }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const rows = Array.from(list.current?.querySelectorAll<HTMLButtonElement>("[data-hit]") ?? []);
    const index = rows.indexOf(e.target as HTMLButtonElement);
    if (e.target !== input.current && index < 0) return;
    e.preventDefault();
    if (e.key === "ArrowUp" && index <= 0) input.current?.focus();
    else rows[index + (e.key === "ArrowDown" ? 1 : -1)]?.focus();
  }

  function result(hit: ContextHit, nested = false) {
    const [icon, label] = labels[hit.kind] ?? labels.inbox;
    const task = hit.task_id ? byId.get(hit.task_id) : null;
    const tokens = terms(hit, q);
    const snippet = excerpt(cleanMd(hit.snippet || ""), hit, tokens);
    const title = hitTitle(hit);
    const open = preview?.path === hit.path;
    const when = hit.updated || task?.updated;
    return <div key={hit.path} className={nested ? "sr-related" : undefined}>
      <button type="button" data-hit={hit.path} className="sr-hit" onClick={() => showHit(hit)}
        aria-expanded={hit.kind === "task" ? undefined : open} title={title}>
        <span className="sr-symbol" data-kind={hit.kind}><Icon name={icon} size={19} /></span>
        <span className="sr-body">
          <span className="sr-meta">
            <span>{label}</span>
            {hit.task_id && <span className="sr-id">{hit.task_id.split("-").at(-1)}</span>}
            {task && <span>{STATUS_LABEL[task.status]}</span>}
            {when && Number.isFinite(Date.parse(when)) && <time dateTime={when}>{date.format(new Date(when))}</time>}
          </span>
          {!nested && <span className="sr-title">{hl(title, tokens)}</span>}
          {snippet && <span className="sr-snippet">{hl(snippet, tokens)}</span>}
        </span>
        <Icon name={hit.kind === "task" ? "go" : open ? "up" : "down"} size={17} />
      </button>
      {open && <div className="sr-preview">
        <div className="sr-path"><span>{hit.path}</span><button onClick={closePreview}>Свернуть</button></div>
        {preview.failed ? <div role="alert">Не удалось открыть файл. <button onClick={() => showHit(hit, true)}>Повторить</button></div>
          : preview.text === undefined ? <p role="status">Открываю файл…</p>
          : <Markdown text={preview.text.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n/, "") || "Файл пуст."} />}
      </div>}
    </div>;
  }

  return <section className="search-view" onKeyDown={keys} aria-label="Поиск">
    <div className="sr-head sr-width">
      <div className="sr-heading">
        <h1>Поиск</h1>
        <label className="flex items-center gap-1.5 text-xs text-muted"><input type="checkbox" checked={localOnly}
          onChange={e => { setLocalOnly(e.target.checked); setKind(e.target.checked ? "task" : "all"); setOffset(0); }} />
          Только загруженные задачи</label>
        <span><kbd>↑</kbd> <kbd>↓</kbd> Выбор <kbd>Enter</kbd> Открыть <kbd>Esc</kbd> Сбросить</span>
      </div>
      <form role="search" className="sr-form" onSubmit={e => {
        e.preventDefault();
        if (composing || q.length < 2) return;
        if (localOnly && quick[0]) { showHit(quick[0]); return; }
        if (flush.current) flush.current();
        else if (!busy) { setOffset(0); setRetry(n => n + 1); }
      }}>
        <Icon name="search" size={21} />
        <input ref={input} className="palette-input" value={query} autoComplete="off"
          onChange={e => composing ? setQuery(e.target.value) : change(e.target.value)}
          onCompositionStart={() => setComposing(true)}
          onCompositionEnd={e => { setComposing(false); change(e.currentTarget.value); }}
          onKeyDown={e => {
            const first = !busy && groups.length ? groups[0][1][0] : quick.find(hit => hit.score === 4);
            if (e.key === "Enter" && !composing && !e.nativeEvent.isComposing && first) {
              e.preventDefault();
              showHit(first);
            }
          }}
          placeholder="Название, номер задачи или фраза"
          aria-label="Поиск по задачам, результатам, контексту и знаниям" />
        {query && <button type="button" className="sr-clear" onClick={() => { change(""); input.current?.focus(); }}
          aria-label="Очистить поиск"><Icon name="close" /></button>}
        <button type="submit" className="app-primary" disabled={q.length < 2 || busy}>Найти</button>
      </form>
      <div className="sr-filters">
        <div role="group" aria-label="Где искать" className="sr-tabs">
          {sources.map(([key, label]) => {
            const count = key === "all" ? total : results.counts[key] || 0;
            return <button key={key} aria-pressed={key === kind} onClick={() => setSource(key)}>{label}{count > 0 && <span>{count}</span>}</button>;
          })}
        </div>
        <select className="sr-source" aria-label="Где искать" value={kind}
          onChange={e => setSource(e.target.value as Source)}>
          {sources.map(([key, label]) => {
            const count = key === "all" ? total : results.counts[key] || 0;
            return <option key={key} value={key}>{label}{count ? " · " + count : ""}</option>;
          })}
        </select>
        <label className="sr-order"><Icon name="sort" size={16} />
          <select aria-label="Сортировка" value={order} onChange={e => {
            setOrder(e.target.value as Sort); setOffset(0); setRetry(0);
          }}>
            <option value="relevance">По точности</option><option value="newest">По дате</option>
          </select>
        </label>
      </div>
    </div>
    <div ref={list} className="sr-list" aria-busy={busy}>
      <div className="sr-width">
        {q.length < 2 && <div className="sr-state">
          <Icon name="search" size={30} />
          <h2>{q ? "Введите ещё один символ" : "Начните набирать запрос"}</h2>
          <p>Можно искать по результатам задач, тексту файлов и заметкам. Выберите раздел, чтобы сузить поиск.</p>
        </div>}
        {localOnly && <p className="sr-message">Быстрый поиск по заголовкам и превью · до 50 разных тем. <button className="text-accent-2" onClick={() => setSource("all")}>Искать в полном тексте и журналах</button></p>}
        {!busy && !error && q.length >= 2 && !groups.length && !quick.length && <div className="sr-state">
          <Icon name="search" size={30} /><h2>Совпадений нет</h2>
          {kind !== "all" ? <button onClick={() => { setKind("all"); setOffset(0); }}>Искать во всех разделах</button>
            : <p>Проверьте написание или оставьте часть слова.</p>}
        </div>}
        {results.limited && <p className="sr-limit">Показаны первые {pageSize} совпадений. Уточните запрос, чтобы сузить список.</p>}
        {groups.length > 0 && <div className="sr-results">
          {groups.map(([key, [first, ...rest]]) => <article key={key}>
            {result(first)}
            {rest.length > 0 && <>
              <button className="sr-more" aria-expanded={expanded.has(key)} onClick={() => setExpanded(prev => {
                const next = new Set(prev);
                if (next.has(key)) next.delete(key); else next.add(key);
                return next;
              })}>
                <Icon name={expanded.has(key) ? "up" : "down"} size={15} />
                {expanded.has(key) ? "Скрыть похожие задачи" : "С таким же названием · " + rest.length}
              </button>
              {expanded.has(key) && rest.map(hit => result(hit, true))}
            </>}
          </article>)}
        </div>}
        {busy && <p className="sr-message" role="status">{quick.length
          ? "Ищем по полному индексу…" : "Ищем совпадения…"}</p>}
        {error && <p role="alert" className="sr-message">Не удалось загрузить результаты. <button onClick={() => setRetry(n => n + 1)}>Повторить</button></p>}
        {quick.length > 0 && <section aria-label="Быстрые совпадения">
          <h2 className="sr-limit">В загруженных задачах</h2>
          <div className="sr-results">
            {quick.map(hit => <article key={hit.path}>{result(hit)}</article>)}
          </div>
        </section>}
        {!busy && !error && results.next_offset != null &&
          <button className="sr-next" onClick={() => setOffset(results.next_offset!)}>Показать ещё</button>}
      </div>
    </div>
  </section>;
}
