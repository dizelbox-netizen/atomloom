import {connectorOrigins, type Connector} from "./formulaBlocks";
import {MAX_CONNECTORS, parseDraft, type ConnectorRef, type Draft, type Link, type Step} from "./formulaEditor";
import {formulaValueError} from "./formulaJSON";
import {sameResult} from "./loomDraft";

type Fields = Record<string, unknown>;
type Call = {call:string; with:Record<string, Link>; ids?:Record<string, string>};
type Document = Draft["document"];
const reserved = new Set(["__proto__", "prototype", "constructor"]);
const id = (value:unknown):value is string => typeof value==="string" &&
  /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(value) && !reserved.has(value);
const object = (v:unknown):v is Fields => !!v && typeof v==="object" && !Array.isArray(v);
function requireValid(ok:unknown, message:string):asserts ok {
  if(!ok)throw new SyntaxError(message);
}
function keys(value:unknown, allowed:string[], label:string):asserts value is Fields {
  requireValid(object(value) && Object.keys(value).every(k=>allowed.includes(k)), "Проверьте поля "+label+".");
}

// Reject non-JSON objects and unsafe keys before copying user data or building maps.
function checkData(value:unknown, depth=0){
  requireValid(depth<=48, "Слишком много вложенных уровней данных.");
  if(Array.isArray(value)){
    for(const entry of value)checkData(entry, depth+1);
  }else if(object(value)){
    const proto=Object.getPrototypeOf(value);
    requireValid(proto===null || Object.getPrototypeOf(proto)===null && Object.hasOwn(proto,"hasOwnProperty"),
      "В исходнике формулы допустимы только объекты JSON.");
    for(const [key,entry] of Object.entries(value)){
      requireValid(!reserved.has(key), "Зарезервированное имя поля «"+key+"».");
      checkData(entry, depth+1);
    }
  }else requireValid(value===null || typeof value==="string" || typeof value==="boolean" || Number.isSafeInteger(value),
    "Разрешены только значения JSON и целые числа, которые браузер может передать точно.");
}
function links(value:unknown, where:string):asserts value is Record<string, Link> {
  requireValid(object(value), "Укажите поля "+where+".");
  for(const [key,link] of Object.entries(value)){
    requireValid(id(key) && object(link) && Object.keys(link).length===1 &&
      (Object.hasOwn(link,"value") || typeof link.ref==="string" && /^(steps|inputs)\./.test(link.ref) && id(link.ref.split(".").slice(1).join("."))),
    "Проверьте поле «"+key+"» "+where+". Нужен один источник ref или значение value.");
  }
}
function atom(value:unknown):asserts value is Step {
  keys(value, ["id","use","with","control","depends_on"], "шага с атомом");
  requireValid(id(value.id) && typeof value.use==="string" && /^[A-Za-z][\w.-]*@\d+\.\d+\.\d+$/.test(value.use),
    "Укажите идентификатор шага и точную версию атома.");
  if(value.with!==undefined)links(value.with, "шага «"+value.id+"»");
  if(value.depends_on!==undefined)requireValid(Array.isArray(value.depends_on) && value.depends_on.every(id),
    "Проверьте список ожиданий шага «"+value.id+"».");
  if(value.control!==undefined){
    requireValid(object(value.control) && id(value.control.op), "Укажите операцию управления шагом «"+value.id+"».");
    const cases=value.control.cases;
    if(cases!==undefined)requireValid(object(cases) && Object.entries(cases).every(([key,v])=>id(key) && typeof v==="string"),
      "Проверьте ветки шага «"+value.id+"».");
  }
}
function header(doc:unknown):asserts doc is Omit<Document,"steps"> & {steps:unknown[]} {
  keys(doc, ["schema","name","inputs","steps","outputs"], "формулы");
  requireValid(doc.schema===1 && id(doc.name) && Array.isArray(doc.steps) && object(doc.inputs) &&
    Object.entries(doc.inputs).every(([k,v])=>id(k) && typeof v==="string" && v.length>0),
    "Укажите schema 1, имя формулы, входы и список шагов.");
  links(doc.outputs, "выходов формулы");
}
function checkDocument(doc:Document){
  header(doc);
  const names=new Set<string>();
  for(const step of doc.steps){
    atom(step);
    requireValid(!names.has(step.id), "Повторяется идентификатор шага «"+step.id+"». Задайте уникальные имена в ids.");
    names.add(step.id);
  }
  function target(key:string){
    requireValid(names.has(key), "Шаг «"+key+"» не найден. Проверьте ссылки и ожидания.");
  }
  for(const row of [doc.outputs,...doc.steps.map(s=>s.with??{})])for(const {ref} of Object.values(row)){
    if(!ref)continue;
    if(ref.startsWith("steps."))target(ref.slice(6));
    else requireValid(Object.hasOwn(doc.inputs,ref.slice(7)), "Источник «"+ref+"» не найден во входах формулы.");
  }
  for(const step of doc.steps)step.depends_on?.forEach(target);
}
function lookup(library:Connector[],allowed:ReadonlySet<string>){
  const found=new Map<string,Connector|null>();
  for(const block of library){
    const key=block.name+"@"+block.version;
    found.set(key,found.has(key)?null:block);
  }
  const checked=new Set<Connector>();
  return (name:unknown)=>{
    requireValid(typeof name==="string" && /^[A-Za-z][\w-]{0,63}@[1-9]\d*$/.test(name),
      "Укажите имя коннектора и точную версию в формате имя@версия.");
    const block=found.get(name);
    requireValid(block!==null, "В библиотеке несколько формул с именем и версией «"+name+"».");
    requireValid(block && id(block.name) && Number.isSafeInteger(block.version), "В библиотеке нет версии «"+name+"». Обновите коннекторы.");
    if(!checked.has(block)){
      checkData(block.document);
      checkDocument(block.document);
      requireValid(block.document.steps.length>0, "В коннекторе «"+name+"» нет шагов.");
      for(const step of block.document.steps)
        requireValid([step.use,...Object.values(step.control?.cases??{})].every(key=>allowed.has(key)),
          "Коннектор «"+name+"», шаг «"+step.id+"». Не все вычисления подтверждены каталогом библиотеки. Откройте полный исходник.");
      checked.add(block);
    }
    return block;
  };
}

