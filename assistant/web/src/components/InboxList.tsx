import { useRef, type ReactNode } from "react";
import type { InboxItem } from "../api";
import { fmtMskShort } from "../utils";
import {
  PURPOSE, CLASS_LABEL, DEFAULT_FILTERS, SOURCE_LABEL, STATUS, itemTitle, senderLabel, unescapeCz,
  type InboxFilters, type inboxView,
} from "./inboxView";

type View = ReturnType<typeof inboxView>;

const paths = {
  email: "M3 5h18v14H3z M3 6l9 7 9-7",
  chatzone: "M21 12a9 9 0 0 1-13 8l-5 1 1.5-5A9 9 0 1 1 21 12Z M8 10h8M8 14h5",
  calendar: "M3 5h18v16H3z M3 10h18M7 3v4M17 3v4M8 14h1M13 14h1M8 17h1",
  jira: "M12 2 22 12 12 22 2 12Z M8 12l3 3 5-6",
  inbox: "M3 12l3-8h12l3 8v8H3z M3 12h5l2 3h4l2-3h5",
  refresh: "M20 10a8 8 0 1 0 0 5M20 4v6h-6",
  settings: "M3 7h5m4 0h9M3 17h10m4 0h4M8 5v4h4V5zM13 15v4h4v-4z",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0ZM15 15l6 6",
  back: "M20 12H4m7-7-7 7 7 7",
  down: "m6 9 6 6 6-6",
};

export function InboxIcon({ name, size = 16 }: { name: string; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
      strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="shrink-0">
      <path d={paths[name as keyof typeof paths] || paths.inbox} />
    </svg>
  );
}

