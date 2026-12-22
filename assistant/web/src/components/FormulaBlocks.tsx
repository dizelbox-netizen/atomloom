import {useId,useRef,useState} from "react";
import {loomApi} from "../api";
import {btn,field,message,pretty,type ManagedOperation} from "../loom";
import {kinds,title,type Draft,type Catalog} from "../formulaEditor";
import {checkConnector,connectorSources,extractConnector,insertConnector,isActiveOperation,type Connector} from "../formulaBlocks";
import {sameResult} from "../loomDraft";
import ConnectorSettings from "./ConnectorSettings";
import {AuthorLabel, ContractLine, PortName, stepFacts} from "./StepFacts";

const keyOf=(x:Connector)=>x.name+"@"+x.version;
function optionLabel(x:Connector,rows:Connector[]){
  const duplicate=rows.some(other=>other.name!==x.name && other.connector===x.connector &&
    other.title===x.title && other.version===x.version);
  return x.title+" · v"+x.version+(x.connection_kind?" · "+x.connection_kind.toUpperCase():"")+
    (duplicate?" · "+x.name:"");
}
type Props={draft:Draft;catalog?:Catalog;operations?:ManagedOperation[];update:(text:string)=>void;onInsert?:(items:Connector[])=>void};
export default function FormulaBlocks({draft,catalog,operations,update,onInsert}:Props){
  const [items,setItems]=useState<Connector[]>();
  const [group,groupBy]=useState("");
  const [selected,pick]=useState("");
  const [values,map]=useState<Record<string,string>>({});
  const [creating,create]=useState(false);
  const [destination,setDestination]=useState("");
  const [connector,setConnector]=useState("");
  const [label,setLabel]=useState("");
  const [start,from]=useState(0), [end,to]=useState(-1);
  const [error,warn]=useState(""),[notice,report]=useState("");
  const [busy,work]=useState(false);
  const list=useId();
  const request=useRef(0);
  // The server can replay a completed save if the response was lost.
  const pendingNames=useRef(new Map<string,string>());
  const groups=[...new Set(items?.map(x=>x.connector))];
  const chosen=groups.includes(group)?group:groups[0];
  const options=items?.filter(x=>x.connector===chosen)??[];
  const block=options.find(x=>keyOf(x)===selected)??options[0];
  const steps=draft.document.steps;
  const last=end<0?steps.length-1:end;
  // Captions and system names are editable. Only a selected record ID can
  // extend a version history, and a refresh must not silently change its base.
  const latest=new Map<string,Connector>();
  for(const item of items??[])if(!item.builtin && item.version>(latest.get(item.name)?.version??0))
    latest.set(item.name,item);
  const targets=Array.from(latest.values());
  const target=targets.find(x=>keyOf(x)===destination);
  const stale=!!destination && !target;
  const validRange=start>=0 && start<=last && last<steps.length;
  const example=block?.builtin && block.sample && block.expected;
  function clear(){report("");warn("");}
  function select(key:string){pick(key);map({});clear();}
  function chooseDestination(key:string){
    clear();
    setDestination(key);
    const row=targets.find(x=>keyOf(x)===key);
    if(row){setConnector(row.connector);setLabel(row.title);}
  }
  async function load(){
    const seq=++request.current;
    clear();work(true);
    try{
      const items=await loomApi<Connector[]>("/blocks");
      if(seq!==request.current)return;
      if(!Array.isArray(items))throw Error("Обновите сервер для работы с коннекторами.");
      setItems(items.filter(isActiveOperation));map({});
    }catch(e){if(seq===request.current)warn(message(e));}
    finally{if(seq===request.current)work(false);}
  }
  async function save(){
    if(!catalog || !items || !connector.trim() || !label.trim() || !validRange || stale)return;
    clear();work(true);
    try{
      const extracted=extractConnector(draft,catalog,start,last,target?.name??"",operations);
      const body={...extracted,...(target?.connection_kind?{connection_kind:target.connection_kind}:{}),
        connector:target?.connector??connector.trim(),title:label.trim(),rev:target?.rev??0};
      // A retry of the same new document must reuse its ID. Different steps
      // with the same caption are separate documents, even after a lost reply.
      const key=target?"":JSON.stringify(body);
      if(key){
        body.document.name=pendingNames.current.get(key)??"block-"+crypto.randomUUID();
        pendingNames.current.set(key,body.document.name);
      }
      const saved=await loomApi<Connector>("/save-block",body);
      if(saved.name!==body.document.name || saved.builtin || !saved.version ||
          saved.connector!==body.connector || saved.title!==body.title || saved.connection_kind!==body.connection_kind ||
          !sameResult(saved.document,body.document) || !sameResult(saved.presentation,body.presentation))
        return warn("Сервер не подтвердил сохранение выбранной формулы. Обновите список и проверьте версию.");
      if(key)pendingNames.current.delete(key);
      setItems([saved,...items.filter(x=>keyOf(x)!==keyOf(saved)).map(x=>x.name===saved.name?{...x,rev:saved.rev}:x)]);
      groupBy(saved.connector);select(keyOf(saved));setDestination("");create(false);
      report("Сохранена формула «"+saved.title+"» v"+saved.version+". Черновик скила не изменён.");
    }catch(e){warn(message(e));}finally{work(false);}
  }
  function insert(){
    if(!block || !catalog)return;
    clear();
    try{
      const d=insertConnector(draft,catalog,block,values,operations);
      if(items)onInsert?.(items);
      update(pretty(d));
      report("Добавлено шагов · "+block.document.steps.length+". "+(steps.length?"Выберите их результаты в следующих шагах или выходах.":"Проверьте входные данные и результат."));
    }catch(e){warn(message(e));}
  }
  async function test(){
    if(!block || !catalog || !example)return;
    work(true);clear();
    try{
      checkConnector(block,catalog,operations);
      const r=await loomApi<{outputs:unknown;status:string;hash:string;completed?:number;total?:number}>("/simulate",
        {document:block.document,sample:block.sample});
      if(r.status!=="succeeded" || (block.hash && r.hash!==block.hash) ||
        (r.total!==undefined && r.total!==block.document.steps.length) ||
        (r.completed!==undefined && r.completed!==block.document.steps.length) ||
        !sameResult(r.outputs,block.expected))throw Error("Не удалось подтвердить результат примера. Проверьте версию и эталон.");
      report("Ответ совпал с эталоном. Внешние действия отключены.");
    }catch(e){warn(message(e));}finally{work(false);}
  }
  const range=creating && steps.map((s,i)=><option key={s.id} value={i}>{i+1} · {draft.presentation?.steps?.[s.id]?.title||title(s.use,catalog)}</option>);
  const spans:{name:string;start:number;end:number}[]=[];
  if(creating)steps.forEach((s,i)=>{
    const name=draft.presentation?.steps?.[s.id]?.group;
    if(!name)return;
    const prior=spans.at(-1);
    if(prior && prior.name===name && prior.end===i-1)prior.end=i;
    else spans.push({name,start:i,end:i});
  });
  return <details className="loom-fold" onToggle={e=>{if(e.currentTarget.open && !items && !busy)void load();}}>
    <summary>Коннекторы · вставить или сохранить формулу</summary>
    <p className="text-muted">Коннектор объединяет операции одной системы. Условия запуска и выбор следующего шага задайте атомами в скиле.</p>
    <fieldset disabled={busy} className="min-w-0 space-y-2">
      <div className="flex flex-wrap gap-2 items-center">
        <button type="button" className={btn} aria-pressed={!creating} onClick={()=>{clear();setDestination("");create(false);}}>Выбрать формулу</button>
        {!!steps.length && <button type="button" className={btn} aria-pressed={creating} onClick={()=>{create(true);clear();}}>Сохранить свои шаги</button>}
        <button type="button" className="ml-auto text-accent-2" onClick={()=>void load()}>Обновить список</button>
      </div>
      {creating && steps.length>0 ? <>
        <label className="block">Куда сохранить<select className={field} value={destination} onChange={e=>chooseDestination(e.target.value)}>
          <option value="">Новая формула</option>
          {stale && <option disabled value={destination}>Версия изменилась · {destination}</option>}
          {targets.map(x=><option key={x.name} value={keyOf(x)}>{x.connector} · {optionLabel(x,targets)}</option>)}
        </select></label>
        {stale?<p role="alert">Список версий изменился. Выберите формулу заново.</p>:
          target?<p className="text-muted [overflow-wrap:anywhere]">Новая версия для <code>{target.name}</code>.
            {target.connection_kind && " Тип подключения сохранится · "+target.connection_kind.toUpperCase()+"."}</p>:
            <p className="text-muted">Даже если название совпадает, у новой формулы будет своя история версий.</p>}
        <label className="block">Система<input list={list} className={field} disabled={!!destination} maxLength={80} placeholder="Например, ChatZone" value={connector} onChange={e=>{clear();setConnector(e.target.value);}}/></label>
        <datalist id={list}>{groups.map(x=><option key={x} value={x}/>)}</datalist>
        <label className="block">Название формулы<input className={field} maxLength={160} value={label} placeholder="Например, Проверить реакцию" onChange={e=>{clear();setLabel(e.target.value);}}/></label>
        {!!spans.length && <label className="block">Группа шагов<select className={field} value={spans.findIndex(s=>s.start===start && s.end===last)}
          onChange={e=>{clear();const chosen=spans[Number(e.target.value)];from(chosen?.start??0);to(chosen?.end??-1);if(chosen && !destination)setLabel(chosen.name);}}>
          <option value={-1}>Выбрать диапазон вручную</option>
          {spans.map((s,i)=><option key={s.start} value={i}>{s.start+1}–{s.end+1} · {s.name}</option>)}
        </select></label>}
        <div className="grid gap-2 sm:grid-cols-2">
          <label className="min-w-0">С шага<select className={field} value={start} onChange={e=>{clear();from(Number(e.target.value));}}>{range}</select></label>
          <label className="min-w-0">По шаг включительно<select className={field} value={last} onChange={e=>{clear();to(Number(e.target.value));}}>{range}</select></label>
        </div>
        {!validRange && <p role="alert">Конец диапазона должен идти после начала или совпадать с ним.</p>}
        <p>Ссылки на другие шаги станут входами. Константы останутся в формуле. Примеры скила и результаты запусков не сохраняются.</p>
        <button type="button" className={btn} onClick={()=>void save()} disabled={!items||!catalog||!connector.trim()||!label.trim()||!validRange||stale}>
          {target?"Сохранить новую версию после v"+target.version:"Сохранить в коннектор"}</button>
      </> : block ? <>
          <label className="block">Коннектор<select className={field} value={chosen} onChange={e=>{groupBy(e.target.value);select("");}}>
            {groups.map(x=><option key={x}>{x}</option>)}</select></label>
          <ConnectorSettings key={block.connector} connector={block.connector} kind={block.connection_kind}/>
          <label className="block">Формула коннектора<select className={field} value={keyOf(block)} onChange={e=>select(e.target.value)}>
            {options.map(x=><option key={keyOf(x)} value={keyOf(x)}>{optionLabel(x,options)}</option>)}</select></label>
        <div className="space-y-1" aria-label="Что входит в формулу коннектора">
          <ContractLine facts={stepFacts(catalog,undefined,operations)(block.document.steps)}/>
          <p>Шагов · {block.document.steps.length}</p>
          {Object.keys(block.document.outputs).map(k=><div key={k}>Выход · <PortName name={k} caption={block.presentation.outputs?.[k]}/></div>)}
        </div>
        <details key={keyOf(block)}><summary className="cursor-pointer text-accent-2">Показать атомы и исходный код</summary>
          <ol className="list-decimal pl-5">{block.document.steps.map(s=><li key={s.id}>{block.presentation.steps?.[s.id]?.title && <AuthorLabel/>}{block.presentation.steps?.[s.id]?.title||title(s.use,catalog)} · <code>{s.use}</code></li>)}</ol>
          <pre className="max-h-56 overflow-auto">{pretty(block.document)}</pre>
          {example && <pre className="max-h-56 overflow-auto">{pretty({пример:block.sample,эталон:block.expected})}</pre>}
        </details>
        {Object.entries(block.document.inputs).map(([k,kind])=>
          <label key={k} className="block">{block.presentation.inputs?.[k]||k} · {kinds[kind]||kind}
            <select className={field} value={Object.hasOwn(values,k)?values[k]:""} onChange={e=>{clear();map({...values,[k]:e.target.value});}}>
              <option value="">Добавить вход формулы</option>
              {catalog && connectorSources(draft,catalog,kind).map(o=><option key={o.ref} value={o.ref}>{o.label}</option>)}
            </select>
          </label>)}
        <div className="flex flex-wrap gap-2"><button type="button" className={btn+" flow-primary"} disabled={!catalog} onClick={insert}>Вставить копию и редактировать</button>
          {example && <button type="button" className={btn} disabled={!catalog} onClick={()=>void test()}>Проверить пример без отправки</button>}</div>
      </>:items && <p>Пока нет формул. Соберите несколько шагов и сохраните их в коннектор.</p>}
      {!catalog && <p className="text-muted">Для сохранения и вставки нужен каталог атомов. Откройте «Добавить шаг» и обновите каталог.</p>}
    </fieldset>
    {busy && <p>Загрузка…</p>}
    {notice && <p role="status" className="text-ok">{notice}</p>}
    {error && <p role="alert">{error}</p>}
  </details>;
}
