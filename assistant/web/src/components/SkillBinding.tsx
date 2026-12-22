import { useEffect, useRef, useState } from "react";
import { loomApi } from "../api";
import { btn, changed, field, message, pretty, type Data, type Version } from "../loom";
import { defaults, kinds } from "../formulaEditor";
import { formulaValueError } from "../formulaJSON";
import FormulaExample from "./FormulaExample";
import { browserPorts, suggestLink, validateLink, rulesLink, type BrowserProfile, type InboxLink } from "../browserInbox";
import { BrowserLinkEditor } from "./BrowserLink";
import { sameResult } from "./FormulaTrial";

type Parameter={name:string;kind:string;label:string;optional:boolean;json_kinds?:string[]};
type Binding={inbox_link?:InboxLink;name:string;version:number;rev:number;defaults:Data;mapping:Record<string,string>;json_inputs?:string[]};
export type Options={run_mode?:string;blocks:string[];binding_rev?:number;event_inputs_required?:string[];event_only:boolean;runner:string;
  parameters:Parameter[];binding?:Binding|null};
type Props={skill:string;name:string;v:Version;onSaved?:(events:boolean)=>void};
const reasons:Record<string,string>={managed:"Версия закреплена за скилом и требует отдельного разрешения.",
  disabled:"Скил в архиве.",workflow:"У скила есть отдельный процесс с этапами.",needs:"Скилу нужны инструменты агента.",
  email_result:"Включена отправка по почте.",success_criteria:"Критерии готовности требуют проверки агентом."};

function label(key:string,titles?:Record<string,string>){
  const title=titles && Object.hasOwn(titles,key)?titles[key]:undefined;
  return title || key;
}

function sources(params:Parameter[],kind:string){
  return params.flatMap(p=>{
    const title=p.label && p.label!==p.name?p.label+" · "+p.name:p.name;
    if(p.kind===kind)return [{id:p.name,param:p,title:"Поле скила · "+title}];
    // A colon is outside the grammar for skill parameter names. Never infer
    // JSON conversion from a matching name or an example that looks like JSON.
    if(p.kind==="string" && p.json_kinds?.includes(kind))
      return [{id:"json:"+p.name,param:p,title:"Разобрать JSON из поля · "+title}];
    return [];
  });
}

function initialInputs(v:Version,options:Options,saved?:Binding){
  const entries=Object.entries(v.inputs);
  return Object.fromEntries(entries.map(([key,kind])=>{
    if(saved){
      const src=Object.hasOwn(saved.mapping,key)?saved.mapping[key]:"";
      return [key,src && saved.json_inputs?.includes(key)?"json:"+src:src];
    }
    const params=options.parameters.filter(p=>p.kind===kind);
    const exact=params.find(p=>p.name===key);
    return [key,exact?.name??(entries.length===1 && params.length===1?params[0].name:"")];
  }));
}

export default function SkillBinding(props:Props){
  return <LoadBinding key={JSON.stringify([props.skill,props.name,props.v.version,props.v.plan.hash])} {...props}/>;
}

function LoadBinding(props:Props){
  const [options,set]=useState<Options>();
  const [error,fail]=useState("");
  const [request,load]=useState(0);
  function reload(){set(undefined);fail("");load(i=>i+1);}
  useEffect(()=>{
    let live=true;
    loomApi<Options>("/binding-options/"+encodeURIComponent(props.skill))
      .then(o=>{if(live)set(o);}).catch(e=>{if(live)fail(message(e));});
    return ()=>{live=false;};
  },[props.skill,request]);
  if(!options)return error?<><p role="alert">{error}</p>
    <button type="button" className={btn} onClick={reload}>Повторить загрузку</button></>:<p>Проверяю настройки скила…</p>;
  return <BindingEditor {...props} options={options} reload={reload}/>;
}