export function Filters({ filters, view, compact, hasData, onChange }: {
  filters: InboxFilters;
  view: View;
  compact: boolean;
  hasData: boolean;
  onChange: (patch: Partial<InboxFilters>) => void;
}) {
  const statuses = Object.keys(STATUS) as InboxFilters["status"][];
  const sources = ["all", ...view.sources];
  const sourceName = (s: string) => s === "all" ? "Все источники" : SOURCE_LABEL[s] || s;
  const count = (n: number) => hasData ? n : "…";
  const sourceCount = (s: string) => !hasData ? "…" : s === "all"
    ? [...view.sourceCounts.values()].reduce((a, b) => a + b, 0) : view.sourceCounts.get(s) || 0;
  const changed = Object.keys(DEFAULT_FILTERS).some(key =>
    filters[key as keyof InboxFilters] !== DEFAULT_FILTERS[key as keyof InboxFilters]);
  const selects = (
    <>
      {filters.source === "chatzone" && (
        <select aria-label="Сообщения Чатзона" value={filters.chat ?? "all"}
          onChange={e => onChange({ chat: e.target.value as InboxFilters["chat"] })}>
          <option value="all">Весь Чатзон</option>
          <option value="direct">Директ</option>
          <option value="mentions">Мои упоминания</option>
        </select>
      )}
      <select aria-label="Область" value={filters.scope}
        onChange={e => onChange({ scope: e.target.value as InboxFilters["scope"] })}>
        <option value="all">{compact ? "Область" : "Все области"}</option>
        <option value="work">Работа</option>
        <option value="personal">Личное</option>
      </select>
      <select aria-label="Что нужно сделать" value={filters.purpose ?? "all"}
        onChange={e => onChange({ purpose: e.target.value as InboxFilters["purpose"] })}>
        <option value="all">Все типы</option>
        {Object.entries(PURPOSE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
      </select>
      <select aria-label="Категория" value={filters.category}
        onChange={e => onChange({ category: e.target.value as InboxFilters["category"] })}>
        <option value="all">{compact ? "Категория" : "Все категории"}</option>
        {Object.entries(CLASS_LABEL).map(([id, label]) =>
          <option key={id} value={id}>{label}</option>)}
      </select>
    </>
  );
  const reset = changed && (
    <button className="shrink-0 px-1 py-1 text-accent-2 hover:underline" onClick={() => onChange(DEFAULT_FILTERS)}>
      Сбросить фильтры
    </button>
  );
  return (
    <section aria-label="Фильтры" className="shrink-0 border-b border-edge bg-panel text-xs">
      {compact ? (
        <div className="inbox-filters-grid grid gap-2 px-3 pb-2.5">
          <select aria-label="Показать" value={filters.status}
            onChange={e => onChange({ status: e.target.value as InboxFilters["status"] })}>
            {statuses.map(s => <option key={s} value={s}>{STATUS[s]} ({count(view.counts[s])})</option>)}
          </select>
          <select aria-label="Источник" value={filters.source} onChange={e => onChange({ source: e.target.value })}>
            {sources.map(s => <option key={s} value={s}>{s === "all" ? "Источник" : sourceName(s)} ({sourceCount(s)})</option>)}
          </select>
          {selects}
          {reset}
        </div>
      ) : (
        <>
          <div role="group" aria-label="Статус" className="flex flex-wrap items-center gap-x-5 border-b border-edge px-5">
            {statuses.map(status => (
              <button key={status} aria-label={STATUS[status] + " " + count(view.counts[status])} aria-pressed={filters.status === status} onClick={() => onChange({ status })}
                className={`-mb-px flex items-center gap-2 border-b-2 py-2.5 text-sm font-medium transition-colors ${filters.status === status
                  ? "border-accent text-accent-2" : "border-transparent text-muted hover:text-text"}`}>
                {STATUS[status]}
                <span className={`rounded-md px-1.5 text-xs tabular-nums ${filters.status === status ? "bg-accent/15" : "bg-panel-2"}`}>
                  {count(view.counts[status])}
                </span>
              </button>
            ))}
            <div className="ml-auto">{reset}</div>
          </div>
          <div className="flex flex-wrap items-center gap-2 px-4 py-2">
            <div role="group" aria-label="Источник" className="flex flex-wrap gap-1">
              {sources.map(source => (
                <button key={source} aria-label={sourceName(source) + " " + sourceCount(source)} aria-pressed={filters.source === source} onClick={() => onChange({ source })}
                  className={`flex items-center gap-1.5 rounded-lg border px-2 py-1.5 font-medium transition-colors ${filters.source === source
                    ? "border-accent/40 bg-accent/10 text-accent-2" : "border-transparent text-muted hover:bg-panel-2 hover:text-text"}`}>
                  {source !== "all" && <InboxIcon name={source} size={15} />}
                  {sourceName(source)}
                  <span className="tabular-nums">{sourceCount(source)}</span>
                </button>
              ))}
            </div>
            <div className="ml-auto flex flex-wrap gap-2">{selects}</div>
          </div>
        </>
      )}
    </section>
  );
}

export function PickBox({ label, items, picked, toggle }: {
  label: string;
  items: InboxItem[];
  picked: Set<string>;
  toggle: (items: InboxItem[]) => void;
}) {
  const count = items.reduce((n, item) => n + Number(picked.has(item.item_id)), 0);
  return (
    <input type="checkbox" aria-label={label} title={label} checked={items.length > 0 && count === items.length}
      disabled={!items.length} ref={el => { if (el) el.indeterminate = count > 0 && count < items.length; }}
      onChange={() => toggle(items)} className="size-4 shrink-0 cursor-pointer accent-accent focus-visible:ring-2 focus-visible:ring-accent-2" />
  );
}

function preview(item: InboxItem) {
  const text = unescapeCz(item.preview || "").replace(/\[([^\]]+)\]\(https?:\/\/[^)]+\)/g, "$1")
    .replace(/<?https?:\/\/\S+>?/g, "").replace(/\s+/g, " ").trim();
  return text === itemTitle(item) ? "" : text;
}

