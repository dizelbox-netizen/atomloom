import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { loomApi } from "../api";
import { runLabel } from "../approval";
import { readDraft, readRun, savedVersion, verifiedRevision, writeDraft, writeRun, type PendingRun, type TabDraft } from "../loomDraft";
import { blank,countLetters,draftError,parseDraft,type Catalog,type Draft } from "../formulaEditor";
import { checkConnector, connectorDraft, connectorOrigins, detachConnectors, type Connector, type ConnectorSource } from "../formulaBlocks";
import { btn,changed,currentExecutor,field,hostStatus,labels,message,pretty,type Data,type Definition,type Example,type Overview,type Plan,type Run } from "../loom";
import type { Task } from "../types";
import FormulaMap from "./FormulaMap";
import BrowserWorkspace from "./BrowserWorkspace";
import type { FormulaBase } from "../saveFormulaVersion";
import FormulaSources from "./FormulaSources";
import FormulaView,{FormulaDetails} from "./FormulaView";
import { ConnectorCacheStatus,sameResult,simulate,TrialInputs,TrialOutput,TrialReplay,TrialSummary,type ConnectorCache,type Trial } from "./FormulaTrial";
import LoomCatalog from "./LoomCatalog";
import LoomRun from "./LoomRun";
import SkillBinding,{type Options} from "./SkillBinding";
import StepEditor from "./StepEditor";
import { PortableEditor, portableDraft, type PortableDraft } from "./ConnectorExecution";
import { openHTTPDocument, type HTTPDocument, type HTTPProfiles } from "../httpWorkspace";

export type WorkspaceProps={data:Overview;tasks:Task[];skills?:{name:string;title?:string}[];
  skill?:string;eventOnly?:boolean;navigate?:(tab:string)=>void};
type Page="home"|"library"|"edit"|"check"|"version"|"bind"|"history"|"trial"|"http"|"browser";
const templates=[["new-open-items","Найти новые обращения","Сравнить две таблицы и вернуть новые открытые обращения."],
  ["triage","Расставить приоритеты","Отобрать новые обращения и запросить оценку срочности."],
  ["owner-review","Запросить решение","Показать текст владельцу и дождаться ответа."],
  ["hybrid-review","Оценить текст с ИИ","Дать владельцу выбор между своим ответом и моделью."]];
const primary=btn+" flow-primary";
function initialVersion(skill?:string){
  const q=new URLSearchParams(window.location.search);
  if(!skill || q.get("skill")!==skill || q.get("tab")!=="formula" || !q.has("version"))return;
  const raw=q.get("version")!;
  return {name:q.get("formula"),num:/^[1-9]\d*$/.test(raw)?Number(raw):0,edit:q.get("mode")==="edit",step:q.get("step")??undefined};
}
function initialConnector(skill?:string){
  const q=new URLSearchParams(window.location.search);
  if(!skill || q.get("skill")!==skill || q.get("tab")!=="formula" || q.has("version") || !q.has("block"))return;
  return {name:q.get("block"),version:q.get("blockVersion")};
}

