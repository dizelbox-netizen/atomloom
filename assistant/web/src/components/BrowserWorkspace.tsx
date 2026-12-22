import { validBrowserReplay } from "../browserReplay";
import { revealFormulaStep } from "../formulaNavigation";
import { useEffect, useRef, useState } from "react";
import { loomApi } from "../api";
import { atomIndex, atomKey, blank, defaults, draftError, parseDraft, title, type Atom, type Catalog, type Draft } from "../formulaEditor";
import { formulaValueError, parseFormulaJSON } from "../formulaJSON";
import { btn, changed, field, message, pretty, type Data, type Definition, type Example, type Plan } from "../loom";
import { saveFormulaVersion, saveVersionError, type FormulaBase } from "../saveFormulaVersion";
import { sameResult } from "../loomDraft";
import { download } from "./ConnectorExecution";
import FormulaEffects from "./FormulaEffects";
import { TrialOutput } from "./FormulaTrial";
import LoomCatalog from "./LoomCatalog";
import StepEditor from "./StepEditor";

type Observations = Record<string,boolean|string>;
type Workspace = Draft & {replay: Observations};
type Profiles = {atoms:Atom[]; operations:Record<string,string>; examples:Workspace[]};
type Action = {step:string; atom:string; op:string; url:string; selector?:string; text?:string};
type Inspection = {mode:"plan"|"replay"; plan:Plan; actions:Action[]; scope_sha256:string; verification_step?:string; result?:{
  steps:string[]; checks:Record<string,boolean>; plan_sha256:string; scope_sha256:string; outputs:Data; mode:"replay"; delivery?:"skipped"|"simulated";
}};
type Props = {catalog?:Catalog; load:()=>void; catalogError:string; busy:boolean; work:(value:boolean)=>void;
  dirty:boolean; edit:(value:boolean)=>void; initial?:Example; base?:FormulaBase; focus?:string;
  saved?:(definition:Definition,version:number)=>void};

function observationSteps(draft:Draft,atoms:Atom[]){
  const specs=atomIndex({atoms,operators:[]});
  return draft.document.steps.flatMap(s=>{
    const spec=specs.get(s.use);
    if(spec?.effect!=="read")return [];
    if(spec.output==="bool")return [{...s,body:false}];
    return spec.output==="string" && spec.capabilities?.includes("network.get") ? [{...s,body:true}] : [];
  });
}

function fitsReply(value:unknown,body:boolean){
  return body?typeof value==="string" && new TextEncoder().encode(value).length<=1<<20 : typeof value==="boolean";
}

export function browserDocument(text:string,atoms?:Atom[]):Workspace {
  const value=parseFormulaJSON(text);
  if(!value || typeof value!=="object" || Array.isArray(value))throw Error("Выберите документ AtomLoom в JSON.");
  const obj=value as Data;
  const packed=Object.hasOwn(obj,"document");
  if(packed && Object.keys(obj).some(k=>!["document","sample","expected","replay","presentation"].includes(k)))
    throw Error("В файле есть настройки исполнителя или лишние поля.");
  const doc=(packed?obj.document:obj) as Draft["document"];
  if(doc?.schema!==1 || !doc.inputs || Object.keys(doc).some(k=>!["schema","name","inputs","steps","outputs"].includes(k)))
    throw Error("Проверьте версию и поля документа.");
  const empty=Object.fromEntries(Object.entries(doc.inputs).map(([k,t])=>[k,defaults[t]??null]));
  const draft=parseDraft(pretty({document:doc,sample:obj.sample??empty,expected:obj.expected??{},presentation:obj.presentation}));
  const replay=Object.hasOwn(obj,"replay")?obj.replay:{};
  if(!draft || !replay || typeof replay!=="object" || Array.isArray(replay) ||
    Object.values(replay).some(v=>typeof v!=="boolean" && !fitsReply(v,true)))
    throw Error("Нужны формула, логические ответы браузера и текстовые ответы GET до 1 МБ.");
  if(atoms && Object.hasOwn(obj,"replay")){
    const observations=observationSteps(draft,atoms);
    const checks=observations.map(s=>s.id);
    const missing=checks.filter(id=>!Object.hasOwn(replay,id));
    const extra=Object.keys(replay).filter(id=>!checks.includes(id));
    if(missing.length || extra.length)throw Error([
      missing.length && "Нет ответа для шагов "+missing.join(", ")+".",
      extra.length && "Лишние ответы в replay для шагов "+extra.join(", ")+"."
    ].filter(Boolean).join(" "));
    for(const s of observations)if(!fitsReply((replay as Data)[s.id],s.body))
      throw Error("Неверный тип ответа для шага "+s.id+". "+(s.body?"Укажите текст ответа GET.":"Нужно значение true или false."));
  }
  return {...draft,replay:replay as Observations};
}

