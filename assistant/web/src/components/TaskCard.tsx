import { memo } from "react";
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";
import { capFirst, fmtMskShort } from "../utils";

/** Палитра схемы по статусу: chip — бейдж, strip — акцент-полоса слева. */
const statusColor: Record<string, { chip: string; dot: string; strip: string }> = {
  open: { chip: "bg-sky-500/15 text-sky-300", dot: "bg-sky-400", strip: "from-sky-400/80 to-sky-500/40" },
  in_progress: { chip: "bg-amber-500/15 text-amber-300", dot: "bg-amber-400", strip: "from-amber-400/80 to-amber-500/40" },
  blocked: { chip: "bg-rose-500/15 text-rose-300", dot: "bg-rose-400", strip: "from-rose-400/80 to-rose-500/40" },
  done: { chip: "bg-emerald-500/15 text-emerald-300", dot: "bg-emerald-400", strip: "from-emerald-400/80 to-emerald-500/40" },
  dropped: { chip: "bg-slate-500/15 text-slate-400", dot: "bg-slate-400", strip: "from-slate-500/60 to-slate-500/30" },
  scheduled: { chip: "bg-violet-500/15 text-violet-300", dot: "bg-violet-400", strip: "from-violet-400/80 to-violet-500/40" },
  archived: { chip: "bg-zinc-500/15 text-zinc-400", dot: "bg-zinc-500", strip: "from-zinc-500/60 to-zinc-600/30" },
};
const runnerLabel: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
};

function fmtShort(iso?: string): string {
  return fmtMskShort(iso);
}

function prioClass(p: number): string {
  if (p >= 0.8) return "bg-accent/15 text-accent-2 border-accent/30";
  if (p >= 0.5) return "bg-sky-500/15 text-sky-300 border-sky-500/25";
  return "bg-edge/60 text-muted border-edge";
}

/** Короткий номер задачи вида «T224» из id «2026-10-23-T224» (решение
 *  владельца T224: в карточке вместо веса приоритета — номер задачи). */
export function shortTaskNo(id: string): string {
  const m = /T(\d+)$/.exec(id);
  return m ? `T${m[1]}` : id;
}

/** Явный лимит описания задачи в карточке: не более 200 символов (решение
 *  владельца — панель задач не должна растягиваться из-за длинного текста). */
const TEXT_LIMIT = 200;
function clip(text: string): string {
  const t = capFirst(text);
  return t.length > TEXT_LIMIT ? t.slice(0, TEXT_LIMIT).trimEnd() + "…" : t;
}

