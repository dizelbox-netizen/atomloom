import {atomKey,atomRegistry,defaults,MAX_CONNECTORS,stepOutput,type Atom,type Catalog,type ConnectorRef,type Draft,type Link,type Presentation,type Step} from "./formulaEditor";
import {formulaValueError} from "./formulaJSON";
import {sameResult} from "./loomDraft";
import type {Example,ExecutorBinding,ManagedOperation} from "./loom";

export type PortableFormula = Pick<Draft,"document"|"presentation"|"sample"|"expected"> & {
  description?:string; url:string; body:string; atom:Atom;
};
export type HTTPRead = {step:string;url:string;body:string};
export type HTTPSequence = Omit<PortableFormula,"url"|"body"> & {reads:HTTPRead[]};
export type HTTPPost = {step:string;url:string;body:Record<string,unknown>};
export type HTTPAction = HTTPSequence & {post_atom:Atom;post:HTTPPost};
export type Connector = {connector:string;connection_kind?:"smtp";builtin?:boolean;archived?:boolean;sample?:Draft['sample'];expected?:Draft['expected'];title:string; name:string; version:number; rev:number; hash:string;
  used_by?: {skill:string;formula:string;version:number;hash?:string;paused:boolean;mismatch?:boolean;binding_rev?:number;executor?:ExecutorBinding;
    steps?:{id:string;step:string;number:number}[];sources?:Record<string,string|null>}[];
  document:Draft["document"]; presentation:Presentation; outputs:Record<string,string>};
// Older servers still return demo documents without an archive flag while
// the queue drains during an update. Keep them out of both operation pickers.
export const isActiveOperation=(x:Connector)=>!x.archived && !(x.builtin && x.name.startsWith("demo-"));
function fresh(base:string,used:Set<string>){
  let name=base.slice(0,64);
  for(let n=2;used.has(name);n++){
    const suffix="_"+n;
    name=base.slice(0,64-suffix.length)+suffix;
  }
  used.add(name);
  return name;
}
// Use the same exact versions for the palette, insertion, source import and
// compact view. A missing or ambiguous entry cannot authorize a hidden step.
export function connectorAtoms(catalog?:Catalog,operations?:ManagedOperation[]):ReadonlySet<string>{
  const allowed=new Set<string>();
  const seen=new Set(operations?.map(op=>op.atom));
  for(const atom of catalog?.atoms??[]){
    const key=atomKey(atom);
    if(seen.has(key)){allowed.delete(key);continue;}
    seen.add(key);
    if(atomRegistry(key,catalog)==="library" && atom.effect==="pure" && !atom.capabilities?.length)
      allowed.add(key);
  }
  return allowed;
}
function checkAtoms(steps:Step[],catalog:Catalog,operations?:ManagedOperation[]){
  const allowed=connectorAtoms(catalog,operations);
  const ids=new Set(steps.map(s=>s.id));
  if(ids.size!==steps.length)throw Error("У каждого шага должен быть свой идентификатор.");
  for(const step of steps){
    if(step.depends_on?.some(id=>!ids.has(id)))
      throw Error("Включите в диапазон шаг, которого дожидается «"+step.id+"». Внешнее ожидание нельзя потерять при копировании.");
    for(const key of [step.use,...Object.values(step.control?.cases??{})]){
      if(!allowed.has(key))
        throw Error("В шаге «"+step.id+"» не подтверждено вычисление из библиотеки AtomLoom для "+key+". Обновите каталог или выберите другой атом.");
    }
  }
}
function reference(ref:string){
  const match=/^(inputs|steps)\.([A-Za-z][\w-]{0,63})$/.exec(ref);
  if(!match)throw Error("Проверьте связь "+ref+".");
  return [match[1],match[2]];
}
export function extractConnector(draft:Draft,catalog:Catalog,start:number,end:number,name:string,operations?:ManagedOperation[]){
  const doc=draft.document, steps=structuredClone(doc.steps.slice(start,end+1));
  if(!Number.isInteger(start)||!Number.isInteger(end)||!steps.length||start<0||end>=doc.steps.length)
    throw Error("Выберите шаги по порядку.");
  checkAtoms(steps,catalog,operations);
  const internal=new Set(steps.map(s=>s.id));
  const sources=new Map(doc.steps.map(s=>["steps."+s.id,stepOutput(s,catalog)]));
  const used=new Set<string>(), mappings=new Map<string,string>(), inputs=new Map<string,string>();
  const labels=new Map<string,string>();
  function bind(link:Link){
    const ref=link.ref;
    if(ref===undefined)return;
    const [scope,id]=reference(ref);
    if(scope==="steps" && internal.has(id))return;
    const kind=scope==="inputs" && Object.hasOwn(doc.inputs,id)?doc.inputs[id]:sources.get(ref);
    if(!kind)throw Error("Не удалось определить тип источника "+ref+". Проверьте связи.");
    const key=mappings.get(ref)??fresh(id,used);
    mappings.set(ref,key);inputs.set(key,kind);link.ref="inputs."+key;
    labels.set(key,(scope==="inputs"?draft.presentation?.inputs?.[id]:draft.presentation?.steps?.[id]?.title)||id);
  }
  for(const step of steps)Object.values(step.with??{}).forEach(bind);
  // Preserve declared names (including aliases). A subrange can also expose
  // intermediate results consumed by the rest of the original formula.
  const whole=steps.length===doc.steps.length;
  const outputs=new Map<string,Link>(), captions=new Map<string,string>();
  for(const [key,link] of Object.entries(doc.outputs)){
    if(!whole && !(link.ref?.startsWith("steps.") && internal.has(link.ref.slice(6))))continue;
    const copy=structuredClone(link);
    bind(copy);outputs.set(key,copy);captions.set(key,draft.presentation?.outputs?.[key]||key);
  }
  const names=new Set(outputs.keys());
  const exported=new Set(Array.from(outputs.values(),b=>b.ref));
  const outside=new Set(doc.steps.filter(s=>!internal.has(s.id)).flatMap(s=>Object.values(s.with??{}).map(b=>b.ref)));
  const consumed=new Set(steps.flatMap(s=>Object.values(s.with??{}).map(b=>b.ref)));
  if(!whole || !outputs.size)for(const s of steps){
    const ref="steps."+s.id;
    if(exported.has(ref) || (!outside.has(ref) && consumed.has(ref)))continue;
    const key=fresh(s.id,names);
    outputs.set(key,{ref});captions.set(key,draft.presentation?.steps?.[s.id]?.title||s.id);
  }
  const presentation:Presentation={inputs:Object.fromEntries(labels),
    steps:Object.fromEntries(steps.map(s=>[s.id,structuredClone(draft.presentation?.steps?.[s.id]??{})])),
    outputs:Object.fromEntries(captions)};
  return {document:{schema:1,name,inputs:Object.fromEntries(inputs),steps,outputs:Object.fromEntries(outputs)},presentation};
}

