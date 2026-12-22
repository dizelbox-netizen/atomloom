import { useEffect, useState } from "react";
import { getOrchestratorAgents, setAgentEnabled, type OrchestratorAgentsView } from "../api";

export default function AgentSwitches(){
  const [data,setData]=useState<OrchestratorAgentsView>();
  const [error,setError]=useState("");
  const [busy,pending]=useState("");
  useEffect(()=>{
    let live=true;
    getOrchestratorAgents().then(d=>{if(live)setData(d);}).catch(()=>{if(live)setError("Не удалось получить список агентов.");});
    return ()=>{live=false;};
  },[]);
  async function toggle(name:string,enabled:boolean){
    pending(name);setError("");
    try{
      const result=await setAgentEnabled(name,enabled);
      if(result.enabled!==enabled)throw new Error();
      setData(d=>d && {...d,agents:{...d.agents,[name]:{...d.agents[name],enabled}}});
    }catch{setError("Не удалось изменить настройку. Обновите список и проверьте состояние агента.");}
    finally{pending("");}
  }
  return <section className="space-y-3 rounded-xl border border-edge p-4 text-sm">
    <h3>Агенты очереди</h3>
    <p className="text-muted">Выключенный агент закончит текущую задачу и перестанет брать новые. Изменения применяются сразу ко всем его слотам.</p>
    {error && <p role="alert">{error}</p>}
    {!data && !error && <p role="status">Загружаю список…</p>}
    {Object.entries(data?.agents??{}).map(([name,info])=>
      <div key={name} className="flex items-center gap-3 border-t border-edge pt-3">
        <b>{name}</b><span className="text-muted">{info.enabled===false?"Выключен":"Включён"}</span>
        <button className="ml-auto rounded-lg border border-edge px-3 py-2 hover:border-accent disabled:opacity-50"
          disabled={!!busy} onClick={()=>void toggle(name,info.enabled===false)}>
          {busy===name?"Сохраняю…":info.enabled===false?"Включить "+name:"Выключить "+name}
        </button>
      </div>)}
  </section>;
}
