/** Проактивный радар событий (промпт 03/30, T1502): очередь сигналов с
 *  фильтрами, здоровье источников (degraded виден явно), действия
 *  «Создать задачу / Отложить / Ложная тревога», статус детекторов. */
import { useCallback, useEffect, useState } from "react";
import {
  RadarSignal,
  RadarStatus,
  createTaskFromRadarSignal,
  dismissRadarSignal,
  getRadarSignals,
  getRadarStatus,
  postRadarDetect,
  snoozeRadarSignal,
} from "../api";
import { fmtMskHM } from "../utils";

const SEVERITY_LABEL: Record<string, string> = {
  informational: "инфо",
  needs_investigation: "нужно проверить",
  urgent: "срочно",
};

const SEVERITY_CLASS: Record<string, string> = {
  informational: "text-muted",
  needs_investigation: "text-amber-500",
  urgent: "text-red-500",
};

const STATUS_LABEL: Record<string, string> = {
  open: "открыт",
  snoozed: "отложен",
  dismissed: "скрыт",
  resolved: "обработан",
};

type SeverityFilter = "" | "informational" | "needs_investigation" | "urgent";
type ShowFilter = "" | "open" | "snoozed" | "resolved" | "dismissed";

export default function RadarPanel({ onClose }: { onClose: () => void }) {
  const [signals, setSignals] = useState<RadarSignal[] | null>(null);
  const [total, setTotal] = useState(0);
  const [status, setStatus] = useState<RadarStatus | null>(null);
  const [severity, setSeverity] = useState<SeverityFilter>("");
  const [show, setShow] = useState<ShowFilter>("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [page, st] = await Promise.all([
        getRadarSignals({
          severity: severity || undefined,
          status: show || undefined,
        }),
        getRadarStatus(),
      ]);
      setSignals(page.items);
      setTotal(page.total);
      setStatus(st);
    } catch (e) {
      setError("Не удалось загрузить радар: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, [severity, show]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const act = async (id: string, fn: () => Promise<unknown>, ok: string) => {
    setBusy(id);
    setNotice("");
    try {
      await fn();
      setNotice(ok);
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const detect = async () => {
    setBusy("detect");
    setNotice("");
    try {
      const r = await postRadarDetect();
      setNotice(r.created.length
        ? `Новых сигналов: ${r.created.length}`
        : "Детекторы отработали: новых сигналов нет");
      await reload();
    } catch (e) {
      setError("Прогон детекторов не удался: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Радар событий</h2>
          <p className="text-xs text-muted">
            Изменения в разрешённых источниках, связанные с делами. Внешних отправок нет.
            {status && ` Источников: ${status.sources.length}, деградировало: ${status.sources.filter((s) => s.degraded).length}.`}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void detect()} disabled={busy === "detect"}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Проверить сейчас
          </button>
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {loading && <p className="text-muted" role="status">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="alert">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{notice}</p>}

        {status && status.sources.length > 0 && (
          <section aria-label="Источники" className="rounded-xl border border-edge bg-panel p-4">
            <h3 className="font-semibold">Источники</h3>
            <ul className="mt-2 space-y-1 text-xs">
              {status.sources.map((s) => (
                <li key={s.source} className="flex items-center gap-2">
                  <span className={s.degraded ? "text-amber-500" : "text-green-600"}>
                    {s.degraded ? "● degraded" : "● ok"}
                  </span>
                  <span className="font-medium">{s.source}</span>
                  <span className="text-muted">
                    последнее событие: {s.last_event_at ? fmtMskHM(s.last_event_at) : "—"}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        )}

        <section aria-label="Фильтры" className="mt-4 flex flex-wrap items-center gap-2 text-xs">
          <select aria-label="Важность" value={severity}
            onChange={(e) => setSeverity(e.target.value as SeverityFilter)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="">Все важности</option>
            <option value="urgent">Срочно</option>
            <option value="needs_investigation">Нужно проверить</option>
            <option value="informational">Инфо</option>
          </select>
          <select aria-label="Показать" value={show}
            onChange={(e) => setShow(e.target.value as ShowFilter)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="">Активные</option>
            <option value="open">Открытые</option>
            <option value="snoozed">Отложенные</option>
            <option value="resolved">Обработанные</option>
            <option value="dismissed">Скрытые (ложные)</option>
          </select>
          {signals && <span className="text-muted">Всего: {total}</span>}
        </section>

        {!loading && signals && signals.length === 0 && (
          <p className="mt-4 text-muted">Сигналов нет — радар молчит.</p>
        )}

        <ul className="mt-3 space-y-3">
          {signals?.map((s) => (
            <li key={s.signal_id} className="rounded-xl border border-edge bg-panel p-4">
              <div className="flex flex-wrap items-baseline gap-2">
                <span className={`text-xs font-semibold ${SEVERITY_CLASS[s.severity] || ""}`}>
                  {SEVERITY_LABEL[s.severity] || s.severity}
                </span>
                <span className="text-xs text-muted">{s.source} · {s.event_type}</span>
                <span className="text-xs text-muted">{fmtMskHM(s.detected_at)}</span>
                {s.count > 1 && (
                  <span className="rounded bg-panel-2 px-1.5 text-xs">×{s.count}</span>
                )}
                <span className="ml-auto text-xs text-muted">{STATUS_LABEL[s.status] || s.status}</span>
              </div>
              <p className="mt-1.5">
                {s.evidence_refs[0] || `${s.event_type}: ${s.subject_ref || s.source}`}
              </p>
              {s.evidence_refs.length > 1 && (
                <details className="mt-1 text-xs text-muted">
                  <summary>Все свидетельства ({s.evidence_refs.length})</summary>
                  <ul className="mt-1 list-disc pl-5">
                    {s.evidence_refs.map((e, i) => <li key={i}>{e}</li>)}
                  </ul>
                </details>
              )}
              {s.task_id && (
                <p className="mt-1 text-xs">Связанная задача: <span className="font-medium">{s.task_id}</span></p>
              )}
              {s.status === "open" && (
                <div className="mt-2 flex flex-wrap gap-2 text-xs">
                  <button disabled={busy === s.signal_id}
                    onClick={() => void act(s.signal_id,
                      () => createTaskFromRadarSignal(s.signal_id),
                      "Задача создана по сигналу")}
                    className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                    Создать задачу
                  </button>
                  <button disabled={busy === s.signal_id}
                    onClick={() => void act(s.signal_id,
                      () => snoozeRadarSignal(s.signal_id, 60),
                      "Сигнал отложен на час")}
                    className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                    Отложить
                  </button>
                  <button disabled={busy === s.signal_id}
                    onClick={() => void act(s.signal_id,
                      () => dismissRadarSignal(s.signal_id, "ложная тревога"),
                      "Помечено ложной тревогой")}
                    className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                    Ложная тревога
                  </button>
                </div>
              )}
            </li>
          ))}
        </ul>

        {status && (
          <section aria-label="Детекторы" className="mt-4 rounded-xl border border-edge bg-panel p-4">
            <h3 className="font-semibold">Детекторы</h3>
            <table className="mt-2 w-full text-xs">
              <thead>
                <tr className="text-left text-muted">
                  <th className="py-1">Источник</th>
                  <th>Сфера</th>
                  <th>Порог</th>
                  <th>Cooldown, с</th>
                  <th>Вкл.</th>
                </tr>
              </thead>
              <tbody>
                {status.detectors.map((d) => (
                  <tr key={`${d.source}:${d.scope}`} className="border-t border-edge">
                    <td className="py-1 font-medium">{d.source}</td>
                    <td>{d.scope}</td>
                    <td>{d.threshold}</td>
                    <td>{d.cooldown_s}</td>
                    <td>{d.enabled ? "да" : "нет"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
      </div>
    </div>
  );
}
