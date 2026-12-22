import { useEffect, useState } from "react";
import { getSkillTriggers, loomApi, type InboxTrigger } from "../api";
import { btn, field, message, pretty, type Data } from "../loom";
import { rulesLink } from "../browserInbox";
import { download } from "./ConnectorExecution";

type Decision={mode:string;message:string;reason?:string;browser_expires?:number;binding_rev:number};
type Props={skill:string;rev:number;inputs:Data;click:boolean;fromLink?:boolean;invalid?:boolean};

export default function BrowserAccess(props:Props){
  const {skill,rev,inputs,fromLink}=props;
  const [rules,setRules]=useState<InboxTrigger[]|null>();
  const [rule,choose]=useState("");
  useEffect(()=>{
    if(!fromLink)return;
    let live=true;
    getSkillTriggers(skill).then(list=>{
      if(!live)return;
      const matches=list.rules.filter(r=>r.id && r.action==="skill" && r.skill===skill && r.source==="chatzone");
      setRules(matches);
      const query=new URLSearchParams(location.search);
      const wanted=query.get("skill")===skill?query.get("rule"):null;
      const active=matches.filter(r=>r.enabled);
      const selected=wanted?matches.find(r=>r.id===wanted):active.length===1?active[0]:undefined;
      choose(selected?.id??"");
    }).catch(()=>{if(live)setRules(null);});
    return ()=>{live=false;};
  },[fromLink,skill]);
  const selected=rules?.find(r=>r.id===rule);
  const enabled=selected?.enabled===true;
  return <div className="flow-trial space-y-2" aria-label="Доступ к браузеру">
    <b>{fromLink?"Разрешение для правила и версии формулы":"Разрешение на ручной запуск"}</b>
    {fromLink && <>
      <label className="block">Правило Чатзона
        <select className={field} value={rule} onChange={e=>choose(e.target.value)}>
          <option value="">Выберите правило</option>
          {rules?.map(r=><option key={r.id} value={r.id} disabled={!r.enabled}>{r.name} · {r.enabled?"включено":"на паузе"} · редакция {r.rev} · {r.id}</option>)}
        </select>
      </label>
      {rules===null?<p>Не удалось загрузить правила.</p>:rules && !rules.length && <p>У скила пока нет правила Чатзона.</p>}
      {!enabled && <p>Сначала включите правило Чатзона. Подготовить разрешение можно только для включённой редакции.</p>}
      <a className="text-accent-2" href={rulesLink(skill)+(rule?"&rule="+encodeURIComponent(rule):"")}>Настроить правило и источник ↗</a>
    </>}
    <AccessCheck key={JSON.stringify([skill,rev,inputs,rule,selected?.rev,enabled,fromLink])} {...props} rule={enabled?rule:""}/>
  </div>;
}

function AccessCheck({skill,rev,inputs,click,fromLink,invalid,rule}:Props&{rule:string}){
  const [pending,wait]=useState(false);
  const [decision,show]=useState<Decision>();
  const [failure,warn]=useState("");
  async function check(){
    if(invalid || fromLink && !rule)return;
    wait(true);show(undefined);warn("");
    try {
      const result=await loomApi<Decision>("/select-execution",{skill,rev,inputs,...(fromLink && rule?{rule_id:rule}:{})});
      if(result.binding_rev!==rev || typeof result.message!=="string" || !result.message ||
        !(result.mode==="wait_owner" || result.mode==="formula" && (!fromLink || !!rule) && typeof result.browser_expires==="number" &&
          Number.isFinite(result.browser_expires) && result.browser_expires>Date.now()/1000))
        return warn("Актуальное разрешение для браузера не подтверждено.");
      show(result);
    } catch(e){warn(message(e));}
    finally{wait(false);}
  }
  return <>
    <p>Ассистент сверит версию, настройки и введённые данные с разрешением на этом компьютере. Проверка не выдаёт разрешение и не открывает браузер.</p>
    <p>{fromLink?"При паузе или изменении правила ассистент заблокирует новые запуски и попытается остановить текущий.":"Пауза и смена версии не останавливают начатый запуск."} Уже отправленные команды отменить нельзя. Для остановки откройте карточку запуска или отзовите разрешение командой <code>revoke</code>.</p>
    <button type="button" className={btn} disabled={pending || invalid || fromLink && !rule} onClick={()=>void check()}>Проверить разрешение для браузера</button>
    {failure && <p className="text-warn" role="alert">{failure}</p>}
    {decision && <p role="status" className={decision.mode==="wait_owner"?"text-warn":""}>{decision.message} {decision.mode==="formula" && decision.browser_expires &&
      "Срок до "+new Date(decision.browser_expires*1000).toLocaleString("ru-RU")+". Перед запуском сервис снова проверит доступ."}</p>}
    {(!fromLink || rule) && <details className="loom-fold">
      <summary>Как подготовить разрешение на этом компьютере</summary>
      <p>При первой настройке один раз выполните <code>.venv/bin/python -IB scripts/loom_http_grant.py init</code>.</p>
      <p>Используйте личную папку с правами <code>0700</code>. Для файлов установите права <code>0600</code>. Укажите срок действия в формате ISO 8601.
        Адреса и действия сервис получит из плана формулы.</p>
      {fromLink?<p>Сначала включите правило Чатзона, затем подготовьте разрешение для этой редакции и подключённой версии формулы. При изменении правила разрешение потребуется заново.</p>:
        <button type="button" className={btn} onClick={()=>download("inputs.json",pretty(inputs))}>Скачать входы скила</button>}
      <pre className="whitespace-pre-wrap break-all">{".venv/bin/python -IB scripts/loom_http_grant.py prepare "+skill+
        (fromLink?" --rule "+rule:" --inputs inputs.json")+" --out draft.json --expires <ISO8601>"+
        (click?" --operation "+(fromLink?"<префикс_операции>":"<ID>"):"")}</pre>
      {click && <p>{fromLink?"Используйте один постоянный префикс операции для всех запусков этого правила.":
        "Сохраняйте один и тот же ID для повторной проверки нажатия. Новый ID разрешает ещё одну попытку."}</p>}
      <p>Откройте <code>draft.json</code> и проверьте адреса и действия. Если всё верно, установите разрешение командой <code>install</code>. Параметры команды показаны в <code>.venv/bin/python -IB scripts/loom_http_grant.py install --help</code>.</p>
    </details>}
  </>;
}
