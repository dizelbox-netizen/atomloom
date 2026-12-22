import FormulaEffects, {StepContract} from "./FormulaEffects";
import { useId, useRef, useState } from "react";
import { loomApi } from "../api";
import { expandFormula } from "../formulaComposition";
import { btn, field, operationIndex, pretty, type ManagedOperation } from "../loom";
import { atomIndex, atomKey, defaults, draftError, fields, kinds, linksOf, operatorNames, parseDraft, setPorts, stepOutput, title,
  type Catalog, type Step, type Atom, type Link, type Draft } from "../formulaEditor";
import { atomOrigin, CompactTitle, StepDensity } from "./FormulaMap";
import { AuthorLabel, ContractLine, stepFacts } from "./StepFacts";
import FormulaBlocks from "./FormulaBlocks";
import ConnectorFlow,{compositionFor,CompositionCode,CompositionSwitch} from "./ConnectorFlow";
import {connectorAtoms, type Connector} from "../formulaBlocks";
import FormulaValue from "./FormulaValue";
import FormulaExample from "./FormulaExample";
import { formulaValueError, parseFormulaJSON } from "../formulaJSON";
import { InsertBefore, PrepareAtom } from "./LoomCatalog";
import OperationDetails, { operationKeywords, SourceWithOperations } from "./OperationDetails";
import ResultLinks from "./ResultLinks";

const idPattern=/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/;
function samePorts(a:Atom,b:Atom){
  return a.output===b.output && Object.keys(a.inputs??{}).length===Object.keys(b.inputs??{}).length &&
    Object.entries(a.inputs??{}).every(([k,v])=>b.inputs?.[k]===v);
}

function Operation({catalog,atom,step,save}:{catalog:Catalog;atom:Atom;step:Step;save:(op:string)=>void}){
  const control=step.control;
  const op=control?.op??"call";
  const meta=catalog.operators.find(o=>o.name===op);
  const [branch,name]=useState("");
  const targets=catalog.atoms.filter(a=>a.effect==="pure" && samePorts(atom,a));
  const multi=op==="parallel" || op==="switch";
  const allowed=(key:string)=>{
    if(key==="iterate")return atom.inputs?.state==="object" && atom.output==="object";
    if(!["map","foreach","filter","find","fold","scan"].includes(key))return true;
    if(atom.inputs?.item!=="object"||atom.inputs?.items)return false;
    if(key==="filter"||key==="find")return atom.output==="bool";
    return !["fold","scan"].includes(key)||atom.inputs?.state===atom.output;
  };
  if(atom.effect!=="pure")return <p className="text-muted">Оператор <code>{op}</code> задаётся в исходном коде.</p>;
  return <>
    <label className="block">Как выполнить шаг
      <select className={field} aria-label={"Оператор "+step.id} value={op} onChange={e=>{
        const next=e.target.value;
        const info=catalog.operators.find(o=>o.name===next);
        if(next==="call")delete step.control;
        else{
          step.control={op:next};
          for(const k of info?.required??[]){
            step.control[k]=k==="cases"?{[next==="switch" || next==="parallel"?"branch":"else"]:step.use}:k==="timeout_ms"?1000:1;
          }
        }
        save(next);
      }}>
        {!catalog.operators.some(o=>o.name==="call") && <option value="call">Выполнить один раз</option>}
        {catalog.operators.map(o=><option key={o.name} value={o.name} disabled={!allowed(o.name)}>{operatorNames[o.name]??o.summary} · {o.name}</option>)}
      </select>
    </label>
    {control && meta && <>
      {[...meta.required,...meta.optional??[]].filter(k=>k!=="cases").map(k=><label className="block" key={k}>{fields[k]??k}
        {k==="collect"?<input type="checkbox" checked={!!control[k]} onChange={e=>{control[k]=e.target.checked;save(op);}}/>:
          <input className={field} type="number" min={meta.required.includes(k)?1:0} value={String(control[k]??"")}
            onChange={e=>{if(!e.target.value)delete control[k];else control[k]=Number(e.target.value);save(op);}}/>}
      </label>)}
      {control.cases && <div className="space-y-2">
        <p>Для веток подходят атомы с такими же входами и результатом.</p>
        {Object.entries(control.cases).map(([k,v])=><div className="flex items-end gap-2" key={k}>
          <label className="flex-1 min-w-0">{k==="else"?"Иначе":"Ветка · "+k}
            <select className={field} value={v} onChange={e=>{control.cases![k]=e.target.value;save(op);}}>
              {!targets.some(a=>atomKey(a)===v) && <option value={v} disabled>Недоступно · {v}</option>}
              {targets.map(a=><option key={atomKey(a)} value={atomKey(a)}>{title(a.name)} · {atomKey(a)}</option>)}
            </select></label>
          {multi && Object.keys(control.cases!).length>1 && <button className={btn} onClick={()=>{delete control.cases![k];save(op);}}>Убрать</button>}
        </div>)}
        {multi && <div className="flex gap-2"><input className={field} placeholder="Имя ветки" value={branch} onChange={e=>name(e.target.value)}/>
          <button className={btn} disabled={!idPattern.test(branch)||branch==="main"||Object.hasOwn(control.cases,branch)}
            onClick={()=>{control.cases![branch]=step.use;name("");save(op);}}>Добавить ветку</button></div>}
      </div>}
    </>}
  </>;
}

