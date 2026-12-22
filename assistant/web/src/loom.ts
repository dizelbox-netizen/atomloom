import { useEffect, useState } from "react";
import { loomApi } from "./api";
import type { Step, Link, Presentation } from "./formulaEditor";

export type Data = Record<string, unknown>;
export type HTTPFixtures = {reads:import("./formulaBlocks").HTTPRead[];post?:import("./formulaBlocks").HTTPPost};
export type BrowserFixtures = {replay:Record<string,boolean|string>};
export type Example = {http?:HTTPFixtures;browser?:BrowserFixtures;connectors?:import("./formulaEditor").ConnectorRef[];presentation?:Presentation;document: {name: string; inputs: Record<string,string>; steps: Step[]; outputs?:Record<string,Link>}; sample:Data; expected:Data};
export type Plan = {hash:string; outputs:Record<string,string>; nodes:{id:string;atom:{name:string;version:string;effect:string;output?:string};dependencies:string[]|null}[]};
export type Version = Example & {save_id?:string;managed?:boolean;version:number; status:string; hybrid:boolean; purpose:string; inputs:Record<string,string>; plan:Plan; scope:string[]};
export type Definition = {id:string; rev:number; active:number|null; paused:boolean; versions:Version[]; history:Data[]; schedules:{skill:string;next:string|null}[]};
type ApprovalEvidence = {repository:string;iid:string;post_id:string;item_id:string;scope:string;
  sha?:string;approval?:"approved"|"existing";verified?:boolean;reaction?:boolean;resolved?:boolean};
export type Transfer = {origin:string;inputs:Record<string,{type:string;source:string|null;json?:boolean}>;outputs:Record<string,string>;
  connectors?:{count:number;loaded:number;reused:boolean}};
export type TraceEntry = {step:string;method:string;target:string;status:string};
export type ConnectorCall = {step:string;connector:string;name:string;version:number;title:string};
export type ExecutorAction = ConnectorCall & {number:number;action:string;effect:string;
  output_step:string;source_step:string;source_hash:string;pin_hash:string};
export type ExecutorBinding = {skill:string;formula:string;version:number;hash:string;binding_rev:number;actions:ExecutorAction[]};
// A connector output can feed many different steps. An executor step must
// still identify just one action, in every surface that advertises it.
export function validExecutorActions(actions:ExecutorAction[]){
  return Array.isArray(actions) && actions.length>0 && actions.every(a=>
    a && typeof a.step==="string" && !!a.step && Number.isSafeInteger(a.number) && a.number>0 &&
    !!a.source_hash && !!a.pin_hash && !!a.action && ["read","write","external"].includes(a.effect)) &&
    new Set(actions.map(a=>a.step)).size===actions.length &&
    new Set(actions.map(a=>a.number)).size===actions.length;
}
export type Run = {plan_only?:boolean;example?:boolean;evidence?:ApprovalEvidence;managed?:boolean; receipt?:string; hash?:string; id:string; name:string; task:string; status:string; rev:number; version:number; completed:number; total:number; reason?:string; step?:string; outputs?:Data; question?:{op:string; request:string}; history:Data[]; steps:string[]; skipped?:Record<string,string>; models:number; model_available?:boolean;
  execution_trace?:TraceEntry[];connector_calls?:ConnectorCall[];
  verified?:boolean;browser_confirmed?:boolean;browser_run?:boolean;browser_result?:{write:boolean;steps:string[];scope_sha256:string;recheck:boolean;delivery?:"attempted"|"skipped"|"unknown"};
  http_run?:boolean;http_result?:{write:boolean;steps:string[];delivery?:"attempted"|"skipped"|"unknown"};
  transfer?:Transfer;attached?:boolean;elapsed_ms?:number;mode?:string;passes?:number;can_inspect_delivery?:boolean};
