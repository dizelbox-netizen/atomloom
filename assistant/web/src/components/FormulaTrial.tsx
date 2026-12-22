import { sameResult } from "../loomDraft";
export { sameResult } from "../loomDraft";
import { loomApi } from "../api";
import { validBrowserReplay } from "../browserReplay";
import { kinds } from "../formulaEditor";
import { pretty, type Data, type Example, type Plan } from "../loom";
import FormulaExample from "./FormulaExample";
import { AuthorLabel, PortName } from "./StepFacts";
import { describeValue } from "./FormulaMap";

type Decision={mode:"formula"|"hybrid"|"agent"|"wait_owner"|"preview";message:string;reason?:string;median_elapsed_ms?:number|null;model_calls_limit?:number};
type Operation={name:string;version:number;connector:string;title:string};
type Replay={exchanges:{step:string;request:Data;response:Data;operation?:Operation}[];outputs:Data};
export type ConnectorCache={count:number;loaded:number;reused:boolean};
export type Trial={mode?:string;steps?:string[];checks?:Record<string,boolean>;delivery?:string;preview_only?:boolean;outputs:Data;hash:string;status:string;inputs?:Data;step_values?:Data;completed?:number;total?:number;execution?:Decision;replay?:Replay;connector_cache?:ConnectorCache};

export function ConnectorCacheStatus({cache}:{cache?:ConnectorCache}){
  if(!cache?.count)return null;
  return <p className="text-xs text-muted">
    {cache.reused?"AtomLoom использовал готовый план.":"AtomLoom собрал новый план."}{" "}
    Зависимостей · {cache.count}. Загружено в кеш · {cache.loaded}.
  </p>;
}
export function checkTrial(response:Trial,plan?:Plan,example?:Example,mapped=false){
  if(example?.browser && (!plan || response.completed!==plan.nodes.length || response.total!==plan.nodes.length ||
    !validBrowserReplay(response,plan,example.document,example.browser.replay) ||
    mapped && (response.preview_only!==true || response.execution?.mode!=="preview" || response.execution.reason!=="replay_only")))
    throw Error('{"detail":"verification_failed"}');
  if(response.status!=="succeeded" || !response.outputs || (plan && (response.hash!==plan.hash ||
    response.completed!==undefined && response.completed!==plan.nodes.length ||
    response.total!==undefined && response.total!==plan.nodes.length)))
    throw Error('{"detail":"verification_failed"}');
  if(example?.browser){
    const click=plan?.nodes.find(n=>n.atom.effect==="external");
    return {...response,step_values:{...response.checks,...(click?{[click.id]:response.delivery}:{})}};
  }
  return response;
}
export async function simulate(ex:Example,plan?:Plan,version?:number){
  if(ex.browser && (!plan?.hash || !version))throw Error('{"detail":"invalid_version"}');
  const payload=version && plan && (ex.connectors?.length || ex.http || ex.browser)?
    {saved:{name:ex.document.name,version,hash:plan.hash},sample:ex.sample}:
    {document:ex.document,sample:ex.sample,...(ex.connectors?.length?{connectors:ex.connectors}:{})};
  const response=await loomApi<Trial>("/simulate",payload);
  return checkTrial({...response,inputs:ex.sample},plan,ex);
}

export function TrialReplay({replay,presentation}:{replay:Replay;presentation?:Example["presentation"]}){
  return <section className="space-y-2 flow-trial" aria-label="Обмен с исполнителем">
    <strong>Весь сценарий на примере · действий {replay.exchanges.length}</strong>
    <p>В каждом раунде AtomLoom выбирает следующее действие. Здесь исполнитель возвращает тестовые данные. Внешние запросы отключены.</p>
    <ol className="space-y-1">
      {replay.exchanges.map(({step,request,response,operation},i)=><li key={step}>
        <details><summary className="cursor-pointer">{i+1}. <code>{step}</code>{presentation?.steps?.[step]?.title && <> · <AuthorLabel/>{presentation.steps[step].title}</>}</summary>
          {operation && <a className="text-accent-2" href={"?"+new URLSearchParams({page:"connectors",block:operation.name,
            blockVersion:String(operation.version)})}>{operation.connector} · {operation.title} ↗</a>}
          <div className="flow-links">
            <div className="min-w-0"><b>Запрос формулы</b><pre className="overflow-auto max-h-44">{pretty(request)}</pre></div>
            <div className="min-w-0"><b>Тестовый ответ</b><pre className="overflow-auto max-h-44">{pretty(response)}</pre></div>
          </div>
        </details>
      </li>)}
    </ol>
    <details><summary className="cursor-pointer text-accent-2">Итог после всех ответов</summary>
      <TrialOutput output={replay.outputs} presentation={presentation}/>
    </details>
    <p>На схеме ниже показан первый вызов формулы.</p>
  </section>;
}

