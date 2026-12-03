import { useEffect, useState } from "react";
import Page from "./ui/Page";
import { Badge, EmptyState } from "../ui/primitives";
import {
  getComputeJobs,
  getComputeOperations,
  getComputeStatus,
  type ComputeJob,
  type ComputeOperation,
  type ComputeStatus,
} from "../api";

/**
 * Раздел «Компьютеры» (фича 24, T1521): compute-узлы (воркеры), их слоты и
 * доступные операции, очередь заданий и ошибки. Прогресс показываем только
 * тот, что прислал воркер — фиктивных процентов не рисуем.
 */

const JOB_STATUS_LABELS: Record<ComputeJob["status"], { label: string; tone: "muted" | "accent" | "ok" | "warn" | "bad" }> = {
  queued: { label: "в очереди", tone: "muted" },
  running: { label: "выполняется", tone: "accent" },
  done: { label: "готово", tone: "ok" },
  failed: { label: "ошибка", tone: "bad" },
  cancelled: { label: "отменено", tone: "warn" },
};

const WORK_TYPE_LABELS: Record<string, string> = {
  calc: "вычисления",
  data: "данные",
  build_test: "сборка/тесты",
  browser: "браузер",
  inference: "инференс",
  files: "файлы",
};

function fmtNum(n?: number | null): string {
  return typeof n === "number" ? n.toLocaleString("ru-RU") : "—";
}