function BindingEditor({skill,name,v,onSaved,options,reload}:Props&{options:Options;reload:()=>void}){
  const [old,setOld]=useState(options.binding);
  const same=options.binding?.name===name && options.binding.version===v.version?options.binding:undefined;
  const inputs=Object.entries(v.inputs);
  const incoming=same?.mapping.event==="event" && !same.json_inputs?.includes("event") && v.inputs.event==="object";
  const eventCapable=!v.browser && v.inputs.event==="object" && inputs.length===1 && !v.scope.length;
  const [mode,listen]=useState(same?.inbox_link?"link":incoming || options.event_only?"event":"skill");
  const events=mode==="event",fromLink=mode==="link";
  const [profile,setProfile]=useState<BrowserProfile|null>();
  const [draftLink,editLink]=useState(same?.inbox_link);
  useEffect(()=>{
    if(!fromLink || profile!==undefined)return;
    let live=true;
    loomApi<BrowserProfile>("/browser-profiles").then(data=>{
      if(live)setProfile(Array.isArray(data?.atoms) && data.operations?data:null);
    }).catch(()=>{if(live)setProfile(null);});
    return ()=>{live=false;};
  },[fromLink,profile]);
  const ports=fromLink && profile?browserPorts(v,profile):undefined;
  const link=ports?(draftLink??suggestLink(ports,v)):undefined;
  const allowed=!fromLink || !!(link && ports && !validateLink(link,ports,v));
  const dynamic=(key:string)=>link && (Object.hasOwn(link.templates,key) || link.number===key);
  const [selected,select]=useState<Record<string,string>>(()=>initialInputs(v,options,incoming?undefined:same));
  const [values,change]=useState<Data>(()=>Object.fromEntries(inputs.map(([key,kind])=>[
    key,same && Object.hasOwn(same.defaults,key)?same.defaults[key]:
      Object.hasOwn(v.sample,key)?v.sample[key]:defaults[kind],
  ])));
  const [busy,work]=useState(false);
  const [error,fail]=useState("");
  const [saved,notify]=useState(false);
  const [uncertain,verify]=useState(false);
  const form=useRef<HTMLFieldSetElement>(null);
  const issues=options.blocks.map(k=>reasons[k]??k);
  if(!events && options.runner!=="any")issues.push("В настройках скила выберите исполнителя «Любой».");
  if(fromLink && (options.event_only || options.run_mode!=="manual"))
    issues.push("В настройках скила выберите ручной режим без расписания. В этом режиме запуском будет управлять правило.");
  else if(v.browser && options.run_mode && options.run_mode!=="manual")
    issues.push("В настройках скила выберите ручной режим без расписания. Браузерные формулы не запускаются по расписанию.");
  if((events || fromLink) && options.event_inputs_required?.length)issues.push("Для запуска из входящих задайте значения по умолчанию в настройках скила. Обязательные поля · "+options.event_inputs_required.join(", "));
  if(events && !eventCapable)issues.push(v.browser?"Для браузера нужен скил с ручным запуском.":"Для правила нужен один вход event типа «объект» и шаги без внешних действий.");
  function reset(){notify(false);fail("");}
  async function save(){
    if(!allowed || issues.length)return;
    const invalid=form.current?.querySelector<HTMLElement>('[aria-invalid="true"]');
    if(invalid){invalid.focus();fail("Исправьте отмеченные поля.");return;}
    const mapping:Record<string,string>=events?{event:"event"}:{};
    const fixed:Data={};
    const json:string[]=[];
    if(!events)for(const [key,kind] of inputs){
      if(dynamic(key))continue;
      const source=fromLink?"":selected[key];
      if(!source){
        const why=formulaValueError(kind,values[key]);
        if(why){fail(label(key,v.presentation?.inputs)+" · "+why);return;}
        fixed[key]=values[key];
      }else if(source.startsWith("json:")){
        mapping[key]=source.slice(5);json.push(key);
      }else mapping[key]=source;
    }
    reset();work(true);
    const rev=old?.rev??options.binding_rev??0;
    try{
      const binding=await loomApi<Binding>("/bind",{skill,name,version:v.version,rev,mapping,defaults:fixed,
        ...(json.length?{json_inputs:json}:{}),...(link?{inbox_link:link}:{}),hybrid:v.hybrid});
      if(binding?.name!==name || binding.version!==v.version || binding.rev!==rev+1 ||
        !sameResult(binding.inbox_link??undefined,link) || !sameResult(binding.mapping,mapping) || !sameResult(binding.defaults,fixed) ||
        !sameResult([...(binding.json_inputs??[])].sort(),[...json].sort())){
        verify(true);fail("Сервер не подтвердил настройки. Загрузите подключение заново и проверьте источники данных.");return;
      }
      setOld(binding);notify(true);changed();
      if(form.current)onSaved?.(events || fromLink);
    }catch(e){
      const stale=String(e).includes("stale");
      verify(true);fail(stale?"Настройки изменились в другой вкладке. Загрузите их заново.":message(e));
    }finally{work(false);}
  }
  return <fieldset disabled={busy} ref={form} className="min-w-0 rounded-xl border border-edge bg-panel-2 p-3 space-y-3 text-xs">
    <legend className="px-1 text-sm font-semibold">Подключение к скилу «{skill}»</legend>
    {!v.hybrid && <div className="space-y-1">
      <strong className="text-accent-2">Задача → AtomLoom → результат в задаче · без ИИ</strong>
      <p>Здесь вы задаёте источники данных для {name} v{v.version}.
        Версию и типы полей проверяет общий исполнитель ассистента. Он отправит формулу с данными в AtomLoom
        и сохранит проверенный ответ в задаче.</p>
      <p className="text-muted">При ошибке запуск остановится. Ассистент покажет причину и не передаст задачу модели.</p>
      {v.browser && <p>Проверка примера проходит без сети. Для работы браузера нужно отдельное разрешение на эту версию и настройки.</p>}
      {v.http && <p>HTTP доступен при ручном запуске. Сервис отдельно проверяет разрешение для этой версии, настроек и входов.
        Проверка на примере использует сохранённые ответы без сети.</p>}
    </div>}
    {old && !saved && <p>Сейчас подключена {old.name} v{old.version}. Сохранение заменит настройки входов.</p>}
    <div className="space-y-1">
      <strong>1. Когда запускать</strong>
      {(eventCapable || v.browser) && !options.event_only?<select aria-label="Когда запускать" className={field} value={mode}
        onChange={e=>{listen(e.target.value);reset();}}>
        <option value="skill">{v.browser?"Вручную":"При запуске скила"}</option>
        {v.browser?<option value="link">По ссылке из входящих</option>:<option value="event">При выполнении правила входящих</option>}
      </select>:<p>{events?"По правилу входящих":"При запуске скила"}</p>}
    </div>
    {issues.length?<div role="alert" className="space-y-1 text-warn">
      <strong>Что мешает подключить формулу</strong>
      {issues.map(i=><p key={i}>{i}</p>)}
    </div>:<>
      <strong className="block">2. Какие данные передать в формулу</strong>
      {events?<p>Сообщение из входящих → <code>event</code>. После подключения подтвердите правило в разделе «Входящие».</p>:<>
        {fromLink && (ports && link?<BrowserLinkEditor v={v} ports={ports} link={link} change={next=>{editLink(next);reset();}}/>:
          profile===null?<p role="alert">Не удалось проверить операции браузера. <button type="button" className={btn} onClick={()=>setProfile(undefined)}>Повторить</button></p>:
          <p>Проверяю, откуда браузер берёт адреса…</p>)}
        {!fromLink && !!inputs.length && <p>Поле скила передаёт данные каждого запуска. Постоянное значение останется одинаковым во всех запусках.</p>}
        {inputs.map(([key,kind])=>{
          if(fromLink && (!link || dynamic(key)))return null;
          const choices=sources(options.parameters,kind);
          const src=fromLink?"":selected[key];
          const current=choices.find(p=>p.id===src);
          const caption=label(key,v.presentation?.inputs);
          const fromJSON=src.startsWith("json:");
          return <div className="flow-trial space-y-1" key={key}>
            <label className="block"><b>{caption}</b> · {kinds[kind]??kind} {caption!==key && <code className="text-muted">· {key}</code>}
              {fromLink?<span> · Постоянное значение</span>:<select className={field} aria-label={"Источник входа "+key} value={src} aria-invalid={!!src && !current}
                onChange={e=>{select({...selected,[key]:e.target.value});reset();}}>
                <option value="">Постоянное значение</option>
                {src && !current && <option value={src}>Источник недоступен · {fromJSON?src.slice(5):src}</option>}
                {choices.map(p=><option key={p.id} value={p.id}>{p.title}</option>)}
              </select>}
            </label>
            {src && !current && <p role="alert" className="text-warn">Поле удалено или его тип изменился. Выберите другой источник.</p>}
            {!src && <>
              {!fromLink && !choices.length && <p className="text-muted">В скиле нет подходящего поля. Можно задать значение здесь.</p>}
              {kind==="money" && <p>Сумма указывается в минимальных единицах валюты. Например, для 15 ₽ укажите 1500 и RUB.</p>}
              <FormulaExample label={"Значение входа "+key} value={values[key]} kind={kind}
                change={value=>{change({...values,[key]:value});reset();}}/>
            </>}
            {current && fromJSON && <div>При запуске введите в поле «{current.param.label||current.param.name}» данные в формате JSON.
              <details><summary>Пример для этого входа</summary>
                <pre className="max-h-40 overflow-auto">{pretty(Object.hasOwn(v.sample,key)?v.sample[key]:defaults[kind])}</pre>
              </details></div>}
            {current?.param.optional && <p className="text-warn">Для этой формулы поле нужно заполнить при запуске.</p>}
          </div>;
        })}
        {!inputs.length && <p>Дополнительные данные не нужны.</p>}
      </>}
      <div className="space-y-1">
        <strong>3. Что вернётся в задачу</strong>
        {Object.entries(v.plan.outputs).map(([k,t])=>{
          const caption=label(k,v.presentation?.outputs);
          return <p key={k}>{caption} · {kinds[t]??t} {caption!==k && <code className="text-muted">· {k}</code>}</p>;
        })}
        {!Object.keys(v.plan.outputs).length && <p>У формулы нет выходных полей.</p>}
        {!!Object.keys(v.expected).length && <details className="loom-fold"><summary>Пример ожидаемого ответа</summary>
          <p>Это эталон для сохранённого примера. С другими данными результат может отличаться.</p>
          <pre className="max-h-44 overflow-auto">{pretty(v.expected)}</pre>
        </details>}
      </div>
      {v.hybrid && <p className="text-warn">Формула может запросить решение владельца или модели.</p>}
      <button type="button" className={btn+" flow-primary"} disabled={saved || busy || !allowed} onClick={()=>void save()}>
        {old?"Заменить подключение":"Подключить формулу"} · {name} v{v.version}</button>
      {saved && <p role="status" className="text-ok">Формула подключена. {fromLink?<a className="text-accent-2" href={rulesLink(skill)}>Включите правило Чатзона и выдайте доступ для этой редакции ↗</a>:v.browser?"Проверьте разрешение для браузера перед ручным запуском.":events?"Проверьте правило входящих.":"При следующем запуске скил передаст данные в AtomLoom."}</p>}
    </>}
    {error && <p role="alert" className="text-warn">{error}</p>}
    {uncertain && !saved && <button type="button" className={btn} onClick={reload}>Загрузить подключение заново</button>}
  </fieldset>;
}
