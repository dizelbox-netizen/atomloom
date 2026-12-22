import { useEffect, useState } from "react";
import { getInboxItems, loomApi, submitTrigger, type InboxItem, type InboxTrigger,
  type TriggerCondition, type TriggerList, type TriggerResult } from "../api";
import { approvalName, deliveryReason } from "../approval";
import { btn, field, message, type Data } from "../loom";
import { itemTitle, senderLabel } from "./inboxView";
import { TrialOutput } from "./FormulaTrial";

type Parameters={repositories:string[];locked?:boolean};
type Route=InboxTrigger & {parameters?:Parameters[]};
const scenarios = [
  ["available","Кнопка доступна"],["existing","Апрув и реакция уже есть"],["missing","Кнопка недоступна"],
] as const;
type Scenario = typeof scenarios[number][0];
type Simulations = Record<Scenario,{steps:string[];reason?:string}>;
type Decision={accepted:boolean;labels?:Record<string,string>};
type Preview=Data & {decision?:Decision;matched?:boolean;failed?:string[][];checks?:(boolean|null)[][];review?:{repository?:string;iid?:string};
  own?:boolean;self_dm?:boolean;version?:number;scenarios?:Simulations;delivery_limits?:string[]};
function formulaPath(skill:string,version?:number){
  const params=new URLSearchParams({page:"skills",skill,tab:"formula"});
  if(version){params.set("formula",skill);params.set("version",String(version));}
  return "?"+params;
}
const postPrefix="https://chatzone.o3t.ru/ozon/pl/";
function DecisionOutput({decision,outputs}:{decision?:Decision;outputs:Data}){
  // The service applies the real gate to the exact event. A prepared request
  // is only a value. The browser neither predicts nor reconstructs later calls.
  const labels=decision?.labels;
  const values=labels?Object.fromEntries(Object.keys(labels).filter(k=>Object.hasOwn(outputs,k)).map(k=>[k,outputs[k]])):outputs;
  return <>
    <TrialOutput output={values} presentation={{outputs:labels}}/>
    <p className="text-muted">Показан ответ одного вызова формулы. Внешние действия не выполнялись.</p>
  </>;
}

function exact(group:TriggerCondition[], field:string) {
  return [...new Set(group.filter(c=>c.field===field && ["equals","in"].includes(c.op))
    .flatMap(c=>c.op==="in"?c.value.split(","):[c.value]).map(v=>v.trim().replace(/^~/,"")))];
}
function scope(group:TriggerCondition[]){
  return {direct:exact(group,"channel_type").includes("direct"),
    channels:exact(group,"channel"),repositories:exact(group,"repository")};
}
function routeName(group:TriggerCondition[]){
  const {direct,channels}=scope(group);
  return [...(direct?["Директ"]:[]),...channels.map(c=>"~"+c)].join(", ")||"Чатзон";
}

type ExampleResult = {decision?:Decision;example:true; version:number; matched:boolean; project:string; outputs:Data};
function TryExample({rule}:{rule:Route}){
  const [group,pick]=useState(0);
  const [example,select]=useState("member");
  const [result,show]=useState<ExampleResult>();
  const [error,fail]=useState("");
  const [busy,work]=useState(false);
  function clear(){show(undefined);fail("");}
  async function simulate(){
    clear();work(true);
    try {
      const out=await loomApi<ExampleResult>("/inbox-preview",{rule_id:rule.id,rev:rule.rev,group,example});
      if(out?.example)show(out);
      else fail("Обновите сервер ассистента, чтобы проверить пример.");
    } catch(e){fail(message(e));}finally{work(false);}
  }
  const allowed=result?.matched && result.decision?.accepted===true;
  return <fieldset disabled={busy} className="space-y-2 min-w-0 rounded-lg bg-panel-2 p-3 text-xs">
    <legend className="sr-only">Пробный прогон</legend>
    <p>Проверка на вымышленном MR с сохранёнными условиями. Safari не откроется. Апрува и реакции не будет.</p>
    <div className="flex flex-wrap items-end gap-2">
      <label className="flex-1 min-w-36">Где опубликовали ссылку
        <select className={field+" mt-1"} value={group} onChange={e=>{pick(Number(e.target.value));clear();}}>
          {rule.groups.map((g,i)=><option key={i} value={i}>{routeName(g)}</option>)}
        </select>
      </label>
      <label className="flex-1 min-w-40">Что проверить
        <select className={field+" mt-1"} value={example} onChange={e=>{select(e.target.value);clear();}}>
          <option value="member">Участник команды</option><option value="outsider">Автор вне команды</option>
          <option value="other_project">Чужой проект</option>
        </select>
      </label>
      <button className={btn+" text-accent-2"} type="button" onClick={()=>void simulate()}>{busy?"Проверяю…":"Проверить пример"}</button>
    </div>
    {error && <p role="alert" className="text-warn">{error}</p>}
    {result && <div role="status" className="space-y-2">
      <strong className={allowed?"text-ok":"text-warn"}>{!result.matched?"Сообщение не прошло условия правила":
        allowed?"Начальные проверки пройдены":result.decision?"Формула отклонила запрос.":"Нет данных о решении формулы"}</strong>
      <p>Пример · {result.project} !42 · <a className="text-accent-2" href={formulaPath(approvalName,result.version)}>Формула v{result.version} ↗</a></p>
      <DecisionOutput decision={result.decision} outputs={result.outputs}/>
    </div>}
  </fieldset>;
}

