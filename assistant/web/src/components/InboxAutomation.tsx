import { sources, fieldChoices, eq, ops, enums } from "../triggerLabels";
import ChatZoneLogin from "./ChatZoneLogin";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { getInboxTriggers, submitTrigger, type InboxItem, type InboxTrigger as Rule, type TriggerCondition as Condition,
  type TriggerList, type TriggerResult } from "../api";
import { itemTitle, senderLabel, ruleSuggestions } from "./inboxView";
import { RulePreview } from "./InboxRules";
import { fmtMskShort } from "../utils";

import { approvalName } from "../approval";
import { loomApi } from "../api";
import { changed } from "../loom";

const ApprovalRuleTools=lazy(()=>import("./ApprovalRuleTools"));
const btn="rounded-lg border border-edge px-3 py-2 hover:border-accent disabled:opacity-45";
const input="mt-1 w-full rounded-lg border border-edge bg-panel p-2 text-text";
const actions={skill:"Запустить скил",archive:"Отправить в архив",seen:"Отметить прочитанным в почте",seen_archive:"Прочитать и отправить в архив"};
const choices=(list:Record<string,string>)=>Object.entries(list).map(([v,label])=><option key={v} value={v}>{label}</option>);
const empty=(field="body"):Condition=>({field,op:"equals",value:Object.keys(enums[field]??{})[0]??""});
const blank=(skill=""):Rule=>({name:"",skill,source:"any",action:"skill",rev:0,groups:[[empty()]],enabled:false});
const browserFields={channel_id:"ID канала",sender:"ID автора"};
const startBrowserRule=(skill:string):Rule=>({...blank(skill),source:"chatzone",groups:[[empty("channel"),empty("sender")]]});
function invalidBrowserID(row:Condition){
  if(!["channel_id","sender"].includes(row.field) || !["equals","in"].includes(row.op))return false;
  const values=row.op==="in"?row.value.split(","):[row.value];
  return values.some(value=>!/^[a-z0-9]{26}$/.test(value.trim()));
}
function protectedGroup(group:Condition[]){
  const exact=(c:Condition)=>["equals","in"].includes(c.op) && !!c.value.trim();
  return group.some(c=>["channel","channel_id"].includes(c.field) && exact(c) ||
    c.field==="channel_type" && c.op==="equals" && c.value==="direct") &&
    group.some(c=>c.field==="sender" && exact(c) || c.field==="member_of" && c.op==="equals" && !!c.value.trim());
}
const draftKey="assistant.inbox.rule-draft.v2";
const errors:Record<string,string>={stale:"Правило уже изменилось. Перечитайте список перед сохранением.",
  browser_grant_required:"Для этого правила и версии формулы нужно отдельное разрешение на браузер.",
  inbox_rule_required:"Включите правило Чатзона и проверьте его условия.",
  wrong_source:"Выберите подходящий источник для этого скила.", configure_skill:"Сохраните правило на паузе и задайте его параметры.",
  invalid_input:"Проверьте название, источник и действие.",missing_skill:"Выберите доступный скил.",
  invalid_mapping:"Скил не принимает события из входящих. Проверьте его настройки.",
  not_published:"Скил пока не готов к запуску. Проверьте его настройки.",source_unavailable:"Источник временно недоступен.",
  policy_denied:"Для включения нужно разрешение владельца.",not_found:"Сообщение или правило больше недоступно."};
function reason(e:unknown){
  try{const d=JSON.parse((e as Error).message).detail;return errors[d.code??d]??d.code??String(d);}
  catch{return "Не удалось загрузить или сохранить правило. Повторите попытку.";}
}

