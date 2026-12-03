/** Автопланировщик дня (промпт 14/30, T1510): план «Сегодня» из задач и
 *  ручной доступности. Календарь не подключён — свободные слоты не
 *  выдумываются, встречи вводятся вручную (kind=meeting). План — черновик
 *  до подтверждения; внешние встречи и календарь не меняются никогда. */
import { useCallback, useEffect, useState } from "react";
import {
  acceptDayPlan,
  generateDayPlan,
  getDayPlan,
  patchDayPlan,
  replanDayPlan,
  type DayPlan,
  type DayPlanBlock,
  type DayPlanItem,
} from "../api";
import { todayMskIso } from "../utils";

const PLAN_STATUS_LABEL: Record<DayPlan["status"], string> = {
  draft: "черновик",
  accepted: "принято",
  done: "завершено",
};

const ITEM_STATUS_LABEL: Record<DayPlanItem["status"], string> = {
  planned: "запланировано",
  accepted: "принято",
  done: "сделано",
  skipped: "отложено",
  moved: "перенесено",
};

const ITEM_STATUS_CLS: Record<DayPlanItem["status"], string> = {
  planned: "text-amber-300",
  accepted: "text-emerald-300",
  done: "text-emerald-300",
  skipped: "text-muted line-through",
  moved: "text-sky-300",
};

const BLOCK_KIND_LABEL: Record<DayPlanBlock["kind"], string> = {
  meeting: "встреча",
  focus: "фокус",
  break: "перерыв",
};

function estLabel(it: DayPlanItem) {
  return it.est_lo === it.est_hi
    ? it.est_hi + " мин"
    : it.est_lo + "–" + it.est_hi + " мин";
}

function ItemRow({
  it, onAction, busy,
}: {
  it: DayPlanItem;
  onAction: (item_id: string, action: "move" | "skip" | "complete" | "reopen") => void;
  busy: boolean;
}) {
  const closed = it.status === "done" || it.status === "skipped";
  const badge = "text-[0.7rem] " + ITEM_STATUS_CLS[it.status];
  const mutedTitle = it.status === "skipped" ? "text-muted" : "";
  const icon = it.owner === "owner" ? "👤" : "🤖";
  const slotLabel = it.slot ? "🕒 " + it.slot.start + "–" + it.slot.end : "";
  const hardLabel = it.deadline_kind === "hard" && it.latest
    ? "до " + it.latest + " (жёсткий дедлайн)"
    : "";
  const taskRef = it.linked_task_id ? "задача: " + it.linked_task_id : "";
  return (
    <li className="rounded-lg border border-edge bg-panel-2/40 px-3 py-2">
      <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
        <span aria-hidden>{ icon }</span>
        <span className={ mutedTitle }>{ it.title }</span>
        <span className="text-[0.7rem] text-muted">{ estLabel(it) }</span>
        <span className={ badge }>{ ITEM_STATUS_LABEL[it.status] }</span>
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 text-[0.7rem] text-muted">
        { slotLabel && <span>{ slotLabel }</span> }
        { hardLabel && <span className="text-rose-300">{ hardLabel }</span> }
        { it.deadline_kind === "desirable" && <span>желательно</span> }
        { it.note && <span>{ it.note }</span> }
      </div>
      { !closed && (
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[0.7rem]">
          <button disabled={ busy } onClick={ () => onAction(it.item_id, "complete") }
                  className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
            Готово
          </button>
          <button disabled={ busy } onClick={ () => onAction(it.item_id, "skip") }
                  className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
            Отложить
          </button>
          { taskRef && <span className="text-muted">{ taskRef }</span> }
        </div>
      ) }
    </li>
  );
}

