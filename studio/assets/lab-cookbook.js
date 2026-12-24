"use strict";
(function(){
  const MAX=4*1024*1024,HASH=/^[0-9a-f]{64}$/;
  const obj=x=>x!==null&&typeof x==="object"&&!Array.isArray(x);
  function require(ok,msg){if(!ok)throw new Error(msg);}
  function str(x){require(typeof x==="string"&&x.length<=MAX,"Некорректный текст");return x;}
  function label(x){require(str(x).trim().length>0&&x.length<=4096,"Некорректная метка");return x;}
  function record(x){require(obj(x)&&Object.keys(x).length<=4096,"Некорректный объект");return x;}
  function array(x,max){require(Array.isArray(x)&&x.length<=max,"Некорректный список");return x;}
  function unique(rows,key){const seen=new Set();for(const x of rows){const k=key(x);require(!seen.has(k),"Повтор идентификатора");seen.add(k);}}
  function hash(x){require(HASH.test(str(x)),"Некорректный SHA-256");}
  const KINDS=new Set(["bool","string","int64","object","array","records","money","null"]);
  function kind(x){require(KINDS.has(x),"Неизвестный тип порта");return x;}
  function ports(x,out){for(const [k,v] of Object.entries(record(x))){label(k);if(out){record(v);kind(v.type);str(v.ref);}else kind(v);}}
  function validateBinding(port,v,control,known){
    label(port);record(v);const r=typeof v.ref==="string",a=typeof v.literal==="string";
    const required=r?["ref","source_type","expected_type","target_port","target_type"]:["literal","literal_type","expected_type","target_port","target_type"];
    require(r!==a&&Object.keys(v).length===required.length&&required.every(k=>Object.prototype.hasOwnProperty.call(v,k)),"Некорректная привязка");
    kind(v.expected_type);
    if(control?.op==="transform"&&port==="items"){
      require(v.expected_type==="records"&&v.target_port==="item"&&v.target_type==="object","Неизвестная привязка элемента transform");
    }else if(control?.op==="assert"&&port==="when"){
      require(v.expected_type==="bool"&&v.target_port===null&&v.target_type===null,"Неизвестное условие assert");
    }else{
      require(v.target_port===port&&v.target_type===v.expected_type,"Некорректный целевой порт");
    }
    if(r){str(v.ref);kind(v.source_type);require(known.get(v.ref)===v.source_type&&v.source_type===v.expected_type,"Тип источника не совпадает");}
    else{
      str(v.literal);kind(v.literal_type);
      const shape=v.expected_type==="records"?"array":v.expected_type==="money"?"object":v.expected_type;
      require(v.literal_type===shape,"Неизвестный JSON-тип литерала");
    }
  }
  function bindingRows(t){
    return Object.entries(t.with).map(([port,v])=>{
      const ref=typeof v.ref==="string";
      const target=v.target_port===null?"Условие управления":v.target_port+" · "+v.target_type;
      return [port,v.expected_type,ref?"ссылка":"литерал",ref?v.ref:v.literal,ref?v.source_type:"JSON: "+v.literal_type,target];
    });
  }
  function validateDocument(d){
    record(d);require(d.format==="atomloom.studio.lab-cookbook"&&d.version===1&&d.fixture_kind==="synthetic","Неподдерживаемый формат каталога");
    const labs=array(d.labs,100);require(labs.length===13,"Ожидается 13 лабораторий");unique(labs,l=>label(record(l).id));
    for(const l of labs){
      label(l.title);label(l.topic);str(l.summary);hash(l.source_sha256);hash(l.portable_sha256);hash(l.plan_sha256);str(l.source);str(l.portable);ports(l.inputs,false);ports(l.outputs,true);
      unique(array(l.atoms,4096),label);
      const sections=array(l.sections,256);unique(sections,s=>label(record(s).id));require(sections.some(s=>s.id==="entry"),"Нет входного раздела");
      for(const s of sections){
        label(s.title);ports(s.inputs,false);ports(s.outputs,true);unique(array(s.steps,4096),t=>label(record(t).id));
        const known=new Map(Object.entries(s.inputs).map(([k,v])=>["inputs."+k,v]));
        for(const t of s.steps){
          label(t.use);kind(t.output_type);
          if(t.control!==null){record(t.control);require(Object.keys(t.control).length===1&&["assert","transform"].includes(t.control.op),"Неподдерживаемый оператор управления");}
          array(t.depends_on,4096).forEach(str);array(t.dependencies,4096).forEach(str);
          for(const [k,v] of Object.entries(record(t.with)))validateBinding(k,v,t.control,known);
          if(t.control?.op==="transform")require(Object.prototype.hasOwnProperty.call(t.with,"items")&&t.output_type==="records","Неизвестный transform");
          if(t.control?.op==="assert")require(Object.prototype.hasOwnProperty.call(t.with,"when"),"Неизвестный assert");
          str(t.with_json);known.set("steps."+t.id,t.output_type);
        }
        for(const v of Object.values(s.outputs))require(known.get(v.ref)===v.type,"Тип источника выхода не совпадает");
      }
      const vs=array(l.variants,256);require(vs.length>0,"Нет сценариев");unique(vs,v=>label(record(v).id));
      for(const v of vs){hash(v.workspace_sha256);hash(v.expected_sha256);str(v.workspace);str(v.expected);}
    }
    require(labs.reduce((n,l)=>n+l.variants.length,0)===41,"Ожидается 41 сценарий");return d;
  }
  function decodeInput(v){const w=JSON.parse(str(v.workspace));require(obj(w)&&w.format==="atomloom.studio.workspace"&&w.version===1,"Формат Workspace не поддерживается");return str(w.inputs);}
  const RU_TOPIC=Object.freeze({"Operations research":"Исследование операций","Model evaluation":"Оценка моделей","Registry monitoring":"Мониторинг реестров","Saved API evidence":"Сохранённые данные API","Document integrity":"Целостность документов","Registry reconciliation":"Сверка реестров","Research analytics":"Исследовательская аналитика","Release evidence":"Проверка релизов","Data quality":"Качество данных"});
  const RU_TITLE=Object.freeze({"project-capacity-investment-lab":"Инвестиции в ресурсы проекта","paired-alert-decision-lab":"Сравнение решений по оповещениям","sampled-state-monitoring-research":"Мониторинг состояния по наблюдениям","jsonapi-ingestion-triage-lab":"Проверка пригодности данных JSON:API","saved-document-transfer-lab":"Сверка сохранённых документов","longitudinal-source-registry-research":"Динамика и сверка реестра источников","battery-dispatch-tradeoff-lab":"Оптимизация работы аккумулятора","markov-degradation-burden-lab":"Марковская модель деградации","saved-client-release-triage-lab":"Проверка клиентской интеграции перед релизом","survey-joint-design-sensitivity-lab":"Чувствительность результатов опроса","workforce-queue-tradeoff-lab":"Персонал и нагрузка очереди","provider-field-admission-review":"Проверка полей поставщиков данных","fleet-route-capacity-lab":"Распределение маршрутов и ресурсов транспорта"});
  const tr=(m,k,f)=>Object.prototype.hasOwnProperty.call(m,k)?m[k]:f;
  const labTitle=l=>tr(RU_TITLE,l.id,l.title),topicTitle=t=>tr(RU_TOPIC,t,t);
  const norm=s=>s.normalize("NFKC").toLocaleLowerCase("ru").trim();
  function filterLabs(labs,search,topic){
    const tokens=norm(search).split(/\s+/).filter(Boolean);
    return labs.filter(l=>(!topic||l.topic===topic)&&tokens.every(t=>norm([l.id,l.title,labTitle(l),l.topic,topicTitle(l.topic),l.summary,...l.atoms,...l.sections.flatMap(s=>[s.id,s.title])].join(" ")).includes(t)));
  }
  function filename(l,v){const safe=s=>s.replace(/[^a-zA-Z0-9._-]/g,"_").slice(0,80).replace(/^\.+/,"");return(safe(l.id)||"lab")+"-"+(safe(v.id)||"scenario")+"-workspace.json";}
  function makeWorkspaceBlob(v){return new Blob([str(v.workspace)],{type:"application/json;charset=utf-8"});}
  async function verifyWorkspace(v,provider){
    require(provider&&provider.subtle,"SHA-256 недоступен");
    const bytes=await makeWorkspaceBlob(v).arrayBuffer(),dig=new Uint8Array(await provider.subtle.digest("SHA-256",bytes));
    return Array.from(dig,b=>b.toString(16).padStart(2,"0")).join("")===v.workspace_sha256;
  }
  if(typeof module!=="undefined"&&module.exports){module.exports={validateDocument,decodeInput,filterLabs,filename,makeWorkspaceBlob,verifyWorkspace,bindingRows};return;}
  const id=k=>document.getElementById(k),fill=(k,v)=>{id(k).textContent=v;},hidden=(k,v)=>{id(k).hidden=v;};
  function node(tag,t,cls){const n=document.createElement(tag);if(t!==undefined)n.textContent=t;if(cls)n.className=cls;return n;}
  let data,lab,variant,verified;const buttons=new Map();
  function table(headers,rows){
    if(!rows.length)return node("p","Нет полей","muted");
    const wrap=node("div",undefined,"table-wrap"),t=node("table"),head=node("thead"),hr=node("tr"),body=node("tbody");
    for(const h of headers){const c=node("th",h);c.scope="col";hr.append(c);}head.append(hr);
    for(const row of rows){const r=node("tr");for(const x of row){const c=node("td");c.append(node("code",x,"step-literal"));r.append(c);}body.append(r);}
    t.append(head,body);wrap.append(t);return wrap;
  }
  function showPorts(s){
    const grid=node("div",undefined,"port-grid"),left=node("div"),right=node("div");
    left.append(node("h4","Входы · типы"),table(["Порт","Тип"],Object.entries(s.inputs)));
    right.append(node("h4","Выходы · ссылки"),table(["Порт","Тип","Источник"],Object.entries(s.outputs).map(([k,v])=>[k,v.type,v.ref])));
    grid.append(left,right);return grid;
  }
  function step(t){
    const li=node("li",undefined,"step");
    li.append(node("p",t.id,"step-heading"),node("code",t.use,"step-operation"),node("p","Тип результата: "+t.output_type,"step-meta"));
    if(t.control!==null)li.append(node("p","Управление: "+JSON.stringify(t.control),"step-meta"));
    li.append(node("p","depends_on: "+(t.depends_on.join(", ")||"нет"),"step-meta"),node("p","Зависимости: "+(t.dependencies.join(", ")||"нет"),"step-meta"));
    li.append(table(["Вход шага","Ожидаемый тип","Вид","Источник / литерал","Тип источника / JSON","Целевой порт · тип"],bindingRows(t)));
    const detail=node("details",undefined,"raw");detail.append(node("summary","Точный JSON привязок"),node("pre",t.with_json));li.append(detail);return li;
  }
  function structure(l){
    id("atom-list").replaceChildren(...l.atoms.map(a=>node("code",a,"atom-chip")));const root=id("formula-sections");root.replaceChildren();
    for(const s of l.sections){const d=node("details",undefined,"formula-section");d.open=s.id==="entry";d.append(node("summary",s.title+" · "+s.id+" · "+s.steps.length+" шагов"));const body=node("div",undefined,"section-body"),steps=node("ol",undefined,"step-list");for(const t of s.steps)steps.append(step(t));body.append(showPorts(s),node("h4","Шаги и привязки"),steps);d.append(body);root.append(d);}
  }
  function hashes(){const d=id("hashes");d.replaceChildren();for(const [k,v] of [["Loom SHA-256",lab.source_sha256],["JSON SHA-256",lab.portable_sha256],["План SHA-256",lab.plan_sha256],["Workspace SHA-256",variant.workspace_sha256],["Ожидаемый SHA-256",variant.expected_sha256]])d.append(node("dt",k),node("dd",v));}
  async function selectScenario(k){
    const next=lab.variants.find(v=>v.id===k);if(!next)return;variant=next;verified=undefined;id("download").disabled=true;
    id("scenario").value=next.id;fill("scenario-expected",next.expected);fill("workspace",next.workspace);fill("scenario-input","");hashes();
    try{fill("scenario-input",decodeInput(next));fill("scenario-state","Проверяется SHA-256 выбранного Workspace…");const ok=await verifyWorkspace(next,globalThis.crypto);if(variant!==next)return;if(!ok){fill("scenario-state","SHA-256 Workspace не совпадает. Скачивание отключено.");return;}verified=next;id("download").disabled=false;fill("scenario-state","SHA-256 Workspace совпадает. Сценарий: "+next.id+" · запуск не выполнялся.");}
    catch{if(variant===next)fill("scenario-state","Формат или SHA-256 Workspace не удалось подтвердить. Скачивание отключено.");}
  }
  function selectLab(l){
    lab=l;for(const [k,b] of buttons)b.setAttribute("aria-current",k===l.id?"true":"false");
    fill("lab-title",labTitle(l));fill("lab-topic",topicTitle(l.topic));fill("lab-id",l.title+" · "+l.id);fill("lab-counts",l.atoms.length+" атомов · "+l.variants.length+" сценариев");fill("lab-summary",l.summary);fill("source",l.source);fill("portable",l.portable);structure(l);
    id("scenario").replaceChildren(...l.variants.map(v=>{const o=node("option",v.id);o.value=v.id;return o;}));selectScenario(l.variants[0].id);hidden("lab-panel",false);hidden("empty",true);
  }
  function renderList(){
    const visible=filterLabs(data.labs,id("search").value,id("topic").value),root=id("lab-list");root.replaceChildren();buttons.clear();fill("results-count","Показано "+visible.length+" из "+data.labs.length);
    for(const l of visible){const b=node("button",undefined,"lab-item");b.type="button";b.append(node("span",labTitle(l),"lab-item-title"),node("span",topicTitle(l.topic)+" · "+l.variants.length+" сценариев","lab-item-meta"),node("span",l.id,"lab-item-meta mono"));b.setAttribute("aria-current","false");b.addEventListener("click",()=>selectLab(l));buttons.set(l.id,b);root.append(b);}
    if(!visible.length){lab=variant=verified=undefined;hidden("lab-panel",true);hidden("empty",false);return;}
    hidden("empty",true);if(lab&&visible.includes(lab))buttons.get(lab.id).setAttribute("aria-current","true");else selectLab(visible[0]);
  }
  function download(){
    if(!lab||!variant||variant!==verified||id("download").disabled)return;
    const url=URL.createObjectURL(makeWorkspaceBlob(variant)),a=node("a");
    a.href=url;a.download=filename(lab,variant);document.body.append(a);try{a.click();}finally{a.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);}
    fill("scenario-state","Workspace подготовлен к скачиванию. Откройте редактор и импортируйте файл вручную.");
  }
  async function start(){
    try{
      const response=await fetch("/lab-cookbook-data.json",{method:"GET",credentials:"same-origin",cache:"no-store",redirect:"error"});
      require(response.ok,"HTTP "+response.status);const raw=await response.text();require(raw.length<=MAX,"Каталог слишком большой");data=validateDocument(JSON.parse(raw));
      const topics=[...new Set(data.labs.map(l=>l.topic))].sort((a,b)=>topicTitle(a).localeCompare(topicTitle(b),"ru"));
      for(const t of topics){const o=node("option",topicTitle(t));o.value=t;id("topic").append(o);}
      id("search").addEventListener("input",renderList);id("topic").addEventListener("change",renderList);id("scenario").addEventListener("change",e=>selectScenario(e.target.value));id("download").addEventListener("click",download);
      fill("load-status","В каталоге 13 лабораторий и 41 сохранённый сценарий.");renderList();hidden("cookbook",false);
    }catch(e){fill("load-status","Не удалось открыть локальный каталог. "+(e instanceof Error?e.message:"Неизвестная ошибка"));hidden("cookbook",true);}
  }
  start();
}());