function Row({row,change,remove,result,source,action,browser}:{row:Condition;browser?:boolean;change:(next:Condition)=>void;remove?:()=>void;
  result?:boolean|null;source:string;action:string}){
  const f=row.field;
  const available:Record<string,string>={...fieldChoices(source,action),...(browser?browserFields:{})};
  return <div className="trigger-condition">
    <select aria-label="Поле правила" className={input} value={f} onChange={e=>change(empty(e.target.value))}>
      {!available[f] && <option value={f}>Ранее заданное условие</option>}{choices(available)}
    </select>
    <select aria-label="Условие правила" className={input} value={row.op} onChange={e=>change({...row,op:e.target.value})}>
      {choices(f==="member_of"?{equals:"в канале"}:enums[f]?eq:ops)}
    </select>
    {enums[f]?<select aria-label="Значение правила" className={input} value={row.value} onChange={e=>change({...row,value:e.target.value})}>{choices(enums[f])}</select>:
      <input aria-label="Значение правила" aria-invalid={browser && !!row.value && invalidBrowserID(row)} className={input} value={row.value} maxLength={row.op==="in"?1024:300}
        placeholder={row.op==="in"?"Значения через запятую":f==="member_of"?"~канал":"Значение"}
        onChange={e=>change({...row,value:e.target.value})}/>}
    <div className="flex items-center gap-1">
      {result!==undefined && <span title={result===null?"Пропущено":result?"Совпало":"Не совпало"}
        className={result===false?"text-bad":"text-accent-2"}>{result===null?"—":result?"✓":"✕"}</span>}
      {remove && <button className={btn} aria-label="Удалить условие" onClick={remove}>×</button>}
    </div>
  </div>;
}

function ApprovalHealth({data,id,readOnly}:{data:TriggerList;id:string;readOnly:boolean}){
  const [latest,setLatest]=useState<TriggerList["approval"]>();
  const [checking,setChecking]=useState(false);
  useEffect(()=>{
    if(!checking)return;
    let disposed=false, attempts=0, timer:number;
    async function check(){
      try{
        const result=await getInboxTriggers();
        if(disposed)return;
        setLatest(result.approval);
        if(result.approval?.source!=="auth")return;
      }catch{ if(disposed)return; }
      if(++attempts<20)timer=window.setTimeout(check,3000);
      else setChecking(false);
    }
    void check();
    return ()=>{ disposed=true;window.clearTimeout(timer); };
  },[checking]);
  const info=latest??data.approval;
  const run=info?.rules[id];
  if(!info || !run)return null;
  const issues=[];
  if(info.source==="auth")issues.push("ChatZone отклонил вход (401). Войдите в ChatZone заново.");
  else if(info.source==="disabled")issues.push("Сбор сообщений ChatZone выключен в настройках входящих.");
  else if(info.source==="unknown")issues.push("Сборщик ещё не проверял ChatZone.");
  else if(info.source!=="ready")issues.push("Последний опрос ChatZone завершился ошибкой. Проверьте подключение.");
  if(info.engine!=="ready")issues.push("AtomLoom недоступен. Формула апрува не запустится.");
  else if(run.binding!=="ready")issues.push("Проверьте версию формулы и привязку к навыку апрува.");
  return <section aria-label="Диагностика апрува MR" className="space-y-1 rounded-lg border border-edge bg-panel-2 p-3 text-xs">
    <h4 className="font-semibold text-sm">ChatZone → AtomLoom → Апрув MR</h4>
    {issues.length?issues.map(line=><p className="text-warn" key={line}>{line}</p>):
      <p className="text-ok">ChatZone отвечает. Формула подключена.</p>}
    {info.source==="auth" && <ChatZoneLogin readOnly={readOnly} onVerified={()=>setChecking(true)}/>}
    {info.checked_at && <p className="text-muted">Последняя проверка ChatZone · {fmtMskShort(info.checked_at)} МСК</p>}
    <p>{run.last?"Последняя обработка · "+fmtMskShort(run.last)+" МСК":"Срабатываний пока нет."}
      {run.pending>0 && " В обработке · "+run.pending}</p>
    {run.since && <p className="text-muted">Правило принимает новые сообщения с {fmtMskShort(run.since)} МСК.</p>}
  </section>;
}

