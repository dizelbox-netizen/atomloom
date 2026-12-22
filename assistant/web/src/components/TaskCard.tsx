import { legacyPlan, previewTitle } from "../approval";
import { memo } from "react";
import type { Task } from "../types";
import { STATUS_LABEL } from "../types";
import { capFirst, fmtMskShort } from "../utils";
import { STATUS_STYLE } from "../ui/status";

/** Палитра схемы по статусу (поручение владельца T527: карточка должна
 *  читаться по цвету с первого взгляда — выполняющиеся оранжевым, ожидающие
 *  голубым, готовые зелёным, проблемные красным):
 *  chip — бейдж, strip — акцент-полоса слева, border/bg — рамка и фон карточки. */
// Единая палитра статусов (Этап 10, T522): раньше карта дублировалась здесь,
// в FilterBar и TaskDetailPanel с расхождениями; теперь источник — ui/status.ts.
const statusColor: Record<string, { chip: string; dot: string; strip: string; border: string; tint: string }> = STATUS_STYLE;
const runnerLabel: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
  "gpt-oss": "GPT-OSS",
};

function fmtShort(iso?: string): string {
  return fmtMskShort(iso);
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
  onCancel,
  favorite,
  onToggleFavorite,
}: {
  task: Task;
  selected: boolean;
  /** Сколько подзадач уже готово (resolved из списка задач в TaskBoard). */
  subsDone?: number;
  /** Задача готова, но пользователь её ещё не открывал. */
  unread?: boolean;
  onSelect: (id: string) => void;
  /** Отмена задачи прямо с карточки (07.11): у любой задачи очереди должна
   *  быть кнопка отмены). Не задана — кнопка не рисуется. */
  onCancel?: (id: string) => void;
  /** Избранное (T3530): звезда в углу карточки. */
  favorite?: boolean;
  onToggleFavorite?: (id: string) => void;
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

  // Проблемные задачи (dead-letter — автоповтор остановлен) всегда красные,
  // независимо от текущего статуса
  const effective = task.dead_lettered ? statusColor.blocked : sc;
  // Отмена показывается у живых задач очереди (решённые/архив не отменяют)
  const cancellable =
    Boolean(onCancel) &&
    task.status !== "done" &&
    task.status !== "dropped" &&
    task.status !== "archived";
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
      className={`group relative w-full text-left rounded-xl overflow-hidden border flex flex-col
        bg-gradient-to-br from-surface/80 to-panel-2/30 transition-all
        ${selected
          ? "border-accent ring-1 ring-accent/30 shadow-lg shadow-accent/5"
          : unread
            ? "border-emerald-400/50 hover:border-emerald-300/70 hover:-translate-y-0.5 hover:shadow-md hover:shadow-black/20"
            : `${effective.border} hover:border-accent-2/50 hover:-translate-y-0.5 hover:shadow-md hover:shadow-black/20 ${
                task.status === "in_progress" ? "shadow-sm shadow-amber-500/10" : ""
              }`}
        ${task.status === "in_progress" && !selected ? "animate-[pulse-soft_3s_ease-in-out_infinite]" : ""}`}
    >
      {/* Кнопки в углу — видны на hover; сама карточка ниже остаётся
          кнопкой открытия, поэтому отмену нельзя вложить в неё (div-обёртка). */}
      {onToggleFavorite && (
        <button
          onClick={(e) => {
            e.stopPropagation();
            onToggleFavorite(task.id);
          }}
          title={favorite ? "Убрать из избранного" : "В избранное"}
          aria-label={favorite ? `Убрать ${task.id} из избранного` : `Добавить ${task.id} в избранное`}
          aria-pressed={favorite}
          className={`absolute top-1.5 z-10 h-6 w-6 rounded-md border text-xs leading-none transition-opacity
            ${favorite
              ? "right-8 border-amber-400/40 bg-surface/85 text-amber-300 opacity-100"
              : "right-8 border-edge bg-surface/85 text-muted opacity-0 hover:text-accent-2 group-hover:opacity-100 focus-visible:opacity-100"}`}
        >
          {favorite ? "★" : "☆"}
        </button>
      )}
      {cancellable && (
        <button
          onClick={(e) => {
            e.stopPropagation();
            onCancel?.(task.id);
          }}
          title={
            task.status === "scheduled"
              ? "Отменить шаблон: экземпляры по расписанию больше не создаются"
              : "Отменить задачу (статус «отменена»)"
          }
          aria-label="Отменить задачу"
          className="absolute top-1.5 right-1.5 z-10 h-6 w-6 rounded-md border border-rose-500/30
            bg-surface/85 text-rose-300 text-xs leading-none opacity-0 transition-opacity
            hover:bg-rose-500/20 group-hover:opacity-100 focus-visible:opacity-100"
        >
          ✕
        </button>
      )}
      {/* Тинт статуса поверх фона + акцент-полоса статуса слева */}
      {effective.tint && (
        <span className={`absolute inset-0 pointer-events-none ${effective.tint}`} aria-hidden="true" />
      )}
      <span
        className={`absolute left-0 top-0 bottom-0 w-1 bg-gradient-to-b ${effective.strip}`}
        aria-hidden="true"
      />
      <div className="p-3 pl-4 flex flex-col flex-1">
        {/* Шапка: статус, мелочи, приоритет */}
        <div className="flex items-center gap-1.5 flex-wrap">
          <span className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-xs font-medium ${effective.chip}`}>
            <span
              className={`h-1.5 w-1.5 rounded-full ${effective.dot} ${
                task.status === "in_progress" ? "animate-pulse" : ""
              }`}
            />
            {legacyPlan(task)?"Только проверка":STATUS_LABEL[task.status]}
            {/* исполнителя здесь не дублируем — ниже есть бейдж «⚡ решает X» (T1038) */}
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
            <span className="text-[0.75rem] text-violet-300" title={`Расписание: ${task.schedule}`}>
              🔁 {task.schedule}
            </span>
          )}
          {(task.kind === "skill" || Boolean(task.skill)) && (
            <span
              className="text-[0.75rem] text-teal-300"
              title="Типизированная задача (скил) — см. Skills"
            >
              🧩 {task.skill || "скил"}
            </span>
          )}
          {task.executor?.provider && (
            <span className="text-[0.75rem] text-muted" title="Исполнитель (подзадача)">
              🤖 {task.executor.provider}/{task.executor.model}
            </span>
          )}
          {task.runner && task.runner !== "any" && task.status !== "in_progress" && (
            <span className="text-[0.75rem] text-accent-2" title="Разрешённый исполнитель очереди">
              только {runnerLabel[task.runner] ?? task.runner}
            </span>
          )}
          {task.dead_lettered && (
            <span className="text-[0.75rem] text-rose-300" title="Автоповтор остановлен после лимита попыток">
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

        {/* Короткое название (T906): автогенерация из описания на сервере,
            до 120 символов; у старых задач без title — прежний текст (клип 200).
            Полное описание — вкладкой «Описание» в панели задачи (14.11). */}
        <div className="mt-1.5 text-[0.9375rem] leading-snug line-clamp-3 text-text">
          {legacyPlan(task) ? previewTitle : clip(task.title ?? task.text)}
        </div>

        {/* Мета-строка: уточнения, вложения, подзадачи */}
        <div className="mt-2 flex items-center gap-2 flex-wrap text-[0.75rem] text-muted">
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
          {/* T527: у дочерней задачи — бейдж родителя (карточка открывает
              подзадачу, там кнопка «↖ Родительская задача» в шапке). */}
          {task.parent && (
            <span
              className="px-1.5 py-0.5 rounded bg-accent-2/10 text-accent-2"
              title={`Дочерняя задача: родитель ${task.parent} — откройте её, в шапке кнопка «↖ Родительская задача»`}
            >
              ↖ {shortTaskNo(task.parent)}
            </span>
          )}
          {task.review_of && (
            <span className="px-1.5 py-0.5 rounded bg-violet-500/10 text-violet-300"
              title={`Ревью результата задачи ${task.review_of}`}>
              Ревью {shortTaskNo(task.review_of)}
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
              <span key={tg} className="px-1.5 py-0.5 rounded bg-edge text-[0.75rem] text-muted">
                #{tg}
              </span>
            ))}
          </div>
        )}

        {/* Нижняя строка: дата слева, номер задачи (T…, T224) справа — прижата к низу
            карточки (mt-auto), чтобы выравнивать по колонке сетки; статус —
            всегда в шапке сверху. Имя агента здесь НЕ повторяется */}
        <div className="mt-auto pt-1.5 border-t border-edge/60 flex items-center justify-between text-[0.75rem] text-muted">
          <span className="tabular-nums" title={`Создана: ${task.created}`}>
            🕘 {fmtShort(task.created)}
          </span>
          <span
            className="shrink-0 px-1.5 py-0.5 rounded-md border text-[0.75rem] font-semibold tabular-nums text-muted"
          >
            {shortTaskNo(task.id)}
          </span>
        </div>
      </div>
    </div>
  );
}

export default memo(TaskCardBase);
