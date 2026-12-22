import {useRef,useState,type RefObject} from "react";
import {connectorAtoms,connectorOrigins,connectorSources,type Connector,type ConnectorSource} from "../formulaBlocks";
import {compactFormula,expandFormula} from "../formulaComposition";
import {defaults,kinds,parseDraft,title,type Catalog,type Draft,type Link,type Step} from "../formulaEditor";
import {parseFormulaJSON} from "../formulaJSON";
import {btn,field,operationIndex,pretty,type Data,type Example,type ManagedOperation,type Plan} from "../loom";
import ConnectorValue from "./ConnectorValue";
import {operationKeywords} from "./OperationDetails";
import {AuthorLabel,ContractLine,stepFacts} from "./StepFacts";

type Call={call:string;with:Record<string,Link>;ids?:Record<string,string>};
type Source=Omit<Draft["document"],"steps">&{steps:(Call|Step)[]};
type BlockRow=ConnectorSource & {block:Connector};
export type Composition={draft:Draft;source:Source;rows:Map<string,BlockRow>;library:Connector[];allowed:ReadonlySet<string>};

// One line per atom or connector call. Serialize each value separately so
// literal strings, including whitespace and escaped newlines, stay intact.
function stepLine(step:Call|Step){
  const {with:ports,...rest}=step;
  const fields=new Map<string,unknown>();
  if("use" in rest)fields.set("use",rest.use);
  for(const [key,value] of Object.entries(rest))fields.set(key,value);
  const parts=Array.from(fields,([k,v])=>JSON.stringify(k)+": "+JSON.stringify(v));
  if(ports)parts.push('"with": '+JSON.stringify(ports));
  return "    {"+parts.join(", ")+"}";
}

export function compositionCode({source}:Composition){
  return [
    "{",'  "schema": '+source.schema+",",'  "name": '+JSON.stringify(source.name)+",",
    '  "inputs": '+JSON.stringify(source.inputs)+",",'  "steps": [',
    source.steps.map(stepLine).join(",\n"),"  ],",'  "outputs": '+JSON.stringify(source.outputs),"}",
  ].join("\n");
}

// Only collapse copies whose entire body still matches a known version.
export function compositionFor(example:Partial<Example>,library?:Connector[],catalog?:Catalog,operations?:ManagedOperation[]):Composition|undefined{
  if(!example.connectors?.length || !library || !example.document?.outputs)return;
  const draft=parseDraft(pretty({document:example.document,presentation:example.presentation,
    connectors:example.connectors,sample:example.sample??{},expected:example.expected??{}}));
  if(!draft)return;
  const rows=new Map<string,BlockRow>();
  for(const row of connectorOrigins(draft,library)){
    if(!row.block || row.changed || !row.numbers.length)return;
    const {block}=row;
    rows.set(draft.document.steps[row.numbers[0]-1].id,{...row,block});
  }
  try{
    const allowed=connectorAtoms(catalog,operations);
    return {draft,source:compactFormula(draft,library,allowed) as Source,rows,library,allowed};
  }catch{return;}
}

export function CompositionSwitch({detail,choose,disabled}:{detail:boolean;choose:(all:boolean)=>void;disabled?:boolean}){
  return <div className="formula-switch" role="group" aria-label="Детализация формулы">
    <button type="button" disabled={disabled} aria-pressed={!detail} onClick={()=>choose(false)}>По этапам</button>
    <button type="button" disabled={disabled} aria-pressed={detail} onClick={()=>choose(true)}>Все атомы</button>
  </div>;
}

export function CompositionLegend(){
  return <p className="text-muted composition-legend">
    <code>use</code> — отдельный атом. <code>call</code> — формула коннектора с точной версией. <code>with</code> задаёт входы.
  </p>;
}

// Jump only in the generated layout. Typed JSON has arbitrary line breaks.
export function CompositionJump({value,code,area}:{value:Composition;code:string;area:RefObject<HTMLElement|null>}){
  if(value.draft.document.steps.length<20 || !value.rows.size)return null;
  const calls=Array.from(value.rows.values()).sort((a,b)=>a.numbers[0]-b.numbers[0]);
  let removed=0;
  const options=calls.map(row=>{
    const first=row.numbers[0],index=first-1-removed;
    removed+=row.numbers.length-1;
    return <option key={index} value={index}>№ {first}{row.numbers.length>1?"–"+row.numbers.at(-1):""} · {row.block.connector} · {row.block.title}</option>;
  });
  function reveal(index:number){
    const el=area.current;
    if(!el || index<0)return;
    const lines=code.split("\n");
    const line=lines.indexOf('  "steps": [')+1+index;
    const start=lines.slice(0,line).join("\n").length+1;
    el.focus({preventScroll:true});
    const end=start+lines[line].length;
    if(el instanceof HTMLTextAreaElement)el.setSelectionRange(start,end);
    else if(el.firstChild instanceof Text){
      const range=document.createRange();
      range.setStart(el.firstChild,start);
      range.setEnd(el.firstChild,end);
      const selection=window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
    }
    const height=parseFloat(getComputedStyle(el).lineHeight);
    if(height)el.scrollTop=Math.max(0,line-3)*height;
    el.scrollIntoView?.({block:"nearest"});
  }
  return <select className={field} aria-label="Перейти к вызову в исходном коде" value="" onChange={e=>reveal(Number(e.target.value))}>
    <option value="" disabled>Найти вызов коннектора в коде</option>{options}
  </select>;
}

