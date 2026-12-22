import { useEffect, useRef, useState } from "react";
import { fields, kinds, operatorNames, title, type Link } from "../formulaEditor";
import { atomKey, atomRegistry, type Catalog } from "../formulaEditor";
import type { Presentation } from "../formulaEditor";
import { operationIndex, pretty, type Data, type Example, type ManagedOperation, type Plan, type Run } from "../loom";
import type { Trial } from "./FormulaTrial";
import OperationDetails, { operationKeywords } from "./OperationDetails";
import ResultLinks from "./ResultLinks";
import { StepContract } from "./FormulaEffects";
import { AuthorLabel, ContractLine, PortName, stepFacts } from "./StepFacts";

type Node = Plan["nodes"][number];
export function atomOrigin(key:string,catalog?:Catalog,ambiguous?:Set<string>){
  if(ambiguous?.has(key))return "Источник не подтверждён";
  const source=atomRegistry(key,catalog);
  return source==="library"?"Атом библиотеки AtomLoom":source==="assistant"?"Атом ассистента":"Источник не подтверждён";
}

export function StepDensity({cards,choose}:{cards:boolean;choose:(value:boolean)=>void}){
  return <div role="group" aria-label="Отображение шагов" className="formula-switch text-xs">
    <button type="button" aria-pressed={!cards} onClick={()=>choose(false)}>Компактно</button>
    <button type="button" aria-pressed={cards} onClick={()=>choose(true)}>Карточки</button>
  </div>;
}

export function CompactTitle({number,caption,author,facts,children}:{
  number:number;caption:string;author?:boolean;facts:ReturnType<ReturnType<typeof stepFacts>>;children?:React.ReactNode;
}){
  const {effect}=facts;
  const [symbol,label]=effect==="read"?["◉","Чтение"]:effect==="write"?["✎","Изменение данных"]:
    effect==="external"?["↗","Внешнее действие"]:effect==="pure"?["ƒ","Вычисление"]:["?","Тип действия неизвестен"];
  return <span className="flex min-w-0 w-full items-center gap-2 text-xs leading-5">
    <span className="w-6 shrink-0 text-right text-muted tabular-nums font-normal">{number}</span>
    <span className="min-w-0 flex-1">
      <strong className="block truncate" title={caption}>{author && <AuthorLabel/>}{caption}</strong>
      <ContractLine facts={facts}/>
    </span>
    <span role="img" aria-label={label} title={label}
      className={effect==="write" || effect==="external"?"text-warn":"text-accent-2"}>{symbol}</span>
    {children}
  </span>;
}
export function describeValue(v:unknown){
  if(typeof v==="boolean")return v?"Да":"Нет";
  if(typeof v==="string")return "«"+v+"»";
  return JSON.stringify(v)??"";
}

// Keep the document order within each set of independent steps. The compiled
// dependencies also include explicit waits without a data connection.
export function layers(nodes:Node[],doc:Example["document"]) {
  const done=new Set<string>(), rows:Node[][]=[];
  const order=new Map(doc.steps.map((s,i)=>[s.id,i]));
  let left=[...nodes].sort((a,b)=>(order.get(a.id)??0)-(order.get(b.id)??0));
  while(left.length){
    const row=left.filter(n=>n.dependencies?.every(id=>done.has(id))??true);
    if(!row.length) return null;
    rows.push(row);
    row.forEach(n=>done.add(n.id));
    left=left.filter(n=>!done.has(n.id));
  }
  return rows;
}

type Props={catalog?:Catalog;doc:Example["document"];plan:Plan;presentation?:Presentation;run?:Run;example?:Data;trial?:Trial;operations?:ManagedOperation[];
  initialStep?:string;onSelectStep?:(id:string)=>void;stepLink?:(id:string)=>string;sources?:Record<string,string>;onEdit?:(id:string)=>void};
