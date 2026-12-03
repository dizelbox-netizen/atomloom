import { useCallback, useEffect, useState } from "react";
import {
  AttemptsCompare,
  TaskAttempt,
  TimelineEvent,
  TimelinePage,
  compareTaskAttempts,
  getTaskAttempts,
  getTaskTimeline,
} from "../api";
import { fmtMskHMS } from "../utils";

type KindFilter = "all" | "errors" | "checkpoints" | "attempts";

const KIND_OPTIONS: { value: KindFilter; label: string }[] = [
  { value: "all", label: "Все" },
  { value: "errors", label: "Только ошибки" },
  { value: "checkpoints", label: "Контрольные точки" },
  { value: "attempts", label: "Попытки" },
];

const PAGE_SIZE = 50;

/** Машина времени выполнения (T1498): хроника попыток задачи и их сравнение. */
export default function ExecutionTimeline({ taskId }: { taskId: string }) {
  const [events, setEvents] = useState<TimelineEvent[]>([]);
  const [total, setTotal] = useState(0);
  const [nextCursor, setNextCursor] = useState<number | null>(null);
  const [kind, setKind] = useState<KindFilter>("all");
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});

  const [attempts, setAttempts] = useState<TaskAttempt[]>([]);
  const [left, setLeft] = useState<string>("");
  const [right, setRight] = useState<string>("");
  const [cmp, setCmp] = useState<AttemptsCompare | null>(null);
  const [cmpError, setCmpError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const page = await getTaskTimeline(taskId, 0, PAGE_SIZE, kind);
      setEvents(page.events);
      setTotal(page.total);
      setNextCursor(page.next_cursor ?? null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось загрузить хронику");
    } finally {
      setLoading(false);
    }
  }, [taskId, kind]);

  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    let cancelled = false;
    getTaskAttempts(taskId)
      .then((data) => {
        if (cancelled) return;
        setAttempts(data.attempts);
        if (data.attempts.length >= 2) {
          setLeft(data.attempts[0].attempt_id);
          setRight(data.attempts[data.attempts.length - 1].attempt_id);
        }
      })
      .catch(() => { /* сравнение необязательно для работы хроники */ });
    return () => { cancelled = true; };
  }, [taskId]);

  const loadMore = async () => {
    if (nextCursor === null || loadingMore) return;
    setLoadingMore(true);
    try {
      const page = await getTaskTimeline(taskId, nextCursor, PAGE_SIZE, kind);
      setEvents((prev) => [...prev, ...page.events]);
      setNextCursor(page.next_cursor ?? null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось загрузить продолжение");
    } finally {
      setLoadingMore(false);
    }
  };

  const runCompare = async () => {
    if (!left || !right || left === right) {
      setCmpError("Выберите две разные попытки.");
      setCmp(null);
      return;
    }
    setCmpError(null);
    try {
      setCmp(await compareTaskAttempts(taskId, left, right));
    } catch (e) {
      setCmp(null);
      setCmpError(e instanceof Error ? e.message : "Сравнение не удалось");
    }
  };

  if (loading) {
    return <div className="p-3 text-sm text-muted" role="status">Загрузка хроники…</div>;
  }
  if (error && events.length === 0) {
    return <div className="p-3 text-sm text-warn" role="alert">{error}</div>;
  }
  if (total === 0) {
    return (
      <div className="p-3 text-sm text-muted">
        Хроника пуста: значимых событий выполнения ещё нет.
      </div>
    );
  }

  return (
    <div className="p-3 space-y-3 overflow-y-auto text-sm">
      <div className="flex items-center gap-2 flex-wrap">
        <label htmlFor="timeline-kind" className="text-muted">Фильтр:</label>
        <select id="timeline-kind" value={kind}
          onChange={(e) => setKind(e.target.value as KindFilter)}
          className="border border-edge rounded px-2 py-1 bg-panel">
          {KIND_OPTIONS.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </select>
        <span className="text-muted">Событий: {events.length} из {total}</span>
      </div>

      <ol className="space-y-1" aria-label="Хроника выполнения">
        {events.map((event) => (
          <li key={event.event_id} className="border border-edge rounded px-2 py-1">
            <div className="flex items-baseline gap-2 flex-wrap">
              <span className="text-muted font-mono text-xs shrink-0">{fmtMskHMS(event.at)}</span>
              <span className={(event.type === "GAP" ? "text-warn font-semibold" : "font-medium")}>
                {event.type === "GAP" ? "⚠ Пропуск журнала" : event.type}
              </span>
              {event.attempt_id && (
                <span className="text-muted font-mono text-xs" title="Попытка (run_id)">
                  {event.attempt_id}
                </span>
              )}
              <span className="text-muted text-xs ml-auto">{event.actor}</span>
            </div>
            <div className="text-sm">{event.summary}</div>
            {event.payload && Object.keys(event.payload).length > 0 && (
              <div>
                <button type="button" className="text-xs text-muted underline"
                  aria-expanded={Boolean(expanded[event.event_id])}
                  onClick={() => setExpanded((prev) => ({ ...prev, [event.event_id]: !prev[event.event_id] }))}>
                  {expanded[event.event_id] ? "Скрыть технические данные" : "Технические данные"}
                </button>
                {expanded[event.event_id] && (
                  <pre className="text-xs bg-panel border border-edge rounded p-1 overflow-x-auto mt-1">
                    {JSON.stringify(event.payload, null, 2)}
                  </pre>
                )}
              </div>
            )}
          </li>
        ))}
      </ol>

      {nextCursor !== null && (
        <button type="button" className="border border-edge rounded px-2 py-1"
          onClick={() => { void loadMore(); }} disabled={loadingMore}>
          {loadingMore ? "Загрузка…" : "Показать ещё"}
        </button>
      )}
      {error && events.length > 0 && <p className="text-warn" role="alert">{error}</p>}

      {attempts.length >= 2 && (
        <section className="border-t border-edge pt-2 space-y-2" aria-label="Сравнение попыток">
          <h3 className="font-medium">Сравнение попыток</h3>
          <div className="flex items-center gap-2 flex-wrap">
            <select aria-label="Левая попытка" value={left}
              onChange={(e) => setLeft(e.target.value)}
              className="border border-edge rounded px-2 py-1 bg-panel">
              {attempts.map((a) => (
                <option key={a.attempt_id} value={a.attempt_id}>
                  {a.attempt_id} ({a.agent || "?"})
                </option>
              ))}
            </select>
            <span className="text-muted">против</span>
            <select id="attempts-compare-right" value={right}
              onChange={(e) => setRight(e.target.value)}
              className="border border-edge rounded px-2 py-1 bg-panel">
              {attempts.map((a) => (
                <option key={a.attempt_id} value={a.attempt_id}>
                  {a.attempt_id} ({a.agent || "?"})
                </option>
              ))}
            </select>
            <button type="button" className="border border-edge rounded px-2 py-1"
              onClick={() => { void runCompare(); }}>
              Сравнить
            </button>
          </div>
          {cmpError && <p className="text-warn" role="alert">{cmpError}</p>}
          {cmp && (cmp.same ? (
            <p className="text-muted">Попытки не различаются по наблюдаемым данным.</p>
          ) : (
            <table className="w-full border-collapse">
              <thead>
                <tr className="text-left text-muted">
                  <th className="border-b border-edge py-1 pr-2">Параметр</th>
                  <th className="border-b border-edge py-1 pr-2">{cmp.left.attempt_id}</th>
                  <th className="border-b border-edge py-1">{cmp.right.attempt_id}</th>
                </tr>
              </thead>
              <tbody>
                {cmp.differences.map((d) => (
                  <tr key={d.field}>
                    <td className="border-b border-edge py-1 pr-2">{d.label}</td>
                    <td className="border-b border-edge py-1 pr-2">{formatValue(d.left)}</td>
                    <td className="border-b border-edge py-1">{formatValue(d.right)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ))}
        </section>
      )}
    </div>
  );
}

function formatValue(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}