function matches(data:Inspection,draft:Draft,catalog:Catalog,operations:Profiles["operations"],replay?:Observations) {
  const {plan,result,actions}=data, nodes=plan?.nodes;
  const specs=atomIndex(catalog);
  const steps=new Map(draft.document.steps.map(s=>[s.id,s.use]));
  if(!Array.isArray(nodes) || !Array.isArray(actions) || !/^[a-f0-9]{64}$/.test(plan.hash) ||
      !/^[a-f0-9]{64}$/.test(data.scope_sha256) || steps.size!==nodes.length || new Set(nodes.map(n=>n.id)).size!==nodes.length ||
      nodes.some(n=>!n.atom || steps.get(n.id)!==atomKey(n.atom) || specs.get(atomKey(n.atom))?.effect!==n.atom.effect) ||
      !sameResult(Object.keys(plan.outputs).sort(),Object.keys(draft.document.outputs).sort()) ||
      !sameResult(nodes.filter(n=>n.atom.effect!=="pure").map(n=>[n.id,atomKey(n.atom)]),actions.map(a=>[a.step,a.atom])))return false;
  if(!actions.length || actions[0].op!=="open" || !actions.every((a,i)=>{
    const ports=draft.document.steps.find(s=>s.id===a.step)?.with;
    const get=specs.get(a.atom)?.capabilities?.includes("network.get")===true;
    if(!ports || !Object.hasOwn(operations,a.atom) || operations[a.atom]!==a.op ||
        get!==(a.op==="get") || (!get && a.url!==actions[0].url))return false;
    if(get && (a.selector!==undefined || a.text!==undefined || new URL(a.url).origin!==new URL(actions[0].url).origin))return false;
    if(i && !get && ports.url?.ref!=="steps."+actions[0].step)return false;
    return (i && !get?["selector","text"] as const:["url"] as const).every(k=>{
      const link=ports[k];
      return typeof a[k]==="string" && a[k]===(link?.ref?.startsWith("inputs.")?draft.sample[link.ref.slice(7)]:link?.value);
    });
  }))return false;
  const verified=draft.document.outputs.verified?.ref;
  const last=actions[actions.length-1];
  if(!verified?.startsWith("steps.") || (actions.some(a=>a.op==="get") ? last.op!=="get" || verified!=="steps."+data.verification_step :
      last.op!=="matches" || verified!=="steps."+last.step))return false;
  if(!replay)return data.mode==="plan" && result===undefined;
  const clicks=actions.filter(a=>a.op==="click");
  return data.mode==="replay" && !!result && result.plan_sha256===plan.hash && result.scope_sha256===data.scope_sha256 &&
    sameResult(nodes.filter(n=>n.atom.effect==="external").map(n=>n.id),clicks.map(a=>a.step)) &&
    Object.entries(replay).every(([id,value])=>typeof value!=="string" || actions.some(a=>a.step===id && a.op==="get")) &&
    validBrowserReplay(result,plan,draft.document,replay);
}