export default function FormulaMap({doc,plan,catalog,presentation,run,example,trial,operations,sources,onEdit,initialStep,onSelectStep,stepLink}:Props){
  const [picked,setPicked]=useState(initialStep??"");
  function pick(id:string){setPicked(id);onSelectStep?.(id);}
  const root=useRef<HTMLDivElement>(null);
  const [query,filter]=useState("");
  const [cards,showCards]=useState(false);
  const large=plan.nodes.length>=20;
  const compact=large && !cards;
  useEffect(()=>{
    if(!initialStep)return;
    const frame=requestAnimationFrame(()=>focusNode(root.current?.querySelector<HTMLButtonElement>(".formula-node[aria-expanded=true]")));
    return ()=>cancelAnimationFrame(frame);
  },[initialStep]);
  const rows=layers(plan.nodes,doc);
  if(!rows)return <p role="alert">Не удалось разобрать связи шагов. Откройте исходный код.</p>;
  // Group names are author metadata, not extra steps. Use stable document
  // numbers in both views when a formula has named sections.
  const grouped=doc.steps.some(s=>presentation?.steps?.[s.id]?.group);
  const byId=new Map(plan.nodes.map(n=>[n.id,n]));
  const nodes=grouped?doc.steps.map(s=>byId.get(s.id)!).filter(Boolean):rows.flat();
  if(nodes.length!==plan.nodes.length)return <p role="alert">Не все шаги найдены в плане.</p>;
  const sections:{name:string;items:Node[]}[]=[];
  if(grouped)for(const n of nodes){
    const name=presentation?.steps?.[n.id]?.group||"Другие шаги";
    if(sections.at(-1)?.name!==name)sections.push({name,items:[]});
    sections.at(-1)!.items.push(n);
  }
  const nums=new Map(doc.steps.map((n,i)=>[n.id,i+1]));
  const steps=new Map(doc.steps.map(s=>[s.id,s]));
  const facts=stepFacts(catalog,plan,operations);
  const selected=nodes.find(n=>n.id===picked);
  const done=new Set(run?.steps?.slice(0,run.completed));
  const output=trial?.outputs??example??run?.outputs;
  const returns=Object.entries(doc.outputs??{});
  const field=(id:string)=>Object.hasOwn(fields,id)?fields[id]:id;
  const {byAtom:handlers,ambiguous}=operationIndex(operations);
  const operation=(n:Node)=>handlers.get(n.atom.name+"@"+n.atom.version);
  const captionOf=(n:Node)=>presentation?.steps?.[n.id]?.title||title(atomKey(n.atom),catalog,n.atom);
  const needle=query.trim().toLowerCase();
  const matches=nodes.filter(n=>!needle || [nums.get(n.id),captionOf(n),n.id,n.atom.name,operationKeywords(operation(n))]
    .join(" ").toLowerCase().includes(needle));
  function focusNode(target?:HTMLButtonElement|null){
    const group=target?.closest<HTMLDetailsElement>("details.loom-stage");
    if(group)group.open=true;
    target?.focus({preventScroll:true});
    target?.scrollIntoView?.({block:"start"});
  }
  function reveal(n:Node){
    pick(n.id);
    requestAnimationFrame(()=>focusNode(root.current?.querySelectorAll<HTMLButtonElement>(".formula-node")[nodes.indexOf(n)]));
  }
  function stepValue(id:string){
    if(trial?.step_values && Object.hasOwn(trial.step_values,id))return trial.step_values[id];
    const key=returns.find(([,link])=>link.ref==="steps."+id)?.[0];
    return key && output && Object.hasOwn(output,key)?output[key]:undefined;
  }
  function valueOf(link:Link){
    if(!link.ref)return link.value;
    return link.ref.startsWith("inputs.")?trial?.inputs?.[link.ref.slice(7)]:stepValue(link.ref.slice(6));
  }
  function skipReason(n:Node){
    const reason=run?.skipped?.[n.id];
    if(reason==="existing")return "Пропущено · результат уже есть";
    if(reason)return "Пропущено";
  }
  function source(link:Link){
    const ref=link?.ref;
    if(!ref)return describeValue(link?.value);
    if(ref.startsWith("steps."))return "Шаг "+(nums.get(ref.slice(6))??ref.slice(6));
    const name=ref.slice(7);
    return presentation?.inputs?.[name]||name;
  }
  function stepDetail(n:Node){
    const s=steps.get(n.id);
    const clients=doc.steps.filter(x=>Object.values(x.with??{}).some(b=>b.ref==="steps."+n.id)).map(x=>"шаг "+nums.get(x.id));
    const waits=doc.steps.filter(x=>x.depends_on?.includes(n.id)).map(x=>nums.get(x.id));
    const targets=returns.filter(([,b])=>b.ref==="steps."+n.id).map(([k])=>"поле «"+k+"»");
    const op=s?.control?.op??"call";
    const custom=presentation?.steps?.[n.id];
    const handler=operation(n);
    return <aside className="flow-inspect" aria-label={"Подробности шага "+nums.get(n.id)}>
      <div className="flex gap-2 items-center flex-wrap">
        <strong>Шаг {nums.get(n.id)} · {custom?.title && <AuthorLabel/>}{captionOf(n)}</strong>
        <button className="ml-auto text-accent-2" onClick={()=>pick("")}>Свернуть</button>
      </div>
      {compact && <>
        {custom?.description && <p><span className="text-muted">Пояснение автора · </span>{custom.description}</p>}
        <p>{handler?"Адаптер ассистента":atomOrigin(atomKey(n.atom),catalog,ambiguous)} · <code>{n.atom.name}@{n.atom.version}</code></p>
        <p className="text-muted">{n.dependencies?.length?"После шага "+n.dependencies.map(id=>nums.get(id)).join(", ")+" · ":""}
          {n.atom.output && "Результат · "+(kinds[n.atom.output]??n.atom.output)}</p>
        {skipReason(n)?<b className="text-muted">{skipReason(n)}</b>:!trial && stepValue(n.id)!==undefined &&
          <pre>{pretty(stepValue(n.id))}</pre>}
      </>}
      <p className="text-muted">{custom?.title?"Название задал автор формулы.":"Название взято из справочника действий."} {custom?.description && "Пояснение задал автор формулы."}</p>
      {s && <StepContract step={s} catalog={catalog}/>}
      {handler?<OperationDetails operation={handler}/>:
        !ambiguous.has(atomKey(n.atom)) && atomRegistry(atomKey(n.atom),catalog)==="assistant" && <p className="text-muted">Этот атом добавлен в AtomLoom кодом ассистента.</p>}
      <div className="flow-links">
        <div><b>Откуда данные</b>{Object.entries(s?.with??{}).map(([key,b])=>
          <p key={key}>{source(b)} → {field(key)}</p>)}{!Object.keys(s?.with??{}).length && <p>Входы не нужны</p>}</div>
        <div><b>Как выполнить</b><p>{operatorNames[op]??op}</p>
          {Object.entries(s?.control??{}).filter(([k])=>!["op","cases"].includes(k)).map(([k,v])=><p key={k}>{field(k)} · {describeValue(v)}</p>)}
          {Object.entries(s?.control?.cases??{}).map(([k,v])=><p key={k}>{k==="else"?"Иначе":k} → {title(v,catalog)} <code>{v}</code></p>)}</div>
        <div><b>Куда передать</b><p>{[...clients,...targets].join(", ")||"Другие шаги не используют результат"}</p>
          {!!waits.length && <p>Ждут завершения · {waits.join(", ")}</p>}</div>
      </div>
      <ResultLinks key={n.id} document={doc} presentation={presentation} roots={[n.id]}
        select={id=>{const target=byId.get(id);if(target)reveal(target);}}/>
      {trial && <div className="flow-links">
        <div><b>Входы при проверке</b>{Object.entries(s?.with??{}).map(([k,b])=>
          <div key={k}>{field(k)}<pre>{pretty(valueOf(b))??"Значение не передано"}</pre></div>)}</div>
        <div><b>Результат шага</b><pre>{pretty(stepValue(n.id))??"Сервис не передал промежуточное значение"}</pre></div>
      </div>}
      <details><summary>Исходный код шага</summary><pre>{pretty(s)}</pre></details>
      <div className="flow-tools">
        {onEdit && <button className="text-accent-2" onClick={()=>onEdit(n.id)}>Редактировать шаг →</button>}
        {stepLink && <a className="text-accent-2" href={stepLink(n.id)}>Ссылка на шаг</a>}
        {nodes.length>5 && <button className="ml-auto text-accent-2" onClick={()=>root.current?.querySelector("nav")?.scrollIntoView?.({block:"start"})}>Все шаги ↑</button>}
      </div>
    </aside>;
  }
  function rowView(row:Node[],i:number){
    return <div key={i} style={compact?{marginTop:".2rem"}:undefined}>
      {!grouped && !compact && <div className="flow-connector">{row.length>1?"Независимые шаги · "+row.length:i?"Следующий шаг":"Начало вычислений"}</div>}
      <div className="formula-row">{row.map(n=>{
        const resultField=returns.find(([,link])=>link.ref==="steps."+n.id)?.[0];
        const result=stepValue(n.id);
        const skipped=skipReason(n);
        const handler=operation(n);
        const step=steps.get(n.id);
        if(!step)return <span role="alert" key={n.id}>В документе нет шага {n.id}.</span>;
        const contract=facts([step]);
        const outputKind=n.atom.output??(resultField?plan.outputs[resultField]:"");
        const caption=presentation?.steps?.[n.id];
        const deps=n.dependencies?.map(id=>nums.get(id)).sort((a,b)=>Number(a)-Number(b));
        const linked=selected?.dependencies?.includes(n.id)||n.dependencies?.includes(picked);
        const op=step?.control?.op;
        const summary=Array.isArray(result)?"Элементов в списке · "+result.length:describeValue(result);
        return <button className="formula-node" key={n.id} aria-expanded={picked===n.id} data-linked={!!linked}
          style={compact?{padding:".25rem .55rem",borderRadius:".45rem"}:undefined}
          onClick={()=>pick(picked===n.id?"":n.id)}>
          {compact?<CompactTitle number={nums.get(n.id)!} caption={captionOf(n)} author={!!caption?.title} facts={contract}>
            {skipped?<span role="img" aria-label={skipped} title={skipped}>—</span>:
              (result!==undefined || done.has(n.id)) && <span role="img" aria-label="Есть результат вычисления" title="Есть результат вычисления" className="text-accent-2">ƒ</span>}
            <span aria-hidden="true" className="text-muted">{picked===n.id?"−":"+"}</span>
          </CompactTitle>:<>
          <span className="flow-title"><i>{nums.get(n.id)}</i><strong>{caption?.title && <AuthorLabel/>}{captionOf(n)}</strong><span>{picked===n.id?"−":"+"}</span></span>
          <ContractLine facts={contract}/>
          {caption?.description && <span><span className="text-muted">Пояснение автора · </span>{caption.description}</span>}
          <span className="flow-port">{deps?.length?"После "+(deps.length>1?"шагов ":"шага ")+deps.join(", "):
            [...new Set(Object.values(step?.with??{}).filter(b=>b.ref).map(source))].join(" + ")||"Заданные значения"}
            {outputKind?" → "+(kinds[outputKind]??outputKind):""}</span>
          {op && op!=="call" && <span>{operatorNames[op]??op}</span>}
          <small><span>{handler?"Адаптер ассистента":atomOrigin(atomKey(n.atom),catalog,ambiguous)}</span></small>
          {skipped?<b className="text-muted">{skipped}</b>:(result!==undefined||done.has(n.id)) && <b className="text-muted">
            {summary?(trial||example?"Пример · ":"Результат вычисления · ")+summary.slice(0,100)+(summary.length>100?"…":""):"Есть результат вычисления"}</b>}
          </>}
        </button>;
      })}</div>
      {selected && row.includes(selected) && stepDetail(selected)}
    </div>;
  }
  return <div className="formula-map" ref={root}>
    {grouped && !compact && <p className="text-muted">Групп · {sections.length}. Раскройте группу или найдите шаг по названию. Номера совпадают с редактором. Порядок выполнения задают связи.</p>}
    {nodes.length>5 && <nav className="formula-index" aria-label="Все шаги формулы">
      <div className="flow-tools">
        {large?<StepDensity cards={cards} choose={showCards}/>:<b>Перейти к шагу</b>}
        <input type="search" aria-label="Поиск шага" placeholder="Номер, действие или атом" value={query} onChange={e=>filter(e.target.value)}/>
      </div>
      {((!grouped && !compact) || needle) && <div className="formula-jumps">{matches.map(n=>
        <button key={n.id} aria-current={n.id===picked?"step":undefined} onClick={()=>reveal(n)}>
          <span>{nums.get(n.id)}</span>{presentation?.steps?.[n.id]?.title && "Подпись автора · "}{captionOf(n)}
          {skipReason(n)?<b className="text-muted" title={skipReason(n)}>—</b>:
            trial && stepValue(n.id)!==undefined && <b className="text-muted" title="Есть результат вычисления">ƒ</b>}
        </button>)}</div>}
      {!matches.length && <p className="text-muted">Совпадений нет. Попробуйте название действия или его номер.</p>}
    </nav>}
    <div className="flow-terminal"><b>На входе</b>
      {Object.entries(doc.inputs).map(([k,t])=><span key={k}><PortName name={k} caption={presentation?.inputs?.[k]} kind={sources?.[k]??kinds[t]??t}/></span>)}
      {!Object.keys(doc.inputs).length && <span>Значения заданы в шагах</span>}
    </div>
    {grouped?<div className="formula-stages">{sections.map(({name,items},index)=>{
      const contract=facts(items.map(n=>steps.get(n.id)!));
      const seen=items.filter(n=>!skipReason(n) && (trial?stepValue(n.id)!==undefined:done.has(n.id))).length;
      return <details className="loom-fold loom-stage" key={items[0].id} style={compact?{padding:".4rem .7rem"}:undefined}>
        <summary><span className="mr-2 text-muted">{index+1}</span>{presentation?.steps?.[items[0].id]?.group && <AuthorLabel/>}{name}
          {compact?<span className="text-xs font-normal text-muted"> · шагов {items.length}
            {(trial||run) && " · вычислено "+seen}</span>:
          <span className="block ml-6 text-xs font-normal text-muted">
            Шаги {nums.get(items[0].id)}–{nums.get(items.at(-1)!.id)}
            {(trial||run) && " · вычислено "+seen+" из "+items.length}
          </span>}
          <ContractLine facts={contract}/>
        </summary>
        {items.map((n,i)=>rowView([n],i))}
      </details>;
    })}</div>:compact?nodes.map((n,i)=>rowView([n],i)):rows.map(rowView)}
    <div className="flow-connector">Результат AtomLoom</div>
    <div className="flow-terminal flow-output">
      {Object.entries(plan.outputs).map(([k,t])=><span key={k}>
        {doc.outputs?.[k] && source(doc.outputs[k])+" → "}<PortName name={k} caption={presentation?.outputs?.[k]} kind={kinds[t]??t}/>
      </span>)}
    </div>
  </div>;
}
