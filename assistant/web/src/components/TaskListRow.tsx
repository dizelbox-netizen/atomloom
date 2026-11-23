import { memo } from "react";
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";
import { fmtMskShort } from "../utils";
import { STATUS_STYLE, agentAvatarCls } from "../ui/status";
import { shortTaskNo } from "./TaskCard";

/** Компактная строка списка задач (T967, фаза 4: представление }Список{ —
 * основное, ориентированное на быстрое сканирование). Одна строка = одна
 * задача: статус-точка, номер, название, исполнитель, бейджи, время.
 * Режимы }Группы{ и }Карточки{ остаются рядом. */

const runnerLabel: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
};

function TaskListRowBase({
  task,
  selected,
  unread,
  subsDone,
  onSelect,
  onCancel,
  compact,
  dense,
}: {
  task: Task;
  selected: boolean;
  unread?: boolean;
  subsDone?: number;
  onSelect: (id: string) => void;
  onCancel?: (id: string) => void;
  compact?: boolean;
  /** Плотность списка (T967, фаза D5): compact — меньше вертикальных отступов. */
  dense?: boolean;
}) {
  const st = STATUS_STYLE[task.status] ?? STATUS_STYLE.open;
  const dead = task.dead_lettered ? STATUS_STYLE.blocked : st;
  const agent = task.assignee || (task.executor?.provider ? task.executor.provider : "");
  const title = (task.title ?? task.text ?? "").trim() || "(без названия)";
  const notesCount = task.notes_count ?? (task.notes ?? []).length;
  const subTotal = (task.children ?? []).length;
  const subDone = Math.min(subsDone ?? 0, subTotal);
  const cancellable =
    Boolean(onCancel) &&
    task.status !== "done" &&
    task.status !== "dropped" &&
    task.status !== "archived";
  const doneDim = task.status === "done" || task.status === "dropped";
  const rowCls = [
    "group relative w-full flex items-center gap-2 rounded-lg px-2.5 text-left " + (dense ? "py-0.5" : "py-1.5"),
    "border cursor-pointer transition-colors min-w-0",
    selected
      ? "border-accent bg-accent/10"
      : unread
        ? "border-emerald-400/40 bg-emerald-500/5 hover:bg-emerald-500/10"
        : "border-transparent hover:bg-panel-2/70",
  ].join(" ");
  const titleCls = [
    "flex-1 min-w-0 truncate text-[0.8125rem] leading-tight",
    doneDim ? "text-muted" : "text-text",
    unread ? "font-medium" : "",
  ].join(" ");
  const dotCls = [
    "h-2 w-2 rounded-full shrink-0",
    dead.dot,
    task.status === "in_progress" ? "animate-pulse" : "",
  ].join(" ");
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => onSelect(task.id)}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onSelect(task.id);
        }
      }}
      className={rowCls}
    >
      <span className={dotCls} title={STATUS_LABEL[task.status]} aria-label={STATUS_LABEL[task.status]} />
      <span
        className="shrink-0 w-12 font-mono text-[0.75rem] text-muted tabular-nums"
        title={task.id}
      >
        {shortTaskNo(task.id)}
      </span>
      <span className={titleCls} title={title}>
        {task.status === "in_progress" && agent && (
          <span
            className={"inline-flex items-center mr-1.5 px-1.5 py-0.5 rounded text-[0.75rem] align-middle " + agentAvatarCls(agent)}
            title={"Решает агент «" + agent + "»"}
          >
            {runnerLabel[agent.split("#")[0]] ?? agent.split("#")[0]}
          </span>
        )}
        {title}
      </span>
      {subTotal > 0 && (
        <span
          className="shrink-0 text-[0.75rem] text-muted tabular-nums"
          title={"Подзадачи: готово " + subDone + " из " + subTotal}
        >
          {subDone}/{subTotal}
        </span>
      )}
      {notesCount > 0 && !compact && (
        <span className="shrink-0 text-[0.75rem] text-sky-300/80" title="Уточнений">
          {notesCount}
        </span>
      )}
      {unread && (
        <span
          className="shrink-0 px-1.5 py-0.5 rounded text-[0.75rem] font-medium bg-emerald-500/15 text-emerald-300"
          title="Задача готова, но вы её ещё не смотрели"
        >
          новое
        </span>
      )}
      {task.status === "blocked" && (
        <span
          className="shrink-0 px-1.5 py-0.5 rounded text-[0.75rem] bg-rose-500/10 text-rose-300"
          title="Выполнение приостановлено — причина указана в карточке"
        >
          приостановлена
        </span>
      )}
      {task.status === "waits_owner" && (
        <span className="shrink-0 px-1.5 py-0.5 rounded text-[0.75rem] bg-orange-500/10 text-orange-300"
          title="Ожидается ответ владельца">
          ждёт ответа
        </span>
      )}
      <span className="shrink-0 w-10 text-right text-[0.75rem] text-muted tabular-nums" title={task.updated || task.created}>
        {fmtMskShort(task.updated || task.created)}
      </span>
      {cancellable && (
        <button
          onClick={(e) => {
            e.stopPropagation();
            onCancel?.(task.id);
          }}
          title="Отменить задачу"
          aria-label="Отменить задачу"
          className="shrink-0 h-5 w-5 rounded border border-rose-500/30 bg-surface/85 text-rose-300 text-[0.6875rem] leading-none opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
        >
          ✕
        </button>
      )}
    </div>
  );
}

export default memo(TaskListRowBase);
