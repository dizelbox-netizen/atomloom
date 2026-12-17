import type { Task } from "../types";
import ThreadRegistry from "./ThreadRegistry";

export default function DutyPage({tasks, onOpenTask}: {tasks:Task[]; onOpenTask:(id:string)=>void}) {
  const current = tasks.filter(t => t.skill === "дежурство-oms-duty" && t.status !== "dropped")
    .sort((a,b) => (b.created || "").localeCompare(a.created || ""))[0];
  const linked = new URLSearchParams(location.search).get("thread") || undefined;
  return <div className="home-view h-full overflow-y-auto"><div className="work-overview duty-view">
    <div className="work-head"><h1>Дежурство OMS</h1>
      {current && <button onClick={() => onOpenTask(current.id)}>Задача смены · {current.id.split("-").at(-1)} →</button>}
    </div>
    <ThreadRegistry standalone linkedThread={linked} />
  </div></div>;
}
