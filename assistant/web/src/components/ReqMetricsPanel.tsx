import { useEffect, useState } from "react";
import { getReqMetrics, type ReqMetricsView } from "../api";

const fmtMs = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(2)} с` : `${ms.toFixed(0)} мс`);
const fmtTotal = (s: number) => (s >= 60 ? `${Math.round(s / 60)} мин` : `${s.toFixed(1)} с`);
const fmtWindow = (s?: number) => (s == null ? "—" : s < 3600 ? `${Math.round(s / 60)} мин` : `${(s / 3600).toFixed(1)} ч`);

export default function ReqMetricsPanel() {
  const [data, setData] = useState<ReqMetricsView | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    let closed = false;
    const load = async () => {
      try {
        const d = await getReqMetrics();
        if (!closed) { setData(d); setErr(""); }
      } catch (e) {
        if (!closed) setErr(e instanceof Error ? e.message : String(e));
      }
    };
    load();
    const timer = window.setInterval(load, 10_000);
    return () => { closed = true; window.clearInterval(timer); };
  }, []);
  const routes = data?.routes ?? [];
  const longPoll = data?.long_poll ?? [];
  return (
    <section aria-label="Метрики запросов" className="rounded-xl border border-edge bg-panel-2/30 p-3 space-y-3" data-testid="diag-reqmetrics">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">Метрики запросов сервера</h3>
        <span className="text-xs text-muted">окно {fmtWindow(data?.window_s)}</span>
      </div>
      {data?.pressure && <div className="space-y-1 text-xs text-muted">
        <p>Поиск · {data.index === "ready" ? "готов" : data.index?.startsWith("warming") ? "обновляется индекс" : "ошибка индекса"} ·
          Нагрузка на ядро {data.pressure.load_per_cpu} · Доступная память {data.pressure.available_mb == null ? "неизвестна" : data.pressure.available_mb + " МБ"}</p>
        {data.pressure.limited && <p className="text-warn">Дополнительные исполнители ограничены. {data.pressure.reasons.join(", ")}.</p>}
        {data.slow?.map(r => <p className="text-warn break-words" key={r.route}>{r.route} · P95 {fmtMs(r.p95_ms)} при цели {fmtMs(r.target_ms)} · запросов {r.count}</p>)}
      </div>}
      {err ? (
        <p className="text-xs text-rose-300">Не удалось загрузить: {err}</p>
      ) : !routes.length && !longPoll.length ? (
        <p className="text-xs text-muted">Запросов пока не было.</p>
      ) : (
        <>
        <div className="overflow-x-auto">
          <table className="w-full text-xs text-left">
            <thead><tr className="text-muted">
              <th>Маршрут</th><th>Запросов</th><th>Ошибок</th><th>Средняя</th><th>P95</th><th>Максимум</th><th>Всего времени</th>
            </tr></thead>
            <tbody>
              {routes.map((r) => (
                <tr key={r.route} className="border-t border-edge/50">
                  <td className="py-1.5 font-mono truncate max-w-[280px]" title={r.route}>{r.route}</td>
                  <td>{r.count}</td>
                  <td className={r.errors ? "text-rose-300" : undefined}>{r.errors}</td>
                  <td>{fmtMs(r.avg_ms)}</td>
                  <td>{fmtMs(r.p95_ms)}</td>
                  <td>{fmtMs(r.max_ms)}</td>
                  <td>{fmtTotal(r.total_s)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {longPoll.length > 0 && (
          <div className="space-y-1">
            <h4 className="text-xs font-semibold text-muted">Long-poll (ожидание в запросе, не работа сервера)</h4>
            <div className="overflow-x-auto">
              <table className="w-full text-xs text-left">
                <thead><tr className="text-muted">
                  <th>Маршрут</th><th>Запросов</th><th>Ошибок</th><th>Средняя</th><th>P95</th><th>Максимум</th><th>Всего ожидания</th>
                </tr></thead>
                <tbody>
                  {longPoll.map((r) => (
                    <tr key={r.route} className="border-t border-edge/50">
                      <td className="py-1.5 font-mono truncate max-w-[280px]" title={r.route}>{r.route}</td>
                      <td>{r.count}</td>
                      <td className={r.errors ? "text-rose-300" : undefined}>{r.errors}</td>
                      <td>{fmtMs(r.avg_ms)}</td>
                      <td>{fmtMs(r.p95_ms)}</td>
                      <td>{fmtMs(r.max_ms)}</td>
                      <td>{fmtTotal(r.total_s)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
        </>
      )}
      <p className="text-xs text-muted">Агрегат с последнего рестарта сервера, в памяти процесса. Топ — по суммарному времени обработки:
        строка наверху отняла больше всего времени у сервера. Long-poll показан отдельно — там соединение просто ждёт.
        Обновление каждые 10 секунд.</p>
    </section>
  );
}
