import { createContext, useContext, useEffect, useRef, useState } from "react";
import { btn, field, operationConflict, operationIndex, pretty, type ManagedOperation } from "../loom";
import { atomKey, blank, families, fields, kinds, operatorNames, parseDraft, setPorts, stepOutput, title, type Atom, type Catalog, type Step } from "../formulaEditor";
import { atomOrigin } from "./FormulaMap";
import { atomRegistry } from "../formulaEditor";
import { operationKeywords } from "./OperationDetails";

export const InsertBefore = createContext<{id:string}|undefined>(undefined);
export const PrepareAtom = createContext<()=>boolean>(()=>true);

export default function LoomCatalog({draft,update,catalog,load,error,expanded,operations,libraryOnly}:{draft:string;update:(s:string)=>void;libraryOnly?:boolean;
  expanded?:boolean;catalog?:Catalog;load:()=>void;error:string;operations?:ManagedOperation[]}){
  const [query,search]=useState("");
  const [group,choose]=useState("");
  const [origin,filterOrigin]=useState<"all"|"library"|"local"|"unknown">("all");
  const [tab,show]=useState<"atoms"|"operators">("atoms");
  const [added,report]=useState("");
  const [problem,warn]=useState("");
  const [page,pick]=useState(0);
  const [before,position]=useState("");
  const requested=useContext(InsertBefore);
  const prepareAtom=useContext(PrepareAtom);
  const menu=useRef<HTMLDetailsElement>(null);
  const parsed=parseDraft(draft);
  const steps=parsed?.document.steps??[];
  const {byAtom:handlers,ambiguous}=operationIndex(operations);
  const handler=(key:string)=>handlers.get(key);
  const unavailable=!!before && !steps.some(s=>s.id===before);
  useEffect(()=>{
    if(!requested || !menu.current)return;
    position(requested.id);show("atoms");pick(0);choose("");filterOrigin("all");search("");warn("");report("");
    menu.current.open=true;
    menu.current.scrollIntoView?.({block:"nearest"});
    menu.current.querySelector("input")?.focus({preventScroll:true});
  },[requested]);
  function add(a:Atom){
    const value=draft.trim()?parsed:blank();
    if(!value){warn("Исправьте исходник перед добавлением шага.");return;}
    const doc=value.document;
    const at=before?doc.steps.findIndex(s=>s.id===before):doc.steps.length;
    if(at<0){warn("Шаг удалён. Выберите место для вставки.");return;}
    if(!prepareAtom())return;
    const target=doc.steps[at];
    // An imported draft can contain dangling references. A fresh id must
    // never silently become the source of an existing link or wait.
    const used=new Set(doc.steps.flatMap(s=>[s.id,...s.depends_on??[]]));
    for(const links of [doc.outputs,...doc.steps.map(s=>s.with??{})]){
      for(const link of Object.values(links))if(link.ref?.startsWith("steps."))used.add(link.ref.slice(6));
    }
    let n=doc.steps.length+1;
    while(used.has("step"+n))n++;
    const step:Step={id:"step"+n,use:atomKey(a)};
    setPorts(doc,step,a);
    const previous=doc.steps.at(-1);
    const neighbor=target??previous;
    const section=neighbor && value.presentation?.steps?.[neighbor.id]?.group;
    if(section && value.presentation?.steps)value.presentation.steps[step.id]={group:section};
    const port=Object.keys(a.inputs??{})[0];
    if(target){
      // Document position is visual. The actual scheduling edge is explicit.
      target.depends_on=[...target.depends_on??[],step.id];
    }else if(previous && port && Object.keys(a.inputs).length===1 && stepOutput(previous,catalog)===a.inputs[port]){
      step.with={[port]:{ref:"steps."+previous.id}};
      if(Object.keys(doc.outputs).length===1 && doc.outputs.result?.ref==="steps."+previous.id){
        doc.outputs.result={ref:"steps."+step.id};delete value.expected.result;
      }
    }
    doc.steps.splice(at,0,step);
    if(!target && !Object.keys(doc.outputs).length)doc.outputs.result={ref:"steps."+step.id};
    update(pretty(value));position("");warn("");report("Добавлен шаг "+(at+1)+" · "+title(a.name));
    requestAnimationFrame(()=>{
      const row=menu.current?.parentElement?.querySelector<HTMLDetailsElement>("#loom-step-"+step.id);
      if(row && menu.current){
        const stage=row.closest<HTMLDetailsElement>(".loom-stage");
        if(stage)stage.open=true;
        menu.current.open=false;row.open=true;
        row.querySelector("summary")?.focus({preventScroll:true});row.scrollIntoView?.({block:"nearest"});
      }
    });
  }
  const needle=query.trim().toLowerCase();
  const allAtoms=catalog?.atoms??[];
  const registry=(a:Atom)=>{
    if(ambiguous.has(atomKey(a)))return "unknown";
    const source=atomRegistry(atomKey(a),catalog);
    return source==="assistant" || handlers.has(atomKey(a))?"local":source;
  };
  const localCount=allAtoms.filter(a=>registry(a)==="local").length;
  const libraryCount=allAtoms.filter(a=>registry(a)==="library").length;
  const unknownCount=allAtoms.length-localCount-libraryCount;
  const inScope=origin==="all"?allAtoms:allAtoms.filter(a=>registry(a)===origin);
  const groups=[...new Set(inScope.map(a=>a.name.split(".")[0]))].sort();
  const atoms=inScope.filter(a=>{
    const family=a.name.split(".")[0];
    const operation=handler(atomKey(a));
    return (!group || group===family) &&
      (!needle || [atomKey(a),title(a.name),operationKeywords(operation),
        families[family],kinds[a.output],...Object.keys(a.inputs??{})].join(" ").toLowerCase().includes(needle));
  });
  const ops=catalog?.operators.filter(o=>[o.name,operatorNames[o.name],o.summary].join(" ").toLowerCase().includes(needle))??[];
  const perPage=12;
  const sources=[["all","Все",allAtoms.length],["library","Библиотека AtomLoom",libraryCount],
    ["local","Ассистент",localCount],["unknown","Источник не подтверждён",unknownCount]] as const;
  return <details ref={menu} open={expanded||undefined} className="loom-catalog rounded-lg border border-edge p-3 text-xs"
    onToggle={e=>{if(e.currentTarget.open && !catalog)load();}}>
    <summary className="cursor-pointer font-semibold text-accent-2">Добавить шаг · атомы и операторы</summary>
    {error?<p role="alert">{error} <button onClick={load}>Повторить</button></p>:!catalog?<p>Загружаю каталог…</p>:<>
      <div className="my-2 flex flex-wrap gap-2 items-center">
        <div className="formula-switch">
          <button aria-pressed={tab==="atoms"} onClick={()=>{show("atoms");search("");pick(0);}}>Атомы · {catalog.atoms.length}</button>
          <button aria-pressed={tab==="operators"} onClick={()=>{show("operators");search("");}}>Операторы · {catalog.operators.length}</button>
        </div>
        <button className="ml-auto text-accent-2" onClick={()=>{choose("");pick(0);load();}}>Обновить каталог</button>
      </div>
      {tab==="atoms"?libraryOnly?<p className="text-muted">Здесь доступны вычисления из библиотеки AtomLoom. Доступ к внешним системам задаётся в скиле.</p>:<>
        <div role="group" aria-label="Источник атомов" className="formula-switch max-w-full flex-wrap">
          {sources.filter(([key])=>key!=="unknown" || unknownCount).map(([key,name,count])=><button type="button" key={key} aria-pressed={origin===key}
            onClick={()=>{filterOrigin(key);choose("");pick(0);}}>{name} · {count}</button>)}
        </div>
        <p className="mt-1 text-muted">В разделе «Ассистент» собраны локальные атомы и подключения. Нажмите на действие, чтобы добавить шаг.</p>
      </>:<p className="text-muted">Оператор задаёт порядок выполнения. Выберите его в настройках шага. Для ветвлений и повторов подходят только вычисления без внешних действий.</p>}
      <div className="my-2 flex flex-wrap gap-2">
        <input aria-label="Поиск атома" placeholder="Поиск по действию или имени" value={query} className={field+" flex-1 basis-44"}
          onChange={e=>{search(e.target.value);pick(0);}}/>
        {tab==="atoms" && <select className={field+" flex-1 basis-44"} aria-label="Группа атомов" value={group} onChange={e=>{choose(e.target.value);pick(0);}}>
          <option value="">Все группы</option>
          {groups.map(g=><option key={g} value={g}>{families[g]??g} · {g}</option>)}
        </select>}
      </div>
      {tab==="atoms"?<>
        <label className="block my-2">Куда вставить шаг
          <select className={field} aria-label="Куда вставить шаг" value={before} aria-invalid={unavailable}
            onChange={e=>{position(e.target.value);warn("");report("");}}>
            <option value="">В конец формулы</option>
            {unavailable && <option value={before}>Шаг удалён. Выберите другое место</option>}
            {steps.map((s,i)=><option key={s.id} value={s.id}>Перед шагом {i+1} · {parsed?.presentation?.steps?.[s.id]?.title||title(s.use,catalog)}</option>)}
          </select>
        </label>
        {before && !unavailable && <p className="mb-2 text-muted">Выбранный шаг дождётся нового действия. Его входы не изменятся. Чтобы передать результат, выберите новый шаг как источник данных.</p>}
        <div className="flow-choices max-h-80 overflow-y-auto" key={origin+group+query+page}>
          {atoms.slice(page*perPage,(page+1)*perPage).map(a=>{
            const operation=handler(atomKey(a));
            const effect=a.effect;
            return <button type="button" key={atomKey(a)} disabled={unavailable} className={btn+" text-left"} onClick={()=>add(a)}>
              <strong>{title(a.name)}</strong><code className="block text-muted">{atomKey(a)}</code>
              {ambiguous.has(atomKey(a))?<small className="block text-warn">{operationConflict}</small>:
                <small className="block text-accent-2">{operation?"Адаптер ассистента · "+operation.action:atomOrigin(atomKey(a),catalog)}</small>}
              <span>{Object.entries(a.inputs??{}).map(([k,v])=>(fields[k]??k)+" ("+(kinds[v]??v)+")").join(", ")||"Без входов"} → {kinds[a.output]??a.output}</span>
              {(operation?.effect==="external" || operation?.effect==="write") && <span className="text-warn">Исполнитель может изменить данные</span>}
              {effect==="external" || effect==="write"?<span className="text-warn">Может изменить данные при рабочем запуске</span>:
                effect==="read"?<span>Атом · чтение</span>:effect!=="pure" && <span className="text-warn">Тип действия неизвестен</span>}
            </button>;
          })}
        </div>
        <div className="flex items-center justify-between gap-2 mt-2">
          <span>{atoms.length?page*perPage+1+"–"+Math.min((page+1)*perPage,atoms.length)+" из "+atoms.length:"Совпадений нет"}</span>
          {atoms.length>perPage && <div className="flex gap-2"><button disabled={!page} className={btn} onClick={()=>pick(page-1)}>Назад</button>
            <button className={btn} disabled={(page+1)*perPage>=atoms.length} onClick={()=>pick(page+1)}>Дальше</button></div>}
        </div>
        <p className="mt-2 text-muted">«Обновить каталог» перечитает список сервиса. Новые атомы из библиотеки появятся после обновления движка.</p>
        {added && <p role="status" className="text-ok">{added}</p>}
        {problem && <p role="alert">{problem}</p>}
      </>:<div className="max-h-64 space-y-2 overflow-auto">{ops.map(op=><div className="border-b border-edge pb-2" key={op.name}>
        <strong>{operatorNames[op.name]??op.summary}</strong> <code>{op.name}</code>
        <p className="text-muted">{[...op.required,...Object.keys(op.with??{})].map(k=>k==="cases"?"Ветви":fields[k]??k).join(" · ")||"Без обязательных параметров"}</p>
      </div>)}{!ops.length && <p>Совпадений нет</p>}</div>}
    </>}
  </details>;
}