export default function DayPlanPage({ onClose }: { onClose: () => void }) {
  const [plan, setPlan] = useState<DayPlan | null>(null);
  const [phase, setPhase] = useState<"loading" | "ok" | "error">("loading");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [day, setDay] = useState(() => todayMskIso());
  const [blocks, setBlocks] = useState<DayPlanBlock[]>([]);

  const reload = useCallback(async (d: string) => {
    setPhase("loading");
    setError("");
    try {
      const r = await getDayPlan(d);
      setPlan(r.plan);
      setBlocks(r.plan?.availability ?? []);
      setPhase("ok");
    } catch (e) {
      setPhase("error");
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => { void reload(day); }, [reload, day]);

  const doGenerate = async () => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await generateDayPlan(day, "кнопка в вебе");
      setPlan(r.plan);
      setBlocks(r.plan?.availability ?? []);
      setNotice("План собран из активных задач");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const doAccept = async () => {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      const r = await acceptDayPlan(day, plan.revision);
      setPlan(r.plan);
      setNotice("План принят");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const doReplan = async () => {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      const r = await replanDayPlan(day, plan.revision, "перестройка по кнопке");
      setPlan(r.plan);
      setBlocks(r.plan?.availability ?? []);
      setNotice("Оставшиеся пункты пересчитаны");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const itemAction = async (item_id: string, action: "move" | "skip" | "complete" | "reopen") => {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      const r = await patchDayPlan(day, plan.revision, { item: { item_id, action } });
      setPlan(r.plan);
      setBlocks(r.plan?.availability ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const saveBlocks = async () => {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      const r = await patchDayPlan(day, plan.revision, { availability: blocks });
      setPlan(r.plan);
      setBlocks(r.plan?.availability ?? []);
      setNotice("Доступность сохранена, раскладка пересчитана");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const activeItems = plan
    ? plan.items.filter((it) => it.status !== "done" && it.status !== "skipped")
    : [];
  const needsOwner = plan
    ? activeItems.filter((it) => it.owner === "owner")
    : [];
  const load = plan?.load;
  const loadText = load
    ? "задач на " + load.required_min + " мин, доступно " + load.available_min +
      " мин (буфер " + load.buffer_min + " мин)"
    : "";

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <div className="flex items-center gap-2 border-b border-edge px-4 py-2">
        <h2 className="text-sm font-semibold">План дня</h2>
        <input type="date" value={day} onChange={(e) => setDay(e.target.value)}
               className="rounded border border-edge bg-panel px-2 py-0.5 text-xs" />
        <span className="text-[0.7rem] text-muted">
          { plan ? "ревизия " + plan.revision + " · " + PLAN_STATUS_LABEL[plan.status] + " · " + plan.timezone : "" }
        </span>
        <div className="ml-auto flex gap-1.5 text-[0.7rem]">
          <button disabled={ busy } onClick={ doGenerate }
                  className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
            Сформировать
          </button>
          <button disabled={ busy || !plan } onClick={ doReplan }
                  className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
            Перестроить
          </button>
          <button disabled={ busy || !plan || plan.status !== "draft" } onClick={ doAccept }
                  className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
            Принять план
          </button>
        </div>
      </div>
      <div className="flex-1 overflow-auto px-4 py-3 text-sm">
        { phase === "loading" && <p className="text-muted">Загрузка…</p> }
        { phase === "error" && <p className="text-rose-300">Ошибка: { error }</p> }
        { phase === "ok" && !plan && (
          <div>
            <p className="text-muted">Плана на { day } ещё нет.</p>
            <button disabled={ busy } onClick={ doGenerate }
                    className="mt-2 rounded border border-edge px-2 py-1 text-xs hover:bg-panel-2 disabled:opacity-50">
              Сформировать план из активных задач
            </button>
          </div>
        ) }
        { phase === "ok" && plan && (
          <div className="space-y-3">
            { notice && <p className="text-xs text-emerald-300">{ notice }</p> }
            { error && <p className="text-xs text-rose-300">{ error }</p> }
            <section>
              <h3 className="text-xs font-semibold text-muted">Главное сегодня</h3>
              { plan.top_outcomes.length === 0 && <p className="text-xs text-muted">Активных задач нет — главный результат не определён.</p> }
              <ol className="mt-1 list-decimal space-y-1 pl-5">
                { plan.top_outcomes.map((o) => (
                  <li key={ o.item_id }>
                    { o.title }
                    { o.reason ? <span className="text-[0.7rem] text-muted"> — { o.reason }</span> : null }
                  </li>
                )) }
              </ol>
            </section>
            <section>
              <h3 className="text-xs font-semibold text-muted">Нужен ты</h3>
              { needsOwner.length === 0 && !plan.load.overloaded && plan.conflicts.length === 0 && (
                <p className="text-xs text-muted">Решений владельца не требуется.</p>
              ) }
              { plan.load.overloaded && (
                <p className="text-xs text-amber-300">Перегрузка дня: { loadText } — часть задач уйдёт за пределы плана.</p>
              ) }
              <ul className="mt-1 space-y-1.5">
                { needsOwner.map((it) => <ItemRow key={ it.item_id } it={ it } onAction={ itemAction } busy={ busy } />) }
              </ul>
              { plan.conflicts.map((c, i) => (
                <p key={ i } className="text-xs text-rose-300">Конфликт: { c }</p>
              )) }
            </section>
            <section>
              <h3 className="text-xs font-semibold text-muted">Пункты плана</h3>
              { plan.items.length === 0 && <p className="text-xs text-muted">Пусто — задач в плане нет.</p> }
              <ul className="mt-1 space-y-1.5">
                { activeItems.map((it) => (
                  <ItemRow key={ it.item_id } it={ it } onAction={ itemAction } busy={ busy } />
                )) }
              </ul>
            </section>
            <section>
              <h3 className="text-xs font-semibold text-muted">
                Доступность (вручную — календарь не подключён)
              </h3>
              <p className="text-[0.7rem] text-muted">
                Блоки: kind = встреча / фокус / перерыв. Свободные слоты не выдумываются:
                без фокус-блоков раскладки времени не будет.
              </p>
              <ul className="mt-1 space-y-1">
                { blocks.map((b, i) => (
                  <li key={ b.block_id || i } className="flex flex-wrap items-center gap-1.5 text-xs">
                    <input value={ b.start } onChange={ (e) => setBlocks(blocks.map((x, j) => j === i ? { ...x, start: e.target.value } : x)) }
                           className="rounded border border-edge bg-panel px-1.5 py-0.5" aria-label="Начало" />
                    <span>–</span>
                    <input value={ b.end } onChange={ (e) => setBlocks(blocks.map((x, j) => j === i ? { ...x, end: e.target.value } : x)) }
                           className="rounded border border-edge bg-panel px-1.5 py-0.5" aria-label="Конец" />
                    <select value={ b.kind } onChange={ (e) => setBlocks(blocks.map((x, j) => j === i ? { ...x, kind: e.target.value as DayPlanBlock["kind"] } : x)) }
                            className="rounded border border-edge bg-panel px-1.5 py-0.5" aria-label="Тип блока">
                      <option value="meeting">встреча</option>
                      <option value="focus">фокус</option>
                      <option value="break">перерыв</option>
                    </select>
                    <input value={ b.label ?? "" } onChange={ (e) => setBlocks(blocks.map((x, j) => j === i ? { ...x, label: e.target.value } : x)) }
                           placeholder="Название" className="rounded border border-edge bg-panel px-1.5 py-0.5" aria-label="Название блока" />
                    <button onClick={ () => setBlocks(blocks.filter((_, j) => j !== i)) }
                            className="rounded border border-edge px-1.5 py-0.5 hover:bg-panel-2" aria-label="Удалить блок">✕</button>
                  </li>
                )) }
              </ul>
              <div className="mt-1.5 flex gap-1.5 text-[0.7rem]">
                <button onClick={ () => setBlocks([ ...blocks, { block_id: "b" + (blocks.length + 1) + "-" + blocks.length, start: "10:00", end: "12:00", kind: "focus", label: "" } ]) }
                        className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2">
                  + блок
                </button>
                <button disabled={ busy || !plan } onClick={ saveBlocks }
                        className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-50">
                  Сохранить доступность
                </button>
              </div>
            </section>
            <section>
              <h3 className="text-xs font-semibold text-muted">Предположения и история</h3>
              <ul className="mt-1 space-y-1 text-[0.7rem] text-muted">
                { plan.assumptions.map((a, i) => <li key={ i }>Предположение: { a }</li>) }
              </ul>
              { plan.history.length > 0 && (
                <details className="mt-1">
                  <summary className="cursor-pointer text-[0.7rem] text-muted">История ревизий</summary>
                  <ul className="mt-1 space-y-1 text-[0.7rem] text-muted">
                    { plan.history.slice().reverse().map((h, i) => (
                      <li key={ i }>
                        rev { h.revision } · { h.action } · { h.actor }
                        { h.reason ? " — " + h.reason : "" }
                        { h.changes.length > 0 ? " (" + h.changes.join("; ") + ")" : "" }
                      </li>
                    )) }
                  </ul>
                </details>
              ) }
            </section>
          </div>
        ) }
      </div>
    </div>
  );
}
