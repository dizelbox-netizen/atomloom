import { useEffect, useState } from "react";
import { getTaskRouting, type TaskRoutingDecision } from "../api";

const MODE_LABEL: Record<string, string> = {
  router: "роутер активен",
  canary: "canary-доля задач",
  shadow: "shadow — совет, поведение не меняет",
  off: "роутер выключен",
};

/** Почему выбрана модель (T1500, промпт 26/30): последнее RouteDecision
 * задачи — режим, reason выбора и отсеянные кандидаты. Штатные состояния:
 * загрузка, отсутствие записи (404 — блок не рисуется), ошибка загрузки. */
export default function RoutingExplain({ taskId }: { taskId: string }) {
  const [dec, setDec] = useState<TaskRoutingDecision | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [details, setDetails] = useState(false);

  useEffect(() => {
    let closed = false;
    setLoading(true);
    setError(null);
    setDetails(false);
    getTaskRouting(taskId)
      .then((d) => {
        if (!closed) setDec(d);
      })
      .catch((e) => {
        if (closed) return;
        setDec(null);
        setError(e instanceof Error ? e.message : "Не удалось загрузить решение");
      })
      .finally(() => {
        if (!closed) setLoading(false);
      });
    return () => {
      closed = true;
    };
  }, [taskId]);

  if (loading) {
    return (
      <div className="rounded-md border border-edge bg-panel-2 px-2.5 py-1.5 text-[0.75rem] text-muted">
        🧭 Почему выбрана модель: загрузка…
      </div>
    );
  }
  // Нет записи — штатно (модель для задачи не вызывалась): блок не рисуем.
  if (error && /нет записи|404/.test(error)) return null;
  if (error || !dec) {
    return (
      <div
        className="rounded-md border border-edge bg-panel-2 px-2.5 py-1.5 text-[0.75rem] text-warn"
        role="alert"
      >
        🧭 Почему выбрана модель: ошибка загрузки ({error ?? "нет данных"})
      </div>
    );
  }
  const passed = dec.candidates.filter((c) => c.score !== null);
  const blocked = dec.candidates.filter((c) => c.score === null);
  return (
    <div className="rounded-md border border-edge bg-panel-2 px-2.5 py-1.5 text-[0.75rem] leading-relaxed">
      <div className="font-medium text-text break-words">
        🧭 Почему выбрана модель:
        {dec.selected ? (
          <span>
            {dec.selected.provider}/{dec.selected.model}
          </span>
        ) : (
          <span className="text-warn">допустимых кандидатов нет</span>
        )}
        {dec.mode ? ` · ${MODE_LABEL[dec.mode] ?? dec.mode}` : ""}
      </div>
      <div className="mt-0.5 text-muted break-words">{dec.reason}</div>
      {blocked.length > 0 && (
        <div className="mt-1">
          <button
            onClick={() => setDetails((v) => !v)}
            className="text-muted hover:text-text underline decoration-dotted"
          >
            Отсеяно фильтрами: {blocked.length} — показать/скрыть
          </button>
          {details && (
            <ul className="mt-1 ml-3 list-disc text-muted">
              {blocked.map((c) => (
                <li key={c.provider + "/" + c.model}>
                  <span>{c.provider}/{c.model}</span> — {(c.blocked ?? [c.reason ?? ""]).join("; ")}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {passed.length > 1 && (
        <div className="mt-0.5 text-muted">
          Допустимые кандидаты: {passed.map((c) => c.provider).join(", ")}
        </div>
      )}
    </div>
  );
}
