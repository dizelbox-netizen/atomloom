import { useEffect, useState, type ReactNode } from "react";
import { getInboxSources, getSkillTriggers, getSkillWorkflow, type InboxSource, type SkillDoc, type TriggerList } from "../api";
import type { Task, WorkflowNode } from "../types";
import { conditionLabel, sources } from "../triggerLabels";
import { fmtMskShort } from "../utils";
import { runStatus } from "../skillStatus";

const link="text-xs text-accent-2 hover:underline";
const inputType:Record<string,string>={string:"текст",number:"число",integer:"целое число",boolean:"да или нет"};
const outcomes:Record<string,string>={created:"Задача создана",ignored:"Пропущено",blocked:"Остановлено",failed:"Ошибка",succeeded:"Готово",stale:"Данные изменились"};

function RuleList({name,eventOnly,enabled}:{name:string;eventOnly:boolean;enabled:boolean}){
  const [data,setData]=useState<TriggerList|null>();
  const [checks,setChecks]=useState<InboxSource[]|null>();
  const [revision,retry]=useState(0);
  const path="?page=inbox&settings=rules&skill="+encodeURIComponent(name);
  useEffect(()=>{
    let live=true;
    getSkillTriggers(name).then(result=>{
      if(!live)return;
      if(!Array.isArray(result.rules))throw new Error();
      const rules=result.rules.filter(r=>r.action==="skill" && r.skill===name);
      setData({...result,rules});
      if(rules.some(r=>r.source!=="any")){
        getInboxSources().then(d=>{if(live)setChecks(d.sources);}).catch(()=>{if(live)setChecks(null);});
      }
    }).catch(()=>{if(live)setData(null);});
    return ()=>{live=false;};
  },[name,revision]);
  if(data===undefined)return <p className="text-muted">Загружаю правила…</p>;
  if(!data)return <p role="alert">Не удалось загрузить правила. <button className={link} onClick={()=>{
    setData(undefined);setChecks(undefined);retry(n=>n+1);
  }}>Повторить</button></p>;
  const target=data.skills.find(s=>s.name===name);
  const active=data.rules.filter(r=>r.enabled).length;
  return <>
    {!data.rules.length?<div className="overview-line">
      <span className={eventOnly?"text-warn":"text-muted"}>{eventOnly?"Нет правил для запуска из входящих.":"Правил входящих нет."}</span>
      {enabled && target && <a className={link} href={path}>Добавить правило ↗</a>}
    </div>:eventOnly && !active && <p className="text-warn">Все правила на паузе.</p>}
    {data.rules.map(r=>{
      const check=checks?.find(s=>s.source===r.source);
      const recent=r.id && data.recent.find(x=>x.rule===r.id);
      const info=r.id?data.observations?.[r.id]:undefined;
      return <div className="overview-rule" key={r.id}>
        <div className="overview-line">
          <span><b>{sources[r.source as keyof typeof sources]??r.source}</b> · {r.name}</span>
          <span className={r.enabled?"text-muted":"text-warn"}>{r.enabled?"Правило включено":"На паузе"}</span>
          <a className={link} href={path+(r.id?"&rule="+encodeURIComponent(r.id):"")}>Открыть правило ↗</a>
        </div>
        <details>
          <summary>Условия запуска · {r.groups.flat().length}</summary>
          {r.groups.map((group,i)=><div key={i}>
            {!!i && <b className="text-accent-2">или</b>}
            <ul>{group.map((c,j)=><li key={j}>{j>0 && <b className="text-muted">и </b>}{conditionLabel(c)}</li>)}</ul>
          </div>)}
        </details>
        {r.source!=="any" && checks!==undefined && <p className={check?.at && !check.ok?"text-warn":"text-muted"}>
          {!checks?"Не удалось проверить источник.":!check?.at?"Нет данных о последней проверке источника.":
            (check.ok?"Источник ответил":"Ошибка опроса источника")+" · "+fmtMskShort(check.at)+" МСК"}
        </p>}
        {r.enabled && info?.since && <p className="text-muted">Принимает сообщения с {fmtMskShort(info.since)} МСК
          {info.last && " · последняя обработка этой версии "+fmtMskShort(info.last)+" МСК"}
          {info.pending>0 && " · в очереди "+info.pending}
        </p>}
        {recent && <p>В журнале правила · {outcomes[recent.status]??recent.status}
          {recent.updated && " · "+fmtMskShort(recent.updated)+" МСК"}
          {recent.rule_rev!==undefined && recent.rule_rev!==r.rev && " · предыдущая редакция"}
          {recent.task && <> · <a className={link} href={"?task="+encodeURIComponent(recent.task)}>{recent.task} ↗</a></>}</p>}
      </div>;
    })}
  </>;
}