export default function ComputePanel({ onClose }: { onClose: () => void }) {
  const [status, setStatus] = useState<ComputeStatus | null>(null);
  const [jobs, setJobs] = useState<ComputeJob[] | null>(null);
  const [operations, setOperations] = useState<Record<string, ComputeOperation> | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let closed = false;
    const load = () =>
      Promise.all([getComputeStatus(), getComputeJobs(20), getComputeOperations()])
        .then(([s, j, o]) => {
          if (closed) return;
          setStatus(s);
          setJobs(j.jobs);
          setOperations(o.operations);
          setError(null);
        })
        .catch((e: unknown) => {
          if (!closed) setError(e instanceof Error ? e.message : String(e));
        });
    load();
    const t = window.setInterval(load, 10_000);
    return () => {
      closed = true;
      clearInterval(t);
    };
  }, []);

  const workers = status?.workers ?? [];
  const online = workers.filter((w) => w.online).length;
  const queue = (status?.jobs_by_status?.queued ?? 0) + (status?.jobs_by_status?.running ?? 0);
  const opNames = Object.keys(operations ?? {}).sort();

  return (
    <Page
      title="Компьютеры"
      icon="💻"
      subtitle="Вычислительные узлы и очередь заданий (compute-кластер)"
      onClose={onClose}
    >
      <div className="mx-auto flex max-w-4xl flex-col gap-6 p-4 sm:p-6">
        {error && (
          <div role="alert" className="rounded-xl border border-red-500/50 bg-red-500/10 p-4 text-sm text-red-500">
            Не удалось загрузить состояние кластера: {error}
          </div>
        )}

        {!error && !status && (
          <div role="status" className="py-12 text-center text-sm text-muted">
            Загружаю состояние кластера…
          </div>
        )}

        {status && (
          <>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div className="rounded-xl border border-edge bg-panel-2/40 p-3">
                <div className="text-xs text-muted">Узлов онлайн</div>
                <div className="text-xl font-semibold tabular-nums">
                  {online} / {workers.length}
                </div>
              </div>
              <div className="rounded-xl border border-edge bg-panel-2/40 p-3">
                <div className="text-xs text-muted">Заданий в работе</div>
                <div className="text-xl font-semibold tabular-nums">{queue}</div>
              </div>
              <div className="rounded-xl border border-edge bg-panel-2/40 p-3">
                <div className="text-xs text-muted">Всего заданий (последние)</div>
                <div className="text-xl font-semibold tabular-nums">{status.jobs_total}</div>
              </div>
              <div className="rounded-xl border border-edge bg-panel-2/40 p-3">
                <div className="text-xs text-muted">Слотов на узел</div>
                <div className="text-xl font-semibold tabular-nums">{status.limits.jobs_per_worker}</div>
              </div>
            </div>

            <section aria-label="Узлы">
              <h3 className="mb-2 text-sm font-semibold">Узлы</h3>
              {workers.length === 0 ? (
                <EmptyState
                  icon="💻"
                  title="Вычислительных узлов нет"
                  hint="Воркер регистрируется сам при запуске (worker/compute_worker.py → POST /api/compute/workers). Локальный MVP работает на loopback этой машины."
                />
              ) : (
                <div className="overflow-hidden rounded-xl border border-edge">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-edge bg-panel-2/60 text-left text-xs text-muted">
                        <th className="px-3 py-2 font-medium">Узел</th>
                        <th className="px-3 py-2 font-medium">ОС / хост</th>
                        <th className="px-3 py-2 font-medium">Операции</th>
                        <th className="px-3 py-2 font-medium">Слоты</th>
                        <th className="px-3 py-2 font-medium">Состояние</th>
                      </tr>
                    </thead>
                    <tbody>
                      {workers.map((w) => (
                        <tr key={w.id} className="border-b border-edge last:border-0">
                          <td className="px-3 py-2 font-medium">{w.id}</td>
                          <td className="px-3 py-2 text-muted">{w.os_name || w.host || "—"}</td>
                          <td className="px-3 py-2 text-muted">
                            {(w.work_types ?? []).map((t) => WORK_TYPE_LABELS[t] ?? t).join(", ") || "—"}
                          </td>
                          <td className="px-3 py-2 tabular-nums">
                            {w.active} / {w.max_jobs}
                          </td>
                          <td className="px-3 py-2">
                            {w.online ? (
                              <Badge tone="ok">на связи</Badge>
                            ) : (
                              <Badge tone="bad">не отвечает</Badge>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            <section>
              <h3 className="mb-2 text-sm font-semibold">Доступные операции</h3>
              {opNames.length === 0 ? (
                <p className="text-sm text-muted">Реестр операций пуст.</p>
              ) : (
                <ul className="flex flex-wrap gap-2">
                  {opNames.map((name) => (
                    <li key={name}>
                      <Badge tone="accent">
                        {name} v{operations?.[name]?.version ?? "?"}
                      </Badge>
                    </li>
                  ))}
                </ul>
              )}
              <p className="mt-2 text-xs leading-relaxed text-muted">
                Выполняются только операции из белого списка; произвольный код
                от моделей не запускается.
              </p>
            </section>

            <section>
              <h3 className="mb-2 text-sm font-semibold">Очередь заданий</h3>
              {jobs === null ? (
                <p role="status" className="text-sm text-muted">Загружаю…</p>
              ) : jobs.length === 0 ? (
                <EmptyState
                  icon="🗒"
                  title="Заданий нет"
                  hint="Задания ставят workflow и агентские инструменты через POST /api/compute/jobs."
                />
              ) : (
                <div className="overflow-hidden rounded-xl border border-edge">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-edge bg-panel-2/60 text-left text-xs text-muted">
                        <th className="px-3 py-2 font-medium">Задание</th>
                        <th className="px-3 py-2 font-medium">Статус</th>
                        <th className="px-3 py-2 font-medium">Узел</th>
                        <th className="px-3 py-2 font-medium">Прогресс</th>
                      </tr>
                    </thead>
                    <tbody>
                      {jobs.map((j) => {
                        const st = JOB_STATUS_LABELS[j.status] ?? { label: j.status, tone: "muted" as const };
                        const op = j.operation ?? j.type;
                        return (
                          <tr key={j.id} className="border-b border-edge last:border-0">
                            <td className="max-w-[16rem] truncate px-3 py-2" title={`${op} · ${j.id}`}>
                              {op}
                            </td>
                            <td className="px-3 py-2">
                              <Badge tone={st.tone}>{st.label}</Badge>
                            </td>
                            <td className="px-3 py-2 text-muted">{j.worker ?? "—"}</td>
                            <td className="max-w-[12rem] truncate px-3 py-2 text-muted">
                              {j.error
                                ? j.error
                                : j.progress?.message
                                  ?? (typeof j.progress?.value === "number"
                                    ? `${Math.round(j.progress.value * 100)}%`
                                    : "—")}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            <section>
              <h3 className="mb-2 text-sm font-semibold">Лимиты</h3>
              <dl className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs sm:grid-cols-3">
                <div>
                  <dt className="text-muted">Payload задания</dt>
                  <dd className="font-semibold tabular-nums">{fmtNum(Math.round((status.limits.payload_max_bytes || 0) / 1024))} КБ</dd>
                </div>
                <div>
                  <dt className="text-muted">Артефакт</dt>
                  <dd className="font-semibold tabular-nums">{fmtNum(Math.round((status.limits.artifact_max_bytes || 0) / (1024 * 1024)))} МБ</dd>
                </div>
                <div>
                  <dt className="text-muted">Протухание узла</dt>
                  <dd className="font-semibold tabular-nums">{fmtNum(status.limits.worker_stale_s)} с</dd>
                </div>
              </dl>
            </section>
          </>
        )}
      </div>
    </Page>
  );
}
