import { useState } from "react";
import { setExecutionBudget, type ExecutionBudget, type TaskCost } from "../api";

const fields: [keyof ExecutionBudget, string][] = [
  ["max_llm_calls", "Вызовы модели"], ["max_tool_calls", "Вызовы инструментов"],
  ["max_tokens", "Наблюдаемые токены"], ["timeout_s", "Время, с"],
  ["max_repeated_calls", "Повторы одного вызова"],
];

export default function ExecutionSummary({ cost }: { cost: TaskCost }) {
  const [saved, setSaved] = useState(cost.budget ?? {});
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const totals = cost.execution?.totals;

  const save = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy) return;
    const data = new FormData(event.currentTarget);
    const budget: ExecutionBudget = {};
    for (const [key] of fields) {
      const value = String(data.get(key) ?? "").trim();
      if (!value) continue;
      const limit = Number(value);
      if (!Number.isSafeInteger(limit) || limit < 1) {
        setMessage("Укажите целые положительные лимиты или оставьте поля пустыми.");
        return;
      }
      budget[key] = limit;
    }
    setBusy(true);
    setMessage("");
    try {
      const result = await setExecutionBudget(cost.task_id, budget);
      setSaved(result.budget);
      setMessage("Лимиты сохранены для следующей попытки движка.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Не удалось сохранить лимиты.");
    } finally { setBusy(false); }
  };

  return (
    <section aria-label="Продолжение и лимиты" className="mt-2 space-y-2 border-t border-edge pt-2">
      {cost.recovery && (
        <p className={cost.recovery.pending_count || cost.recovery.error ? "text-warn" : "text-muted"}>
          {cost.recovery.error ? "Состояние продолжения требует сверки."
            : `Действия: подтверждено ${cost.recovery.verified_count}, требуют сверки ${cost.recovery.pending_count}.`}
        </p>
      )}
      {(cost.time.review_s ?? 0) > 0 && <p>Проверка результата: {Math.round(cost.time.review_s!)} с.</p>}
      {(cost.time.unknown_s ?? 0) > 0 && <p className="text-warn">Неопределённая фаза истории: {Math.round(cost.time.unknown_s!)} с.</p>}
      {cost.coverage?.model_time_complete === false && <p className="text-warn">Время моделей известно частично: источники пересекаются или данные неполны.</p>}
      {(cost.execution?.errors?.length ?? 0) > 0 && <p className="text-warn">Данные части попыток утрачены или повреждены. Учёт затрат неполон.</p>}
      {cost.coverage && !cost.coverage.proxy_requests && (
        <p className="text-muted">Нет атрибутированных данных о токенах CLI. Затраты неизвестны.</p>
      )}
      {totals && (cost.execution?.run_count ?? 0) > 0 && (
        <div className="space-y-1">
          <p>Движок: {totals.model_calls ?? 0} вызовов модели, {totals.tool_calls ?? 0} вызовов инструментов.</p>
          <p>Известные токены: вход {totals.input ?? 0}, выход {totals.output ?? 0}.</p>
          {!cost.execution?.usage_known && <p className="text-warn">Токены части вызовов движка неизвестны.</p>}
          <p>Повторных вызовов: {totals.repeated_calls ?? 0}; остановлено повторов: {totals.blocked_repeats ?? 0}.</p>
        </div>
      )}
      <details>
        <summary className="cursor-pointer text-muted">Лимиты встроенного движка</summary>
        <form onSubmit={save} className="mt-2 space-y-2">
          <fieldset disabled={busy || cost.status === "in_progress"} className="grid grid-cols-1 sm:grid-cols-2 gap-2 disabled:opacity-60">
            {fields.map(([key, label]) => (
              <label key={key} className="flex flex-col gap-1">
                <span>{label}</span>
                <input type="number" min={1} step={1} name={key} defaultValue={saved[key] ?? ""}
                  className="rounded-md border border-edge bg-panel px-2 py-1" />
              </label>
            ))}
            <button type="submit" className="rounded-md border border-edge px-2 py-1 text-text">{busy ? "Сохранение…" : "Сохранить лимиты"}</button>
          </fieldset>
          <p className="text-muted">Лимиты меняются между попытками. Пустое поле снимает соответствующий лимит. При остановке план и контрольные точки сохраняются.</p>
          {cost.status === "in_progress" && <p className="text-muted">Дождитесь завершения текущей попытки.</p>}
          {message && <p role="status">{message}</p>}
        </form>
      </details>
    </section>
  );
}