type Binding = {inbox_link?:boolean; hash?:string; skill:string; rev:number; name:string; version:number};
export type ManagedOperation={atom:string;step:string;action:string;effect:string};
function consistentIndex<T>(rows:T[],keyOf:(row:T)=>string,agree:(a:T,b:T)=>boolean){
  const byKey=new Map<string,T>(), ambiguous=new Set<string>();
  for(const row of rows){
    const key=keyOf(row);
    if(ambiguous.has(key))continue;
    const existing=byKey.get(key);
    if(!existing)byKey.set(key,row);
    else if(!agree(existing,row)){
      byKey.delete(key);
      ambiguous.add(key);
    }
  }
  return {byKey,ambiguous};
}
// A registered adapter can be used by several steps. A recorded step, in
// turn, may have many requests but only one unambiguous connector source.
export function operationIndex(operations?:ManagedOperation[]){
  const {byKey:byAtom,ambiguous}=consistentIndex(operations??[],o=>o.atom,
    (a,b)=>a.action===b.action && a.effect===b.effect);
  return {byAtom,ambiguous};
}
export function connectorCallIndex(calls:ConnectorCall[]){
  const {byKey:byStep,ambiguous}=consistentIndex(calls,c=>c.step,
    (a,b)=>a.name===b.name && a.version===b.version && a.connector===b.connector && a.title===b.title);
  for(const [step,c] of byStep){
    if(!Number.isSafeInteger(c.version) || c.version<1 ||
      [c.step,c.name,c.connector,c.title].some(v=>typeof v!=="string" || !v)){
      byStep.delete(step);
      ambiguous.add(step);
    }
  }
  return {byStep,ambiguous};
}
export const operationConflict="Для этой версии атома зарегистрированы разные действия исполнителя.";
export type MessageSource={source:string;label:string;rules:{id:string;rev:number;name:string;enabled:boolean}[]};
export type ManagedTemplate={skill:string;template:string;operations:ManagedOperation[];current?:boolean;read_only?:boolean;
  executor_binding?:ExecutorBinding|null;
  message_preview?:MessageSource|null;
  editor_template?:string;expanded?:boolean;expanded_version?:number|null;connector_version?:number|null;ports?:ManagedOperation[];
  editor_version?:number;connection_issues?:Record<number,string>};
export type Overview = {demo?:boolean;can_detach?:boolean;draft_receipts?:boolean;binding_preview?:boolean;managed_templates?:ManagedTemplate[];editor_schema?:number;state:string; definitions:Definition[]; runs:Run[]; model:boolean; bindings:Binding[]};

// A policy label or an operation name alone cannot prove that a handler
// is attached. The overview and editor must agree on the same revision.
export function currentExecutor(data:Overview,skill?:string){
  if(!skill || data.state!=="ready" || data.demo)return;
  const matches=data.managed_templates?.filter(t=>t.skill===skill);
  if(matches?.length!==1 || matches[0].read_only)return;
  const checked=matches[0].executor_binding;
  const bindings=data.bindings?.filter(b=>b.skill===skill);
  if(bindings?.length!==1)return;
  const selected=bindings[0];
  const definitions=data.definitions.filter(d=>d.id===selected.name);
  if(definitions.length!==1)return;
  const connected=definitions[0];
  return checked && selected && connected && connected.active===selected.version && !connected.paused &&
    connected.versions[selected.version-1]?.status==="published" && selected.skill===checked.skill &&
    selected.name===checked.formula && selected.version===checked.version && selected.hash===checked.hash &&
    selected.rev===checked.binding_rev ? checked : undefined;
}

export const pretty = (value:unknown) => JSON.stringify(value, null, 2);
export const btn = "rounded-lg border border-edge px-3 py-2 text-xs hover:border-accent disabled:opacity-40";
export const field = "w-full min-w-0 rounded-lg border border-edge bg-panel p-2 text-xs text-text";
export const labels: Record<string,string> = {
  draft:"Черновик",tested:"Проверена",approved:"Одобрена",published:"Опубликована",archived:"В архиве",
  running:"Выполняется",waiting:"Ждёт решения",succeeded:"Готово",canceled:"Отменено",failed:"Ошибка",
  stale:"Условия изменились",paused:"На паузе",
};
export const hostStatus=(state:string)=>state==="host_upgrade_required"?
  "Обновите сервис AtomLoom. Его версия не поддерживает проверку плана перед запуском.":"Сервис AtomLoom недоступен.";
