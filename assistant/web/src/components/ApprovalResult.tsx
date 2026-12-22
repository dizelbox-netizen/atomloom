import ExecutionTrace from "./ExecutionTrace";
import type { Data, Run } from "../loom";
import { useState } from "react";
import { loomApi } from "../api";
import { btn } from "../loom";
import { approvalName, isPlan, previewText, previewTitle } from "../approval";

const checks = [
  ["channel","Канал или директ"],
  ["sender","Другой участник ~oms-local"],
  ["repository","Проект и ссылка на MR"],
];

export function ApprovalChecks({outputs}:{outputs:Data}){
  return <ul className="approval-checks">{checks.map(([key,label])=>{
    const ok=outputs[key];
    return <li key={key}><span>{label}</span>
      <b className={ok===true?"text-accent-2":ok===false?"text-warn":"text-muted"}>
        {ok===true?"✓ Да":ok===false?"Нет":"Нет данных"}</b></li>;
  })}</ul>;
}

const reasons:Record<string,string>={
  no_button:"Кнопка Approve недоступна или найдены несколько кнопок.",
  not_open:"MR закрыт или находится в черновиках.", wrong_account:"В браузере открыта другая учётная запись.",
  review_changed:"Версия MR изменилась.", reaction_failed:"Чатзон не подтвердил реакцию.",
  message_changed:"Сообщение изменилось.", unknown_outcome:"Не удалось подтвердить результат. Проверьте MR вручную.",
  already_attempted:"Этот пост уже обрабатывался.", safari_unavailable:"Нет доступа к Safari.",
  missing_confirmation:"Не удалось получить все подтверждения.", rule_changed:"Правило изменилось.",
};

type Inspection={id:string;rev:number;checked_at:string;same_commit:boolean;open:boolean;approved:boolean;reacted:boolean};
function InspectDelivery({run}:{run:Run}){
  const [busy,setBusy]=useState(false);
  const [check,show]=useState<Inspection>();
  const [problem,fail]=useState("");
  async function inspect(){
    if(busy)return;
    setBusy(true);show(undefined);fail("");
    try{
      const reply=await loomApi<Inspection>("/inspect-delivery",{id:run.id,rev:run.rev});
      if(reply?.id!==run.id || reply.rev!==run.rev || typeof reply.checked_at!=="string" ||
        [reply.same_commit,reply.open,reply.approved,reply.reacted].some(x=>typeof x!=="boolean") ||
        (reply.approved && (!reply.same_commit || !reply.open)))throw Error();
      show(reply);
    }catch{
      fail("Не удалось сверить запуск. Проверьте авторизацию в Safari и обновите статус задачи.");
    }finally{setBusy(false);}
  }
  return <div className="space-y-1 text-xs">
    <button type="button" className={btn} onClick={inspect} disabled={busy}>{busy?"Сверяю…":"Сверить в Safari без повтора"}</button>
    <p>Откроются MR и сообщение. Ассистент только прочитает данные. Результат задачи останется прежним.</p>
    {problem && <p role="alert">{problem}</p>}
    {check && <div role="status" className="p-2 rounded-lg border border-edge">
      <strong>Повторная проверка · {new Date(check.checked_at+"Z").toLocaleString("ru-RU")}</strong>
      <p>{!check.same_commit?"Коммит изменился. Подтвердить прежний апрув нельзя.":!check.open?"MR закрыт или в черновиках.":
        check.approved?"Ваш апрув есть на том же коммите.":"Вашего апрува на этом коммите нет."}</p>
      <p>{check.reacted?"Ваша реакция approved есть на сообщении.":"Вашей реакции approved на сообщении нет."}</p>
    </div>}
  </div>;
}

export default function ApprovalResult({run:r}:{run:Run}){
  const plan=isPlan(r), e=r.evidence;
  const recorded=new Set(r.history?.map(h=>h.status));
  const needsVerification=e?.verified!==undefined || r.steps?.some(s=>s==="read_mr" || s==="confirm_approval");
  const observed=!!e?.approval || recorded.has("safari.confirmed");
  const approved=needsVerification?e?.verified===true || recorded.has("safari.verified"):observed;
  const reacted=!!e?.reaction || recorded.has("chatzone.confirmed");
  const resolved=e?.resolved===true || recorded.has("inbox.confirmed");
  const complete=!plan && r.status==="succeeded" && approved && reacted && resolved;
  return <section aria-label="Результат апрува" className="approval-result space-y-3 text-sm">
    <h3 className={"font-semibold "+(complete?"text-accent-2":"text-warn")}>
      {plan?previewTitle:complete?"Апрув, реакция и закрытие подтверждены":r.status==="running"?"Проверяю MR":"Нет подтверждения всех действий"}
    </h3>
    {plan ? <>
      <p>{previewText}</p>
      {r.example && <p>Использованы учебные данные формулы.</p>}
      {r.outputs && <ApprovalChecks outputs={r.outputs}/>}
    </> : <>
      {e && <div className="flex flex-wrap gap-x-4 gap-y-1 text-accent-2">
        <a href={"https://gitlab.ozon.ru/"+e.repository+"/-/merge_requests/"+e.iid} target="_blank" rel="noreferrer">MR !{e.iid} · {e.repository} ↗</a>
        <a href={"https://chatzone.o3t.ru/ozon/pl/"+encodeURIComponent(e.post_id)} target="_blank" rel="noreferrer">Сообщение ↗</a>
        <a href={"?page=inbox&scope="+encodeURIComponent(e.scope)+"&item="+encodeURIComponent(e.item_id)}>Входящее ↗</a>
      </div>}
      <ul className="approval-checks">{[
        ["GitLab",approved?(e?.approval==="existing"?"Уже одобрен":"Апрув подтверждён"):""],
        ["Чатзон",reacted?"Реакция approved подтверждена":""],["Входящие",resolved?"Решено":""],
      ].map(([label,outcome])=><li key={label}><span>{label}</span><b className={outcome?"text-accent-2":"text-muted"}>{outcome||"Нет подтверждения"}</b></li>)}</ul>
      {observed && !approved && <p className="text-warn">{e?.approval==="existing"?"Апрув уже был.":"Браузер сообщил об одобрении."} Сверка пользователя и коммита не завершена.</p>}
      {e?.sha && <p className="break-all text-xs text-muted">SHA <code>{e.sha}</code></p>}
      {r.managed && !r.example && <ExecutionTrace run={r}/>}
    </>}
    {r.reason && <p role="alert" className="text-warn">{reasons[r.reason]??r.reason}</p>}
    {!plan && r.can_inspect_delivery && <InspectDelivery run={r} key={r.id+":"+r.rev}/>}
    <div className="flex flex-wrap gap-2 text-xs text-accent-2">
      <a href={"?page=skills&skill="+approvalName}>Открыть скил ↗</a>
      <a href={"?page=inbox&settings=rules&skill="+approvalName}>Правила запуска ↗</a>
    </div>
  </section>;
}
