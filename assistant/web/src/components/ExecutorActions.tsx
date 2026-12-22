import type { ExecutorAction } from "../loom";
import { effectLabel } from "./StepFacts";

export function ExecutorCaption({action}:{action:ExecutorAction}){
  const write=action.effect==="write" || action.effect==="external";
  return <>
    <span>{action.connector} · {action.title}</span>
    <span className={write?"text-warn":"text-muted"}>{effectLabel(action.effect)} · <code>{action.action}</code></span>
  </>;
}

export function ExecutorSource({action,here=false}:{action:ExecutorAction;here?:boolean}){
  const name=<><code>{action.name}</code> v{action.version}</>;
  const href="?"+new URLSearchParams({page:"connectors",block:action.name,blockVersion:String(action.version)});
  return <details className="min-w-0 text-muted open:basis-full">
    <summary className="cursor-pointer text-accent-2">Источник</summary>
    <div className="my-1 space-y-1 border-l border-edge pl-3">
      <p>Формула коннектора · {here?name:<a className="text-accent-2" href={href}>{name} ↗</a>}</p>
      <p>Шаг <code>{action.output_step}</code> в коннекторе → <code>{action.source_step}</code> в скиле.</p>
      {action.source_step!==action.step && <p>Результат поступает в шаг <code>{action.step}</code>.</p>}
      <p>Название взято из коннектора. Операцию <code>{action.action}</code> и тип действия сообщает исполнитель.</p>
      <p className="break-all">Хеш плана коннектора · <code>{action.pin_hash}</code></p>
    </div>
  </details>;
}

type Destination={open:(step:string)=>void;href?:never}|{href:(step:string)=>string;open?:never};
export default function ExecutorActions({actions,open,href}:{actions:ExecutorAction[]} & Destination){
  function jump(step:string,caption:React.ReactNode){
    return href ? <a className="text-accent-2" href={href(step)}>{caption} ↗</a> :
      <button type="button" className="text-accent-2" onClick={()=>open(step)}>{caption} ↓</button>;
  }
  return <section className="space-y-2 rounded-lg border border-edge p-3 [overflow-wrap:anywhere]" aria-label="Возможности исполнителя">
    <strong>Что может сделать исполнитель · {actions.length}</strong>
    <p>Шаги формулы готовят запросы. Исполнитель проверяет условия перед каждым действием. Что произошло в конкретном запуске, смотрите в его журнале.</p>
    <ol className="divide-y divide-edge">
      {actions.map(action=><li className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-1.5" key={action.step}>
        {jump(action.step,<>Шаг {action.number} · <code>{action.step}</code></>)}
        <ExecutorCaption action={action}/>
        {action.source_step!==action.step && jump(action.source_step,<>Запрос из <code>{action.source_step}</code></>)}
        <ExecutorSource action={action}/>
      </li>)}
    </ol>
  </section>;
}
