import { useEffect, useState } from "react";
import { getTask, getTaskResult, type Goal, type GoalSearch } from "../api";
import type { PlanItem } from "../types";
import { fmtMskShort } from "../utils";
import { runStatus } from "../skillStatus";
import "./goalJourney.css";

type Props = { g: Goal; onOpenTask?: (id: string) => void };
type Snapshot = { plan?: PlanItem[]; updated?: string; unfinished?: string; reason?: string; error?: boolean; assignee?: string; review?: GoalSearch["review"] };
function reviewReason(reason?: string) {
  if (reason === "ревью выполнено автором задачи")
    return "Автор проверил собственный отчёт. Для зачёта нужен другой агент.";
  const limit = reason?.match(/^лимит итераций ревью \((\d+)\) исчерпан$/);
  if (limit) return "Закончились попытки проверки этой задачи (" + limit[1] +
    "). Последняя версия отчёта осталась без подтверждения. Лимит всей цели считается отдельно.";
  return reason;
}

// The full plan retains the executor's exact wording, including commands.
function stepTitle(text: string) {
  if (/\/api\/goals\/[^/\s]+\/evaluate\b/i.test(text))
    return "Передать результаты измерений для проверки по условиям цели";
  if (/structured_result|state\/runtime\/\S*report\b/i.test(text))
    return "Подготовить отчёт с результатами и источниками";
  if (/проверка результата .*перед release/i.test(text))
    return "Сверить результаты перед завершением задачи";
  return text;
}

// A long brief may start with background and constraints. Quote one complete
// action from it while waiting for the executor's actual plan.
function Brief({ text }: { text: string }) {
  if (!text) return null;
  if (text.length <= 240) return <p>{text}</p>;
  const action = text.split(/(?<=[.!?])\s+/).find(sentence =>
    sentence.length <= 240 &&
    /^(проверь|сравни|изучи|измерь|испытай|построй|составь|найди|сопоставь|оцени|рассчитай|собери|определи|выясни|подготовь)\s/iu.test(sentence));
  if (!action) return <ReadMore text={text} limit={190}/>;
  return <><p className="goal-meta">Из поручения на этот шаг</p><blockquote>{action}</blockquote>
    <details><summary>Всё поручение</summary><p>{text}</p></details></>;
}

function ReadMore({ text, limit = 220 }: { text: string; limit?: number }) {
  if (text.length <= limit) return <p>{text}</p>;
  const cut = text.slice(0, limit).replace(/\s+\S*$/, "");
  return <details className="goal-text">
    <summary>{cut}… <span>Подробнее</span></summary>
    <p>{text}</p>
  </details>;
}

function planSteps(items: PlanItem[]): PlanItem[] {
  return items.flatMap(p => [...planSteps(p.children ?? []), ...(p.text ? [p] : [])]);
}

function Plan({ items }: { items: PlanItem[] }) {
  return <ol className="goal-plan">{items.map((p, i) =>
    <li key={i}><span className={p.done ? "text-ok" : "text-muted"} aria-label={p.done ? "Готово" : "Осталось"}>
      {p.done ? "✓" : "○"}</span>
      <div>{p.text}{!!p.children?.length && <Plan items={p.children}/>}</div>
    </li>
  )}</ol>;
}

