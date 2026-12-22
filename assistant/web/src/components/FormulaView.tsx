import { useEffect, useMemo, useRef, useState } from "react";
import ConnectorFlow, { compositionCode, compositionFor, CompositionJump, CompositionLegend, CompositionSwitch } from "./ConnectorFlow";
import type { Connector } from "../formulaBlocks";
import { loomApi } from "../api";
import FormulaEffects from "./FormulaEffects";
import ExecutorActions from "./ExecutorActions";
import FormulaMap, { layers } from "./FormulaMap";
import { atomKey, defaults, kinds, title, type Atom, type Catalog, type Draft } from "../formulaEditor";
import type { HTTPProfiles } from "../httpWorkspace";
import HTTPAccess from "./HTTPAccess";
import BrowserAccess from "./BrowserAccess";
import { BrowserLinkSummary } from "./BrowserLink";
import { previewNumber, type InboxLink } from "../browserInbox";
import { btn, field, labels, message, pretty, validExecutorActions, type Data, type Definition, type Example, type ExecutorBinding, type ManagedOperation, type Plan, type Run } from "../loom";
import { checkTrial, simulate, TrialSummary, type Trial } from "./FormulaTrial";
import type { Options } from "./SkillBinding";
import FormulaValue from "./FormulaValue";
import MessagePreview, { type Comparison } from "./MessagePreview";
import { SourceWithOperations } from "./OperationDetails";
import { AuthorLabel, ContractLine, PortName, stepFacts } from "./StepFacts";

type Pin = {formula?: string; version?: number; hash?: string};
type Saved = Required<Pin> & Partial<Example> & {profile?:"http"|"browser";inbox_link?:InboxLink;document:Example["document"]; plan:Plan; hybrid:boolean; status:string; paused:boolean;
  connector_pins?:{name:string;hash:string}[]};
function ExecutionContract({value,sources}:{value:Saved;sources?:Record<string,string>}){
  const inputs=Object.entries(value.document.inputs);
  const outputs=Object.entries(value.plan.outputs);
  return <details className="loom-fold [overflow-wrap:anywhere]" aria-label="Проверки при запуске">
    <summary>Как данные попадают в задачу и кто их проверяет</summary>
    <div className="space-y-3 py-2 leading-relaxed">
      <div><b>1. Настройки скила</b>
        <p>При подключении вы выбираете версию и источники данных.</p>
        {inputs.map(([k,t])=><p key={k}>{sources?.[k] && <>{sources[k]} → </>}<code>{k}</code> · {kinds[t]??t}</p>)}
        {!inputs.length && <p>Эта формула работает без входных данных.</p>}
      </div>
      <div><b>2. Общий исполнитель ассистента</b>
        <p>Сверяет версию и типы входов. Отправляет в AtomLoom саму формулу, данные и идентификатор запуска.
          Эти проверки встроены в ассистента. Добавлять их в каждый скил не нужно.</p>
      </div>
      <div><b>3. Сервис AtomLoom</b>
        <p>Проверяет, что план совпадает с сохранённым для v{value.version}, выполняет шаги и возвращает результат.
          {value.hybrid?" В этой формуле есть шаг обращения к ИИ.":" Для вычислений этой формулы ИИ не нужен."}</p>
        {outputs.map(([k,t])=><p key={k}><code>{k}</code> · {kinds[t]??t}</p>)}
      </div>
      <div><b>4. Результат задачи</b>
        <p>Ассистент сверяет ответ с запуском, проверяет версию плана, завершение шагов и типы выходов.
          Затем сохраняет результат в задаче. При несовпадении показывает причину остановки.</p>
      </div>
    </div>
  </details>;
}
function checkedActions(value:Saved,skill?:string,executor?:ExecutorBinding){
  return executor && !value.paused && value.status==="published" &&
    executor.skill===skill && executor.formula===value.formula && value.document.name===value.formula &&
    executor.version===value.version && executor.hash===value.hash && value.plan.hash===value.hash &&
    validExecutorActions(executor.actions) && executor.actions.every(a=>value.document.steps[a.number-1]?.id===a.step &&
      value.connectors?.some((c,index)=>c.name===a.name && c.version===a.version &&
        c.steps[a.output_step]===a.source_step && value.connector_pins?.[index]?.name===a.name &&
        value.connector_pins[index].hash===a.pin_hash)) ?
      executor.actions : undefined;
}