export function CompositionCode({value,text,edit,apply}:{value?:Composition;text?:string;edit:(s?:string)=>void;apply:(d:Draft)=>void}){
  const [error,warn]=useState("");
  const area=useRef<HTMLTextAreaElement>(null);
  const code=text??(value?compositionCode(value):"");
  return <div className="space-y-2">
    <CompositionLegend/>
    {value && text===undefined && <CompositionJump value={value} code={code} area={area}/>}
    <label className="block">Формула с коннекторами · JSON
      <textarea ref={area} className={field+" font-mono"} wrap="off" spellCheck={false} rows={17} aria-label="Формула с коннекторами · JSON"
        value={code} aria-invalid={!!error} onChange={e=>{warn("");edit(e.target.value);}}/></label>
    {text!==undefined && <div className="flow-tools">
      <button type="button" className={btn+" flow-primary"} disabled={!value} onClick={()=>{
        if(!value)return;
        try{apply(expandFormula(parseFormulaJSON(text),value.library,value.draft,value.allowed));warn("");}
        catch(e){warn(e instanceof SyntaxError?e.message:"Проверьте версии коннекторов и связи между шагами.");}
      }}>Применить код</button>
      <button type="button" className={btn} onClick={()=>{warn("");edit();}}>Отменить правки кода</button>
      <span className="text-muted">Перед проверкой примените изменения.</span>
    </div>}
    {error && <p role="alert" className="text-warn">{error}</p>}
  </div>;
}

type FlowProps={value:Composition;open:(id:string)=>void;update?:(text:string)=>void;catalog?:Catalog;results?:Data;
  operations?:ManagedOperation[];plan?:Plan};
type Section={index:number;first:number;steps:Step[];group:string;action?:string;pure?:boolean;call?:{step:Call;row:BlockRow}};

// Only adjacent calculations share a section. A real connector or a host
// operation always owns its row, even between two identically named groups.
function sections(value:Composition,facts:ReturnType<typeof stepFacts>){
  const {draft,source,rows}=value;
  const list:Section[]=[];
  let offset=0;
  source.steps.forEach((step,index)=>{
    const first=offset+1;
    if("call" in step){
      const row=rows.get(draft.document.steps[offset].id)!;
      const steps=draft.document.steps.slice(offset,offset+row.numbers.length);
      list.push({index,first,group:row.block.title,steps,call:{step,row}});
      offset+=steps.length;
      return;
    }
    offset++;
    const group=draft.presentation?.steps?.[step.id]?.group?.trim()??"";
    const {action,pure}=facts([step]);
    const last=list.at(-1);
    if(!action && last && !last.action && !last.call && last.group===group && last.pure===pure)last.steps.push(step);
    else list.push({index,first,group,steps:[step],action,pure});
  });
  return list;
}

