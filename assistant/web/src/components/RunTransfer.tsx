import { confirmedRun } from "../approval";
import { kinds } from "../formulaEditor";
import type { Run } from "../loom";

const incoming:Record<string,string>={
  event:"Входящее сообщение",policy:"Условия правила",observations:"Ответы исполнителя",
};

export default function RunTransfer({run:r}:{run:Run}){
  const t=r.transfer;
  if(!t) return null;
  const source=(key:string|null,type:string)=>{
    if(key===null)return "Постоянное значение";
    if(t.origin==="inbox" && r.browser_run){
      if(key==="inbox.url")return "Ссылка из сообщения";
      if(key==="inbox.url.id")return type==="int64"?"Номер из ссылки":"Адрес GET с номером из ссылки";
    }
    if(t.origin==="inbox" && Object.hasOwn(incoming,key))return incoming[key];
    return (t.origin==="skill"?"Поле скила «":"Поле «")+key+"»";
  };
  const completed=confirmedRun(r) && !!r.outputs;
  const attached=r.attached && (!(r.browser_run || r.http_run) || completed);
  const fields=Object.entries(t.inputs);
  const output=Object.entries(t.outputs);
  return <details className="rounded-lg border border-edge bg-panel-2 px-3 py-2" aria-label="Передача данных">
    <summary className="cursor-pointer font-medium">
      Задача → AtomLoom → результат
      {r.mode==="formula" && r.models===0?" · без ИИ":" · вызовов ИИ "+r.models}
      {attached?" · сохранён":r.status==="failed"||r.status==="stale"?" · не сохранён":""}
    </summary>
    <div className="mt-3 space-y-3 leading-relaxed [overflow-wrap:anywhere]">
      <div><b>1. Откуда взялись входные данные</b>
        {fields.map(([key,port])=><p key={key}>{source(port.source,port.type)}{port.json?" · разобрать JSON":""} → <code>{key}</code> · {kinds[port.type]??port.type}</p>)}
        {!fields.length && <p>Формуле не нужны входные поля.</p>}
      </div>
      <div><b>2. Как выполнялась формула</b>
        <p>{r.name} v{r.version} · {r.completed} из {r.total} шагов
          {r.passes!==undefined && " · ответов сервиса "+r.passes}
          {r.elapsed_ms!==undefined && " · "+r.elapsed_ms+" мс"}</p>
        {r.managed && r.passes!==undefined && <p>Формула выбирала одно действие за раз. После каждой проверки ассистент передавал ей обновлённые данные.</p>}
        {t.connectors && <p>Формул коннекторов · {t.connectors.count} · догружено при выполнении {t.connectors.loaded}.
          {t.connectors.reused?" Сервис повторно использовал проверенный план.":" Сервис собрал план заново."} Данные обработаны заново.</p>}
        {completed && <p>Версия плана и типы выходных полей совпали.</p>}
        <p className="text-muted">Запуск <code>{r.id}</code></p>
      </div>
      <div><b>3. Что вернулось в задачу</b>
        {attached?<p className="text-accent-2">Результат сохранён в задаче {r.task}.</p>:
         <p>{completed?"Связь с текущим результатом задачи не подтверждена.":"Подтверждённого результата пока нет."}</p>}
        {output.length>0 && <p>{completed?"Выходные поля":"Ожидаемые поля"} · {output.map(([key,type])=>key+" ("+(kinds[type]??type)+")").join(", ")}</p>}
      </div>
    </div>
  </details>;
}
