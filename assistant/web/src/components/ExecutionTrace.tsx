import { connectorCallIndex, type ConnectorCall, type Run, type TraceEntry } from "../loom";

const outcomes:Record<string,string>={
  ok:"Выполнено", missing:"Не найдено", ambiguous:"Несколько совпадений", existing:"Уже есть",
  no_response:"Нет ответа", invalid_response:"Некорректный ответ", failed:"Ошибка",
};
function outcome(status:string){
  if(/^[1-5]\d\d$/.test(status))return "HTTP "+status;
  return Object.hasOwn(outcomes,status)?outcomes[status]:status;
}
function StepLabel({step,call}:{step:string;call?:ConnectorCall}){
  const label=call?.title || step;
  return <div className="flex flex-wrap items-baseline gap-x-2">
    <strong title={step}>{label}</strong>
    {call && <a className="text-accent-2" href={"?"+new URLSearchParams({page:"connectors",block:call.name,blockVersion:String(call.version)})}
      target="_blank" rel="noreferrer" aria-label={"Открыть коннектор «"+call.title+"» v"+call.version}>
      {call.connector} · v{call.version} ↗
    </a>}
  </div>;
}

// Preserve the actual order, including retries. Only adjacent MCP lookups
// within the same operation share a disclosure.
function traceGroups(trace:TraceEntry[]){
  const groups:{step:string;rows:{start:number;items:TraceEntry[]}[]}[]=[];
  trace.forEach((entry,i)=>{
    if(groups.at(-1)?.step!==entry.step)groups.push({step:entry.step,rows:[]});
    const rows=groups.at(-1)!.rows, last=rows.at(-1);
    if(entry.method==="MCP" && last?.items[0].method==="MCP")last.items.push(entry);
    else rows.push({start:i+1,items:[entry]});
  });
  return groups;
}

function TraceLine({entry,number}:{entry:TraceEntry;number:number}){
  const {method,target,status}=entry;
  const skip=method==="SKIP";
  if(method==="RESULT")return <p className="text-warn">
    {number}. {target} · {outcome(status)}. Неизвестно, какие действия успел выполнить исполнитель.
  </p>;
  const color=skip || status==="existing"?"text-muted":status==="ok" || /^2\d\d$/.test(status)?"text-accent-2":"text-warn";
  return <div className="flex flex-wrap items-baseline gap-x-2 py-0.5">
    <span className="text-muted tabular-nums">{number}.</span>
    <span className="min-w-0 grow basis-40 [overflow-wrap:anywhere]">
      {skip?<b>Пропущено</b>:<b><code>{method}</code></b>} <code>{target}</code>
    </span>
    <span className={color}>{outcome(status)}</span>
  </div>;
}

export type ExecutionRecord=Pick<Run,"status"|"connector_calls"|"execution_trace"|"skipped">;
export default function ExecutionTrace({run}:{run:ExecutionRecord}){
  const trace=run.execution_trace??[], calls=run.connector_calls??[];
  const {byStep,ambiguous}=connectorCallIndex(calls);
  const skipped=trace.filter(e=>e.method==="SKIP");
  const extraSkips=Object.entries(run.skipped??{}).filter(([step])=>!skipped.some(e=>e.step===step));
  const recorded=new Set([...trace.map(e=>e.step),...Object.keys(run.skipped??{})]);
  // The formula selects a connector before the executor can attempt it.
  // Neither a selection nor a successful pure calculation proves a request.
  const selected=Array.from(byStep.values()).filter(c=>!recorded.has(c.step));
  const skipCount=skipped.length+extraSkips.length;
  return <section className="text-xs space-y-2" aria-label="Действия исполнителя">
    {!!ambiguous.size && <p className="text-warn">Не удалось однозначно определить коннектор для шагов · {Array.from(ambiguous).join(", ")}</p>}
    {!trace.length && <p className="text-muted">{run.status==="running"?"В журнале исполнителя пока нет записей.":
      "Журнал исполнителя недоступен. По этому запуску нельзя установить, какие запросы отправлялись."}</p>}
    {(!!trace.length || !!extraSkips.length || !!selected.length) &&
      <details className="rounded-lg border border-edge bg-panel-2 px-3 py-2">
        <summary className="cursor-pointer font-medium">
          {trace.length?"Журнал исполнителя · записей "+trace.length:"Решения формулы"}
          {!!skipCount && " · пропусков "+skipCount}
        </summary>
        {!!trace.length && <>
          <p className="mt-2 text-muted">Записи идут в порядке выполнения. В адресах скрыты идентификаторы.</p>
          <ol className="divide-y divide-edge" aria-label="Хронология вызовов и пропусков">
            {traceGroups(trace).map(({step,rows})=><li key={rows[0].start} className="space-y-1 py-2">
              <StepLabel step={step} call={byStep.get(step)}/>
              {rows.map(({start,items})=>items.length===1?<TraceLine entry={items[0]} number={start} key={start}/>:
                <details key={start}>
                  <summary className="cursor-pointer">{start}–{start+items.length-1}. Проверки MCP · {items.length}
                    {items.some(e=>e.status!=="ok") && <span className="text-warn"> · есть ошибка</span>}
                  </summary>
                  {items.map((item,i)=><TraceLine key={i} entry={item} number={start+i}/>)}
                </details>)}
            </li>)}
          </ol>
        </>}
        {!!extraSkips.length && <div className="mt-2 space-y-1">
          <b>Пропущено по решению формулы</b>
          {extraSkips.map(([step,reason])=><div key={step} className="flex flex-wrap justify-between gap-x-2">
            <StepLabel step={step} call={byStep.get(step)}/><span className="text-muted">{outcome(reason)}</span>
          </div>)}
        </div>}
        {!!selected.length && <div className="mt-2 space-y-1">
          <p className="text-muted">Формула выбрала эти действия. Записей об их выполнении нет.</p>
          {selected.map((c,i)=><StepLabel key={i} step={c.step} call={c}/>)}
        </div>}
      </details>}
  </section>;
}