export function connectorSources(draft:Draft,catalog:Catalog,kind:string){
  const ports=[...Object.entries(draft.document.inputs).filter(([,t])=>t===kind).map(([k])=>({ref:"inputs."+k,label:"Вход · "+(draft.presentation?.inputs?.[k]||k)})),
    ...draft.document.steps.flatMap((s,i)=>stepOutput(s,catalog)===kind?[{ref:"steps."+s.id,label:"Шаг "+(i+1)+" · "+(draft.presentation?.steps?.[s.id]?.title||s.id)}]:[])];
  return ports;
}

function pin(block:Connector, names:Map<string,string>):ConnectorRef {
  return {name:block.name,version:block.version,steps:Object.fromEntries(names)};
}

// A connector's own editor edits the original. A named copy in a skill keeps its source.
export function connectorDraft(block:Connector, name?:string):Draft {
  const sample=Object.fromEntries(Object.entries(block.document.inputs).map(([k,kind])=>[k,defaults[kind]]));
  return structuredClone({document:{...block.document,name:name??block.name},presentation:block.presentation,
    ...(name?{connectors:[pin(block,new Map(block.document.steps.map(s=>[s.id,s.id])))]}:{}),
    sample:block.builtin && block.sample || sample,expected:block.builtin && block.expected || {}});
}

export function checkConnector(block:Pick<Connector,"document"|"builtin"|"sample"|"expected">,catalog:Catalog,operations?:ManagedOperation[]){
  checkAtoms(block.document.steps,catalog,operations);
  if(formulaValueError(undefined,block.document) || block.builtin &&
    (formulaValueError(undefined,block.sample)||formulaValueError(undefined,block.expected)))
    throw Error("Число из коннектора нельзя точно передать через браузер.");
}

