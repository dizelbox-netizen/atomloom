import { useState } from "react";
import { loomApi } from "../api";
import { deliveryReason } from "../approval";
import { btn, field, message, type MessageSource, type Overview } from "../loom";

export type Comparison={source:MessageSource;working:Overview["bindings"][number];issues?:Record<number,string>};
type Pin={name:string;version:number;hash:string};
type Outcome={version:number;hash:string;total:number;completed:number;allowed:boolean;failed_step?:number;
  channel?:boolean;sender?:boolean;repository?:boolean};
type Result={matched:boolean;own:boolean;group:number|null;working:Outcome;candidate:Outcome;delivery_limits?:string[]};

function Verdict({label,row}:{label:string;row:Outcome}){
  const failed=[!row.channel && "канал",!row.sender && "автор",!row.repository && "проект"].filter(Boolean);
  return <div className="rounded-lg border border-edge p-2">
    <strong>{label} v{row.version}</strong>
    {row.failed_step?<p className="text-warn">Не удалось выполнить шаг {row.failed_step}</p>:row.completed===0?<p>Формула не запускалась</p>:<>
      <p>{row.allowed?"Условия выполнены":failed.length?"Не прошли проверку · "+failed.join(", "):"Действия не запланированы"}</p>
      <p className="text-muted">Выполнено {row.completed} из {row.total} шагов</p>
    </>}
  </div>;
}

export default function MessagePreview({config,candidate}:{config:Comparison;candidate:Pin}){
  const {working,source}=config;
  const [id,choose]=useState(()=>(source.rules.find(r=>r.enabled)??source.rules[0])?.id);
  const [url,change]=useState("");
  const [result,show]=useState<Result>();
  const [error,fail]=useState("");
  const [busy,work]=useState(false);
  const rule=source.rules.find(r=>r.id===id);
  const same=candidate.version===working.version;
  function clear(){show(undefined);fail("");}
  async function check(){
    if(!rule || !url.trim() || busy)return;
    clear();work(true);
    try{
      const response=await loomApi<Result>("/inbox-preview",{rule_id:rule.id,rev:rule.rev,post_url:url.trim(),candidate});
      if(response.working?.version!==working.version || response.working.hash!==working.hash ||
         response.candidate?.version!==candidate.version || response.candidate.hash!==candidate.hash)
        throw Error('{"detail":"stale"}');
      show(response);
    }catch(e){fail(message(e));}finally{work(false);}
  }
  return <details className="loom-fold">
    <summary>Проверить на сообщении из {source.label}</summary>
    <p>{same?"Проверим рабочую версию.":"Сравним рабочую v"+working.version+" и выбранную v"+candidate.version+" на одном сообщении."} Прочитаем сообщение по ссылке. Внешние действия смоделируем. Правило и версия скила не изменятся.</p>
    <form className="space-y-2" onSubmit={e=>{e.preventDefault();void check();}}>
      <fieldset className="min-w-0 space-y-2" disabled={busy}>
        <label className="block">Правило входящих
          <select className={field} value={id} onChange={e=>{choose(e.target.value);clear();}}>
            {source.rules.map(r=><option key={r.id} value={r.id}>{r.name}{r.enabled?"":" · выключено"}</option>)}
          </select>
        </label>
        <label className="block">Ссылка на сообщение в {source.label}
          <input className={field} type="url" required autoComplete="off" placeholder="https://…" value={url}
            onChange={e=>{change(e.target.value);clear();}}/>
        </label>
        <button className={btn} disabled={!rule || !url.trim()}>{busy?"Проверяю…":same?"Проверить сообщение":"Сравнить с рабочей версией"}</button>
      </fieldset>
    </form>
    {error && <p role="alert" className="text-warn">{error}</p>}
    {result && <div role="status" className="space-y-2">
      <strong>{result.matched?"Сообщение подходит под группу условий №"+result.group:"Сообщение не подходит ни под одну группу условий"}</strong>
      {result.own && <p>Это ваше сообщение. Своё сообщение не запускает скил.</p>}
      {result.delivery_limits?.map(reason=><p key={reason} className="text-warn">{deliveryReason(reason)}</p>)}
      <div className="grid gap-2 sm:grid-cols-2">
        <Verdict label="Рабочая" row={result.working}/>
        {!same && <Verdict label="Проверяемая" row={result.candidate}/>}
      </div>
      <p className="text-muted">Проверены условия правила и расчёт формулы. Внешние действия смоделированы. Задача не создана.</p>
    </div>}
  </details>;
}