export function InboxList({ view, onThread, picked, activeId, collapsed, toggle, onCollapse, onOpen, children }: {
  view: View & {threads?: Map<string, {key: string; size: number; open: boolean}>};
  onThread?: (key: string) => void;
  picked: Set<string>;
  activeId?: string;
  collapsed: Set<string>;
  toggle: (items: InboxItem[]) => void;
  onCollapse: (source: string) => void;
  onOpen: (item: InboxItem) => void;
  children: ReactNode;
}) {
  const list = useRef<HTMLDivElement>(null);
  return (
    <div ref={list} aria-label="Список входящих" role="region" className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
      {children}
      {view.groups.map(({ source, items }) => {
        const name = SOURCE_LABEL[source] || source;
        const folded = collapsed.has(source);
        return (
          <section key={source} aria-label={name}>
            <div className="sticky top-0 z-10 flex items-center gap-3 border-y border-edge bg-panel-2 px-4 text-xs">
              {!folded && <PickBox label={"Выбрать весь блок " + name}
                items={items.flatMap(item => view.directGroups.get(item.item_id) ?? item)} picked={picked} toggle={toggle} />}
              <button aria-label={(folded ? "Развернуть блок " : "Свернуть блок ") + name} aria-expanded={!folded} onClick={() => onCollapse(source)}
                className="flex flex-1 items-center gap-2 py-2 font-semibold hover:text-accent-2">
                <InboxIcon name={source} size={15} /> {name}
                <span className="font-normal tabular-nums text-muted">{items.length}</span>
                <span className={`ml-auto text-muted ${folded ? "-rotate-90" : ""}`}><InboxIcon name="down" /></span>
              </button>
            </div>
            {!folded && (
              <ul>
                {items.map(item => {
                  const chain = view.threads?.get(item.item_id);
                  const messages = view.directGroups.get(item.item_id);
                  const title = itemTitle(item);
                  const label = messages ? `${senderLabel(item)} · новых сообщений ${messages.length} · ${title}` : title;
                  const active = activeId === item.item_id;
                  const snippet = preview(item);
                  return (
                    <li key={item.item_id}
                      className={`flex items-start gap-3 border-b border-l-[3px] border-b-edge pl-[13px] pr-4 transition-colors ${active
                        ? "border-l-accent bg-accent/10" : "border-l-transparent hover:bg-panel-2/60"}`}>
                      <div className="flex py-3.5"><PickBox label={"Выбрать " + label} items={messages ?? [item]} picked={picked} toggle={toggle} /></div>
                      <button aria-current={active || undefined} aria-label={"Открыть " + label}
                        className="min-w-0 flex-1 scroll-mt-10 py-3 text-left" onClick={() => onOpen(item)}
                        onKeyDown={e => {
                          if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
                          const rows = Array.from(list.current?.querySelectorAll<HTMLButtonElement>("li button[aria-label^=Открыть]") || []);
                          const next = rows[rows.indexOf(e.currentTarget) + (e.key === "ArrowDown" ? 1 : -1)];
                          if (next) { e.preventDefault(); next.focus(); next.click(); }
                        }}>
                        <span className="flex items-center gap-2 text-xs text-muted">
                          <span className={`truncate ${active ? "text-accent-2" : ""}`}>{senderLabel(item)}</span>
                          {messages && <span className="shrink-0 rounded-full bg-accent/15 px-2 py-0.5 font-semibold tabular-nums text-accent-2"
                            title="Новых сообщений">{messages.length}</span>}
                          <time className="ml-auto shrink-0 tabular-nums">{fmtMskShort(item.received_at)}</time>
                        </span>
                        <span className="mt-1 line-clamp-2 text-sm font-semibold [overflow-wrap:anywhere]">{title}</span>
                        {snippet && <span className="mt-1 block truncate text-xs text-muted">{snippet}</span>}
                      </button>
                      {chain && <button className="my-3 rounded-md bg-panel-2 px-2 py-1 text-xs text-accent-2"
                        aria-expanded={chain.open} aria-label={(chain.open ? "Свернуть" : "Раскрыть") + " цепочку · " + chain.size}
                        onClick={() => onThread?.(chain.key)}>{chain.size} {chain.open ? "⌃" : "⌄"}</button>}
                    </li>
                  );
                })}
              </ul>
            )}
          </section>
        );
      })}
    </div>
  );
}