// memo (T442, второй раунд): WS-событие создаёт новый массив tasks — без
// memo перерисовывались все ~100 видимых карточек на каждый шаг агента
function TaskCardBase({
  task,
  selected,
  subsDone,
  unread,
  onSelect,
}: {
  task: Task;
  selected: boolean;
  /** Сколько подзадач уже готово (resolved из списка задач в TaskBoard). */
  subsDone?: number;
  /** Задача готова, но пользователь её ещё не открывал. */
  unread?: boolean;
  onSelect: (id: string) => void;
}) {
  const sc = statusColor[task.status] ?? statusColor.open;
  const children = task.children ?? [];
  const tags = task.tags ?? [];
  // Лёгкая карточка (T442): счётчик заметок приходит полем, полный notes —
  // только в GET /api/tasks/{id} (детальная панель).
  const notesCount = task.notes_count ?? (task.notes ?? []).length;
  const attCount = (task.attachments ?? []).length;
  const subTotal = children.length;
  const subDone = Math.min(subsDone ?? 0, subTotal);
  const subPct = subTotal > 0 ? Math.round((subDone / subTotal) * 100) : 0;

  return (
    <button
      onClick={() => onSelect(task.id)}
      className={`group relative w-full text-left rounded-xl overflow-hidden border flex flex-col
        bg-gradient-to-br from-surface/80 to-panel-2/30 transition-all
        ${selected
          ? "border-accent ring-1 ring-accent/30 shadow-lg shadow-accent/5"
          : unread
            ? "border-emerald-400/50 hover:border-emerald-300/70 hover:-translate-y-0.5 hover:shadow-md hover:shadow-black/20"
            : "border-edge hover:border-accent-2/50 hover:-translate-y-0.5 hover:shadow-md hover:shadow-black/20"}`}
    >
      {/* Акцент-полоса статуса слева */}
      <span
        className={`absolute left-0 top-0 bottom-0 w-1 bg-gradient-to-b ${sc.strip}`}
        aria-hidden="true"
      />
      <div className="p-3 pl-4 flex flex-col flex-1">
        {/* Шапка: статус, мелочи, приоритет */}
        <div className="flex items-center gap-1.5 flex-wrap">
          <span className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-xs font-medium ${sc.chip}`}>
            <span
              className={`h-1.5 w-1.5 rounded-full ${sc.dot} ${
                task.status === "in_progress" ? "animate-pulse" : ""
              }`}
            />
            {STATUS_LABEL[task.status]}
            {task.status === "in_progress" && task.assignee && (
              <span className="font-semibold">· ⚡ {task.assignee}</span>
            )}
          </span>
          {unread && (
            <span
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-medium bg-emerald-500/15 text-emerald-300 animate-pulse"
              title="Задача готова, но вы её ещё не смотрели"
            >
              <span className="h-1.5 w-1.5 rounded-full bg-emerald-400 shrink-0" />
              не просмотрено
            </span>
          )}
          {task.status === "scheduled" && task.schedule && (
            <span className="text-[11px] text-violet-300" title={`Расписание: ${task.schedule}`}>
              🔁 {task.schedule}
            </span>
          )}
          {(task.kind === "skill" || Boolean(task.skill)) && (
            <span
              className="text-[11px] text-teal-300"
              title="Типизированная задача (скил) — см. Skills"
            >
              🧩 {task.skill || "скил"}
            </span>
          )}
          {task.executor?.provider && (
            <span className="text-[11px] text-muted" title="Исполнитель (подзадача)">
              🤖 {task.executor.provider}/{task.executor.model}
            </span>
          )}
          {task.runner && task.runner !== "any" && task.status !== "in_progress" && (
            <span className="text-[11px] text-accent-2" title="Разрешённый исполнитель очереди">
              только {runnerLabel[task.runner] ?? task.runner}
            </span>
          )}
          {task.dead_lettered && (
            <span className="text-[11px] text-rose-300" title="Автоповтор остановлен после лимита попыток">
              📵 dead-letter
            </span>
          )}
          {task.status === "in_progress" && task.assignee && (
            <span
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-semibold bg-amber-500/20 text-amber-200 border border-amber-400/40 animate-pulse"
              title={`Задачу сейчас решает агент «${task.assignee}»${
                task.lease_until
                  ? ` (аренда до ${fmtShort(task.lease_until)} — продлевается heartbeat)`
                  : ""
              }`}
            >
              ⚡ решает {task.assignee}
            </span>
          )}
        </div>

        {/* Текст задачи: с заглавной буквы, ограничен 200 символами (высота
            карточки фиксирована — длинные описания не растягивают панель) */}
        <div className="mt-1.5 text-[15px] leading-snug line-clamp-3 text-text">
          {clip(task.text)}
        </div>
        {task.score_reason && (
          <div className="mt-1 text-[11px] text-muted line-clamp-1">{task.score_reason}</div>
        )}

        {/* Мета-строка: уточнения, вложения, подзадачи */}
        <div className="mt-2 flex items-center gap-2 flex-wrap text-[11px] text-muted">
          {notesCount > 0 && (
            <span className="px-1.5 py-0.5 rounded bg-sky-500/10 text-sky-300/90" title="Уточнения к задаче">
              💬 {notesCount}
            </span>
          )}
          {attCount > 0 && (
            <span className="px-1.5 py-0.5 rounded bg-panel-2 border border-edge" title="Вложения">
              📎 {attCount}
            </span>
          )}
          {subTotal > 0 && (
            <span
              className="px-1.5 py-0.5 rounded bg-panel-2 border border-edge"
              title={`Подзадачи: готово ${subDone} из ${subTotal}`}
            >
              ⬇ {subDone}/{subTotal}
            </span>
          )}
        </div>

        {/* Мини-прогресс подзадач */}
        {subTotal > 0 && (
          <div className="mt-2 h-1 rounded-full bg-panel-2 overflow-hidden">
            <div
              className={`h-full rounded-full ${sc.dot}`}
              style={{ width: `${subPct}%` }}
            />
          </div>
        )}

        {/* Теги */}
        {tags.length > 0 && (
          <div className="mt-1.5 flex flex-wrap gap-1">
            {tags.map((tg) => (
              <span key={tg} className="px-1.5 py-0.5 rounded bg-edge text-[11px] text-muted">
                #{tg}
              </span>
            ))}
          </div>
        )}

        {/* Нижняя строка: дата слева, номер задачи (T…, T224) справа — прижата к низу
            карточки (mt-auto), чтобы выравнивать по колонке сетки; статус —
            всегда в шапке сверху. Имя агента здесь НЕ повторяется */}
        <div className="mt-auto pt-1.5 border-t border-edge/60 flex items-center justify-between text-[11px] text-muted">
          <span className="tabular-nums" title={`Создана: ${task.created}`}>
            🕘 {fmtShort(task.created)}
          </span>
          <span
            className={`shrink-0 px-1.5 py-0.5 rounded-md border text-[11px] font-semibold tabular-nums ${prioClass(task.priority)}`}
            title={`Задача ${task.id} · вес (приоритет): ${task.priority.toFixed(2)}`}
          >
            {shortTaskNo(task.id)}
          </span>
        </div>
      </div>
    </button>
  );
}

export default memo(TaskCardBase);