export function message(error:unknown) {
  const raw = String(error instanceof Error ? error.message : error);
  try {
    const d = JSON.parse(raw).detail;
    const code = d.code ?? d;
    const known:Record<string,string> = {
      inbox_rule_required:"Выберите правило Чатзона для проверки доступа.",
      invalid_inbox_link:"Сверьте шаблон страницы, адреса запросов и номер с примером формулы.",
      browser_grant_required:"Для запуска браузера нужно отдельное разрешение на этом компьютере.",
      connector_missing:"Сервису не удалось загрузить все зависимости. Запуск остановлен до выполнения.",
      connector_unknown:"Версия коннектора не найдена. Проверьте источник шагов.",
      connector_mismatch:"Шаги изменились. Отсоедините изменённую копию или вставьте исходную версию коннектора.",
      connection_unavailable:"Подключение недоступно. Проверьте настройки коннектора.",
      connection_changed:"Настройки подключения изменились. Проверьте их и сохраните новую версию формулы.",
      rules_enabled:"Сначала приостановите правила этого скила во «Входящих».",
      schedule_enabled:"Сначала выберите ручной запуск скила во вкладке «Настройка».",
      lease_lost:"Не удалось занять исполнителя. Проверьте текущий запуск скила.",
      verification_required:"Сначала проверьте версию по эталону.",
      result_unavailable:"Не удалось сохранить результат. Проверьте журнал перед повтором.",
      version_drift:"Изменились атомы или версия формулы. Обновите данные и проверьте её заново.",
      not_found:"Запись не найдена. Проверьте соединение и обновите данные.",
      host_upgrade_required:hostStatus("host_upgrade_required"),
      incompatible_skill:"Условия скила несовместимы с формулой. Проверьте исполнителя и ограничения.",
      invalid_presentation:"Проверьте названия и пояснения полей или шагов",
      event_inputs_required:"Для запуска из входящих задайте значение по умолчанию для обязательного поля скила",
      missing_skill:"Сначала сохраните скил.",invalid_mapping:"Проверьте источники и типы входных данных.",
      binding_changed:"Изменилась привязка формулы. Проверьте правило входящих.",
      not_published:"Сначала опубликуйте версию и убедитесь, что она активна.",
      invalid_post_url:"Вставьте ссылку на сообщение Чатзона из меню «Скопировать ссылку».",
      post_unavailable:"Чатзон не вернул выбранное сообщение. Проверьте ссылку и доступ к треду.",
      unsupported_post:"Нужен обычный текст сообщения без файлов и карточек.",
      unsupported_channel:"Выберите личный диалог или канал.",
      source_unavailable:"Чатзон недоступен. Повторите проверку позже.",
      channel_changed:"Не удалось подтвердить канал сообщения.",
      unknown_owner:"Чатзон не подтвердил вашу учётную запись.",
      unknown_sender:"Не удалось подтвердить автора в Чатзоне.",
      membership_incomplete:"Не удалось получить полный список участников.",
      invalid_projects:"Укажите точные пути проектов, по одному на строку.",
      complex_scope:"В этой группе есть дополнительные ограничения. Список нельзя заменить целиком.",
      stale:"Условия изменились. Данные обновлены.", invalid_input:"Проверьте типы и поля",
      invalid_version:"Неизвестная операция или версия",verification_failed:"Результат отличается от эталона",
      model_unavailable:"Модель недоступна. Можно ответить вручную.",host_unavailable:"Нет связи с Go-сервисом",
      policy_denied:"Недостаточно прав",conflict:"Команда уже выполняется или изменились параметры"};
    return [known[code] ?? code, d.field].filter(Boolean).join(" · ");
  } catch { return error instanceof SyntaxError ? "Ошибка в JSON. " + raw : "Ошибка подключения. Повторите запрос."; }
}

export function useLoom(enabled = true) {
  const [data,setData] = useState<Overview>();
  const [error,setError] = useState("");
  const [seq,refresh] = useState(0);
  useEffect(()=>{
    if (!enabled) return;
    let active = true;
    loomApi<Overview>().then(d=>{if(active){ setData(d);setError(""); }}).catch(e=>{if(active)setError(message(e));});
    const update=()=>refresh(n=>n+1);
    window.addEventListener("loom:changed",update);
    return ()=>{active=false; window.removeEventListener("loom:changed",update);};
  },[enabled,seq]);
  return {data,error,reload:()=>refresh(n=>n+1)};
}
export function changed(){window.dispatchEvent(new Event("loom:changed"));}