function OverviewSteps({value,catalog,operations}:{value:Saved;catalog?:Catalog;operations?:ManagedOperation[]}){
  const {document:doc,plan,presentation}=value;
  const rows=layers(plan.nodes,doc);
  if(!rows)return <p role="alert">Не удалось разобрать связи шагов.</p>;
  const steps=new Map(doc.steps.map(s=>[s.id,s]));
  const facts=stepFacts(catalog,plan,operations);
  const names=(side:"inputs"|"outputs")=>Object.keys(doc[side]??{}).map(k=><div key={k}><PortName name={k} caption={presentation?.[side]?.[k]}/></div>);
  return <div className="overview-steps">
    <div><span>На входе</span>{Object.keys(doc.inputs).length?names("inputs"):"Без входных данных"}</div>
    {rows.slice(0,5).map((row,i)=><div key={i}>
      <span>{i?"Затем":"Сначала"}{row.length>1?" · независимо":""}</span>
      <div>{row.slice(0,5).map(n=>{
        const step=steps.get(n.id);
        const caption=presentation?.steps?.[n.id]?.title;
        return <span key={n.id} className="min-w-0 [overflow-wrap:anywhere]">
          {caption && <AuthorLabel/>}{caption||title(atomKey(n.atom),catalog,n.atom)}
          {step?<ContractLine facts={facts([step])}/>:<span role="alert">В документе нет шага {n.id}.</span>}
        </span>;
      })}
        {row.length>5 && <span>Ещё {row.length-5}</span>}</div>
    </div>)}
    {rows.length>5 && <p>Остальные шаги видны на схеме.</p>}
    <div><span>На выходе</span>{Object.keys(doc.outputs??{}).length?names("outputs"):"Нет выходных полей"}</div>
  </div>;
}

type Props={
  catalog?:Catalog;library?:Connector[];libraryLoading?:boolean;
  options?:Options;operations?:ManagedOperation[];executor?:ExecutorBinding;
  comparison?:Comparison;initialStep?:string;
  compact?:boolean; pin?:Pin; skill?:string; run?:Run; runId?:string; onEdit?:(id:string)=>void; example?:Data; sources?:Record<string,string>; offline?:boolean; required?:boolean;
};
export default function FormulaView(props:Props){
  const {pin,skill,run,runId,compact}=props;
  const identity=[skill,runId,run?.id,compact,pin?.formula??run?.name,pin?.version??run?.version,pin?.hash??run?.hash];
  // Never show the previous document, error or trial while fetching a new binding.
  return <LoadedFormula key={JSON.stringify(identity)} {...props}/>;
}
function LoadedFormula(props:Props){
  const {pin,skill,run,runId,required,compact}=props;
  const name=pin?.formula??run?.name, version=pin?.version??run?.version, hash=pin?.hash??run?.hash;
  const [value,setValue]=useState<Saved|null>();
  const [error,setError]=useState("");
  useEffect(()=>{
    let live=true;
    async function load(){
      const path=skill?"skills/"+encodeURIComponent(skill):runId?"runs/"+encodeURIComponent(runId):"";
      if(path && (compact || !name || !version)){
        const result=await loomApi<Saved|null>("/saved/"+path);
        return result?.document ? result : null;
      }
      if(!name || !version) return null;
      let d:Definition;
      try { d=await loomApi<Definition>("/definitions/"+encodeURIComponent(name)); }
      catch(e){
        if(path && String(e).includes("disabled")) return await loomApi<Saved>("/saved/"+path);
        throw e;
      }
      const v=d.versions.find(v=>v.version===version);
      if(!v) throw new Error('{"detail":"stale"}');
      return {...v,formula:d.id,hash:v.plan.hash,paused:d.paused};
    }
    load().then(v=>{
      if(!live) return;
      if(v && (!Array.isArray(v.document?.steps) || !Array.isArray(v.plan?.nodes) || !v.document?.inputs || !v.hash || (name && v.formula!==name) || (version && v.version!==version) || (hash && hash!==v.hash) ||
        v.plan?.hash!==v.hash || v.document?.name!==v.formula)) {
        setError("Версия или хеш не совпадают. Показ формулы остановлен.");return;
      }
      setValue(v??null);
    }).catch(e=>{if(live) setError(message(e));});
    return ()=>{live=false;};
  },[name,version,hash,skill,runId,compact]);
  if(error) return <p role="alert" className="text-xs text-warn">Формула недоступна. {error}</p>;
  if(value===undefined) return <p className="text-xs text-muted">Загружаю формулу…</p>;
  if(!value) return required?<p role="alert">У скила нет привязанной формулы. Запуск недоступен.</p>:null;
  if(compact){
    const actions=!props.offline && !run && checkedActions(value,skill,props.executor);
    return <>
      {actions && skill && <details className="loom-fold">
        <summary>Возможные действия исполнителя · {actions.length}</summary>
        <ExecutorActions actions={actions} href={step=>"?"+new URLSearchParams({page:"skills",skill,tab:"formula",
          formula:value.formula,version:String(value.version),step})}/>
      </details>}
      {value.inbox_link && skill && <BrowserLinkSummary skill={skill} link={value.inbox_link}/>}
      <OverviewSteps value={value} catalog={props.catalog} operations={props.operations}/>
    </>;
  }
  return <FormulaDetails key={value.hash} {...props} value={value}/>;
}

