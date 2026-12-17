import { useState } from "react";
import { goalResearch, type Goal, type GoalProgram, type GoalResearch } from "../api";
import { fmtMskShort } from "../utils";

export const defaults: GoalProgram = { months: 12, daily_tasks: 2 };

export function validProgram(p: GoalProgram | null) {
  return !p || (Number.isInteger(p.months) && p.months >= 1 && p.months <= 120 &&
    Number.isInteger(p.daily_tasks) && p.daily_tasks >= 1 && p.daily_tasks <= 20 &&
    (p.monthly_profit == null || (p.monthly_profit > 0 && p.monthly_profit <= 1e12 &&
      Number(p.monthly_profit.toFixed(2)) === p.monthly_profit)));
}

export function ProgramSettings({ value, change, weekly, setWeekly }: {
  value: GoalProgram | null;
  change: (value: GoalProgram | null) => void;
  weekly?: number;
  setWeekly?: (n: number) => void;
}) {
  const field = "mt-1 block w-full min-w-0 rounded-lg border border-edge bg-surface px-2 py-1.5 text-sm";
  return <div className="space-y-2 text-sm">
    <label className="flex items-center gap-2 font-medium">
      <input type="checkbox" checked={!!value} onChange={e => change(e.target.checked ? defaults : null)} />
      Долгосрочная программа
    </label>
    {value && <>
      <p className="text-xs leading-relaxed text-muted">
        После запуска ассистент сам ставит задачи, поручает разработку инструментов и запрашивает независимую проверку.
        Лимиты обновляются автоматически. Сверка каждый месяц, после последней сверки план продлевается.
        Расходы, реальные сделки, публикации и внешние обязательства запрещены.
      </p>
      <div className="grid grid-cols-2 gap-3 text-xs md:grid-cols-4">
        <label>Горизонт, мес.
          <input className={field} type="number" min={1} max={120} value={value.months}
            onChange={e => change({ ...value, months: Number(e.target.value) })} />
        </label>
        <label>Задач за сутки
          <input className={field} type="number" min={1} max={20} value={value.daily_tasks}
            onChange={e => change({ ...value, daily_tasks: Number(e.target.value) })} />
        </label>
        {setWeekly && <label>Задач за 7 дней
          <input className={field} type="number" min={1} max={20} value={weekly}
            onChange={e => setWeekly(Number(e.target.value))} />
        </label>}
        <label className="col-span-2 md:col-span-1">Мин. чистая прибыль, ₽/мес.
          <input className={field} type="number" min={0.01} step={0.01} max={1e12} placeholder="Необязательно"
            value={value.monthly_profit ?? ""}
            onChange={e => change({ ...value, monthly_profit: e.target.value ? Number(e.target.value) : null })} />
        </label>
      </div>
      {!validProgram(value) && <p role="alert" className="text-xs text-bad">Укажите от 1 до 120 месяцев, от 1 до 20 задач в сутки и положительную сумму с точностью до копеек либо оставьте сумму пустой.</p>}
      {value.monthly_profit != null && <p className="text-xs text-muted">Для достижения цели нужна подтверждённая прибыль за последний закрытый месяц.</p>}
      <p className="text-xs text-muted">Лимиты относятся к основным задачам. Ревью идут отдельно. Общие ограничения ассистента сохраняются.</p>
    </>}
  </div>;
}

const money = (n: number) => n.toLocaleString("ru-RU", { maximumFractionDigits: 2 }) + " ₽";
const verdict: Record<string, string> = { supported: "Подтверждено", rejected: "Отклонено", inconclusive: "Данных недостаточно" };
const stage: Record<string, string> = {
  discovery: "Поиск направлений", research: "Исследование", validation: "Проверка",
  tool: "Разработка инструмента", algorithm: "Испытание алгоритма", prototype: "Прототип", sales: "Нужны продажи",
};

function Archive({ id, onOpenTask }: { id: string; onOpenTask?: (id: string) => void }) {
  const [rows, setRows] = useState<GoalResearch[]>([]);
  const [total, setTotal] = useState<number>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function more() {
    setBusy(true);
    try {
      const out = await goalResearch(id, rows.length);
      setRows([...rows, ...out.items]);
      setTotal(out.total);
      setError("");
    } catch { setError("Не удалось прочитать архив исследований."); }
    finally { setBusy(false); }
  }
  return <div className="space-y-2">
    {rows.map(row => <details key={row.task_id} className="rounded-lg border border-edge p-2">
      <summary className="cursor-pointer">{verdict[row.verdict]} · {row.hypothesis}</summary>
      <p className="my-1">{row.finding}</p>
      <p className="text-xs text-muted">Проверил {row.verified_by} · {stage[row.method]}</p>
      {onOpenTask && <button onClick={() => onOpenTask(row.task_id)} className="text-accent">Открыть задачу</button>}
      {row.opportunities.map(o => <p key={o.title} className="mt-1">{o.rejected ? "Отсев" : stage[o.kind]} · {o.title} — {o.reason}</p>)}
      {row.refs.map(ref => <p className="break-all text-xs text-muted" key={ref}>{ref}</p>)}
    </details>)}
    {error && <p role="alert">{error}</p>}
    {(total == null || total > rows.length) && <button disabled={busy} onClick={more} className="text-accent">
      {busy ? "Загружаю…" : rows.length ? "Ещё исследования" : "Открыть архив исследований"}
    </button>}
  </div>;
}