function Projects({rule,saved,saving}:{rule:Route;saved:(next:Route)=>void;saving?:(busy:boolean)=>void}){
  const [editing,edit]=useState(false);
  const [values,setValues]=useState<string[]>([]);
  const [busy,work]=useState(false);
  const [error,fail]=useState("");
  const params=rule.parameters??rule.groups.map(g=>({repositories:scope(g).repositories}));
  const locked=rule.parameters?.some(p=>p.locked);
  async function save(){
    work(true);saving?.(true);fail("");
    try{
      const parameters=values.map(value=>({repositories:value.split(/[\n,]/).map(t=>t.trim()).filter(Boolean)}));
      saved(await loomApi<Route>("/inbox-parameters",{id:rule.id,skill:rule.skill,rev:rule.rev,parameters}));
    }catch(e){fail(message(e));}finally{work(false);saving?.(false);}
  }
  return <div className="space-y-2 text-xs">
    <div className="flex flex-wrap items-center gap-2">
      <strong className="mr-auto">Разрешённые проекты GitLab</strong>
      {!editing && rule.parameters && !locked && <button className="text-accent-2" onClick={()=>{
        setValues(params.map(p=>p.repositories.join("\n")));edit(true);fail("");
      }}>Изменить проекты</button>}
    </div>
    {editing?<fieldset className="min-w-0 space-y-2" disabled={busy}>
      <p>Введите пути проектов по одному на строку. После сохранения подтвердите запуск в правилах входящих.</p>
      {rule.groups.map((group,i)=><label className="block" key={i}>Группа {i+1} · {routeName(group)}
        <textarea rows={3} className={field+" mt-1 font-mono"} value={values[i]} placeholder="группа/проект"
          onChange={e=>setValues(values.map((s,j)=>i===j?e.target.value:s))}/>
      </label>)}
      <button className={btn} disabled={values.some(s=>!s.trim())} onClick={()=>void save()}>Сохранить и поставить на паузу</button>
      <button className="ml-3 text-muted" onClick={()=>edit(false)}>Отмена</button>
      {error && <p className="text-warn" role="alert">{error}</p>}
    </fieldset>:rule.groups.map((group,i)=><div className="approval-route" key={i}>
      <b>{routeName(group)}</b><span>{params[i]?.repositories.join(", ")||"Выберите проекты"}</span>
    </div>)}
    {locked && <p>В этой группе есть дополнительные ограничения. Чтобы сохранить их, список доступен только для чтения.</p>}
    <p className="text-muted">Показаны проекты каждой группы. Все условия запуска доступны в правиле входящих.</p>
  </div>;
}

const names:Record<string,string>={channel_type:"тип чата",channel:"канал",member_of:"участие в канале",
  repository:"проект",review:"одна ссылка на MR",sender:"отправитель",is_mention:"упоминание",is_reply:"ответ в треде",
  body:"текст",title:"заголовок",scope:"область",author_name:"имя автора",classification:"категория"};
function Misses({rule,checks,failed}:{rule:Route;checks:(boolean|null)[][];failed?:string[][]}){
  return <div className="text-warn"><strong>Условия не совпали.</strong>
    {checks.map((row,i)=>{
      const keys=failed?.[i]??row.flatMap((v,k)=>v===false?[rule.groups[i]?.[k]?.field]:[]);
      return <p key={i}>{routeName(rule.groups[i])} · {keys.map(k=>names[k]??"дополнительное условие").join(", ")}</p>;
    })}
  </div>;
}

