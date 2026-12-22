import ExecutionTrace from "./ExecutionTrace";
import ApprovalResult from "./ApprovalResult";
import { approvalName, confirmedRun, runLabel } from "../approval";
import FormulaView from "./FormulaView";
import type { Task } from "../types";
import { useEffect, useState } from "react";
import { loomApi } from "../api";
import { subscribeTasksEvents } from "../tasksEvents";
import { btn, changed, field, labels, message, pretty, type Run } from "../loom";
import RunTransfer from "./RunTransfer";

export default function LoomRun({id,compact=false,pin}:{id:string;compact?:boolean;pin?:Task["formula_pin"]}) {
  const [run,setRun]=useState<Run>();
  const [answer,setAnswer]=useState("");
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [seq,refresh]=useState(0);
  useEffect(()=>{
    let live=true;
    const load=()=>loomApi<Run>("/runs/"+id).then(r=>{
      if(live) {setError("");setRun(prev=>prev?.id===id && prev.rev>r.rev?prev:r);}
    }).catch(e=>{if(live)setError(message(e));});
    void load();
    const unsub=subscribeTasksEvents(e=>{if((e as {loom_run?:string}).loom_run===id) void load();},load);
    return ()=>{live=false;unsub();};
  },[id,seq]);
  async function act(action:string) {
    if (!run) return;
    setBusy(true);setError("");
    try {
      const next=await loomApi<Run>("/control",{id, rev:run.rev, action, answer});
      setRun(prev=>prev?.id===id && prev.rev>next.rev?prev:next);
      refresh(n=>n+1);
      setAnswer("");changed();
    } catch(e){setError(message(e));refresh(n=>n+1);}
    finally{setBusy(false);}
  }
  const action=(op:string,title:string,disable=false)=><button className={btn} disabled={busy||disable} onClick={()=>void act(op)}>{title}</button>;
  const r=run?.id===id ? run : undefined;
  const approval=r?.name===approvalName;
  const confirmed=r && confirmedRun(r);
  return <section aria-label="Запуск формулы" className="space-y-2 rounded-xl border border-edge p-3 text-xs break-words">
    {error && <div role="alert">{error}</div>}
    {r && approval && <ApprovalResult run={r}/>}
    {r && !approval && !r.example && !r.plan_only && (r.execution_trace || r.connector_calls) &&
      <ExecutionTrace run={r}/>}
    <div className="flex flex-wrap items-center gap-2">
      {r && <strong>{r.name} v{r.version} · {runLabel(r,labels[r.status],true)} · {r.completed}/{r.total} шагов формулы {r.step && r.status==="waiting" && "· "+r.step}</strong>}
      <button className={btn} onClick={()=>{setError("");refresh(n=>n+1);}}>Обновить статус</button>
    </div>
    {r?.transfer && <RunTransfer run={r}/>}
    {r?.browser_run && <section className="flow-trial" aria-label="Результат браузера">
      <b>Браузер · {r.completed} из {r.total} шагов формулы</b>
      {r.browser_result?.recheck && <p>Повторная проверка. Попытка нажатия могла быть в предыдущем процессе.</p>}
      {r.browser_result?.write && <p>{r.browser_result.delivery==="skipped"?"По условию формулы нажатие пропущено.":
        r.browser_result.delivery==="attempted"?"В журнале есть попытка нажатия.":"Неизвестно, было ли нажатие."}</p>}
      {confirmed ?
        <p>Контрольная проверка подтвердила результат формулы.</p>:
        <p>Результат формулы пока не подтверждён.</p>}
    </section>}
    {r?.http_run && <section className="flow-trial" aria-label="Результат HTTP">
      <b>HTTPS · {r.completed} из {r.total} шагов формулы</b>
      {r.http_result?.write && <>
        <p>{r.http_result.delivery==="skipped"?"По условию формулы POST пропущен.":
          r.http_result.delivery==="attempted"?"В журнале операции есть попытка POST.":
          "В журнале нет подтверждения ответа на POST."}</p>
        <p>{confirmed?
          "Контрольный GET подтвердил условие формулы.":"Результат операции не подтверждён."}</p>
      </>}
      {r.http_result?.write===false && confirmed && <p>Чтение завершено. Типы выходных данных проверены.</p>}
    </section>}
    {compact && (r || error) && <details>
      <summary className="cursor-pointer text-accent-2">Формула задачи · Схема и исходник{r && " · Вызовов ИИ "+r.models}</summary>
      {r && pin?.formula && (pin.formula!==r.name || pin.version!==r.version || (pin.hash && pin.hash!==r.hash))
        ? <p role="alert">Закреплённая формула не совпадает с запуском.</p>
        : <FormulaView key={id+String(r?.version)} run={r} runId={id} pin={pin} required/>}
    </details>}
    {r && <>
      {!approval && r.receipt && (!(r.browser_run || r.http_run) || confirmed) && <p>{r.receipt}</p>}
      {!approval && r.reason && <p role="status">{runProblem(r.reason)}</p>}
      {r.status==="waiting" && r.question && <div className="space-y-2">
        <div className="whitespace-pre-wrap break-all">{r.question.request}</div>
        <label className="block">Ответ владельца<textarea className={field} value={answer} onChange={e=>setAnswer(e.target.value)}/></label>
        {action("answer","Ответить и продолжить",!answer.trim())}
        {r.question.op==="assistant.reason" && (r.model_available
          ? action("reason","Передать показанный запрос модели")
          : r.model_available===false && <p>{r.models?"Запрос к модели уже использован.":"Модель отключена."} Можно ответить вручную.</p>)}
      </div>}
      {!r.managed && <div className="flex flex-wrap gap-2">
        {r.status==="paused" && action("resume","Продолжить")}
        {!r.http_run && !r.browser_run && ["waiting","running"].includes(r.status) && action("pause","Приостановить")}
        {["waiting","running","paused"].includes(r.status) && action("stop","Остановить")}
        {r.status==="running" && !r.http_run && !r.browser_run && action("recover","Проверить прерванный запуск")}
      </div>}
      {r.outputs && !approval && compact && <div aria-label="Результат формулы">
        <strong>Результат формулы</strong>
        {Object.entries(r.outputs).map(([key,value])=><div className="approval-route" key={key}>
          <b>{key}</b><span className="whitespace-pre-wrap">{typeof value==="boolean"?(value?"Да":"Нет"):
            Array.isArray(value)?"Элементов · "+value.length:value!==null && typeof value==="object"?"Полей · "+Object.keys(value).length:
            String(value).length>240?String(value).slice(0,240)+"…":String(value)}</span>
        </div>)}
      </div>}
      {r.outputs && (approval || compact ?
        <details><summary className="cursor-pointer">Выходные данные формулы · JSON</summary>
          <pre className="whitespace-pre-wrap break-all">{pretty(r.outputs)}</pre></details> :
        <pre data-testid="loom-output" className="whitespace-pre-wrap break-all">{pretty(r.outputs)}</pre>)}
      <details><summary>Шаги и журнал · {r.task}</summary>
        {r.hash && <p>Хеш плана · <code>{r.hash}</code></p>}
        <ol>{r.steps?.map((s,i)=><li key={s}>{Object.hasOwn(r.skipped??{},s)?"Пропущено ·":i<r.completed?"✓":"·"} {s}</li>)}</ol>
        <pre className="whitespace-pre-wrap break-all">{pretty(r.history)}</pre>
      </details>
    </>}
  </section>;
}

function runProblem(reason:string){
  const issues:Record<string,string>={
    missing_confirmation:"Контрольное чтение не подтвердило результат. Повторная отправка отключена.",
    unknown_outcome:"Итог операции неизвестен. Перед новым запуском проверьте состояние во внешней системе.",
    permissions_changed:"Изменились права или настройки запуска.",
    output_mismatch:"Ответ AtomLoom не совпал с ожидаемыми типами полей.",
    host_unavailable:"Нет ответа от сервиса AtomLoom. Проверьте журнал запуска перед повтором.",
    version_drift:"Сервис вернул другую версию формулы.",
    verification_failed:"Ответ отличается от эталона для этих входных данных.",
    invalid_response:"Сервис вернул неполный или некорректный ответ.",
    result_unavailable:"Не удалось подтвердить сохранение результата в задаче.",
  };
  return Object.hasOwn(issues,reason)?issues[reason]:reason;
}