function Ports({value,catalog,update,section,caption,warn}:Pick<FlowProps,"value"|"catalog"|"update">&{
  section:Section;caption:(s:Step)=>string;warn:(text:string)=>void;
}){
  const {draft,source,library}=value;
  const {step,row:{block}}=section.call!;
  const ids=new Map(draft.document.steps.map((s,i)=>[s.id,i+1]));
  function describe(link:Link){
    if(!link.ref)return "Значение · "+JSON.stringify(link.value);
    const [scope,key]=link.ref.split(".");
    const n=ids.get(key);
    return scope==="inputs"?"Вход · "+(draft.presentation?.inputs?.[key]||key):
      n?"Шаг "+n+" · "+caption(draft.document.steps[n-1]):link.ref;
  }
  function change(key:string,link:Link){
    const next=structuredClone(source);
    const call=next.steps[section.index];
    if(!("call" in call))return;
    call.with[key]=link;
    try{update?.(pretty(expandFormula(next,library,draft,value.allowed)));warn("");}
    catch(e){warn(e instanceof SyntaxError?e.message:"Не удалось поменять источник. Проверьте входы коннектора.");}
  }
  const byType=new Map<string,ReturnType<typeof connectorSources>>();
  function choices(kind:string){
    if(!catalog || !update)return [];
    if(!byType.has(kind))byType.set(kind,connectorSources(draft,catalog,kind).filter(x=>
      x.ref.startsWith("inputs.") || (ids.get(x.ref.slice(6))??Infinity)<section.first));
    return byType.get(kind)!;
  }
  return <>
    {Object.entries(step.with).map(([key,link])=>{
      const kind=block.document.inputs[key],name=block.presentation.inputs?.[key]||key;
      const sources=choices(kind);
      return <div key={key} className="call-port"><span>{name} <small className="text-muted">· {kinds[kind]??kind}</small></span>
        {!update || !catalog?link.ref?<span>{describe(link)}</span>:<ConnectorValue label={name} value={link.value} kind={kind}/>:<div className="min-w-0">
          <select aria-label={"Источник для «"+name+"» · "+block.title} className={field} value={link.ref??""}
            onChange={e=>change(key,e.target.value?{ref:e.target.value}:{value:defaults[kind]})}>
            <option value="">Задать значение</option>
            {link.ref && !sources.some(x=>x.ref===link.ref) && <option value={link.ref}>{describe(link)}</option>}
            {sources.map(x=><option key={x.ref} value={x.ref}>{x.label}</option>)}
          </select>
          {!link.ref && <ConnectorValue label={"Значение · "+name} value={link.value} kind={kind} change={v=>change(key,{value:v})}/>}
        </div>}
      </div>;
    })}
    <div><b>Результат</b> · {Object.keys(block.document.outputs).map(k=>block.presentation.outputs?.[k]||k).join(", ")||"Без выходных полей"}</div>
  </>;
}

