import { useEffect, useState } from "react";
import {
  controlChiefDayPlan, getChiefDayPlan, saveChiefDayPlan,
  type ChiefArea, type ChiefDayPlan as DayPlan, type ChiefDayPlanAction,
} from "../api";

const button = "rounded-lg border border-edge px-3 py-2 text-sm hover:bg-panel-2 disabled:opacity-50";
const primary = "rounded-lg bg-accent-2/20 px-3 py-2 text-sm font-semibold text-text hover:bg-accent-2/30 disabled:opacity-50";
const labels: Record<string, string> = {
  PLANNED: "В очереди", IN_PROGRESS: "В работе", VERIFYING: "На проверке",
  WAITING_OWNER: "Нужен ваш ответ", NEEDS_CLARIFICATION: "Нужно разобраться", DONE: "Готово",
  CANCELLED: "Отменён", ARCHIVED: "В архиве",
};

function errorText(error: unknown) {
  const message = error instanceof Error ? error.message : String(error);
  try {
    const detail: unknown = JSON.parse(message).detail;
    return typeof detail === "string" ? detail : "Проверьте дату и размер плана.";
  } catch {
    return message;
  }
}

function DayPlanBody({ area, day, onOpenTask }: {
  area: ChiefArea; day: string; onOpenTask: (id: string) => void;
}) {
  const [plan, setPlan] = useState<DayPlan | null>(null);
  const [draft, setDraft] = useState<{ text: string; revision: number } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    async function refresh() {
      try {
        const next = await getChiefDayPlan(area, day);
        if (!cancelled) setPlan((current) => current && current.revision > next.revision ? current : next);
      } catch (err) {
        if (!cancelled) setError(errorText(err));
      }
    }
    void refresh();
    const timer = window.setInterval(() => {
      if (!document.hidden) void refresh();
    }, 5000);
    return () => { cancelled = true; window.clearInterval(timer); };
  }, [area, day]);

  const savedText = plan?.steps.map((step) => step.text).join("\n") || "";
  const text = draft?.text ?? savedText;
  const dirty = text !== savedText;
  const staleDraft = draft !== null && dirty && draft.revision !== plan?.revision;

  async function update(action: ChiefDayPlanAction | "save") {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      const next = action === "save"
        ? await saveChiefDayPlan(area, day, draft?.revision ?? plan.revision, text)
        : await controlChiefDayPlan(area, day, plan.revision, action);
      setPlan((current) => current && current.revision > next.revision ? current : next);
      setDraft(null);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return <>
    {error && <p className="text-sm text-danger" role="alert">{error}</p>}
    {!plan && !error && <p className="text-sm text-muted">Загрузка плана…</p>}
    {plan?.state === "draft" && <>
      <label className="block text-sm" htmlFor="chief-day-plan-text">Пункты плана</label>
      <textarea id="chief-day-plan-text" rows={4} maxLength={32000}
        className="w-full rounded-lg border border-edge bg-panel px-3 py-2 text-sm text-text"
        value={text} disabled={busy} onChange={(event) =>
          setDraft({ text: event.target.value, revision: draft?.revision ?? plan.revision })}
        placeholder={"Сверить цифры в отчёте\nПодготовить сводку по результатам"}
        aria-describedby="chief-day-plan-help" />
      <p id="chief-day-plan-help" className="text-sm text-muted">Один пункт на строку. Управляющий выполняет их сверху вниз.</p>
      <div className="flex flex-wrap gap-2">
        <button className={button} disabled={busy || staleDraft || !dirty || !text.trim()}
          onClick={() => void update("save")}>Сохранить черновик</button>
        {area === "work" && <button className={primary} disabled={busy || dirty || !plan.steps.length}
          onClick={() => void update("start")}>Запустить план</button>}
      </div>
      {staleDraft && <div className="flex flex-wrap items-center gap-2 text-sm">
        <p>Сохранённый план изменился. Скопируйте свои правки перед обновлением.</p>
        <button className={button} onClick={() => { setDraft(null); setError(""); }}>Загрузить сохранённый план</button>
      </div>}
      {area === "personal" && <p className="text-sm text-muted">Личный план можно сохранить как черновик. Для запуска нужен изолированный профиль исполнения.</p>}
    </>}
    {plan && plan.state !== "draft" && <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm" role="status">
          {plan.state === "paused" ? "На паузе. " : ""}
          Выполнено {plan.steps.filter((step) => step.status === "DONE").length} из {plan.steps.length}
        </p>
        {plan.state === "running" && <button className={button} disabled={busy}
          onClick={() => void update("pause")}>Пауза после текущего этапа</button>}
        {plan.state === "paused" && <button className={primary} disabled={busy}
          onClick={() => void update("resume")}>Продолжить план</button>}
      </div>
      <ol className="list-decimal space-y-2 pl-5 text-sm">
        {plan.steps.map(({ text: stepText, status, task_id: taskId }, index) => <li key={index} className="pl-1">
          <div className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span className="min-w-0 break-words">{stepText}</span>
            <span className="text-muted">{taskId ? labels[status] || status : "Ждёт своей очереди"}</span>
          </div>
          {taskId && <button className="text-sm underline" onClick={() => onOpenTask(taskId)}>
            Открыть задачу {taskId}
          </button>}
        </li>)}
      </ol>
    </>}
  </>;
}

export default function ChiefDayPlan({ area, today, onOpenTask }: {
  area: ChiefArea; today: string; onOpenTask: (id: string) => void;
}) {
  const [day, setDay] = useState(today);
  return <section aria-labelledby="chief-day-plan-title" className="space-y-3 rounded-xl border border-edge bg-panel-2/40 p-4">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="font-semibold" id="chief-day-plan-title">План на день</h2>
      <label className="flex items-center gap-2 text-sm">
        Дата плана
        <input type="date" value={day} min="0001-01-01" max="9999-12-31"
          className="rounded-lg border border-edge bg-panel px-2 py-1 text-text"
          onChange={(event) => { if (event.target.value) setDay(event.target.value); }} />
      </label>
    </div>
    <DayPlanBody key={day} area={area} day={day} onOpenTask={onOpenTask} />
  </section>;
}