function groups(draft:Draft,library:Connector[],find:ReturnType<typeof lookup>){
  const rows=connectorOrigins(draft,library);
  for(const row of rows){
    const {ref,changed,numbers}=row;
    const name=ref.name+"@"+ref.version, block=find(name);
    requireValid(!changed && numbers.length===block.document.steps.length,
      "Шаги «"+name+"» изменены или удалены. Проверьте полный исходник и отделите изменённую копию.");
    const start=numbers[0]-1;
    requireValid(block.document.steps.every((step,i)=>draft.document.steps[start+i]?.id===ref.steps[step.id]),
      "Шаги «"+name+"» должны идти подряд в исходном порядке. Откройте полный исходник.");
  }
  return rows;
}

// Only the connector's external input bindings vary across its copies. Values
// and links inside the versioned document are reconstructed from the library.
export function compactFormula(draft:Draft, library:Connector[],allowed:ReadonlySet<string>):unknown {
  checkData(draft);
  requireValid(parseDraft(JSON.stringify(draft)), "Проверьте полный исходник формулы и соответствие шагов коннекторов.");
  checkDocument(draft.document);
  const find=lookup(library,allowed);
  const calls=new Map<number,{value:Call; length:number}>();
  for(const {ref,numbers} of groups(draft,library,find)){
    const call=ref.name+"@"+ref.version, source=find(call).document;
    const start=numbers[0]-1;
    const args=new Map<string,Link>();
    source.steps.forEach((step,i)=>{
      for(const [port,link] of Object.entries(step.with??{})){
        if(link.ref?.startsWith("inputs."))args.set(link.ref.slice(7),draft.document.steps[start+i].with![port]);
      }
    });
    const value:Call={call,with:Object.fromEntries(args)};
    if(source.steps.some(s=>ref.steps[s.id]!==s.id))value.ids=ref.steps;
    calls.set(start,{value,length:source.steps.length});
  }
  const steps:(Call|Step)[]=[];
  for(let i=0;i<draft.document.steps.length;){
    const call=calls.get(i);
    steps.push(call?.value??draft.document.steps[i]);
    i+=call?.length??1;
  }
  return structuredClone({...draft.document,steps});
}

