import type { TaskStatus } from "../types";
import { STATUS_LABEL } from "../types";
import { STATUS_STYLE } from "../ui/status";

const ALL: TaskStatus[] = ["open", "in_progress", "review", "blocked", "waits_owner", "beta", "done", "dropped", "scheduled", "archived"];
/** Второй уровень фильтра (T967, п.10.4): отдельные статусы и скилы —
 *  в раскрывающемся меню «Ещё», первый уровень — агрегаты. */
const REST: (TaskStatus | "skills")[] = [...ALL.filter((s) => s !== "waits_owner"), "skills"];

/** Цветные точки статусов — палитра, синхронизированная с карточками. */
// Единая палитра статусов (Этап 10, T522) — источник ui/status.ts.
const DOT: Record<TaskStatus, string> = Object.fromEntries(
  (Object.keys(STATUS_STYLE) as TaskStatus[]).map((s) => [s, STATUS_STYLE[s].dot]),
) as Record<TaskStatus, string>;

// MARK 048
export type Filter = "all" | "fresh" | "skills" | "unread" | "active" | "finished" | TaskStatus;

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
      className={`flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs border transition-colors tabular-nums shrink-0 whitespace-nowrap ${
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

/** Фильтр (T967, п.10.4): первый уровень — быстрое сканирование
 *  (Актуальные / Новые / В работе / Ждёт владельца / Завершённые / Все);
 *  отдельные статусы и скилы — в раскрывающемся меню «Ещё». Все прежние
 *  фильтры доступны.
 *  Уточнение владельца (T967, 14.11 17:12): «Завершённые» — менее
 *  приоритетный статус, чем «Ждёт владельца», поэтому чип ожидания
 *  стоит раньше завершённых. Чипы переносятся на новую строку целиком
 *  (whitespace-nowrap): «скореживания» 17:12 больше нет, а при открытой
 *  задаче (узкий список) горизонтальной прокрутки тоже нет — уточнение
 *  владельца 14.11 17:56. */
export default function FilterBar({
  value,
  onChange,
  counts,
}: {
  value: Filter;
  onChange: (f: Filter) => void;
  counts?: Partial<Record<Filter, number>>;
}) {
  return (
    <div className="flex gap-1.5 items-center flex-wrap">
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
      <Chip
        active={value === "active"}
        onClick={() => onChange("active")}
        dot={STATUS_STYLE.in_progress.dot}
        label="В работе"
        count={counts?.active}
      />
      <Chip
        active={value === "waits_owner"}
        onClick={() => onChange("waits_owner")}
        dot={STATUS_STYLE.waits_owner.dot}
        label="Ждут вашего ответа"
        count={counts?.waits_owner}
      />
      <Chip
        active={value === "finished"}
        onClick={() => onChange("finished")}
        dot={STATUS_STYLE.done.dot}
        label="Завершённые"
        count={counts?.finished}
      />
      <Chip
        active={value === "all"}
        onClick={() => onChange("all")}
        dot="bg-text/70"
        label="Все"
        count={counts?.all}
      />
      <details className="relative">
        <summary
          className="cursor-pointer select-none list-none flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs border border-edge bg-panel text-muted hover:text-text"
          title="Остальные фильтры: отдельные статусы и скилы"
        >
          Ещё ▾
        </summary>
        <div className="absolute right-0 z-20 mt-1 p-1.5 rounded-lg border border-edge bg-panel shadow-pop flex flex-col gap-1 min-w-52 max-h-96 overflow-y-auto">
          {REST.map((s) => (
            <Chip
              key={s}
              active={value === s}
              onClick={() => onChange(s)}
              dot={s === "skills" ? "bg-teal-400" : DOT[s as TaskStatus]}
              label={s === "skills" ? "Скилы" : STATUS_LABEL[s as TaskStatus]}
              count={counts?.[s]}
            />
          ))}
        </div>
      </details>
    </div>
  );
}