export function insertConnector(draft:Draft,catalog:Catalog,block:Connector,bindings:Record<string,string>,operations?:ManagedOperation[]){
  if((draft.connectors?.length??0)>=MAX_CONNECTORS)
    throw Error("В формуле уже 32 вставки. Чтобы добавить ещё одну, оставьте одну из прежних вставок как самостоятельные атомы.");
  const d=structuredClone(draft), doc=d.document, b=block.document;
  checkConnector(block,catalog,operations);
  const ids=new Set(doc.steps.flatMap(s=>[s.id,...s.depends_on??[]]));
  const keys=new Set([...Object.keys(doc.inputs),...Object.keys(d.sample)]);
  for(const link of [...Object.values(doc.outputs),...doc.steps.flatMap(s=>Object.values(s.with??{}))]){
    if(link.ref?.startsWith("steps."))ids.add(link.ref.slice(6));
    if(link.ref?.startsWith("inputs."))keys.add(link.ref.slice(7));
  }
  const names=new Map(b.steps.map(s=>[s.id,fresh(s.id,ids)]));
  const refs=new Map<string,string>();
  const p=d.presentation??={};
  for(const [name,kind] of Object.entries(b.inputs)){
    let source=Object.hasOwn(bindings,name)?bindings[name]:"";
    if(!source){
      const key=fresh(name,keys);
      doc.inputs[key]=kind;d.sample[key]=structuredClone(block.builtin && block.sample && Object.hasOwn(block.sample,name)?block.sample[name]:defaults[kind]);
      (p.inputs??={})[key]=block.presentation.inputs?.[name]||name;
      source="inputs."+key;
    }else if(!connectorSources(draft,catalog,kind).some(x=>x.ref===source))throw Error("Источник изменился. Выберите его заново.");
    refs.set(name,source);
  }
  function link(b:Link):Link {
    if(b.ref===undefined)return structuredClone(b);
    const [scope,id]=reference(b.ref);
    const ref=scope==="inputs"?refs.get(id):names.has(id)?"steps."+names.get(id):undefined;
    if(!ref)throw Error("Проверьте связь "+b.ref+".");
    return {ref};
  }
  const groups=new Set(Object.values(p.steps??{}).map(x=>x.group??""));
  const label=block.title.slice(0,136)+" · v"+block.version;
  let group=label;
  for(let n=2;groups.has(group);n++)group=label+" · "+n;
  for(const step of b.steps){
    const copy=structuredClone(step);
    copy.id=names.get(step.id)!;
    copy.with=Object.fromEntries(Object.entries(step.with??{}).map(([k,v])=>[k,link(v)]));
    if(step.depends_on)copy.depends_on=step.depends_on.map(k=>names.get(k)!);
    doc.steps.push(copy);
    (p.steps??={})[copy.id]={...block.presentation.steps?.[step.id],group};
  }
  if(!Object.keys(doc.outputs).length)for(const [key,value] of Object.entries(b.outputs)){
    doc.outputs[key]=link(value);
    (p.outputs??={})[key]=block.presentation.outputs?.[key]||key;
  }
  if(!draft.document.steps.length && !Object.keys(draft.document.outputs).length && !Object.keys(d.expected).length &&
    block.builtin && block.expected && !Object.values(bindings).some(Boolean))d.expected=structuredClone(block.expected);
  (d.connectors??=[]).push(pin(block,names));
  return d;
}

export type ConnectorSource={ref:ConnectorRef;block?:Connector;changed:boolean;numbers:number[]};

// A binding can be another input, a result outside this copy, or a constant.
// Repeated uses of the same input must still be bound to the same expression.
function matches(ref:ConnectorRef, block:Connector, steps:Map<string,Step>){
  const mapped=new Map(Object.entries(ref.steps));
  const local=new Set(mapped.values());
  const bindings=new Map<string,Link>();
  if(mapped.size!==block.document.steps.length || mapped.size!==local.size)return false;
  return block.document.steps.every(source=>{
    const id=mapped.get(source.id), actual=id && steps.get(id);
    if(!actual || actual.use!==source.use || !sameResult(actual.control,source.control) ||
      !sameResult(actual.depends_on,source.depends_on?.map(key=>mapped.get(key))) ||
      Object.keys(actual.with??{}).length!==Object.keys(source.with??{}).length)return false;
    return Object.entries(source.with??{}).every(([key,expected])=>{
      if(!actual.with || !Object.hasOwn(actual.with,key))return false;
      const link=actual.with[key];
      if(expected.ref===undefined)return sameResult(expected,link);
      if(expected.ref.startsWith("steps.")){
        const target=mapped.get(expected.ref.slice(6));
        return !!target && sameResult(link,{ref:"steps."+target});
      }
      if(!expected.ref.startsWith("inputs.") || Object.keys(link).length!==1)return false;
      if(link.ref!==undefined && (!/^(inputs|steps)\.[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(link.ref) ||
        link.ref.startsWith("steps.") && local.has(link.ref.slice(6))))return false;
      if(bindings.has(expected.ref))return sameResult(bindings.get(expected.ref),link);
      bindings.set(expected.ref,link);
      return true;
    });
  });
}

export function connectorOrigins(ex:Pick<Example,"document"|"connectors">, library?:Connector[]):ConnectorSource[]{
  if(!ex.connectors?.length)return [];
  const steps=new Map(ex.document.steps.map(s=>[s.id,s]));
  const number=new Map(ex.document.steps.map((s,i)=>[s.id,i+1]));
  return ex.connectors.map(ref=>{
    const block=library?.find(b=>b.name===ref.name && b.version===ref.version);
    const numbers=Object.values(ref.steps).flatMap(id=>number.get(id)??[]).sort((a,b)=>a-b);
    return {ref,block,changed:!!block && !matches(ref,block,steps),numbers};
  });
}

export function detachConnectors(draft:Draft, remove:ConnectorSource[]):Draft {
  const next=structuredClone(draft);
  const detached=new Set(remove.map(s=>s.ref));
  next.connectors=draft.connectors?.filter(r=>!detached.has(r));
  if(!next.connectors?.length)delete next.connectors;
  for(const {ref,block} of remove){
    if(!block)continue;
    const label=block.title.slice(0,136)+" · v"+block.version;
    for(const id of Object.values(ref.steps)){
      const note=next.presentation?.steps?.[id];
      if(note?.group===label || note?.group?.startsWith(label+" · "))
        note.group=block.title.slice(0,136)+" · свои шаги";
    }
  }
  return next;
}
