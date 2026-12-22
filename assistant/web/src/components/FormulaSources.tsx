import {useState} from "react";
import {loomApi} from "../api";
import {btn,field} from "../loom";
import type {ConnectorSource} from "../formulaBlocks";

type Connection={id:string;title:string;kind:string};
type Props={
  rows:ConnectorSource[]; offline:boolean; loading:boolean; retry:()=>void;
  detach?:(row:ConnectorSource)=>void; change?:(row:ConnectorSource,id:string)=>void;
};

function steps(numbers:number[]){
  if(!numbers.length)return "Шаги удалены";
  if(numbers.length===1)return "Шаг "+numbers[0];
  const consecutive=numbers.at(-1)!-numbers[0]+1===numbers.length;
  return "Шаги "+(consecutive?numbers[0]+"–"+numbers.at(-1):numbers.join(", "));
}

export default function FormulaSources({rows,offline,loading,retry,detach,change}:Props){
  const [profiles,setProfiles]=useState<Connection[]>();
  const [pending,wait]=useState(false);
  const [failed,warn]=useState(false);
  if(!rows.length)return null;
  const missing=rows.some(x=>!x.block);
  const canConfigure=rows.some(x=>x.block?.connection_kind==="smtp" && !x.changed && (change || x.ref.connection));
  async function load(){
    wait(true);warn(false);
    try{
      const items=await loomApi<Connection[]>("/connections");
      setProfiles(items.filter(x=>x.kind==="smtp" && typeof x.title==="string" && /^[0-9a-f]{64}$/.test(x.id)));
    }catch{warn(true);}
    finally{wait(false);}
  }
  return <section className="flow-trial space-y-2 text-xs" aria-label="Источники шагов">
    <strong>Формулы из коннекторов · {rows.length}</strong>
    <p className="text-muted">У каждой вставки своя версия. Можно менять подписи и входные данные.
      {detach && " Если изменить логику, шаги этой вставки станут самостоятельными атомами."}</p>
    {rows.map(row=>{
      const {ref,block,changed,numbers}=row;
      const label=(block?block.connector+" · "+block.title:ref.name)+" · v"+ref.version;
      const profile=profiles?.find(p=>p.id===ref.connection);
      const mail=block?.connection_kind==="smtp";
      return <div key={ref.name+"-"+Object.values(ref.steps)[0]} className="flex flex-wrap gap-2 items-center">
        <div className="min-w-0 flex-1 basis-52">
          <b className="break-words">{label}</b>
          <div className="text-muted">{steps(numbers)}</div>
          {changed && <p className="text-warn">{detach?
            "Шаги изменены. При переходе в визуальный редактор или к проверке они станут самостоятельными атомами.":
            "Шаги этой версии отличаются от исходной формулы коннектора."}</p>}
          {!changed && mail && (!profiles || !change) && <p>{ref.connection?
            profile?.title || (profiles?"Подключение недоступно":"Подключение SMTP выбрано"):"Только вычисления"}</p>}
        </div>
        {!changed && mail && profiles && change && <label className="min-w-0 grow basis-52">
          Подключение SMTP
          <select className={field} aria-label={"Подключение SMTP · "+steps(numbers)} value={ref.connection??""}
            onChange={e=>change(row,e.target.value)}>
            <option value="">Только вычисления</option>
            {ref.connection && !profile && <option disabled value={ref.connection}>Подключение недоступно</option>}
            {profiles.map(p=><option key={p.id} value={p.id}>{p.title}</option>)}
          </select>
        </label>}
        {detach && <button type="button" className="text-accent-2" onClick={()=>detach(row)}
          aria-label={"Оставить только атомы · "+label+" · "+steps(numbers)}>Оставить только атомы</button>}
      </div>;
    })}
    {missing && <p className="text-warn">{offline?"Сверка версий доступна после подключения к серверу.":
      loading?"Сверяю версии коннекторов…":<>Не удалось найти исходную версию.{" "}
        <button type="button" className="text-accent-2" onClick={retry}>Обновить коннекторы</button></>}</p>}
    {canConfigure && <div className="space-y-1">
      <p className="text-muted">Подключение указывает внешнему исполнителю, какой аккаунт использовать.
        При выборе аккаунта и проверке формулы письма не отправляются. Разрешение на отправку нужно отдельно.</p>
      {!offline && <button type="button" className={btn} disabled={pending} onClick={()=>void load()}>
        {pending?"Загружаю подключения…":profiles?"Обновить подключения":change?"Выбрать подключение SMTP":"Показать подключение SMTP"}
      </button>}
      {failed && <p role="alert">Не удалось получить список подключений. Повторите загрузку.</p>}
      {profiles && !profiles.length && <p>Нет доступных подключений SMTP. Добавьте почтовый аккаунт в настройках.</p>}
    </div>}
  </section>;
}