export default function ConnectorFlow(props:FlowProps){
  const {value,open,update,catalog,results,operations}=props;
  const {draft,source,rows}=value;
  const [error,warn]=useState("");
  const [query,search]=useState("");
  const [hideAtoms,filter]=useState(false);
  // Keep visited controls mounted so an invalid draft survives a collapse.
  const [visited,remember]=useState<Set<string>>(()=>new Set());
  const root=useRef<HTMLOListElement>(null);
  const {document:doc,presentation:labels}=draft;
  const {byAtom:handlers}=operationIndex(operations);
  const caption=(s:Step)=>labels?.steps?.[s.id]?.title || title(s.use,catalog);
  const facts=stepFacts(catalog,props.plan,operations);
  const list=sections(value,facts);
  const heading=(section:Section)=>{
    const {steps,group}=section;
    if(section.call)return group;
    if(steps.length===1)return caption(steps[0]);
    return group || caption(steps[0])+" → "+caption(steps.at(-1)!);
  };
  const needle=query.trim().toLowerCase();
  const matches:{key:string;name:string;go:()=>void}[]=[];
  if(needle)for(const [i,section] of list.entries()){
    const {call,steps,first}=section;
    const group=call?[call.row.block.connector,call.row.block.title,call.step.call,heading(section)].join(" "):section.group;
    if(!/^#?\d+$/.test(needle) && (call || steps.length>1) && group.toLowerCase().includes(needle)){
      matches.push({key:"section-"+i,name:(call?call.row.block.connector:"Атомы")+" · "+heading(section),go:()=>{
        const item=root.current?.children[i].querySelector("details");
        if(item){item.open=true;item.querySelector("summary")?.focus();item.scrollIntoView?.({block:"nearest"});}
      }});
    }
    steps.forEach((s,j)=>{
      const n=first+j;
      const content=[s.id,s.use,caption(s),labels?.steps?.[s.id]?.description,operationKeywords(handlers.get(s.use))].join(" ").toLowerCase();
      if((/^#?\d+$/.test(needle)?n===Number(needle.replace("#","")):content.includes(needle)))
        matches.push({key:"atom-"+s.id,name:"Шаг "+n+" · "+caption(s),go:()=>open(s.id)});
    });
  }
  function go(index:number){search("");matches[index]?.go();}
  const standalone=source.steps.length-rows.size;
  const systems=new Set(Array.from(rows.values(),row=>row.block.connector));
  return <section className="connector-flow text-xs" aria-label="Сценарий формулы">
    <div className="flow-tools">
      <strong>Коннекторы · {systems.size}</strong>
      <span>Вставок в формулу · {rows.size}</span>
      {!!standalone && <span>Отдельные атомы · {standalone}</span>}
      <span className="text-muted">Всего шагов · {doc.steps.length}</span>
      {doc.steps.length>=20 && !!standalone && <label className="inline-flex items-center gap-1 cursor-pointer">
        <input type="checkbox" checked={hideAtoms} onChange={e=>filter(e.target.checked)}/> Скрыть расчёты
      </label>}
      {doc.steps.length>=20 && <input type="search" className={field+" ml-auto"} aria-label="Поиск по сценарию"
        placeholder="Шаг, атом или система" value={query} onChange={e=>{search(e.target.value);filter(false);}}
        onKeyDown={e=>{
          if(e.key==="Enter" && !e.nativeEvent.isComposing){e.preventDefault();if(matches.length)go(0);}
          if(e.key==="Escape"){e.preventDefault();e.stopPropagation();search("");}
        }}/>}
    </div>
    {needle && <nav className="scenario-matches" aria-label="Совпадения в сценарии">
      <span role="status">{matches.length?"Найдено · "+matches.length:"Совпадений нет"}</span>
      {matches.map((m,i)=><button type="button" key={m.key} onClick={()=>go(i)}>{m.name}</button>)}
    </nav>}
    {error && <p role="alert" className="text-warn">{error}</p>}
    <ol ref={root}>{list.map((section,i)=>{
      const {call,first,steps,action}=section;
      const key=steps[0].id;
      const single=!call && steps.length===1;
      const number=steps.length===1?String(first):first+"–"+(first+steps.length-1);
      const kind=call?"connector":action?"adapter":"atoms";
      const tag=call?"Коннектор · "+call.row.block.connector:action??(single?"Атом":"Атомы");
      const done=results && steps.every(s=>Object.hasOwn(results,s.id));
      const authored=call || (single?labels?.steps?.[key]?.title:section.group || steps.some(s=>labels?.steps?.[s.id]?.title));
      const head=<>
        <span>{i+1}</span><small>{tag}</small><b>
          <ContractLine facts={facts(steps)}/>
          {authored && <AuthorLabel/>}{heading(section)}
        </b>
        <span title={"Номера шагов в полном документе · "+number}>№ {number}
          {done && <i className="text-accent-2" title="Результаты вычислены" aria-label="Результаты вычислены"> ƒ</i>}</span>
      </>;
      const atoms=steps.map((s,j)=><button type="button" key={s.id} className="call-atom" onClick={()=>open(s.id)}
        aria-label={(update?"Редактировать":"Открыть")+" шаг "+(first+j)+" · "+caption(s)}>
        <span>{first+j}. {labels?.steps?.[s.id]?.title && <AuthorLabel/>}{caption(s)}</span>
        <ContractLine facts={facts([s])}/></button>);
      const hidden=hideAtoms && section.pure===true;
      if(single)return <li key={key} data-kind={kind} hidden={hidden}>
        <button type="button" className="call-heading" onClick={()=>open(key)} title={steps[0].use}>{head}</button>
      </li>;
      const ready=doc.steps.length<20 || visited.has(key);
      return <li key={key} data-kind={kind} hidden={hidden}><details onToggle={e=>{
        if(e.currentTarget.open && !ready)remember(old=>new Set(old).add(key));
      }}>
        <summary className="call-heading">{head}</summary>
        <div className="call-body space-y-2">
          {call?<>
            {steps.map(s=>{
              const name=labels?.steps?.[s.id]?.title;
              const original=Object.keys(call.row.ref.steps).find(id=>call.row.ref.steps[id]===s.id);
              return name && original && name!==call.row.block.presentation.steps?.[original]?.title &&
                <p key={s.id}><span className="text-muted">Подпись шага в скиле · {s.id}</span> · {name}</p>;
            })}
            {Array.from(new Set(steps.map(s=>labels?.steps?.[s.id]?.description))).map(text=>text &&
              <div key={text}><span className="text-muted">Пояснение автора формулы</span><p>{text}</p></div>)}
            <div className="flow-tools">
              <a className="text-accent-2" href={"?"+new URLSearchParams({page:"connectors",block:call.row.ref.name,
                blockVersion:String(call.row.ref.version)})} target="_blank" rel="noreferrer">Открыть формулу коннектора ↗</a>
              <span className="text-muted">Версия коннектора · {call.row.ref.version}</span><code>{call.step.call}</code>
            </div>
            {ready && <Ports value={value} section={section} catalog={catalog} update={update} caption={caption} warn={warn}/>}
            <details><summary>Атомы внутри · {steps.length}</summary>{atoms}</details>
          </>:atoms}
        </div>
      </details></li>;
    })}</ol>
    <p className="text-muted mt-2">Номера шагов соответствуют полному исходнику. Расчёт формулы коннектора сам по себе не подтверждает внешнее действие.</p>
  </section>;
}