function StepSearch({steps,caption,handlers,jump,children}:{steps:Step[];caption:(step:Step)=>string;handlers:Map<string,ManagedOperation>;
  jump:(id:string)=>void;children:React.ReactNode}){
  const [query,search]=useState("");
  const needle=query.trim().toLowerCase();
  const number=/^#?\d+$/.test(needle)?Number(needle.replace("#","")):undefined;
  const matches=needle?steps.flatMap((step,index)=>{
    const name=caption(step);
    const match=number===undefined?[step.id,step.use,name,operationKeywords(handlers.get(step.use))].some(text=>text.toLowerCase().includes(needle)):number===index+1;
    return match?[{step,name,index}]:[];
  }):[];
  function go(id:string){search("");jump(id);}
  return <div className="formula-index flow-tools">
    {children}
    <nav aria-label="Переход к шагу" className="min-w-0 flex-1 basis-60">
      <div className="flow-tools">
      <input type="search" aria-label="Найти шаг в редакторе" value={query}
        placeholder="Номер, название, ID или атом" onChange={e=>search(e.target.value)}
        onKeyDown={e=>{if(e.key==="Enter" && !e.nativeEvent.isComposing){e.preventDefault();if(matches.length)go(matches[0].step.id);}}}/>
      {needle && <span role="status">{matches.length?"Найдено · "+matches.length:"Совпадений нет"}</span>}
    </div>
    {!!matches.length && <div className="formula-jumps">
      {matches.map(({step,name,index})=><button key={step.id} type="button" aria-label={"Перейти к шагу "+step.id} onClick={()=>go(step.id)}>
        <span>{index+1}</span>{name} <code className="text-muted">{step.use}</code>
      </button>)}
    </div>}
    </nav>
  </div>;
}

