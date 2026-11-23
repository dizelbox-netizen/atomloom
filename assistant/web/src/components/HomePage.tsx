import { useMemo } from "react";
import type { Task } from "../types";
import { fmtMskShort } from "../utils";
import { STATUS_LABEL } from "../types";
import { STATUS_STYLE, agentAvatarCls } from "../ui/status";
import { Badge, Button } from "../ui/primitives";
import Composer from "./Composer";
import { shortTaskNo } from "./TaskCard";

/**
 * Главная страница «Чем займёмся?» (T967, фаза B2, п.9 мастер-промпта):
 * крупное поле ввода задачи + контекстные действия и полезные сведения
 * (в работе / ждут вас / недавние результаты) — вместо технических
 * параметров. Начать работу за несколько секунд.
 */

function Section({
  title,
  count,
  children,
}: {
  title: string;
  count?: number;
  children: React.ReactNode;
}) {
  return (
    <section aria-label={title} className="min-w-0">
      <h3 className="mb-1.5 flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-muted">
        {title}
        {count != null && count > 0 && (
          <span className="rounded-md border border-edge bg-panel-2/60 px-1.5 tabular-nums">
            {count}
          </span>
        )}
      </h3>
      <div className="space-y-1">{children}</div>
    </section>
  );
}

function TaskMini({
  task,
  onSelect,
  badge,
}: {
  task: Task;
  onSelect: (id: string) => void;
  badge?: React.ReactNode;
}) {
  const st = STATUS_STYLE[task.status] ?? STATUS_STYLE.open;
  const agent = task.assignee || "";
  const title = (task.title ?? task.text ?? "").trim() || "(без названия)";
  return (
    <button
      onClick={() => onSelect(task.id)}
      className="flex w-full min-w-0 items-center gap-2 rounded-lg border border-transparent px-2.5 py-1.5 text-left transition-colors hover:border-edge hover:bg-panel-2/70"
    >
      <span className={`h-2 w-2 shrink-0 rounded-full ${st.dot}`} />
      <span className="w-12 shrink-0 font-mono text-[0.6875rem] tabular-nums text-muted">
        {shortTaskNo(task.id)}
      </span>
      <span className="min-w-0 flex-1 truncate text-[0.8125rem] text-text" title={title}>
        {task.status === "in_progress" && agent && (
          <span
            className={"mr-1.5 inline-flex items-center rounded px-1.5 py-0.5 align-middle text-[0.6875rem] " + agentAvatarCls(agent)}
          >
            {agent.split("#")[0]}
          </span>
        )}
        {title}
      </span>
      {badge}
      <span className="shrink-0 text-[0.6875rem] tabular-nums text-muted">
        {fmtMskShort(task.updated || task.created)}
      </span>
    </button>
  );
}

export default function HomePage({
  tasks,
  onOpenTask,
  onOpenTasks,
  onCreated,
}: {
  tasks: Task[];
  onOpenTask: (id: string) => void;
  onOpenTasks: () => void;
  onCreated: (id: string) => void;
}) {
  const running = useMemo(
    // Под ревью (T1046) тоже «в работе» — цикл ревью ещё идёт.
    () => tasks.filter((t) => t.status === "in_progress" || t.status === "review"),
    [tasks],
  );
  const waiting = useMemo(
    () => tasks.filter((t) => t.status === "waits_owner"),
    [tasks],
  );
  const recentDone = useMemo(
    () =>
      tasks
        .filter((t) => t.status === "done")
        .sort((a, b) =>
          (b.updated || b.created || "").localeCompare(a.updated || a.created || ""),
        )
        .slice(0, 6),
    [tasks],
  );

  return (
    <div className="flex flex-1 flex-col overflow-y-auto">
      <div className="mx-auto flex w-full max-w-3xl flex-1 flex-col justify-center gap-6 px-6 py-10">
        <h2 className="text-balance text-center text-2xl font-semibold tracking-tight">
          Чем займёмся?
        </h2>
        <Composer onCreated={onCreated} />
        <div className="flex flex-wrap items-center justify-center gap-2 text-xs text-muted">
          <Badge tone="accent">Файл — скрепкой в поле ввода</Badge>
          <Badge tone="accent">Скил — 🧩 в композере</Badge>
          <Badge tone="accent">Голос — 🎤 рядом с отправкой</Badge>
        </div>

        {(running.length > 0 || waiting.length > 0 || recentDone.length > 0) && (
          <div className="grid gap-5 rounded-2xl border border-edge bg-panel/60 p-4 sm:grid-cols-2">
            <Section title="В работе" count={running.length}>
              {running.length ? (
                running.slice(0, 4).map((t) => (
                  <TaskMini
                    key={t.id}
                    task={t}
                    onSelect={onOpenTask}
                    badge={
                      <Badge tone="accent">{STATUS_LABEL[t.status]}</Badge>
                    }
                  />
                ))
              ) : (
                <div className="px-2.5 text-xs text-muted">
                  Свободных агентов достаточно — очередь пуста.
                </div>
              )}
            </Section>
            <Section title="Ждут вашего решения" count={waiting.length}>
              {waiting.length ? (
                waiting.slice(0, 4).map((t) => (
                  <TaskMini
                    key={t.id}
                    task={t}
                    onSelect={onOpenTask}
                    badge={<Badge tone="warn">{STATUS_LABEL[t.status]}</Badge>}
                  />
                ))
              ) : (
                <div className="px-2.5 text-xs text-muted">
                  Уточнений, требующих ответа, нет.
                </div>
              )}
            </Section>
            <div className="sm:col-span-2">
              <Section title="Недавние результаты" count={recentDone.length}>
                {recentDone.map((t) => (
                  <TaskMini
                    key={t.id}
                    task={t}
                    onSelect={onOpenTask}
                    badge={<Badge tone="ok">Готово</Badge>}
                  />
                ))}
                {recentDone.length === 0 && (
                  <div className="px-2.5 text-xs text-muted">Пока пусто.</div>
                )}
              </Section>
            </div>
          </div>
        )}

        <div className="flex justify-center">
          <Button variant="ghost" onClick={onOpenTasks}>
            📋 Все задачи
          </Button>
        </div>
      </div>
    </div>
  );
}
