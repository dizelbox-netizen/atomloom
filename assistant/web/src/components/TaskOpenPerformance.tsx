import { useEffect, useState } from "react";
import { getTaskOpenRecorder, TASK_OPEN_LIMIT, TASK_OPEN_SLOW_MS, taskOpenSummary,
  type TaskOpenSample } from "../taskOpenMetrics";

const sourceLabel = { list: "Список", search: "Поиск", navigation: "Навигация", created: "После создания", direct: "Прямая ссылка" };
const outcomeLabel = { pending: "Не завершено", error: "Ошибка, можно повторить", opened: "Открыто",
  cancelled: "Отменено", failed: "Ошибка", abandoned: "Страница закрыта" };
const duration = (ms: number | null) => ms == null ? "—" : ms >= 60_000 ? `${(ms / 60_000).toFixed(1)} мин` : `${(ms / 1000).toFixed(2)} с`;

export default function TaskOpenPerformance({ onOpenTask }: { onOpenTask?: (id: string) => void }) {
  const recorder = getTaskOpenRecorder();
  const [rows, setRows] = useState<TaskOpenSample[]>(() => recorder.snapshot());
  useEffect(() => {
    const update = () => setRows(recorder.snapshot());
    const unsubscribe = recorder.subscribe(update);
    const timer = window.setInterval(update, 1000);
    return () => { unsubscribe(); window.clearInterval(timer); };
  }, [recorder]);
  const slow = rows.filter((row) => row.wallMs >= TASK_OPEN_SLOW_MS).slice(-10).reverse();
  const count = (predicate: (row: TaskOpenSample) => boolean) => rows.filter(predicate).length;
  return (
    <section aria-label="Скорость открытия задач" className="rounded-xl border border-edge bg-panel-2/30 p-3 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">Скорость открытия задач</h3>
        <button type="button" onClick={() => recorder.clear()} className="text-xs text-accent-2 hover:underline">Очистить историю замеров</button>
      </div>
      <p className="text-xs text-muted">От открытия до первого кадра с содержимым карточки, включая повторы.
        Статистика ниже — только для вкладки, видимой всё время. Фон и неподтверждённая видимость считаются отдельно.</p>
      <div className="overflow-x-auto">
        <table className="open-times w-full text-xs text-left">
          <thead><tr className="text-muted"><th>Открытие</th><th>Замеров</th><th>Медиана</th><th>P95</th><th>Максимум</th></tr></thead>
          <tbody>{(["click", "direct", "created"] as const).map((kind) => {
            const summary = taskOpenSummary(rows, kind);
            return <tr key={kind}><th className="py-1.5 font-medium">{kind === "click" ? "Клики и навигация" : kind === "direct" ? "Прямые ссылки" : "После создания"}</th>
              <td data-label="Замеров">{summary.count}</td><td data-label="Медиана">{duration(summary.p50)}</td>
              <td data-label="P95">{duration(summary.p95)}</td><td data-label="Максимум">{duration(summary.max)}</td></tr>;
          })}</tbody>
        </table>
      </div>
      <p className="text-xs text-muted">Всего {rows.length} из последних {TASK_OPEN_LIMIT} открытий · с фоном {count((r) => r.visibility === "background")}
        {" · "}видимость не подтверждена {count((r) => r.visibility === "unknown")}
        {" · "}отменено {count((r) => r.outcome === "cancelled" || r.outcome === "abandoned")}
        {" · "}с ошибкой {count((r) => r.outcome === "failed" || r.outcome === "error")}
        {" · "}не завершено {count((r) => r.outcome === "pending" || r.outcome === "error")}</p>
      <div>
        <h4 className="text-xs font-medium mb-1">Последние открытия дольше 1 секунды</h4>
        {slow.length ? <ul className="space-y-1 text-xs">{slow.map((row) => <li key={row.id} className="flex flex-wrap gap-x-2 gap-y-0.5">
          <button type="button" className="font-mono text-accent-2 hover:underline" onClick={() => onOpenTask?.(row.taskId)}>{row.taskId}</button>
          <span>{duration(row.wallMs)} · {sourceLabel[row.source]} · {outcomeLabel[row.outcome]}</span>
          {row.visibility !== "foreground" && <span className="text-muted">видимое время {duration(row.visibleMs)} · {row.visibility === "background" ? "был фон" : "ранняя видимость неизвестна"}</span>}
          {row.retries > 0 && <span className="text-muted">повторов {row.retries}</span>}
          <time className="text-muted" dateTime={new Date(row.updatedAt).toISOString()}>{new Date(row.updatedAt).toLocaleTimeString("ru-RU")}</time>
        </li>)}</ul> : <p className="text-xs text-muted">Медленных открытий пока нет.</p>}
      </div>
      <p className="text-xs text-muted">Замеры хранятся только в этом браузере. Прямая ссылка считается от начала загрузки страницы.
        «После создания» начинается после сохранения нового задания.
        Журнал, стоимость и вложения могут догружаться позже. P95 показывает, за какое время завершились 95% открытий в строке.</p>
      {!recorder.persistent && <p className="text-xs text-amber-300">Браузер не разрешил сохранить историю. Доступны замеры текущей сессии.</p>}
    </section>
  );
}