function WorkflowSummary({name,open}:{name:string;open:()=>void}){
  const [flow,setFlow]=useState<{nodes:WorkflowNode[];errors:string[]}|null>();
  useEffect(()=>{
    let live=true;
    getSkillWorkflow(name).then(d=>{
      if(!live || !d)return;
      const nodes=d.workflow?.nodes;
      if(!Array.isArray(nodes)){setFlow(null);return;}
      setFlow({nodes,errors:d.errors??[]});
    }).catch(()=>{if(live)setFlow(null);});
    return ()=>{live=false;};
  },[name]);
  if(flow===undefined || (flow && !flow.nodes.length && !flow.errors.length))return null;
  return <div className="overview-line">
    {!flow?<p className="text-warn">Не удалось загрузить сценарий.</p>:<details>
      <summary>Этапы сценария · {flow.nodes.length}</summary>
      <ul>{flow.nodes.map(n=><li key={n.name}>{n.title||n.name}
        {!!n.deps?.length && <span className="text-muted"> · после {n.deps.join(", ")}</span>}</li>)}</ul>
      {!!flow.errors.length && <p className="text-warn">В сценарии есть ошибки.</p>}
    </details>}
    <button className={link} onClick={open}>Открыть сценарий →</button>
  </div>;
}

type Props={skill:SkillDoc;browserInbox?:boolean;tasks:Task[];navigate:(section:string)=>void;children:ReactNode};
export default function SkillOverview({skill:s,tasks,navigate,children,browserInbox}:Props) {
  const full=s.skill?.replace(/^---\r?\n[\s\S]*?\r?\n---\s*/,"").trim()||"";
  const text=s.text?.trim()||full;
  const summary=text.length>340?text.slice(0,337).trimEnd()+"…":text;
  const enabled=s.enabled!==false;
  const eventOnly=s.settings?.event_only===true;
  const schedule=s.run_mode==="schedule";
  const needs=Array.isArray(s.needs)?s.needs.join(", "):s.needs;
  const latest=tasks.reduce<Task|undefined>((a,t)=>!a || (t.created??"")>(a.created??"")?t:a,undefined);
  return <article className="skill-overview" aria-label="Обзор скила">
    <div className="overview-purpose">
      <p>{summary||"Инструкция пока пуста."}</p>
      {((full && full!==text) || summary!==text) && <details>
        <summary>Полная инструкция</summary><p className="whitespace-pre-wrap">{full||text}</p>
      </details>}
    </div>
    <section>
      <div className="overview-line"><h4>Когда запускается</h4>
        <button className={link} onClick={()=>navigate("настройки")}>Настроить →</button>
      </div>
      {!enabled && <p className="text-warn">Скил в архиве. Запуск выключен.</p>}
      {browserInbox?<p>По ссылке из входящих · Чатзон. Ручной запуск отключён.</p>:eventOnly?<p>Только по правилам входящих</p>:schedule?<p>По расписанию · {s.schedule_text||"время не указано"}
        {enabled && s.schedule_next && <span className="text-muted"> · следующий запуск {fmtMskShort(s.schedule_next)} МСК</span>}
      </p>:<p>Вручную из карточки скила</p>}
      <RuleList key={s.name} name={s.name} enabled={enabled} eventOnly={eventOnly || !!browserInbox}/>
    </section>
    <section>
      <div className="overview-line"><h4>Как выполняется</h4>
        {s.runner && <span className="text-muted">Исполнитель · {s.runner==="fastpath"?"встроенный обработчик":s.runner}</span>}
      </div>
      {needs && <p>Нужны возможности · {needs}</p>}
      {!!s.inputs?.length && <details><summary>Параметры скила · {s.inputs.length}</summary>
        <ul>{s.inputs.map(i=><li key={i.name}><b>{i.label||i.name}</b>
          {i.type && " · "+(inputType[i.type]??i.type)}{i.required?" · обязательный":" · необязательный"}
          {i.description && <p className="text-muted">{i.description}</p>}</li>)}</ul>
      </details>}
      <WorkflowSummary key={s.name} name={s.name} open={()=>navigate("workflow")}/>
      {children}
    </section>
    <section>
      <div className="overview-line"><h4>Результат</h4>
        <button className={link} onClick={()=>navigate("запуски")}>Перейти к запускам →</button>
      </div>
      {!!s.success_criteria?.length && <><b>Как проверить результат</b>
        <ul>{s.success_criteria.map((c,i)=><li key={i}>{c}</li>)}</ul></>}
      {s.email_result && <p>После выполнения результат отправляется по почте.</p>}
      {latest?<div className="overview-line">
        <a className={link} href={"?task="+encodeURIComponent(latest.id)}>Последняя задача · {latest.id} ↗</a>
        <span>{runStatus[latest.status]??latest.status}</span>
        {latest.created && <span className="text-muted">{fmtMskShort(latest.created)} МСК</span>}
      </div>:s.last?<a className={link} href={"?task="+encodeURIComponent(s.last)}>Последняя задача в опыте скила · {s.last} ↗</a>:
        <p className="text-muted">В списке нет задач этого скила.</p>}
    </section>
  </article>;
}