export function expandFormula(source:unknown, library:Connector[], base:Draft,allowed:ReadonlySet<string>):Draft {
  checkData(source);
  header(source);
  const find=lookup(library,allowed);
  const prior=base.connectors??[];
  if(prior.length){
    checkData(base);
    requireValid(parseDraft(JSON.stringify(base)), "Сначала проверьте полный исходник формулы.");
    checkDocument(base.document);
    groups(base,library,find);
  }
  const steps:Step[]=[];
  const previous=new Map(base.document.steps.map(s=>[s.id,s]));
  const refs:{order:number;ref:ConnectorRef}[]=[];
  for(const item of source.steps){
    if(!object(item) || !Object.hasOwn(item,"call")){
      atom(item);
      steps.push(item);
      continue;
    }
    keys(item, ["call","with","ids"], "вызова коннектора");
    const block=find(item.call);
    requireValid(refs.length<MAX_CONNECTORS, "В формуле допускается до "+MAX_CONNECTORS+" вставок.");
    const original=block.document.steps;
    const ids=item.ids??Object.fromEntries(original.map(s=>[s.id,s.id]));
    requireValid(item.ids!==null && object(ids) && Object.keys(ids).length===original.length &&
      original.every(s=>Object.hasOwn(ids,s.id) && id(ids[s.id])), "В ids укажите новое имя для каждого шага «"+item.call+"».");
    const mapping=ids as Record<string,string>;
    const local=new Set(Object.values(mapping));
    const index=prior.findIndex(r=>r.name===block.name && r.version===block.version && sameResult(r.steps,mapping));
    const ref=index<0?{name:block.name,version:block.version,steps:mapping}:prior[index];
    refs.push({order:index<0?prior.length:index,ref});
    const args=item.with;
    links(args,"вызова «"+item.call+"»");
    const used=new Set<string>();
    const bind=(link:Link):Link=>{
      if(!link.ref)return link;
      if(link.ref.startsWith("steps."))return {ref:"steps."+mapping[link.ref.slice(6)]};
      const key=link.ref.slice(7);
      requireValid(Object.hasOwn(args,key), "Укажите вход «"+key+"» для «"+item.call+"».");
      const input=args[key],kind=block.document.inputs[key];
      requireValid(!(input.ref?.startsWith("steps.") && local.has(input.ref.slice(6))),
        "Вход «"+key+"» не может ссылаться на шаг того же вызова.");
      if(input.ref?.startsWith("inputs."))requireValid(source.inputs[input.ref.slice(7)]===kind,
        "Проверьте источник и тип входа «"+key+"» для «"+item.call+"».");
      if(!input.ref){
        const issue=formulaValueError(kind,input.value);
        requireValid(!issue, "Вход «"+key+"». "+issue);
      }
      used.add(key);
      return input;
    };
    for(const step of original){
      const copy:Step={...step,id:mapping[step.id]};
      if(step.depends_on)copy.depends_on=step.depends_on.map(k=>mapping[k]);
      const fields=Object.fromEntries(Object.entries(step.with??{}).map(([key,v])=>[key,bind(v)]));
      // The wire format permits an omitted or empty input map for zero-port atoms.
      if(Object.keys(fields).length || (index<0?step:previous.get(copy.id))?.with)copy.with=fields;
      else delete copy.with;
      steps.push(copy);
    }
    requireValid(used.size===Object.keys(args).length, "Проверьте лишние входы вызова «"+item.call+"».");
  }
  const document={...source,steps};
  requireValid(prior.every(old=>!old.connection || refs.some(entry=>entry.ref===old)),
    "Вызов использует выбранное подключение. Сначала снимите его в настройках коннектора, затем измените версию или шаги.");
  // Draft outputs are bindings without a separate type schema. Only the full
  // editor can change their sources and the corresponding reference example.
  requireValid(sameResult(source.inputs,base.document.inputs) && sameResult(source.outputs,base.document.outputs),
    "Измените входы и выходы в полном исходнике вместе с примером и эталоном.");
  checkDocument(document);
  const draft=structuredClone({...base,document});
  if(refs.length || base.connectors?.length===0)
    draft.connectors=structuredClone(refs.sort((a,b)=>a.order-b.order).map(x=>x.ref));
  else delete draft.connectors;
  const labels=draft.presentation;
  if(labels){
    const retained=new Map(steps.map(s=>[s.id,s.use]));
    for(const key of Object.keys(labels.steps??{}))
      if(!retained.has(key) || retained.get(key)!==previous.get(key)?.use)delete labels.steps![key];
  }
  requireValid(parseDraft(JSON.stringify(draft)), "Проверьте структуру формулы, шаги и их подписи.");
  return draft;
}