export function TrialSummary({result,example}:{result:Trial;example:Example}){
  const comparable=sameResult(result.inputs,example.sample) && !!Object.keys(example.expected).length;
  const matches=sameResult(result.outputs,example.expected);
  const decision=result.execution;
  const unverified=!!example.browser && result.outputs.verified!==true;
  return <div className="trial-verdict" role="status">
    <b className={unverified || comparable && !matches?"text-warn":"text-ok"}>
      {unverified?"Пример не подтвердил результат":comparable?(matches?"Ответ совпал с эталоном":"Ответ отличается от эталона"):"Пробный запуск завершён"}
      {result.total!==undefined && " · выполнено "+result.completed+" из "+result.total}
    </b>
    {example.browser && <p>Проверка без сети. {result.delivery==="simulated"?"Нажатие смоделировано. ":result.delivery==="skipped"?"Нажатие пропущено по условию. ":""}Браузер не открывался.</p>}
    <p>Проверка завершена без отправки данных во внешние системы. Задача не создана.</p>
    <ConnectorCacheStatus cache={result.connector_cache}/>
    {result.replay && <TrialReplay replay={result.replay} presentation={example.presentation}/>}
    {decision && <div className={decision.mode==="wait_owner"?"text-warn":""}>
      <b>{{preview:"Только проверка на сохранённых ответах",formula:"При запуске сработает формула",hybrid:"При запуске потребуется решение",agent:"Задачу получит агент",wait_owner:"Обычный запуск приостановлен"}[decision.mode]}</b>
      <p>{decision.message}</p>
      {decision.model_calls_limit===0 && <span>Без обращения к модели</span>}
      {decision.median_elapsed_ms!=null && <span> · Медиана времени работы за прошлые запуски {decision.median_elapsed_ms} мс</span>}
    </div>}
    <details><summary>Входы и результаты</summary>
      <pre className="overflow-auto max-h-56">{pretty(result.inputs)}</pre>
      <TrialOutput output={result.outputs} presentation={example.presentation}/>
      {comparable && !matches && <><b>Ожидалось</b><pre className="overflow-auto">{pretty(example.expected)}</pre></>}
    </details>
  </div>;
}

export function TrialOutput({output,presentation}:{output:Data;presentation?:Example["presentation"]}){
  return <div className="flow-results" role="status">
    <strong>Что вернул AtomLoom</strong>
    {Object.entries(output).map(([k,v])=><div key={k}>
      <span><PortName name={k} caption={presentation?.outputs?.[k]}/></span>
      {v && typeof v==="object"?<details><summary>{Array.isArray(v)?"Элементов · "+v.length:"Показать данные"}</summary>
        <pre className="max-h-56 overflow-auto">{pretty(v)}</pre></details>:<b>{describeValue(v)}</b>}
    </div>)}
  </div>;
}

export function TrialInputs({example,change}:{example:Example;change:(s:Data)=>void}){
  return <div className="space-y-2">{Object.entries(example.document.inputs).map(([key,type])=>
    <div key={key} className="flow-trial"><p><b><PortName name={key} caption={example.presentation?.inputs?.[key]} kind={kinds[type]??type}/></b></p>
      <FormulaExample label={"Пример "+key} kind={type} value={example.sample[key]} change={v=>change({...example.sample,[key]:v})}/></div>)}
    {!Object.keys(example.document.inputs).length && <p>Дополнительные данные не нужны.</p>}
  </div>;
}
