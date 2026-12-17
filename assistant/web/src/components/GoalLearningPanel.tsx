import { useEffect, useState } from "react";
import { goalLearning, type GoalLearning } from "../api";
import { fmtMskShort } from "../utils";

const stateLabel = {
  active: "Прошла проверку",
  waiting: "Ждёт данных",
  diversity: "Мало разных исходов",
  quarantined: "Не прошла проверку",
};

const count = (n: number) => n.toLocaleString("ru-RU");
const rub = (n: number) => count(Math.round(n)) + " ₽";

function Lab({ data }: { data: NonNullable<GoalLearning["archive"]> }) {
  return <div className="space-y-2 border-t border-edge pt-2">
    <b>Ранее изученная история TraderTip</b>
    <p>Идей {count(data.ideas)} · расчётов {count(data.screens)} · полных со сделками {count(data.counts.complete ?? 0)}.</p>
    <p className="text-xs text-muted">
      Неполных {count(data.counts.incomplete ?? 0)} · без сделок {count(data.counts.no_trades ?? 0)} ·
      не прошли проверку данных {count(data.counts.invalid ?? 0)} · без решения {count(data.counts.unsettled ?? 0)}.
      {" "}Повторы версии и идеи не увеличивают выборку модели.
    </p>
    <p>Из {data.portfolios} портфельных версий для перепроверки выбрано {data.candidates.length}.
      {" "}Плюс на истории не подтверждает доход или допуск к торгам.</p>
    {data.candidates.map(c => <details key={c.trial} className="rounded-lg bg-surface p-2">
      <summary className="cursor-pointer">
        {c.title || c.idea.slice(0, 13)} · закрытых сделок {c.trades} · при удвоенных издержках {rub(c.stress)}
      </summary>
      <p>Сессий {c.sessions} · обычные издержки {rub(c.base)} · наибольшая просадка по дням {rub(c.drawdown)}.</p>
      <p className="break-all text-xs text-muted">Идея {c.idea}<br />Версия {c.version}<br />Расчёт {c.trial}</p>
    </details>)}
    <details>
      <summary className="cursor-pointer text-xs">Отклонённых протоколов в архиве — {data.rejected}</summary>
      {data.reasons.map(r => <p key={r.text} className="break-words text-xs">{r.count} × {r.text}</p>)}
    </details>
    <p className="break-all text-xs text-muted">{data.source} · {fmtMskShort(data.updated)} МСК</p>
  </div>;
}

export default function GoalLearningPanel({ id, revision, enrolled }: { id: string; revision: number; enrolled?: boolean }) {
  const [data, setData] = useState<GoalLearning>();
  const [error, setError] = useState(false);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let cancelled = false;
    const fetchData = () => {
      goalLearning(id).then(v => {
        if (!cancelled) { setData(v); setError(false); }
      }, () => { if (!cancelled) setError(true); });
    };
    fetchData();
    const timer = window.setInterval(() => { if (!document.hidden) fetchData(); }, 300_000);
    return () => { cancelled = true; window.clearInterval(timer); };
  }, [id, revision, retry]);
  if (error) return <p className="mt-3 text-sm">Сводка обучения недоступна.{" "}
    <button className="text-accent" onClick={() => setRetry(n => n + 1)}>Обновить</button></p>;
  if (!data) return null;
  return <details className="mt-3 rounded-xl border border-edge p-3 text-sm">
    <summary className="cursor-pointer font-medium">
      Обучение · прошли проверку {data.applied} из {data.models.length} моделей
      {data.archive && <span className="font-normal text-muted"> · {count(data.archive.ideas)} идей TraderTip</span>}
    </summary>
    <div className="mt-3 space-y-3">
      {Object.values(data.sources).some(s => s.error) &&
        <p role="alert">Обновление прервалось. Показана последняя доступная версия.</p>}
      <p>{enrolled ? `Проверенных отчётов программы — ${data.reports}.` :
        "Для этой цели долгосрочная программа пока не включена. Архив TraderTip обновляется отдельно."}
        {" "}Данные об исполнителях и времени взяты из общей очереди.</p>
      {data.archive && <Lab data={data.archive} />}
      <p className="text-xs text-muted">После 100 примеров модель проходит проверку на более поздних данных.
        Ошибка должна быть как минимум на 2% ниже базовой. Меньше — лучше.</p>
      <ul className="divide-y divide-edge">
        {[...data.models].sort((a, b) => Number(a.state === "waiting") - Number(b.state === "waiting")).map(m => <li key={m.key} className="py-2">
          <div className="flex flex-wrap justify-between gap-x-3">
            <span>{m.name}</span>
            <span className={m.state === "active" ? "text-accent" : "text-muted"}>{stateLabel[m.state]}</span>
          </div>
          <div className="text-xs tabular-nums text-muted">
            Примеров {count(m.samples)}{m.state === "waiting" && " из " + m.minimum}
            {m.validation != null && <> · на проверке {m.validation}</>}
            {m.loss != null && m.baseline != null && <> · {m.metric} {m.loss.toFixed(4)} при базовой ошибке {m.baseline.toFixed(4)}</>}
          </div>
        </li>)}
      </ul>
      <p className="text-xs text-muted">MAE — средняя абсолютная ошибка в единицах показателя.
        Brier — средний квадрат ошибки вероятности. Прогнозы не меняют критерии достижения цели.</p>
    </div>
  </details>;
}