export function ProgramResults({ g, onOpenTask }: { g: Goal; onOpenTask?: (id: string) => void }) {
  const p = g.portfolio;
  const program = g.program;
  if (!program) return null;
  if (!p?.stats) return <p className="mt-2 text-sm">Программа на {program.months} мес. · до {program.daily_tasks} задач в сутки и {g.max_iterations} за 7 дней.</p>;
  const s = p.stats;
  const next = p.roadmap[0];
  const labels = { actual: "Факт", sandbox: "Песочница", backtest: "Бэктест" };
  return <section className="mt-3 space-y-2 rounded-xl border border-edge p-3 text-sm">
    <div className="flex flex-wrap justify-between gap-1">
      <b>{stage[p.method]} · программа на {program.months} мес.</b>
      <span className="text-xs text-muted">За сутки {p.day_used}/{program.daily_tasks} · за 7 дней {p.window_used}/{g.max_iterations}</span>
    </div>
    <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
      {Object.entries({ "Изучено вариантов": s.explored, "Отсеяно": s.discarded, "Проверено гипотез": s.reviewed,
        "Опровергнуто": s.rejected, "Проверено алгоритмов": s.algorithms, "Готово инструментов": s.tools,
        "Прототипов": s.prototypes, "Нужны продажи": s.sales }).map(([k, v]) =>
        <div key={k}><div className="text-base font-semibold tabular-nums">{v ?? 0}</div><div className="text-xs text-muted">{k}</div></div>)}
    </div>
    {program.monthly_profit && <p>Цель по чистой прибыли — {money(program.monthly_profit)} в месяц.</p>}
    {!p.economics.actual && <p className="text-xs text-muted">Фактическая прибыль за закрытый месяц не подтверждена.</p>}
    {(["actual", "sandbox", "backtest"] as const).map(key => {
      const m = p.economics[key];
      return m && <details key={key}>
        <summary className="cursor-pointer">{labels[key]} · {m.month} · чистый результат {money(m.net)}</summary>
        <p>Доход {money(m.revenue)} · расходы {money(m.costs)}</p>
        <p className="break-all text-xs text-muted">{m.ref}</p>
      </details>;
    })}
    {g.search?.global_remaining != null && <p className="text-xs text-muted">Общий остаток для всех целей — {g.search.global_remaining} задач.</p>}
    {next && <p className="text-xs">Следующая сверка {fmtMskShort(next.at)} МСК · {next.objective}</p>}
    <details>
      <summary className="cursor-pointer text-accent">План, инструменты и исследования</summary>
      <div className="mt-2 space-y-2">
        {p.queue.length > 0 && <p>В очереди вариантов — {s.pending}. Ближайшие по ожидаемой отдаче с учётом риска и времени</p>}
        {p.queue.map(i => <div key={i.title}><b>{i.title}</b> · {i.reason}
          {i.gain != null && i.hours != null && <p className="text-xs text-muted">Прогноз {money(i.gain)}/мес. · проверка {i.hours} ч.</p>}
          {i.factor != null && i.factor !== 1 && <p className="text-xs text-muted">
            Поправка моделей к приоритету {Math.round((i.factor - 1) * 100)}%
          </p>}
        </div>)}
        {p.tools.map(t => <p key={t.task_id}>{t.title} · {t.artifact}</p>)}
        {p.summaries.map(m => <p key={m.at}>{fmtMskShort(m.at)} · вариантов {m.opportunities}, проверок {m.reviewed}, отклонено {m.rejected}, алгоритмов {m.algorithms}, инструментов {m.tools}, прототипов {m.prototypes}, нужны продажи {m.sales}</p>)}
        <details><summary className="cursor-pointer">Календарь сверок</summary>
          {p.roadmap.map(r => <p className="mt-1 text-xs" key={r.at}>{fmtMskShort(r.at)} · {r.objective}</p>)}
        </details>
        {!!s.reviewed && <Archive key={s.reviewed} id={g.goal_id} onOpenTask={onOpenTask} />}
      </div>
    </details>
  </section>;
}