export default function GoalJourney({ g, onOpenTask }: Props) {
  const { run, search: s } = g;
  const id = run?.task_ids.at(-1);
  const active = g.status === "active";
  const waiting = active && run?.stage === "needs_owner";
  const question = active && s?.task_status === "waits_owner";
  const scheduled = active && !waiting && !question && run?.waiting_until;
  const pending = id && run?.pending?.evaluation?.task_id === id ? run.pending.evaluation : undefined;
  const [extra, setExtra] = useState<Snapshot>({});
  const [gap, setGap] = useState<{task_id:string;reason:string;note?:string}>();
  const missing = g.program && !run?.unconfirmed?.length && s && s.used > s.history.length && s.history.length < 30
    ? run?.task_ids.slice(0,-1).reverse().find(tid => !s.history.some(item => item.task_id === tid))
    : undefined;
  useEffect(() => {
    if (!missing) return;
    let live = true;
    getTaskResult(missing).then(record => {
      if (live && record?.task_id === missing && record.result.outcome === "completed_unverified")
        setGap({task_id:missing, reason:record.meta?.finalized_reason || "Независимая проверка не подтверждена."});
    });
    return () => { live = false; };
  }, [missing]);
  const [retry, retryRead] = useState(0);
  // Older servers expose the plan and the review reason only on task routes.
  const legacy = !!s && !s.plan && active;
  const fetchReason = legacy && waiting && !!pending;
  const legacyReview = legacy && s.task_status === "review" ? s : undefined;
  const activeSnapshot = legacy && s.task_status === "in_progress" ? s : undefined;
  useEffect(() => {
    if (!legacy || !id) return;
    let live = true;
    const controller = new AbortController();
    getTask(id, { notesLimit: legacyReview ? 5 : 0, signal: controller.signal }).then(task => {
      if (!live || !task || task.id !== id) return;
      const handoff = (task as {handoff?: { unfinished?: unknown }}).handoff;
      setExtra(v => ({...v, plan: task.plan, error: false, assignee:task.assignee, updated:task.updated,
        unfinished: typeof handoff?.unfinished === "string" ? handoff.unfinished : undefined}));
      // Before the server recorded review_task_id, it linked the review in a system note.
      const rid = legacyReview && task.notes?.slice().reverse().map(note =>
        note.match(/\[review\] Автоматическое ревью: создана задача (\d{4}-\d\d-\d\d-T\d+)\b/)?.[1]).find(Boolean);
      if (rid) getTask(rid,{notesLimit:0,signal:controller.signal}).then(linked => {
        if (live && linked?.id === rid && linked.review_of === id)
          setExtra(v => ({...v,review:{id:rid,status:linked.status,assignee:linked.assignee}}));
      }).catch(() => { if (live) setExtra(v => ({...v,review:null})); });
    }).catch(() => { if (live) setExtra(v => ({...v, error: true})); });
    if (fetchReason) getTaskResult(id).then(record => {
      if (live && record?.task_id === id && record.result.outcome === "completed_unverified")
        setExtra(v => ({...v, reason: record.meta?.finalized_reason}));
    });
    return () => { live = false; controller.abort(); };
  }, [id, legacy, legacyReview, activeSnapshot, fetchReason, retry, g.revision, s?.completed_steps, s?.current_step, s?.task_status]);
  if (!run || !s) return null;
  const plan = s.plan ?? extra.plan ?? [];
  const steps = planSteps(plan);
  const completed = steps.filter(i => i.done);
  const done = plan.length ? completed.length : s.completed_steps;
  const last = s.history.at(-1);
  const count = s.recorded_count ?? s.history.length;
  const previous = run.unconfirmed?.at(-1) ?? (gap?.task_id === missing ? gap : undefined);
  const rawReason = s.review_reason || extra.reason;
  const reason = reviewReason(rawReason);
  const revised = !!rawReason?.startsWith("лимит итераций ревью") || !!rawReason?.startsWith("После доработки отчёта");
  const result = pending?.note || pending?.report?.finding || s.latest;
  const unfinished = s.unfinished ?? extra.unfinished;
  const verifying = run.stage === "verifying" || s.task_status === "review" || !!pending;
  const next = s.next_research || (run.stage === "planned" ? run.next_action : "");
  const remaining = steps.filter(p => !p.done);
  const focus = stepTitle(remaining[0]?.text || s.current_step || s.focus || run.next_action);
  const noPlan = s.task_status === "in_progress" && !plan.length && !s.current_step && !done && !extra.error;
  const upcoming = remaining.slice(1, 3);
  const assignee = s.assignee || extra.assignee;
  const updated = s.task_updated || (legacy && extra.updated);
  const review = s.task_status === "review" && (s.review || (legacy && extra.review));
  const stepsLeft = g.last_evaluation && (g.success_metric.direction === "increase"
    ? g.target - g.last_evaluation.observed_value : g.last_evaluation.observed_value - g.target);
  const closed = ["achieved", "cancelled", "not_achieved"].includes(g.status);
  const paused = g.status === "paused";
  const taskLink = (task: string, title: string) => onOpenTask
    ? <button type="button" className="goal-link" onClick={() => onOpenTask(task)}>{title} ↗</button>
    : <a className="goal-link" href={"?task=" + encodeURIComponent(task)}>{title} ↗</a>;
  const phase = paused ? "Пауза" : closed ? "Итог" : question ? "Вопрос в задаче" :
    waiting ? (pending ? "Проверка остановлена" : "Нужно решение") : scheduled ? "Ожидание по плану" :
    verifying ? "Проверка результата" : run.stage === "planned" ? "Выбор следующего шага" :
    s.task_status === "open" ? "Задача в очереди" : "В работе";
  const status = s.task_status && runStatus[s.task_status];
  return <section className="goal-journey" aria-label="Ход достижения цели">
    <div className={"goal-now" + (waiting || question ? " attention" : "")}>
      <div className="goal-row">
        <h3>{phase}{!!s.used && <span> · шаг {s.used}</span>}</h3>
        {id && taskLink(id, (question ? "Ответить в задаче" : "Задача") + " " + id.split("-").at(-1))}
      </div>
      {paused ? <p>Новые шаги остановлены. Продолжить можно в разделе «Проверки и управление».</p>
        : closed ? <p>{g.status === "achieved" ? "Критерии выполнены." : "Новые проверки не запланированы."}</p>
        : question ? <p>Исполнитель оставил вопрос в текущей задаче. Ответьте там, чтобы он мог продолжить.</p>
        : waiting ? <><p>{reason || s.reason || run.next_action}</p>
          {pending && <p>Этот отчёт не засчитан. Следующая задача ещё не запущена.</p>}</>
        : scheduled ? <p>{run.next_action} · Проверю снова {fmtMskShort(scheduled)} МСК</p>
        : noPlan && !verifying ? <>
          <Brief text={focus}/>
          <p className="goal-meta">Исполнитель взял задачу. Подробного плана пока нет.</p>
        </>
        : <ReadMore limit={420} text={verifying ? (pending || s.task_status === "review"
          ? "Отчёт нужно сверить с источниками. До принятия отчёта показатель цели не изменится."
          : run.next_action)
          : run.stage === "planned" ? next : focus}/>}
      {active && !waiting && !question && !scheduled && !verifying && s.research_reason &&
        <div className="goal-meta"><b>Почему этот шаг</b><ReadMore text={s.research_reason}/></div>}
      {review && <div className="goal-row"><span>
        {review.status === "in_progress" && review.assignee ? "Проверяет · " + review.assignee
          : "Проверка · " + (runStatus[review.status] || "ожидаем результат")}</span>
        {taskLink(review.id, "Открыть проверку")}</div>}
      <div className="goal-row goal-meta">
        <span>{assignee && s.task_status === "in_progress" ? "Исполнитель · " + assignee : status && "Задача · " + status}{status && (!!done || !!plan.length) && " · "}
          {steps.length ? "По плану задачи " + done + " из " + steps.length : done ? "Выполнено пунктов плана — " + done : ""}
          {active && s.task_status === "in_progress" && updated && <> · Задача обновлена {fmtMskShort(updated)} МСК</>}</span>
        {active && !waiting && !question && <span>От вас ничего не требуется</span>}
      </div>
      {!!plan.length && <details><summary>План текущей задачи</summary><Plan items={plan}/></details>}
      {extra.error && <p className="goal-meta">Не удалось загрузить план. <button className="goal-link" onClick={() => retryRead(n => n + 1)}>Повторить</button></p>}
      {active && !waiting && !question && !scheduled && (!s.task_status || ["in_progress","open","review"].includes(s.task_status)) &&
        s.warning && <p className="text-warn" role="status">{s.warning.replace(" Проверьте ход задачи.", "")}</p>}
    </div>
    <div className="goal-columns">
      <section>
        <h4>Что сделано</h4>
        {s.task_status === "in_progress" && completed.length > 0 && <div>
          <b>В текущей задаче</b>
          <ul className="goal-recent">{completed.slice(-2).map((item,i) =>
            <li key={i}><span className="text-ok" aria-hidden="true">✓</span>
              <ReadMore text={stepTitle(item.text)} limit={115}/></li>)}</ul>
        </div>}
        <div className="goal-meta">{s.recorded_count == null && count === 30 ? "Последние оценки · 30" : "Оценок учтено · " + count}</div>
        {last && <div>
          <div className="goal-row"><b>Последний замер · {last.observed}{g.success_metric.unit && " · " + g.success_metric.unit}</b>
            {last.task_id && taskLink(last.task_id, last.task_id.split("-").at(-1)!)}</div>
          <ReadMore text={last.finding || last.hypothesis || "Описание замера отсутствует."} limit={155}/>
        </div>}
        {!last && !result && <p>Первого измерения пока нет.</p>}
        {revised && pending ? <p>В отчёт внесли исправления. Последняя версия доступна в задаче.</p>
          : result && (pending || !last || (last.task_id && last.task_id !== id)) &&
          <div><b>{pending ? "Предварительный отчёт" : "Из последней задачи"}</b><ReadMore text={result}/></div>}
        {previous && previous.task_id !== id && <div>
          <b>Не засчитано · {taskLink(previous.task_id, previous.task_id.split("-").at(-1)!)}</b>
          <p>{reviewReason(previous.reason)}</p>{previous.note && <ReadMore text={previous.note}/>}
        </div>}
      </section>
      <section>
        <h4>{closed ? "Условия достижения" : "Что осталось"}</h4>
        {stepsLeft != null && stepsLeft > 0 && <p>До целевого значения осталось {Number(stepsLeft.toPrecision(12)).toLocaleString("ru-RU")} {g.success_metric.unit}.</p>}
        {!!g.program?.monthly_profit && <p>Для зачёта нужна чистая прибыль от {g.program.monthly_profit.toLocaleString("ru-RU")} ₽ за закрытый месяц.
          {!g.portfolio?.economics?.actual && " Фактическая прибыль пока не подтверждена."}</p>}
        {unfinished && (active && (g.program || (!waiting && !question) || revised)
          ? <details><summary>Заметки исполнителя о следующих шагах</summary>
              <p className="goal-meta">Вопросы для вас показаны отдельно.</p>
              <p>{unfinished}</p>
            </details> : <ReadMore text={unfinished} limit={185}/>)}
        {!!s.criteria?.length && <details><summary>Условия достижения ({s.criteria.length})</summary>
          <ul className="ml-5 list-disc">{s.criteria.map((c,i) => <li key={i}>{c}</li>)}</ul>
        </details>}
        {!closed && <div><b>Дальше</b>
          {paused ? <p>После снятия паузы ассистент сверит состояние последней задачи.</p>
            : question ? <p>После ответа продолжится текущая задача.</p>
            : waiting ? <p>{pending ? "Перепроверить выводы по исходным данным и получить независимый отчёт. Критерии цели сохранятся." : "Следующий шаг зависит от решения ниже."}</p>
            : !!upcoming.length && !verifying && !scheduled ? <ol className="ml-5 list-decimal">
              {upcoming.map((p,i) => <li key={i}><ReadMore text={stepTitle(p.text)} limit={125}/></li>)}
            </ol> : scheduled ? <p>В указанное время ассистент сам проверит, можно ли продолжать.</p>
            : next && !verifying ? <p>После запуска задачи появится её план.</p>
            : <p>{verifying || g.program ? "После проверки ассистент сравнит результат с целью. Если условия не выполнены, он выберет следующий доступный вариант в пределах лимитов." :
              "Проверить результат шага и сравнить его с условиями цели."}</p>}
        </div>}
        {!closed && !!s.options.length && <details><summary>Варианты из отчётов · {s.options.length}</summary>
          <p className="goal-meta">Это предложения для проверки. Порядок может измениться по результатам текущей задачи.</p>
          <ol className="ml-5 list-decimal">{s.options.map((o,i) => <li key={i}>{o}</li>)}</ol>
        </details>}
        {!closed && g.portfolio?.roadmap?.[0] && <div className="goal-meta">Сверка программы · {fmtMskShort(g.portfolio.roadmap[0].at)} МСК</div>}
      </section>
    </div>
  </section>;
}