export default function InboxAutomation({items,scope,reload,readOnly}:{items:InboxItem[];scope:string;reload:()=>void;readOnly:boolean}){
  const [data,setData]=useState<TriggerList>();
  const [rule,setRule]=useState<Rule>(()=>blank());
  const [item,pick]=useState("");
  const [result,show]=useState<TriggerResult>();
  const [error,fail]=useState("");
  const [note,notify]=useState("");
  const [busy,work]=useState(false);
  const [seq,refresh]=useState(0);
  const [draft,local]=useState<Rule>();
  const wantedRule=useRef<string>();
  const [tools,openTools]=useState(()=>!!new URLSearchParams(location.search).get("post"));
  const saved=rule.id?data?.rules.find(r=>r.id===rule.id):undefined;
  const unchanged=!!saved && JSON.stringify(saved)===JSON.stringify(rule);
  const activeUnchanged=!!saved?.enabled && unchanged;
  const target=rule.action==="skill"?data?.skills.find(s=>s.name===rule.skill):undefined;
  const external=!!target?.external;
  const modern=data?.schema===3;
  const browser=modern && target?.browser===true;
  const approvalTools=modern && external && !browser && target?.name===approvalName;
  const showTools=approvalTools && !readOnly && unchanged && saved?.id;
  const configure=modern && external && !browser && !rule.configured;
  const options:Record<string,string>={...fieldChoices(rule.source,rule.action),...(browser?browserFields:{})};
  const refs=rule.group_refs;
  const unsupported=rule.groups.some(g=>g.some(c=>!options[c.field]));
  function select(r:Rule){
    setRule(r);show(undefined);fail("");notify("");
  }
  const edit=(patch:Partial<Rule>)=>select({...rule,...patch});
  useEffect(()=>{
    let live=true;
    getInboxTriggers().then(d=>{
      if(!live)return;
      const query=new URLSearchParams(location.search);
      const wanted=query.get("skill");
      const linked=wantedRule.current?d.rules.find(r=>r.id===wantedRule.current):
        d.rules.find(r=>r.id===query.get("rule") && r.skill===wanted);
      wantedRule.current=undefined;
      const target=wanted && d.skills.find(s=>s.name===wanted);
      setData(d);select(linked??(wanted?(d.rules.find(r=>r.skill===wanted)??(target && target.browser?startBrowserRule(wanted):blank(wanted))):d.rules[0]??blank()));
      try{local(JSON.parse(sessionStorage.getItem(draftKey)??"null")??undefined);}catch{local(undefined);}
    }).catch(e=>{if(live)fail(reason(e));});
    return ()=>{live=false;};
  },[seq]);
  async function install(){
    if(readOnly || busy)return;
    work(true);fail("");
    try{
      const result=await loomApi<TriggerList>("/install-inbox",{});
      wantedRule.current=result.rules.find(r=>r.skill===approvalName)?.id;
      changed();refresh(v=>v+1);
    }catch(e){fail(reason(e));}finally{work(false);}
  }
  function parametersSaved(next:Rule){
    if(!data || !saved || next.id!==saved.id)return;
    // The policy API only returns the parameters view. Preserve route fields and
    // immediately clear the old consent, even if reloading the server fails.
    const paused={...saved,rev:next.rev,enabled:false,configured:true};
    setData({...data,rules:data.rules.map(r=>r.id===next.id?paused:r)});
    select(paused);
    wantedRule.current=next.id;
    refresh(v=>v+1);
  }
  async function perform(op:"save"|"enable"|"pause"|"delete"|"preview"){
    if(!data || ![2,3].includes(data.schema) || busy || (op!=="preview" && readOnly))return;
    if(op==="delete" && !window.confirm("Удалить правило «"+saved?.name+"»?"))return;
    work(true);fail("");notify("");show(undefined);
    try{
      if(op==="preview"){
        const previewRule=previous?{...rule,groups:rule.groups.map(g=>g.filter(c=>!!options[c.field]))}:rule;
        show(await submitTrigger<TriggerResult>({command:"preview",rule:previewRule,item_id:item,scope}));
        return;
      }
      const payload=op==="pause"||op==="delete"?{operation:op,id:rule.id,rev:rule.rev}:
        {...rule,enabled:op==="enable",...(op==="enable"?{authorize:external?"external":"enable"}:{})};
      const next=await submitTrigger<Rule>(modern?{...payload,command:"route"}:payload);
      const others=data.rules.filter(r=>r.id!==rule.id);
      const rules=op==="delete"?others:[next,...others];
      setData({...data,rules});select(rules[0]??blank());
      if(draft && draft.id===rule.id){local(undefined);try{sessionStorage.removeItem(draftKey);}catch{/* Storage disabled. */}}
      notify(op==="delete"?"Правило удалено.":next.enabled?"Правило включено для новых сообщений.":"Правило сохранено на паузе.");
    }catch(e){fail(reason(e));}finally{work(false);}
  }
  const valid=(rule.source==="any" || rule.source==="email" || rule.action==="archive" || rule.action==="skill") && !!rule.name.trim() && (rule.action!=="skill" || !!rule.skill) && rule.groups.every(g=>g.length && g.every(c=>c.value.trim()));
  const groupChange=(i:number,g:Condition[])=>edit({groups:rule.groups.map((old,n)=>i===n?g:old)});
  const legacy=data?.schema===1;
  const previous=!modern && external && unsupported;
  const allowedActions=rule.source==="any" || rule.source==="email"?actions:{skill:actions.skill,archive:actions.archive};
  const mismatch=!!target?.source && target.source!==rule.source;
  const missing=browser?rule.groups.flatMap((g,i)=>protectedGroup(g)?[]:[i+1]):[];
  const incorrectIDs=browser?rule.groups.flatMap((g,i)=>g.some(invalidBrowserID)?[i+1]:[]):[];
  const byID=browser && rule.groups.some(g=>g.some(c=>c.field==="channel_id" && ["equals","in"].includes(c.op)));
  const canEnable=valid && (!browser || external && rule.source==="chatzone" && !missing.length && !incorrectIDs.length) && !configure && !mismatch && !previous && (!modern || !external || !!target?.consent);
  const status:Record<string,string>={ignored:"Пропущено",blocked:"Остановлено",failed:"Ошибка",created:"Задача создана",succeeded:"Готово",stale:"Данные изменились"};
  return <section aria-label="Правила входящих" className="space-y-3 pt-3 text-sm">
    <div className="flex flex-wrap items-center gap-2">
      <h3 className="mr-auto font-semibold">Правила входящих</h3>
      <button className={btn} disabled={busy} onClick={()=>{wantedRule.current=rule.id;refresh(v=>v+1);}}>Перечитать</button>
      <button className={btn} disabled={busy} onClick={()=>select(blank())}>+ Новое правило</button>
    </div>
    {!data && !error && <p>Загружаю правила…</p>}
    {data && <fieldset className="trigger-layout min-w-0" disabled={busy}>
      <aside className="min-w-0 space-y-2">
        {data.rules.map(r=><button key={r.id} className={btn+" w-full text-left "+(rule.id===r.id?"bg-panel-2 border-accent":"")}
          aria-pressed={r.id===rule.id} onClick={()=>select(r)}>
          <b className="block">{r.name}</b><span className="text-xs text-muted">{r.enabled?"Включено":"На паузе"} · {sources[r.source as keyof typeof sources]}</span>
        </button>)}
        {!readOnly && modern && data.installed===false && <details>
          <summary className="cursor-pointer text-xs">Дополнительные интеграции</summary>
          <button className={btn+" mt-2"} onClick={()=>void install()}>Установить скил автоапрува с правилом на паузе</button>
        </details>}
        {draft && <button className={btn} onClick={()=>select(draft)}>Открыть черновик вкладки</button>}
        {ruleSuggestions(items).filter(([sender])=>!data.rules.some(r=>r.groups.flat().some(c=>c.field==="sender"&&c.value.toLowerCase()===sender.toLowerCase())))
          .map(([sender,n])=><button className={btn+" text-left text-xs"} key={sender} onClick={()=>select({...blank(),name:"В архив · "+sender,source:"email",
            action:"archive",groups:[[{...empty("sender"),value:sender}]]})}>В архиве {n} писем от {sender}. Создать правило</button>)}
      </aside>
      <div className="min-w-0 space-y-3 text-xs">
        {legacy && <p className="rounded-lg border border-edge p-3 text-warn">Сервер работает на предыдущей версии. Пока можно подготовить черновик в этой вкладке. Проверка и запись на сервер станут доступны после штатного запуска новой версии.</p>}
        <div className="flex flex-wrap items-end gap-2">
          <label className="min-w-0 flex-1">Название правила<input className={input} maxLength={120} value={rule.name} onChange={e=>edit({name:e.target.value})}/></label>
          <label>Источник<select aria-label="Источник правила" className={input} value={rule.source} onChange={e=>edit({source:e.target.value})}>{choices(sources)}</select></label>
          {rule.id && <button className={btn} onClick={()=>select({...rule,id:undefined,rev:0,name:rule.name+" · копия",enabled:false,group_refs:undefined,configured:undefined})}>Дублировать</button>}
        </div>
        {saved?.id && saved.enabled && <ApprovalHealth key={saved.id+"-"+seq} data={data} id={saved.id} readOnly={readOnly}/>}
        <h4 className="font-semibold">Когда приходит сообщение</h4>
        {rule.groups.map((group,i)=><div key={i}>
          {i>0 && <p className="mb-2 text-center font-semibold text-accent-2">ИЛИ</p>}
          <div className="space-y-2 rounded-xl border border-edge bg-panel-2 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <strong className="mr-auto">Группа {i+1} · все условия должны совпасть</strong>
              <button className="text-accent-2" disabled={rule.groups.length>=12} onClick={()=>edit({groups:[...rule.groups,group],group_refs:refs&&[...refs,refs[i]]})}>Копировать группу</button>
              {rule.groups.length>1 && <button className="text-muted" onClick={()=>edit({groups:rule.groups.filter((_,n)=>n!==i),group_refs:refs?.filter((_,n)=>n!==i)})}>Удалить группу</button>}
            </div>
            {group.map((c,j)=>previous && !options[c.field]?null:<div key={j}>
              {j>0 && <b className="text-muted">И</b>}
              <Row row={c} browser={browser} source={rule.source} action={rule.action} result={result?.checks[i]?.[j]}
                change={row=>groupChange(i,group.map((v,n)=>n===j?row:v))}
                remove={group.length>1?()=>groupChange(i,group.filter((_,n)=>n!==j)):undefined}/>
            </div>)}
            <button disabled={group.length>=16} className="text-accent-2" onClick={()=>groupChange(i,[...group,empty()])}>+ Условие И</button>
          </div>
        </div>)}
        <button className={btn} disabled={rule.groups.length>=12} onClick={()=>edit({groups:[...rule.groups,[empty()]],group_refs:refs&&[...refs,null]})}>+ Группа ИЛИ</button>
        <h4 className="border-t border-edge pt-3 font-semibold">Что сделать</h4>
        <div className="flex flex-wrap items-end gap-3">
          <label className="min-w-0 flex-1">Действие<select aria-label="Действие" className={input} value={rule.action} onChange={e=>edit({action:e.target.value,skill:"",group_refs:undefined,configured:undefined})}>{!(rule.action in allowedActions) && <option value={rule.action}>Выберите действие</option>}{choices(allowedActions)}</select></label>
          {rule.action==="skill" && <><label className="min-w-0 flex-1">Скил<select aria-label="Скил" className={input} value={rule.skill} onChange={e=>{
            const skill=e.target.value;
            if(data.skills.some(s=>s.name===skill && s.browser) && !rule.id && rule.groups.length===1 &&
              rule.groups[0].length===1 && !rule.groups[0][0].value)select({...startBrowserRule(skill),name:rule.name});
            else edit({skill,group_refs:undefined,configured:undefined});
          }}>
            <option value="">Выберите скил</option>
            {rule.skill&&!data.skills.some(s=>s.name===rule.skill)&&<option value={rule.skill}>{rule.skill} · недоступен</option>}
            {data.skills.map(s=><option key={s.name} value={s.name}>{s.title}</option>)}
          </select></label>
          {rule.skill && <a className="pb-2 text-accent-2" href={"?page=skills&skill="+encodeURIComponent(rule.skill)+(saved?.id?"&rule="+encodeURIComponent(saved.id):"")}>Открыть скил ↗</a>}</>}
        </div>
        {rule.action==="skill" && <p className="text-muted">Правило действует на новые входящие. Свои сообщения пропускаются.</p>}
        {browser && <div className="flow-trial space-y-1" aria-label="Запуск браузера из Чатзона">
          <b>Одно сообщение Чатзона с одной ссылкой</b>
          <p>В каждой группе укажите канал по названию или ID либо выберите директ. Ограничьте авторов по ID или участию в канале. Для списка выберите «из списка», для точного значения — «равно».</p>
          {!!missing.length && <p className="text-warn">Не заданы точные условия для канала и автора. Проверьте группы · {missing.join(", ")}.</p>}
          {!!incorrectIDs.length && <p className="text-warn">ID канала и автора должны содержать по 26 символов. Используйте строчные латинские буквы и цифры. Проверьте группы · {incorrectIDs.join(", ")}.</p>}
          {byID && <p>Для личного или группового чата по ID подключите источник таких сообщений во «Входящих» → «Настройки сбора» → «Чатзон». Публичные и закрытые каналы по ID подключаются автоматически.</p>}
          <p>Включите правило, затем выдайте доступ к браузеру для этой редакции правила и версии формулы.</p>
          <p>При паузе или изменении правила новые запуски блокируются. Ассистент попытается остановить текущую работу. Уже отправленные команды отменить нельзя.</p>
          {saved?.id && <p>ID правила · <code>{saved.id}</code></p>}
          <a className="text-accent-2" href={"?"+new URLSearchParams({page:"skills",skill:rule.skill,tab:"formula",...(saved?.id?{rule:saved.id}:{})})}>
            Проверить ссылку и разрешение в скиле ↗</a>
        </div>}
        {mismatch && <p className="text-warn">Для этого скила выберите источник «{sources[target.source as keyof typeof sources]}».</p>}
        {configure && <p className="text-warn">{showTools?"Задайте параметры этого правила перед включением.":"Сначала сохраните правило на паузе."}</p>}
        {showTools && <details key={saved.id} className="loom-fold" open={tools} onToggle={e=>openTools(e.currentTarget.open)}>
          <summary>Проекты и проверка апрува</summary>
          {tools && <Suspense fallback={<p>Загружаю параметры…</p>}>
            <ApprovalRuleTools key={saved.id+"-"+saved.rev} ruleId={showTools} revision={saved.rev} onSaved={parametersSaved} saving={work}/>
          </Suspense>}
        </details>}
        {previous && <p className="text-warn">Параметры скила можно будет изменить после запуска обновлённого сервера. Действующее правило можно приостановить.</p>}
        <div className="flex flex-wrap items-end gap-2">
          <label className="min-w-0 flex-1">Проверка без действий<select className={input} value={item} onChange={e=>{pick(e.target.value);show(undefined);}}>
            <option value="">Выберите входящее</option>
            {items.map(i=><option key={i.item_id} value={i.item_id}>{itemTitle(i).slice(0,75)} · {senderLabel(i)}</option>)}
          </select></label>
          <button className={btn} disabled={legacy||!valid||!item} onClick={()=>void perform("preview")}>Проверить правило</button>
        </div>
        {result && <p role="status">{!result.source?"Другой источник":result.matched?"Условия совпали":"Условия не совпали"} · Действия не выполнялись. Пропущенные проверки отмечены прочерком.</p>}
        {result && rule.action==="skill" && <p className="text-muted">Проверены только условия входящих. Формула и внешние действия не запускались.</p>}
        {!legacy && rule.action!=="skill" && <RulePreview key={JSON.stringify([rule,scope])} scope={scope} reload={reload}
          readOnly={readOnly||busy} rule={unchanged?rule:{...rule,id:undefined,enabled:true}}/>}
        {legacy?<button className={btn} onClick={()=>{try{sessionStorage.setItem(draftKey,JSON.stringify(rule));local(rule);notify("Черновик сохранён в этой вкладке.");}catch{fail("Хранилище браузера недоступно.");}}}>Сохранить черновик в этой вкладке</button>:<>
          {saved && <p className="font-medium">{saved.enabled?"Статус на сервере: включено.":"Статус на сервере: на паузе."}</p>}
          {!activeUnchanged && external && <p className="rounded-lg bg-panel-2 p-3">{target?.consent ?? "Включение правила разрешает автоматический запуск скила и его внешние действия."}</p>}
          <div className="flex flex-wrap gap-2">
            {!activeUnchanged && <button className={btn} disabled={!valid||readOnly||previous||mismatch} onClick={()=>void perform("save")}>Сохранить на паузе</button>}
            {!activeUnchanged && <button className={btn+" bg-accent text-white"} disabled={!canEnable||readOnly} onClick={()=>void perform("enable")}>{saved?.enabled?"Применить и включить":"Включить правило"}</button>}
            {saved?.enabled && <button className={btn} disabled={readOnly} onClick={()=>void perform("pause")}>Приостановить правило</button>}
            {saved && <button className={btn+" ml-auto"} disabled={readOnly} onClick={()=>void perform("delete")}>Удалить правило</button>}
          </div>
        </>}
        {saved && data.recent.some(r=>r.rule===saved.id) && <details><summary>Последние срабатывания</summary>
          {data.recent.filter(r=>r.rule===saved.id).map((r,i)=><p key={i}>{r.task?<a href={"?task="+encodeURIComponent(r.task)}>Открыть задачу ↗</a>:<a href={"?page=inbox&scope=all&item="+encodeURIComponent(r.item_id)}>Открыть сообщение ↗</a>} · {status[r.status]??r.status} {errors[r.reason??""]??r.reason}</p>)}
        </details>}
      </div>
    </fieldset>}
    {error && <p className="text-bad" role="alert">{error}</p>}{note && <p role="status">{note}</p>}
  </section>;
}
