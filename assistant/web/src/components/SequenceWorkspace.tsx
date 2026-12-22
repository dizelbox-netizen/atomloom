import { useEffect, useRef, useState } from "react";
import { loomApi } from "../api";
import { atomKey, parseDraft, type Atom, type Catalog } from "../formulaEditor";
import { btn, field, message, pretty } from "../loom";
import type { HTTPProfiles } from "../httpWorkspace";
import { browserPreset, chain, httpPreset, matchesSequence, profilesFor, readReplies, readSequence,
  type Inspection, type Preset, type Sequence, type Stage, type StageResult, type StageView } from "../actionSequence";
import { browserDocument } from "./BrowserWorkspace";
import { download } from "./ConnectorExecution";
import FormulaMap from "./FormulaMap";
import StepEditor from "./StepEditor";
import LoomCatalog from "./LoomCatalog";

type Props={catalog?:Catalog; busy:boolean; work:(v:boolean)=>void; edit:(v:boolean)=>void};
type Options={browser:Atom[];http:HTTPProfiles;items:Preset[]};
const labels={browser:"Браузер","http-action":"HTTP · чтение и запись","http-read":"HTTP · чтение"};
const operations:Record<string,string>={open:"Открыть страницу",button:"Проверить кнопку",click:"Нажать по условию",matches:"Проверить текст",get:"GET"};
const plain=(error:unknown)=>error instanceof Error && !error.message.includes("{")?error.message:message(error);

function StageActions({stage,view,receipt,catalog}:{stage:Stage;view:StageView;receipt?:StageResult;catalog?:Catalog}){
  // Keep the editor’s step numbers even when the planner reorders independent nodes.
  const positions=new Map(stage.document.steps.map((n,i)=>[n.id,i+1]));
  const targets=new Map([...stage.gets??[],...stage.post?[stage.post]:[]].map(g=>[g.step,g.url]));
  const actions=view.actions?.map(a=>({step:a.step,label:operations[a.op]??a.op,url:a.url,
    detail:[a.text,a.selector].filter(Boolean).join(" · "),write:a.op==="click"}))??
    view.requests?.map(r=>({step:r.step,label:r.method+(r.conditional?" по условию":""),url:targets.get(r.step),detail:"",write:r.method==="POST"}))??[];
  return <div className="space-y-2">
    <p className="text-muted">Порядок действий по плану AtomLoom · номера шагов из редактора</p>
    <ol className="space-y-1">
      {actions.map(a=><li key={a.step} className="border-l-2 border-edge pl-2 py-1">
        <span className="text-muted">Шаг {positions.get(a.step)} · </span><strong>{a.label}</strong>
        {a.write && receipt && <span className="text-accent-2">{receipt.delivery==="skipped"?" · пропущено":" · имитация"}</span>}
        <code className="block">{a.detail||a.url}</code>
        <details><summary className="cursor-pointer text-muted">Атом и аргументы · {a.step}</summary>
          <pre className="whitespace-pre-wrap">{pretty(stage.document.steps.find(s=>s.id===a.step))}</pre>
          {a.write && stage.post && <pre className="whitespace-pre-wrap">Тело POST{"\n"}{pretty(stage.post.body)}</pre>}
        </details>
      </li>)}
    </ol>
    {receipt?.checks && <details>
      <summary>Проверки по шагам · {Object.keys(receipt.checks).length}</summary>
      {stage.document.steps.filter(s=>Object.hasOwn(receipt.checks!,s.id)).map(s=>
        <div className="flex gap-2" key={s.id}><span>Шаг {positions.get(s.id)}</span><code>{s.id}</code>
          <strong>{receipt.checks![s.id]?"Да":"Нет"}</strong></div>)}
    </details>}
    {receipt && <details><summary>Результат этапа</summary><pre className="whitespace-pre-wrap">{pretty(receipt.outputs)}</pre></details>}
    <details><summary>Все шаги и зависимости · {view.plan.nodes.length}</summary>
      <FormulaMap catalog={catalog} doc={stage.document} plan={view.plan}/>
    </details>
  </div>;
}

