import { taskPause } from "../taskPause";
import type { Task } from "../types";
import Markdown from "./Markdown";

export default function TaskBlockerNotice({ task, hasQuestions, busy, onAnswer, onExplain, onResume }: {
  task: Pick<Task, "status" | "result">;
  hasQuestions: boolean;
  busy: boolean;
  onAnswer: () => void;
  onExplain: () => void;
  onResume: () => void;
}) {
  if (task.status !== "blocked" && task.status !== "waits_owner"
      && !(task.status === "review" && hasQuestions)) return null;
  return (
    <section aria-label="Причина остановки и следующий шаг"
      className="mt-2 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-xs space-y-2">
      <p className="font-medium text-amber-300">
        {hasQuestions ? "Нужен ваш ответ" : task.status === "waits_owner"
          ? "Ожидается ваше действие" : taskPause(task) || "Выполнение приостановлено"}
      </p>
      {hasQuestions ? (
        <>
          <p>Исполнитель оставил вопросы. Ответьте на них, чтобы продолжить задачу.</p>
          <button type="button" onClick={onAnswer} className="rounded-md border border-edge px-2.5 py-1.5 hover:bg-panel-2">
            Ответить на вопросы
          </button>
        </>
      ) : (
        <>
          <div className="max-h-32 overflow-y-auto break-words">
            <Markdown text={task.result?.trim() || "Исполнитель не сообщил причину остановки."} />
          </div>
          <p className="text-muted">
            {task.status === "waits_owner"
              ? "Ответ можно написать сообщением ниже. Если непонятно, что требуется, запросите пояснение."
              : "Если причина устранена, верните задачу в очередь. Если непонятно, что делать, запросите пояснение."}
          </p>
          <div className="flex flex-wrap gap-2">
            <button type="button" disabled={busy} onClick={onExplain}
              className="rounded-md border border-edge px-2.5 py-1.5 hover:bg-panel-2 disabled:opacity-40">
              Уточнить у исполнителя
            </button>
            <button type="button" disabled={busy} onClick={onResume}
              className="rounded-md border border-edge px-2.5 py-1.5 hover:bg-panel-2 disabled:opacity-40">
              Вернуть в очередь
            </button>
          </div>
        </>
      )}
    </section>
  );
}
