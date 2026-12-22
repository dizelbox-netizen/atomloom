import { taskPause } from "../taskPause";
import { memo } from "react";
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";
import { fmtMskShort } from "../utils";
import { Icon } from "../ui/Icon";
import { STATUS_STYLE } from "../ui/status";
import { shortTaskNo } from "./TaskCard";

/** Компактная строка списка задач (T967, фаза 4: представление }Список{ —
 * основное, ориентированное на быстрое сканирование). Одна строка = одна
 * задача: статус-точка, номер, название, исполнитель, бейджи, время.
 * Режимы }Группы{ и }Карточки{ остаются рядом. */

const runnerLabel: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
  "gpt-oss": "GPT-OSS",
};

export function taskListTitle(task: Task, reviewTitle?: string) {
  const original = (task.title || task.text || "").trim() || "(без названия)";
  const label = task.review_of && /^независимое кросс-агентное ревью/i.test(original)
    ? `Ревью ${shortTaskNo(task.review_of)}${reviewTitle ? " · " + reviewTitle : ""}` : original;
  return label.replaceAll("&gt;", ">").replaceAll("&lt;", "<").replaceAll("&amp;", "&");
}

function TaskListRowBase({
  task,
  reviewTitle,
  selected,
  unread,
  subsDone,
  onSelect,
  onCancel,
  favorite,
  onToggleFavorite,
  compact,
  dense,
}: {
  task: Task;
  reviewTitle?: string;
  selected: boolean;
  unread?: boolean;
  subsDone?: number;
  onSelect: (id: string) => void;
  onCancel?: (id: string) => void;
  /** Избранное (T3530): звезда в строке; не задан toggle — звезда только индикатор. */
  favorite?: boolean;
  onToggleFavorite?: (id: string) => void;
  compact?: boolean;
  /** Плотность списка (T967, фаза D5): compact — меньше вертикальных отступов. */
  dense?: boolean;
}) {
  const st = STATUS_STYLE[task.status] ?? STATUS_STYLE.open;
  const dead = task.dead_lettered ? STATUS_STYLE.blocked : st;
  const agent = task.assignee || (task.executor?.provider ? task.executor.provider : "");
  const original = (task.title || task.text || "").trim() || "(без названия)";
  const title = taskListTitle(task, reviewTitle);
  const notesCount = task.notes_count ?? (task.notes ?? []).length;
  const subTotal = (task.children ?? []).length;
  const subDone = Math.min(subsDone ?? 0, subTotal);
  const cancellable =
    Boolean(onCancel) &&
    task.status !== "done" &&
    task.status !== "dropped" &&
    task.status !== "archived";
  const pause = taskPause(task);
  const status = task.status === "blocked" ? "приостановлена"
    : task.status === "waits_owner" ? "ждёт ответа"
    : task.status === "beta" ? "Бета"
    : task.status === "in_progress" && agent ? (runnerLabel[agent.split("#")[0]] ?? agent.split("#")[0])
    : unread ? "новое" : STATUS_LABEL[task.status];
  return (
    <div className={`task-row group ${dense ? "is-dense" : ""}`} data-selected={selected}>
      <button type="button" className="task-open" onClick={() => onSelect(task.id)}
        aria-current={selected ? "true" : undefined}>
        <span className="task-number" title={task.id}>{shortTaskNo(task.id)}</span>
        <span className="task-subject" title={original}>{title}
          {pause && <span className="block truncate text-xs text-warn" title={pause}>{pause}</span>}
        </span>
        <span className="task-counts">
          {subTotal > 0 && <span title={`Подзадачи · готово ${subDone} из ${subTotal}`}>{subDone}/{subTotal}</span>}
          {notesCount > 0 && !compact && (
            <span className="inline-flex items-center gap-1" title="Уточнения"><Icon name="note" size={13} />{notesCount}</span>
          )}
        </span>
        <span className={`task-status ${dead.chip}`} title={STATUS_LABEL[task.status]}>
          <span aria-hidden="true" className={`h-1.5 w-1.5 shrink-0 rounded-full ${dead.dot}`} />
          <span className="truncate">{status}</span>
        </span>
        <span className="task-time" title={task.updated || task.created}>
          {fmtMskShort(task.updated || task.created)}
        </span>
      </button>
      <div className="task-actions">
      {onToggleFavorite ? (
        <button
          onClick={(e) => {
            e.stopPropagation();
            onToggleFavorite(task.id);
          }}
          title={favorite ? "Убрать из избранного" : "В избранное"}
          aria-label={favorite ? `Убрать ${task.id} из избранного` : `Добавить ${task.id} в избранное`}
          aria-pressed={favorite}
          className={
            "shrink-0 h-7 w-6 rounded text-base leading-none transition-opacity " +
            (favorite
              ? "text-amber-300"
              : "text-muted opacity-0 group-hover:opacity-100 focus-visible:opacity-100 hover:text-accent-2")
          }
        >
          {favorite ? "★" : "☆"}
        </button>
      ) : (
        favorite && (
          <span className="shrink-0 text-[0.75rem] text-amber-300" title="В избранном">
            ★
          </span>
        )
      )}
      {cancellable && (
        <button
          onClick={(e) => {
            e.stopPropagation();
            onCancel?.(task.id);
          }}
          title="Отменить задачу"
          aria-label="Отменить задачу"
          className="shrink-0 h-6 w-6 rounded border border-rose-500/30 bg-surface/85 text-rose-300 text-[0.6875rem] leading-none opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
        >
          ✕
        </button>
      )}
      </div>
    </div>
  );
}

export default memo(TaskListRowBase);
