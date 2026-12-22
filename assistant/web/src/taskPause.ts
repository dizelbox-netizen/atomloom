import type { Task } from "./types";

/** Older workers reported these technical stops as free text. */
export function taskPause(task: Pick<Task,"status"|"result">) {
  if (task.status !== "blocked") return "";
  const result = task.result?.trim() ?? "";
  if (/^Lease истекал \d+ раз/i.test(result))
    return "Исполнитель несколько раз не подтвердил, что продолжает работу";
  if (/^(Останов по guardrail. )?сводк[ау] продолжения/i.test(result))
    return "Не удалось проверить предыдущие действия агента";
  if (/^Слишком много неудачных попыток/i.test(result))
    return "Исчерпан лимит попыток";
  return "";
}