function SimulateDelivery({runs}:{runs:Simulations}){
  const [scenario,select]=useState<Scenario>("available");
  const run=runs[scenario];
  const steps=run?.steps??[];
  return <section className="approval-simulation space-y-2 text-xs" aria-label="Симуляция нового сообщения">
    <strong>Если бы сообщение пришло сейчас</strong>
    <p className="text-muted">Выберите состояние MR. Ответы Safari и ChatZone смоделированы. Данные не изменятся.</p>
    <div role="group" aria-label="Состояние MR в симуляции" className="flex flex-wrap gap-1.5">
      {scenarios.map(([key,label])=><button type="button" className={btn} key={key} aria-pressed={key===scenario}
        onClick={()=>select(key)}>{label}</button>)}
    </div>
    <div key={scenario} aria-live="polite">
      {steps.length>0 && <ol className="ml-4 list-decimal" aria-label="Шаги симуляции">
        {steps.map((step,i)=><li key={i}><code>{step}</code></li>)}
      </ol>}
      {run?.reason && <p className="text-warn">Причина остановки · <code>{run.reason}</code></p>}
      {!steps.length && !run?.reason && <p>Сервис не вернул шагов.</p>}
      <p className="text-muted">Записи относятся к симуляции. Состояние входящего не менялось.</p>
    </div>
  </section>;
}

function TryMessage({rule,post,active}:{rule:Route;post:string;active:boolean}){
  const [items,setItems]=useState<InboxItem[]>();
  const [selected,pick]=useState("");
  const [link,setLink]=useState(post);
  const modern=!!rule.parameters;
  const [byLink,mode]=useState(modern && !!post);
  const [outcome,setOutcome]=useState<Preview>();
  const [hint,report]=useState("");
  const [busy,work]=useState(false);
  function reset(){report("");setOutcome(undefined);}
  useEffect(()=>{
    if(byLink || items)return;
    let live=true;
    getInboxItems("all","all").then(r=>{
      if(live)setItems(r.items.filter(i=>i.source==="chatzone"));
    }).catch(()=>{if(live)report("Не удалось получить сообщения.");});
    return ()=>{live=false;};
  },[byLink,items]);
  async function check(){
    work(true);reset();
    try{
      const input=byLink?{post_url:link.trim()}:{item_id:selected};
      let legacy={};
      if(!modern){
        const result=await submitTrigger<TriggerResult>({command:"preview",rule,item_id:selected,scope:"all"});
        const index=result.checks.findIndex(row=>row.every(v=>v===true));
        if(!result.matched || index<0){setOutcome({...result});return;}
        legacy=scope(rule.groups[index]);
      }
      setOutcome(await loomApi<Preview>("/inbox-preview",{...input,rule_id:rule.id,rev:rule.rev,...legacy}));
    }catch(e){report(message(e));}finally{work(false);}
  }
  const validLink=/^https:\/\/chatzone\.o3t\.ru\/ozon\/pl\/[a-z0-9]{26}\/?$/.test(link.trim());
  const allowed=outcome?.matched===true && outcome.decision?.accepted===true;
  return <div className="space-y-2 border-t border-edge pt-3">
    <p className="text-xs text-muted">Проверка читает сообщение и состав команды. Задача не появится, Safari не откроется, реакция не отправится.</p>
    {modern?<div className="flex flex-wrap gap-2">{[false,true].map(v=>
      <button key={String(v)} aria-pressed={byLink===v} className={btn+(byLink===v?" border-accent text-accent-2":"")}
        disabled={busy} onClick={()=>{mode(v);reset();}}>{v?"По ссылке на пост":"Из входящих"}</button>)}</div>:
      <p className="text-xs text-muted">Проверка по ссылке и изменение проектов станут доступны после запуска обновлённого сервера.</p>}
    {byLink?<label className="block">Ссылка на сообщение в Чатзоне
      <input className={field+" mt-1"} type="url" maxLength={128} placeholder={postPrefix+"…"} value={link}
        disabled={busy} onChange={e=>{setLink(e.target.value);reset();}}/>
      <span className="text-xs text-muted">{link.trim()&&!validLink?"Скопируйте ссылку на пост в Чатзоне.":"Подойдёт и сообщение из чата с собой."}</span>
    </label>:items?<label className="block">Сообщение из Чатзона
      <select className={field+" mt-1"} value={selected} disabled={busy}
        onChange={e=>{pick(e.target.value);reset();}}>
        <option value="">{items.length?"Выберите сообщение":"Нет собранных сообщений"}</option>
        {items.map(i=><option key={i.item_id} value={i.item_id}>{itemTitle(i).slice(0,90)} · {senderLabel(i)} · {i.received_at.slice(0,10)}</option>)}
      </select>
    </label>:!hint && <p>Загружаю сообщения…</p>}
    <button className={btn} disabled={busy||(byLink?!validLink:!selected)} onClick={()=>void check()}>{busy?"Проверяю…":"Рассчитать план"}</button>
    {hint && <p role="status" className="text-warn">{hint}</p>}
    {outcome && <div className="space-y-2">
      {outcome.review?.iid && <p>MR !{outcome.review.iid} · {outcome.review.repository}</p>}
      {outcome.version && <a className="text-accent-2" href={formulaPath(approvalName,outcome.version)}>Проверена формула v{outcome.version} ↗</a>}
      {outcome.delivery_limits?.map(reason=><p className="text-warn" key={reason}>{deliveryReason(reason)}</p>)}
      {outcome.own && <p className="text-warn">{outcome.self_dm?"Это чат с собой.":"Это ваше сообщение."} Запрос должен прислать другой участник ~oms-local.</p>}
      {outcome.matched===false?<Misses rule={rule} checks={outcome.checks??[]} failed={outcome.failed}/>:<>
        <strong role="status">{allowed?"Начальные проверки пройдены":outcome.decision?"Формула отклонила запрос.":"Нет данных о решении формулы"}</strong>
        {outcome.decision?.labels && <DecisionOutput decision={outcome.decision} outputs={outcome}/>}
        {allowed && !active && !outcome.delivery_limits?.includes("paused") &&
          <p className="text-warn">Автозапуск на паузе. Новые сообщения не обрабатываются.</p>}
        {allowed && active && (outcome.scenarios?<SimulateDelivery runs={outcome.scenarios}/>:
          <p className="text-muted">Доступность кнопки и версию MR можно проверить только при обработке нового сообщения.</p>)}
      </>}
    </div>}
  </div>;
}

