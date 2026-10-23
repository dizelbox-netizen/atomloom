import type { TaskStatus } from "../types";
import { STATUS_LABEL } from "../types";

const ALL: TaskStatus[] = ["open", "in_progress", "blocked", "done", "dropped", "scheduled", "archived"];

/** Цветные точки статусов — палитра, синхронизированная с карточками. */
const DOT: Record<TaskStatus, string> = {
  open: "bg-sky-400",
  in_progress: "bg-amber-400",
  blocked: "bg-rose-400",
  done: "bg-emerald-400",
  dropped: "bg-slate-400",
  scheduled: "bg-violet-400",
  archived: "bg-zinc-500",
};

// MARK 048
export type Filter = "all" | "fresh" | "skills" | "unread" | TaskStatus;

function Chip({
  active,
  onClick,
  dot,
  label,
  count,
}: {
  active: boolean;
  onClick: () => void;
  dot: string;
  label: string;
  count?: number;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      className={`flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs border transition-colors tabular-nums ${
        active
          ? "border-accent bg-accent/15 text-accent-2"
          : "border-edge bg-panel text-muted hover:text-text"
      }`}
    >
      <span className={"h-2 w-2 rounded-full shrink-0 " + dot} />
      <span>{label}</span>
      {count != null && count > 0 && (
        <span className={active ? "text-accent-2/70" : "text-muted/70"}>{count}</span>
      )}
    </button>
  );
}

/** Фильтр: чипы-легенда со статусами, группой «✨ Новые» (готово, но не
 *  просмотрено) и счётчиками задач. */
export default function FilterBar({
  value,
  onChange,
  counts,
}: {
  value: Filter;
  onChange: (v: Filter) => void;
  /** Сколько задач в каждом статусе (для счётчиков на чипах). */
  counts?: Partial<Record<Filter, number>>;
}) {
  return (
    <div className="flex gap-1.5 flex-wrap">
      <Chip
        active={value === "fresh"}
        onClick={() => onChange("fresh")}
        dot="bg-fuchsia-400"
        label="Актуальные"
        count={counts?.fresh}
      />
      <Chip
        active={value === "unread"}
        onClick={() => onChange("unread")}
        dot="bg-emerald-400 animate-pulse"
        label="✨ Новые"
        count={counts?.unread}
      />
      {ALL.map((s) => (
        <Chip
          key={s}
          active={value === s}
          onClick={() => onChange(s)}
          dot={DOT[s]}
          label={STATUS_LABEL[s]}
          count={counts?.[s]}
        />
      ))}
      {/* «Все» намеренно в самом конце — по просьбе владельца (T021) */}
      <Chip
        active={value === "all"}
        onClick={() => onChange("all")}
        dot="bg-text/70"
        label="Все"
        count={counts?.all}
      />
    </div>
  );
}