export default function FormulaWorkspace({data,skill,skills=[],tasks,eventOnly,navigate}:WorkspaceProps){
  const start=skill?"home":"library";
  const [link]=useState(()=>initialVersion(skill));
  const [source]=useState(()=>initialConnector(skill));
  const [block,setBlock]=useState<Connector>();
  const [library,setLibrary]=useState<Connector[]>();
  const [detached,setDetached]=useState("");
  const [sourceError,failSource]=useState("");
  const [page,setPage]=useState<Page>(link?"version":start);
  const [query,search]=useState("");
  const [run,setRun]=useState("");
  const [current,select]=useState<Definition>();
  const [version,setVersion]=useState(0);
  const [dest,destination]=useState(skill??"");
  const [catalog,inventory]=useState<Catalog>();
  const pendingCatalog=useRef<Promise<Catalog>>();
  const [catalogError,report]=useState("");
  const [local,setLocal]=useState(()=>readDraft(skill));
  const last=useRef(local);
  const [storageError,warnStorage]=useState("");
  const [conflict,compare]=useState<Definition>();
  const {text="",purpose="",raw=false}=local??{};
  const [revision,resetEditor]=useState(0);
  const [focusAtom,focusOn]=useState(false);
  const [error,fail]=useState("");
  const [busy,work]=useState(false);
  const [notice,notify]=useState("");
  const [trial,setSim]=useState<Trial>();
  const [validationCache,setValidationCache]=useState<ConnectorCache>();
  const sim=trial?.outputs;
  const [plan,preview]=useState<Plan>();
  const [options,configure]=useState<Options>();
  const [detaching,askDetach]=useState<number>();
  const [input,changeInput]=useState<Data>({});
  const [request,setRequest]=useState("");
  const [portable,setPortable]=useState<{formula:HTTPDocument;draft:PortableDraft;dirty:boolean;
    base?:{name:string;rev:number;purpose:string}}>();
  const [browser,setBrowser]=useState<{initial?:Example;dirty:boolean;base?:FormulaBase;focus?:string}>();
  const httpFile=useRef<HTMLInputElement>(null);
  const [intent,replace]=useState<{ex:Example;purpose:string;focus?:string}>();
  const root=useRef<HTMLDivElement>(null);
  const [pending,setPending]=useState(()=>readRun(skill));
  const offline=data.state!=="ready";
  const selected=data.bindings?.find(b=>b.skill===skill);
  const [linkedName]=useState(selected?.name);
  const connected=data.definitions.find(d=>d.id===selected?.name);
  const managed=options?.blocks.includes("managed");
  const template=data.managed_templates?.find(t=>t.skill===skill);
  const comparison=template?.message_preview && selected && !template.read_only && !connected?.paused?
    {source:template.message_preview,working:selected,issues:template.connection_issues}:undefined;
  const operations=data.managed_templates?.flatMap(t=>[...t.operations,...t.ports??[]]);
  const fullVersion=template?.connector_version??(template?.editor_template?template.expanded_version:template?.editor_version);
  // Browsing, editing, trial and execution must resolve the same binding.
  // Only an explicit visit to history may select a different version.
  const v=current?.versions[version-1];
  const active=current?.active===version && !current?.paused;
  const restricted=(name?:string)=>data.definitions.some(d=>d.id===name &&
    (d.versions.some(x=>x.managed) || (!data.editor_schema && data.bindings?.some(b=>b.name===d.id))));
  const protectedVersion=(!!skill && !options) || managed || restricted(current?.id);
  const draft=parseDraft(text);
  const canEdit=page==="edit"||page==="check";
  const visibleVersion=page==="version"||page==="bind"||page==="trial";
  const visibleExample=canEdit?draft:visibleVersion?v:undefined;
  const origins=visibleExample?connectorOrigins(visibleExample,library):[];
  const needsLibrary=!!origins.length && !library && !offline;
  const legacyDraft=!!(template?.editor_template && fullVersion && draft?.document.name===selected?.name &&
    (draft?.document.steps.some(s=>s.use.startsWith("assistant.")) || (template.connector_version && !draft?.connectors?.length)));
  const protectedDraft=managed || restricted(draft?.document.name) ||
    draft?.document.steps.some(s=>operations?.some(op=>op.atom===s.use));
  const previewOnly=protectedDraft && (!data.editor_schema || (!!template?.read_only && !data.demo));
  const connectionIssue=selected?.name===current?.id?template?.connection_issues?.[version]:undefined;
  const hasExpected=!!draft && Object.keys(draft.expected).length>0;
  const newOutputs=draft && sim && hasExpected && Object.entries(draft.expected).every(
    ([key,value])=>Object.hasOwn(sim,key) && sameResult(value,sim[key]))?
    Object.keys(sim).filter(key=>!Object.hasOwn(draft.expected,key)):[];
  const mismatch=hasExpected && !!sim && !newOutputs.length && !sameResult(draft?.expected,sim);
  const rev=(name:string)=>data.definitions.find(d=>d.id===name)?.rev??0;
  const savedInputs=options?.binding;
  const sources=savedInputs && savedInputs.name===selected?.name && savedInputs.version===selected?.version?
    Object.fromEntries(Object.keys(connected?.versions[selected!.version-1]?.inputs??{}).map(k=>{
      const link=savedInputs.inbox_link;
      if(link && (link.number===k || Object.hasOwn(link.templates,k)))
        return [k,link.number===k?"номер из ссылки Чатзона":link.page===k?"ссылка из Чатзона":"адрес по номеру из ссылки"];
      const name=savedInputs.mapping[k];
      const parameter=options.parameters.find(x=>x.name===name);
      return [k,parameter?(savedInputs.json_inputs?.includes(k)?"JSON из поля «":"поле «")+parameter.label+"»":name?"из правила · "+name:"постоянное значение"];
    })):undefined;
  useEffect(()=>{
    if(!skill || data.state==="offline")return;
    let live=true;
    loomApi<Options>("/binding-options/"+encodeURIComponent(skill)).then(o=>{if(live)configure(o);})
      .catch(e=>{if(live)fail(message(e));});
    return ()=>{live=false;};
  },[skill,selected?.rev,data.state]);
  useEffect(()=>{
    if(!source || offline)return;
    let live=true;
    Promise.all([loomApi<Connector[]>("/blocks?include_archived=true"),loomApi<Catalog>("/catalog")]).then(([items,c])=>{
      if(!live)return;
      const row=items.find(x=>x.name===source.name && String(x.version)===source.version);
      if(!row){failSource("Версия коннектора не найдена. Выберите её в разделе «Коннекторы».");return;}
      failSource("");setBlock(row);inventory(c);setLibrary(items);
    }).catch(e=>{if(live)failSource(message(e));});
    return ()=>{live=false;};
  },[source,offline]);
  useEffect(()=>{
    if(!needsLibrary)return;
    let live=true;
    loomApi<Connector[]>("/blocks?include_archived=true").then(items=>{if(live)setLibrary(Array.isArray(items)?items:[]);})
      .catch(()=>{if(live)setLibrary([]);});
    return ()=>{live=false;};
  },[needsLibrary]);
  useEffect(()=>{
    if(!link)return;
    let live=true;
    // A shared link may only read a version of this skill's own formula.
    // Never prepare, test, publish or switch a version on navigation.
    async function open(){
      if(!link?.name || link.name!==linkedName || !Number.isSafeInteger(link.num) || link.num<1)
        throw new Error("link");
      const d=await loomApi<Definition>("/definitions/"+encodeURIComponent(link.name));
      const item=d.versions[link.num-1];
      if(d.id!==link.name || item?.version!==link.num || item.document.name!==d.id || !item.plan.hash ||
        (link.step!==undefined && !item.document.steps.some(s=>s.id===link.step)))
        throw new Error("link");
      if(live){
        select(d);setVersion(link.num);changeInput(item.sample);
        if(link.edit)begin(item,item.purpose,link.step,false,d.rev);
      }
    }
    open().catch(()=>{if(live)fail("Не удалось открыть версию по ссылке. Проверьте подключённую формулу и список версий.");});
    return ()=>{live=false;};
  },[link,linkedName]);
  useLayoutEffect(()=>{
    const parent=root.current?.closest(".skill-content,dialog");
    if(parent)parent.scrollTop=0;
  },[page,error]);
  async function perform(fn:()=>Promise<void>){
    work(true);fail("");notify("");
    try{await fn();}
    catch(e){
      fail(e instanceof SyntaxError?e.message:message(e));
      if(String(e).includes("stale")){
        changed();
        if(current)try{select(await fetchOne(current.id));}catch{setPage(start);}
      }
    }finally{work(false);}
  }
  function action(label:string,fn:()=>Promise<void>,main=false,disabled=false){
    return <button className={main?primary:btn} disabled={busy||offline||disabled} onClick={()=>void perform(fn)}>{label}</button>;
  }
  function go(next:Page){
    askDetach(undefined);
    setValidationCache(undefined);
    fail("");notify("");replace(undefined);setSim(undefined);preview(undefined);setRun("");setPage(next);
  }
  function persist(value?:TabDraft){
    // A delayed response must not clear a draft opened in another instance.
    if(!root.current)return;
    last.current=value;setLocal(value);
    try{
      writeDraft(skill,value);warnStorage("");
    }catch{warnStorage("Браузер не сохранил изменения. Скопируйте исходный код перед выходом.");}
  }
  function standalone(ex:Draft,removed:ConnectorSource[]){
    if(!removed.length)return ex;
    setDetached(removed.map(x=>"«"+(x.block?.title??x.ref.name)+"» v"+x.ref.version).join(", "));
    return detachConnectors(ex,removed);
  }
  function storeDraft(value:string,description=purpose){
    const old=last.current;
    const parsed=parseDraft(value);
    // Do not reformat an active textarea or move its cursor mid-edit.
    if(parsed?.connectors?.length && !old?.raw){
      const independent=standalone(parsed,connectorOrigins(parsed,library).filter(row=>row.changed));
      if(independent!==parsed)value=pretty(independent);
    }
    const name=parsed?.document.name;
    const base=name && !old?.base?{name,rev:rev(name)}:old?.base;
    persist({text:value,purpose:description,raw:old?.raw??false,base});
    preview(undefined);setSim(undefined);setValidationCache(undefined);fail("");compare(undefined);
  }
  function switchMode(raw:boolean){
    if(!raw && draft && origins.some(o=>o.changed))
      storeDraft(pretty(standalone(draft,origins.filter(o=>o.changed))));
    if(last.current)persist({...last.current,raw});
  }
  function changeConnection(row:ConnectorSource,id:string){
    if(!draft?.connectors || row.block?.connection_kind!=="smtp")return;
    const connectors=draft.connectors.map(ref=>{
      if(ref!==row.ref)return ref;
      const next={...ref};
      if(id)next.connection=id;
      else delete next.connection;
      return next;
    });
    storeDraft(pretty({...draft,connectors}));
  }
  async function loadCatalog(){
    report("");
    const request=pendingCatalog.current??=loomApi<Catalog>("/catalog");
    try{const c=await request;inventory(c);return c;}
    catch(e){report(message(e));}
    finally{if(pendingCatalog.current===request)pendingCatalog.current=undefined;}
  }
  function reveal(id:string){
    requestAnimationFrame(()=>{
      const item=Array.from(root.current?.querySelectorAll<HTMLDetailsElement>(".flow-step")??[]).find(row=>row.id==="loom-step-"+id);
      if(!item)return;
      const group=item.closest<HTMLDetailsElement>("details.loom-stage");
      if(group)group.open=true;
      item.open=true;
      item.querySelector("summary")?.focus({preventScroll:true});
      item.scrollIntoView?.({block:"start"});
    });
  }
  async function openHTTP(source:string,base?:{name:string;rev:number;purpose:string},focus?:string){
    const profiles=await loomApi<HTTPProfiles>("/http-profiles");
    const formula=openHTTPDocument(source,profiles);
    if(!catalog && !offline)await loadCatalog();
    setPortable({formula,draft:portableDraft(formula),base,dirty:false});
    go("http");
    if(focus)reveal(focus);
  }
  function openBrowser(initial?:Example,base?:FormulaBase,focus?:string){
    if(!catalog && !offline)void loadCatalog();
    setBrowser({initial,base,focus,dirty:false});
    go("browser");
  }
  function begin(ex:Example,desc="",focus?:string,confirmed=false,revision?:number){
    if(ex.browser){
      const name=ex.document.name;
      openBrowser(ex,{name,rev:revision??(current?.id===name?current.rev:rev(name)),purpose:desc},focus);
      return;
    }
    if(ex.http){
      const source=pretty({document:ex.document,sample:ex.sample,expected:ex.expected,presentation:ex.presentation,...ex.http});
      void perform(()=>openHTTP(source,{name:ex.document.name,rev:revision??current?.rev??rev(ex.document.name),purpose:desc},focus));
      return;
    }
    const copy={document:ex.document,sample:ex.sample,expected:ex.expected,
      ...(ex.presentation?{presentation:ex.presentation}:{}),...(ex.connectors?.length?{connectors:ex.connectors}:{})};
    if(local && !confirmed && (local.saving || local.compositionText!==undefined || local.purpose!==desc || !sameResult(parseDraft(local.text),copy))){
      replace({ex,purpose:desc,focus});return;
    }
    go("edit");
    const name=ex.document.name;
    compare(undefined);setDetached("");
    focusOn(!!focus);
    persist({text:pretty(copy),
      purpose:desc,raw:false,base:{name,rev:current?.id===name?current.rev:rev(name)}});
    resetEditor(i=>i+1);
    if(!catalog && !offline)void loadCatalog();
    if(focus)reveal(focus);
  }
  function resume(){go("edit");if(!catalog && !offline)void loadCatalog();}
  async function importConnector(){
    if(!block || !options || managed || !catalog)return;
    try{checkConnector(block,catalog,operations);}
    catch(e){throw new SyntaxError((e as Error).message,{cause:e});}
    begin(connectorDraft(block,"formula-"+crypto.randomUUID()),block.title);
  }
  const fetchOne=(name:string)=>loomApi<Definition>("/definitions/"+encodeURIComponent(name));
  async function pinned(){
    const d=await fetchOne(selected!.name);
    const version=d.versions[selected!.version-1];
    if(!version || version.plan.hash!==selected!.hash)throw Error('{"detail":"stale"}');
    return {d,version};
  }
  async function editStep(id?:string){
    const {d,version}=await pinned();
    begin(version,version.purpose,id,false,d.rev);
  }
  function addStep(){
    switchMode(false);
    requestAnimationFrame(()=>{
      const menu=root.current?.querySelector<HTMLDetailsElement>(".loom-catalog");
      if(menu){
        menu.open=true;
        menu.scrollIntoView?.({block:"nearest"});
        menu.querySelector<HTMLInputElement>("input")?.focus({preventScroll:true});
      }
    });
  }
  function view(d:Definition,num=d.active??d.versions.length,next:Page="version"){
    go(next);select(d);setVersion(num);changeInput(d.versions[num-1].sample);
  }
  async function linked(next:Page){
    const {d,version}=await pinned();view(d,version.version,next);
  }
  async function prepareManaged(){
    if(!selected || !connected || !template)return;
    const response=await loomApi<{name:string;version:number}>("/managed-template",{
      action:"prepare",skill,template:template.editor_template??template.template,rev:connected.rev});
    if(response.name!==selected.name)throw Error('{"detail":"stale"}');
    const d=await fetchOne(response.name);
    if(!d.versions[response.version-1])throw Error('{"detail":"stale"}');
    view(d,response.version);changed();
  }
  async function selectManaged(){
    if(!current || !selected || !template)return;
    const result=await loomApi<{name:string;version:number}>("/managed-template",{
      action:"select",skill,template:template.editor_template??template.template,rev:current.rev,binding_rev:selected.rev,version});
    if(result.name!==selected.name || result.version!==version)throw Error('{"detail":"stale"}');
    changed();go("home");notify("Подключена версия v"+version+". Для запуска подтвердите правило во «Входящих».");
  }
  async function detach(){
    if(!skill || !selected || detaching!==selected.rev || managed)return;
    const response=await loomApi<{skill:string;detached:boolean;rev:number}>("/detach",{skill,rev:selected.rev});
    if(!response.detached || response.skill!==skill || response.rev!==selected.rev+1)
      throw Error('{"detail":"stale"}');
    go("home");changed();notify("Формула отключена. Версии и результаты прошлых запусков сохранены.");
  }
  function checkFields(){
    if(root.current?.querySelector('[aria-invalid="true"]'))throw new SyntaxError("Исправьте отмеченные поля.");
  }
  function read(){
    if(local?.compositionText!==undefined)throw new SyntaxError("Примените или отмените правки кода коннекторов перед проверкой.");
    if(!draft)throw new SyntaxError(draftError(text));
    checkFields();
    if(!draft.document.steps.length)throw new SyntaxError("Добавьте хотя бы один шаг.");
    if(!Object.keys(draft.document.outputs).length)throw new SyntaxError("Укажите, что должна вернуть формула.");
    return draft;
  }
  async function check(){
    const current=read();
    if(origins.some(o=>!o.block))throw new SyntaxError(needsLibrary?"Дождитесь сверки версий коннекторов.":
      "Обновите коннекторы или оставьте атомы без связи с отсутствующей версией.");
    const ex=standalone(current,origins.filter(o=>o.changed));
    if(ex!==current)storeDraft(pretty(ex));
    const validated=await loomApi<{plan:Plan;connector_cache?:ConnectorCache}>("/validate",{document:ex.document,sample:ex.sample,expected:ex.expected,
      ...(ex.connectors?.length?{connectors:ex.connectors}:{})});
    go("check");preview(validated.plan);setValidationCache(validated.connector_cache);
  }
  async function revise(d:Definition,num:number,op:string){
    const result=verifiedRevision(d,await loomApi<Definition>("/version",{name:d.id,version:num,rev:d.rev,action:op}),num,op);
    select(result);changed();return result;
  }
  async function save(){
    const ex=read();
    if(!sim || previewOnly || mismatch || !local || offline)return;
    if(ex.presentation && !data.editor_schema)throw new SyntaxError("Обновите сервер ассистента для сохранения подписей. Черновик остался в этой вкладке.");
    const name=ex.document.name;
    const base=local.base?.name===name?local.base:{name,rev:0};
    const accepted={document:ex.document,sample:ex.sample,presentation:ex.presentation,expected:hasExpected && !newOutputs.length?ex.expected:sim,
      ...(ex.connectors?.length?{connectors:ex.connectors}:{})};
    const saving=local.saving??{id:data.draft_receipts?crypto.randomUUID():undefined};
    const attempt={...local,base,text:hasExpected && !newOutputs.length?local.text:pretty(accepted),saving};
    persist(attempt);
    let d:Definition;
    try{
      d=await loomApi<Definition>("/draft",{...accepted,rev:base.rev,purpose,save_id:saving.id});
    }catch(e){
      if(String(e).includes("stale")){
        compare(await fetchOne(name));
        throw new SyntaxError("На сервере формула изменилась. Ваши правки сохранены в этой вкладке.",{cause:e});
      }
      throw e;
    }
    const receipt=saving.id?attempt:{...attempt,saving:{version:d.versions.length}};
    const saved=savedVersion(d.versions,receipt,accepted);
    if(!saved || d.id!==name)throw new SyntaxError("Не удалось подтвердить сохранённую версию. Сверьте её с сервером.");
    persist({...attempt,saving:{...saving,version:saved.version}});
    const checked=saved.status==="draft"?await revise(d,saved.version,"test"):d;
    view(checked,saved.version);persist();changed();
    if(protectedDraft)notify("Сохранена и проверена версия v"+saved.version+". Подключение скила не изменилось.");
  }
  async function reconcile(){
    if(!draft || !local?.saving)return;
    const d=await fetchOne(draft.document.name);
    const saved=savedVersion(d.versions,local,draft);
    if(!saved || d.id!==draft.document.name){
      if(d.rev!==local.base?.rev)compare(d);
      throw new SyntaxError("Сервер не подтвердил эту версию. Черновик остался в редакторе.");
    }
    view(d,saved.version);persist();changed();
    notify(saved.status==="draft"?"Версия сохранена. Осталось сверить её с эталоном.":"Найдена сохранённая версия v"+saved.version+".");
  }
  async function launch(command:PendingRun){
    setPending(command);
    try{writeRun(skill,command);}catch{warnStorage("Браузер не сохранил номер запуска. Если связь прервётся, проверьте историю задач.");}
    const result=await loomApi<Run>("/run",command);
    if(result.name!==command.name || result.version!==command.version || !result.id)
      throw new SyntaxError("Сервис не подтвердил запрошенную версию.");
    const outstanding=readRun(skill);
    if(!root.current || outstanding && outstanding.command!==command.command){changed();return;}
    setPending(undefined);try{writeRun(skill);}catch{ /* A replay still uses this command ID. */ }
    setRun(result.id);changed();
  }
  async function publish(){
    if(!v||!current||protectedVersion)return;
    const d=v.status==="tested"?await revise(current,version,"approve"):current;
    const live=await revise(d,version,"publish");
    view(live,version,skill&&!live.paused?"bind":"version");
  }
  async function example(){
    const c=catalog??await loadCatalog();
    const ex=c && countLetters(c);
    if(!ex)throw new SyntaxError("В сервисе не найдены оба действия для примера. Обновите каталог.");
    begin(ex,"Посчитать символы без пробелов по краям");
  }
  const drafts=local && <button className={btn+" text-accent-2"} onClick={resume}>Продолжить черновик{draft?" · "+draft.document.name:""}</button>;
  const connectedReady=connected?.active===selected?.version && !connected?.paused;
  const checked=currentExecutor(data,skill);
  const executor=checked && selected && (!options || (options.binding?.rev===selected.rev &&
    options.binding.name===selected.name && options.binding.version===selected.version)) ? checked : undefined;
  const matches=data.definitions.filter(d=>[d.id,...d.versions.map(x=>x.purpose)].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
  const runs=data.runs.filter(r=>!skill||r.name===selected?.name);
  const sourcesList=origins.length>0 && <FormulaSources rows={origins} offline={offline} loading={needsLibrary}
    retry={()=>{fail("");setLibrary(undefined);}}
    change={page==="edit"?changeConnection:undefined}
    detach={page==="edit" && draft?row=>storeDraft(pretty(standalone(draft,[row]))):undefined}/>;
  const pendingCode=page==="edit" && local?.compositionText!==undefined;
  // Keep the panel compact while retrieving the source versions. Expanding
  // all rows temporarily pushes the target of a deep link out of view.
  const sourcesPanel=pendingCode?null:origins.length>1 && (needsLibrary || origins.every(row=>row.block && !row.changed))?
    <details className="loom-fold"><summary>Версии и настройки коннекторов · {origins.length}</summary>{sourcesList}</details>:sourcesList;
  return <div className="formula-workspace space-y-3 text-sm" ref={root} aria-label="Управление формулой">
    {data.demo && <div className="formula-sandbox"><b>Пробный профиль</b> · Внешние действия отключены. Все изменения останутся здесь до закрытия стенда.</div>}
    {page!==start && <div className="flex flex-wrap gap-2 items-center">
      <button className="text-xs text-accent-2" disabled={busy} onClick={()=>{
        if(page==="browser" && browser?.dirty && !window.confirm("Закрыть редактор и потерять несохранённые изменения формулы браузера?"))return;
        if(page==="http" && portable?.dirty && !window.confirm("Закрыть редактор и потерять несохранённые изменения HTTP-формулы?"))return;
        go(start);
      }}>← {skill?"К формуле скила":"В библиотеку"}</button>
      {page==="check" && <button className={btn+" ml-auto"} disabled={busy} onClick={resume}>Изменить шаги</button>}
      {(page==="bind"||page==="trial") && <button className={btn+" ml-auto"} disabled={busy} onClick={()=>go("version")}>К версии</button>}
    </div>}
    {data.state!=="ready" && <p className="text-warn">{hostStatus(data.state)} <button onClick={changed}>Проверить связь</button></p>}
    {error && <p className="text-warn" role="alert">{error}</p>}
    {storageError && <p className="text-warn" role="alert">{storageError}</p>}
    {!busy && pending && <div className="flow-trial">
      <strong>Нет ответа о запуске {pending.name} v{pending.version}</strong>
      <p>Повторите тот же запрос. Если задача уже создана, откроется её результат.</p>
      <details><summary>Переданные данные</summary><pre className="overflow-auto">{pretty(pending.inputs)}</pre></details>
      <div className="flow-tools">{action("Повторить тот же запрос",()=>launch(pending),true)}
        <button className={btn} onClick={()=>{try{writeRun(skill);}catch{return;}setPending(undefined);}}>Я проверил историю, убрать напоминание</button></div>
    </div>}
    {!busy && local?.saving && draft && !conflict && <div className="flow-trial">
      <strong>Проверьте сохранение · {draft.document.name}{local.saving.version?" v"+local.saving.version:""}</strong>
      <p>Сверка найдёт вашу версию без создания копии и запуска задачи.</p>
      <div>{action("Сверить с сервером",reconcile,true)}</div>
    </div>}
    {conflict && local && <div className="flow-trial">
      <strong>На сервере уже есть {conflict.id} v{conflict.versions.length}</strong>
      <p>Посмотрите изменения. Можно сохранить свои правки следующей версией или сменить имя формулы.</p>
      <div className="flow-tools"><button className={btn} onClick={()=>view(conflict,conflict.versions.length)}>Посмотреть версию сервера</button>
        <button className={btn} onClick={()=>{
          persist({...local,base:{name:conflict.id,rev:conflict.rev},saving:undefined});compare(undefined);resume();
        }}>Подготовить новую версию</button></div>
    </div>}
    {notice && <p className="text-ok" role="status">{notice}</p>}
    {busy && <div role="status">Жду ответ AtomLoom…</div>}
    {intent && <div className="flow-trial" role="alert">
      <p>У вас есть несохранённые изменения. Заменить черновик?</p>
      <div className="flex gap-2"><button className={btn} onClick={()=>{replace(undefined);resume();}}>Оставить и открыть</button>
        <button className={btn} onClick={()=>begin(intent.ex,intent.purpose,intent.focus,true)}>Заменить черновик</button></div>
    </div>}
    <fieldset className="min-w-0 space-y-3" disabled={busy||!!intent}>
    {data.state==="offline" && (page==="home"||page==="library")?<div className="space-y-2">
      <p>Доступны правки в этой вкладке. Для проверки и публикации восстановите связь с сервером.</p>
      {drafts}
    </div>:page==="home" && <>
      {source && <div className="flow-trial">
        {sourceError?<p role="alert">{sourceError}</p>:block?<>
          <strong>{block.connector} · {block.title} · v{block.version}</strong>
          {managed?<p>У этого скила закреплена версия с разрешениями. Откройте её в редакторе и вставьте нужные шаги через «Коннекторы».</p>:<>
            <p>Копия откроется в редакторе. Проверка, публикация и подключение к скилу выполняются отдельно.</p>
            <div>{action("Открыть копию из коннектора",importConnector,true,!options)}</div>
          </>}
        </>:<p role="status">Загружаю формулу коннектора…</p>}
        <a className="text-accent-2" href="?page=connectors">К коннекторам →</a>
      </div>}
      {selected?<>
        <div className="flow-tools">
          {action("Редактировать формулу",()=>editStep(),true)}
          {action("Проверить на примере",()=>linked("trial"))}
          {options && !managed && action("Настроить входы",()=>linked("bind"),false,!connectedReady)}
          {options && !managed && <button className={btn} onClick={()=>go("library")}>Заменить формулу</button>}
          {action("Версии",()=>linked("version"))}
          {!!data.can_detach && options && !options.event_only && !managed &&
            <button className={btn} disabled={offline} onClick={()=>askDetach(selected.rev)}>Отключить формулу</button>}
          {drafts}
          {selected.inbox_link?<a className={btn} href={"?page=inbox&settings=rules&skill="+encodeURIComponent(selected.skill)}>Настроить правило Чатзона →</a>:
            eventOnly?<button className={btn} onClick={()=>navigate?.("обзор")}>Условия запуска →</button>:
            <button className={btn} onClick={()=>navigate?.("запуски")}>К запуску скила →</button>}
        </div>
        {detaching===selected.rev && <div className="flow-trial">
          <strong>Отключить {selected.name} v{selected.version} от скила «{skill}»?</strong>
          <p>{data.demo?"Для нового запуска в демо понадобится снова подключить формулу.":"Следующий ручной запуск пойдёт в обычную очередь. Текущие задачи сохранят свои версии."} Формула останется в библиотеке.</p>
          <div className="flow-tools">{action("Подтвердить отключение",detach)}
            <button className={btn} onClick={()=>askDetach(undefined)}>Отмена</button></div>
        </div>}
        {!connectedReady && <p className="text-warn">{connected?.paused?"Формула на паузе.":"Подключённая версия неактивна. Выберите действующую версию."}</p>}
        {template && managed && !template.read_only && !offline && <div className="flow-tools text-xs">
          {fullVersion && fullVersion!==selected.version ?
            action(template.connector_version?"Посмотреть обновление с коннекторами":"Посмотреть обновление формулы",async()=>{
              const {d}=await pinned();
              if(d.versions[fullVersion-1]?.version!==fullVersion)throw Error('{"detail":"stale"}');
              view(d,fullVersion);
            }):!template.connector_version && (template.connector_version===null || !fullVersion) ?
              action("Подготовить обновление формулы",prepareManaged):null}
        </div>}
        <FormulaView catalog={catalog} key={[selected.rev,connected?.rev].join("-")} skill={skill} required={eventOnly} offline={offline}
          comparison={comparison} executor={executor}
          options={data.binding_preview && connectedReady?options:undefined} operations={operations}
          pin={{formula:selected.name,version:selected.version,hash:selected.hash}} sources={sources} example={sim}
          onEdit={id=>void perform(()=>editStep(id))}/>
        {managed && !data.demo && <p className="text-xs text-muted">Скил использует закреплённую версию с разрешениями. Проверить входящее можно в правиле. {skill && <a className="text-accent-2" href={"?page=inbox&settings=rules&skill="+encodeURIComponent(skill)}>Открыть правила ↗</a>}</p>}
      </>:managed?<p>Нет разрешённой версии. Проверьте настройки скила.</p>:<>
        <h3 className="text-base font-semibold">Что должен сделать скил?</h3>
        <p className="text-muted">Подключите формулу один раз. При запуске скил передаст ей данные и запишет результат в задачу.</p>
        {drafts}
        <div className="flow-choices">
          <button onClick={()=>go("library")}><b>Выбрать готовую →</b><span>Найти формулу в библиотеке или взять шаблон.</span></button>
          <button onClick={()=>begin(blank())}><b>Создать формулу →</b><span>Собрать шаги на схеме или вставить исходный код.</span></button>
          {!eventOnly && !data.demo && <button disabled={offline||busy} onClick={()=>openBrowser()}><b>Формула браузера →</b>
            <span>Открыть страницу, найти кнопку и проверить результат на примере.</span></button>}
        </div>
        <div className="flow-trial"><b>Попробуйте на простом примере</b>
          <ol className="formula-chain"><li>« Привет, мир! »</li><li>Убрать пробелы по краям</li><li>Посчитать символы</li><li>12</li></ol>
          <div>{action("Открыть пример",example,true)}</div></div>
      </>}
    </>}
    {page==="browser" && browser && <BrowserWorkspace catalog={catalog} load={()=>void loadCatalog()} catalogError={catalogError}
      busy={busy} work={work} initial={browser.initial} base={browser.base} focus={browser.focus} dirty={browser.dirty}
      edit={dirty=>setBrowser(prev=>prev && {...prev,dirty})}
      saved={(definition,num)=>{setBrowser(undefined);view(definition,num);}}/>}
    {page==="http" && portable && <fieldset disabled={busy} className="min-w-0">
      <PortableEditor formula={portable.formula} value={portable.draft} catalog={catalog}
        load={()=>void loadCatalog()} catalogError={catalogError} busy={busy} work={work} base={portable.base}
        change={patch=>setPortable(prev=>prev && {...prev,dirty:prev.dirty || !("raw" in patch),draft:{...prev.draft,...patch}})}
        saved={(definition,num)=>{setPortable(undefined);view(definition,num);}}/>
    </fieldset>}
    {page==="library" && data.state!=="offline" && <>
      <div className="flow-tools"><h3 className="font-semibold mr-auto">{skill?"Выберите формулу":"Библиотека формул"}</h3>
        {drafts}<button className={btn} onClick={()=>begin(blank())}>Создать формулу</button>
        {!managed && !eventOnly && !data.demo && <>
          <button className={btn} disabled={offline||busy} onClick={()=>openBrowser()}>Формула браузера</button>
          <button className={btn} disabled={offline||busy} onClick={()=>httpFile.current?.click()}>Открыть HTTP-формулу из файла</button>
          <input ref={httpFile} type="file" hidden accept=".json,application/json" aria-label="Файл HTTP-формулы"
            onChange={e=>{
              const file=e.target.files?.[0];e.target.value="";
              if(file)void perform(async()=>{
                if(file.size>4*1024*1024)throw new SyntaxError("Файл больше 4 МБ.");
                await openHTTP(await file.text());
              });
            }}/>
        </>}
        {!skill && <button className={btn} onClick={()=>go("history")}>История запусков</button>}
      </div>
      {!!data.definitions.length && <input aria-label="Поиск формул" className={field} value={query} onChange={e=>search(e.target.value)} placeholder="Поиск по имени или назначению"/>}
      {skill && !data.definitions.some(d=>d.active && !d.paused && !d.versions[d.active-1].managed) && <p>Готовых формул для этого скила пока нет. Начните с примера или шаблона.</p>}
      {!!data.definitions.length && !matches.length && <p>Совпадений нет. Проверьте название или выберите шаблон.</p>}
      <div className="flow-choices">{matches.map(d=>{
        const last=data.runs.find(r=>r.name===d.id);
        const x=d.versions[(d.active??d.versions.length)-1];
        const schedule=d.schedules.map(s=>s.next).filter(Boolean).join(", ");
        return <button key={d.id} onClick={()=>void perform(async()=>view(await fetchOne(d.id),x.version))}>
          <b>{x.purpose||d.id}</b>
          <span>{d.id} v{x.version} · {d.paused?"На паузе":labels[x.status]}</span>
          <span>{restricted(d.id)?"Закреплена за скилом":"На входе · "+(Object.keys(x.inputs).join(", ")||"нет полей")}</span>
          <span>{last?runLabel(last,labels[last.status]):"Ещё не запускалась"} · {schedule|| (d.schedules.length?"Из скила":"Вручную")}</span>
        </button>;
      })}</div>
      <h4 className="font-semibold">Начать с шаблона</h4>
      <div className="flow-choices">
        <button onClick={()=>void perform(example)}><b>Посчитать символы</b><span>Убрать пробелы по краям и узнать длину текста.</span></button>
        {templates.filter(([name])=>!data.demo || name==="new-open-items").map(([name,label,desc])=>
          <button key={name} onClick={()=>void perform(async()=>begin(await loomApi<Example>("/templates/"+name),label))}><b>{label}</b><span>{desc}</span></button>)}
      </div>
      {!data.demo && <details className="loom-fold"><summary>Создать из описания или истории задач</summary>
        {data.model?<><label>Описание без приватных данных<textarea className={field} value={request} onChange={e=>setRequest(e.target.value)}/></label>
          {action("Запросить черновик у модели",async()=>begin(await loomApi<Example>("/propose",{description:request})),false,!request.trim())}</>:
          <p>Модель отключена. Доступны шаблоны и ручное редактирование.</p>}
        <p>Выберите от 2 до 10 завершённых задач new-open-items для сравнения.</p>
        <form onSubmit={e=>{e.preventDefault();const ids=new FormData(e.currentTarget).getAll("task");
          void perform(async()=>{const d=await loomApi<Definition>("/shadow",{tasks:ids,rev:rev("suggested-open-items")});view(d,d.versions.length);changed();});}}>
          {tasks.filter(t=>t.skill==="new-open-items"&&t.status==="done"&&!t.loom_run).map(t=><label key={t.id}><input type="checkbox" name="task" value={t.id}/>{t.id}</label>)}
          <button className={btn}>Сравнить с прошлым результатом</button>
        </form>
      </details>}
    </>}
    {canEdit && <>
      {legacyDraft && <div className="flow-trial"><b>{template?.connector_version?"В этом черновике нет связей с коннекторами.":"Этот черновик использует прежние операции ассистента."}</b>
        {action("Открыть полную формулу v"+fullVersion,async()=>{
          const {d}=await pinned();
          view(d,fullVersion!);
        })}
        <p>Черновик останется в этой вкладке.</p></div>}
      <div className="flow-tools"><strong>{page==="edit"?"Редактор формулы":"Проверьте на примере"}{draft && " · шагов "+draft.document.steps.length}</strong>
        {page==="edit" && draft && <>
          <button className={primary} onClick={addStep} disabled={offline||pendingCode}>Добавить шаг</button>
          {action("Проверить изменения",check,false,pendingCode)}
        </>}
        <span className="ml-auto text-xs text-muted">Черновик в этой вкладке</span></div>
      {previewOnly?<p className="text-warn">В этом профиле доступна только пробная проверка изменений.</p>:
        protectedDraft && <p className="text-muted">После проверки сохраните новую версию. Для подключения сохраните обязательные проверки и действия. Можно добавить вычисления и условия без внешних действий. Рабочее правило не изменится.</p>}
      {detached && <p role="status" className="text-warn text-xs">Теперь это самостоятельные атомы · {detached}.
        Связь с исходной версией и её подключением снята.{" "}
        <button type="button" className="text-accent-2" onClick={()=>setDetached("")}>Скрыть</button></p>}
      {sourcesPanel}
      {page==="edit"?<>
        <label className="block text-xs">Что делает формула<input className={field} disabled={pendingCode} placeholder="Например, посчитать символы" value={purpose} maxLength={300} onChange={e=>storeDraft(text,e.target.value)}/></label>
        {!data.editor_schema && draft?.presentation && <p className="text-warn text-xs">Чтобы сохранить подписи на сервере, обновите ассистента. Здесь их уже можно редактировать и проверять.</p>}
        <StepEditor operations={operations} key={revision} text={text} update={storeDraft} catalog={catalog} loadCatalog={offline?undefined:loadCatalog} raw={raw} setRaw={switchMode} onInsert={items=>setLibrary(previous=>{
          const available=new Map([...(previous??[]),...items].map(item=>[item.name+"@"+item.version,item]));
          return [...available.values()];
        })}
          library={library} focusAtom={focusAtom} compositionText={local?.compositionText}
          editCode={value=>{if(last.current)persist({...last.current,raw:true,compositionText:value});}}>
          {offline?<p>Каталог недоступен без связи с сервисом.</p>:
            <LoomCatalog operations={operations} draft={text} update={storeDraft} catalog={catalog} load={loadCatalog} error={catalogError} expanded={!draft?.document.steps.length}/>}
        </StepEditor>
        <div className="flow-tools">{action("Перейти к проверке",check,true,!draft||pendingCode)}
          <button className={btn} onClick={()=>go(start)}>Вернуться без публикации</button></div>
      </>:draft && <>
        <p className="text-muted">Меняйте данные и смотрите, что вернёт сервис. Рабочие задачи и внешние системы останутся без изменений.</p>
        <TrialInputs example={draft} change={sample=>{storeDraft(pretty({...draft,sample}));preview(plan);}}/>
        {action("Пробный запуск",async()=>{setSim(undefined);setSim(await simulate(read(),plan));},true)}
        <ConnectorCacheStatus cache={trial?trial.connector_cache:validationCache}/>
        {sim && <>{trial?.total!==undefined && <p role="status">Выполнено шагов · {trial.completed} из {trial.total}. Внешние действия смоделированы.</p>}
          {trial?.replay && <TrialReplay replay={trial.replay} presentation={draft.presentation}/>}
          <TrialOutput output={sim} presentation={draft.presentation}/>
          {mismatch && <div className="flow-trial">
            <p role="alert" className="text-warn">Ответ отличается от эталона. Проверьте шаги или измените ожидаемый результат в редакторе.</p>
            <strong>Ожидаемый результат</strong><pre className="max-h-56 overflow-auto">{pretty(draft.expected)}</pre>
            <button className={btn} onClick={resume}>Вернуться к шагам</button>
          </div>}
          {!previewOnly && !mismatch && <div className="flow-trial">
            <p>{newOutputs.length?"Прежние поля совпали с эталоном. Проверьте новые поля перед сохранением · "+newOutputs.join(", "):hasExpected?"Ответ совпал с эталоном. Сервис повторит проверку при сохранении.":
              "Эталон пока не задан. Если ответ верный, примите его для повторной проверки."}</p>
            <div>{action(newOutputs.length?"Добавить новые поля в эталон и сохранить":hasExpected?(protectedDraft?"Сохранить новую версию":"Сохранить и сверить с эталоном"):"Принять ответ как эталон и сохранить",save,true)}</div>
          </div>}</>}
        {plan && <FormulaMap catalog={catalog} doc={draft.document} presentation={draft.presentation} plan={plan} trial={trial} operations={operations} onEdit={id=>{focusOn(true);resume();switchMode(false);reveal(id);}}/>}
      </>}
    </>}
    {visibleVersion && current && v && <>
      <div className="flow-tools">
        <h3 className="font-semibold">{v.purpose||current.id}</h3>
        <span className="text-muted">{current.id} v{version} · {current.paused?"На паузе":labels[v.status]}</span>
      </div>
      {sourcesPanel}
      {page==="version" && <>
        {current.versions.length>1 && <label>Версия
          <select className={field} aria-label="Версия" value={version} onChange={e=>view(current,Number(e.target.value))}>
            {current.versions.map(x=><option key={x.version} value={x.version}>v{x.version} · {labels[x.status]} {current.active===x.version?"· Активна":""}</option>)}
          </select></label>}
        {protectedVersion?<div className="space-y-2 text-xs">
          <p>Изменения сохраняются отдельной версией. Проверка не меняет подключение скила.</p>
          {fullVersion && fullVersion!==version && selected?.name===current.id &&
            <button className={btn} onClick={()=>view(current,fullVersion)}>Показать полную формулу v{fullVersion}</button>}
          {managed && template && !template.read_only && current.id===selected?.name && <>
            {v.status==="draft" && action("Проверить по эталону",async()=>{await revise(current,version,"test");},true)}
            {connectionIssue && <p className="text-warn">Только для проверки. {connectionIssue}</p>}
            {!connectionIssue && version!==selected.version && ["tested","approved","published"].includes(v.status) && <>
              <p>Проверка пройдена. Для замены версии приостановите правила скила во «Входящих». Затем подключите версию и заново подтвердите правила.</p>
              <div className="flow-tools">{action("Подключить версию v"+version,selectManaged,true)}
                <a className="text-accent-2" href={"?page=inbox&settings=rules&skill="+encodeURIComponent(template.skill)}>Открыть правила ↗</a></div>
            </>}
          </>}
        </div>:<>
          {v.status==="draft" && action("Проверить по эталону",async()=>{await revise(current,version,"test");},true)}
          {(v.status==="tested"||v.status==="approved") && <div className="flow-trial">
            <strong>{v.browser?"Проверка без сети пройдена. Ответ примера совпадает с эталоном.":"Проверка пройдена. Результат совпадает с эталоном."}</strong>
            <TrialOutput output={v.expected}/>
            <p>Публикация сделает версию активной. Для подключения к скилу останется выбрать источники данных.</p>
            {current.active && <p className="text-warn">Версия v{current.active} перестанет быть активной. Скилам, которые её используют, потребуется новое подключение.</p>}
            <div>{action(v.status==="tested"?"Одобрить и опубликовать":"Опубликовать",publish,true)}</div>
          </div>}
          {active && <div className="flow-tools">
            {!skill && <select className={field+" flex-1 basis-48"} value={dest} aria-label="Подключить к скилу" onChange={e=>destination(e.target.value)}>
              <option value="">Выберите скил</option>
              {skills.map(s=><option key={s.name} value={s.name}>{s.title||s.name}</option>)}
            </select>}
            <button className={primary} disabled={!dest} onClick={()=>go("bind")}>Настроить подключение</button>
          </div>}
        </>}
        <div className="flow-tools">
          <button className={btn} onClick={()=>go("trial")}>Изменить данные для проверки</button>
          <button className={primary} onClick={()=>begin(v,v.purpose)}>Редактировать формулу</button>
          {skill && selected?.name===current.id && <>
            <span>{selected.version===version?"Подключена к скилу":"Для просмотра · скил использует v"+selected.version}</span>
            <a className="text-accent-2" href={"?"+new URLSearchParams({page:"skills",skill,tab:"formula",formula:current.id,version:String(version)})}>
              Ссылка на версию</a>
          </>}
        </div>
        <FormulaDetails catalog={catalog} key={current.id+":"+version} value={{...v,formula:current.id,hash:v.plan.hash,paused:current.paused}}
          library={library??[]} libraryLoading={needsLibrary}
          comparison={comparison} executor={active?executor:undefined}
          initialStep={link?.name===current.id && link.num===version && !link.edit?link.step:undefined}
          skill={skill} offline={offline} operations={operations} onEdit={id=>begin(v,v.purpose,id)}/>
        <details className="loom-fold">
          <summary>Управление версией и история изменений</summary>
          {!protectedVersion && <div className="flow-tools">
            {v.status==="published" && current.active!==version && action("Откатить на эту версию",async()=>{await revise(current,version,"rollback");})}
            {action(current.paused?"Возобновить":"Пауза",async()=>{await revise(current,version,current.paused?"enable":"pause");})}
            {action("Архивировать",async()=>{await revise(current,version,"archive");},false,v.status==="archived")}
          </div>}
          <pre className="max-h-72 overflow-auto">{pretty({пример:v.sample,эталон:v.expected,права:v.scope,документ:v.document,предыдущая:current.versions[version-2]?.document,история:current.history})}</pre>
        </details>
      </>}
      {page==="bind" && dest && !protectedVersion && active && <>
        <SkillBinding key={dest+"-"+current.id+"-"+version} skill={dest} name={current.id} v={v}
          onSaved={events=>{if(skill)go("home");notify(v.browser && events?"Формула подключена по ссылке из входящих. Включите правило Чатзона. Затем выдайте разрешение для этой редакции правила и версии формулы.":v.browser?"Формула подключена. Перед ручным запуском проверьте разрешение для браузера в разделе «Проверить с данными скила».":v.http?"Формула подключена. Перед запуском проверьте разрешение на HTTP в разделе «Проверить с данными скила».":events?"Формула подключена. Подтвердите правило в разделе «Входящие».":"Формула подключена. При следующем запуске скил передаст данные в AtomLoom.");}}/>
        {navigate && <button className="text-accent-2 text-xs" onClick={()=>navigate("настройки")}>Перейти к настройкам скила →</button>}
        <details className="loom-fold"><summary>Как формула обработает данные</summary>
          <FormulaMap catalog={catalog} doc={v.document} presentation={v.presentation} plan={v.plan} operations={operations}/></details>
      </>}
      {page==="trial" && <>
        <p className="text-muted">Это пример, сохранённый в версии v{version}. Меняйте значения и нажмите «Пробный запуск». Данные скила не изменятся, внешние действия отключены.</p>
        {v.browser && <p>Для проверки браузера используются сохранённые ответы без сети. Действия на сайте требуют отдельного разрешения для скила или правила входящих.</p>}
        <details open={Object.values(v.inputs).every(t=>!["object","records","array"].includes(t))||undefined} className="loom-fold">
          <summary>Изменить входные данные · {Object.keys(v.inputs).length}</summary>
          <TrialInputs key={current.id+version} example={{...v,sample:input}} change={x=>{setSim(undefined);changeInput(x);}}/>
        </details>
        {action("Пробный запуск",async()=>{checkFields();setSim(undefined);setSim(await simulate({...v,sample:input},v.plan,v.version));},true)}
        {trial && <TrialSummary result={trial} example={v}/>}
        <details className="loom-fold"><summary>Ожидаемый ответ для исходного примера</summary><pre className="overflow-auto">{pretty(v.expected)}</pre></details>
        <FormulaMap catalog={catalog} doc={v.document} plan={v.plan} trial={trial} operations={operations} presentation={v.presentation}/>
        {!v.http && !v.browser && !protectedVersion && active && !data.demo && <details className="loom-fold">
          <summary>Выполнить отдельно от скила</summary>
          <p>Будет создана настоящая задача с данными из примера выше.</p>
          {action("Запустить",async()=>{
            checkFields();
            await launch({name:current.id,version,inputs:input,command:crypto.randomUUID()});
          },false,!!pending)}
        </details>}
      </>}
    </>}
    {page==="version" && !current && !error && <p role="status">Загружаю версию формулы…</p>}
    {page==="history" && <>
      <h3 className="font-semibold">История запусков</h3>
      {!runs.length && <p>Запусков пока нет.</p>}
      {runs.map(r=><button className={btn+" block"} key={r.id} onClick={()=>setRun(r.id)}>{r.name} v{r.version} · {runLabel(r,labels[r.status])} · {r.task}</button>)}
    </>}
    </fieldset>
    {run && <LoomRun id={run} key={run}/>}
  </div>;
}