export default function BrowserWorkspace({catalog,load,catalogError,busy,work,dirty,edit,initial,base,focus,saved}:Props){
  const [profiles,setProfiles]=useState<Profiles>();
  const [refresh,reload]=useState(0);
  const [error,warn]=useState("");
  const [text,write]=useState("");
  const [raw,source]=useState(false);
  const [values,observe]=useState<Observations>({});
  const [inspection,show]=useState<Inspection>();
  const [compact,collapse]=useState(false);
  const [revision,reset]=useState(0);
  const [origin,setOrigin]=useState(base);
  const [receipt,confirmSave]=useState("");
  const saving=useRef<string>();
  const pendingFocus=useRef(focus);
  const file=useRef<HTMLInputElement>(null);
  const initialized=useRef(false);
  const editor=useRef<HTMLDivElement>(null);
  const draft=parseDraft(text);
  const available=catalog && profiles && {...catalog,atoms:[...catalog.atoms,...profiles.atoms],
    origins:{...catalog.origins,...Object.fromEntries(profiles.atoms.map(a=>[atomKey(a),"library" as const]))}};
  const observations=draft && profiles?observationSteps(draft,profiles.atoms):[];
  const replay=Object.fromEntries(observations.map(s=>[s.id,
    Object.hasOwn(values,s.id) && fitsReply(values[s.id],s.body)?values[s.id]:s.body?"":false]));
  function open({replay,...next}:Workspace,example?:string){
    if(dirty && !window.confirm("Закрыть текущую формулу без сохранения?"))return;
    if(!saved){
      const url=new URL(location.href);
      if(example)url.searchParams.set("browserExample",example);
      else url.searchParams.delete("browserExample");
      history.replaceState(history.state,"",url);
    }
    pendingFocus.current=undefined;setOrigin(undefined);saving.current=undefined;confirmSave("");
    write(pretty(next));observe(replay);source(false);show(undefined);edit(false);warn("");reset(n=>n+1);
  }
  useEffect(()=>{
    let active=true;
    loomApi<Profiles>("/browser-profiles").then(info=>{
      if(!active)return;
      if(!Array.isArray(info?.atoms) || !info.atoms.length || new Set(info.atoms.map(atomKey)).size!==info.atoms.length ||
        !info.operations || Object.keys(info.operations).length!==info.atoms.length ||
        info.atoms.some(atom=>typeof info.operations[atomKey(atom)]!=="string" || !info.operations[atomKey(atom)]) ||
        !Array.isArray(info.examples))throw Error("Не удалось сверить версии браузерных атомов.");
      const examples=info.examples.map(example=>browserDocument(pretty(example),info.atoms));
      const stored=!initialized.current && initial ? browserDocument(pretty({document:initial.document,
        sample:initial.sample,expected:initial.expected,presentation:initial.presentation,replay:initial.browser?.replay}),info.atoms):undefined;
      setProfiles({...info,examples});
      if(initialized.current)return;
      initialized.current=true;
      if(stored){
        const {replay,...ex}=stored;
        write(pretty(ex));observe(replay);
      }else if(examples.length){
        const requested=!saved && new URLSearchParams(location.search).get("browserExample");
        const selected=requested ? examples.find(x=>x.document.name===requested) :
          examples.reduce((a,b)=>a.document.steps.length<=b.document.steps.length?a:b);
        if(!selected){
          write(pretty(blank()));
          warn("Этот пример недоступен. Выберите формулу из списка.");
          return;
        }
        const {replay,...ex}=selected;
        write(pretty(ex));observe(replay);
      }else write(pretty(blank()));
    }).catch(e=>{if(active)warn(initial?"Не удалось открыть сохранённую формулу. Сверьте её шаги и ответы примера с каталогом.":message(e));});
    return ()=>{active=false;};
  },[refresh]);
  useEffect(()=>{
    const id=pendingFocus.current;
    if(!profiles || !text || !id)return;
    pendingFocus.current=undefined;
    if(!revealFormulaStep(editor.current,false,id))warn("В открытой версии не найден шаг "+id+".");
  },[profiles,text]);
  function reloadCatalog(){
    show(undefined);warn("");setProfiles(undefined);reload(n=>n+1);load();
  }
  function invalidate(){saving.current=undefined;confirmSave("");edit(true);show(undefined);warn("");}
  function update(next:string){invalidate();write(next);}
  function reveal(id:string){
    if(!revealFormulaStep(editor.current,raw,id))warn("Не удалось однозначно найти шаг в текущем документе.");
  }
  function checked(){
    if(!draft || draft.connectors || Object.keys(draft).some(k=>!["document","sample","expected","presentation"].includes(k))){
      warn(draft?"Оставьте только документ, пример, подписи и эталон.":draftError(text));return;
    }
    if(editor.current?.querySelector('[aria-invalid="true"]')){warn("Исправьте отмеченные поля.");return;}
    return draft;
  }
  async function check(simulate:boolean){
    show(undefined);warn("");
    if(!available || !profiles || !draft || !checked())return;
    work(true);
    try {
      const data=await loomApi<Inspection>(simulate?"/browser-replay":"/browser-plan",
        {document:draft.document,input:draft.sample,...simulate?{replay}:{}});
      const valueError=formulaValueError(undefined,data.result?.outputs);
      if(valueError)return warn(valueError);
      if(!matches(data,draft,available,profiles.operations,simulate?replay:undefined))return warn("Ответ не совпал с шагами или версией формулы.");
      collapse(data.plan.nodes.length>12 && data.actions.length<data.plan.nodes.length);show(data);
    } catch(e){warn(String(e).includes("policy_denied")?
      "Проверьте адреса и зависимости. Запросы GET должны идти на сервер страницы. Свяжите verified с последней проверкой текста или с результатом последнего GET.":message(e));}
    finally{work(false);}
  }
  async function upload(source:File){
    work(true);
    try{
      if(source.size>4<<20)throw Error("Размер файла превышает 4 МБ.");
      open(browserDocument(await source.text(),profiles?.atoms));
    }catch(e){warn(e instanceof Error?e.message:"Не удалось открыть файл.");}
    finally{work(false);}
  }
  const result=inspection?.result;
  const canSave=result?.outputs.verified===true && draft && (!Object.keys(draft.expected).length || sameResult(draft.expected,result.outputs));
  async function saveChecked(){
    const data=checked();
    if(!data || !result || !canSave || busy || receipt)return;
    work(true);warn("");
    try{
      const id=saving.current??=crypto.randomUUID();
      const {definition,version}=await saveFormulaVersion(data,{browser:{replay}},
        {hash:result.plan_sha256,outputs:result.outputs},id,origin);
      confirmSave(definition.id+" v"+version);
      setOrigin({name:definition.id,rev:definition.rev,purpose:definition.versions[version-1].purpose});
      edit(false);changed();saved?.(definition,version);
    }catch(e){warn(saveVersionError(e));}
    finally{work(false);}
  }
  const positions=new Map(draft?.document.steps.map((step,i)=>[step.id,i]));
  const clickId=inspection?.actions.find(a=>a.op==="click")?.step;
  const gate=clickId && draft?.document.steps[positions.get(clickId)!]?.with?.enabled?.ref;
  return <fieldset className="min-w-0 space-y-3 [overflow-wrap:anywhere]" disabled={busy}>
    <h3 className="text-base font-semibold">Формулы браузера</h3>
    <p>Соберите шаги и проверьте их без сети. AtomLoom использует ответы примера. Страница не откроется, кнопки на сайте останутся нетронутыми.</p>
    <p className="text-muted">Сохраните проверенную версию, опубликуйте её и подключите к скилу. Для действий браузера выдайте отдельное разрешение на этом компьютере для скила или правила входящих.</p>
    {error && <p role="alert" className="text-warn">{error}</p>}
    {!profiles?error?<button className={btn} onClick={()=>{warn("");reload(n=>n+1);}}>Загрузить заново</button>:<p>Загружаю каталог…</p>:<>
      <div className="flow-tools">
        {profiles.examples.map(item=><button key={item.document.name} className={btn}
          aria-pressed={!dirty && draft?.document.name===item.document.name && sameResult(draft.document,item.document)}
          onClick={()=>open(item,item.document.name)}>Пример · {item.document.name}</button>)}
        <button className={btn} onClick={()=>open({...blank(),replay:{}})}>С чистого листа</button>
        <button className={btn} onClick={()=>file.current?.click()}>Открыть JSON</button>
        <input hidden type="file" accept="application/json,.json" ref={file} aria-label="Файл формулы браузера" onChange={event=>{
          const item=event.target.files?.[0];event.target.value="";if(item)void upload(item);
        }}/>
      </div>
      <FormulaEffects draft={draft} catalog={available} reveal={reveal} browser={profiles.operations}/>
      <div className="flow-trial space-y-2">
        <strong>Ответы для прогона без сети</strong>
        {observations.map(s=>s.body?<label key={s.id} className="block space-y-1">
          Тело ответа GET · <code>{s.id}</code>
          <textarea className={field+" font-mono"} rows={2} spellCheck={false} value={String(replay[s.id])}
            onChange={e=>{
              if(!fitsReply(e.target.value,true))return warn("Размер ответа GET превышает 1 МБ.");
              invalidate();observe({...values,[s.id]:e.target.value});
            }}/>
        </label>:<label key={s.id} className="flex items-center gap-2">
          <input type="checkbox" checked={replay[s.id]===true} onChange={e=>{invalidate();observe({...values,[s.id]:e.target.checked});}}/>
          {title(s.use,available)} · <code>{s.id}</code> · {replay[s.id]?"да":"нет"}</label>)}
        <div className="flow-tools">
          <button className={btn} disabled={!available || !draft} onClick={()=>void check(false)}>Показать план AtomLoom</button>
          <button className={btn+" flow-primary"} disabled={!available || !draft} onClick={()=>void check(true)}>Проверить без сети</button>
          <button className={btn} disabled={!available || !draft} onClick={()=>{if(checked())download("workspace.json",pretty({...draft,replay}));}}>Скачать вместе с примером</button>
        </div>
        <details><summary className="cursor-pointer text-accent-2">Запустить отдельно в CLI</summary>
          <p>Сохраните три файла в одну папку. Команда использует только данные примера.</p>
          <div className="flow-tools">{draft && [["formula.json",draft.document],["input.json",draft.sample],["replay.json",replay]].map(([key,data])=>
            <button key={String(key)} className={btn} disabled={!available} onClick={()=>{if(checked())download(String(key),pretty(data));}}>{String(key)}</button>)}</div>
          <code>atomloom run-browser formula.json --input input.json --replay replay.json</code>
        </details>
      </div>
      {inspection && draft && <section className="flow-trial space-y-2" aria-label="План браузера">
        <strong>{result?"Прогон на примере":"План без запуска"} · шагов {inspection.plan.nodes.length}</strong>
        {result && <>
          <p role="status" className={result.outputs.verified?"text-ok":"text-warn"}>{result.delivery==="simulated"?"Нажатие смоделировано. ":result.delivery==="skipped"?"Нажатие пропущено. ":""}
            {inspection.actions.at(-1)?.op==="get"?
              result.outputs.verified?"Данные API в примере подтверждают результат.":"Данные API в примере не подтверждают результат.":
              result.outputs.verified?"Ожидаемый текст найден в примере.":"Ожидаемый текст в примере отсутствует."}</p>
          {gate && <p>Условие нажатия · <button className="text-accent-2" onClick={()=>reveal(gate.slice(6))}>
            <code>{gate}</code> ↓</button> · <strong>{result.checks[gate.slice(6)]?"да":"нет"}</strong></p>}
          <p>Проверка результата · <button className="text-accent-2" onClick={()=>reveal(draft.document.outputs.verified.ref!.slice(6))}>
            <code>{draft.document.outputs.verified.ref}</code> ↓</button></p>
          {!!Object.keys(draft.expected).length && <p>{sameResult(draft.expected,result.outputs)?"Ответ совпал с эталоном":"Ответ отличается от эталона"}</p>}
        </>}
        {result && (receipt?<p role="status">Сохранена и проверена {receipt}. Для публикации откройте в скиле «Формула» → «Выбрать готовую».</p>:<>
          <button type="button" className={btn+" flow-primary"} disabled={!canSave || busy} onClick={()=>void saveChecked()}>
            {origin?.name===draft.document.name?"Сохранить новую версию":"Сохранить в библиотеку формул"}
          </button>
          <p className="text-muted">В библиотеку попадут шаги, входы и ответы примера. Уберите пароли, токены и личные данные перед сохранением.</p>
          {!canSave?<p className="text-warn">{!result.outputs.verified?"Пример должен подтвердить результат. Проверьте последнее условие.":"Ответ примера должен совпасть с эталоном."}</p>:
            !Object.keys(draft.expected).length && <p>Ответ примера станет эталоном этой версии.</p>}
        </>)}
        {inspection.actions.length<inspection.plan.nodes.length && <label className="flex items-center gap-2">
          <input type="checkbox" checked={compact} onChange={e=>collapse(e.target.checked)}/>
          Только действия · {inspection.actions.length} из {inspection.plan.nodes.length}
        </label>}
        <p className="text-muted">В порядке выполнения. Номер шага открывает {raw?"его код":"редактор"}.</p>
        {inspection.plan.nodes.map((node,index)=>{
          const a=inspection.actions.find(action=>action.step===node.id);
          if(compact && !a)return null;
          const i=positions.get(node.id)!;
          const key=atomKey(node.atom);
          const details=<>
            <p><code>{key}</code> · {node.id}</p>
            {a && <code>{a.op==="get"?"GET ":""}{a.url}</code>}
            {a?.selector && <p>Селектор <code>{a.selector}</code> · текст «{a.text}»</p>}
            {!a && Object.entries(draft.document.steps[i]?.with??{}).map(([port,value])=>
              <div key={port}><code>{port} ← {value.ref??JSON.stringify(value.value)}</code></div>)}
            {!!node.dependencies?.length && <p className="text-muted">После · {node.dependencies.join(", ")}</p>}
            {draft.document.steps[i]?.with?.enabled?.ref && <p>Условие · <code>{draft.document.steps[i].with?.enabled.ref}</code></p>}
          </>;
          return <div key={node.id} className="border-t border-edge pt-2">
            <div className="flex items-baseline flex-wrap gap-x-3 gap-y-1">
              <button className="text-accent-2" onClick={()=>reveal(node.id)}>Шаг {i+1} · {title(key,available)} ↓</button>
              {i!==index && <span className="text-muted">В плане № {index+1}</span>}
              {result && Object.hasOwn(result.checks,node.id) &&
                <strong className="ml-auto">Результат · {result.checks[node.id]?"да":"нет"}</strong>}
            </div>
            {compact && a?<details>
              <summary className="cursor-pointer text-muted">
                <code>{node.id}</code>{a.text?" · «"+a.text+"»":""} · {a.op==="get"?"Адрес GET":"Параметры"}
              </summary>
              {details}
            </details>:details}
          </div>;
        })}
        {result && <details>
          <summary className="cursor-pointer text-accent-2">Все выходы формулы</summary>
          <TrialOutput output={result.outputs} presentation={draft.presentation}/>
        </details>}
        <details><summary>Версия плана</summary>
          <p>План · {inspection.plan.hash}</p><p>План и входы · {inspection.scope_sha256}</p>
        </details>
      </section>}
      <div ref={editor} onChange={event=>{if(event.target instanceof HTMLElement && event.target.hasAttribute("aria-invalid"))invalidate();}}>
        <StepEditor key={revision} standalone connectorEditor text={text} update={update} catalog={available} raw={raw} setRaw={source}>
          <LoomCatalog draft={text} update={update} catalog={available} load={reloadCatalog} error={catalogError}/>
        </StepEditor>
      </div>
    </>}
  </fieldset>;
}