function StageEditor({stage,catalog,save,close}:{stage:Stage;catalog?:Catalog;save:(stage:Stage)=>void;close:()=>void}){
  const [text,write]=useState(()=>pretty({document:stage.document,sample:stage.input,expected:{}}));
  const [raw,source]=useState(false);
  const [error,warn]=useState("");
  const root=useRef<HTMLDivElement>(null);
  return <div ref={root} className="space-y-2">
    <StepEditor standalone stageOnly text={text} update={write} catalog={catalog} raw={raw} setRaw={source}>
      <LoomCatalog libraryOnly draft={text} update={write} catalog={catalog} load={()=>{}} error=""/>
    </StepEditor>
    <p className="text-muted">В цепочку попадут шаги и входные данные. Адреса HTTP, связи и тестовые ответы можно изменить в исходном коде цепочки.</p>
    <div className="flow-tools">
      <button className={btn+" flow-primary"} onClick={()=>{
        const d=parseDraft(text);
        if(!d || d.connectors || d.presentation || Object.keys(d.expected).length || root.current?.querySelector('[aria-invalid="true"]'))return warn("Проверьте поля и исходный код. На этапе нужны только формула и входы. Уберите подписи и оставьте expected пустым.");
        save({...stage,document:d.document,input:d.sample});
      }}>Применить к цепочке</button>
      <button className={btn} onClick={close}>Отменить</button>
    </div>
    {error && <p role="alert">{error}</p>}
  </div>;
}