type ToolProps={ruleId:string;revision:number;onSaved:(rule:InboxTrigger)=>void;saving?:(busy:boolean)=>void};
export default function ApprovalRuleTools({ruleId,revision,onSaved,saving}:ToolProps){
  const [rule,load]=useState<Route|null>();
  const [example,tryExample]=useState(false);
  const id=new URLSearchParams(location.search).get("post")??"";
  const post=/^[a-z0-9]{26}$/.test(id)?postPrefix+id:"";
  const [testing,test]=useState(!!post);
  const [failed,fail]=useState(false);
  useEffect(()=>{
    let live=true;
    loomApi<TriggerList>("/inbox").then(d=>{
      if(!live)return;
      const saved=d.rules.find(r=>r.id===ruleId && r.rev===revision && r.action==="skill" && r.skill===approvalName);
      load(saved??null);
    }).catch(()=>{if(live)fail(true);});
    return ()=>{live=false;};
  },[ruleId,revision]);
  if(failed)return <p role="alert">Не удалось загрузить параметры правила.</p>;
  if(rule===null)return <p role="alert">Правило изменилось. Перечитайте список.</p>;
  if(!rule)return <p>Загружаю параметры правила…</p>;
  return <section className="approval-skill space-y-3 text-sm" aria-label="Настройки и проверка апрува">
    <Projects key={rule.rev} rule={rule} saving={saving} saved={next=>{load(next);tryExample(false);test(false);onSaved(next);}}/>
    <div className="flex flex-wrap items-center gap-2">
      {rule.parameters && <button className={btn} aria-expanded={example} onClick={()=>{tryExample(!example);test(false);}}>
        {example?"Скрыть пример":"Пробный прогон"}</button>}
      <button className={btn} aria-expanded={testing} onClick={()=>{test(!testing);tryExample(false);}}>
        {testing?"Скрыть проверку":"Проверить на сообщении"}</button>
    </div>
    {example && <TryExample rule={rule}/>}
    {testing && <TryMessage rule={rule} post={post} active={rule.enabled}/>}
    <a className="text-accent-2" href={formulaPath(approvalName)}>Открыть формулу скила по шагам ↗</a>
  </section>;
}