export default function StepEditor({text,update,catalog,loadCatalog,children,raw,setRaw,operations,connectorEditor,standalone,stageOnly,onInsert,library,focusAtom,compositionText,editCode}:{text:string;update:(s:string)=>void;connectorEditor?:boolean;standalone?:boolean;stageOnly?:boolean;
  loadCatalog?:()=>Promise<Catalog|undefined>;
  library?:Connector[];focusAtom?:boolean;compositionText?:string;editCode?:(s?:string)=>void;
  onInsert?:(items:Connector[])=>void;
  raw:boolean;setRaw:(value:boolean)=>void;catalog?:Catalog;children?:React.ReactNode;operations?:ManagedOperation[]}){
  const [input,setInput]=useState("");
  const [kind,setKind]=useState("string");
  const [output,setOutput]=useState("");
  const [problem,warn]=useState("");
  const [importing,waitForLibrary]=useState(false);
  const fullSource=useRef<HTMLTextAreaElement>(null);
  const [requested,insert]=useState<{id:string}>();
  const [selectedStep,selectStep]=useState("");
  const [cards,showCards]=useState(false);
  const [detail,setDetail]=useState(!!focusAtom || (raw && compositionText===undefined));
  // Keep opened editors mounted so their uncommitted invalid text survives
  // collapsing a group. Validate unopened rows without building every menu.
  const [opened,remember]=useState<Set<string>>(()=>new Set());
  const root=useRef<HTMLDivElement>(null);
  const groupList=useId();
  const d=parseDraft(text);
  const composition=d && editCode && compositionFor(d,library,catalog,operations);
  const grouped=!detail && composition;
  const pending=compositionText!==undefined;
  const doc=d?.document;
  const steps=doc?.steps??[];
  const large=steps.length>=20;
  const compact=large && !cards;
  const save=()=>{warn("");update(pretty(d));};
  const {byAtom:handlers,ambiguous}=operationIndex(operations);
  const facts=stepFacts(catalog,undefined,operations);
  const blockedFor=linksOf(steps);
  const numbers=new Map(steps.map((s,i)=>[s.id,i+1]));
  const captionOf=(s:Step)=>d?.presentation?.steps?.[s.id]?.title||title(s.use,catalog);
  const stepName=(id:string)=>numbers.has(id)?"Шаг "+numbers.get(id)+" · "+captionOf(steps[numbers.get(id)!-1]):"Шаг не найден · "+id;
  const sections:{group:string;start:number;steps:Step[]}[]=[];
  for(const [i,s] of steps.entries()){
    const group=d?.presentation?.steps?.[s.id]?.group?.trim()??"";
    const last=sections.at(-1);
    if(last?.group===group)last.steps.push(s);
    else sections.push({group,start:i,steps:[s]});
  }
  const groups=[...new Set(sections.map(s=>s.group).filter(Boolean))];
  function expandGroups(open:boolean){
    root.current?.querySelectorAll<HTMLDetailsElement>(".loom-stage").forEach(group=>{group.open=open;});
  }
  function reveal(id:string,focus:boolean){
    const row=Array.from(root.current?.querySelectorAll<HTMLDetailsElement>(".flow-step")??[]).find(el=>el.id==="loom-step-"+id);
    if(!row)return;
    const stage=row.closest<HTMLDetailsElement>(".loom-stage");
    if(stage)stage.open=true;
    row.open=true;
    if(focus){
      row.querySelector("summary")?.focus({preventScroll:true});
      row.scrollIntoView?.({block:"start"});
    }
  }
  function caption(group:"inputs"|"outputs",key:string){
    if(!d)return null;
    return <label className="block">Подпись {group==="inputs"?"входа":"результата"} «{key}»
      <input className={field} maxLength={160} placeholder={key} value={d.presentation?.[group]?.[key]??""}
        onChange={e=>{const p=d.presentation??={};(p[group]??={})[key]=e.target.value;save();}}/></label>;
  }
  function users(ref:string){
    return [...steps.filter(s=>Object.values(s.with??{}).some(x=>x?.ref===ref)).map(s=>s.id),
      ...Object.entries(doc!.outputs).filter(([,b])=>b?.ref===ref).map(([k])=>"результат "+k)];
  }
  const all=[...Object.entries(doc?.inputs??{}).map(([k,type])=>({ref:"inputs."+k,type,name:"Вход · "+(d?.presentation?.inputs?.[k]||k)})),
    ...steps.map(s=>({ref:"steps."+s.id,type:stepOutput(s,catalog),name:stepName(s.id)}))];
  function available(source:typeof all[number],exclude:string,type?:string){
    return !(source.ref.startsWith("steps.") && blockedFor(exclude).has(source.ref.slice(6))) &&
      (!type || !source.type || source.type===type);
  }
  function binding(label:string, value:Link, exclude:string, change:(b:Link)=>void,type?:string){
    const choices=all.filter(x=>available(x,exclude,type));
    const missing=value?.ref && !choices.some(x=>x.ref===value.ref);
    if(!value || typeof value!=="object" || Object.keys(value).some(k=>!["value","ref"].includes(k)))
      return <p key={label} className="text-warn">Проверьте поле {label} в исходнике.</p>;
    return <div key={label} className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
      <span>{exclude && Object.hasOwn(fields,label)?fields[label]:label}{type && <small className="block text-muted">{label} · {kinds[type]??type}</small>}</span>
      <div className="min-w-0 space-y-1"><select aria-label={"Источник "+label} className={field} value={value.ref??""}
        aria-invalid={!!missing} onChange={e=>{change(e.target.value?{ref:e.target.value}:{value:type?defaults[type]:""});save();}}>
        <option value="">Задать значение</option>
        {missing && <option value={value.ref}>Нет подходящего источника · {value.ref}</option>}
        {choices.map(x=><option key={x.ref} value={x.ref}>{x.name}</option>)}
      </select>
      {!value.ref && <FormulaValue label={"Значение "+label} kind={type} value={value.value} change={v=>{change({value:v});save();}}/>}</div>
    </div>;
  }
  function validEdits(){
    const bad=root.current?.querySelector<HTMLElement>('[data-pending-input="true"]');
    if(!bad)return true;
    for(let el=bad.parentElement;el && el!==root.current;el=el.parentElement)
      if(el instanceof HTMLDetailsElement)el.open=true;
    bad.focus();warn("Исправьте значение перед переключением вида.");return false;
  }
  async function importSource(){
    try{
      const document=parseFormulaJSON(text) as Draft["document"];
      const sample=Object.fromEntries(Object.entries(document.inputs).map(([k,t])=>[k,defaults[t]]));
      let value=pretty({document,sample,expected:{}});
      if(!connectorEditor && onInsert && document.steps.some(s=>s && Object.hasOwn(s,"call"))){
        waitForLibrary(true);
        const [items,registry]=await Promise.all([loomApi<Connector[]>("/blocks?include_archived=true"),catalog??loadCatalog?.()]);
        if(fullSource.current?.value!==text)return;
        if(!Array.isArray(items))throw new SyntaxError("Не удалось получить версии коннекторов.");
        if(!registry?.origins)throw new SyntaxError("Не удалось сверить версии атомов. Обновите каталог и повторите импорт.");
        const draft=expandFormula(document,items,{document:{...document,steps:[]},sample,expected:{}},connectorAtoms(registry,operations));
        value=pretty(draft);
        onInsert(items);setDetail(false);
      }
      if(parseDraft(value)){update(value);setRaw(false);warn("");return;}
    }catch(e){
      if(e instanceof SyntaxError){warn(e.message);return;}
    }finally{waitForLibrary(false);}
    warn("Вставьте документ с полями schema, name, inputs, steps и outputs.");
  }
  return <div className="space-y-3 text-xs" ref={root}>
    <div className="flow-tools"><div className="formula-switch">
      <button aria-pressed={!raw && !!d} disabled={!d||pending} onClick={()=>{
        setRaw(false);
        if(raw && selectedStep)requestAnimationFrame(()=>reveal(selectedStep,true));
      }}>Визуальный редактор</button>
      <button aria-pressed={raw || !d} onClick={()=>{if(!raw && !validEdits())return;insert(undefined);setRaw(true);}}>Исходный код</button>
    </div>
    {composition && <CompositionSwitch detail={detail} disabled={pending} choose={all=>{
      if(!validEdits())return;
      insert(undefined);setDetail(all);warn("");
    }}/>}</div>
    {!connectorEditor && !pending && d && <FormulaEffects draft={d} catalog={catalog} operations={operations}/>}
    {(pending || raw && grouped) && editCode ?
      <CompositionCode value={composition} text={compositionText} edit={editCode} apply={next=>update(pretty(next))}/> :
    raw || !doc || !d ? <>
      <p className="text-muted">{stageOnly?"В document находятся шаги. В sample укажите входные данные этапа. Поле expected оставьте пустым.":standalone
        ?"В document находятся шаги формулы. В sample укажите входные данные примера, а в expected — ожидаемый результат."
        :connectorEditor
        ?"При сохранении коннектор присвоит формуле свой идентификатор. Пример и эталон нужны только для проверки."
        :"Правки сразу сохраняются в этой вкладке. Можно вставить документ из AtomLoom Studio или формулу вместе с примером и эталоном."}</p>
      <SourceWithOperations source={text} steps={steps} operations={operations} selected={selectedStep} select={selectStep}>
        <label className="block">{stageOnly?"Формула и входы этапа · JSON":"Документ, пример и эталон · JSON"}<textarea ref={fullSource} className={field+" font-mono"} rows={17}
          wrap="off" spellCheck={false} value={text} aria-invalid={!d} onChange={e=>{setRaw(true);update(e.target.value);}}/></label>
      </SourceWithOperations>
      {!d && <p role="alert" className="text-warn">{draftError(text)}</p>}
      {!d && <button className={btn} disabled={importing} onClick={()=>void importSource()}>
        {importing?"Сверяю версии…":"Импортировать документ из Studio"}</button>}
      {d && <button className={btn} onClick={()=>update(pretty(d))}>Выровнять код</button>}
      {problem && <p role="alert">{problem}</p>}
    </> :
      <>
        {(!connectorEditor || standalone) && <label className="block">Имя формулы<input className={field} value={doc.name} aria-invalid={!idPattern.test(doc.name)}
          onChange={e=>{doc.name=e.target.value;save();}}/></label>}
        {(!connectorEditor || standalone) && !idPattern.test(doc.name) && <p className="text-warn">Начните имя с латинской буквы. Можно использовать цифры, дефис и подчёркивание. До 64 символов.</p>}
        <details className="loom-fold">
          <summary>Входные данные · {Object.keys(doc.inputs).length}</summary>
          <p>{stageOnly?"Эти значения получит этап. Связанные входы сверяются с ответом предыдущего этапа.":standalone?"Входные данные примера сохранятся вместе с версией. После изменения параметров сверьте адреса в плане.":
            "Укажите параметры, которые получит формула. Для проверки задайте значения примера. При подключении выберите реальные источники."}</p>
          {Object.entries(doc.inputs).map(([k,type])=><div key={k} className="space-y-1">
            <div className="flex items-center gap-2"><b>{d.presentation?.inputs?.[k] && d.presentation.inputs[k]+" · "}{k}</b> {kinds[type]??type}
              <button className="ml-auto text-accent-2" onClick={()=>{
                const refs=users("inputs."+k);
                if(refs.length){warn("Вход используется в "+refs.join(", ")+". Сначала смените источник.");return;}
                delete doc.inputs[k];delete d.sample[k];delete d.presentation?.inputs?.[k];save();
              }}>Убрать вход</button></div>
            {!stageOnly && caption("inputs",k)}
            <FormulaExample kind={type} label={"Пример "+k} value={d.sample[k]} change={v=>{d.sample[k]=v;save();}}/>
          </div>)}
          <div className="flex flex-wrap gap-2">
            <input className={field+" basis-36 grow"} aria-label="Имя входа" placeholder="Например, text" value={input} onChange={e=>setInput(e.target.value)}/>
            <select className={field+" basis-36 grow"} aria-label="Тип входа" value={kind} onChange={e=>setKind(e.target.value)}>
              {(catalog?.kinds??Object.keys(kinds)).map(k=><option key={k} value={k}>{kinds[k]??k}</option>)}
            </select>
            <button className={btn} disabled={!idPattern.test(input)||Object.hasOwn(doc.inputs,input)}
              onClick={()=>{doc.inputs[input]=kind;d.sample[input]=defaults[kind];setInput("");save();}}>Добавить вход</button>
          </div>
        </details>
        {!compact && !grouped && <p className="text-muted">{steps.length?"Откройте шаг, чтобы изменить действие. Порядок выполнения задают источники данных и ожидания.":"Выберите первое действие в каталоге ниже."}</p>}
        {!connectorEditor && !stageOnly && <FormulaBlocks draft={d} catalog={catalog} update={update} operations={operations} onInsert={onInsert}/>}
        {grouped?<ConnectorFlow value={grouped} catalog={catalog} operations={operations} update={update} open={id=>{
          if(!validEdits())return;
          setDetail(true);selectStep(id);requestAnimationFrame(()=>reveal(id,true));
        }}/>:<>
        {large && <StepSearch steps={steps} caption={captionOf} handlers={handlers} jump={id=>reveal(id,true)}>
          <StepDensity cards={cards} choose={showCards}/>
        </StepSearch>}
        {groups.length>0 && <div className="flex flex-wrap gap-2 items-center">
          <button type="button" className={btn} onClick={()=>expandGroups(true)}>Раскрыть группы</button>
          <button type="button" className={btn} onClick={()=>expandGroups(false)}>Свернуть группы</button>
        </div>}
        <datalist id={groupList}>{groups.map(group=><option key={group} value={group}/>)}</datalist>
        {sections.map(({group,start,steps:rows})=>{
          const content=rows.map((step,offset)=>{
          const i=start+offset;
          const atom=catalog && atomIndex(catalog).get(step.use);
          const handler=handlers.get(step.use);
          const type=stepOutput(step,catalog);
          const op=catalog?.operators.find(o=>o.name===step.control?.op);
          const refs=users("steps."+step.id);
          const waits=step.depends_on??[];
          const blocked=blockedFor(step.id);
          const mounted=steps.length<=20 || opened.has(step.id);
          const waiting=mounted?steps.filter(s=>s.depends_on?.includes(step.id)):[];
          const bindings=Object.entries(step.with??{});
          const portType=(k:string)=>op?.with?.[k]??atom?.inputs?.[k];
          const invalid=!mounted && (waits.some(id=>blocked.has(id) || !numbers.has(id)) || bindings.some(([key,b])=>
            b.ref?!all.some(x=>x.ref===b.ref && available(x,step.id,portType(key))):!!formulaValueError(portType(key),b.value)));
          const sources=new Set(bindings.map(([,b])=>b.ref));
          const choices=mounted?steps.filter(s=>!blocked.has(s.id) && !waits.includes(s.id) && !sources.has("steps."+s.id)):[];
          const note=d.presentation?.steps?.[step.id];
          const contract=facts([step]);
          function annotate(key:"title"|"description"|"group",value:string){
            const p=d!.presentation??={}; const data=p.steps??={};
            data[step.id]={...data[step.id],[key]:value};save();
          }
          function regroup(name:string){
            if(group===name.trim())return;
            annotate("group",name.trim());
            requestAnimationFrame(()=>reveal(step.id,false));
          }
          const deps=Object.values(step.with??{}).map(b=>all.find(a=>a.ref===b?.ref)?.name).filter(Boolean);
          const metadata=<>
            <span className="block ml-5 font-normal">{handler?"Адаптер ассистента":atomOrigin(step.use,catalog,ambiguous)}
              <ContractLine facts={contract}/>
            </span>
            <span className="block ml-5 text-muted font-normal">{[...new Set(deps)].join(", ")||"Собственные значения"} → {type?kinds[type]??type:step.id}</span>
            {!!waits.length && <span className="block ml-5 text-muted font-normal">Ждёт завершения · {waits.map(id=>numbers.get(id)??id).join(", ")}</span>}
            {invalid && <span className="block ml-5 text-warn">Проверьте входы и ожидания шага.</span>}
          </>;
          return <details key={step.id} id={"loom-step-"+step.id} className="loom-fold flow-step group/step"
            style={compact?{padding:".28rem .55rem",marginBlock:".22rem",borderRadius:".45rem"}:undefined}
            onToggle={e=>{
              if(!e.currentTarget.open)return;
              if(!mounted)remember(old=>new Set(old).add(step.id));
              if(handler || ambiguous.has(step.use))selectStep(step.id);
            }}>
            <summary aria-invalid={invalid} className={compact?"flex min-w-0":undefined}>
              {compact?<CompactTitle number={i+1} caption={captionOf(step)} author={!!note?.title} facts={contract}>
                {invalid && <span role="img" className="text-warn" aria-label="Проверьте входы и ожидания шага">!</span>}
                <span aria-hidden="true" className="text-muted group-open/step:rotate-90">▸</span>
              </CompactTitle>:<><span className="mr-2 text-accent-2">{i+1}</span>{note?.title && <AuthorLabel/>}{captionOf(step)}{metadata}</>}
            </summary>
            {mounted && <>
            {compact && <div><strong>{captionOf(step)}</strong>{metadata}</div>}
            <StepContract step={step} catalog={catalog}/>
            {handler && <OperationDetails operation={handler}/>}
            {!atom && catalog && <p role="alert" className="text-warn">Такой версии нет в каталоге сервиса. Обновите каталог или измените шаг в исходном коде.</p>}
            {!stageOnly && <><label className="block">Название шага
              <input className={field} placeholder={title(step.use,catalog)} maxLength={160} value={note?.title??""} onChange={e=>annotate("title",e.target.value)}/></label>
            <label className="block">Группа шага
              <input key={group} className={field} aria-label={"Группа шага "+step.id} list={groupList} maxLength={160} defaultValue={group}
                placeholder="Выберите группу или введите название"
                onBlur={e=>regroup(e.target.value)} onKeyDown={e=>{
                  if(e.key==="Escape"){e.preventDefault();e.stopPropagation();e.currentTarget.value=group;}
                  if(e.key==="Enter"){e.preventDefault();e.currentTarget.blur();}
                }}/>
              <span className="text-muted">Соседние шаги с одной группой сворачиваются вместе. Порядок выполнения сохранится.</span>
            </label>
            <label className="block">Пояснение к шагу
              <textarea className={field} placeholder="Зачем нужен шаг и что он должен вернуть" maxLength={1200} rows={2} value={note?.description??""} onChange={e=>annotate("description",e.target.value)}/></label>
            {(note?.title || note?.description) && <p className="text-muted">Название и пояснение задаёт автор формулы. При замене атома эти подписи сохраняются.</p>}</>}
            <p>{refs.length?"Передаёт данные в "+refs.map(id=>numbers.has(id)?"шаг "+numbers.get(id):id).join(", "):"Результат пока нигде не используется"}</p>
            {!!waiting.length && <p>Завершения этого шага ждут · {waiting.map(s=>stepName(s.id)).join(", ")}</p>}
            <ResultLinks document={doc} presentation={d.presentation} roots={[step.id]} select={id=>reveal(id,true)}/>
            {atom && catalog && <>
              <label className="block">Действие с теми же входами и результатом
                <select className={field} value={step.use} onChange={e=>{step.use=e.target.value;save();}}>
                  {catalog.atoms.filter(a=>a.effect===atom.effect && samePorts(a,atom)).map(a=>
                    <option key={atomKey(a)} value={atomKey(a)}>{title(a.name)} · {atomKey(a)}</option>)}
                </select>
              </label>
              <Operation atom={atom} catalog={catalog} step={step} save={next=>{setPorts(doc,step,atom,catalog.operators.find(o=>o.name===next));save();}}/>
            </>}
            {bindings.map(([k,v])=>binding(k,v,step.id,b=>{step.with![k]=b;},portType(k)))}
            <div className="space-y-1">
              <strong>Дождаться шага</strong>
              <p className="text-muted">Ожидание задаёт порядок без передачи данных. Источников данных этот шаг уже дожидается автоматически.</p>
              {waits.map((id,index)=>{
                const invalid=blocked.has(id) || !numbers.has(id);
                return <div key={index} className="flex flex-wrap items-center gap-2">
                  <span aria-invalid={invalid} className={invalid?"text-warn":""}>{stepName(id)}{blocked.has(id)?" · циклическое ожидание":""}</span>
                  <button type="button" className="text-accent-2" aria-label={"Убрать ожидание "+id+" для "+step.id} onClick={()=>{
                    step.depends_on=waits.filter((_,i)=>i!==index);
                    if(!step.depends_on.length)delete step.depends_on;
                    save();
                  }}>Убрать ожидание</button>
                </div>;
              })}
              <select className={field} aria-label={"Дождаться шага для "+step.id} value="" disabled={!choices.length}
                onChange={e=>{
                  const id=e.target.value;
                  if(choices.some(s=>s.id===id)){step.depends_on=[...waits,id];save();}
                }}>
                <option value="">{choices.length?"Выберите дополнительный шаг":"Нет других независимых шагов"}</option>
                {choices.map(s=><option key={s.id} value={s.id}>{stepName(s.id)}</option>)}
              </select>
            </div>
            <div className="flex flex-wrap gap-2">
            {catalog && children && <button type="button" aria-label={"Вставить перед шагом "+step.id} className={btn}
              onClick={()=>insert({id:step.id})}>Вставить шаг перед этим</button>}
            <button type="button" className={btn} onClick={()=>{
              if(waiting.length){warn("Сначала уберите ожидание в следующих шагах · "+waiting.map(s=>stepName(s.id)).join(", "));return;}
              if(refs.length){warn("Шаг используется в "+refs.join(", ")+". Сначала смените источник или уберите выход.");return;}
              delete d.presentation?.steps?.[step.id];steps.splice(i,1);save();
            }}>Убрать шаг</button>
            </div>
            </>}
          </details>;
          });
          return group?<details key={rows[0].id} className="loom-fold loom-stage" data-step-group={group}
            style={compact?{padding:".4rem .7rem",marginBlock:".35rem"}:undefined} open={!large && start===0||undefined}>
            <summary><AuthorLabel/>{group} <span className="text-muted font-normal">· шагов {rows.length}</span>
              <ContractLine facts={facts(rows)}/>
            </summary>
            {content}
          </details>:content;
        })}
        </>}
        <PrepareAtom.Provider value={()=>{
          if(!validEdits())return false;
          if(grouped)setDetail(true);
          return true;
        }}><InsertBefore.Provider value={requested}>{children}</InsertBefore.Provider></PrepareAtom.Provider>
        {problem && <p role="alert" className="text-warn">{problem}</p>}
        <details className="loom-fold"><summary>Что вернёт формула · {Object.keys(doc.outputs).length}</summary>
          <p>Для каждого поля результата выберите источник. Названия и типы полей определяют формат ответа сервиса.</p>
          {Object.entries(doc.outputs).map(([k,v])=><div className="space-y-1" key={k}>
            {!stageOnly && caption("outputs",k)}
            {binding(k,v,"",b=>{doc.outputs[k]=b;})}
            <button className="text-accent-2" onClick={()=>{delete doc.outputs[k];delete d.expected[k];delete d.presentation?.outputs?.[k];save();}}>Убрать выход {k}</button>
          </div>)}
          <div className="flex gap-2"><input aria-label="Имя выхода" placeholder="Например, result" className={field} value={output} onChange={e=>setOutput(e.target.value)}/>
            <button className={btn+" shrink-0"} disabled={!idPattern.test(output)||Object.hasOwn(doc.outputs,output)||!all.length}
              onClick={()=>{doc.outputs[output]={ref:all[all.length-1].ref};setOutput("");save();}}>Добавить выход</button></div>
        </details>
        {!stageOnly && <details className="loom-fold"><summary>Ожидаемый результат</summary>
          <p>{standalone?"Задайте эталон для проверки. Он сохранится вместе с версией. Если оставить все поля пустыми, эталоном станет проверенный ответ примера.":
            connectorEditor?"Для проверки задайте ожидаемый ответ. В версию коннектора он не попадёт.":
            "Задайте ожидаемый ответ для примера. Если оставить все поля пустыми, после проверки можно принять ответ сервиса как эталон."}</p>
          {Object.entries(doc.outputs).map(([k,b])=><div key={k}>{k}
            <FormulaValue kind={all.find(x=>x.ref===b?.ref)?.type} label={"Эталон "+k} value={d.expected[k]} change={v=>{d.expected[k]=v;save();}}/></div>)}
        </details>}
      </>}
  </div>;
}