export default function SequenceWorkspace({catalog,busy,work,edit}:Props){
  const [options,offer]=useState<Options>();
  const [pick,choose]=useState("");
  const [attempt,reload]=useState(0);
  const [problem,warn]=useState("");
  const [error,fail]=useState("");
  const [source,write]=useState(()=>pretty(chain([]).sequence));
  const [responses,observe]=useState(()=>pretty(chain([]).replies));
  const [code,showCode]=useState(false);
  const [editing,open]=useState("");
  const [customized,customize]=useState(false);
  const [inspection,show]=useState<Inspection>();
  const init=useRef(false);
  useEffect(()=>{
    let active=true;
    Promise.all([loomApi<{atoms:Atom[];examples:unknown[]}>("/browser-profiles"),
      loomApi<HTTPProfiles>("/http-profiles"),loomApi<unknown[]>("/http-examples")]).then(([b,h,files])=>{
      if(!active)return;
      const items=[...b.examples.map(v=>browserPreset(browserDocument(pretty(v),b.atoms))),...files.map(v=>httpPreset(v,h))]
        .filter(x=>x.stage.document.outputs.verified?.ref?.startsWith("steps."));
      if(!init.current){
        const keys=new URLSearchParams(location.search).getAll("stage");
        const requested=keys.map(key=>items.find(x=>x.key===key));
        if(keys.length>16||requested.some(x=>!x))warn("Не все формулы из ссылки доступны. Выберите этапы заново.");
        else if(keys.length){
          const data=chain(requested as Preset[]);write(pretty(data.sequence));observe(pretty(data.replies));
        }
        init.current=true;
      }
      offer({browser:b.atoms,http:h,items});choose(items[0]?.key??"");fail("");
    }).catch(err=>{if(active)fail(message(err));});
    return ()=>{active=false;};
  },[attempt]);
  let spec:Sequence|undefined,syntax="";
  try {spec=readSequence(source);}catch(e){syntax=plain(e);}
  const entries=spec?.stages??[];
  let fixtures;
  try{fixtures=readReplies(responses);}catch{ /* A draft may be incomplete while editing source. */ }
  const savedReplies=fixtures;
  function answer(id:string,key:string,value:string|boolean){
    const next=readReplies(responses);next.stages[id][key]=value;changed();observe(pretty(next));
  }
  function bind(index:number,key:string,value:string){
    const next={...entries[index].bind};
    if(!value)delete next[key];
    else{
      const [stage,output]=value.split(".");
      next[key]={stage,output};
    }
    const stage={...entries[index],bind:Object.keys(next).length?next:undefined};
    update(entries.map((s,j)=>j===index?stage:s));
  }
  function changed(){
    show(undefined);warn("");edit(true);customize(true);
    const url=new URL(location.href);
    if(url.searchParams.has("stage")){url.searchParams.delete("stage");history.replaceState(history.state,"",url);}
  }
  function update(stages:Stage[],next=responses){
    changed();write(pretty({schema:1,stages}));observe(next);open("");
  }
  function add(){
    const item=options?.items.find(x=>x.key===pick);
    if(!item||!spec)return;
    try{
      const replies=readReplies(responses);
      let i=1;
      while(entries.some(s=>s.id==="s"+i)||Object.hasOwn(replies.stages,"s"+i))i++;
      const id="s"+i;
      replies.stages[id]=item.replies;
      update([...entries,{...item.stage,id}],pretty(replies));
    }catch(e){warn(plain(e));}
  }
  function remove(id:string){
    if(entries.some(s=>Object.values(s.bind??{}).some(b=>b.stage===id)))return warn("Сначала уберите ссылки на этот этап в исходном коде.");
    try{
      const data=readReplies(responses);delete data.stages[id];
      update(entries.filter(s=>s.id!==id),pretty(data));
    }catch(e){warn(plain(e));}
  }
  function move(index:number,delta:number){
    const next=[...entries],j=index+delta;
    [next[index],next[j]]=[next[j],next[index]];
    try{readSequence(pretty({schema:1,stages:next}));update(next);}catch(e){warn(plain(e));}
  }
  async function inspect(trial:boolean){
    if(!spec||!entries.length)return;
    show(undefined);warn("");work(true);
    try{
      const replies=trial?readReplies(responses):undefined;
      const data=await loomApi<Inspection>(trial?"/sequence-replay":"/sequence-plan",
        {sequence:spec,...replies?{replies}:{}});
      if(!matchesSequence(spec,replies,data))throw Error("Ответ расходится с текущим документом. Повторите проверку.");
      show(data);
    }catch(e){warn(plain(e));}finally{work(false);}
  }
  async function upload(file:File,replay:boolean){
    work(true);
    try{
      if(file.size>1<<20)throw Error("Размер файла превышает 1 МБ.");
      const raw=await file.text();
      if(replay){const data=readReplies(raw);changed();observe(pretty(data));}
      else{const data=readSequence(raw);changed();write(pretty(data));observe(pretty(chain([]).replies));}
    }catch(e){warn(plain(e));}finally{work(false);}
  }
  return <fieldset className="space-y-3 min-w-0 [overflow-wrap:anywhere]" disabled={busy} aria-label="Цепочка формул">
    <h3 className="text-base font-semibold">Цепочка формул</h3>
    <p>Следующий этап начнётся, только если предыдущий вернул <code>verified = true</code>.
      {" "}Здесь можно проверить порядок действий без сети. Рабочие скилы не изменятся.</p>
    {error && <p role="alert">{error} <button className={btn} onClick={()=>{fail("");reload(n=>n+1);}}>Повторить загрузку</button></p>}
    <div className="flow-tools">
      <label className="min-w-0 grow basis-48">Добавить из примеров
        <select className={field} disabled={!options||!!editing} value={pick} onChange={e=>choose(e.target.value)}>
          {options?.items.map(item=><option key={item.key} value={item.key}>{item.stage.document.name} · {labels[item.stage.profile]}</option>)}
        </select>
      </label>
      <button className={btn} disabled={!spec||!pick||entries.length>=16||!!editing} onClick={add}>+ Добавить этап</button>
      <button className={btn} disabled={!!editing} aria-pressed={code} onClick={()=>showCode(!code)}>{code?"К схеме":"Исходный код цепочки"}</button>
    </div>
    {code && <section className="space-y-2">
      <p>Загрузите сначала цепочку, затем ответы для проверки. При замене цепочки ответы очищаются. Указывайте только тестовые данные.</p>
      {[false,true].map(replay=>{
        const title=replay?"Ответы для проверки":"Формулы и связи";
        const value=replay?responses:source;
        return <div className="space-y-1" key={title}>
          <label>{title}<textarea className={field+" font-mono"} rows={10} aria-label={title} spellCheck={false} value={value}
            onChange={e=>{changed();(replay?observe:write)(e.target.value);}}/></label>
          <div className="flow-tools">
            <input className="min-w-0 max-w-full" type="file" accept=".json" aria-label={title+" из файла"} onChange={e=>{
              const file=e.target.files?.[0];e.target.value="";if(file)void upload(file,replay);
            }}/>
            <button className={btn} onClick={()=>download(replay?"replies.json":"sequence.json",value)}>Скачать {replay?"ответы":"цепочку"}</button>
          </div>
        </div>;
      })}
    </section>}
    {syntax && <p className="text-warn" role="alert">{syntax}</p>}
    {!entries.length && !syntax && <p className="text-muted">Добавьте первый этап или откройте исходный код, чтобы загрузить свою цепочку.</p>}
    <div className="flow-tools">
      <button className={btn+" flow-primary"} disabled={!entries.length||!!editing} onClick={()=>void inspect(true)}>Проверить без сети</button>
      <button className={btn} disabled={!entries.length||!!editing} onClick={()=>void inspect(false)}>Показать план AtomLoom</button>
    </div>
    {problem && <p className="text-warn" role="alert">{problem}</p>}
    {busy && <p role="status">Жду ответ AtomLoom…</p>}
    {inspection && <div className="flow-trial" role="status">
      <strong>{!inspection.result?"План проверен. Шаги не запускались.":inspection.result.verified?
        "Все этапы подтверждены на примере":"Проверка остановилась на этапе "+inspection.result.stopped_at}</strong>
      <p>Этапов в плане · {entries.length}{inspection.result && " · проверено "+inspection.result.stages.length}. Внешних вызовов не было.</p>
      <details><summary>Идентификатор плана</summary><code>{inspection.plan.scope_sha256}</code></details>
    </div>}
    {!!entries.length && <nav className="flex flex-wrap items-center gap-2" aria-label="Порядок этапов">{entries.map((s,i)=>{
      const receipt=inspection?.result?.stages[i];
      const status=!inspection?.result?"":!receipt?"Пропущен":receipt.outputs.verified?"Подтверждён":"Остановка";
      return <button key={s.id} type="button" className={btn+" min-w-0 max-w-full text-left whitespace-normal"}
        onClick={()=>document.getElementById("sequence-stage-"+s.id)?.scrollIntoView({block:"start"})}>
        <span>{i+1} · {s.document.name}</span>{status && <span className={!receipt?"text-muted":receipt.outputs.verified?"text-ok":"text-warn"}> · {status}</span>}
      </button>;
    })}</nav>}
    {entries.map((stage,i)=>{
      const view=inspection?.plan.stages[i],row=inspection?.result?.stages[i];
      const atoms=options?profilesFor(stage.profile,options.browser,options.http):[];
      const available=catalog && {...catalog,atoms:[...catalog.atoms,...atoms],
        origins:{...catalog.origins,...Object.fromEntries(atoms.map(a=>[atomKey(a),"library" as const]))}};
      return <section key={stage.id} id={"sequence-stage-"+stage.id} className="rounded-lg border border-edge p-3 space-y-2" aria-label={"Этап "+stage.id}>
        <div className="flex flex-wrap items-baseline gap-2">
          <strong className="text-sm">{i+1}. {stage.document.name}</strong><span className="text-muted">{labels[stage.profile]} · {stage.document.steps.length} шагов · {stage.id}</span>
          {inspection?.result && <strong className={!row?"text-muted":row.outputs.verified?"text-ok":"text-warn"}>
            {!row?"Пропущен":row.outputs.verified?"Подтверждён на примере":"Не подтверждён"}</strong>}
        </div>
        {i>0 && <p>После подтверждения этапа <code>{entries[i-1].id}</code></p>}
        {Object.entries(stage.bind??{}).map(([key,ref])=><p key={key}><code>{ref.stage}.{ref.output} → {stage.id}.{key}</code> · ожидается {pretty(stage.input[key])}</p>)}
        <p>Результат проверяет <code>{stage.document.outputs.verified?.ref??"выход verified не задан"}</code></p>
        {view && i>0 && !editing && <details className="loom-fold"><summary>Передать результат предыдущего этапа</summary>
          <p>Выберите выход того же типа. Если значение отличается от ожидаемого, этап не запустится.</p>
          {Object.entries(stage.document.inputs).map(([port,kind])=>{
            const links=inspection!.plan.stages.slice(0,i).flatMap(p=>Object.entries(p.plan.outputs)
              .filter(([,type])=>type===kind).map(([k])=>p.id+"."+k));
            const current=stage.bind?.[port];
            return !!links.length && <label className="block" key={port}>{port} · ожидается {pretty(stage.input[port])}
              <select className={field} aria-label={"Источник "+stage.id+"."+port}
                value={current?current.stage+"."+current.output:""} onChange={e=>bind(i,port,e.target.value)}>
                <option value="">Значение из входных данных</option>
                {links.map(link=><option key={link}>{link}</option>)}
              </select>
            </label>;
          })}
        </details>}
        {savedReplies && Object.hasOwn(savedReplies.stages,stage.id) && !editing && !code &&
          <details className="loom-fold"><summary>Тестовые ответы · {Object.keys(savedReplies.stages[stage.id]).length}</summary>
            <p>Измените ответ и снова нажмите «Проверить без сети». Для GET укажите текст ответа сервера.</p>
            {Object.entries(savedReplies.stages[stage.id]).map(([key,val])=><label className="block" key={key}>{key}
              {typeof val==="boolean"?<select className={field} aria-label={stage.id+"."+key} value={String(val)}
                onChange={e=>answer(stage.id,key,e.target.value==="true")}><option value="true">Да</option><option value="false">Нет</option></select>:
                <textarea className={field+" font-mono"} rows={3} value={val} aria-label={stage.id+"."+key}
                  onChange={e=>answer(stage.id,key,e.target.value)}/>}
            </label>)}
          </details>}
        {view && <StageActions stage={stage} view={view} receipt={row} catalog={available}/>}
        {editing===stage.id?<StageEditor stage={stage} catalog={available} close={()=>{open("");edit(customized);}}
          save={next=>update(entries.map(s=>s===stage?next:s))}/>:
          <div className="flow-tools">
            <button className={btn} disabled={!!editing||!options||!catalog} onClick={()=>{open(stage.id);show(undefined);showCode(false);edit(true);}}>Редактировать этап</button>
            <button className={btn} disabled={!!editing||!i} onClick={()=>move(i,-1)}>↑ Выше</button>
            <button className={btn} disabled={!!editing||i===entries.length-1} onClick={()=>move(i,1)}>↓ Ниже</button>
            <button className={btn} disabled={!!editing} onClick={()=>remove(stage.id)}>Убрать</button>
          </div>}
      </section>;
    })}
  </fieldset>;
}
