import { useEffect, useState } from "react";
import { loomApi } from "../api";
import { labels, message, validExecutorActions, type Example } from "../loom";
import ExecutionTrace, {type ExecutionRecord} from "./ExecutionTrace";
import {connectorOrigins,type Connector} from "../formulaBlocks";
import { Links } from "./ResultLinks";
import { ExecutorCaption, ExecutorSource } from "./ExecutorActions";

type Usage=NonNullable<Connector["used_by"]>[number];
type Published=Pick<Example,"document"|"presentation"|"connectors"> & {
  formula:string;version:number;hash:string;plan:{hash:string};status:string;
};
function PublishedLinks({block,usage,href}:{block:Connector;usage:Usage;href:(id:string)=>string}){
  const [open,expand]=useState(false);
  const [saved,show]=useState<Published>();
  const [error,fail]=useState("");
  useEffect(()=>{
    if(!open)return;
    let active=true;
    loomApi<Published|null>("/saved/skills/"+encodeURIComponent(usage.skill)).then(value=>{
      if(!active)return;
      const steps=usage.steps??[];
      if(!value || !usage.hash || value.hash!==usage.hash || value.plan?.hash!==value.hash ||
        value.status!=="published" || value.version!==usage.version || value.formula!==usage.formula ||
        value.document?.name!==value.formula || !steps.length ||
        !connectorOrigins(value,[block]).some(copy=>copy.block && !copy.changed &&
          Object.keys(copy.ref.steps).length===steps.length && steps.every(({id,step,number})=>
            copy.ref.steps[id]===step && value.document.steps[number-1]?.id===step))){
        fail("Не удалось сверить опубликованную формулу. Обновите список коннекторов.");
        return;
      }
      show(value);
    }).catch(e=>{if(active)fail(message(e));});
    return ()=>{active=false;};
  },[open,block,usage]);
  return <details onToggle={e=>{
    expand(e.currentTarget.open);
    if(!e.currentTarget.open){show(undefined);fail("");}
  }}>
    <summary className="cursor-pointer text-accent-2">Куда передаётся результат в скиле</summary>
    {error?<p role="alert" className="text-warn">{error}</p>:saved?
      <Links document={saved.document} presentation={saved.presentation} roots={usage.steps!.map(s=>s.step)} href={href}/>:
      open && <p>Сверяю версию и связи…</p>}
  </details>;
}

type Activity=ExecutionRecord & {id:string;task:string;updated:string;name:string;version:number};
function RecentActivity({block}:{block:Connector}){
  const [rows,setRows]=useState<Activity[]>();
  const [busy,work]=useState(false);
  const [error,fail]=useState("");
  async function load(){
    work(true);fail("");setRows(undefined);
    try{
      const result=await loomApi<{name:string;version:number;runs:Activity[]}>(
        "/blocks/"+encodeURIComponent(block.name)+"/"+block.version+"/activity");
      if(result.name!==block.name || result.version!==block.version || !Array.isArray(result.runs))
        throw Error('{"detail":"stale"}');
      setRows(result.runs);
    }catch(e){fail(message(e));}finally{work(false);}
  }
  return <div className="space-y-2 border-t border-edge pt-2">
    <button type="button" className="text-accent-2" disabled={busy} onClick={()=>void load()}>
      {busy?"Читаю журнал…":rows?"Обновить журнал":"Показать журнал этой версии"}
    </button>
    {error && <p role="alert" className="text-warn">{error}</p>}
    {rows && (rows.length?<>
      <p>До пяти последних запусков с записью об этой версии. Показан статус каждого запуска формулы.</p>
      {rows.map(run=><div key={run.id} className="space-y-1">
        <a className="text-accent-2" href={"?task="+encodeURIComponent(run.task)}>
          {run.task} · {run.name} v{run.version} ↗
        </a>
        <p>{new Date(run.updated+"Z").toLocaleString("ru-RU")} · {labels[run.status]??run.status}</p>
        <ExecutionTrace run={run}/>
      </div>)}
    </>:<p role="status">В журнале нет записей, связанных с этой версией. Подтвердить вызовы по нему нельзя.</p>)}
  </div>;
}

export default function ConnectorUsage({block,dirty}:{block:Connector;dirty:boolean}){
  if(dirty)return <p className="text-warn">Вы редактируете копию. Привязки скилов остались без изменений.</p>;
  if(!block.used_by?.length)return <RecentActivity block={block}/>;
  return <section className="rounded-lg border border-edge p-3 space-y-2 [overflow-wrap:anywhere]" aria-label="Где используется">
    <strong>Где используется · {block.used_by.length}</strong>
    {block.used_by.map((usage,i)=>{
      const {skill,formula,version,paused,steps,sources,mismatch}=usage;
      const executor=usage.executor;
      const actions=executor && !paused && !block.archived && usage.hash &&
        executor.skill===skill && executor.formula===formula && executor.version===version &&
        executor.hash===usage.hash && executor.binding_rev===usage.binding_rev &&
        validExecutorActions(executor.actions) &&
        executor.actions.every(a=>a.name===block.name && a.version===block.version &&
          (!block.hash || block.hash===a.pin_hash) &&
          steps?.some(s=>s.id===a.output_step && s.step===a.source_step)) ? executor.actions : [];
      const link=(step?:string)=>"?"+new URLSearchParams({page:"skills",skill,tab:"formula",formula,
        version:String(version),...step?{step}:{}});
      return <div key={i} className="space-y-1">
        <a className="text-accent-2" href={link(steps?.[0]?.step)}>{skill} · {formula!==skill && formula+" "}v{version} ↗</a>
        {paused && <span className="ml-2 text-warn">Формула на паузе</span>}
        {mismatch || !steps?.length?<p className="text-warn">Шаги в скиле отличаются от этой версии. Откройте опубликованную формулу для сверки.</p>:
          <>
          {actions.map(action=>
            <div key={action.step} className="flex flex-wrap items-baseline gap-x-2 gap-y-1" role="group" aria-label="Возможное действие исполнителя">
              <strong>Возможное действие исполнителя</strong>
              <ExecutorCaption action={action}/>
              <a className="text-accent-2" href={link(action.step)}>Шаг {action.number} · <code>{action.step}</code> ↗</a>
              <ExecutorSource action={action} here/>
            </div>)}
          <details>
            <summary className="cursor-pointer text-muted">{steps.length===1?"Шаг ":"Шаги "}{steps.map(s=>s.number).join(", ")} · Связи и входы</summary>
            <div className="grid gap-1 mt-1">
              {steps.map(({id,step,number})=><a key={id} className="text-accent-2" href={link(step)}>
                Шаг {number} · {block.presentation.steps?.[id]?.title || id} ↗
                <small className="block text-muted"><code>{id}</code> → <code>{step}</code></small>
              </a>)}
              {Object.entries(sources??{}).map(([input,ref])=><div key={input}>
                {block.presentation.inputs?.[input] && <>{block.presentation.inputs[input]} · </>}
                <code>{input}</code> ← {ref?.startsWith("steps.")?<a className="text-accent-2" href={link(ref.slice(6))}>{ref} ↗</a>:ref??"Константа"}
              </div>)}
            </div>
          </details>
          {usage.hash && <PublishedLinks block={block} usage={usage} href={link}/>}
          </>}
      </div>;
    })}
    <RecentActivity block={block}/>
  </section>;
}