export function FormulaDetails({value,skill,run,onEdit,example,sources,offline,options,operations,executor,comparison,initialStep,library,libraryLoading,catalog}:Props & {value:Saved}){
  const [raw,setRaw]=useState(false);
  const [selectedStep,selectStep]=useState(initialStep);
  const [jump,focusStep]=useState(0);
  const [detail,setDetail]=useState(!!initialStep);
  const [loaded,setLoaded]=useState<Connector[]>();
  const [registry,setRegistry]=useState<Catalog|null>();
  const browser=!!value.browser || value.profile==="browser";
  const fetchRegistry=!catalog && !offline && (!!skill || browser || !!value.connectors?.length);
  useEffect(()=>{
    if(!fetchRegistry)return;
    let live=true;
    loomApi<Catalog>("/catalog").then(c=>{if(live)setRegistry(Array.isArray(c?.atoms)?c:null);}).catch(()=>{if(live)setRegistry(null);});
    return ()=>{live=false;};
  },[fetchRegistry]);
  const [profile,register]=useState<{atoms:Atom[];operations?:Record<string,string>}>();
  const needsHTTP=(!!value.http || value.profile==="http") && !offline;
  const needsBrowser=browser && !offline;
  useEffect(()=>{
    if(!needsHTTP && !needsBrowser)return;
    let live=true;
    const request=needsBrowser ? loomApi<{atoms:Atom[];operations:Record<string,string>}>("/browser-profiles") :
      loomApi<HTTPProfiles>("/http-profiles").then(p=>({atoms:[p.get,p.post].filter((a):a is Atom=>!!a)}));
    request.then(p=>{if(live && Array.isArray(p?.atoms))register(p);}).catch(()=>{if(live)register(undefined);});
    return ()=>{live=false;};
  },[needsHTTP,needsBrowser]);
  const available=useMemo(()=>{
    const base=catalog??(offline?undefined:registry??undefined);
    if(!base || offline || !profile?.atoms.length)return base;
    const extra=profile.atoms.filter(a=>!base.atoms.some(b=>atomKey(a)===atomKey(b)));
    return {...base,atoms:[...base.atoms,...extra],origins:{...base.origins,
      ...Object.fromEntries(extra.map(a=>[atomKey(a),"library" as const]))}};
  },[catalog,registry,offline,profile]);
  const fetchLibrary=!!value.connectors?.length && !library && !offline && !!value.document.outputs;
  useEffect(()=>{
    if(!fetchLibrary)return;
    let live=true;
    loomApi<Connector[]>("/blocks?include_archived=true").then(items=>{if(live)setLoaded(Array.isArray(items)?items:[]);})
      .catch(()=>{if(live)setLoaded([]);});
    return ()=>{live=false;};
  },[fetchLibrary]);
  const composition=useMemo(()=>compositionFor(value,library??loaded,available,operations),[value,library,loaded,available,operations]);
  const grouped=!detail && composition;
  // The parent can own the library request. Do not announce a mismatch
  // or focus a step until its surrounding sections have settled.
  const loading=libraryLoading || (fetchLibrary && !loaded) || (fetchRegistry && !!value.connectors?.length && registry===undefined);
  const source=raw?(grouped?compositionCode(grouped):pretty(value.document)):"";
  const codeArea=useRef<HTMLPreElement>(null);
  const [copy,setCopy]=useState("");
  const [testing,work]=useState(false);
  const [failure,fail]=useState("");
  const [result,show]=useState<Trial>();
  const [inputs,change]=useState<Data>({});
  const fixture=value.sample && value.expected?{document:value.document,sample:value.sample,expected:value.expected,
    presentation:value.presentation,connectors:value.connectors,http:value.http,browser:value.browser}:undefined;
  const binding=options?.binding;
  const actions=!run && !offline ? checkedActions(value,skill,executor) : undefined;
  const mapping=binding && binding.name===value.formula && binding.version===value.version && options &&
    !options.blocks.length && !options.event_only && options.runner==="any" &&
    !(binding.mapping.event==="event" && value.document.inputs.event==="object" && !binding.json_inputs?.includes("event"))?binding:null;
  const link=mapping?.inbox_link??value.inbox_link;
  const page=link && value.sample?.[link.page];
  const url=typeof inputs.url==="string"?inputs.url:typeof page==="string"?page:"";
  const number=link && previewNumber(link,url);
  const trialInputs=link?{url}:inputs;
  async function test(mapped=false){
    if(!fixture||!value || mapped && link && !number)return;
    work(true);fail("");show(undefined);setRaw(false);
    try{
      const trial=mapped && mapping?checkTrial(await loomApi<Trial>("/try-binding",{skill,rev:mapping.rev,inputs:trialInputs}),value.plan,fixture,true):
        await simulate(fixture,value.plan,value.version);
      show(trial);
    }catch(e){fail(message(e));}finally{work(false);}
  }
  return <section aria-label="Формула AtomLoom" className="formula-view min-w-0 rounded-xl border border-edge bg-panel p-3 text-xs space-y-3">
    <div className="flex flex-wrap items-center gap-2">
      <h3 className="font-semibold text-sm break-all">Формула · {value.formula} v{value.version}</h3>
      <span className="text-muted">{value.paused?"Исполнение приостановлено":labels[value.status]}{!grouped && " · Шагов "+value.document.steps.length}</span>
      {skill && fixture && !offline && <button className={btn+" flow-primary ml-auto"} disabled={testing} onClick={()=>void test()}>
        {testing?"Проверяю…":"Проверить формулу"}</button>}
    </div>
    {offline && <p>Исполнение отключено. Доступна сохранённая версия.</p>}
    {actions && <ExecutorActions actions={actions} open={id=>{
      setRaw(false);setDetail(true);selectStep(id);focusStep(n=>n+1);
    }}/>}
    {(skill || browser) && value.document.outputs && <FormulaEffects draft={{document:value.document as Draft["document"],sample:value.sample}}
      catalog={available} operations={operations} hasExecutor={!!actions} browser={needsBrowser?profile?.operations:undefined}
      reveal={browser?id=>{setRaw(false);setDetail(true);selectStep(id);focusStep(n=>n+1);}:undefined}/>}
    {skill && <ExecutionContract value={value} sources={sources}/>}
    {value.http && <p>При проверке AtomLoom читает сохранённые ответы примера. Реальные запросы доступны только при ручном запуске скила с отдельным разрешением.</p>}
    {link && skill && <BrowserLinkSummary link={link} skill={skill}/>}
    {value.browser && <p>Проверка выполняется без сети на ответах этой версии. Для действий браузера нужно отдельное разрешение на этом компьютере.</p>}
    {skill && fixture && !offline && !value.http && !value.browser && <p className="text-muted">Проверка использует пример этой версии. Внешние действия отключены.</p>}
    {comparison && !offline && !value.paused && comparison.working.name===value.formula && comparison.working.skill===skill &&
      !comparison.issues?.[value.version] && ["tested","approved","published"].includes(value.status) &&
      <MessagePreview key={JSON.stringify([comparison.working,comparison.source.rules,value.version,value.hash])}
        config={comparison} candidate={{name:value.formula,version:value.version,hash:value.hash}}/>}
    {mapping && options && !offline && <details className="loom-fold">
      <summary>Проверить с данными скила</summary>
      <p>{link?"Вставьте одну ссылку. Ассистент подставит номер в адреса формулы. Автор и канал проверяются отдельно в правиле.":"Вводите значения как при запуске скила. Ассистент применит сохранённые настройки входов."} Задача не создаётся.</p>
      <form className="space-y-2" onSubmit={e=>{e.preventDefault();if(!e.currentTarget.querySelector('[aria-invalid="true"]'))void test(true);}}>
        <fieldset disabled={testing} className="space-y-2 min-w-0">
          {link?<div className="space-y-1 [overflow-wrap:anywhere]">
            <label className="block">Ссылка из сообщения Чатзона
              <input className={field} value={url} aria-invalid={!number} onChange={e=>{show(undefined);fail("");change({url:e.target.value});}}/>
            </label>
            {number?<><p>Номер из ссылки · {number}</p>
              {Object.entries(link.templates).map(([key,pattern])=><p key={key}><code>{key} ← {pattern.replace("{id}",number)}</code></p>)}
            </>:<p className="text-warn">Сверьте ссылку с шаблоном. Нужен положительный номер, а длина каждого полученного адреса не должна превышать 2048 символов.</p>}
          </div>:options.parameters.map(p=><div key={p.name}><b>{p.label}</b>
            {p.kind==="number" && <p>Для этой проверки введите целое число. AtomLoom не принимает дроби.</p>}
            <FormulaValue label={p.label} kind={p.kind==="number"?"int64":p.kind} value={Object.hasOwn(inputs,p.name)?inputs[p.name]:undefined}
              change={v=>{show(undefined);fail("");change({...inputs,[p.name]:v??defaults[p.kind]});}}/></div>)}
        </fieldset>
        {!link && !options.parameters.length && <p>Используются постоянные значения из настроек подключения.</p>}
        <button className={btn} disabled={testing || !!link && !number}>Проверить подключение</button>
      </form>
      {skill && value.browser && <BrowserAccess key={JSON.stringify([skill,mapping.rev])} skill={skill} rev={mapping.rev} inputs={trialInputs} fromLink={!!link} invalid={!!link && !number}
        click={value.plan.nodes.some(n=>n.atom.effect==="external")}/>}
      {skill && value.http && <HTTPAccess key={JSON.stringify([skill,mapping.rev,inputs])} skill={skill} rev={mapping.rev} inputs={inputs} http={value.http}/>}
    </details>}
    {failure && <p role="alert" className="text-warn">{failure}</p>}
    {result && fixture && <TrialSummary result={result} example={fixture}/>}
    <div className="flex flex-wrap items-center gap-3">
      <div className="formula-switch" role="group" aria-label="Вид формулы">
        <button aria-pressed={!raw} onClick={()=>setRaw(false)}>Схема</button>
        <button aria-pressed={raw} onClick={()=>setRaw(true)}>Исходный код</button>
      </div>
      {composition && <CompositionSwitch detail={detail} choose={all=>{setDetail(all);setCopy("");}}/>}
      {!grouped && <span>{value.plan.nodes.some(n=>n.atom.name==="assistant.reason")?"ИИ доступен по решению владельца":
        value.hybrid?"Нужен ответ владельца":"Нажмите на шаг, чтобы увидеть его входы и связи."}</span>}
    </div>
    {!loading && !composition && !!value.connectors?.length &&
      <p className="text-warn">Не удалось сверить все блоки с библиотекой. Показаны атомы сохранённой версии.</p>}
    {loading?<p role="status">Сверяю версии коннекторов…</p>:raw ? <>
      {grouped && <><CompositionLegend/><p className="text-muted">«Все атомы» раскрывает исходный документ. Доступ к внешним системам и журнал запуска в JSON не входят.</p>
        <CompositionJump value={grouped} code={source} area={codeArea}/></>}
      <button className={btn} onClick={async()=>{
        try {await navigator.clipboard.writeText(source);setCopy("Скопировано");}
        catch{setCopy("Выделите текст и скопируйте вручную");}
      }}>Копировать JSON</button> <span role="status">{copy}</span>
      <SourceWithOperations source={source} steps={grouped?[]:value.document.steps} operations={operations} selected={selectedStep} select={selectStep}>
        <pre ref={codeArea} tabIndex={0} className="max-h-[48vh] overflow-auto rounded-lg bg-panel-2 p-3">{source}</pre>
      </SourceWithOperations>
    </> : grouped?<ConnectorFlow catalog={available} value={grouped} operations={operations} plan={value.plan}
      open={id=>{selectStep(id);setDetail(true);}} results={result?.step_values}/> :
      <FormulaMap key={jump} catalog={available} doc={value.document} plan={value.plan} run={run} presentation={value.presentation} onEdit={onEdit}
      initialStep={selectedStep} onSelectStep={selectStep} stepLink={skill && onEdit?id=>"?"+new URLSearchParams({page:"skills",skill,tab:"formula",
        formula:value.formula,version:String(value.version),step:id}):undefined}
      example={example} sources={sources} trial={result} operations={operations}/>}
    <details className="text-muted"><summary>Как построена схема</summary>
      {composition && <p>Вызов раскрывается в атомы закреплённой версии. Порядок вычислений определяется связями входов и результатов.</p>}
      <p>В режиме отдельных атомов каждая карточка соответствует шагу в исходном коде. Связи и типы результата проверил AtomLoom.</p>
      <p>Подписи и пояснения задаёт автор. Под названием показаны атомы и их возможные действия. Результат вычисления сам по себе не подтверждает действие во внешней системе.</p>
      {value.presentation && <details><summary>Подписи этой версии</summary><pre className="overflow-auto">{pretty(value.presentation)}</pre></details>}
    </details>
    <details className="text-muted"><summary className="cursor-pointer">Хеш плана · {value.hash.slice(0,12)}</summary><code className="break-all">{value.hash}</code></details>
  </section>;
}
